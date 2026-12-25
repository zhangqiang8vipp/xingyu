package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// RelayPollResult is one room's batch relay poll result.
type RelayPollResult struct {
	PendingRewinds []map[string]any `json:"pending_rewinds"`
	Claims         []RelayClaim     `json:"claims"`
}

// RelayClaim groups the dispatch/handoff rows atomically claimed for one agent.
type RelayClaim struct {
	Agent    string           `json:"agent"`
	Messages []map[string]any `json:"messages"`
}

// RelayPoll is the single-call replacement for the relay daemon's legacy
// per-room / per-agent room_read polling loop. It atomically claims open
// dispatch/handoff tasks for every ready agent in every requested room in one
// transaction and returns pending rewind checkpoints in the same response.
//
// It is intentionally a REST endpoint (not an MCP tool): relay polling is
// infrastructure traffic and must not inflate MCP activity logs.
func (s *Server) RelayPoll(ctx context.Context, pc *domain.PrincipalContext, nodeID string, rooms, agents []string, limit *int) (map[string]any, error) {
	nid := strings.TrimSpace(nodeID)
	if nid == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "node_id is required", nil)
	}
	if len(nid) > relayNodeIDMaxBytes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "node_id must be at most 128 bytes", nil)
	}
	lim, limErr := parseMCPRange("limit", limit, 5, 1, 50)
	if limErr != nil {
		return nil, limErr
	}
	if len(rooms) == 0 {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "rooms is required", nil)
	}
	if len(rooms) > 32 {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "rooms must be at most 32", nil)
	}
	normRooms := make([]string, 0, len(rooms))
	seenRooms := make(map[string]bool, len(rooms))
	for _, raw := range rooms {
		if err := validateRoomKeyLength(raw); err != nil {
			return nil, err
		}
		r := normalizeRoom(raw)
		if r == "default" && strings.TrimSpace(raw) == "" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "room is required", nil)
		}
		if !seenRooms[r] {
			seenRooms[r] = true
			normRooms = append(normRooms, r)
		}
	}
	normAgents := make([]string, 0, len(agents))
	seenAgents := make(map[string]bool, len(agents))
	for _, raw := range agents {
		a, err := parseMCPAgentHandle("agent", raw)
		if err != nil {
			return nil, err
		}
		if a == "" {
			continue
		}
		if !seenAgents[a] {
			seenAgents[a] = true
			normAgents = append(normAgents, a)
		}
	}
	if len(normAgents) > 64 {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "agents must be at most 64", nil)
	}

	roomResults := make(map[string]*RelayPollResult, len(normRooms))
	for _, room := range normRooms {
		roomResults[room] = &RelayPollResult{
			PendingRewinds: make([]map[string]any, 0),
			Claims:         make([]RelayClaim, 0),
		}
	}
	if s.appPool == nil {
		return map[string]any{"ok": true, "node_id": nid, "rooms": roomResults}, nil
	}

	claimedForSSE := make([]map[string]any, 0)
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		for _, room := range normRooms {
			rr := roomResults[room]

			// Pending rewind checkpoints (same query as room_read).
			rwRows, rwErr := tx.Query(ctx, `
				SELECT id, room, metadata, created_at
				FROM agent_room_messages
				WHERE room = $1
				  AND kind = 'checkpoint'
				  AND status = 'open'
				  AND COALESCE((metadata->>'rewind_event')::boolean, FALSE) = TRUE
				ORDER BY created_at ASC LIMIT 10
			`, room)
			if rwErr != nil {
				return rwErr
			}
			for rwRows.Next() {
				var rwid uuid.UUID
				var rwm string
				var rwMetaBytes []byte
				var rwAt time.Time
				if rwRows.Scan(&rwid, &rwm, &rwMetaBytes, &rwAt) == nil {
					var rwMeta map[string]any
					_ = json.Unmarshal(rwMetaBytes, &rwMeta)
					rwItem := map[string]any{
						"checkpoint_id": rwid,
						"room":          rwm,
						"at":            rwAt.Format(time.RFC3339),
					}
					for k, v := range rwMeta {
						rwItem[k] = v
					}
					rr.PendingRewinds = append(rr.PendingRewinds, rwItem)
				}
			}
			rwRows.Close()

			// Atomically claim open dispatch/handoff/question tasks for each ready agent.
			for _, agent := range normAgents {
				rows, err := tx.Query(ctx, `
					WITH picked AS (
						SELECT id FROM agent_room_messages
						WHERE room = $1
						  AND (LOWER(to_agent) = LOWER($2) OR EXISTS (SELECT 1 FROM unnest(to_agents) ta WHERE LOWER(ta) = LOWER($2)))
						  AND kind IN ('dispatch', 'handoff', 'question')
						  AND status = 'open'
						  AND (target_node = '' OR LOWER(target_node) = LOWER($3))
						  AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
						  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
						ORDER BY created_at ASC
						FOR UPDATE SKIP LOCKED
						LIMIT $4
					)
					UPDATE agent_room_messages m
					SET status = 'claimed', claimed_by_node = $3, claimed_at = NOW(), updated_at = NOW()
					FROM picked
					WHERE m.id = picked.id
					RETURNING m.id, m.from_agent, m.to_agent, m.to_agents, m.kind, m.status, m.document_id, m.body, m.claimed_by_node, m.metadata, m.created_at
				`, room, agent, nid, lim)
				if err != nil {
					return err
				}
				msgs := make([]map[string]any, 0)
				for rows.Next() {
					var id uuid.UUID
					var fromA, toA, kind, status, body, claimedBy string
					var toAs []string
					var docID *uuid.UUID
					var metaBytes []byte
					var ts time.Time
					if rows.Scan(&id, &fromA, &toA, &toAs, &kind, &status, &docID, &body, &claimedBy, &metaBytes, &ts) == nil {
						var metaMap map[string]any
						_ = json.Unmarshal(metaBytes, &metaMap)
						item := map[string]any{
							"id":              id,
							"from_agent":      fromA,
							"to_agent":        toA,
							"kind":            kind,
							"status":          status,
							"claimed_by_node": claimedBy,
							"body":            body,
							"at":              ts.Format(time.RFC3339),
						}
						if len(toAs) > 0 {
							item["to_agents"] = toAs
						}
						if toA == "" && len(toAs) == 0 {
							item["broadcast"] = true
						}
						if sess, ok := metaMap["session"].(string); ok && sess != "" {
							item["session"] = sess
						}
						if st, ok := metaMap["session_title"].(string); ok && st != "" {
							item["session_title"] = st
						}
						if nsid, ok := metaMap["native_session_id"].(string); ok && nsid != "" {
							item["native_session_id"] = nsid
						}
						if aa, ok := metaMap["auto_attach"].(bool); ok && aa {
							item["auto_attach"] = true
						}
						if mdl, ok := metaMap["model"].(string); ok && mdl != "" {
							item["model"] = mdl
						}
						if eff, ok := metaMap["effort"].(string); ok && eff != "" {
							item["effort"] = eff
						}
						if docID != nil {
							item["document_id"] = docID
						}
						msgs = append(msgs, item)
						claimedForSSE = append(claimedForSSE, map[string]any{
							"room":            room,
							"message_id":      id,
							"kind":            kind,
							"status":          "claimed",
							"claimed_by_node": nid,
						})
					}
				}
				rows.Close()
				if err := rows.Err(); err != nil {
					return err
				}
				if len(msgs) > 0 {
					rr.Claims = append(rr.Claims, RelayClaim{Agent: agent, Messages: msgs})
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if s.sse != nil {
		for _, ev := range claimedForSSE {
			evRoom, _ := ev["room"].(string)
			s.broadcastRoomEvent(ctx, pc, evRoom, "war_room.message", ev)
		}
	}
	return map[string]any{
		"ok":      true,
		"node_id": nid,
		"rooms":   roomResults,
	}, nil
}

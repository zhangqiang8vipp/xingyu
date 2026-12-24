package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// conversationSearchTool is the MCP counterpart of the Agent Desk REST search
// (/api/v1/conversations/{id}/messages/search and /api/v1/conversations/messages/search).
// Agents use it to recall earlier decisions/results in a conversation without paging
// the whole thread, either inside one conversation or across every conversation they
// belong to.
func conversationSearchTool() ToolDef {
	return ToolDef{
		Name:    "conversation_search",
		Title:   "搜索会话消息（单会话或全部所属会话）",
		Profile: "reader",
		Toolset: "rooms",
		Description: "Use to find earlier Agent Desk messages by keyword (case-insensitive substring of the body) instead of paging whole threads. " +
			"Pass q (required; at most 200 characters, longer is rejected with 400); optional conversation_id or room narrows to one conversation you belong to, conversation_ids (array of up to 50 conversation UUIDs, only conversations you belong to) narrows an all-conversations search and cannot be combined with conversation_id/room, for_agent scopes to conversations where that agent is a member (conversation membership only), kind filters message kind (chat|handoff|decision|question|status|review|dispatch|result|checkpoint), from_agent filters the message sender handle (case-insensitive, e.g. @claude or claude; human messages have no sender), before=<message_id> pages older matches, limit is 1..50 (default 20). for_agent and from_agent must be an agent handle (optional leading @, <=64 bytes, no whitespace; anything else is rejected with 400 `for_agent must be an agent handle` / `from_agent must be an agent handle`). " +
			"Retracted/compacted messages and deleted conversations are excluded; bodies are truncated to max_body_chars (1..4000, default 480; anything else is rejected with 400; full=true lifts it).",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"q":                map[string]any{"type": "string"},
				"conversation_id":  map[string]any{"type": "string"},
				"room":             map[string]any{"type": "string"},
				"conversation_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"for_agent":        map[string]any{"type": "string"},
				"kind":             map[string]any{"type": "string", "enum": []string{"chat", "handoff", "decision", "question", "status", "review", "dispatch", "result", "checkpoint"}},
				"from_agent":       map[string]any{"type": "string"},
				"limit":            map[string]any{"type": "integer"},
				"before":           map[string]any{"type": "string"},
				"max_body_chars":   map[string]any{"type": "integer"},
				"full":             map[string]any{"type": "boolean"},
			},
			"required": []string{"q"},
		},
	}
}

func conversationSearchEscapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// conversationSearchFilterMax bounds how many conversation ids one conversation_search may filter on.
const conversationSearchFilterMax = 50

// conversationSearchMessageKinds is the set accepted by the optional kind filter of
// conversation_search, aligned with conversation_send/room_post and REST search.
var conversationSearchMessageKinds = map[string]bool{
	"chat": true, "handoff": true, "decision": true, "question": true,
	"status": true, "review": true, "dispatch": true, "result": true, "checkpoint": true,
}

// normalizeConversationSearchFilter trims, drops empty entries, parses UUIDs (nil UUID rejected)
// and de-duplicates the optional conversation_ids scope of conversation_search, preserving
// first-seen order. An empty result means "no filter"; invalid ids or more than 50 distinct ids 400.
func normalizeConversationSearchFilter(in []string) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, 0, len(in))
	seen := make(map[uuid.UUID]bool, len(in))
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		id, err := uuid.Parse(v)
		if err != nil || id == uuid.Nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "conversation_ids entries must be uuids", nil)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) > conversationSearchFilterMax {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "conversation_ids supports at most 50 ids", nil)
	}
	return out, nil
}

// handleConversationSearch mirrors the REST search semantics for MCP callers:
//   - q is a required case-insensitive substring (<=200 runes) matched with ILIKE on body
//   - retracted / compacted messages and soft-deleted conversations are excluded
//   - scoped by conversation_id or room: caller must be an active member (agent via for_agent, else human by EffectiveUserID)
//   - unscoped: searches only conversations where the caller (agent via for_agent, else human) is an active member
//   - results are newest-first keyset paginated with before=<message_id> and next_cursor
func (s *Server) handleConversationSearch(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	if !s.featureEnabled(ctx, pc, "conv_search") {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "feature disabled: conv_search", nil)
	}
	var in struct {
		Q               string   `json:"q"`
		ConversationID  string   `json:"conversation_id"`
		Room            string   `json:"room"`
		ConversationIDs []string `json:"conversation_ids"`
		ForAgent        string   `json:"for_agent"`
		Kind            string   `json:"kind"`
		FromAgent       string   `json:"from_agent"`
		Limit           *int     `json:"limit"`
		Before          string   `json:"before"`
		MaxBodyChars    *int     `json:"max_body_chars"`
		Full            bool     `json:"full"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid arguments", nil)
	}
	query := strings.TrimSpace(in.Q)
	if query == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "q is required", nil)
	}
	if utf8.RuneCountInString(query) > 200 {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "q must be at most 200 characters", nil)
	}
	limit, err := parseMCPLimit(in.Limit, 20, 50)
	if err != nil {
		return nil, err
	}
	maxBody, maxBodyErr := parseMCPRange("max_body_chars", in.MaxBodyChars, 480, 1, 4000)
	if maxBodyErr != nil {
		return nil, maxBodyErr
	}
	if in.Full {
		maxBody = 0
	}
	forAgent, forAgentErr := parseMCPAgentHandle("for_agent", in.ForAgent)
	if forAgentErr != nil {
		return nil, forAgentErr
	}
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind != "" && !conversationSearchMessageKinds[kind] {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "kind must be chat, handoff, decision, question, status, review, dispatch, result, or checkpoint", nil)
	}
	fromAgent, fromAgentErr := parseMCPAgentHandle("from_agent", in.FromAgent)
	if fromAgentErr != nil {
		return nil, fromAgentErr
	}
	before := strings.TrimSpace(in.Before)
	convRaw := strings.TrimSpace(in.ConversationID)
	roomRaw := strings.TrimSpace(in.Room)
	scoped := convRaw != "" || roomRaw != ""
	convFilter, err := normalizeConversationSearchFilter(in.ConversationIDs)
	if err != nil {
		return nil, err
	}
	if len(convFilter) > 0 && scoped {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "conversation_ids cannot be combined with conversation_id or room", nil)
	}

	var convID uuid.UUID
	if convRaw != "" {
		id, err := uuid.Parse(convRaw)
		if err != nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "conversation_id must be a uuid", nil)
		}
		convID = id
	}
	var beforeID uuid.UUID
	if before != "" {
		id, err := uuid.Parse(before)
		if err != nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid before cursor", nil)
		}
		beforeID = id
	}
	if s.appPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}

	humanID := pc.EffectiveUserID().String()
	messages := make([]map[string]any, 0, limit)
	hasMore := false
	nextCursor := ""
	scope := map[string]any{"scope": "all"}
	if scoped {
		scope = map[string]any{}
	}

	queryCols := `m.id, m.conversation_id, COALESCE(NULLIF(m.room, ''), c.id::text), c.title, c.kind,
		m.kind, m.status, m.from_agent, m.to_agent, m.to_agents, m.mentions, m.body, m.target_node, m.claimed_by_node, m.created_at,
		COALESCE(m.metadata->>'reply_to_id', ''), COALESCE(m.metadata->>'model', ''), COALESCE(m.metadata->>'session', '')`

	baseWhere := `m.tenant_id = $1
		AND m.body ILIKE $2 ESCAPE '\'
		AND COALESCE((m.metadata->>'compacted')::boolean, FALSE) = FALSE
		AND COALESCE((m.metadata->>'retracted')::boolean, FALSE) = FALSE`
	pattern := "%" + conversationSearchEscapeLike(query) + "%"

	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var (
			where      string
			memberJoin string
			args       []any
		)
		if scoped {
			var cid uuid.UUID
			// convKind is the conversation's kind (dm/group/room); never name it "kind" here because
			// the outer kind filter would be shadowed and applied as a message-kind predicate.
			var room, title, convKind string
			var err error
			if convID != uuid.Nil {
				err = tx.QueryRow(ctx, `
					SELECT c.id, COALESCE(NULLIF(c.room, ''), c.id::text), c.title, c.kind
					FROM agent_conversations c
					WHERE c.tenant_id = $1 AND c.id = $2 AND c.deleted_at IS NULL
				`, pc.TenantID, convID).Scan(&cid, &room, &title, &convKind)
			} else {
				normRoom := normalizeRoom(roomRaw)
				err = tx.QueryRow(ctx, `
					SELECT c.id, COALESCE(NULLIF(c.room, ''), c.id::text), c.title, c.kind
					FROM agent_conversations c
					WHERE c.tenant_id = $1 AND c.room = $2 AND c.deleted_at IS NULL
				`, pc.TenantID, normRoom).Scan(&cid, &room, &title, &convKind)
			}
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
			}
			if err != nil {
				return err
			}
			var member bool
			if forAgent != "" {
				if err := tx.QueryRow(ctx, `
					SELECT EXISTS(
						SELECT 1 FROM agent_conversation_members
						WHERE tenant_id = $1 AND conversation_id = $2
						  AND member_type = 'agent' AND LOWER(member_id) = $3 AND left_at IS NULL
					)
				`, pc.TenantID, cid, forAgent).Scan(&member); err != nil {
					return err
				}
			} else {
				if err := tx.QueryRow(ctx, `
					SELECT EXISTS(
						SELECT 1 FROM agent_conversation_members
						WHERE tenant_id = $1 AND conversation_id = $2
						  AND member_type = 'human' AND member_id = $3 AND left_at IS NULL
					)
				`, pc.TenantID, cid, humanID).Scan(&member); err != nil {
					return err
				}
			}
			if !member {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
			}
			if room == "" {
				room = cid.String()
			}
			scope = map[string]any{"scope": "conversation", "conversation_id": cid.String(), "room": room, "conversation_title": title, "conversation_kind": convKind}
			where = baseWhere + ` AND m.conversation_id = $3`
			args = []any{pc.TenantID, pattern, cid}
			if kind != "" {
				where += " AND m.kind = $" + strconv.Itoa(len(args)+1)
				args = append(args, kind)
			}
			if fromAgent != "" {
				where += " AND LOWER(m.from_agent) = LOWER($" + strconv.Itoa(len(args)+1) + ")"
				args = append(args, fromAgent)
			}
			if beforeID != uuid.Nil {
				var at time.Time
				err := tx.QueryRow(ctx, `SELECT created_at FROM agent_room_messages WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3`, pc.TenantID, cid, beforeID).Scan(&at)
				if errors.Is(err, pgx.ErrNoRows) {
					return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "before cursor message not found", nil)
				}
				if err != nil {
					return err
				}
				where += " AND (m.created_at, m.id) < ($" + strconv.Itoa(len(args)+1) + ", $" + strconv.Itoa(len(args)+2) + ")"
				args = append(args, at, beforeID)
			}
		} else {
			memberType, identity := "human", humanID
			memberMatch := "mem.member_id = $3"
			if forAgent != "" {
				memberType, identity = "agent", forAgent
				memberMatch = "LOWER(mem.member_id) = $3"
			}
			scope = map[string]any{"scope": "all", "member_type": memberType, "member_id": identity}
			if len(convFilter) > 0 {
				ids := make([]string, 0, len(convFilter))
				for _, id := range convFilter {
					ids = append(ids, id.String())
				}
				scope["conversation_ids"] = ids
			}
			memberJoin = `JOIN agent_conversation_members mem
			  ON mem.conversation_id = c.id AND mem.tenant_id = c.tenant_id`
			where = `m.tenant_id = $1
				AND mem.member_type = $2 AND ` + memberMatch + ` AND mem.left_at IS NULL
				AND m.body ILIKE $4 ESCAPE '\'
				AND COALESCE((m.metadata->>'compacted')::boolean, FALSE) = FALSE
				AND COALESCE((m.metadata->>'retracted')::boolean, FALSE) = FALSE`
			args = []any{pc.TenantID, memberType, identity, pattern}
			if len(convFilter) > 0 {
				where += " AND m.conversation_id = ANY($" + strconv.Itoa(len(args)+1) + "::uuid[])"
				args = append(args, convFilter)
			}
			if kind != "" {
				where += " AND m.kind = $" + strconv.Itoa(len(args)+1)
				args = append(args, kind)
			}
			if fromAgent != "" {
				where += " AND LOWER(m.from_agent) = LOWER($" + strconv.Itoa(len(args)+1) + ")"
				args = append(args, fromAgent)
			}
			if beforeID != uuid.Nil {
				var at time.Time
				err := tx.QueryRow(ctx, `SELECT created_at FROM agent_room_messages WHERE tenant_id = $1 AND id = $2`, pc.TenantID, beforeID).Scan(&at)
				if errors.Is(err, pgx.ErrNoRows) {
					return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "before cursor message not found", nil)
				}
				if err != nil {
					return err
				}
				where += " AND (m.created_at, m.id) < ($" + strconv.Itoa(len(args)+1) + ", $" + strconv.Itoa(len(args)+2) + ")"
				args = append(args, at, beforeID)
			}
		}
		args = append(args, limit+1)
		sqlText := `SELECT ` + queryCols + `
			FROM agent_room_messages m
			JOIN agent_conversations c ON c.id = m.conversation_id AND c.tenant_id = m.tenant_id AND c.deleted_at IS NULL
			` + memberJoin + `
			WHERE ` + where + `
			ORDER BY m.created_at DESC, m.id DESC
			LIMIT $` + strconv.Itoa(len(args))
		rows, err := tx.Query(ctx, sqlText, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				id, cid                                        uuid.UUID
				room, title, convKind, kind, status, fromAgent string
				toAgent, body, targetNode, claimedBy           string
				replyTo, model, session                        string
				toAgents, mentions                             []string
				at                                             time.Time
			)
			if err := rows.Scan(&id, &cid, &room, &title, &convKind,
				&kind, &status, &fromAgent, &toAgent, &toAgents, &mentions, &body, &targetNode, &claimedBy, &at,
				&replyTo, &model, &session); err != nil {
				return err
			}
			bodyOut := body
			truncated := false
			if maxBody > 0 && len([]rune(body)) > maxBody {
				bodyOut = truncateRunes(body, maxBody)
				truncated = true
			}
			item := map[string]any{
				"id":                 id,
				"message_id":         id,
				"conversation_id":    cid,
				"room":               room,
				"conversation_title": title,
				"conversation_kind":  convKind,
				"kind":               kind,
				"status":             status,
				"from_agent":         fromAgent,
				"body":               bodyOut,
				"at":                 at.Format(time.RFC3339),
			}
			if truncated {
				item["truncated"] = true
			}
			if toAgent != "" {
				item["to_agent"] = toAgent
			}
			if len(toAgents) > 0 {
				item["to_agents"] = toAgents
			}
			if toAgent == "" && len(toAgents) == 0 {
				item["broadcast"] = true
			}
			if len(mentions) > 0 {
				item["mentions"] = mentions
			}
			if targetNode != "" {
				item["target_node"] = targetNode
			}
			if claimedBy != "" {
				item["claimed_by_node"] = claimedBy
			}
			if replyTo != "" {
				item["reply_to_id"] = replyTo
			}
			if model != "" {
				item["model"] = model
			}
			if session != "" {
				item["session"] = session
			}
			messages = append(messages, item)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(messages) > limit {
			hasMore = true
			messages = messages[:limit]
		}
		if len(messages) > 0 {
			if lastID, ok := messages[len(messages)-1]["id"].(uuid.UUID); ok {
				nextCursor = lastID.String()
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	out := map[string]any{
		"q":           query,
		"messages":    messages,
		"total":       len(messages),
		"limit":       limit,
		"has_more":    hasMore,
		"next_cursor": nextCursor,
		"hint":        "Results are newest first; optional kind/from_agent filter message kind and sender; pass before=next_cursor for older matches. Use conversation_read for full thread context.",
	}
	for k, v := range scope {
		out[k] = v
	}
	if forAgent != "" && scoped {
		out["for_agent"] = forAgent
	}
	if kind != "" {
		out["kind"] = kind
	}
	if fromAgent != "" {
		out["from_agent"] = fromAgent
	}
	return out, nil
}

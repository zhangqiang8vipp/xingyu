package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// 工作台只读取渲染时间线所需的元数据，不暴露原生会话 ID，亦不认领或压缩任务。
type roomEvent struct {
	ID           uuid.UUID `json:"id"`
	Room         string    `json:"room"`
	Kind         string    `json:"kind"`
	Status       string    `json:"status"`
	From         string    `json:"from_agent"`
	To           string    `json:"to_agent,omitempty"`
	ToAgents     []string  `json:"to_agents,omitempty"`
	Broadcast    bool      `json:"broadcast,omitempty"`
	Body         string    `json:"body"`
	Node         string    `json:"target_node,omitempty"`
	ClaimedBy    string    `json:"claimed_by_node,omitempty"`
	At           time.Time `json:"at"`
	Session      *string   `json:"session,omitempty"`
	Title        *string   `json:"session_title,omitempty"`
	Model        *string   `json:"model,omitempty"`
	Effort       *string   `json:"effort,omitempty"`
	ReplyTo      *string   `json:"reply_to_id,omitempty"`
	Commit       *string   `json:"git_commit,omitempty"`
	SnapshotSHA  *string   `json:"snapshot_sha,omitempty"`
	Retracted    bool      `json:"retracted,omitempty"`
	RetractBatch *string   `json:"retract_batch_id,omitempty"`
	RetractMode  *string   `json:"retract_mode,omitempty"`
	RewindEvent  bool      `json:"rewind_event,omitempty"`
}

func roomUserReaderKey(pc *domain.PrincipalContext) string {
	return "user:" + pc.EffectiveUserID().String()
}

// parseWarRoomLimit parses the optional limit query value of the war-room activity and room
// list endpoints strictly: empty falls back to 50; any explicit value must be a base-10
// integer between 1 and 100, otherwise 400 limit must be between 1 and 100.
func parseWarRoomLimit(raw string) (int, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return 50, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 100 {
		return 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "limit must be between 1 and 100", nil)
	}
	return n, nil
}

// roomKeyMaxBytes bounds room keys accepted from query strings on REST room / war-room read
// endpoints; existing room keys are short (slugs or conversation UUIDs), so 128 bytes is generous.
const roomKeyMaxBytes = 128

// parseRoomQueryParam trims a room query parameter and rejects overly long values with 400
// before any DB access.
func parseRoomQueryParam(raw string) (string, error) {
	room := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(raw), "#"))
	if len(room) > roomKeyMaxBytes {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "room must be at most 128 bytes", nil)
	}
	return room, nil
}

// validateRoomJSONBody applies the 128-byte room cap to the optional top-level string "room"
// member of a raw JSON request body (used by POST /war-room/rewind and POST /war-room/stream
// before the body reaches the MCP room methods). Missing, blank, non-string or malformed rooms
// are left for the downstream decoder to reject as it already did.
func validateRoomJSONBody(raw json.RawMessage) error {
	var probe struct {
		Room json.RawMessage `json:"room"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil || len(probe.Room) == 0 {
		return nil
	}
	var room string
	if err := json.Unmarshal(probe.Room, &room); err != nil {
		return nil
	}
	_, err := parseRoomQueryParam(room)
	return err
}

// roomListLooseScanSQL lists the distinct room names in a tenant without walking
// every message index entry: each recursive step asks the (tenant_id, room)
// portion of idx_agent_room_msg_room_created for the smallest room greater than
// the previous one, so the work scales with the number of rooms, not messages.
const roomListLooseScanSQL = `
	WITH RECURSIVE room_list AS (
		SELECT MIN(room) AS room
		FROM agent_room_messages
		WHERE tenant_id = $1
		UNION ALL
		SELECT (
			SELECT MIN(m.room)
			FROM agent_room_messages m
			WHERE m.tenant_id = $1 AND m.room > room_list.room
		)
		FROM room_list
		WHERE room_list.room IS NOT NULL
	)
	SELECT COALESCE(ARRAY(SELECT room FROM room_list WHERE room IS NOT NULL ORDER BY room), ARRAY[]::text[])
`

// roomActivity 汇总已离线项目和在线项目的近期动态。读路径与 MCP 的单房间领取操作分离。
// 支持 before=<message id> 向更早消息游标分页，并返回当前用户每个房间的阅读游标与未读数。
func (r *Router) roomActivity(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if pc.TenantID == uuid.Nil || !pc.HasScope("knowledge:read") || pc.AllowedSpaceIDs != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "tenant-wide read access required", nil))
		return
	}
	room, roomErr := parseRoomQueryParam(req.URL.Query().Get("room"))
	if roomErr != nil {
		domain.WriteError(w, pc.RequestID, roomErr)
		return
	}
	before := strings.TrimSpace(req.URL.Query().Get("before"))
	limit, err := parseWarRoomLimit(req.URL.Query().Get("limit"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	rooms := make([]string, 0)
	messages := make([]roomEvent, 0)
	readState := map[string]map[string]any{}
	unread := map[string]int{}
	unreadDirected := map[string]int{}
	hasMore := false
	nextCursor := ""
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(req.Context(), roomListLooseScanSQL, pc.TenantID).Scan(&rooms); err != nil {
			return err
		}
		where := []string{
			"tenant_id = $1",
			"($2 = '' OR room = $2)",
			"metadata->>'compacted' IS DISTINCT FROM 'true'",
		}
		params := []any{pc.TenantID, room}
		if before != "" {
			parsed, err := uuid.Parse(before)
			if err != nil {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid before cursor", nil)
			}
			var cursorAt time.Time
			var cursorID uuid.UUID
			if err := tx.QueryRow(req.Context(), `SELECT created_at, id FROM agent_room_messages WHERE tenant_id=$1 AND id=$2`, pc.TenantID, parsed).Scan(&cursorAt, &cursorID); err != nil {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "before cursor message not found", nil)
			}
			where = append(where, "(created_at, id) < ($3, $4)")
			params = append(params, cursorAt, cursorID)
		}
		params = append(params, limit+1)
		rows, err := tx.Query(req.Context(), fmt.Sprintf(`
			SELECT id, room, kind, status, from_agent, to_agent, to_agents, body, target_node, claimed_by_node, created_at,
				metadata->>'session', metadata->>'session_title', metadata->>'model', metadata->>'effort', metadata->>'reply_to_id', metadata->>'git_commit',
				metadata->>'snapshot_sha', COALESCE((metadata->>'retracted')::boolean, FALSE), metadata->>'retract_batch_id', metadata->>'retract_mode',
				COALESCE((metadata->>'rewind_event')::boolean, FALSE)
			FROM agent_room_messages
			WHERE %s
			ORDER BY created_at DESC, id DESC LIMIT $%d
		`, strings.Join(where, " AND "), len(params)), params...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var msg roomEvent
			if err := rows.Scan(&msg.ID, &msg.Room, &msg.Kind, &msg.Status, &msg.From, &msg.To, &msg.ToAgents, &msg.Body, &msg.Node, &msg.ClaimedBy,
				&msg.At, &msg.Session, &msg.Title, &msg.Model, &msg.Effort, &msg.ReplyTo, &msg.Commit,
				&msg.SnapshotSHA, &msg.Retracted, &msg.RetractBatch, &msg.RetractMode, &msg.RewindEvent); err != nil {
				return err
			}
			if msg.To == "" && len(msg.ToAgents) == 0 {
				msg.Broadcast = true
			}
			messages = append(messages, msg)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(messages) > limit {
			hasMore = true
			messages = messages[:limit]
		}
		if len(messages) > 0 {
			nextCursor = messages[len(messages)-1].ID.String()
		}

		reader := roomUserReaderKey(pc)
		rsRows, err := tx.Query(req.Context(), `
			SELECT room, last_read_at, last_read_id FROM agent_room_read_state
			WHERE tenant_id = $1 AND reader = $2 AND ($3 = '' OR room = $3)
		`, pc.TenantID, reader, room)
		if err != nil {
			return err
		}
		for rsRows.Next() {
			var rm string
			var at time.Time
			var id *uuid.UUID
			if rsRows.Scan(&rm, &at, &id) == nil {
				entry := map[string]any{"last_read_at": at.Format(time.RFC3339)}
				if id != nil {
					entry["last_read_id"] = id.String()
				}
				readState[rm] = entry
			}
		}
		rsRows.Close()

		var displayName, handle string
		_ = tx.QueryRow(req.Context(), `SELECT display_name, COALESCE(handle, '') FROM principals WHERE id = $1`, pc.EffectiveUserID()).Scan(&displayName, &handle)
		uRows, err := tx.Query(req.Context(), `
			SELECT m.room, COUNT(*) AS cnt,
			       COUNT(*) FILTER (
			         WHERE m.assignee_principal_id = $2
			            OR (m.to_agent <> '' AND (LOWER(m.to_agent) = LOWER($3) OR LOWER(m.to_agent) = LOWER($4) OR LOWER(m.to_agent) = LOWER('@' || $4) OR EXISTS (SELECT 1 FROM unnest(m.to_agents) ta WHERE LOWER(ta) = LOWER($3) OR LOWER(ta) = LOWER($4) OR LOWER(ta) = LOWER('@' || $4))))
			       ) AS directed
			FROM agent_room_messages m
			LEFT JOIN agent_room_read_state rs
			  ON rs.tenant_id = m.tenant_id AND rs.room = m.room AND rs.reader = $5
			WHERE m.tenant_id = $1
			  AND COALESCE((m.metadata->>'compacted')::boolean, FALSE) = FALSE
			  AND COALESCE((m.metadata->>'retracted')::boolean, FALSE) = FALSE
			  AND ($6 = '' OR m.room = $6)
			  AND (rs.last_read_at IS NULL OR (m.created_at, m.id) > (rs.last_read_at, rs.last_read_id))
			GROUP BY m.room
		`, pc.TenantID, pc.EffectiveUserID(), displayName, handle, reader, room)
		if err == nil {
			for uRows.Next() {
				var rm string
				var cnt, directed int
				if uRows.Scan(&rm, &cnt, &directed) == nil {
					unread[rm] = cnt
					unreadDirected[rm] = directed
				}
			}
			uRows.Close()
		}
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"rooms": rooms, "messages": messages, "can_post": pc.HasProfile("writer"),
		"has_more": hasMore, "next_cursor": nextCursor,
		"read_state": readState, "unread": unread, "unread_directed": unreadDirected,
	})
}

// roomMarkRead 把当前用户在某个房间的阅读游标推进到指定消息（缺省为最新一条可见消息）。
func (r *Router) roomMarkRead(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if pc.TenantID == uuid.Nil || !pc.HasScope("knowledge:read") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "knowledge:read scope required", nil))
		return
	}
	var in struct {
		Room      string `json:"room"`
		MessageID string `json:"message_id"`
	}
	if err := decodeRequiredJSONBody(req.Body, 16*1024, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	room, roomErr := parseRoomQueryParam(in.Room)
	if roomErr != nil {
		domain.WriteError(w, pc.RequestID, roomErr)
		return
	}
	if room == "" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "room is required", nil))
		return
	}
	reader := roomUserReaderKey(pc)
	var readAt time.Time
	var readID uuid.UUID
	var convID uuid.UUID
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		if strings.TrimSpace(in.MessageID) != "" {
			parsed, err := uuid.Parse(strings.TrimSpace(in.MessageID))
			if err != nil {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid message_id", nil)
			}
			if err := tx.QueryRow(req.Context(), `SELECT created_at, id FROM agent_room_messages WHERE tenant_id=$1 AND room=$2 AND id=$3`, pc.TenantID, room, parsed).Scan(&readAt, &readID); err != nil {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "message not found in room", nil)
			}
		} else {
			if err := tx.QueryRow(req.Context(), `
				SELECT created_at, id FROM agent_room_messages
				WHERE tenant_id=$1 AND room=$2
				  AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
				  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
				ORDER BY created_at DESC, id DESC LIMIT 1
			`, pc.TenantID, room).Scan(&readAt, &readID); err != nil {
				return nil
			}
		}
		_, err := tx.Exec(req.Context(), `
			INSERT INTO agent_room_read_state (tenant_id, room, reader, last_read_at, last_read_id)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (tenant_id, room, reader) DO UPDATE
			SET last_read_at = EXCLUDED.last_read_at, last_read_id = EXCLUDED.last_read_id, updated_at = NOW()
			WHERE EXCLUDED.last_read_at >= agent_room_read_state.last_read_at
		`, pc.TenantID, room, reader, readAt, readID)
		if err != nil {
			return err
		}
		// The legacy war-room reader shares agent_room_read_state with Agent Desk, so a room key
		// backed by a conversation must announce the same conversation.read sync event.
		_ = tx.QueryRow(req.Context(), `
			SELECT id FROM agent_conversations
			WHERE tenant_id = $1 AND COALESCE(NULLIF(room, ''), id::text) = $2 AND deleted_at IS NULL
			LIMIT 1
		`, pc.TenantID, room).Scan(&convID)
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	res := map[string]any{"ok": true, "room": room, "reader": reader}
	if readID != uuid.Nil {
		res["last_read_at"] = readAt.Format(time.RFC3339)
		res["last_read_id"] = readID.String()
		if r.svc.SSE != nil {
			if recipients := selfRecipients(pc); recipients != nil {
				if payload := conversationReadPayload(convID, room, reader, readID, readAt, 0, "war-room"); payload != nil {
					r.svc.SSE.BroadcastScoped(pc.TenantID, "conversation.read", payload, recipients)
				}
			}
		}
	}
	domain.WriteJSON(w, http.StatusOK, res)
}

// roomList 返回服务端游标分页的房间摘要，避免大租户一次性拉全量房间。
func (r *Router) roomList(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if pc.TenantID == uuid.Nil || !pc.HasScope("knowledge:read") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "knowledge:read scope required", nil))
		return
	}
	cursor := strings.TrimSpace(req.URL.Query().Get("cursor"))
	if cursor == "" {
		cursor = strings.TrimSpace(req.URL.Query().Get("after"))
	}
	if len(cursor) > roomKeyMaxBytes {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil))
		return
	}
	limit, err := parseWarRoomLimit(req.URL.Query().Get("limit"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	statusFilter := strings.ToLower(strings.TrimSpace(req.URL.Query().Get("status")))
	if statusFilter != "" && statusFilter != "active" && statusFilter != "closed" && statusFilter != "archived" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "status must be active, closed, or archived", nil))
		return
	}
	forAgent := ""
	if rawFor := strings.TrimSpace(req.URL.Query().Get("for_agent")); rawFor != "" {
		h := strings.ToLower(strings.TrimPrefix(rawFor, "@"))
		if h == "" || len(h) > 64 || strings.IndexFunc(h, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r < 0x20 || r == 0x7f }) >= 0 {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "for_agent must be an agent handle", nil))
			return
		}
		forAgent = h
	}
	type roomSummary struct {
		Room           string   `json:"room"`
		Status         string   `json:"status"`
		LastAt         string   `json:"last_at"`
		Messages       int      `json:"messages"`
		OpenBlockers   int      `json:"open_blockers"`
		ForAgentUnread *int     `json:"for_agent_unread,omitempty"`
		LastMessage    string   `json:"last_message,omitempty"`
		LastFrom       string   `json:"last_from,omitempty"`
		Participants   []string `json:"participants,omitempty"`
		NextAfter      string   `json:"-"`
	}
	items := make([]roomSummary, 0)
	hasMore := false
	nextCursor := ""
	orderSQL := "ORDER BY MAX(m.created_at) DESC, m.room ASC"
	if cursor != "" {
		orderSQL = "ORDER BY m.room ASC"
	}
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(req.Context(), fmt.Sprintf(`
			SELECT m.room,
			       COALESCE(rs.status, 'active') AS room_status,
			       MAX(m.created_at),
			       COUNT(*)::int,
			       COUNT(*) FILTER (
			           WHERE m.kind IN ('dispatch', 'handoff', 'question', 'review')
			             AND m.status IN ('open', 'claimed')
			             AND COALESCE((m.metadata->>'compacted')::boolean, FALSE) = FALSE
			             AND COALESCE((m.metadata->>'retracted')::boolean, FALSE) = FALSE
			       )::int AS open_blockers,
			       CASE WHEN $4 = '' THEN NULL ELSE (
			           SELECT COUNT(*)::int
			           FROM agent_room_messages um
			           WHERE um.tenant_id = $1 AND um.room = m.room
			             AND LOWER(um.from_agent) <> $4
			             AND (
			                 EXISTS (SELECT 1 FROM unnest(um.to_agents) ta WHERE LOWER(ta) = $4)
			                 OR EXISTS (SELECT 1 FROM unnest(um.mentions) mn WHERE LOWER(mn) = $4)
			                 OR LOWER(um.to_agent) = $4
			             )
			             AND um.kind <> 'close'
			             AND COALESCE((um.metadata->>'compacted')::boolean, FALSE) = FALSE
			             AND COALESCE((um.metadata->>'retracted')::boolean, FALSE) = FALSE
			             AND NOT EXISTS (
			                 SELECT 1 FROM agent_room_read_state rd
			                 WHERE rd.tenant_id = $1 AND rd.room = m.room
			                   AND rd.reader IN ('agent:' || $4, 'reader:' || $4)
			                   AND (
			                       (rd.last_read_id IS NOT NULL AND (um.created_at, um.id) <= (rd.last_read_at, rd.last_read_id))
			                       OR (rd.last_read_id IS NULL AND um.created_at <= rd.last_read_at)
			                   )
			             )
			       ) END AS for_agent_unread,
			       COALESCE((
			           SELECT lm.body FROM agent_room_messages lm
			           WHERE lm.tenant_id = $1 AND lm.room = m.room
			             AND COALESCE((lm.metadata->>'compacted')::boolean, FALSE) = FALSE
			             AND COALESCE((lm.metadata->>'retracted')::boolean, FALSE) = FALSE
			           ORDER BY lm.created_at DESC, lm.id DESC LIMIT 1
			       ), ''),
			       COALESCE((
			           SELECT lm.from_agent FROM agent_room_messages lm
			           WHERE lm.tenant_id = $1 AND lm.room = m.room
			             AND COALESCE((lm.metadata->>'compacted')::boolean, FALSE) = FALSE
			             AND COALESCE((lm.metadata->>'retracted')::boolean, FALSE) = FALSE
			           ORDER BY lm.created_at DESC, lm.id DESC LIMIT 1
			       ), ''),
			       COALESCE((
			           SELECT ARRAY(
			               SELECT DISTINCT p FROM (
			                   SELECT NULLIF(TRIM(pm.from_agent), '') AS p
			                   FROM agent_room_messages pm
			                   WHERE pm.tenant_id = $1 AND pm.room = m.room
			                     AND COALESCE((pm.metadata->>'retracted')::boolean, FALSE) = FALSE
			                   UNION
			                   SELECT NULLIF(TRIM(LEADING '@' FROM TRIM(ta)), '') AS p
			                   FROM agent_room_messages pm, unnest(pm.to_agents) ta
			                   WHERE pm.tenant_id = $1 AND pm.room = m.room
			                     AND COALESCE((pm.metadata->>'retracted')::boolean, FALSE) = FALSE
			               ) sub
			               WHERE p IS NOT NULL
			                 AND LOWER(p) NOT IN ('human', 'system', 'orchestrator', 'xingyu-compactor', 'xingyu-engine', 'agent')
			               ORDER BY p ASC
			               LIMIT 32
			           )
			       ), ARRAY[]::text[])
			FROM agent_room_messages m
			LEFT JOIN agent_room_state rs ON rs.tenant_id = m.tenant_id AND rs.room = m.room
			WHERE m.tenant_id = $1
			  AND ($2 = '' OR m.room > $2)
			  AND ($5 = '' OR COALESCE(rs.status, 'active') = $5)
			GROUP BY m.room, rs.status
			%s
			LIMIT $3
		`, orderSQL), pc.TenantID, cursor, limit+1, forAgent, statusFilter)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item roomSummary
			var lastAt time.Time
			if err := rows.Scan(&item.Room, &item.Status, &lastAt, &item.Messages, &item.OpenBlockers, &item.ForAgentUnread, &item.LastMessage, &item.LastFrom, &item.Participants); err != nil {
				return err
			}
			item.LastAt = lastAt.UTC().Format(time.RFC3339Nano)
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(items) > limit {
			hasMore = true
			items = items[:limit]
			nextCursor = items[limit-1].Room
		}
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"rooms": items, "has_more": hasMore, "next_cursor": nextCursor,
	})
}

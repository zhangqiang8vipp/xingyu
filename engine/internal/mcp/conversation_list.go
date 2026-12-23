package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// conversationListInput is the normalized argument set for conversation_list.
type conversationListInput struct {
	ForAgent  string
	Kind      string
	ProjectID string
	Query     string
	Pinned    string
	Cursor    string
	Limit     int
}

// parseConversationListArgs validates and normalizes conversation_list arguments before any
// database access, so bad input yields deterministic 400 errors even without a pool.
// Filters and the keyset cursor mirror REST GET /api/v1/conversations (kind, project_id, q,
// pinned, cursor) so the same cursor works on both surfaces.
func parseConversationListArgs(raw json.RawMessage) (conversationListInput, error) {
	var in struct {
		ForAgent  string `json:"for_agent"`
		Kind      string `json:"kind"`
		ProjectID string `json:"project_id"`
		Q         string `json:"q"`
		Pinned    any    `json:"pinned"`
		Cursor    string `json:"cursor"`
		Limit     int    `json:"limit"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return conversationListInput{}, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid arguments", nil)
	}
	out := conversationListInput{
		ForAgent:  strings.ToLower(strings.TrimPrefix(strings.TrimSpace(in.ForAgent), "@")),
		Kind:      strings.ToLower(strings.TrimSpace(in.Kind)),
		ProjectID: strings.TrimSpace(in.ProjectID),
		Query:     strings.TrimSpace(in.Q),
		Cursor:    strings.TrimSpace(in.Cursor),
		Limit:     in.Limit,
	}
	switch v := in.Pinned.(type) {
	case nil:
	case bool:
		if v {
			out.Pinned = "true"
		} else {
			out.Pinned = "false"
		}
	case string:
		out.Pinned = strings.ToLower(strings.TrimSpace(v))
	default:
		return out, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "pinned must be true or false", nil)
	}
	switch out.Kind {
	case "", "dm", "group", "room":
	default:
		return out, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "kind must be dm, group, or room", nil)
	}
	switch out.Pinned {
	case "", "true", "false", "1", "0":
	default:
		return out, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "pinned must be true or false", nil)
	}
	if out.Cursor != "" {
		if _, _, _, ok := decodeConversationListCursor(out.Cursor); !ok {
			return out, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil)
		}
	}
	if out.Limit <= 0 {
		out.Limit = 30
	} else if out.Limit > 100 {
		out.Limit = 100
	}
	return out, nil
}

// encodeConversationListCursor produces the same opaque v2 keyset cursor as REST
// GET /api/v1/conversations: base64url("v2|<pinned 0/1>|<RFC3339Nano updated_at>|<uuid>").
func encodeConversationListCursor(pinned bool, at time.Time, id uuid.UUID) string {
	flag := "0"
	if pinned {
		flag = "1"
	}
	return base64.RawURLEncoding.EncodeToString([]byte("v2|" + flag + "|" + at.UTC().Format(time.RFC3339Nano) + "|" + id.String()))
}

// decodeConversationListCursor accepts the v2 cursor above and the legacy v1 form
// ("<RFC3339Nano>|<uuid>", unpinned), matching REST so cursors interoperate.
func decodeConversationListCursor(raw string) (bool, time.Time, uuid.UUID, bool) {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		return false, time.Time{}, uuid.Nil, false
	}
	text := string(b)
	pinned := false
	if strings.HasPrefix(text, "v2|") {
		rest := strings.TrimPrefix(text, "v2|")
		flag, tail, ok := strings.Cut(rest, "|")
		if !ok || (flag != "0" && flag != "1") {
			return false, time.Time{}, uuid.Nil, false
		}
		pinned = flag == "1"
		text = tail
	}
	ts, idPart, ok := strings.Cut(text, "|")
	if !ok {
		return false, time.Time{}, uuid.Nil, false
	}
	at, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return false, time.Time{}, uuid.Nil, false
	}
	id, err := uuid.Parse(idPart)
	if err != nil {
		return false, time.Time{}, uuid.Nil, false
	}
	return pinned, at, id, true
}

// buildConversationListQuery returns the keyset query, bound args and the read-cursor reader key.
// With for_agent set, visibility is active agent membership and unread uses reader
// "agent:<handle>" (same cursor key as conversation_read). Without it, visibility is active
// human membership of the calling principal and unread uses reader "user:<uid>" (same as REST
// GET /api/v1/conversations), so private conversations never leak to non-members.
func buildConversationListQuery(tenantID, userID uuid.UUID, in conversationListInput) (string, []any) {
	reader := "user:" + userID.String()
	memberType, memberID := "human", userID.String()
	// Human unread mirrors REST (every non-compacted, non-retracted message after the cursor).
	// Agent unread narrows to messages addressed to the agent or broadcasts, matching
	// handleRoomRead's for_agent filter so list unread agrees with conversation_read.
	unreadAddressFilter := ""
	if in.ForAgent != "" {
		reader = "agent:" + in.ForAgent
		memberType, memberID = "agent", in.ForAgent
		unreadAddressFilter = `
		             AND (LOWER(msg.to_agent) = LOWER($3) OR msg.to_agent = '' OR EXISTS (SELECT 1 FROM unnest(msg.to_agents) ta WHERE LOWER(ta) = LOWER($3)))`
	}
	args := []any{tenantID, memberType, memberID, in.Kind, in.ProjectID, in.Query, in.Pinned, reader}
	where := `c.tenant_id = $1 AND c.deleted_at IS NULL
		AND ($4 = '' OR c.kind = $4)
		AND ($5 = '' OR c.project_id::text = $5)
		AND ($6 = '' OR c.title ILIKE '%' || $6 || '%')
		AND ($7 = '' OR mem.pinned = ($7 IN ('true', '1')))`
	if in.Cursor != "" {
		pinned, at, id, _ := decodeConversationListCursor(in.Cursor)
		where += fmt.Sprintf(" AND (mem.pinned, c.updated_at, c.id) < ($%d, $%d, $%d)", len(args)+1, len(args)+2, len(args)+3)
		args = append(args, pinned, at, id)
	}
	args = append(args, in.Limit+1)
	query := fmt.Sprintf(`
		SELECT c.id, c.kind, COALESCE(NULLIF(c.room, ''), c.id::text), c.title, COALESCE(c.project_id::text, ''),
		       c.updated_at, COALESCE(c.metadata->>'model', ''),
		       (SELECT COUNT(*) FROM agent_room_messages m WHERE m.tenant_id = c.tenant_id AND m.conversation_id = c.id),
		       COALESCE(lm.body, ''), COALESCE(lm.from_agent, ''), COALESCE(lm.created_at::text, ''),
		       COALESCE((
		           SELECT COUNT(*) FROM agent_room_messages msg
		           LEFT JOIN agent_room_read_state rs
		             ON rs.tenant_id = msg.tenant_id
		            AND rs.room = COALESCE(NULLIF(c.room, ''), c.id::text)
		            AND rs.reader = $8
		           WHERE msg.conversation_id = c.id
		             AND COALESCE((msg.metadata->>'compacted')::boolean, FALSE) = FALSE
		             AND COALESCE((msg.metadata->>'retracted')::boolean, FALSE) = FALSE%s
		             AND (rs.last_read_at IS NULL OR (msg.created_at, msg.id) > (rs.last_read_at, rs.last_read_id))
		       ), 0),
		       mem.pinned, COALESCE(NULLIF(mem.role, ''), 'member')
		FROM agent_conversations c
		JOIN agent_conversation_members mem
		  ON mem.conversation_id = c.id AND mem.tenant_id = c.tenant_id
		 AND mem.member_type = $2 AND LOWER(mem.member_id) = LOWER($3) AND mem.left_at IS NULL
		LEFT JOIN LATERAL (
		    SELECT body, from_agent, created_at FROM agent_room_messages
		    WHERE tenant_id = c.tenant_id AND conversation_id = c.id
		      AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
		    ORDER BY created_at DESC, id DESC LIMIT 1
		) lm ON TRUE
		WHERE %s
		ORDER BY mem.pinned DESC, c.updated_at DESC, c.id DESC
		LIMIT $%d
	`, unreadAddressFilter, where, len(args))
	return query, args
}

type conversationListRow struct {
	id        uuid.UUID
	kind      string
	room      string
	title     string
	projectID string
	updatedAt time.Time
	model     string
	msgCount  int
	lastBody  string
	lastFrom  string
	lastAt    string
	unread    int
	pinned    bool
	role      string
}

// handleConversationList lists DM/group/room conversations visible to the calling human or to
// an agent (for_agent = handle). It mirrors REST GET /api/v1/conversations filters, pinned-first
// keyset ordering and per-conversation unread counts so agents can discover conversations
// without scanning unrelated rooms and without seeing conversations they do not belong to.
func (s *Server) handleConversationList(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	in, err := parseConversationListArgs(raw)
	if err != nil {
		return nil, err
	}
	if s.appPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	var userID uuid.UUID
	var tenantID uuid.UUID
	if pc != nil {
		userID = pc.EffectiveUserID()
		tenantID = pc.TenantID
	}
	query, args := buildConversationListQuery(tenantID, userID, in)
	rowsOut := make([]conversationListRow, 0)
	err = s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r conversationListRow
			if err := rows.Scan(&r.id, &r.kind, &r.room, &r.title, &r.projectID, &r.updatedAt, &r.model,
				&r.msgCount, &r.lastBody, &r.lastFrom, &r.lastAt, &r.unread, &r.pinned, &r.role); err != nil {
				return err
			}
			rowsOut = append(rowsOut, r)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	hasMore := false
	nextCursor := ""
	if len(rowsOut) > in.Limit {
		hasMore = true
		rowsOut = rowsOut[:in.Limit]
		last := rowsOut[len(rowsOut)-1]
		nextCursor = encodeConversationListCursor(last.pinned, last.updatedAt, last.id)
	}
	items := make([]map[string]any, 0, len(rowsOut))
	for _, r := range rowsOut {
		item := map[string]any{
			"conversation_id": r.id.String(), "kind": r.kind, "room": r.room, "title": r.title,
			"project_id": r.projectID, "message_count": r.msgCount, "updated_at": r.updatedAt.UTC().Format(time.RFC3339Nano),
			"unread": r.unread, "pinned": r.pinned, "my_role": r.role,
			"last_message": r.lastBody, "last_from": r.lastFrom, "last_at": r.lastAt,
		}
		if r.model != "" {
			item["model"] = r.model
		}
		items = append(items, item)
	}
	return map[string]any{
		"conversations": items, "total": len(items), "count": len(items),
		"has_more": hasMore, "next_cursor": nextCursor,
		"hint": "Pass conversation_id (or room) to conversation_read; it only returns messages addressed to for_agent plus broadcasts and unread increments.",
	}, nil
}

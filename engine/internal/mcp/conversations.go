package mcp

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// featureEnabled resolves a feature flag for a principal: process snapshot < tenant override < user override.
func (s *Server) featureEnabled(ctx context.Context, pc *domain.PrincipalContext, name string) bool {
	on := true
	if s.features != nil {
		on = s.features[name]
	}
	if pc == nil || s.appPool == nil {
		return on
	}
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT enabled
			FROM feature_flag_overrides
			WHERE tenant_id = $1
			  AND feature = $2
			  AND ((subject_type = 'tenant' AND subject_id = $1) OR (subject_type = 'user' AND subject_id = $3))
			ORDER BY CASE WHEN subject_type = 'tenant' THEN 0 ELSE 1 END
		`, pc.TenantID, name, pc.EffectiveUserID())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var enabled bool
			if err := rows.Scan(&enabled); err != nil {
				return err
			}
			on = enabled
		}
		return rows.Err()
	})
	if err != nil {
		slog.Warn("mcp feature override lookup failed; using snapshot", "feature", name, "error", err)
	}
	return on
}

// resolveConversationRoom maps a conversation id (or explicit room) to its War Room key.
// Conversations are backed by agent_room_messages scoped with conversation_id and always
// carry a room key, so the existing room_read/room_post semantics stay the single source of truth.
func (s *Server) resolveConversationRoom(ctx context.Context, pc *domain.PrincipalContext, conversationID, room string) (string, uuid.UUID, error) {
	room = strings.TrimSpace(room)
	conversationID = strings.TrimSpace(conversationID)
	if room != "" && conversationID == "" {
		return normalizeRoom(room), uuid.Nil, nil
	}
	id, err := uuid.Parse(conversationID)
	if err != nil {
		return "", uuid.Nil, domain.NewError(400, domain.ErrBadRequest, "conversation_id must be a uuid (or pass room)", nil)
	}
	if s.appPool == nil {
		return "", uuid.Nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	var resolved string
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT COALESCE(room, id::text) FROM agent_conversations WHERE tenant_id=$1 AND id=$2 AND deleted_at IS NULL`, pc.TenantID, id).Scan(&resolved)
	})
	if err != nil {
		return "", uuid.Nil, domain.NewError(404, domain.ErrNotFound, "conversation not found", nil)
	}
	if resolved == "" {
		resolved = id.String()
	}
	return normalizeRoom(resolved), id, nil
}

// conversationRecipientIDsTx returns the active human members of a conversation as principal
// IDs for member-scoped SSE fan-out. Agent members read through their owning principal's stream.
func conversationRecipientIDsTx(ctx context.Context, tx pgx.Tx, tenantID, convID uuid.UUID) (map[uuid.UUID]struct{}, error) {
	rows, err := tx.Query(ctx, `
		SELECT member_id FROM agent_conversation_members
		WHERE tenant_id=$1 AND conversation_id=$2 AND member_type='human' AND left_at IS NULL
	`, tenantID, convID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[uuid.UUID]struct{})
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if id, perr := uuid.Parse(strings.TrimSpace(raw)); perr == nil && id != uuid.Nil {
			out[id] = struct{}{}
		}
	}
	return out, rows.Err()
}

// broadcastConversationEvent fans a conversation event out only to the conversation's active
// human members (fail-closed on lookup errors) so private DMs and groups stay private.
func (s *Server) broadcastConversationEvent(ctx context.Context, pc *domain.PrincipalContext, convID uuid.UUID, eventType string, payload map[string]any) {
	if s == nil || pc == nil || convID == uuid.Nil || s.appPool == nil {
		return
	}
	// Lifecycle events are mirrored to outbound webhooks even when SSE is unavailable.
	s.emitConversationLifecycleWebhook(ctx, pc.TenantID, convID, eventType, payload)
	if s.sse == nil {
		return
	}
	var recipients map[uuid.UUID]struct{}
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var err error
		recipients, err = conversationRecipientIDsTx(ctx, tx, pc.TenantID, convID)
		return err
	})
	if err != nil {
		slog.Warn("mcp conversation sse recipients lookup failed", "conversation_id", convID.String(), "event", eventType, "error", err)
		return
	}
	s.sse.BroadcastScoped(pc.TenantID, eventType, payload, recipients)
}

// humanReaderPrincipal maps a read-cursor reader key back to the human principal whose unread
// badge it represents. Only human keys count ("user:<uid>" from REST, "principal:<uid>" from the
// MCP default); agent-scoped cursors ("agent:<handle>", named cursors) never touch a human's unread.
func humanReaderPrincipal(pc *domain.PrincipalContext, readerKey string) (uuid.UUID, bool) {
	if pc == nil {
		return uuid.Nil, false
	}
	uid := pc.EffectiveUserID()
	if uid == uuid.Nil {
		return uuid.Nil, false
	}
	key := strings.TrimSpace(readerKey)
	if key == "user:"+uid.String() || key == "principal:"+uid.String() {
		return uid, true
	}
	return uuid.Nil, false
}

// announceHumanConversationRead emits conversation.read to the human reader's own connections
// (multi-device unread sync) when an MCP mark_read advanced that human's conversation cursor.
// Best-effort: non-conversation rooms, agent cursors and lookup failures are silently ignored.
func (s *Server) announceHumanConversationRead(ctx context.Context, pc *domain.PrincipalContext, room, readerKey string, readID uuid.UUID, remainingUnread int) {
	if s.sse == nil || s.appPool == nil || readID == uuid.Nil {
		return
	}
	uid, ok := humanReaderPrincipal(pc, readerKey)
	if !ok {
		return
	}
	var convID uuid.UUID
	var readAt time.Time
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT c.id, m.created_at
			FROM agent_conversations c
			JOIN agent_room_messages m ON m.tenant_id = c.tenant_id AND m.id = $3
			WHERE c.tenant_id = $1 AND COALESCE(NULLIF(c.room, ''), c.id::text) = $2 AND c.deleted_at IS NULL
		`, pc.TenantID, room, readID).Scan(&convID, &readAt)
	})
	if err != nil {
		return
	}
	payload := map[string]any{
		"conversation_id": convID.String(),
		"room":            room,
		"reader":          readerKey,
		"last_read_id":    readID.String(),
		"last_read_at":    readAt.UTC().Format(time.RFC3339),
		"unread":          remainingUnread,
		"source":          "mcp",
	}
	s.sse.BroadcastScoped(pc.TenantID, "conversation.read", payload, map[uuid.UUID]struct{}{uid: {}})
}

// handleConversationList lists DM/group/room conversations visible to an agent. Agents use it
// to discover which conversation (and room key) to read with conversation_read instead of
// polling every room in the workspace.
func (s *Server) handleConversationList(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	var in struct {
		ForAgent string `json:"for_agent"`
		Limit    int    `json:"limit"`
	}
	_ = json.Unmarshal(raw, &in)
	if in.Limit <= 0 || in.Limit > 100 {
		in.Limit = 30
	}
	agent := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(in.ForAgent), "@"))
	items := make([]map[string]any, 0)
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT c.id, c.kind, COALESCE(c.room, c.id::text), c.title, COALESCE(c.project_id::text,''), c.updated_at,
			       COALESCE(c.metadata->>'model',''),
			       (SELECT COUNT(*) FROM agent_room_messages m WHERE m.tenant_id=c.tenant_id AND m.conversation_id=c.id) AS msg_count
			FROM agent_conversations c
			WHERE c.tenant_id=$1 AND c.deleted_at IS NULL
			  AND ($2 = '' OR EXISTS (
			      SELECT 1 FROM agent_conversation_members mem
			      WHERE mem.conversation_id=c.id AND mem.left_at IS NULL
			        AND mem.member_type='agent' AND LOWER(mem.member_id)=$2))
			ORDER BY c.updated_at DESC, c.id DESC
			LIMIT $3
		`, pc.TenantID, agent, in.Limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var kind, room, title, projectID, model string
			var updated interface{}
			var msgCount int
			if err := rows.Scan(&id, &kind, &room, &title, &projectID, &updated, &model, &msgCount); err != nil {
				return err
			}
			item := map[string]any{
				"conversation_id": id.String(), "kind": kind, "room": room, "title": title,
				"project_id": projectID, "message_count": msgCount, "updated_at": updated,
			}
			if model != "" {
				item["model"] = model
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"conversations": items, "total": len(items), "hint": "Pass conversation_id (or room) to conversation_read; it only returns messages addressed to for_agent plus broadcasts and unread increments."}, nil
}

// handleConversationRead is the Agent Desk inbox: thin wrapper over handleRoomRead so
// conversations share the exact read-cursor, addressing filter and unread-increment logic.
func (s *Server) handleConversationRead(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	var in struct {
		ConversationID string `json:"conversation_id"`
		Room           string `json:"room"`
		ForAgent       string `json:"for_agent"`
		Mention        string `json:"mention"`
		Kind           string `json:"kind"`
		OnlyOpen       bool   `json:"only_open"`
		Unread         bool   `json:"unread"`
		After          string `json:"after"`
		Before         string `json:"before"`
		MarkRead       bool   `json:"mark_read"`
		Limit          int    `json:"limit"`
		Compact        bool   `json:"compact"`
		Full           bool   `json:"full"`
		MaxBodyChars   int    `json:"max_body_chars"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	room, convID, err := s.resolveConversationRoom(ctx, pc, in.ConversationID, in.Room)
	if err != nil {
		return nil, err
	}
	forward, _ := json.Marshal(map[string]any{
		"room": room, "for_agent": in.ForAgent, "mention": in.Mention, "reader": "agent:" + strings.ToLower(strings.TrimPrefix(strings.TrimSpace(in.ForAgent), "@")),
		"kind": in.Kind, "only_open": in.OnlyOpen, "unread": in.Unread, "after": in.After, "before": in.Before,
		"mark_read": in.MarkRead, "limit": in.Limit, "compact": in.Compact, "full": in.Full, "max_body_chars": in.MaxBodyChars,
	})
	res, err := s.handleRoomRead(ctx, pc, forward)
	if err != nil {
		return nil, err
	}
	if m, ok := res.(map[string]any); ok {
		if convID != uuid.Nil {
			m["conversation_id"] = convID.String()
			var model string
			var title string
			if err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
				return tx.QueryRow(ctx, `SELECT title, COALESCE(metadata->>'model','') FROM agent_conversations WHERE tenant_id=$1 AND id=$2`, pc.TenantID, convID).Scan(&title, &model)
			}); err == nil && model != "" {
				m["model"] = model
			}
		} else if in.ConversationID != "" {
			m["conversation_id"] = in.ConversationID
		}
	}
	return res, nil
}

// handleConversationSend posts into a conversation through the same addressing rules as room_post.
func (s *Server) handleConversationSend(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	var in map[string]any
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	convID, _ := in["conversation_id"].(string)
	room, resolvedID, err := s.resolveConversationRoom(ctx, pc, convID, stringValue(in["room"]))
	if err != nil {
		return nil, err
	}
	in["room"] = room
	if resolvedID != uuid.Nil {
		in["conversation_id"] = resolvedID.String()
	} else {
		delete(in, "conversation_id")
	}
	// Chat replies default to kind "chat" (matching REST); task cards pass dispatch/handoff/question explicitly.
	if kind, _ := in["kind"].(string); strings.TrimSpace(kind) == "" {
		in["kind"] = "chat"
	}
	forward, _ := json.Marshal(in)
	return s.handleRoomPost(ctx, pc, forward)
}

// handleConversationTask lists task cards or advances one through open -> claimed -> done -> open.
// It mirrors the REST task lifecycle so an agent brought back online can drain its queue via MCP.
func (s *Server) handleConversationTask(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	if !s.featureEnabled(ctx, pc, "conv_tasks") {
		return nil, domain.NewError(404, domain.ErrNotFound, "feature disabled: conv_tasks", nil)
	}
	var in struct {
		ConversationID string `json:"conversation_id"`
		Room           string `json:"room"`
		Action         string `json:"action"`
		MessageID      string `json:"message_id"`
		Status         string `json:"status"`
		ForAgent       string `json:"for_agent"`
		Limit          int    `json:"limit"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action == "" {
		action = "list"
	}
	convID, err := uuid.Parse(strings.TrimSpace(in.ConversationID))
	if err != nil {
		return nil, domain.NewError(400, domain.ErrBadRequest, "conversation_id must be a uuid", nil)
	}
	if in.Limit <= 0 || in.Limit > 200 {
		in.Limit = 50
	}
	agent := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(in.ForAgent), "@"))
	result := map[string]any{}
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var room string
		err := tx.QueryRow(ctx, `SELECT COALESCE(room, id::text) FROM agent_conversations WHERE tenant_id=$1 AND id=$2 AND deleted_at IS NULL`, pc.TenantID, convID).Scan(&room)
		if err != nil {
			return domain.NewError(404, domain.ErrNotFound, "conversation not found", nil)
		}
		if room == "" {
			room = convID.String()
		}
		if action == "list" {
			status := strings.ToLower(strings.TrimSpace(in.Status))
			if status != "" && status != "open" && status != "claimed" && status != "done" {
				return domain.NewError(400, domain.ErrBadRequest, "invalid status (open|claimed|done)", nil)
			}
			where := "tenant_id=$1 AND conversation_id=$2 AND kind IN ('dispatch','handoff','question') AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE"
			args := []any{pc.TenantID, convID}
			if status != "" {
				where += " AND status=$3"
				args = append(args, status)
			}
			if agent != "" {
				n := len(args) + 1
				where += " AND (COALESCE(to_agent,'')='' AND cardinality(to_agents)=0 OR LOWER(to_agent)=$" + strconv.Itoa(n) + " OR EXISTS (SELECT 1 FROM unnest(to_agents) a WHERE LOWER(a)=$" + strconv.Itoa(n) + ") OR EXISTS (SELECT 1 FROM unnest(mentions) mm WHERE LOWER(mm)=$" + strconv.Itoa(n) + "))"
				args = append(args, agent)
			}
			n := len(args) + 1
			args = append(args, in.Limit)
			rows, err := tx.Query(ctx, `SELECT id, kind, status, COALESCE(body,''), COALESCE(to_agent,''), to_agents, COALESCE(NULLIF((metadata->>'claimed_by_name'),''), COALESCE(metadata->>'claimed_by_human','')), COALESCE(NULLIF((metadata->>'completed_by_name'),''), COALESCE(metadata->>'completed_by_human','')), COALESCE((metadata->>'retry_count')::int, 0), created_at, updated_at
				FROM agent_room_messages WHERE `+where+` ORDER BY created_at DESC, id DESC LIMIT $`+strconv.Itoa(n), args...)
			if err != nil {
				return err
			}
			defer rows.Close()
			items := make([]map[string]any, 0)
			for rows.Next() {
				var id uuid.UUID
				var kind, st, body, toAgent, claimedBy, completedBy string
				var toAgents []string
				var retries int
				var created, updated any
				if err := rows.Scan(&id, &kind, &st, &body, &toAgent, &toAgents, &claimedBy, &completedBy, &retries, &created, &updated); err != nil {
					return err
				}
				items = append(items, map[string]any{
					"message_id": id.String(), "conversation_id": convID.String(), "room": room, "kind": kind, "status": st,
					"body": body, "to_agent": toAgent, "to_agents": toAgents, "broadcast": toAgent == "" && len(toAgents) == 0,
					"claimed_by": claimedBy, "completed_by": completedBy, "retry_count": retries,
					"created_at": created, "updated_at": updated,
				})
			}
			if err := rows.Err(); err != nil {
				return err
			}
			result = map[string]any{"conversation_id": convID.String(), "room": room, "tasks": items, "total": len(items), "action": "list"}
			return nil
		}
		if action != "claim" && action != "complete" && action != "retry" {
			return domain.NewError(400, domain.ErrBadRequest, "unsupported task action (list|claim|complete|retry)", nil)
		}
		msgID, err := uuid.Parse(strings.TrimSpace(in.MessageID))
		if err != nil {
			return domain.NewError(400, domain.ErrBadRequest, "message_id must be a uuid", nil)
		}
		var kind, status string
		var retracted bool
		err = tx.QueryRow(ctx, `SELECT kind, status, COALESCE((metadata->>'retracted')::boolean, FALSE) FROM agent_room_messages WHERE tenant_id=$1 AND conversation_id=$2 AND id=$3 FOR UPDATE`, pc.TenantID, convID, msgID).Scan(&kind, &status, &retracted)
		if err != nil {
			return domain.NewError(404, domain.ErrNotFound, "message not found", nil)
		}
		if retracted || (kind != "dispatch" && kind != "handoff" && kind != "question") {
			return domain.NewError(400, domain.ErrBadRequest, "message is not a task card", nil)
		}
		switch action {
		case "claim":
			if status == "claimed" {
				return domain.NewError(409, domain.ErrConflict, "task is already claimed", nil)
			}
			if status == "done" {
				return domain.NewError(409, domain.ErrConflict, "task is already done", nil)
			}
		case "complete":
			if status == "done" {
				return domain.NewError(409, domain.ErrConflict, "task is already done", nil)
			}
		case "retry":
			if status == "open" {
				return domain.NewError(409, domain.ErrConflict, "task is already open", nil)
			}
		}
		displayName := ""
		_ = tx.QueryRow(ctx, `SELECT display_name FROM principals WHERE id=$1`, pc.EffectiveUserID()).Scan(&displayName)
		if displayName == "" {
			displayName = pc.EffectiveUserID().String()
		}
		switch action {
		case "claim":
			_, err = tx.Exec(ctx, `UPDATE agent_room_messages SET status='claimed', updated_at=NOW(), metadata=COALESCE(metadata,'{}'::jsonb) || jsonb_build_object('claimed_by_human',$2::text,'claimed_by_name',$3::text,'claimed_at',NOW()::text) WHERE tenant_id=$1 AND id=$4`, pc.TenantID, pc.EffectiveUserID().String(), displayName, msgID)
		case "complete":
			_, err = tx.Exec(ctx, `UPDATE agent_room_messages SET status='done', updated_at=NOW(), metadata=(COALESCE(metadata,'{}'::jsonb) - 'retry_at') || jsonb_build_object('completed_by_human',$2::text,'completed_by_name',$3::text,'completed_at',NOW()::text) WHERE tenant_id=$1 AND id=$4`, pc.TenantID, pc.EffectiveUserID().String(), displayName, msgID)
		case "retry":
			_, err = tx.Exec(ctx, `UPDATE agent_room_messages SET status='open', updated_at=NOW(), claimed_by_node='', metadata=((COALESCE(metadata,'{}'::jsonb) - 'claimed_by_human' - 'claimed_by_name' - 'claimed_at' - 'completed_by_human' - 'completed_by_name' - 'completed_at') || jsonb_build_object('retry_count', COALESCE((metadata->>'retry_count')::int,0)+1,'retried_at',NOW()::text)) WHERE tenant_id=$1 AND id=$2`, pc.TenantID, msgID)
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE agent_conversations SET updated_at=NOW() WHERE id=$1 AND tenant_id=$2`, convID, pc.TenantID); err != nil {
			return err
		}
		var newStatus string
		if err := tx.QueryRow(ctx, `SELECT status FROM agent_room_messages WHERE id=$1 AND tenant_id=$2`, msgID, pc.TenantID).Scan(&newStatus); err != nil {
			return err
		}
		result = map[string]any{"conversation_id": convID.String(), "room": room, "message_id": msgID.String(), "action": action, "status": newStatus}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if s.sse != nil && action != "list" {
		s.broadcastConversationEvent(ctx, pc, convID, "conversation.task", map[string]any{
			"conversation_id": convID.String(), "room": result["room"], "message_id": in.MessageID, "action": action, "status": result["status"],
		})
	}
	return result, nil
}

func stringValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

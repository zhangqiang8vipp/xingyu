package mcp

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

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
			var kind, room, title, projectID string
			var updated interface{}
			var msgCount int
			if err := rows.Scan(&id, &kind, &room, &title, &projectID, &updated, &msgCount); err != nil {
				return err
			}
			items = append(items, map[string]any{
				"conversation_id": id.String(), "kind": kind, "room": room, "title": title,
				"project_id": projectID, "message_count": msgCount, "updated_at": updated,
			})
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
		"room": room, "for_agent": in.ForAgent, "reader": "agent:" + strings.ToLower(strings.TrimPrefix(strings.TrimSpace(in.ForAgent), "@")),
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
	room, _, err := s.resolveConversationRoom(ctx, pc, convID, stringValue(in["room"]))
	if err != nil {
		return nil, err
	}
	in["room"] = room
	delete(in, "conversation_id")
	forward, _ := json.Marshal(in)
	return s.handleRoomPost(ctx, pc, forward)
}

func stringValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

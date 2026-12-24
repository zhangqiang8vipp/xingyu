package mcp

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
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

// conversationMemberEventPayload builds the conversation.member SSE payload for membership
// changes triggered through MCP tools (same shape as the REST helper, including room so
// connection-level ?room= SSE filters and the war-room doorbell auto-join wake match it).
func conversationMemberEventPayload(convID uuid.UUID, room, action string, members []map[string]any, actor uuid.UUID) map[string]any {
	if convID == uuid.Nil || action == "" {
		return nil
	}
	if members == nil {
		members = []map[string]any{}
	}
	room = strings.TrimSpace(room)
	if room == "" {
		room = convID.String()
	}
	payload := map[string]any{
		"conversation_id": convID.String(),
		"room":            room,
		"action":          action,
		"members":         members,
	}
	if actor != uuid.Nil {
		payload["actor_principal_id"] = actor.String()
	}
	return payload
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
// badge it represents. "user:<uid>" is the canonical human key (REST, conversation_list/get/
// manage and room_read/conversation_read defaults); "principal:<uid>" is the legacy MCP default
// still accepted so cursors written by older builds keep announcing. Agent-scoped cursors
// ("agent:<handle>", named cursors) never touch a human's unread.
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

// handleConversationList lives in conversation_list.go (filters + keyset paging + unread counts).

// handleConversationRead is the Agent Desk inbox: thin wrapper over handleRoomRead so
// conversations share the exact read-cursor, addressing filter and unread-increment logic.
func (s *Server) handleConversationRead(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	var in struct {
		ConversationID string   `json:"conversation_id"`
		Room           string   `json:"room"`
		ForAgent       string   `json:"for_agent"`
		Mention        string   `json:"mention"`
		Kind           string   `json:"kind"`
		OnlyOpen       bool     `json:"only_open"`
		Unread         bool     `json:"unread"`
		After          string   `json:"after"`
		Before         string   `json:"before"`
		MarkRead       bool     `json:"mark_read"`
		Limit          *int     `json:"limit"`
		Compact        bool     `json:"compact"`
		Full           *bool    `json:"full"`
		MaxBodyChars   *int     `json:"max_body_chars"`
		IncludeRelays  bool     `json:"include_relays"`
		MessageIDs     []string `json:"message_ids"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	if _, err := parseMCPLimit(in.Limit, 15, 50); err != nil {
		return nil, err
	}
	maxBody, maxBodyErr := parseMCPRange("max_body_chars", in.MaxBodyChars, 480, 1, 4000)
	if maxBodyErr != nil {
		return nil, maxBodyErr
	}
	forAgent, forAgentErr := parseMCPAgentHandle("for_agent", in.ForAgent)
	if forAgentErr != nil {
		return nil, forAgentErr
	}
	room, convID, err := s.resolveConversationRoom(ctx, pc, in.ConversationID, in.Room)
	if err != nil {
		return nil, err
	}
	forwardMap := map[string]any{
		"room": room, "for_agent": in.ForAgent, "mention": in.Mention,
		"kind": in.Kind, "only_open": in.OnlyOpen, "unread": in.Unread, "after": in.After, "before": in.Before,
		"mark_read": in.MarkRead, "limit": in.Limit, "compact": in.Compact, "max_body_chars": maxBody,
		"include_relays": in.IncludeRelays,
	}
	if in.Full != nil {
		forwardMap["full"] = *in.Full
	}
	if len(in.MessageIDs) > 0 {
		forwardMap["message_ids"] = in.MessageIDs
	}
	if forAgent != "" {
		forwardMap["reader"] = "agent:" + forAgent
	}
	forward, _ := json.Marshal(forwardMap)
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

func stringValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

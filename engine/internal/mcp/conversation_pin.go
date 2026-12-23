package mcp

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// Message pinning through MCP conversation_manage. These mirror the REST endpoints
// POST/DELETE /api/v1/conversations/{id}/messages/{messageID}/pin: the pinned message is stored
// in agent_conversations.metadata (pinned_message_id / pinned_by / pinned_at), one message per
// conversation, and the change is audited (message.pinned / message.unpinned) and broadcast over
// SSE as conversation.updated.

// conversationPinGate enforces the shared permission rule: in a group only the owner or an admin
// (human principal or from_agent role) may pin/unpin; in a DM any member may.
func conversationPinGate(t *conversationManageTarget, verb string) error {
	if t.Kind == "group" && conversationRoleRank(t.Role) < conversationRoleRank("admin") {
		return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can "+verb+" messages", nil)
	}
	return nil
}

// conversationManagePinMessage mirrors POST /api/v1/conversations/{id}/messages/{messageID}/pin.
func (s *Server) conversationManagePinMessage(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent, rawMessageID string) (any, error) {
	msgID, err := parseConversationMessageTarget(rawMessageID)
	if err != nil {
		return nil, err
	}
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	pinnedAt := time.Now().UTC().Format(time.RFC3339)
	by := pc.EffectiveUserID().String()
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		t, lerr := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if lerr != nil {
			return lerr
		}
		if err := conversationPinGate(t, "pin"); err != nil {
			return err
		}
		var retracted bool
		lerr = tx.QueryRow(ctx, `
			SELECT COALESCE((metadata->>'retracted')::boolean, FALSE)
			FROM agent_room_messages
			WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3
			FOR UPDATE
		`, pc.TenantID, convID, msgID).Scan(&retracted)
		if errors.Is(lerr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "message not found", nil)
		}
		if lerr != nil {
			return lerr
		}
		if retracted {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "retracted message cannot be pinned", nil)
		}
		if _, uerr := tx.Exec(ctx, `
			UPDATE agent_conversations
			SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(
			        'pinned_message_id', $3::text,
			        'pinned_by', $4::text,
			        'pinned_at', $5::text
			    ), updated_at = NOW()
			WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, convID, msgID.String(), by, pinnedAt); uerr != nil {
			return uerr
		}
		recordMCPConversationEvent(ctx, tx, pc, convID, "message.pinned", "message", msgID.String(), map[string]any{"via": "mcp", "pinned_at": pinnedAt})
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.broadcastConversationEvent(ctx, pc, convID, "conversation.updated", map[string]any{
		"conversation_id":   convID.String(),
		"pinned_message_id": msgID.String(),
		"pinned_by":         by,
		"pinned_at":         pinnedAt,
	})
	return map[string]any{
		"ok":                true,
		"conversation_id":   convID.String(),
		"pinned_message_id": msgID.String(),
		"pinned_by":         by,
		"pinned_at":         pinnedAt,
		"via":               "mcp",
	}, nil
}

// conversationManageUnpinMessage mirrors DELETE /api/v1/conversations/{id}/messages/{messageID}/pin.
// The message id must match the conversation's current pinned message; otherwise 404.
func (s *Server) conversationManageUnpinMessage(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent, rawMessageID string) (any, error) {
	msgID, err := parseConversationMessageTarget(rawMessageID)
	if err != nil {
		return nil, err
	}
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		t, lerr := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if lerr != nil {
			return lerr
		}
		if err := conversationPinGate(t, "unpin"); err != nil {
			return err
		}
		var current string
		lerr = tx.QueryRow(ctx, `
			SELECT COALESCE(metadata->>'pinned_message_id', '')
			FROM agent_conversations
			WHERE tenant_id = $1 AND id = $2
			FOR UPDATE
		`, pc.TenantID, convID).Scan(&current)
		if lerr != nil {
			return lerr
		}
		if current == "" || !strings.EqualFold(current, msgID.String()) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "message is not pinned", nil)
		}
		if _, uerr := tx.Exec(ctx, `
			UPDATE agent_conversations
			SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(
			        'pinned_message_id', '',
			        'pinned_by', '',
			        'pinned_at', ''
			    ), updated_at = NOW()
			WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, convID); uerr != nil {
			return uerr
		}
		recordMCPConversationEvent(ctx, tx, pc, convID, "message.unpinned", "message", msgID.String(), map[string]any{"via": "mcp"})
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.broadcastConversationEvent(ctx, pc, convID, "conversation.updated", map[string]any{
		"conversation_id":   convID.String(),
		"pinned_message_id": "",
		"pinned_by":         "",
		"pinned_at":         "",
	})
	return map[string]any{
		"ok":                true,
		"conversation_id":   convID.String(),
		"pinned_message_id": "",
		"message_id":        msgID.String(),
		"via":               "mcp",
	}, nil
}

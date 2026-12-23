package mcp

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// conversationMarkUnreadPrevSQL finds the message immediately older than (created_at, id) in a
// conversation; it becomes the new read cursor when marking from a specific message unread.
const conversationMarkUnreadPrevSQL = `
	SELECT created_at, id FROM agent_room_messages
	WHERE tenant_id = $1 AND conversation_id = $2 AND (created_at, id) < ($3, $4)
	ORDER BY created_at DESC, id DESC LIMIT 1
`

// validateConversationMarkUnreadMessageID validates the optional message_id of action=mark_unread
// before any database access so malformed input fails deterministically even without a DB.
func validateConversationMarkUnreadMessageID(raw string) (uuid.UUID, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return uuid.Nil, nil
	}
	id, err := uuid.Parse(v)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "message_id must be a uuid", nil)
	}
	return id, nil
}

// conversationManageMarkUnread implements action=mark_unread: the MCP counterpart of REST
// DELETE /api/v1/conversations/{id}/read. It moves the effective reader's cursor backwards so
// messages become unread again: with no message_id the cursor is cleared (every visible message
// is unread), with message_id the cursor is placed on the message just before it so that message
// and newer are unread. Without for_agent the human cursor ("user:<uuid>", the same key used by
// conversation_list / conversation_get / REST) is reset; with for_agent the agent cursor
// ("agent:<handle>") is reset and unread counts only messages addressed to that agent or
// broadcasts. Any active member may reset their own cursor; non-members get 404.
func (s *Server) conversationManageMarkUnread(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent, rawMessageID string) (any, error) {
	fromID, err := validateConversationMarkUnreadMessageID(rawMessageID)
	if err != nil {
		return nil, err
	}
	if err := validateConversationManageSelector(rawConvID, room); err != nil {
		return nil, err
	}
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	reader := "user:" + pc.EffectiveUserID().String()
	unreadAgent := ""
	if agent != "" {
		reader = "agent:" + agent
		unreadAgent = agent
	}
	out := map[string]any{}
	var (
		roomKey string
		readAt  time.Time
		readID  uuid.UUID
		unread  int
	)
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		target, lerr := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if lerr != nil {
			return lerr
		}
		roomKey = target.Room
		if fromID != uuid.Nil {
			var targetAt time.Time
			var targetID uuid.UUID
			if qerr := tx.QueryRow(ctx, `SELECT created_at, id FROM agent_room_messages WHERE tenant_id=$1 AND conversation_id=$2 AND id=$3`, pc.TenantID, convID, fromID).Scan(&targetAt, &targetID); qerr != nil {
				if errors.Is(qerr, pgx.ErrNoRows) {
					return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "message not found in conversation", nil)
				}
				return qerr
			}
			if qerr := tx.QueryRow(ctx, conversationMarkUnreadPrevSQL, pc.TenantID, convID, targetAt, targetID).Scan(&readAt, &readID); qerr != nil && !errors.Is(qerr, pgx.ErrNoRows) {
				return qerr
			}
		}
		if readID == uuid.Nil {
			if _, xerr := tx.Exec(ctx, `DELETE FROM agent_room_read_state WHERE tenant_id=$1 AND room=$2 AND reader=$3`, pc.TenantID, roomKey, reader); xerr != nil {
				return xerr
			}
		} else {
			if _, xerr := tx.Exec(ctx, `
				INSERT INTO agent_room_read_state (tenant_id, room, reader, last_read_at, last_read_id)
				VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (tenant_id, room, reader) DO UPDATE
				SET last_read_at = EXCLUDED.last_read_at, last_read_id = EXCLUDED.last_read_id, updated_at = NOW()
			`, pc.TenantID, roomKey, reader, readAt, readID); xerr != nil {
				return xerr
			}
		}
		return tx.QueryRow(ctx, conversationManageUnreadSQL, pc.TenantID, convID, roomKey, reader, unreadAgent).Scan(&unread)
	})
	if err != nil {
		return nil, err
	}
	out = map[string]any{
		"ok":              true,
		"conversation_id": convID.String(),
		"room":            roomKey,
		"reader":          reader,
		"reset":           true,
		"unread":          unread,
		"via":             "mcp",
	}
	if readID != uuid.Nil {
		out["last_read_id"] = readID.String()
		out["last_read_at"] = readAt.UTC().Format(time.RFC3339)
		out["hint"] = "messages from message_id onward are unread again; call conversation_read(unread=true) to resume from the reset cursor, or REST POST /api/v1/conversations/{id}/read to mark read again"
	} else {
		out["hint"] = "the read cursor was cleared, so every visible message is unread; call conversation_read(unread=true) to read from the beginning, or REST POST /api/v1/conversations/{id}/read to mark read again"
	}
	// Mirror the reset to the human reader's own SSE connections (multi-device unread sync).
	if _, ok := humanReaderPrincipal(pc, reader); ok && s.sse != nil {
		payload := map[string]any{
			"conversation_id": convID.String(), "room": roomKey, "reader": reader,
			"last_read_id": "", "last_read_at": "", "unread": unread, "source": "mcp", "reset": true,
		}
		if readID != uuid.Nil {
			payload["last_read_id"] = readID.String()
			payload["last_read_at"] = readAt.UTC().Format(time.RFC3339)
		}
		s.sse.BroadcastScoped(pc.TenantID, "conversation.read", payload, map[uuid.UUID]struct{}{pc.EffectiveUserID(): {}})
	}
	return out, nil
}

package httpapi

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// Conversation SSE events are member-scoped: the payloads carry conversation ids, message ids
// and member ids, so a tenant-wide fan-out would leak DMs and private groups to every
// authenticated listener in the tenant. The helpers below resolve the human principals that
// belong to a conversation and hand them to SSEHub.BroadcastScoped.

// principalIDsFromMembers converts raw member_id strings into a principal set, skipping
// agent handles and any malformed entries.
func principalIDsFromMembers(raw []string) map[uuid.UUID]struct{} {
	out := make(map[uuid.UUID]struct{}, len(raw))
	for _, id := range raw {
		if u, err := uuid.Parse(strings.TrimSpace(id)); err == nil && u != uuid.Nil {
			out[u] = struct{}{}
		}
	}
	return out
}

// conversationEventRecipientsTx returns the active human members of a conversation using the
// caller's transaction. Used before membership rows are mutated (leave, dissolve) so the
// departing members still receive the final event.
func conversationEventRecipientsTx(ctx context.Context, tx pgx.Tx, tenantID, convID uuid.UUID, roles ...string) (map[uuid.UUID]struct{}, error) {
	query := `
		SELECT member_id FROM agent_conversation_members
		WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND left_at IS NULL`
	args := []any{tenantID, convID}
	if len(roles) > 0 {
		query += ` AND COALESCE(NULLIF(role, ''), 'member') = ANY($3)`
		args = append(args, roles)
	}
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var raw []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		raw = append(raw, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return principalIDsFromMembers(raw), nil
}

// conversationEventRecipients resolves active human members outside a transaction.
func (r *Router) conversationEventRecipients(ctx context.Context, tenantID, convID uuid.UUID, roles ...string) (map[uuid.UUID]struct{}, error) {
	var out map[uuid.UUID]struct{}
	err := r.svc.AppPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var err error
		out, err = conversationEventRecipientsTx(ctx, tx, tenantID, convID, roles...)
		return err
	})
	return out, err
}

// broadcastConversationEvent delivers eventType to the conversation's active human members
// only. Fail-closed: if membership cannot be resolved nothing is fanned out and clients
// recover on their next refresh or reconnect.
func (r *Router) broadcastConversationEvent(ctx context.Context, tenantID, convID uuid.UUID, eventType string, payload map[string]any) {
	r.broadcastConversationEventRoles(ctx, tenantID, convID, eventType, payload, nil)
}

// broadcastConversationEventRoles restricts delivery to members holding one of roles
// (e.g. owner/admin for join requests). With no roles every active human member receives it.
func (r *Router) broadcastConversationEventRoles(ctx context.Context, tenantID, convID uuid.UUID, eventType string, payload map[string]any, roles []string) {
	// Outbound webhooks for lifecycle events run even when SSE is unconfigured; subscribers
	// opt in per event type, so unrelated tenants skip the outbox insert.
	r.emitConversationLifecycleWebhook(ctx, tenantID, convID, eventType, payload)
	if r.svc.SSE == nil {
		return
	}
	recipients, err := r.conversationEventRecipients(ctx, tenantID, convID, roles...)
	if err != nil {
		slog.Warn("conversation sse recipients lookup failed",
			"conversation_id", convID.String(), "event", eventType, "error", err)
		return
	}
	r.svc.SSE.BroadcastScoped(tenantID, eventType, payload, recipients)
}

// broadcastConversationEventToRecipients fans eventType out to an already-resolved recipient
// set (e.g. leave/dissolve resolve recipients before memberships close) and mirrors it to
// outbound webhooks when it is a lifecycle event. Safe with a nil SSE hub.
func (r *Router) broadcastConversationEventToRecipients(ctx context.Context, tenantID, convID uuid.UUID, eventType string, payload map[string]any, recipients map[uuid.UUID]struct{}) {
	if r == nil {
		return
	}
	r.emitConversationLifecycleWebhook(ctx, tenantID, convID, eventType, payload)
	if r.svc.SSE != nil {
		r.svc.SSE.BroadcastScoped(tenantID, eventType, payload, recipients)
	}
}

// conversationMemberPayload builds the conversation.member SSE payload for membership changes
// (add/remove/leave/join approval). room is the conversation's room key (conversations.room
// falling back to the conversation id, mirroring requireConversationMember) so connection-level
// ?room= SSE filters and the war-room doorbell auto-join wake can match membership events;
// members carries the affected entries; actor_principal_id is omitted for system/unknown actors.
// Nil conversation id or empty action yields nil.
func conversationMemberPayload(convID uuid.UUID, room, action string, members []map[string]any, actor uuid.UUID) map[string]any {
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

// conversationReadPayload builds the conversation.read SSE payload emitted after a human's read
// cursor advances. It returns nil when there is no cursor to announce. The event is delivered
// only to the reader's own connections (multi-device unread sync), never to other members.
func conversationReadPayload(convID uuid.UUID, room, reader string, readID uuid.UUID, readAt time.Time, unread int, source string) map[string]any {
	if convID == uuid.Nil || readID == uuid.Nil {
		return nil
	}
	return map[string]any{
		"conversation_id": convID.String(),
		"room":            room,
		"reader":          reader,
		"last_read_id":    readID.String(),
		"last_read_at":    readAt.UTC().Format(time.RFC3339),
		"unread":          unread,
		"source":          source,
	}
}

// selfRecipients scopes an SSE event to a single principal (all of that user's devices).
func selfRecipients(pc *domain.PrincipalContext) map[uuid.UUID]struct{} {
	if pc == nil {
		return nil
	}
	uid := pc.EffectiveUserID()
	if uid == uuid.Nil {
		return nil
	}
	return map[uuid.UUID]struct{}{uid: {}}
}

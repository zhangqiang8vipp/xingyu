package httpapi

import (
	"context"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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

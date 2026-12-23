package httpapi

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
)

// ConversationMessageWebhookEvent is the outbound webhook event type emitted for every
// conversation message sent over REST or MCP. Tenants subscribe to it (or "*") via
// POST /api/v1/webhooks subscribed_events.
const ConversationMessageWebhookEvent = "conversation.message"

// conversationMessageWebhookPayload shapes the webhook payload for a conversation message.
// It is a superset of the SSE conversation.message event: it carries the body and mention
// details because webhook receivers do not have a REST session to re-fetch the message.
func conversationMessageWebhookPayload(m conversationMessage, convTitle, convKind string, mentionUsers []string, senderPrincipalID string) map[string]any {
	toAgents := m.ToAgents
	if toAgents == nil {
		toAgents = []string{}
	}
	mentions := m.Mentions
	if mentions == nil {
		mentions = []string{}
	}
	p := map[string]any{
		"conversation_id":    m.ConversationID.String(),
		"room":               m.Room,
		"conversation_title": convTitle,
		"conversation_kind":  convKind,
		"message_id":         m.ID.String(),
		"kind":               m.Kind,
		"status":             m.Status,
		"from_agent":         m.From,
		"to_agent":           m.To,
		"to_agents":          toAgents,
		"broadcast":          m.Broadcast || (m.To == "" && len(toAgents) == 0),
		"mentions":           mentions,
		"body":               m.Body,
		"created_at":         m.At.UTC().Format(time.RFC3339Nano),
	}
	if len(mentionUsers) > 0 {
		p["mention_users"] = mentionUsers
	}
	if senderPrincipalID != "" {
		p["sender_principal_id"] = senderPrincipalID
	}
	if m.ClientMsgID != "" {
		p["client_msg_id"] = m.ClientMsgID
	}
	if m.ReplyTo != nil && *m.ReplyTo != "" {
		p["reply_to_id"] = *m.ReplyTo
	}
	if m.Session != nil && *m.Session != "" {
		p["session"] = *m.Session
	}
	if m.Model != nil && *m.Model != "" {
		p["model"] = *m.Model
	}
	return p
}

// emitConversationMessageWebhook queues a conversation.message webhook event for the tenant.
// It is best-effort and runs after the send has committed: failures only log a warning and
// never affect the sender. Tenants without a subscribed webhook skip the outbox insert.
func (r *Router) emitConversationMessageWebhook(ctx context.Context, tenantID uuid.UUID, m conversationMessage, convTitle, convKind string, mentionUsers []string, senderPrincipalID string) {
	if r == nil || r.svc.AppPool == nil || m.ConversationID == uuid.Nil {
		return
	}
	payload := conversationMessageWebhookPayload(m, convTitle, convKind, mentionUsers, senderPrincipalID)
	err := r.svc.AppPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		return events.EmitWebhookOnlyTx(ctx, tx, domain.EventEnvelope{
			EventID:          domain.NewID(),
			TenantID:         tenantID,
			AggregateType:    "conversation",
			AggregateID:      m.ConversationID,
			AggregateVersion: 1,
			EventType:        ConversationMessageWebhookEvent,
			SchemaVersion:    1,
			Payload:          payload,
			OccurredAt:       m.At.UTC(),
		})
	})
	if err != nil {
		slog.Warn("conversation webhook emit failed", "conversation_id", m.ConversationID.String(), "message_id", m.ID.String(), "error", err)
	}
}

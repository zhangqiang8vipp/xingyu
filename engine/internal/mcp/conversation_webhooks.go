package mcp

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
)

// conversationMessageWebhookEvent is the outbound webhook event type emitted for every
// conversation message sent over MCP (mirrors the REST event of the same name).
const conversationMessageWebhookEvent = "conversation.message"

// conversationWebhookMessage carries the fields of a conversation-bound MCP post that are
// included in the webhook payload delivered to tenant webhook subscribers.
type conversationWebhookMessage struct {
	ConversationID uuid.UUID
	Room           string
	ConvTitle      string
	ConvKind       string
	MessageID      uuid.UUID
	FromAgent      string
	ToAgent        string
	ToAgents       []string
	Mentions       []string
	MentionUsers   []string
	Kind           string
	Status         string
	Body           string
	CreatedAt      time.Time
	ReplyToID      string
	Session        string
	Model          string
	ClientMsgID    string
}

// payload shapes the webhook payload. It is a superset of the SSE conversation.message event:
// webhook receivers get the body, mentions and routing so they need no REST session.
func (m conversationWebhookMessage) payload() map[string]any {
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
		"conversation_title": m.ConvTitle,
		"conversation_kind":  m.ConvKind,
		"message_id":         m.MessageID.String(),
		"kind":               m.Kind,
		"status":             m.Status,
		"from_agent":         m.FromAgent,
		"to_agent":           m.ToAgent,
		"to_agents":          toAgents,
		"broadcast":          m.ToAgent == "" && len(toAgents) == 0,
		"mentions":           mentions,
		"body":               m.Body,
		"created_at":         m.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
	if len(m.MentionUsers) > 0 {
		p["mention_users"] = m.MentionUsers
	}
	if m.ClientMsgID != "" {
		p["client_msg_id"] = m.ClientMsgID
	}
	if m.ReplyToID != "" {
		p["reply_to_id"] = m.ReplyToID
	}
	if m.Session != "" {
		p["session"] = m.Session
	}
	if m.Model != "" {
		p["model"] = m.Model
	}
	return p
}

// emitConversationMessageWebhook queues a conversation.message webhook event for the tenant.
// Best-effort after commit: failures only log, never fail the send. Tenants without an enabled
// webhook subscribed to conversation.message (or "*") skip the outbox insert.
func (s *Server) emitConversationMessageWebhook(ctx context.Context, tenantID, convID uuid.UUID, m conversationWebhookMessage) {
	if s == nil || s.appPool == nil || convID == uuid.Nil {
		return
	}
	m.ConversationID = convID
	payload := m.payload()
	err := s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		return events.EmitWebhookOnlyTx(ctx, tx, domain.EventEnvelope{
			EventID:          domain.NewID(),
			TenantID:         tenantID,
			AggregateType:    "conversation",
			AggregateID:      convID,
			AggregateVersion: 1,
			EventType:        conversationMessageWebhookEvent,
			SchemaVersion:    1,
			Payload:          payload,
			OccurredAt:       m.CreatedAt.UTC(),
		})
	})
	if err != nil {
		slog.Warn("mcp conversation webhook emit failed", "conversation_id", convID.String(), "message_id", m.MessageID.String(), "error", err)
	}
}

// conversationLifecycleWebhookEvents lists the non-message conversation events mirrored to
// outbound webhooks (same set as the REST side). Tenants opt in per event type (or "*").
var conversationLifecycleWebhookEvents = map[string]bool{
	"conversation.updated": true,
	"conversation.deleted": true,
	"conversation.task":    true,
}

// emitConversationLifecycleWebhook queues an outbound webhook for a conversation lifecycle
// event triggered by an MCP tool. Best-effort after commit: failures only log and tenants
// without a matching enabled webhook skip the outbox insert.
func (s *Server) emitConversationLifecycleWebhook(ctx context.Context, tenantID, convID uuid.UUID, eventType string, payload map[string]any) {
	if s == nil || s.appPool == nil || convID == uuid.Nil || !conversationLifecycleWebhookEvents[eventType] {
		return
	}
	body := make(map[string]any, len(payload)+1)
	for k, v := range payload {
		body[k] = v
	}
	if _, ok := body["conversation_id"]; !ok {
		body["conversation_id"] = convID.String()
	}
	err := s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		return events.EmitWebhookOnlyTx(ctx, tx, domain.EventEnvelope{
			EventID:          domain.NewID(),
			TenantID:         tenantID,
			AggregateType:    "conversation",
			AggregateID:      convID,
			AggregateVersion: 1,
			EventType:        eventType,
			SchemaVersion:    1,
			Payload:          body,
			OccurredAt:       time.Now().UTC(),
		})
	})
	if err != nil {
		slog.Warn("mcp conversation lifecycle webhook emit failed", "conversation_id", convID.String(), "event", eventType, "error", err)
	}
}

// broadcastConversationEventToRecipients delivers eventType to an already-resolved recipient
// set (used by leave/dissolve/remove_member which resolve recipients before closing rows) and
// mirrors lifecycle events to outbound webhooks. Safe with a nil SSE hub.
func (s *Server) broadcastConversationEventToRecipients(ctx context.Context, pc *domain.PrincipalContext, convID uuid.UUID, eventType string, payload map[string]any, recipients map[uuid.UUID]struct{}) {
	if s == nil || pc == nil || convID == uuid.Nil {
		return
	}
	s.emitConversationLifecycleWebhook(ctx, pc.TenantID, convID, eventType, payload)
	if s.sse != nil {
		s.sse.BroadcastScoped(pc.TenantID, eventType, payload, recipients)
	}
}

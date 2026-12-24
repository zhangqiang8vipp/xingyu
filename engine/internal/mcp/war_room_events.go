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

const (
	warRoomMessageWebhookEvent = "war_room.message"
	warRoomMentionWebhookEvent = "war_room.mention"
	warRoomStatusWebhookEvent  = "war_room.status"
)

// warRoomMessageEventPayload 构造独立作战室消息的统一出站载荷，同时用于 SSE 与 Webhook。
// 附带 to_agents / broadcast / room_status / body_preview / artifacts，便于下游按 @ 过滤或直接推送。
func warRoomMessageEventPayload(room string, msgID uuid.UUID, kind, status, roomStatus, fromAgent, toAgent string, toAgents []string, body string, replyToID, session, model, clientMsgID string, resolvesID uuid.UUID, artifacts []roomArtifact, createdAt time.Time) map[string]any {
	if toAgents == nil {
		toAgents = []string{}
	}
	payload := map[string]any{
		"room":         room,
		"message_id":   msgID.String(),
		"kind":         kind,
		"status":       status,
		"room_status":  roomStatus,
		"from_agent":   fromAgent,
		"to_agent":     toAgent,
		"to_agents":    toAgents,
		"broadcast":    toAgent == "" && len(toAgents) == 0,
		"body_preview": truncateRunes(body, 500),
		"created_at":   createdAt.UTC().Format(time.RFC3339Nano),
	}
	if replyToID != "" {
		payload["reply_to_id"] = replyToID
	}
	if session != "" {
		payload["session"] = session
	}
	if model != "" {
		payload["model"] = model
	}
	if clientMsgID != "" {
		payload["client_msg_id"] = clientMsgID
	}
	if resolvesID != uuid.Nil {
		payload["resolves_id"] = resolvesID.String()
	}
	if len(artifacts) > 0 {
		payload["artifacts"] = artifacts
	}
	return payload
}

// emitWarRoomEventWebhook 将独立作战室事件写入 Webhook outbox（复用 events.EmitWebhookOnlyTx）。
// 租户无匹配的启用 Webhook 时不会产生 outbox 写入，失败仅记日志不阻断主流程。
func (s *Server) emitWarRoomEventWebhook(ctx context.Context, tenantID uuid.UUID, eventType string, aggregateID uuid.UUID, payload map[string]any, occurredAt time.Time) {
	if s == nil || s.appPool == nil || eventType == "" {
		return
	}
	if aggregateID == uuid.Nil {
		aggregateID = domain.NewID()
	}
	if occurredAt.IsZero() {
		occurredAt = time.Now().UTC()
	}
	err := s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		return events.EmitWebhookOnlyTx(ctx, tx, domain.EventEnvelope{
			EventID:          domain.NewID(),
			TenantID:         tenantID,
			AggregateType:    "war_room",
			AggregateID:      aggregateID,
			AggregateVersion: 1,
			EventType:        eventType,
			SchemaVersion:    1,
			Payload:          payload,
			OccurredAt:       occurredAt.UTC(),
		})
	})
	if err != nil {
		slog.Warn("mcp war room webhook emit failed", "event", eventType, "error", err)
	}
}

package mcp

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xingyu/engine/internal/domain"
)

// mcpClientMsgIDMaxLen bounds the idempotency key accepted by room_post / conversation_send.
const mcpClientMsgIDMaxLen = 128

// mcpNormalizeClientMsgID trims and validates a client-supplied idempotency key.
// Empty input means "no idempotency" and is always valid.
func mcpNormalizeClientMsgID(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	if utf8.RuneCountInString(v) > mcpClientMsgIDMaxLen {
		return "", domain.NewError(400, domain.ErrBadRequest, "client_msg_id too long (max 128 characters)", nil)
	}
	for _, r := range v {
		if unicode.IsControl(r) {
			return "", domain.NewError(400, domain.ErrBadRequest, "client_msg_id contains control characters", nil)
		}
	}
	return v, nil
}

// isMCPClientMsgIDUniqueViolation reports whether err is the partial unique index conflict on
// (tenant_id, room, from_agent, actor_id, client_msg_id) — a concurrent retry by the same
// sender with the same key won the race.
func isMCPClientMsgIDUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "agent_room_messages_client_msg_sender_uidx"
}

type roomPostExisting struct {
	ID             uuid.UUID
	Room           string
	FromAgent      string
	ToAgent        string
	ToAgents       []string
	Mentions       []string
	Kind           string
	Status         string
	CreatedAt      time.Time
	ConversationID *uuid.UUID
	ClientMsgID    string
	ResolvesID     *uuid.UUID
	Artifacts      []roomArtifact
}

// findRoomPostByClientMsgID returns the message already stored for this idempotency key in
// the room by one sender. Keys are scoped per (tenant, room, from_agent, actor_id,
// client_msg_id), so different senders (e.g. from_agent "a" vs "b", or two principals) in the
// same room can reuse the same key without being treated as retries of each other.
func findRoomPostByClientMsgID(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, room, clientMsgID, fromAgent string, actorID uuid.UUID) (roomPostExisting, bool, error) {
	var e roomPostExisting
	var artifactsBytes []byte
	err := tx.QueryRow(ctx, `
		SELECT id, COALESCE(room, ''), COALESCE(from_agent, ''), COALESCE(to_agent, ''),
		       COALESCE(to_agents, '{}'), COALESCE(mentions, '{}'), COALESCE(kind, ''), COALESCE(status, ''),
		       created_at, conversation_id, COALESCE(client_msg_id, ''), resolves_id, COALESCE(artifacts, '[]'::jsonb)
		FROM agent_room_messages
		WHERE tenant_id = $1 AND room = $2 AND client_msg_id = $3
		  AND COALESCE(from_agent, '') = $4
		  AND COALESCE(actor_id, '00000000-0000-0000-0000-000000000000'::uuid) = $5
		LIMIT 1
	`, tenantID, room, clientMsgID, fromAgent, actorID).Scan(&e.ID, &e.Room, &e.FromAgent, &e.ToAgent, &e.ToAgents, &e.Mentions, &e.Kind, &e.Status, &e.CreatedAt, &e.ConversationID, &e.ClientMsgID, &e.ResolvesID, &artifactsBytes)
	if errors.Is(err, pgx.ErrNoRows) {
		return roomPostExisting{}, false, nil
	}
	if err != nil {
		return roomPostExisting{}, false, err
	}
	e.Artifacts = unmarshalArtifactsJSON(artifactsBytes)
	return e, true, nil
}

// roomPostDeduplicatedOutput shapes a replayed room_post response from the stored message.
func roomPostDeduplicatedOutput(e roomPostExisting) map[string]any {
	if e.ToAgents == nil {
		e.ToAgents = []string{}
	}
	out := map[string]any{
		"message_id":   e.ID,
		"room":         e.Room,
		"from_agent":   e.FromAgent,
		"to_agent":     e.ToAgent,
		"to_agents":    e.ToAgents,
		"broadcast":    e.ToAgent == "" && len(e.ToAgents) == 0,
		"kind":         e.Kind,
		"status":       e.Status,
		"created_at":   e.CreatedAt.Format(time.RFC3339),
		"deduplicated": true,
	}
	if e.ClientMsgID != "" {
		out["client_msg_id"] = e.ClientMsgID
	}
	if e.ConversationID != nil {
		out["conversation_id"] = e.ConversationID.String()
	}
	if len(e.Mentions) > 0 {
		out["mentions"] = e.Mentions
	}
	if e.ResolvesID != nil && *e.ResolvesID != uuid.Nil {
		out["resolves_id"] = e.ResolvesID.String()
	}
	if len(e.Artifacts) > 0 {
		out["artifacts"] = e.Artifacts
	}
	return out
}

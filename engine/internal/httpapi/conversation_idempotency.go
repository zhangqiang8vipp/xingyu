package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xingyu/engine/internal/domain"
)

// ClientMsgIDMaxLen bounds the client-supplied idempotency key (client_msg_id) accepted on
// conversation message sends.
const ClientMsgIDMaxLen = 128

// normalizeClientMsgID trims and validates a client-supplied idempotency key.
// An empty key means "no idempotency" and is always valid.
func normalizeClientMsgID(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	if utf8.RuneCountInString(v) > ClientMsgIDMaxLen {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "client_msg_id too long (max 128 characters)", nil)
	}
	for _, r := range v {
		if unicode.IsControl(r) {
			return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "client_msg_id contains control characters", nil)
		}
	}
	return v, nil
}

// isClientMsgIDUniqueViolation reports whether err is the partial unique index conflict on
// (tenant_id, room, from_agent, actor_id, client_msg_id) — i.e. a concurrent send by the same
// sender with the same idempotency key won.
func isClientMsgIDUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "agent_room_messages_client_msg_sender_uidx"
}

// findConversationMessageByClientMsgID looks up an already-accepted message in the room by
// its idempotency key for one sender. Keys are scoped per (tenant, room, from_agent, actor_id,
// client_msg_id): REST sends always use from_agent='human' plus the acting principal id, so two
// different senders reusing the same key never see each other's message. Retracting a message
// clears its client_msg_id so the key is released and a later send with it creates a new message.
func findConversationMessageByClientMsgID(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, room, clientMsgID, fromAgent string, actorID uuid.UUID) (conversationMessage, bool, error) {
	row := tx.QueryRow(ctx, `
		SELECT `+conversationMessageCols+` FROM agent_room_messages
		WHERE tenant_id = $1 AND room = $2 AND client_msg_id = $3
		  AND COALESCE(from_agent, '') = $4
		  AND COALESCE(actor_id, '00000000-0000-0000-0000-000000000000'::uuid) = $5
		LIMIT 1
	`, tenantID, room, clientMsgID, fromAgent, actorID)
	m, err := scanConversationMessage(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return conversationMessage{}, false, nil
	}
	if err != nil {
		return conversationMessage{}, false, err
	}
	return m, true, nil
}

// conversationMessageSender is the REST sender identity used to scope client_msg_id lookups.
// REST inserts always store from_agent='human' and actor_id=pc.ActorID.
const conversationMessageSender = "human"

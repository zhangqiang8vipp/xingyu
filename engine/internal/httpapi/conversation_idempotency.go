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
// (tenant_id, room, client_msg_id) — i.e. a concurrent send with the same idempotency key won.
func isClientMsgIDUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "agent_room_messages_client_msg_uidx"
}

// findConversationMessageByClientMsgID looks up an already-accepted message in the room by
// its idempotency key. Messages are keyed per (tenant, room, client_msg_id).
func findConversationMessageByClientMsgID(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, room, clientMsgID string) (conversationMessage, bool, error) {
	row := tx.QueryRow(ctx, `
		SELECT `+conversationMessageCols+` FROM agent_room_messages
		WHERE tenant_id = $1 AND room = $2 AND client_msg_id = $3
		LIMIT 1
	`, tenantID, room, clientMsgID)
	m, err := scanConversationMessage(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return conversationMessage{}, false, nil
	}
	if err != nil {
		return conversationMessage{}, false, err
	}
	return m, true, nil
}

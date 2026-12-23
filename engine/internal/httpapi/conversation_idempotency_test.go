package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xingyu/engine/internal/domain"
)

func TestNormalizeClientMsgID(t *testing.T) {
	if got, err := normalizeClientMsgID(""); err != nil || got != "" {
		t.Fatalf("empty key: got %q, err %v", got, err)
	}
	if got, err := normalizeClientMsgID("   \t "); err != nil || got != "" {
		t.Fatalf("blank key: got %q, err %v", got, err)
	}
	if got, err := normalizeClientMsgID("  req-123  "); err != nil || got != "req-123" {
		t.Fatalf("trimmed key: got %q, err %v", got, err)
	}
	// 128 runes is the inclusive limit. "消" is 3 UTF-8 bytes: the limit counts characters, not bytes.
	exact := strings.Repeat("消", 128)
	if got, err := normalizeClientMsgID(exact); err != nil || got != exact {
		t.Fatalf("128-rune key should be accepted, got len=%d err=%v", len([]rune(got)), err)
	}
	_, err := normalizeClientMsgID(strings.Repeat("a", 129))
	var ae *domain.AppError
	if !errors.As(err, &ae) || ae.HTTPStatus != http.StatusBadRequest || !strings.Contains(ae.Message, "too long") {
		t.Fatalf("129-char key should be 400 too long, got %v", err)
	}
	for _, bad := range []string{"line1\nline2", "tab\tkey", "nul\x00key"} {
		_, err := normalizeClientMsgID(bad)
		if !errors.As(err, &ae) || ae.HTTPStatus != http.StatusBadRequest || !strings.Contains(ae.Message, "control characters") {
			t.Fatalf("control characters in %q should be 400, got %v", bad, err)
		}
	}
}

func TestIsClientMsgIDUniqueViolation(t *testing.T) {
	if isClientMsgIDUniqueViolation(nil) {
		t.Fatal("nil error must not be a unique violation")
	}
	if isClientMsgIDUniqueViolation(errors.New("boom")) {
		t.Fatal("plain error must not be a unique violation")
	}
	hit := &pgconn.PgError{Code: "23505", ConstraintName: "agent_room_messages_client_msg_sender_uidx"}
	if !isClientMsgIDUniqueViolation(hit) {
		t.Fatal("23505 on agent_room_messages_client_msg_sender_uidx should match")
	}
	if !isClientMsgIDUniqueViolation(wrappedErr{hit}) {
		t.Fatal("wrapped unique violation should match")
	}
	if isClientMsgIDUniqueViolation(&pgconn.PgError{Code: "23505", ConstraintName: "other_uidx"}) {
		t.Fatal("23505 on another constraint must not match")
	}
	if isClientMsgIDUniqueViolation(&pgconn.PgError{Code: "23505", ConstraintName: "agent_room_messages_client_msg_uidx"}) {
		t.Fatal("retired room-scoped index must not match")
	}
	if isClientMsgIDUniqueViolation(&pgconn.PgError{Code: "23503", ConstraintName: "agent_room_messages_client_msg_sender_uidx"}) {
		t.Fatal("other pg error code must not match")
	}
}

type wrappedErr struct{ err error }

func (w wrappedErr) Error() string { return "wrapped: " + w.err.Error() }
func (w wrappedErr) Unwrap() error { return w.err }

package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestParseConversationMarkUnreadFrom(t *testing.T) {
	if id, err := parseConversationMarkUnreadFrom(""); err != nil || id != uuid.Nil {
		t.Fatalf("blank from = %v err=%v, want nil uuid no error", id, err)
	}
	if id, err := parseConversationMarkUnreadFrom("   "); err != nil || id != uuid.Nil {
		t.Fatalf("spaced from = %v err=%v, want nil uuid no error", id, err)
	}
	want := uuid.New()
	if id, err := parseConversationMarkUnreadFrom(" " + strings.ToUpper(want.String()) + " "); err != nil || id != want {
		t.Fatalf("valid from = %v err=%v, want %s", id, err, want)
	}
	for _, bad := range []string{"nope", "123", uuid.Nil.String()} {
		_, err := parseConversationMarkUnreadFrom(bad)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "invalid message_id" {
			t.Fatalf("bad from %q err = %v, want 400 invalid message_id", bad, err)
		}
	}
}

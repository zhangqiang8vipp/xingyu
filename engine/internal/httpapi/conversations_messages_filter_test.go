package httpapi

import (
	"net/http"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func TestParseConversationOnlyOpen(t *testing.T) {
	for _, raw := range []string{"true", "TRUE", " True ", "1", " 1 "} {
		got, err := parseConversationOnlyOpen(raw)
		if err != nil || !got {
			t.Fatalf("only_open %q = %v err=%v, want true", raw, got, err)
		}
	}
	for _, raw := range []string{"", "   ", "false", "FALSE", " False ", "0", " 0 "} {
		got, err := parseConversationOnlyOpen(raw)
		if err != nil || got {
			t.Fatalf("only_open %q = %v err=%v, want false", raw, got, err)
		}
	}
	for _, bad := range []string{"yes", "no", "on", "off", "2", "truee", "open"} {
		_, err := parseConversationOnlyOpen(bad)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "only_open must be true or false" {
			t.Fatalf("bad only_open %q err = %v, want 400 only_open must be true or false", bad, err)
		}
	}
}

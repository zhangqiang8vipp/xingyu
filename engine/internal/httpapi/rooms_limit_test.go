package httpapi

import (
	"errors"
	"net/http"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func TestParseWarRoomLimit(t *testing.T) {
	good := map[string]int{
		"":      50,
		"   ":   50,
		"1":     1,
		"25":    25,
		" 100 ": 100,
		"+5":    5,
	}
	for raw, want := range good {
		got, err := parseWarRoomLimit(raw)
		if err != nil {
			t.Fatalf("parseWarRoomLimit(%q) unexpected error: %v", raw, err)
		}
		if got != want {
			t.Fatalf("parseWarRoomLimit(%q) = %d, want %d", raw, got, want)
		}
	}
	for _, raw := range []string{"0", "-3", "101", "500", "abc", "12abc", "1.5"} {
		got, err := parseWarRoomLimit(raw)
		if err == nil {
			t.Fatalf("parseWarRoomLimit(%q) = %d, want error", raw, got)
		}
		var appErr *domain.AppError
		if !errors.As(err, &appErr) {
			t.Fatalf("parseWarRoomLimit(%q) error type = %T, want *domain.AppError", raw, err)
		}
		if appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "limit must be between 1 and 100" {
			t.Fatalf("parseWarRoomLimit(%q) error = %d %q, want 400 limit must be between 1 and 100", raw, appErr.HTTPStatus, appErr.Message)
		}
	}
}

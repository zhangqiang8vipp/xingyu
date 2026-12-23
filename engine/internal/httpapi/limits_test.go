package httpapi

import (
	"errors"
	"net/http"
	"net/url"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func TestParseBoundedLimit(t *testing.T) {
	good := []struct {
		raw  string
		def  int
		max  int
		want int
	}{
		{"", 20, 50, 20},
		{"   ", 50, 200, 50},
		{"1", 20, 50, 1},
		{" 25 ", 20, 50, 25},
		{"50", 20, 50, 50},
		{"+5", 20, 50, 5},
		{"200", 50, 200, 200},
	}
	for _, tc := range good {
		got, err := parseBoundedLimit(tc.raw, tc.def, tc.max)
		if err != nil {
			t.Fatalf("parseBoundedLimit(%q, %d, %d) unexpected error: %v", tc.raw, tc.def, tc.max, err)
		}
		if got != tc.want {
			t.Fatalf("parseBoundedLimit(%q, %d, %d) = %d, want %d", tc.raw, tc.def, tc.max, got, tc.want)
		}
	}
	for _, tc := range []struct {
		raw string
		max int
	}{
		{"0", 50}, {"-3", 50}, {"51", 50}, {"101", 100}, {"201", 200}, {"abc", 50}, {"12abc", 50}, {"1.5", 50},
	} {
		got, err := parseBoundedLimit(tc.raw, 20, tc.max)
		if err == nil {
			t.Fatalf("parseBoundedLimit(%q, 20, %d) = %d, want error", tc.raw, tc.max, got)
		}
		var appErr *domain.AppError
		if !errors.As(err, &appErr) {
			t.Fatalf("parseBoundedLimit(%q) error type = %T, want *domain.AppError", tc.raw, err)
		}
		wantMsg := "limit must be between 1 and " + map[int]string{50: "50", 100: "100", 200: "200"}[tc.max]
		if appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != wantMsg {
			t.Fatalf("parseBoundedLimit(%q, 20, %d) error = %d %q, want 400 %q", tc.raw, tc.max, appErr.HTTPStatus, appErr.Message, wantMsg)
		}
	}
}

func TestDirectoryAndNotificationLimitsAreShared(t *testing.T) {
	// Sanity check that each endpoint parser surfaces the bounded-limit 400 before DB access.
	for name, err := range map[string]error{
		"notifications": func() error { _, e := parseNotificationListQuery(url.Values{"limit": {"201"}}); return e }(),
		"webhooks":      func() error { _, e := parseWebhookDeliveryListQuery(url.Values{"limit": {"101"}}); return e }(),
		"dead_letters":  func() error { _, e := parseOutboxDeadLetterQuery(url.Values{"limit": {"101"}}); return e }(),
	} {
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusBadRequest {
			t.Fatalf("%s limit error = %#v, want 400", name, err)
		}
	}
}

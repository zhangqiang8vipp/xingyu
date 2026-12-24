package httpapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

// parseRoomQueryParam bounds room keys on REST room / war-room read endpoints to 128 bytes.
func TestParseRoomQueryParam(t *testing.T) {
	if got, err := parseRoomQueryParam("  demo  "); err != nil || got != "demo" {
		t.Fatalf("parseRoomQueryParam simple: got %q err=%v", got, err)
	}
	if got, err := parseRoomQueryParam("   "); err != nil || got != "" {
		t.Fatalf("parseRoomQueryParam blank: got %q err=%v", got, err)
	}
	if got, err := parseRoomQueryParam(strings.Repeat("a", roomKeyMaxBytes)); err != nil || len(got) != roomKeyMaxBytes {
		t.Fatalf("parseRoomQueryParam at limit: got len=%d err=%v", len(got), err)
	}
	for _, over := range []string{
		strings.Repeat("a", roomKeyMaxBytes+1),
		"  " + strings.Repeat("a", roomKeyMaxBytes+1) + "  ",
		strings.Repeat("房", 43), // 129 bytes
	} {
		_, err := parseRoomQueryParam(over)
		var ae *domain.AppError
		if !errors.As(err, &ae) || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "room must be at most 128 bytes" {
			t.Errorf("parseRoomQueryParam overlong (len=%d): err=%v, want 400 room must be at most 128 bytes", len(over), err)
		}
	}
}

// roomActivity and roomList reject overlong room / cursor query params with 400 before touching
// the database (zero Router: any DB access would panic).
func TestRoomReadEndpointsRejectOverlongParams(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	over := strings.Repeat("a", roomKeyMaxBytes+1)
	cases := []struct {
		name   string
		path   string
		handle func(http.ResponseWriter, *http.Request, *domain.PrincipalContext)
		want   string
	}{
		{"roomActivity room", "/api/v1/rooms/activity?room=" + over, r.roomActivity, "room must be at most 128 bytes"},
		{"roomList cursor", "/api/v1/rooms?cursor=" + over, r.roomList, "invalid cursor"},
		{"roomList after", "/api/v1/rooms?after=" + over, r.roomList, "invalid cursor"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest("GET", tc.path, nil)
		rec := httptest.NewRecorder()
		tc.handle(rec, req, pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s: code=%d body=%s, want 400 %q", tc.name, rec.Code, rec.Body.String(), tc.want)
		}
	}
}

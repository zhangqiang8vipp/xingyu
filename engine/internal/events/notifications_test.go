package events

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestNormalizeNotificationLimit(t *testing.T) {
	cases := []struct {
		in, want int
	}{
		{-1, NotificationListDefaultLimit},
		{0, NotificationListDefaultLimit},
		{1, 1},
		{50, 50},
		{NotificationListMaxLimit, NotificationListMaxLimit},
		{NotificationListMaxLimit + 1, NotificationListMaxLimit},
		{100000, NotificationListMaxLimit},
	}
	for _, c := range cases {
		if got := normalizeNotificationLimit(c.in); got != c.want {
			t.Fatalf("normalizeNotificationLimit(%d) = %d, want %d", c.in, got, c.want)
		}
		if got := NormalizeNotificationLimit(c.in); got != c.want {
			t.Fatalf("NormalizeNotificationLimit(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestNotificationCursorRoundTripExported(t *testing.T) {
	at := time.Date(2026, 12, 23, 9, 30, 15, 123456789, time.FixedZone("CST", 8*3600))
	id := uuid.New()
	raw := EncodeNotificationCursor(at, id)
	gotAt, gotID, ok := DecodeNotificationCursor(raw)
	if !ok || !gotAt.Equal(at) || gotID != id {
		t.Fatalf("round trip failed: raw=%q at=%v id=%v ok=%v", raw, gotAt, gotID, ok)
	}
	for _, bad := range []string{"", "%%%", "bm90LWEtY3Vyc29y", raw + "x", strings.Repeat("A", NotificationCursorMaxBytes+1)} {
		if _, _, ok := DecodeNotificationCursor(bad); ok {
			t.Fatalf("DecodeNotificationCursor(%q) should fail", bad)
		}
	}
}

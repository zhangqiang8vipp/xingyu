package events

import "testing"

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
	}
}

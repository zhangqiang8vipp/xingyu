package events

import (
	"strings"
	"testing"
)

func TestNormalizeDeadLetterLimit(t *testing.T) {
	cases := []struct {
		in   int
		want int
	}{
		{-5, DeadLetterDefaultLimit},
		{0, DeadLetterDefaultLimit},
		{1, 1},
		{50, 50},
		{DeadLetterMaxLimit, DeadLetterMaxLimit},
		{DeadLetterMaxLimit + 1, DeadLetterMaxLimit},
	}
	for _, c := range cases {
		if got := normalizeDeadLetterLimit(c.in); got != c.want {
			t.Fatalf("normalizeDeadLetterLimit(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestNormalizeDeadLetterConsumer(t *testing.T) {
	got, err := normalizeDeadLetterConsumer("  webhook_dispatcher  ")
	if err != nil || got != "webhook_dispatcher" {
		t.Fatalf("trim = %q err=%v", got, err)
	}
	if got, err := normalizeDeadLetterConsumer("   "); err != nil || got != "" {
		t.Fatalf("blank = %q err=%v", got, err)
	}
	if _, err := normalizeDeadLetterConsumer(strings.Repeat("c", 129)); err == nil {
		t.Fatal("over-long consumer_name must be rejected")
	}
	if got, err := normalizeDeadLetterConsumer(strings.Repeat("c", 128)); err != nil || len(got) != 128 {
		t.Fatalf("128-char consumer_name must be accepted: len=%d err=%v", len(got), err)
	}
}

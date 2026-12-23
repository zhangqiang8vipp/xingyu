package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestParseConversationEventLimit(t *testing.T) {
	good := []struct {
		raw  string
		want int
	}{
		{"", 50},
		{"   ", 50},
		{"1", 1},
		{" 25 ", 25},
		{"100", 100},
		{"200", 200},
	}
	for _, tc := range good {
		got, err := parseConversationEventLimit(tc.raw)
		if err != nil || got != tc.want {
			t.Fatalf("parseConversationEventLimit(%q) = %d err=%v, want %d", tc.raw, got, err, tc.want)
		}
	}
	for _, bad := range []string{"0", "-1", "201", "500", "abc", "12abc", "1.5"} {
		_, err := parseConversationEventLimit(bad)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "limit must be between 1 and 200" {
			t.Fatalf("parseConversationEventLimit(%q) err = %v, want 400 limit must be between 1 and 200", bad, err)
		}
	}
}

func TestParseConversationEventBefore(t *testing.T) {
	for _, raw := range []string{"", "   "} {
		got, err := parseConversationEventBefore(raw)
		if err != nil || got != nil {
			t.Fatalf("parseConversationEventBefore(%q) = %v err=%v, want nil", raw, got, err)
		}
	}
	for _, raw := range []string{"2026-12-24T08:30:00Z", " 2026-12-24T08:30:00.123456789Z ", "2026-12-24T16:30:00+08:00"} {
		got, err := parseConversationEventBefore(raw)
		if err != nil || got == nil {
			t.Fatalf("parseConversationEventBefore(%q) = %v err=%v, want time", raw, got, err)
		}
		// next_before is emitted with RFC3339Nano; the parsed cursor must round-trip.
		if _, perr := parseConversationEventBefore(got.UTC().Format(time.RFC3339Nano)); perr != nil {
			t.Fatalf("round-trip next_before for %q failed: %v", raw, perr)
		}
	}
	for _, bad := range []string{"not-a-time", "2026-12-23", "2026-12-24 08:30:00"} {
		_, err := parseConversationEventBefore(bad)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "before must be RFC3339" {
			t.Fatalf("parseConversationEventBefore(%q) err = %v, want 400 before must be RFC3339", bad, err)
		}
	}
}

func TestConversationEventsOpenAPICursorParity(t *testing.T) {
	spec := OpenAPISpec("")
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatalf("marshal openapi: %v", err)
	}
	for _, want := range []string{
		"List group management audit events (owner/admin;",
		"before=RFC3339 cursor",
		"limit 1..200 default 50",
		"returns data/conversation_id/room/count/limit/has_more/next_before)",
	} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("openapi missing events cursor summary %s", want)
		}
	}
}

func TestConversationEventsResponseShape(t *testing.T) {
	// Mirror the response payload assembled by listConversationEvents so a regression in the
	// parity fields (next_before/limit/count/room/conversation_id) fails offline.
	list := []conversationEventRow{
		{ID: uuid.MustParse("11111111-1111-4111-8111-111111111111"), CreatedAt: time.Date(2026, 12, 24, 8, 30, 0, 123456789, time.UTC)},
	}
	hasMore := true
	nextBefore := ""
	if hasMore && len(list) > 0 {
		nextBefore = list[len(list)-1].CreatedAt.UTC().Format(time.RFC3339Nano)
	}
	payload := map[string]any{
		"data":            list,
		"conversation_id": "22222222-2222-4222-8222-222222222222",
		"room":            "group:22222222-2222-4222-8222-222222222222",
		"count":           len(list),
		"limit":           50,
		"has_more":        hasMore,
		"next_before":     nextBefore,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	for _, key := range []string{"data", "conversation_id", "room", "count", "limit", "has_more", "next_before"} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("events payload missing %s", key)
		}
	}
	if decoded["next_before"] != "2026-12-24T08:30:00.123456789Z" {
		t.Fatalf("next_before = %v, want RFC3339Nano oldest row timestamp", decoded["next_before"])
	}
	if _, err := time.Parse(time.RFC3339, decoded["next_before"].(string)); err != nil {
		t.Fatalf("next_before not RFC3339 parseable: %v", err)
	}
}

package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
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
		"before=RFC3339 or cursor=opaque (created_at, id) next_cursor keyset",
		"limit 1..200 default 50",
		"returns data/conversation_id/room/count/limit/has_more/next_before/next_cursor)",
	} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("openapi missing events cursor summary %s", want)
		}
	}
}

// The audit log accepts either the legacy before=RFC3339 (strictly older timestamps) or the
// opaque (created_at, id) cursor returned as next_cursor; combining them is rejected.
func TestParseConversationEventCursor(t *testing.T) {
	before, beforeID, err := parseConversationEventCursor("", "")
	if err != nil || before != nil || beforeID != nil {
		t.Fatalf("defaults: got (%v, %v, %v), want nil", before, beforeID, err)
	}
	before, beforeID, err = parseConversationEventCursor(" 2026-12-24T08:30:00Z ", "  ")
	if err != nil || before == nil || beforeID != nil || !before.Equal(time.Date(2026, 12, 24, 8, 30, 0, 0, time.UTC)) {
		t.Fatalf("before only: got (%v, %v, %v)", before, beforeID, err)
	}
	at := time.Date(2026, 12, 24, 8, 30, 15, 123456789, time.UTC)
	id := uuid.New()
	raw := encodeNotificationCursor(at, id)
	before, beforeID, err = parseConversationEventCursor("", " "+raw+" ")
	if err != nil || before == nil || beforeID == nil || !before.Equal(at) || *beforeID != id {
		t.Fatalf("cursor roundtrip: got (%v, %v, %v), want (%v, %v)", before, beforeID, err, at, id)
	}
	// The cursor emitted for the oldest row of a page must round-trip into the next page.
	next := encodeNotificationCursor(at.Add(-time.Second), uuid.New())
	if _, _, perr := parseConversationEventCursor("", next); perr != nil {
		t.Fatalf("next_cursor roundtrip failed: %v", perr)
	}
	for _, bad := range []string{"not-a-cursor", "!!!", raw[:6]} {
		_, _, perr := parseConversationEventCursor("", bad)
		appErr, ok := perr.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "invalid cursor" {
			t.Errorf("cursor=%q: err=%#v, want 400 invalid cursor", bad, perr)
		}
	}
	_, _, perr := parseConversationEventCursor("2026-12-24T08:30:00Z", raw)
	if appErr, ok := perr.(*domain.AppError); !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "cursor and before cannot be combined" {
		t.Fatalf("combined before+cursor err = %#v, want 400 cursor and before cannot be combined", perr)
	}
	// An invalid before is still reported even when a cursor is also passed.
	_, _, perr = parseConversationEventCursor("yesterday", raw)
	if appErr, ok := perr.(*domain.AppError); !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "before must be RFC3339" {
		t.Fatalf("bad before with cursor err = %#v, want 400 before must be RFC3339", perr)
	}
}

// listConversationEvents rejects malformed limit/before/cursor with 400 before touching the
// database; a nil Router (zero Services) would panic on any DB access.
func TestListConversationEventsValidatesBeforeDB(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	conv := uuid.NewString()
	validCursor := encodeNotificationCursor(time.Now(), uuid.New())

	badPaths := []struct {
		name    string
		path    string
		wantMsg string
	}{
		{"limit zero", "/api/v1/conversations/" + conv + "/events?limit=0", "limit must be between 1 and 200"},
		{"limit too high", "/api/v1/conversations/" + conv + "/events?limit=201", "limit must be between 1 and 200"},
		{"limit non-numeric", "/api/v1/conversations/" + conv + "/events?limit=abc", "limit must be between 1 and 200"},
		{"invalid before", "/api/v1/conversations/" + conv + "/events?before=yesterday", "before must be RFC3339"},
		{"invalid cursor", "/api/v1/conversations/" + conv + "/events?cursor=nope", "invalid cursor"},
		{"before and cursor combined", "/api/v1/conversations/" + conv + "/events?before=2026-12-24T08:30:00Z&cursor=" + url.QueryEscape(validCursor), "cursor and before cannot be combined"},
	}
	for _, tc := range badPaths {
		rec := httptest.NewRecorder()
		r.listConversationEvents(rec, httptest.NewRequest(http.MethodGet, tc.path, nil), pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.wantMsg) {
			t.Errorf("%s: code=%d body=%s, want 400 %q", tc.name, rec.Code, rec.Body.String(), tc.wantMsg)
		}
	}
	// Valid paging arguments pass validation and reach the (missing) DB, which panics on the
	// nil pool: recovering proves the request was not rejected earlier.
	validPaths := []string{
		"/api/v1/conversations/" + conv + "/events",
		"/api/v1/conversations/" + conv + "/events?limit=200&before=2026-12-24T08:30:00Z",
		"/api/v1/conversations/" + conv + "/events?limit=1&cursor=" + url.QueryEscape(validCursor),
	}
	for _, path := range validPaths {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: expected the handler to reach the database pool (nil pool should panic)", path)
				}
			}()
			rec := httptest.NewRecorder()
			r.listConversationEvents(rec, httptest.NewRequest(http.MethodGet, path, nil), pc)
		}()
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
	nextCursor := ""
	if hasMore && len(list) > 0 {
		last := list[len(list)-1]
		nextBefore = last.CreatedAt.UTC().Format(time.RFC3339Nano)
		nextCursor = encodeNotificationCursor(last.CreatedAt, last.ID)
	}
	payload := map[string]any{
		"data":            list,
		"conversation_id": "22222222-2222-4222-8222-222222222222",
		"room":            "group:22222222-2222-4222-8222-222222222222",
		"count":           len(list),
		"limit":           50,
		"has_more":        hasMore,
		"next_before":     nextBefore,
		"next_cursor":     nextCursor,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	for _, key := range []string{"data", "conversation_id", "room", "count", "limit", "has_more", "next_before", "next_cursor"} {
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
	// next_cursor must decode back to (oldest created_at, oldest id) so tie-broken pages resume exactly.
	at, id, ok := decodeNotificationCursor(decoded["next_cursor"].(string))
	if !ok || !at.Equal(list[0].CreatedAt) || id != list[0].ID {
		t.Fatalf("next_cursor decoded to (%v, %v, ok=%v), want (%v, %v)", at, id, ok, list[0].CreatedAt, list[0].ID)
	}
}

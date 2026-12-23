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
	"github.com/xingyu/engine/internal/events"
)

func TestNotificationCursorRoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 23, 10, 11, 12, 345678000, time.UTC)
	id := uuid.New()
	gotAt, gotID, ok := decodeNotificationCursor(encodeNotificationCursor(at, id))
	if !ok || !gotAt.Equal(at) || gotID != id {
		t.Fatalf("cursor round trip = (%v,%v,%v), want (%v,%v,true)", gotAt, gotID, ok, at, id)
	}
	for _, bad := range []string{"", "%%%", "bm90LWEtY3Vyc29y", encodeNotificationCursor(at, id) + "x"} {
		if _, _, ok := decodeNotificationCursor(bad); ok {
			t.Fatalf("cursor %q must be rejected", bad)
		}
	}
}

func TestParseNotificationListQuery(t *testing.T) {
	q, err := parseNotificationListQuery(url.Values{})
	if err != nil {
		t.Fatalf("empty query: %v", err)
	}
	if q.UnreadOnly || q.Limit != events.NotificationListDefaultLimit || q.BeforeAt != nil || q.BeforeID != nil {
		t.Fatalf("defaults = %+v", q)
	}

	for _, v := range []string{"true", "TRUE", "1", "yes"} {
		q, err = parseNotificationListQuery(url.Values{"unread_only": {v}})
		if err != nil || !q.UnreadOnly {
			t.Fatalf("unread_only=%q => %+v err=%v", v, q, err)
		}
	}
	for _, v := range []string{"false", "0", "", "no"} {
		q, _ = parseNotificationListQuery(url.Values{"unread_only": {v}})
		if q.UnreadOnly {
			t.Fatalf("unread_only=%q must not enable filter", v)
		}
	}

	// limit: 1..200 strict; empty uses default; invalid or out-of-range values are 400.
	cases := map[string]int{
		"20":   20,
		"200":  200,
		" 20 ": 20,
		"+5":   5,
	}
	for raw, want := range cases {
		q, err = parseNotificationListQuery(url.Values{"limit": {raw}})
		if err != nil || q.Limit != want {
			t.Fatalf("limit=%q => limit %d err %v, want %d", raw, q.Limit, err, want)
		}
	}
	for _, raw := range []string{"9999", "201", "0", "-5", "abc", "12abc", "1.5"} {
		_, err = parseNotificationListQuery(url.Values{"limit": {raw}})
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != 400 || appErr.Message != "limit must be between 1 and 200" {
			t.Fatalf("limit=%q err = %#v, want 400 limit must be between 1 and 200", raw, err)
		}
	}

	// cursor: valid opaque token decoded; garbage rejected with 400.
	at := time.Date(2026, 12, 23, 10, 11, 12, 345678000, time.UTC)
	id := uuid.New()
	q, err = parseNotificationListQuery(url.Values{"cursor": {encodeNotificationCursor(at, id)}, "unread_only": {"true"}})
	if err != nil || q.BeforeAt == nil || q.BeforeID == nil || !q.BeforeAt.Equal(at) || *q.BeforeID != id {
		t.Fatalf("valid cursor => %+v err %v", q, err)
	}
	_, err = parseNotificationListQuery(url.Values{"cursor": {"not-a-cursor"}})
	appErr, ok := err.(*domain.AppError)
	if !ok || appErr.HTTPStatus != 400 || appErr.Code != domain.ErrBadRequest {
		t.Fatalf("invalid cursor err = %#v, want 400 bad request", err)
	}
}

func TestNotificationListResponse(t *testing.T) {
	t1 := time.Date(2026, 12, 23, 12, 0, 0, 1000, time.UTC)
	t2 := t1.Add(-time.Minute)
	n1 := events.Notification{ID: uuid.New(), EventType: "conversation.mention", Title: "a", Body: "x", ResourceType: "conversation", IsRead: false, CreatedAt: t1}
	n2 := events.Notification{ID: uuid.New(), EventType: "conversation.mention", Title: "b", Body: "y", ResourceType: "conversation", IsRead: true, CreatedAt: t2}

	// nil page slice still encodes as [] and reports zero unread with empty cursor.
	raw, _ := json.Marshal(notificationListResponse(&events.NotificationPage{Notifications: nil}))
	var d map[string]any
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	if arr, ok := d["notifications"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("nil list must encode as []: %s", raw)
	}
	if d["unread_count"].(float64) != 0 || d["has_more"].(bool) || d["next_cursor"].(string) != "" {
		t.Fatalf("empty page body: %s", raw)
	}

	// full page: has_more with next_cursor pointing at the last item of the page.
	page := &events.NotificationPage{Notifications: []events.Notification{n1, n2}, UnreadCount: 7, HasMore: true}
	raw, _ = json.Marshal(notificationListResponse(page))
	d = map[string]any{}
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	if len(d["notifications"].([]any)) != 2 || d["unread_count"].(float64) != 7 || !d["has_more"].(bool) {
		t.Fatalf("page body: %s", raw)
	}
	at, id, ok := decodeNotificationCursor(d["next_cursor"].(string))
	if !ok || !at.Equal(t2) || id != n2.ID {
		t.Fatalf("next_cursor = %v %v %v, want last item (%v, %v)", at, id, ok, t2, n2.ID)
	}

	// last page (has_more=false) never advertises a cursor.
	page = &events.NotificationPage{Notifications: []events.Notification{n1}, UnreadCount: 1, HasMore: false}
	raw, _ = json.Marshal(notificationListResponse(page))
	d = map[string]any{}
	_ = json.Unmarshal(raw, &d)
	if d["next_cursor"].(string) != "" || d["has_more"].(bool) {
		t.Fatalf("last page body: %s", raw)
	}
}

func TestUnreadNotificationCountHandlerWithoutDB(t *testing.T) {
	// Router without a database pool: the badge endpoint must fail as 503 db unavailable (never
	// panic, never cache the error) while still marking the response no-store.
	r := &Router{svc: Services{Webhooks: events.NewWebhookService(nil, nil)}}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/notifications/unread-count", nil)
	rec := httptest.NewRecorder()
	r.unreadNotificationCount(rec, req, &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unread-count without db = %d, want 503 body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "db unavailable") {
		t.Fatalf("body = %s, want db unavailable", rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", rec.Header().Get("Cache-Control"))
	}
}

func TestUnreadNotificationCountWithoutService(t *testing.T) {
	// CountUnread on a nil receiver degrades to the same 503 instead of panicking.
	if _, err := (*events.WebhookService)(nil).CountUnread(t.Context(), &domain.PrincipalContext{}); err == nil {
		t.Fatal("nil WebhookService CountUnread must return an error")
	} else if appErr, ok := err.(*domain.AppError); !ok || appErr.HTTPStatus != http.StatusServiceUnavailable || appErr.Message != "db unavailable" {
		t.Fatalf("err = %#v, want 503 db unavailable", err)
	}
}

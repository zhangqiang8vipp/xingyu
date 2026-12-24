package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
)

func webhookListAdminPC() *domain.PrincipalContext {
	return &domain.PrincipalContext{
		RequestID:  "req-webhook-list-test",
		TenantID:   uuid.New(),
		TenantRole: "owner",
		Scopes:     map[string]bool{"admin": true},
	}
}

// TestParseWebhookListQuery pins the query contract of GET /api/v1/webhooks: default page size
// 50, explicit limit in 1..200, and an opaque keyset cursor reusing the shared notification
// cursor format. Malformed or oversized cursors are rejected with 400 invalid cursor.
func TestParseWebhookListQuery(t *testing.T) {
	if events.WebhookListDefaultLimit != 50 || events.WebhookListMaxLimit != 200 {
		t.Fatalf("webhook list limits = %d/%d, want 50/200", events.WebhookListDefaultLimit, events.WebhookListMaxLimit)
	}
	q, err := parseWebhookListQuery(url.Values{})
	if err != nil || q.Limit != events.WebhookListDefaultLimit || q.BeforeAt != nil || q.BeforeID != nil {
		t.Fatalf("default query = %+v err=%v", q, err)
	}
	for _, tc := range []struct {
		raw  string
		want int
	}{{"1", 1}, {"50", 50}, {"200", 200}, {" 25 ", 25}} {
		q, err := parseWebhookListQuery(url.Values{"limit": {tc.raw}})
		if err != nil || q.Limit != tc.want {
			t.Fatalf("limit=%q query=%+v err=%v, want %d", tc.raw, q, err, tc.want)
		}
	}
	for _, raw := range []string{"0", "-1", "201", "abc", "1.5"} {
		_, err := parseWebhookListQuery(url.Values{"limit": {raw}})
		if err == nil {
			t.Fatalf("limit=%q accepted, want 400", raw)
		}
		rec := httptest.NewRecorder()
		domain.WriteError(rec, "req", err)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("limit=%q status = %d, want 400", raw, rec.Code)
		}
		if msg := decodeBodyConsistencyError(t, rec); msg != "limit must be between 1 and 200" {
			t.Fatalf("limit=%q message = %q", raw, msg)
		}
	}
	at := time.Date(2026, 12, 24, 12, 0, 0, 123456789, time.UTC)
	id := uuid.New()
	cur := events.EncodeNotificationCursor(at, id)
	q, err = parseWebhookListQuery(url.Values{"cursor": {cur}, "limit": {"10"}})
	if err != nil || q.BeforeAt == nil || q.BeforeID == nil || !q.BeforeAt.Equal(at) || *q.BeforeID != id || q.Limit != 10 {
		t.Fatalf("cursor query = %+v err=%v", q, err)
	}
	for _, raw := range []string{"not-a-cursor", "!!!", strings.Repeat("A", events.NotificationCursorMaxBytes+1)} {
		_, err := parseWebhookListQuery(url.Values{"cursor": {raw}})
		if err == nil {
			t.Fatalf("cursor=%q accepted, want 400", raw)
		}
		rec := httptest.NewRecorder()
		domain.WriteError(rec, "req", err)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("cursor=%q status = %d, want 400", raw, rec.Code)
		}
		if msg := decodeBodyConsistencyError(t, rec); msg != "invalid cursor" {
			t.Fatalf("cursor=%q message = %q", raw, msg)
		}
	}
}

// TestListWebhooksValidatesQueryBeforeDB checks the admin gate runs before query parsing, the
// limit/cursor validation runs before any database access, and a valid query degrades to 503
// db unavailable when no webhook service / pool is configured (nil receiver must not panic).
func TestListWebhooksValidatesQueryBeforeDB(t *testing.T) {
	r := &Router{}
	admin := webhookListAdminPC()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/webhooks?limit=999&cursor=bad", nil)
	r.listWebhooks(rec, req, &domain.PrincipalContext{Scopes: map[string]bool{"knowledge.read": true}, TenantRole: "member"})
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "SCOPE_INSUFFICIENT") {
		t.Fatalf("non-admin = %d body=%s, want 403 SCOPE_INSUFFICIENT", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("non-admin Cache-Control = %q, want no-store", got)
	}

	for _, tc := range []struct {
		target string
		want   string
	}{
		{"/api/v1/webhooks?limit=0", "limit must be between 1 and 200"},
		{"/api/v1/webhooks?limit=201", "limit must be between 1 and 200"},
		{"/api/v1/webhooks?limit=abc", "limit must be between 1 and 200"},
		{"/api/v1/webhooks?cursor=bad", "invalid cursor"},
	} {
		rec := httptest.NewRecorder()
		r.listWebhooks(rec, httptest.NewRequest(http.MethodGet, tc.target, nil), admin)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d body=%s, want 400", tc.target, rec.Code, rec.Body.String())
		}
		if msg := decodeBodyConsistencyError(t, rec); msg != tc.want {
			t.Fatalf("%s: message = %q, want %q", tc.target, msg, tc.want)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("%s: Cache-Control = %q, want no-store", tc.target, got)
		}
	}

	for _, target := range []string{"/api/v1/webhooks", "/api/v1/webhooks?limit=10", "/api/v1/webhooks?cursor=" + url.QueryEscape(events.EncodeNotificationCursor(time.Now().UTC(), uuid.New()))} {
		rec := httptest.NewRecorder()
		r.listWebhooks(rec, httptest.NewRequest(http.MethodGet, target, nil), admin)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "db unavailable") {
			t.Fatalf("%s: status = %d body=%s, want 503 db unavailable", target, rec.Code, rec.Body.String())
		}
	}
}

// TestListWebhooksNilPoolReturnsServiceUnavailable checks the service itself guards a nil pool
// instead of panicking inside WithTenantTx.
func TestListWebhooksNilPoolReturnsServiceUnavailable(t *testing.T) {
	svc := events.NewWebhookService(nil, nil)
	page, err := svc.ListWebhooks(context.Background(), &domain.PrincipalContext{TenantID: uuid.New()}, events.WebhookListOptions{})
	if err == nil || !strings.Contains(err.Error(), "db unavailable") {
		t.Fatalf("nil pool ListWebhooks = %+v err=%v, want db unavailable", page, err)
	}
	var nilSvc *events.WebhookService
	if _, err := nilSvc.ListWebhooks(context.Background(), &domain.PrincipalContext{TenantID: uuid.New()}, events.WebhookListOptions{}); err == nil || !strings.Contains(err.Error(), "db unavailable") {
		t.Fatalf("nil service ListWebhooks err=%v, want db unavailable", err)
	}
}

// TestWebhookListResponse pins the response shape of GET /api/v1/webhooks: an empty page
// serializes webhooks as [] (never null), total comes from the page, and next_cursor is the
// (created_at, id) cursor of the last item only when has_more is true.
func TestWebhookListResponse(t *testing.T) {
	raw, err := json.Marshal(webhookListResponse(&events.WebhookPage{}))
	if err != nil {
		t.Fatalf("marshal empty page: %v", err)
	}
	var empty struct {
		Webhooks   []json.RawMessage `json:"webhooks"`
		Total      int64             `json:"total"`
		HasMore    bool              `json:"has_more"`
		NextCursor string            `json:"next_cursor"`
	}
	if err := json.Unmarshal(raw, &empty); err != nil {
		t.Fatalf("unmarshal empty page: %v (%s)", err, raw)
	}
	if empty.Webhooks == nil || len(empty.Webhooks) != 0 {
		t.Fatalf("empty webhooks = %#v (%s), want []", empty.Webhooks, raw)
	}
	if empty.Total != 0 || empty.HasMore || empty.NextCursor != "" {
		t.Fatalf("empty page = %+v (%s)", empty, raw)
	}
	// A nil slice on the page must still serialize as [].
	if body := webhookListResponse(&events.WebhookPage{Webhooks: nil}); !strings.Contains(mustJSON(t, body), `"webhooks":[]`) {
		t.Fatalf("nil list body = %s, want webhooks []", mustJSON(t, body))
	}
	// HasMore with no rows must not emit a cursor.
	if body := webhookListResponse(&events.WebhookPage{HasMore: true, Total: 3}); body["next_cursor"] != "" {
		t.Fatalf("HasMore empty next_cursor = %v, want empty", body["next_cursor"])
	}

	t1 := time.Date(2026, 12, 24, 11, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 24, 12, 0, 0, 500, time.UTC)
	id1, id2 := uuid.New(), uuid.New()
	lastID := uuid.New()
	page := &events.WebhookPage{
		Webhooks: []events.Webhook{
			{ID: id1, CreatedAt: t1, SubscribedEvents: []string{}, ConversationIDs: []uuid.UUID{}},
			{ID: id2, CreatedAt: t2, SubscribedEvents: []string{}, ConversationIDs: []uuid.UUID{}},
		},
		HasMore: true,
		Total:   7,
	}
	body := webhookListResponse(page)
	if body["total"] != int64(7) || body["has_more"] != true {
		t.Fatalf("page flags = total %v has_more %v", body["total"], body["has_more"])
	}
	cur, ok := body["next_cursor"].(string)
	if !ok || cur == "" {
		t.Fatalf("next_cursor = %#v, want non-empty string", body["next_cursor"])
	}
	at, id, ok := events.DecodeNotificationCursor(cur)
	if !ok || !at.Equal(t2) || id != id2 {
		t.Fatalf("next_cursor decodes to (%v, %v) ok=%v, want (%v, %v)", at, id, ok, t2, id2)
	}
	// Advance cursor past the last row of the page (the cursor must never point at the probe row);
	// the last id is id2, not the unrelated lastID used to prove no other id leaks in.
	if id == lastID {
		t.Fatal("next_cursor unexpectedly used unrelated id")
	}
	page.HasMore = false
	if got := webhookListResponse(page)["next_cursor"]; got != "" {
		t.Fatalf("last page next_cursor = %v, want empty", got)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

// TestWebhookListPagingWireGuard pins the paged query: the service filters with an exclusive
// (created_at, id) keyset cursor, fetches limit+1 rows to detect has_more, counts the tenant
// total, and the handler passes the parsed options through and serializes the page.
func TestWebhookListPagingWireGuard(t *testing.T) {
	svcSrc, err := os.ReadFile("../events/webhook_manage.go")
	if err != nil {
		t.Fatalf("read webhook_manage.go: %v", err)
	}
	svc := strings.ReplaceAll(string(svcSrc), "\r\n", "\n")
	for _, check := range []struct {
		needle string
		want   int
	}{
		{"WebhookListDefaultLimit = 50", 1},
		{"WebhookListMaxLimit = 200", 1},
		{"func (w *WebhookService) ListWebhooks(ctx context.Context, pc *domain.PrincipalContext, opts WebhookListOptions) (*WebhookPage, error)", 1},
		{"if w == nil || w.appPool == nil {", 1},
		{"AND ($2::timestamptz IS NULL OR (created_at, id) < ($2::timestamptz, $3::uuid))", 1},
		{"ORDER BY created_at DESC, id DESC", 1},
		{"LIMIT $4", 1},
		{"limit+1", 1},
		{"if len(page.Webhooks) > limit {", 1},
		{"SELECT COUNT(*) FROM webhooks WHERE tenant_id = $1", 1},
		{"FROM webhooks\n\t\t\tWHERE tenant_id = $1\n\t\t\tORDER BY created_at DESC, id DESC", 0},
	} {
		if got := strings.Count(svc, check.needle); got != check.want {
			t.Errorf("webhook_manage.go count(%q) = %d, want %d", check.needle, got, check.want)
		}
	}

	apiSrc, err := os.ReadFile("webhooks.go")
	if err != nil {
		t.Fatalf("read webhooks.go: %v", err)
	}
	api := strings.ReplaceAll(string(apiSrc), "\r\n", "\n")
	for _, check := range []struct {
		needle string
		want   int
	}{
		{"parseWebhookListQuery(req.URL.Query())", 1},
		{"r.svc.Webhooks.ListWebhooks(req.Context(), pc, events.WebhookListOptions{", 1},
		{"Limit:    q.Limit,", 2},
		{"BeforeAt: q.BeforeAt,", 2},
		{"BeforeID: q.BeforeID,", 2},
		{"webhookListResponse(page)", 1},
		{`"webhooks":    list,`, 1},
		{`"total":       page.Total,`, 2},
		{`"has_more":    page.HasMore,`, 2},
		{`"next_cursor": nextCursor,`, 2},
		{"encodeNotificationCursor(last.CreatedAt, last.ID)", 1},
		{"parseBoundedLimit(q.Get(\"limit\"), events.WebhookListDefaultLimit, events.WebhookListMaxLimit)", 1},
		{"\"invalid cursor\", nil", 2},
		{"map[string]any{\"webhooks\": hooks, \"total\": len(hooks)}", 0},
	} {
		if got := strings.Count(api, check.needle); got != check.want {
			t.Errorf("webhooks.go count(%q) = %d, want %d", check.needle, got, check.want)
		}
	}
}

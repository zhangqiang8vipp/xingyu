package httpapi

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// TestCategoryListCursorCodec pins the opaque cursor format of GET /api/v1/categories:
// base64url("v1|<sort_order>|<unix_nano>|<uuid>") round-trips (including negative sort
// orders), and malformed, oversized, wrong-version or incomplete cursors are rejected.
func TestCategoryListCursorCodec(t *testing.T) {
	if categoryListDefaultLimit != 50 || categoryListMaxLimit != 200 {
		t.Fatalf("category list limits = %d/%d, want 50/200", categoryListDefaultLimit, categoryListMaxLimit)
	}
	if categoryListCursorMaxBytes != 256 {
		t.Fatalf("category cursor max bytes = %d, want 256", categoryListCursorMaxBytes)
	}
	id := uuid.New()
	at := time.Date(2026, 12, 24, 12, 0, 0, 123456789, time.UTC)
	for _, want := range []categoryListCursor{
		{sortOrder: 0, createdAt: at, id: id},
		{sortOrder: 7, createdAt: at.Truncate(time.Microsecond), id: id},
		{sortOrder: -3, createdAt: time.Unix(0, 0).UTC(), id: id},
	} {
		raw := encodeCategoryListCursor(want)
		got, ok := decodeCategoryListCursor(raw)
		if !ok {
			t.Fatalf("decode(%q) failed", raw)
		}
		if got.sortOrder != want.sortOrder || !got.createdAt.Equal(want.createdAt) || got.id != want.id {
			t.Fatalf("roundtrip = %+v, want %+v", got, want)
		}
	}

	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	oversize := strings.Repeat("A", categoryListCursorMaxBytes+1)
	bad := []string{
		"",
		"   ",
		"not-a-cursor",
		"!!!",
		oversize,
		enc("v2|0|123|" + id.String()),
		enc("v1||123|" + id.String()),
		enc("v1|0||" + id.String()),
		enc("v1|0|123|"),
		enc("v1|0|123|" + id.String() + "|extra"),
		enc("v1|abc|123|" + id.String()),
		enc("v1|0|abc|" + id.String()),
		enc("v1|0|-1|" + id.String()),
		enc("v1|0|123|not-a-uuid"),
		enc("v1|0|123|" + uuid.Nil.String()),
	}
	for _, raw := range bad {
		if _, ok := decodeCategoryListCursor(raw); ok {
			t.Fatalf("decode(%q) accepted, want rejected", raw)
		}
	}
}

// TestParseCategoryListQuery pins the query contract of GET /api/v1/categories: default
// page size 50, explicit limit in 1..200 (bad values 400 limit must be between 1 and 200),
// and an optional opaque cursor (bad values 400 invalid cursor).
func TestParseCategoryListQuery(t *testing.T) {
	q, err := parseCategoryListQuery(url.Values{})
	if err != nil || q.Limit != categoryListDefaultLimit || q.Cursor != nil {
		t.Fatalf("default query = %+v err=%v", q, err)
	}
	for _, tc := range []struct {
		raw  string
		want int
	}{{"1", 1}, {"50", 50}, {"200", 200}, {" 25 ", 25}} {
		q, err := parseCategoryListQuery(url.Values{"limit": {tc.raw}})
		if err != nil || q.Limit != tc.want {
			t.Fatalf("limit=%q query=%+v err=%v, want %d", tc.raw, q, err, tc.want)
		}
	}
	for _, raw := range []string{"0", "-1", "201", "abc", "1.5"} {
		_, err := parseCategoryListQuery(url.Values{"limit": {raw}})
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
	at := time.Date(2026, 12, 24, 12, 0, 0, 123456000, time.UTC)
	id := uuid.New()
	cur := encodeCategoryListCursor(categoryListCursor{sortOrder: 4, createdAt: at, id: id})
	q, err = parseCategoryListQuery(url.Values{"cursor": {" " + cur + " "}, "limit": {"10"}})
	if err != nil || q.Cursor == nil || q.Limit != 10 {
		t.Fatalf("cursor query = %+v err=%v", q, err)
	}
	if q.Cursor.sortOrder != 4 || !q.Cursor.createdAt.Equal(at) || q.Cursor.id != id {
		t.Fatalf("cursor position = %+v, want sort=4 at=%s id=%s", *q.Cursor, at, id)
	}
	for _, raw := range []string{"not-a-cursor", "!!!", strings.Repeat("A", categoryListCursorMaxBytes+1)} {
		_, err := parseCategoryListQuery(url.Values{"cursor": {raw}})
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

// TestListCategoriesValidatesQueryBeforeDB checks that limit/cursor validation runs before
// any database access, Cache-Control is no-store even on errors, and a valid query degrades
// to 503 db unavailable when no pool is configured instead of panicking.
func TestListCategoriesValidatesQueryBeforeDB(t *testing.T) {
	r := &Router{}
	pc := &domain.PrincipalContext{RequestID: "req-category-list-test", TenantID: uuid.New(), TenantRole: "member"}
	for _, tc := range []struct {
		target string
		want   string
	}{
		{"/api/v1/categories?limit=0", "limit must be between 1 and 200"},
		{"/api/v1/categories?limit=201", "limit must be between 1 and 200"},
		{"/api/v1/categories?limit=abc", "limit must be between 1 and 200"},
		{"/api/v1/categories?limit=999&cursor=bad", "limit must be between 1 and 200"},
		{"/api/v1/categories?cursor=bad", "invalid cursor"},
	} {
		rec := httptest.NewRecorder()
		r.listCategories(rec, httptest.NewRequest(http.MethodGet, tc.target, nil), pc)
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
	cur := encodeCategoryListCursor(categoryListCursor{sortOrder: 0, createdAt: time.Now().UTC(), id: uuid.New()})
	for _, target := range []string{"/api/v1/categories", "/api/v1/categories?limit=10", "/api/v1/categories?cursor=" + url.QueryEscape(cur)} {
		rec := httptest.NewRecorder()
		r.listCategories(rec, httptest.NewRequest(http.MethodGet, target, nil), pc)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "db unavailable") {
			t.Fatalf("%s: status = %d body=%s, want 503 db unavailable", target, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("%s: Cache-Control = %q, want no-store", target, got)
		}
	}
}

// TestCategoryListResponse pins the response shape of GET /api/v1/categories: an empty page
// serializes categories as [] (never null), total passes through, and next_cursor is only
// emitted when has_more is true and the page is non-empty.
func TestCategoryListResponse(t *testing.T) {
	empty := categoryListResponse(categoryListPage{})
	if empty["total"].(int64) != 0 || empty["has_more"].(bool) || empty["next_cursor"].(string) != "" {
		t.Fatalf("empty response = %+v", empty)
	}
	b := mustJSON(t, empty)
	if !strings.Contains(b, `"categories":[]`) {
		t.Fatalf("empty categories must serialize as [], got %s", b)
	}
	if strings.Contains(b, "null") {
		t.Fatalf("empty response must not contain null, got %s", b)
	}
	one := categoryListResponse(categoryListPage{
		Categories: []categoryRow{{ID: uuid.New(), Slug: "notes", Name: "Notes", Description: "daily", SortOrder: 2}},
		Total:      5,
	})
	if one["has_more"].(bool) || one["next_cursor"].(string) != "" {
		t.Fatalf("last page should not emit cursor: %+v", one)
	}
	if one["total"].(int64) != 5 {
		t.Fatalf("total = %v, want 5", one["total"])
	}
	if strings.Contains(mustJSON(t, one), "created_at") {
		t.Fatalf("category row must not expose created_at: %s", mustJSON(t, one))
	}
	if strings.Contains(mustJSON(t, one), "next_cursor\":\""+encodeCategoryListCursor(categoryListCursor{})) {
		t.Fatalf("last page must not emit a cursor token")
	}
	cursor := encodeCategoryListCursor(categoryListCursor{sortOrder: 2, createdAt: time.Now().UTC(), id: uuid.New()})
	more := categoryListResponse(categoryListPage{
		Categories: []categoryRow{{ID: uuid.New(), Slug: "a", Name: "A", SortOrder: 1}},
		HasMore:    true,
		Total:      5,
		NextCursor: cursor,
	})
	if !more["has_more"].(bool) || more["next_cursor"].(string) != cursor {
		t.Fatalf("has_more page = %+v, want cursor %q", more, cursor)
	}
	// A page flagged has_more without any rows must never emit a cursor.
	odd := categoryListResponse(categoryListPage{HasMore: true, NextCursor: cursor})
	if odd["next_cursor"].(string) != "" {
		t.Fatalf("empty has_more page emitted cursor: %+v", odd)
	}
}

// TestCategoryListPagingWireGuard pins the paged query and wiring: the handler scans the
// keyset columns, filters strictly after (sort_order, created_at, id), fetches limit+1 rows
// to detect has_more, counts the tenant total, and router_parity.go delegates the GET route
// instead of keeping the old unbounded closure.
func TestCategoryListPagingWireGuard(t *testing.T) {
	src, err := os.ReadFile("categories_list.go")
	if err != nil {
		t.Fatalf("read categories_list.go: %v", err)
	}
	api := strings.ReplaceAll(string(src), "\r\n", "\n")
	for _, check := range []struct {
		needle string
		want   int
	}{
		{"categoryListDefaultLimit = 50", 1},
		{"categoryListMaxLimit     = 200", 1},
		{"categoryListCursorMaxBytes = 256", 1},
		{"func parseCategoryListQuery(q url.Values) (categoryListQuery, error)", 1},
		{"func (r *Router) listCategories(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext)", 1},
		{"if r.svc.AppPool == nil {", 1},
		{"\"db unavailable\"", 1},
		{"parseBoundedLimit(q.Get(\"limit\"), categoryListDefaultLimit, categoryListMaxLimit)", 1},
		{"\"invalid cursor\", nil", 1},
		{"ORDER BY sort_order ASC, created_at ASC, id ASC", 1},
		{"OR sort_order > $2", 1},
		{"OR (sort_order = $2 AND created_at > $3)", 1},
		{"OR (sort_order = $2 AND created_at = $3 AND id > $4)", 1},
		{"LIMIT $5", 1},
		{"q.Limit+1", 1},
		{"if len(page.Categories) == q.Limit {", 1},
		{"SELECT COUNT(*) FROM categories", 1},
		{"encodeCategoryListCursor(last)", 1},
		{"domain.WriteJSON(w, http.StatusOK, categoryListResponse(page))", 1},
		{"ORDER BY sort_order ASC, created_at ASC`)", 0},
		{`"categories": out}`, 0},
	} {
		if got := strings.Count(api, check.needle); got != check.want {
			t.Errorf("categories_list.go count(%q) = %d, want %d", check.needle, got, check.want)
		}
	}

	paritySrc, err := os.ReadFile("router_parity.go")
	if err != nil {
		t.Fatalf("read router_parity.go: %v", err)
	}
	parity := strings.ReplaceAll(string(paritySrc), "\r\n", "\n")
	for _, check := range []struct {
		needle string
		want   int
	}{
		{`r.mux.HandleFunc("GET /api/v1/categories", r.withAuth(r.listCategories))`, 1},
		{"SELECT id, slug, name, description, sort_order FROM categories ORDER BY sort_order ASC, created_at ASC", 0},
	} {
		if got := strings.Count(parity, check.needle); got != check.want {
			t.Errorf("router_parity.go count(%q) = %d, want %d", check.needle, got, check.want)
		}
	}
}

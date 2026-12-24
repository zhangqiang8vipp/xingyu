package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/registry"
)

func TestRegistryTemplateListCursorCodec(t *testing.T) {
	if registryTemplateListDefaultLimit != 50 || registryTemplateListMaxLimit != 200 || registryTemplateListCursorMaxBytes != 256 {
		t.Fatalf("constants mismatch: %d %d %d", registryTemplateListDefaultLimit, registryTemplateListMaxLimit, registryTemplateListCursorMaxBytes)
	}
	if registryTemplateListDefaultLimit != registry.TemplateListDefaultLimit || registryTemplateListMaxLimit != registry.TemplateListMaxLimit {
		t.Fatalf("handler and service limits diverge: %d/%d vs %d/%d",
			registryTemplateListDefaultLimit, registryTemplateListMaxLimit,
			registry.TemplateListDefaultLimit, registry.TemplateListMaxLimit)
	}
	id := uuid.New()
	created := time.Unix(0, 1700000000123456789).UTC()
	want := registryTemplateListCursor{createdAt: created, id: id}
	raw := encodeRegistryTemplateListCursor(want)
	if len(raw) > registryTemplateListCursorMaxBytes {
		t.Fatalf("encoded cursor too long: %d", len(raw))
	}
	got, ok := decodeRegistryTemplateListCursor(raw)
	if !ok || got != want {
		t.Fatalf("roundtrip %+v: got %+v ok=%v", want, got, ok)
	}
	if trimmed, ok := decodeRegistryTemplateListCursor("  " + raw + "  "); !ok || trimmed != want {
		t.Fatalf("trimmed roundtrip: got %+v ok=%v", trimmed, ok)
	}
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	base := "1700000000123456789"
	bad := []string{
		"",
		"   ",
		"!!!not-base64!!!",
		enc("v2|" + base + "|" + id.String()),
		enc("v1"),
		enc("v1|"),
		enc("v1|" + base),
		enc("v1|" + base + "|"),
		enc("v1|" + base + "|" + id.String() + "|extra"),
		enc("v1||" + id.String()),
		enc("v1|abc|" + id.String()),
		enc("v1|-1|" + id.String()),
		enc("v1|1.5|" + id.String()),
		enc("v1|" + base + "|not-a-uuid"),
		enc("v1|" + base + "|00000000-0000-0000-0000-000000000000"),
		strings.Repeat("A", registryTemplateListCursorMaxBytes+1),
	}
	for _, raw := range bad {
		if got, ok := decodeRegistryTemplateListCursor(raw); ok {
			t.Errorf("decode(%q) accepted: %+v", raw, got)
		}
	}
	if _, ok := decodeRegistryTemplateListCursor(enc("v1|0|" + id.String())); !ok {
		t.Error("decode rejected epoch-0 timestamp cursor")
	}
}

func requireRegistryTemplateQueryError(t *testing.T, q url.Values, want string) {
	t.Helper()
	_, err := parseRegistryTemplateListQuery(q)
	appErr, ok := err.(*domain.AppError)
	if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != want {
		t.Fatalf("parseRegistryTemplateListQuery(%v) err=%#v, want 400 %q", q, err, want)
	}
}

func TestParseRegistryTemplateListQuery(t *testing.T) {
	if q, err := parseRegistryTemplateListQuery(nil); err != nil || q.Limit != registryTemplateListDefaultLimit || q.Cursor != nil {
		t.Fatalf("empty query = %+v err=%v, want default limit without cursor", q, err)
	}
	if q, err := parseRegistryTemplateListQuery(url.Values{"limit": {"1"}}); err != nil || q.Limit != 1 {
		t.Fatalf("limit=1 query = %+v err=%v", q, err)
	}
	if q, err := parseRegistryTemplateListQuery(url.Values{"limit": {" 200 "}}); err != nil || q.Limit != 200 {
		t.Fatalf("limit=200 query = %+v err=%v", q, err)
	}
	if q, err := parseRegistryTemplateListQuery(url.Values{"limit": {""}, "cursor": {" "}}); err != nil || q.Limit != registryTemplateListDefaultLimit || q.Cursor != nil {
		t.Fatalf("blank params query = %+v err=%v", q, err)
	}
	for _, raw := range []string{"0", "201", "abc", "-1", "1.5"} {
		requireRegistryTemplateQueryError(t, url.Values{"limit": {raw}}, "limit must be between 1 and 200")
	}
	for _, raw := range []string{"bad", "!!!", strings.Repeat("A", registryTemplateListCursorMaxBytes+1)} {
		requireRegistryTemplateQueryError(t, url.Values{"cursor": {raw}}, "invalid cursor")
	}
	requireRegistryTemplateQueryError(t, url.Values{"limit": {"999"}, "cursor": {"bad"}}, "limit must be between 1 and 200")

	want := registryTemplateListCursor{createdAt: time.Unix(0, 1700000000123456789).UTC(), id: uuid.New()}
	q, err := parseRegistryTemplateListQuery(url.Values{"limit": {"25"}, "cursor": {" " + encodeRegistryTemplateListCursor(want) + " "}})
	if err != nil || q.Limit != 25 || q.Cursor == nil || *q.Cursor != want {
		t.Fatalf("valid cursor query = %+v err=%v, want cursor %+v", q, err, want)
	}
}

func TestRegistryTemplateListResponseShape(t *testing.T) {
	empty, err := json.Marshal(registryTemplateListResponse(&registry.TemplatePage{}, "stale"))
	if err != nil {
		t.Fatalf("marshal empty: %v", err)
	}
	for _, want := range []string{`"templates":[]`, `"total":0`, `"has_more":false`, `"next_cursor":""`} {
		if !strings.Contains(string(empty), want) {
			t.Errorf("empty response %s missing %s", empty, want)
		}
	}
	tpl := registry.Template{ID: uuid.New(), ScopeType: "workspace", Slug: "brief", Title: "Brief"}
	page := &registry.TemplatePage{Templates: []registry.Template{tpl}, HasMore: true, Total: 3}
	raw, err := json.Marshal(registryTemplateListResponse(page, "next-token"))
	if err != nil {
		t.Fatalf("marshal page: %v", err)
	}
	var decoded struct {
		Templates  []registry.Template `json:"templates"`
		Total      int64               `json:"total"`
		HasMore    bool                `json:"has_more"`
		NextCursor string              `json:"next_cursor"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal page: %v", err)
	}
	if len(decoded.Templates) != 1 || decoded.Templates[0].ID != tpl.ID || decoded.Total != 3 || !decoded.HasMore || decoded.NextCursor != "next-token" {
		t.Fatalf("page response = %+v", decoded)
	}
}

func TestListRegistryTemplatesValidatesBeforeDB(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	call := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r.listRegistryTemplates(rec, httptest.NewRequest(http.MethodGet, path, nil), pc)
		return rec
	}
	for _, path := range []string{
		"/api/v1/templates?limit=0",
		"/api/v1/templates?limit=201",
		"/api/v1/templates?limit=abc",
		"/api/v1/templates?cursor=bad",
		"/api/v1/templates?limit=5&cursor=!!!",
	} {
		rec := call(path)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: code=%d body=%s, want 400", path, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: missing no-store", path)
		}
	}
	for _, raw := range []string{"0", "201", "abc", "-1", "1.5"} {
		rec := call("/api/v1/templates?limit=" + raw)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "limit must be between 1 and 200") {
			t.Errorf("limit=%s: code=%d body=%s", raw, rec.Code, rec.Body.String())
		}
	}
	for _, raw := range []string{"bad", "!!!", strings.Repeat("A", registryTemplateListCursorMaxBytes+1)} {
		rec := call("/api/v1/templates?cursor=" + url.QueryEscape(raw))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid cursor") {
			t.Errorf("cursor=%q: code=%d body=%s", raw, rec.Code, rec.Body.String())
		}
	}
	rec := call("/api/v1/templates?limit=999&cursor=bad")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "limit must be between 1 and 200") {
		t.Errorf("limit before cursor: code=%d body=%s", rec.Code, rec.Body.String())
	}
	valid := encodeRegistryTemplateListCursor(registryTemplateListCursor{createdAt: time.Unix(0, 1700000000123456789).UTC(), id: uuid.New()})
	for _, path := range []string{
		"/api/v1/templates",
		"/api/v1/templates?limit=1",
		"/api/v1/templates?limit=200",
		"/api/v1/templates?cursor=" + url.QueryEscape(valid),
	} {
		rec := call(path)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "db unavailable") {
			t.Errorf("%s without db: code=%d body=%s, want 503", path, rec.Code, rec.Body.String())
		}
	}
}

func TestRegistryTemplateListGuard(t *testing.T) {
	dir := "."
	handlerSrc, err := os.ReadFile(filepath.Join(dir, "templates_registry_list.go"))
	if err != nil {
		t.Fatalf("read templates_registry_list.go: %v", err)
	}
	routerSrc, err := os.ReadFile(filepath.Join(dir, "router_v2.go"))
	if err != nil {
		t.Fatalf("read router_v2.go: %v", err)
	}
	serviceSrc, err := os.ReadFile(filepath.Join(dir, "..", "registry", "service.go"))
	if err != nil {
		t.Fatalf("read registry/service.go: %v", err)
	}
	handlerText := strings.ReplaceAll(string(handlerSrc), "\r\n", "\n")
	routerText := strings.ReplaceAll(string(routerSrc), "\r\n", "\n")
	serviceText := strings.ReplaceAll(string(serviceSrc), "\r\n", "\n")
	all := handlerText + "\n" + routerText + "\n" + serviceText
	for _, want := range []string{
		"parseRegistryTemplateListQuery(req.URL.Query())",
		"if r.svc.AppPool == nil || r.svc.Registry == nil {",
		`"db unavailable"`,
		"parseBoundedLimit(q.Get(\"limit\"), registryTemplateListDefaultLimit, registryTemplateListMaxLimit)",
		`"invalid cursor"`,
		"ListTemplatesPage(req.Context(), pc, opts)",
		`"templates":   list`,
		`"total":       page.Total`,
		`"has_more":    page.HasMore`,
		`"next_cursor": nextCursor`,
		"ORDER BY created_at DESC, id DESC",
		"LIMIT $4",
		"WHERE (NOT $1::boolean",
		"OR created_at < $2",
		"OR (created_at = $2 AND id < $3)",
		"SELECT COUNT(*) FROM template_registry",
		`r.mux.HandleFunc("GET /api/v1/templates", r.withAuth(r.listRegistryTemplates))`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("registry template list paging guard missing %q", want)
		}
	}
	if got := strings.Count(routerText, `r.mux.HandleFunc("GET /api/v1/templates", r.withAuth(r.listRegistryTemplates))`); got != 1 {
		t.Errorf("GET /api/v1/templates route count = %d, want 1", got)
	}
	for _, banned := range []string{
		"OFFSET ",
		"FROM template_registry ORDER BY created_at DESC\n",
		".ListTemplates(req.Context(), pc)",
		`map[string]any{"templates": list}`,
	} {
		if strings.Contains(all, banned) {
			t.Errorf("registry template list paging guard still contains %q", banned)
		}
	}
}

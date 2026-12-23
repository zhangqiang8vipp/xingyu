package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// GET /api/v1/memories validates limit strictly (1..30, default 20) like MCP memory_recall,
// and forwards scope_type/epistemic_filter onto memory.RecallInput.
func TestParseMemoryRecallQuery(t *testing.T) {
	in, err := parseMemoryRecallQuery(url.Values{})
	if err != nil {
		t.Fatalf("empty query unexpected error: %v", err)
	}
	if in.Limit != 20 || in.Query != "" || in.ScopeType != "" || in.EpistemicFilter != "" {
		t.Fatalf("empty query mapped to %+v, want limit=20 and empty filters", in)
	}

	in, err = parseMemoryRecallQuery(url.Values{
		"q":                {"  deploy  "},
		"scope_type":       {" workspace "},
		"epistemic_filter": {" confirmed_only "},
		"limit":            {" 5 "},
	})
	if err != nil {
		t.Fatalf("valid query unexpected error: %v", err)
	}
	if in.Limit != 5 || in.Query != "  deploy  " || in.ScopeType != "workspace" || in.EpistemicFilter != "confirmed_only" {
		t.Fatalf("valid query mapped to %+v", in)
	}
	for raw, want := range map[string]int{"1": 1, "30": 30, " 30 ": 30} {
		got, err := parseMemoryRecallQuery(url.Values{"limit": {raw}})
		if err != nil || got.Limit != want {
			t.Errorf("limit=%q: got %+v err=%v, want limit %d", raw, got, err, want)
		}
	}
	for _, raw := range []string{"0", "-1", "31", "abc", "1.5"} {
		_, err := parseMemoryRecallQuery(url.Values{"limit": {raw}})
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "limit must be between 1 and 30" {
			t.Errorf("limit=%q: err=%#v, want 400 limit must be between 1 and 30", raw, err)
		}
	}

	// scope_id is forwarded as a parsed UUID; surrounding whitespace is tolerated, malformed or
	// blank-looking values are rejected strictly, and an omitted/empty scope_id stays nil.
	scopeUUID := uuid.New()
	in, err = parseMemoryRecallQuery(url.Values{"scope_id": {" " + scopeUUID.String() + " "}, "scope_type": {"workspace"}})
	if err != nil {
		t.Fatalf("valid scope_id unexpected error: %v", err)
	}
	if in.ScopeID == nil || *in.ScopeID != scopeUUID || in.ScopeType != "workspace" {
		t.Fatalf("valid scope_id mapped to %+v", in)
	}
	for _, raw := range []string{"", "   "} {
		in, err = parseMemoryRecallQuery(url.Values{"scope_id": {raw}})
		if err != nil || in.ScopeID != nil {
			t.Errorf("scope_id=%q: got %+v err=%v, want nil scope_id", raw, in, err)
		}
	}
	for _, raw := range []string{"not-a-uuid", "123", "00000000-0000-0000-0000-00000000000g"} {
		_, err := parseMemoryRecallQuery(url.Values{"scope_id": {raw}})
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "scope_id must be a valid uuid" {
			t.Errorf("scope_id=%q: err=%#v, want 400 scope_id must be a valid uuid", raw, err)
		}
	}

	// scope_type and epistemic_filter are closed enums: blank stays unset, every allowed value
	// passes, anything else is a strict 400.
	for _, raw := range []string{"", "   "} {
		in, err = parseMemoryRecallQuery(url.Values{"scope_type": {raw}, "epistemic_filter": {raw}})
		if err != nil || in.ScopeType != "" || in.EpistemicFilter != "" {
			t.Errorf("blank enums %q: got %+v err=%v, want empty filters", raw, in, err)
		}
	}
	for _, raw := range []string{"user", "workspace", "space", "task", " workspace "} {
		in, err = parseMemoryRecallQuery(url.Values{"scope_type": {raw}})
		if err != nil || in.ScopeType != strings.TrimSpace(raw) {
			t.Errorf("scope_type=%q: got %+v err=%v", raw, in, err)
		}
	}
	for _, raw := range []string{"confirmed_only", "all", " confirmed_only "} {
		in, err = parseMemoryRecallQuery(url.Values{"epistemic_filter": {raw}})
		if err != nil || in.EpistemicFilter != strings.TrimSpace(raw) {
			t.Errorf("epistemic_filter=%q: got %+v err=%v", raw, in, err)
		}
	}
	for _, raw := range []string{"org", "tenant", "project", "WORKSPACE", "all"} {
		_, err := parseMemoryRecallQuery(url.Values{"scope_type": {raw}})
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "scope_type must be one of user, workspace, space, task" {
			t.Errorf("scope_type=%q: err=%#v, want 400 scope_type must be one of user, workspace, space, task", raw, err)
		}
	}
	for _, raw := range []string{"confirmed", "inferred", "ALL", "any"} {
		_, err := parseMemoryRecallQuery(url.Values{"epistemic_filter": {raw}})
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "epistemic_filter must be one of confirmed_only, all" {
			t.Errorf("epistemic_filter=%q: err=%#v, want 400 epistemic_filter must be one of confirmed_only, all", raw, err)
		}
	}
	// Validation precedence: limit first, then scope_id, then scope_type, then epistemic_filter, then q.
	if _, err := parseMemoryRecallQuery(url.Values{"limit": {"0"}, "scope_id": {"bad"}, "scope_type": {"bad"}, "epistemic_filter": {"bad"}}); err == nil || !strings.Contains(err.Error(), "limit must be between 1 and 30") {
		t.Errorf("limit precedence: err=%v", err)
	}
	if _, err := parseMemoryRecallQuery(url.Values{"scope_id": {"bad"}, "scope_type": {"bad"}, "epistemic_filter": {"bad"}}); err == nil || !strings.Contains(err.Error(), "scope_id must be a valid uuid") {
		t.Errorf("scope_id precedence: err=%v", err)
	}
	if _, err := parseMemoryRecallQuery(url.Values{"scope_type": {"bad"}, "epistemic_filter": {"bad"}}); err == nil || !strings.Contains(err.Error(), "scope_type must be one of") {
		t.Errorf("scope_type precedence: err=%v", err)
	}
	if _, err := parseMemoryRecallQuery(url.Values{"epistemic_filter": {"bad"}, "q": {strings.Repeat("a", 201)}}); err == nil || !strings.Contains(err.Error(), "epistemic_filter must be one of") {
		t.Errorf("epistemic_filter precedence: err=%v", err)
	}

	// q is bounded to 200 runes after trimming (multibyte-safe); longer values are a strict 400
	// instead of being passed through unbounded to ILIKE patterns.
	exact := strings.Repeat("记", 200)
	in, err = parseMemoryRecallQuery(url.Values{"q": {"  " + exact + "  "}})
	if err != nil || in.Query != "  "+exact+"  " {
		t.Errorf("q 200 runes: got %+v err=%v", in, err)
	}
	for _, raw := range []string{strings.Repeat("a", 201), "  " + strings.Repeat("记", 201) + "  ", strings.Repeat("a", 5000)} {
		_, err := parseMemoryRecallQuery(url.Values{"q": {raw}})
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "q must be at most 200 characters" {
			t.Errorf("q len=%d: err=%#v, want 400 q must be at most 200 characters", len([]rune(raw)), err)
		}
	}
}

// listMemories rejects an out-of-range limit with 400 before touching the database (nil Router
// fields: any DB access would panic, so a clean 400 proves the ordering).
func TestListMemoriesRejectsInvalidLimit(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	for _, raw := range []string{"0", "31", "abc"} {
		req := httptest.NewRequest("GET", "/api/v1/memories?limit="+url.QueryEscape(raw), nil)
		rec := httptest.NewRecorder()
		r.listMemories(rec, req, pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "limit must be between 1 and 30") {
			t.Errorf("limit=%q: code=%d body=%s, want 400 limit must be between 1 and 30", raw, rec.Code, rec.Body.String())
		}
	}
	for _, raw := range []string{"not-a-uuid", "123"} {
		req := httptest.NewRequest("GET", "/api/v1/memories?scope_id="+url.QueryEscape(raw), nil)
		rec := httptest.NewRecorder()
		r.listMemories(rec, req, pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "scope_id must be a valid uuid") {
			t.Errorf("scope_id=%q: code=%d body=%s, want 400 scope_id must be a valid uuid", raw, rec.Code, rec.Body.String())
		}
	}
	for _, raw := range []string{"org", "project", "WORKSPACE"} {
		req := httptest.NewRequest("GET", "/api/v1/memories?scope_type="+url.QueryEscape(raw), nil)
		rec := httptest.NewRecorder()
		r.listMemories(rec, req, pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "scope_type must be one of user, workspace, space, task") {
			t.Errorf("scope_type=%q: code=%d body=%s, want 400 scope_type must be one of user, workspace, space, task", raw, rec.Code, rec.Body.String())
		}
	}
	for _, raw := range []string{"confirmed", "inferred", "ALL"} {
		req := httptest.NewRequest("GET", "/api/v1/memories?epistemic_filter="+url.QueryEscape(raw), nil)
		rec := httptest.NewRecorder()
		r.listMemories(rec, req, pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "epistemic_filter must be one of confirmed_only, all") {
			t.Errorf("epistemic_filter=%q: code=%d body=%s, want 400 epistemic_filter must be one of confirmed_only, all", raw, rec.Code, rec.Body.String())
		}
	}
}

// GET /api/v1/documents/{id}/versions validates limit strictly (1..50) before loading history;
// invalid document ids still win. Out-of-range limits used to reach the service and be silently
// reset to 20.
func TestListDocumentVersionsRejectsInvalidLimit(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	docID := uuid.NewString()

	for _, raw := range []string{"0", "-5", "51", "abc", "2.5"} {
		req := httptest.NewRequest("GET", "/api/v1/documents/"+docID+"/versions?limit="+url.QueryEscape(raw), nil)
		req.SetPathValue("id", docID)
		rec := httptest.NewRecorder()
		r.listDocumentVersions(rec, req, pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "limit must be between 1 and 50") {
			t.Errorf("limit=%q: code=%d body=%s, want 400 limit must be between 1 and 50", raw, rec.Code, rec.Body.String())
		}
	}

	// Invalid document id is reported before the limit check.
	req := httptest.NewRequest("GET", "/api/v1/documents/not-a-uuid/versions?limit=0", nil)
	req.SetPathValue("id", "not-a-uuid")
	rec := httptest.NewRecorder()
	r.listDocumentVersions(rec, req, pc)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid document id") {
		t.Errorf("invalid id: code=%d body=%s, want 400 invalid document id", rec.Code, rec.Body.String())
	}
}

func TestMemoryAndVersionsOpenAPISummaries(t *testing.T) {
	raw, err := json.Marshal(OpenAPISpec(""))
	if err != nil {
		t.Fatalf("marshal OpenAPI: %v", err)
	}
	spec := string(raw)
	want := map[string]string{
		"/api/v1/documents/{id}/versions": "List document version history (limit 1..50, default 50)",
		"/api/v1/memories":                "Recall memories (limit 1..30, default 20; q up to 200 chars, scope_type user|workspace|space|task, scope_id uuid, epistemic_filter confirmed_only|all strictly validated like memory_recall)",
	}
	for path, summary := range want {
		if !strings.Contains(spec, path) {
			t.Errorf("openapi spec missing path %s", path)
		}
		if !strings.Contains(spec, summary) {
			t.Errorf("openapi spec missing updated summary %q for %s", summary, path)
		}
	}
}

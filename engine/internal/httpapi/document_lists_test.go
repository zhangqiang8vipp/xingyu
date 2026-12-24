package httpapi

import (
	"encoding/base64"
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

// GET /api/v1/spaces/{id}/documents rejects malformed keyset cursors with 400 invalid cursor
// before the service (and thus the DB) is touched.
func TestListSpaceDocumentsRejectsInvalidCursor(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	spaceID := uuid.NewString()
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	at := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	bad := []string{
		"not-a-cursor",
		enc("v2|" + at + "|" + uuid.NewString()),
		enc("v1|bad-time|" + uuid.NewString()),
		enc("v1|" + at + "|" + uuid.Nil.String()),
		strings.Repeat("A", 300),
	}
	for _, raw := range bad {
		req := httptest.NewRequest("GET", "/api/v1/spaces/"+spaceID+"/documents?cursor="+url.QueryEscape(raw), nil)
		req.SetPathValue("id", spaceID)
		rec := httptest.NewRecorder()
		r.listSpaceDocuments(rec, req, pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid cursor") {
			t.Errorf("cursor=%q: code=%d body=%s, want 400 invalid cursor", raw, rec.Code, rec.Body.String())
		}
	}
}

// GET /api/v1/spaces/{id}/documents validates limit strictly (1..100, default 50) before
// touching the database; the space id is validated first.
func TestListSpaceDocumentsRejectsInvalidLimit(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	spaceID := uuid.NewString()

	for _, raw := range []string{"0", "-1", "101", "abc", "2.5"} {
		req := httptest.NewRequest("GET", "/api/v1/spaces/"+spaceID+"/documents?limit="+url.QueryEscape(raw), nil)
		req.SetPathValue("id", spaceID)
		rec := httptest.NewRecorder()
		r.listSpaceDocuments(rec, req, pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "limit must be between 1 and 100") {
			t.Errorf("limit=%q: code=%d body=%s, want 400 limit must be between 1 and 100", raw, rec.Code, rec.Body.String())
		}
	}

	req := httptest.NewRequest("GET", "/api/v1/spaces/not-a-uuid/documents?limit=0", nil)
	req.SetPathValue("id", "not-a-uuid")
	rec := httptest.NewRecorder()
	r.listSpaceDocuments(rec, req, pc)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid space id") {
		t.Errorf("invalid id: code=%d body=%s, want 400 invalid space id", rec.Code, rec.Body.String())
	}
}

// GET /api/v1/documents/{id}/proposals and /conflicts validate limit strictly (1..50, default 50)
// before the service (and thus the DB) is touched; invalid document ids still win.
func TestListDocumentProposalsAndConflictsRejectInvalidLimit(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	docID := uuid.NewString()

	cases := []struct {
		name    string
		path    string
		call    func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext)
		invalid string
	}{
		{"proposals", "proposals", r.listDocumentProposals, "invalid document id"},
		{"conflicts", "conflicts", r.listDocumentConflicts, "invalid document id"},
	}
	for _, tc := range cases {
		for _, raw := range []string{"0", "-5", "51", "abc", "2.5"} {
			req := httptest.NewRequest("GET", "/api/v1/documents/"+docID+"/"+tc.path+"?limit="+url.QueryEscape(raw), nil)
			req.SetPathValue("id", docID)
			rec := httptest.NewRecorder()
			tc.call(rec, req, pc)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "limit must be between 1 and 50") {
				t.Errorf("%s limit=%q: code=%d body=%s, want 400 limit must be between 1 and 50", tc.name, raw, rec.Code, rec.Body.String())
			}
		}
		req := httptest.NewRequest("GET", "/api/v1/documents/not-a-uuid/"+tc.path+"?limit=0", nil)
		req.SetPathValue("id", "not-a-uuid")
		rec := httptest.NewRecorder()
		tc.call(rec, req, pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.invalid) {
			t.Errorf("%s invalid id: code=%d body=%s, want 400 %s", tc.name, rec.Code, rec.Body.String(), tc.invalid)
		}
	}
}

func TestDocumentListOpenAPISummaries(t *testing.T) {
	raw, err := json.Marshal(OpenAPISpec(""))
	if err != nil {
		t.Fatalf("marshal OpenAPI: %v", err)
	}
	spec := string(raw)
	want := map[string]string{
		"/api/v1/spaces/{id}/documents":    "List documents in space (limit 1..100, default 50; newest first by updated_at, optional cursor = previous next_cursor, returns documents/limit/has_more/next_cursor)",
		"/api/v1/documents/{id}/proposals": "List proposals (limit 1..50, default 50)",
		"/api/v1/documents/{id}/conflicts": "List merge conflicts (limit 1..50, default 50)",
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

package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/auth"
)

func TestACLListConstants(t *testing.T) {
	if auth.ACLGrantListDefaultLimit != 50 || auth.ACLGrantListMaxLimit != 200 {
		t.Fatalf("ACL list limits = %d/%d, want 50/200", auth.ACLGrantListDefaultLimit, auth.ACLGrantListMaxLimit)
	}
}

func TestSpaceACLHandlerValidationBeforeDB(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	spaceID := uuid.New().String()
	call := func(id, rawQuery string) *httptest.ResponseRecorder {
		path := "/api/v1/spaces/" + id + "/acl"
		if rawQuery != "" {
			path += "?" + rawQuery
		}
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.SetPathValue("id", id)
		rec := httptest.NewRecorder()
		r.listSpaceACL(rec, req, pc)
		return rec
	}
	rec := call("not-a-uuid", "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid space id") {
		t.Errorf("invalid space id: code=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("missing no-store on invalid space id")
	}
	rec = call("not-a-uuid", "limit=0")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid space id") {
		t.Errorf("space id must validate before limit: code=%d body=%s", rec.Code, rec.Body.String())
	}
	for _, q := range []string{"limit=0", "limit=201", "limit=abc", "limit=-1", "limit=1.5"} {
		rec := call(spaceID, q)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "limit must be between 1 and 200") {
			t.Errorf("%s: code=%d body=%s", q, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: missing no-store", q)
		}
	}
	for _, raw := range []string{"bad", "!!!", strings.Repeat("A", timeIDCursorMaxBytes+1)} {
		rec := call(spaceID, "cursor="+url.QueryEscape(raw))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid cursor") {
			t.Errorf("cursor=%q: code=%d body=%s", raw, rec.Code, rec.Body.String())
		}
	}
	rec = call(spaceID, "limit=999&cursor=bad")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "limit must be between 1 and 200") {
		t.Errorf("limit before cursor: code=%d body=%s", rec.Code, rec.Body.String())
	}
	valid := encodeTimeIDCursor(timeIDCursor{at: time.Unix(0, 1700000000123456789).UTC(), id: uuid.New()})
	for _, q := range []string{"", "limit=1", "limit=200", "cursor=" + url.QueryEscape(valid), "limit=25&cursor=" + url.QueryEscape(valid)} {
		rec := call(spaceID, q)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "db unavailable") {
			t.Errorf("q=%q without db: code=%d body=%s, want 503", q, rec.Code, rec.Body.String())
		}
	}
}

func TestSpaceACLListSQLGuard(t *testing.T) {
	read := func(parts ...string) string {
		raw, err := os.ReadFile(filepath.Join(parts...))
		if err != nil {
			t.Fatalf("read %v: %v", parts, err)
		}
		return strings.ReplaceAll(string(raw), "\r\n", "\n")
	}
	handlerText := read("acl_list.go")
	routerText := read("router_v2.go")
	authText := read("..", "auth", "session.go")
	all := handlerText + "\n" + routerText + "\n" + authText
	for _, want := range []string{
		"parseTimeIDListQuery(req.URL.Query(), auth.ACLGrantListDefaultLimit, auth.ACLGrantListMaxLimit)",
		"if r.svc.Auth == nil {",
		`"db unavailable"`,
		`r.mux.HandleFunc("GET /api/v1/spaces/{id}/acl", r.withAuth(r.listSpaceACL))`,
		`keysetListResponse("grants", page.Grants, page.Total, page.HasMore, nextCursor)`,
		`encodeTimeIDCursor(timeIDCursor{at: last.CreatedAt, id: last.ID})`,
		// service
		"func (s *Service) ListResourceACLPage(",
		"if resourceType == \"space\" {",
		"if _, err := s.AuthorizeSpace(ctx, pc, resourceID, \"admin\"); err != nil {",
		"const resourceFilter = `resource_type = $1 AND resource_id = $2 AND grant_status = 'active' AND revoked_at IS NULL`",
		"AND (NOT $3::boolean",
		"OR created_at < $4",
		"OR (created_at = $4 AND id < $5))",
		"ORDER BY created_at DESC, id DESC\n\t\t\tLIMIT $6",
		"LIMIT $6",
		"page := &ACLGrantPage{Grants: []ACLGrantSummary{}}",
		"SELECT COUNT(*) FROM acl_grants",
		"WHERE `+resourceFilter, resourceType, resourceID).Scan(&page.Total)",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("ACL list paging guard missing %q", want)
		}
	}
	for _, banned := range []string{
		"OFFSET ",
		"ListResourceACL(req.Context(), pc",
		`map[string]any{"grants": grants}`,
		"ORDER BY created_at DESC\n",
	} {
		if strings.Contains(all, banned) {
			t.Errorf("ACL list guard still contains %q", banned)
		}
	}
	if got := read("openapi.go"); !strings.Contains(got, `"get": p("get", "List space ACL grants ordered by created_at DESC, id DESC; keyset cursor pagination`) {
		t.Error("openapi summary for space ACL is not updated")
	}
}

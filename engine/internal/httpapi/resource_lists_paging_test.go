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
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/pub"
	"github.com/xingyu/engine/internal/registry"
)

func TestTimeIDCursorCodec(t *testing.T) {
	if timeIDCursorMaxBytes != 256 {
		t.Fatalf("timeIDCursorMaxBytes = %d, want 256", timeIDCursorMaxBytes)
	}
	if pub.SiteListDefaultLimit != 50 || pub.SiteListMaxLimit != 200 ||
		registry.ComponentListDefaultLimit != 50 || registry.ComponentListMaxLimit != 200 ||
		auth.PATListDefaultLimit != 50 || auth.PATListMaxLimit != 200 {
		t.Fatalf("service limits mismatch: sites=%d/%d components=%d/%d pats=%d/%d",
			pub.SiteListDefaultLimit, pub.SiteListMaxLimit,
			registry.ComponentListDefaultLimit, registry.ComponentListMaxLimit,
			auth.PATListDefaultLimit, auth.PATListMaxLimit)
	}
	id := uuid.New()
	at := time.Unix(0, 1700000000123456789).UTC()
	want := timeIDCursor{at: at, id: id}
	raw := encodeTimeIDCursor(want)
	if len(raw) > timeIDCursorMaxBytes {
		t.Fatalf("encoded cursor too long: %d", len(raw))
	}
	got, ok := decodeTimeIDCursor(raw)
	if !ok || got != want {
		t.Fatalf("roundtrip %+v: got %+v ok=%v", want, got, ok)
	}
	if trimmed, ok := decodeTimeIDCursor("  " + raw + "  "); !ok || trimmed != want {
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
		strings.Repeat("A", timeIDCursorMaxBytes+1),
	}
	for _, raw := range bad {
		if got, ok := decodeTimeIDCursor(raw); ok {
			t.Errorf("decode(%q) accepted: %+v", raw, got)
		}
	}
	if _, ok := decodeTimeIDCursor(enc("v1|0|" + id.String())); !ok {
		t.Error("decode rejected epoch-0 timestamp cursor")
	}
}

func requireTimeIDQueryError(t *testing.T, q url.Values, want string) {
	t.Helper()
	_, _, err := parseTimeIDListQuery(q, 50, 200)
	appErr, ok := err.(*domain.AppError)
	if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != want {
		t.Fatalf("parseTimeIDListQuery(%v) err=%#v, want 400 %q", q, err, want)
	}
}

func TestParseTimeIDListQuery(t *testing.T) {
	if limit, cur, err := parseTimeIDListQuery(nil, 50, 200); err != nil || limit != 50 || cur != nil {
		t.Fatalf("empty query = %d,%v err=%v", limit, cur, err)
	}
	if limit, cur, err := parseTimeIDListQuery(url.Values{"limit": {"1"}}, 50, 200); err != nil || limit != 1 || cur != nil {
		t.Fatalf("limit=1 query = %d,%v err=%v", limit, cur, err)
	}
	if limit, cur, err := parseTimeIDListQuery(url.Values{"limit": {" 200 "}, "cursor": {" "}}, 50, 200); err != nil || limit != 200 || cur != nil {
		t.Fatalf("blank cursor query = %d,%v err=%v", limit, cur, err)
	}
	for _, raw := range []string{"0", "201", "abc", "-1", "1.5"} {
		requireTimeIDQueryError(t, url.Values{"limit": {raw}}, "limit must be between 1 and 200")
	}
	for _, raw := range []string{"bad", "!!!", strings.Repeat("A", timeIDCursorMaxBytes+1)} {
		requireTimeIDQueryError(t, url.Values{"cursor": {raw}}, "invalid cursor")
	}
	requireTimeIDQueryError(t, url.Values{"limit": {"999"}, "cursor": {"bad"}}, "limit must be between 1 and 200")
	want := timeIDCursor{at: time.Unix(0, 1700000000123456789).UTC(), id: uuid.New()}
	limit, cur, err := parseTimeIDListQuery(url.Values{"limit": {"25"}, "cursor": {" " + encodeTimeIDCursor(want) + " "}}, 50, 200)
	if err != nil || limit != 25 || cur == nil || *cur != want {
		t.Fatalf("valid cursor query = %d,%+v err=%v, want %+v", limit, cur, err, want)
	}
}

func TestKeysetListResponseShape(t *testing.T) {
	noMore := keysetListResponse("sites", []string{}, 0, false, "stale")
	raw, _ := json.Marshal(noMore)
	for _, want := range []string{`"sites":[]`, `"total":0`, `"has_more":false`, `"next_cursor":""`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("no-more response %s missing %s", raw, want)
		}
	}
	more := keysetListResponse("pats", []string{"a"}, 3, true, "token")
	raw, _ = json.Marshal(more)
	for _, want := range []string{`"pats":["a"]`, `"total":3`, `"has_more":true`, `"next_cursor":"token"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("has-more response %s missing %s", raw, want)
		}
	}
	emptyCursor := keysetListResponse("components", []string{}, 0, true, "")
	if emptyCursor["next_cursor"] != "" {
		t.Errorf("has_more without rows must clear next_cursor, got %v", emptyCursor["next_cursor"])
	}
}

func TestResourceListHandlersValidateBeforeDB(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	handlers := map[string]struct {
		fn   func(http.ResponseWriter, *http.Request, *domain.PrincipalContext)
		path string
		key  string
	}{
		"sites":      {r.listSites, "/api/v1/sites", "sites"},
		"components": {r.listRegistryComponents, "/api/v1/registry/components", "components"},
		"pats":       {r.listPATs, "/api/v1/pats", "pats"},
	}
	valid := encodeTimeIDCursor(timeIDCursor{at: time.Unix(0, 1700000000123456789).UTC(), id: uuid.New()})
	for name, h := range handlers {
		call := func(path string) *httptest.ResponseRecorder {
			rec := httptest.NewRecorder()
			h.fn(rec, httptest.NewRequest(http.MethodGet, path, nil), pc)
			return rec
		}
		for _, q := range []string{"limit=0", "limit=201", "limit=abc", "limit=-1", "limit=1.5"} {
			rec := call(h.path + "?" + q)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "limit must be between 1 and 200") {
				t.Errorf("%s %s: code=%d body=%s", name, q, rec.Code, rec.Body.String())
			}
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("%s %s: missing no-store", name, q)
			}
		}
		for _, raw := range []string{"bad", "!!!", strings.Repeat("A", timeIDCursorMaxBytes+1)} {
			rec := call(h.path + "?cursor=" + url.QueryEscape(raw))
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid cursor") {
				t.Errorf("%s cursor=%q: code=%d body=%s", name, raw, rec.Code, rec.Body.String())
			}
		}
		rec := call(h.path + "?limit=999&cursor=bad")
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "limit must be between 1 and 200") {
			t.Errorf("%s limit before cursor: code=%d body=%s", name, rec.Code, rec.Body.String())
		}
		for _, path := range []string{
			h.path,
			h.path + "?limit=1",
			h.path + "?limit=200",
			h.path + "?cursor=" + url.QueryEscape(valid),
		} {
			rec := call(path)
			if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "db unavailable") {
				t.Errorf("%s without db: code=%d body=%s, want 503", path, rec.Code, rec.Body.String())
			}
		}
	}
}

func TestResourceListSQLGuard(t *testing.T) {
	dir := "."
	read := func(parts ...string) string {
		raw, err := os.ReadFile(filepath.Join(append([]string{dir}, parts...)...))
		if err != nil {
			t.Fatalf("read %v: %v", parts, err)
		}
		return strings.ReplaceAll(string(raw), "\r\n", "\n")
	}
	handlerText := read("resource_lists_paging.go")
	routerText := read("router_v2.go")
	pubText := read("..", "pub", "comments_moderation.go")
	registryText := read("..", "registry", "service.go")
	authText := read("..", "auth", "session.go")
	all := handlerText + "\n" + routerText + "\n" + pubText + "\n" + registryText + "\n" + authText
	for _, want := range []string{
		"parseTimeIDListQuery(req.URL.Query(), pub.SiteListDefaultLimit, pub.SiteListMaxLimit)",
		"parseTimeIDListQuery(req.URL.Query(), registry.ComponentListDefaultLimit, registry.ComponentListMaxLimit)",
		"parseTimeIDListQuery(req.URL.Query(), auth.PATListDefaultLimit, auth.PATListMaxLimit)",
		"if r.svc.AppPool == nil || r.svc.Pub == nil {",
		"if r.svc.AppPool == nil || r.svc.Registry == nil {",
		"if r.svc.Auth == nil {",
		`"db unavailable"`,
		`r.mux.HandleFunc("GET /api/v1/sites", r.withAuth(r.listSites))`,
		`r.mux.HandleFunc("GET /api/v1/registry/components", r.withAuth(r.listRegistryComponents))`,
		`r.mux.HandleFunc("GET /api/v1/pats", r.withAuth(r.listPATs))`,
		// sites service
		"FROM publication_sites\n\t\t\tWHERE (NOT $1::boolean",
		"ORDER BY created_at ASC, id ASC\n\t\t\tLIMIT $4",
		"created_at > $2",
		"created_at = $2 AND id > $3",
		"SELECT COUNT(*) FROM publication_sites",
		"page := &SitePage{Sites: []Site{}}",
		// components service
		"WHERE (NOT $1::boolean\n\t\t\t       OR p.created_at < $2",
		"ORDER BY p.created_at DESC, p.id DESC\n\t\t\tLIMIT $4",
		"SELECT COUNT(*) FROM component_packages",
		"page := &ComponentPage{Components: []ComponentPackage{}}",
		// pats service
		"WHERE `+ownerFilter+`",
		"const ownerFilter = `principal_id = $1 AND tenant_id = $2 AND credential_type = 'pat' AND revoked_at IS NULL`",
		"ORDER BY created_at DESC, id DESC\n\t\tLIMIT $6",
		"page := &PATPage{PATs: []PATSummary{}}",
		"SELECT COUNT(*) FROM principal_credentials",
		// responses
		`keysetListResponse("sites", page.Sites, page.Total, page.HasMore, nextCursor)`,
		`keysetListResponse("components", page.Components, page.Total, page.HasMore, nextCursor)`,
		`keysetListResponse("pats", page.PATs, page.Total, page.HasMore, nextCursor)`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("resource list paging guard missing %q", want)
		}
	}
	if strings.Count(all, "ORDER BY created_at ASC, id ASC") < 1 || strings.Count(all, "ORDER BY created_at DESC, id DESC") < 2 {
		t.Errorf("expected keyset orderings not found")
	}
	guarded := handlerText + "\n" + routerText + "\n" + pubText + "\n" + registryText + "\n" + authText
	for _, banned := range []string{
		"OFFSET ",
		".ListSites(req.Context(), pc)",
		".ListComponents(req.Context(), pc)",
		".ListPATs(req.Context(), pc)",
		`map[string]any{"sites": sites}`,
		`map[string]any{"components": pkgs}`,
		`map[string]any{"pats": pats}`,
	} {
		if strings.Contains(guarded, banned) {
			t.Errorf("resource list paging guard still contains %q", banned)
		}
	}
}

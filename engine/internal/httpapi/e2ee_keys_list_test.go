package httpapi

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/doc"
)

func TestE2EEKeysListConstants(t *testing.T) {
	if doc.E2EEKeyListDefaultLimit != 100 || doc.E2EEKeyListMaxLimit != 200 {
		t.Fatalf("E2EE key list limits = %d/%d, want 100/200", doc.E2EEKeyListDefaultLimit, doc.E2EEKeyListMaxLimit)
	}
}

func TestE2EEKeyCursorRoundTrip(t *testing.T) {
	id := uuid.New()
	for _, own := range []bool{true, false} {
		at := time.Unix(0, 1700000000123456789).UTC()
		raw := encodeE2EEKeyCursor(e2eeKeyCursor{own: own, at: at, id: id})
		got, ok := decodeE2EEKeyCursor(raw)
		if !ok {
			t.Fatalf("own=%v: round trip failed for %q", own, raw)
		}
		if got.own != own || !got.at.Equal(at) || got.id != id {
			t.Errorf("own=%v: decoded %+v, want own=%v at=%v id=%v", own, got, own, at, id)
		}
	}
	raw := encodeE2EEKeyCursor(e2eeKeyCursor{own: true, at: time.Unix(0, 0).UTC(), id: id})
	if got, ok := decodeE2EEKeyCursor(raw); !ok || !got.at.Equal(time.Unix(0, 0).UTC()) {
		t.Errorf("epoch-0 cursor rejected: ok=%v got=%+v", ok, got)
	}

	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	bad := []string{
		"",
		"   ",
		"!!!not-base64!!!",
		strings.Repeat("A", e2eeKeyCursorMaxBytes+1),
		enc("v2|1|1700000000000000000|" + id.String()),
		enc("v1|2|1700000000000000000|" + id.String()),
		enc("v1||1700000000000000000|" + id.String()),
		enc("v1|1|abc|" + id.String()),
		enc("v1|1|-5|" + id.String()),
		enc("v1|1|1700000000000000000|not-a-uuid"),
		enc("v1|1|1700000000000000000|" + uuid.Nil.String()),
		enc("v1|1|1700000000000000000"),
		enc("v1|1|1700000000000000000|" + id.String() + "|extra"),
	}
	for _, raw := range bad {
		if _, ok := decodeE2EEKeyCursor(raw); ok {
			t.Errorf("decodeE2EEKeyCursor(%q) accepted malformed cursor", raw)
		}
	}
}

func TestE2EEKeysHandlerValidationBeforeDB(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	call := func(rawQuery string) *httptest.ResponseRecorder {
		path := "/api/v1/e2ee/keys"
		if rawQuery != "" {
			path += "?" + rawQuery
		}
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		r.listE2EEKeys(rec, req, pc)
		return rec
	}
	for _, q := range []string{"limit=0", "limit=201", "limit=abc", "limit=-1", "limit=1.5"} {
		rec := call(q)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "limit must be between 1 and 200") {
			t.Errorf("%s: code=%d body=%s", q, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: missing no-store", q)
		}
	}
	for _, raw := range []string{"bad", "!!!", strings.Repeat("A", e2eeKeyCursorMaxBytes+1)} {
		rec := call("cursor=" + url.QueryEscape(raw))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid cursor") {
			t.Errorf("cursor=%q: code=%d body=%s", raw, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("cursor=%q: missing no-store", raw)
		}
	}
	rec := call("limit=999&cursor=bad")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "limit must be between 1 and 200") {
		t.Errorf("limit before cursor: code=%d body=%s", rec.Code, rec.Body.String())
	}
	valid := encodeE2EEKeyCursor(e2eeKeyCursor{own: true, at: time.Unix(0, 1700000000123456789).UTC(), id: uuid.New()})
	for _, q := range []string{"", "limit=1", "limit=200", "scope=tenant", "cursor=" + url.QueryEscape(valid), "scope=tenant&limit=25&cursor=" + url.QueryEscape(valid)} {
		rec := call(q)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "db unavailable") {
			t.Errorf("q=%q without db: code=%d body=%s, want 503", q, rec.Code, rec.Body.String())
		}
	}
}

func TestE2EEKeysListSQLGuard(t *testing.T) {
	read := func(parts ...string) string {
		raw, err := os.ReadFile(filepath.Join(parts...))
		if err != nil {
			t.Fatalf("read %v: %v", parts, err)
		}
		return strings.ReplaceAll(string(raw), "\r\n", "\n")
	}
	handlerText := read("e2ee_keys_list.go")
	routerText := read("router_e2ee.go")
	docText := read("..", "doc", "e2ee.go")
	all := handlerText + "\n" + routerText + "\n" + docText
	for _, want := range []string{
		"parseBoundedLimit(req.URL.Query().Get(\"limit\"), doc.E2EEKeyListDefaultLimit, doc.E2EEKeyListMaxLimit)",
		"decodeE2EEKeyCursor(raw)",
		"if r.svc.Doc == nil {",
		`"db unavailable"`,
		`r.mux.HandleFunc("GET /api/v1/e2ee/keys", r.withAuth(r.listE2EEKeys))`,
		`keysetListResponse("keys", page.Keys, page.Total, page.HasMore, nextCursor)`,
		`encodeE2EEKeyCursor(e2eeKeyCursor{own: last.PrincipalID == pc.EffectiveUserID(), at: last.CreatedAt, id: last.ID})`,
		// service
		"E2EEKeyListDefaultLimit = 100",
		"E2EEKeyListMaxLimit     = 200",
		"func (s *Service) ListE2EEKeysPage(",
		"AND (NOT $2::boolean",
		"OR ((principal_id = $1), created_at, id) < ($3::boolean, $4::timestamptz, $5::uuid))",
		"ORDER BY (principal_id = $1) DESC, created_at DESC, id DESC\n\t\t\t\tLIMIT $6",
		"OR (created_at, id) < ($3::timestamptz, $4::uuid))",
		"ORDER BY created_at DESC, id DESC\n\t\t\t\tLIMIT $5",
		"SELECT COUNT(*) FROM user_e2ee_keys WHERE status = 'active'",
		"SELECT COUNT(*) FROM user_e2ee_keys WHERE principal_id = $1",
		"page := &E2EEKeyPage{Keys: []E2EEKeyRecord{}}",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("E2EE keys list paging guard missing %q", want)
		}
	}
	for _, banned := range []string{
		"OFFSET ",
		`map[string]any{"keys": keys}`,
		"keys, err := r.svc.Doc.ListE2EEKeys(req.Context(), pc, scope)",
		"ORDER BY (principal_id = $1) DESC, created_at DESC\n",
		"ORDER BY created_at DESC\n",
	} {
		if strings.Contains(all, banned) {
			t.Errorf("E2EE keys list guard still contains %q", banned)
		}
	}
}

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

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestTenantMemberCursorCodec(t *testing.T) {
	if tenantMemberListDefaultLimit != 50 || tenantMemberListMaxLimit != 200 || tenantMemberCursorMaxBytes != 1024 {
		t.Fatalf("constants mismatch: %d %d %d", tenantMemberListDefaultLimit, tenantMemberListMaxLimit, tenantMemberCursorMaxBytes)
	}
	id := uuid.New()
	for _, want := range []tenantMemberCursor{
		{rank: 4, name: "amy", id: id},
		{rank: 0, name: "", id: id},
		{rank: 2, name: "张|三|ping", id: id},
	} {
		raw := encodeTenantMemberCursor(want)
		if len(raw) > tenantMemberCursorMaxBytes {
			t.Fatalf("encoded cursor too long: %d", len(raw))
		}
		got, ok := decodeTenantMemberCursor(raw)
		if !ok || got != want {
			t.Fatalf("roundtrip %+v: got %+v ok=%v", want, got, ok)
		}
	}
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	bad := []string{
		"",
		"   ",
		"!!!not-base64!!!",
		enc("v2|1|amy|" + id.String()),
		enc("v1"),
		enc("v1|1"),
		enc("v1|1|amy"),
		enc("v1|-1|amy|" + id.String()),
		enc("v1|5|amy|" + id.String()),
		enc("v1|abc|amy|" + id.String()),
		enc("v1|1|amy|not-a-uuid"),
		enc("v1|1|amy|00000000-0000-0000-0000-000000000000"),
		enc("v1|1|" + strings.Repeat("a", 513) + "|" + id.String()),
		strings.Repeat("A", tenantMemberCursorMaxBytes+1),
	}
	for _, raw := range bad {
		if got, ok := decodeTenantMemberCursor(raw); ok {
			t.Errorf("decode(%q) accepted: %+v", raw, got)
		}
	}
}

func TestParseTenantMemberListCursor(t *testing.T) {
	if c, err := parseTenantMemberListCursor("  "); err != nil || c != nil {
		t.Fatalf("empty cursor = %+v err=%v, want nil,nil", c, err)
	}
	want := tenantMemberCursor{rank: 3, name: "bob", id: uuid.New()}
	got, err := parseTenantMemberListCursor(" " + encodeTenantMemberCursor(want) + " ")
	if err != nil || got == nil || *got != want {
		t.Fatalf("parse valid cursor = %+v err=%v", got, err)
	}
	_, err = parseTenantMemberListCursor("bad-cursor")
	appErr, ok := err.(*domain.AppError)
	if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "invalid cursor" {
		t.Fatalf("parse bad cursor err=%#v, want 400 invalid cursor", err)
	}
}

func TestTenantMemberSearchPattern(t *testing.T) {
	if got := tenantMemberSearchPattern(""); got != "" {
		t.Fatalf("empty pattern = %q, want empty", got)
	}
	if got := tenantMemberSearchPattern(`50%_off\x`); got != `%50\%\_off\\x%` {
		t.Fatalf("escaped pattern = %q", got)
	}
}

func TestListTenantMembersPagingValidatesBeforeDB(t *testing.T) {
	r := &Router{}
	admin := templateTestPC("admin:manage")
	call := func(path string, pc *domain.PrincipalContext) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r.listTenantMembers(rec, httptest.NewRequest(http.MethodGet, path, nil), pc)
		return rec
	}
	for _, raw := range []string{"0", "201", "abc", "-1", "1.5"} {
		rec := call("/api/v1/tenant/members?limit="+raw, admin)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "limit must be between 1 and 200") {
			t.Errorf("limit=%s: code=%d body=%s", raw, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("limit=%s: missing no-store", raw)
		}
	}
	for _, raw := range []string{"bad", "!!!", strings.Repeat("A", 1025)} {
		rec := call("/api/v1/tenant/members?cursor="+url.QueryEscape(raw), admin)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid cursor") {
			t.Errorf("cursor=%q: code=%d body=%s", raw, rec.Code, rec.Body.String())
		}
	}
	rec := call("/api/v1/tenant/members?limit=999&cursor=bad", admin)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "limit must be between 1 and 200") {
		t.Errorf("limit before cursor: code=%d body=%s", rec.Code, rec.Body.String())
	}
	valid := encodeTenantMemberCursor(tenantMemberCursor{rank: 2, name: "amy", id: uuid.New()})
	for _, path := range []string{
		"/api/v1/tenant/members",
		"/api/v1/tenant/members?limit=1",
		"/api/v1/tenant/members?limit=200",
		"/api/v1/tenant/members?q=amy&limit=25",
		"/api/v1/tenant/members?cursor=" + url.QueryEscape(valid),
	} {
		rec := call(path, admin)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "db unavailable") {
			t.Errorf("%s without db: code=%d body=%s, want 503", path, rec.Code, rec.Body.String())
		}
	}
	nonAdmin := templateTestPC("knowledge:read")
	if rec := call("/api/v1/tenant/members?limit=0", nonAdmin); rec.Code != http.StatusForbidden {
		t.Errorf("non-admin with bad limit = %d, want 403", rec.Code)
	}
}

func TestTenantMemberListSQLGuard(t *testing.T) {
	dir := "."
	src, err := os.ReadFile(filepath.Join(dir, "tenant_members.go"))
	if err != nil {
		t.Fatalf("read tenant_members.go: %v", err)
	}
	listSrc, err := os.ReadFile(filepath.Join(dir, "tenant_members_list.go"))
	if err != nil {
		t.Fatalf("read tenant_members_list.go: %v", err)
	}
	all := string(src) + "\n" + string(listSrc)
	for _, want := range []string{
		"visible AS (",
		"ORDER BY role_rank DESC, LOWER(display_name) ASC, id ASC",
		"OR role_rank < $4",
		"OR (role_rank = $4 AND LOWER(display_name) > $5)",
		"OR (role_rank = $4 AND LOWER(display_name) = $5 AND id > $6)",
		"LIMIT $7",
		"SELECT COUNT(*) FROM visible",
		"tenantMemberListDefaultLimit, tenantMemberListMaxLimit",
		`"next_cursor": page.nextCursor`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("tenant member paging guard missing %q", want)
		}
	}
	for _, banned := range []string{
		"OFFSET ",
		"tenantMemberListSQL, pc.TenantID)",
		`"total": len(views)`,
	} {
		if strings.Contains(all, banned) {
			t.Errorf("tenant member paging guard still contains %q", banned)
		}
	}
}

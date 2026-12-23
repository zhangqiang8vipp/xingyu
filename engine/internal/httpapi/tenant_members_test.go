package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/domain"
)

func TestApplyTenantMemberOverride(t *testing.T) {
	cases := []struct {
		base, overrideRole, overrideStatus string
		wantRole, wantStatus               string
	}{
		{"owner", "", "", "owner", "active"},
		{"viewer", "", "", "readonly", "active"},
		{"", "", "", "", "none"},
		{"owner", "member", "active", "member", "active"},
		{"owner", "member", "", "member", "active"},
		{"owner", "editor", "active", "member", "active"},
		{"owner", "admin", "suspended", "admin", "suspended"},
		{"", "owner", "active", "owner", "active"},
		{"", "weird", "active", "member", "active"},
		{"owner", "readonly", "SUSPENDED", "readonly", "suspended"},
	}
	for _, tc := range cases {
		role, status := applyTenantMemberOverride(tc.base, tc.overrideRole, tc.overrideStatus)
		if role != tc.wantRole || status != tc.wantStatus {
			t.Errorf("applyTenantMemberOverride(%q,%q,%q) = (%q,%q), want (%q,%q)",
				tc.base, tc.overrideRole, tc.overrideStatus, role, status, tc.wantRole, tc.wantStatus)
		}
	}
}

func TestTenantMemberViewScopes(t *testing.T) {
	if got := tenantMemberViewScopes("owner", "suspended"); len(got) != 0 {
		t.Fatalf("suspended scopes = %v, want empty", got)
	}
	if got := tenantMemberViewScopes("", "none"); len(got) != 0 {
		t.Fatalf("none scopes = %v, want empty", got)
	}
	if got := tenantMemberViewScopes("readonly", "active"); len(got) != 1 || got[0] != "knowledge:read" {
		t.Fatalf("readonly scopes = %v", got)
	}
	if got := tenantMemberViewScopes("member", "active"); len(got) != 3 || got[0] != "knowledge:read" || got[2] != "publication:publish" {
		t.Fatalf("member scopes = %v", got)
	}
	if got := tenantMemberViewScopes("admin", "active"); len(got) != 4 {
		t.Fatalf("admin scopes = %v", got)
	}
}

func TestSortTenantMemberViewsAndQuery(t *testing.T) {
	idOwner, idMember, idRO := uuid.New(), uuid.New(), uuid.New()
	views := []tenantMemberView{
		{PrincipalID: idRO, DisplayName: "Zoe", Role: auth.TenantRoleReadonly, Email: "zoe@example.com", Handle: "zoe"},
		{PrincipalID: idMember, DisplayName: "Bob", Role: auth.TenantRoleMember, Email: "bob@example.com", Handle: "bob"},
		{PrincipalID: idOwner, DisplayName: "amy", Role: auth.TenantRoleOwner, Email: "amy@example.com", Handle: "amy"},
	}
	sortTenantMemberViews(views)
	if views[0].PrincipalID != idOwner || views[1].PrincipalID != idMember || views[2].PrincipalID != idRO {
		t.Fatalf("sort order mismatch: %+v", views)
	}
	if !tenantMemberMatchesQuery(views[1], "") || !tenantMemberMatchesQuery(views[1], "BOB") || !tenantMemberMatchesQuery(views[1], "example.com") {
		t.Fatal("expected query match on name/email/handle")
	}
	if tenantMemberMatchesQuery(views[1], "amy") {
		t.Fatal("unexpected match for unrelated query")
	}
	if !tenantMemberMatchesQuery(views[1], idMember.String()[:8]) {
		t.Fatal("expected query match on principal id prefix")
	}
}

func TestTenantOwnerOK(t *testing.T) {
	owner := &domain.PrincipalContext{TenantRole: auth.TenantRoleOwner, Scopes: map[string]bool{"admin:manage": true}}
	if !tenantOwnerOK(owner) {
		t.Fatal("owner session must be owner-ok")
	}
	member := &domain.PrincipalContext{TenantRole: auth.TenantRoleMember, Scopes: map[string]bool{"admin:manage": false}}
	if tenantOwnerOK(member) {
		t.Fatal("member must not be owner-ok")
	}
	adminManageOnly := &domain.PrincipalContext{TenantRole: auth.TenantRoleAdmin, Scopes: map[string]bool{"admin:manage": true}}
	if tenantOwnerOK(adminManageOnly) {
		t.Fatal("admin:manage (without owner role or wildcard admin) must not be owner-ok")
	}
	wildcardPAT := &domain.PrincipalContext{Scopes: map[string]bool{"admin": true}}
	if !tenantOwnerOK(wildcardPAT) {
		t.Fatal("wildcard/admin PAT must be owner-ok")
	}
	if tenantOwnerOK(nil) {
		t.Fatal("nil principal must not be owner-ok")
	}
}

func TestTenantMemberHandlersWithoutDB(t *testing.T) {
	r := &Router{svc: Services{}}
	reqWithID := func(method, body, id string) *http.Request {
		req := httptest.NewRequest(method, "/api/v1/tenant/members/"+id, strings.NewReader(body))
		req.SetPathValue("principalID", id)
		return req
	}

	// 1. Non-admin is rejected regardless of input.
	nonAdmin := templateTestPC("knowledge:read")
	rec := httptest.NewRecorder()
	r.listTenantMembers(rec, httptest.NewRequest(http.MethodGet, "/api/v1/tenant/members", nil), nonAdmin)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("list as non-admin = %d, want 403", rec.Code)
	}
	rec = httptest.NewRecorder()
	r.upsertTenantMember(rec, reqWithID(http.MethodPut, `{"role":"member"}`, uuid.NewString()), nonAdmin)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("upsert as non-admin = %d, want 403", rec.Code)
	}
	rec = httptest.NewRecorder()
	r.deleteTenantMemberOverride(rec, reqWithID(http.MethodDelete, "", uuid.NewString()), nonAdmin)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("delete as non-admin = %d, want 403", rec.Code)
	}

	admin := templateTestPC("admin:manage")

	// 2. Input validation happens before any DB access.
	rec = httptest.NewRecorder()
	r.upsertTenantMember(rec, reqWithID(http.MethodPut, `{"role":"member"}`, "not-a-uuid"), admin)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("upsert bad id = %d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	r.upsertTenantMember(rec, reqWithID(http.MethodPut, `{bad`, uuid.NewString()), admin)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("upsert bad JSON = %d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	r.upsertTenantMember(rec, reqWithID(http.MethodPut, `{"role":"superuser"}`, uuid.NewString()), admin)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("upsert bad role = %d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	r.upsertTenantMember(rec, reqWithID(http.MethodPut, `{"role":"member","status":"deleted"}`, uuid.NewString()), admin)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("upsert bad status = %d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	r.deleteTenantMemberOverride(rec, reqWithID(http.MethodDelete, "", "not-a-uuid"), admin)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("delete bad id = %d, want 400", rec.Code)
	}

	// 3. Valid requests with no DB pool degrade to 503 rather than panicking.
	rec = httptest.NewRecorder()
	r.listTenantMembers(rec, httptest.NewRequest(http.MethodGet, "/api/v1/tenant/members", nil), admin)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("list without db = %d, want 503", rec.Code)
	}
	rec = httptest.NewRecorder()
	r.upsertTenantMember(rec, reqWithID(http.MethodPut, `{"role":"member"}`, uuid.NewString()), admin)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("upsert without db = %d, want 503", rec.Code)
	}
	rec = httptest.NewRecorder()
	r.deleteTenantMemberOverride(rec, reqWithID(http.MethodDelete, "", uuid.NewString()), admin)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("delete without db = %d, want 503", rec.Code)
	}

	// 4. Role matrix is static and needs no DB.
	rec = httptest.NewRecorder()
	pc := templateTestPC("knowledge:read")
	pc.TenantRole = auth.TenantRoleMember
	r.getTenantRoles(rec, httptest.NewRequest(http.MethodGet, "/api/v1/tenant/roles", nil), pc)
	if rec.Code != http.StatusOK {
		t.Fatalf("roles = %d, want 200", rec.Code)
	}
	var out struct {
		Data struct {
			Roles       []auth.TenantRoleInfo `json:"roles"`
			CurrentRole string                `json:"current_role"`
			Scopes      []string              `json:"scopes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode roles: %v", err)
	}
	if len(out.Data.Roles) != 4 || out.Data.CurrentRole != auth.TenantRoleMember || len(out.Data.Scopes) != 4 {
		t.Fatalf("roles payload mismatch: %+v", out.Data)
	}
	if out.Data.Roles[0].Role != auth.TenantRoleOwner || out.Data.Roles[3].Role != auth.TenantRoleReadonly {
		t.Fatalf("roles order mismatch: %+v", out.Data.Roles)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", rec.Header().Get("Cache-Control"))
	}
}

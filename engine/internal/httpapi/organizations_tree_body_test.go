package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/domain"
)

func orgTreeTestPC() *domain.PrincipalContext {
	return &domain.PrincipalContext{
		RequestID:  "req-org-test",
		TenantID:   uuid.New(),
		ActorID:    uuid.New(),
		TenantRole: auth.TenantRoleOwner,
		Scopes:     map[string]bool{auth.ScopeAdminManage: true},
	}
}

func orgTreeReq(method, path, body string, pathValues map[string]string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range pathValues {
		req.SetPathValue(k, v)
	}
	return req
}

// TestOrgTreeWriteHandlersSeparateParseErrorsBeforeDB verifies that the five
// organization tree write handlers reject malformed and oversized bodies with
// 400/413 before touching the database, and that validation errors still take
// precedence over any DB access.
func TestOrgTreeWriteHandlersSeparateParseErrorsBeforeDB(t *testing.T) {
	orgID := uuid.NewString()
	memberID := uuid.NewString()
	big := strings.Repeat("a", orgTreeBodyMaxBytes+1)
	cases := []struct {
		name     string
		handler  func(*Router, http.ResponseWriter, *http.Request, *domain.PrincipalContext)
		path     string
		pathVals map[string]string
		body     string
		status   int
		wantMsg  string
	}{
		// POST /api/v1/organizations
		{"create org malformed", (*Router).createOrganization, "/api/v1/organizations", nil, `{"name":`, 400, "invalid JSON"},
		{"create org empty body", (*Router).createOrganization, "/api/v1/organizations", nil, ``, 400, "invalid JSON"},
		{"create org oversized", (*Router).createOrganization, "/api/v1/organizations", nil, big, 413, "request body too large"},
		{"create org missing name", (*Router).createOrganization, "/api/v1/organizations", nil, `{}`, 400, "name required"},
		{"create org bad slug", (*Router).createOrganization, "/api/v1/organizations", nil, `{"name":"Acme","slug":"bad slug!"}`, 400, "slug must contain only ASCII letters, digits, hyphens, or underscores"},
		// POST /api/v1/organizations/{id}/units
		{"create unit bad org id", (*Router).createOrganizationUnit, "/api/v1/organizations/x/units", map[string]string{"id": "x"}, `{"name":"Ops"}`, 400, "invalid org id"},
		{"create unit malformed", (*Router).createOrganizationUnit, "/api/v1/organizations/" + orgID + "/units", map[string]string{"id": orgID}, `{"name":`, 400, "invalid JSON"},
		{"create unit oversized", (*Router).createOrganizationUnit, "/api/v1/organizations/" + orgID + "/units", map[string]string{"id": orgID}, big, 413, "request body too large"},
		{"create unit missing name", (*Router).createOrganizationUnit, "/api/v1/organizations/" + orgID + "/units", map[string]string{"id": orgID}, `{}`, 400, "name required"},
		// POST /api/v1/organizations/{id}/teams
		{"create team bad org id", (*Router).createOrganizationTeam, "/api/v1/organizations/x/teams", map[string]string{"id": "x"}, `{"name":"Core"}`, 400, "invalid org id"},
		{"create team malformed", (*Router).createOrganizationTeam, "/api/v1/organizations/" + orgID + "/teams", map[string]string{"id": orgID}, `{"name":`, 400, "invalid JSON"},
		{"create team oversized", (*Router).createOrganizationTeam, "/api/v1/organizations/" + orgID + "/teams", map[string]string{"id": orgID}, big, 413, "request body too large"},
		{"create team missing name", (*Router).createOrganizationTeam, "/api/v1/organizations/" + orgID + "/teams", map[string]string{"id": orgID}, `{}`, 400, "name required"},
		// POST /api/v1/organizations/{id}/members
		{"create member bad org id", (*Router).createOrganizationMember, "/api/v1/organizations/x/members", map[string]string{"id": "x"}, `{"email":"a@b.com"}`, 400, "invalid org id"},
		{"create member malformed", (*Router).createOrganizationMember, "/api/v1/organizations/" + orgID + "/members", map[string]string{"id": orgID}, `{"email":`, 400, "invalid JSON"},
		{"create member oversized", (*Router).createOrganizationMember, "/api/v1/organizations/" + orgID + "/members", map[string]string{"id": orgID}, big, 413, "request body too large"},
		{"create member missing email", (*Router).createOrganizationMember, "/api/v1/organizations/" + orgID + "/members", map[string]string{"id": orgID}, `{}`, 400, "email required"},
		{"create member bad email", (*Router).createOrganizationMember, "/api/v1/organizations/" + orgID + "/members", map[string]string{"id": orgID}, `{"email":"nope"}`, 400, "email is not a valid address"},
		{"create member bad role", (*Router).createOrganizationMember, "/api/v1/organizations/" + orgID + "/members", map[string]string{"id": orgID}, `{"email":"a@b.com","role":"root"}`, 400, "role must be one of owner, admin, member, viewer, readonly"},
		// PATCH /api/v1/organizations/{id}/members/{memberId}
		{"update member bad org id", (*Router).updateOrganizationMember, "/api/v1/organizations/x/members/" + memberID, map[string]string{"id": "x", "memberId": memberID}, `{"role":"admin"}`, 400, "invalid org id"},
		{"update member bad member id", (*Router).updateOrganizationMember, "/api/v1/organizations/" + orgID + "/members/x", map[string]string{"id": orgID, "memberId": "x"}, `{"role":"admin"}`, 400, "invalid member id"},
		{"update member malformed", (*Router).updateOrganizationMember, "/api/v1/organizations/" + orgID + "/members/" + memberID, map[string]string{"id": orgID, "memberId": memberID}, `{"role":`, 400, "invalid JSON"},
		{"update member oversized", (*Router).updateOrganizationMember, "/api/v1/organizations/" + orgID + "/members/" + memberID, map[string]string{"id": orgID, "memberId": memberID}, big, 413, "request body too large"},
		{"update member missing role", (*Router).updateOrganizationMember, "/api/v1/organizations/" + orgID + "/members/" + memberID, map[string]string{"id": orgID, "memberId": memberID}, `{}`, 400, "role is required"},
		{"update member bad role", (*Router).updateOrganizationMember, "/api/v1/organizations/" + orgID + "/members/" + memberID, map[string]string{"id": orgID, "memberId": memberID}, `{"role":"root"}`, 400, "role must be one of owner, admin, member, viewer, readonly"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			tc.handler(&Router{}, rec, orgTreeReq(http.MethodPost, tc.path, tc.body, tc.pathVals), orgTreeTestPC())
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.status, rec.Body.String())
			}
			if got := decodeBodyConsistencyError(t, rec); got != tc.wantMsg {
				t.Fatalf("message = %q, want %q", got, tc.wantMsg)
			}
		})
	}
}

// TestOrgTreeWriteHandlersUseBoundedDecoder guards that the extracted
// organization handlers decode through decodeRequiredJSONBody and that the
// parity router delegates to them instead of carrying inline decoders.
func TestOrgTreeWriteHandlersUseBoundedDecoder(t *testing.T) {
	src, err := os.ReadFile("organizations_tree.go")
	if err != nil {
		t.Fatalf("read organizations_tree.go: %v", err)
	}
	text := string(src)
	if got := strings.Count(text, "decodeRequiredJSONBody(req.Body, orgTreeBodyMaxBytes, &in)"); got != 5 {
		t.Errorf("organizations_tree.go bounded decoders = %d, want 5", got)
	}
	parity, err := os.ReadFile("router_parity.go")
	if err != nil {
		t.Fatalf("read router_parity.go: %v", err)
	}
	ptext := string(parity)
	for _, needle := range []string{
		`r.withAuth(r.createOrganization)`,
		`r.withAuth(r.createOrganizationUnit)`,
		`r.withAuth(r.createOrganizationTeam)`,
		`r.withAuth(r.createOrganizationMember)`,
		`r.withAuth(r.updateOrganizationMember)`,
	} {
		if !strings.Contains(ptext, needle) {
			t.Errorf("router_parity.go missing delegation %s", needle)
		}
	}
	if strings.Contains(ptext, "INSERT INTO organization_members") {
		t.Error("router_parity.go still carries the inline organization members insert")
	}
}

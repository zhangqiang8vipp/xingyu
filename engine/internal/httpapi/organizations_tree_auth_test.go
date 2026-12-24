package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/domain"
)

func orgTreeNonAdminPC() *domain.PrincipalContext {
	return &domain.PrincipalContext{
		RequestID:  "req-org-nonadmin",
		TenantID:   uuid.New(),
		ActorID:    uuid.New(),
		TenantRole: auth.TenantRoleMember,
		Scopes:     map[string]bool{"knowledge:read": true, "knowledge:write": true},
	}
}

func orgTreeAdminOnlyPC() *domain.PrincipalContext {
	return &domain.PrincipalContext{
		RequestID:  "req-org-admin",
		TenantID:   uuid.New(),
		ActorID:    uuid.New(),
		TenantRole: auth.TenantRoleAdmin,
		Scopes:     map[string]bool{auth.ScopeAdminManage: true},
	}
}

// TestOrgTreeWriteHandlersRequireAdmin verifies that all eight organization
// tree write handlers (create/update/delete across orgs, units, teams,
// members) reject ordinary tenant members with 403 before any body decoding or
// database access: organization member roles feed implicit tenant role
// resolution, so non-admins must not be able to create or edit the tree.
func TestOrgTreeWriteHandlersRequireAdmin(t *testing.T) {
	orgID := uuid.NewString()
	memberID := uuid.NewString()
	unitID := uuid.NewString()
	teamID := uuid.NewString()
	cases := []struct {
		name     string
		handler  func(*Router, http.ResponseWriter, *http.Request, *domain.PrincipalContext)
		path     string
		pathVals map[string]string
	}{
		{"create org", (*Router).createOrganization, "/api/v1/organizations", nil},
		{"create unit", (*Router).createOrganizationUnit, "/api/v1/organizations/" + orgID + "/units", map[string]string{"id": orgID}},
		{"create team", (*Router).createOrganizationTeam, "/api/v1/organizations/" + orgID + "/teams", map[string]string{"id": orgID}},
		{"create member", (*Router).createOrganizationMember, "/api/v1/organizations/" + orgID + "/members", map[string]string{"id": orgID}},
		{"update member", (*Router).updateOrganizationMember, "/api/v1/organizations/" + orgID + "/members/" + memberID, map[string]string{"id": orgID, "memberId": memberID}},
		{"delete unit", (*Router).deleteOrganizationUnit, "/api/v1/organizations/" + orgID + "/units/" + unitID, map[string]string{"id": orgID, "unitId": unitID}},
		{"delete team", (*Router).deleteOrganizationTeam, "/api/v1/organizations/" + orgID + "/teams/" + teamID, map[string]string{"id": orgID, "teamId": teamID}},
		{"delete member", (*Router).deleteOrganizationMember, "/api/v1/organizations/" + orgID + "/members/" + memberID, map[string]string{"id": orgID, "memberId": memberID}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			// Empty body: if the auth gate were after decoding this would be a
			// 400 invalid JSON instead of 403.
			tc.handler(&Router{}, rec, orgTreeReq(http.MethodPost, tc.path, ``, tc.pathVals), orgTreeNonAdminPC())
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403 (%s)", rec.Code, rec.Body.String())
			}
			if got := decodeBodyConsistencyError(t, rec); got != "admin scope required" {
				t.Fatalf("message = %q, want %q", got, "admin scope required")
			}
		})
	}
}

// TestOrgTreeAdminGatePassesForAdminOnlyScope proves the gate accepts an admin
// scope holder (without owner role) and lets the handler proceed to normal
// request validation.
func TestOrgTreeAdminGatePassesForAdminOnlyScope(t *testing.T) {
	rec := httptest.NewRecorder()
	(&Router{}).createOrganization(rec, orgTreeReq(http.MethodPost, "/api/v1/organizations", `{}`, nil), orgTreeAdminOnlyPC())
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (%s)", rec.Code, rec.Body.String())
	}
	if got := decodeBodyConsistencyError(t, rec); got != "name required" {
		t.Fatalf("message = %q, want %q", got, "name required")
	}
}

// TestOrgOwnerGrantGate checks that only tenant owners can grant the owner
// role, while other roles remain available to tenant admins.
func TestOrgOwnerGrantGate(t *testing.T) {
	owner := orgTreeTestPC()
	admin := orgTreeAdminOnlyPC()
	cases := []struct {
		name string
		pc   *domain.PrincipalContext
		role string
		want bool
	}{
		{"owner grants owner", owner, auth.TenantRoleOwner, true},
		{"admin grants admin", admin, auth.TenantRoleAdmin, true},
		{"admin grants member", admin, auth.TenantRoleMember, true},
		{"admin grants owner", admin, auth.TenantRoleOwner, false},
		{"non-admin grants owner", orgTreeNonAdminPC(), auth.TenantRoleOwner, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			got := requireOrgOwnerGrant(rec, tc.pc, tc.role)
			if got != tc.want {
				t.Fatalf("requireOrgOwnerGrant = %v, want %v", got, tc.want)
			}
			if tc.want {
				return
			}
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", rec.Code)
			}
			if msg := decodeBodyConsistencyError(t, rec); msg != "owner role requires tenant owner" {
				t.Fatalf("message = %q, want %q", msg, "owner role requires tenant owner")
			}
		})
	}
}

// TestOrgTreeMemberOwnerGrantBlockedBeforeDB verifies the member write handlers
// refuse an admin (non-owner) attempt to grant the owner role before touching
// the database.
func TestOrgTreeMemberOwnerGrantBlockedBeforeDB(t *testing.T) {
	orgID := uuid.NewString()
	memberID := uuid.NewString()
	cases := []struct {
		name     string
		handler  func(*Router, http.ResponseWriter, *http.Request, *domain.PrincipalContext)
		path     string
		pathVals map[string]string
		body     string
	}{
		{"create member owner", (*Router).createOrganizationMember, "/api/v1/organizations/" + orgID + "/members", map[string]string{"id": orgID}, `{"email":"someone@example.com","role":"owner"}`},
		{"update member owner", (*Router).updateOrganizationMember, "/api/v1/organizations/" + orgID + "/members/" + memberID, map[string]string{"id": orgID, "memberId": memberID}, `{"role":"owner"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			tc.handler(&Router{}, rec, orgTreeReq(http.MethodPost, tc.path, tc.body, tc.pathVals), orgTreeAdminOnlyPC())
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403 (%s)", rec.Code, rec.Body.String())
			}
			if got := decodeBodyConsistencyError(t, rec); got != "owner role requires tenant owner" {
				t.Fatalf("message = %q, want %q", got, "owner role requires tenant owner")
			}
		})
	}
}

type orgTreeFakeRow struct {
	exists bool
	err    error
}

func (r orgTreeFakeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	if len(dest) != 1 {
		return errors.New("unexpected scan dest count")
	}
	p, ok := dest[0].(*bool)
	if !ok {
		return errors.New("unexpected scan dest type")
	}
	*p = r.exists
	return nil
}

type orgTreeFakeQuerier struct {
	exists bool
	err    error
	calls  []string
}

func (q *orgTreeFakeQuerier) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	q.calls = append(q.calls, sql)
	return orgTreeFakeRow{exists: q.exists, err: q.err}
}

func orgTreeAppError(t *testing.T, err error) *domain.AppError {
	t.Helper()
	var ae *domain.AppError
	if !errors.As(err, &ae) {
		t.Fatalf("error %v is not a *domain.AppError", err)
	}
	return ae
}

// TestOrgTreeReferentialChecks covers the tenant/organization ownership checks
// placed before inserting units, teams and members.
func TestOrgTreeReferentialChecks(t *testing.T) {
	ctx := context.Background()
	tenantID, orgID, childID := uuid.New(), uuid.New(), uuid.New()

	q := &orgTreeFakeQuerier{exists: true}
	if err := requireOrgInTenant(ctx, q, tenantID, orgID); err != nil {
		t.Fatalf("requireOrgInTenant(exists) = %v", err)
	}
	if len(q.calls) != 1 || !strings.Contains(q.calls[0], "FROM organizations") || !strings.Contains(q.calls[0], "tenant_id = $2") {
		t.Fatalf("unexpected organizations query: %v", q.calls)
	}

	q = &orgTreeFakeQuerier{exists: false}
	ae := orgTreeAppError(t, requireOrgInTenant(ctx, q, tenantID, orgID))
	if ae.HTTPStatus != http.StatusNotFound || ae.Message != "organization not found" {
		t.Fatalf("missing org error = %d %q", ae.HTTPStatus, ae.Message)
	}

	boom := errors.New("boom")
	q = &orgTreeFakeQuerier{err: boom}
	if err := requireOrgInTenant(ctx, q, tenantID, orgID); !errors.Is(err, boom) {
		t.Fatalf("query error = %v, want boom", err)
	}

	q = &orgTreeFakeQuerier{exists: false}
	ae = orgTreeAppError(t, requireOrgUnitInOrganization(ctx, q, tenantID, orgID, childID, "parent_unit_id"))
	if ae.HTTPStatus != http.StatusBadRequest || ae.Message != "parent_unit_id does not belong to organization" {
		t.Fatalf("parent unit error = %d %q", ae.HTTPStatus, ae.Message)
	}
	if !strings.Contains(q.calls[0], "FROM organization_units") || !strings.Contains(q.calls[0], "organization_id = $2") || !strings.Contains(q.calls[0], "tenant_id = $3") {
		t.Fatalf("unexpected unit query: %v", q.calls)
	}

	q = &orgTreeFakeQuerier{exists: false}
	ae = orgTreeAppError(t, requireOrgUnitInOrganization(ctx, q, tenantID, orgID, childID, "unit_id"))
	if ae.Message != "unit_id does not belong to organization" {
		t.Fatalf("unit error message = %q", ae.Message)
	}

	q = &orgTreeFakeQuerier{exists: false}
	ae = orgTreeAppError(t, requireOrgTeamInOrganization(ctx, q, tenantID, orgID, childID))
	if ae.HTTPStatus != http.StatusBadRequest || ae.Message != "team_id does not belong to organization" {
		t.Fatalf("team error = %d %q", ae.HTTPStatus, ae.Message)
	}
	if !strings.Contains(q.calls[0], "FROM organization_teams") {
		t.Fatalf("unexpected team query: %v", q.calls)
	}

	q = &orgTreeFakeQuerier{exists: true}
	if err := requireOrgUnitInOrganization(ctx, q, tenantID, orgID, childID, "unit_id"); err != nil {
		t.Fatalf("unit exists = %v", err)
	}
	if err := requireOrgTeamInOrganization(ctx, q, tenantID, orgID, childID); err != nil {
		t.Fatalf("team exists = %v", err)
	}
}

func TestIsOrganizationSlugUniqueViolation(t *testing.T) {
	if !isOrganizationSlugUniqueViolation(&pgconn.PgError{Code: "23505", ConstraintName: organizationSlugUniqueConstraint}) {
		t.Error("matching unique violation not detected")
	}
	if !isOrganizationSlugUniqueViolation(&pgconn.PgError{Code: "23505", ConstraintName: organizationSlugUniqueConstraint, Where: "x"}) {
		t.Error("matching unique violation with extra fields not detected")
	}
	if isOrganizationSlugUniqueViolation(&pgconn.PgError{Code: "23505", ConstraintName: "other"}) {
		t.Error("unrelated unique violation misdetected")
	}
	if isOrganizationSlugUniqueViolation(&pgconn.PgError{Code: "23503", ConstraintName: organizationSlugUniqueConstraint}) {
		t.Error("non-unique pg error misdetected")
	}
	if isOrganizationSlugUniqueViolation(errors.New("boom")) {
		t.Error("plain error misdetected")
	}
}

// TestOrgTreeHandlersWireGuards is a source guard ensuring every write handler
// keeps its admin gate, the member handlers keep the owner grant check, and
// the child inserts keep the tenant/organization referential checks.
func TestOrgTreeHandlersWireGuards(t *testing.T) {
	src, err := os.ReadFile("organizations_tree.go")
	if err != nil {
		t.Fatalf("read organizations_tree.go: %v", err)
	}
	text := string(src)
	for _, check := range []struct {
		needle string
		want   int
	}{
		{"if !requireOrgTreeAdmin(w, pc) {", 8},
		{"if !requireOrgOwnerGrant(w, pc, role) {", 2},
		{"if err := requireOrgInTenant(req.Context(), tx, pc.TenantID, orgID); err != nil {", 3},
		{"requireOrgUnitInOrganization(req.Context(), tx, pc.TenantID, orgID, *in.ParentUnitID, \"parent_unit_id\")", 1},
		{"requireOrgUnitInOrganization(req.Context(), tx, pc.TenantID, orgID, *in.UnitID, \"unit_id\")", 2},
		{"requireOrgTeamInOrganization(req.Context(), tx, pc.TenantID, orgID, *in.TeamID)", 1},
		{"isOrganizationSlugUniqueViolation(err)", 1},
		{`organizationSlugUniqueConstraint = "organizations_tenant_id_slug_key"`, 1},
	} {
		if got := strings.Count(text, check.needle); got != check.want {
			t.Errorf("organizations_tree.go count(%q) = %d, want %d", check.needle, got, check.want)
		}
	}
	parity, err := os.ReadFile("router_parity.go")
	if err != nil {
		t.Fatalf("read router_parity.go: %v", err)
	}
	ptext := string(parity)
	for _, needle := range []string{
		`r.mux.HandleFunc("DELETE /api/v1/organizations/{id}/units/{unitId}", r.withAuth(r.deleteOrganizationUnit))`,
		`r.mux.HandleFunc("DELETE /api/v1/organizations/{id}/teams/{teamId}", r.withAuth(r.deleteOrganizationTeam))`,
		`r.mux.HandleFunc("DELETE /api/v1/organizations/{id}/members/{memberId}", r.withAuth(r.deleteOrganizationMember))`,
	} {
		if !strings.Contains(ptext, needle) {
			t.Errorf("router_parity.go missing delegation %s", needle)
		}
	}
}

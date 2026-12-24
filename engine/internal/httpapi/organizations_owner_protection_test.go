package httpapi

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/domain"
)

// TestOrgMemberOwnerProtected verifies that only tenant owners may demote or
// remove an organization member whose current role is owner. Active
// organization owner membership contributes to the implicit tenant owner role,
// so stripping an owner must be gated exactly like granting the role.
func TestOrgMemberOwnerProtected(t *testing.T) {
	owner := orgTreeTestPC()
	admin := orgTreeAdminOnlyPC()
	nonAdmin := orgTreeNonAdminPC()
	cases := []struct {
		name        string
		pc          *domain.PrincipalContext
		currentRole string
		want        bool
	}{
		{"admin vs owner", admin, auth.TenantRoleOwner, true},
		{"admin vs OWNER trimmed", admin, " OWNER ", true},
		{"non-admin vs owner", nonAdmin, auth.TenantRoleOwner, true},
		{"owner vs owner", owner, auth.TenantRoleOwner, false},
		{"admin vs admin", admin, auth.TenantRoleAdmin, false},
		{"admin vs member", admin, auth.TenantRoleMember, false},
		{"admin vs empty", admin, "", false},
		{"owner vs member", owner, auth.TenantRoleMember, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := orgMemberOwnerProtected(tc.pc, tc.currentRole); got != tc.want {
				t.Fatalf("orgMemberOwnerProtected(%q) = %v, want %v", tc.currentRole, got, tc.want)
			}
		})
	}
}

func TestOrgOwnerProtectedError(t *testing.T) {
	err := orgOwnerProtectedError()
	ae := orgTreeAppError(t, err)
	if ae.HTTPStatus != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", ae.HTTPStatus)
	}
	if ae.Code != domain.ErrScopeInsufficient {
		t.Fatalf("code = %v, want %v", ae.Code, domain.ErrScopeInsufficient)
	}
	if ae.Message != "owner role requires tenant owner" {
		t.Fatalf("message = %q, want %q", ae.Message, "owner role requires tenant owner")
	}
}

type orgRoleFakeRow struct {
	role string
	err  error
}

func (r orgRoleFakeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	if len(dest) != 1 {
		return errors.New("unexpected scan dest count")
	}
	p, ok := dest[0].(*string)
	if !ok {
		return errors.New("unexpected scan dest type")
	}
	*p = r.role
	return nil
}

type orgRoleFakeQuerier struct {
	role  string
	err   error
	calls []string
	args  [][]any
}

func (q *orgRoleFakeQuerier) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	q.calls = append(q.calls, sql)
	q.args = append(q.args, args)
	return orgRoleFakeRow{role: q.role, err: q.err}
}

// TestOrgMemberRoleForUpdate covers the row-locking lookup that reads the
// member's current role before an update or delete.
func TestOrgMemberRoleForUpdate(t *testing.T) {
	ctx := context.Background()
	tenantID, orgID, memberID := uuid.New(), uuid.New(), uuid.New()

	q := &orgRoleFakeQuerier{role: auth.TenantRoleOwner}
	role, err := orgMemberRoleForUpdate(ctx, q, tenantID, orgID, memberID)
	if err != nil {
		t.Fatalf("orgMemberRoleForUpdate(owner) = %v", err)
	}
	if role != auth.TenantRoleOwner {
		t.Fatalf("role = %q, want %q", role, auth.TenantRoleOwner)
	}
	if len(q.calls) != 1 {
		t.Fatalf("queries = %d, want 1", len(q.calls))
	}
	sqlText := q.calls[0]
	for _, needle := range []string{
		"SELECT role FROM organization_members",
		"id = $1",
		"organization_id = $2",
		"tenant_id = $3",
		"FOR UPDATE",
	} {
		if !strings.Contains(sqlText, needle) {
			t.Errorf("lookup sql missing %q: %s", needle, sqlText)
		}
	}
	if len(q.args[0]) != 3 {
		t.Fatalf("args = %d, want 3", len(q.args[0]))
	}
	if q.args[0][0] != memberID || q.args[0][1] != orgID || q.args[0][2] != tenantID {
		t.Errorf("args order = %v, want member, org, tenant", q.args[0])
	}

	if _, err := orgMemberRoleForUpdate(ctx, &orgRoleFakeQuerier{err: pgx.ErrNoRows}, tenantID, orgID, memberID); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("no rows error = %v, want pgx.ErrNoRows", err)
	}
	boom := errors.New("boom")
	if _, err := orgMemberRoleForUpdate(ctx, &orgRoleFakeQuerier{err: boom}, tenantID, orgID, memberID); !errors.Is(err, boom) {
		t.Fatalf("query error = %v, want boom", err)
	}
}

// TestOrgMemberOwnerProtectionWireGuard is a source guard ensuring the member
// update and delete handlers lock and read the existing role, apply the owner
// protection gate, and abort before the UPDATE/DELETE statement.
func TestOrgMemberOwnerProtectionWireGuard(t *testing.T) {
	src, err := os.ReadFile("organizations_tree.go")
	if err != nil {
		t.Fatalf("read organizations_tree.go: %v", err)
	}
	text := string(src)

	updateStart := strings.Index(text, "func (r *Router) updateOrganizationMember(")
	updateEnd := strings.Index(text, "func (r *Router) deleteOrganizationUnit(")
	if updateStart < 0 || updateEnd <= updateStart {
		t.Fatalf("could not slice updateOrganizationMember")
	}
	updateBody := text[updateStart:updateEnd]

	deleteStart := strings.Index(text, "func (r *Router) deleteOrganizationMember(")
	if deleteStart < 0 {
		t.Fatalf("could not slice deleteOrganizationMember")
	}
	deleteBody := text[deleteStart:]

	for name, body := range map[string]string{"update": updateBody, "delete": deleteBody} {
		lookup := strings.Index(body, "orgMemberRoleForUpdate(req.Context(), tx, pc.TenantID, orgID, memberID)")
		if lookup < 0 {
			t.Fatalf("%s handler missing role lookup", name)
		}
		if !strings.Contains(body, "errors.Is(rerr, pgx.ErrNoRows)") {
			t.Errorf("%s handler must map ErrNoRows", name)
		}
		guard := strings.Index(body, "if orgMemberOwnerProtected(pc, currentRole) {")
		errRet := strings.Index(body, "return orgOwnerProtectedError()")
		exec := strings.Index(body, "tx.Exec(req.Context(), `UPDATE organization_members")
		if name == "delete" {
			exec = strings.Index(body, "tx.Exec(req.Context(), `DELETE FROM organization_members")
		}
		if guard < 0 || errRet < 0 || exec < 0 {
			t.Fatalf("%s handler missing guard/exec (guard=%d err=%d exec=%d)", name, guard, errRet, exec)
		}
		if !(lookup < guard && guard < errRet && errRet < exec) {
			t.Errorf("%s handler order wrong: lookup=%d guard=%d err=%d exec=%d", name, lookup, guard, errRet, exec)
		}
	}
}

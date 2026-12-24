package auth

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// ACL grant authorization and input bounds (master plan §148): GrantACL validates every argument
// before any database access and only resource administrators may write grants, never above their
// own effective role.
func TestNormalizeACLGrantInputRejectsInvalidArguments(t *testing.T) {
	ctx := context.Background()
	svc := NewService(nil, nil)
	id := uuid.New()
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}

	cases := []struct {
		name      string
		pc        *domain.PrincipalContext
		subject   string
		subjectID *uuid.UUID
		res       string
		resID     uuid.UUID
		role      string
		effect    string
		status    int
		msg       string
	}{
		{"nil principal", nil, "user", &id, "space", id, "viewer", "allow", http.StatusUnauthorized, "unauthenticated"},
		{"bad effect", pc, "user", &id, "space", id, "viewer", "maybe", http.StatusBadRequest, "effect must be allow or deny"},
		{"bad subject type", pc, "robot", &id, "space", id, "viewer", "allow", http.StatusBadRequest, "subject_type must be one of user, agent, group, public, share_token"},
		{"zero subject id", pc, "user", &uuid.Nil, "space", id, "viewer", "allow", http.StatusBadRequest, "subject_id must not be the zero uuid"},
		{"missing subject id", pc, "user", nil, "space", id, "viewer", "allow", http.StatusBadRequest, "subject_id is required"},
		{"bad role", pc, "user", &id, "space", id, "superuser", "allow", http.StatusBadRequest, "role must be one of owner, admin, editor, commenter, viewer, publisher, member"},
		{"bad resource type", pc, "user", &id, "planet", id, "viewer", "allow", http.StatusBadRequest, "resource_type must be one of tenant, workspace, space, document, publication_site"},
		{"zero resource id", pc, "user", &id, "space", uuid.Nil, "viewer", "allow", http.StatusBadRequest, "resource_id is required"},
		{"bad effect reported before bad subject type", pc, "robot", &id, "space", id, "superuser", "maybe", http.StatusBadRequest, "effect must be allow or deny"},
		{"bad role reported before bad resource type", pc, "user", &id, "planet", id, "superuser", "allow", http.StatusBadRequest, "role must be one of owner, admin, editor, commenter, viewer, publisher, member"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := svc.GrantACL(ctx, tc.pc, tc.subject, tc.subjectID, tc.res, tc.resID, tc.role, tc.effect)
			expectAppError(t, err, tc.status, tc.msg)
		})
	}
}

func TestNormalizeACLGrantInputNormalizesValues(t *testing.T) {
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}
	id := uuid.New()
	in, err := normalizeACLGrantInput(pc, " User ", &id, " Space ", id, " Viewer ", " DENY ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if in.subjectType != "user" || in.resourceType != "space" || in.role != "viewer" || in.effect != "deny" {
		t.Errorf("normalized input = %+v, want user/space/viewer/deny", in)
	}
	if in.subjectID == nil || *in.subjectID != id || in.resourceID != id {
		t.Errorf("ids not preserved: %+v", in)
	}
	in, err = normalizeACLGrantInput(pc, "agent", &id, "workspace", id, "Editor", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if in.effect != "allow" {
		t.Errorf("blank effect = %q, want allow", in.effect)
	}
}

func TestGrantACLValidInputStopsAtDBGuard(t *testing.T) {
	ctx := context.Background()
	svc := NewService(nil, nil)
	id := uuid.New()
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}

	valid := []struct {
		name      string
		subject   string
		subjectID *uuid.UUID
		res       string
		role      string
		effect    string
	}{
		{"normalized mixed case", " User ", &id, " Space ", " Viewer ", " ALLOW "},
		{"blank effect defaults allow", "agent", &id, "workspace", "editor", ""},
		{"public needs no subject id", "public", nil, "document", "viewer", "deny"},
		{"share token needs no subject id", "share_token", nil, "publication_site", "viewer", "allow"},
		{"tenant owner role", "user", &id, "tenant", "owner", "allow"},
	}
	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := svc.GrantACL(ctx, pc, tc.subject, tc.subjectID, tc.res, id, tc.role, tc.effect)
			// Validation passed; without a database pool the call stops at the 503 guard.
			expectAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
		})
	}

	// A nil service (e.g. Router.svc.Auth == nil) must fail closed instead of panicking.
	var nilSvc *Service
	_, _, err := nilSvc.GrantACL(ctx, pc, "user", &id, "space", id, "viewer", "allow")
	expectAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
}

func TestTenantRoleCapRank(t *testing.T) {
	if got := tenantRoleCapRank(TenantRoleOwner); got != RoleRank["owner"] {
		t.Errorf("owner cap = %d, want %d", got, RoleRank["owner"])
	}
	if got := tenantRoleCapRank(TenantRoleAdmin); got != RoleRank["admin"] {
		t.Errorf("admin cap = %d, want %d", got, RoleRank["admin"])
	}
	for _, role := range []string{TenantRoleMember, TenantRoleReadonly, TenantRoleSuspended, ""} {
		if got := tenantRoleCapRank(role); got != 0 {
			t.Errorf("cap(%q) = %d, want 0", role, got)
		}
	}
}

func TestGrantACLAuthorizationGuards(t *testing.T) {
	rawSvc, err := os.ReadFile("service.go")
	if err != nil {
		t.Fatalf("read service.go: %v", err)
	}
	svcSrc := strings.ReplaceAll(string(rawSvc), "\r\n", "\n")
	rawGuard, err := os.ReadFile("acl_guard.go")
	if err != nil {
		t.Fatalf("read acl_guard.go: %v", err)
	}
	guardSrc := strings.ReplaceAll(string(rawGuard), "\r\n", "\n")

	start := strings.Index(svcSrc, "func (s *Service) GrantACL(")
	if start < 0 {
		t.Fatal("GrantACL not found")
	}
	fn := svcSrc[start:]
	if end := strings.Index(fn, "// RevokeACL revokes a grant"); end > 0 {
		fn = fn[:end]
	}
	iNorm := strings.Index(fn, "normalizeACLGrantInput(pc, subjectType, subjectID, resourceType, resourceID, role, effect)")
	iPool := strings.Index(fn, "if s == nil || s.appPool == nil {")
	iAuth := strings.Index(fn, "s.authorizeACLGrant(ctx, pc, in)")
	iInsert := strings.Index(fn, "INSERT INTO acl_grants")
	iTx := strings.Index(fn, "s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {")
	if iNorm < 0 || iPool < 0 || iAuth < 0 || iInsert < 0 || iTx < 0 {
		t.Fatalf("GrantACL guard markers missing: norm=%d pool=%d auth=%d insert=%d tx=%d", iNorm, iPool, iAuth, iInsert, iTx)
	}
	if !(iNorm < iPool && iPool < iAuth && iAuth < iInsert && iTx < iInsert) {
		t.Errorf("GrantACL order must be validate -> pool guard -> authorize -> transaction insert: norm=%d pool=%d auth=%d tx=%d insert=%d", iNorm, iPool, iAuth, iTx, iInsert)
	}
	if !strings.Contains(fn, `in.subjectType, in.subjectID, in.resourceType, in.resourceID, in.role, in.effect, pc.EffectiveUserID()`) {
		t.Error("GrantACL must insert the normalized input values")
	}
	if !strings.Contains(fn, `s.WriteAuditTx(ctx, tx, pc, "access.grant", in.resourceType, &in.resourceID, in.effect`) {
		t.Error("GrantACL audit must record the normalized resource type and effect")
	}
	if strings.Contains(fn, `pc.TenantID, subjectType, subjectID, resourceType, resourceID, role, effect`) {
		t.Error("GrantACL still inserts raw (unvalidated) arguments")
	}

	for _, want := range []string{
		`"effect must be allow or deny"`,
		`"subject_type must be one of " + aclGrantSubjectTypeList`,
		`"subject_id must not be the zero uuid"`,
		`"subject_id is required"`,
		`"role must be one of " + aclGrantRoleList`,
		`"resource_type must be one of " + aclGrantResourceTypeList`,
		`"resource_id is required"`,
		`aclGrantRoleList         = "owner, admin, editor, commenter, viewer, publisher, member"`,
		`s.AuthorizeSpace(ctx, pc, in.resourceID, "admin")`,
		`s.WorkspaceRole(ctx, pc, in.resourceID)`,
		`s.RequireTenantAdmin(ctx, pc)`,
		`"cannot grant a role higher than your own"`,
		`"insufficient workspace permission (need admin)"`,
		`"insufficient tenant permission (need admin)"`,
		`if normalized != TenantRoleOwner && normalized != TenantRoleAdmin {`,
		`SELECT owner_principal_id FROM workspaces WHERE id = $1`,
		`WHERE resource_type = 'workspace' AND resource_id = $1`,
		`ORDER BY CASE role`,
	} {
		if !strings.Contains(guardSrc, want) {
			t.Errorf("acl_guard.go missing %q", want)
		}
	}
	// The role ceiling must be applied on every authorization branch (space, workspace, tenant).
	if got := strings.Count(guardSrc, `aclForbidden("cannot grant a role higher than your own")`); got != 3 {
		t.Errorf("role ceiling checks = %d, want 3 (space, workspace, tenant)", got)
	}
}

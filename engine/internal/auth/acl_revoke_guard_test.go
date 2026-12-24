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

// ACL grant and delegation revocation guards (master plan §149): RevokeACL and RevokeDelegation
// validate their id before any database access, fail closed without a pool, require resource-level
// administration for the grant being revoked and never revoke a role above the caller's own.
func TestRevokeACLRejectsInvalidArguments(t *testing.T) {
	ctx := context.Background()
	svc := NewService(nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}

	_, err := svc.RevokeACL(ctx, nil, uuid.New())
	expectAppError(t, err, http.StatusUnauthorized, "unauthenticated")

	_, err = svc.RevokeACL(ctx, pc, uuid.Nil)
	expectAppError(t, err, http.StatusBadRequest, "grant_id must not be the zero uuid")
}

func TestRevokeDelegationRejectsInvalidArguments(t *testing.T) {
	ctx := context.Background()
	svc := NewService(nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}

	_, err := svc.RevokeDelegation(ctx, nil, uuid.New())
	expectAppError(t, err, http.StatusUnauthorized, "unauthenticated")

	_, err = svc.RevokeDelegation(ctx, pc, uuid.Nil)
	expectAppError(t, err, http.StatusBadRequest, "delegation_id must not be the zero uuid")
}

func TestRevokeACLValidInputStopsAtDBGuard(t *testing.T) {
	ctx := context.Background()
	svc := NewService(nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}

	_, err := svc.RevokeACL(ctx, pc, uuid.New())
	// Validation passed; without a database pool the call stops at the 503 guard.
	expectAppError(t, err, http.StatusServiceUnavailable, "db unavailable")

	var nilSvc *Service
	_, err = nilSvc.RevokeACL(ctx, pc, uuid.New())
	expectAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
}

func TestRevokeDelegationValidInputStopsAtDBGuard(t *testing.T) {
	ctx := context.Background()
	svc := NewService(nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}

	_, err := svc.RevokeDelegation(ctx, pc, uuid.New())
	expectAppError(t, err, http.StatusServiceUnavailable, "db unavailable")

	var nilSvc *Service
	_, err = nilSvc.RevokeDelegation(ctx, pc, uuid.New())
	expectAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
}

func TestACLRevokeAuthorizationGuards(t *testing.T) {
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

	// ---- RevokeACL: validate -> pool guard -> load grant -> authorize -> conditional revoke ----
	start := strings.Index(svcSrc, "func (s *Service) RevokeACL(")
	if start < 0 {
		t.Fatal("RevokeACL not found")
	}
	fn := svcSrc[start:]
	if end := strings.Index(fn, "func (s *Service) bumpResourceEpochTx("); end > 0 {
		fn = fn[:end]
	}
	iNorm := strings.Index(fn, "normalizeACLRevokeInput(pc, grantID)")
	iPool := strings.Index(fn, "if s == nil || s.appPool == nil {")
	iSelect := strings.Index(fn, "SELECT resource_type, resource_id, role FROM acl_grants")
	iAuth := strings.Index(fn, "s.authorizeACLRevoke(ctx, pc, rtype, rid, role)")
	iUpdate := strings.Index(fn, "UPDATE acl_grants SET grant_status = 'revoked'")
	if iNorm < 0 || iPool < 0 || iSelect < 0 || iAuth < 0 || iUpdate < 0 {
		t.Fatalf("RevokeACL guard markers missing: norm=%d pool=%d select=%d auth=%d update=%d", iNorm, iPool, iSelect, iAuth, iUpdate)
	}
	if !(iNorm < iPool && iPool < iSelect && iSelect < iAuth && iAuth < iUpdate) {
		t.Errorf("RevokeACL order must be validate -> pool guard -> load grant -> authorize -> update: norm=%d pool=%d select=%d auth=%d update=%d", iNorm, iPool, iSelect, iAuth, iUpdate)
	}
	if strings.Count(fn, "s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {") != 2 {
		t.Error("RevokeACL must load the grant and perform the revoke in separate transactions around authorization")
	}
	if !strings.Contains(fn, "newEpoch = s.bumpResourceEpochTx(ctx, tx, updType, updID)") {
		t.Error("RevokeACL must bump the epoch of the resource returned by the conditional update")
	}
	if !strings.Contains(fn, `s.WriteAuditTx(ctx, tx, pc, "access.revoke", updType, &updID, "allow", "", map[string]any{"grant_id": grantID, "role": role})`) {
		t.Error("RevokeACL audit must record the revoked grant's resource and role")
	}

	// ---- RevokeDelegation: validate -> pool guard -> load delegator -> authorize -> update ----
	dStart := strings.Index(svcSrc, "func (s *Service) RevokeDelegation(")
	if dStart < 0 {
		t.Fatal("RevokeDelegation not found")
	}
	dfn := svcSrc[dStart:]
	if end := strings.Index(dfn, "// AuthorizeSpace enforces Fail-Closed ACL on a space:"); end > 0 {
		dfn = dfn[:end]
	}
	dNorm := strings.Index(dfn, "normalizeDelegationRevokeInput(pc, delegationID)")
	dPool := strings.Index(dfn, "if s == nil || s.appPool == nil {")
	dSelect := strings.Index(dfn, "SELECT delegator_principal_id FROM agent_delegations WHERE id = $1 AND revoked_at IS NULL")
	dAuth := strings.Index(dfn, "s.authorizeDelegationRevoke(ctx, pc, delegator)")
	dUpdate := strings.Index(dfn, "UPDATE agent_delegations")
	if dNorm < 0 || dPool < 0 || dSelect < 0 || dAuth < 0 || dUpdate < 0 {
		t.Fatalf("RevokeDelegation guard markers missing: norm=%d pool=%d select=%d auth=%d update=%d", dNorm, dPool, dSelect, dAuth, dUpdate)
	}
	if !(dNorm < dPool && dPool < dSelect && dSelect < dAuth && dAuth < dUpdate) {
		t.Errorf("RevokeDelegation order must be validate -> pool guard -> load delegator -> authorize -> update: norm=%d pool=%d select=%d auth=%d update=%d", dNorm, dPool, dSelect, dAuth, dUpdate)
	}
	if !strings.Contains(dfn, "WHERE id = $1 AND revoked_at IS NULL") {
		t.Error("RevokeDelegation update must stay conditional on revoked_at IS NULL")
	}

	// ---- acl_guard.go: §149 helpers ----
	for _, want := range []string{
		`"grant_id must not be the zero uuid"`,
		`"delegation_id must not be the zero uuid"`,
		`func normalizeACLRevokeInput(pc *domain.PrincipalContext, grantID uuid.UUID) error {`,
		`func normalizeDelegationRevokeInput(pc *domain.PrincipalContext, delegationID uuid.UUID) error {`,
		`func (s *Service) authorizeACLRevoke(ctx context.Context, pc *domain.PrincipalContext, resourceType string, resourceID uuid.UUID, role string) error {`,
		`s.AuthorizeSpace(ctx, pc, resourceID, "admin")`,
		`s.WorkspaceRole(ctx, pc, resourceID)`,
		`s.RequireTenantAdmin(ctx, pc)`,
		`"cannot revoke a role higher than your own"`,
		`"insufficient workspace permission (need admin)"`,
		`func (s *Service) authorizeDelegationRevoke(ctx context.Context, pc *domain.PrincipalContext, delegatorID uuid.UUID) error {`,
		`if delegatorID == pc.EffectiveUserID() {`,
	} {
		if !strings.Contains(guardSrc, want) {
			t.Errorf("acl_guard.go missing %q", want)
		}
	}
	// The role ceiling must be applied on every revocation branch (space, workspace, tenant).
	if got := strings.Count(guardSrc, `aclForbidden("cannot revoke a role higher than your own")`); got != 3 {
		t.Errorf("revoke role ceiling checks = %d, want 3 (space, workspace, tenant)", got)
	}
	// The grant-side ceiling stays untouched.
	if got := strings.Count(guardSrc, `aclForbidden("cannot grant a role higher than your own")`); got != 3 {
		t.Errorf("grant role ceiling checks = %d, want 3 (space, workspace, tenant)", got)
	}
}

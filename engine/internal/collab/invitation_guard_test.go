package collab

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func expectCollabAppError(t *testing.T, err error, status int, msg string) {
	t.Helper()
	var ae *domain.AppError
	if !errors.As(err, &ae) {
		t.Fatalf("err = %v, want *domain.AppError", err)
	}
	if ae.HTTPStatus != status || ae.Message != msg {
		t.Fatalf("err = (%d, %q), want (%d, %q)", ae.HTTPStatus, ae.Message, status, msg)
	}
}

// Invitation creation authorization and input bounds (master plan §148): CreateInvitation and
// AcceptInvitation validate every argument before any database access, only resource
// administrators may mint invitations, and nobody can invite with a role ranked above their own.
func TestCreateInvitationRejectsInvalidInputBeforeDB(t *testing.T) {
	ctx := context.Background()
	svc := NewService(nil, nil, nil, nil)
	id := uuid.New()
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}

	cases := []struct {
		name     string
		pc       *domain.PrincipalContext
		res      string
		resID    uuid.UUID
		role     string
		maxUses  int
		ttlHours int
		status   int
		msg      string
	}{
		{"nil principal", nil, "space", id, "viewer", 1, 24, http.StatusUnauthorized, "unauthenticated"},
		{"bad resource type", pc, "document", id, "viewer", 1, 24, http.StatusBadRequest, "resource_type must be one of space, workspace, org_group"},
		{"zero resource id", pc, "space", uuid.Nil, "viewer", 1, 24, http.StatusBadRequest, "resource_id is required"},
		{"bad role", pc, "space", id, "superuser", 1, 24, http.StatusBadRequest, "role must be one of owner, admin, editor, commenter, viewer, publisher, member"},
		{"max uses over cap", pc, "space", id, "viewer", invitationMaxUsesLimit + 1, 24, http.StatusBadRequest, "max_uses must be at most 10000"},
		{"ttl over cap", pc, "space", id, "viewer", 1, invitationMaxTTLHours + 1, http.StatusBadRequest, "ttl_hours must be at most 8760"},
		{"role reported before bounds", pc, "space", id, "superuser", 99999, 99999, http.StatusBadRequest, "role must be one of owner, admin, editor, commenter, viewer, publisher, member"},
		{"max uses reported before ttl", pc, "space", id, "viewer", 10001, 8761, http.StatusBadRequest, "max_uses must be at most 10000"},
		{"bad resource type reported before role", pc, "document", id, "superuser", 1, 24, http.StatusBadRequest, "resource_type must be one of space, workspace, org_group"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := svc.CreateInvitation(ctx, tc.pc, tc.res, tc.resID, tc.role, tc.maxUses, tc.ttlHours)
			expectCollabAppError(t, err, tc.status, tc.msg)
		})
	}
}

func TestCreateInvitationValidInputStopsAtDBGuard(t *testing.T) {
	ctx := context.Background()
	svc := NewService(nil, nil, nil, nil)
	id := uuid.New()
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}

	valid := []struct {
		name     string
		res      string
		role     string
		maxUses  int
		ttlHours int
	}{
		{"space viewer", "space", "viewer", 1, 24},
		{"mixed case normalized at caps", " Space ", " OWNER ", invitationMaxUsesLimit, invitationMaxTTLHours},
		{"blank role defaults to viewer", "space", "", 0, 0},
		{"workspace negative values take defaults", "workspace", "editor", -3, -5},
		{"org_group member", "org_group", "member", 5, 10},
	}
	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := svc.CreateInvitation(ctx, pc, tc.res, id, tc.role, tc.maxUses, tc.ttlHours)
			// Validation passed; without a database pool the call stops at the 503 guard.
			expectCollabAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
		})
	}

	// A nil service (e.g. Router.svc.Collab == nil) must fail closed instead of panicking.
	var nilSvc *Service
	_, _, err := nilSvc.CreateInvitation(ctx, pc, "space", id, "viewer", 1, 24)
	expectCollabAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
}

func TestNormalizeInvitationInputDefaultsAndNormalization(t *testing.T) {
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}
	id := uuid.New()
	in, err := normalizeInvitationInput(pc, " Space ", id, " ", 0, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if in.resourceType != "space" || in.role != "viewer" || in.maxUses != 1 || in.ttlHours != 72 || in.resourceID != id {
		t.Errorf("defaults = %+v, want space/viewer/1/72", in)
	}
	in, err = normalizeInvitationInput(pc, "workspace", id, " Editor ", invitationMaxUsesLimit, invitationMaxTTLHours)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if in.role != "editor" || in.maxUses != invitationMaxUsesLimit || in.ttlHours != invitationMaxTTLHours {
		t.Errorf("normalized = %+v, want editor/10000/8760", in)
	}
	in, err = normalizeInvitationInput(pc, "org_group", id, "MEMBER", -1, -1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if in.role != "member" || in.maxUses != 1 || in.ttlHours != 72 {
		t.Errorf("negative bounds default = %+v, want member/1/72", in)
	}
}

func TestAcceptInvitationTokenBound(t *testing.T) {
	ctx := context.Background()
	svc := NewService(nil, nil, nil, nil)
	joining := uuid.New()

	_, err := svc.AcceptInvitation(ctx, joining, strings.Repeat("t", invitationTokenMaxBytes+1))
	expectCollabAppError(t, err, http.StatusBadRequest, "token must be at most 4096 bytes")

	// At the cap the token passes the length bound and reaches the nil-pool guard.
	_, err = svc.AcceptInvitation(ctx, joining, strings.Repeat("t", invitationTokenMaxBytes))
	expectCollabAppError(t, err, http.StatusServiceUnavailable, "db unavailable")

	_, err = svc.AcceptInvitation(ctx, joining, "")
	expectCollabAppError(t, err, http.StatusServiceUnavailable, "db unavailable")

	var nilSvc *Service
	_, err = nilSvc.AcceptInvitation(ctx, joining, "xy_inv_abc")
	expectCollabAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
}

func TestInvitationAuthorizationGuards(t *testing.T) {
	rawSvc, err := os.ReadFile("service.go")
	if err != nil {
		t.Fatalf("read service.go: %v", err)
	}
	svcSrc := strings.ReplaceAll(string(rawSvc), "\r\n", "\n")
	rawGuard, err := os.ReadFile("invitation_guard.go")
	if err != nil {
		t.Fatalf("read invitation_guard.go: %v", err)
	}
	guardSrc := strings.ReplaceAll(string(rawGuard), "\r\n", "\n")

	start := strings.Index(svcSrc, "func (s *Service) CreateInvitation(")
	if start < 0 {
		t.Fatal("CreateInvitation not found")
	}
	fn := svcSrc[start:]
	if end := strings.Index(fn, "// AcceptInvitation atomically redeems"); end > 0 {
		fn = fn[:end]
	}
	iNorm := strings.Index(fn, "normalizeInvitationInput(pc, resourceType, resourceID, role, maxUses, ttlHours)")
	iPool := strings.Index(fn, "if s == nil || s.appPool == nil {")
	iAuth := strings.Index(fn, "s.authorizeInvitation(ctx, pc, in)")
	iInsert := strings.Index(fn, "INSERT INTO workspace_invitations")
	iTx := strings.Index(fn, "s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {")
	if iNorm < 0 || iPool < 0 || iAuth < 0 || iInsert < 0 || iTx < 0 {
		t.Fatalf("CreateInvitation guard markers missing: norm=%d pool=%d auth=%d insert=%d tx=%d", iNorm, iPool, iAuth, iInsert, iTx)
	}
	if !(iNorm < iPool && iPool < iAuth && iAuth < iInsert && iTx < iInsert) {
		t.Errorf("CreateInvitation order must be validate -> pool guard -> authorize -> transaction insert: norm=%d pool=%d auth=%d tx=%d insert=%d", iNorm, iPool, iAuth, iTx, iInsert)
	}
	if !strings.Contains(fn, "in.resourceType, in.resourceID, in.role, hash, in.maxUses, pc.EffectiveUserID(), exp") {
		t.Error("CreateInvitation must insert the normalized input values")
	}
	if strings.Contains(fn, "if resourceType == \"space\"") {
		t.Error("CreateInvitation must not rely on the old resource-type-only authorization")
	}
	if strings.Contains(fn, "pc.TenantID, resourceType, resourceID, role, hash, maxUses") {
		t.Error("CreateInvitation still inserts raw (unvalidated) arguments")
	}

	astep := strings.Index(svcSrc, "func (s *Service) AcceptInvitation(")
	if astep < 0 {
		t.Fatal("AcceptInvitation not found")
	}
	afn := svcSrc[astep:]
	iLen := strings.Index(afn, "if len(rawToken) > invitationTokenMaxBytes {")
	iNil := strings.Index(afn, "if s == nil || s.adminPool == nil {")
	iHash := strings.Index(afn, "hash := security.SHA256Hex(rawToken)")
	iGrant := strings.Index(afn, "INSERT INTO acl_grants")
	iEpochSpace := strings.Index(afn, "UPDATE spaces SET authorization_epoch = authorization_epoch + 1, updated_at = NOW() WHERE id = $1")
	iEpochWs := strings.Index(afn, "UPDATE workspaces SET authorization_epoch = authorization_epoch + 1, updated_at = NOW() WHERE id = $1")
	iCommit := strings.Index(afn, "if err := tx.Commit(ctx); err != nil {")
	if iLen < 0 || iNil < 0 || iHash < 0 || iGrant < 0 || iEpochSpace < 0 || iEpochWs < 0 || iCommit < 0 {
		t.Fatalf("AcceptInvitation guard markers missing: len=%d nil=%d hash=%d grant=%d space=%d ws=%d commit=%d", iLen, iNil, iHash, iGrant, iEpochSpace, iEpochWs, iCommit)
	}
	if !(iLen < iNil && iNil < iHash) {
		t.Errorf("AcceptInvitation must bound the token and guard nil pools before hashing: len=%d nil=%d hash=%d", iLen, iNil, iHash)
	}
	if !(iGrant < iEpochSpace && iGrant < iEpochWs && iEpochSpace < iCommit && iEpochWs < iCommit) {
		t.Errorf("AcceptInvitation must bump the resource authorization_epoch before commit: grant=%d space=%d ws=%d commit=%d", iGrant, iEpochSpace, iEpochWs, iCommit)
	}

	for _, want := range []string{
		`invitationMaxUsesLimit  = 10000`,
		`invitationMaxTTLHours   = 8760`,
		`invitationTokenMaxBytes = 4096`,
		`invitationDefaultRole   = "viewer"`,
		`"resource_type must be one of " + invitationResourceList`,
		`"resource_id is required"`,
		`"role must be one of " + invitationRoleList`,
		`"max_uses must be at most 10000"`,
		`"ttl_hours must be at most 8760"`,
		`s.authSvc.AuthorizeSpace(ctx, pc, in.resourceID, "admin")`,
		`s.authSvc.WorkspaceRole(ctx, pc, in.resourceID)`,
		`s.authSvc.RequireTenantAdmin(ctx, pc)`,
		`invitationForbidden("cannot invite with a role higher than your own")`,
		`invitationForbidden("insufficient workspace permission (need admin)")`,
		`"auth service unavailable"`,
	} {
		if !strings.Contains(guardSrc, want) {
			t.Errorf("invitation_guard.go missing %q", want)
		}
	}
	if got := strings.Count(guardSrc, `invitationForbidden("cannot invite with a role higher than your own")`); got != 2 {
		t.Errorf("role ceiling checks = %d, want 2 (space, workspace)", got)
	}
}

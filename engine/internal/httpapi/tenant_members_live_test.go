package httpapi

import (
	"context"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/config"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/security"
)

// TestTenantMembersLive exercises V5 fine-grained tenant roles against a real Postgres:
// session role -> scopes resolution, member listing, override upsert/delete, owner guards,
// last-owner protection, suspension, and session cache invalidation.
func TestTenantMembersLive(t *testing.T) {
	if os.Getenv("XINGYU_LIVE_DB_TEST") != "1" {
		t.Skip("set XINGYU_LIVE_DB_TEST=1 to run live tenant members integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cfg := config.Load()
	adminPool, err := db.Connect(ctx, cfg.DatabaseMigratorURL)
	if err != nil {
		t.Fatalf("connect migrator db: %v", err)
	}
	defer adminPool.Close()
	if err := adminPool.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	appPool, err := db.Connect(ctx, cfg.DatabaseAppURL)
	if err != nil {
		t.Fatalf("connect app db: %v", err)
	}
	defer appPool.Close()
	authSvc := auth.NewService(appPool, adminPool)

	tenantA, tenantB := domain.NewID(), domain.NewID()
	ownerID, colleagueID, viewerID, outsiderID := domain.NewID(), domain.NewID(), domain.NewID(), domain.NewID()
	suffix := domain.RandomHex(5)
	for _, tn := range []struct {
		id   uuid.UUID
		slug string
	}{
		{tenantA, "tmem-a-" + suffix},
		{tenantB, "tmem-b-" + suffix},
	} {
		if _, err := adminPool.Exec(ctx, `INSERT INTO tenants (id, slug, name, tenant_type) VALUES ($1, $2, $3, 'organization')`, tn.id, tn.slug, "Tenant Members "+suffix); err != nil {
			t.Fatalf("insert tenant: %v", err)
		}
	}
	type person struct {
		id      uuid.UUID
		handle  string
		display string
		mail    string
		tenant  uuid.UUID
	}
	people := []person{
		{ownerID, "tmem-owner-" + suffix, "Tenant Owner", "owner-" + suffix + "@xingyu.local", tenantA},
		{colleagueID, "tmem-col-" + suffix, "Tenant Colleague", "col-" + suffix + "@xingyu.local", tenantB},
		{viewerID, "tmem-view-" + suffix, "Tenant Viewer", "view-" + suffix + "@xingyu.local", tenantB},
		{outsiderID, "tmem-out-" + suffix, "Tenant Outsider", "out-" + suffix + "@xingyu.local", tenantB},
	}
	for _, p := range people {
		if _, err := adminPool.Exec(ctx, `INSERT INTO principals (id, principal_type, handle, display_name, email) VALUES ($1, 'user', $2, $3, $4)`, p.id, p.handle, p.display, p.mail); err != nil {
			t.Fatalf("insert principal: %v", err)
		}
		if _, err := adminPool.Exec(ctx, `
			INSERT INTO principal_credentials (id, principal_id, tenant_id, credential_type, identifier, secret_hash, label)
			VALUES ($1, $2, $3, 'password', $4, 'live-test-not-a-real-hash', 'live-test')
		`, domain.NewID(), p.id, p.tenant, p.mail); err != nil {
			t.Fatalf("insert password credential: %v", err)
		}
	}

	// Sessions: owner is the implicit owner of tenant A (password credential in A);
	// colleague and viewer are bound to tenant A without any implicit membership there.
	makeSession := func(uid, tid uuid.UUID) string {
		raw := "xy_sess_" + domain.RandomHex(24)
		if _, err := adminPool.Exec(ctx, `
			INSERT INTO auth_sessions (id, principal_id, tenant_id, session_hash, csrf_token_hash, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, domain.NewID(), uid, tid, security.SHA256Hex(raw), security.SHA256Hex("csrf-"+raw), time.Now().UTC().Add(time.Hour)); err != nil {
			t.Fatalf("insert session: %v", err)
		}
		return raw
	}
	ownerSession := makeSession(ownerID, tenantA)
	colleagueSession := makeSession(colleagueID, tenantA)
	viewerSession := makeSession(viewerID, tenantA)

	defer func() {
		for _, tid := range []uuid.UUID{tenantA, tenantB} {
			_ = adminPool.WithTenantTx(ctx, tid, func(tx pgx.Tx) error {
				for _, tbl := range []string{"tenant_members", "audit_events", "acl_grants"} {
					_, _ = tx.Exec(ctx, "DELETE FROM "+tbl+" WHERE tenant_id = $1", tid)
				}
				return nil
			})
		}
		_, _ = adminPool.Exec(ctx, `DELETE FROM auth_sessions WHERE principal_id = ANY($1)`, []uuid.UUID{ownerID, colleagueID, viewerID, outsiderID})
		_, _ = adminPool.Exec(ctx, `DELETE FROM principal_credentials WHERE principal_id = ANY($1)`, []uuid.UUID{ownerID, colleagueID, viewerID, outsiderID})
		_, _ = adminPool.Exec(ctx, `DELETE FROM principals WHERE id = ANY($1)`, []uuid.UUID{ownerID, colleagueID, viewerID, outsiderID})
		_, _ = adminPool.Exec(ctx, `DELETE FROM tenants WHERE id = ANY($1)`, []uuid.UUID{tenantA, tenantB})
	}()

	router := NewRouter(Services{AppPool: appPool, AdminPool: adminPool, Auth: authSvc})
	srv := httptest.NewServer(router)
	defer srv.Close()

	// Admin:manage-only PAT for colleague in tenant A (cannot manage owner roles).
	adminOnlyPAT := func() string {
		pc := &domain.PrincipalContext{TenantID: tenantA, ActorID: colleagueID, ActorType: "user"}
		_, pat, err := authSvc.CreatePAT(ctx, pc, "tmem-admin-manage", []string{"admin:manage"}, []string{"reader"}, nil, 1)
		if err != nil {
			t.Fatalf("create admin:manage pat: %v", err)
		}
		return pat
	}()

	// 1. Role matrix + owner session scopes.
	code, body := liveJSON(t, srv, "GET", "/api/v1/tenant/roles", ownerSession, nil)
	if code != 200 {
		t.Fatalf("roles = %d %v", code, body)
	}
	data := body["data"].(map[string]any)
	if data["current_role"] != "owner" {
		t.Fatalf("owner session current_role = %v, want owner", data["current_role"])
	}
	if roles, _ := data["roles"].([]any); len(roles) != 4 {
		t.Fatalf("roles len = %d, want 4", len(roles))
	}
	code, body = liveJSON(t, srv, "GET", "/api/v1/me", ownerSession, nil)
	if code != 200 {
		t.Fatalf("me owner = %d %v", code, body)
	}
	if body["role"] != "owner" || body["TenantRole"] != "owner" {
		t.Fatalf("owner me role/TenantRole = %v/%v", body["role"], body["TenantRole"])
	}
	ownerScopes, _ := body["Scopes"].(map[string]any)
	if ownerScopes["admin:manage"] != true || ownerScopes["knowledge:write"] != true || ownerScopes["publication:publish"] != true {
		t.Fatalf("owner scopes mismatch: %v", ownerScopes)
	}

	// 2. Initial member list: owner is implicit owner; colleague is not in tenant A yet.
	code, body = liveJSON(t, srv, "GET", "/api/v1/tenant/members", ownerSession, nil)
	if code != 200 {
		t.Fatalf("list members = %d %v", code, body)
	}
	members, _ := body["data"].([]any)
	if len(members) != 1 {
		t.Fatalf("initial members = %v, want only owner", members)
	}
	first := members[0].(map[string]any)
	if first["principal_id"] != ownerID.String() || first["role"] != "owner" || first["override"] != false || first["status"] != "active" {
		t.Fatalf("owner member view mismatch: %v", first)
	}

	// 3. Member without implicit membership cannot list members; colleague session resolves readonly fail-closed.
	code, _ = liveJSON(t, srv, "GET", "/api/v1/tenant/members", colleagueSession, nil)
	if code != 403 {
		t.Fatalf("unaffiliated session list members = %d, want 403", code)
	}
	code, body = liveJSON(t, srv, "GET", "/api/v1/me", colleagueSession, nil)
	if code != 200 || body["role"] != "readonly" {
		t.Fatalf("unaffiliated session me = %d role=%v, want 200 readonly", code, body["role"])
	}
	colScopes, _ := body["Scopes"].(map[string]any)
	if colScopes["knowledge:write"] == true || colScopes["admin:manage"] == true {
		t.Fatalf("unaffiliated session must be readonly fail-closed: %v", colScopes)
	}

	// 4. Grant colleague an explicit member override -> session scope changes immediately (cache evicted).
	code, body = liveJSON(t, srv, "PUT", "/api/v1/tenant/members/"+colleagueID.String(), ownerSession, map[string]any{"role": "member"})
	if code != 200 {
		t.Fatalf("grant member = %d %v", code, body)
	}
	mv := body["member"].(map[string]any)
	if mv["role"] != "member" || mv["override"] != true || mv["status"] != "active" {
		t.Fatalf("granted member view mismatch: %v", mv)
	}
	if scopes, _ := mv["scopes"].([]any); len(scopes) != 3 {
		t.Fatalf("member scopes = %v, want 3", mv["scopes"])
	}
	code, body = liveJSON(t, srv, "GET", "/api/v1/me", colleagueSession, nil)
	if code != 200 || body["role"] != "member" {
		t.Fatalf("colleague me after grant = %d role=%v", code, body["role"])
	}
	colScopes, _ = body["Scopes"].(map[string]any)
	if colScopes["knowledge:write"] != true || colScopes["publication:publish"] != true || colScopes["admin:manage"] == true {
		t.Fatalf("member session scopes mismatch: %v", colScopes)
	}
	code, _ = liveJSON(t, srv, "GET", "/api/v1/tenant/members", colleagueSession, nil)
	if code != 403 {
		t.Fatalf("member session list members = %d, want 403", code)
	}
	// /auth/tenants now lists tenant A with role member.
	code, body = liveJSON(t, srv, "GET", "/api/v1/auth/tenants", colleagueSession, nil)
	if code != 200 {
		t.Fatalf("tenants = %d %v", code, body)
	}
	foundA := false
	for _, raw := range body["tenants"].([]any) {
		item := raw.(map[string]any)
		if item["id"] == tenantA.String() {
			foundA = true
			if item["role"] != "member" {
				t.Fatalf("tenant A listed role = %v, want member", item["role"])
			}
		}
	}
	if !foundA {
		t.Fatalf("tenant A missing from colleague tenants: %v", body["tenants"])
	}
	// admin:manage-only PAT can list members.
	code, body = liveJSON(t, srv, "GET", "/api/v1/tenant/members", adminOnlyPAT, nil)
	if code != 200 {
		t.Fatalf("admin:manage pat list members = %d %v", code, body)
	}
	if len(body["data"].([]any)) != 2 {
		t.Fatalf("members after grant = %v, want 2", body["data"])
	}

	// 5. admin:manage-only PAT cannot grant owner role.
	code, _ = liveJSON(t, srv, "PUT", "/api/v1/tenant/members/"+colleagueID.String(), adminOnlyPAT, map[string]any{"role": "owner"})
	if code != 403 {
		t.Fatalf("admin:manage pat grant owner = %d, want 403", code)
	}
	code, _ = liveJSON(t, srv, "PUT", "/api/v1/tenant/members/"+ownerID.String(), adminOnlyPAT, map[string]any{"role": "member"})
	if code != 403 {
		t.Fatalf("admin:manage pat demote owner = %d, want 403", code)
	}

	// 6. Last-owner protection: owner cannot demote or suspend itself while it is the only owner.
	code, body = liveJSON(t, srv, "PUT", "/api/v1/tenant/members/"+ownerID.String(), ownerSession, map[string]any{"role": "admin"})
	if code != 409 {
		t.Fatalf("demote last owner = %d %v, want 409", code, body)
	}
	code, _ = liveJSON(t, srv, "PUT", "/api/v1/tenant/members/"+ownerID.String(), ownerSession, map[string]any{"role": "owner", "status": "suspended"})
	if code != 409 {
		t.Fatalf("suspend last owner = %d, want 409", code)
	}

	// 7. Promote colleague to owner (2 owners) -> demoting the first owner succeeds.
	code, body = liveJSON(t, srv, "PUT", "/api/v1/tenant/members/"+colleagueID.String(), ownerSession, map[string]any{"role": "owner"})
	if code != 200 {
		t.Fatalf("promote colleague owner = %d %v", code, body)
	}
	code, body = liveJSON(t, srv, "PUT", "/api/v1/tenant/members/"+ownerID.String(), ownerSession, map[string]any{"role": "admin"})
	if code != 200 {
		t.Fatalf("demote first owner with 2 owners = %d %v", code, body)
	}
	code, body = liveJSON(t, srv, "GET", "/api/v1/me", ownerSession, nil)
	if code != 200 || body["role"] != "admin" || body["Scopes"].(map[string]any)["admin:manage"] != true {
		t.Fatalf("demoted owner session me = %d role=%v", code, body["role"])
	}
	// Now colleague is the last owner: the former owner (admin) cannot demote them.
	code, _ = liveJSON(t, srv, "PUT", "/api/v1/tenant/members/"+colleagueID.String(), ownerSession, map[string]any{"role": "member"})
	if code != 403 {
		t.Fatalf("admin session demote last owner = %d, want 403 (owner role requires owner)", code)
	}
	code, _ = liveJSON(t, srv, "PUT", "/api/v1/tenant/members/"+colleagueID.String(), colleagueSession, map[string]any{"role": "member"})
	if code != 409 {
		t.Fatalf("last owner self-demote = %d, want 409", code)
	}
	// Colleague (owner) restores the original owner.
	code, body = liveJSON(t, srv, "PUT", "/api/v1/tenant/members/"+ownerID.String(), colleagueSession, map[string]any{"role": "owner"})
	if code != 200 {
		t.Fatalf("restore owner = %d %v", code, body)
	}

	// 8. Suspension: suspended override blocks the session (403), active restores it.
	code, body = liveJSON(t, srv, "PUT", "/api/v1/tenant/members/"+colleagueID.String(), ownerSession, map[string]any{"role": "member", "status": "suspended"})
	if code != 200 {
		t.Fatalf("suspend colleague = %d %v", code, body)
	}
	smv := body["member"].(map[string]any)
	if smv["status"] != "suspended" || len(smv["scopes"].([]any)) != 0 {
		t.Fatalf("suspended view mismatch: %v", smv)
	}
	code, _ = liveJSON(t, srv, "GET", "/api/v1/me", colleagueSession, nil)
	if code != 403 {
		t.Fatalf("suspended session me = %d, want 403", code)
	}
	code, body = liveJSON(t, srv, "GET", "/api/v1/tenant/members?q=suspended-none", ownerSession, nil)
	if code != 200 || len(body["data"].([]any)) != 0 {
		t.Fatalf("query filter mismatch: %d %v", code, body)
	}
	code, _ = liveJSON(t, srv, "PUT", "/api/v1/tenant/members/"+colleagueID.String(), ownerSession, map[string]any{"role": "member", "status": "active"})
	if code != 200 {
		t.Fatalf("unsuspend colleague = %d", code)
	}
	code, body = liveJSON(t, srv, "GET", "/api/v1/me", colleagueSession, nil)
	if code != 200 || body["role"] != "member" {
		t.Fatalf("unsuspended session me = %d role=%v, want member", code, body["role"])
	}

	// 9. Removing the override reverts colleague to no implicit membership (fail-closed readonly).
	code, body = liveJSON(t, srv, "DELETE", "/api/v1/tenant/members/"+colleagueID.String(), adminOnlyPAT, nil)
	if code != 200 {
		t.Fatalf("delete override = %d %v", code, body)
	}
	if body["role"] != "" || body["override"] != false {
		t.Fatalf("delete override response mismatch: %v", body)
	}
	code, body = liveJSON(t, srv, "GET", "/api/v1/me", colleagueSession, nil)
	if code != 200 || body["role"] != "readonly" {
		t.Fatalf("session after override removal = %d role=%v, want readonly", code, body["role"])
	}
	code, _ = liveJSON(t, srv, "DELETE", "/api/v1/tenant/members/"+colleagueID.String(), ownerSession, nil)
	if code != 404 {
		t.Fatalf("delete missing override = %d, want 404", code)
	}

	// 10. Delete without admin scope is rejected; viewer session (readonly) rejected.
	code, _ = liveJSON(t, srv, "GET", "/api/v1/tenant/members", viewerSession, nil)
	if code != 403 {
		t.Fatalf("viewer list members = %d, want 403", code)
	}
	// Final list: owner only (colleague override removed, no implicit membership).
	code, body = liveJSON(t, srv, "GET", "/api/v1/tenant/members", ownerSession, nil)
	if code != 200 || len(body["data"].([]any)) != 1 {
		t.Fatalf("final members = %d %v, want owner only", code, body)
	}
	// Audit rows written for role_set and override_removed.
	var auditCount int
	if err := adminPool.QueryRow(ctx, `SELECT COUNT(*) FROM audit_events WHERE tenant_id = $1 AND action IN ('tenant.member.role_set','tenant.member.override_removed')`, tenantA).Scan(&auditCount); err != nil {
		t.Fatalf("audit count: %v", err)
	}
	if auditCount < 6 {
		t.Fatalf("audit events = %d, want >= 6", auditCount)
	}
}

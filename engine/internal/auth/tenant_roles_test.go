package auth

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestNormalizeTenantRole(t *testing.T) {
	cases := map[string]string{
		"owner":     TenantRoleOwner,
		"ADMIN":     TenantRoleAdmin,
		" admin ":   TenantRoleAdmin,
		"member":    TenantRoleMember,
		"editor":    TenantRoleMember,
		"publisher": TenantRoleMember,
		"commenter": TenantRoleMember,
		"viewer":    TenantRoleReadonly,
		"readonly":  TenantRoleReadonly,
		"":          "",
		"root":      "",
		"suspended": "",
	}
	for in, want := range cases {
		if got := NormalizeTenantRole(in); got != want {
			t.Errorf("NormalizeTenantRole(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScopesForTenantRole(t *testing.T) {
	full := []string{ScopeAdminManage, ScopeKnowledgeRead, ScopeKnowledgeWrite, ScopePublicationPublish}
	for _, role := range []string{TenantRoleOwner, TenantRoleAdmin} {
		got := ScopesListForTenantRole(role)
		if len(got) != len(full) {
			t.Fatalf("%s scopes = %v, want %v", role, got, full)
		}
		for i := range full {
			if got[i] != full[i] {
				t.Fatalf("%s scopes = %v, want %v", role, got, full)
			}
		}
		scopes := ScopesForTenantRole(role)
		for _, sc := range full {
			if !scopes[sc] {
				t.Fatalf("%s missing scope %s", role, sc)
			}
		}
	}

	member := ScopesForTenantRole(TenantRoleMember)
	if member[ScopeAdminManage] || !member[ScopeKnowledgeRead] || !member[ScopeKnowledgeWrite] || !member[ScopePublicationPublish] {
		t.Fatalf("member scopes mismatch: %v", member)
	}
	if got := ScopesListForTenantRole(TenantRoleMember); len(got) != 3 {
		t.Fatalf("member scope list = %v, want 3", got)
	}

	readonly := ScopesForTenantRole(TenantRoleReadonly)
	if len(readonly) != 1 || !readonly[ScopeKnowledgeRead] {
		t.Fatalf("readonly scopes = %v", readonly)
	}

	// Unknown roles are treated fail-closed as readonly.
	for _, unknown := range []string{"", "bogus", TenantRoleSuspended} {
		got := ScopesForTenantRole(unknown)
		if len(got) != 1 || !got[ScopeKnowledgeRead] {
			t.Fatalf("unknown role %q scopes = %v, want readonly", unknown, got)
		}
		if profiles := ToolProfilesForTenantRole(unknown); len(profiles) != 1 || profiles[0] != "reader" {
			t.Fatalf("unknown role %q profiles = %v, want [reader]", unknown, profiles)
		}
	}

	// Fresh map per call: mutating one must not leak into the next.
	m1 := ScopesForTenantRole(TenantRoleReadonly)
	m1[ScopeAdminManage] = true
	m2 := ScopesForTenantRole(TenantRoleReadonly)
	if m2[ScopeAdminManage] {
		t.Fatal("ScopesForTenantRole returned a shared mutable map")
	}
}

func TestToolProfilesForTenantRole(t *testing.T) {
	if got := ToolProfilesForTenantRole(TenantRoleOwner); len(got) != 4 || got[3] != "admin" {
		t.Fatalf("owner profiles = %v", got)
	}
	if got := ToolProfilesForTenantRole(TenantRoleAdmin); len(got) != 4 {
		t.Fatalf("admin profiles = %v", got)
	}
	if got := ToolProfilesForTenantRole(TenantRoleMember); len(got) != 3 || got[2] != "publisher" {
		t.Fatalf("member profiles = %v", got)
	}
	if got := ToolProfilesForTenantRole(TenantRoleReadonly); len(got) != 1 || got[0] != "reader" {
		t.Fatalf("readonly profiles = %v", got)
	}
}

func TestTenantRoleCatalog(t *testing.T) {
	catalog := TenantRoleCatalog()
	if len(catalog) != 4 {
		t.Fatalf("catalog len = %d, want 4", len(catalog))
	}
	wantOrder := []string{TenantRoleOwner, TenantRoleAdmin, TenantRoleMember, TenantRoleReadonly}
	prevRank := 100
	for i, info := range catalog {
		if info.Role != wantOrder[i] {
			t.Fatalf("catalog[%d] = %s, want %s", i, info.Role, wantOrder[i])
		}
		if info.Rank >= prevRank || info.Rank <= 0 {
			t.Fatalf("rank not strictly descending: %+v", catalog)
		}
		prevRank = info.Rank
		if len(info.Scopes) == 0 || len(info.ToolProfiles) == 0 || info.Description == "" {
			t.Fatalf("incomplete role info: %+v", info)
		}
		switch info.Role {
		case TenantRoleOwner:
			if !info.ManageMembers || !info.ManageOwners {
				t.Fatalf("owner must manage members and owners: %+v", info)
			}
		case TenantRoleAdmin:
			if !info.ManageMembers || info.ManageOwners {
				t.Fatalf("admin must manage members but not owners: %+v", info)
			}
		default:
			if info.ManageMembers || info.ManageOwners {
				t.Fatalf("%s must not manage members: %+v", info.Role, info)
			}
		}
	}
}

func TestBuildUserPrincipalContextByRole(t *testing.T) {
	owner := buildUserPrincipalContext(uuid.New(), uuid.New(), TenantRoleOwner)
	if owner.TenantRole != TenantRoleOwner || !owner.HasScope("admin:manage") || !owner.HasScope("knowledge:write") {
		t.Fatalf("owner context mismatch: role=%s scopes=%v", owner.TenantRole, owner.Scopes)
	}
	if len(owner.ToolProfiles) != 4 {
		t.Fatalf("owner tool profiles = %v", owner.ToolProfiles)
	}

	member := buildUserPrincipalContext(uuid.New(), uuid.New(), TenantRoleMember)
	if member.TenantRole != TenantRoleMember {
		t.Fatalf("member role = %s", member.TenantRole)
	}
	if member.HasScope("admin:manage") {
		t.Fatal("member must not get admin:manage")
	}
	if !member.HasScope("knowledge:write") || !member.HasScope("publication:publish") || !member.HasScope("knowledge:read") {
		t.Fatalf("member scopes = %v", member.Scopes)
	}

	readonly := buildUserPrincipalContext(uuid.New(), uuid.New(), TenantRoleReadonly)
	if !readonly.HasScope("knowledge:read") || readonly.HasScope("knowledge:write") || readonly.HasScope("admin:manage") {
		t.Fatalf("readonly scopes = %v", readonly.Scopes)
	}
	if len(readonly.ToolProfiles) != 1 || readonly.ToolProfiles[0] != "reader" {
		t.Fatalf("readonly profiles = %v", readonly.ToolProfiles)
	}

	// Empty / suspended / unknown all degrade fail-closed to readonly.
	for _, role := range []string{"", TenantRoleSuspended, "bogus"} {
		pc := buildUserPrincipalContext(uuid.New(), uuid.New(), role)
		if pc.TenantRole != TenantRoleReadonly || pc.HasScope("knowledge:write") || pc.HasScope("admin:manage") {
			t.Fatalf("role %q degraded to %s scopes=%v, want readonly", role, pc.TenantRole, pc.Scopes)
		}
	}
}

func TestInvalidateTenantMemberCache(t *testing.T) {
	tenantA, tenantB := uuid.New(), uuid.New()
	userA, userB := uuid.New(), uuid.New()
	svc := &Service{
		sessCache: map[string]cachedSession{
			"k1": {tenantID: tenantA, principalID: userA, role: TenantRoleMember, expiresAt: time.Now().Add(time.Minute)},
			"k2": {tenantID: tenantA, principalID: userB, role: TenantRoleOwner, expiresAt: time.Now().Add(time.Minute)},
			"k3": {tenantID: tenantB, principalID: userA, role: TenantRoleReadonly, expiresAt: time.Now().Add(time.Minute)},
		},
	}
	svc.InvalidateTenantMemberCache(tenantA, userA)
	if _, ok := svc.sessCache["k1"]; ok {
		t.Fatal("expected k1 evicted")
	}
	if _, ok := svc.sessCache["k2"]; !ok {
		t.Fatal("k2 (other principal) must remain")
	}
	if _, ok := svc.sessCache["k3"]; !ok {
		t.Fatal("k3 (other tenant) must remain")
	}
	// Nil service must be a no-op.
	var nilSvc *Service
	nilSvc.InvalidateTenantMemberCache(tenantA, userA)
}

func TestResolveTenantRoleWithoutPool(t *testing.T) {
	svc := &Service{}
	role, err := svc.ResolveTenantRole(nil, uuid.New(), uuid.New())
	if err != nil || role != "" {
		t.Fatalf("ResolveTenantRole without pool = %q, %v; want empty, nil", role, err)
	}
	owners, err := svc.CountTenantOwners(nil, uuid.New())
	if err != nil || owners != 0 {
		t.Fatalf("CountTenantOwners without pool = %d, %v; want 0, nil", owners, err)
	}
}

package auth

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Tenant membership roles (V5 fine-grained permissions).
//
// Human sessions used to receive every scope regardless of their role in the tenant.
// The effective role is now resolved per session (explicit tenant_members override first,
// then principal_credentials / acl_grants / organization_members) and mapped onto scopes:
//
//	owner / admin  -> knowledge:read, knowledge:write, publication:publish, admin:manage
//	member         -> knowledge:read, knowledge:write, publication:publish
//	readonly       -> knowledge:read
//
// PATs keep their explicitly granted scopes and are unaffected.
const (
	TenantRoleOwner     = "owner"
	TenantRoleAdmin     = "admin"
	TenantRoleMember    = "member"
	TenantRoleReadonly  = "readonly"
	TenantRoleSuspended = "suspended" // pseudo-role: explicit override with status=suspended
)

const (
	ScopeKnowledgeRead      = "knowledge:read"
	ScopeKnowledgeWrite     = "knowledge:write"
	ScopePublicationPublish = "publication:publish"
	ScopeAdminManage        = "admin:manage"
)

// TenantRoleRank orders roles from most to least privileged (suspended is never ranked).
func TenantRoleRank(role string) int {
	switch NormalizeTenantRole(role) {
	case TenantRoleOwner:
		return 4
	case TenantRoleAdmin:
		return 3
	case TenantRoleMember:
		return 2
	case TenantRoleReadonly:
		return 1
	default:
		return 0
	}
}

// NormalizeTenantRole canonicalizes a tenant role name. Legacy ACL/organization role names
// (editor, publisher, commenter, viewer) map onto the four tenant roles. Unknown input returns "".
func NormalizeTenantRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case TenantRoleOwner:
		return TenantRoleOwner
	case TenantRoleAdmin:
		return TenantRoleAdmin
	case TenantRoleMember, "editor", "publisher", "commenter":
		return TenantRoleMember
	case TenantRoleReadonly, "viewer":
		return TenantRoleReadonly
	default:
		return ""
	}
}

// ScopesForTenantRole returns a fresh scope map for the given tenant role.
// Unknown roles are treated fail-closed as readonly.
func ScopesForTenantRole(role string) map[string]bool {
	scopes := map[string]bool{ScopeKnowledgeRead: true}
	switch NormalizeTenantRole(role) {
	case TenantRoleOwner, TenantRoleAdmin:
		scopes[ScopeKnowledgeWrite] = true
		scopes[ScopePublicationPublish] = true
		scopes[ScopeAdminManage] = true
	case TenantRoleMember:
		scopes[ScopeKnowledgeWrite] = true
		scopes[ScopePublicationPublish] = true
	case TenantRoleReadonly:
		// knowledge:read only
	}
	return scopes
}

// ScopesListForTenantRole returns the role's scopes in stable sorted order (for API views).
func ScopesListForTenantRole(role string) []string {
	scopes := ScopesForTenantRole(role)
	out := make([]string, 0, len(scopes))
	for sc := range scopes {
		out = append(out, sc)
	}
	sort.Strings(out)
	return out
}

// ToolProfilesForTenantRole returns the MCP tool profiles unlocked by a tenant role.
// Unknown roles are treated fail-closed as reader only.
func ToolProfilesForTenantRole(role string) []string {
	switch NormalizeTenantRole(role) {
	case TenantRoleOwner, TenantRoleAdmin:
		return []string{"reader", "writer", "publisher", "admin"}
	case TenantRoleMember:
		return []string{"reader", "writer", "publisher"}
	default:
		return []string{"reader"}
	}
}

// TenantRoleInfo describes one role in the permission matrix.
type TenantRoleInfo struct {
	Role          string   `json:"role"`
	Rank          int      `json:"rank"`
	Scopes        []string `json:"scopes"`
	ToolProfiles  []string `json:"tool_profiles"`
	ManageMembers bool     `json:"manage_members"`
	ManageOwners  bool     `json:"manage_owners"`
	Description   string   `json:"description"`
}

// TenantRoleCatalog returns the static role → permission matrix, ordered from highest to lowest.
func TenantRoleCatalog() []TenantRoleInfo {
	roles := []string{TenantRoleOwner, TenantRoleAdmin, TenantRoleMember, TenantRoleReadonly}
	out := make([]TenantRoleInfo, 0, len(roles))
	descriptions := map[string]string{
		TenantRoleOwner:    "租户所有者：全部读写与发布权限，可管理成员与 owner 角色",
		TenantRoleAdmin:    "租户管理员：全部读写与发布权限，可管理非 owner 成员",
		TenantRoleMember:   "成员：可读写知识与发布内容，不可管理成员与运行指标",
		TenantRoleReadonly: "只读成员：仅可读取知识，不可写入、发布或管理",
	}
	for _, role := range roles {
		out = append(out, TenantRoleInfo{
			Role:          role,
			Rank:          TenantRoleRank(role),
			Scopes:        ScopesListForTenantRole(role),
			ToolProfiles:  ToolProfilesForTenantRole(role),
			ManageMembers: role == TenantRoleOwner || role == TenantRoleAdmin,
			ManageOwners:  role == TenantRoleOwner,
			Description:   descriptions[role],
		})
	}
	return out
}

// sessionRoleFor maps a resolved role onto the role stored on a session. An empty resolution
// (no tenant affiliation found) degrades fail-closed to readonly.
func sessionRoleFor(role string) string {
	if r := NormalizeTenantRole(role); r != "" {
		return r
	}
	return TenantRoleReadonly
}

// tenantMemberBaseRolesSQL returns the highest implicit (non-override) role for a principal in a
// tenant, considering credentials, workspace/space ACL grants and organization membership by email.
// $1 = tenant_id, $2 = principal_id. Empty result means the principal has no implicit membership.
const tenantMemberBaseRoleSQL = `
WITH me AS (
	SELECT LOWER(COALESCE(email, '')) AS email FROM principals WHERE id = $2
),
cand AS (
	SELECT 'owner' AS role, 1 AS prio, 0 AS rk
	FROM principal_credentials c
	WHERE c.principal_id = $2 AND c.tenant_id = $1 AND c.credential_type IN ('password', 'external_oidc') AND c.revoked_at IS NULL
	UNION ALL
	SELECT CASE LOWER(g.role)
	         WHEN 'owner' THEN 'owner'
	         WHEN 'admin' THEN 'admin'
	         WHEN 'viewer' THEN 'readonly'
	         WHEN 'readonly' THEN 'readonly'
	         WHEN 'commenter' THEN 'readonly'
	         ELSE 'member'
	       END,
	       2,
	       CASE LOWER(g.role)
	         WHEN 'owner' THEN 0
	         WHEN 'admin' THEN 1
	         WHEN 'viewer' THEN 3
	         WHEN 'readonly' THEN 3
	         WHEN 'commenter' THEN 3
	         ELSE 2
	       END
	FROM acl_grants g
	WHERE g.tenant_id = $1 AND g.subject_type = 'user' AND g.subject_id = $2
	  AND g.effect = 'allow' AND g.grant_status = 'active' AND g.revoked_at IS NULL
	  AND (g.expires_at IS NULL OR g.expires_at > NOW())
	UNION ALL
	SELECT CASE LOWER(COALESCE(om.role, ''))
	         WHEN 'owner' THEN 'owner'
	         WHEN 'admin' THEN 'admin'
	         WHEN 'viewer' THEN 'readonly'
	         WHEN 'readonly' THEN 'readonly'
	         ELSE 'member'
	       END,
	       3,
	       CASE LOWER(COALESCE(om.role, ''))
	         WHEN 'owner' THEN 0
	         WHEN 'admin' THEN 1
	         WHEN 'viewer' THEN 3
	         WHEN 'readonly' THEN 3
	         ELSE 2
	       END
	FROM organization_members om
	JOIN organizations o ON o.id = om.organization_id
	CROSS JOIN me
	WHERE o.tenant_id = $1 AND om.status = 'active'
	  AND me.email <> '' AND LOWER(om.email) = me.email
)
SELECT role FROM cand ORDER BY prio ASC, rk ASC LIMIT 1
`

// ResolveBaseTenantRole resolves the implicit role for a principal in a tenant, ignoring any
// tenant_members override. It returns "" (no error) when the principal has no implicit membership.
func (s *Service) ResolveBaseTenantRole(ctx context.Context, tenantID, principalID uuid.UUID) (string, error) {
	if s == nil || s.adminPool == nil || tenantID == uuid.Nil || principalID == uuid.Nil {
		return "", nil
	}
	var role string
	err := s.adminPool.QueryRow(ctx, tenantMemberBaseRoleSQL, tenantID, principalID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if normalized := NormalizeTenantRole(role); normalized != "" {
		return normalized, nil
	}
	return TenantRoleMember, nil
}

// ResolveTenantRole resolves the effective tenant role for a principal: an explicit
// tenant_members override wins (including status=suspended -> TenantRoleSuspended); otherwise the
// implicit base role is used. Returns "" when the principal has no membership at all.
func (s *Service) ResolveTenantRole(ctx context.Context, tenantID, principalID uuid.UUID) (string, error) {
	if s == nil || s.adminPool == nil || tenantID == uuid.Nil || principalID == uuid.Nil {
		return "", nil
	}
	var role, status string
	err := s.adminPool.QueryRow(ctx, `
		SELECT role, status FROM tenant_members WHERE tenant_id = $1 AND principal_id = $2
	`, tenantID, principalID).Scan(&role, &status)
	if err == nil {
		if status == "suspended" {
			return TenantRoleSuspended, nil
		}
		if normalized := NormalizeTenantRole(role); normalized != "" {
			return normalized, nil
		}
		return TenantRoleMember, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	return s.ResolveBaseTenantRole(ctx, tenantID, principalID)
}

// CountTenantOwners counts distinct active tenant owners after overrides are applied: every
// implicit owner source (credential tenant, acl owner grant, organization owner member) minus
// principals explicitly demoted/suspended in tenant_members, plus explicit active owner overrides.
func (s *Service) CountTenantOwners(ctx context.Context, tenantID uuid.UUID) (int, error) {
	if s == nil || s.adminPool == nil || tenantID == uuid.Nil {
		return 0, nil
	}
	var count int
	err := s.adminPool.QueryRow(ctx, `
		WITH base AS (
			SELECT c.principal_id AS pid, 'owner' AS role
			FROM principal_credentials c
			WHERE c.tenant_id = $1 AND c.credential_type IN ('password', 'external_oidc') AND c.revoked_at IS NULL
			UNION
			SELECT g.subject_id AS pid, 'owner' AS role
			FROM acl_grants g
			WHERE g.tenant_id = $1 AND g.subject_type = 'user' AND g.subject_id IS NOT NULL
			  AND LOWER(g.role) = 'owner' AND g.effect = 'allow' AND g.grant_status = 'active' AND g.revoked_at IS NULL
			  AND (g.expires_at IS NULL OR g.expires_at > NOW())
			UNION
			SELECT p.id AS pid, 'owner' AS role
			FROM organization_members om
			JOIN organizations o ON o.id = om.organization_id
			JOIN principals p ON COALESCE(p.email, '') <> '' AND LOWER(p.email) = LOWER(om.email)
			WHERE o.tenant_id = $1 AND om.status = 'active' AND LOWER(COALESCE(om.role, '')) = 'owner'
		),
		eff AS (
			SELECT b.pid, COALESCE(tm.role, b.role) AS role, COALESCE(tm.status, 'active') AS status
			FROM base b
			LEFT JOIN tenant_members tm ON tm.tenant_id = $1 AND tm.principal_id = b.pid
			UNION
			SELECT tm.principal_id AS pid, tm.role, tm.status
			FROM tenant_members tm
			WHERE tm.tenant_id = $1
		)
		SELECT COUNT(DISTINCT pid) FROM eff WHERE role = 'owner' AND status = 'active'
	`, tenantID).Scan(&count)
	return count, err
}

// InvalidateTenantMemberCache evicts cached sessions for a principal so a role/status change
// takes effect on the next request rather than after the 15s session cache TTL.
func (s *Service) InvalidateTenantMemberCache(tenantID, principalID uuid.UUID) {
	if s == nil {
		return
	}
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	for k, v := range s.sessCache {
		if v.tenantID == tenantID && v.principalID == principalID {
			delete(s.sessCache, k)
		}
	}
}

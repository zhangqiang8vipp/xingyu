package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/domain"
)

// Tenant membership & fine-grained permissions (V5).
//
// tenant_members stores explicit per-tenant role overrides for human principals. When an active
// override exists it wins over the implicit role (credential tenant owner, acl_grants,
// organization_members); status=suspended blocks the principal from the tenant. Session scopes
// are derived from the effective role by internal/auth (owner/admin -> all scopes incl.
// admin:manage; member -> read/write/publish; readonly -> knowledge:read only).

type tenantMemberView struct {
	PrincipalID uuid.UUID  `json:"principal_id"`
	DisplayName string     `json:"display_name"`
	Email       string     `json:"email,omitempty"`
	Handle      string     `json:"handle,omitempty"`
	Role        string     `json:"role"`
	BaseRole    string     `json:"base_role,omitempty"`
	Override    bool       `json:"override"`
	Status      string     `json:"status"`
	Scopes      []string   `json:"scopes"`
	CreatedAt   *time.Time `json:"created_at,omitempty"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
}

func tenantAdminOK(pc *domain.PrincipalContext) bool {
	return pc != nil && (pc.HasScope(auth.ScopeAdminManage) || pc.HasScope("admin"))
}

// tenantOwnerOK reports whether the caller may grant, change or revoke an owner role:
// a human session whose effective tenant role is owner, or a wildcard/admin PAT.
func tenantOwnerOK(pc *domain.PrincipalContext) bool {
	return pc != nil && (pc.TenantRole == auth.TenantRoleOwner || pc.HasScope("admin"))
}

// applyTenantMemberOverride computes the effective role/status of a member given the implicit
// base role and an optional explicit tenant_members override.
func applyTenantMemberOverride(baseRole, overrideRole, overrideStatus string) (string, string) {
	base := auth.NormalizeTenantRole(baseRole)
	if strings.TrimSpace(overrideRole) == "" {
		if base == "" {
			return "", "none"
		}
		return base, "active"
	}
	role := auth.NormalizeTenantRole(overrideRole)
	if role == "" {
		role = auth.TenantRoleMember
	}
	if strings.EqualFold(strings.TrimSpace(overrideStatus), "suspended") {
		return role, "suspended"
	}
	return role, "active"
}

func tenantMemberViewScopes(role, status string) []string {
	if status == "suspended" || status == "none" {
		return []string{}
	}
	return auth.ScopesListForTenantRole(role)
}

func sortTenantMemberViews(views []tenantMemberView) {
	sort.SliceStable(views, func(i, j int) bool {
		ri, rj := auth.TenantRoleRank(views[i].Role), auth.TenantRoleRank(views[j].Role)
		if ri != rj {
			return ri > rj
		}
		ni, nj := strings.ToLower(views[i].DisplayName), strings.ToLower(views[j].DisplayName)
		if ni != nj {
			return ni < nj
		}
		return views[i].PrincipalID.String() < views[j].PrincipalID.String()
	})
}

func tenantMemberMatchesQuery(v tenantMemberView, q string) bool {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return true
	}
	return strings.Contains(strings.ToLower(v.DisplayName), q) ||
		strings.Contains(strings.ToLower(v.Email), q) ||
		strings.Contains(strings.ToLower(v.Handle), q) ||
		strings.Contains(strings.ToLower(v.PrincipalID.String()), q)
}

// tenantMemberListSQL builds every principal connected to the tenant (via credentials, ACL
// grants, organization membership, or an explicit tenant_members row) with its implicit base
// role, any explicit override, and the effective role used for ordering (owner 4, admin 3,
// member 2, readonly 1, other 0, mirroring auth.TenantRoleRank). $1 = tenant_id, $2 = escaped
// ILIKE pattern ('' disables the q filter). The final CTE visible applies the q filter so
// callers append COUNT and keyset page queries against it.
const tenantMemberListSQL = `
WITH base AS (
	SELECT c.principal_id AS pid, 'owner' AS role, 1 AS prio, 0 AS rk
	FROM principal_credentials c
	WHERE c.tenant_id = $1 AND c.credential_type IN ('password', 'external_oidc') AND c.revoked_at IS NULL
	UNION ALL
	SELECT g.subject_id AS pid,
	       CASE LOWER(g.role)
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
	WHERE g.tenant_id = $1 AND g.subject_type = 'user' AND g.subject_id IS NOT NULL
	  AND g.effect = 'allow' AND g.grant_status = 'active' AND g.revoked_at IS NULL
	  AND (g.expires_at IS NULL OR g.expires_at > NOW())
	UNION ALL
	SELECT p.id AS pid,
	       CASE LOWER(COALESCE(om.role, ''))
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
	JOIN principals p ON COALESCE(p.email, '') <> '' AND LOWER(p.email) = LOWER(om.email)
	WHERE o.tenant_id = $1 AND om.status = 'active'
),
ranked AS (
	SELECT pid, role, prio, rk,
	       ROW_NUMBER() OVER (PARTITION BY pid ORDER BY prio ASC, rk ASC) AS rn
	FROM base
),
best AS (
	SELECT pid, role AS base_role FROM ranked WHERE rn = 1
),
people AS (
	SELECT pid FROM best
	UNION
	SELECT tm.principal_id AS pid FROM tenant_members tm WHERE tm.tenant_id = $1
),
members AS (
	SELECT p.id,
	       p.display_name,
	       COALESCE(p.email, '') AS email,
	       COALESCE(p.handle, '') AS handle,
	       COALESCE(b.base_role, '') AS base_role,
	       COALESCE(tm.role, '') AS override_role,
	       COALESCE(tm.status, '') AS override_status,
	       tm.created_at,
	       tm.updated_at,
	       CASE
	         WHEN BTRIM(COALESCE(tm.role, '')) = '' THEN
	           CASE LOWER(BTRIM(COALESCE(b.base_role, '')))
	             WHEN 'owner' THEN 'owner'
	             WHEN 'admin' THEN 'admin'
	             WHEN 'member' THEN 'member'
	             WHEN 'editor' THEN 'member'
	             WHEN 'publisher' THEN 'member'
	             WHEN 'commenter' THEN 'member'
	             WHEN 'readonly' THEN 'readonly'
	             WHEN 'viewer' THEN 'readonly'
	             ELSE ''
	           END
	         ELSE
	           CASE LOWER(BTRIM(tm.role))
	             WHEN 'owner' THEN 'owner'
	             WHEN 'admin' THEN 'admin'
	             WHEN 'readonly' THEN 'readonly'
	             WHEN 'viewer' THEN 'readonly'
	             ELSE 'member'
	           END
	       END AS effective_role
	FROM people
	JOIN principals p ON p.id = people.pid
	LEFT JOIN best b ON b.pid = people.pid
	LEFT JOIN tenant_members tm ON tm.tenant_id = $1 AND tm.principal_id = people.pid
),
visible AS (
	SELECT m.*,
	       CASE m.effective_role
	         WHEN 'owner' THEN 4
	         WHEN 'admin' THEN 3
	         WHEN 'member' THEN 2
	         WHEN 'readonly' THEN 1
	         ELSE 0
	       END AS role_rank
	FROM members m
	WHERE $2 = ''
	   OR m.display_name ILIKE $2 ESCAPE '\'
	   OR m.email ILIKE $2 ESCAPE '\'
	   OR m.handle ILIKE $2 ESCAPE '\'
	   OR m.id::text ILIKE $2 ESCAPE '\'
)
`
// listTenantMembers serves GET /api/v1/tenant/members (admin:manage only).
func (r *Router) listTenantMembers(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !tenantAdminOK(pc) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "admin scope required", nil))
		return
	}
	if pc.TenantID == uuid.Nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "tenant required", nil))
		return
	}
	q, qerr := trimBoundedQuery(req.URL.Query().Get("q"))
	if qerr != nil {
		domain.WriteError(w, pc.RequestID, qerr)
		return
	}
	limit, err := parseBoundedLimit(req.URL.Query().Get("limit"), tenantMemberListDefaultLimit, tenantMemberListMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	cursor, err := parseTenantMemberListCursor(req.URL.Query().Get("cursor"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.AdminPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	page, total, err := r.queryTenantMembers(req.Context(), pc.TenantID, tenantMemberSearchPattern(q), limit, cursor)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"data":        page.views,
		"total":       total,
		"has_more":    page.hasMore,
		"next_cursor": page.nextCursor,
	})
}

type tenantMemberInput struct {
	Role   string `json:"role"`
	Status string `json:"status"`
}

func decodeTenantMemberInput(req *http.Request) (tenantMemberInput, error) {
	var in tenantMemberInput
	if err := decodeRequiredJSONBody(req.Body, 16*1024, &in); err != nil {
		return in, err
	}
	return in, nil
}

// upsertTenantMember serves PUT /api/v1/tenant/members/{principalID} (admin:manage; owner-role
// changes and last-owner protection require an owner session or wildcard/admin PAT).
func (r *Router) upsertTenantMember(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !tenantAdminOK(pc) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "admin scope required", nil))
		return
	}
	if pc.TenantID == uuid.Nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "tenant required", nil))
		return
	}
	targetID, err := uuid.Parse(strings.TrimSpace(req.PathValue("principalID")))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid principal_id", nil))
		return
	}
	in, err := decodeTenantMemberInput(req)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	role := auth.NormalizeTenantRole(in.Role)
	if role == "" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "role must be owner, admin, member, or readonly", nil))
		return
	}
	status := strings.ToLower(strings.TrimSpace(in.Status))
	if status == "" {
		status = "active"
	}
	if status != "active" && status != "suspended" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "status must be active or suspended", nil))
		return
	}
	if r.svc.AdminPool == nil || r.svc.AppPool == nil || r.svc.Auth == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}

	ctx := req.Context()
	var displayName, email, handle, principalStatus string
	err = r.svc.AdminPool.QueryRow(ctx, `
		SELECT display_name, COALESCE(email, ''), COALESCE(handle, ''), status FROM principals WHERE id = $1
	`, targetID).Scan(&displayName, &email, &handle, &principalStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "principal not found", nil))
		return
	}
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if principalStatus != "active" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "principal is not active", nil))
		return
	}

	tenantID := pc.TenantID
	currentRole, err := r.svc.Auth.ResolveTenantRole(ctx, tenantID, targetID)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	newEffective := role
	if status == "suspended" {
		newEffective = auth.TenantRoleSuspended
	}
	if (role == auth.TenantRoleOwner || currentRole == auth.TenantRoleOwner) && newEffective != auth.TenantRoleOwner && !tenantOwnerOK(pc) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only a tenant owner can grant or change an owner role", nil))
		return
	}
	if role == auth.TenantRoleOwner && !tenantOwnerOK(pc) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only a tenant owner can grant the owner role", nil))
		return
	}
	if currentRole == auth.TenantRoleOwner && newEffective != auth.TenantRoleOwner {
		owners, cerr := r.svc.Auth.CountTenantOwners(ctx, tenantID)
		if cerr != nil {
			domain.WriteError(w, pc.RequestID, cerr)
			return
		}
		if owners <= 1 {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusConflict, domain.ErrConflict, "cannot demote or suspend the last owner of the tenant", nil))
			return
		}
	}

	var createdAt, updatedAt time.Time
	actor := pc.EffectiveUserID()
	meta := fmt.Sprintf(`{"role":%q,"status":%q,"previous_role":%q}`, role, status, currentRole)
	if err := r.svc.AppPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO tenant_members (id, tenant_id, principal_id, role, status, invited_by)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (tenant_id, principal_id) DO UPDATE
			SET role = EXCLUDED.role, status = EXCLUDED.status, updated_at = NOW()
			RETURNING created_at, updated_at
		`, domain.NewID(), tenantID, targetID, role, status, actor).Scan(&createdAt, &updatedAt); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO audit_events (id, tenant_id, actor_principal_id, action, resource_type, resource_id, result, reason_code, request_id, metadata)
			VALUES ($1, $2, $3, 'tenant.member.role_set', 'principal', $4, 'allow', $5, $6, $7::jsonb)
		`, domain.NewID(), tenantID, actor, targetID, role+":"+status, pc.RequestID, meta)
		return err
	}); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	r.svc.Auth.InvalidateTenantMemberCache(tenantID, targetID)

	view := tenantMemberView{
		PrincipalID: targetID,
		DisplayName: displayName,
		Email:       email,
		Handle:      handle,
		Role:        role,
		Override:    true,
		Status:      status,
		Scopes:      tenantMemberViewScopes(role, status),
		CreatedAt:   &createdAt,
		UpdatedAt:   &updatedAt,
	}
	if base, berr := r.svc.Auth.ResolveBaseTenantRole(ctx, tenantID, targetID); berr == nil {
		view.BaseRole = base
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "member": view})
}

// deleteTenantMemberOverride serves DELETE /api/v1/tenant/members/{principalID}: it removes the
// explicit override so the principal falls back to the implicit base role.
func (r *Router) deleteTenantMemberOverride(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !tenantAdminOK(pc) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "admin scope required", nil))
		return
	}
	if pc.TenantID == uuid.Nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "tenant required", nil))
		return
	}
	targetID, err := uuid.Parse(strings.TrimSpace(req.PathValue("principalID")))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid principal_id", nil))
		return
	}
	if r.svc.AdminPool == nil || r.svc.AppPool == nil || r.svc.Auth == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	ctx := req.Context()
	tenantID := pc.TenantID

	var overrideRole, overrideStatus string
	err = r.svc.AdminPool.QueryRow(ctx, `
		SELECT role, status FROM tenant_members WHERE tenant_id = $1 AND principal_id = $2
	`, tenantID, targetID).Scan(&overrideRole, &overrideStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "member override not found", nil))
		return
	}
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	currentRole, err := r.svc.Auth.ResolveTenantRole(ctx, tenantID, targetID)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	baseRole, err := r.svc.Auth.ResolveBaseTenantRole(ctx, tenantID, targetID)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	newEffective := baseRole // "" means the principal loses implicit membership
	if (currentRole == auth.TenantRoleOwner || newEffective == auth.TenantRoleOwner) && !tenantOwnerOK(pc) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only a tenant owner can grant or change an owner role", nil))
		return
	}
	if currentRole == auth.TenantRoleOwner && newEffective != auth.TenantRoleOwner {
		owners, cerr := r.svc.Auth.CountTenantOwners(ctx, tenantID)
		if cerr != nil {
			domain.WriteError(w, pc.RequestID, cerr)
			return
		}
		if owners <= 1 {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusConflict, domain.ErrConflict, "cannot demote or suspend the last owner of the tenant", nil))
			return
		}
	}

	actor := pc.EffectiveUserID()
	meta := fmt.Sprintf(`{"previous_role":%q,"previous_status":%q,"reverted_role":%q}`, overrideRole, overrideStatus, newEffective)
	if err := r.svc.AppPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM tenant_members WHERE tenant_id = $1 AND principal_id = $2`, tenantID, targetID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO audit_events (id, tenant_id, actor_principal_id, action, resource_type, resource_id, result, reason_code, request_id, metadata)
			VALUES ($1, $2, $3, 'tenant.member.override_removed', 'principal', $4, 'allow', $5, $6, $7::jsonb)
		`, domain.NewID(), tenantID, actor, targetID, newEffective, pc.RequestID, meta)
		return err
	}); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	r.svc.Auth.InvalidateTenantMemberCache(tenantID, targetID)
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"principal_id": targetID,
		"role":         newEffective,
		"override":     false,
	})
}

// getTenantRoles serves GET /api/v1/tenant/roles: the static role -> permission matrix plus the
// caller's current tenant role (for sessions; empty for PATs, whose scopes are explicit).
func (r *Router) getTenantRoles(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"roles":        auth.TenantRoleCatalog(),
			"current_role": pc.TenantRole,
			"scopes":       []string{auth.ScopeKnowledgeRead, auth.ScopeKnowledgeWrite, auth.ScopePublicationPublish, auth.ScopeAdminManage},
		},
	})
}

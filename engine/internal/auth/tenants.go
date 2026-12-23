package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/security"
)

// TenantMembership describes an organization/tenant the signed-in account can enter.
type TenantMembership struct {
	ID         uuid.UUID `json:"id"`
	Slug       string    `json:"slug"`
	Name       string    `json:"name"`
	TenantType string    `json:"tenant_type"`
	Role       string    `json:"role"`
	Current    bool      `json:"current"`
}

// ListMyTenants returns every active tenant (organization / personal workspace) the human account
// belongs to: its own credential tenant, any tenant that granted it workspace ACL access, and any
// tenant where it is an active organization member matched by email.
func (s *Service) ListMyTenants(ctx context.Context, pc *domain.PrincipalContext) ([]TenantMembership, error) {
	if pc.ActorType != "user" {
		return []TenantMembership{}, nil
	}
	rows, err := s.adminPool.Query(ctx, `
		WITH me AS (
			SELECT id, LOWER(COALESCE(email, '')) AS email FROM principals WHERE id = $1
		),
		raw AS (
			SELECT tm.tenant_id, tm.role AS role, 0 AS prio
			FROM tenant_members tm
			WHERE tm.principal_id = $1 AND tm.status = 'active'
			UNION ALL
			SELECT c.tenant_id, 'owner' AS role, 1 AS prio
			FROM principal_credentials c
			WHERE c.principal_id = $1 AND c.revoked_at IS NULL AND c.credential_type IN ('password', 'external_oidc') AND c.tenant_id IS NOT NULL
			UNION ALL
			SELECT g.tenant_id,
			       CASE LOWER(g.role)
			         WHEN 'owner' THEN 'owner'
			         WHEN 'admin' THEN 'admin'
			         WHEN 'viewer' THEN 'readonly'
			         WHEN 'readonly' THEN 'readonly'
			         WHEN 'commenter' THEN 'readonly'
			         ELSE 'member'
			       END,
			       2
			FROM acl_grants g
			WHERE g.subject_type = 'user' AND g.subject_id = $1
			  AND g.effect = 'allow' AND g.grant_status = 'active' AND g.revoked_at IS NULL
			  AND (g.expires_at IS NULL OR g.expires_at > NOW())
			UNION ALL
			SELECT o.tenant_id,
			       CASE LOWER(COALESCE(om.role, ''))
			         WHEN 'owner' THEN 'owner'
			         WHEN 'admin' THEN 'admin'
			         WHEN 'viewer' THEN 'readonly'
			         WHEN 'readonly' THEN 'readonly'
			         ELSE 'member'
			       END,
			       3
			FROM organization_members om
			JOIN organizations o ON o.id = om.organization_id
			CROSS JOIN me
			WHERE om.status = 'active' AND me.email <> '' AND LOWER(om.email) = me.email
		),
		ranked AS (
			SELECT tenant_id, prio,
			       CASE role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 WHEN 'member' THEN 2 ELSE 3 END AS rk
			FROM raw
		),
		numbered AS (
			SELECT tenant_id, prio, rk,
			       ROW_NUMBER() OVER (PARTITION BY tenant_id ORDER BY prio ASC, rk ASC) AS rn
			FROM ranked
		),
		agg AS (
			SELECT tenant_id, prio,
			       CASE rk WHEN 0 THEN 'owner' WHEN 1 THEN 'admin' WHEN 2 THEN 'member' ELSE 'readonly' END AS role
			FROM numbered WHERE rn = 1
		)
		SELECT t.id, t.slug, t.name, t.tenant_type, agg.role, (t.id = $2) AS current
		FROM agg
		JOIN tenants t ON t.id = agg.tenant_id
		WHERE t.status = 'active'
		  AND NOT EXISTS (
		      SELECT 1 FROM tenant_members sx
		      WHERE sx.tenant_id = agg.tenant_id AND sx.principal_id = $1 AND sx.status = 'suspended'
		  )
		ORDER BY current DESC, agg.prio ASC, t.name ASC
	`, pc.ActorID, pc.TenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TenantMembership, 0)
	for rows.Next() {
		var item TenantMembership
		if err := rows.Scan(&item.ID, &item.Slug, &item.Name, &item.TenantType, &item.Role, &item.Current); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// SwitchTenant moves an existing human session (xy_sess_…) onto another tenant the account belongs
// to. PATs are not switchable — they stay pinned to the tenant they were issued in.
func (s *Service) SwitchTenant(ctx context.Context, pc *domain.PrincipalContext, sessionToken string, targetID, targetSlug string) (*TenantMembership, error) {
	if pc.ActorType != "user" {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "human account required", nil)
	}
	token := strings.TrimSpace(sessionToken)
	if !strings.HasPrefix(token, "xy_sess_") {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "organization switching requires a signed-in session (not a personal token)", nil)
	}
	targetID = strings.TrimSpace(targetID)
	targetSlug = strings.TrimSpace(strings.ToLower(targetSlug))
	if targetID == "" && targetSlug == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "tenant_id or slug is required", nil)
	}

	var target TenantMembership
	var err error
	if targetID != "" {
		id, perr := uuid.Parse(targetID)
		if perr != nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid tenant_id", nil)
		}
		err = s.adminPool.QueryRow(ctx, `
			SELECT id, slug, name, tenant_type FROM tenants WHERE id = $1 AND status = 'active'
		`, id).Scan(&target.ID, &target.Slug, &target.Name, &target.TenantType)
	} else {
		err = s.adminPool.QueryRow(ctx, `
			SELECT id, slug, name, tenant_type FROM tenants WHERE slug = $1 AND status = 'active'
		`, targetSlug).Scan(&target.ID, &target.Slug, &target.Name, &target.TenantType)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "organization not found", nil)
	}
	if err != nil {
		return nil, err
	}

	// Validate membership in the target tenant.
	var isMember bool
	if err := s.adminPool.QueryRow(ctx, `
		SELECT (
			EXISTS (
				SELECT 1 FROM principal_credentials c
				WHERE c.principal_id = $1 AND c.tenant_id = $2 AND c.credential_type IN ('password', 'external_oidc') AND c.revoked_at IS NULL
			)
			OR EXISTS (
				SELECT 1 FROM tenant_members tm
				WHERE tm.tenant_id = $2 AND tm.principal_id = $1 AND tm.status = 'active'
			)
			OR EXISTS (
				SELECT 1 FROM acl_grants g
				WHERE g.tenant_id = $2 AND g.subject_type = 'user' AND g.subject_id = $1
				  AND g.effect = 'allow' AND g.grant_status = 'active' AND g.revoked_at IS NULL
				  AND (g.expires_at IS NULL OR g.expires_at > NOW())
			)
			OR EXISTS (
				SELECT 1
				FROM organization_members om
				JOIN organizations o ON o.id = om.organization_id
				JOIN principals p ON p.id = $1
				WHERE o.tenant_id = $2 AND om.status = 'active'
				  AND LOWER(om.email) = LOWER(COALESCE(p.email, ''))
			)
		)
		AND NOT EXISTS (
			SELECT 1 FROM tenant_members sx
			WHERE sx.tenant_id = $2 AND sx.principal_id = $1 AND sx.status = 'suspended'
		)
	`, pc.ActorID, target.ID).Scan(&isMember); err != nil {
		return nil, err
	}
	if !isMember {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "this account is not a member of that organization", nil)
	}

	hash := security.SHA256Hex(token)
	tag, err := s.adminPool.Exec(ctx, `
		UPDATE auth_sessions SET tenant_id = $1
		WHERE session_hash = $2 AND principal_id = $3 AND revoked_at IS NULL AND expires_at > NOW()
	`, target.ID, hash, pc.ActorID)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "session not found", nil)
	}
	if s.sessCache != nil {
		s.sessMu.Lock()
		delete(s.sessCache, hash)
		s.sessMu.Unlock()
	}
	target.Current = true
	return &target, nil
}

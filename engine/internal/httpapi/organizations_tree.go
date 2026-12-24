package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/domain"
)

// orgTreeBodyMaxBytes caps JSON request bodies for the organization tree write
// endpoints (organizations, units, teams, members). It mirrors the 64 KiB
// compact mutation body limit applied by the router middleware, so an oversized
// body is rejected with 413 even if it reaches the handler without the
// middleware cap (chunked uploads, direct handler calls).
const orgTreeBodyMaxBytes = 64 << 10

// organizationSlugUniqueConstraint is the PostgreSQL unique constraint backing
// organizations(tenant_id, slug).
const organizationSlugUniqueConstraint = "organizations_tenant_id_slug_key"

// requireOrgTreeAdmin gates organization tree mutations on the tenant admin
// scope. Organization member rows with role owner/admin feed the implicit
// tenant role resolution (see internal/auth/tenant_roles.go), so these write
// endpoints must not be reachable by ordinary tenant members.
func requireOrgTreeAdmin(w http.ResponseWriter, pc *domain.PrincipalContext) bool {
	if tenantAdminOK(pc) {
		return true
	}
	domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "admin scope required", nil))
	return false
}

// requireOrgOwnerGrant blocks granting the owner role to organization members
// unless the caller is a tenant owner: active organization owner membership
// contributes to the implicit tenant owner role, so a tenant admin must not be
// able to mint new owners.
func requireOrgOwnerGrant(w http.ResponseWriter, pc *domain.PrincipalContext, role string) bool {
	if role != auth.TenantRoleOwner || tenantOwnerOK(pc) {
		return true
	}
	domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "owner role requires tenant owner", nil))
	return false
}

// orgTreeQuerier is the narrow query surface used by the organization tree
// referential checks; *pgxpool.Pool and pgx.Tx both satisfy it.
type orgTreeQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// requireOrgInTenant verifies that the organization id in the request path
// belongs to the caller's tenant before a child row (unit, team or member) is
// inserted against it. The foreign key on organization_* only checks the
// organizations row exists, not that it is in the same tenant.
func requireOrgInTenant(ctx context.Context, q orgTreeQuerier, tenantID, orgID uuid.UUID) error {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM organizations WHERE id = $1 AND tenant_id = $2)`, orgID, tenantID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "organization not found", nil)
	}
	return nil
}

// requireOrgUnitInOrganization verifies that unitID references a unit of the
// same tenant and organization. field names the offending JSON field
// (parent_unit_id or unit_id) for the error message.
func requireOrgUnitInOrganization(ctx context.Context, q orgTreeQuerier, tenantID, orgID, unitID uuid.UUID, field string) error {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM organization_units WHERE id = $1 AND organization_id = $2 AND tenant_id = $3)`, unitID, orgID, tenantID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, field+" does not belong to organization", nil)
	}
	return nil
}

// requireOrgTeamInOrganization verifies that teamID references a team of the
// same tenant and organization.
func requireOrgTeamInOrganization(ctx context.Context, q orgTreeQuerier, tenantID, orgID, teamID uuid.UUID) error {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM organization_teams WHERE id = $1 AND organization_id = $2 AND tenant_id = $3)`, teamID, orgID, tenantID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "team_id does not belong to organization", nil)
	}
	return nil
}

// isOrganizationSlugUniqueViolation reports whether err is a PostgreSQL unique
// violation on organizations(tenant_id, slug).
func isOrganizationSlugUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	return pgErr.Code == "23505" && pgErr.ConstraintName == organizationSlugUniqueConstraint
}

// orgOwnerProtectedError rejects demoting or removing an existing organization
// owner unless the caller is a tenant owner. Active organization owner
// membership contributes to the implicit tenant owner role (see
// internal/auth/tenant_roles.go), so stripping an owner is as sensitive as
// granting the role.
func orgOwnerProtectedError() error {
	return domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "owner role requires tenant owner", nil)
}

// orgMemberOwnerProtected reports whether mutating an existing organization
// member holding currentRole must be refused for pc.
func orgMemberOwnerProtected(pc *domain.PrincipalContext, currentRole string) bool {
	return strings.EqualFold(strings.TrimSpace(currentRole), auth.TenantRoleOwner) && !tenantOwnerOK(pc)
}

// orgMemberRoleForUpdate locks the member row and returns its current role.
// It returns pgx.ErrNoRows when the member is not part of the organization.
func orgMemberRoleForUpdate(ctx context.Context, q orgTreeQuerier, tenantID, orgID, memberID uuid.UUID) (string, error) {
	var role string
	if err := q.QueryRow(ctx, `SELECT role FROM organization_members WHERE id = $1 AND organization_id = $2 AND tenant_id = $3 FOR UPDATE`, memberID, orgID, tenantID).Scan(&role); err != nil {
		return "", err
	}
	return role, nil
}

func (r *Router) createOrganization(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !requireOrgTreeAdmin(w, pc) {
		return
	}
	var in struct {
		Name        string `json:"name"`
		Slug        string `json:"slug"`
		Description string `json:"description"`
	}
	if err := decodeRequiredJSONBody(req.Body, orgTreeBodyMaxBytes, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	name, slug, description, verr := validateOrgCreate(in.Name, in.Slug, in.Description)
	if verr != nil {
		domain.WriteError(w, pc.RequestID, verr)
		return
	}
	if slug == "" {
		slug = fmt.Sprintf("org-%d", time.Now().Unix())
	}
	in.Name, in.Slug, in.Description = name, slug, description
	id := domain.NewID()
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(req.Context(), `INSERT INTO organizations (id, tenant_id, name, slug, description, created_by) VALUES ($1, $2, $3, $4, $5, $6)`,
			id, pc.TenantID, name, slug, description, pc.ActorID)
		if err != nil && isOrganizationSlugUniqueViolation(err) {
			return domain.NewError(http.StatusConflict, domain.ErrConflict, "slug already exists", nil)
		}
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "name": in.Name, "slug": in.Slug})
}

func (r *Router) createOrganizationUnit(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !requireOrgTreeAdmin(w, pc) {
		return
	}
	orgID, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil))
		return
	}
	var in struct {
		Name         string     `json:"name"`
		ParentUnitID *uuid.UUID `json:"parent_unit_id"`
		Description  string     `json:"description"`
	}
	if err := decodeRequiredJSONBody(req.Body, orgTreeBodyMaxBytes, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	name, description, verr := validateOrgTreeText(in.Name, in.Description)
	if verr != nil {
		domain.WriteError(w, pc.RequestID, verr)
		return
	}
	in.Name = name
	id := domain.NewID()
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		if err := requireOrgInTenant(req.Context(), tx, pc.TenantID, orgID); err != nil {
			return err
		}
		if in.ParentUnitID != nil {
			if err := requireOrgUnitInOrganization(req.Context(), tx, pc.TenantID, orgID, *in.ParentUnitID, "parent_unit_id"); err != nil {
				return err
			}
		}
		_, err := tx.Exec(req.Context(), `INSERT INTO organization_units (id, tenant_id, organization_id, parent_unit_id, name, description) VALUES ($1, $2, $3, $4, $5, $6)`,
			id, pc.TenantID, orgID, in.ParentUnitID, name, description)
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "name": in.Name})
}

func (r *Router) createOrganizationTeam(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !requireOrgTreeAdmin(w, pc) {
		return
	}
	orgID, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil))
		return
	}
	var in struct {
		Name        string     `json:"name"`
		UnitID      *uuid.UUID `json:"unit_id"`
		Description string     `json:"description"`
	}
	if err := decodeRequiredJSONBody(req.Body, orgTreeBodyMaxBytes, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	name, description, verr := validateOrgTreeText(in.Name, in.Description)
	if verr != nil {
		domain.WriteError(w, pc.RequestID, verr)
		return
	}
	in.Name = name
	id := domain.NewID()
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		if err := requireOrgInTenant(req.Context(), tx, pc.TenantID, orgID); err != nil {
			return err
		}
		if in.UnitID != nil {
			if err := requireOrgUnitInOrganization(req.Context(), tx, pc.TenantID, orgID, *in.UnitID, "unit_id"); err != nil {
				return err
			}
		}
		_, err := tx.Exec(req.Context(), `INSERT INTO organization_teams (id, tenant_id, organization_id, unit_id, name, description) VALUES ($1, $2, $3, $4, $5, $6)`,
			id, pc.TenantID, orgID, in.UnitID, name, description)
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "name": in.Name})
}

func (r *Router) createOrganizationMember(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !requireOrgTreeAdmin(w, pc) {
		return
	}
	orgID, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil))
		return
	}
	var in struct {
		Email       string     `json:"email"`
		DisplayName string     `json:"display_name"`
		Role        string     `json:"role"`
		UnitID      *uuid.UUID `json:"unit_id"`
		TeamID      *uuid.UUID `json:"team_id"`
	}
	if err := decodeRequiredJSONBody(req.Body, orgTreeBodyMaxBytes, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	email, displayName, role, verr := validateOrgMemberInput(in.Email, in.DisplayName, in.Role)
	if verr != nil {
		domain.WriteError(w, pc.RequestID, verr)
		return
	}
	if !requireOrgOwnerGrant(w, pc, role) {
		return
	}
	in.Email, in.DisplayName, in.Role = email, displayName, role
	id := domain.NewID()
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		if err := requireOrgInTenant(req.Context(), tx, pc.TenantID, orgID); err != nil {
			return err
		}
		if in.UnitID != nil {
			if err := requireOrgUnitInOrganization(req.Context(), tx, pc.TenantID, orgID, *in.UnitID, "unit_id"); err != nil {
				return err
			}
		}
		if in.TeamID != nil {
			if err := requireOrgTeamInOrganization(req.Context(), tx, pc.TenantID, orgID, *in.TeamID); err != nil {
				return err
			}
		}
		_, err := tx.Exec(req.Context(), `INSERT INTO organization_members (id, tenant_id, organization_id, unit_id, team_id, email, display_name, role) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			id, pc.TenantID, orgID, in.UnitID, in.TeamID, email, displayName, role)
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "email": in.Email, "role": in.Role})
}

func (r *Router) updateOrganizationMember(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !requireOrgTreeAdmin(w, pc) {
		return
	}
	orgID, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil))
		return
	}
	memberID, err := uuid.Parse(req.PathValue("memberId"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid member id", nil))
		return
	}
	var in struct {
		Role string `json:"role"`
	}
	if derr := decodeRequiredJSONBody(req.Body, orgTreeBodyMaxBytes, &in); derr != nil {
		domain.WriteError(w, pc.RequestID, derr)
		return
	}
	role, verr := normalizeOrgRole(in.Role, false)
	if verr != nil {
		domain.WriteError(w, pc.RequestID, verr)
		return
	}
	if !requireOrgOwnerGrant(w, pc, role) {
		return
	}
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		currentRole, rerr := orgMemberRoleForUpdate(req.Context(), tx, pc.TenantID, orgID, memberID)
		if rerr != nil {
			if errors.Is(rerr, pgx.ErrNoRows) {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "member not found", nil)
			}
			return rerr
		}
		if orgMemberOwnerProtected(pc, currentRole) {
			return orgOwnerProtectedError()
		}
		tag, uerr := tx.Exec(req.Context(), `UPDATE organization_members SET role = $2 WHERE id = $1 AND organization_id = $3 AND tenant_id = $4`, memberID, role, orgID, pc.TenantID)
		if uerr != nil {
			return uerr
		}
		if tag.RowsAffected() == 0 {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "member not found", nil)
		}
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "updated", "role": role})
}

func (r *Router) deleteOrganizationUnit(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !requireOrgTreeAdmin(w, pc) {
		return
	}
	orgID, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil))
		return
	}
	unitID, err := uuid.Parse(req.PathValue("unitId"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid unit id", nil))
		return
	}
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(req.Context(), `DELETE FROM organization_units WHERE id = $1 AND organization_id = $2 AND tenant_id = $3`, unitID, orgID, pc.TenantID)
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "deleted"})
}

func (r *Router) deleteOrganizationTeam(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !requireOrgTreeAdmin(w, pc) {
		return
	}
	orgID, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil))
		return
	}
	teamID, err := uuid.Parse(req.PathValue("teamId"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid team id", nil))
		return
	}
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(req.Context(), `DELETE FROM organization_teams WHERE id = $1 AND organization_id = $2 AND tenant_id = $3`, teamID, orgID, pc.TenantID)
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "deleted"})
}

func (r *Router) deleteOrganizationMember(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !requireOrgTreeAdmin(w, pc) {
		return
	}
	orgID, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil))
		return
	}
	memberID, err := uuid.Parse(req.PathValue("memberId"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid member id", nil))
		return
	}
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		currentRole, rerr := orgMemberRoleForUpdate(req.Context(), tx, pc.TenantID, orgID, memberID)
		if rerr != nil {
			if errors.Is(rerr, pgx.ErrNoRows) {
				// Keep the legacy idempotent delete: unknown members still 200.
				return nil
			}
			return rerr
		}
		if orgMemberOwnerProtected(pc, currentRole) {
			return orgOwnerProtectedError()
		}
		_, derr := tx.Exec(req.Context(), `DELETE FROM organization_members WHERE id = $1 AND organization_id = $2 AND tenant_id = $3`, memberID, orgID, pc.TenantID)
		return derr
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "deleted"})
}

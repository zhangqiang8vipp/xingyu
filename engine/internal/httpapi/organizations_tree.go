package httpapi

import (
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// orgTreeBodyMaxBytes caps JSON request bodies for the organization tree write
// endpoints (organizations, units, teams, members). It mirrors the 64 KiB
// compact mutation body limit applied by the router middleware, so an oversized
// body is rejected with 413 even if it reaches the handler without the
// middleware cap (chunked uploads, direct handler calls).
const orgTreeBodyMaxBytes = 64 << 10

func (r *Router) createOrganization(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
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
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "name": in.Name, "slug": in.Slug})
}

func (r *Router) createOrganizationUnit(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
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
	in.Email, in.DisplayName, in.Role = email, displayName, role
	id := domain.NewID()
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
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
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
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

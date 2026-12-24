package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/workflowtpl"
)

// Workflow template marketplace (V5) HTTP handlers.
// Shared catalog / validation / rendering / storage helpers live in
// internal/workflowtpl (also used by the MCP template tools).

const (
	templateKindBuiltin = workflowtpl.KindBuiltin
	templateKindCustom  = workflowtpl.KindCustom
)

const templateSelectColumns = workflowtpl.SelectColumns

const (
	templateMaxDefinitionBytes = workflowtpl.MaxDefinitionBytes
	templateMaxSteps           = workflowtpl.MaxSteps
	templateMaxVariables       = workflowtpl.MaxVariables
	templateMaxTextRunes       = workflowtpl.MaxTextRunes
)

type templateStep = workflowtpl.Step
type templateDefinition = workflowtpl.Definition
type templateView = workflowtpl.View
type templateRendered = workflowtpl.Rendered

func templateValidationErr(msg string) error { return workflowtpl.ValidationErr(msg) }

// writeTemplateMutationBodyErr keeps the historical 400 `invalid JSON`
// template validation error while letting a 413 oversized body through as-is.
func writeTemplateMutationBodyErr(w http.ResponseWriter, pc *domain.PrincipalContext, err error) {
	var appErr *domain.AppError
	if errors.As(err, &appErr) && appErr.HTTPStatus == http.StatusRequestEntityTooLarge {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteError(w, pc.RequestID, templateValidationErr("invalid JSON"))
}
func templateIsAdmin(pc *domain.PrincipalContext) bool {
	return workflowtpl.IsAdmin(pc)
}
func normalizeTemplateDefinition(raw json.RawMessage) (templateDefinition, []byte, error) {
	return workflowtpl.NormalizeDefinition(raw)
}
func renderTemplateText(text string, vars map[string]string) string {
	return workflowtpl.RenderText(text, vars)
}
func normalizeTemplateVars(in map[string]string) (map[string]string, error) {
	return workflowtpl.NormalizeVars(in)
}
func missingTemplateVariables(def templateDefinition, vars map[string]string) []string {
	return workflowtpl.MissingVariables(def, vars)
}
func renderTemplateDefinition(def templateDefinition, vars map[string]string) templateRendered {
	return workflowtpl.RenderDefinition(def, vars)
}
func normalizeTemplateVisibility(v string) (string, bool) { return workflowtpl.NormalizeVisibility(v) }
func templateScopeFilter(scope string) (string, bool)     { return workflowtpl.ScopeFilter(scope) }
func normalizeTemplateMeta(name, description, category, icon string, tags []string) (string, string, string, string, []string, error) {
	return workflowtpl.NormalizeMeta(name, description, category, icon, tags)
}
func templateMatchesQuery(t templateView, q string) bool { return workflowtpl.MatchesQuery(t, q) }
func filterTemplates(items []templateView, scope, query, category string) []templateView {
	return workflowtpl.Filter(items, scope, query, category)
}
func templateUsesCount(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, templateID string) (int64, error) {
	return workflowtpl.UsesCount(ctx, tx, tenantID, templateID)
}
func templateValidateConversation(ctx context.Context, tx pgx.Tx, pc *domain.PrincipalContext, raw string) (*uuid.UUID, error) {
	return workflowtpl.ValidateConversation(ctx, tx, pc.TenantID, pc.EffectiveUserID().String(), raw)
}
func templateViewFromDefinitionRow(id uuid.UUID, name, description, category, icon string, tags []string, defJSON []byte,
	visibility, status, ownerID, ownerName string, createdAt, updatedAt time.Time, me string) templateView {
	return workflowtpl.ViewFromDefinitionRow(id, name, description, category, icon, tags, defJSON,
		visibility, status, ownerID, ownerName, createdAt, updatedAt, me)
}
func scanTemplateRow(row pgx.Row, me string) (templateView, error) {
	return workflowtpl.ScanTemplateRow(row, me)
}
func builtinTemplates() []templateView { return workflowtpl.BuiltinTemplates() }
func builtinTemplateByID(id string) *templateView {
	return workflowtpl.BuiltinByID(id)
}

// templateParseOffset parses the optional offset query value strictly: empty -> 0,
// any explicit value must be a base-10 integer >= 0 (mirrors MCP template_list).
func templateParseOffset(raw string) (int, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, templateValidationErr("offset must be greater than or equal to 0")
	}
	return n, nil
}

const templateListQueryMaxRunes = 200

// templateParseListQuery trims and length-checks the free-text q filter: more than 200 runes
// (counted after trimming, multibyte-safe) is rejected with 400 "q must be at most 200
// characters", mirroring conversation lists/search. Previously q was passed through unbounded.
func templateParseListQuery(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if utf8.RuneCountInString(v) > templateListQueryMaxRunes {
		return "", templateValidationErr("q must be at most 200 characters")
	}
	return v, nil
}

// listTemplates lists official built-ins plus tenant custom templates visible to the caller.
func (r *Router) listTemplates(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	q := req.URL.Query()
	scope, ok := templateScopeFilter(q.Get("scope"))
	if !ok {
		domain.WriteError(w, pc.RequestID, templateValidationErr("scope must be all, mine, org, or official"))
		return
	}
	limit, limitErr := parseBoundedLimit(q.Get("limit"), 50, 100)
	if limitErr != nil {
		domain.WriteError(w, pc.RequestID, limitErr)
		return
	}
	offset, offsetErr := templateParseOffset(q.Get("offset"))
	if offsetErr != nil {
		domain.WriteError(w, pc.RequestID, offsetErr)
		return
	}
	query, queryErr := templateParseListQuery(q.Get("q"))
	if queryErr != nil {
		domain.WriteError(w, pc.RequestID, queryErr)
		return
	}
	category, categoryErr := workflowtpl.NormalizeCategoryFilter(q.Get("category"))
	if categoryErr != nil {
		domain.WriteError(w, pc.RequestID, categoryErr)
		return
	}
	me := pc.EffectiveUserID()
	isAdmin := templateIsAdmin(pc)

	items := make([]templateView, 0, 16)
	uses := map[string]int64{}
	var custom []templateView
	if scope != "official" && r.svc.AppPool != nil {
		err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			// Page through every visible custom template with a keyset cursor instead of a
			// single LIMIT 500 window: tenants with more than 500 templates used to be silently
			// truncated before the in-memory scope/q/category filter and pagination ran.
			var curUpdatedAt *time.Time
			var curID uuid.UUID
			for {
				var rows pgx.Rows
				var err error
				if curUpdatedAt == nil {
					rows, err = tx.Query(req.Context(), `
						SELECT `+templateSelectColumns+`
						WHERE t.tenant_id = $1 AND t.status = 'active'
						  AND (t.visibility = 'org' OR t.owner_id = $2 OR $3::boolean)
						ORDER BY t.updated_at DESC, t.id DESC
						LIMIT 500
					`, pc.TenantID, me, isAdmin)
				} else {
					rows, err = tx.Query(req.Context(), `
						SELECT `+templateSelectColumns+`
						WHERE t.tenant_id = $1 AND t.status = 'active'
						  AND (t.visibility = 'org' OR t.owner_id = $2 OR $3::boolean)
						  AND (t.updated_at, t.id) < ($4, $5)
						ORDER BY t.updated_at DESC, t.id DESC
						LIMIT 500
					`, pc.TenantID, me, isAdmin, *curUpdatedAt, curID)
				}
				if err != nil {
					return err
				}
				batch := 0
				for rows.Next() {
					v, err := scanTemplateRow(rows, me.String())
					if err != nil {
						rows.Close()
						return err
					}
					custom = append(custom, v)
					batch++
					if v.UpdatedAt != nil {
						t := *v.UpdatedAt
						curUpdatedAt = &t
					}
					if id, perr := uuid.Parse(v.ID); perr == nil {
						curID = id
					}
				}
				rows.Close()
				if err := rows.Err(); err != nil {
					return err
				}
				if batch < 500 || curUpdatedAt == nil || curID == uuid.Nil {
					break
				}
			}
			ids := make([]string, 0, len(custom)+8)
			for _, t := range builtinTemplates() {
				ids = append(ids, t.ID)
			}
			for _, t := range custom {
				ids = append(ids, t.ID)
			}
			urows, err := tx.Query(req.Context(), `
				SELECT template_id, COUNT(*) FROM workflow_template_uses
				WHERE tenant_id = $1 AND template_id = ANY($2)
				GROUP BY template_id
			`, pc.TenantID, ids)
			if err != nil {
				return err
			}
			defer urows.Close()
			for urows.Next() {
				var tid string
				var n int64
				if err := urows.Scan(&tid, &n); err != nil {
					return err
				}
				uses[tid] = n
			}
			return urows.Err()
		})
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
	}
	builtins := builtinTemplates()
	for i := range builtins {
		builtins[i].Uses = uses[builtins[i].ID]
	}
	if scope == "all" || scope == "official" {
		items = append(items, builtins...)
	} else if scope == "org" {
		// official templates are not part of org listings.
	}
	for i := range custom {
		custom[i].Uses = uses[custom[i].ID]
		items = append(items, custom[i])
	}
	filtered := filterTemplates(items, scope, query, category)
	total := len(filtered)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	page := filtered[offset:end]
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"data": page, "total": total, "limit": limit, "offset": offset,
	})
}

// getTemplate returns one built-in or custom template visible to the caller.
func (r *Router) getTemplate(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	id := strings.TrimSpace(req.PathValue("id"))
	if b := builtinTemplateByID(id); b != nil {
		if r.svc.AppPool != nil {
			_ = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
				n, err := templateUsesCount(req.Context(), tx, pc.TenantID, id)
				if err != nil {
					return err
				}
				b.Uses = n
				return nil
			})
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"data": b})
		return
	}
	tid, err := uuid.Parse(id)
	if err != nil {
		domain.WriteError(w, pc.RequestID, templateValidationErr("template id must be a builtin key or uuid"))
		return
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil))
		return
	}
	me := pc.EffectiveUserID()
	isAdmin := templateIsAdmin(pc)
	var out templateView
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		row, err := scanTemplateRow(tx.QueryRow(req.Context(), `
			SELECT `+templateSelectColumns+`
			WHERE t.tenant_id = $1 AND t.id = $2
		`, pc.TenantID, tid), me.String())
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
		}
		if err != nil {
			return err
		}
		canManage := row.IsOwner || isAdmin
		if !canManage && (row.Status != "active" || row.Visibility == "private") {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
		}
		n, err := templateUsesCount(req.Context(), tx, pc.TenantID, row.ID)
		if err != nil {
			return err
		}
		row.Uses = n
		out = row
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": out})
}

type templateCreateInput struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Category    string          `json:"category"`
	Icon        string          `json:"icon"`
	Tags        []string        `json:"tags"`
	Definition  json.RawMessage `json:"definition"`
	Visibility  string          `json:"visibility"`
}

func (r *Router) createTemplate(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !r.tenantReadOK(w, pc, "knowledge:write") {
		return
	}
	var in templateCreateInput
	if err := decodeRequiredJSONBody(req.Body, templateMutationBodyMaxBytes, &in); err != nil {
		writeTemplateMutationBodyErr(w, pc, err)
		return
	}
	name, description, category, icon, tags, err := normalizeTemplateMeta(in.Name, in.Description, in.Category, in.Icon, in.Tags)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	vis, ok := normalizeTemplateVisibility(in.Visibility)
	if !ok {
		domain.WriteError(w, pc.RequestID, templateValidationErr("visibility must be org or private"))
		return
	}
	_, defJSON, err := normalizeTemplateDefinition(in.Definition)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	me := pc.EffectiveUserID()
	var out templateView
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		if err := workflowtpl.EnsureActiveNameAvailable(req.Context(), tx, pc.TenantID, name, uuid.Nil); err != nil {
			return err
		}
		var id uuid.UUID
		var createdAt, updatedAt time.Time
		if err := tx.QueryRow(req.Context(), `
			INSERT INTO workflow_templates (tenant_id, owner_id, name, description, category, icon, tags, definition, visibility)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9)
			RETURNING id, created_at, updated_at
		`, pc.TenantID, me, name, description, category, icon, tags, defJSON, vis).Scan(&id, &createdAt, &updatedAt); err != nil {
			return workflowtpl.MapActiveNameConflict(err, name)
		}
		out = templateViewFromDefinitionRow(id, name, description, category, icon, tags, defJSON, vis, "active",
			me.String(), "", createdAt, updatedAt, me.String())
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusCreated, map[string]any{"data": out})
}

type templatePatchInput struct {
	Name        *string         `json:"name"`
	Description *string         `json:"description"`
	Category    *string         `json:"category"`
	Icon        *string         `json:"icon"`
	Tags        *[]string       `json:"tags"`
	Definition  json.RawMessage `json:"definition"`
	Visibility  *string         `json:"visibility"`
	Status      *string         `json:"status"`
}

func (r *Router) updateTemplate(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !r.tenantReadOK(w, pc, "knowledge:write") {
		return
	}
	id := strings.TrimSpace(req.PathValue("id"))
	if builtinTemplateByID(id) != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "built-in templates are read-only", nil))
		return
	}
	tid, err := uuid.Parse(id)
	if err != nil {
		domain.WriteError(w, pc.RequestID, templateValidationErr("template id must be a uuid"))
		return
	}
	var in templatePatchInput
	if err := decodeRequiredJSONBody(req.Body, templateMutationBodyMaxBytes, &in); err != nil {
		writeTemplateMutationBodyErr(w, pc, err)
		return
	}
	if in.Definition != nil && len(bytes.TrimSpace(in.Definition)) == 0 {
		in.Definition = nil
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	me := pc.EffectiveUserID()
	isAdmin := templateIsAdmin(pc)
	var out templateView
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		row, err := scanTemplateRow(tx.QueryRow(req.Context(), `
			SELECT `+templateSelectColumns+`
			WHERE t.tenant_id = $1 AND t.id = $2
		`, pc.TenantID, tid), me.String())
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
		}
		if err != nil {
			return err
		}
		canManage := row.IsOwner || isAdmin
		if !canManage {
			if row.Visibility == "private" || row.Status != "active" {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
			}
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the owner or an admin can update this template", nil)
		}
		name, description, category, icon := row.Name, row.Description, row.Category, row.Icon
		if in.Name != nil {
			name = *in.Name
		}
		if in.Description != nil {
			description = *in.Description
		}
		if in.Category != nil {
			category = *in.Category
		}
		if in.Icon != nil {
			icon = *in.Icon
		}
		tags := row.Tags
		if in.Tags != nil {
			tags = *in.Tags
		}
		name, description, category, icon, tags, err = normalizeTemplateMeta(name, description, category, icon, tags)
		if err != nil {
			return err
		}
		vis, status := row.Visibility, row.Status
		if in.Visibility != nil {
			v, ok := normalizeTemplateVisibility(*in.Visibility)
			if !ok {
				return templateValidationErr("visibility must be org or private")
			}
			vis = v
		}
		if in.Status != nil {
			s := strings.ToLower(strings.TrimSpace(*in.Status))
			if s != "active" && s != "disabled" {
				return templateValidationErr("status must be active or disabled")
			}
			status = s
		}
		def := row.Definition
		defJSON, err := json.Marshal(def)
		if err != nil {
			return err
		}
		if in.Definition != nil {
			normDef, normJSON, err := normalizeTemplateDefinition(in.Definition)
			if err != nil {
				return err
			}
			def, defJSON = normDef, normJSON
		}
		if status == "active" {
			if err := workflowtpl.EnsureActiveNameAvailable(req.Context(), tx, pc.TenantID, name, tid); err != nil {
				return err
			}
		}
		var updatedAt time.Time
		if err := tx.QueryRow(req.Context(), `
			UPDATE workflow_templates
			SET name = $3, description = $4, category = $5, icon = $6, tags = $7, definition = $8::jsonb,
			    visibility = $9, status = $10, updated_at = NOW()
			WHERE tenant_id = $1 AND id = $2
			RETURNING updated_at
		`, pc.TenantID, tid, name, description, category, icon, tags, defJSON, vis, status).Scan(&updatedAt); err != nil {
			return workflowtpl.MapActiveNameConflict(err, name)
		}
		n, err := templateUsesCount(req.Context(), tx, pc.TenantID, tid.String())
		if err != nil {
			return err
		}
		createdAt := updatedAt
		if row.CreatedAt != nil {
			createdAt = *row.CreatedAt
		}
		out = templateViewFromDefinitionRow(tid, name, description, category, icon, tags, defJSON, vis, status,
			row.OwnerID, row.OwnerName, createdAt, updatedAt, me.String())
		out.Uses = n
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": out})
}

// deleteTemplate soft-disables a custom template (owner or admin only).
func (r *Router) deleteTemplate(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !r.tenantReadOK(w, pc, "knowledge:write") {
		return
	}
	id := strings.TrimSpace(req.PathValue("id"))
	if builtinTemplateByID(id) != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "built-in templates are read-only", nil))
		return
	}
	tid, err := uuid.Parse(id)
	if err != nil {
		domain.WriteError(w, pc.RequestID, templateValidationErr("template id must be a uuid"))
		return
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	me := pc.EffectiveUserID()
	isAdmin := templateIsAdmin(pc)
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		var ownerID, visibility string
		err := tx.QueryRow(req.Context(), `
			SELECT COALESCE(owner_id::text, ''), visibility FROM workflow_templates WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, tid).Scan(&ownerID, &visibility)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
		}
		if err != nil {
			return err
		}
		canManage := ownerID != "" && strings.EqualFold(ownerID, me.String()) || isAdmin
		if !canManage {
			if visibility == "private" {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
			}
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the owner or an admin can disable this template", nil)
		}
		_, err = tx.Exec(req.Context(), `
			UPDATE workflow_templates SET status = 'disabled', updated_at = NOW() WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, tid)
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "id": tid.String(), "status": "disabled"})
}

type templateApplyInput struct {
	Variables      map[string]string `json:"variables"`
	ConversationID string            `json:"conversation_id"`
}

// applyTemplate renders a template with caller-supplied variables and records a usage row.
func (r *Router) applyTemplate(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	id := strings.TrimSpace(req.PathValue("id"))
	var in templateApplyInput
	if err := decodeOptionalJSONBody(req.Body, templateApplyBodyMaxBytes, &in); err != nil {
		var appErr *domain.AppError
		if errors.As(err, &appErr) && appErr.HTTPStatus == http.StatusRequestEntityTooLarge {
			domain.WriteError(w, pc.RequestID, err)
		} else {
			domain.WriteError(w, pc.RequestID, templateValidationErr("invalid JSON"))
		}
		return
	}
	vars, err := normalizeTemplateVars(in.Variables)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	builtin := builtinTemplateByID(id)
	var tid uuid.UUID
	if builtin != nil {
		if missing := missingTemplateVariables(builtin.Definition, vars); len(missing) > 0 {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "missing template variables", map[string]any{"missing_variables": missing}))
			return
		}
	} else {
		parsed, err := uuid.Parse(id)
		if err != nil {
			domain.WriteError(w, pc.RequestID, templateValidationErr("template id must be a builtin key or uuid"))
			return
		}
		tid = parsed
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	me := pc.EffectiveUserID()
	isAdmin := templateIsAdmin(pc)

	var (
		view      templateView
		rendered  templateRendered
		convID    *uuid.UUID
		useID     uuid.UUID
		usedAt    time.Time
		usesTotal int64
		varsJSON  []byte
	)
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		if builtin != nil {
			view = *builtin
		} else {
			row, err := scanTemplateRow(tx.QueryRow(req.Context(), `
				SELECT `+templateSelectColumns+`
				WHERE t.tenant_id = $1 AND t.id = $2
			`, pc.TenantID, tid), me.String())
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
			}
			if err != nil {
				return err
			}
			canManage := row.IsOwner || isAdmin
			if row.Status != "active" || (row.Visibility == "private" && !canManage) {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
			}
			view = row
		}
		missing := missingTemplateVariables(view.Definition, vars)
		if len(missing) > 0 {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "missing template variables", map[string]any{"missing_variables": missing})
		}
		rendered = renderTemplateDefinition(view.Definition, vars)
		cid, err := templateValidateConversation(req.Context(), tx, pc, in.ConversationID)
		if err != nil {
			return err
		}
		convID = cid
		varsJSON, err = json.Marshal(vars)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(req.Context(), `
			INSERT INTO workflow_template_uses (tenant_id, template_id, used_by, conversation_id, variables)
			VALUES ($1, $2, $3, $4, $5::jsonb)
			RETURNING id, created_at
		`, pc.TenantID, view.ID, me, convID, varsJSON).Scan(&useID, &usedAt); err != nil {
			return err
		}
		n, err := templateUsesCount(req.Context(), tx, pc.TenantID, view.ID)
		if err != nil {
			return err
		}
		usesTotal = n
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	payload := map[string]any{
		"use_id":      useID.String(),
		"template_id": view.ID,
		"kind":        view.Kind,
		"title":       view.Name,
		"rendered":    rendered,
		"variables":   vars,
		"uses":        usesTotal,
		"used_at":     usedAt,
	}
	if convID != nil {
		payload["conversation_id"] = convID.String()
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": payload})
}

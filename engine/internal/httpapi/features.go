package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// Conversation workbench feature flags (see docs/design/2026-12-23-orca-design-constraints.md).
const (
	FeatureConvTasks        = "conv_tasks"
	FeatureConvSearch       = "conv_search"
	FeatureConvSSE          = "conv_sse"
	FeatureConvRename       = "conv_rename"
	FeatureConvDelete       = "conv_delete"
	FeatureConvMentionGuard = "conv_mention_guard"
)

var featureFlagNames = []string{
	FeatureConvTasks,
	FeatureConvSearch,
	FeatureConvSSE,
	FeatureConvRename,
	FeatureConvDelete,
	FeatureConvMentionGuard,
}

func knownFeature(name string) bool {
	for _, n := range featureFlagNames {
		if n == name {
			return true
		}
	}
	return false
}

// featureOn reports the process-level snapshot (used by legacy unit tests).
// A nil Features map means "all enabled".
func (r *Router) featureOn(name string) bool {
	if r.svc.Features == nil {
		return true
	}
	return r.svc.Features[name]
}

// resolvedFeatures returns the effective flag set for a principal:
// process snapshot < tenant override < user override.
func (r *Router) resolvedFeatures(ctx context.Context, pc *domain.PrincipalContext) map[string]bool {
	out := make(map[string]bool, len(featureFlagNames))
	for _, name := range featureFlagNames {
		out[name] = r.featureOn(name)
	}
	if pc == nil || r.svc.AppPool == nil {
		return out
	}
	err := r.svc.AppPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT feature, enabled
			FROM feature_flag_overrides
			WHERE tenant_id = $1
			  AND ((subject_type = 'tenant' AND subject_id = $1) OR (subject_type = 'user' AND subject_id = $2))
			ORDER BY CASE WHEN subject_type = 'tenant' THEN 0 ELSE 1 END
		`, pc.TenantID, pc.EffectiveUserID())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			var enabled bool
			if err := rows.Scan(&name, &enabled); err != nil {
				return err
			}
			if knownFeature(name) {
				out[name] = enabled
			}
		}
		return rows.Err()
	})
	if err != nil {
		slog.Warn("feature override lookup failed; using snapshot", "error", err)
	}
	return out
}

func (r *Router) featureOnFor(ctx context.Context, pc *domain.PrincipalContext, name string) bool {
	if pc == nil || r.svc.AppPool == nil {
		return r.featureOn(name)
	}
	return r.resolvedFeatures(ctx, pc)[name]
}

// requireFeature writes a 404 and returns false when the feature is disabled.
func (r *Router) requireFeature(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext, name string) bool {
	if r.featureOnFor(req.Context(), pc, name) {
		return true
	}
	domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "feature disabled: "+name, nil))
	return false
}

// listFeatures exposes the effective feature flags for the calling principal.
func (r *Router) listFeatures(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": r.resolvedFeatures(req.Context(), pc)})
}

// putFeatureOverride upserts a tenant- or user-level flag override (admin scope only).
// Body: {"enabled": bool, "subject_type": "tenant"|"user", "subject_id": "<uuid>"}.
// For tenant scope, subject_id defaults to the caller's tenant.
func (r *Router) putFeatureOverride(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	name := strings.TrimSpace(req.PathValue("name"))
	if !knownFeature(name) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "unknown feature: "+name, nil))
		return
	}
	if !pc.HasScope("admin") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "admin scope required", nil))
		return
	}
	var in struct {
		Enabled     *bool  `json:"enabled"`
		SubjectType string `json:"subject_type"`
		SubjectID   string `json:"subject_id"`
	}
	if err := decodeOptionalJSONBody(req.Body, featureOverrideBodyMaxBytes, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if in.Enabled == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "enabled (bool) is required", nil))
		return
	}
	subjectType := strings.ToLower(strings.TrimSpace(in.SubjectType))
	if subjectType == "" {
		subjectType = "tenant"
	}
	if subjectType != "tenant" && subjectType != "user" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "subject_type must be tenant or user", nil))
		return
	}
	subjectID := pc.TenantID
	if subjectType == "user" {
		parsed, err := uuid.Parse(strings.TrimSpace(in.SubjectID))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "subject_id (uuid) is required for user scope", nil))
			return
		}
		subjectID = parsed
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(req.Context(), `
			INSERT INTO feature_flag_overrides (tenant_id, subject_type, subject_id, feature, enabled, updated_by, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, NOW())
			ON CONFLICT (tenant_id, subject_type, subject_id, feature)
			DO UPDATE SET enabled = EXCLUDED.enabled, updated_by = EXCLUDED.updated_by, updated_at = NOW()
		`, pc.TenantID, subjectType, subjectID, name, *in.Enabled, pc.EffectiveUserID())
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"feature": name, "enabled": *in.Enabled, "subject_type": subjectType, "subject_id": subjectID.String(),
	}})
}

// deleteFeatureOverride removes an override so the flag falls back to the next level.
func (r *Router) deleteFeatureOverride(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	name := strings.TrimSpace(req.PathValue("name"))
	if !knownFeature(name) {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "unknown feature: "+name, nil))
		return
	}
	if !pc.HasScope("admin") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "admin scope required", nil))
		return
	}
	q := req.URL.Query()
	subjectType := strings.ToLower(strings.TrimSpace(q.Get("subject_type")))
	if subjectType == "" {
		subjectType = "tenant"
	}
	if subjectType != "tenant" && subjectType != "user" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "subject_type must be tenant or user", nil))
		return
	}
	subjectID := pc.TenantID
	if subjectType == "user" {
		raw := strings.TrimSpace(q.Get("subject_id"))
		if raw == "" {
			raw = pc.EffectiveUserID().String()
		}
		parsed, err := uuid.Parse(raw)
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "subject_id (uuid) is invalid", nil))
			return
		}
		subjectID = parsed
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(req.Context(), `
			DELETE FROM feature_flag_overrides
			WHERE tenant_id = $1 AND subject_type = $2 AND subject_id = $3 AND feature = $4
		`, pc.TenantID, subjectType, subjectID, name)
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"feature": name, "deleted": true, "subject_type": subjectType, "subject_id": subjectID.String(),
	}})
}

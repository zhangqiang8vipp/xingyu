package httpapi

import (
	"net/http"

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

// featureOn reports whether a feature is enabled. A nil Features map means
// "all enabled" so legacy callers and tests keep the full behaviour.
func (r *Router) featureOn(name string) bool {
	if r.svc.Features == nil {
		return true
	}
	return r.svc.Features[name]
}

// requireFeature writes a 404 and returns false when the feature is disabled.
// Disabled features behave as if the route did not exist, keeping old clients
// on the pre-feature protocol without deleting any data.
func (r *Router) requireFeature(w http.ResponseWriter, pc *domain.PrincipalContext, name string) bool {
	if r.featureOn(name) {
		return true
	}
	domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "feature disabled: "+name, nil))
	return false
}

// listFeatures exposes the server's effective feature-flag snapshot to
// authenticated clients so UIs can hide disabled affordances.
func (r *Router) listFeatures(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	flags := make(map[string]bool, len(featureFlagNames))
	for _, name := range featureFlagNames {
		flags[name] = r.featureOn(name)
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": flags})
}

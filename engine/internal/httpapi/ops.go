package httpapi

import (
	"net/http"

	"github.com/xingyu/engine/internal/domain"
)

// getOpsMetrics returns a JSON snapshot of in-process observability counters: matched route
// templates with bucket-estimated P50/P95 latency, status class counts and error rates, plus
// MCP/SSE/WS gauges and DB pool stats. Admin scope only: the counters are process-wide and
// not tenant-scoped, so exposing them to ordinary members would leak cross-tenant load shape.
func (r *Router) getOpsMetrics(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !pc.HasScope("admin") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "admin scope required", nil))
		return
	}
	m := r.metrics
	if m == nil {
		m = NewMetrics()
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": m.Snapshot(r.svc.AppPool)})
}

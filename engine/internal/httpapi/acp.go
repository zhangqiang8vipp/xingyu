package httpapi

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/xingyu/engine/internal/domain"
)

const acpRequestMaxBytes = 256 << 10

// handleACP implements POST /api/v1/acp: JSON-RPC 2.0 Agent Client Protocol bridge.
// It reuses the operator's auth/tenant principal; sessions map 1:1 to conversations and
// prompts materialize as normal dispatch task cards claimed by XINGYU workers.
func (r *Router) handleACP(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.requireFeature(w, req, pc, FeatureConvTasks) {
		return
	}
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return
	}
	if r.svc.MCP == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "mcp server unavailable", nil))
		return
	}
	raw, err := io.ReadAll(io.LimitReader(req.Body, acpRequestMaxBytes+1))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid request body", nil))
		return
	}
	if len(raw) > acpRequestMaxBytes {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusRequestEntityTooLarge, domain.ErrBadRequest, "request body too large", nil))
		return
	}
	status, payload := r.svc.MCP.HandleACPRPC(req.Context(), pc, json.RawMessage(raw))
	if payload == nil {
		w.WriteHeader(status)
		return
	}
	domain.WriteJSON(w, status, payload)
}

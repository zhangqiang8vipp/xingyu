package httpapi

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/memory"
)

const (
	memoryRecallDefaultLimit = 20
	memoryRecallMaxLimit     = 30

	documentVersionsDefaultLimit = 50
	documentVersionsMaxLimit     = 50
)

// listMemories implements GET /api/v1/memories. limit is validated strictly (1..30, default 20)
// before the service is touched, mirroring MCP memory_recall; previously the handler passed a
// fixed 50 which the service silently rewrote to 20, so callers could neither ask for more nor
// for fewer. scope_type, scope_id and epistemic_filter are forwarded like the MCP tool arguments.
func (r *Router) listMemories(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	in, err := parseMemoryRecallQuery(req.URL.Query())
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	mems, err := r.svc.Memory.Recall(req.Context(), pc, in)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"memories": mems})
}

// parseMemoryRecallQuery maps GET /api/v1/memories query values onto memory.RecallInput,
// validating limit strictly before any service call. scope_id, when given, must be a valid UUID.
func parseMemoryRecallQuery(q url.Values) (memory.RecallInput, error) {
	limit, err := parseBoundedLimit(q.Get("limit"), memoryRecallDefaultLimit, memoryRecallMaxLimit)
	if err != nil {
		return memory.RecallInput{}, err
	}
	var scopeID *uuid.UUID
	if raw := strings.TrimSpace(q.Get("scope_id")); raw != "" {
		id, perr := uuid.Parse(raw)
		if perr != nil {
			return memory.RecallInput{}, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "scope_id must be a valid uuid", nil)
		}
		scopeID = &id
	}
	return memory.RecallInput{
		Query:           q.Get("q"),
		ScopeType:       strings.TrimSpace(q.Get("scope_type")),
		ScopeID:         scopeID,
		EpistemicFilter: strings.TrimSpace(q.Get("epistemic_filter")),
		Limit:           limit,
	}, nil
}

// listDocumentVersions implements GET /api/v1/documents/{id}/versions. limit is validated
// strictly (1..50, default 50) instead of being hard-coded, mirroring the 1..50 bound that
// document_get(mode=history) / document_history enforce; out-of-range values used to be accepted
// and silently reset to 20 by doc.Service.ListHistory.
func (r *Router) listDocumentVersions(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	id, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
		return
	}
	limit, err := parseBoundedLimit(req.URL.Query().Get("limit"), documentVersionsDefaultLimit, documentVersionsMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	hist, err := r.svc.Doc.ListHistory(req.Context(), pc, id, limit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"versions": hist})
}

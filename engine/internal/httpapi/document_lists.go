package httpapi

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

const (
	spaceDocumentsDefaultLimit = 50
	spaceDocumentsMaxLimit     = 100

	documentProposalsDefaultLimit = 50
	documentProposalsMaxLimit     = 50

	documentConflictsDefaultLimit = 50
	documentConflictsMaxLimit     = 50
)

// listSpaceDocuments implements GET /api/v1/spaces/{id}/documents. limit is validated strictly
// (1..100, default 50) before the service is touched; the handler used to pass a fixed 50 and
// doc.Service.ListBySpace silently rewrote out-of-range values.
func (r *Router) listSpaceDocuments(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	id, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid space id", nil))
		return
	}
	limit, err := parseBoundedLimit(req.URL.Query().Get("limit"), spaceDocumentsDefaultLimit, spaceDocumentsMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	docs, err := r.svc.Doc.ListBySpace(req.Context(), pc, id, limit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"documents": docs})
}

// listDocumentProposals implements GET /api/v1/documents/{id}/proposals. limit is validated
// strictly (1..50, default 50, matching doc.Service.ListProposals' upper bound and MCP
// proposal_list) instead of the query being hard-coded to 50.
func (r *Router) listDocumentProposals(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	id, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
		return
	}
	limit, err := parseBoundedLimit(req.URL.Query().Get("limit"), documentProposalsDefaultLimit, documentProposalsMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	props, err := r.svc.Doc.ListProposals(req.Context(), pc, id, limit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"proposals": props})
}

// listDocumentConflicts implements GET /api/v1/documents/{id}/conflicts. limit is validated
// strictly (1..50, default 50, matching doc.Service.ListConflicts' upper bound and MCP
// conflict_list).
func (r *Router) listDocumentConflicts(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	id, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
		return
	}
	limit, err := parseBoundedLimit(req.URL.Query().Get("limit"), documentConflictsDefaultLimit, documentConflictsMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	list, err := r.svc.Doc.ListConflicts(req.Context(), pc, id, limit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"conflicts": list})
}

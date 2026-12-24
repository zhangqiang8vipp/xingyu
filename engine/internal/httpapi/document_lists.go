package httpapi

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/doc"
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
// doc.Service.ListBySpace silently rewrote out-of-range values. Documents are returned newest
// first (updated_at DESC, id DESC) with a keyset cursor: pass the previous next_cursor back
// as cursor for the next older page; malformed cursors are rejected with 400 before the DB.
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
	var listCursor *doc.DocumentListCursor
	if rawCursor := strings.TrimSpace(req.URL.Query().Get("cursor")); rawCursor != "" {
		c, ok := doc.DecodeDocumentListCursor(rawCursor)
		if !ok {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil))
			return
		}
		listCursor = &c
	}
	docs, hasMore, err := r.svc.Doc.ListPage(req.Context(), pc, []uuid.UUID{id}, limit, listCursor)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	nextCursor := ""
	if hasMore && len(docs) > 0 {
		last := docs[len(docs)-1]
		nextCursor = doc.EncodeDocumentListCursor(last.UpdatedAt, last.ID)
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"documents": docs, "limit": limit, "has_more": hasMore, "next_cursor": nextCursor,
	})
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

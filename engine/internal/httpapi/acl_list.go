package httpapi

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/domain"
)

// listSpaceACL pages GET /api/v1/spaces/{id}/acl ordered by
// (created_at DESC, id DESC) using the shared time/id cursor. Query validation
// runs before any database access; the service still requires space admin
// authorization before querying. Response: {grants, total, has_more, next_cursor}.
func (r *Router) listSpaceACL(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	id, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid space id", nil))
		return
	}
	limit, cursor, err := parseTimeIDListQuery(req.URL.Query(), auth.ACLGrantListDefaultLimit, auth.ACLGrantListMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.Auth == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	opts := auth.ACLGrantListOptions{Limit: limit}
	if cursor != nil {
		opts.BeforeAt = cursor.at
		opts.BeforeID = cursor.id
	}
	page, err := r.svc.Auth.ListResourceACLPage(req.Context(), pc, "space", id, opts)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	nextCursor := ""
	if page.HasMore && len(page.Grants) > 0 {
		last := page.Grants[len(page.Grants)-1]
		nextCursor = encodeTimeIDCursor(timeIDCursor{at: last.CreatedAt, id: last.ID})
	}
	domain.WriteJSON(w, http.StatusOK, keysetListResponse("grants", page.Grants, page.Total, page.HasMore, nextCursor))
}

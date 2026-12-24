package httpapi

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/pub"
	"github.com/xingyu/engine/internal/registry"
)

// timeIDCursorMaxBytes bounds the opaque cursor shared by list endpoints whose
// keyset position is simply (created_at, id): base64url("v1|<unix_nano>|<uuid>").
const timeIDCursorMaxBytes = 256

// timeIDCursor is the keyset position of the last row returned in a page.
type timeIDCursor struct {
	at time.Time
	id uuid.UUID
}

// encodeTimeIDCursor formats a keyset position as base64url("v1|<unix_nano>|<uuid>").
func encodeTimeIDCursor(c timeIDCursor) string {
	raw := "v1|" + strconv.FormatInt(c.at.UTC().UnixNano(), 10) + "|" + c.id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// decodeTimeIDCursor parses a cursor produced by encodeTimeIDCursor. Any
// malformed, oversized, wrong-version or incomplete value reports ok=false so
// callers reject it with 400 invalid cursor. Epoch-0 nanosecond positions are
// accepted.
func decodeTimeIDCursor(raw string) (timeIDCursor, bool) {
	var out timeIDCursor
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > timeIDCursorMaxBytes {
		return out, false
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return out, false
	}
	rest, ok := strings.CutPrefix(string(b), "v1|")
	if !ok {
		return out, false
	}
	nanoPart, idPart, ok := strings.Cut(rest, "|")
	if !ok || nanoPart == "" || idPart == "" || strings.Contains(idPart, "|") {
		return out, false
	}
	nano, err := strconv.ParseInt(nanoPart, 10, 64)
	if err != nil || nano < 0 {
		return out, false
	}
	id, err := uuid.Parse(idPart)
	if err != nil || id == uuid.Nil {
		return out, false
	}
	out.at = time.Unix(0, nano).UTC()
	out.id = id
	return out, true
}

// parseTimeIDListQuery parses limit (default def, 1..max; invalid or
// out-of-range values are a 400) and the optional keyset cursor (invalid cursor
// is a 400). limit is validated before cursor.
func parseTimeIDListQuery(q url.Values, def, max int) (int, *timeIDCursor, error) {
	limit, err := parseBoundedLimit(q.Get("limit"), def, max)
	if err != nil {
		return 0, nil, err
	}
	if raw := strings.TrimSpace(q.Get("cursor")); raw != "" {
		c, ok := decodeTimeIDCursor(raw)
		if !ok {
			return 0, nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil)
		}
		return limit, &c, nil
	}
	return limit, nil, nil
}

// keysetListResponse shapes a keyset page into the JSON body shared by the
// paginated list endpoints: the rows under key, plus total/has_more/next_cursor.
func keysetListResponse(key string, items any, total int64, hasMore bool, nextCursor string) map[string]any {
	if !hasMore || nextCursor == "" {
		nextCursor = ""
	}
	return map[string]any{
		key:           items,
		"total":       total,
		"has_more":    hasMore,
		"next_cursor": nextCursor,
	}
}

// listSites pages GET /api/v1/sites ordered by (created_at ASC, id ASC). Query
// validation runs before any database access so malformed limit/cursor values
// never reach Postgres.
func (r *Router) listSites(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	limit, cursor, err := parseTimeIDListQuery(req.URL.Query(), pub.SiteListDefaultLimit, pub.SiteListMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.AppPool == nil || r.svc.Pub == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	opts := pub.SiteListOptions{Limit: limit}
	if cursor != nil {
		opts.AfterAt = cursor.at
		opts.AfterID = cursor.id
	}
	page, err := r.svc.Pub.ListSitesPage(req.Context(), pc, opts)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	nextCursor := ""
	if page.HasMore && len(page.Sites) > 0 {
		last := page.Sites[len(page.Sites)-1]
		nextCursor = encodeTimeIDCursor(timeIDCursor{at: last.CreatedAt, id: last.ID})
	}
	domain.WriteJSON(w, http.StatusOK, keysetListResponse("sites", page.Sites, page.Total, page.HasMore, nextCursor))
}

// listRegistryComponents pages GET /api/v1/registry/components ordered by
// (created_at DESC, id DESC). Query validation runs before any database access.
func (r *Router) listRegistryComponents(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	limit, cursor, err := parseTimeIDListQuery(req.URL.Query(), registry.ComponentListDefaultLimit, registry.ComponentListMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.AppPool == nil || r.svc.Registry == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	opts := registry.ComponentListOptions{Limit: limit}
	if cursor != nil {
		opts.BeforeAt = cursor.at
		opts.BeforeID = cursor.id
	}
	page, err := r.svc.Registry.ListComponentsPage(req.Context(), pc, opts)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	nextCursor := ""
	if page.HasMore && len(page.Components) > 0 {
		last := page.Components[len(page.Components)-1]
		nextCursor = encodeTimeIDCursor(timeIDCursor{at: last.CreatedAt, id: last.ID})
	}
	domain.WriteJSON(w, http.StatusOK, keysetListResponse("components", page.Components, page.Total, page.HasMore, nextCursor))
}

// listPATs pages GET /api/v1/pats ordered by (created_at DESC, id DESC). Query
// validation runs before any database access.
func (r *Router) listPATs(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	limit, cursor, err := parseTimeIDListQuery(req.URL.Query(), auth.PATListDefaultLimit, auth.PATListMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.Auth == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	opts := auth.PATListOptions{Limit: limit}
	if cursor != nil {
		opts.BeforeAt = cursor.at
		opts.BeforeID = cursor.id
	}
	page, err := r.svc.Auth.ListPATsPage(req.Context(), pc, opts)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	nextCursor := ""
	if page.HasMore && len(page.PATs) > 0 {
		last := page.PATs[len(page.PATs)-1]
		nextCursor = encodeTimeIDCursor(timeIDCursor{at: last.CreatedAt, id: last.ID})
	}
	domain.WriteJSON(w, http.StatusOK, keysetListResponse("pats", page.PATs, page.Total, page.HasMore, nextCursor))
}

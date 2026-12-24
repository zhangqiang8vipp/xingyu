package httpapi

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/registry"
)

// GET /api/v1/templates used to load every registry template in the caller's
// tenant into one array, each row carrying its full content_markdown. It now
// shares the keyset pagination contract of the other list endpoints: callers
// pass limit (default 50, max 200) and page through with the opaque
// next_cursor returned alongside has_more. Rows are ordered by
// (created_at DESC, id DESC) so templates created in the same transaction stay
// stably ordered.
const (
	registryTemplateListDefaultLimit = registry.TemplateListDefaultLimit
	registryTemplateListMaxLimit     = registry.TemplateListMaxLimit
	// registryTemplateListCursorMaxBytes bounds the opaque cursor before base64
	// decoding. A legitimate cursor is base64url("v1|<unix_nano>|<uuid>").
	registryTemplateListCursorMaxBytes = 256
)

// registryTemplateListCursor is the keyset position of the last row returned in a page.
type registryTemplateListCursor struct {
	createdAt time.Time
	id        uuid.UUID
}

// encodeRegistryTemplateListCursor formats the keyset position as
// base64url("v1|<unix_nano>|<uuid>").
func encodeRegistryTemplateListCursor(c registryTemplateListCursor) string {
	raw := "v1|" + strconv.FormatInt(c.createdAt.UTC().UnixNano(), 10) + "|" + c.id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// decodeRegistryTemplateListCursor parses a cursor produced by
// encodeRegistryTemplateListCursor. Any malformed, oversized, wrong-version or
// incomplete value reports ok=false so callers reject it with 400 invalid cursor.
func decodeRegistryTemplateListCursor(raw string) (registryTemplateListCursor, bool) {
	var out registryTemplateListCursor
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > registryTemplateListCursorMaxBytes {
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
	out.createdAt = time.Unix(0, nano).UTC()
	out.id = id
	return out, true
}

// registryTemplateListQuery is the parsed query string of GET /api/v1/templates.
type registryTemplateListQuery struct {
	Limit  int
	Cursor *registryTemplateListCursor
}

// parseRegistryTemplateListQuery parses limit (default 50, 1..200; invalid or
// out-of-range values are a 400) and the opaque keyset cursor (invalid cursor
// is a 400). limit is validated before cursor.
func parseRegistryTemplateListQuery(q url.Values) (registryTemplateListQuery, error) {
	out := registryTemplateListQuery{Limit: registryTemplateListDefaultLimit}
	limit, err := parseBoundedLimit(q.Get("limit"), registryTemplateListDefaultLimit, registryTemplateListMaxLimit)
	if err != nil {
		return out, err
	}
	out.Limit = limit
	if raw := strings.TrimSpace(q.Get("cursor")); raw != "" {
		c, ok := decodeRegistryTemplateListCursor(raw)
		if !ok {
			return out, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil)
		}
		out.Cursor = &c
	}
	return out, nil
}

// registryTemplateListResponse shapes a template page into the JSON body of
// GET /api/v1/templates. An empty page serializes templates as [].
func registryTemplateListResponse(page *registry.TemplatePage, nextCursor string) map[string]any {
	list := page.Templates
	if list == nil {
		list = []registry.Template{}
	}
	if !page.HasMore || len(list) == 0 {
		nextCursor = ""
	}
	return map[string]any{
		"templates":   list,
		"total":       page.Total,
		"has_more":    page.HasMore,
		"next_cursor": nextCursor,
	}
}

// listRegistryTemplates pages the tenant's registry templates ordered by
// (created_at DESC, id DESC). Query validation runs before any database access
// so malformed limit/cursor values never reach Postgres.
func (r *Router) listRegistryTemplates(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	q, err := parseRegistryTemplateListQuery(req.URL.Query())
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.AppPool == nil || r.svc.Registry == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	opts := registry.TemplateListOptions{Limit: q.Limit}
	if q.Cursor != nil {
		opts.BeforeAt = q.Cursor.createdAt
		opts.BeforeID = q.Cursor.id
	}
	page, err := r.svc.Registry.ListTemplatesPage(req.Context(), pc, opts)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	nextCursor := ""
	if page.HasMore && len(page.Templates) > 0 {
		last := page.Templates[len(page.Templates)-1]
		nextCursor = encodeRegistryTemplateListCursor(registryTemplateListCursor{createdAt: last.CreatedAt, id: last.ID})
	}
	domain.WriteJSON(w, http.StatusOK, registryTemplateListResponse(page, nextCursor))
}

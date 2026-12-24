package httpapi

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// GET /api/v1/categories used to load every category in the caller's tenant
// into one array. It now shares the keyset pagination contract of the other
// list endpoints: callers pass limit (default 50, max 200) and page through
// with the opaque next_cursor returned alongside has_more. Rows are ordered by
// (sort_order ASC, created_at ASC, id ASC) so ties on sort_order stay stable.
const (
	categoryListDefaultLimit = 50
	categoryListMaxLimit     = 200
	// categoryListCursorMaxBytes bounds the opaque cursor before base64
	// decoding. A legitimate cursor is
	// base64url("v1|<sort_order>|<unix_nano>|<uuid>").
	categoryListCursorMaxBytes = 256
)

// categoryListCursor is the keyset position of the last row returned in a page.
type categoryListCursor struct {
	sortOrder int
	createdAt time.Time
	id        uuid.UUID
}

// encodeCategoryListCursor formats the keyset position as
// base64url("v1|<sort_order>|<unix_nano>|<uuid>").
func encodeCategoryListCursor(c categoryListCursor) string {
	raw := "v1|" + strconv.Itoa(c.sortOrder) + "|" + strconv.FormatInt(c.createdAt.UTC().UnixNano(), 10) + "|" + c.id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// decodeCategoryListCursor parses a cursor produced by encodeCategoryListCursor.
// Any malformed, oversized, wrong-version or incomplete value reports ok=false
// so callers reject it with 400 invalid cursor. Negative sort_order values are
// legitimate (the column is a signed INT) and are accepted.
func decodeCategoryListCursor(raw string) (categoryListCursor, bool) {
	var out categoryListCursor
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > categoryListCursorMaxBytes {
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
	orderPart, rest, ok := strings.Cut(rest, "|")
	if !ok || orderPart == "" {
		return out, false
	}
	nanoPart, idPart, ok := strings.Cut(rest, "|")
	if !ok || nanoPart == "" || idPart == "" || strings.Contains(idPart, "|") {
		return out, false
	}
	order, err := strconv.Atoi(orderPart)
	if err != nil {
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
	out.sortOrder = order
	out.createdAt = time.Unix(0, nano).UTC()
	out.id = id
	return out, true
}

// categoryListQuery is the parsed query string of GET /api/v1/categories.
type categoryListQuery struct {
	Limit  int
	Cursor *categoryListCursor
}

// parseCategoryListQuery parses limit (default 50, 1..200; invalid or
// out-of-range values are a 400) and the opaque keyset cursor (invalid cursor
// is a 400).
func parseCategoryListQuery(q url.Values) (categoryListQuery, error) {
	out := categoryListQuery{Limit: categoryListDefaultLimit}
	limit, err := parseBoundedLimit(q.Get("limit"), categoryListDefaultLimit, categoryListMaxLimit)
	if err != nil {
		return out, err
	}
	out.Limit = limit
	if raw := strings.TrimSpace(q.Get("cursor")); raw != "" {
		c, ok := decodeCategoryListCursor(raw)
		if !ok {
			return out, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil)
		}
		out.Cursor = &c
	}
	return out, nil
}

// categoryRow is the wire shape of one category. created_at is intentionally
// omitted from JSON (it is older than the keyset pagination and only carried
// internally to build next_cursor).
type categoryRow struct {
	ID          uuid.UUID `json:"id"`
	Slug        string    `json:"slug"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	SortOrder   int       `json:"sort_order"`
}

// categoryListPage is one keyset page of categories.
type categoryListPage struct {
	Categories []categoryRow
	HasMore    bool
	Total      int64
	NextCursor string
}

// categoryListResponse shapes a category page into the JSON body of
// GET /api/v1/categories. An empty page serializes categories as [].
func categoryListResponse(page categoryListPage) map[string]any {
	list := page.Categories
	if list == nil {
		list = []categoryRow{}
	}
	nextCursor := page.NextCursor
	if !page.HasMore || len(list) == 0 {
		nextCursor = ""
	}
	return map[string]any{
		"categories":  list,
		"total":       page.Total,
		"has_more":    page.HasMore,
		"next_cursor": nextCursor,
	}
}

// listCategories pages the tenant's categories ordered by
// (sort_order ASC, created_at ASC, id ASC). Query validation runs before any
// database access so malformed limit/cursor values never reach Postgres.
func (r *Router) listCategories(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	q, err := parseCategoryListQuery(req.URL.Query())
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	hasCursor := q.Cursor != nil
	var curOrder int
	var curCreatedAt time.Time
	var curID uuid.UUID
	if q.Cursor != nil {
		curOrder = q.Cursor.sortOrder
		curCreatedAt = q.Cursor.createdAt
		curID = q.Cursor.id
	}
	page := categoryListPage{Categories: []categoryRow{}}
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		rows, qerr := tx.Query(req.Context(), `
			SELECT id, slug, name, description, sort_order, created_at
			FROM categories
			WHERE (NOT $1::boolean
			       OR sort_order > $2
			       OR (sort_order = $2 AND created_at > $3)
			       OR (sort_order = $2 AND created_at = $3 AND id > $4))
			ORDER BY sort_order ASC, created_at ASC, id ASC
			LIMIT $5
		`, hasCursor, curOrder, curCreatedAt, curID, q.Limit+1)
		if qerr != nil {
			return qerr
		}
		defer rows.Close()
		var last categoryListCursor
		for rows.Next() {
			var (
				row       categoryRow
				createdAt time.Time
			)
			if serr := rows.Scan(&row.ID, &row.Slug, &row.Name, &row.Description, &row.SortOrder, &createdAt); serr != nil {
				return serr
			}
			if len(page.Categories) == q.Limit {
				page.HasMore = true
				break
			}
			page.Categories = append(page.Categories, row)
			last = categoryListCursor{sortOrder: row.SortOrder, createdAt: createdAt, id: row.ID}
		}
		if rerr := rows.Err(); rerr != nil {
			return rerr
		}
		rows.Close()
		if page.HasMore && len(page.Categories) > 0 {
			page.NextCursor = encodeCategoryListCursor(last)
		}
		return tx.QueryRow(req.Context(), `SELECT COUNT(*) FROM categories`).Scan(&page.Total)
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, categoryListResponse(page))
}

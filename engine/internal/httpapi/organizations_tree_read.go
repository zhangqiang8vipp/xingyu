package httpapi

import (
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// The organization tree read endpoints used to load every organization, unit,
// team and member row for the caller's tenant in one response. They now share
// a keyset cursor over (created_at ASC, id ASC), mirroring the human directory
// pagination: callers pass limit (default 50, max 200) and page through with
// the opaque next_cursor returned alongside has_more.
const (
	orgTreeDefaultLimit = 50
	orgTreeMaxLimit     = 200
	// orgTreeCursorMaxBytes bounds the opaque cursor before base64 decoding.
	// A legitimate cursor is base64url("v1|<unix_nano>|<uuid>").
	orgTreeCursorMaxBytes = 256
)

// orgTreeCursor is the keyset position of the last row returned in a page.
// All four lists are ordered by (created_at ASC, id ASC).
type orgTreeCursor struct {
	createdAt time.Time
	id        uuid.UUID
}

// encodeOrgTreeCursor formats the keyset position as
// base64url("v1|<unix_nano>|<uuid>").
func encodeOrgTreeCursor(c orgTreeCursor) string {
	raw := "v1|" + strconv.FormatInt(c.createdAt.UTC().UnixNano(), 10) + "|" + c.id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// decodeOrgTreeCursor parses a cursor produced by encodeOrgTreeCursor. Any
// malformed, oversized, wrong-version or non-v1 value reports ok=false so
// callers reject it with 400 invalid cursor.
func decodeOrgTreeCursor(raw string) (orgTreeCursor, bool) {
	var out orgTreeCursor
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > orgTreeCursorMaxBytes {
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

// parseOrgTreeCursor reads the optional cursor query parameter. It returns
// (nil, nil) when absent and a 400 AppError when malformed.
func parseOrgTreeCursor(raw string) (*orgTreeCursor, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	c, ok := decodeOrgTreeCursor(raw)
	if !ok {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil)
	}
	return &c, nil
}

// orgTreeKeysetArgs flattens an optional cursor into the (has_cursor,
// created_at, id) parameters shared by the keyset predicates.
func orgTreeKeysetArgs(cursor *orgTreeCursor) (has bool, createdAt time.Time, id uuid.UUID) {
	if cursor == nil {
		return false, time.Time{}, uuid.Nil
	}
	return true, cursor.createdAt.UTC(), cursor.id
}

// orgTreePage is one keyset page plus the cursor for the following page.
type orgTreePage[T any] struct {
	items      []T
	hasMore    bool
	nextCursor string
}

// collectOrgTreePage consumes rows from a query that requested limit+1 probe
// rows. The extra row only flips has_more and is never returned; next_cursor
// encodes the last returned row so the next call resumes strictly after it.
func collectOrgTreePage[T any](rows pgx.Rows, limit int, scan func(pgx.Rows) (T, orgTreeCursor, error)) (orgTreePage[T], error) {
	out := make([]T, 0, limit)
	hasMore := false
	var last orgTreeCursor
	for rows.Next() {
		item, pos, err := scan(rows)
		if err != nil {
			return orgTreePage[T]{}, err
		}
		if len(out) == limit {
			hasMore = true
			break
		}
		out = append(out, item)
		last = pos
	}
	if err := rows.Err(); err != nil {
		return orgTreePage[T]{}, err
	}
	page := orgTreePage[T]{items: out, hasMore: hasMore}
	if hasMore && len(out) > 0 {
		page.nextCursor = encodeOrgTreeCursor(last)
	}
	return page, nil
}

// orgTreePathID parses the organization id path value shared by the unit,
// team and member list endpoints.
func orgTreePathID(req *http.Request) (uuid.UUID, error) {
	orgID, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		return uuid.Nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid org id", nil)
	}
	return orgID, nil
}

type orgTreeOrganizationRow struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
}

type orgTreeUnitRow struct {
	ID           uuid.UUID  `json:"id"`
	ParentUnitID *uuid.UUID `json:"parent_unit_id,omitempty"`
	Name         string     `json:"name"`
	Description  string     `json:"description"`
	CreatedAt    time.Time  `json:"-"`
}

type orgTreeTeamRow struct {
	ID          uuid.UUID  `json:"id"`
	UnitID      *uuid.UUID `json:"unit_id,omitempty"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	CreatedAt   time.Time  `json:"-"`
}

type orgTreeMemberRow struct {
	ID          uuid.UUID  `json:"id"`
	UnitID      *uuid.UUID `json:"unit_id,omitempty"`
	TeamID      *uuid.UUID `json:"team_id,omitempty"`
	Email       string     `json:"email"`
	DisplayName string     `json:"display_name"`
	Role        string     `json:"role"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"-"`
}

// listOrganizations pages the tenant's organizations ordered by (created_at, id).
func (r *Router) listOrganizations(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	query := req.URL.Query()
	limit, err := parseBoundedLimit(query.Get("limit"), orgTreeDefaultLimit, orgTreeMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	cursor, err := parseOrgTreeCursor(query.Get("cursor"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	hasCursor, curCreatedAt, curID := orgTreeKeysetArgs(cursor)
	var page orgTreePage[orgTreeOrganizationRow]
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		rows, qerr := tx.Query(req.Context(), `
			SELECT id, name, slug, description, created_at
			FROM organizations
			WHERE (NOT $1::boolean OR created_at > $2 OR (created_at = $2 AND id > $3))
			ORDER BY created_at ASC, id ASC
			LIMIT $4
		`, hasCursor, curCreatedAt, curID, limit+1)
		if qerr != nil {
			return qerr
		}
		defer rows.Close()
		p, perr := collectOrgTreePage(rows, limit, func(rows pgx.Rows) (orgTreeOrganizationRow, orgTreeCursor, error) {
			var o orgTreeOrganizationRow
			if serr := rows.Scan(&o.ID, &o.Name, &o.Slug, &o.Description, &o.CreatedAt); serr != nil {
				return o, orgTreeCursor{}, serr
			}
			return o, orgTreeCursor{createdAt: o.CreatedAt, id: o.ID}, nil
		})
		if perr != nil {
			return perr
		}
		page = p
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"organizations": page.items,
		"has_more":      page.hasMore,
		"next_cursor":   page.nextCursor,
	})
}

// listOrganizationUnits pages an organization's units ordered by (created_at, id).
func (r *Router) listOrganizationUnits(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	orgID, err := orgTreePathID(req)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	query := req.URL.Query()
	limit, err := parseBoundedLimit(query.Get("limit"), orgTreeDefaultLimit, orgTreeMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	cursor, err := parseOrgTreeCursor(query.Get("cursor"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	hasCursor, curCreatedAt, curID := orgTreeKeysetArgs(cursor)
	var page orgTreePage[orgTreeUnitRow]
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		rows, qerr := tx.Query(req.Context(), `
			SELECT id, parent_unit_id, name, description, created_at
			FROM organization_units
			WHERE organization_id = $1
			  AND (NOT $2::boolean OR created_at > $3 OR (created_at = $3 AND id > $4))
			ORDER BY created_at ASC, id ASC
			LIMIT $5
		`, orgID, hasCursor, curCreatedAt, curID, limit+1)
		if qerr != nil {
			return qerr
		}
		defer rows.Close()
		p, perr := collectOrgTreePage(rows, limit, func(rows pgx.Rows) (orgTreeUnitRow, orgTreeCursor, error) {
			var u orgTreeUnitRow
			if serr := rows.Scan(&u.ID, &u.ParentUnitID, &u.Name, &u.Description, &u.CreatedAt); serr != nil {
				return u, orgTreeCursor{}, serr
			}
			return u, orgTreeCursor{createdAt: u.CreatedAt, id: u.ID}, nil
		})
		if perr != nil {
			return perr
		}
		page = p
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"units":       page.items,
		"has_more":    page.hasMore,
		"next_cursor": page.nextCursor,
	})
}

// listOrganizationTeams pages an organization's teams ordered by (created_at, id).
func (r *Router) listOrganizationTeams(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	orgID, err := orgTreePathID(req)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	query := req.URL.Query()
	limit, err := parseBoundedLimit(query.Get("limit"), orgTreeDefaultLimit, orgTreeMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	cursor, err := parseOrgTreeCursor(query.Get("cursor"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	hasCursor, curCreatedAt, curID := orgTreeKeysetArgs(cursor)
	var page orgTreePage[orgTreeTeamRow]
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		rows, qerr := tx.Query(req.Context(), `
			SELECT id, unit_id, name, description, created_at
			FROM organization_teams
			WHERE organization_id = $1
			  AND (NOT $2::boolean OR created_at > $3 OR (created_at = $3 AND id > $4))
			ORDER BY created_at ASC, id ASC
			LIMIT $5
		`, orgID, hasCursor, curCreatedAt, curID, limit+1)
		if qerr != nil {
			return qerr
		}
		defer rows.Close()
		p, perr := collectOrgTreePage(rows, limit, func(rows pgx.Rows) (orgTreeTeamRow, orgTreeCursor, error) {
			var t orgTreeTeamRow
			if serr := rows.Scan(&t.ID, &t.UnitID, &t.Name, &t.Description, &t.CreatedAt); serr != nil {
				return t, orgTreeCursor{}, serr
			}
			return t, orgTreeCursor{createdAt: t.CreatedAt, id: t.ID}, nil
		})
		if perr != nil {
			return perr
		}
		page = p
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"teams":       page.items,
		"has_more":    page.hasMore,
		"next_cursor": page.nextCursor,
	})
}

// listOrganizationMembers pages an organization's members ordered by (created_at, id).
func (r *Router) listOrganizationMembers(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	orgID, err := orgTreePathID(req)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	query := req.URL.Query()
	limit, err := parseBoundedLimit(query.Get("limit"), orgTreeDefaultLimit, orgTreeMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	cursor, err := parseOrgTreeCursor(query.Get("cursor"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	hasCursor, curCreatedAt, curID := orgTreeKeysetArgs(cursor)
	var page orgTreePage[orgTreeMemberRow]
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		rows, qerr := tx.Query(req.Context(), `
			SELECT id, unit_id, team_id, email, display_name, role, status, created_at
			FROM organization_members
			WHERE organization_id = $1
			  AND (NOT $2::boolean OR created_at > $3 OR (created_at = $3 AND id > $4))
			ORDER BY created_at ASC, id ASC
			LIMIT $5
		`, orgID, hasCursor, curCreatedAt, curID, limit+1)
		if qerr != nil {
			return qerr
		}
		defer rows.Close()
		p, perr := collectOrgTreePage(rows, limit, func(rows pgx.Rows) (orgTreeMemberRow, orgTreeCursor, error) {
			var m orgTreeMemberRow
			if serr := rows.Scan(&m.ID, &m.UnitID, &m.TeamID, &m.Email, &m.DisplayName, &m.Role, &m.Status, &m.CreatedAt); serr != nil {
				return m, orgTreeCursor{}, serr
			}
			return m, orgTreeCursor{createdAt: m.CreatedAt, id: m.ID}, nil
		})
		if perr != nil {
			return perr
		}
		page = p
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"members":     page.items,
		"has_more":    page.hasMore,
		"next_cursor": page.nextCursor,
	})
}

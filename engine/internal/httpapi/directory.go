package httpapi

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

type directoryHuman struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	Handle      string    `json:"handle"`
	Email       string    `json:"email"`
}

const (
	humanDirectoryDefaultLimit = 20
	// humanDirectoryMaxLimit matches the directory overview cap and desktop's
	// `/directory/humans?limit=200` request, which previously failed with 400.
	humanDirectoryMaxLimit = 200
)

// humanDirectoryPattern builds the escaped ILIKE pattern used by the human
// directory search; an empty q yields an empty pattern (no filter).
func humanDirectoryPattern(q string) string {
	if q == "" {
		return ""
	}
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
	return "%" + escaped + "%"
}

// directoryCursorMaxBytes bounds the opaque human directory cursor. A legitimate
// cursor is base64url("v1|<me>|<prio>|<display_name>|<uuid>"); longer values are
// rejected before base64 decoding with 400 invalid cursor.
const directoryCursorMaxBytes = 1024

// humanDirectoryCursor is the keyset position of the last human row returned in
// a page. The human directory is ordered by (is_me DESC, prio ASC,
// display_name ASC, id ASC); is_me is the caller's own row floated to the top.
type humanDirectoryCursor struct {
	isMe bool
	prio int
	name string
	id   uuid.UUID
}

// encodeHumanDirectoryCursor formats the keyset position as
// base64url("v1|<0|1>|<prio>|<display_name>|<uuid>"). The display name is kept
// verbatim (it may contain "|" ); the trailing uuid never does, so decoding
// splits the final segment from the right.
func encodeHumanDirectoryCursor(c humanDirectoryCursor) string {
	flag := "0"
	if c.isMe {
		flag = "1"
	}
	raw := "v1|" + flag + "|" + strconv.Itoa(c.prio) + "|" + c.name + "|" + c.id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// decodeHumanDirectoryCursor parses a cursor produced by
// encodeHumanDirectoryCursor. Any malformed, oversized, out-of-range or
// non-v1 value reports ok=false so callers reject it with 400 invalid cursor.
func decodeHumanDirectoryCursor(raw string) (humanDirectoryCursor, bool) {
	var out humanDirectoryCursor
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > directoryCursorMaxBytes {
		return out, false
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return out, false
	}
	text := string(b)
	rest, ok := strings.CutPrefix(text, "v1|")
	if !ok {
		return out, false
	}
	flag, rest, ok := strings.Cut(rest, "|")
	if !ok || (flag != "0" && flag != "1") {
		return out, false
	}
	prioPart, rest, ok := strings.Cut(rest, "|")
	if !ok {
		return out, false
	}
	prio, err := strconv.Atoi(prioPart)
	if err != nil || prio < 1 || prio > 3 {
		return out, false
	}
	sep := strings.LastIndex(rest, "|")
	if sep < 0 {
		return out, false
	}
	id, err := uuid.Parse(rest[sep+1:])
	if err != nil || id == uuid.Nil {
		return out, false
	}
	out.isMe = flag == "1"
	out.prio = prio
	out.name = rest[:sep]
	out.id = id
	return out, true
}

// parseHumanDirectoryCursor reads the optional cursor query parameter. It
// returns (nil, nil) when absent and a 400 AppError when malformed.
func parseHumanDirectoryCursor(raw string) (*humanDirectoryCursor, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	c, ok := decodeHumanDirectoryCursor(raw)
	if !ok {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil)
	}
	return &c, nil
}

// listHumanDirectory returns human accounts that belong to the caller's tenant,
// so group owners/admins can pick someone to add to a conversation by name,
// handle, or email instead of knowing their principal UUID. Results are ordered
// (self first, then credential/ACL/organization priority, display name, id) and
// paged with an opaque keyset cursor passed back from next_cursor.
func (r *Router) listHumanDirectory(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	q, qerr := trimBoundedQuery(req.URL.Query().Get("q"))
	if qerr != nil {
		domain.WriteError(w, pc.RequestID, qerr)
		return
	}
	limit, err := parseBoundedLimit(req.URL.Query().Get("limit"), humanDirectoryDefaultLimit, humanDirectoryMaxLimit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	cursor, err := parseHumanDirectoryCursor(req.URL.Query().Get("cursor"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.AdminPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	page, err := r.queryHumanDirectory(req.Context(), pc, humanDirectoryPattern(q), limit, cursor)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"data":        page.humans,
		"total":       len(page.humans),
		"has_more":    page.hasMore,
		"next_cursor": page.nextCursor,
	})
}

// tenantHumansCTE deduplicates every human account visible inside a tenant:
// credential holders (highest priority), direct ACL grantees and organization
// members matched by email (lowest priority).
const tenantHumansCTE = `
	WITH tenant_humans AS (
		SELECT c.principal_id, 1 AS prio
		FROM principal_credentials c
		WHERE c.tenant_id = $1 AND c.revoked_at IS NULL AND c.principal_id IS NOT NULL
		UNION ALL
		SELECT g.subject_id, 2
		FROM acl_grants g
		WHERE g.tenant_id = $1 AND g.subject_type = 'user' AND g.subject_id IS NOT NULL
		  AND g.effect = 'allow' AND g.grant_status = 'active' AND g.revoked_at IS NULL
		  AND (g.expires_at IS NULL OR g.expires_at > NOW())
		UNION ALL
		SELECT p2.id, 3
		FROM organization_members om
		JOIN organizations o ON o.id = om.organization_id
		JOIN principals p2 ON LOWER(p2.email) = LOWER(om.email) AND p2.principal_type = 'user'
		WHERE o.tenant_id = $1 AND om.status = 'active'
	), dedup AS (
		SELECT principal_id, MIN(prio) AS prio FROM tenant_humans GROUP BY principal_id
	)`

// humanDirectoryPage is one page of the human directory plus the keyset
// cursor for the next page (empty when hasMore is false).
type humanDirectoryPage struct {
	humans     []directoryHuman
	hasMore    bool
	nextCursor string
}

// queryHumanDirectory fetches up to limit rows plus one probe row so callers
// can report has_more without a second COUNT query. The returned slice never
// contains the probe row. Rows are ordered (is_me DESC, prio ASC, display_name
// ASC, id ASC); passing the cursor of the last row returned skips everything up
// to and including that row, so deep pages stay keyset-only.
func (r *Router) queryHumanDirectory(ctx context.Context, pc *domain.PrincipalContext, pattern string, limit int, cursor *humanDirectoryCursor) (humanDirectoryPage, error) {
	hasCursor := cursor != nil
	var curIsMe bool
	var curPrio int
	var curName string
	curID := uuid.Nil
	if cursor != nil {
		curIsMe, curPrio, curName, curID = cursor.isMe, cursor.prio, cursor.name, cursor.id
	}
	rows, err := r.svc.AdminPool.Query(ctx, tenantHumansCTE+`
		SELECT p.id, p.display_name, COALESCE(p.handle, ''), COALESCE(p.email, ''), d.prio, (p.id = $3)
		FROM dedup d
		JOIN principals p ON p.id = d.principal_id
		WHERE p.principal_type = 'user' AND p.status = 'active'
		  AND ($2 = '' OR p.display_name ILIKE $2 ESCAPE '\' OR COALESCE(p.handle, '') ILIKE $2 ESCAPE '\' OR COALESCE(p.email, '') ILIKE $2 ESCAPE '\')
		  AND (
		    NOT $5::boolean
		    OR ((p.id = $3) = FALSE AND $6::boolean)
		    OR ((p.id = $3) = $6::boolean AND (
		      d.prio > $7
		      OR (d.prio = $7 AND (
		        p.display_name > $8
		        OR (p.display_name = $8 AND p.id > $9)
		      ))
		    ))
		  )
		ORDER BY (p.id = $3) DESC, d.prio ASC, p.display_name ASC, p.id ASC
		LIMIT $4
	`, pc.TenantID, pattern, pc.EffectiveUserID(), limit+1, hasCursor, curIsMe, curPrio, curName, curID)
	if err != nil {
		return humanDirectoryPage{}, err
	}
	defer rows.Close()
	out := make([]directoryHuman, 0, limit)
	hasMore := false
	var last humanDirectoryCursor
	for rows.Next() {
		var h directoryHuman
		var prio int
		var isMe bool
		if err := rows.Scan(&h.ID, &h.DisplayName, &h.Handle, &h.Email, &prio, &isMe); err != nil {
			return humanDirectoryPage{}, err
		}
		if len(out) == limit {
			hasMore = true
			break
		}
		out = append(out, h)
		last = humanDirectoryCursor{isMe: isMe, prio: prio, name: h.DisplayName, id: h.ID}
	}
	if err := rows.Err(); err != nil {
		return humanDirectoryPage{}, err
	}
	page := humanDirectoryPage{humans: out, hasMore: hasMore}
	if hasMore && len(out) > 0 {
		page.nextCursor = encodeHumanDirectoryCursor(last)
	}
	return page, nil
}

// findHumanDirectoryTarget resolves one tenant human by exact principal id,
// handle or email directly in SQL, so friend requests never depend on the
// first N rows of the directory listing.
func (r *Router) findHumanDirectoryTarget(ctx context.Context, pc *domain.PrincipalContext, principalID, handle, email string) (*directoryHuman, error) {
	row := r.svc.AdminPool.QueryRow(ctx, tenantHumansCTE+`
		SELECT p.id, p.display_name, COALESCE(p.handle, ''), COALESCE(p.email, '')
		FROM dedup d
		JOIN principals p ON p.id = d.principal_id
		WHERE p.principal_type = 'user' AND p.status = 'active'
		  AND ($2 = '' OR p.id::text = $2)
		  AND ($3 = '' OR LOWER(COALESCE(p.handle, '')) = $3)
		  AND ($4 = '' OR LOWER(COALESCE(p.email, '')) = $4)
		ORDER BY d.prio ASC, p.display_name ASC
		LIMIT 1
	`, pc.TenantID, principalID, handle, email)
	var h directoryHuman
	if err := row.Scan(&h.ID, &h.DisplayName, &h.Handle, &h.Email); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &h, nil
}

// contactTarget is the normalized identity used to add a human contact.
type contactTarget struct {
	PrincipalID string // canonical lowercase uuid, or empty
	Handle      string // lowercase, leading "@" stripped
	Email       string // lowercase
}

func (t contactTarget) empty() bool {
	return t.PrincipalID == "" && t.Handle == "" && t.Email == ""
}

// parseContactTarget validates and normalizes the principal_id / handle /
// email selectors accepted by POST /api/v1/contacts/requests before any
// database access.
func parseContactTarget(principalID, handle, email string) (contactTarget, error) {
	var out contactTarget
	if raw := strings.TrimSpace(principalID); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			return out, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "principal_id must be a uuid", nil)
		}
		out.PrincipalID = id.String()
	}
	if raw := strings.TrimSpace(handle); raw != "" {
		raw = strings.ToLower(strings.TrimPrefix(raw, "@"))
		if len(raw) > 128 {
			return out, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "handle must be at most 128 bytes", nil)
		}
		for _, r := range raw {
			if r <= 0x20 || r == 0x7f {
				return out, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "handle must not contain whitespace or control characters", nil)
			}
		}
		out.Handle = raw
	}
	if raw := strings.TrimSpace(email); raw != "" {
		raw = strings.ToLower(raw)
		if len(raw) > 254 {
			return out, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "email must be at most 254 bytes", nil)
		}
		for _, r := range raw {
			if r <= 0x20 || r == 0x7f {
				return out, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "email must not contain whitespace or control characters", nil)
			}
		}
		out.Email = raw
	}
	return out, nil
}

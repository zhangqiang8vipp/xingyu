package httpapi

import (
	"context"
	"errors"
	"net/http"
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

// listHumanDirectory returns human accounts that belong to the caller's tenant,
// so group owners/admins can pick someone to add to a conversation by name,
// handle, or email instead of knowing their principal UUID.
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
	if r.svc.AdminPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	out, hasMore, err := r.queryHumanDirectory(req.Context(), pc, humanDirectoryPattern(q), limit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"data":     out,
		"total":    len(out),
		"has_more": hasMore,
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

// queryHumanDirectory fetches up to limit rows plus one probe row so callers
// can report has_more without a second COUNT query. The returned slice never
// contains the probe row.
func (r *Router) queryHumanDirectory(ctx context.Context, pc *domain.PrincipalContext, pattern string, limit int) ([]directoryHuman, bool, error) {
	rows, err := r.svc.AdminPool.Query(ctx, tenantHumansCTE+`
		SELECT p.id, p.display_name, COALESCE(p.handle, ''), COALESCE(p.email, '')
		FROM dedup d
		JOIN principals p ON p.id = d.principal_id
		WHERE p.principal_type = 'user' AND p.status = 'active'
		  AND ($2 = '' OR p.display_name ILIKE $2 ESCAPE '\' OR COALESCE(p.handle, '') ILIKE $2 ESCAPE '\' OR COALESCE(p.email, '') ILIKE $2 ESCAPE '\')
		ORDER BY (p.id = $3) DESC, d.prio ASC, p.display_name ASC
		LIMIT $4
	`, pc.TenantID, pattern, pc.EffectiveUserID(), limit+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := make([]directoryHuman, 0, limit)
	hasMore := false
	for rows.Next() {
		var h directoryHuman
		if err := rows.Scan(&h.ID, &h.DisplayName, &h.Handle, &h.Email); err != nil {
			return nil, false, err
		}
		if len(out) == limit {
			hasMore = true
			break
		}
		out = append(out, h)
	}
	return out, hasMore, rows.Err()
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

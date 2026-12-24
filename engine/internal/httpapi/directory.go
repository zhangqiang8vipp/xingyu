package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

type directoryHuman struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	Handle      string    `json:"handle"`
	Email       string    `json:"email"`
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
	limit, err := parseBoundedLimit(req.URL.Query().Get("limit"), 20, 50)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.AdminPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	pattern := ""
	if q != "" {
		escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
		pattern = "%" + escaped + "%"
	}
	out, err := r.queryHumanDirectory(req.Context(), pc, pattern, limit)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"data":  out,
		"total": len(out),
	})
}

func (r *Router) queryHumanDirectory(ctx context.Context, pc *domain.PrincipalContext, pattern string, limit int) ([]directoryHuman, error) {
	rows, err := r.svc.AdminPool.Query(ctx, `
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
		)
		SELECT p.id, p.display_name, COALESCE(p.handle, ''), COALESCE(p.email, '')
		FROM dedup d
		JOIN principals p ON p.id = d.principal_id
		WHERE p.principal_type = 'user' AND p.status = 'active'
		  AND ($2 = '' OR p.display_name ILIKE $2 ESCAPE '\' OR COALESCE(p.handle, '') ILIKE $2 ESCAPE '\' OR COALESCE(p.email, '') ILIKE $2 ESCAPE '\')
		ORDER BY (p.id = $3) DESC, d.prio ASC, p.display_name ASC
		LIMIT $4
	`, pc.TenantID, pattern, pc.EffectiveUserID(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]directoryHuman, 0)
	for rows.Next() {
		var h directoryHuman
		if err := rows.Scan(&h.ID, &h.DisplayName, &h.Handle, &h.Email); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

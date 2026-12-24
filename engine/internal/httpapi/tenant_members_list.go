package httpapi

import (
	"context"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/domain"
)

const (
	// tenantMemberListDefaultLimit and tenantMemberListMaxLimit bound
	// GET /api/v1/tenant/members; the list is keyset-paged instead of returning
	// every principal connected to the tenant in one response.
	tenantMemberListDefaultLimit = 50
	tenantMemberListMaxLimit     = 200
	// tenantMemberCursorMaxBytes bounds the opaque member list cursor. A
	// legitimate cursor is base64url("v1|<role_rank>|<lower(display_name)>|<uuid>");
	// longer values are rejected with 400 invalid cursor before decoding.
	tenantMemberCursorMaxBytes = 1024
)

// tenantMemberCursor is the keyset position of the last member row returned in
// a page. Rows are ordered (role_rank DESC, lower(display_name) ASC, id ASC);
// role_rank follows auth.TenantRoleRank (owner 4, admin 3, member 2, readonly 1,
// anything else 0).
type tenantMemberCursor struct {
	rank int
	name string
	id   uuid.UUID
}

// encodeTenantMemberCursor formats the keyset position as
// base64url("v1|<rank>|<lower(display_name)>|<uuid>"). The name is kept verbatim
// (it may contain "|"); the trailing uuid never does, so decoding splits the
// final segment from the right.
func encodeTenantMemberCursor(c tenantMemberCursor) string {
	raw := "v1|" + strconv.Itoa(c.rank) + "|" + c.name + "|" + c.id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// decodeTenantMemberCursor parses a cursor produced by
// encodeTenantMemberCursor. Any malformed, oversized, out-of-range or non-v1
// value reports ok=false so callers reject it with 400 invalid cursor.
func decodeTenantMemberCursor(raw string) (tenantMemberCursor, bool) {
	var out tenantMemberCursor
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > tenantMemberCursorMaxBytes {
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
	rankPart, rest, ok := strings.Cut(rest, "|")
	if !ok {
		return out, false
	}
	rank, err := strconv.Atoi(rankPart)
	if err != nil || rank < 0 || rank > 4 {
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
	name := rest[:sep]
	if len(name) > 512 {
		return out, false
	}
	out.rank = rank
	out.name = name
	out.id = id
	return out, true
}

// parseTenantMemberListCursor reads the optional cursor query parameter. It
// returns (nil, nil) when absent and a 400 AppError when malformed.
func parseTenantMemberListCursor(raw string) (*tenantMemberCursor, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	c, ok := decodeTenantMemberCursor(raw)
	if !ok {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil)
	}
	return &c, nil
}

// tenantMemberSearchPattern builds the escaped ILIKE pattern for the q filter;
// an empty q yields an empty pattern (no filter).
func tenantMemberSearchPattern(q string) string {
	if q == "" {
		return ""
	}
	return "%" + escapeLikePattern(q) + "%"
}

// tenantMemberPage is one page of tenant members plus the keyset cursor for the
// next page (empty when hasMore is false).
type tenantMemberPage struct {
	views      []tenantMemberView
	hasMore    bool
	nextCursor string
}

// queryTenantMembers returns one keyset page of tenant members matching pattern
// plus the total number of matching members. It fetches limit+1 rows as a probe
// so has_more is reported without a second page query. Rows are ordered
// (role_rank DESC, lower(display_name) ASC, id ASC); passing the cursor of the
// last returned row skips everything up to and including it, so deep pages stay
// keyset-only.
func (r *Router) queryTenantMembers(ctx context.Context, tenantID uuid.UUID, pattern string, limit int, cursor *tenantMemberCursor) (tenantMemberPage, int, error) {
	var total int
	if err := r.svc.AdminPool.QueryRow(ctx, tenantMemberListSQL+`
		SELECT COUNT(*) FROM visible
	`, tenantID, pattern).Scan(&total); err != nil {
		return tenantMemberPage{}, 0, err
	}
	hasCursor := cursor != nil
	curRank := 0
	curName := ""
	curID := uuid.Nil
	if cursor != nil {
		curRank, curName, curID = cursor.rank, cursor.name, cursor.id
	}
	rows, err := r.svc.AdminPool.Query(ctx, tenantMemberListSQL+`
		SELECT id, display_name, email, handle, base_role, override_role, override_status, created_at, updated_at
		FROM visible
		WHERE (
			NOT $3::boolean
			OR role_rank < $4
			OR (role_rank = $4 AND LOWER(display_name) > $5)
			OR (role_rank = $4 AND LOWER(display_name) = $5 AND id > $6)
		)
		ORDER BY role_rank DESC, LOWER(display_name) ASC, id ASC
		LIMIT $7
	`, tenantID, pattern, hasCursor, curRank, curName, curID, limit+1)
	if err != nil {
		return tenantMemberPage{}, 0, err
	}
	defer rows.Close()
	out := make([]tenantMemberView, 0, limit)
	hasMore := false
	var last tenantMemberCursor
	for rows.Next() {
		var (
			v                                tenantMemberView
			baseRole, overrideRole, ovStatus string
			createdAt, updatedAt             *time.Time
		)
		if err := rows.Scan(&v.PrincipalID, &v.DisplayName, &v.Email, &v.Handle, &baseRole, &overrideRole, &ovStatus, &createdAt, &updatedAt); err != nil {
			return tenantMemberPage{}, 0, err
		}
		if len(out) == limit {
			hasMore = true
			break
		}
		role, status := applyTenantMemberOverride(baseRole, overrideRole, ovStatus)
		v.Role = role
		v.BaseRole = auth.NormalizeTenantRole(baseRole)
		v.Override = strings.TrimSpace(overrideRole) != ""
		v.Status = status
		v.Scopes = tenantMemberViewScopes(role, status)
		if v.Override {
			v.CreatedAt = createdAt
			v.UpdatedAt = updatedAt
		}
		out = append(out, v)
		last = tenantMemberCursor{rank: auth.TenantRoleRank(role), name: strings.ToLower(v.DisplayName), id: v.PrincipalID}
	}
	if err := rows.Err(); err != nil {
		return tenantMemberPage{}, 0, err
	}
	page := tenantMemberPage{views: out, hasMore: hasMore}
	if hasMore && len(out) > 0 {
		page.nextCursor = encodeTenantMemberCursor(last)
	}
	return page, total, nil
}

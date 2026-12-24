package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/security"
)

type LoginResult struct {
	SessionToken string    `json:"session_token"`
	CSRFToken    string    `json:"csrf_token"`
	PrincipalID  uuid.UUID `json:"principal_id"`
	TenantID     uuid.UUID `json:"tenant_id"`
	Email        string    `json:"email"`
	Handle       string    `json:"handle"`
	DisplayName  string    `json:"display_name"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// LoginPassword authenticates a human user with Argon2id and creates a revocable auth_sessions record.
func (s *Service) LoginPassword(ctx context.Context, email, password, userAgent, ip string) (*LoginResult, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || password == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "email and password are required", nil)
	}
	if len(email) > authEmailMaxBytes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "email must be at most 254 bytes", nil)
	}
	if len(password) > authPasswordMaxBytes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "password must be at most 1024 bytes", nil)
	}
	var principalID, tenantID uuid.UUID
	var handle, displayName, secretHash, status string
	err := s.adminPool.QueryRow(ctx, `
		SELECT p.id,
		       COALESCE(c.tenant_id, (SELECT g.tenant_id FROM acl_grants g WHERE g.subject_id = p.id AND g.grant_status = 'active' ORDER BY g.created_at ASC LIMIT 1)),
		       COALESCE(p.handle, ''), p.display_name, c.secret_hash, p.status
		FROM principals p
		JOIN principal_credentials c ON c.principal_id = p.id
		WHERE p.email = $1 AND c.credential_type = 'password' AND c.revoked_at IS NULL
		LIMIT 1
	`, email).Scan(&principalID, &tenantID, &handle, &displayName, &secretHash, &status)
	if errors.Is(err, pgx.ErrNoRows) || !security.VerifyPassword(password, secretHash) {
		return nil, domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "invalid email or password", nil)
	}
	if err != nil {
		return nil, err
	}
	if status != "active" {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "account is disabled", nil)
	}

	rawSess := "xy_sess_" + domain.RandomHex(24)
	csrf := domain.RandomHex(16)
	exp := time.Now().UTC().Add(7 * 24 * time.Hour)
	_, err = s.adminPool.Exec(ctx, `
		INSERT INTO auth_sessions (id, principal_id, tenant_id, session_hash, csrf_token_hash, user_agent, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, domain.NewID(), principalID, tenantID, security.SHA256Hex(rawSess), security.SHA256Hex(csrf), userAgent, exp)
	if err != nil {
		return nil, err
	}
	return &LoginResult{
		SessionToken: rawSess,
		CSRFToken:    csrf,
		PrincipalID:  principalID,
		TenantID:     tenantID,
		Email:        email,
		Handle:       handle,
		DisplayName:  displayName,
		ExpiresAt:    exp,
	}, nil
}

const (
	sessionCacheTTL     = 15 * time.Second
	sessionTouchMinGap  = 60 * time.Second
	sessionCacheMaxSize = 2048
)

func buildUserPrincipalContext(tenantID, principalID uuid.UUID, role string) *domain.PrincipalContext {
	role = sessionRoleFor(role)
	return &domain.PrincipalContext{
		TenantID:     tenantID,
		ActorID:      principalID,
		ActorType:    "user",
		ToolProfiles: ToolProfilesForTenantRole(role),
		AuthMethod:   "session",
		TenantRole:   role,
		Scopes:       ScopesForTenantRole(role),
	}
}

// AuthenticateSession validates a session token (Bearer or Cookie) and returns PrincipalContext.
// Uses a bounded 15s in-memory cache (keyed by SHA-256 hash, evicted immediately on logout) and throttled
// async last_seen_at writes so parallel Studio requests never contend on auth_sessions row locks.
func (s *Service) AuthenticateSession(ctx context.Context, sessionToken string) (*domain.PrincipalContext, error) {
	sessionToken = strings.TrimSpace(sessionToken)
	if sessionToken == "" || len(sessionToken) > authTokenMaxBytes {
		return nil, domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "session invalid or expired", nil)
	}
	hash := security.SHA256Hex(sessionToken)
	now := time.Now()

	if s.sessCache != nil {
		s.sessMu.RLock()
		entry, ok := s.sessCache[hash]
		s.sessMu.RUnlock()
		if ok && now.Before(entry.expiresAt) {
			return buildUserPrincipalContext(entry.tenantID, entry.principalID, entry.role), nil
		}
	}

	var principalID, tenantID uuid.UUID
	var status string
	var authEpoch int64
	err := s.adminPool.QueryRow(ctx, `
		SELECT s.principal_id, s.tenant_id, p.status, p.authorization_epoch
		FROM auth_sessions s
		JOIN principals p ON p.id = s.principal_id
		WHERE s.session_hash = $1 AND s.revoked_at IS NULL AND s.expires_at > NOW()
	`, hash).Scan(&principalID, &tenantID, &status, &authEpoch)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "session invalid or expired", nil)
	}
	if err != nil {
		return nil, err
	}
	if status != "active" {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "account is disabled", nil)
	}

	// Effective tenant role decides the session's scopes (fail-closed: unknown -> readonly).
	resolvedRole, err := s.ResolveTenantRole(ctx, tenantID, principalID)
	if err != nil {
		return nil, err
	}
	if resolvedRole == TenantRoleSuspended {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "membership is suspended in this tenant", nil)
	}
	role := sessionRoleFor(resolvedRole)

	shouldTouch := true
	s.sessMu.Lock()
	if s.sessCache == nil {
		s.sessCache = make(map[string]cachedSession)
	}
	if prev, ok := s.sessCache[hash]; ok && now.Sub(prev.lastTouch) < sessionTouchMinGap {
		shouldTouch = false
	}
	if len(s.sessCache) >= sessionCacheMaxSize {
		for k, v := range s.sessCache {
			if !now.Before(v.expiresAt) {
				delete(s.sessCache, k)
			}
		}
		if len(s.sessCache) >= sessionCacheMaxSize {
			s.sessCache = make(map[string]cachedSession)
		}
	}
	lastTouch := now
	if !shouldTouch {
		lastTouch = s.sessCache[hash].lastTouch
	}
	s.sessCache[hash] = cachedSession{
		tenantID:    tenantID,
		principalID: principalID,
		role:        role,
		expiresAt:   now.Add(sessionCacheTTL),
		lastTouch:   lastTouch,
	}
	s.sessMu.Unlock()

	if shouldTouch {
		go func(h string) {
			tctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, _ = s.adminPool.Exec(tctx, `UPDATE auth_sessions SET last_seen_at = NOW() WHERE session_hash = $1`, h)
		}(hash)
	}
	return buildUserPrincipalContext(tenantID, principalID, role), nil
}

// LogoutSession revokes a human session token and immediately evicts it from RAM cache.
func (s *Service) LogoutSession(ctx context.Context, sessionToken string) error {
	hash := security.SHA256Hex(sessionToken)
	s.sessMu.Lock()
	delete(s.sessCache, hash)
	s.sessMu.Unlock()
	_, err := s.adminPool.Exec(ctx, `
		UPDATE auth_sessions SET revoked_at = NOW() WHERE session_hash = $1 AND revoked_at IS NULL
	`, hash)
	return err
}

// ResetPassword 原子消费一次性重置码并注销账户旧会话。
func (s *Service) ResetPassword(ctx context.Context, token, password string) error {
	token = strings.TrimSpace(token)
	// Admin-issued reset tokens must be long random strings; reject trivially guessable 6-digit codes.
	if len(token) < 16 || len(token) > 512 {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "重置码无效或已过期", nil)
	}
	if len(password) > authPasswordMaxBytes {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "password must be at most 1024 bytes", nil)
	}
	tx, err := s.adminPool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var pid uuid.UUID
	err = tx.QueryRow(ctx, "UPDATE password_reset_tokens SET used_at=NOW() WHERE token_hash=$1 AND used_at IS NULL AND expires_at>NOW() RETURNING principal_id", security.SHA256Hex(token)).Scan(&pid)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "重置码无效或已过期", nil)
	}
	if err != nil {
		return err
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, "UPDATE principal_credentials SET secret_hash=$2 WHERE principal_id=$1 AND credential_type='password' AND revoked_at IS NULL", pid, hash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.NewError(http.StatusConflict, domain.ErrConflict, "密码记录不可用", nil)
	}
	if _, err = tx.Exec(ctx, "UPDATE auth_sessions SET revoked_at=NOW() WHERE principal_id=$1 AND revoked_at IS NULL", pid); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	for k, v := range s.sessCache {
		if v.principalID == pid {
			delete(s.sessCache, k)
		}
	}
	return nil
}

type PATSummary struct {
	ID           uuid.UUID  `json:"id"`
	Label        string     `json:"label"`
	Scopes       []string   `json:"scopes"`
	ToolProfiles []string   `json:"tool_profiles"`
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

const (
	// PATListDefaultLimit and PATListMaxLimit bound GET /api/v1/pats.
	PATListDefaultLimit = 50
	PATListMaxLimit     = 200
)

// PATListOptions selects one keyset page of active PATs ordered by
// (created_at DESC, id DESC). Limit must be within [1, PATListMaxLimit].
type PATListOptions struct {
	Limit    int
	BeforeAt time.Time
	BeforeID uuid.UUID
}

// PATPage is one keyset page of PATs plus the caller's total for the tenant.
type PATPage struct {
	PATs    []PATSummary
	HasMore bool
	Total   int64
}

// ListPATsPage returns one keyset page of the caller's active PATs in the
// current tenant ordered by (created_at DESC, id DESC) together with the total
// count. ListPATs used to return every PAT at once.
func (s *Service) ListPATsPage(ctx context.Context, pc *domain.PrincipalContext, opts PATListOptions) (*PATPage, error) {
	limit := opts.Limit
	if limit <= 0 || limit > PATListMaxLimit {
		limit = PATListDefaultLimit
	}
	hasBefore := opts.BeforeID != uuid.Nil
	page := &PATPage{PATs: []PATSummary{}}
	const ownerFilter = `principal_id = $1 AND tenant_id = $2 AND credential_type = 'pat' AND revoked_at IS NULL`
	rows, err := s.adminPool.Query(ctx, `
		SELECT id, label, scopes, tool_profiles, last_used_at, expires_at, created_at
		FROM principal_credentials
		WHERE `+ownerFilter+`
		  AND (NOT $3::boolean
		       OR created_at < $4
		       OR (created_at = $4 AND id < $5))
		ORDER BY created_at DESC, id DESC
		LIMIT $6
	`, pc.EffectiveUserID(), pc.TenantID, hasBefore, opts.BeforeAt, opts.BeforeID, limit+1)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p PATSummary
		if err := rows.Scan(&p.ID, &p.Label, &p.Scopes, &p.ToolProfiles, &p.LastUsedAt, &p.ExpiresAt, &p.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		if len(page.PATs) == limit {
			page.HasMore = true
			break
		}
		page.PATs = append(page.PATs, p)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if err := s.adminPool.QueryRow(ctx, `
		SELECT COUNT(*) FROM principal_credentials
		WHERE `+ownerFilter, pc.EffectiveUserID(), pc.TenantID).Scan(&page.Total); err != nil {
		return nil, err
	}
	return page, nil
}

type ACLGrantSummary struct {
	ID           uuid.UUID  `json:"id"`
	SubjectType  string     `json:"subject_type"`
	SubjectID    *uuid.UUID `json:"subject_id,omitempty"`
	ResourceType string     `json:"resource_type"`
	ResourceID   uuid.UUID  `json:"resource_id"`
	Role         string     `json:"role"`
	Effect       string     `json:"effect"`
	GrantSource  string     `json:"grant_source"`
	CreatedAt    time.Time  `json:"created_at"`
}

const (
	// ACLGrantListDefaultLimit and ACLGrantListMaxLimit bound the keyset-paginated
	// ACL grant list (GET /api/v1/spaces/{id}/acl).
	ACLGrantListDefaultLimit = 50
	ACLGrantListMaxLimit     = 200
)

// ACLGrantListOptions selects one keyset page of active ACL grants ordered by
// (created_at DESC, id DESC). Limit must be within [1, ACLGrantListMaxLimit].
type ACLGrantListOptions struct {
	Limit    int
	BeforeAt time.Time
	BeforeID uuid.UUID
}

// ACLGrantPage is one keyset page of ACL grants plus the total count for the resource.
type ACLGrantPage struct {
	Grants  []ACLGrantSummary
	HasMore bool
	Total   int64
}

// ListResourceACLPage returns one keyset page of active ACL grants on a
// resource ordered by (created_at DESC, id DESC). Space ACLs still require
// admin authorization before any query runs. ListResourceACL used to return
// every grant at once; it is now keyset paginated.
func (s *Service) ListResourceACLPage(ctx context.Context, pc *domain.PrincipalContext, resourceType string, resourceID uuid.UUID, opts ACLGrantListOptions) (*ACLGrantPage, error) {
	if resourceType == "space" {
		if _, err := s.AuthorizeSpace(ctx, pc, resourceID, "admin"); err != nil {
			return nil, err
		}
	}
	limit := opts.Limit
	if limit <= 0 || limit > ACLGrantListMaxLimit {
		limit = ACLGrantListDefaultLimit
	}
	hasBefore := opts.BeforeID != uuid.Nil
	page := &ACLGrantPage{Grants: []ACLGrantSummary{}}
	const resourceFilter = `resource_type = $1 AND resource_id = $2 AND grant_status = 'active' AND revoked_at IS NULL`
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, subject_type, subject_id, resource_type, resource_id, role, effect, grant_source, created_at
			FROM acl_grants
			WHERE `+resourceFilter+`
			  AND (NOT $3::boolean
			       OR created_at < $4
			       OR (created_at = $4 AND id < $5))
			ORDER BY created_at DESC, id DESC
			LIMIT $6
		`, resourceType, resourceID, hasBefore, opts.BeforeAt, opts.BeforeID, limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var g ACLGrantSummary
			if err := rows.Scan(&g.ID, &g.SubjectType, &g.SubjectID, &g.ResourceType, &g.ResourceID, &g.Role, &g.Effect, &g.GrantSource, &g.CreatedAt); err != nil {
				return err
			}
			if len(page.Grants) == limit {
				page.HasMore = true
				break
			}
			page.Grants = append(page.Grants, g)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		return tx.QueryRow(ctx, `
			SELECT COUNT(*) FROM acl_grants
			WHERE `+resourceFilter, resourceType, resourceID).Scan(&page.Total)
	})
	if err != nil {
		return nil, err
	}
	return page, nil
}

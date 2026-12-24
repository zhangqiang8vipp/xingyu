package commerce

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// ListSCIMUsers returns RFC 7644 ListResponse of users provisioned in the tenant's workspaces.
func (s *Service) ListSCIMUsers(ctx context.Context, tenantID uuid.UUID, startIndex, count int) (map[string]any, error) {
	if startIndex <= 0 {
		startIndex = 1
	}
	if count <= 0 || count > 100 {
		count = 50
	}
	rows, err := s.adminPool.Query(ctx, `
		SELECT DISTINCT p.id, COALESCE(p.email, ''), p.display_name, p.status
		FROM principals p
		JOIN acl_grants g ON g.subject_id = p.id
		WHERE g.tenant_id = $1 AND p.principal_type = 'user'
		ORDER BY p.id ASC
		LIMIT $2 OFFSET $3
	`, tenantID, count, startIndex-1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	resources := make([]SCIMUser, 0)
	for rows.Next() {
		var id uuid.UUID
		var email, name, status string
		if rows.Scan(&id, &email, &name, &status) == nil {
			resources = append(resources, SCIMUser{
				Schemas:     []string{"urn:ietf:params:scim:schemas:core:2.0:User"},
				ID:          id.String(),
				UserName:    email,
				DisplayName: name,
				Active:      status == "active",
			})
		}
	}
	return map[string]any{
		"schemas":      []string{"urn:ietf:params:scim:api:messages:2.0:ListResponse"},
		"totalResults": len(resources),
		"startIndex":   startIndex,
		"itemsPerPage": len(resources),
		"Resources":    resources,
	}, rows.Err()
}

func (s *Service) GetSCIMUser(ctx context.Context, tenantID, userID uuid.UUID) (*SCIMUser, error) {
	var email, name, status string
	err := s.adminPool.QueryRow(ctx, `
		SELECT COALESCE(p.email, ''), p.display_name, p.status
		FROM principals p
		JOIN acl_grants g ON g.subject_id = p.id
		WHERE g.tenant_id = $1 AND p.id = $2
		LIMIT 1
	`, tenantID, userID).Scan(&email, &name, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "SCIM user not found", nil)
	}
	if err != nil {
		return nil, err
	}
	return &SCIMUser{
		Schemas:     []string{"urn:ietf:params:scim:schemas:core:2.0:User"},
		ID:          userID.String(),
		UserName:    email,
		DisplayName: name,
		Active:      status == "active",
	}, nil
}

// PatchSCIMUser updates displayName and/or active status and bumps authorization_epoch when deactivated.
func (s *Service) PatchSCIMUser(ctx context.Context, tenantID, userID uuid.UUID, displayName *string, active *bool) (*SCIMUser, error) {
	if displayName != nil {
		trimmed := strings.TrimSpace(*displayName)
		if len(trimmed) > scimDisplayNameMaxBytes {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "displayName must be at most 256 bytes", nil)
		}
		displayName = &trimmed
	}
	if _, err := s.GetSCIMUser(ctx, tenantID, userID); err != nil {
		return nil, err
	}
	if displayName != nil && strings.TrimSpace(*displayName) != "" {
		_, _ = s.adminPool.Exec(ctx, `UPDATE principals SET display_name = $2, updated_at = NOW() WHERE id = $1`, userID, strings.TrimSpace(*displayName))
	}
	if active != nil {
		st := "active"
		if !*active {
			st = "disabled"
		}
		_, _ = s.adminPool.Exec(ctx, `
			UPDATE principals SET status = $2, authorization_epoch = authorization_epoch + 1, updated_at = NOW() WHERE id = $1
		`, userID, st)
	}
	return s.GetSCIMUser(ctx, tenantID, userID)
}

// DeleteSCIMUser disables the user, revokes sessions/ACL in the tenant, and bumps authorization_epoch.
func (s *Service) DeleteSCIMUser(ctx context.Context, tenantID, userID uuid.UUID) error {
	if _, err := s.GetSCIMUser(ctx, tenantID, userID); err != nil {
		return err
	}
	tx, err := s.adminPool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	_, _ = tx.Exec(ctx, `UPDATE principals SET status = 'disabled', authorization_epoch = authorization_epoch + 1, updated_at = NOW() WHERE id = $1`, userID)
	_, _ = tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at = NOW() WHERE principal_id = $1 AND tenant_id = $2 AND revoked_at IS NULL`, userID, tenantID)
	_, _ = tx.Exec(ctx, `UPDATE acl_grants SET grant_status = 'revoked', revoked_at = NOW() WHERE subject_id = $1 AND tenant_id = $2 AND revoked_at IS NULL`, userID, tenantID)
	return tx.Commit(ctx)
}

// oidcRedirectURIMaxBytes bounds the optional redirect_uri query value accepted by the SSO login
// redirect before the provider lookup happens.
const oidcRedirectURIMaxBytes = 2048

// BuildOIDCAuthURL generates a PKCE S256 OIDC authorization redirect URL for an SSO provider.
func (s *Service) BuildOIDCAuthURL(ctx context.Context, providerID uuid.UUID, redirectURI string) (map[string]any, error) {
	redirectURI = strings.TrimSpace(redirectURI)
	if len(redirectURI) > oidcRedirectURIMaxBytes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "redirect_uri must be at most 2048 bytes", nil)
	}
	var issuer, clientID, protocol string
	err := s.adminPool.QueryRow(ctx, `
		SELECT protocol, issuer_url, client_id FROM sso_providers WHERE id = $1 AND enabled = TRUE
	`, providerID).Scan(&protocol, &issuer, &clientID)
	if err != nil {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "SSO provider not found or disabled", nil)
	}
	if protocol != "oidc" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "provider is not OIDC", nil)
	}
	verifier := domain.RandomHex(32)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	state := domain.RandomHex(16)

	u := strings.TrimRight(issuer, "/") + "/authorize?" + url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {redirectURI},
		"scope":                 {"openid email profile"},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}.Encode()
	return map[string]any{
		"authorization_url": u,
		"state":             state,
		"code_verifier":     verifier,
	}, nil
}

package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/security"
)

// CIMDDocument represents an OAuth 2.1 Client ID Metadata Document (MCP 2026-07-28).
type CIMDDocument struct {
	ClientID     string   `json:"client_id"`
	ClientName   string   `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
}

// OAuthError is an RFC 6749-style OAuth error that HTTP handlers can render directly.
type OAuthError struct {
	Status      int
	Code        string
	Description string
}

func (e *OAuthError) Error() string { return e.Description }

func newOAuthError(status int, code, description string) *OAuthError {
	return &OAuthError{Status: status, Code: code, Description: description}
}

var (
	publicOAuthScopes  = []string{"knowledge:read", "knowledge:write", "publication:publish", "offline_access"}
	defaultOAuthScopes = []string{"knowledge:read", "knowledge:write"}
	scopeAliases       = map[string]string{
		"xingyu.read":       "knowledge:read",
		"xingyu.draft":      "knowledge:write",
		"xingyu.publish":    "publication:publish",
		"mcp:read":          "knowledge:read",
		"mcp:write":         "knowledge:write",
		"knowledge:propose": "knowledge:read", // legacy read-only fallback; propose requires explicit write grant
	}
	pkceValuePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43,128}$`)
)

// PublicOAuthScopes returns the scopes an OAuth client may request. Admin is never OAuth-grantable.
func PublicOAuthScopes() []string {
	out := make([]string, len(publicOAuthScopes))
	copy(out, publicOAuthScopes)
	return out
}

// DefaultOAuthScopes returns the default consent scope set.
func DefaultOAuthScopes() []string {
	out := make([]string, len(defaultOAuthScopes))
	copy(out, defaultOAuthScopes)
	return out
}

// NormalizeOAuthScopes maps legacy aliases, rejects unknown/admin scopes, and enforces the client allowlist.
func NormalizeOAuthScopes(requested, allowed []string) ([]string, error) {
	allowedSet := make(map[string]bool, len(allowed))
	for _, raw := range allowed {
		for _, part := range strings.Fields(raw) {
			if canonical, ok := canonicalOAuthScope(part); ok {
				allowedSet[canonical] = true
			}
		}
	}
	if len(allowedSet) == 0 {
		for _, s := range publicOAuthScopes {
			allowedSet[s] = true
		}
	}
	if len(requested) == 0 {
		for _, s := range defaultOAuthScopes {
			if allowedSet[s] {
				requested = append(requested, s)
			}
		}
		if len(requested) == 0 {
			return nil, newOAuthError(http.StatusBadRequest, "invalid_scope", "no default scope is allowed for this client")
		}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(requested))
	for _, raw := range requested {
		for _, token := range strings.Fields(raw) {
			canonical, ok := canonicalOAuthScope(token)
			if !ok {
				return nil, newOAuthError(http.StatusBadRequest, "invalid_scope", "unsupported or privileged OAuth scope: "+token)
			}
			if !allowedSet[canonical] {
				return nil, newOAuthError(http.StatusBadRequest, "invalid_scope", "scope not allowed for this client: "+canonical)
			}
			if !seen[canonical] {
				seen[canonical] = true
				out = append(out, canonical)
			}
		}
	}
	if len(out) == 0 {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_scope", "at least one allowed scope is required")
	}
	return out, nil
}

func canonicalOAuthScope(scope string) (string, bool) {
	if mapped, ok := scopeAliases[scope]; ok {
		scope = mapped
	}
	switch scope {
	case "knowledge:read", "knowledge:write", "publication:publish", "offline_access":
		return scope, true
	default:
		return "", false
	}
}

// OAuthProfilesForScopes derives the coarse MCP tool profile set from granted scopes.
// Admin is deliberately never derived from OAuth scopes.
func OAuthProfilesForScopes(scopes []string) []string {
	hasRead, hasWrite, hasPublish := false, false, false
	for _, raw := range scopes {
		for _, token := range strings.Fields(raw) {
			canonical, _ := canonicalOAuthScope(token)
			switch canonical {
			case "knowledge:read":
				hasRead = true
			case "knowledge:write":
				hasWrite = true
			case "publication:publish":
				hasPublish = true
			}
		}
	}
	profiles := make([]string, 0, 3)
	if hasRead || hasWrite || hasPublish {
		profiles = append(profiles, "reader")
	}
	if hasWrite {
		profiles = append(profiles, "writer")
	}
	if hasPublish {
		profiles = append(profiles, "publisher")
	}
	return profiles
}

// ValidateRedirectURI enforces HTTPS, loopback HTTP for native clients, or a safe private-use scheme.
func ValidateRedirectURI(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 || strings.ContainsAny(raw, "\r\n\t ") {
		return newOAuthError(http.StatusBadRequest, "invalid_redirect_uri", "redirect_uri is missing, too long, or contains whitespace")
	}
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Host == "" || u.User != nil || u.Fragment != "" {
		return newOAuthError(http.StatusBadRequest, "invalid_redirect_uri", "redirect_uri must be an absolute URI without userinfo or fragment")
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "https":
		return nil
	case "http":
		host := strings.ToLower(u.Hostname())
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			return newOAuthError(http.StatusBadRequest, "invalid_redirect_uri", "http redirect_uri is only allowed for loopback clients")
		}
		return nil
	case "javascript", "data", "file", "vbscript", "blob", "about":
		return newOAuthError(http.StatusBadRequest, "invalid_redirect_uri", "unsafe redirect_uri scheme")
	default:
		// RFC 8252 private-use URI schemes for native OAuth clients (e.g. cursor://, vscode://).
		if !regexp.MustCompile(`^[a-z][a-z0-9+.-]*$`).MatchString(scheme) {
			return newOAuthError(http.StatusBadRequest, "invalid_redirect_uri", "invalid redirect_uri scheme")
		}
		return nil
	}
}

type cimdCacheEntry struct {
	doc       *CIMDDocument
	expiresAt time.Time
}

// OAuthService implements MCP 2026-07-28 OAuth 2.1 (CIMD + DCR + PKCE S256 + audience-bound tokens + refresh rotation).
type OAuthService struct {
	appPool    *db.Pool
	adminPool  *db.Pool
	issuer     string
	resource   string
	ssrfClient *http.Client
	dcrCompat  bool

	cimdMu    sync.Mutex
	cimdCache map[string]cimdCacheEntry
}

func NewOAuthService(appPool, adminPool *db.Pool, publicBase, mcpPublicURL string, dcrCompat bool) *OAuthService {
	issuer := strings.TrimRight(publicBase, "/")
	resource := strings.TrimRight(strings.TrimSpace(mcpPublicURL), "/")
	if resource == "" {
		resource = issuer + "/mcp"
	}
	return &OAuthService{
		appPool:    appPool,
		adminPool:  adminPool,
		issuer:     issuer,
		resource:   resource,
		ssrfClient: security.NewSSRFSafeClient(8 * time.Second),
		dcrCompat:  dcrCompat,
		cimdCache:  map[string]cimdCacheEntry{},
	}
}

// Issuer returns the OAuth authorization server issuer (site origin).
func (o *OAuthService) Issuer() string { return o.issuer }

// Resource returns the canonical protected resource identifier (MCP endpoint URL).
func (o *OAuthService) Resource() string { return o.resource }

// CanonicalizeResource accepts the configured MCP resource and the legacy same-origin
// <issuer>/mcp endpoint, returning the canonical audience stored on grants/tokens.
// Both hostnames are served by the same MCP engine; this keeps existing connectors
// configured with the old URL working after moving MCP to a dedicated subdomain.
func (o *OAuthService) CanonicalizeResource(resource string) (string, bool) {
	clean := strings.TrimRight(strings.TrimSpace(resource), "/")
	if clean == "" || clean == o.resource {
		return o.resource, true
	}
	legacy := strings.TrimRight(o.issuer, "/") + "/mcp"
	if legacy != o.resource && clean == legacy {
		return o.resource, true
	}
	return "", false
}

// ProtectedResourceMetadataURL returns the RFC 9728 well-known URL for the MCP resource.
func (o *OAuthService) ProtectedResourceMetadataURL() string {
	u, err := url.Parse(o.resource)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return o.issuer + "/.well-known/oauth-protected-resource/mcp"
	}
	path := strings.TrimSuffix(u.EscapedPath(), "/")
	base := u.Scheme + "://" + u.Host
	if path == "" {
		return base + "/.well-known/oauth-protected-resource"
	}
	return base + "/.well-known/oauth-protected-resource" + path
}

// ProtectedResourceMetadata returns RFC 9728 metadata for the MCP resource.
func (o *OAuthService) ProtectedResourceMetadata() map[string]any {
	return map[string]any{
		"resource":                 o.resource,
		"authorization_servers":    []string{o.issuer},
		"bearer_methods_supported": []string{"header"},
		"scopes_supported":         PublicOAuthScopes(),
	}
}

// AuthorizationServerMetadata returns RFC 8414 metadata advertising CIMD & PKCE S256.
func (o *OAuthService) AuthorizationServerMetadata() map[string]any {
	meta := map[string]any{
		"issuer":                                o.issuer,
		"authorization_endpoint":                o.issuer + "/oauth/authorize",
		"token_endpoint":                        o.issuer + "/oauth/token",
		"revocation_endpoint":                   o.issuer + "/oauth/revoke",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"token_endpoint_auth_methods_supported": []string{"none"},
		"code_challenge_methods_supported":      []string{"S256"},
		"scopes_supported":                      PublicOAuthScopes(),
		"client_id_metadata_document_supported": true,
	}
	if o.dcrCompat {
		meta["registration_endpoint"] = o.issuer + "/oauth/register"
	}
	return meta
}

// FetchCIMD retrieves and validates a Client ID Metadata Document through the SSRF-Safe HTTP Client.
func (o *OAuthService) FetchCIMD(ctx context.Context, clientIDURL string) (*CIMDDocument, error) {
	now := time.Now()
	o.cimdMu.Lock()
	if entry, ok := o.cimdCache[clientIDURL]; ok && now.Before(entry.expiresAt) {
		o.cimdMu.Unlock()
		return entry.doc, nil
	}
	o.cimdMu.Unlock()

	u, err := security.ValidateExternalURL(clientIDURL)
	if err != nil || u.Scheme != "https" || u.Fragment != "" {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_client", "CIMD client_id must be an https URL without fragment")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_client", "invalid CIMD client_id")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := o.ssrfClient.Do(req)
	if err != nil {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_client", "failed to fetch CIMD metadata")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_client", "failed to fetch CIMD metadata")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_client", "failed to read CIMD metadata")
	}
	var doc CIMDDocument
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_client", "invalid CIMD JSON")
	}
	if doc.ClientID != clientIDURL || len(doc.RedirectURIs) == 0 || len(doc.RedirectURIs) > 10 {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_client", "CIMD client_id mismatch or missing redirect_uris")
	}
	for _, redirect := range doc.RedirectURIs {
		if err := ValidateRedirectURI(redirect); err != nil {
			return nil, newOAuthError(http.StatusBadRequest, "invalid_client", "CIMD contains an invalid redirect_uri")
		}
	}
	docCopy := doc
	o.cimdMu.Lock()
	o.cimdCache[clientIDURL] = cimdCacheEntry{doc: &docCopy, expiresAt: now.Add(5 * time.Minute)}
	o.cimdMu.Unlock()
	return &docCopy, nil
}

// OAuthClient describes a validated OAuth client and its allowed scopes.
type OAuthClient struct {
	ClientID      string
	ClientName    string
	RegMode       string
	AllowedScopes []string
	RedirectURIs  []string
}

// ResolveClient validates a DCR/pre-registered client or a CIMD client_id and exact redirect_uri match.
func (o *OAuthService) ResolveClient(ctx context.Context, clientID, redirectURI string) (*OAuthClient, error) {
	clientID = strings.TrimSpace(clientID)
	redirectURI = strings.TrimSpace(redirectURI)
	if clientID == "" || redirectURI == "" {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_request", "client_id and redirect_uri are required")
	}
	if err := ValidateRedirectURI(redirectURI); err != nil {
		return nil, err
	}
	if strings.HasPrefix(clientID, "https://") {
		doc, err := o.FetchCIMD(ctx, clientID)
		if err != nil {
			return nil, err
		}
		matched := false
		for _, candidate := range doc.RedirectURIs {
			if candidate == redirectURI {
				matched = true
				break
			}
		}
		if !matched {
			return nil, newOAuthError(http.StatusBadRequest, "invalid_redirect_uri", "redirect_uri is not registered in the client metadata document")
		}
		name := strings.TrimSpace(doc.ClientName)
		if name == "" {
			if u, err := url.Parse(clientID); err == nil {
				name = u.Hostname()
			}
		}
		return &OAuthClient{
			ClientID:      clientID,
			ClientName:    name,
			RegMode:       "cimd",
			AllowedScopes: PublicOAuthScopes(),
			RedirectURIs:  doc.RedirectURIs,
		}, nil
	}

	var name string
	var redirects, scopes []string
	err := o.adminPool.QueryRow(ctx, `
		SELECT client_name, redirect_uris, scopes
		FROM oauth_clients
		WHERE client_id = $1 AND revoked_at IS NULL
	`, clientID).Scan(&name, &redirects, &scopes)
	if err != nil {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_client", "unknown or revoked client_id")
	}
	matched := false
	for _, candidate := range redirects {
		if candidate == redirectURI {
			matched = true
			break
		}
	}
	if !matched {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_redirect_uri", "redirect_uri does not match the registered client")
	}
	allowed, err := NormalizeOAuthScopes(scopes, PublicOAuthScopes())
	if err != nil {
		allowed = DefaultOAuthScopes()
	}
	regMode := "pre_registered"
	if strings.HasPrefix(clientID, "xy_client_") {
		regMode = "dcr_compat"
	}
	return &OAuthClient{
		ClientID:      clientID,
		ClientName:    name,
		RegMode:       regMode,
		AllowedScopes: allowed,
		RedirectURIs:  redirects,
	}, nil
}

// RegisterClient validates and stores a public dynamic client (RFC 7591).
func (o *OAuthService) RegisterClient(ctx context.Context, tenantID uuid.UUID, clientName string, redirectURIs []string, requestedScopes []string) (string, []string, error) {
	clientName = strings.TrimSpace(clientName)
	if clientName == "" {
		clientName = "MCP Client"
	}
	if len([]rune(clientName)) > 120 {
		return "", nil, newOAuthError(http.StatusBadRequest, "invalid_client_metadata", "client_name is too long")
	}
	if len(redirectURIs) == 0 || len(redirectURIs) > 10 {
		return "", nil, newOAuthError(http.StatusBadRequest, "invalid_redirect_uri", "redirect_uris must contain 1 to 10 entries")
	}
	cleaned := make([]string, 0, len(redirectURIs))
	seen := map[string]bool{}
	for _, raw := range redirectURIs {
		raw = strings.TrimSpace(raw)
		if err := ValidateRedirectURI(raw); err != nil {
			return "", nil, err
		}
		if !seen[raw] {
			seen[raw] = true
			cleaned = append(cleaned, raw)
		}
	}
	scopes, err := NormalizeOAuthScopes(requestedScopes, PublicOAuthScopes())
	if err != nil {
		return "", nil, err
	}
	clientID := "xy_client_" + domain.RandomHex(12)
	_, err = o.adminPool.Exec(ctx, `
		INSERT INTO oauth_clients (id, tenant_id, client_id, client_name, redirect_uris, scopes)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, domain.NewID(), tenantID, clientID, clientName, cleaned, scopes)
	if err != nil {
		return "", nil, err
	}
	return clientID, scopes, nil
}

// IssueAuthCode creates a short-lived PKCE S256 authorization code.
func (o *OAuthService) IssueAuthCode(ctx context.Context, pc *domain.PrincipalContext, clientID, regMode, redirectURI, codeChallenge, audience string, scopes, profiles []string, delegationID *uuid.UUID) (string, error) {
	if !pkceValuePattern.MatchString(codeChallenge) {
		return "", newOAuthError(http.StatusBadRequest, "invalid_request", "code_challenge (S256) is required and must be a base64url value of 43-128 chars")
	}
	if audience == "" {
		audience = o.resource
	}
	if audience != o.resource {
		return "", newOAuthError(http.StatusBadRequest, "invalid_target", "resource does not match this MCP server")
	}
	if len(profiles) == 0 {
		return "", newOAuthError(http.StatusBadRequest, "invalid_scope", "at least one readable scope is required")
	}
	code := "xy_code_" + domain.RandomHex(24)
	codeHash := security.SHA256Hex(code)
	familyID := domain.NewID()
	err := o.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO oauth_grants (id, tenant_id, principal_id, delegation_id, client_id, client_reg_mode, grant_type, token_family_id, token_hash, code_challenge, redirect_uri, audience, scopes, tool_profiles, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6, 'auth_code', $7, $8, $9, $10, $11, $12, $13, NOW() + INTERVAL '5 minutes')
		`, domain.NewID(), pc.TenantID, pc.EffectiveUserID(), delegationID, clientID, regMode, familyID, codeHash, codeChallenge, redirectURI, audience, scopes, profiles)
		return err
	})
	return code, err
}

// TokenResponse is the standard OAuth 2.1 token payload.
type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

// OAuth token exchange input bounds. Checked before any database lookup so giant codes,
// verifiers or client identifiers never reach the oauth_grants query.
const (
	oauthCodeMaxBytes     = 512
	oauthVerifierMaxBytes = 256
	oauthClientIDMaxBytes = 256
	oauthResourceMaxBytes = 2048
	oauthRedirectMaxBytes = 2048
)

// ExchangeAuthCode verifies PKCE S256 and resource binding, then issues an audience-bound access + refresh token.
func (o *OAuthService) ExchangeAuthCode(ctx context.Context, code, codeVerifier, redirectURI, clientID, resource string) (*TokenResponse, error) {
	if len(code) > oauthCodeMaxBytes || len(codeVerifier) > oauthVerifierMaxBytes || len(redirectURI) > oauthRedirectMaxBytes || len(clientID) > oauthClientIDMaxBytes {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_grant", "invalid authorization code")
	}
	if len(resource) > oauthResourceMaxBytes {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_target", "resource is too long")
	}
	codeHash := security.SHA256Hex(code)
	var id, tenantID, principalID, familyID uuid.UUID
	var delegationID *uuid.UUID
	var regMode, challenge, storedRedirect, storedClient, audience string
	var scopes, profiles []string
	var usedAt *time.Time
	var expiresAt time.Time

	err := o.adminPool.QueryRow(ctx, `
		SELECT id, tenant_id, principal_id, delegation_id, client_reg_mode, token_family_id, code_challenge, redirect_uri, client_id, audience, scopes, tool_profiles, used_at, expires_at
		FROM oauth_grants
		WHERE grant_type = 'auth_code' AND token_hash = $1 AND revoked_at IS NULL
	`, codeHash).Scan(&id, &tenantID, &principalID, &delegationID, &regMode, &familyID, &challenge, &storedRedirect, &storedClient, &audience, &scopes, &profiles, &usedAt, &expiresAt)
	if err != nil {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_grant", "invalid authorization code")
	}
	if usedAt != nil || expiresAt.Before(time.Now().UTC()) {
		// Replay of used auth code -> revoke entire family
		_, _ = o.adminPool.Exec(ctx, `UPDATE oauth_grants SET revoked_at = NOW() WHERE token_family_id = $1`, familyID)
		return nil, newOAuthError(http.StatusBadRequest, "invalid_grant", "authorization code expired or replayed")
	}
	if storedClient != clientID || storedRedirect != redirectURI {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_grant", "client_id or redirect_uri mismatch")
	}
	if resource = strings.TrimRight(strings.TrimSpace(resource), "/"); resource != "" {
		if _, ok := o.CanonicalizeResource(resource); !ok {
			return nil, newOAuthError(http.StatusBadRequest, "invalid_target", "resource does not match the authorization code audience")
		}
	}
	if audience != o.resource {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_target", "authorization code audience is not this MCP server")
	}
	if !verifyPKCES256(codeVerifier, challenge) {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_grant", "PKCE S256 verification failed")
	}

	accessPlain := "xy_at_" + domain.RandomHex(24)
	refreshPlain := "xy_rt_" + domain.RandomHex(24)

	tx, err := o.adminPool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	_, _ = tx.Exec(ctx, `SELECT set_config('app.current_tenant_id', $1, true)`, tenantID.String())
	tag, err := tx.Exec(ctx, `UPDATE oauth_grants SET used_at = NOW() WHERE id = $1 AND used_at IS NULL`, id)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		_, _ = tx.Exec(ctx, `UPDATE oauth_grants SET revoked_at = NOW() WHERE token_family_id = $1`, familyID)
		_ = tx.Commit(ctx)
		return nil, newOAuthError(http.StatusBadRequest, "invalid_grant", "authorization code already used")
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO oauth_grants (id, tenant_id, principal_id, delegation_id, client_id, client_reg_mode, grant_type, token_family_id, token_hash, audience, scopes, tool_profiles, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, 'access_token', $7, $8, $9, $10, $11, NOW() + INTERVAL '2 hours')
	`, domain.NewID(), tenantID, principalID, delegationID, clientID, regMode, familyID, security.SHA256Hex(accessPlain), audience, scopes, profiles)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO oauth_grants (id, tenant_id, principal_id, delegation_id, client_id, client_reg_mode, grant_type, token_family_id, token_hash, audience, scopes, tool_profiles, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, 'refresh_token', $7, $8, $9, $10, $11, NOW() + INTERVAL '30 days')
	`, domain.NewID(), tenantID, principalID, delegationID, clientID, regMode, familyID, security.SHA256Hex(refreshPlain), audience, scopes, profiles)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &TokenResponse{
		AccessToken:  accessPlain,
		TokenType:    "Bearer",
		ExpiresIn:    7200,
		RefreshToken: refreshPlain,
		Scope:        strings.Join(scopes, " "),
	}, nil
}

// RotateRefreshToken rotates a refresh token and revokes the whole family on replay detection.
func (o *OAuthService) RotateRefreshToken(ctx context.Context, refreshToken, clientID, resource string) (*TokenResponse, error) {
	if len(refreshToken) > oauthCodeMaxBytes || len(clientID) > oauthClientIDMaxBytes {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_grant", "invalid refresh token")
	}
	if len(resource) > oauthResourceMaxBytes {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_target", "resource is too long")
	}
	rtHash := security.SHA256Hex(refreshToken)
	var id, tenantID, principalID, familyID uuid.UUID
	var delegationID *uuid.UUID
	var regMode, storedClient, audience string
	var scopes, profiles []string
	var usedAt, revokedAt *time.Time
	var expiresAt time.Time

	err := o.adminPool.QueryRow(ctx, `
		SELECT id, tenant_id, principal_id, delegation_id, client_reg_mode, token_family_id, client_id, audience, scopes, tool_profiles, used_at, revoked_at, expires_at
		FROM oauth_grants
		WHERE grant_type = 'refresh_token' AND token_hash = $1
	`, rtHash).Scan(&id, &tenantID, &principalID, &delegationID, &regMode, &familyID, &storedClient, &audience, &scopes, &profiles, &usedAt, &revokedAt, &expiresAt)
	if err != nil || (clientID != "" && storedClient != clientID) {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_grant", "invalid refresh token")
	}
	if clientID == "" {
		clientID = storedClient
	}
	if usedAt != nil || revokedAt != nil {
		// Replay detected -> revoke entire token family!
		_, _ = o.adminPool.Exec(ctx, `UPDATE oauth_grants SET revoked_at = NOW() WHERE token_family_id = $1`, familyID)
		return nil, newOAuthError(http.StatusBadRequest, "invalid_grant", "refresh token replay detected; family revoked")
	}
	if expiresAt.Before(time.Now().UTC()) {
		return nil, newOAuthError(http.StatusBadRequest, "invalid_grant", "refresh token expired")
	}
	if resource = strings.TrimRight(strings.TrimSpace(resource), "/"); resource != "" {
		if _, ok := o.CanonicalizeResource(resource); !ok {
			return nil, newOAuthError(http.StatusBadRequest, "invalid_target", "resource does not match the refresh token audience")
		}
	}

	accessPlain := "xy_at_" + domain.RandomHex(24)
	newRefreshPlain := "xy_rt_" + domain.RandomHex(24)

	tx, err := o.adminPool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	_, _ = tx.Exec(ctx, `SELECT set_config('app.current_tenant_id', $1, true)`, tenantID.String())
	tag, err := tx.Exec(ctx, `UPDATE oauth_grants SET used_at = NOW() WHERE id = $1 AND used_at IS NULL`, id)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		_, _ = tx.Exec(ctx, `UPDATE oauth_grants SET revoked_at = NOW() WHERE token_family_id = $1`, familyID)
		_ = tx.Commit(ctx)
		return nil, newOAuthError(http.StatusBadRequest, "invalid_grant", "refresh token already used")
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO oauth_grants (id, tenant_id, principal_id, delegation_id, client_id, client_reg_mode, grant_type, token_family_id, token_hash, audience, scopes, tool_profiles, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, 'access_token', $7, $8, $9, $10, $11, NOW() + INTERVAL '2 hours')
	`, domain.NewID(), tenantID, principalID, delegationID, clientID, regMode, familyID, security.SHA256Hex(accessPlain), audience, scopes, profiles)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO oauth_grants (id, tenant_id, principal_id, delegation_id, client_id, client_reg_mode, grant_type, token_family_id, token_hash, audience, scopes, tool_profiles, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, 'refresh_token', $7, $8, $9, $10, $11, NOW() + INTERVAL '30 days')
	`, domain.NewID(), tenantID, principalID, delegationID, clientID, regMode, familyID, security.SHA256Hex(newRefreshPlain), audience, scopes, profiles)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &TokenResponse{
		AccessToken:  accessPlain,
		TokenType:    "Bearer",
		ExpiresIn:    7200,
		RefreshToken: newRefreshPlain,
		Scope:        strings.Join(scopes, " "),
	}, nil
}

func verifyPKCES256(verifier, expectedChallenge string) bool {
	if !pkceValuePattern.MatchString(verifier) {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	got := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(expectedChallenge)) == 1
}

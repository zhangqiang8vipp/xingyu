package commerce

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/security"
)

type Service struct {
	appPool   *db.Pool
	adminPool *db.Pool
}

func NewService(appPool, adminPool *db.Pool) *Service {
	return &Service{appPool: appPool, adminPool: adminPool}
}

// ============================================================
// M3 SaaS Usage Metering & Billing Quota Enforcement
// ============================================================

type UsageSummary struct {
	PlanCode    string           `json:"plan_code"`
	Status      string           `json:"status"`
	Limits      map[string]int64 `json:"monthly_limits"`
	Used        map[string]int64 `json:"used_this_month"`
	WithinQuota bool             `json:"within_quota"`
}

func (s *Service) RecordUsage(ctx context.Context, tenantID uuid.UUID, actorID *uuid.UUID, resourceType, action string, qty int64, unit string, meta map[string]any) error {
	if qty < 0 {
		qty = 0
	}
	if meta == nil {
		meta = map[string]any{}
	}
	b, _ := json.Marshal(meta)
	return s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO usage_events (tenant_id, actor_principal_id, resource_type, action, quantity, unit, metadata)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
		`, tenantID, actorID, resourceType, action, qty, unit, b)
		return err
	})
}

func (s *Service) SetBillingPlan(ctx context.Context, pc *domain.PrincipalContext, planCode string, limits map[string]int64) error {
	if limits == nil {
		limits = map[string]int64{
			"storage_bytes": 5368709120,
			"embed_tokens":  5000000,
			"mcp_calls":     100000,
		}
	}
	b, _ := json.Marshal(limits)
	return s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO billing_accounts (tenant_id, plan_code, status, monthly_limits)
			VALUES ($1, $2, 'active', $3)
			ON CONFLICT (tenant_id) DO UPDATE SET plan_code = EXCLUDED.plan_code, monthly_limits = EXCLUDED.monthly_limits, updated_at = NOW()
		`, pc.TenantID, planCode, b)
		return err
	})
}

func (s *Service) GetUsageSummary(ctx context.Context, pc *domain.PrincipalContext) (*UsageSummary, error) {
	sum := &UsageSummary{
		PlanCode:    "free",
		Status:      "active",
		Limits:      map[string]int64{"storage_bytes": 5368709120, "embed_tokens": 5000000, "mcp_calls": 100000},
		Used:        map[string]int64{},
		WithinQuota: true,
	}
	monthStart := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -time.Now().UTC().Day()+1)
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var limRaw []byte
		if err := tx.QueryRow(ctx, `
			SELECT plan_code, status, monthly_limits FROM billing_accounts WHERE tenant_id = $1
		`, pc.TenantID).Scan(&sum.PlanCode, &sum.Status, &limRaw); err == nil {
			_ = json.Unmarshal(limRaw, &sum.Limits)
		}
		rows, err := tx.Query(ctx, `
			SELECT resource_type, COALESCE(SUM(quantity), 0)
			FROM usage_events
			WHERE occurred_at >= $1
			GROUP BY resource_type
		`, monthStart)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var rt string
			var qty int64
			if err := rows.Scan(&rt, &qty); err != nil {
				return err
			}
			sum.Used[rt] = qty
			if lim, ok := sum.Limits[rt]; ok && lim > 0 && qty > lim {
				sum.WithinQuota = false
			}
		}
		return rows.Err()
	})
	return sum, err
}

// ============================================================
// M3 Enterprise SSO (OIDC/SAML) & SCIM 2.0 Provisioning
// ============================================================

type SSOProvider struct {
	ID             uuid.UUID `json:"id"`
	Protocol       string    `json:"protocol"`
	Name           string    `json:"name"`
	IssuerURL      string    `json:"issuer_url"`
	ClientID       string    `json:"client_id"`
	AllowedDomains []string  `json:"allowed_domains"`
	Enabled        bool      `json:"enabled"`
	CreatedAt      time.Time `json:"created_at"`
}

// Input bounds for SCIM provisioning and SSO provider registration, checked before any DB work.
const (
	scimTokenMaxBytes        = 4096
	scimEmailMaxBytes        = 254
	scimDisplayNameMaxBytes  = 256
	scimTokenLabelMaxBytes   = 256
	ssoNameMaxBytes          = 256
	ssoIssuerURLMaxBytes     = 2048
	ssoClientIDMaxBytes      = 256
	ssoClientSecretMaxBytes  = 4096
	ssoAllowedDomainsMax     = 50
	ssoAllowedDomainMaxBytes = 253
)

func (s *Service) RegisterSSOProvider(ctx context.Context, pc *domain.PrincipalContext, protocol, name, issuerURL, clientID, clientSecret string, allowedDomains []string) (*SSOProvider, error) {
	protocol = strings.ToLower(strings.TrimSpace(protocol))
	if protocol != "oidc" && protocol != "saml" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "protocol must be oidc or saml", nil)
	}
	name = strings.TrimSpace(name)
	issuerURL = strings.TrimSpace(issuerURL)
	clientID = strings.TrimSpace(clientID)
	if len(name) > ssoNameMaxBytes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "name must be at most 256 bytes", nil)
	}
	if len(issuerURL) > ssoIssuerURLMaxBytes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "issuer_url must be at most 2048 bytes", nil)
	}
	if len(clientID) > ssoClientIDMaxBytes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "client_id must be at most 256 bytes", nil)
	}
	if len(clientSecret) > ssoClientSecretMaxBytes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "client_secret must be at most 4096 bytes", nil)
	}
	if allowedDomains == nil {
		allowedDomains = []string{}
	}
	if len(allowedDomains) > ssoAllowedDomainsMax {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "allowed_domains supports at most 50 items", nil)
	}
	domains := make([]string, 0, len(allowedDomains))
	for _, d := range allowedDomains {
		d = strings.TrimSpace(d)
		if len(d) > ssoAllowedDomainMaxBytes {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "allowed domain must be at most 253 bytes", nil)
		}
		domains = append(domains, d)
	}
	allowedDomains = domains
	p := &SSOProvider{
		Protocol:       protocol,
		Name:           name,
		IssuerURL:      issuerURL,
		ClientID:       clientID,
		AllowedDomains: allowedDomains,
		Enabled:        true,
	}
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO sso_providers (tenant_id, protocol, name, issuer_url, client_id, client_secret_enc, allowed_domains, enabled)
			VALUES ($1, $2, $3, $4, $5, $6, $7, TRUE)
			RETURNING id, created_at
		`, pc.TenantID, protocol, name, issuerURL, clientID, security.SHA256Hex(clientSecret), allowedDomains).Scan(&p.ID, &p.CreatedAt)
	})
	return p, err
}

func (s *Service) CreateSCIMToken(ctx context.Context, pc *domain.PrincipalContext, label string) (uuid.UUID, string, error) {
	label = strings.TrimSpace(label)
	if len(label) > scimTokenLabelMaxBytes {
		return uuid.Nil, "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "label must be at most 256 bytes", nil)
	}
	token := "xy_scim_" + domain.RandomHex(24)
	var id uuid.UUID
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO scim_tokens (tenant_id, label, token_hash, created_by)
			VALUES ($1, $2, $3, $4)
			RETURNING id
		`, pc.TenantID, label, security.SHA256Hex(token), pc.ActorID).Scan(&id)
	})
	return id, token, err
}

func (s *Service) AuthenticateSCIM(ctx context.Context, bearerToken string) (uuid.UUID, error) {
	bearerToken = strings.TrimSpace(bearerToken)
	if bearerToken == "" || len(bearerToken) > scimTokenMaxBytes {
		return uuid.Nil, domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "invalid SCIM token", nil)
	}
	var tenantID uuid.UUID
	err := s.adminPool.QueryRow(ctx, `
		SELECT tenant_id FROM scim_tokens WHERE token_hash = $1 AND revoked_at IS NULL
	`, security.SHA256Hex(bearerToken)).Scan(&tenantID)
	if err != nil {
		return uuid.Nil, domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "invalid SCIM token", nil)
	}
	return tenantID, nil
}

type SCIMUser struct {
	Schemas     []string `json:"schemas"`
	ID          string   `json:"id"`
	UserName    string   `json:"userName"`
	DisplayName string   `json:"displayName"`
	Active      bool     `json:"active"`
}

// ProvisionSCIMUser creates or updates a principal + tenant membership per RFC 7644.
func (s *Service) ProvisionSCIMUser(ctx context.Context, tenantID uuid.UUID, email, displayName string, active bool) (*SCIMUser, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	displayName = strings.TrimSpace(displayName)
	if len(email) > scimEmailMaxBytes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "userName must be at most 254 bytes", nil)
	}
	if !strings.Contains(email, "@") {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "userName must be a valid email", nil)
	}
	if len(displayName) > scimDisplayNameMaxBytes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "displayName must be at most 256 bytes", nil)
	}
	handle := strings.SplitN(email, "@", 2)[0]
	if displayName == "" {
		displayName = handle
	}
	status := "active"
	if !active {
		status = "disabled"
	}

	var principalID uuid.UUID
	tx, err := s.adminPool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	err = tx.QueryRow(ctx, `
		INSERT INTO principals (principal_type, handle, display_name, email, status)
		VALUES ('user', $1, $2, $3, $4)
		ON CONFLICT (email) DO UPDATE SET display_name = EXCLUDED.display_name, status = EXCLUDED.status, updated_at = NOW()
		RETURNING id
	`, handle+"_"+uuid.NewString()[:6], displayName, email, status).Scan(&principalID)
	if err != nil {
		return nil, err
	}
	// Grant viewer access to the tenant's first workspace if present
	_, _ = tx.Exec(ctx, `SELECT set_config('app.current_tenant_id', $1, true)`, tenantID.String())
	var wsID uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM workspaces WHERE tenant_id = $1 ORDER BY created_at ASC LIMIT 1`, tenantID).Scan(&wsID); err == nil {
		_, _ = tx.Exec(ctx, `
			INSERT INTO acl_grants (id, tenant_id, subject_type, subject_id, resource_type, resource_id, role, effect, grant_source, grant_status)
			VALUES ($1, $2, 'user', $3, 'workspace', $4, 'viewer', 'allow', 'system', 'active')
			ON CONFLICT DO NOTHING
		`, domain.NewID(), tenantID, principalID, wsID)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return &SCIMUser{
		Schemas:     []string{"urn:ietf:params:scim:schemas:core:2.0:User"},
		ID:          principalID.String(),
		UserName:    email,
		DisplayName: displayName,
		Active:      active,
	}, nil
}

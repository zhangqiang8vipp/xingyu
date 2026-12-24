package network

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/security"
)

// webFingerResourceMaxBytes bounds the public WebFinger ?resource= query value: acct: handles are
// short usernames, so 256 bytes is generous while keeping the actor lookup bounded.
const webFingerResourceMaxBytes = 256

// publicActorHandleMaxBytes bounds ActivityPub actor handles from public path segments and
// WebFinger lookups before they reach the activitypub_actors table.
const publicActorHandleMaxBytes = 128

type Service struct {
	appPool       *db.Pool
	httpClient    *http.Client
	publicBaseURL string
}

// normalizeWebFingerResource trims the resource query value and rejects overlong values with 400
// before any DB access.
func normalizeWebFingerResource(raw string) (string, error) {
	res := strings.TrimSpace(raw)
	if len(res) > webFingerResourceMaxBytes {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "resource must be at most 256 bytes", nil)
	}
	return res, nil
}

// normalizePublicHandle trims an actor handle and rejects overlong values with 400 before any
// DB access.
func normalizePublicHandle(raw string) (string, error) {
	h := strings.TrimSpace(raw)
	if len(h) > publicActorHandleMaxBytes {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "handle must be at most 128 bytes", nil)
	}
	return h, nil
}

func NewService(appPool *db.Pool, publicBaseURL string) *Service {
	return &Service{
		appPool:       appPool,
		httpClient:    security.NewSSRFSafeClient(8 * time.Second),
		publicBaseURL: strings.TrimRight(publicBaseURL, "/"),
	}
}

// ============================================================
// Creator Subscriptions
// ============================================================

type Subscription struct {
	ID               uuid.UUID `json:"id"`
	SiteID           uuid.UUID `json:"site_id"`
	SubscriberEmail  string    `json:"subscriber_email,omitempty"`
	Channel          string    `json:"channel"`
	Status           string    `json:"status"`
	UnsubscribeToken string    `json:"unsubscribe_token,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

func (s *Service) Subscribe(ctx context.Context, tenantID, siteID uuid.UUID, email string, principalID *uuid.UUID, channel string) (*Subscription, error) {
	if channel == "" {
		channel = "email"
	}
	if channel == "email" && !strings.Contains(email, "@") {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "valid subscriber_email required", nil)
	}
	token := domain.RandomHex(16)
	sub := &Subscription{SiteID: siteID, SubscriberEmail: email, Channel: channel, Status: "active", UnsubscribeToken: token}
	err := s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO creator_subscriptions (tenant_id, site_id, subscriber_email, subscriber_principal_id, channel, status, unsubscribe_token)
			VALUES ($1, $2, NULLIF($3, ''), $4, $5, 'active', $6)
			RETURNING id, created_at
		`, tenantID, siteID, email, principalID, channel, token).Scan(&sub.ID, &sub.CreatedAt)
	})
	return sub, err
}

func (s *Service) Unsubscribe(ctx context.Context, tenantID uuid.UUID, token string) error {
	return s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE creator_subscriptions SET status = 'unsubscribed' WHERE unsubscribe_token = $1
		`, token)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "subscription not found", nil)
		}
		return nil
	})
}

// ============================================================
// IndieWeb Webmention (SSRF-Safe Inbox & Outbox)
// ============================================================

type WebmentionRecord struct {
	ID          uuid.UUID `json:"id"`
	SiteID      uuid.UUID `json:"site_id"`
	SourceURL   string    `json:"source_url"`
	TargetURL   string    `json:"target_url"`
	MentionType string    `json:"mention_type"`
	Verified    bool      `json:"verified"`
	Status      string    `json:"status"`
	ReceivedAt  time.Time `json:"received_at"`
}

func (s *Service) ReceiveWebmention(ctx context.Context, tenantID, siteID uuid.UUID, sourceURL, targetURL string, verifyNow bool) (*WebmentionRecord, error) {
	if _, err := url.ParseRequestURI(sourceURL); err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid source URL", nil)
	}
	if _, err := url.ParseRequestURI(targetURL); err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid target URL", nil)
	}
	// SSRF protection: always validate sourceURL before fetching
	if _, err := security.ValidateExternalURL(sourceURL); err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrSSRFBlocked, "webmention source blocked by SSRF policy: "+err.Error(), nil)
	}
	verified := false
	status := "pending"
	if verifyNow {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL, nil)
		if err != nil {
			return nil, err
		}
		resp, err := s.httpClient.Do(req)
		if err == nil {
			defer resp.Body.Close()
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
			if strings.Contains(string(body), targetURL) {
				verified = true
			}
		}
	}

	rec := &WebmentionRecord{
		SiteID:      siteID,
		SourceURL:   sourceURL,
		TargetURL:   targetURL,
		MentionType: "mention",
		Verified:    verified,
		Status:      status,
	}
	err := s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO webmention_inbox (tenant_id, site_id, source_url, target_url, mention_type, verified, status)
			VALUES ($1, $2, $3, $4, 'mention', $5, $6)
			ON CONFLICT (site_id, source_url, target_url)
			DO UPDATE SET verified = EXCLUDED.verified, received_at = NOW()
			RETURNING id, received_at
		`, tenantID, siteID, sourceURL, targetURL, verified, status).Scan(&rec.ID, &rec.ReceivedAt)
	})
	return rec, err
}

var webmentionLinkRe = regexp.MustCompile(`(?i)<link[^>]+rel=["']?[^"']*webmention[^"']*["']?[^>]+href=["']([^"']+)["']`)

func (s *Service) QueueOutboundWebmention(ctx context.Context, tenantID uuid.UUID, sourceURL, targetURL string) (uuid.UUID, string, error) {
	if _, err := security.ValidateExternalURL(targetURL); err != nil {
		return uuid.Nil, "", domain.NewError(http.StatusBadRequest, domain.ErrSSRFBlocked, "webmention target blocked by SSRF policy: "+err.Error(), nil)
	}
	endpoint := ""
	deliveryStatus := "pending"
	var httpStatus *int
	var lastErr *string

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err == nil {
		resp, err := s.httpClient.Do(req)
		if err != nil {
			deliveryStatus = "failed"
			msg := err.Error()
			lastErr = &msg
		} else {
			defer resp.Body.Close()
			st := resp.StatusCode
			httpStatus = &st
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
			if m := webmentionLinkRe.FindSubmatch(body); len(m) > 1 {
				endpoint = string(m[1])
			} else {
				deliveryStatus = "no_endpoint"
			}
		}
	}

	var id uuid.UUID
	err = s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO webmention_outbox (tenant_id, source_url, target_url, endpoint_url, delivery_status, http_status, last_error)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id
		`, tenantID, sourceURL, targetURL, endpoint, deliveryStatus, httpStatus, lastErr).Scan(&id)
	})
	return id, deliveryStatus, err
}

// ============================================================
// M3 ActivityPub Optional Federation Layer
// ============================================================

type APActor struct {
	ID                uuid.UUID `json:"id"`
	SiteID            uuid.UUID `json:"site_id"`
	ActorURI          string    `json:"actor_uri"`
	PreferredUsername string    `json:"preferred_username"`
	PublicKeyPEM      string    `json:"public_key_pem"`
	Enabled           bool      `json:"enabled"`
	CreatedAt         time.Time `json:"created_at"`
}

func (s *Service) EnableActivityPub(ctx context.Context, pc *domain.PrincipalContext, siteID uuid.UUID, handle string) (*APActor, error) {
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	privPEM := string(pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(privKey),
	}))
	pubDER, err := x509.MarshalPKIXPublicKey(&privKey.PublicKey)
	if err != nil {
		return nil, err
	}
	pubPEM := string(pem.EncodeToMemory(&pem.Block{
		Type:  "PUBLIC KEY",
		Bytes: pubDER,
	}))
	actorURI := fmt.Sprintf("%s/ap/actors/%s", s.publicBaseURL, handle)
	actor := &APActor{
		SiteID:            siteID,
		ActorURI:          actorURI,
		PreferredUsername: handle,
		PublicKeyPEM:      pubPEM,
		Enabled:           true,
	}
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO activitypub_actors (tenant_id, site_id, actor_uri, preferred_username, public_key_pem, private_key_pem, enabled)
			VALUES ($1, $2, $3, $4, $5, $6, TRUE)
			ON CONFLICT (site_id) DO UPDATE SET enabled = TRUE
			RETURNING id, actor_uri, preferred_username, public_key_pem, enabled, created_at
		`, pc.TenantID, siteID, actorURI, handle, pubPEM, privPEM).Scan(
			&actor.ID, &actor.ActorURI, &actor.PreferredUsername, &actor.PublicKeyPEM, &actor.Enabled, &actor.CreatedAt,
		)
	})
	return actor, err
}

func (s *Service) GetPublicActor(ctx context.Context, handle string) (map[string]any, error) {
	handle, hErr := normalizePublicHandle(handle)
	if hErr != nil {
		return nil, hErr
	}
	var actorURI, username, pubPEM string
	err := s.appPool.WithPublicReadTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT actor_uri, preferred_username, public_key_pem
			FROM activitypub_actors
			WHERE preferred_username = $1 AND enabled = TRUE
		`, handle).Scan(&actorURI, &username, &pubPEM)
	})
	if err != nil {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "activitypub actor not found", nil)
	}
	return map[string]any{
		"@context": []string{
			"https://www.w3.org/ns/activitystreams",
			"https://w3id.org/security/v1",
		},
		"id":                actorURI,
		"type":              "Person",
		"preferredUsername": username,
		"inbox":             actorURI + "/inbox",
		"outbox":            actorURI + "/outbox",
		"followers":         actorURI + "/followers",
		"publicKey": map[string]any{
			"id":           actorURI + "#main-key",
			"owner":        actorURI,
			"publicKeyPem": pubPEM,
		},
	}, nil
}

func (s *Service) ResolveWebFinger(ctx context.Context, resource string) (map[string]any, error) {
	resource, rErr := normalizeWebFingerResource(resource)
	if rErr != nil {
		return nil, rErr
	}
	if !strings.HasPrefix(resource, "acct:") {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "resource must start with acct:", nil)
	}
	acct := strings.TrimPrefix(resource, "acct:")
	parts := strings.SplitN(acct, "@", 2)
	if len(parts) != 2 || parts[0] == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid acct format", nil)
	}
	handle := parts[0]
	if len(handle) > publicActorHandleMaxBytes {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "handle must be at most 128 bytes", nil)
	}
	var actorURI string
	err := s.appPool.WithPublicReadTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT actor_uri FROM activitypub_actors WHERE preferred_username = $1 AND enabled = TRUE
		`, handle).Scan(&actorURI)
	})
	if err != nil {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "actor not found", nil)
	}
	return map[string]any{
		"subject": resource,
		"links": []map[string]any{
			{
				"rel":  "self",
				"type": "application/activity+json",
				"href": actorURI,
			},
		},
	}, nil
}

func (s *Service) RecordActivity(ctx context.Context, tenantID, actorID uuid.UUID, direction, activityType, activityID string, payload map[string]any) (uuid.UUID, error) {
	b, _ := json.Marshal(payload)
	var id uuid.UUID
	err := s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO activitypub_activities (tenant_id, actor_id, direction, activity_type, activity_id, payload, delivery_status)
			VALUES ($1, $2, $3, $4, $5, $6, 'recorded')
			RETURNING id
		`, tenantID, actorID, direction, activityType, activityID, b).Scan(&id)
	})
	return id, err
}

func (s *Service) AddFollower(ctx context.Context, tenantID, actorID uuid.UUID, followerActorURI, followerInboxURI string) error {
	if _, err := security.ValidateExternalURL(followerInboxURI); err != nil {
		return domain.NewError(http.StatusBadRequest, domain.ErrSSRFBlocked, "follower inbox blocked by SSRF policy: "+err.Error(), nil)
	}
	return s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO activitypub_followers (tenant_id, actor_id, follower_actor_uri, follower_inbox_uri, status)
			VALUES ($1, $2, $3, $4, 'accepted')
			ON CONFLICT (actor_id, follower_actor_uri) DO UPDATE SET follower_inbox_uri = EXCLUDED.follower_inbox_uri, status = 'accepted'
		`, tenantID, actorID, followerActorURI, followerInboxURI)
		return err
	})
}

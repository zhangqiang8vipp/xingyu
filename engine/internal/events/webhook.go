package events

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/security"
)

// WebhookService manages HMAC-SHA256 signed outbound webhooks (SSRF-safe) and in-app notifications.
type WebhookService struct {
	appPool    *db.Pool
	workerPool *db.Pool
	httpClient *http.Client
}

func NewWebhookService(appPool, workerPool *db.Pool) *WebhookService {
	return &WebhookService{
		appPool:    appPool,
		workerPool: workerPool,
		httpClient: security.NewSSRFSafeClient(10 * time.Second),
	}
}

// requireWebhookAppPool guards the tenant-facing webhook methods against a nil receiver, a nil
// caller and a nil app pool. Callers run their pure parameter checks first and then call this
// helper, so malformed ids still fail with 400 while nil values return 503/401 instead of
// panicking on w.appPool or pc.TenantID.
func requireWebhookAppPool(w *WebhookService, pc *domain.PrincipalContext) error {
	if w == nil {
		return domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	if pc == nil {
		return domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "unauthenticated", nil)
	}
	if w.appPool == nil {
		return domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	return nil
}

// CreateWebhook registers an outbound webhook after validating target_url against SSRF.
// conversationIDs is the optional conversation filter (empty = every conversation/event); each
// entry must be a UUID.
func (w *WebhookService) CreateWebhook(ctx context.Context, pc *domain.PrincipalContext, name, targetURL string, subscribed []string, conversationIDs []string) (uuid.UUID, string, error) {
	// §155: guard the receiver/principal first, then run every pure input check (name, target_url,
	// events, conversation filter) before the pool check so malformed calls fail with a
	// deterministic 400/401/422 even when the database is unavailable.
	if w == nil {
		return uuid.Nil, "", domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	if pc == nil {
		return uuid.Nil, "", domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "unauthenticated", nil)
	}
	normName, err := normalizeWebhookName(name)
	if err != nil {
		return uuid.Nil, "", err
	}
	normTarget, err := normalizeWebhookTargetURL(targetURL)
	if err != nil {
		return uuid.Nil, "", err
	}
	if len(subscribed) == 0 {
		subscribed = []string{"document.updated", "publication.published"}
	} else {
		normalized, err := NormalizeWebhookEvents(subscribed)
		if err != nil {
			return uuid.Nil, "", err
		}
		subscribed = normalized
	}
	convFilter, err := NormalizeWebhookConversationIDs(conversationIDs)
	if err != nil {
		return uuid.Nil, "", err
	}
	if w.appPool == nil {
		return uuid.Nil, "", domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	id := domain.NewID()
	secret := "whsec_" + domain.RandomHex(24)
	err = w.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO webhooks (id, tenant_id, name, target_url, secret_hash, signing_secret, subscribed_events, conversation_ids, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		`, id, pc.TenantID, normName, normTarget, security.SHA256Hex(secret), secret, subscribed, convFilter, pc.EffectiveUserID())
		return err
	})
	return id, secret, err
}

// ComputeHMACSignature returns "sha256=<hex>" for X-XingYu-Signature verification.
func ComputeHMACSignature(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// ComputeStandardWebhookSignature returns "v1,<base64>" per the Standard Webhooks spec:
// HMAC-SHA256(secret, "<webhook-id>.<webhook-timestamp>.<body>").
func ComputeStandardWebhookSignature(secret, msgID, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(msgID))
	mac.Write([]byte("."))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// setWebhookSignatureHeaders attaches both Standard Webhooks headers and legacy X-XingYu-* headers.
func setWebhookSignatureHeaders(req *http.Request, eventID, eventType, secret, ts string, body []byte) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-XingYu-Event", eventType)
	req.Header.Set("X-XingYu-Timestamp", ts)
	req.Header.Set("X-XingYu-Signature", ComputeHMACSignature(secret, ts, body))
	req.Header.Set("webhook-id", eventID)
	req.Header.Set("webhook-timestamp", ts)
	req.Header.Set("webhook-signature", ComputeStandardWebhookSignature(secret, eventID, ts, body))
}

// DeliverEvent fans out an Outbox event to all matching enabled webhooks for that tenant.
func (w *WebhookService) DeliverEvent(ctx context.Context, env domain.EventEnvelope) error {
	if w == nil || w.workerPool == nil {
		return domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	type hook struct {
		id     uuid.UUID
		url    string
		secret string
		fails  int
	}
	var hooks []hook
	err := w.workerPool.WithTenantTx(ctx, env.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, target_url, signing_secret, consecutive_failures
			FROM webhooks
			WHERE enabled = TRUE
			  AND ($1 = ANY(subscribed_events) OR '*' = ANY(subscribed_events))
			  AND (cardinality(conversation_ids) = 0 OR $2 = ANY(conversation_ids))
		`, env.EventType, env.AggregateID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var h hook
			if rows.Scan(&h.id, &h.url, &h.secret, &h.fails) == nil {
				hooks = append(hooks, h)
			}
		}
		return rows.Err()
	})
	if err != nil || len(hooks) == 0 {
		return err
	}

	ts := strconv.FormatInt(time.Now().UTC().Unix(), 10)

	for _, h := range hooks {
		body, merr := formatWebhookBody(h.url, env)
		if merr != nil {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.url, bytes.NewReader(body))
		if err != nil {
			continue
		}
		setWebhookSignatureHeaders(req, env.EventID.String(), env.EventType, h.secret, ts, body)

		resp, callErr := w.httpClient.Do(req)
		status := "succeeded"
		httpCode := 0
		excerpt := ""
		if callErr != nil {
			status = "failed"
			excerpt = callErr.Error()
		} else {
			httpCode = resp.StatusCode
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			_ = resp.Body.Close()
			excerpt = string(raw)
			if httpCode >= 300 {
				status = "failed"
			}
		}

		_ = w.workerPool.WithTenantTx(ctx, env.TenantID, func(tx pgx.Tx) error {
			_, _ = tx.Exec(ctx, `
				INSERT INTO webhook_deliveries (id, tenant_id, webhook_id, event_id, http_status, status, response_excerpt)
				VALUES ($1, $2, $3, $4, $5, $6, $7)
			`, domain.NewID(), env.TenantID, h.id, env.EventID, httpCode, status, excerpt)
			// The re-queued attempt has completed: earlier rows of this event marked retrying go
			// back to failed (the fresh outcome lives in the row inserted above).
			_, _ = tx.Exec(ctx, `
				UPDATE webhook_deliveries
				SET status = 'failed'
				WHERE tenant_id = $1 AND webhook_id = $2 AND event_id = $3 AND status = 'retrying'
			`, env.TenantID, h.id, env.EventID)
			if status == "succeeded" {
				_, _ = tx.Exec(ctx, `UPDATE webhooks SET consecutive_failures = 0 WHERE id = $1`, h.id)
			} else {
				// Circuit breaker: disable after 10 consecutive failures
				_, _ = tx.Exec(ctx, `
					UPDATE webhooks
					SET consecutive_failures = consecutive_failures + 1,
					    enabled = CASE WHEN consecutive_failures + 1 >= 10 THEN FALSE ELSE enabled END
					WHERE id = $1
				`, h.id)
			}
			return nil
		})
	}
	return nil
}

// Notify creates an in-app notification for a recipient inside a tenant.
func (w *WebhookService) Notify(ctx context.Context, tenantID, recipientID uuid.UUID, eventType, title, body, resType string, resID *uuid.UUID) error {
	if w == nil || w.workerPool == nil {
		return domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	return w.workerPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO notifications (id, tenant_id, recipient_id, event_type, title, body, resource_type, resource_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		`, domain.NewID(), tenantID, recipientID, eventType, title, body, resType, resID)
		return err
	})
}

type Notification struct {
	ID           uuid.UUID  `json:"id"`
	EventType    string     `json:"event_type"`
	Title        string     `json:"title"`
	Body         string     `json:"body"`
	ResourceType string     `json:"resource_type"`
	ResourceID   *uuid.UUID `json:"resource_id,omitempty"`
	IsRead       bool       `json:"is_read"`
	CreatedAt    time.Time  `json:"created_at"`
}

// ListNotifications returns up to the latest 50 notifications of the caller (legacy helper;
// new callers that need pagination or the unread count should use ListNotificationsPage).
func (w *WebhookService) ListNotifications(ctx context.Context, pc *domain.PrincipalContext, unreadOnly bool) ([]Notification, error) {
	page, err := w.ListNotificationsPage(ctx, pc, NotificationListOptions{UnreadOnly: unreadOnly, Limit: NotificationListDefaultLimit})
	if err != nil {
		return nil, err
	}
	return page.Notifications, nil
}

func (w *WebhookService) MarkRead(ctx context.Context, pc *domain.PrincipalContext, id uuid.UUID) error {
	return w.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE notifications SET is_read = TRUE WHERE id = $1 AND recipient_id = $2`, id, pc.EffectiveUserID())
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("notification not found")
		}
		return nil
	})
}

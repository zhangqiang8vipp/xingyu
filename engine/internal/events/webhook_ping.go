package events

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// WebhookPingEvent is the synthetic event type sent by POST /api/v1/webhooks/{id}/test.
const WebhookPingEvent = "webhook.ping"

// WebhookPingResult is the outcome of a synchronous test delivery to one registered webhook.
// HTTPStatus is nil when the target could not be reached at all (Error is then set).
type WebhookPingResult struct {
	WebhookID       uuid.UUID `json:"webhook_id"`
	Event           string    `json:"event"`
	Enabled         bool      `json:"enabled"`
	Delivered       bool      `json:"delivered"`
	HTTPStatus      *int      `json:"http_status"`
	ResponseExcerpt string    `json:"response_excerpt"`
	DurationMS      int64     `json:"duration_ms"`
	Timestamp       string    `json:"timestamp"`
	Error           string    `json:"error,omitempty"`
}

// sendWebhookPing posts env to targetURL with the same headers and HMAC-SHA256 signature a real
// delivery uses (X-XingYu-Event / X-XingYu-Timestamp / X-XingYu-Signature). It reads at most 512
// bytes of the response body as an excerpt, mirroring DeliverEvent.
func sendWebhookPing(ctx context.Context, client *http.Client, targetURL, secret, ts string, env domain.EventEnvelope) (status *int, excerpt string, callErr error) {
	body, err := json.Marshal(env)
	if err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-XingYu-Event", env.EventType)
	req.Header.Set("X-XingYu-Timestamp", ts)
	req.Header.Set("X-XingYu-Signature", ComputeHMACSignature(secret, ts, body))
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	code := resp.StatusCode
	return &code, string(raw), nil
}

// PingWebhook sends a synchronous signed "webhook.ping" test event to the webhook's target URL
// so an admin can verify connectivity and signature handling without posting a real message.
// It is deliberately side-effect free on the webhook itself: no outbox event, no webhook_deliveries
// row and no change to consecutive_failures/enabled (pinging a disabled webhook is allowed so
// reachability can be checked before re-enabling it). A target that answers with a non-2xx status
// or cannot be reached still returns a result with Delivered=false; only lookup/DB failures return
// an error.
func (w *WebhookService) PingWebhook(ctx context.Context, pc *domain.PrincipalContext, id uuid.UUID) (*WebhookPingResult, error) {
	if id == uuid.Nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid webhook id", nil)
	}
	if w == nil || w.appPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	var targetURL, secret, name string
	var enabled bool
	err := w.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		qerr := tx.QueryRow(ctx, `
			SELECT target_url, signing_secret, enabled, name
			FROM webhooks
			WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, id).Scan(&targetURL, &secret, &enabled, &name)
		if errors.Is(qerr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "webhook not found", nil)
		}
		return qerr
	})
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	ts := strconv.FormatInt(now.Unix(), 10)
	env := domain.EventEnvelope{
		EventID:          domain.NewID(),
		TenantID:         pc.TenantID,
		AggregateType:    "webhook",
		AggregateID:      id,
		AggregateVersion: 0,
		EventType:        WebhookPingEvent,
		SchemaVersion:    1,
		Payload: map[string]any{
			"webhook_id": id.String(),
			"name":       name,
			"test":       true,
		},
		TraceID:    "webhook-ping",
		OccurredAt: now,
	}
	start := time.Now()
	status, excerpt, callErr := sendWebhookPing(ctx, w.httpClient, targetURL, secret, ts, env)
	res := &WebhookPingResult{
		WebhookID:       id,
		Event:           WebhookPingEvent,
		Enabled:         enabled,
		HTTPStatus:      status,
		ResponseExcerpt: excerpt,
		DurationMS:      time.Since(start).Milliseconds(),
		Timestamp:       ts,
	}
	if callErr != nil {
		res.Error = callErr.Error()
		return res, nil
	}
	res.Delivered = status != nil && *status >= 200 && *status < 300
	return res, nil
}

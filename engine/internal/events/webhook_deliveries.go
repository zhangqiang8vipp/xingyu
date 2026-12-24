package events

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

const (
	// WebhookDeliveryListDefaultLimit is the page size used when the caller does not pass limit.
	WebhookDeliveryListDefaultLimit = 20
	// WebhookDeliveryListMaxLimit caps the page size accepted from callers.
	WebhookDeliveryListMaxLimit = 100
)

// WebhookDelivery is one recorded outbound delivery attempt of a webhook. ResponseExcerpt holds
// the first 512 bytes of the receiver response (or the transport error message on failure) and
// HTTPStatus is null when no HTTP response was received.
type WebhookDelivery struct {
	ID              uuid.UUID `json:"id"`
	WebhookID       uuid.UUID `json:"webhook_id"`
	EventID         uuid.UUID `json:"event_id"`
	EventType       string    `json:"event_type"`
	HTTPStatus      *int      `json:"http_status"`
	AttemptCount    int       `json:"attempt_count"`
	Status          string    `json:"status"`
	ResponseExcerpt string    `json:"response_excerpt"`
	DeliveredAt     time.Time `json:"delivered_at"`
}

// WebhookDeliveryListOptions controls filtering and keyset pagination of a webhook's delivery
// history. Status is one of succeeded/failed/retrying (empty means all); retrying rows are failed
// deliveries whose redelivery has been queued (POST .../retry) and has not completed yet. BeforeAt/
// BeforeID form an exclusive (delivered_at, id) keyset cursor; both must be set to take effect.
type WebhookDeliveryListOptions struct {
	Status   string
	Limit    int
	BeforeAt *time.Time
	BeforeID *uuid.UUID
}

// WebhookDeliveryPage is one newest-first page of deliveries plus the total number of deliveries
// matching the same status filter for that webhook.
type WebhookDeliveryPage struct {
	Deliveries []WebhookDelivery
	HasMore    bool
	Total      int64
}

// NormalizeWebhookDeliveryStatus trims and validates the optional status filter.
func NormalizeWebhookDeliveryStatus(raw string) (string, error) {
	status := strings.ToLower(strings.TrimSpace(raw))
	switch status {
	case "", "succeeded", "failed", "retrying":
		return status, nil
	default:
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "status must be one of succeeded, failed or retrying", nil)
	}
}

// normalizingWebhookDeliveryLimit clamps a caller supplied page size into [1, WebhookDeliveryListMaxLimit],
// falling back to WebhookDeliveryListDefaultLimit for non-positive values.
func normalizeWebhookDeliveryLimit(limit int) int {
	if limit <= 0 {
		return WebhookDeliveryListDefaultLimit
	}
	if limit > WebhookDeliveryListMaxLimit {
		return WebhookDeliveryListMaxLimit
	}
	return limit
}

// ListWebhookDeliveries returns a newest-first (delivered_at DESC, id DESC) page of outbound
// delivery attempts for one tenant webhook, joined with the originating outbox event type.
// Unknown webhook ids yield a 404 so callers cannot probe foreign deliveries.
func (w *WebhookService) ListWebhookDeliveries(ctx context.Context, pc *domain.PrincipalContext, webhookID uuid.UUID, opts WebhookDeliveryListOptions) (*WebhookDeliveryPage, error) {
	if webhookID == uuid.Nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid webhook id", nil)
	}
	status, err := NormalizeWebhookDeliveryStatus(opts.Status)
	if err != nil {
		return nil, err
	}
	limit := normalizeWebhookDeliveryLimit(opts.Limit)
	if gerr := requireWebhookAppPool(w, pc); gerr != nil {
		return nil, gerr
	}
	var beforeAt any
	var beforeID any
	if opts.BeforeAt != nil && opts.BeforeID != nil {
		beforeAt = *opts.BeforeAt
		beforeID = *opts.BeforeID
	}
	page := &WebhookDeliveryPage{Deliveries: []WebhookDelivery{}}
	err = w.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var exists int
		serr := tx.QueryRow(ctx, `SELECT 1 FROM webhooks WHERE tenant_id = $1 AND id = $2`, pc.TenantID, webhookID).Scan(&exists)
		if errors.Is(serr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "webhook not found", nil)
		}
		if serr != nil {
			return serr
		}
		rows, qerr := tx.Query(ctx, `
			SELECT d.id, d.webhook_id, d.event_id, COALESCE(o.event_type, ''), d.http_status, d.attempt_count, d.status, d.response_excerpt, d.delivered_at
			FROM webhook_deliveries d
			LEFT JOIN outbox_events o ON o.id = d.event_id AND o.tenant_id = d.tenant_id
			WHERE d.tenant_id = $1 AND d.webhook_id = $2
			  AND ($3 = '' OR d.status = $3)
			  AND ($4::timestamptz IS NULL OR (d.delivered_at, d.id) < ($4::timestamptz, $5::uuid))
			ORDER BY d.delivered_at DESC, d.id DESC
			LIMIT $6
		`, pc.TenantID, webhookID, status, beforeAt, beforeID, limit+1)
		if qerr != nil {
			return qerr
		}
		defer rows.Close()
		for rows.Next() {
			var d WebhookDelivery
			if err := rows.Scan(&d.ID, &d.WebhookID, &d.EventID, &d.EventType, &d.HTTPStatus, &d.AttemptCount, &d.Status, &d.ResponseExcerpt, &d.DeliveredAt); err != nil {
				return err
			}
			page.Deliveries = append(page.Deliveries, d)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(page.Deliveries) > limit {
			page.HasMore = true
			page.Deliveries = page.Deliveries[:limit]
		}
		return tx.QueryRow(ctx, `
			SELECT COUNT(*) FROM webhook_deliveries
			WHERE tenant_id = $1 AND webhook_id = $2 AND ($3 = '' OR status = $3)
		`, pc.TenantID, webhookID, status).Scan(&page.Total)
	})
	if err != nil {
		return nil, err
	}
	return page, nil
}

// WebhookDeliveryRetry is the acknowledgement returned when a failed delivery has been queued for
// redelivery through the outbox worker.
type WebhookDeliveryRetry struct {
	Status           string    `json:"status"`
	WebhookID        uuid.UUID `json:"webhook_id"`
	DeliveryID       uuid.UUID `json:"delivery_id"`
	EventID          uuid.UUID `json:"event_id"`
	OutboxDeliveryID uuid.UUID `json:"outbox_delivery_id"`
}

// webhookDeliveryRetryable reports whether a delivery row may be (re-)queued for redelivery. A
// failed row is retryable; a retrying row (whose queued attempt has not completed yet, e.g. because
// the webhook was disabled or the outbox row stalled) can be re-queued idempotently, while an
// in-flight outbox row is still rejected later as "delivery is already being processed".
func webhookDeliveryRetryable(status string) bool {
	return status == "failed" || status == "retrying"
}

// webhookSubscribedTo reports whether a subscription list matches an event type (or the "*" wildcard).
func webhookSubscribedTo(subscribed []string, eventType string) bool {
	for _, ev := range subscribed {
		if ev == "*" || ev == eventType {
			return true
		}
	}
	return false
}

// RetryWebhookDelivery re-queues the outbox event that produced a failed delivery so the webhook
// dispatcher posts it again on its next poll. Only a failed (or still retrying) row of an enabled
// webhook that is still subscribed to the event type can be retried, and the outbox row must not
// be in flight. The retried row is marked status=retrying until the dispatcher records the new
// attempt, at which point the row returns to failed (history is never rewritten to succeeded).
// Redelivery fans the event out to every currently enabled subscribed webhook and appends a new
// webhook_deliveries row on completion.
func (w *WebhookService) RetryWebhookDelivery(ctx context.Context, pc *domain.PrincipalContext, webhookID, deliveryID uuid.UUID) (*WebhookDeliveryRetry, error) {
	if webhookID == uuid.Nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid webhook id", nil)
	}
	if deliveryID == uuid.Nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid delivery id", nil)
	}
	if gerr := requireWebhookAppPool(w, pc); gerr != nil {
		return nil, gerr
	}
	out := &WebhookDeliveryRetry{Status: "retry_scheduled", WebhookID: webhookID, DeliveryID: deliveryID}
	err := w.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var enabled bool
		var subscribed []string
		var conversationIDs []uuid.UUID
		serr := tx.QueryRow(ctx, `
			SELECT enabled, subscribed_events, conversation_ids FROM webhooks
			WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, webhookID).Scan(&enabled, &subscribed, &conversationIDs)
		if errors.Is(serr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "webhook not found", nil)
		}
		if serr != nil {
			return serr
		}
		var eventID uuid.UUID
		var status string
		derr := tx.QueryRow(ctx, `
			SELECT event_id, status FROM webhook_deliveries
			WHERE tenant_id = $1 AND webhook_id = $2 AND id = $3
		`, pc.TenantID, webhookID, deliveryID).Scan(&eventID, &status)
		if errors.Is(derr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "webhook delivery not found", nil)
		}
		if derr != nil {
			return derr
		}
		if !enabled {
			return domain.NewError(http.StatusConflict, domain.ErrConflict, "webhook is disabled; re-enable it before retrying", nil)
		}
		if !webhookDeliveryRetryable(status) {
			return domain.NewError(http.StatusConflict, domain.ErrConflict, "only failed deliveries can be retried", nil)
		}
		var outboxID uuid.UUID
		var outboxStatus, eventType string
		var aggregateID uuid.UUID
		oerr := tx.QueryRow(ctx, `
			SELECT od.id, od.delivery_status, COALESCE(o.event_type, ''), COALESCE(o.aggregate_id, '00000000-0000-0000-0000-000000000000'::uuid)
			FROM outbox_deliveries od
			LEFT JOIN outbox_events o ON o.id = od.event_id AND o.tenant_id = od.tenant_id
			WHERE od.tenant_id = $1 AND od.event_id = $2 AND od.consumer_name = $3
			FOR UPDATE OF od
		`, pc.TenantID, eventID, ConsumerWebhookDispatcher).Scan(&outboxID, &outboxStatus, &eventType, &aggregateID)
		if errors.Is(oerr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusConflict, domain.ErrConflict, "outbox delivery no longer exists", nil)
		}
		if oerr != nil {
			return oerr
		}
		if !webhookSubscribedTo(subscribed, eventType) {
			return domain.NewError(http.StatusConflict, domain.ErrConflict, "webhook is not subscribed to this event type", nil)
		}
		if !WebhookConversationFilterAllows(conversationIDs, aggregateID) {
			return domain.NewError(http.StatusConflict, domain.ErrConflict, "webhook conversation filter does not match this event", nil)
		}
		if outboxStatus == "processing" {
			return domain.NewError(http.StatusConflict, domain.ErrConflict, "delivery is already being processed", nil)
		}
		if _, uerr := tx.Exec(ctx, `
			UPDATE outbox_deliveries
			SET delivery_status = 'pending', attempt_count = 0, run_after = NOW(), lease_until = NULL, last_error = NULL, updated_at = NOW()
			WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, outboxID); uerr != nil {
			return uerr
		}
		// Mark the failed attempt as retrying while the re-queued outbox delivery is pending; the
		// dispatcher flips it back to failed once the new attempt has been recorded.
		if _, merr := tx.Exec(ctx, `
			UPDATE webhook_deliveries
			SET status = 'retrying'
			WHERE tenant_id = $1 AND webhook_id = $2 AND id = $3 AND status = 'failed'
		`, pc.TenantID, webhookID, deliveryID); merr != nil {
			return merr
		}
		out.EventID = eventID
		out.OutboxDeliveryID = outboxID
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

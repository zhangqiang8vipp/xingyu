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
// history. Status is one of succeeded/failed/retrying (empty means all). BeforeAt/BeforeID form an
// exclusive (delivered_at, id) keyset cursor; both must be set to take effect.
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

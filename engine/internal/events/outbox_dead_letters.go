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
	// DeadLetterDefaultLimit is the page size used when the caller does not pass limit.
	DeadLetterDefaultLimit = 20
	// DeadLetterMaxLimit caps the page size accepted from callers.
	DeadLetterMaxLimit = 100
)

// OutboxDeadLetter is one dead-lettered outbox delivery, i.e. a delivery that exhausted the
// worker's retry budget (5 attempts) and is no longer polled until an operator re-queues it.
type OutboxDeadLetter struct {
	ID            uuid.UUID `json:"id"`
	EventID       uuid.UUID `json:"event_id"`
	ConsumerName  string    `json:"consumer_name"`
	DedupKey      string    `json:"dedup_key,omitempty"`
	EventType     string    `json:"event_type"`
	AggregateType string    `json:"aggregate_type"`
	AggregateID   uuid.UUID `json:"aggregate_id"`
	AttemptCount  int       `json:"attempt_count"`
	LastError     string    `json:"last_error"`
	RunAfter      time.Time `json:"run_after"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// DeadLetterListOptions controls filtering and keyset pagination of the tenant's dead-letter
// outbox deliveries. ConsumerName narrows the list to one worker consumer (e.g. webhook_dispatcher);
// BeforeAt/BeforeID form an exclusive (updated_at, id) cursor and only take effect when both are set.
type DeadLetterListOptions struct {
	ConsumerName string
	Limit        int
	BeforeAt     *time.Time
	BeforeID     *uuid.UUID
}

// DeadLetterPage is one newest-first page of dead-letter deliveries plus the total number of
// dead letters matching the same consumer filter for the tenant.
type DeadLetterPage struct {
	Deliveries []OutboxDeadLetter
	HasMore    bool
	Total      int64
}

// OutboxDeadLetterRequeue is the acknowledgement returned when a dead-letter delivery has been
// re-queued for the outbox worker with a fresh attempt budget.
type OutboxDeadLetterRequeue struct {
	Status       string    `json:"status"`
	ID           uuid.UUID `json:"id"`
	EventID      uuid.UUID `json:"event_id"`
	ConsumerName string    `json:"consumer_name"`
}

// normalizeDeadLetterLimit clamps a caller supplied page size into [1, DeadLetterMaxLimit],
// falling back to DeadLetterDefaultLimit for non-positive values.
func normalizeDeadLetterLimit(limit int) int {
	if limit <= 0 {
		return DeadLetterDefaultLimit
	}
	if limit > DeadLetterMaxLimit {
		return DeadLetterMaxLimit
	}
	return limit
}

// normalizeDeadLetterConsumer trims and length-checks the optional consumer_name filter.
func normalizeDeadLetterConsumer(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if len(name) > 128 {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "consumer_name is too long", nil)
	}
	return name, nil
}

// ListOutboxDeadLetters returns a newest-first (updated_at DESC, id DESC) page of the caller
// tenant's dead-lettered outbox deliveries, optionally filtered to one consumer, joined with the
// originating outbox event metadata.
func (w *WebhookService) ListOutboxDeadLetters(ctx context.Context, pc *domain.PrincipalContext, opts DeadLetterListOptions) (*DeadLetterPage, error) {
	consumer, err := normalizeDeadLetterConsumer(opts.ConsumerName)
	if err != nil {
		return nil, err
	}
	limit := normalizeDeadLetterLimit(opts.Limit)
	var beforeAt any
	var beforeID any
	if opts.BeforeAt != nil && opts.BeforeID != nil {
		beforeAt = *opts.BeforeAt
		beforeID = *opts.BeforeID
	}
	page := &DeadLetterPage{Deliveries: []OutboxDeadLetter{}}
	err = w.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, qerr := tx.Query(ctx, `
			SELECT d.id, d.event_id, d.consumer_name, COALESCE(d.dedup_key, ''),
			       COALESCE(o.event_type, ''), COALESCE(o.aggregate_type, ''), o.aggregate_id,
			       d.attempt_count, COALESCE(d.last_error, ''), d.run_after, d.updated_at
			FROM outbox_deliveries d
			LEFT JOIN outbox_events o ON o.id = d.event_id AND o.tenant_id = d.tenant_id
			WHERE d.tenant_id = $1
			  AND d.delivery_status = 'dead_letter'
			  AND ($2 = '' OR d.consumer_name = $2)
			  AND ($3::timestamptz IS NULL OR (d.updated_at, d.id) < ($3::timestamptz, $4::uuid))
			ORDER BY d.updated_at DESC, d.id DESC
			LIMIT $5
		`, pc.TenantID, consumer, beforeAt, beforeID, limit+1)
		if qerr != nil {
			return qerr
		}
		defer rows.Close()
		for rows.Next() {
			var d OutboxDeadLetter
			if err := rows.Scan(&d.ID, &d.EventID, &d.ConsumerName, &d.DedupKey,
				&d.EventType, &d.AggregateType, &d.AggregateID,
				&d.AttemptCount, &d.LastError, &d.RunAfter, &d.UpdatedAt); err != nil {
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
			SELECT COUNT(*) FROM outbox_deliveries
			WHERE tenant_id = $1 AND delivery_status = 'dead_letter'
			  AND ($2 = '' OR consumer_name = $2)
		`, pc.TenantID, consumer).Scan(&page.Total)
	})
	if err != nil {
		return nil, err
	}
	return page, nil
}

// RequeueOutboxDeadLetter moves one dead-letter delivery back to pending with a fresh attempt
// budget (attempt_count reset to 0, run_after NOW, lease and last_error cleared) so the outbox worker picks it
// up on its next poll. Only dead_letter rows can be requeued; a delivery that is still pending,
// processing, failed within budget or already succeeded returns 409. Unknown ids return 404.
func (w *WebhookService) RequeueOutboxDeadLetter(ctx context.Context, pc *domain.PrincipalContext, id uuid.UUID) (*OutboxDeadLetterRequeue, error) {
	if id == uuid.Nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid outbox delivery id", nil)
	}
	out := &OutboxDeadLetterRequeue{Status: "requeued", ID: id}
	err := w.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var status, consumer string
		var eventID uuid.UUID
		serr := tx.QueryRow(ctx, `
			SELECT delivery_status, consumer_name, event_id
			FROM outbox_deliveries
			WHERE tenant_id = $1 AND id = $2
			FOR UPDATE
		`, pc.TenantID, id).Scan(&status, &consumer, &eventID)
		if errors.Is(serr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "outbox delivery not found", nil)
		}
		if serr != nil {
			return serr
		}
		if status != "dead_letter" {
			return domain.NewError(http.StatusConflict, domain.ErrConflict, "only dead-letter deliveries can be requeued", nil)
		}
		if _, uerr := tx.Exec(ctx, `
			UPDATE outbox_deliveries
			SET delivery_status = 'pending', attempt_count = 0, run_after = NOW(), lease_until = NULL, last_error = NULL, updated_at = NOW()
			WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, id); uerr != nil {
			return uerr
		}
		out.EventID = eventID
		out.ConsumerName = consumer
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

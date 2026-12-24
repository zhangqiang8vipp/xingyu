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
	"github.com/xingyu/engine/internal/security"
)

// Webhook is the tenant-facing view of a registered outbound webhook. The signing secret is only
// returned once at creation time and is never exposed by list/update responses.
type Webhook struct {
	ID                  uuid.UUID   `json:"id"`
	Name                string      `json:"name"`
	TargetURL           string      `json:"target_url"`
	SubscribedEvents    []string    `json:"subscribed_events"`
	ConversationIDs     []uuid.UUID `json:"conversation_ids"`
	Enabled             bool        `json:"enabled"`
	ConsecutiveFailures int         `json:"consecutive_failures"`
	CreatedBy           uuid.UUID   `json:"created_by"`
	CreatedAt           time.Time   `json:"created_at"`
}

// UpdateWebhookInput carries the optional fields of a webhook PATCH. Nil means "leave unchanged".
type UpdateWebhookInput struct {
	Name             *string
	TargetURL        *string
	SubscribedEvents *[]string
	ConversationIDs  *[]string
	Enabled          *bool
}

// WebhookConversationFilterMax bounds how many conversation ids one webhook can filter on.
const WebhookConversationFilterMax = 50

// WebhookNameMaxRunes bounds the human-readable name of a registered webhook; create and update
// enforce the same limit so POST /api/v1/webhooks cannot store an unbounded or blank name.
const WebhookNameMaxRunes = 200

// WebhookTargetURLMaxBytes bounds the target_url of a registered webhook.
const WebhookTargetURLMaxBytes = 2048

// normalizeWebhookName trims and validates a webhook name (shared by create and update).
func normalizeWebhookName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "name must not be empty", nil)
	}
	if len([]rune(trimmed)) > WebhookNameMaxRunes {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "name must be at most 200 characters", nil)
	}
	return trimmed, nil
}

// normalizeWebhookTargetURL trims, length-bounds and SSRF-validates a webhook target_url
// (shared by create and update).
func normalizeWebhookTargetURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "target_url must not be empty", nil)
	}
	if len(trimmed) > WebhookTargetURLMaxBytes {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "target_url must be at most 2048 bytes", nil)
	}
	if _, err := security.ValidateExternalURL(trimmed); err != nil {
		return "", err
	}
	return trimmed, nil
}

// NormalizeWebhookConversationIDs trims, drops empty entries, parses UUIDs and de-duplicates the
// optional conversation filter while preserving first-seen order. An empty slice means "all
// conversations". Invalid ids or too many entries are rejected with 400.
func NormalizeWebhookConversationIDs(in []string) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, 0, len(in))
	seen := make(map[uuid.UUID]bool, len(in))
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		id, err := uuid.Parse(v)
		if err != nil || id == uuid.Nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "conversation_ids entries must be uuids", nil)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) > WebhookConversationFilterMax {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "conversation_ids supports at most 50 ids", nil)
	}
	return out, nil
}

// WebhookConversationFilterAllows reports whether a webhook with the given conversation filter
// should receive an event about aggregateID. An empty filter matches everything.
func WebhookConversationFilterAllows(filter []uuid.UUID, aggregateID uuid.UUID) bool {
	if len(filter) == 0 {
		return true
	}
	for _, id := range filter {
		if id == aggregateID {
			return true
		}
	}
	return false
}

// NormalizeWebhookEvents trims, drops empty entries and de-duplicates subscribed event names while
// preserving their first-seen order. An empty result is rejected so a webhook never silently stops
// matching every event.
func NormalizeWebhookEvents(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, raw := range in {
		ev := strings.TrimSpace(raw)
		if ev == "" {
			continue
		}
		if len(ev) > 128 {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "subscribed_events entries must be at most 128 characters", nil)
		}
		if seen[ev] {
			continue
		}
		seen[ev] = true
		out = append(out, ev)
	}
	if len(out) == 0 {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "subscribed_events must contain at least one event name", nil)
	}
	if len(out) > 64 {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "subscribed_events supports at most 64 event names", nil)
	}
	return out, nil
}

// validateWebhookUpdate performs all pre-database validation and returns the normalized values.
func validateWebhookUpdate(in UpdateWebhookInput) (name *string, targetURL *string, events *[]string, conversationIDs *[]uuid.UUID, err error) {
	if in.Name == nil && in.TargetURL == nil && in.SubscribedEvents == nil && in.ConversationIDs == nil && in.Enabled == nil {
		return nil, nil, nil, nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "at least one of name, target_url, subscribed_events, conversation_ids or enabled is required", nil)
	}
	if in.Name != nil {
		normalized, nerr := normalizeWebhookName(*in.Name)
		if nerr != nil {
			return nil, nil, nil, nil, nerr
		}
		name = &normalized
	}
	if in.TargetURL != nil {
		normalized, nerr := normalizeWebhookTargetURL(*in.TargetURL)
		if nerr != nil {
			return nil, nil, nil, nil, nerr
		}
		targetURL = &normalized
	}
	if in.SubscribedEvents != nil {
		normalized, nerr := NormalizeWebhookEvents(*in.SubscribedEvents)
		if nerr != nil {
			return nil, nil, nil, nil, nerr
		}
		events = &normalized
	}
	if in.ConversationIDs != nil {
		normalized, cerr := NormalizeWebhookConversationIDs(*in.ConversationIDs)
		if cerr != nil {
			return nil, nil, nil, nil, cerr
		}
		conversationIDs = &normalized
	}
	return name, targetURL, events, conversationIDs, nil
}

const webhookSelectColumns = `id, name, target_url, subscribed_events, conversation_ids, enabled, consecutive_failures, created_by, created_at`

func scanWebhook(row pgx.Row) (*Webhook, error) {
	var h Webhook
	if err := row.Scan(&h.ID, &h.Name, &h.TargetURL, &h.SubscribedEvents, &h.ConversationIDs, &h.Enabled, &h.ConsecutiveFailures, &h.CreatedBy, &h.CreatedAt); err != nil {
		return nil, err
	}
	if h.SubscribedEvents == nil {
		h.SubscribedEvents = []string{}
	}
	if h.ConversationIDs == nil {
		h.ConversationIDs = []uuid.UUID{}
	}
	return &h, nil
}

// WebhookListDefaultLimit is the page size used when the caller does not pass limit.
const WebhookListDefaultLimit = 50

// WebhookListMaxLimit caps the page size accepted from callers.
const WebhookListMaxLimit = 200

// WebhookListOptions controls keyset pagination of the tenant's registered webhooks. BeforeAt/
// BeforeID form an exclusive (created_at, id) cursor; both must be set to take effect.
type WebhookListOptions struct {
	Limit    int
	BeforeAt *time.Time
	BeforeID *uuid.UUID
}

// WebhookPage is one newest-first page of webhooks plus the total number registered for the tenant.
type WebhookPage struct {
	Webhooks []Webhook
	HasMore  bool
	Total    int64
}

// normalizeWebhookListLimit clamps a caller supplied page size into [1, WebhookListMaxLimit],
// falling back to WebhookListDefaultLimit for non-positive values.
func normalizeWebhookListLimit(limit int) int {
	if limit <= 0 {
		return WebhookListDefaultLimit
	}
	if limit > WebhookListMaxLimit {
		return WebhookListMaxLimit
	}
	return limit
}

// ListWebhooks returns a newest-first (created_at DESC, id DESC) page of webhooks registered for
// the caller's tenant, plus the tenant's total webhook count.
func (w *WebhookService) ListWebhooks(ctx context.Context, pc *domain.PrincipalContext, opts WebhookListOptions) (*WebhookPage, error) {
	if w == nil || w.appPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	limit := normalizeWebhookListLimit(opts.Limit)
	var beforeAt any
	var beforeID any
	if opts.BeforeAt != nil && opts.BeforeID != nil {
		beforeAt = *opts.BeforeAt
		beforeID = *opts.BeforeID
	}
	page := &WebhookPage{Webhooks: []Webhook{}}
	err := w.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT `+webhookSelectColumns+`
			FROM webhooks
			WHERE tenant_id = $1
			  AND ($2::timestamptz IS NULL OR (created_at, id) < ($2::timestamptz, $3::uuid))
			ORDER BY created_at DESC, id DESC
			LIMIT $4
		`, pc.TenantID, beforeAt, beforeID, limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			h, serr := scanWebhook(rows)
			if serr != nil {
				return serr
			}
			page.Webhooks = append(page.Webhooks, *h)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(page.Webhooks) > limit {
			page.HasMore = true
			page.Webhooks = page.Webhooks[:limit]
		}
		return tx.QueryRow(ctx, `SELECT COUNT(*) FROM webhooks WHERE tenant_id = $1`, pc.TenantID).Scan(&page.Total)
	})
	if err != nil {
		return nil, err
	}
	return page, nil
}

// UpdateWebhook applies a partial update to a tenant webhook. Re-enabling a webhook resets its
// consecutive failure counter so the circuit breaker starts from zero.
func (w *WebhookService) UpdateWebhook(ctx context.Context, pc *domain.PrincipalContext, id uuid.UUID, in UpdateWebhookInput) (*Webhook, error) {
	if id == uuid.Nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid webhook id", nil)
	}
	name, targetURL, events, conversationIDs, err := validateWebhookUpdate(in)
	if err != nil {
		return nil, err
	}
	if gerr := requireWebhookAppPool(w, pc); gerr != nil {
		return nil, gerr
	}
	var updated *Webhook
	err = w.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var evParam []string
		if events != nil {
			evParam = *events
		}
		var convParam []uuid.UUID
		if conversationIDs != nil {
			convParam = *conversationIDs
			if convParam == nil {
				convParam = []uuid.UUID{}
			}
		}
		row := tx.QueryRow(ctx, `
			UPDATE webhooks
			SET name = COALESCE($3::text, name),
			    target_url = COALESCE($4::text, target_url),
			    subscribed_events = COALESCE($5::text[], subscribed_events),
			    enabled = COALESCE($6::boolean, enabled),
			    conversation_ids = COALESCE($7::uuid[], conversation_ids),
			    consecutive_failures = CASE WHEN $6::boolean IS TRUE THEN 0 ELSE consecutive_failures END
			WHERE tenant_id = $1 AND id = $2
			RETURNING `+webhookSelectColumns+`
		`, pc.TenantID, id, name, targetURL, evParam, in.Enabled, convParam)
		h, serr := scanWebhook(row)
		if errors.Is(serr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "webhook not found", nil)
		}
		if serr != nil {
			return serr
		}
		updated = h
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// DeleteWebhook removes a webhook and its delivery history in one transaction.
func (w *WebhookService) DeleteWebhook(ctx context.Context, pc *domain.PrincipalContext, id uuid.UUID) error {
	if id == uuid.Nil {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid webhook id", nil)
	}
	if gerr := requireWebhookAppPool(w, pc); gerr != nil {
		return gerr
	}
	return w.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM webhook_deliveries WHERE tenant_id = $1 AND webhook_id = $2`, pc.TenantID, id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM webhooks WHERE tenant_id = $1 AND id = $2`, pc.TenantID, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "webhook not found", nil)
		}
		return nil
	})
}

// GetWebhook returns one tenant webhook by id.
func (w *WebhookService) GetWebhook(ctx context.Context, pc *domain.PrincipalContext, id uuid.UUID) (*Webhook, error) {
	if id == uuid.Nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid webhook id", nil)
	}
	if gerr := requireWebhookAppPool(w, pc); gerr != nil {
		return nil, gerr
	}
	var out *Webhook
	err := w.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		row := tx.QueryRow(ctx, `
			SELECT `+webhookSelectColumns+`
			FROM webhooks
			WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, id)
		h, serr := scanWebhook(row)
		if errors.Is(serr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "webhook not found", nil)
		}
		if serr != nil {
			return serr
		}
		out = h
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

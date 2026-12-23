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
		trimmed := strings.TrimSpace(*in.Name)
		if trimmed == "" {
			return nil, nil, nil, nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "name must not be empty", nil)
		}
		if len([]rune(trimmed)) > 200 {
			return nil, nil, nil, nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "name must be at most 200 characters", nil)
		}
		name = &trimmed
	}
	if in.TargetURL != nil {
		trimmed := strings.TrimSpace(*in.TargetURL)
		if trimmed == "" {
			return nil, nil, nil, nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "target_url must not be empty", nil)
		}
		if _, verr := security.ValidateExternalURL(trimmed); verr != nil {
			return nil, nil, nil, nil, verr
		}
		targetURL = &trimmed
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

// ListWebhooks returns every webhook registered for the caller's tenant, newest first.
func (w *WebhookService) ListWebhooks(ctx context.Context, pc *domain.PrincipalContext) ([]Webhook, error) {
	out := []Webhook{}
	err := w.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT `+webhookSelectColumns+`
			FROM webhooks
			WHERE tenant_id = $1
			ORDER BY created_at DESC, id DESC
		`, pc.TenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			h, serr := scanWebhook(rows)
			if serr != nil {
				return serr
			}
			out = append(out, *h)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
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

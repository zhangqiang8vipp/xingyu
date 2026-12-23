package httpapi

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
)

// outboxDeadLetterQuery is the parsed query string of GET /api/v1/ops/outbox/dead-letters.
type outboxDeadLetterQuery struct {
	ConsumerName string
	Limit        int
	BeforeAt     *time.Time
	BeforeID     *uuid.UUID
}

// parseOutboxDeadLetterQuery parses consumer_name, limit (default 20, 1..100; invalid or
// out-of-range values are a 400) and the opaque keyset cursor. An over-long consumer_name or
// an invalid cursor is a 400.
func parseOutboxDeadLetterQuery(q url.Values) (outboxDeadLetterQuery, error) {
	out := outboxDeadLetterQuery{
		ConsumerName: strings.TrimSpace(q.Get("consumer_name")),
		Limit:        events.DeadLetterDefaultLimit,
	}
	if len(out.ConsumerName) > 128 {
		return out, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "consumer_name is too long", nil)
	}
	limit, err := parseBoundedLimit(q.Get("limit"), events.DeadLetterDefaultLimit, events.DeadLetterMaxLimit)
	if err != nil {
		return out, err
	}
	out.Limit = limit
	if raw := strings.TrimSpace(q.Get("cursor")); raw != "" {
		at, id, ok := events.DecodeNotificationCursor(raw)
		if !ok {
			return out, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil)
		}
		out.BeforeAt = &at
		out.BeforeID = &id
	}
	return out, nil
}

// outboxDeadLetterListResponse shapes a dead-letter page into the JSON body of
// GET /api/v1/ops/outbox/dead-letters.
func outboxDeadLetterListResponse(consumerName string, page *events.DeadLetterPage) map[string]any {
	list := page.Deliveries
	if list == nil {
		list = []events.OutboxDeadLetter{}
	}
	nextCursor := ""
	if page.HasMore && len(list) > 0 {
		last := list[len(list)-1]
		nextCursor = encodeNotificationCursor(last.UpdatedAt, last.ID)
	}
	return map[string]any{
		"consumer_name": consumerName,
		"deliveries":    list,
		"total":         page.Total,
		"has_more":      page.HasMore,
		"next_cursor":   nextCursor,
	}
}

// listOutboxDeadLetters handles GET /api/v1/ops/outbox/dead-letters. It lists the caller tenant's
// dead-lettered outbox deliveries (oldest-retry-budget exhausted rows) newest-first for operators,
// with an optional consumer_name filter (e.g. webhook_dispatcher) and keyset pagination.
func (r *Router) listOutboxDeadLetters(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !requireWebhookAdmin(w, pc) {
		return
	}
	q, err := parseOutboxDeadLetterQuery(req.URL.Query())
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	page, err := r.svc.Webhooks.ListOutboxDeadLetters(req.Context(), pc, events.DeadLetterListOptions{
		ConsumerName: q.ConsumerName,
		Limit:        q.Limit,
		BeforeAt:     q.BeforeAt,
		BeforeID:     q.BeforeID,
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, outboxDeadLetterListResponse(q.ConsumerName, page))
}

// requeueOutboxDeadLetter handles POST /api/v1/ops/outbox/dead-letters/{id}/requeue. It moves one
// dead-letter delivery back to pending with a fresh attempt budget and answers 202 Accepted.
func (r *Router) requeueOutboxDeadLetter(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !requireWebhookAdmin(w, pc) {
		return
	}
	id, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid outbox delivery id", nil))
		return
	}
	res, err := r.svc.Webhooks.RequeueOutboxDeadLetter(req.Context(), pc, id)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusAccepted, res)
}

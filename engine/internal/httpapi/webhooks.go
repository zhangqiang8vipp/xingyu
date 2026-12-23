package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
)

// requireWebhookAdmin enforces the tenant admin scope on webhook management endpoints.
func requireWebhookAdmin(w http.ResponseWriter, pc *domain.PrincipalContext) bool {
	if tenantAdminOK(pc) {
		return true
	}
	domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "admin scope required", nil))
	return false
}

// createWebhook handles POST /api/v1/webhooks. Registering a webhook mints a signing secret and
// lets the caller push tenant events to an arbitrary external URL, so creation is gated on the
// same tenant admin scope as the rest of the webhook management API. The response carries the
// one-time signing secret, so it must never be cached.
func (r *Router) createWebhook(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !requireWebhookAdmin(w, pc) {
		return
	}
	var in struct {
		Name             string   `json:"name"`
		TargetURL        string   `json:"target_url"`
		SubscribedEvents []string `json:"subscribed_events"`
		ConversationIDs  []string `json:"conversation_ids"`
	}
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil))
		return
	}
	id, secret, err := r.svc.Webhooks.CreateWebhook(req.Context(), pc, in.Name, in.TargetURL, in.SubscribedEvents, in.ConversationIDs)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "signing_secret": secret})
}

// decodeUpdateWebhookRequest parses the JSON body of PATCH /api/v1/webhooks/{id}. Omitted fields
// stay nil so the service can tell "leave unchanged" from an explicit zero value.
func decodeUpdateWebhookRequest(r io.Reader) (events.UpdateWebhookInput, error) {
	var body struct {
		Name             *string   `json:"name"`
		TargetURL        *string   `json:"target_url"`
		SubscribedEvents *[]string `json:"subscribed_events"`
		ConversationIDs  *[]string `json:"conversation_ids"`
		Enabled          *bool     `json:"enabled"`
	}
	if err := json.NewDecoder(r).Decode(&body); err != nil {
		return events.UpdateWebhookInput{}, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil)
	}
	return events.UpdateWebhookInput{
		Name:             body.Name,
		TargetURL:        body.TargetURL,
		SubscribedEvents: body.SubscribedEvents,
		ConversationIDs:  body.ConversationIDs,
		Enabled:          body.Enabled,
	}, nil
}

// webhookDeliveryListQuery is the parsed query string of GET /api/v1/webhooks/{id}/deliveries.
type webhookDeliveryListQuery struct {
	Status   string
	Limit    int
	BeforeAt *time.Time
	BeforeID *uuid.UUID
}

// parseWebhookDeliveryListQuery parses status (succeeded|failed|retrying), limit (default 20,
// clamped to 100, unusable values fall back to the default like other list endpoints) and the
// opaque keyset cursor. An invalid status or cursor is a 400.
func parseWebhookDeliveryListQuery(q url.Values) (webhookDeliveryListQuery, error) {
	out := webhookDeliveryListQuery{Limit: events.WebhookDeliveryListDefaultLimit}
	status, err := events.NormalizeWebhookDeliveryStatus(q.Get("status"))
	if err != nil {
		return out, err
	}
	out.Status = status
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			if n > events.WebhookDeliveryListMaxLimit {
				n = events.WebhookDeliveryListMaxLimit
			}
			out.Limit = n
		}
	}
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

// webhookDeliveryListResponse shapes a delivery page into the JSON body of
// GET /api/v1/webhooks/{id}/deliveries.
func webhookDeliveryListResponse(webhookID uuid.UUID, page *events.WebhookDeliveryPage) map[string]any {
	list := page.Deliveries
	if list == nil {
		list = []events.WebhookDelivery{}
	}
	nextCursor := ""
	if page.HasMore && len(list) > 0 {
		last := list[len(list)-1]
		nextCursor = encodeNotificationCursor(last.DeliveredAt, last.ID)
	}
	return map[string]any{
		"webhook_id":  webhookID.String(),
		"deliveries":  list,
		"total":       page.Total,
		"has_more":    page.HasMore,
		"next_cursor": nextCursor,
	}
}

// listWebhookDeliveries handles GET /api/v1/webhooks/{id}/deliveries.
func (r *Router) listWebhookDeliveries(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !requireWebhookAdmin(w, pc) {
		return
	}
	id, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid webhook id", nil))
		return
	}
	q, err := parseWebhookDeliveryListQuery(req.URL.Query())
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	page, err := r.svc.Webhooks.ListWebhookDeliveries(req.Context(), pc, id, events.WebhookDeliveryListOptions{
		Status:   q.Status,
		Limit:    q.Limit,
		BeforeAt: q.BeforeAt,
		BeforeID: q.BeforeID,
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, webhookDeliveryListResponse(id, page))
}

// retryWebhookDelivery handles POST /api/v1/webhooks/{id}/deliveries/{deliveryID}/retry. It
// queues a failed delivery for redelivery by the outbox worker and answers 202 Accepted.
func (r *Router) retryWebhookDelivery(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !requireWebhookAdmin(w, pc) {
		return
	}
	id, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid webhook id", nil))
		return
	}
	deliveryID, err := uuid.Parse(req.PathValue("deliveryID"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid delivery id", nil))
		return
	}
	res, err := r.svc.Webhooks.RetryWebhookDelivery(req.Context(), pc, id, deliveryID)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusAccepted, res)
}

// testWebhook handles POST /api/v1/webhooks/{id}/test. It sends a synchronous signed
// "webhook.ping" event to the webhook's target URL so an admin can verify connectivity and
// signature handling; no outbox event or delivery-history row is written and the webhook's
// enabled/consecutive_failures state is left untouched. 200 is returned even when the target
// rejects or misses the ping: the outcome lives in delivered / http_status / response_excerpt /
// error of the response body.
func (r *Router) testWebhook(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !requireWebhookAdmin(w, pc) {
		return
	}
	id, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid webhook id", nil))
		return
	}
	res, err := r.svc.Webhooks.PingWebhook(req.Context(), pc, id)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, res)
}

// listWebhooks handles GET /api/v1/webhooks.
func (r *Router) listWebhooks(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !requireWebhookAdmin(w, pc) {
		return
	}
	hooks, err := r.svc.Webhooks.ListWebhooks(req.Context(), pc)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"webhooks": hooks, "total": len(hooks)})
}

// getWebhook handles GET /api/v1/webhooks/{id}.
func (r *Router) getWebhook(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !requireWebhookAdmin(w, pc) {
		return
	}
	id, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid webhook id", nil))
		return
	}
	hook, err := r.svc.Webhooks.GetWebhook(req.Context(), pc, id)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, hook)
}

// updateWebhook handles PATCH /api/v1/webhooks/{id}.
func (r *Router) updateWebhook(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !requireWebhookAdmin(w, pc) {
		return
	}
	id, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid webhook id", nil))
		return
	}
	in, err := decodeUpdateWebhookRequest(req.Body)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	hook, err := r.svc.Webhooks.UpdateWebhook(req.Context(), pc, id, in)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, hook)
}

// deleteWebhook handles DELETE /api/v1/webhooks/{id}.
func (r *Router) deleteWebhook(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !requireWebhookAdmin(w, pc) {
		return
	}
	id, err := uuid.Parse(req.PathValue("id"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid webhook id", nil))
		return
	}
	if err := r.svc.Webhooks.DeleteWebhook(req.Context(), pc, id); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "deleted", "id": id.String()})
}

package httpapi

import (
	"encoding/json"
	"io"
	"net/http"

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

// decodeUpdateWebhookRequest parses the JSON body of PATCH /api/v1/webhooks/{id}. Omitted fields
// stay nil so the service can tell "leave unchanged" from an explicit zero value.
func decodeUpdateWebhookRequest(r io.Reader) (events.UpdateWebhookInput, error) {
	var body struct {
		Name             *string   `json:"name"`
		TargetURL        *string   `json:"target_url"`
		SubscribedEvents *[]string `json:"subscribed_events"`
		Enabled          *bool     `json:"enabled"`
	}
	if err := json.NewDecoder(r).Decode(&body); err != nil {
		return events.UpdateWebhookInput{}, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid JSON", nil)
	}
	return events.UpdateWebhookInput{
		Name:             body.Name,
		TargetURL:        body.TargetURL,
		SubscribedEvents: body.SubscribedEvents,
		Enabled:          body.Enabled,
	}, nil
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

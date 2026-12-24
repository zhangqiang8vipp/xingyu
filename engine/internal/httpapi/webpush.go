package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
)

func (r *Router) webPushReadable(w http.ResponseWriter, pc *domain.PrincipalContext) bool {
	return r.tenantReadOK(w, pc, "knowledge:read")
}

func webPushWriterOK(w http.ResponseWriter, pc *domain.PrincipalContext) bool {
	if !pc.HasProfile("writer") {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil))
		return false
	}
	return true
}

func (r *Router) webPushPublicKey(w http.ResponseWriter, _ *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.webPushReadable(w, pc) {
		return
	}
	if r.svc.WebPush == nil || !r.svc.WebPush.Enabled() {
		domain.WriteJSON(w, http.StatusOK, map[string]any{"enabled": false, "public_key": ""})
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"enabled": true, "public_key": r.svc.WebPush.PublicKey()})
}

func (r *Router) upsertWebPushSubscription(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.webPushReadable(w, pc) {
		return
	}
	if !webPushWriterOK(w, pc) {
		return
	}
	if r.svc.WebPush == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "web push unavailable", nil))
		return
	}
	var in struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
		P256dh    string `json:"p256dh"`
		Auth      string `json:"auth"`
		UserAgent string `json:"user_agent"`
	}
	if err := decodeRequiredJSONBody(req.Body, compactMutationBodyBytes, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	p256dh := strings.TrimSpace(in.Keys.P256dh)
	if p256dh == "" {
		p256dh = strings.TrimSpace(in.P256dh)
	}
	auth := strings.TrimSpace(in.Keys.Auth)
	if auth == "" {
		auth = strings.TrimSpace(in.Auth)
	}
	ua := strings.TrimSpace(in.UserAgent)
	if ua == "" {
		ua = strings.TrimSpace(req.UserAgent())
	}
	sub, err := r.svc.WebPush.UpsertSubscription(req.Context(), pc.TenantID, pc.EffectiveUserID(), in.Endpoint, p256dh, auth, ua)
	if err != nil {
		switch {
		case errors.Is(err, events.ErrWebPushInvalidInput):
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, err.Error(), nil))
		case errors.Is(err, events.ErrWebPushEndpointTaken):
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusConflict, domain.ErrConflict, "push endpoint is already registered to another user", nil))
		case errors.Is(err, events.ErrWebPushSubscriptionLimit):
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusConflict, domain.ErrConflict, "too many push subscriptions for this user", nil))
		default:
			slog.Error("webpush subscription upsert failed", "request_id", pc.RequestID, "error", err)
			domain.WriteError(w, pc.RequestID, err)
		}
		return
	}
	domain.WriteJSON(w, http.StatusCreated, map[string]any{"subscription": sub, "enabled": r.svc.WebPush.Enabled()})
}

func (r *Router) listWebPushSubscriptions(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.webPushReadable(w, pc) {
		return
	}
	if r.svc.WebPush == nil {
		domain.WriteJSON(w, http.StatusOK, map[string]any{"enabled": false, "subscriptions": []any{}})
		return
	}
	subs, err := r.svc.WebPush.ListSubscriptions(req.Context(), pc.TenantID, pc.EffectiveUserID())
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"enabled": r.svc.WebPush.Enabled(), "subscriptions": subs})
}

func (r *Router) deleteWebPushSubscription(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.webPushReadable(w, pc) {
		return
	}
	if !webPushWriterOK(w, pc) {
		return
	}
	if r.svc.WebPush == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "web push unavailable", nil))
		return
	}
	id := uuid.Nil
	if rawID := strings.TrimSpace(req.URL.Query().Get("id")); rawID != "" {
		parsed, err := uuid.Parse(rawID)
		if err != nil || parsed == uuid.Nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid subscription id", nil))
			return
		}
		id = parsed
	}
	endpoint := strings.TrimSpace(req.URL.Query().Get("endpoint"))
	if id == uuid.Nil && endpoint == "" && req.Body != nil {
		var in struct {
			ID       string `json:"id"`
			Endpoint string `json:"endpoint"`
		}
		if err := decodeRequiredJSONBody(req.Body, compactMutationBodyBytes, &in); err == nil {
			if rawID := strings.TrimSpace(in.ID); rawID != "" {
				parsed, perr := uuid.Parse(rawID)
				if perr != nil || parsed == uuid.Nil {
					domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid subscription id", nil))
					return
				}
				id = parsed
			}
			if endpoint == "" {
				endpoint = strings.TrimSpace(in.Endpoint)
			}
		}
	}
	if id == uuid.Nil && endpoint == "" {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "id or endpoint is required", nil))
		return
	}
	if err := r.svc.WebPush.DeleteSubscription(req.Context(), pc.TenantID, pc.EffectiveUserID(), id, endpoint); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

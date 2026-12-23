package httpapi

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
)

func encodeNotificationCursor(at time.Time, id uuid.UUID) string {
	return events.EncodeNotificationCursor(at, id)
}

func decodeNotificationCursor(raw string) (time.Time, uuid.UUID, bool) {
	return events.DecodeNotificationCursor(raw)
}

// notificationListQuery is the parsed query string of GET /api/v1/notifications.
type notificationListQuery struct {
	UnreadOnly bool
	Limit      int
	BeforeAt   *time.Time
	BeforeID   *uuid.UUID
}

// parseNotificationListQuery parses unread_only, limit (default 50, clamped to 200; unusable values
// fall back to the default like other list endpoints) and the opaque keyset cursor.
func parseNotificationListQuery(q url.Values) (notificationListQuery, error) {
	out := notificationListQuery{Limit: events.NotificationListDefaultLimit}
	switch strings.ToLower(strings.TrimSpace(q.Get("unread_only"))) {
	case "true", "1", "yes":
		out.UnreadOnly = true
	}
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			if n > events.NotificationListMaxLimit {
				n = events.NotificationListMaxLimit
			}
			out.Limit = n
		}
	}
	if raw := strings.TrimSpace(q.Get("cursor")); raw != "" {
		at, id, ok := decodeNotificationCursor(raw)
		if !ok {
			return out, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil)
		}
		out.BeforeAt = &at
		out.BeforeID = &id
	}
	return out, nil
}

// notificationListResponse shapes a service page into the JSON body of GET /api/v1/notifications.
// The legacy "notifications" array stays the primary field; unread_count/has_more/next_cursor are additive.
func notificationListResponse(page *events.NotificationPage) map[string]any {
	list := page.Notifications
	if list == nil {
		list = []events.Notification{}
	}
	nextCursor := ""
	if page.HasMore && len(list) > 0 {
		last := list[len(list)-1]
		nextCursor = encodeNotificationCursor(last.CreatedAt, last.ID)
	}
	return map[string]any{
		"notifications": list,
		"unread_count":  page.UnreadCount,
		"has_more":      page.HasMore,
		"next_cursor":   nextCursor,
	}
}

// listNotifications handles GET /api/v1/notifications.
func (r *Router) listNotifications(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	q, err := parseNotificationListQuery(req.URL.Query())
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	page, err := r.svc.Webhooks.ListNotificationsPage(req.Context(), pc, events.NotificationListOptions{
		UnreadOnly: q.UnreadOnly,
		Limit:      q.Limit,
		BeforeAt:   q.BeforeAt,
		BeforeID:   q.BeforeID,
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, notificationListResponse(page))
}

// unreadNotificationCount handles GET /api/v1/notifications/unread-count. It is a lightweight badge
// endpoint that returns only {"unread_count": n} (same counter as the list's unread_count, never
// cached) so clients can poll for the badge without fetching notifications.
func (r *Router) unreadNotificationCount(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	unread, err := r.svc.Webhooks.CountUnread(req.Context(), pc)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"unread_count": unread})
}

// markAllNotificationsRead handles POST /api/v1/notifications/read-all.
func (r *Router) markAllNotificationsRead(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	marked, err := r.svc.Webhooks.MarkAllRead(req.Context(), pc)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "read", "marked": marked, "unread_count": 0})
}

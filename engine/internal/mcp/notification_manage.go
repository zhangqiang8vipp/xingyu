package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
)

// notificationManageTool exposes the in-app notification centre (REST: GET /api/v1/notifications,
// GET /api/v1/notifications/unread-count, POST /api/v1/notifications/{id}/read,
// POST /api/v1/notifications/read-all) to agents, so a delegate acting for the calling user can
// inspect and clear mention alerts without the Web UI.
func notificationManageTool() ToolDef {
	return ToolDef{
		Name:    "notification_manage",
		Title:   "站内通知（列表 / 未读数 / 标记已读 / 全部已读）",
		Profile: "writer",
		Toolset: "rooms",
		Description: "Use to read and clear in-app notifications of the calling user (for example conversation.mention alerts when another agent or human @-mentions you in a conversation). " +
			"action=list returns a newest-first page with notifications, unread_count, has_more and next_cursor; pass unread_only=true for unread items only, limit (1..200, default 50) and the previous next_cursor to page older items. " +
			"action=unread_count returns only the unread_count badge without loading any notifications (same counter as the REST endpoint GET /api/v1/notifications/unread-count); no other arguments are needed. " +
			"action=mark_read marks one notification_id read and returns the remaining unread_count; action=mark_all_read marks every unread notification read and returns marked. " +
			"Notifications are scoped to the calling principal; a missing or foreign notification_id returns notification not found. Cursors are opaque and shared with the REST endpoint.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action":          map[string]any{"type": "string", "enum": []string{"list", "unread_count", "mark_read", "mark_all_read"}},
				"unread_only":     map[string]any{"type": "boolean"},
				"limit":           map[string]any{"type": "integer"},
				"cursor":          map[string]any{"type": "string"},
				"notification_id": map[string]any{"type": "string"},
			},
			"required": []string{"action"},
		},
	}
}

// notificationListResult shapes a notification page for the MCP list action. It mirrors the REST
// response body (notifications/unread_count/has_more/next_cursor) so both paths are interchangeable.
func notificationListResult(page *events.NotificationPage) map[string]any {
	list := page.Notifications
	if list == nil {
		list = []events.Notification{}
	}
	nextCursor := ""
	if page.HasMore && len(list) > 0 {
		last := list[len(list)-1]
		nextCursor = events.EncodeNotificationCursor(last.CreatedAt, last.ID)
	}
	return map[string]any{
		"notifications": list,
		"unread_count":  page.UnreadCount,
		"has_more":      page.HasMore,
		"next_cursor":   nextCursor,
	}
}

func (s *Server) handleNotificationManage(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	var in struct {
		Action         string `json:"action"`
		UnreadOnly     bool   `json:"unread_only"`
		Limit          *int   `json:"limit"`
		Cursor         string `json:"cursor"`
		NotificationID string `json:"notification_id"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid arguments", nil)
	}
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action != "list" && action != "unread_count" && action != "mark_read" && action != "mark_all_read" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "action must be list, unread_count, mark_read or mark_all_read", nil)
	}

	// Validate parameters before the DB availability check so malformed calls fail deterministically.
	var (
		opts  events.NotificationListOptions
		notif uuid.UUID
	)
	switch action {
	case "list":
		limit, err := parseMCPLimit(in.Limit, events.NotificationListDefaultLimit, events.NotificationListMaxLimit)
		if err != nil {
			return nil, err
		}
		opts = events.NotificationListOptions{
			UnreadOnly: in.UnreadOnly,
			Limit:      limit,
		}
		if cur := strings.TrimSpace(in.Cursor); cur != "" {
			at, id, ok := events.DecodeNotificationCursor(cur)
			if !ok {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil)
			}
			opts.BeforeAt, opts.BeforeID = &at, &id
		}
	case "mark_read":
		id, err := uuid.Parse(strings.TrimSpace(in.NotificationID))
		if err != nil || id == uuid.Nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "notification_id must be a uuid", nil)
		}
		notif = id
	}
	if s.appPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}

	svc := events.NewWebhookService(s.appPool, nil)
	switch action {
	case "list":
		page, err := svc.ListNotificationsPage(ctx, pc, opts)
		if err != nil {
			return nil, err
		}
		return notificationListResult(page), nil
	case "unread_count":
		unread, err := svc.CountUnread(ctx, pc)
		if err != nil {
			return nil, err
		}
		return map[string]any{"unread_count": unread}, nil
	case "mark_read":
		unread, err := svc.MarkReadCounted(ctx, pc, notif)
		if err != nil {
			return nil, err
		}
		return map[string]any{"status": "read", "notification_id": notif.String(), "unread_count": unread}, nil
	case "mark_all_read":
		marked, err := svc.MarkAllRead(ctx, pc)
		if err != nil {
			return nil, err
		}
		return map[string]any{"status": "read", "marked": marked, "unread_count": 0}, nil
	}
	return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "action must be list, unread_count, mark_read or mark_all_read", nil)
}

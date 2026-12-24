package events

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

const (
	// NotificationListDefaultLimit is the page size used when the caller does not pass limit.
	NotificationListDefaultLimit = 50
	// NotificationListMaxLimit caps the page size accepted from callers.
	NotificationListMaxLimit = 200
)

// NotificationListOptions controls keyset pagination of the in-app notification centre.
// BeforeAt/BeforeID form an exclusive (created_at, id) keyset cursor; both must be set to take effect.
type NotificationListOptions struct {
	UnreadOnly bool
	Limit      int
	BeforeAt   *time.Time
	BeforeID   *uuid.UUID
}

// NotificationPage is one newest-first page of notifications plus the recipient's unread badge count.
// UnreadCount always reflects every unread notification of the recipient, independent of the
// unread_only filter and cursor of this page.
type NotificationPage struct {
	Notifications []Notification
	UnreadCount   int64
	HasMore       bool
}

// normalizeNotificationLimit clamps a caller supplied page size into [1, NotificationListMaxLimit],
// falling back to NotificationListDefaultLimit for non-positive values.
func normalizeNotificationLimit(limit int) int {
	if limit <= 0 {
		return NotificationListDefaultLimit
	}
	if limit > NotificationListMaxLimit {
		return NotificationListMaxLimit
	}
	return limit
}

// EncodeNotificationCursor encodes a (created_at, id) keyset position as an opaque cursor string.
// The format is shared by REST and MCP callers so cursors interoperate between both paths.
func EncodeNotificationCursor(at time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "|" + id.String()))
}

// DecodeNotificationCursor parses an opaque cursor produced by EncodeNotificationCursor.
// NotificationCursorMaxBytes bounds the opaque keyset cursor accepted by DecodeNotificationCursor.
// A legit cursor is ~60 bytes (RFC3339Nano timestamp + uuid, base64url); anything longer is
// rejected before decoding so oversized query strings never reach the base64 decoder.
const NotificationCursorMaxBytes = 256

func DecodeNotificationCursor(raw string) (time.Time, uuid.UUID, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > NotificationCursorMaxBytes {
		return time.Time{}, uuid.Nil, false
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return time.Time{}, uuid.Nil, false
	}
	ts, idPart, ok := strings.Cut(string(b), "|")
	if !ok {
		return time.Time{}, uuid.Nil, false
	}
	at, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return time.Time{}, uuid.Nil, false
	}
	id, err := uuid.Parse(idPart)
	if err != nil {
		return time.Time{}, uuid.Nil, false
	}
	return at, id, true
}

// NormalizeNotificationLimit is the exported form of normalizeNotificationLimit for callers
// outside this package (e.g. the MCP notification tool).
func NormalizeNotificationLimit(limit int) int {
	return normalizeNotificationLimit(limit)
}

// MarkReadCounted marks one notification of the caller as read and returns the caller's remaining
// unread count in the same transaction. A missing or foreign notification yields a 404 error.
func (w *WebhookService) MarkReadCounted(ctx context.Context, pc *domain.PrincipalContext, id uuid.UUID) (int64, error) {
	var unread int64
	err := w.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE notifications SET is_read = TRUE WHERE id = $1 AND recipient_id = $2`, id, pc.EffectiveUserID())
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "notification not found", nil)
		}
		return tx.QueryRow(ctx, `
			SELECT COUNT(*) FROM notifications WHERE recipient_id = $1 AND is_read = FALSE
		`, pc.EffectiveUserID()).Scan(&unread)
	})
	if err != nil {
		return 0, err
	}
	return unread, nil
}

// CountUnread returns the caller's total unread in-app notifications without loading any rows.
// It backs the lightweight badge endpoint GET /api/v1/notifications/unread-count and matches the
// unread_count reported by ListNotificationsPage / MarkReadCounted for the same principal.
func (w *WebhookService) CountUnread(ctx context.Context, pc *domain.PrincipalContext) (int64, error) {
	if w == nil || w.appPool == nil {
		return 0, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	var unread int64
	err := w.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT COUNT(*) FROM notifications WHERE recipient_id = $1 AND is_read = FALSE
		`, pc.EffectiveUserID()).Scan(&unread)
	})
	if err != nil {
		return 0, err
	}
	return unread, nil
}

// ListNotificationsPage returns a newest-first (created_at DESC, id DESC) page of the caller's
// in-app notifications together with the caller's total unread count.
func (w *WebhookService) ListNotificationsPage(ctx context.Context, pc *domain.PrincipalContext, opts NotificationListOptions) (*NotificationPage, error) {
	limit := normalizeNotificationLimit(opts.Limit)
	var beforeAt any
	var beforeID any
	if opts.BeforeAt != nil && opts.BeforeID != nil {
		beforeAt = *opts.BeforeAt
		beforeID = *opts.BeforeID
	}
	page := &NotificationPage{Notifications: []Notification{}}
	err := w.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, event_type, title, body, resource_type, resource_id, is_read, created_at
			FROM notifications
			WHERE recipient_id = $1
			  AND ($2 = FALSE OR is_read = FALSE)
			  AND ($3::timestamptz IS NULL OR (created_at, id) < ($3::timestamptz, $4::uuid))
			ORDER BY created_at DESC, id DESC
			LIMIT $5
		`, pc.EffectiveUserID(), opts.UnreadOnly, beforeAt, beforeID, limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var n Notification
			if err := rows.Scan(&n.ID, &n.EventType, &n.Title, &n.Body, &n.ResourceType, &n.ResourceID, &n.IsRead, &n.CreatedAt); err != nil {
				return err
			}
			page.Notifications = append(page.Notifications, n)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(page.Notifications) > limit {
			page.HasMore = true
			page.Notifications = page.Notifications[:limit]
		}
		return tx.QueryRow(ctx, `
			SELECT COUNT(*) FROM notifications WHERE recipient_id = $1 AND is_read = FALSE
		`, pc.EffectiveUserID()).Scan(&page.UnreadCount)
	})
	if err != nil {
		return nil, err
	}
	return page, nil
}

// MarkAllRead marks every unread notification of the caller as read and returns how many rows changed.
func (w *WebhookService) MarkAllRead(ctx context.Context, pc *domain.PrincipalContext) (int64, error) {
	var marked int64
	err := w.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE notifications SET is_read = TRUE WHERE recipient_id = $1 AND is_read = FALSE
		`, pc.EffectiveUserID())
		if err != nil {
			return err
		}
		marked = tag.RowsAffected()
		return nil
	})
	return marked, err
}

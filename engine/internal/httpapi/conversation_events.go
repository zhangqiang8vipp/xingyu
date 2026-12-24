package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// conversationEventRow is one entry of the group management audit log.
type conversationEventRow struct {
	ID             uuid.UUID       `json:"id"`
	ConversationID uuid.UUID       `json:"conversation_id"`
	ActorType      string          `json:"actor_type"`
	ActorID        string          `json:"actor_id"`
	ActorName      string          `json:"actor_name,omitempty"`
	Action         string          `json:"action"`
	TargetType     string          `json:"target_type,omitempty"`
	TargetID       string          `json:"target_id,omitempty"`
	Detail         json.RawMessage `json:"detail,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
}

// recordConversationEvent appends an audit entry inside the caller's transaction.
// Audit writes are best-effort: a failure here must never abort the governance action.
func (r *Router) recordConversationEvent(ctx context.Context, tx pgx.Tx, tenantID, convID uuid.UUID, pc *domain.PrincipalContext, action, targetType, targetID string, detail map[string]any) {
	actorType := "human"
	actorID := pc.EffectiveUserID().String()
	if pc.ActorType == "agent" {
		actorType = "agent"
		actorID = pc.ActorID.String()
	}
	raw := []byte("{}")
	if len(detail) > 0 {
		if b, err := json.Marshal(detail); err == nil {
			raw = b
		}
	}
	_, _ = tx.Exec(ctx, `
		INSERT INTO agent_conversation_events (tenant_id, conversation_id, actor_type, actor_id, action, target_type, target_id, detail)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb)
	`, tenantID, convID, actorType, actorID, action, targetType, targetID, string(raw))
}

const (
	conversationEventsDefaultLimit = 50
	conversationEventsMaxLimit     = 200
)

// parseConversationEventLimit mirrors MCP conversation_manage action=list_events:
// absent defaults to 50; an explicit value must be an integer in [1, 200].
func parseConversationEventLimit(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return conversationEventsDefaultLimit, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 1 || v > conversationEventsMaxLimit {
		return 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "limit must be between 1 and 200", nil)
	}
	return v, nil
}

func parseConversationEventBefore(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "before must be RFC3339", nil)
	}
	return &t, nil
}

// parseConversationEventCursor parses the optional paging selector of the audit log: either
// the legacy before=<RFC3339> (strictly older timestamps) or the opaque (created_at, id)
// cursor returned as next_cursor by a previous page (same encoding as notifications, so
// events that share a timestamp are never skipped or repeated). Passing both is rejected.
func parseConversationEventCursor(rawBefore, rawCursor string) (*time.Time, *uuid.UUID, error) {
	before, err := parseConversationEventBefore(rawBefore)
	if err != nil {
		return nil, nil, err
	}
	cursor := strings.TrimSpace(rawCursor)
	if cursor == "" {
		return before, nil, nil
	}
	if before != nil {
		return nil, nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "cursor and before cannot be combined", nil)
	}
	at, id, ok := decodeNotificationCursor(cursor)
	if !ok {
		return nil, nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil)
	}
	return &at, &id, nil
}

func (r *Router) listConversationEvents(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	q := req.URL.Query()
	limit, err := parseConversationEventLimit(q.Get("limit"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	before, beforeID, err := parseConversationEventCursor(q.Get("before"), q.Get("cursor"))
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	var list []conversationEventRow
	hasMore := false
	convID := ""
	room := ""
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		c, err := r.requireConversationMember(req, tx, pc, req.PathValue("id"))
		if err != nil {
			return err
		}
		if c.Kind == "group" && !c.canManageGroup() {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can view audit events", nil)
		}
		convID = c.ID.String()
		room = c.Room
		rows, err := tx.Query(req.Context(), `
			SELECT e.id, e.conversation_id, e.actor_type, e.actor_id, COALESCE(p.display_name, ''),
			       e.action, e.target_type, e.target_id, e.detail, e.created_at
			FROM agent_conversation_events e
			LEFT JOIN principals p ON e.actor_type = 'human' AND p.id::text = e.actor_id
			WHERE e.tenant_id = $1 AND e.conversation_id = $2
			  AND ($3::timestamptz IS NULL OR e.created_at < $3 OR ($4::uuid IS NOT NULL AND e.created_at = $3 AND e.id < $4))
			ORDER BY e.created_at DESC, e.id DESC
			LIMIT $5
		`, pc.TenantID, c.ID, before, beforeID, limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		list = []conversationEventRow{}
		for rows.Next() {
			if len(list) >= limit {
				hasMore = true
				break
			}
			var ev conversationEventRow
			var detail []byte
			if err := rows.Scan(&ev.ID, &ev.ConversationID, &ev.ActorType, &ev.ActorID, &ev.ActorName,
				&ev.Action, &ev.TargetType, &ev.TargetID, &detail, &ev.CreatedAt); err != nil {
				return err
			}
			if len(detail) > 0 {
				ev.Detail = json.RawMessage(detail)
			}
			list = append(list, ev)
		}
		return rows.Err()
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	nextBefore := ""
	nextCursor := ""
	if hasMore && len(list) > 0 {
		last := list[len(list)-1]
		nextBefore = last.CreatedAt.UTC().Format(time.RFC3339Nano)
		nextCursor = encodeNotificationCursor(last.CreatedAt, last.ID)
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"data":            list,
		"conversation_id": convID,
		"room":            room,
		"count":           len(list),
		"limit":           limit,
		"has_more":        hasMore,
		"next_before":     nextBefore,
		"next_cursor":     nextCursor,
	})
}

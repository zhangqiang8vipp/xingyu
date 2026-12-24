package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
)

// conversationAuditEventRow mirrors one entry of the REST group management audit log
// (GET /api/v1/conversations/{id}/events).
type conversationAuditEventRow struct {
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

const (
	conversationEventsDefaultLimit = 50
	conversationEventsMaxLimit     = 200
)

// parseConversationEventsArgs validates list_events arguments without touching the database so
// malformed calls fail with a deterministic 400 even when the DB is unavailable. Paging takes
// either the legacy before=<RFC3339> (strictly older timestamps) or the opaque (created_at, id)
// cursor returned as next_cursor by a previous page (same encoding as REST and notifications);
// passing both is rejected.
func parseConversationEventsArgs(rawBefore, rawCursor string, rawLimit *int) (*time.Time, *uuid.UUID, int, error) {
	limit := conversationEventsDefaultLimit
	if rawLimit != nil {
		if *rawLimit < 1 || *rawLimit > conversationEventsMaxLimit {
			return nil, nil, 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "limit must be between 1 and 200", nil)
		}
		limit = *rawLimit
	}
	var before *time.Time
	var beforeID *uuid.UUID
	if s := strings.TrimSpace(rawBefore); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return nil, nil, 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "before must be RFC3339", nil)
		}
		before = &t
	}
	if c := strings.TrimSpace(rawCursor); c != "" {
		if before != nil {
			return nil, nil, 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "cursor and before cannot be combined", nil)
		}
		at, id, ok := events.DecodeNotificationCursor(c)
		if !ok {
			return nil, nil, 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil)
		}
		before, beforeID = &at, &id
	}
	return before, beforeID, limit, nil
}

// conversationAuditGate enforces the REST listConversationEvents rule: in a group only the
// owner or an admin (human principal or from_agent role) may read the audit log; in a DM any
// member may.
func conversationAuditGate(t *conversationManageTarget) error {
	if t.Kind == "group" && conversationRoleRank(t.Role) < conversationRoleRank("admin") {
		return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can view audit events", nil)
	}
	return nil
}

// conversationManageListEvents mirrors GET /api/v1/conversations/{id}/events: newest-first
// audit rows of the group management log (role changes, invites, pins, edits, retractions...),
// paged with before=<RFC3339 of the oldest row of the previous page> or the opaque
// (created_at, id) cursor returned as next_cursor (interoperable with REST). The response
// carries next_before and next_cursor when has_more is true so an agent can walk older pages.
func (s *Server) conversationManageListEvents(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent, rawBefore, rawCursor string, rawLimit *int) (any, error) {
	before, beforeID, limit, err := parseConversationEventsArgs(rawBefore, rawCursor, rawLimit)
	if err != nil {
		return nil, err
	}
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	var target conversationManageTarget
	list := make([]conversationAuditEventRow, 0)
	hasMore := false
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		t, lerr := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if lerr != nil {
			return lerr
		}
		if err := conversationAuditGate(t); err != nil {
			return err
		}
		target = *t
		rows, qerr := tx.Query(ctx, `
			SELECT e.id, e.conversation_id, e.actor_type, e.actor_id, COALESCE(p.display_name, ''),
			       e.action, e.target_type, e.target_id, e.detail, e.created_at
			FROM agent_conversation_events e
			LEFT JOIN principals p ON e.actor_type = 'human' AND p.id::text = e.actor_id
			WHERE e.tenant_id = $1 AND e.conversation_id = $2
			  AND ($3::timestamptz IS NULL OR e.created_at < $3 OR ($4::uuid IS NOT NULL AND e.created_at = $3 AND e.id < $4))
			ORDER BY e.created_at DESC, e.id DESC
			LIMIT $5
		`, pc.TenantID, t.ID, before, beforeID, limit+1)
		if qerr != nil {
			return qerr
		}
		defer rows.Close()
		for rows.Next() {
			if len(list) >= limit {
				hasMore = true
				break
			}
			var ev conversationAuditEventRow
			var detail []byte
			if serr := rows.Scan(&ev.ID, &ev.ConversationID, &ev.ActorType, &ev.ActorID, &ev.ActorName,
				&ev.Action, &ev.TargetType, &ev.TargetID, &detail, &ev.CreatedAt); serr != nil {
				return serr
			}
			if len(detail) > 0 {
				ev.Detail = json.RawMessage(detail)
			}
			list = append(list, ev)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	nextBefore := ""
	nextCursor := ""
	if hasMore && len(list) > 0 {
		last := list[len(list)-1]
		nextBefore = last.CreatedAt.UTC().Format(time.RFC3339Nano)
		nextCursor = events.EncodeNotificationCursor(last.CreatedAt, last.ID)
	}
	return map[string]any{
		"conversation_id": target.ID.String(),
		"room":            target.Room,
		"events":          list,
		"count":           len(list),
		"has_more":        hasMore,
		"next_before":     nextBefore,
		"next_cursor":     nextCursor,
	}, nil
}

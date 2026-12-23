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
// malformed calls fail with a deterministic 400 even when the DB is unavailable.
func parseConversationEventsArgs(rawBefore string, rawLimit *int) (*time.Time, int, error) {
	limit := conversationEventsDefaultLimit
	if rawLimit != nil {
		if *rawLimit < 1 || *rawLimit > conversationEventsMaxLimit {
			return nil, 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "limit must be between 1 and 200", nil)
		}
		limit = *rawLimit
	}
	var before *time.Time
	if s := strings.TrimSpace(rawBefore); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return nil, 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "before must be RFC3339", nil)
		}
		before = &t
	}
	return before, limit, nil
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
// paged with before=<RFC3339 of the oldest row of the previous page>. The response carries
// next_before when has_more is true so an agent can walk older pages.
func (s *Server) conversationManageListEvents(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent, rawBefore string, rawLimit *int) (any, error) {
	before, limit, err := parseConversationEventsArgs(rawBefore, rawLimit)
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
			  AND ($3::timestamptz IS NULL OR e.created_at < $3)
			ORDER BY e.created_at DESC, e.id DESC
			LIMIT $4
		`, pc.TenantID, t.ID, before, limit+1)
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
	if hasMore && len(list) > 0 {
		nextBefore = list[len(list)-1].CreatedAt.UTC().Format(time.RFC3339Nano)
	}
	return map[string]any{
		"conversation_id": target.ID.String(),
		"room":            target.Room,
		"events":          list,
		"count":           len(list),
		"has_more":        hasMore,
		"next_before":     nextBefore,
	}, nil
}

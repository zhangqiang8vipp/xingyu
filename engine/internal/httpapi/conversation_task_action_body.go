package httpapi

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/mcp"
)

// conversationTaskActionBodyMaxBytes bounds the optional JSON body accepted by the REST
// single-task endpoints (POST /api/v1/conversations/{id}/messages/{messageID}/
// claim|complete|fail|retry|update|cancel), mirroring the REST batch claim body limit.
const conversationTaskActionBodyMaxBytes = 256 << 10

// conversationTaskActionMaxOutcomeRunes mirrors conversation_task's outcome bound so REST
// and MCP callers get identical validation.
const conversationTaskActionMaxOutcomeRunes = 500

// conversationTaskActionBody is the optional JSON body for one REST single-task action.
// It mirrors the MCP conversation_task parameters (lease_seconds on claim, dispatch_id and
// outcome on complete, outcome on fail, priority/due_at on update, handoff/usage bundle on
// complete/fail) so a worker driving tasks over REST gets the same lease override,
// stale-dispatch protection, scheduling controls, handoff bundle and failure recording as
// MCP callers.
type conversationTaskActionBody struct {
	DispatchID   string           `json:"dispatch_id"`
	Outcome      string           `json:"outcome"`
	LeaseSeconds *int             `json:"lease_seconds"`
	Priority     *int             `json:"priority"`
	DueAt        *string          `json:"due_at"`
	Handoff      *mcp.TaskHandoff `json:"handoff"`
	Usage        *mcp.TaskUsage   `json:"usage"`
}

// parsedConversationTaskAction is the validated, normalized optional body.
type parsedConversationTaskAction struct {
	DispatchID    uuid.UUID
	HasDispatchID bool
	Outcome       string
	LeaseSeconds  int
	LeaseOverride bool
	Priority      int
	HasPriority   bool
	DueAt         string
	HasDueAt      bool
	Handoff       map[string]any
	Usage         map[string]any
}

func conversationTaskActionErr(msg string) error {
	return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, msg, nil)
}

// validateConversationTaskActionBody validates the optional body of one REST task action
// before any DB access. An empty body keeps the historical defaults (15-minute lease,
// outcome succeeded/failed). Fields are only accepted by the action that uses them:
// dispatch_id only with complete, outcome only with complete or fail, lease_seconds only
// with claim, priority/due_at only with update, handoff only with complete, usage only with
// complete or fail. Bad values return 400 with the same wording as MCP conversation_task.
func validateConversationTaskActionBody(action string, in conversationTaskActionBody) (parsedConversationTaskAction, error) {
	defLease, _ := mcp.TaskLeaseSeconds(nil)
	out := parsedConversationTaskAction{LeaseSeconds: defLease}
	if raw := strings.TrimSpace(in.DispatchID); raw != "" {
		if action != "complete" {
			return out, conversationTaskActionErr("dispatch_id is only supported with action=complete")
		}
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			return out, conversationTaskActionErr("dispatch_id must be a uuid")
		}
		out.DispatchID, out.HasDispatchID = id, true
	}
	if outcome := strings.TrimSpace(in.Outcome); outcome != "" {
		if action != "complete" && action != "fail" {
			return out, conversationTaskActionErr("outcome is only supported with action=complete or action=fail")
		}
		if utf8.RuneCountInString(outcome) > conversationTaskActionMaxOutcomeRunes {
			return out, conversationTaskActionErr("outcome must be at most 500 characters")
		}
		out.Outcome = outcome
	}
	if in.LeaseSeconds != nil {
		if action != "claim" {
			return out, conversationTaskActionErr("lease_seconds is only supported with action=claim")
		}
		sec, err := mcp.TaskLeaseSeconds(in.LeaseSeconds)
		if err != nil {
			return out, err
		}
		out.LeaseSeconds, out.LeaseOverride = sec, true
	}
	if in.Priority != nil {
		if action != "update" {
			return out, conversationTaskActionErr("priority is only supported with action=update")
		}
		p, has, err := mcp.NormalizeTaskPriority(in.Priority)
		if err != nil {
			return out, err
		}
		out.Priority, out.HasPriority = p, has
	}
	if in.DueAt != nil {
		if action != "update" {
			return out, conversationTaskActionErr("due_at is only supported with action=update")
		}
		norm, err := mcp.NormalizeTaskDueAt(*in.DueAt)
		if err != nil {
			return out, err
		}
		out.DueAt, out.HasDueAt = norm, true
	}
	if action == "update" && !out.HasPriority && !out.HasDueAt {
		return out, conversationTaskActionErr("update requires priority and/or due_at")
	}
	if in.Handoff != nil {
		if action != "complete" {
			return out, conversationTaskActionErr("handoff is only supported with action=complete")
		}
		norm, err := mcp.NormalizeTaskHandoff(*in.Handoff)
		if err != nil {
			return out, err
		}
		out.Handoff = norm
	}
	if in.Usage != nil {
		if action != "complete" && action != "fail" {
			return out, conversationTaskActionErr("usage is only supported with action=complete or action=fail")
		}
		norm, err := mcp.NormalizeTaskUsage(*in.Usage)
		if err != nil {
			return out, err
		}
		out.Usage = norm
	}
	return out, nil
}

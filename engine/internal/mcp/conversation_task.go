package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// conversation_task SQL is kept in constants so the membership gate and the conversation-scoped
// transition statements stay reviewable (master plan §35).
const (
	// conversationTaskRoomLookupSQL resolves a room selector to one active conversation id.
	conversationTaskRoomLookupSQL = `SELECT id FROM agent_conversations
		WHERE tenant_id=$1 AND COALESCE(NULLIF(room,''),id::text)=$2 AND deleted_at IS NULL
		ORDER BY updated_at DESC LIMIT 1`
	// conversationTaskHumanMemberSQL gates a human caller (for_agent unset) on active membership.
	conversationTaskHumanMemberSQL = `SELECT 1 FROM agent_conversation_members
		WHERE tenant_id=$1 AND conversation_id=$2 AND member_type='human'
		  AND LOWER(member_id)=LOWER($3) AND left_at IS NULL LIMIT 1`
	// conversationTaskAgentMemberSQL gates a for_agent caller on active agent membership.
	conversationTaskAgentMemberSQL = `SELECT 1 FROM agent_conversation_members
		WHERE tenant_id=$1 AND conversation_id=$2 AND member_type='agent'
		  AND LOWER(member_id)=$3 AND left_at IS NULL LIMIT 1`
	conversationTaskClaimSQL = `UPDATE agent_room_messages
		SET status='claimed', updated_at=NOW(), claimed_by_node='',
		    metadata=((COALESCE(metadata,'{}'::jsonb) - 'completed_by_human' - 'completed_by_name' - 'completed_at' - 'last_error' - 'retry_after_epoch' - 'retry_backoff_seconds')
		      || jsonb_build_object('claimed_by_human',$2::text,'claimed_by_name',$3::text,'claimed_at',NOW()::text,
		        'dispatch_id',$6::text,'lease_seconds',$7::int,'lease_expires_at',(NOW()+make_interval(secs=>$7::int))::text))
		WHERE tenant_id=$1 AND id=$4 AND conversation_id=$5`
	conversationTaskCompleteSQL = `UPDATE agent_room_messages
		SET status='done', updated_at=NOW(),
		    metadata=(COALESCE(metadata,'{}'::jsonb) - 'retry_at' - 'retry_after_epoch' - 'retry_backoff_seconds') || jsonb_build_object('completed_by_human',$2::text,'completed_by_name',$3::text,'completed_at',NOW()::text)
		WHERE tenant_id=$1 AND id=$4 AND conversation_id=$5`
	conversationTaskFailSQL = `UPDATE agent_room_messages
		SET status='failed', updated_at=NOW(),
		    metadata=((COALESCE(metadata,'{}'::jsonb) - 'retry_after_epoch' - 'retry_backoff_seconds') || jsonb_build_object('failed_by_human',$2::text,'failed_by_name',$3::text,'failed_at',NOW()::text,'last_error',$5::text))
		WHERE tenant_id=$1 AND id=$4 AND conversation_id=$6`
	// conversationTaskRetrySQL clears the attempt and parks the task as blocked; the caller then
	// refreshes it to open or blocked based on dependencies and gates. Manual retry clears any
	// automatic lease-expiry backoff so the task is immediately claimable again.
	conversationTaskRetrySQL = `UPDATE agent_room_messages
		SET status='blocked', updated_at=NOW(), claimed_by_node='', claimed_at=NULL,
		    metadata=((COALESCE(metadata,'{}'::jsonb) - 'claimed_by_human' - 'claimed_by_name' - 'claimed_at' - 'completed_by_human' - 'completed_by_name' - 'completed_at' - 'dispatch_id' - 'lease_seconds' - 'lease_expires_at' - 'last_error' - 'retry_after_epoch' - 'retry_backoff_seconds')
		      || jsonb_build_object('retry_count', COALESCE((metadata->>'retry_count')::int,0)+1,'retried_at',NOW()::text))
		WHERE tenant_id=$1 AND id=$2 AND conversation_id=$3`
)

// buildConversationTaskListQuery returns the newest-first keyset-paginated task list query.
// beforeID/beforeAt (when non-nil) restrict rows to (created_at, id) older than the cursor; the
// caller fetches limit+1 rows to detect has_more.
func buildConversationTaskListQuery(tenantID, convID uuid.UUID, status, agent string, beforeID uuid.UUID, beforeAt time.Time, limit int) (string, []any) {
	where := "tenant_id=$1 AND conversation_id=$2 AND kind IN ('dispatch','handoff','question') AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE"
	args := []any{tenantID, convID}
	if status != "" {
		where += " AND status=$" + strconv.Itoa(len(args)+1)
		args = append(args, status)
	}
	if agent != "" {
		n := "$" + strconv.Itoa(len(args)+1)
		where += " AND ((COALESCE(to_agent,'')='' AND cardinality(to_agents)=0) OR LOWER(to_agent)=" + n +
			" OR EXISTS (SELECT 1 FROM unnest(to_agents) a WHERE LOWER(a)=" + n + ")" +
			" OR EXISTS (SELECT 1 FROM unnest(mentions) mm WHERE LOWER(mm)=" + n + "))"
		args = append(args, agent)
	}
	if beforeID != uuid.Nil {
		where += " AND (created_at, id) < ($" + strconv.Itoa(len(args)+1) + ", $" + strconv.Itoa(len(args)+2) + ")"
		args = append(args, beforeAt, beforeID)
	}
	args = append(args, limit+1)
	query := `SELECT id, kind, status, COALESCE(body,''), COALESCE(to_agent,''), to_agents, COALESCE(NULLIF((metadata->>'claimed_by_name'),''), COALESCE(metadata->>'claimed_by_human','')), COALESCE(NULLIF((metadata->>'completed_by_name'),''), COALESCE(metadata->>'completed_by_human','')), COALESCE((metadata->>'retry_count')::int, 0), created_at, updated_at, depends_on, COALESCE(metadata->>'dispatch_id',''), COALESCE(metadata->>'lease_expires_at',''), CASE WHEN COALESCE(metadata->>'priority','') ~ '^[1-5]$' THEN (metadata->>'priority')::int ELSE 3 END, COALESCE(metadata->>'due_at',''), metadata->'handoff', metadata->'usage', COALESCE((metadata->>'canceled')::boolean, FALSE), COALESCE(metadata->>'retry_after_epoch','')
		FROM agent_room_messages WHERE ` + where + ` ORDER BY created_at DESC, id DESC LIMIT $` + strconv.Itoa(len(args))
	return query, args
}

// handleConversationTask lists task cards or advances one through
// open -> claimed -> done | failed | blocked, and manages decision gates.
// It mirrors the REST task lifecycle (which requires active conversation membership) so an agent
// brought back online can drain its queue via MCP without seeing or mutating other conversations.
// The conversation is selected by conversation_id or room; non-members get conversation not found.
func (s *Server) handleConversationTask(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	if !s.featureEnabled(ctx, pc, "conv_tasks") {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "feature disabled: conv_tasks", nil)
	}
	var in struct {
		ConversationID string       `json:"conversation_id"`
		Room           string       `json:"room"`
		Action         string       `json:"action"`
		MessageID      string       `json:"message_id"`
		MessageIDs     []string     `json:"message_ids"`
		Status         string       `json:"status"`
		ForAgent       string       `json:"for_agent"`
		Before         string       `json:"before"`
		Limit          *int         `json:"limit"`
		LeaseSeconds   *int         `json:"lease_seconds"`
		DispatchID     string       `json:"dispatch_id"`
		Outcome        string       `json:"outcome"`
		Question       string       `json:"question"`
		Options        []string     `json:"options"`
		GateID         string       `json:"gate_id"`
		Resolution     string       `json:"resolution"`
		WaitSeconds    *int         `json:"wait_seconds"`
		Priority       *int         `json:"priority"`
		DueAt          *string      `json:"due_at"`
		Handoff        *TaskHandoff `json:"handoff"`
		Usage          *TaskUsage   `json:"usage"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid arguments", nil)
	}
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action == "" {
		action = "list"
	}
	switch action {
	case "list", "claim", "complete", "fail", "retry", "gate_create", "gate_resolve", "reclaim", "stats", "dispatches", "update", "cancel":
	default:
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "unsupported task action (list|claim|complete|fail|retry|gate_create|gate_resolve|reclaim|stats|dispatches|update|cancel)", nil)
	}
	status := strings.ToLower(strings.TrimSpace(in.Status))
	if action == "list" && status != "" && !isValidTaskStatus(status) {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid status (open|blocked|claimed|done|failed)", nil)
	}
	leaseSec, leaseErr := taskLeaseSeconds(in.LeaseSeconds)
	if leaseErr != nil {
		return nil, leaseErr
	}
	outcome := strings.TrimSpace(in.Outcome)
	if len([]rune(outcome)) > 500 {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "outcome must be at most 500 characters", nil)
	}
	question := strings.TrimSpace(in.Question)
	options := make([]string, 0, len(in.Options))
	if action == "gate_create" {
		if question == "" || len([]rune(question)) > 500 {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "question is required and must be at most 500 characters", nil)
		}
		if len(in.Options) > maxGateOptions {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "options accepts at most 8 items", nil)
		}
		for _, opt := range in.Options {
			v := strings.TrimSpace(opt)
			if v == "" || len([]rune(v)) > 120 {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "each gate option must be 1..120 characters", nil)
			}
			options = append(options, v)
		}
	}
	resolution := strings.TrimSpace(in.Resolution)
	if action == "gate_resolve" && (resolution == "" || len([]rune(resolution)) > 120) {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "resolution is required and must be at most 120 characters", nil)
	}
	convID := uuid.Nil
	hasConvID := false
	if idStr := strings.TrimSpace(in.ConversationID); idStr != "" {
		id, err := uuid.Parse(idStr)
		if err != nil || id == uuid.Nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "conversation_id must be a uuid", nil)
		}
		convID, hasConvID = id, true
	}
	roomSel := strings.TrimSpace(in.Room)
	if !hasConvID && roomSel == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "conversation_id or room is required", nil)
	}
	msgID := uuid.Nil
	if action != "list" && action != "reclaim" && action != "gate_resolve" && action != "stats" && action != "dispatches" && action != "claim" {
		id, err := uuid.Parse(strings.TrimSpace(in.MessageID))
		if err != nil || id == uuid.Nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "message_id must be a uuid", nil)
		}
		msgID = id
	}
	if action == "claim" {
		if rawID := strings.TrimSpace(in.MessageID); rawID != "" {
			id, err := uuid.Parse(rawID)
			if err != nil || id == uuid.Nil {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "message_id must be a uuid", nil)
			}
			msgID = id
		}
	}
	if action == "dispatches" && strings.TrimSpace(in.MessageID) != "" {
		id, err := uuid.Parse(strings.TrimSpace(in.MessageID))
		if err != nil || id == uuid.Nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "message_id must be a uuid", nil)
		}
		msgID = id
	}
	explicitIDs, idsErr := parseTaskMessageIDs(in.MessageIDs)
	if idsErr != nil {
		return nil, idsErr
	}
	if len(explicitIDs) > 0 {
		if action != "claim" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "message_ids is only supported with action=claim", nil)
		}
		if msgID != uuid.Nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "pass either message_id or message_ids, not both", nil)
		}
	}
	// P2 control bundle: long-poll wait, scheduling priority/deadline, structured handoff,
	// and usage/cost reporting. Validate everything before touching the database.
	waitSec := 0
	if in.WaitSeconds != nil {
		if action != "claim" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "wait_seconds is only supported with action=claim", nil)
		}
		if *in.WaitSeconds < 0 || *in.WaitSeconds > 25 {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "wait_seconds must be between 0 and 25", nil)
		}
		if msgID != uuid.Nil || len(explicitIDs) > 0 {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "wait_seconds is only supported for batch claim without message_id or message_ids", nil)
		}
		waitSec = *in.WaitSeconds
	}
	updatePriority, hasUpdatePriority, prioErr := NormalizeTaskPriority(in.Priority)
	if prioErr != nil {
		if action != "update" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "priority is only supported with action=update (set it on task creation with room_post)", nil)
		}
		return nil, prioErr
	}
	if hasUpdatePriority && action != "update" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "priority is only supported with action=update (set it on task creation with room_post)", nil)
	}
	updateDueAt := ""
	hasUpdateDueAt := false
	if in.DueAt != nil {
		if action != "update" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "due_at is only supported with action=update (set it on task creation with room_post)", nil)
		}
		normDue, derr := NormalizeTaskDueAt(*in.DueAt)
		if derr != nil {
			return nil, derr
		}
		updateDueAt = normDue
		hasUpdateDueAt = true
	}
	if action == "update" && !hasUpdatePriority && !hasUpdateDueAt {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "update requires priority and/or due_at", nil)
	}
	var handoffMap map[string]any
	if in.Handoff != nil {
		if action != "complete" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "handoff is only supported with action=complete", nil)
		}
		norm, herr := NormalizeTaskHandoff(*in.Handoff)
		if herr != nil {
			return nil, herr
		}
		handoffMap = norm
	}
	var usageMap map[string]any
	if in.Usage != nil {
		if action != "complete" && action != "fail" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "usage is only supported with action=complete or action=fail", nil)
		}
		norm, uerr := NormalizeTaskUsage(*in.Usage)
		if uerr != nil {
			return nil, uerr
		}
		usageMap = norm
	}
	gateID := uuid.Nil
	if action == "gate_resolve" {
		id, err := uuid.Parse(strings.TrimSpace(in.GateID))
		if err != nil || id == uuid.Nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "gate_id must be a uuid", nil)
		}
		gateID = id
	}
	limit := 50
	if in.Limit != nil {
		if *in.Limit < 1 || *in.Limit > 200 {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "limit must be between 1 and 200", nil)
		}
		limit = *in.Limit
	}
	batchClaim := action == "claim" && msgID == uuid.Nil
	claimLimit := 1
	if action == "claim" && in.Limit != nil {
		if *in.Limit < 1 || *in.Limit > 50 {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "claim limit must be between 1 and 50", nil)
		}
		claimLimit = *in.Limit
	}
	beforeID := uuid.Nil
	if action == "list" {
		if b := strings.TrimSpace(in.Before); b != "" {
			id, err := uuid.Parse(b)
			if err != nil || id == uuid.Nil {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "before must be a uuid", nil)
			}
			beforeID = id
		}
	}
	agent, agentErr := parseMCPAgentHandle("for_agent", in.ForAgent)
	if agentErr != nil {
		return nil, agentErr
	}
	if s.appPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	result := map[string]any{}
	eventKind := ""
	var eventAt time.Time
	var batchItems []map[string]any
	waitStart := time.Now()
	waitDeadline := waitStart.Add(time.Duration(waitSec) * time.Second)
	var err error
	// Long polling: batch claim retries in short, transaction-free intervals until a task
	// shows up or wait_seconds elapses, so workers do not need to hot-loop the API.
	for {
		result = map[string]any{}
		eventKind = ""
		eventAt = time.Time{}
		batchItems = nil
		err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			// Lazy lease sweep: expired dispatch attempts are abandoned and their tasks reopened.
			reclaimed, rerr := reclaimStaleTasksTx(ctx, tx, pc.TenantID)
			if rerr != nil {
				return rerr
			}
			if !hasConvID {
				err := tx.QueryRow(ctx, conversationTaskRoomLookupSQL, pc.TenantID, roomSel).Scan(&convID)
				if errors.Is(err, pgx.ErrNoRows) {
					return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
				}
				if err != nil {
					return err
				}
			}
			var room string
			err := tx.QueryRow(ctx, `SELECT COALESCE(NULLIF(room,''), id::text) FROM agent_conversations WHERE tenant_id=$1 AND id=$2 AND deleted_at IS NULL`, pc.TenantID, convID).Scan(&room)
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
			}
			if err != nil {
				return err
			}
			if room == "" {
				room = convID.String()
			}
			// Membership gate: for_agent requires that agent to be an active member; otherwise the
			// calling human principal must be one. Non-members get not found so ids cannot be probed.
			var one int
			var gateErr error
			if agent != "" {
				gateErr = tx.QueryRow(ctx, conversationTaskAgentMemberSQL, pc.TenantID, convID, agent).Scan(&one)
			} else {
				gateErr = tx.QueryRow(ctx, conversationTaskHumanMemberSQL, pc.TenantID, convID, pc.EffectiveUserID().String()).Scan(&one)
			}
			if errors.Is(gateErr, pgx.ErrNoRows) {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
			}
			if gateErr != nil {
				return gateErr
			}
			if action == "reclaim" {
				result = map[string]any{"conversation_id": convID.String(), "room": room, "action": "reclaim", "reclaimed": reclaimed}
				return nil
			}
			if action == "stats" {
				stats, serr := TaskStatsTx(ctx, tx, pc.TenantID, convID)
				if serr != nil {
					return serr
				}
				stats["room"] = room
				stats["reclaimed"] = reclaimed
				result = stats
				return nil
			}
			if action == "dispatches" {
				items, derr := ListTaskDispatchesTx(ctx, tx, pc.TenantID, convID, msgID, limit)
				if derr != nil {
					return derr
				}
				out := map[string]any{
					"conversation_id": convID.String(), "room": room, "action": "dispatches",
					"dispatches": items, "total": len(items), "limit": limit,
					"hint": "Dispatch attempts are newest first; pass message_id to narrow to one task card.",
				}
				if msgID != uuid.Nil {
					out["task_id"] = msgID.String()
				}
				result = out
				return nil
			}
			if batchClaim {
				displayName := ""
				_ = tx.QueryRow(ctx, `SELECT display_name FROM principals WHERE id=$1`, pc.EffectiveUserID()).Scan(&displayName)
				if displayName == "" {
					displayName = pc.EffectiveUserID().String()
				}
				claimed, cerr := ClaimNextOpenTasksTx(ctx, tx, pc.TenantID, convID, agent, claimLimit, pc.EffectiveUserID(), displayName, leaseSec, explicitIDs)
				if cerr != nil {
					return cerr
				}
				if _, uerr := tx.Exec(ctx, `UPDATE agent_conversations SET updated_at=NOW() WHERE id=$1 AND tenant_id=$2`, convID, pc.TenantID); uerr != nil {
					return uerr
				}
				batchItems = claimed
				result = map[string]any{
					"conversation_id": convID.String(), "room": room, "action": "claim",
					"claimed": len(claimed), "tasks": claimed, "lease_seconds": leaseSec, "reclaimed": reclaimed,
					"hint": "Batch claim: without message_id/message_ids it drains up to limit highest-priority open tasks addressed to for_agent (or broadcast) using SKIP LOCKED; pass message_ids[] to claim specific tasks atomically; pass wait_seconds (0..25) to long-poll when the queue is empty.",
				}
				return nil
			}
			if action == "gate_resolve" {
				var taskID uuid.UUID
				var gstatus, existingResolution string
				var optionsBytes []byte
				gerr := tx.QueryRow(ctx, `
				SELECT task_id, status, COALESCE(resolution,''), options
				FROM agent_task_gates
				WHERE tenant_id=$1 AND id=$2 AND conversation_id=$3
				FOR UPDATE`, pc.TenantID, gateID, convID).Scan(&taskID, &gstatus, &existingResolution, &optionsBytes)
				if errors.Is(gerr, pgx.ErrNoRows) {
					return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "gate not found", nil)
				}
				if gerr != nil {
					return gerr
				}
				var gateOptions []string
				_ = json.Unmarshal(optionsBytes, &gateOptions)
				if len(gateOptions) > 0 {
					valid := false
					for _, opt := range gateOptions {
						if strings.EqualFold(strings.TrimSpace(opt), resolution) {
							valid = true
							break
						}
					}
					if !valid {
						return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "resolution must be one of the gate options", nil)
					}
				}
				if gstatus == "resolved" {
					if strings.EqualFold(existingResolution, resolution) {
						result = map[string]any{"conversation_id": convID.String(), "room": room, "action": "gate_resolve", "gate_id": gateID.String(), "task_id": taskID.String(), "status": "resolved", "resolution": existingResolution, "idempotent": true}
						return nil
					}
					return domain.NewError(http.StatusConflict, domain.ErrConflict, "answer_conflict: gate already resolved as "+existingResolution, nil)
				}
				if _, uerr := tx.Exec(ctx, `
				UPDATE agent_task_gates
				SET status='resolved', resolution=$3, resolved_by=$4, resolved_at=NOW()
				WHERE tenant_id=$1 AND id=$2 AND status='open'`, pc.TenantID, gateID, resolution, pc.EffectiveUserID()); uerr != nil {
					return uerr
				}
				if rerr := refreshTaskGateStateTx(ctx, tx, pc.TenantID, taskID); rerr != nil {
					return rerr
				}
				var taskStatus string
				if serr := tx.QueryRow(ctx, `SELECT status FROM agent_room_messages WHERE tenant_id=$1 AND id=$2`, pc.TenantID, taskID).Scan(&taskStatus); serr != nil {
					return serr
				}
				if _, uerr := tx.Exec(ctx, `UPDATE agent_conversations SET updated_at=NOW() WHERE id=$1 AND tenant_id=$2`, convID, pc.TenantID); uerr != nil {
					return uerr
				}
				recordMCPConversationEvent(ctx, tx, pc, convID, "task.gate_resolved", "task_gate", gateID.String(), map[string]any{
					"resolution": resolution, "task_id": taskID.String(), "task_status": taskStatus, "via": "mcp",
				})
				eventKind = "gate"
				eventAt = time.Now().UTC()
				result = map[string]any{"conversation_id": convID.String(), "room": room, "action": "gate_resolve", "gate_id": gateID.String(), "task_id": taskID.String(), "status": "resolved", "resolution": resolution, "task_status": taskStatus}
				return nil
			}
			if action == "list" {
				var beforeAt time.Time
				if beforeID != uuid.Nil {
					cerr := tx.QueryRow(ctx, `SELECT created_at FROM agent_room_messages WHERE tenant_id=$1 AND conversation_id=$2 AND id=$3`, pc.TenantID, convID, beforeID).Scan(&beforeAt)
					if errors.Is(cerr, pgx.ErrNoRows) {
						return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "before cursor message not found", nil)
					}
					if cerr != nil {
						return cerr
					}
				}
				sqlText, args := buildConversationTaskListQuery(pc.TenantID, convID, status, agent, beforeID, beforeAt, limit)
				rows, err := tx.Query(ctx, sqlText, args...)
				if err != nil {
					return err
				}
				defer rows.Close()
				items := make([]map[string]any, 0)
				for rows.Next() {
					var id uuid.UUID
					var kind, st, body, toAgent, claimedBy, completedBy, dispatchID, leaseExp string
					var toAgents []string
					var retries int
					var created, updated any
					var dependsOn []uuid.UUID
					var priority int
					var dueAt, retryEpochStr string
					var handoffBytes, usageBytes []byte
					var canceled bool
					if err := rows.Scan(&id, &kind, &st, &body, &toAgent, &toAgents, &claimedBy, &completedBy, &retries, &created, &updated, &dependsOn, &dispatchID, &leaseExp, &priority, &dueAt, &handoffBytes, &usageBytes, &canceled, &retryEpochStr); err != nil {
						return err
					}
					item := map[string]any{
						"message_id": id.String(), "conversation_id": convID.String(), "room": room, "kind": kind, "status": st,
						"body": body, "to_agent": toAgent, "to_agents": toAgents, "broadcast": toAgent == "" && len(toAgents) == 0,
						"claimed_by": claimedBy, "completed_by": completedBy, "retry_count": retries,
						"priority": priority, "overdue": taskDueIsOverdue(dueAt, st, time.Now().UTC()),
						"depends_on": uuidStrings(dependsOn),
						"created_at": created, "updated_at": updated,
					}
					if dueAt != "" {
						item["due_at"] = dueAt
					}
					if dispatchID != "" {
						item["dispatch_id"] = dispatchID
					}
					if leaseExp != "" {
						item["lease_expires_at"] = leaseExp
					}
					if len(handoffBytes) > 0 {
						var handoff any
						if json.Unmarshal(handoffBytes, &handoff) == nil {
							item["handoff"] = handoff
						}
					}
					if len(usageBytes) > 0 {
						var usage any
						if json.Unmarshal(usageBytes, &usage) == nil {
							item["usage"] = usage
						}
					}
					if canceled {
						item["canceled"] = true
					}
					if retryEpochStr != "" {
						if epoch, perr := strconv.ParseInt(retryEpochStr, 10, 64); perr == nil && epoch > 0 {
							item["retry_after"] = time.Unix(epoch, 0).UTC().Format(time.RFC3339)
						}
					}
					items = append(items, item)
				}
				if err := rows.Err(); err != nil {
					return err
				}
				hasMore := false
				if len(items) > limit {
					hasMore = true
					items = items[:limit]
				}
				nextCursor := ""
				if len(items) > 0 {
					if lastID, ok := items[len(items)-1]["message_id"].(string); ok {
						nextCursor = lastID
					}
				}
				result = map[string]any{
					"conversation_id": convID.String(), "room": room, "tasks": items, "total": len(items), "action": "list",
					"limit": limit, "has_more": hasMore, "next_cursor": nextCursor, "reclaimed": reclaimed,
					"hint": "Tasks are newest first; pass before=next_cursor for older task cards (cursor is a message_id from this conversation). status=open|blocked|claimed|done|failed filters; depends_on lists blocking task ids.",
				}
				return nil
			}
			var kind, st string
			var retracted, canceled bool
			err = tx.QueryRow(ctx, `SELECT kind, status, COALESCE((metadata->>'retracted')::boolean, FALSE), COALESCE((metadata->>'canceled')::boolean, FALSE) FROM agent_room_messages WHERE tenant_id=$1 AND conversation_id=$2 AND id=$3 FOR UPDATE`, pc.TenantID, convID, msgID).Scan(&kind, &st, &retracted, &canceled)
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "message not found", nil)
			}
			if err != nil {
				return err
			}
			if retracted || !isTaskKind(kind) {
				return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "message is not a task card", nil)
			}
			switch action {
			case "update":
				if st == "done" {
					return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already done", nil)
				}
			case "cancel":
				if st == "done" {
					return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already done", nil)
				}
				if st == "failed" && canceled {
					result = map[string]any{"conversation_id": convID.String(), "room": room, "message_id": msgID.String(), "kind": kind, "action": "cancel", "status": "failed", "canceled": true, "idempotent": true}
					return nil
				}
			case "claim":
				if st == "claimed" {
					return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already claimed", nil)
				}
				if st == "done" {
					return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already done", nil)
				}
				if st == "blocked" {
					return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is blocked on dependencies or gates", nil)
				}
				if st == "failed" {
					return domain.NewError(http.StatusConflict, domain.ErrConflict, "task has failed; retry it before claiming", nil)
				}
			case "complete":
				if st == "done" {
					return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already done", nil)
				}
				if st == "blocked" {
					return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is blocked on dependencies or gates", nil)
				}
			case "fail":
				if st != "claimed" && st != "failed" {
					return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is not claimed", nil)
				}
			case "retry":
				if st == "open" {
					return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already open", nil)
				}
				if st == "blocked" {
					return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is blocked on dependencies or gates", nil)
				}
			case "gate_create":
				if st == "done" {
					return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already done", nil)
				}
			}
			displayName := ""
			_ = tx.QueryRow(ctx, `SELECT display_name FROM principals WHERE id=$1`, pc.EffectiveUserID()).Scan(&displayName)
			if displayName == "" {
				displayName = pc.EffectiveUserID().String()
			}
			extra := map[string]any{}
			switch action {
			case "update":
				metaExpr := "COALESCE(metadata,'{}'::jsonb)"
				args := []any{pc.TenantID, msgID, convID}
				builds := make([]string, 0, 2)
				if hasUpdatePriority {
					args = append(args, updatePriority)
					builds = append(builds, fmt.Sprintf("'priority', $%d::int", len(args)))
					extra["priority"] = updatePriority
				}
				if hasUpdateDueAt && updateDueAt != "" {
					args = append(args, updateDueAt)
					builds = append(builds, fmt.Sprintf("'due_at', $%d::text", len(args)))
					extra["due_at"] = updateDueAt
				}
				if hasUpdateDueAt && updateDueAt == "" {
					metaExpr = "(" + metaExpr + " - 'due_at')"
					extra["due_at"] = ""
				}
				if len(builds) > 0 {
					metaExpr = "COALESCE(metadata,'{}'::jsonb) || jsonb_build_object(" + strings.Join(builds, ", ") + ")"
				}
				_, err = tx.Exec(ctx, `UPDATE agent_room_messages SET updated_at=NOW(), metadata=`+metaExpr+` WHERE tenant_id=$1 AND id=$2 AND conversation_id=$3`, args...)
			case "cancel":
				if _, err = tx.Exec(ctx, `UPDATE agent_task_dispatches SET status='released', outcome='canceled', finished_at=NOW() WHERE tenant_id=$1 AND task_id=$2 AND status='active'`, pc.TenantID, msgID); err != nil {
					return err
				}
				if _, err = tx.Exec(ctx, `UPDATE agent_task_gates SET status='resolved', resolution='canceled', resolved_by=$3, resolved_at=NOW() WHERE tenant_id=$1 AND task_id=$2 AND status='open'`, pc.TenantID, msgID, pc.EffectiveUserID()); err != nil {
					return err
				}
				_, err = tx.Exec(ctx, `UPDATE agent_room_messages
				SET status='failed', updated_at=NOW(), claimed_by_node='', claimed_at=NULL,
				    metadata=((COALESCE(metadata,'{}'::jsonb) - 'claimed_by_human' - 'claimed_by_name' - 'claimed_at' - 'dispatch_id' - 'lease_seconds' - 'lease_expires_at' - 'retry_after_epoch' - 'retry_backoff_seconds')
				      || jsonb_build_object('canceled', true, 'canceled_by_human', $2::text, 'canceled_at', NOW()::text, 'last_error', 'canceled'))
				WHERE tenant_id=$1 AND id=$3 AND conversation_id=$4`, pc.TenantID, pc.EffectiveUserID().String(), msgID, convID)
				extra["canceled"] = true
				extra["outcome"] = "canceled"
			case "claim":
				assignee := agent
				if assignee == "" {
					assignee = pc.EffectiveUserID().String()
				}
				dispatchID, attemptNo, expires, derr := createDispatchAttemptTx(ctx, tx, pc.TenantID, msgID, &convID, assignee, "", "claim", leaseSec)
				if derr != nil {
					return derr
				}
				_, err = tx.Exec(ctx, conversationTaskClaimSQL, pc.TenantID, pc.EffectiveUserID().String(), displayName, msgID, convID, dispatchID.String(), leaseSec)
				extra["dispatch_id"] = dispatchID.String()
				extra["attempt_no"] = attemptNo
				extra["lease_seconds"] = leaseSec
				extra["lease_expires_at"] = expires.UTC().Format(time.RFC3339)
			case "complete":
				if want := strings.ToLower(strings.TrimSpace(in.DispatchID)); want != "" {
					var activeID uuid.UUID
					aerr := tx.QueryRow(ctx, `SELECT id FROM agent_task_dispatches WHERE tenant_id=$1 AND task_id=$2 AND status='active'`, pc.TenantID, msgID).Scan(&activeID)
					if errors.Is(aerr, pgx.ErrNoRows) {
						return domain.NewError(http.StatusConflict, domain.ErrConflict, "no active dispatch for this task", nil)
					}
					if aerr != nil {
						return aerr
					}
					if activeID.String() != want {
						return domain.NewError(http.StatusConflict, domain.ErrConflict, "dispatch is stale: active dispatch is "+activeID.String(), map[string]any{"active_dispatch_id": activeID.String()})
					}
				}
				finalOutcome := outcome
				if finalOutcome == "" {
					finalOutcome = "succeeded"
				}
				if ferr := finalizeDispatchTx(ctx, tx, pc.TenantID, msgID, "succeeded", finalOutcome); ferr != nil {
					return ferr
				}
				_, err = tx.Exec(ctx, conversationTaskCompleteSQL, pc.TenantID, pc.EffectiveUserID().String(), displayName, msgID, convID)
				if err == nil {
					var unlocked int
					if unlocked, err = unlockDependentsTx(ctx, tx, pc.TenantID, msgID); err == nil {
						extra["unlocked"] = unlocked
					}
				}
				if err == nil && (handoffMap != nil || usageMap != nil) {
					if err = attachTaskBundleTx(ctx, tx, pc.TenantID, convID, msgID, handoffMap, usageMap); err == nil {
						if handoffMap != nil {
							extra["handoff"] = handoffMap
						}
						if usageMap != nil {
							extra["usage"] = usageMap
						}
					}
				}
			case "fail":
				finalOutcome := outcome
				if finalOutcome == "" {
					finalOutcome = "failed"
				}
				if ferr := finalizeDispatchTx(ctx, tx, pc.TenantID, msgID, "failed", finalOutcome); ferr != nil {
					return ferr
				}
				_, err = tx.Exec(ctx, conversationTaskFailSQL, pc.TenantID, pc.EffectiveUserID().String(), displayName, msgID, finalOutcome, convID)
				extra["outcome"] = finalOutcome
				if err == nil && usageMap != nil {
					if err = attachTaskBundleTx(ctx, tx, pc.TenantID, convID, msgID, nil, usageMap); err == nil {
						extra["usage"] = usageMap
					}
				}
			case "retry":
				if ferr := finalizeDispatchTx(ctx, tx, pc.TenantID, msgID, "released", "retried"); ferr != nil {
					return ferr
				}
				if _, err = tx.Exec(ctx, conversationTaskRetrySQL, pc.TenantID, msgID, convID); err == nil {
					err = refreshTaskGateStateTx(ctx, tx, pc.TenantID, msgID)
				}
			case "gate_create":
				optionsJSON, _ := json.Marshal(options)
				if err = tx.QueryRow(ctx, `
				INSERT INTO agent_task_gates (tenant_id, task_id, conversation_id, question, options)
				VALUES ($1, $2, $3, $4, $5::jsonb) RETURNING id`,
					pc.TenantID, msgID, convID, question, string(optionsJSON)).Scan(&gateID); err == nil {
					_, err = tx.Exec(ctx, `
					UPDATE agent_room_messages
					SET status='blocked', updated_at=NOW(),
					    metadata=COALESCE(metadata,'{}'::jsonb) || jsonb_build_object('gate_id',$3::text)
					WHERE tenant_id=$1 AND id=$2`, pc.TenantID, msgID, gateID.String())
					extra["gate_id"] = gateID.String()
					extra["question"] = question
					extra["options"] = options
				}
			}
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE agent_conversations SET updated_at=NOW() WHERE id=$1 AND tenant_id=$2`, convID, pc.TenantID); err != nil {
				return err
			}
			var newStatus string
			if err := tx.QueryRow(ctx, `SELECT status, updated_at FROM agent_room_messages WHERE id=$1 AND tenant_id=$2 AND conversation_id=$3`, msgID, pc.TenantID, convID).Scan(&newStatus, &eventAt); err != nil {
				return err
			}
			eventKind = kind
			result = map[string]any{"conversation_id": convID.String(), "room": room, "message_id": msgID.String(), "kind": kind, "action": action, "status": newStatus, "updated_at": eventAt}
			for k, v := range extra {
				result[k] = v
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		if !batchClaim {
			break
		}
		if claimedCount, _ := result["claimed"].(int); claimedCount > 0 || waitSec == 0 {
			break
		}
		if !time.Now().Before(waitDeadline) {
			result["timed_out"] = true
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	if batchClaim {
		result["waited_seconds"] = roundTaskFloat(time.Since(waitStart).Seconds(), 3)
	}
	if batchClaim {
		now := time.Now().UTC().Format(time.RFC3339)
		for _, it := range batchItems {
			payload := map[string]any{
				"conversation_id": convID.String(), "room": result["room"], "message_id": it["message_id"],
				"status": "claimed", "action": "claim", "at": now,
			}
			s.broadcastConversationEvent(ctx, pc, convID, "conversation.task", payload)
		}
		return result, nil
	}
	if action != "list" && action != "reclaim" && action != "stats" && action != "dispatches" {
		if idem, _ := result["idempotent"].(bool); idem {
			return result, nil
		}
		// Lifecycle webhook mirrors REST; SSE frames stay scoped to active human members.
		payload := map[string]any{
			"conversation_id": convID.String(), "room": result["room"], "action": action, "at": eventAt,
		}
		if action == "gate_resolve" {
			payload["gate_id"] = result["gate_id"]
			payload["task_id"] = result["task_id"]
			payload["status"] = "resolved"
		} else if action == "gate_create" {
			payload = enrichGateCreateEventPayload(payload, result, msgID.String(), eventKind, fmt.Sprint(result["status"]))
		} else {
			payload["message_id"] = msgID.String()
			payload["kind"] = eventKind
			payload["status"] = result["status"]
		}
		s.broadcastConversationEvent(ctx, pc, convID, "conversation.task", payload)
	}
	return result, nil
}

// enrichGateCreateEventPayload adds the decision-gate fields (gate_id, question, options) to a
// conversation.task gate_create SSE payload so SSE consumers and the Web Push approval hook can
// render the approval card without re-fetching the gate.
func enrichGateCreateEventPayload(payload, result map[string]any, messageID, kind, status string) map[string]any {
	payload["message_id"] = messageID
	payload["task_id"] = messageID
	payload["kind"] = kind
	payload["status"] = status
	for _, k := range []string{"gate_id", "question", "options"} {
		if v, ok := result[k]; ok && v != nil {
			payload[k] = v
		}
	}
	return payload
}

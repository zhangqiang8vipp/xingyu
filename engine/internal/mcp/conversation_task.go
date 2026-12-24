package mcp

import (
	"context"
	"encoding/json"
	"errors"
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
		SET status='claimed', updated_at=NOW(),
		    metadata=COALESCE(metadata,'{}'::jsonb) || jsonb_build_object('claimed_by_human',$2::text,'claimed_by_name',$3::text,'claimed_at',NOW()::text)
		WHERE tenant_id=$1 AND id=$4 AND conversation_id=$5`
	conversationTaskCompleteSQL = `UPDATE agent_room_messages
		SET status='done', updated_at=NOW(),
		    metadata=(COALESCE(metadata,'{}'::jsonb) - 'retry_at') || jsonb_build_object('completed_by_human',$2::text,'completed_by_name',$3::text,'completed_at',NOW()::text)
		WHERE tenant_id=$1 AND id=$4 AND conversation_id=$5`
	conversationTaskRetrySQL = `UPDATE agent_room_messages
		SET status='open', updated_at=NOW(), claimed_by_node='',
		    metadata=((COALESCE(metadata,'{}'::jsonb) - 'claimed_by_human' - 'claimed_by_name' - 'claimed_at' - 'completed_by_human' - 'completed_by_name' - 'completed_at') || jsonb_build_object('retry_count', COALESCE((metadata->>'retry_count')::int,0)+1,'retried_at',NOW()::text))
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
	query := `SELECT id, kind, status, COALESCE(body,''), COALESCE(to_agent,''), to_agents, COALESCE(NULLIF((metadata->>'claimed_by_name'),''), COALESCE(metadata->>'claimed_by_human','')), COALESCE(NULLIF((metadata->>'completed_by_name'),''), COALESCE(metadata->>'completed_by_human','')), COALESCE((metadata->>'retry_count')::int, 0), created_at, updated_at
		FROM agent_room_messages WHERE ` + where + ` ORDER BY created_at DESC, id DESC LIMIT $` + strconv.Itoa(len(args))
	return query, args
}

// handleConversationTask lists task cards or advances one through open -> claimed -> done -> open.
// It mirrors the REST task lifecycle (which requires active conversation membership) so an agent
// brought back online can drain its queue via MCP without seeing or mutating other conversations.
// The conversation is selected by conversation_id or room; non-members get conversation not found.
func (s *Server) handleConversationTask(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	if !s.featureEnabled(ctx, pc, "conv_tasks") {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "feature disabled: conv_tasks", nil)
	}
	var in struct {
		ConversationID string `json:"conversation_id"`
		Room           string `json:"room"`
		Action         string `json:"action"`
		MessageID      string `json:"message_id"`
		Status         string `json:"status"`
		ForAgent       string `json:"for_agent"`
		Before         string `json:"before"`
		Limit          *int   `json:"limit"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid arguments", nil)
	}
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action == "" {
		action = "list"
	}
	switch action {
	case "list", "claim", "complete", "retry":
	default:
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "unsupported task action (list|claim|complete|retry)", nil)
	}
	status := strings.ToLower(strings.TrimSpace(in.Status))
	if action == "list" && status != "" && status != "open" && status != "claimed" && status != "done" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid status (open|claimed|done)", nil)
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
	if action != "list" {
		id, err := uuid.Parse(strings.TrimSpace(in.MessageID))
		if err != nil || id == uuid.Nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "message_id must be a uuid", nil)
		}
		msgID = id
	}
	limit := 50
	if in.Limit != nil {
		if *in.Limit < 1 || *in.Limit > 200 {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "limit must be between 1 and 200", nil)
		}
		limit = *in.Limit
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
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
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
				var kind, st, body, toAgent, claimedBy, completedBy string
				var toAgents []string
				var retries int
				var created, updated any
				if err := rows.Scan(&id, &kind, &st, &body, &toAgent, &toAgents, &claimedBy, &completedBy, &retries, &created, &updated); err != nil {
					return err
				}
				items = append(items, map[string]any{
					"message_id": id.String(), "conversation_id": convID.String(), "room": room, "kind": kind, "status": st,
					"body": body, "to_agent": toAgent, "to_agents": toAgents, "broadcast": toAgent == "" && len(toAgents) == 0,
					"claimed_by": claimedBy, "completed_by": completedBy, "retry_count": retries,
					"created_at": created, "updated_at": updated,
				})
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
				"limit": limit, "has_more": hasMore, "next_cursor": nextCursor,
				"hint": "Tasks are newest first; pass before=next_cursor for older task cards (cursor is a message_id from this conversation).",
			}
			return nil
		}
		var kind, st string
		var retracted bool
		err = tx.QueryRow(ctx, `SELECT kind, status, COALESCE((metadata->>'retracted')::boolean, FALSE) FROM agent_room_messages WHERE tenant_id=$1 AND conversation_id=$2 AND id=$3 FOR UPDATE`, pc.TenantID, convID, msgID).Scan(&kind, &st, &retracted)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "message not found", nil)
		}
		if err != nil {
			return err
		}
		if retracted || (kind != "dispatch" && kind != "handoff" && kind != "question") {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "message is not a task card", nil)
		}
		switch action {
		case "claim":
			if st == "claimed" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already claimed", nil)
			}
			if st == "done" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already done", nil)
			}
		case "complete":
			if st == "done" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already done", nil)
			}
		case "retry":
			if st == "open" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already open", nil)
			}
		}
		displayName := ""
		_ = tx.QueryRow(ctx, `SELECT display_name FROM principals WHERE id=$1`, pc.EffectiveUserID()).Scan(&displayName)
		if displayName == "" {
			displayName = pc.EffectiveUserID().String()
		}
		switch action {
		case "claim":
			_, err = tx.Exec(ctx, conversationTaskClaimSQL, pc.TenantID, pc.EffectiveUserID().String(), displayName, msgID, convID)
		case "complete":
			_, err = tx.Exec(ctx, conversationTaskCompleteSQL, pc.TenantID, pc.EffectiveUserID().String(), displayName, msgID, convID)
		case "retry":
			_, err = tx.Exec(ctx, conversationTaskRetrySQL, pc.TenantID, msgID, convID)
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
		return nil
	})
	if err != nil {
		return nil, err
	}
	if action != "list" {
		// Lifecycle webhook mirrors REST; SSE frames stay scoped to active human members.
		s.broadcastConversationEvent(ctx, pc, convID, "conversation.task", map[string]any{
			"conversation_id": convID.String(), "room": result["room"], "message_id": msgID.String(),
			"kind": eventKind, "status": result["status"], "action": action, "at": eventAt,
		})
	}
	return result, nil
}

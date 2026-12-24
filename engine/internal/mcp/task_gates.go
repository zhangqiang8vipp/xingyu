package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// ListConversationGatesTx 返回指定会话下的决策/审批门列表（默认按状态 open 优先、最新在前）。
func ListConversationGatesTx(ctx context.Context, tx pgx.Tx, tenantID, convID uuid.UUID, statusFilter string, limit int) ([]map[string]any, error) {
	st := strings.ToLower(strings.TrimSpace(statusFilter))
	if st == "" {
		st = "open"
	}
	if st != "open" && st != "resolved" && st != "all" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "status must be open, resolved, or all", nil)
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := tx.Query(ctx, `
		SELECT g.id, g.task_id, g.conversation_id, g.question, g.options, g.status,
		       COALESCE(g.resolution, ''), g.resolved_by, g.resolved_at, g.created_at,
		       COALESCE(m.from_agent, ''), COALESCE(m.status, ''), COALESCE(m.body, '')
		FROM agent_task_gates g
		LEFT JOIN agent_room_messages m ON m.tenant_id = g.tenant_id AND m.id = g.task_id
		WHERE g.tenant_id = $1
		  AND g.conversation_id = $2
		  AND ($3 = 'all' OR g.status = $3)
		ORDER BY (g.status = 'open') DESC, g.created_at DESC, g.id DESC
		LIMIT $4
	`, tenantID, convID, st, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]map[string]any, 0)
	for rows.Next() {
		var id, taskID, cid uuid.UUID
		var question, gstatus, resolution, taskFrom, taskStatus, taskBody string
		var optionsBytes []byte
		var resolvedBy *uuid.UUID
		var resolvedAt *time.Time
		var createdAt time.Time
		if err := rows.Scan(&id, &taskID, &cid, &question, &optionsBytes, &gstatus, &resolution, &resolvedBy, &resolvedAt, &createdAt, &taskFrom, &taskStatus, &taskBody); err != nil {
			return nil, err
		}
		var opts []string
		_ = json.Unmarshal(optionsBytes, &opts)
		if opts == nil {
			opts = []string{}
		}
		item := map[string]any{
			"id":              id.String(),
			"task_id":         taskID.String(),
			"conversation_id": cid.String(),
			"question":        question,
			"options":         opts,
			"status":          gstatus,
			"resolution":      resolution,
			"created_at":      createdAt.UTC().Format(time.RFC3339),
			"task_from_agent": taskFrom,
			"task_status":     taskStatus,
			"task_preview":    truncateRunes(taskBody, 240),
		}
		if resolvedBy != nil && *resolvedBy != uuid.Nil {
			item["resolved_by"] = resolvedBy.String()
		}
		if resolvedAt != nil {
			item["resolved_at"] = resolvedAt.UTC().Format(time.RFC3339)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// ResolveConversationGateTx 裁决会话内的一条决策/审批门：同答案幂等，不同答案返回 409 answer_conflict，并刷新任务 blocked/open 状态。
func ResolveConversationGateTx(ctx context.Context, tx pgx.Tx, pc *domain.PrincipalContext, convID, gateID uuid.UUID, rawResolution string) (map[string]any, error) {
	resolution := strings.TrimSpace(rawResolution)
	if resolution == "" || utf8.RuneCountInString(resolution) > 120 {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "resolution is required (<=120 chars)", nil)
	}
	var taskID uuid.UUID
	var gstatus, existingResolution string
	var optionsBytes []byte
	gerr := tx.QueryRow(ctx, `
		SELECT task_id, status, COALESCE(resolution, ''), options
		FROM agent_task_gates
		WHERE tenant_id = $1 AND id = $2 AND conversation_id = $3
		FOR UPDATE`, pc.TenantID, gateID, convID).Scan(&taskID, &gstatus, &existingResolution, &optionsBytes)
	if errors.Is(gerr, pgx.ErrNoRows) {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "gate not found", nil)
	}
	if gerr != nil {
		return nil, gerr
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
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "resolution must be one of the gate options", nil)
		}
	}
	if gstatus == "resolved" {
		if strings.EqualFold(existingResolution, resolution) {
			return map[string]any{
				"conversation_id": convID.String(),
				"gate_id":         gateID.String(),
				"task_id":         taskID.String(),
				"status":          "resolved",
				"resolution":      existingResolution,
				"idempotent":      true,
			}, nil
		}
		return nil, domain.NewError(http.StatusConflict, domain.ErrConflict, "answer_conflict: gate already resolved as "+existingResolution, nil)
	}
	if _, uerr := tx.Exec(ctx, `
		UPDATE agent_task_gates
		SET status = 'resolved', resolution = $3, resolved_by = $4, resolved_at = NOW()
		WHERE tenant_id = $1 AND id = $2 AND status = 'open'`,
		pc.TenantID, gateID, resolution, pc.EffectiveUserID()); uerr != nil {
		return nil, uerr
	}
	if rerr := refreshTaskGateStateTx(ctx, tx, pc.TenantID, taskID); rerr != nil {
		return nil, rerr
	}
	var taskStatus string
	if serr := tx.QueryRow(ctx, `SELECT status FROM agent_room_messages WHERE tenant_id = $1 AND id = $2`, pc.TenantID, taskID).Scan(&taskStatus); serr != nil {
		return nil, serr
	}
	if _, uerr := tx.Exec(ctx, `UPDATE agent_conversations SET updated_at = NOW() WHERE id = $1 AND tenant_id = $2`, convID, pc.TenantID); uerr != nil {
		return nil, uerr
	}
	return map[string]any{
		"conversation_id": convID.String(),
		"gate_id":         gateID.String(),
		"task_id":         taskID.String(),
		"status":          "resolved",
		"resolution":      resolution,
		"task_status":     taskStatus,
		"idempotent":      false,
	}, nil
}

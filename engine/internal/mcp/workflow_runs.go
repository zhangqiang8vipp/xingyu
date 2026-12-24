package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/workflowtpl"
)

// Workflow Runs v3: instantiate a workflow template as a durable task-card DAG
// (depends_on chaining, optional decision gates, agent/pool routing) and track
// the run's progress. Shared by the MCP `template_run` tool and REST handlers.

const (
	workflowRunDefaultListLimit = 20
	workflowRunMaxListLimit     = 50
	workflowRunMaxIdemLen       = 128
	workflowRunMaxRoomLen       = 128
)

// WorkflowRunStartInput is the caller-supplied start payload for a workflow run.
type WorkflowRunStartInput struct {
	TemplateID     string
	ConversationID string
	Room           string
	Variables      map[string]string
	IdempotencyKey string
}

// WorkflowRunListInput narrows a conversation's workflow runs.
type WorkflowRunListInput struct {
	ConversationID string
	Room           string
	Limit          *int
	Before         string
}

type workflowRunRow struct {
	ID             uuid.UUID
	ConversationID uuid.UUID
	Room           string
	TemplateID     string
	TemplateName   string
	Status         string
	TotalSteps     int
	Variables      []byte
	CreatedBy      string
	CreatedAt      time.Time
	UpdatedAt      time.Time
	CanceledAt     *time.Time
}

func normalizeWorkflowRunIdempotencyKey(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	if utf8.RuneCountInString(v) > workflowRunMaxIdemLen {
		return "", workflowtpl.ValidationErr("idempotency_key must be at most 128 characters")
	}
	for _, r := range v {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", workflowtpl.ValidationErr("idempotency_key must not contain whitespace or control characters")
		}
	}
	return v, nil
}

func normalizeWorkflowRunListLimit(limit *int) (int, error) {
	if limit == nil {
		return workflowRunDefaultListLimit, nil
	}
	if *limit < 1 || *limit > workflowRunMaxListLimit {
		return 0, workflowtpl.ValidationErr(fmt.Sprintf("limit must be between 1 and %d", workflowRunMaxListLimit))
	}
	return *limit, nil
}

// loadWorkflowRunTemplateTx resolves a builtin id or a tenant template visible to the caller.
func loadWorkflowRunTemplateTx(ctx context.Context, tx pgx.Tx, pc *domain.PrincipalContext, templateID string) (workflowtpl.View, error) {
	id := strings.TrimSpace(templateID)
	if id == "" {
		return workflowtpl.View{}, workflowtpl.ValidationErr("template_id is required")
	}
	if builtin := workflowtpl.BuiltinByID(id); builtin != nil {
		return *builtin, nil
	}
	tid, err := uuid.Parse(id)
	if err != nil || tid == uuid.Nil {
		return workflowtpl.View{}, workflowtpl.ValidationErr("template_id must be a builtin key or uuid")
	}
	me := pc.EffectiveUserID().String()
	row, err := workflowtpl.ScanTemplateRow(tx.QueryRow(ctx, `
		SELECT `+workflowtpl.SelectColumns+`
		WHERE t.tenant_id = $1 AND t.id = $2
	`, pc.TenantID, tid), me)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflowtpl.View{}, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
	}
	if err != nil {
		return workflowtpl.View{}, err
	}
	canManage := row.IsOwner || workflowtpl.IsAdmin(pc)
	if row.Status != "active" || (row.Visibility == "private" && !canManage) {
		return workflowtpl.View{}, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
	}
	return row, nil
}

// resolveWorkflowRunConversationTx resolves conversation_id or room to an active
// conversation the calling human belongs to, returning its id and canonical room key.
func resolveWorkflowRunConversationTx(ctx context.Context, tx pgx.Tx, pc *domain.PrincipalContext, conversationID, room string) (uuid.UUID, string, error) {
	cidRaw := strings.TrimSpace(conversationID)
	roomRaw := strings.TrimSpace(room)
	var cid uuid.UUID
	switch {
	case cidRaw != "":
		parsed, err := uuid.Parse(cidRaw)
		if err != nil || parsed == uuid.Nil {
			return uuid.Nil, "", workflowtpl.ValidationErr("conversation_id must be a uuid")
		}
		valid, err := workflowtpl.ValidateConversation(ctx, tx, pc.TenantID, pc.EffectiveUserID().String(), cidRaw)
		if err != nil {
			return uuid.Nil, "", err
		}
		if valid == nil {
			return uuid.Nil, "", domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
		}
		cid = *valid
	case roomRaw != "":
		if len(roomRaw) > workflowRunMaxRoomLen {
			return uuid.Nil, "", workflowtpl.ValidationErr("room must be at most 128 bytes")
		}
		err := tx.QueryRow(ctx, `
			SELECT id FROM agent_conversations
			WHERE tenant_id = $1 AND deleted_at IS NULL AND (room = $2 OR id::text = $2)
			ORDER BY updated_at DESC LIMIT 1
		`, pc.TenantID, roomRaw).Scan(&cid)
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, "", domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
		}
		if err != nil {
			return uuid.Nil, "", err
		}
		if _, err := workflowtpl.ValidateConversation(ctx, tx, pc.TenantID, pc.EffectiveUserID().String(), cid.String()); err != nil {
			return uuid.Nil, "", err
		}
	default:
		return uuid.Nil, "", workflowtpl.ValidationErr("conversation_id or room is required")
	}
	var roomKey string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(NULLIF(room, ''), id::text) FROM agent_conversations
		WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL
	`, pc.TenantID, cid).Scan(&roomKey); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, "", domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
		}
		return uuid.Nil, "", err
	}
	return cid, roomKey, nil
}

func loadWorkflowRunRowTx(ctx context.Context, tx pgx.Tx, tenantID, runID uuid.UUID) (workflowRunRow, error) {
	var r workflowRunRow
	err := tx.QueryRow(ctx, `
		SELECT id, conversation_id, COALESCE(room, ''), template_id, template_name, status, total_steps,
		       variables, created_by::text, created_at, updated_at, canceled_at
		FROM workflow_runs
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, runID).Scan(&r.ID, &r.ConversationID, &r.Room, &r.TemplateID, &r.TemplateName, &r.Status,
		&r.TotalSteps, &r.Variables, &r.CreatedBy, &r.CreatedAt, &r.UpdatedAt, &r.CanceledAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "workflow run not found", nil)
	}
	return r, err
}

// WorkflowRunStatus derives the effective run status from the stored row state and
// step task status counts. Canceled is sticky; a run is succeeded when every step is
// done, failed once any step failed and nothing remains claimable/open, else running.
func WorkflowRunStatus(stored string, canceledAt *time.Time, total, open, blocked, claimed, done, failed int) string {
	if stored == "canceled" || canceledAt != nil {
		return "canceled"
	}
	if total <= 0 {
		return "running"
	}
	if done >= total {
		return "succeeded"
	}
	if failed > 0 && open == 0 && claimed == 0 {
		return "failed"
	}
	return "running"
}

// StartWorkflowRun materializes a template as chained task cards in a conversation.
func StartWorkflowRun(ctx context.Context, pool *db.Pool, pc *domain.PrincipalContext, in WorkflowRunStartInput) (map[string]any, error) {
	if !pc.HasProfile("writer") {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
	}
	vars, err := workflowtpl.NormalizeVars(in.Variables)
	if err != nil {
		return nil, err
	}
	idem, err := normalizeWorkflowRunIdempotencyKey(in.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	if pool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}

	var out map[string]any
	err = pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		view, err := loadWorkflowRunTemplateTx(ctx, tx, pc, in.TemplateID)
		if err != nil {
			return err
		}
		missing := workflowtpl.MissingVariables(view.Definition, vars)
		if len(missing) > 0 {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest,
				"missing template variables: "+strings.Join(missing, ", "),
				map[string]any{"missing_variables": missing})
		}
		stepsDef := view.Definition.Steps
		if len(stepsDef) == 0 {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "template has no steps to run", nil)
		}
		convID, roomKey, err := resolveWorkflowRunConversationTx(ctx, tx, pc, in.ConversationID, in.Room)
		if err != nil {
			return err
		}

		// Idempotent replay: return the existing run instead of duplicating cards.
		if idem != "" {
			var existing uuid.UUID
			qerr := tx.QueryRow(ctx, `SELECT id FROM workflow_runs WHERE tenant_id = $1 AND idempotency_key = $2`, pc.TenantID, idem).Scan(&existing)
			if qerr == nil {
				payload, lerr := buildWorkflowRunPayloadTx(ctx, tx, pc, existing, true)
				if lerr != nil {
					return lerr
				}
				out = payload
				return nil
			}
			if !errors.Is(qerr, pgx.ErrNoRows) {
				return qerr
			}
		}

		// Conversation send gates (archived group, readonly/muted member, group muted-all)
		// mirror the REST/MCP/ACP post paths. Run after the idempotent replay so repeating
		// an existing run stays idempotent, and before any workflow/step/gate rows are
		// written so a gated member cannot inject dispatch cards into a closed conversation.
		if gerr := enforceConversationPostGatesTx(ctx, tx, pc, convID, "workflow"); gerr != nil {
			return gerr
		}

		// Bound the expanded template before any card, gate or run row is written: a
		// caller-supplied variable can repeat a 4000-rune placeholder many times inside
		// one step, so the authored text caps are re-checked on the rendered output.
		rendered, rerr := renderWorkflowRunSteps(stepsDef, vars)
		if rerr != nil {
			return rerr
		}

		varsJSON, err := json.Marshal(vars)
		if err != nil {
			return err
		}
		runID := uuid.New()
		var createdAt time.Time
		insertSQL := `
			INSERT INTO workflow_runs (id, tenant_id, conversation_id, room, template_id, template_name, total_steps, idempotency_key, variables, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10)`
		if idem != "" {
			insertSQL += ` ON CONFLICT (tenant_id, idempotency_key) WHERE idempotency_key <> '' DO NOTHING`
		}
		insertSQL += ` RETURNING id, created_at`
		ierr := tx.QueryRow(ctx, insertSQL, runID, pc.TenantID, convID, roomKey, view.ID, view.Name, len(stepsDef), idem, string(varsJSON), pc.EffectiveUserID()).Scan(&runID, &createdAt)
		if errors.Is(ierr, pgx.ErrNoRows) {
			var existing uuid.UUID
			if e2 := tx.QueryRow(ctx, `SELECT id FROM workflow_runs WHERE tenant_id = $1 AND idempotency_key = $2`, pc.TenantID, idem).Scan(&existing); e2 != nil {
				return e2
			}
			payload, lerr := buildWorkflowRunPayloadTx(ctx, tx, pc, existing, true)
			if lerr != nil {
				return lerr
			}
			out = payload
			return nil
		}
		if ierr != nil {
			return ierr
		}

		// Record a template usage row, mirroring template_apply.
		var useID uuid.UUID
		var usedAt time.Time
		if uerr := tx.QueryRow(ctx, `
			INSERT INTO workflow_template_uses (tenant_id, template_id, used_by, conversation_id, variables)
			VALUES ($1, $2, $3, $4, $5::jsonb)
			RETURNING id, created_at
		`, pc.TenantID, view.ID, pc.EffectiveUserID(), convID, string(varsJSON)).Scan(&useID, &usedAt); uerr != nil {
			return uerr
		}

		createdIDs := make([]uuid.UUID, len(stepsDef))
		stepsOut := make([]map[string]any, 0, len(stepsDef))
		for i, step := range stepsDef {
			rs := rendered[i]
			title := rs.Title
			prompt := rs.Prompt
			agentRaw := rs.AgentRaw

			toAgent := ""
			toAgents := []string{}
			if agentRaw != "" {
				if kind := poolDirectiveKind(agentRaw); kind != "" {
					ta, tas, perr := resolvePoolDirectivesTx(ctx, tx, pc.TenantID, roomKey, []string{kind})
					if perr != nil {
						return perr
					}
					toAgent = ta
					if tas != nil {
						toAgents = tas
					}
				} else {
					toAgent = strings.ToLower(strings.TrimPrefix(agentRaw, "@"))
				}
			}

			depIdx := []int{}
			if step.DependsOn != nil {
				depIdx = *step.DependsOn
			} else if i > 0 {
				depIdx = []int{i - 1}
			}
			depIDs := make([]uuid.UUID, 0, len(depIdx))
			for _, di := range depIdx {
				if di >= 0 && di < i {
					depIDs = append(depIDs, createdIDs[di])
				}
			}

			initialStatus := "open"
			if len(depIDs) > 0 {
				initialStatus = "blocked"
			}
			gateQuestion := rs.GateQuestion
			gateID := uuid.Nil
			gateOpts := make([]string, 0, len(rs.GateOptions))
			if gateQuestion != "" {
				initialStatus = "blocked"
				gateID = uuid.New()
				gateOpts = append(gateOpts, rs.GateOptions...)
			}

			meta := map[string]any{
				"workflow_run_id":        runID.String(),
				"workflow_template_id":   view.ID,
				"workflow_template_name": view.Name,
				"workflow_step_index":    i,
				"workflow_step_title":    title,
				"workflow_total_steps":   len(stepsDef),
			}
			if gateID != uuid.Nil {
				meta["gate_id"] = gateID.String()
			}
			metaJSON, err := json.Marshal(meta)
			if err != nil {
				return err
			}

			var msgID uuid.UUID
			var msgAt time.Time
			if ierr := tx.QueryRow(ctx, `
				INSERT INTO agent_room_messages
					(tenant_id, room, from_agent, to_agent, to_agents, mentions, target_node, kind, status, body, metadata, actor_id, conversation_id, artifacts, depends_on)
				VALUES ($1, $2, 'workflow', $3, $4, $5, '', 'dispatch', $6, $7, $8::jsonb, $9, $10, '[]'::jsonb, $11)
				RETURNING id, created_at
			`, pc.TenantID, roomKey, toAgent, toAgents, []string{}, initialStatus, prompt, string(metaJSON), pc.ActorID, convID, depIDs).Scan(&msgID, &msgAt); ierr != nil {
				return ierr
			}
			createdIDs[i] = msgID

			if gateID != uuid.Nil {
				optsJSON, _ := json.Marshal(gateOpts)
				if _, gerr := tx.Exec(ctx, `
					INSERT INTO agent_task_gates (id, tenant_id, task_id, conversation_id, question, options)
					VALUES ($1, $2, $3, $4, $5, $6::jsonb)
				`, gateID, pc.TenantID, msgID, convID, gateQuestion, string(optsJSON)); gerr != nil {
					return gerr
				}
			}

			stepOut := map[string]any{
				"index":      i,
				"message_id": msgID.String(),
				"title":      title,
				"agent":      agentRaw,
				"to_agent":   toAgent,
				"to_agents":  toAgents,
				"status":     initialStatus,
				"depends_on": uuidStrings(depIDs),
				"created_at": msgAt.UTC().Format(time.RFC3339),
			}
			if gateID != uuid.Nil {
				stepOut["gate_id"] = gateID.String()
				stepOut["gate_question"] = gateQuestion
				stepOut["gate_options"] = gateOpts
			}
			stepsOut = append(stepsOut, stepOut)
		}
		if _, err := tx.Exec(ctx, `UPDATE agent_conversations SET updated_at = NOW() WHERE tenant_id = $1 AND id = $2`, pc.TenantID, convID); err != nil {
			return err
		}
		out = map[string]any{
			"run_id":          runID.String(),
			"template_id":     view.ID,
			"template_name":   view.Name,
			"conversation_id": convID.String(),
			"room":            roomKey,
			"status":          "running",
			"total_steps":     len(stepsDef),
			"done_steps":      0,
			"failed_steps":    0,
			"steps":           stepsOut,
			"variables":       vars,
			"idempotent":      false,
			"use_id":          useID.String(),
			"used_at":         usedAt.UTC().Format(time.RFC3339),
			"created_at":      createdAt.UTC().Format(time.RFC3339),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// buildWorkflowRunPayloadTx loads one run, enforces membership, derives progress and
// persists the derived terminal status when it has settled.
func buildWorkflowRunPayloadTx(ctx context.Context, tx pgx.Tx, pc *domain.PrincipalContext, runID uuid.UUID, idempotent bool) (map[string]any, error) {
	row, err := loadWorkflowRunRowTx(ctx, tx, pc.TenantID, runID)
	if err != nil {
		return nil, err
	}
	if _, err := workflowtpl.ValidateConversation(ctx, tx, pc.TenantID, pc.EffectiveUserID().String(), row.ConversationID.String()); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id,
		       CASE WHEN COALESCE(metadata->>'workflow_step_index', '') ~ '^[0-9]+$'
		            THEN (metadata->>'workflow_step_index')::int ELSE 0 END,
		       COALESCE(metadata->>'workflow_step_title', ''),
		       COALESCE(to_agent, ''),
		       COALESCE(body, ''),
		       status,
		       COALESCE(depends_on::text[], '{}'::text[]),
		       COALESCE(metadata->>'gate_id', ''),
		       created_at, updated_at
		FROM agent_room_messages
		WHERE tenant_id = $1 AND conversation_id = $2 AND kind = 'dispatch'
		  AND metadata->>'workflow_run_id' = $3
		ORDER BY CASE WHEN COALESCE(metadata->>'workflow_step_index', '') ~ '^[0-9]+$'
		              THEN (metadata->>'workflow_step_index')::int ELSE 0 END,
		         created_at ASC, id ASC
	`, pc.TenantID, row.ConversationID, runID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	steps := make([]map[string]any, 0)
	counts := map[string]int{"open": 0, "blocked": 0, "claimed": 0, "done": 0, "failed": 0}
	for rows.Next() {
		var (
			id        uuid.UUID
			idx       int
			title     string
			agent     string
			body      string
			status    string
			dependsOn []string
			gateID    string
			createdAt time.Time
			updatedAt time.Time
		)
		if err := rows.Scan(&id, &idx, &title, &agent, &body, &status, &dependsOn, &gateID, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		if _, ok := counts[status]; ok {
			counts[status]++
		}
		if dependsOn == nil {
			dependsOn = []string{}
		}
		step := map[string]any{
			"index":      idx,
			"message_id": id.String(),
			"title":      title,
			"agent":      agent,
			"body":       body,
			"status":     status,
			"depends_on": dependsOn,
			"created_at": createdAt.UTC().Format(time.RFC3339),
			"updated_at": updatedAt.UTC().Format(time.RFC3339),
		}
		if gateID != "" {
			step["gate_id"] = gateID
		}
		steps = append(steps, step)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	total := len(steps)
	effective := WorkflowRunStatus(row.Status, row.CanceledAt, total, counts["open"], counts["blocked"], counts["claimed"], counts["done"], counts["failed"])
	if effective != row.Status {
		if _, uerr := tx.Exec(ctx, `UPDATE workflow_runs SET status = $3, updated_at = NOW() WHERE tenant_id = $1 AND id = $2 AND status <> 'canceled'`, pc.TenantID, row.ID, effective); uerr != nil {
			return nil, uerr
		}
	}
	var vars map[string]string
	if len(row.Variables) > 0 {
		_ = json.Unmarshal(row.Variables, &vars)
	}
	if vars == nil {
		vars = map[string]string{}
	}
	payload := map[string]any{
		"run_id":          row.ID.String(),
		"template_id":     row.TemplateID,
		"template_name":   row.TemplateName,
		"conversation_id": row.ConversationID.String(),
		"room":            row.Room,
		"status":          effective,
		"total_steps":     total,
		"done_steps":      counts["done"],
		"failed_steps":    counts["failed"],
		"counts":          counts,
		"steps":           steps,
		"variables":       vars,
		"idempotent":      idempotent,
		"created_at":      row.CreatedAt.UTC().Format(time.RFC3339),
		"updated_at":      row.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if row.CanceledAt != nil {
		payload["canceled_at"] = row.CanceledAt.UTC().Format(time.RFC3339)
	}
	return payload, nil
}

// GetWorkflowRun returns a run with its step cards and derived progress.
func GetWorkflowRun(ctx context.Context, pool *db.Pool, pc *domain.PrincipalContext, runIDRaw string) (map[string]any, error) {
	runID, err := uuid.Parse(strings.TrimSpace(runIDRaw))
	if err != nil || runID == uuid.Nil {
		return nil, workflowtpl.ValidationErr("run_id must be a uuid")
	}
	if pool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	var out map[string]any
	err = pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		payload, lerr := buildWorkflowRunPayloadTx(ctx, tx, pc, runID, false)
		if lerr != nil {
			return lerr
		}
		out = payload
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ListWorkflowRuns lists a conversation's workflow runs, newest first.
func ListWorkflowRuns(ctx context.Context, pool *db.Pool, pc *domain.PrincipalContext, in WorkflowRunListInput) (map[string]any, error) {
	limit, err := normalizeWorkflowRunListLimit(in.Limit)
	if err != nil {
		return nil, err
	}
	beforeRaw := strings.TrimSpace(in.Before)
	var beforeID uuid.UUID
	if beforeRaw != "" {
		parsed, perr := uuid.Parse(beforeRaw)
		if perr != nil || parsed == uuid.Nil {
			return nil, workflowtpl.ValidationErr("before must be a workflow run uuid")
		}
		beforeID = parsed
	}
	if pool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	var out map[string]any
	err = pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		convID, roomKey, rerr := resolveWorkflowRunConversationTx(ctx, tx, pc, in.ConversationID, in.Room)
		if rerr != nil {
			return rerr
		}
		args := []any{pc.TenantID, convID}
		cursorCond := ""
		if beforeID != uuid.Nil {
			cursorCond = ` AND (created_at, id) < (SELECT created_at, id FROM workflow_runs WHERE tenant_id = $1 AND id = $3)`
			args = append(args, beforeID)
		}
		args = append(args, limit+1)
		query := fmt.Sprintf(`
			SELECT id FROM workflow_runs
			WHERE tenant_id = $1 AND conversation_id = $2%s
			ORDER BY created_at DESC, id DESC
			LIMIT $%d`, cursorCond, len(args))
		rows, qerr := tx.Query(ctx, query, args...)
		if qerr != nil {
			return qerr
		}
		ids := make([]uuid.UUID, 0, limit+1)
		for rows.Next() {
			var id uuid.UUID
			if serr := rows.Scan(&id); serr != nil {
				rows.Close()
				return serr
			}
			ids = append(ids, id)
		}
		if rerr := rows.Err(); rerr != nil {
			rows.Close()
			return rerr
		}
		rows.Close()
		hasMore := len(ids) > limit
		if hasMore {
			ids = ids[:limit]
		}
		runs := make([]map[string]any, 0, len(ids))
		for _, id := range ids {
			payload, lerr := buildWorkflowRunPayloadTx(ctx, tx, pc, id, false)
			if lerr != nil {
				return lerr
			}
			runs = append(runs, payload)
		}
		nextCursor := ""
		if hasMore && len(runs) > 0 {
			nextCursor = runs[len(runs)-1]["run_id"].(string)
		}
		out = map[string]any{
			"conversation_id": convID.String(),
			"room":            roomKey,
			"runs":            runs,
			"data":            runs,
			"limit":           limit,
			"has_more":        hasMore,
			"next_cursor":     nextCursor,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CancelWorkflowRun cancels a run: unfinished step cards become failed, active
// dispatches settle as failed(workflow_canceled) and open gates resolve as canceled.
func CancelWorkflowRun(ctx context.Context, pool *db.Pool, pc *domain.PrincipalContext, runIDRaw string) (map[string]any, error) {
	if !pc.HasProfile("writer") {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
	}
	runID, err := uuid.Parse(strings.TrimSpace(runIDRaw))
	if err != nil || runID == uuid.Nil {
		return nil, workflowtpl.ValidationErr("run_id must be a uuid")
	}
	if pool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	var out map[string]any
	err = pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		row, lerr := loadWorkflowRunRowTx(ctx, tx, pc.TenantID, runID)
		if lerr != nil {
			return lerr
		}
		if _, verr := workflowtpl.ValidateConversation(ctx, tx, pc.TenantID, pc.EffectiveUserID().String(), row.ConversationID.String()); verr != nil {
			return verr
		}
		if row.Status == "canceled" || row.CanceledAt != nil {
			payload, perr := buildWorkflowRunPayloadTx(ctx, tx, pc, runID, true)
			if perr != nil {
				return perr
			}
			out = payload
			return nil
		}
		// Refuse to cancel an already settled run.
		current, perr := buildWorkflowRunPayloadTx(ctx, tx, pc, runID, false)
		if perr != nil {
			return perr
		}
		if st, _ := current["status"].(string); st == "succeeded" || st == "failed" {
			return domain.NewError(http.StatusConflict, domain.ErrConflict, "workflow run is already finished: "+st, nil)
		}
		me := pc.EffectiveUserID()
		if _, uerr := tx.Exec(ctx, `
			UPDATE workflow_runs
			SET status = 'canceled', canceled_at = NOW(), canceled_by = $3, updated_at = NOW()
			WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, runID, me); uerr != nil {
			return uerr
		}
		if _, derr := tx.Exec(ctx, `
			UPDATE agent_task_dispatches
			SET status = 'failed', outcome = 'workflow_canceled', finished_at = NOW()
			WHERE tenant_id = $1 AND status = 'active' AND task_id IN (
				SELECT id FROM agent_room_messages
				WHERE tenant_id = $1 AND conversation_id = $2 AND kind = 'dispatch'
				  AND metadata->>'workflow_run_id' = $3
			)
		`, pc.TenantID, row.ConversationID, runID.String()); derr != nil {
			return derr
		}
		if _, gerr := tx.Exec(ctx, `
			UPDATE agent_task_gates
			SET status = 'resolved', resolution = 'canceled', resolved_by = $3, resolved_at = NOW()
			WHERE tenant_id = $1 AND status = 'open' AND task_id IN (
				SELECT id FROM agent_room_messages
				WHERE tenant_id = $1 AND conversation_id = $2 AND kind = 'dispatch'
				  AND metadata->>'workflow_run_id' = $4
			)
		`, pc.TenantID, row.ConversationID, me, runID.String()); gerr != nil {
			return gerr
		}
		if _, terr := tx.Exec(ctx, `
			UPDATE agent_room_messages
			SET status = 'failed', updated_at = NOW(),
			    metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object('workflow_canceled', true, 'last_error', 'workflow_canceled')
			WHERE tenant_id = $1 AND conversation_id = $2 AND kind = 'dispatch'
			  AND metadata->>'workflow_run_id' = $3 AND status IN ('open', 'blocked', 'claimed')
		`, pc.TenantID, row.ConversationID, runID.String()); terr != nil {
			return terr
		}
		payload, perr := buildWorkflowRunPayloadTx(ctx, tx, pc, runID, false)
		if perr != nil {
			return perr
		}
		out = payload
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// handleTemplateRun implements the MCP template_run tool.
func (s *Server) handleTemplateRun(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	if !pc.HasProfile("writer") {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
	}
	var in struct {
		Action         string            `json:"action"`
		TemplateID     string            `json:"template_id"`
		ID             string            `json:"id"`
		ConversationID string            `json:"conversation_id"`
		Room           string            `json:"room"`
		Variables      map[string]string `json:"variables"`
		IdempotencyKey string            `json:"idempotency_key"`
		RunID          string            `json:"run_id"`
		Limit          *int              `json:"limit"`
		Before         string            `json:"before"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, workflowtpl.ValidationErr("invalid arguments")
	}
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action == "" {
		action = "start"
	}
	switch action {
	case "start":
		tid := strings.TrimSpace(in.TemplateID)
		if tid == "" {
			tid = strings.TrimSpace(in.ID)
		}
		return StartWorkflowRun(ctx, s.appPool, pc, WorkflowRunStartInput{
			TemplateID:     tid,
			ConversationID: in.ConversationID,
			Room:           in.Room,
			Variables:      in.Variables,
			IdempotencyKey: in.IdempotencyKey,
		})
	case "get":
		rid := strings.TrimSpace(in.RunID)
		if rid == "" {
			rid = strings.TrimSpace(in.ID)
		}
		return GetWorkflowRun(ctx, s.appPool, pc, rid)
	case "list":
		return ListWorkflowRuns(ctx, s.appPool, pc, WorkflowRunListInput{
			ConversationID: in.ConversationID,
			Room:           in.Room,
			Limit:          in.Limit,
			Before:         in.Before,
		})
	case "cancel":
		rid := strings.TrimSpace(in.RunID)
		if rid == "" {
			rid = strings.TrimSpace(in.ID)
		}
		return CancelWorkflowRun(ctx, s.appPool, pc, rid)
	default:
		return nil, workflowtpl.ValidationErr("action must be start, get, list, or cancel")
	}
}

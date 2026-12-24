package mcp

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// This file implements task orchestration v2 primitives shared by room_post, room_read
// (claim_for), conversation_task and REST task transitions:
//   - DAG dependencies (agent_room_messages.depends_on) with blocked -> open unlocking
//   - dispatch attempts with leases (agent_task_dispatches) + lazy stale-lease reclaim
//   - decision gates (agent_task_gates) that block a task until the first resolution
//   - pool addressing: @all, @idle and @<agent-type> resolved against online relay nodes

const (
	defaultTaskLeaseSeconds = 900
	minTaskLeaseSeconds     = 30
	maxTaskLeaseSeconds     = 86400
	maxTaskRetries          = 3
	maxTaskDependsOn        = 20
	maxGateOptions          = 8
)

// taskKinds are the blackboard message kinds that behave as task cards.
func isTaskKind(kind string) bool {
	switch kind {
	case "dispatch", "handoff", "question":
		return true
	}
	return false
}

// isValidTaskStatus reports whether s is a supported task card status.
func isValidTaskStatus(s string) bool {
	switch s {
	case "open", "blocked", "claimed", "done", "failed":
		return true
	}
	return false
}

// taskLeaseSeconds validates an optional lease override, defaulting to 15 minutes.
func taskLeaseSeconds(v *int) (int, error) {
	if v == nil {
		return defaultTaskLeaseSeconds, nil
	}
	if *v < minTaskLeaseSeconds || *v > maxTaskLeaseSeconds {
		return 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest,
			fmt.Sprintf("lease_seconds must be between %d and %d", minTaskLeaseSeconds, maxTaskLeaseSeconds), nil)
	}
	return *v, nil
}

// uuidStrings renders a uuid slice as strings (never nil, so JSON encodes [] not null).
func uuidStrings(ids []uuid.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.String())
	}
	return out
}

// parseTaskDependsOn parses optional dependency ids (uuids), de-duplicating them.
func parseTaskDependsOn(raw []string) ([]uuid.UUID, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > maxTaskDependsOn {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest,
			fmt.Sprintf("depends_on accepts at most %d task ids", maxTaskDependsOn), nil)
	}
	out := make([]uuid.UUID, 0, len(raw))
	seen := map[uuid.UUID]bool{}
	for _, item := range raw {
		id, err := uuid.Parse(strings.TrimSpace(item))
		if err != nil || id == uuid.Nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "depends_on must contain task message uuids", nil)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Pool addressing (@all / @idle / @<agent-type>)
// ---------------------------------------------------------------------------

// poolDirectiveKind returns the normalized group name when raw is a pool directive
// ("@all", "@idle", or "@claude" / "@codex" / ...), otherwise "".
func poolDirectiveKind(raw string) string {
	v := strings.TrimSpace(raw)
	if !strings.HasPrefix(v, "@") {
		return ""
	}
	g := strings.ToLower(strings.TrimPrefix(v, "@"))
	if g == "all" || g == "idle" || isPoolAgentType(g) {
		return g
	}
	return ""
}

// isPoolAgentType reports whether s names a CLI agent family usable as a pool group.
func isPoolAgentType(s string) bool {
	switch s {
	case "claude", "codex", "gemini", "grok", "agy", "antigravity", "cursor", "copilot",
		"opencode", "pi", "muse", "droid", "hermes":
		return true
	}
	return false
}

// extractPoolDirectives collects pool directives from the raw recipients in order.
func extractPoolDirectives(toAgent string, toAgents []string, broadcast bool) []string {
	if broadcast {
		return nil
	}
	var groups []string
	add := func(g string) {
		if g == "" {
			return
		}
		for _, x := range groups {
			if x == g {
				return
			}
		}
		groups = append(groups, g)
	}
	add(poolDirectiveKind(toAgent))
	for _, r := range toAgents {
		add(poolDirectiveKind(r))
	}
	return groups
}

// resolvePoolDirectivesTx resolves pool groups against online relay nodes in a room.
//   - @all  : every online agent in the room (returned as to_agents)
//   - @idle : one online agent not currently holding a claimed task in the room
//   - @type : one online agent of that CLI family, preferring an idle one
//
// When exactly one single-pick result is produced it is returned as toAgent; otherwise
// all picks/all-members are returned as toAgents. No match is a 409 so callers fail
// fast instead of queueing a dispatch nobody can read.
func resolvePoolDirectivesTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, room string, groups []string) (string, []string, error) {
	if len(groups) == 0 {
		return "", nil, nil
	}
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT LOWER(a) FROM agent_relay_nodes, unnest(agents) a
		WHERE tenant_id = $1 AND status = 'online'
		  AND last_seen_at > NOW() - INTERVAL '90 seconds'
		  AND $2 = ANY(rooms) AND a <> ''
		ORDER BY 1`, tenantID, room)
	if err != nil {
		return "", nil, err
	}
	var online []string
	for rows.Next() {
		var a string
		if rows.Scan(&a) == nil && a != "" {
			online = append(online, a)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return "", nil, err
	}
	rows.Close()
	if len(online) == 0 {
		return "", nil, domain.NewError(http.StatusConflict, domain.ErrConflict,
			fmt.Sprintf("no online relay agent in room %q matches @%s", room, strings.Join(groups, ", @")),
			map[string]any{"action_required": "start_relay", "room": room, "groups": groups})
	}

	brows, err := tx.Query(ctx, `
		SELECT DISTINCT LOWER(x) FROM (
			SELECT to_agent AS x FROM agent_room_messages
			WHERE tenant_id = $1 AND room = $2 AND status = 'claimed'
			  AND kind IN ('dispatch', 'handoff', 'question') AND to_agent <> ''
			UNION
			SELECT ta AS x FROM agent_room_messages, unnest(to_agents) ta
			WHERE tenant_id = $1 AND room = $2 AND status = 'claimed'
			  AND kind IN ('dispatch', 'handoff', 'question')
		) busy`, tenantID, room)
	if err != nil {
		return "", nil, err
	}
	busy := map[string]bool{}
	for brows.Next() {
		var a string
		if brows.Scan(&a) == nil && a != "" {
			busy[a] = true
		}
	}
	if err := brows.Err(); err != nil {
		brows.Close()
		return "", nil, err
	}
	brows.Close()

	firstIdle := func(list []string) string {
		for _, a := range list {
			if !busy[a] {
				return a
			}
		}
		return ""
	}
	typed := func(typ string) []string {
		out := make([]string, 0)
		for _, a := range online {
			if a == typ || strings.HasPrefix(a, typ+"-") || strings.HasPrefix(a, typ+"_") {
				out = append(out, a)
			}
		}
		return out
	}

	var picked []string
	var multi []string
	for _, g := range groups {
		switch {
		case g == "all":
			multi = append(multi, online...)
		case g == "idle":
			pick := firstIdle(online)
			if pick == "" {
				return "", nil, domain.NewError(http.StatusConflict, domain.ErrConflict,
					fmt.Sprintf("no idle agent in room %q: all online agents (%s) hold claimed tasks", room, strings.Join(online, ", ")),
					map[string]any{"action_required": "wait_or_retry", "room": room, "online_agents": online})
			}
			picked = append(picked, pick)
		default:
			cands := typed(g)
			if len(cands) == 0 {
				return "", nil, domain.NewError(http.StatusConflict, domain.ErrConflict,
					fmt.Sprintf("no online %s agent in room %q; online agents: %s", g, room, strings.Join(online, ", ")),
					map[string]any{"action_required": "start_relay", "room": room, "online_agents": online})
			}
			pick := firstIdle(cands)
			if pick == "" {
				pick = cands[0]
			}
			picked = append(picked, pick)
		}
	}
	sort.Strings(multi)
	seen := map[string]bool{}
	uniqMulti := make([]string, 0, len(multi))
	for _, a := range multi {
		if !seen[a] {
			seen[a] = true
			uniqMulti = append(uniqMulti, a)
		}
	}
	if len(uniqMulti) == 0 && len(picked) == 1 {
		return picked[0], nil, nil
	}
	out := make([]string, 0, len(picked)+len(uniqMulti))
	for _, p := range picked {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	out = append(out, uniqMulti...)
	return "", out, nil
}

// ---------------------------------------------------------------------------
// Dispatch attempts, leases and lazy reclaim
// ---------------------------------------------------------------------------

// reclaimStaleTasksTx abandons active dispatch attempts whose lease expired and returns
// their tasks to open (or failed once maxTaskRetries is reached). It is cheap thanks to
// the partial index idx_agent_task_dispatches_lease and runs lazily at the start of
// every task read/claim, so no background worker is required for crash recovery.
func reclaimStaleTasksTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) (int, error) {
	// Exponential backoff: attempt 1 -> 5s, attempt 2 -> 15s, later -> 60s (mirrors
	// TaskLeaseRetryBackoffSeconds). retry_after_epoch is compared with EXTRACT(EPOCH)
	// by the claim query so reopened tasks are not immediately re-claimed.
	var n int
	err := tx.QueryRow(ctx, `
		WITH abandoned AS (
			UPDATE agent_task_dispatches
			SET status = 'abandoned', outcome = 'lease_expired', finished_at = NOW()
			WHERE tenant_id = $1 AND status = 'active' AND lease_expires_at < NOW()
			RETURNING task_id
		), targets AS (
			SELECT m.id,
			       COALESCE((m.metadata->>'retry_count')::int, 0) + 1 AS new_retry,
			       CASE WHEN COALESCE((m.metadata->>'retry_count')::int, 0) <= 0 THEN 5
			            WHEN COALESCE((m.metadata->>'retry_count')::int, 0) = 1 THEN 15
			            ELSE 60 END AS backoff
			FROM agent_room_messages m
			WHERE m.tenant_id = $1 AND m.status = 'claimed' AND m.id IN (SELECT task_id FROM abandoned)
		), bumped AS (
			UPDATE agent_room_messages m
			SET status = CASE WHEN t.new_retry >= $2 THEN 'failed' ELSE 'open' END,
			    claimed_by_node = '',
			    claimed_at = NULL,
			    updated_at = NOW(),
			    metadata = ((COALESCE(m.metadata, '{}'::jsonb) - 'claimed_by_human' - 'claimed_by_name' - 'claimed_at' - 'dispatch_id' - 'lease_seconds' - 'lease_expires_at')
			        || jsonb_build_object(
			            'retry_count', t.new_retry,
			            'reclaimed_at', NOW()::text,
			            'last_error', 'lease_expired',
			            'retry_backoff_seconds', t.backoff,
			            'retry_after_epoch', (EXTRACT(EPOCH FROM NOW())::bigint + t.backoff)::text))
			FROM targets t
			WHERE m.tenant_id = $1 AND m.id = t.id
			RETURNING m.id
		)
		SELECT COUNT(*) FROM bumped`, tenantID, maxTaskRetries).Scan(&n)
	return n, err
}

// createDispatchAttemptTx releases any stray active attempt for the task and inserts a
// new attempt row, returning its id, attempt number and lease expiry.
func createDispatchAttemptTx(ctx context.Context, tx pgx.Tx, tenantID, taskID uuid.UUID, convID *uuid.UUID, agent, nodeID, mode string, leaseSec int) (uuid.UUID, int, time.Time, error) {
	if _, err := tx.Exec(ctx, `
		UPDATE agent_task_dispatches
		SET status = 'released', outcome = 'superseded', finished_at = NOW()
		WHERE tenant_id = $1 AND task_id = $2 AND status = 'active'`, tenantID, taskID); err != nil {
		return uuid.Nil, 0, time.Time{}, err
	}
	var id uuid.UUID
	var attempt int
	var expires time.Time
	err := tx.QueryRow(ctx, `
		INSERT INTO agent_task_dispatches (tenant_id, task_id, conversation_id, attempt_no, mode, agent, node_id, lease_seconds, lease_expires_at)
		SELECT $1, $2, $3,
		       COALESCE((SELECT MAX(attempt_no) FROM agent_task_dispatches WHERE tenant_id = $1 AND task_id = $2), 0) + 1,
		       $4, $5, $6, $7, NOW() + make_interval(secs => $7::int)
		RETURNING id, attempt_no, lease_expires_at`,
		tenantID, taskID, convID, mode, agent, nodeID, leaseSec).Scan(&id, &attempt, &expires)
	if err != nil {
		return uuid.Nil, 0, time.Time{}, err
	}
	return id, attempt, expires, nil
}

// finalizeDispatchTx settles the active attempt of a task (succeeded / failed / released).
func finalizeDispatchTx(ctx context.Context, tx pgx.Tx, tenantID, taskID uuid.UUID, status, outcome string) error {
	_, err := tx.Exec(ctx, `
		UPDATE agent_task_dispatches
		SET status = $3, outcome = $4, finished_at = NOW()
		WHERE tenant_id = $1 AND task_id = $2 AND status = 'active'`, tenantID, taskID, status, outcome)
	return err
}

// unlockDependentsTx moves blocked tasks whose dependencies are now all done (and that
// have no open gate) to open. Returns the number of unlocked tasks.
func unlockDependentsTx(ctx context.Context, tx pgx.Tx, tenantID, completedTaskID uuid.UUID) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `
		WITH unlocked AS (
			UPDATE agent_room_messages d
			SET status = 'open', updated_at = NOW()
			WHERE d.tenant_id = $1 AND d.status = 'blocked'
			  AND d.kind IN ('dispatch', 'handoff', 'question')
			  AND d.depends_on @> ARRAY[$2]::uuid[]
			  AND NOT EXISTS (
			      SELECT 1 FROM unnest(d.depends_on) AS dep(id)
			      LEFT JOIN agent_room_messages t ON t.id = dep.id AND t.tenant_id = $1
			      WHERE t.id IS NULL OR t.status <> 'done'
			  )
			  AND NOT EXISTS (SELECT 1 FROM agent_task_gates g WHERE g.task_id = d.id AND g.status = 'open')
			RETURNING d.id
		)
		SELECT COUNT(*) FROM unlocked`, tenantID, completedTaskID).Scan(&n)
	return n, err
}

// refreshTaskGateStateTx recomputes open/blocked for a task whose status is open or
// blocked (after a gate is resolved or a retry resets a blocked/failed task).
func refreshTaskGateStateTx(ctx context.Context, tx pgx.Tx, tenantID, taskID uuid.UUID) error {
	_, err := tx.Exec(ctx, `
		UPDATE agent_room_messages m
		SET status = CASE WHEN
		        EXISTS (
		            SELECT 1 FROM unnest(m.depends_on) AS dep(id)
		            LEFT JOIN agent_room_messages t ON t.id = dep.id AND t.tenant_id = $1
		            WHERE t.id IS NULL OR t.status <> 'done'
		        )
		        OR EXISTS (SELECT 1 FROM agent_task_gates g WHERE g.task_id = m.id AND g.status = 'open')
		    THEN 'blocked' ELSE 'open' END,
		    updated_at = NOW()
		WHERE m.tenant_id = $1 AND m.id = $2
		  AND m.status IN ('open', 'blocked')
		  AND m.kind IN ('dispatch', 'handoff', 'question')`, tenantID, taskID)
	return err
}

// ---------------------------------------------------------------------------
// Shared orchestration helpers (used by MCP handlers and REST handlers alike)
// ---------------------------------------------------------------------------

// ReclaimStaleTasksTx is the exported lease sweep used by both MCP and REST callers.
func ReclaimStaleTasksTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) (int, error) {
	return reclaimStaleTasksTx(ctx, tx, tenantID)
}

// TaskLeaseSeconds validates an optional lease override (30..86400, default 900).
func TaskLeaseSeconds(v *int) (int, error) { return taskLeaseSeconds(v) }

// ParseTaskMessageIDs validates an explicit batch claim list (1..50 task uuids).
func ParseTaskMessageIDs(raw []string) ([]uuid.UUID, error) { return parseTaskMessageIDs(raw) }

// parseTaskMessageIDs validates an explicit batch claim list (1..50 task uuids).
func parseTaskMessageIDs(raw []string) ([]uuid.UUID, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > 50 {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "message_ids accepts at most 50 task ids", nil)
	}
	out := make([]uuid.UUID, 0, len(raw))
	seen := map[uuid.UUID]bool{}
	for _, item := range raw {
		id, err := uuid.Parse(strings.TrimSpace(item))
		if err != nil || id == uuid.Nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "message_ids must contain task message uuids", nil)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out, nil
}

// ClaimTaskTx claims one open task inside an existing transaction: it supersedes any
// stray active attempt, creates a fresh dispatch attempt with leaseSec and stamps the
// task card as claimed. The stored agent is the claiming agent handle, or the human
// principal id when claimed by a human.
func ClaimTaskTx(ctx context.Context, tx pgx.Tx, tenantID, convID, taskID, humanID uuid.UUID, displayName, agent, mode string, leaseSec int) (map[string]any, error) {
	assignee := strings.TrimSpace(agent)
	if assignee == "" {
		assignee = humanID.String()
	}
	dispatchID, attemptNo, expires, err := createDispatchAttemptTx(ctx, tx, tenantID, taskID, &convID, assignee, "", mode, leaseSec)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, conversationTaskClaimSQL, tenantID, humanID.String(), displayName, taskID, convID, dispatchID.String(), leaseSec); err != nil {
		return nil, err
	}
	var taskPriority int
	var taskDueAt, taskBody string
	if err := tx.QueryRow(ctx, `
		SELECT CASE WHEN COALESCE(metadata->>'priority','') ~ '^[1-5]$' THEN (metadata->>'priority')::int ELSE 3 END,
		       COALESCE(metadata->>'due_at',''), body
		FROM agent_room_messages WHERE tenant_id=$1 AND id=$2`, tenantID, taskID).Scan(&taskPriority, &taskDueAt, &taskBody); err != nil {
		return nil, err
	}
	item := map[string]any{
		"message_id":       taskID.String(),
		"status":           "claimed",
		"agent":            assignee,
		"body":             taskBody,
		"dispatch_id":      dispatchID.String(),
		"attempt_no":       attemptNo,
		"lease_seconds":    leaseSec,
		"lease_expires_at": expires.UTC().Format(time.RFC3339),
		"priority":         taskPriority,
		"overdue":          taskDueIsOverdue(taskDueAt, "claimed", time.Now().UTC()),
	}
	if taskDueAt != "" {
		item["due_at"] = taskDueAt
	}
	return item, nil
}

// ClaimNextOpenTasksTx drains the open queue of a conversation inside one transaction.
//   - explicitIDs non-empty: claims exactly those tasks (all must be open; otherwise 409).
//   - explicitIDs empty: claims up to limit oldest open tasks addressed to agent (or
//     broadcast), using FOR UPDATE SKIP LOCKED so concurrent agents never claim the same card.
func ClaimNextOpenTasksTx(ctx context.Context, tx pgx.Tx, tenantID, convID uuid.UUID, agent string, limit int, humanID uuid.UUID, displayName string, leaseSec int, explicitIDs []uuid.UUID) ([]map[string]any, error) {
	agent = strings.ToLower(strings.TrimSpace(agent))
	var ids []uuid.UUID
	if len(explicitIDs) > 0 {
		rows, err := tx.Query(ctx, `
			SELECT id FROM agent_room_messages
			WHERE tenant_id = $1 AND conversation_id = $2
			  AND kind IN ('dispatch', 'handoff', 'question')
			  AND status = 'open'
			  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
			  AND id = ANY($3::uuid[])
			ORDER BY created_at ASC, id ASC
			FOR UPDATE`, tenantID, convID, explicitIDs)
		if err != nil {
			return nil, err
		}
		seen := map[uuid.UUID]bool{}
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			ids = append(ids, id)
			seen[id] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
		var missing []string
		for _, want := range explicitIDs {
			if !seen[want] {
				missing = append(missing, want.String())
			}
		}
		if len(missing) > 0 {
			return nil, domain.NewError(http.StatusConflict, domain.ErrConflict,
				"one or more tasks are not open: "+strings.Join(missing, ", "),
				map[string]any{"not_open": missing})
		}
	} else {
		args := []any{tenantID, convID}
		filter := ""
		if agent != "" {
			n := fmt.Sprintf("$%d", len(args)+1)
			filter = fmt.Sprintf(` AND ((COALESCE(to_agent,'')='' AND cardinality(to_agents)=0) OR LOWER(to_agent)=%[1]s OR EXISTS (SELECT 1 FROM unnest(to_agents) a WHERE LOWER(a)=%[1]s) OR EXISTS (SELECT 1 FROM unnest(mentions) mm WHERE LOWER(mm)=%[1]s))`, n)
			args = append(args, agent)
		}
		args = append(args, limit)
		rows, err := tx.Query(ctx, fmt.Sprintf(`
			SELECT id FROM agent_room_messages
			WHERE tenant_id = $1 AND conversation_id = $2
			  AND kind IN ('dispatch', 'handoff', 'question')
			  AND status = 'open'
			  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
			  AND (CASE WHEN COALESCE(metadata->>'retry_after_epoch','') ~ '^[0-9]+$'
			            THEN (metadata->>'retry_after_epoch')::bigint ELSE 0 END) <= EXTRACT(EPOCH FROM NOW())::bigint%s
			ORDER BY
			  CASE WHEN COALESCE(metadata->>'priority','') ~ '^[1-5]$' THEN (metadata->>'priority')::int ELSE 3 END DESC,
			  CASE WHEN COALESCE(metadata->>'due_at','') = '' THEN 1 ELSE 0 END ASC,
			  CASE WHEN COALESCE(metadata->>'due_at','') ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$'
			       THEN metadata->>'due_at' END ASC NULLS LAST,
			  created_at ASC, id ASC
			FOR UPDATE SKIP LOCKED
			LIMIT $%d`, filter, len(args)), args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	claimed := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		item, err := ClaimTaskTx(ctx, tx, tenantID, convID, id, humanID, displayName, agent, "claim", leaseSec)
		if err != nil {
			return nil, err
		}
		claimed = append(claimed, item)
	}
	return claimed, nil
}

// TaskStatsTx collects scheduling KPIs for the task cards of one conversation:
// queue depth by status, gate/dispatch counters, completion latency (avg/p50/p95 over
// succeeded dispatches) and recent throughput.
func TaskStatsTx(ctx context.Context, tx pgx.Tx, tenantID, convID uuid.UUID) (map[string]any, error) {
	var open, blocked, claimed, done, failed, total, retries int
	var oldestOpen *time.Time
	if err := tx.QueryRow(ctx, `
		SELECT
		  COUNT(*) FILTER (WHERE status = 'open'),
		  COUNT(*) FILTER (WHERE status = 'blocked'),
		  COUNT(*) FILTER (WHERE status = 'claimed'),
		  COUNT(*) FILTER (WHERE status = 'done'),
		  COUNT(*) FILTER (WHERE status = 'failed'),
		  COUNT(*),
		  COALESCE(SUM(COALESCE((metadata->>'retry_count')::int, 0)), 0),
		  MIN(created_at) FILTER (WHERE status = 'open')
		FROM agent_room_messages
		WHERE tenant_id = $1 AND conversation_id = $2
		  AND kind IN ('dispatch', 'handoff', 'question')
		  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE`, tenantID, convID).
		Scan(&open, &blocked, &claimed, &done, &failed, &total, &retries, &oldestOpen); err != nil {
		return nil, err
	}
	var active, expiring, abandoned, succeeded, failedDispatch, doneLastHour int
	var avgSec, p50Sec, p95Sec *float64
	if err := tx.QueryRow(ctx, `
		SELECT
		  COUNT(*) FILTER (WHERE d.status = 'active'),
		  COUNT(*) FILTER (WHERE d.status = 'active' AND d.lease_expires_at < NOW() + INTERVAL '120 seconds'),
		  COUNT(*) FILTER (WHERE d.status = 'abandoned'),
		  COUNT(*) FILTER (WHERE d.status = 'succeeded'),
		  COUNT(*) FILTER (WHERE d.status = 'failed'),
		  COUNT(*) FILTER (WHERE d.status = 'succeeded' AND d.finished_at >= NOW() - INTERVAL '1 hour'),
		  AVG(EXTRACT(EPOCH FROM (d.finished_at - d.created_at))) FILTER (WHERE d.status = 'succeeded'),
		  PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY EXTRACT(EPOCH FROM (d.finished_at - d.created_at))) FILTER (WHERE d.status = 'succeeded'),
		  PERCENTILE_CONT(0.95) WITHIN GROUP (ORDER BY EXTRACT(EPOCH FROM (d.finished_at - d.created_at))) FILTER (WHERE d.status = 'succeeded')
		FROM agent_task_dispatches d
		WHERE d.tenant_id = $1 AND d.task_id IN (
		  SELECT id FROM agent_room_messages
		  WHERE tenant_id = $1 AND conversation_id = $2 AND kind IN ('dispatch', 'handoff', 'question'))`, tenantID, convID).
		Scan(&active, &expiring, &abandoned, &succeeded, &failedDispatch, &doneLastHour, &avgSec, &p50Sec, &p95Sec); err != nil {
		return nil, err
	}
	var openGates, resolvedGates int
	if err := tx.QueryRow(ctx, `
		SELECT COUNT(*) FILTER (WHERE g.status = 'open'), COUNT(*) FILTER (WHERE g.status = 'resolved')
		FROM agent_task_gates g
		JOIN agent_room_messages m ON m.id = g.task_id AND m.tenant_id = g.tenant_id
		WHERE g.tenant_id = $1 AND m.conversation_id = $2`, tenantID, convID).Scan(&openGates, &resolvedGates); err != nil {
		return nil, err
	}
	// Deadline pressure: open/blocked/claimed cards whose canonical UTC due_at is past.
	var overdue int
	if err := tx.QueryRow(ctx, `
		SELECT COUNT(*) FROM agent_room_messages
		WHERE tenant_id = $1 AND conversation_id = $2
		  AND kind IN ('dispatch', 'handoff', 'question')
		  AND status IN ('open', 'blocked', 'claimed')
		  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
		  AND COALESCE(metadata->>'due_at','') ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$'
		  AND metadata->>'due_at' < to_char(NOW() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')`, tenantID, convID).Scan(&overdue); err != nil {
		return nil, err
	}
	priorityCounts := map[string]int{"1": 0, "2": 0, "3": 0, "4": 0, "5": 0}
	prows, perr := tx.Query(ctx, `
		SELECT CASE WHEN COALESCE(metadata->>'priority','') ~ '^[1-5]$' THEN (metadata->>'priority')::int ELSE 3 END AS p,
		       COUNT(*)
		FROM agent_room_messages
		WHERE tenant_id = $1 AND conversation_id = $2
		  AND kind IN ('dispatch', 'handoff', 'question')
		  AND status IN ('open', 'blocked', 'claimed')
		  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
		GROUP BY 1`, tenantID, convID)
	if perr != nil {
		return nil, perr
	}
	for prows.Next() {
		var p, c int
		if serr := prows.Scan(&p, &c); serr != nil {
			prows.Close()
			return nil, serr
		}
		priorityCounts[fmt.Sprintf("%d", p)] = c
	}
	if rerr := prows.Err(); rerr != nil {
		prows.Close()
		return nil, rerr
	}
	prows.Close()
	// Usage / cost roll-up reported by workers on task completion.
	var usageIn, usageOut int64
	var usageCost, usageDuration float64
	var usageTasks int
	if err := tx.QueryRow(ctx, `
		WITH u AS (
			SELECT
			  CASE WHEN COALESCE(metadata->'usage'->>'input_tokens','') ~ '^[0-9]+$' THEN (metadata->'usage'->>'input_tokens')::bigint ELSE 0 END AS input_tokens,
			  CASE WHEN COALESCE(metadata->'usage'->>'output_tokens','') ~ '^[0-9]+$' THEN (metadata->'usage'->>'output_tokens')::bigint ELSE 0 END AS output_tokens,
			  CASE WHEN COALESCE(metadata->'usage'->>'cost_usd','') ~ '^[0-9]+(\.[0-9]+)?$' THEN (metadata->'usage'->>'cost_usd')::float8 ELSE 0 END AS cost_usd,
			  CASE WHEN COALESCE(metadata->'usage'->>'duration_seconds','') ~ '^[0-9]+(\.[0-9]+)?$' THEN (metadata->'usage'->>'duration_seconds')::float8 ELSE 0 END AS duration_seconds
			FROM agent_room_messages
			WHERE tenant_id = $1 AND conversation_id = $2
			  AND kind IN ('dispatch', 'handoff', 'question')
			  AND metadata ? 'usage'
		)
		SELECT COALESCE(SUM(input_tokens),0)::bigint, COALESCE(SUM(output_tokens),0)::bigint,
		       COALESCE(SUM(cost_usd),0)::float8, COALESCE(SUM(duration_seconds),0)::float8, COUNT(*)
		FROM u`, tenantID, convID).Scan(&usageIn, &usageOut, &usageCost, &usageDuration, &usageTasks); err != nil {
		return nil, err
	}
	usageByAgent := make([]map[string]any, 0)
	uarows, uaerr := tx.Query(ctx, `
		SELECT COALESCE(NULLIF(to_agent,''), NULLIF(metadata->>'claimed_by_name',''), 'unassigned') AS agent,
		       COALESCE(SUM(CASE WHEN COALESCE(metadata->'usage'->>'input_tokens','') ~ '^[0-9]+$' THEN (metadata->'usage'->>'input_tokens')::bigint ELSE 0 END),0)::bigint,
		       COALESCE(SUM(CASE WHEN COALESCE(metadata->'usage'->>'output_tokens','') ~ '^[0-9]+$' THEN (metadata->'usage'->>'output_tokens')::bigint ELSE 0 END),0)::bigint,
		       COALESCE(SUM(CASE WHEN COALESCE(metadata->'usage'->>'cost_usd','') ~ '^[0-9]+(\.[0-9]+)?$' THEN (metadata->'usage'->>'cost_usd')::float8 ELSE 0 END),0)::float8,
		       COUNT(*)
		FROM agent_room_messages
		WHERE tenant_id = $1 AND conversation_id = $2
		  AND kind IN ('dispatch', 'handoff', 'question')
		  AND metadata ? 'usage'
		GROUP BY 1
		ORDER BY 2 DESC, 1 ASC
		LIMIT 20`, tenantID, convID)
	if uaerr != nil {
		return nil, uaerr
	}
	for uarows.Next() {
		var agent string
		var inTok, outTok int64
		var cost float64
		var tasks int
		if serr := uarows.Scan(&agent, &inTok, &outTok, &cost, &tasks); serr != nil {
			uarows.Close()
			return nil, serr
		}
		usageByAgent = append(usageByAgent, map[string]any{
			"agent": agent, "input_tokens": inTok, "output_tokens": outTok,
			"total_tokens": inTok + outTok, "cost_usd": roundTaskFloat(cost, 6), "tasks": tasks,
		})
	}
	if rerr := uarows.Err(); rerr != nil {
		uarows.Close()
		return nil, rerr
	}
	uarows.Close()
	oldestAge := int64(0)
	if oldestOpen != nil {
		oldestAge = int64(time.Since(*oldestOpen).Seconds())
		if oldestAge < 0 {
			oldestAge = 0
		}
	}
	round := func(v *float64) any {
		if v == nil {
			return nil
		}
		return float64(int64(*v*1000+0.5)) / 1000
	}
	tasks := map[string]any{
		"open": open, "blocked": blocked, "claimed": claimed, "done": done, "failed": failed, "total": total,
		"backlog": open + blocked, "overdue": overdue, "priority": priorityCounts,
		"retry_count_total": retries, "oldest_open_age_seconds": oldestAge,
	}
	dispatches := map[string]any{
		"active": active, "lease_expiring_soon": expiring, "abandoned": abandoned,
		"succeeded": succeeded, "failed": failedDispatch, "succeeded_last_hour": doneLastHour,
		"avg_dispatch_seconds": round(avgSec), "p50_dispatch_seconds": round(p50Sec), "p95_dispatch_seconds": round(p95Sec),
	}
	gates := map[string]any{"open": openGates, "resolved": resolvedGates}
	usage := map[string]any{
		"input_tokens": usageIn, "output_tokens": usageOut, "total_tokens": usageIn + usageOut,
		"cost_usd": roundTaskFloat(usageCost, 6), "duration_seconds": roundTaskFloat(usageDuration, 3),
		"tasks_with_usage": usageTasks, "by_agent": usageByAgent,
	}
	kpis := map[string]any{
		"backlog":                 open + blocked,
		"oldest_open_age_seconds": oldestAge,
		"throughput_last_hour":    doneLastHour,
		"avg_dispatch_seconds":    round(avgSec),
		"p95_dispatch_seconds":    round(p95Sec),
		"lease_reclaims":          abandoned,
		"lease_expiring_soon":     expiring,
		"overdue":                 overdue,
		"total_cost_usd":          roundTaskFloat(usageCost, 6),
		"total_tokens":            usageIn + usageOut,
	}
	return map[string]any{
		"conversation_id": convID.String(),
		"action":          "stats",
		"tasks":           tasks,
		"dispatches":      dispatches,
		"gates":           gates,
		"usage":           usage,
		"kpis":            kpis,
		"generated_at":    time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func roundTaskFloat(v float64, places int) float64 {
	pow := 1.0
	for i := 0; i < places; i++ {
		pow *= 10
	}
	if v < 0 {
		return -float64(int64(-v*pow+0.5)) / pow
	}
	return float64(int64(v*pow+0.5)) / pow
}

// ListTaskDispatchesTx returns the dispatch attempt history of a conversation (optionally
// narrowed to one task), newest first. It backs the audit trail for worker_done disputes
// and stale-dispatch debugging.
func ListTaskDispatchesTx(ctx context.Context, tx pgx.Tx, tenantID, convID, taskID uuid.UUID, limit int) ([]map[string]any, error) {
	args := []any{tenantID, convID}
	filter := ""
	if taskID != uuid.Nil {
		filter = " AND d.task_id = $3"
		args = append(args, taskID)
	}
	args = append(args, limit)
	rows, err := tx.Query(ctx, fmt.Sprintf(`
		SELECT d.id, d.task_id, d.attempt_no, d.mode, d.agent, d.node_id, d.status, COALESCE(d.outcome, ''),
		       d.lease_seconds, d.lease_expires_at, d.created_at, d.finished_at
		FROM agent_task_dispatches d
		WHERE d.tenant_id = $1 AND d.task_id IN (
		  SELECT id FROM agent_room_messages
		  WHERE tenant_id = $1 AND conversation_id = $2 AND kind IN ('dispatch', 'handoff', 'question'))%s
		ORDER BY d.created_at DESC, d.id DESC
		LIMIT $%d`, filter, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, task uuid.UUID
		var attempt, leaseSec int
		var mode, agent, nodeID, status, outcome string
		var leaseExpires, createdAt time.Time
		var finishedAt *time.Time
		if err := rows.Scan(&id, &task, &attempt, &mode, &agent, &nodeID, &status, &outcome, &leaseSec, &leaseExpires, &createdAt, &finishedAt); err != nil {
			return nil, err
		}
		item := map[string]any{
			"dispatch_id":      id.String(),
			"task_id":          task.String(),
			"attempt_no":       attempt,
			"mode":             mode,
			"agent":            agent,
			"node_id":          nodeID,
			"status":           status,
			"outcome":          outcome,
			"lease_seconds":    leaseSec,
			"lease_expires_at": leaseExpires.UTC().Format(time.RFC3339),
			"created_at":       createdAt.UTC().Format(time.RFC3339),
		}
		if finishedAt != nil {
			item["finished_at"] = finishedAt.UTC().Format(time.RFC3339)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

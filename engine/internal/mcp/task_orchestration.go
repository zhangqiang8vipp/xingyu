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
	var n int
	err := tx.QueryRow(ctx, `
		WITH abandoned AS (
			UPDATE agent_task_dispatches
			SET status = 'abandoned', outcome = 'lease_expired', finished_at = NOW()
			WHERE tenant_id = $1 AND status = 'active' AND lease_expires_at < NOW()
			RETURNING task_id
		), bumped AS (
			UPDATE agent_room_messages m
			SET status = CASE WHEN COALESCE((m.metadata->>'retry_count')::int, 0) + 1 >= $2 THEN 'failed' ELSE 'open' END,
			    claimed_by_node = '',
			    claimed_at = NULL,
			    updated_at = NOW(),
			    metadata = ((COALESCE(m.metadata, '{}'::jsonb) - 'claimed_by_human' - 'claimed_by_name' - 'claimed_at' - 'dispatch_id')
			        || jsonb_build_object(
			            'retry_count', COALESCE((m.metadata->>'retry_count')::int, 0) + 1,
			            'reclaimed_at', NOW()::text,
			            'last_error', 'lease_expired'))
			WHERE m.tenant_id = $1 AND m.status = 'claimed' AND m.id IN (SELECT task_id FROM abandoned)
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
		       $4, $5, $6, $7, NOW() + make_interval(secs => $7)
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
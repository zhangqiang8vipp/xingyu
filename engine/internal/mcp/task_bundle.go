package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// Task control bundle (P2): scheduling priority / deadline, structured handoff
// bundles and usage/cost reporting. All validation happens before DB access and is
// shared by MCP conversation_task and the REST task action endpoints.

const (
	taskPriorityMin     = 1
	taskPriorityMax     = 5
	taskPriorityDefault = 3

	taskDueAtLayout = time.RFC3339

	taskHandoffMaxTokens = 1_000_000_000_000
	taskUsageMaxCostUSD  = 1_000_000.0
	taskUsageMaxDuration = 86_400.0
	taskListMaxItems     = 20
	taskTextMaxRunes     = 500
)

// TaskHandoff is the structured completion bundle submitted with complete.
type TaskHandoff struct {
	Summary   string         `json:"summary,omitempty"`
	Artifacts []roomArtifact `json:"artifacts,omitempty"`
	NextSteps []string       `json:"next_steps,omitempty"`
	Decisions []string       `json:"decisions,omitempty"`
	Notes     string         `json:"notes,omitempty"`
}

// TaskUsage is the optional token / cost report submitted with complete or fail.
type TaskUsage struct {
	Model           string  `json:"model,omitempty"`
	InputTokens     int64   `json:"input_tokens,omitempty"`
	OutputTokens    int64   `json:"output_tokens,omitempty"`
	CostUSD         float64 `json:"cost_usd,omitempty"`
	DurationSeconds float64 `json:"duration_seconds,omitempty"`
}

func taskControlErr(msg string) error {
	return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, msg, nil)
}

// NormalizeTaskPriority validates an optional 1..5 priority (1=lowest, 5=urgent).
// Nil returns the default 3 with has=false so callers can leave metadata untouched.
func NormalizeTaskPriority(v *int) (priority int, has bool, err error) {
	if v == nil {
		return taskPriorityDefault, false, nil
	}
	if *v < taskPriorityMin || *v > taskPriorityMax {
		return 0, false, taskControlErr(fmt.Sprintf("priority must be between %d and %d", taskPriorityMin, taskPriorityMax))
	}
	return *v, true, nil
}

// NormalizeTaskDueAt validates an optional RFC3339 deadline and canonicalizes it to
// UTC RFC3339 so SQL can order and compare deadlines lexicographically.
func NormalizeTaskDueAt(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	if utf8.RuneCountInString(v) > 64 || strings.IndexFunc(v, unicode.IsControl) >= 0 {
		return "", taskControlErr("due_at must be an RFC3339 timestamp")
	}
	parsed, err := time.Parse(taskDueAtLayout, v)
	if err != nil {
		return "", taskControlErr("due_at must be an RFC3339 timestamp")
	}
	return parsed.UTC().Format(taskDueAtLayout), nil
}

func normalizeTaskTextList(field string, raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > taskListMaxItems {
		return nil, taskControlErr(fmt.Sprintf("%s accepts at most %d items", field, taskListMaxItems))
	}
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for i, item := range raw {
		v := strings.TrimSpace(item)
		if v == "" || utf8.RuneCountInString(v) > taskTextMaxRunes {
			return nil, taskControlErr(fmt.Sprintf("%s[%d] must be 1..%d characters", field, i, taskTextMaxRunes))
		}
		if strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return nil, taskControlErr(fmt.Sprintf("%s[%d] must not contain control characters", field, i))
		}
		if seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out, nil
}

// NormalizeTaskHandoff validates a structured handoff bundle and returns the JSONB-
// ready map stored in task metadata under "handoff".
func NormalizeTaskHandoff(in TaskHandoff) (map[string]any, error) {
	summary := strings.TrimSpace(in.Summary)
	if utf8.RuneCountInString(summary) > 2000 || strings.IndexFunc(summary, unicode.IsControl) >= 0 {
		return nil, taskControlErr("handoff.summary must be at most 2000 characters without control characters")
	}
	notes := strings.TrimSpace(in.Notes)
	if utf8.RuneCountInString(notes) > 4000 || strings.IndexFunc(notes, unicode.IsControl) >= 0 {
		return nil, taskControlErr("handoff.notes must be at most 4000 characters without control characters")
	}
	artifacts, err := parseMCPArtifacts(in.Artifacts)
	if err != nil {
		return nil, err
	}
	steps, err := normalizeTaskTextList("handoff.next_steps", in.NextSteps)
	if err != nil {
		return nil, err
	}
	decisions, err := normalizeTaskTextList("handoff.decisions", in.Decisions)
	if err != nil {
		return nil, err
	}
	if summary == "" && notes == "" && len(artifacts) == 0 && len(steps) == 0 && len(decisions) == 0 {
		return nil, taskControlErr("handoff must include at least one of summary, artifacts, next_steps, decisions, or notes")
	}
	out := map[string]any{}
	if summary != "" {
		out["summary"] = summary
	}
	if notes != "" {
		out["notes"] = notes
	}
	if len(artifacts) > 0 {
		out["artifacts"] = artifacts
	}
	if len(steps) > 0 {
		out["next_steps"] = steps
	}
	if len(decisions) > 0 {
		out["decisions"] = decisions
	}
	return out, nil
}

// NormalizeTaskUsage validates a token / cost / duration report and returns the
// JSONB-ready map stored in task metadata under "usage".
func NormalizeTaskUsage(in TaskUsage) (map[string]any, error) {
	model := strings.TrimSpace(in.Model)
	if utf8.RuneCountInString(model) > 64 || strings.IndexFunc(model, unicode.IsControl) >= 0 {
		return nil, taskControlErr("usage.model must be at most 64 characters without control characters")
	}
	if in.InputTokens < 0 || in.InputTokens > taskHandoffMaxTokens {
		return nil, taskControlErr("usage.input_tokens must be between 0 and 1000000000000")
	}
	if in.OutputTokens < 0 || in.OutputTokens > taskHandoffMaxTokens {
		return nil, taskControlErr("usage.output_tokens must be between 0 and 1000000000000")
	}
	if math.IsNaN(in.CostUSD) || math.IsInf(in.CostUSD, 0) || in.CostUSD < 0 || in.CostUSD > taskUsageMaxCostUSD {
		return nil, taskControlErr("usage.cost_usd must be between 0 and 1000000")
	}
	if math.IsNaN(in.DurationSeconds) || math.IsInf(in.DurationSeconds, 0) || in.DurationSeconds < 0 || in.DurationSeconds > taskUsageMaxDuration {
		return nil, taskControlErr("usage.duration_seconds must be between 0 and 86400")
	}
	if model == "" && in.InputTokens == 0 && in.OutputTokens == 0 && in.CostUSD == 0 && in.DurationSeconds == 0 {
		return nil, taskControlErr("usage must include model, input_tokens, output_tokens, cost_usd, or duration_seconds")
	}
	out := map[string]any{
		"input_tokens":  in.InputTokens,
		"output_tokens": in.OutputTokens,
		"cost_usd":      in.CostUSD,
	}
	if model != "" {
		out["model"] = model
	}
	if in.DurationSeconds > 0 {
		out["duration_seconds"] = in.DurationSeconds
	}
	return out, nil
}

// TaskLeaseRetryBackoffSeconds is the exponential backoff applied when an expired
// lease is reclaimed automatically: attempt 1 -> 5s, attempt 2 -> 15s, later -> 60s.
// The SQL in reclaimStaleTasksTx mirrors this formula.
func TaskLeaseRetryBackoffSeconds(oldRetryCount int) int {
	switch {
	case oldRetryCount <= 0:
		return 5
	case oldRetryCount == 1:
		return 15
	default:
		return 60
	}
}

func taskDueIsOverdue(dueAt string, status string, now time.Time) bool {
	if dueAt == "" {
		return false
	}
	if status != "open" && status != "blocked" && status != "claimed" {
		return false
	}
	t, err := time.Parse(taskDueAtLayout, dueAt)
	if err != nil {
		return false
	}
	return t.Before(now)
}

// attachTaskBundleTx merges a structured handoff and/or usage report into the task's
// metadata JSONB and stamps the reporting time.
func attachTaskBundleTx(ctx context.Context, tx pgx.Tx, tenantID, convID, msgID uuid.UUID, handoff, usage map[string]any) error {
	bundle := map[string]any{}
	now := time.Now().UTC().Format(time.RFC3339)
	if handoff != nil {
		bundle["handoff"] = handoff
		bundle["handoff_at"] = now
	}
	if usage != nil {
		bundle["usage"] = usage
		bundle["usage_reported_at"] = now
	}
	if len(bundle) == 0 {
		return nil
	}
	raw, err := json.Marshal(bundle)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE agent_room_messages
		SET updated_at = NOW(), metadata = COALESCE(metadata,'{}'::jsonb) || $4::jsonb
		WHERE tenant_id=$1 AND id=$2 AND conversation_id=$3`, tenantID, msgID, convID, string(raw))
	return err
}

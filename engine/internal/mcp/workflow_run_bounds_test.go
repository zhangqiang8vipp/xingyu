package mcp

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/workflowtpl"
)

func boundsValidationErr(t *testing.T, err error) (int, string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected validation error, got nil")
	}
	var appErr *domain.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("expected AppError, got %T: %v", err, err)
	}
	return appErr.HTTPStatus, appErr.Message
}

func TestRenderWorkflowRunStepsExpandsVarsAndDefaultsTitle(t *testing.T) {
	steps := []workflowtpl.Step{
		{Title: "调研 {{topic}}", Prompt: "请调研 {{topic}} 并给出结论", Agent: "@research"},
		{Title: "", Prompt: "固定提示", Agent: "", GateQuestion: "是否采用 {{topic}} 方案？", GateOptions: []string{"采用 {{topic}}", "暂缓"}},
	}
	vars := map[string]string{"topic": "星屿 Agent 台"}
	out, err := renderWorkflowRunSteps(steps, vars)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("expected 2 rendered steps, got %d", len(out))
	}
	if out[0].Title != "调研 星屿 Agent 台" || out[0].Prompt != "请调研 星屿 Agent 台 并给出结论" || out[0].AgentRaw != "@research" {
		t.Fatalf("step 1 not expanded correctly: %+v", out[0])
	}
	if out[1].Title != "步骤 2" {
		t.Fatalf("blank title should default to 步骤 2, got %q", out[1].Title)
	}
	if out[1].GateQuestion != "是否采用 星屿 Agent 台 方案？" {
		t.Fatalf("gate question not expanded: %q", out[1].GateQuestion)
	}
	if len(out[1].GateOptions) != 2 || out[1].GateOptions[0] != "采用 星屿 Agent 台" || out[1].GateOptions[1] != "暂缓" {
		t.Fatalf("gate options not expanded: %+v", out[1].GateOptions)
	}
}

func TestRenderWorkflowRunStepsPromptCap(t *testing.T) {
	// Placeholders expand before the cap is measured: 3300 x 30 bytes = 99000 bytes.
	unit := workflowtpl.Step{Prompt: strings.Repeat("{{a}}", 3300)}
	vars := map[string]string{"a": strings.Repeat("星", 10)} // 10 runes x 3 bytes = 30 bytes per placeholder
	_, err := renderWorkflowRunSteps([]workflowtpl.Step{unit}, vars)
	status, msg := boundsValidationErr(t, err)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", status)
	}
	if msg != "rendered step 1 prompt is too long (max 64000 bytes)" {
		t.Fatalf("unexpected message: %q", msg)
	}

	// Exactly 64000 bytes is accepted.
	exact := workflowtpl.Step{Prompt: strings.Repeat("{{a}}", 3200)}
	ok := map[string]string{"a": strings.Repeat("a", 20)} // 3200 x 20 = 64000
	if _, err := renderWorkflowRunSteps([]workflowtpl.Step{exact}, ok); err != nil {
		t.Fatalf("64000-byte rendered prompt should pass, got %v", err)
	}
	// One extra character is rejected.
	over := map[string]string{"a": strings.Repeat("a", 21)}
	_, err = renderWorkflowRunSteps([]workflowtpl.Step{exact}, over)
	if _, msg := boundsValidationErr(t, err); msg != "rendered step 1 prompt is too long (max 64000 bytes)" {
		t.Fatalf("unexpected message: %q", msg)
	}
}

func TestRenderWorkflowRunStepsTitleAndGateCaps(t *testing.T) {
	vars := map[string]string{"v": strings.Repeat("长", 100)}
	if _, err := renderWorkflowRunSteps([]workflowtpl.Step{{Title: "{{v}}", Prompt: "x"}}, vars); err == nil {
		t.Fatalf("expected rendered title cap error")
	} else if _, msg := boundsValidationErr(t, err); msg != "rendered step 1 title is too long (max 80 characters)" {
		t.Fatalf("unexpected title message: %q", msg)
	}

	gateVars := map[string]string{"q": strings.Repeat("问", 501)}
	_, err := renderWorkflowRunSteps([]workflowtpl.Step{{Prompt: "x", GateQuestion: "{{q}}"}}, gateVars)
	if _, msg := boundsValidationErr(t, err); msg != "rendered step 1 gate_question is too long (max 500 characters)" {
		t.Fatalf("unexpected gate question message: %q", msg)
	}

	optVars := map[string]string{"o": strings.Repeat("选", 121)}
	_, err = renderWorkflowRunSteps([]workflowtpl.Step{{Prompt: "x", GateQuestion: "q", GateOptions: []string{"{{o}}"}}}, optVars)
	if _, msg := boundsValidationErr(t, err); msg != "rendered step 1 gate_options entries must be at most 120 characters" {
		t.Fatalf("unexpected gate option message: %q", msg)
	}

	// Nine distinct options after expansion exceed the authored cap of 8.
	opts := []string{"a{{n}}", "b{{n}}", "c{{n}}", "d{{n}}", "e{{n}}", "f{{n}}", "g{{n}}", "h{{n}}", "i{{n}}"}
	_, err = renderWorkflowRunSteps([]workflowtpl.Step{{Prompt: "x", GateQuestion: "q", GateOptions: opts}}, map[string]string{"n": "1"})
	if _, msg := boundsValidationErr(t, err); msg != "rendered step 1 gate_options accepts at most 8 items" {
		t.Fatalf("unexpected gate options count message: %q", msg)
	}

	// Duplicate options collapse after rendering and stay within the cap: 9 raw -> 8 unique.
	dup := []string{"a1", "a{{n}}", "b1", "c1", "d1", "e1", "f1", "g1", "h1"}
	out, err := renderWorkflowRunSteps([]workflowtpl.Step{{Prompt: "x", GateQuestion: "q", GateOptions: dup}}, map[string]string{"n": "1"})
	if err != nil {
		t.Fatalf("deduped options should pass: %v", err)
	}
	if len(out[0].GateOptions) != 8 {
		t.Fatalf("expected 8 deduped options, got %d: %+v", len(out[0].GateOptions), out[0].GateOptions)
	}
}

func TestRenderWorkflowRunStepsAgentBoundsAndPoolDirectives(t *testing.T) {
	// Pool directives are passed through for later room resolution.
	for _, directive := range []string{"@all", "@idle", "@claude"} {
		out, err := renderWorkflowRunSteps([]workflowtpl.Step{{Prompt: "x", Agent: directive}}, map[string]string{})
		if err != nil {
			t.Fatalf("directive %q should pass: %v", directive, err)
		}
		if out[0].AgentRaw != directive {
			t.Fatalf("directive %q altered to %q", directive, out[0].AgentRaw)
		}
	}

	_, err := renderWorkflowRunSteps([]workflowtpl.Step{{Prompt: "x", Agent: "{{a}}"}, {Prompt: "y"}}, map[string]string{"a": strings.Repeat("z", 65)})
	if _, msg := boundsValidationErr(t, err); msg != "rendered step 1 agent is too long (max 64 characters)" {
		t.Fatalf("unexpected agent length message: %q", msg)
	}

	const agentErr = "rendered step 1 agent must be a single handle without whitespace, commas, or control characters"
	for _, bad := range []string{"writer,other", "writer other", "writer\nother", "writer\tother"} {
		_, err = renderWorkflowRunSteps([]workflowtpl.Step{{Prompt: "x", Agent: "{{a}}"}}, map[string]string{"a": bad})
		if _, msg := boundsValidationErr(t, err); msg != agentErr {
			t.Fatalf("agent %q: unexpected message: %q", bad, msg)
		}
	}

	// Plain handles render unchanged.
	out, err := renderWorkflowRunSteps([]workflowtpl.Step{{Prompt: "x", Agent: "{{a}}"}}, map[string]string{"a": "@research"})
	if err != nil || out[0].AgentRaw != "@research" {
		t.Fatalf("plain handle failed: out=%+v err=%v", out, err)
	}
}

// TestStartWorkflowRunValidatesRenderedStepsBeforeWrites guards the wiring in
// workflow_runs.go: the expanded steps must be computed and validated after the
// idempotent replay lookup and before the workflow_runs INSERT, and the materialization
// loop must consume the validated render instead of calling RenderText itself.
func TestStartWorkflowRunValidatesRenderedStepsBeforeWrites(t *testing.T) {
	raw, err := os.ReadFile("workflow_runs.go")
	if err != nil {
		t.Fatalf("read workflow_runs.go: %v", err)
	}
	src := string(raw)
	start := strings.Index(src, "func StartWorkflowRun(")
	if start < 0 {
		t.Fatalf("StartWorkflowRun not found")
	}
	end := strings.Index(src[start:], "\nfunc buildWorkflowRunPayloadTx(")
	if end < 0 {
		t.Fatalf("end of StartWorkflowRun not found")
	}
	body := src[start : start+end]

	replayIdx := strings.Index(body, "SELECT id FROM workflow_runs WHERE tenant_id = $1 AND idempotency_key = $2")
	renderIdx := strings.Index(body, "rendered, rerr := renderWorkflowRunSteps(stepsDef, vars)")
	insertIdx := strings.Index(body, "INSERT INTO workflow_runs (id, tenant_id")
	if replayIdx < 0 || renderIdx < 0 || insertIdx < 0 {
		t.Fatalf("anchors missing: replay=%d render=%d insert=%d", replayIdx, renderIdx, insertIdx)
	}
	if !(replayIdx < renderIdx && renderIdx < insertIdx) {
		t.Fatalf("render validation must run after idempotent replay lookup and before workflow_runs insert: replay=%d render=%d insert=%d", replayIdx, renderIdx, insertIdx)
	}
	if strings.Count(body, "workflowtpl.RenderText(") != 0 {
		t.Fatalf("StartWorkflowRun must not re-render template placeholders inline after renderWorkflowRunSteps")
	}
	if !strings.Contains(body, "rs := rendered[i]") || !strings.Contains(body, "gateOpts := make([]string, 0, len(rs.GateOptions))") {
		t.Fatalf("materialization loop must consume rendered steps")
	}
}

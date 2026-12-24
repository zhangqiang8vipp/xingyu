package mcp

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestNormalizeTaskPriority(t *testing.T) {
	p, has, err := NormalizeTaskPriority(nil)
	if err != nil || has || p != 3 {
		t.Fatalf("nil priority = %d,%v,%v; want 3,false,nil", p, has, err)
	}
	for _, v := range []int{1, 3, 5} {
		got, has, err := NormalizeTaskPriority(&v)
		if err != nil || !has || got != v {
			t.Errorf("priority %d => %d,%v,%v", v, got, has, err)
		}
	}
	for _, v := range []int{0, 6, -1} {
		vv := v
		if _, _, err := NormalizeTaskPriority(&vv); err == nil {
			t.Errorf("priority %d should be rejected", v)
		}
	}
}

func TestNormalizeTaskDueAt(t *testing.T) {
	got, err := NormalizeTaskDueAt(" 2026-12-25T10:00:00+08:00 ")
	if err != nil || got != "2026-12-25T02:00:00Z" {
		t.Fatalf("due_at = %q, %v", got, err)
	}
	if got, err := NormalizeTaskDueAt("   "); err != nil || got != "" {
		t.Fatalf("empty due_at = %q, %v", got, err)
	}
	for _, bad := range []string{"tomorrow", "2026-12-25", "2026-13-01T00:00:00Z", "2026-12-25T00:00:00Z extra"} {
		if _, err := NormalizeTaskDueAt(bad); err == nil {
			t.Errorf("due_at %q should be rejected", bad)
		}
	}
}

func TestNormalizeTaskHandoff(t *testing.T) {
	size := int64(12)
	got, err := NormalizeTaskHandoff(TaskHandoff{
		Summary:   "  shipped  ",
		Notes:     "notes",
		Artifacts: []roomArtifact{{Name: "report.md", Path: "docs/report.md", Size: &size}},
		NextSteps: []string{" run tests ", "run tests", "deploy"},
		Decisions: []string{"keep jsonb metadata"},
	})
	if err != nil {
		t.Fatalf("valid handoff rejected: %v", err)
	}
	if got["summary"] != "shipped" || got["notes"] != "notes" {
		t.Fatalf("unexpected summary/notes: %#v", got)
	}
	if steps, ok := got["next_steps"].([]string); !ok || len(steps) != 2 {
		t.Fatalf("next_steps should be deduped to 2: %#v", got["next_steps"])
	}
	if _, err := NormalizeTaskHandoff(TaskHandoff{}); err == nil {
		t.Fatal("empty handoff should be rejected")
	}
	if _, err := NormalizeTaskHandoff(TaskHandoff{Artifacts: []roomArtifact{{Name: ""}}}); err == nil {
		t.Fatal("artifact without name should be rejected")
	}
	tooMany := make([]string, 21)
	for i := range tooMany {
		tooMany[i] = "step"
	}
	if _, err := NormalizeTaskHandoff(TaskHandoff{NextSteps: tooMany}); err == nil {
		t.Fatal("21 next_steps should be rejected")
	}
	long := strings.Repeat("x", 501)
	if _, err := NormalizeTaskHandoff(TaskHandoff{Decisions: []string{long}}); err == nil {
		t.Fatal("501-rune decision should be rejected")
	}
}

func TestNormalizeTaskUsage(t *testing.T) {
	got, err := NormalizeTaskUsage(TaskUsage{Model: "gpt-x", InputTokens: 10, OutputTokens: 20, CostUSD: 0.25, DurationSeconds: 1.5})
	if err != nil {
		t.Fatalf("valid usage rejected: %v", err)
	}
	if got["model"] != "gpt-x" || got["input_tokens"] != int64(10) || got["cost_usd"] != 0.25 {
		t.Fatalf("unexpected usage: %#v", got)
	}
	if _, err := NormalizeTaskUsage(TaskUsage{}); err == nil {
		t.Fatal("empty usage should be rejected")
	}
	bad := []TaskUsage{
		{InputTokens: -1},
		{OutputTokens: taskHandoffMaxTokens + 1},
		{CostUSD: -0.1},
		{CostUSD: math.NaN()},
		{DurationSeconds: 90000},
		{Model: strings.Repeat("m", 65)},
	}
	for i, u := range bad {
		if _, err := NormalizeTaskUsage(u); err == nil {
			t.Errorf("bad usage %d should be rejected: %#v", i, u)
		}
	}
}

func TestTaskLeaseRetryBackoffSeconds(t *testing.T) {
	cases := map[int]int{-1: 5, 0: 5, 1: 15, 2: 60, 5: 60}
	for in, want := range cases {
		if got := TaskLeaseRetryBackoffSeconds(in); got != want {
			t.Errorf("backoff(%d)=%d want %d", in, got, want)
		}
	}
}

func TestTaskDueIsOverdue(t *testing.T) {
	now := mustParseRFC3339(t, "2026-12-24T10:00:00Z")
	if taskDueIsOverdue("", "open", now) {
		t.Fatal("empty due should not be overdue")
	}
	if !taskDueIsOverdue("2026-12-24T09:59:59Z", "open", now) {
		t.Fatal("past open task should be overdue")
	}
	if taskDueIsOverdue("2026-12-24T09:59:59Z", "done", now) {
		t.Fatal("done task should not be overdue")
	}
	if taskDueIsOverdue("2026-12-24T10:00:01Z", "claimed", now) {
		t.Fatal("future claimed task should not be overdue")
	}
}

func mustParseRFC3339(t *testing.T, s string) (out time.Time) {
	t.Helper()
	parsed, err := time.Parse(taskDueAtLayout, s)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestConversationTaskP2ValidationWithoutDB(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer"},
		Scopes:       map[string]bool{"knowledge:read": true},
	}
	call := func(args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"conversation_task","arguments":` + args + `}`),
		})
	}
	conv := uuid.NewString()
	msg := uuid.NewString()
	for _, tc := range []struct{ name, args, want string }{
		{"wait on list", `{"conversation_id":"` + conv + `","action":"list","wait_seconds":5}`, "wait_seconds is only supported with action=claim"},
		{"wait too large", `{"conversation_id":"` + conv + `","action":"claim","wait_seconds":26}`, "wait_seconds must be between 0 and 25"},
		{"wait negative", `{"conversation_id":"` + conv + `","action":"claim","wait_seconds":-1}`, "wait_seconds must be between 0 and 25"},
		{"wait with message_id", `{"conversation_id":"` + conv + `","action":"claim","message_id":"` + msg + `","wait_seconds":5}`, "wait_seconds is only supported for batch claim"},
		{"wait with message_ids", `{"conversation_id":"` + conv + `","action":"claim","message_ids":["` + msg + `"],"wait_seconds":5}`, "wait_seconds is only supported for batch claim"},
		{"priority wrong action", `{"conversation_id":"` + conv + `","action":"claim","priority":4}`, "priority is only supported with action=update"},
		{"due_at wrong action", `{"conversation_id":"` + conv + `","action":"claim","due_at":"2026-12-25T00:00:00Z"}`, "due_at is only supported with action=update"},
		{"update empty", `{"conversation_id":"` + conv + `","action":"update","message_id":"` + msg + `"}`, "update requires priority and/or due_at"},
		{"update bad priority", `{"conversation_id":"` + conv + `","action":"update","message_id":"` + msg + `","priority":9}`, "priority must be between 1 and 5"},
		{"update bad due", `{"conversation_id":"` + conv + `","action":"update","message_id":"` + msg + `","due_at":"later"}`, "due_at must be an RFC3339 timestamp"},
		{"handoff wrong action", `{"conversation_id":"` + conv + `","action":"fail","message_id":"` + msg + `","handoff":{"summary":"x"}}`, "handoff is only supported with action=complete"},
		{"usage wrong action", `{"conversation_id":"` + conv + `","action":"retry","message_id":"` + msg + `","usage":{"input_tokens":1}}`, "usage is only supported with action=complete or action=fail"},
		{"empty handoff", `{"conversation_id":"` + conv + `","action":"complete","message_id":"` + msg + `","handoff":{}}`, "handoff must include at least one"},
		{"empty usage", `{"conversation_id":"` + conv + `","action":"complete","message_id":"` + msg + `","usage":{}}`, "usage must include model"},
	} {
		r := call(tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("%s: want %q, got %+v", tc.name, tc.want, r.Error)
		}
	}
	for _, args := range []string{
		`{"conversation_id":"` + conv + `","action":"claim","wait_seconds":5}`,
		`{"conversation_id":"` + conv + `","action":"update","message_id":"` + msg + `","priority":5,"due_at":""}`,
		`{"conversation_id":"` + conv + `","action":"cancel","message_id":"` + msg + `"}`,
		`{"conversation_id":"` + conv + `","action":"complete","message_id":"` + msg + `","handoff":{"summary":"ok"},"usage":{"input_tokens":10,"output_tokens":5}}`,
		`{"conversation_id":"` + conv + `","action":"fail","message_id":"` + msg + `","usage":{"cost_usd":0.01}}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Errorf("valid P2 args %s without DB: expected db unavailable, got %+v", args, r.Error)
		}
	}
}

func TestACPBridgeInitializeAndParsingFailure(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}, Scopes: map[string]bool{"knowledge:read": true}}

	status, payload := srv.HandleACPRPC(context.Background(), pc, json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`))
	if status != 200 {
		t.Fatalf("initialize status = %d", status)
	}
	raw, _ := json.Marshal(payload)
	var resp struct {
		ID     json.RawMessage `json:"id"`
		Result struct {
			ProtocolVersion   int            `json:"protocolVersion"`
			AgentCapabilities map[string]any `json:"agentCapabilities"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	if string(resp.ID) != "1" || resp.Result.ProtocolVersion != 1 || resp.Result.AgentCapabilities["loadSession"] != false {
		t.Fatalf("unexpected initialize response: %s", raw)
	}
	if promptCaps, ok := resp.Result.AgentCapabilities["promptCapabilities"].(map[string]any); !ok || promptCaps["image"] != false || promptCaps["audio"] != false || promptCaps["embeddedContext"] != false {
		t.Fatalf("unexpected prompt capabilities: %s", raw)
	}

	// parse error
	_, payload = srv.HandleACPRPC(context.Background(), pc, json.RawMessage(`{bad`))
	raw, _ = json.Marshal(payload)
	if !strings.Contains(string(raw), `"code":-32700`) {
		t.Fatalf("parse error response: %s", raw)
	}
	// invalid request version
	_, payload = srv.HandleACPRPC(context.Background(), pc, json.RawMessage(`{"jsonrpc":"1.0","id":"a","method":"initialize"}`))
	raw, _ = json.Marshal(payload)
	if !strings.Contains(string(raw), `"code":-32600`) {
		t.Fatalf("invalid request response: %s", raw)
	}
	// unknown method
	_, payload = srv.HandleACPRPC(context.Background(), pc, json.RawMessage(`{"jsonrpc":"2.0","id":"b","method":"nope"}`))
	raw, _ = json.Marshal(payload)
	if !strings.Contains(string(raw), `"code":-32601`) {
		t.Fatalf("method-not-found response: %s", raw)
	}
	// DB-backed method without pool degrades cleanly
	_, payload = srv.HandleACPRPC(context.Background(), pc, json.RawMessage(`{"jsonrpc":"2.0","id":"c","method":"session/new","params":{}}`))
	raw, _ = json.Marshal(payload)
	if !strings.Contains(string(raw), `"code":-32000`) || !strings.Contains(string(raw), "db unavailable") {
		t.Fatalf("db-unavailable response: %s", raw)
	}
}

func TestACPPromptTextAndAgentNormalization(t *testing.T) {
	text, fault := acpPromptText([]acpPromptBlock{{Type: "text", Text: "你好"}, {Type: "text", Text: "  world  "}})
	if fault != nil || text != "你好\n  world" {
		t.Fatalf("prompt text = %q fault=%+v", text, fault)
	}
	if _, fault := acpPromptText(nil); fault == nil || fault.code != acpJSONRPCParams {
		t.Fatal("empty prompt should be invalid params")
	}
	if _, fault := acpPromptText([]acpPromptBlock{{Type: "image", Text: "x"}}); fault == nil || fault.code != acpJSONRPCParams {
		t.Fatal("image prompt should be invalid params")
	}
	if _, fault := acpPromptText([]acpPromptBlock{{Type: "text", Text: "   "}}); fault == nil {
		t.Fatal("blank prompt should be invalid")
	}
	agent, fault := acpNormalizeAgent("")
	if fault != nil || agent != "acp" {
		t.Fatalf("default agent = %q fault=%+v", agent, fault)
	}
	agent, fault = acpNormalizeAgent("@Claude")
	if fault != nil || agent != "claude" {
		t.Fatalf("normalized agent = %q fault=%+v", agent, fault)
	}
	if _, fault := acpNormalizeAgent("bad handle"); fault == nil || fault.code != acpJSONRPCParams {
		t.Fatal("agent with whitespace should be invalid")
	}
}

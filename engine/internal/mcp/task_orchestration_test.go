package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func newTaskTestServer(t *testing.T) *Server {
	t.Helper()
	return NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
}

func newTaskTestPC() *domain.PrincipalContext {
	return &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer"},
		Scopes:       map[string]bool{"knowledge:read": true},
	}
}

func TestTaskLeaseSeconds(t *testing.T) {
	def := func(v *int) int {
		n, err := taskLeaseSeconds(v)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		return n
	}
	if got := def(nil); got != defaultTaskLeaseSeconds {
		t.Fatalf("nil lease = %d, want %d", got, defaultTaskLeaseSeconds)
	}
	ok := 30
	if got := def(&ok); got != 30 {
		t.Fatalf("min lease = %d, want 30", got)
	}
	hi := 86400
	if got := def(&hi); got != 86400 {
		t.Fatalf("max lease = %d, want 86400", got)
	}
	for _, bad := range []int{29, 86401, -1, 0} {
		b := bad
		if _, err := taskLeaseSeconds(&b); err == nil {
			t.Errorf("lease %d accepted, want error", bad)
		}
	}
}

func TestParseTaskDependsOn(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	got, err := parseTaskDependsOn([]string{a.String(), b.String(), strings.ToUpper(a.String())})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(got) != 2 || got[0] != a || got[1] != b {
		t.Fatalf("dedupe order wrong: %v", got)
	}
	if _, err := parseTaskDependsOn([]string{"nope"}); err == nil {
		t.Fatal("bad uuid accepted")
	}
	if _, err := parseTaskDependsOn([]string{uuid.Nil.String()}); err == nil {
		t.Fatal("nil uuid accepted")
	}
	many := make([]string, maxTaskDependsOn+1)
	for i := range many {
		many[i] = uuid.NewString()
	}
	if _, err := parseTaskDependsOn(many); err == nil {
		t.Fatal("too many dependencies accepted")
	}
	if got, err := parseTaskDependsOn(nil); err != nil || len(got) != 0 {
		t.Fatalf("nil deps = %v, %v", got, err)
	}
}

func TestExtractPoolDirectives(t *testing.T) {
	if g := extractPoolDirectives("@idle", nil, false); len(g) != 1 || g[0] != "idle" {
		t.Fatalf("@idle -> %v", g)
	}
	if g := extractPoolDirectives("CLAUDE", []string{"@codex-x", "@all"}, false); len(g) != 1 || g[0] != "all" {
		t.Fatalf("plain handle + unknown @ group -> %v", g)
	}
	if g := extractPoolDirectives("@Claude", nil, false); len(g) != 1 || g[0] != "claude" {
		t.Fatalf("@Claude should normalize to claude -> %v", g)
	}
	if g := extractPoolDirectives("@all", []string{"@all", "@Codex", "@idle"}, false); len(g) != 3 {
		t.Fatalf("dedupe groups -> %v", g)
	}
	if g := extractPoolDirectives("@idle", []string{"@claude"}, true); g != nil {
		t.Fatalf("broadcast should ignore pools -> %v", g)
	}
	if g := extractPoolDirectives("claude-main", []string{"codex", "@claude-main"}, false); len(g) != 0 {
		t.Fatalf("explicit handles should not be pools -> %v", g)
	}
	if poolDirectiveKind("@worktree:abc") != "" {
		t.Fatal("@worktree should not be a local pool group")
	}
}

func TestTaskStatusAndKindHelpers(t *testing.T) {
	for _, s := range []string{"open", "blocked", "claimed", "done", "failed"} {
		if !isValidTaskStatus(s) {
			t.Errorf("%q should be valid", s)
		}
	}
	for _, s := range []string{"", "closed", "cancelled", "OPEN"} {
		if isValidTaskStatus(s) {
			t.Errorf("%q should be invalid", s)
		}
	}
	for _, k := range []string{"dispatch", "handoff", "question"} {
		if !isTaskKind(k) {
			t.Errorf("%q should be a task kind", k)
		}
	}
	for _, k := range []string{"result", "status", "chat", "review", ""} {
		if isTaskKind(k) {
			t.Errorf("%q should not be a task kind", k)
		}
	}
}

func TestUUIDStringsNonNil(t *testing.T) {
	if got := uuidStrings(nil); got == nil || len(got) != 0 {
		t.Fatalf("nil ids -> %#v", got)
	}
	id := uuid.New()
	got := uuidStrings([]uuid.UUID{id})
	if len(got) != 1 || got[0] != id.String() {
		t.Fatalf("got %v", got)
	}
}

// room_post must reject dependency/gate inputs that cannot be satisfied before touching the DB,
// and accept pool directives as recipients on the path to the nil-pool guard.
func TestRoomPostPoolAndDependencyValidation(t *testing.T) {
	srv := newTaskTestServer(t)
	pc := newTaskTestPC()
	call := func(args string) string {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"room_post","arguments":` + args + `}`),
		})
		if resp.Error != nil {
			return resp.Error.Message
		}
		return ""
	}
	if msg := call(`{"room":"r1","kind":"status","body":"hi","depends_on":["` + uuid.NewString() + `"]}`); !strings.Contains(msg, "depends_on is only supported for dispatch, handoff, or question task cards") {
		t.Fatalf("status card with deps: %q", msg)
	}
	if msg := call(`{"room":"r1","kind":"dispatch","to_agent":"@claude","body":"x","depends_on":["not-a-uuid"]}`); !strings.Contains(msg, "depends_on must contain task message uuids") {
		t.Fatalf("bad dep uuid: %q", msg)
	}
	if msg := call(`{"room":"r1","kind":"dispatch","to_agent":"@claude","body":"x","lease_seconds":5}`); !strings.Contains(msg, "lease_seconds must be between 30 and 86400") {
		t.Fatalf("bad lease: %q", msg)
	}
	if msg := call(`{"room":"r1","kind":"dispatch","to_agent":"@idle","body":"x"}`); !strings.Contains(msg, "db unavailable") {
		t.Fatalf("@idle should pass recipient parsing and hit the db guard: %q", msg)
	}
	if msg := call(`{"room":"r1","kind":"dispatch","to_agent":"@all","body":"x"}`); !strings.Contains(msg, "db unavailable") {
		t.Fatalf("@all should pass recipient parsing and hit the db guard: %q", msg)
	}
}

func TestConversationTaskGateValidation(t *testing.T) {
	srv := newTaskTestServer(t)
	pc := newTaskTestPC()
	call := func(args string) string {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"conversation_task","arguments":` + args + `}`),
		})
		if resp.Error != nil {
			return resp.Error.Message
		}
		return ""
	}
	room := `"room":"r1","action":"gate_create","message_id":"` + uuid.NewString() + `"`
	if msg := call(`{` + room + `,"question":"  "}`); !strings.Contains(msg, "question is required") {
		t.Fatalf("empty gate question: %q", msg)
	}
	if msg := call(`{` + room + `,"question":"pick","options":["a","b","c","d","e","f","g","h","i"]}`); !strings.Contains(msg, "options accepts at most 8 items") {
		t.Fatalf("too many gate options: %q", msg)
	}
	if msg := call(`{` + room + `,"question":"pick","options":["ok",""]}`); !strings.Contains(msg, "each gate option must be 1..120 characters") {
		t.Fatalf("blank gate option: %q", msg)
	}
	if msg := call(`{"room":"r1","action":"gate_resolve","gate_id":"bad","resolution":"yes"}`); !strings.Contains(msg, "gate_id must be a uuid") {
		t.Fatalf("bad gate id: %q", msg)
	}
	if msg := call(`{"room":"r1","action":"gate_resolve","gate_id":"` + uuid.NewString() + `","resolution":" "}`); !strings.Contains(msg, "resolution is required") {
		t.Fatalf("blank resolution: %q", msg)
	}
	if msg := call(`{"room":"r1","action":"fail","message_id":"` + uuid.NewString() + `","outcome":"boom"}`); !strings.Contains(msg, "db unavailable") {
		t.Fatalf("fail action should reach db guard: %q", msg)
	}
	if msg := call(`{"room":"r1","action":"reclaim"}`); !strings.Contains(msg, "db unavailable") {
		t.Fatalf("reclaim action should reach db guard: %q", msg)
	}
}
func TestParseTaskMessageIDs(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	got, err := parseTaskMessageIDs([]string{a.String(), " " + strings.ToUpper(b.String()) + " ", a.String()})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(got) != 2 || got[0] != a || got[1] != b {
		t.Fatalf("dedupe order wrong: %v", got)
	}
	if nilIDs, err := parseTaskMessageIDs(nil); err != nil || len(nilIDs) != 0 {
		t.Fatalf("nil ids -> %v, %v", nilIDs, err)
	}
	if _, err := parseTaskMessageIDs([]string{"bad"}); err == nil {
		t.Fatal("bad uuid accepted")
	}
	if _, err := parseTaskMessageIDs([]string{uuid.Nil.String()}); err == nil {
		t.Fatal("nil uuid accepted")
	}
	many := make([]string, 51)
	for i := range many {
		many[i] = uuid.NewString()
	}
	if _, err := parseTaskMessageIDs(many); err == nil {
		t.Fatal("51 ids accepted, want error")
	}
}

func TestConversationTaskBatchAndStatsValidation(t *testing.T) {
	srv := newTaskTestServer(t)
	pc := newTaskTestPC()
	call := func(args string) string {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"conversation_task","arguments":` + args + `}`),
		})
		if resp.Error != nil {
			return resp.Error.Message
		}
		return ""
	}
	if msg := call(`{"room":"r1","action":"list","message_ids":["` + uuid.NewString() + `"]}`); !strings.Contains(msg, "message_ids is only supported with action=claim") {
		t.Fatalf("message_ids on list: %q", msg)
	}
	id := uuid.NewString()
	if msg := call(`{"room":"r1","action":"claim","message_id":"` + id + `","message_ids":["` + id + `"]}`); !strings.Contains(msg, "not both") {
		t.Fatalf("both single and batch ids: %q", msg)
	}
	if msg := call(`{"room":"r1","action":"claim","message_id":"not-a-uuid"}`); !strings.Contains(msg, "message_id must be a uuid") {
		t.Fatalf("bad claim message_id: %q", msg)
	}
	if msg := call(`{"room":"r1","action":"claim","limit":51}`); !strings.Contains(msg, "claim limit must be between 1 and 50") {
		t.Fatalf("claim limit 51: %q", msg)
	}
	if msg := call(`{"room":"r1","action":"claim","message_ids":["bad"]}`); !strings.Contains(msg, "message_ids must contain task message uuids") {
		t.Fatalf("bad batch ids: %q", msg)
	}
	if msg := call(`{"room":"r1","action":"claim"}`); !strings.Contains(msg, "db unavailable") {
		t.Fatalf("auto batch claim should reach db guard: %q", msg)
	}
	if msg := call(`{"room":"r1","action":"stats"}`); !strings.Contains(msg, "db unavailable") {
		t.Fatalf("stats should reach db guard: %q", msg)
	}
	if msg := call(`{"room":"r1","action":"dispatches","message_id":"bad"}`); !strings.Contains(msg, "message_id must be a uuid") {
		t.Fatalf("bad dispatches message_id: %q", msg)
	}
	if msg := call(`{"room":"r1","action":"dispatches"}`); !strings.Contains(msg, "db unavailable") {
		t.Fatalf("dispatches should reach db guard: %q", msg)
	}
}

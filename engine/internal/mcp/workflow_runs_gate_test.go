package mcp

import (
	"os"
	"strings"
	"testing"
)

// TestStartWorkflowRunEnforcesConversationPostGates guards the §167 fix: StartWorkflowRun must
// apply the shared conversation post gates (archived group, readonly/muted member, muted-all)
// after resolving the conversation and its idempotent replay, and before writing any workflow
// run, step dispatch card, or task gate row.
func TestStartWorkflowRunEnforcesConversationPostGates(t *testing.T) {
	raw, err := os.ReadFile("workflow_runs.go")
	if err != nil {
		t.Fatalf("read workflow_runs.go: %v", err)
	}
	src := string(raw)
	start := strings.Index(src, "func StartWorkflowRun(")
	if start < 0 {
		t.Fatal("StartWorkflowRun not found")
	}
	end := strings.Index(src[start:], "\n// buildWorkflowRunPayloadTx")
	if end < 0 {
		t.Fatal("StartWorkflowRun end marker not found")
	}
	fn := src[start : start+end]

	const gateCall = `enforceConversationPostGatesTx(ctx, tx, pc, convID, "workflow")`
	if got := strings.Count(fn, gateCall); got != 1 {
		t.Fatalf("expected exactly one workflow gate call, got %d", got)
	}
	idx := func(marker string) int { return strings.Index(fn, marker) }
	resolve := idx("resolveWorkflowRunConversationTx(ctx, tx, pc, in.ConversationID, in.Room)")
	replay := idx("// Idempotent replay:")
	gate := idx(gateCall)
	insertRun := idx("INSERT INTO workflow_runs")
	insertMsg := idx("INSERT INTO agent_room_messages")
	insertGate := idx("INSERT INTO agent_task_gates")
	for name, v := range map[string]int{
		"resolve": resolve, "replay": replay, "gate": gate,
		"insertRun": insertRun, "insertMsg": insertMsg, "insertGate": insertGate,
	} {
		if v < 0 {
			t.Fatalf("marker %s not found", name)
		}
	}
	if !(resolve < gate && replay < gate && gate < insertRun && insertRun < insertMsg && insertMsg < insertGate) {
		t.Fatalf("gate ordering wrong: resolve=%d replay=%d gate=%d insertRun=%d insertMsg=%d insertGate=%d",
			resolve, replay, gate, insertRun, insertMsg, insertGate)
	}
}

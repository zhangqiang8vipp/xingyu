package mcp

import (
	"os"
	"strings"
	"testing"
)

// TestConversationTaskGateResolveAuditsResolution guards §168: the MCP conversation_task
// gate_resolve path must append a conversation audit event in the same transaction after the
// gate is updated and before the handler returns, while idempotent replays stay audit-free.
func TestConversationTaskGateResolveAuditsResolution(t *testing.T) {
	raw, err := os.ReadFile("conversation_task.go")
	if err != nil {
		t.Fatalf("read conversation_task.go: %v", err)
	}
	src := string(raw)
	gateSel := strings.Index(src, "SELECT task_id, status, COALESCE(resolution,''), options")
	if gateSel < 0 {
		t.Fatal("gate_resolve query marker not found")
	}
	blockStart := strings.LastIndex(src[:gateSel], `if action == "gate_resolve" {`)
	blockEnd := strings.Index(src[gateSel:], `if action == "list" {`)
	if blockStart < 0 || blockEnd < 0 {
		t.Fatal("gate_resolve block boundaries not found")
	}
	block := src[blockStart : gateSel+blockEnd]

	if got := strings.Count(block, "recordMCPConversationEvent("); got != 1 {
		t.Fatalf("expected exactly one audit call in gate_resolve, got %d", got)
	}
	if !strings.Contains(block, `"task.gate_resolved"`) || !strings.Contains(block, `"task_gate"`) {
		t.Fatal("task.gate_resolved / task_gate audit markers missing")
	}
	idx := func(marker string) int { return strings.Index(block, marker) }
	replay := idx(`"idempotent": true`)
	updateGate := idx("UPDATE agent_task_gates")
	audit := idx("recordMCPConversationEvent(")
	eventKind := idx(`eventKind = "gate"`)
	for name, v := range map[string]int{"replay": replay, "updateGate": updateGate, "audit": audit, "eventKind": eventKind} {
		if v < 0 {
			t.Fatalf("marker %s not found", name)
		}
	}
	if !(replay < updateGate && updateGate < audit && audit < eventKind) {
		t.Fatalf("audit ordering wrong: replay=%d updateGate=%d audit=%d eventKind=%d", replay, updateGate, audit, eventKind)
	}
}

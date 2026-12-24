package httpapi

import (
	"os"
	"strings"
	"testing"
)

// TestResolveConversationGateAuditsResolution guards §168: resolving a gate through REST must
// append a conversation audit event inside the same transaction, only for a real (non-idempotent)
// resolution and after ResolveConversationGateTx succeeded.
func TestResolveConversationGateAuditsResolution(t *testing.T) {
	raw, err := os.ReadFile("conversation_gates.go")
	if err != nil {
		t.Fatalf("read conversation_gates.go: %v", err)
	}
	src := strings.ReplaceAll(string(raw), "\r\n", "\n")
	start := strings.Index(src, "func (r *Router) resolveConversationGate(")
	if start < 0 {
		t.Fatal("resolveConversationGate not found")
	}
	fn := src[start:]

	if got := strings.Count(fn, "recordConversationEvent("); got != 1 {
		t.Fatalf("expected exactly one audit call in resolveConversationGate, got %d", got)
	}
	if !strings.Contains(fn, `"task.gate_resolved"`) {
		t.Fatal("task.gate_resolved audit action missing")
	}
	idx := func(marker string) int { return strings.Index(fn, marker) }
	tx := idx("r.svc.AppPool.WithTenantTx(")
	resolve := idx("mcp.ResolveConversationGateTx(")
	audit := idx("r.recordConversationEvent(")
	idem := idx(`if idemp, _ := out["idempotent"].(bool); !idemp {`)
	txEnd := idx("\t})\n\tif err != nil {")
	for name, v := range map[string]int{"tx": tx, "resolve": resolve, "audit": audit, "idem": idem, "txEnd": txEnd} {
		if v < 0 {
			t.Fatalf("marker %s not found", name)
		}
	}
	if !(tx < resolve && resolve < idem && idem < audit && audit < txEnd) {
		t.Fatalf("audit ordering wrong: tx=%d resolve=%d idem=%d audit=%d txEnd=%d", tx, resolve, idem, audit, txEnd)
	}
	if got := strings.Count(fn, `"task_gate"`); got != 1 {
		t.Fatalf("expected task_gate target type once, got %d", got)
	}
}

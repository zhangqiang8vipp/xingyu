package mcp

import (
	"os"
	"strings"
	"testing"
)

func acpBridgeSource(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("acp_bridge.go")
	if err != nil {
		t.Fatalf("read acp_bridge.go: %v", err)
	}
	return strings.ReplaceAll(string(raw), "\r\n", "\n")
}

func betweenHelpers(t *testing.T, src, start, end, label string) string {
	t.Helper()
	i := strings.Index(src, start)
	if i < 0 {
		t.Fatalf("%s: start anchor %q missing", label, start)
	}
	rest := src[i+len(start):]
	j := strings.Index(rest, end)
	if j < 0 {
		t.Fatalf("%s: end anchor %q missing", label, end)
	}
	return rest[:j]
}

// ACP POST /api/v1/acp hardening: session/prompt materializes dispatch task cards directly,
// so it must apply the same conversation post gates as REST sends and room_post. A readonly or
// muted member, an archived group, or an admin muted-all conversation must reject the prompt
// before any agent_room_messages INSERT.
func TestACPSessionPromptEnforcesConversationPostGates(t *testing.T) {
	src := acpBridgeSource(t)
	body := betweenHelpers(t, src, "func (s *Server) acpSessionPrompt(", "func (s *Server) acpSessionCancel(", "acpSessionPrompt")
	gate := `enforceConversationPostGatesTx(ctx, tx, pc, resolved, "acp")`
	insert := "INSERT INTO agent_room_messages"
	gi := strings.Index(body, gate)
	ii := strings.Index(body, insert)
	if gi < 0 {
		t.Fatal("acpSessionPrompt does not enforce conversation post gates")
	}
	if ii < 0 {
		t.Fatal("acpSessionPrompt INSERT anchor missing")
	}
	if gi > ii {
		t.Fatal("conversation post gates must run before the task card INSERT")
	}
	resolveIdx := strings.Index(body, "resolveWorkflowRunConversationTx(ctx, tx, pc, sid, \"\")")
	if resolveIdx < 0 || resolveIdx > gi {
		t.Fatal("conversation post gates must run after conversation membership is resolved")
	}
	if n := strings.Count(body, gate); n != 1 {
		t.Fatalf("expected exactly one gate enforcement call, got %d", n)
	}
}

func TestACPSessionPromptNotifiesRoomWaitersAfterBroadcast(t *testing.T) {
	src := acpBridgeSource(t)
	body := betweenHelpers(t, src, "func (s *Server) acpSessionPrompt(", "func (s *Server) acpSessionCancel(", "acpSessionPrompt")
	b := strings.Index(body, `s.broadcastConversationEvent(ctx, pc, cid, "conversation.task"`)
	n := strings.Index(body, "s.notifyRoomWaiters(room)")
	if b < 0 || n < 0 {
		t.Fatalf("broadcast=%d notify=%d, both required", b, n)
	}
	if n < b {
		t.Fatal("room waiters should be woken after the task event broadcast")
	}
}

// Canceling tasks via ACP must emit a conversation.task event (which also mirrors to the
// webhook outbox) so clients do not keep showing stale approval cards.
func TestACPSessionCancelBroadcastsConversationEvent(t *testing.T) {
	src := acpBridgeSource(t)
	body := betweenHelpers(t, src, "func (s *Server) acpSessionCancel(", "func (s *Server) acpTasksList(", "acpSessionCancel")
	if !strings.Contains(body, `"action":`) || !strings.Contains(body, `"acp_cancel"`) {
		t.Fatal("acpSessionCancel does not broadcast an acp_cancel conversation.task event")
	}
	if !strings.Contains(body, "s.broadcastConversationEvent(ctx, pc, resolvedConv, \"conversation.task\"") {
		t.Fatal("acpSessionCancel broadcast must target the resolved conversation")
	}
	if !strings.Contains(body, "if canceled > 0 {") {
		t.Fatal("acpSessionCancel must only broadcast when something was canceled")
	}
	if !strings.Contains(body, "resolvedConv = resolved") || !strings.Contains(body, "cancelRoom = roomKey") {
		t.Fatal("acpSessionCancel must capture resolved conversation and room from the transaction")
	}
}

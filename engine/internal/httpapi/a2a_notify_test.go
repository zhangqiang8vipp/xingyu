package httpapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readNormalized(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return strings.ReplaceAll(string(raw), "\r\n", "\n")
}

// TestA2ASendNotifiesBoundConversationAndWaiters guards the A2A live-notification parity:
// a successful message/send into a bound room refreshes the conversation timestamp, emits
// conversation.message SSE to members and wakes room_wait listeners after commit.
func TestA2ASendNotifiesBoundConversationAndWaiters(t *testing.T) {
	src := readNormalized(t, "a2a.go")
	sendStart := strings.Index(src, `case "message/send":`)
	getStart := strings.Index(src, `case "tasks/get":`)
	if sendStart < 0 || getStart <= sendStart {
		t.Fatal("message/send block boundaries not found")
	}
	block := src[sendStart:getStart]
	markers := []string{
		`INSERT INTO agent_room_messages`,
		`UPDATE agent_conversations SET updated_at = NOW() WHERE tenant_id = $1 AND id = $2`,
		`if err != nil {`,
		`r.broadcastConversationEvent(req.Context(), pc.TenantID, boundConv, "conversation.message"`,
		`r.svc.MCP.NotifyRoomWaiters(room)`,
		`domain.WriteJSON(w, http.StatusOK`,
	}
	prev := -1
	for _, m := range markers {
		idx := strings.Index(block, m)
		if idx < 0 {
			t.Fatalf("message/send missing marker %q", m)
		}
		if idx <= prev {
			t.Fatalf("message/send marker %q out of order", m)
		}
		prev = idx
	}
	for _, needle := range []string{
		`"kind":            "dispatch"`,
		`"from_agent":      "a2a"`,
		`"to_agent":        toAgent`,
		`"to_agents":       toAgents`,
		`"broadcast":       toAgent == ""`,
	} {
		if !strings.Contains(block, needle) {
			t.Fatalf("conversation.message payload missing %q", needle)
		}
	}
	if !strings.Contains(block, "if boundConv != uuid.Nil {") {
		t.Fatal("conversation updated_at / SSE must be conditional on a bound conversation")
	}
}

// TestA2ACancelNotifiesBoundConversation guards tasks/cancel parity with ACP cancel: only a real
// cancel (rows affected > 0) refreshes the bound conversation and broadcasts conversation.task.
func TestA2ACancelNotifiesBoundConversation(t *testing.T) {
	src := readNormalized(t, "a2a.go")
	cancelStart := strings.Index(src, `case "tasks/cancel":`)
	if cancelStart < 0 {
		t.Fatal("tasks/cancel block start not found")
	}
	defaultRel := strings.Index(src[cancelStart:], "default:")
	if defaultRel <= 0 {
		t.Fatal("tasks/cancel block end not found")
	}
	block := src[cancelStart : cancelStart+defaultRel]
	markers := []string{
		`authorizeA2ARoomTx(req.Context(), tx, pc, room)`,
		`tag, err := tx.Exec(req.Context(),`,
		`canceledCount = tag.RowsAffected()`,
		`SELECT id FROM agent_conversations`,
		`UPDATE agent_conversations SET updated_at = NOW() WHERE tenant_id = $1 AND id = $2`,
		`if boundConv != uuid.Nil && canceledCount > 0 {`,
		`r.broadcastConversationEvent(req.Context(), pc.TenantID, boundConv, "conversation.task"`,
		`"status":          "failed"`,
		`"action":          "a2a_cancel"`,
		`"canceled":        canceledCount`,
	}
	prev := -1
	for _, m := range markers {
		idx := strings.Index(block, m)
		if idx < 0 {
			t.Fatalf("tasks/cancel missing marker %q", m)
		}
		if idx <= prev {
			t.Fatalf("tasks/cancel marker %q out of order", m)
		}
		prev = idx
	}
	if strings.Count(block, "tag.RowsAffected()") != 1 {
		t.Fatal("cancel must count affected rows exactly once")
	}
}

func TestNotifyRoomWaitersExportedWrapper(t *testing.T) {
	src := readNormalized(t, filepath.Join("..", "mcp", "war_room_enhancements.go"))
	if !strings.Contains(src, "func (s *Server) NotifyRoomWaiters(room string) {\n\ts.notifyRoomWaiters(room)\n}") {
		t.Fatal("mcp Server must export NotifyRoomWaiters delegating to notifyRoomWaiters")
	}
}

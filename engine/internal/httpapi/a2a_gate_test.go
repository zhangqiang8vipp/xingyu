package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

// TestWriteA2ADBErrorSurfacesGateErrors checks §169 error mapping: known application errors from
// conversation post gates reach A2A callers with their safe message instead of an opaque
// internal error, while unexpected DB errors stay hidden.
func TestWriteA2ADBErrorSurfacesGateErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		code int
		msg  string
	}{
		{"archived group forbidden", domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "group is archived", nil), -32003, "group is archived"},
		{"readonly member forbidden", domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "readonly members cannot send messages", nil), -32003, "readonly members cannot send messages"},
		{"slow mode rate limited", domain.NewError(http.StatusTooManyRequests, domain.ErrRateLimited, "slow mode: wait 3s", nil), -32003, "slow mode: wait 3s"},
		{"conversation not found", domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil), -32004, "conversation not found"},
		{"bad request", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "conversation_id must be a uuid", nil), -32602, "conversation_id must be a uuid"},
		{"room forbidden sentinel", errA2ARoomForbidden, -32003, "not a member of this room's project"},
		{"unexpected db error hidden", errors.New("pq: relation secret_table does not exist"), -32000, "internal error"},
		{"internal app error hidden", domain.NewError(http.StatusInternalServerError, domain.ErrInternal, "sensitive internal detail", nil), -32000, "internal error"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		writeA2ADBError(rec, json.RawMessage("7"), tc.err)
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: invalid json %q: %v", tc.name, rec.Body.String(), err)
		}
		code, msg := a2aErrCode(out)
		if code != tc.code || msg != tc.msg {
			t.Fatalf("%s: got (%d, %q), want (%d, %q)", tc.name, code, msg, tc.code, tc.msg)
		}
	}
}

// TestA2ASendBindsConversationAndEnforcesGates guards §169: message/send must authorize the room,
// resolve the live conversation bound to that room, run the shared conversation post gates when
// bound, and persist conversation_id on the inserted dispatch card.
func TestA2ASendBindsConversationAndEnforcesGates(t *testing.T) {
	raw, err := os.ReadFile("a2a.go")
	if err != nil {
		t.Fatalf("read a2a.go: %v", err)
	}
	src := strings.ReplaceAll(string(raw), "\r\n", "\n")
	sendStart := strings.Index(src, `case "message/send":`)
	getStart := strings.Index(src, `case "tasks/get":`)
	if sendStart < 0 || getStart <= sendStart {
		t.Fatal("message/send block boundaries not found")
	}
	block := src[sendStart:getStart]
	idx := func(marker string) int { return strings.Index(block, marker) }
	auth := idx("authorizeA2ARoomTx(req.Context(), tx, pc, room)")
	lookup := idx("SELECT id FROM agent_conversations")
	gate := idx(`mcp.EnforceConversationPostGatesTx(req.Context(), tx, pc, boundConv, "a2a")`)
	insert := idx("INSERT INTO agent_room_messages")
	for name, v := range map[string]int{"auth": auth, "lookup": lookup, "gate": gate, "insert": insert} {
		if v < 0 {
			t.Fatalf("marker %s not found", name)
		}
	}
	if !(auth < lookup && lookup < gate && gate < insert) {
		t.Fatalf("ordering wrong: auth=%d lookup=%d gate=%d insert=%d", auth, lookup, gate, insert)
	}
	for _, needle := range []string{
		"WHERE tenant_id = $1 AND room = $2 AND deleted_at IS NULL",
		"if boundConv != uuid.Nil {",
		"convPtr = &boundConv",
		"actor_id, conversation_id)",
		"$6, $7)",
		"pc.ActorID, convPtr).Scan(&taskID, &createdAt)",
	} {
		if !strings.Contains(block, needle) {
			t.Fatalf("message/send missing %q", needle)
		}
	}
	if got := strings.Count(block, "mcp.EnforceConversationPostGatesTx("); got != 1 {
		t.Fatalf("expected one gate call, got %d", got)
	}
	if !strings.Contains(src, `"github.com/xingyu/engine/internal/mcp"`) {
		t.Fatal("a2a.go must import mcp gate package")
	}
}

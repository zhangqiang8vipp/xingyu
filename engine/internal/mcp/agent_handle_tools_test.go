package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// room_read/conversation_read (for_agent, claim_for), room_post/conversation_send (from_agent)
// and conversation_manage (from_agent) normalize agent handle arguments with the same rules as
// conversation_search: optional leading '@', <=64 bytes, no whitespace; anything else is 400
// before any DB access. Empty keeps the existing default (no filter, or "agent" for room_post).
func TestReadWriteAgentHandleValidation(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer", "publisher", "admin"},
		Scopes:       map[string]bool{"knowledge:read": true, "knowledge:write": true},
	}
	call := func(tool, args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"` + tool + `","arguments":` + args + `}`),
		})
	}
	over := strings.Repeat("a", 65)
	convID := uuid.NewString()
	msgID := uuid.NewString()
	bad := []struct{ tool, args, want string }{
		{"room_read", `{"room":"r1","for_agent":"a b"}`, "for_agent must be an agent handle"},
		{"room_read", `{"room":"r1","for_agent":"@"}`, "for_agent must be an agent handle"},
		{"room_read", `{"room":"r1","for_agent":"` + over + `"}`, "for_agent must be an agent handle"},
		{"room_read", `{"room":"r1","claim_for":"a b"}`, "claim_for must be an agent handle"},
		{"room_read", `{"room":"r1","claim_for":"@"}`, "claim_for must be an agent handle"},
		{"room_read", `{"room":"r1","claim_for":"` + over + `"}`, "claim_for must be an agent handle"},
		{"room_read", `{"room":"r1","for_agent":"@","claim_for":"a b"}`, "for_agent must be an agent handle"},
		{"room_post", `{"room":"r1","body":"hi","from_agent":"a b"}`, "from_agent must be an agent handle"},
		{"room_post", `{"room":"r1","body":"hi","from_agent":"@"}`, "from_agent must be an agent handle"},
		{"room_post", `{"room":"r1","body":"hi","from_agent":"` + over + `"}`, "from_agent must be an agent handle"},
		{"conversation_read", `{"room":"r1","for_agent":"a b"}`, "for_agent must be an agent handle"},
		{"conversation_read", `{"room":"r1","for_agent":"@"}`, "for_agent must be an agent handle"},
		{"conversation_read", `{"room":"r1","for_agent":"` + over + `"}`, "for_agent must be an agent handle"},
		{"conversation_manage", `{"action":"get","room":"r1","from_agent":"a b"}`, "from_agent must be an agent handle"},
		{"conversation_manage", `{"action":"get","room":"r1","from_agent":"@"}`, "from_agent must be an agent handle"},
		{"conversation_manage", `{"action":"get","room":"r1","from_agent":"` + over + `"}`, "from_agent must be an agent handle"},
		{"conversation_manage", `{"action":"edit_message","conversation_id":"` + convID + `","message_id":"` + msgID + `","body":"x","from_agent":"@"}`, "from_agent must be an agent handle"},
		{"conversation_manage", `{"action":"add_members","conversation_id":"` + convID + `","members":["claude"],"from_agent":"a b"}`, "from_agent must be an agent handle"},
	}
	for _, tc := range bad {
		r := call(tc.tool, tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("%s %s: got %+v, want %q", tc.tool, tc.args, r.Error, tc.want)
		}
	}

	exact := strings.Repeat("a", 64)
	// Valid handles pass validation and reach the nil-pool behavior of each handler.
	for _, tc := range []struct{ tool, args string }{
		{"room_read", `{"room":"r1","for_agent":"@Claude"}`},
		{"room_read", `{"room":"r1","for_agent":"` + exact + `","claim_for":"Codex"}`},
		{"conversation_read", `{"room":"r1","for_agent":"@Claude"}`},
		{"conversation_read", `{"room":"r1","for_agent":"   "}`},
	} {
		if r := call(tc.tool, tc.args); r.Error != nil {
			t.Errorf("%s %s: valid handle should read from the nil pool, got %+v", tc.tool, tc.args, r.Error)
		}
	}
	for _, tc := range []struct{ tool, args string }{
		{"room_post", `{"room":"r1","body":"hi","from_agent":"@Codex"}`},
		{"room_post", `{"room":"r1","body":"hi","from_agent":"   "}`},
		{"room_post", `{"room":"r1","body":"hi"}`},
		{"conversation_send", `{"room":"r1","body":"hi","from_agent":"Claude"}`},
		{"conversation_send", `{"room":"r1","body":"hi","from_agent":"a b"}`},
		{"conversation_manage", `{"action":"get","room":"r1","from_agent":"@Claude"}`},
		{"conversation_manage", `{"action":"create","members":["claude"],"from_agent":"Claude"}`},
	} {
		r := call(tc.tool, tc.args)
		invalidHandle := tc.tool == "conversation_send" && strings.Contains(tc.args, `"a b"`)
		if invalidHandle {
			if r.Error == nil || !strings.Contains(r.Error.Message, "from_agent must be an agent handle") {
				t.Errorf("%s %s: got %+v, want from_agent must be an agent handle", tc.tool, tc.args, r.Error)
			}
			continue
		}
		if r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Errorf("%s %s: valid handle should reach db unavailable, got %+v", tc.tool, tc.args, r.Error)
		}
	}
	// A valid room_read for_agent selects the agent-scoped reader cursor.
	res, err := srv.handleRoomRead(context.Background(), pc, []byte(`{"room":"r1","for_agent":"@Claude"}`))
	if err != nil {
		t.Fatalf("room_read valid for_agent error: %v", err)
	}
	if m, ok := res.(map[string]any); !ok || m["reader"] != "agent:claude" {
		t.Errorf("room_read reader key should be agent:claude, got %#v", res)
	}
}

func TestReadWriteAgentHandleDescriptions(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	want := map[string]string{
		"room_read":           "`for_agent` and `claim_for` must be agent handles",
		"room_post":           "anything else is rejected with 400 `from_agent must be an agent handle`",
		"conversation_read":   "anything else rejected with 400 `for_agent must be an agent handle`",
		"conversation_send":   "anything else is rejected with 400 `from_agent must be an agent handle`",
		"conversation_manage": "anything else is rejected with 400 `from_agent must be an agent handle`",
	}
	for _, td := range srv.tools {
		if w, ok := want[td.Name]; ok {
			if !strings.Contains(td.Description, w) {
				t.Errorf("%s description missing %q", td.Name, w)
			}
			delete(want, td.Name)
		}
	}
	if len(want) > 0 {
		t.Fatalf("tools not found: %v", want)
	}
	for _, w := range []string{
		"`for_agent` and `claim_for` must be agent handles",
		"`room_post` optional `from_agent` (default `agent`) must be an agent handle",
		"Group mutations need owner/admin (human caller or `from_agent` role); `from_agent` must be an agent handle",
	} {
		if !strings.Contains(productManualMarkdown, w) {
			t.Errorf("product manual missing %q", w)
		}
	}
}

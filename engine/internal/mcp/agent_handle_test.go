package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestParseMCPAgentHandle(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"", ""},
		{"   ", ""},
		{"claude", "claude"},
		{" @Claude ", "claude"},
		{"Codex", "codex"},
		{"agent.one-2", "agent.one-2"},
		{"@@claude", "@claude"},
		{strings.Repeat("a", 64), strings.Repeat("a", 64)},
	} {
		got, err := parseMCPAgentHandle("for_agent", tc.raw)
		if err != nil || got != tc.want {
			t.Fatalf("parseMCPAgentHandle(for_agent, %q) = %q err=%v, want %q", tc.raw, got, err, tc.want)
		}
	}
	for _, param := range []string{"for_agent", "from_agent"} {
		for _, bad := range []string{"@", " @ ", "a b", "claude\tx", "claude\nx", strings.Repeat("a", 65)} {
			_, err := parseMCPAgentHandle(param, bad)
			appErr, ok := err.(*domain.AppError)
			if !ok || appErr.HTTPStatus != 400 || appErr.Message != param+" must be an agent handle" {
				t.Fatalf("parseMCPAgentHandle(%s, %q) err = %v, want 400 %s must be an agent handle", param, bad, err, param)
			}
		}
	}
}

// conversation_search/conversation_list/conversation_task validate agent handle arguments
// (for_agent membership scope, from_agent sender filter) with the same rules as REST: optional
// leading '@', <=64 bytes, no whitespace; anything else is 400 before any DB access.
func TestConversationAgentHandleValidation(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer"},
		Scopes:       map[string]bool{"knowledge:read": true, "knowledge:write": true},
	}
	call := func(tool, args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"` + tool + `","arguments":` + args + `}`),
		})
	}
	over := strings.Repeat("a", 65)
	bad := []struct{ tool, args, want string }{
		{"conversation_search", `{"q":"deploy","from_agent":"a b"}`, "from_agent must be an agent handle"},
		{"conversation_search", `{"q":"deploy","from_agent":"@"}`, "from_agent must be an agent handle"},
		{"conversation_search", `{"q":"deploy","from_agent":"` + over + `"}`, "from_agent must be an agent handle"},
		{"conversation_search", `{"q":"deploy","for_agent":"a b"}`, "for_agent must be an agent handle"},
		{"conversation_search", `{"q":"deploy","for_agent":"@","from_agent":"a b"}`, "for_agent must be an agent handle"},
		{"conversation_search", `{"q":"deploy","for_agent":"` + over + `"}`, "for_agent must be an agent handle"},
		{"conversation_list", `{"for_agent":"a b"}`, "for_agent must be an agent handle"},
		{"conversation_list", `{"for_agent":"@","kind":"group"}`, "for_agent must be an agent handle"},
		{"conversation_task", `{"room":"team-room","action":"list","for_agent":"a b"}`, "for_agent must be an agent handle"},
		{"conversation_task", `{"conversation_id":"` + uuid.NewString() + `","for_agent":"` + over + `"}`, "for_agent must be an agent handle"},
	}
	for _, tc := range bad {
		r := call(tc.tool, tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("%s %s: got %+v, want %q", tc.tool, tc.args, r.Error, tc.want)
		}
	}
	exact := strings.Repeat("a", 64)
	for _, tc := range []struct{ tool, args string }{
		{"conversation_search", `{"q":"deploy","for_agent":"@Claude","from_agent":"@Codex"}`},
		{"conversation_search", `{"q":"deploy","for_agent":"` + exact + `","from_agent":"` + exact + `"}`},
		{"conversation_search", `{"q":"deploy","for_agent":"   ","from_agent":"  "}`},
		{"conversation_list", `{"for_agent":"@Claude"}`},
		{"conversation_list", `{"for_agent":"` + exact + `"}`},
		{"conversation_list", `{"for_agent":"   "}`},
		{"conversation_task", `{"room":"team-room","action":"list","for_agent":"@Claude"}`},
		{"conversation_task", `{"room":"team-room","for_agent":"   "}`},
	} {
		if r := call(tc.tool, tc.args); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Errorf("%s %s: valid handle should reach db unavailable, got %+v", tc.tool, tc.args, r.Error)
		}
	}
	for _, td := range srv.tools {
		switch td.Name {
		case "conversation_search":
			if want := "for_agent and from_agent must be an agent handle"; !strings.Contains(td.Description, want) {
				t.Errorf("conversation_search description missing %q", want)
			}
		case "conversation_list", "conversation_task":
			if want := "`for_agent` must be an agent handle"; !strings.Contains(td.Description, want) {
				t.Errorf("%s description missing %q", td.Name, want)
			}
		}
	}
	for _, want := range []string{
		"anything else is rejected with 400 `for_agent must be an agent handle` / `from_agent must be an agent handle`",
		"anything else 400 `for_agent must be an agent handle`",
	} {
		if !strings.Contains(productManualMarkdown, want) {
			t.Errorf("product manual missing %q", want)
		}
	}
}

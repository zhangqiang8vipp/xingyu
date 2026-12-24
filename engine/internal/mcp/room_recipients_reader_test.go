package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestParseMCPRecipientHandles(t *testing.T) {
	one, many, err := parseMCPRecipientHandles(" @Claude ", []string{"Codex", "@claude", "", "  ", "agy-app"})
	if err != nil {
		t.Fatalf("valid recipients rejected: %v", err)
	}
	if one != "claude" {
		t.Fatalf("to_agent = %q, want claude", one)
	}
	if len(many) != 3 || many[0] != "codex" || many[1] != "claude" || many[2] != "agy-app" {
		t.Fatalf("to_agents = %#v, want [codex claude agy-app] (dedupe happens in resolveRoomRecipients)", many)
	}
	if one, many, err := parseMCPRecipientHandles("", nil); err != nil || one != "" || len(many) != 0 {
		t.Fatalf("empty recipients = (%q, %#v, %v), want empty", one, many, err)
	}
}

func TestRoomPostRecipientHandleValidation(t *testing.T) {
	over := strings.Repeat("a", mcpAgentHandleMaxBytes+1)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	cases := []struct {
		name string
		args string
		want string
	}{
		{"to_agent whitespace", `{"room":"r1","body":"hi","to_agent":"a b"}`, "to_agent must be an agent handle"},
		{"to_agent bare at", `{"room":"r1","body":"hi","to_agent":"@"}`, "to_agent must be an agent handle"},
		{"to_agent overlong", `{"room":"r1","body":"hi","to_agent":"` + over + `"}`, "to_agent must be an agent handle"},
		{"to_agents whitespace", `{"room":"r1","body":"hi","to_agents":["ok","a b"]}`, "to_agents must be an agent handle"},
		{"to_agents bare at", `{"room":"r1","body":"hi","to_agents":["@"]}`, "to_agents must be an agent handle"},
		{"to_agents overlong", `{"room":"r1","body":"hi","to_agents":["` + over + `"]}`, "to_agents must be an agent handle"},
		{"to_agent before to_agents", `{"room":"r1","body":"hi","to_agent":"a b","to_agents":["@"]}`, "to_agent must be an agent handle"},
	}
	for _, tc := range cases {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"room_post","arguments":` + tc.args + `}`)})
		if resp.Error == nil || !strings.Contains(resp.Error.Message, tc.want) {
			t.Errorf("%s: got %+v, want %s", tc.name, resp.Error, tc.want)
		}
	}
	// conversation_send forwards to room_post, so it rejects bad recipients the same way.
	for _, args := range []string{
		`{"room":"r1","body":"hi","to_agent":"a b"}`,
		`{"room":"r1","body":"hi","to_agents":["@"]}`,
	} {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"conversation_send","arguments":` + args + `}`)})
		if resp.Error == nil || !strings.Contains(resp.Error.Message, "must be an agent handle") {
			t.Errorf("conversation_send %s: got %+v, want agent handle 400", args, resp.Error)
		}
	}
	// Valid handles (any case, optional @) pass validation and stop at the nil pool guard.
	for _, tool := range []string{"room_post", "conversation_send"} {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"` + tool + `","arguments":{"room":"r1","body":"hi","to_agent":"@Claude","to_agents":["Codex"]}}`)})
		if resp.Error == nil || !strings.Contains(resp.Error.Message, "db unavailable") {
			t.Errorf("%s valid recipients: got %+v, want db unavailable", tool, resp.Error)
		}
	}
}

func TestRoomReadReaderCursorValidation(t *testing.T) {
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}
	s := &Server{}
	bad := []string{
		`{"room":"r1","reader":"codex main"}`,
		`{"room":"r1","reader":"codex\nmain"}`,
		`{"room":"r1","reader":"codex\u0001main"}`,
		`{"room":"r1","reader":"` + strings.Repeat("x", 154) + `"}`,
		`{"room":"r1","reader":"agent:` + strings.Repeat("x", 155) + `"}`,
	}
	for _, payload := range bad {
		_, err := s.handleRoomRead(context.Background(), pc, json.RawMessage(payload))
		ae, ok := err.(*domain.AppError)
		if !ok || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "reader must be a cursor name of at most 160 bytes without whitespace or control characters" {
			t.Errorf("handleRoomRead(%s) err = %v, want 400 reader cursor error", payload, err)
		}
	}
	okCases := map[string]string{
		`{"room":"r1","reader":"  codex-main  "}`:                          "reader:codex-main",
		`{"room":"r1","reader":"agent:claude"}`:                            "agent:claude",
		`{"room":"r1","reader":"` + strings.Repeat("x", 153) + `"}`:        "reader:" + strings.Repeat("x", 153),
		`{"room":"r1","reader":"reader:` + strings.Repeat("x", 153) + `"}`: "reader:" + strings.Repeat("x", 153),
	}
	for payload, want := range okCases {
		res, err := s.handleRoomRead(context.Background(), pc, json.RawMessage(payload))
		if err != nil {
			t.Errorf("handleRoomRead(%s): %v", payload, err)
			continue
		}
		m, _ := res.(map[string]any)
		if m == nil || m["reader"] != want {
			t.Errorf("handleRoomRead(%s) reader = %v, want %q", payload, m["reader"], want)
		}
	}
}

func TestRoomRecipientReaderDescriptions(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{ToolProfiles: []string{"reader", "writer"}}
	resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/list"})
	tools := resp.Result.(map[string]any)["tools"].([]ToolDef)
	byName := map[string]ToolDef{}
	for _, td := range tools {
		byName[td.Name] = td
	}
	wants := map[string][]string{
		"room_read":         {"reader must be a cursor name of at most 160 bytes without whitespace or control characters"},
		"room_post":         {"`to_agent must be an agent handle` / `to_agents must be an agent handle`"},
		"conversation_send": {"`to_agent must be an agent handle` / `to_agents must be an agent handle`"},
	}
	for tool, phrases := range wants {
		td, ok := byName[tool]
		if !ok {
			t.Errorf("%s missing from tools/list", tool)
			continue
		}
		for _, p := range phrases {
			if !strings.Contains(td.Description, p) {
				t.Errorf("%s description missing %q", tool, p)
			}
		}
	}
	for _, p := range []string{
		"explicit `reader` must be a cursor name",
		"Optional `to_agent` (one handle) and `to_agents` (array of handles) follow the same rule",
		"`to_agent` and `to_agents` follow the same handle rule and are lowercased",
	} {
		if !strings.Contains(productManualMarkdown, p) {
			t.Errorf("product manual missing %q", p)
		}
	}
}

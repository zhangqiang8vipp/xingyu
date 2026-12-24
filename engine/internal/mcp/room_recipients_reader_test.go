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
	one, many, err := parseMCPRecipientHandles(" @Claude, agy-app ", []string{"Codex, @claude", "", "  ", "workbuddy-app  doubao-app", "AGY-APP"})
	if err != nil {
		t.Fatalf("valid recipients rejected: %v", err)
	}
	wantList := []string{"claude", "agy-app", "codex", "workbuddy-app", "doubao-app"}
	if one != strings.Join(wantList, ",") {
		t.Fatalf("to_agent = %q, want %q", one, strings.Join(wantList, ","))
	}
	if len(many) != len(wantList) {
		t.Fatalf("to_agents = %#v, want %#v", many, wantList)
	}
	for i := range wantList {
		if many[i] != wantList[i] {
			t.Fatalf("to_agents[%d] = %q, want %q (%#v)", i, many[i], wantList[i], many)
		}
	}
	if one, many, err := parseMCPRecipientHandles("", nil); err != nil || one != "" || len(many) != 0 {
		t.Fatalf("empty recipients = (%q, %#v, %v), want empty", one, many, err)
	}
	if _, _, err := parseMCPRecipientHandles(",", nil); err == nil {
		t.Fatal("comma-only to_agent must be rejected")
	}
	if _, _, err := parseMCPRecipientHandles("", []string{"a\x01b"}); err == nil {
		t.Fatal("control character in to_agents must be rejected")
	}
	tooMany := make([]string, mcpMaxRecipients+1)
	for i := range tooMany {
		tooMany[i] = "agent-" + strings.Repeat("x", i%3+1) + string(rune('a'+(i%26))) + string(rune('0'+(i/26)))
	}
	if _, _, err := parseMCPRecipientHandles("", tooMany); err == nil || !strings.Contains(err.Error(), "at most 50") {
		t.Fatalf("too many recipients err = %v, want at most 50", err)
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
		{"to_agent control char", `{"room":"r1","body":"hi","to_agent":"a\u0001b"}`, "to_agent must be an agent handle"},
		{"to_agent bare at", `{"room":"r1","body":"hi","to_agent":"@"}`, "to_agent must be an agent handle"},
		{"to_agent comma only", `{"room":"r1","body":"hi","to_agent":" , , "}`, "to_agent must be an agent handle"},
		{"to_agent overlong", `{"room":"r1","body":"hi","to_agent":"` + over + `"}`, "to_agent must be an agent handle"},
		{"to_agents control char", `{"room":"r1","body":"hi","to_agents":["ok","a\u0001b"]}`, "to_agents must be an agent handle"},
		{"to_agents bare at", `{"room":"r1","body":"hi","to_agents":["@"]}`, "to_agents must be an agent handle"},
		{"to_agents bare at after comma", `{"room":"r1","body":"hi","to_agents":["agy-app, @"]}`, "to_agents must be an agent handle"},
		{"to_agents overlong", `{"room":"r1","body":"hi","to_agents":["` + over + `"]}`, "to_agents must be an agent handle"},
		{"to_agent before to_agents", `{"room":"r1","body":"hi","to_agent":"a\u0001b","to_agents":["@"]}`, "to_agent must be an agent handle"},
	}
	for _, tc := range cases {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"room_post","arguments":` + tc.args + `}`)})
		if resp.Error == nil || !strings.Contains(resp.Error.Message, tc.want) {
			t.Errorf("%s: got %+v, want %s", tc.name, resp.Error, tc.want)
		}
	}
	// conversation_send forwards to room_post, so it rejects bad recipients the same way.
	for _, args := range []string{
		`{"room":"r1","body":"hi","to_agent":"a\u0001b"}`,
		`{"room":"r1","body":"hi","to_agents":["@"]}`,
	} {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"conversation_send","arguments":` + args + `}`)})
		if resp.Error == nil || !strings.Contains(resp.Error.Message, "must be an agent handle") {
			t.Errorf("conversation_send %s: got %+v, want agent handle 400", args, resp.Error)
		}
	}
	// Valid single, comma-separated, and whitespace-separated handles pass validation and stop at the nil pool guard.
	for _, tool := range []string{"room_post", "conversation_send"} {
		for _, args := range []string{
			`{"room":"r1","body":"hi","to_agent":"@Claude","to_agents":["Codex"]}`,
			`{"room":"r1","body":"hi","to_agent":"agy-app, workbuddy-app"}`,
			`{"room":"r1","body":"hi","to_agents":["agy-app, workbuddy-app","doubao-app"]}`,
		} {
			resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"` + tool + `","arguments":` + args + `}`)})
			if resp.Error == nil || !strings.Contains(resp.Error.Message, "db unavailable") {
				t.Errorf("%s %s valid recipients: got %+v, want db unavailable", tool, args, resp.Error)
			}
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
			if !toolDocContains(td, p) {
				t.Errorf("%s description missing %q", tool, p)
			}
		}
	}
	for _, p := range []string{
		"explicit `reader` must be a cursor name",
		"Optional `to_agent` (single or comma/whitespace-separated handles) and `to_agents` (array of handles, comma/whitespace-separated items allowed) are auto-split, trimmed, lowercased, and deduplicated",
		"`to_agent` and `to_agents` follow the same handle rule and are lowercased",
	} {
		if !strings.Contains(productManualMarkdown, p) {
			t.Errorf("product manual missing %q", p)
		}
	}
}

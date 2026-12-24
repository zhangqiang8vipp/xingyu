package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestHandleRoomReadKindValidation(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer"},
		Scopes:       map[string]bool{"knowledge:read": true},
	}
	call := func(args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"room_read","arguments":` + args + `}`),
		})
	}
	for _, bad := range []string{"bogus", "task", "dm", "all"} {
		r := call(`{"room":"r1","kind":"` + bad + `"}`)
		if r.Error == nil || !strings.Contains(r.Error.Message, "kind must be chat, handoff, decision, question, status, review, dispatch, result, checkpoint, or close") {
			t.Fatalf("expected kind validation error for %q, got %+v", bad, r.Error)
		}
	}
	// Valid kinds (normalized case/whitespace) and only_open pass validation and hit the nil-pool path.
	for _, args := range []string{
		`{"room":"r1","kind":" CHAT "}`,
		`{"room":"r1","kind":"dispatch","only_open":true}`,
		`{"room":"r1","only_open":true}`,
	} {
		r := call(args)
		if r.Error != nil {
			t.Fatalf("valid args %s should not fail validation: %+v", args, r.Error)
		}
	}
	// @mention validation still runs first and reports its own message.
	if r := call(`{"room":"r1","mention":"anyone","kind":"bogus"}`); r.Error == nil || !strings.Contains(r.Error.Message, "mention must be me") {
		t.Fatalf("mention validation should win, got %+v", r.Error)
	}
}

func TestRoomReadAndConversationReadAdvertiseKindAndOnlyOpen(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{ToolProfiles: []string{"reader", "writer"}}
	resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/list"})
	tools := resp.Result.(map[string]any)["tools"].([]ToolDef)
	byName := map[string]ToolDef{}
	for _, td := range tools {
		byName[td.Name] = td
	}
	for _, name := range []string{"room_read", "conversation_read"} {
		td, ok := byName[name]
		if !ok {
			t.Fatalf("%s missing from core toolset", name)
		}
		props, _ := td.InputSchema["properties"].(map[string]any)
		kindProp, _ := props["kind"].(map[string]any)
		enumVals, _ := kindProp["enum"].([]string)
		if len(enumVals) != len(conversationSearchMessageKinds)+1 {
			t.Fatalf("%s kind enum = %v, want %d values", name, enumVals, len(conversationSearchMessageKinds)+1)
		}
		for _, v := range enumVals {
			if v != "close" && !conversationSearchMessageKinds[v] {
				t.Fatalf("%s kind enum contains unsupported %q", name, v)
			}
		}
		if _, ok := props["only_open"]; !ok {
			t.Fatalf("%s schema missing only_open", name)
		}
		for _, want := range []string{"only_open=true", "?kind=&only_open=", "chat|handoff|decision|question|status|review|dispatch|result|checkpoint"} {
			if !toolDocContains(td, want) {
				t.Fatalf("%s description missing %q", name, want)
			}
		}
	}
	for _, want := range []string{"only_open=true", "?kind=&only_open=", "anything else 400 before DB access"} {
		if !strings.Contains(productManualMarkdown, want) {
			t.Fatalf("product manual missing %q", want)
		}
	}
}

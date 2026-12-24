package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func createCall(t *testing.T, srv *Server, pc *domain.PrincipalContext, args string) RPCResponse {
	t.Helper()
	params, _ := json.Marshal(map[string]any{
		"name":      "conversation_manage",
		"arguments": json.RawMessage(args),
	})
	return srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: params})
}

func TestConversationManageCreatePreDBValidation(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}, Scopes: map[string]bool{"knowledge:read": true}}

	bad := []struct {
		args string
		want string
	}{
		{`{"action":"create","kind":"bogus"}`, "kind must be group, dm, or room"},
		{`{"action":"create","kind":"room"}`, "room is required for kind=room"},
		{`{"action":"create","kind":"room","room":"   "}`, "room is required for kind=room"},
		{`{"action":"create","kind":"room","room":"x","members":"not-array"}`, "invalid arguments"}, // wrong type fails unmarshal at handler boundary
		{`{"action":"create","kind":"group","project_id":"not-a-uuid"}`, "project_id must be a uuid"},
		{`{"action":"create","kind":"group","project_id":"00000000-0000-0000-0000-000000000000"}`, "project_id must be a uuid"},
		{`{"action":"create","kind":"dm"}`, "dm requires exactly one other member in members[]"},
		{`{"action":"create","kind":"dm","members":["agent:claude","agent:codex"]}`, "dm requires exactly one other member in members[]"},
		{`{"action":"create","kind":"group","title":"` + strings.Repeat("长", 81) + `"}`, "title too long (max 80 characters)"},
	}
	for _, tc := range bad {
		r := createCall(t, srv, pc, tc.args)
		if tc.want == "invalid arguments" {
			// A JSON type mismatch is a decoder error at the RPC layer or an invalid-arguments error; either way it must not hit the DB.
			if r.Error == nil {
				t.Fatalf("args %s: expected error, got %+v", tc.args, r.Result)
			}
			continue
		}
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Fatalf("args %s: error = %+v, want %q", tc.args, r.Error, tc.want)
		}
	}

	ok := []string{
		`{"action":"create","kind":"group","members":["agent:claude"]}`,
		`{"action":"create","kind":"dm","members":["agent:claude"]}`,
		`{"action":"create","kind":"room","room":"proj-alpha"}`,
		`{"action":"create","kind":"room","room":"proj-alpha","project_id":"` + uuid.NewString() + `"}`,
		`{"action":"create","kind":"group","project_id":"` + uuid.NewString() + `"}`,
		`{"action":"create","kind":"dm","members":["human:` + uuid.NewString() + `"]}`,
	}
	for _, args := range ok {
		r := createCall(t, srv, pc, args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Fatalf("args %s: error = %+v, want db unavailable", args, r.Error)
		}
	}
}

func TestConversationManageCreateSchemaAndManualRoomProject(t *testing.T) {
	tool := conversationManageTool()
	props, _ := tool.InputSchema["properties"].(map[string]any)
	if props == nil {
		t.Fatal("conversation_manage schema missing properties")
	}
	if _, ok := props["project_id"]; !ok {
		t.Fatal("conversation_manage schema missing project_id")
	}
	kindProp, _ := props["kind"].(map[string]any)
	enum, _ := kindProp["enum"].([]string)
	joined := strings.Join(enum, ",")
	if joined != "group,dm,room" {
		t.Fatalf("kind enum = %q, want group,dm,room", joined)
	}
	for _, want := range []string{"kind=room", "project_id"} {
		if !strings.Contains(tool.Description, want) {
			t.Fatalf("conversation_manage description missing %q", want)
		}
	}
	for _, want := range []string{"kind=room", "optional project_id (uuid)", "response echoes project_id"} {
		if !strings.Contains(productManualMarkdown, want) {
			t.Fatalf("product manual missing %q", want)
		}
	}
}

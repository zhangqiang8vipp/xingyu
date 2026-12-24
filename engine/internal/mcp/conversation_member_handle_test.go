package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestConversationManageMemberHandleValidation(t *testing.T) {
	over := strings.Repeat("a", mcpAgentHandleMaxBytes+1)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	convID := uuid.NewString()
	cases := []struct {
		name string
		args string
		want string
	}{
		{"create overlong agent member", `{"action":"create","members":["agent:` + over + `"]}`, "invalid member"},
		{"create control char member", `{"action":"create","members":["agent:cl\u0001aude"]}`, "invalid member"},
		{"create bare at member", `{"action":"create","members":["@"]}`, "invalid member"},
		{"create unknown human", `{"action":"create","members":["bogus human"]}`, "invalid member"},
		{"add_members overlong", `{"action":"add_members","conversation_id":"` + convID + `","members":["agent:` + over + `"]}`, "invalid member"},
		{"add_members blank handle", `{"action":"add_members","conversation_id":"` + convID + `","members":["agent:"]}`, "invalid member"},
		{"add_members empty list", `{"action":"add_members","conversation_id":"` + convID + `","members":[]}`, "members[] is required"},
		{"remove_member overlong", `{"action":"remove_member","conversation_id":"` + convID + `","member":"agent:` + over + `"}`, "member is required (agent:<handle> or human:<uuid>)"},
		{"remove_member control", `{"action":"remove_member","conversation_id":"` + convID + `","member":"agent:cl\u0001aude"}`, "member is required (agent:<handle> or human:<uuid>)"},
		{"remove_member empty", `{"action":"remove_member","conversation_id":"` + convID + `","member":"  "}`, "member is required (agent:<handle> or human:<uuid>)"},
	}
	for _, tc := range cases {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"conversation_manage","arguments":` + tc.args + `}`)})
		if resp.Error == nil || !strings.Contains(resp.Error.Message, tc.want) {
			t.Errorf("%s: got %+v, want %s", tc.name, resp.Error, tc.want)
		}
	}
	// Valid uppercase/@ member handles pass validation and stop at the nil pool guard.
	valid := []string{
		`{"action":"create","members":["@Claude","Codex"]}`,
		`{"action":"add_members","conversation_id":"` + convID + `","members":["@Claude"]}`,
		`{"action":"remove_member","conversation_id":"` + convID + `","member":"@Claude"}`,
	}
	for _, args := range valid {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"conversation_manage","arguments":` + args + `}`)})
		if resp.Error == nil || !strings.Contains(resp.Error.Message, "db unavailable") {
			t.Errorf("valid args %s: got %+v, want db unavailable", args, resp.Error)
		}
	}
}

func TestConversationManageMemberDescriptions(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	var desc string
	for _, td := range srv.tools {
		if td.Name == "conversation_manage" {
			desc = td.Description
		}
	}
	if desc == "" {
		t.Fatal("conversation_manage tool not listed")
	}
	for _, want := range []string{
		"agent handles follow the agent handle rule: optional leading @, lowercased, at most 64 bytes, no whitespace or control characters",
		"any invalid member entry (unknown type, empty id, malformed agent handle, non-uuid human) is rejected with 400 invalid member before any DB access",
		"`members[]` and `member` arguments obey the same agent handle rule",
	} {
		if !strings.Contains(desc, want) {
			t.Errorf("conversation_manage description missing %q", want)
		}
	}
	for _, want := range []string{
		"agent handles follow the agent handle rule (optional leading @, lowercased, at most 64 bytes, no whitespace or control characters; any invalid member entry is rejected with 400 invalid member before any DB access)",
		"`members[]` and `member` arguments on create/add_members/remove_member/update_member/transfer_owner obey the same agent handle rule and any invalid member entry is rejected with 400 invalid member before any DB access",
	} {
		if !strings.Contains(productManualMarkdown, want) {
			t.Errorf("product manual missing %q", want)
		}
	}
}

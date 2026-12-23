package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// conversation_manage action=get validates its selector before touching the DB and degrades
// cleanly when no pool is configured (master plan §36).
func TestConversationManageGetValidationWithoutDB(t *testing.T) {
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
			Params: []byte(`{"name":"conversation_manage","arguments":` + args + `}`),
		})
	}
	for _, tc := range []struct {
		name string
		args string
		want string
	}{
		{"no selector", `{"action":"get"}`, "conversation_id or room is required"},
		{"bad conversation id", `{"action":"get","conversation_id":"nope"}`, "conversation_id must be a uuid"},
		{"bad room is whitespace only", `{"action":"get","room":"   "}`, "conversation_id or room is required"},
	} {
		r := call(tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("%s (%s): expected %q, got %+v", tc.name, tc.args, tc.want, r.Error)
		}
	}
	for _, args := range []string{
		`{"action":"get","conversation_id":"` + uuid.NewString() + `"}`,
		`{"action":"get","room":"team-room"}`,
		`{"action":"get","room":"team-room","from_agent":"@Claude"}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Errorf("valid args %s without DB: expected db unavailable, got %+v", args, r.Error)
		}
	}
}

// action=get must read every settings field, list only active members, scope the caller rows to
// the human/agent identities and compute unread from the same reader cursor as conversation_list.
func TestConversationManageGetSQLConventions(t *testing.T) {
	for _, want := range []string{"tenant_id = $1", "id = $2", "deleted_at IS NULL", "project_id", "created_at", "updated_at"} {
		if !strings.Contains(conversationManageGetSQL, want) {
			t.Errorf("conversation get SQL missing %q:\n%s", want, conversationManageGetSQL)
		}
	}
	for _, key := range []string{"archived", "announcement", "description", "avatar_url", "model", "auto_digest", "muted_all", "muted_all_until", "slow_mode_seconds", "pinned_message_id", "pinned_by", "pinned_at"} {
		if !strings.Contains(conversationManageGetSQL, "metadata->>'"+key+"'") {
			t.Errorf("conversation get SQL missing metadata field %q:\n%s", key, conversationManageGetSQL)
		}
	}
	for _, want := range []string{"member_type", "member_id", "role", "muted_until", "notify_muted", "pinned_at", "joined_at", "display_name", "left_at IS NULL", "tenant_id = $1", "conversation_id = $2"} {
		if !strings.Contains(conversationManageGetMembersSQL, want) {
			t.Errorf("members SQL missing %q:\n%s", want, conversationManageGetMembersSQL)
		}
	}
	for _, want := range []string{"member_type = 'human'", "member_type = 'agent'", "LOWER(member_id)", "left_at IS NULL", "notify_muted", "pinned", "$4 <> ''"} {
		if !strings.Contains(conversationManageGetCallerSQL, want) {
			t.Errorf("caller SQL missing %q:\n%s", want, conversationManageGetCallerSQL)
		}
	}
	for _, want := range []string{"agent_room_read_state", "rs.reader = $4", "rs.room = $3", "compacted", "retracted", "unnest(msg.to_agents)", "last_read_at"} {
		if !strings.Contains(conversationManageUnreadSQL, want) {
			t.Errorf("unread SQL missing %q:\n%s", want, conversationManageUnreadSQL)
		}
	}
}

func TestConversationManageGetToolAdvertised(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	var manage *ToolDef
	for i := range srv.tools {
		if srv.tools[i].Name == "conversation_manage" {
			manage = &srv.tools[i]
			break
		}
	}
	if manage == nil {
		t.Fatal("conversation_manage missing from toolset")
	}
	props, _ := manage.InputSchema["properties"].(map[string]any)
	actionProp, _ := props["action"].(map[string]any)
	enumVals, _ := actionProp["enum"].([]string)
	found := false
	for _, v := range enumVals {
		if v == "get" {
			found = true
		}
	}
	if !found {
		t.Fatalf("conversation_manage action enum missing get: %v", enumVals)
	}
	for _, want := range []string{"action=get", "GET /api/v1/conversations/{id}", "my_role", "unread", "conversation not found"} {
		if !strings.Contains(manage.Description, want) {
			t.Errorf("conversation_manage description missing %q", want)
		}
	}
	for _, want := range []string{"action=get", "conversation not found (404)", "members[]"} {
		if !strings.Contains(productManualMarkdown, want) {
			t.Errorf("product manual should document conversation_manage action=get (%q)", want)
		}
	}
}

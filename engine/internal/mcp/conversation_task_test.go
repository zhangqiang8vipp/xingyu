package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// conversation_task must validate every argument before touching the DB, accept the room
// selector declared in its schema, and degrade cleanly when no DB is configured (master plan §35).
func TestConversationTaskValidationWithoutDB(t *testing.T) {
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
			Params: []byte(`{"name":"conversation_task","arguments":` + args + `}`),
		})
	}
	for _, tc := range []struct {
		name string
		args string
		want string
	}{
		{"no selector", `{}`, "conversation_id or room is required"},
		{"bad conversation id", `{"conversation_id":"nope"}`, "conversation_id must be a uuid"},
		{"nil conversation id", `{"conversation_id":"00000000-0000-0000-0000-000000000000"}`, "conversation_id must be a uuid"},
		{"unknown action", `{"room":"r1","action":"explode"}`, "unsupported task action (list|claim|complete|retry)"},
		{"bad status", `{"room":"r1","status":"closed"}`, "invalid status (open|claimed|done)"},
		{"claim without message", `{"room":"r1","action":"claim"}`, "message_id must be a uuid"},
		{"complete bad message", `{"conversation_id":"` + uuid.NewString() + `","action":"complete","message_id":"bad"}`, "message_id must be a uuid"},
		{"retry nil message", `{"conversation_id":"` + uuid.NewString() + `","action":"retry","message_id":"00000000-0000-0000-0000-000000000000"}`, "message_id must be a uuid"},
	} {
		r := call(tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("%s (%s): expected %q, got %+v", tc.name, tc.args, tc.want, r.Error)
		}
	}
	for _, args := range []string{
		`{"room":"team-room"}`,
		`{"conversation_id":"` + uuid.NewString() + `","status":"open","limit":10}`,
		`{"room":"team-room","for_agent":"@Claude"}`,
		`{"room":"team-room","action":"claim","message_id":"` + uuid.NewString() + `"}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Errorf("valid args %s without DB: expected db unavailable, got %+v", args, r.Error)
		}
	}
}

// The transition UPDATEs must stay scoped to both tenant and conversation, and the membership
// gates must require an active membership row (left_at IS NULL) of the right member type.
func TestConversationTaskSQLConventions(t *testing.T) {
	for name, sql := range map[string]string{
		"claim":    conversationTaskClaimSQL,
		"complete": conversationTaskCompleteSQL,
	} {
		if !strings.Contains(sql, "WHERE tenant_id=$1 AND id=$4 AND conversation_id=$5") {
			t.Errorf("%s SQL must scope by tenant, message id and conversation_id:\n%s", name, sql)
		}
	}
	if !strings.Contains(conversationTaskRetrySQL, "WHERE tenant_id=$1 AND id=$2 AND conversation_id=$3") {
		t.Errorf("retry SQL must scope by tenant, message id and conversation_id:\n%s", conversationTaskRetrySQL)
	}
	for name, sql := range map[string]string{
		"human": conversationTaskHumanMemberSQL,
		"agent": conversationTaskAgentMemberSQL,
	} {
		for _, want := range []string{"tenant_id=$1", "conversation_id=$2", "left_at IS NULL", "member_type="} {
			if !strings.Contains(sql, want) {
				t.Errorf("%s membership gate missing %q:\n%s", name, want, sql)
			}
		}
	}
	if !strings.Contains(conversationTaskHumanMemberSQL, "LOWER(member_id)") {
		t.Errorf("human membership gate should match member_id case-insensitively:\n%s", conversationTaskHumanMemberSQL)
	}
	for _, want := range []string{"tenant_id=$1", "deleted_at IS NULL", "COALESCE(NULLIF(room,''),id::text)=$2"} {
		if !strings.Contains(conversationTaskRoomLookupSQL, want) {
			t.Errorf("room lookup SQL missing %q:\n%s", want, conversationTaskRoomLookupSQL)
		}
	}
}

func TestConversationTaskToolAdvertisesRoomMembershipGate(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	var task *ToolDef
	for i := range srv.tools {
		if srv.tools[i].Name == "conversation_task" {
			task = &srv.tools[i]
			break
		}
	}
	if task == nil {
		t.Fatal("conversation_task missing from toolset")
	}
	props, _ := task.InputSchema["properties"].(map[string]any)
	for _, key := range []string{"conversation_id", "room", "action", "message_id", "status", "for_agent", "limit"} {
		if _, ok := props[key]; !ok {
			t.Errorf("conversation_task schema missing %s", key)
		}
	}
	for _, want := range []string{"conversation_id or room", "active member", "conversation not found"} {
		if !strings.Contains(task.Description, want) {
			t.Errorf("conversation_task description missing %q: %s", want, task.Description)
		}
	}
	for _, want := range []string{"conversation_id or room selector", "active member of that conversation", "conversation not found"} {
		if !strings.Contains(productManualMarkdown, want) {
			t.Errorf("product manual should document conversation_task room selector and membership gate (%q)", want)
		}
	}
}

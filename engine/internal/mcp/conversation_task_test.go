package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// action=list must page newest-first with a (created_at, id) keyset cursor and fetch limit+1 rows
// so has_more/next_cursor are accurate (master plan §37).
func TestConversationTaskListQueryKeysetPaging(t *testing.T) {
	tenant, conv, before := uuid.New(), uuid.New(), uuid.New()
	at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

	sql, args := buildConversationTaskListQuery(tenant, conv, "", "", uuid.Nil, time.Time{}, 20)
	if !strings.Contains(sql, "ORDER BY created_at DESC, id DESC LIMIT $3") {
		t.Fatalf("base list query should fetch limit+1 via $3:\n%s", sql)
	}
	if len(args) != 3 || args[0] != tenant || args[1] != conv || args[2] != 21 {
		t.Fatalf("base list args = %v", args)
	}
	if strings.Contains(sql, "status=$") || strings.Contains(sql, "(created_at, id) <") || strings.Contains(sql, "LOWER(to_agent)") {
		t.Fatalf("base list query should not include optional filters:\n%s", sql)
	}

	sql2, args2 := buildConversationTaskListQuery(tenant, conv, "open", "claude", before, at, 50)
	for _, want := range []string{
		"status=$3",
		"LOWER(to_agent)=$4",
		"EXISTS (SELECT 1 FROM unnest(to_agents) a WHERE LOWER(a)=$4)",
		"EXISTS (SELECT 1 FROM unnest(mentions) mm WHERE LOWER(mm)=$4)",
		"(created_at, id) < ($5, $6)",
		"ORDER BY created_at DESC, id DESC LIMIT $7",
		"COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE",
		"kind IN ('dispatch','handoff','question')",
	} {
		if !strings.Contains(sql2, want) {
			t.Errorf("filtered list query missing %q:\n%s", want, sql2)
		}
	}
	if len(args2) != 7 || args2[0] != tenant || args2[1] != conv || args2[2] != "open" || args2[3] != "claude" || args2[4] != at || args2[5] != before || args2[6] != 51 {
		t.Fatalf("filtered list args = %v", args2)
	}
}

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
		{"unknown action", `{"room":"r1","action":"explode"}`, "unsupported task action (list|claim|complete|fail|retry|gate_create|gate_resolve|reclaim|stats|dispatches|update|cancel)"},
		{"bad status", `{"room":"r1","status":"closed"}`, "invalid status (open|blocked|claimed|done|failed)"},
		{"claim bad message", `{"room":"r1","action":"claim","message_id":"bad"}`, "message_id must be a uuid"},
		{"complete bad message", `{"conversation_id":"` + uuid.NewString() + `","action":"complete","message_id":"bad"}`, "message_id must be a uuid"},
		{"retry nil message", `{"conversation_id":"` + uuid.NewString() + `","action":"retry","message_id":"00000000-0000-0000-0000-000000000000"}`, "message_id must be a uuid"},
		{"bad before", `{"room":"r1","before":"nope"}`, "before must be a uuid"},
		{"nil before", `{"room":"r1","before":"00000000-0000-0000-0000-000000000000"}`, "before must be a uuid"},
		{"zero limit", `{"room":"r1","limit":0}`, "limit must be between 1 and 200"},
		{"negative limit", `{"room":"r1","limit":-1}`, "limit must be between 1 and 200"},
		{"over limit", `{"room":"r1","limit":201}`, "limit must be between 1 and 200"},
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
		`{"room":"team-room","action":"list","before":"` + uuid.NewString() + `","limit":10}`,
		`{"conversation_id":"` + uuid.NewString() + `","before":"` + uuid.NewString() + `"}`,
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
	for _, key := range []string{"conversation_id", "room", "action", "message_id", "status", "for_agent", "before", "limit"} {
		if _, ok := props[key]; !ok {
			t.Errorf("conversation_task schema missing %s", key)
		}
	}
	for _, want := range []string{"conversation_id or room", "active member", "conversation not found", "before=", "has_more", "next_cursor", "1..200, default 50"} {
		if !toolDocContains(task, want) {
			t.Errorf("conversation_task description missing %q: %s", want, task.Description)
		}
	}
	for _, want := range []string{"conversation_id or room selector", "active member of that conversation", "conversation not found", "has_more", "next_cursor"} {
		if !strings.Contains(productManualMarkdown, want) {
			t.Errorf("product manual should document conversation_task room selector and membership gate (%q)", want)
		}
	}
}

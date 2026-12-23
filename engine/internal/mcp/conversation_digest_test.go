package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestNormalizeConversationDigestTitle(t *testing.T) {
	cases := []struct {
		name, convTitle, title, want string
	}{
		{"fallback to conversation title", "周会", "", "周会 · 会话沉淀"},
		{"default when both empty", "", "   ", "会话沉淀"},
		{"explicit title trims and suffixes", "周会", "  发布复盘  ", "发布复盘 · 会话沉淀"},
		{"existing 沉淀 unchanged", "周会", "Q4 沉淀", "Q4 沉淀"},
		{"existing 纪要 unchanged", "", "评审纪要", "评审纪要"},
		{"conversation title already suffix", "周会 · 会话沉淀", "", "周会 · 会话沉淀"},
	}
	for _, tc := range cases {
		if got := normalizeConversationDigestTitle(tc.convTitle, tc.title); got != tc.want {
			t.Fatalf("%s: normalizeConversationDigestTitle(%q, %q) = %q, want %q", tc.name, tc.convTitle, tc.title, got, tc.want)
		}
	}
}

func TestRenderConversationDigestMarkdown(t *testing.T) {
	base := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	id1, id2, id3, id4 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	target := ConversationDigestTarget{ID: uuid.New(), Kind: "group", Room: "room-1", Title: "周会"}
	messages := []digestMessage{
		{ID: id1, Kind: "chat", From: "claude", Body: "hello\nworld", At: base, References: []string{"doc:1"}, Sources: []string{"https://example.com"}, Broadcast: true},
		{ID: id2, Kind: "decision", From: "claude", To: "codex", Body: " ship it ", At: base.Add(time.Minute)},
		{ID: id3, Kind: "result", From: "codex", ToAgents: []string{"a", "b"}, Body: strings.Repeat("x", 700), At: base.Add(2 * time.Minute)},
		{ID: id4, Kind: "review", From: "claude", ToAgents: []string{"solo"}, Body: "looks good", At: base.Add(3 * time.Minute)},
	}
	md, highlights := renderConversationDigestMarkdown(target, messages, "周会 · 会话沉淀")
	if highlights != 3 {
		t.Fatalf("highlights = %d, want 3", highlights)
	}
	for _, want := range []string{
		"# 周会 · 会话沉淀",
		"消息 4 条",
		"房间 `room-1`",
		"## 决策与结果",
		"## 对话时间线",
		"→ 全体（chat）claude：hello\n  world · 引用：doc:1 · 来源：https://example.com",
		"→ codex（decision）claude：ship it",
		"→ a,b（result）codex：" + strings.Repeat("x", 700),
		"→ solo（review）claude：looks good",
		"`" + id1.String()[:8] + "`",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("digest markdown missing %q:\n%s", want, md)
		}
	}
	// Highlights section must list the three decision/result/review rows before the timeline.
	hi := strings.Index(md, "## 决策与结果")
	tl := strings.Index(md, "## 对话时间线")
	if hi < 0 || tl < 0 || hi >= tl {
		t.Fatalf("highlights section must precede timeline (hi=%d tl=%d)", hi, tl)
	}
	if strings.Count(md[hi:tl], "\n- **") != 3 {
		t.Fatalf("highlights section should contain 3 rows:\n%s", md[hi:tl])
	}
}

func TestDigestRecipientLabel(t *testing.T) {
	cases := []struct {
		m    digestMessage
		want string
	}{
		{digestMessage{Broadcast: true}, "全体"},
		{digestMessage{ToAgents: []string{"a", "b"}}, "a,b"},
		{digestMessage{To: "codex", ToAgents: []string{"a"}}, "codex"},
		{digestMessage{ToAgents: []string{"solo"}}, "solo"},
		{digestMessage{}, "会话"},
	}
	for _, tc := range cases {
		if got := digestRecipientLabel(tc.m); got != tc.want {
			t.Fatalf("digestRecipientLabel(%+v) = %q, want %q", tc.m, got, tc.want)
		}
	}
}

func TestConversationDigestSQLConventions(t *testing.T) {
	for _, want := range []string{"agent_room_messages", "tenant_id = $1", "conversation_id = $2", "ORDER BY created_at DESC, id DESC", "LIMIT 500", "metadata->'references'", "metadata->'sources'"} {
		if !strings.Contains(conversationDigestMessagesSQL, want) {
			t.Fatalf("conversationDigestMessagesSQL missing %q", want)
		}
	}
	for _, want := range []string{"documents", "legacy_source_system = 'xingyu-conversation'", "legacy_source_id = $2", "tenant_id = $1"} {
		if !strings.Contains(conversationDigestExistingSQL, want) {
			t.Fatalf("conversationDigestExistingSQL missing %q", want)
		}
	}
}

func TestConversationManageDigestValidationWithoutDB(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer", "publisher", "admin"},
		Scopes:       map[string]bool{"knowledge:read": true},
	}
	call := func(args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"conversation_manage","arguments":` + args + `}`),
		})
	}
	conv := uuid.NewString()
	bad := []struct{ args, want string }{
		{`{"action":"digest"}`, "conversation_id or room is required"},
		{`{"action":"digest","room":"   "}`, "conversation_id or room is required"},
		{`{"action":"digest","conversation_id":"not-a-uuid"}`, "conversation_id must be a uuid"},
		{`{"action":"digest","conversation_id":"` + conv + `","space_id":"nope"}`, "space_id must be a uuid"},
	}
	for _, tc := range bad {
		if r := call(tc.args); r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Fatalf("expected %q for %s, got %+v", tc.want, tc.args, r.Error)
		}
	}
	ok := []string{
		`{"action":"digest","conversation_id":"` + conv + `"}`,
		`{"action":"digest","room":"room-1","space_id":"` + uuid.NewString() + `","title":"周会沉淀"}`,
		`{"action":"digest","conversation_id":"` + conv + `","from_agent":"@Claude","space_id":"` + uuid.NewString() + `"}`,
	}
	for _, args := range ok {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Fatalf("expected db unavailable for %s, got %+v", args, r.Error)
		}
	}
}

func TestConversationDigestToolAdvertised(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{ToolProfiles: []string{"reader", "writer", "publisher", "admin"}}
	resp := srv.Dispatch(WithToolset(context.Background(), "rooms"), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/list"})
	tools := resp.Result.(map[string]any)["tools"].([]ToolDef)
	var manage *ToolDef
	for i := range tools {
		if tools[i].Name == "conversation_manage" {
			manage = &tools[i]
		}
	}
	if manage == nil {
		t.Fatal("conversation_manage missing from rooms toolset")
	}
	foundAction := false
	props, _ := manage.InputSchema["properties"].(map[string]any)
	if ap, ok := props["action"].(map[string]any); ok {
		for _, v := range ap["enum"].([]string) {
			if v == "digest" {
				foundAction = true
			}
		}
	}
	if !foundAction {
		t.Fatal("conversation_manage action enum missing digest")
	}
	if _, ok := props["space_id"]; !ok {
		t.Fatal("conversation_manage schema missing space_id")
	}
	for _, want := range []string{"action=digest", "POST /api/v1/conversations/{id}/digest", "legacy_source_system=xingyu-conversation", "conversation not found", "500", "redaction_findings", "space_id"} {
		if !strings.Contains(manage.Description, want) {
			t.Fatalf("conversation_manage description missing %q", want)
		}
	}
	for _, want := range []string{"action=digest", "xingyu-conversation", "POST /conversations/{id}/digest"} {
		if !strings.Contains(productManualMarkdown, want) {
			t.Fatalf("product manual missing %q", want)
		}
	}
}

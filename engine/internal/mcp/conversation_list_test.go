package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestParseConversationListArgs(t *testing.T) {
	const projID = "11111111-1111-4111-8111-111111111111"
	in, err := parseConversationListArgs(json.RawMessage(`{"for_agent":"  @Claude ","kind":" GROUP ","project_id":" ` + projID + ` ","q":" 周报 ","pinned":true,"limit":100}`))
	if err != nil {
		t.Fatalf("valid args: %v", err)
	}
	if in.ForAgent != "claude" || in.Kind != "group" || in.ProjectID != projID || in.Query != "周报" {
		t.Fatalf("normalization unexpected: %+v", in)
	}
	if in.Pinned != "true" || in.Limit != 100 {
		t.Fatalf("pinned/limit unexpected: %+v", in)
	}
	for _, raw := range []string{`{"limit":0}`, `{"limit":-1}`, `{"limit":101}`, `{"limit":500}`} {
		_, err := parseConversationListArgs(json.RawMessage(raw))
		var derr *domain.AppError
		if err == nil || !errors.As(err, &derr) || derr.HTTPStatus != 400 || derr.Message != "limit must be between 1 and 100" {
			t.Fatalf("%s: err = %v, want 400 limit must be between 1 and 100", raw, err)
		}
	}

	if in, err = parseConversationListArgs(json.RawMessage(`{"pinned":false}`)); err != nil || in.Pinned != "false" || in.Limit != 30 {
		t.Fatalf("bool pinned false / default limit: %+v %v", in, err)
	}
	if in, err = parseConversationListArgs(json.RawMessage(`{"pinned":"1","limit":5}`)); err != nil || in.Pinned != "1" || in.Limit != 5 {
		t.Fatalf("string pinned 1: %+v %v", in, err)
	}

	bad := []struct {
		raw  string
		want string
		code string
	}{
		{`{"kind":"channel"}`, "kind must be dm, group, or room", domain.ErrBadRequest},
		{`{"pinned":"yes"}`, "pinned must be true or false", domain.ErrBadRequest},
		{`{"pinned":1}`, "pinned must be true or false", domain.ErrBadRequest},
		{`{"cursor":"not-a-cursor"}`, "invalid cursor", domain.ErrBadRequest},
		{`{"cursor":"` + strings.Repeat("A", conversationListCursorMaxBytes+1) + `"}`, "invalid cursor", domain.ErrBadRequest},
		{`{"project_id":"p1"}`, "project_id must be a uuid", domain.ErrBadRequest},
		{`{"project_id":"00000000-0000-0000-0000-000000000000"}`, "project_id must be a uuid", domain.ErrBadRequest},
		{`{"limit":"many"}`, "invalid arguments", domain.ErrBadRequest},
	}
	for _, tc := range bad {
		_, err := parseConversationListArgs(json.RawMessage(tc.raw))
		var derr *domain.AppError
		if err == nil || !errors.As(err, &derr) || derr.Code != tc.code || !strings.Contains(derr.Message, tc.want) {
			t.Fatalf("%s: got %v, want %s", tc.raw, err, tc.want)
		}
	}
}

// The conversation_list tool description and product manual document the strict project_id
// and cursor contract added alongside the input bounds.
func TestConversationListDocsMentionBounds(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	ctx := WithToolset(context.Background(), "all")
	pc := &domain.PrincipalContext{ToolProfiles: []string{"reader"}}
	resp := srv.Dispatch(ctx, pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/list"})
	tools, _ := resp.Result.(map[string]any)["tools"].([]ToolDef)
	for _, tool := range tools {
		if tool.Name != "conversation_list" {
			continue
		}
		if !strings.Contains(tool.Description, "project_id (uuid; invalid or zero is rejected with 400)") ||
			!strings.Contains(tool.Description, "cursor at most 256 bytes; longer or malformed is 400 invalid cursor") {
			t.Fatalf("conversation_list description missing bounds: %s", tool.Description)
		}
		if !strings.Contains(productManualMarkdown, "`project_id` (uuid; invalid or zero is rejected with 400)") ||
			!strings.Contains(productManualMarkdown, "cursor at most 256 bytes; longer or malformed is 400 invalid cursor") {
			t.Fatal("product manual missing conversation_list project_id/cursor bounds")
		}
		return
	}
	t.Fatal("conversation_list tool not found")
}

func TestConversationListCursorRoundTrip(t *testing.T) {
	id := uuid.New()
	at := time.Date(2026, 12, 23, 10, 11, 12, 123456789, time.UTC)

	for _, pinned := range []bool{false, true} {
		cur := encodeConversationListCursor(pinned, at, id)
		gotPinned, gotAt, gotID, ok := decodeConversationListCursor(cur)
		if !ok || gotPinned != pinned || !gotAt.Equal(at) || gotID != id {
			t.Fatalf("roundtrip pinned=%v: got (%v, %v, %v, %v)", pinned, gotPinned, gotAt, gotID, ok)
		}
	}

	// Legacy v1 cursor ("<RFC3339Nano>|<uuid>", unpinned) stays accepted like REST.
	legacy := base64.RawURLEncoding.EncodeToString([]byte(at.Format(time.RFC3339Nano) + "|" + id.String()))
	if pinned, gotAt, gotID, ok := decodeConversationListCursor(legacy); !ok || pinned || !gotAt.Equal(at) || gotID != id {
		t.Fatalf("legacy cursor rejected: %v %v %v %v", pinned, gotAt, gotID, ok)
	}

	for _, raw := range []string{
		"not-base64!!",
		strings.Repeat("A", conversationListCursorMaxBytes+1),
		base64.RawURLEncoding.EncodeToString([]byte("v2|2|" + at.Format(time.RFC3339Nano) + "|" + id.String())),
		base64.RawURLEncoding.EncodeToString([]byte("v2|1|nope|" + id.String())),
		base64.RawURLEncoding.EncodeToString([]byte("v2|1|" + at.Format(time.RFC3339Nano) + "|not-uuid")),
		base64.RawURLEncoding.EncodeToString([]byte("v2|1|missing-id")),
	} {
		if _, _, _, ok := decodeConversationListCursor(raw); ok {
			t.Fatalf("invalid cursor accepted: %q", raw)
		}
	}
}

func TestBuildConversationListQuery(t *testing.T) {
	tenant := uuid.New()
	user := uuid.New()

	q, args := buildConversationListQuery(tenant, user, conversationListInput{Limit: 10, Kind: "group"})
	if args[0] != tenant || args[1] != "human" || args[2] != user.String() || args[3] != "group" {
		t.Fatalf("human args unexpected: %#v", args)
	}
	if args[7] != "user:"+user.String() {
		t.Fatalf("human reader key = %v", args[7])
	}
	if len(args) != 9 || args[8] != 11 {
		t.Fatalf("limit+1 arg unexpected: %#v", args)
	}
	for _, want := range []string{"mem.member_type = $2", "LOWER(mem.member_id) = LOWER($3)", "rs.reader = $8", "ORDER BY mem.pinned DESC, c.updated_at DESC, c.id DESC", "LIMIT $9"} {
		if !strings.Contains(q, want) {
			t.Fatalf("query missing %q:\n%s", want, q)
		}
	}

	at := time.Date(2026, 12, 23, 9, 0, 0, 42, time.UTC)
	cur := encodeConversationListCursor(true, at, uuid.New())
	q, args = buildConversationListQuery(tenant, user, conversationListInput{Limit: 20, Pinned: "true", Cursor: cur})
	if len(args) != 12 {
		t.Fatalf("cursor args len = %d: %#v", len(args), args)
	}
	if args[8] != true || args[9] != at || args[11] != 21 {
		t.Fatalf("cursor args unexpected: %#v", args)
	}
	if !strings.Contains(q, "(mem.pinned, c.updated_at, c.id) < ($9, $10, $11)") || !strings.Contains(q, "LIMIT $12") {
		t.Fatalf("cursor placeholders unexpected:\n%s", q)
	}

	q, args = buildConversationListQuery(tenant, user, conversationListInput{ForAgent: "claude", Limit: 5})
	if args[1] != "agent" || args[2] != "claude" || args[7] != "agent:claude" {
		t.Fatalf("agent args unexpected: %#v", args)
	}
	if !strings.Contains(q, "LOWER(mem.member_id) = LOWER($3)") {
		t.Fatalf("agent query missing member filter:\n%s", q)
	}
	if !strings.Contains(q, "LOWER(msg.to_agent) = LOWER($3)") || !strings.Contains(q, "unnest(msg.to_agents)") {
		t.Fatalf("agent unread should only count messages addressed to the agent or broadcasts:\n%s", q)
	}
	// The addressing filter must land inside the unread subquery (before WHERE %s), not in the outer WHERE.
	unreadIdx := strings.Index(q, "SELECT COUNT(*) FROM agent_room_messages msg")
	whereIdx := strings.Index(q, "FROM agent_conversations c")
	if addrIdx := strings.Index(q, "LOWER(msg.to_agent) = LOWER($3)"); addrIdx < unreadIdx || addrIdx > whereIdx {
		t.Fatalf("agent addressing filter misplaced (addr=%d unread=%d where=%d):\n%s", addrIdx, unreadIdx, whereIdx, q)
	}
	if hq, _ := buildConversationListQuery(tenant, user, conversationListInput{Limit: 5}); strings.Contains(hq, "msg.to_agent") {
		t.Fatalf("human query must keep REST unread semantics without addressing filter:\n%s", hq)
	}
	if hq, _ := buildConversationListQuery(tenant, user, conversationListInput{Limit: 5}); !strings.Contains(hq, "WHERE c.tenant_id = $1 AND c.deleted_at IS NULL\n\t\tAND ($4 = ''") {
		t.Fatalf("human outer WHERE malformed:\n%s", hq)
	}
	if hq, _ := buildConversationListQuery(tenant, user, conversationListInput{Limit: 5}); strings.Contains(hq, "msg.to_agent") {
		t.Fatalf("human query must keep REST unread semantics without addressing filter:\n%s", hq)
	}
}

func TestBuildConversationListQueryParityFields(t *testing.T) {
	tenant := uuid.New()
	user := uuid.New()
	q, _ := buildConversationListQuery(tenant, user, conversationListInput{Limit: 5})
	// SELECT column list must stay ordered the same way handleConversationList scans it:
	// base 14 cols followed by the REST parity cols, with member_count last before FROM.
	for _, want := range []string{
		"mem.pinned, COALESCE(NULLIF(mem.role, ''), 'member'),\n\t\t       c.created_at,",
		"COALESCE((c.metadata->>'archived')::boolean, FALSE)",
		"COALESCE((c.metadata->>'auto_digest')::boolean, FALSE)",
		"COALESCE(c.metadata->>'announcement', '')",
		"COALESCE(c.metadata->>'description', '')",
		"COALESCE(c.metadata->>'avatar_url', '')",
		"COALESCE((c.metadata->>'muted_all')::boolean, FALSE)",
		"COALESCE(c.metadata->>'muted_all_until', '')",
		"COALESCE((c.metadata->>'slow_mode_seconds')::int, 0)",
		"COALESCE(c.metadata->>'pinned_message_id', '')",
		"COALESCE(c.metadata->>'pinned_by', '')",
		"COALESCE(c.metadata->>'pinned_at', '')",
		"COALESCE(pm.body, ''), COALESCE(pm.from_agent, '')",
		"mem.member_id, COALESCE(mem.notify_muted, FALSE), mem.pinned_at",
		"SELECT COUNT(*) FROM agent_conversation_members mm",
		"id::text = COALESCE(c.metadata->>'pinned_message_id', '')",
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("parity query missing %q:\n%s", want, q)
		}
	}
	// The pinned-message lateral join must be bound before the outer WHERE, not inside the unread subquery.
	pmIdx := strings.Index(q, "SELECT body, from_agent FROM agent_room_messages")
	whereIdx := strings.Index(q, "\n\t\tWHERE c.tenant_id = $1")
	if pmIdx < 0 || whereIdx < 0 || pmIdx > whereIdx {
		t.Fatalf("pinned-message lateral join misplaced (pm=%d where=%d):\n%s", pmIdx, whereIdx, q)
	}
	// Adding parity columns must not shift bound parameter positions.
	_, args := buildConversationListQuery(tenant, user, conversationListInput{Limit: 10, ForAgent: "claude"})
	if len(args) != 9 || args[7] != "agent:claude" || args[8] != 11 {
		t.Fatalf("args shifted by parity fields: %#v", args)
	}
}

func TestConversationListValidationWithoutDB(t *testing.T) {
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
			Params: []byte(`{"name":"conversation_list","arguments":` + args + `}`),
		})
	}
	for _, tc := range []struct {
		args string
		want string
	}{
		{`{"kind":"channel"}`, "kind must be dm, group, or room"},
		{`{"pinned":"maybe"}`, "pinned must be true or false"},
		{`{"cursor":"bogus"}`, "invalid cursor"},
	} {
		if r := call(tc.args); r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Fatalf("%s: expected %q, got %+v", tc.args, tc.want, r.Error)
		}
	}
	if r := call(`{}`); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
		t.Fatalf("valid args without DB: expected db unavailable, got %+v", r.Error)
	}
	if r := call(`{"for_agent":"@claude","kind":"group","pinned":true,"limit":10}`); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
		t.Fatalf("agent args without DB: expected db unavailable, got %+v", r.Error)
	}
}

func TestConversationListToolAdvertisesFilters(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{ToolProfiles: []string{"reader", "writer"}}
	resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/list"})
	tools := resp.Result.(map[string]any)["tools"].([]ToolDef)
	var list *ToolDef
	var read *ToolDef
	for i := range tools {
		switch tools[i].Name {
		case "conversation_list":
			list = &tools[i]
		case "room_read":
			read = &tools[i]
		}
	}
	if list == nil {
		t.Fatal("conversation_list missing from core toolset")
	}
	props, _ := list.InputSchema["properties"].(map[string]any)
	for _, key := range []string{"for_agent", "kind", "project_id", "q", "pinned", "cursor", "limit"} {
		if _, ok := props[key]; !ok {
			t.Fatalf("conversation_list schema missing %s", key)
		}
	}
	for _, want := range []string{"next_cursor", "for_agent", "unread", "archived", "announcement", "notify_muted", "member_count", "conversation_manage(action=get)"} {
		if !strings.Contains(list.Description, want) {
			t.Fatalf("conversation_list description missing %q: %s", want, list.Description)
		}
	}
	if !strings.Contains(productManualMarkdown, "conversation_list") || !strings.Contains(productManualMarkdown, "next_cursor") {
		t.Fatal("product manual should document conversation_list filters and cursor")
	}
	if !strings.Contains(productManualMarkdown, "REST list parity fields") {
		t.Fatal("product manual should document conversation_list REST parity fields")
	}
	if read == nil {
		t.Fatal("room_read missing from core toolset")
	}
	readProps, _ := read.InputSchema["properties"].(map[string]any)
	if _, ok := readProps["mention"]; !ok {
		t.Fatal("room_read schema missing mention")
	}
	if !strings.Contains(read.Description, "mention=me") {
		t.Fatalf("room_read description should document mention=me: %q", read.Description)
	}
}

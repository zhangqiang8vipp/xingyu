package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
)

func TestNotificationManageToolAdvertisedInRoomsToolset(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{ToolProfiles: []string{"reader", "writer", "publisher", "admin"}}

	// Stays opt-in: not part of the 11 default core tools.
	def := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/list"})
	coreTools := def.Result.(map[string]any)["tools"].([]ToolDef)
	if len(coreTools) != 11 {
		t.Fatalf("expected 11 default core tools, got %d", len(coreTools))
	}
	for _, td := range coreTools {
		if td.Name == "notification_manage" {
			t.Fatal("notification_manage must stay opt-in (?toolset=rooms), not in core")
		}
	}

	resp := srv.Dispatch(WithToolset(context.Background(), "rooms"), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("2"), Method: "tools/list"})
	tools := resp.Result.(map[string]any)["tools"].([]ToolDef)
	var tool *ToolDef
	for i := range tools {
		if tools[i].Name == "notification_manage" {
			tool = &tools[i]
		}
	}
	if tool == nil {
		t.Fatal("notification_manage missing from rooms toolset")
	}
	if tool.Profile != "writer" || tool.Toolset != "rooms" {
		t.Fatalf("unexpected tool meta: %+v", tool)
	}
	if !strings.Contains(strings.ToLower(tool.Description), "use ") {
		t.Fatal("notification_manage description should explain when to use it")
	}
	if ro, _ := tool.Annotations["readOnlyHint"].(bool); ro {
		t.Fatal("notification_manage mutates read state and must not be readOnlyHint")
	}
	props, _ := tool.InputSchema["properties"].(map[string]any)
	actionProp, _ := props["action"].(map[string]any)
	enumVals, _ := actionProp["enum"].([]string)
	if strings.Join(enumVals, ",") != "list,unread_count,mark_read,mark_all_read" {
		t.Fatalf("notification_manage action enum = %v", actionProp["enum"])
	}
	req, _ := tool.InputSchema["required"].([]string)
	if len(req) != 1 || req[0] != "action" {
		t.Fatalf("notification_manage required should be [action], got %v", req)
	}

	// Reader-only principal must not see the writer tool.
	reader := &domain.PrincipalContext{ToolProfiles: []string{"reader"}}
	rd := srv.Dispatch(WithToolset(context.Background(), "rooms"), reader, RPCRequest{JSONRPC: "2.0", ID: []byte("3"), Method: "tools/list"})
	for _, td := range rd.Result.(map[string]any)["tools"].([]ToolDef) {
		if td.Name == "notification_manage" {
			t.Fatal("reader principal should not see notification_manage")
		}
	}
}

func TestNotificationManageValidationWithoutDB(t *testing.T) {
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
			Params: []byte(`{"name":"notification_manage","arguments":` + args + `}`),
		})
	}
	if r := call(`{}`); r.Error == nil || !strings.Contains(r.Error.Message, "action must be list, unread_count, mark_read or mark_all_read") {
		t.Fatalf("expected action validation error, got %+v", r.Error)
	}
	if r := call(`{"action":"delete"}`); r.Error == nil || !strings.Contains(r.Error.Message, "action must be") {
		t.Fatalf("expected action validation error for delete, got %+v", r.Error)
	}
	if r := call(`{"action":"list","cursor":"not-a-cursor"}`); r.Error == nil || !strings.Contains(r.Error.Message, "invalid cursor") {
		t.Fatalf("expected invalid cursor error, got %+v", r.Error)
	}
	for _, args := range []string{
		`{"action":"list","limit":0}`,
		`{"action":"list","limit":-1}`,
		`{"action":"list","limit":201}`,
		`{"action":"list","limit":500}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, "limit must be between 1 and 200") {
			t.Fatalf("expected limit validation error for %s, got %+v", args, r.Error)
		}
	}
	for _, args := range []string{
		`{"action":"mark_read"}`,
		`{"action":"mark_read","notification_id":"nope"}`,
		`{"action":"mark_read","notification_id":"` + uuid.Nil.String() + `"}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, "notification_id must be a uuid") {
			t.Fatalf("expected notification_id validation error for %s, got %+v", args, r.Error)
		}
	}
	for _, args := range []string{
		`{"action":"list"}`,
		`{"action":"list","unread_only":true,"limit":5}`,
		`{"action":"unread_count"}`,
		`{"action":"unread_count","unread_only":true}`,
		`{"action":"mark_read","notification_id":"` + uuid.NewString() + `"}`,
		`{"action":"mark_all_read"}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Fatalf("expected db unavailable for %s, got %+v", args, r.Error)
		}
	}
}

func TestNotificationListResultShape(t *testing.T) {
	t1 := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)
	raw, _ := json.Marshal(notificationListResult(&events.NotificationPage{Notifications: nil}))
	empty := string(raw)
	if !strings.Contains(empty, `"notifications":[]`) || !strings.Contains(empty, `"has_more":false`) || !strings.Contains(empty, `"next_cursor":""`) || !strings.Contains(empty, `"unread_count":0`) {
		t.Fatalf("unexpected empty page JSON: %s", empty)
	}

	n1 := events.Notification{ID: uuid.New(), EventType: "conversation.mention", Title: "a", Body: "x", ResourceType: "conversation", CreatedAt: t1}
	n2 := events.Notification{ID: uuid.New(), EventType: "conversation.mention", Title: "b", Body: "y", ResourceType: "conversation", CreatedAt: t2}
	res := notificationListResult(&events.NotificationPage{Notifications: []events.Notification{n1, n2}, UnreadCount: 4, HasMore: true})
	if res["unread_count"].(int64) != 4 || res["has_more"].(bool) != true {
		t.Fatalf("unexpected page fields: %+v", res)
	}
	cursor, _ := res["next_cursor"].(string)
	at, id, ok := events.DecodeNotificationCursor(cursor)
	if !ok || !at.Equal(t2) || id != n2.ID {
		t.Fatalf("next_cursor %q did not decode to last item: at=%v id=%v ok=%v", cursor, at, id, ok)
	}

	// No more pages -> no cursor.
	res = notificationListResult(&events.NotificationPage{Notifications: []events.Notification{n1}, UnreadCount: 1, HasMore: false})
	if res["next_cursor"].(string) != "" {
		t.Fatalf("next_cursor must be empty when has_more=false, got %q", res["next_cursor"])
	}
}

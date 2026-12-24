package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// validateRoomKeyLength bounds room keys to 128 bytes after trimming (ASCII and multibyte).
func TestValidateRoomKeyLength(t *testing.T) {
	for _, ok := range []string{"", "   ", "demo", strings.Repeat("a", mcpRoomArgMaxBytes), "  " + strings.Repeat("a", mcpRoomArgMaxBytes) + "  "} {
		if err := validateRoomKeyLength(ok); err != nil {
			t.Errorf("validateRoomKeyLength(len=%d): unexpected err=%v", len(ok), err)
		}
	}
	for _, over := range []string{
		strings.Repeat("a", mcpRoomArgMaxBytes+1),
		"  " + strings.Repeat("a", mcpRoomArgMaxBytes+1) + "  ",
		strings.Repeat("房", 43), // 129 bytes
	} {
		err := validateRoomKeyLength(over)
		appErr, isApp := err.(*domain.AppError)
		if !isApp || appErr.HTTPStatus != 400 || appErr.Message != "room must be at most 128 bytes" {
			t.Errorf("validateRoomKeyLength overlong (len=%d): err=%#v, want 400 room must be at most 128 bytes", len(over), err)
		}
	}
}

// validateMCPRoomArg only bounds a top-level string "room" argument; other JSON shapes are left
// to each tool's own argument decoding.
func TestValidateMCPRoomArg(t *testing.T) {
	okCases := []string{
		``, `{}`, `null`, `{"room":null}`, `{"room":""}`, `{"room":"  "}`, `{"room":123}`, `{"room":["x"]}`,
		`not-json`, `{"room":"` + strings.Repeat("a", mcpRoomArgMaxBytes) + `"}`,
		`{"room":"  ` + strings.Repeat("a", mcpRoomArgMaxBytes) + `  "}`,
	}
	for _, args := range okCases {
		if err := validateMCPRoomArg(json.RawMessage(args)); err != nil {
			t.Errorf("validateMCPRoomArg(%s): unexpected err=%v", args, err)
		}
	}
	overCases := []string{
		`{"room":"` + strings.Repeat("a", 129) + `","body":"hi"}`,
		`{"room":"  ` + strings.Repeat("a", 129) + `  "}`,
		`{"room":"` + strings.Repeat("房", 43) + `"}`,
	}
	for _, args := range overCases {
		err := validateMCPRoomArg(json.RawMessage(args))
		if err == nil || !strings.Contains(err.Error(), "room must be at most 128 bytes") {
			t.Errorf("validateMCPRoomArg(%s): err=%v, want room must be at most 128 bytes", args, err)
		}
	}
}

// Every room-taking MCP tool rejects an overlong room argument with 400 before dispatch reaches
// the handler (nil-service server: only the shared pre-dispatch guard can produce this error).
func TestRoomToolsRejectOverlongRoomBeforeDispatch(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer", "publisher", "admin"},
		Scopes:       map[string]bool{"knowledge:read": true, "knowledge:write": true},
	}
	call := func(tool, args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"` + tool + `","arguments":` + args + `}`),
		})
	}
	over := strings.Repeat("a", mcpRoomArgMaxBytes+1)
	cases := []struct {
		tool string
		args string
	}{
		{"room_read", `{"room":"` + over + `"}`},
		{"room_post", `{"room":"` + over + `","body":"hi"}`},
		{"room_lease", `{"room":"` + over + `","resource_key":"k","agent_name":"claude"}`},
		{"room_rewind", `{"room":"` + over + `","action":"restore","batch_id":"rw-1"}`},
		{"conversation_read", `{"room":"` + over + `"}`},
		{"conversation_send", `{"room":"` + over + `","body":"hi"}`},
		{"conversation_manage", `{"action":"get","room":"` + over + `"}`},
		{"conversation_manage", `{"action":"create","kind":"room","room":"` + over + `"}`},
		{"conversation_task", `{"room":"` + over + `","action":"list"}`},
		{"conversation_search", `{"room":"` + over + `","q":"x"}`},
		{"agent_bootstrap_get", `{"room":"` + over + `"}`},
	}
	for _, tc := range cases {
		r := call(tc.tool, tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "room must be at most 128 bytes") {
			t.Errorf("%s with overlong room: got %+v, want error containing room must be at most 128 bytes", tc.tool, r.Error)
		}
	}
	// The 128-byte boundary still reaches each handler: room_post reports its own missing body,
	// room_read returns the empty page from a nil-pool server.
	exact := strings.Repeat("a", mcpRoomArgMaxBytes)
	if r := call("room_post", `{"room":"`+exact+`"}`); r.Error == nil || !strings.Contains(r.Error.Message, "body is required") {
		t.Errorf("room_post at 128-byte room: got %+v, want body is required", r.Error)
	}
	if r := call("room_read", `{"room":"`+exact+`"}`); r.Error != nil || r.Result == nil {
		t.Errorf("room_read at 128-byte room: got %+v, want empty page", r)
	}
}

// The xingyu://bootstrap/current resource shares bootstrapBundle's room bound.
func TestBootstrapResourceRejectsOverlongRoom(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}, Scopes: map[string]bool{"knowledge:read": true}}
	over := strings.Repeat("a", mcpRoomArgMaxBytes+1)
	resp := srv.Dispatch(context.Background(), pc, RPCRequest{
		JSONRPC: "2.0", ID: []byte("1"), Method: "resources/read",
		Params: []byte(`{"uri":"xingyu://bootstrap/current?room=` + over + `&agent=claude"}`),
	})
	if resp.Error == nil || !strings.Contains(resp.Error.Message, "room must be at most 128 bytes") {
		t.Errorf("bootstrap resource overlong room: got %+v, want room must be at most 128 bytes", resp.Error)
	}
}

// room_read's tool description and the product manual both state the 128-byte room key cap.
func TestRoomArgBoundDocumented(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}, Scopes: map[string]bool{"knowledge:read": true}}
	ctx := WithToolset(context.Background(), "all")
	resp := srv.Dispatch(ctx, pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/list"})
	res, _ := resp.Result.(map[string]any)
	tools, _ := res["tools"].([]ToolDef)
	var roomRead *ToolDef
	for i := range tools {
		if tools[i].Name == "room_read" {
			roomRead = &tools[i]
		}
	}
	if roomRead == nil {
		t.Fatal("room_read missing from toolset all")
	}
	if !strings.Contains(roomRead.Description, "room must be at most 128 bytes") {
		t.Errorf("room_read description missing room cap: %q", roomRead.Description)
	}
	if !strings.Contains(productManualMarkdown, "room must be at most 128 bytes") {
		t.Error("product manual missing room cap")
	}
}

// Room-key validation inside the MCP methods shared with REST and the relay room list guard
// direct (non-tools/call) entry points before any DB or state access.
func TestRoomMethodsRejectOverlongRoom(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ActorType: "user", ToolProfiles: []string{"reader", "writer"}, Scopes: map[string]bool{"knowledge:read": true, "knowledge:write": true}}
	over := strings.Repeat("a", mcpRoomArgMaxBytes+1)
	ctx := context.Background()
	check := func(name string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "room must be at most 128 bytes") {
			t.Errorf("%s: err=%v, want room must be at most 128 bytes", name, err)
		}
	}
	_, err := srv.RecordRoomPresence(ctx, pc, over, "online")
	check("RecordRoomPresence", err)
	_, err = srv.RoomPeople(ctx, pc, over)
	check("RoomPeople", err)
	_, err = srv.InviteRoomMember(ctx, pc, over, "a@example.com", "editor")
	check("InviteRoomMember", err)
	_, err = srv.DeleteRoom(ctx, pc, over, false, "")
	check("DeleteRoom", err)
	_, err = srv.HandleWarRoomStreamPost(ctx, pc, json.RawMessage(`{"room":"`+over+`","agent":"claude","phase":"working"}`))
	check("HandleWarRoomStreamPost", err)
	if _, err := normalizeRelayRooms([]string{"ok", over}); err == nil || !strings.Contains(err.Error(), "room must be at most 128 bytes") {
		t.Errorf("normalizeRelayRooms overlong: err=%v", err)
	}
	if rooms, err := normalizeRelayRooms([]string{" ok ", "  ", "demo"}); err != nil || len(rooms) != 2 || rooms[0] != "ok" || rooms[1] != "demo" {
		t.Errorf("normalizeRelayRooms valid: rooms=%v err=%v", rooms, err)
	}
}

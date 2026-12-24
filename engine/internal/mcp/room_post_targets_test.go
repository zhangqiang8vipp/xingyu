package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// room_post (and conversation_send, which forwards to it) validates its optional to_human and
// target_node arguments before any DB access: values with whitespace/control characters or
// beyond the byte bounds are rejected with 400, while well-formed values pass validation and
// stop at the nil-pool "db unavailable" guard.
func TestRoomPostToHumanAndTargetNodeValidation(t *testing.T) {
	const toHumanMsg = "to_human must be a human handle or email of at most 254 bytes without whitespace or control characters"
	const targetNodeMsg = "target_node must be a node id of at most 128 bytes without whitespace or control characters"
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)

	bad := []struct {
		name string
		args string
		want string
	}{
		{"to_human whitespace", `{"room":"r1","body":"hi","to_human":"a b"}`, toHumanMsg},
		{"to_human tab", `{"room":"r1","body":"hi","to_human":"a\tb"}`, toHumanMsg},
		{"to_human newline", `{"room":"r1","body":"hi","to_human":"a\nb"}`, toHumanMsg},
		{"to_human control", `{"room":"r1","body":"hi","to_human":"a\u0001b"}`, toHumanMsg},
		{"to_human bare at", `{"room":"r1","body":"hi","to_human":"@"}`, toHumanMsg},
		{"to_human at and spaces", `{"room":"r1","body":"hi","to_human":"  @  "}`, toHumanMsg},
		{"to_human overlong", `{"room":"r1","body":"hi","to_human":"` + strings.Repeat("a", mcpToHumanMaxBytes+1) + `"}`, toHumanMsg},
		{"target_node whitespace", `{"room":"r1","body":"hi","target_node":"pc home"}`, targetNodeMsg},
		{"target_node newline", `{"room":"r1","body":"hi","target_node":"pc\nhome"}`, targetNodeMsg},
		{"target_node control", `{"room":"r1","body":"hi","target_node":"pc\u0001home"}`, targetNodeMsg},
		{"target_node overlong", `{"room":"r1","body":"hi","target_node":"` + strings.Repeat("x", mcpTargetNodeMaxBytes+1) + `"}`, targetNodeMsg},
		{"to_human checked before target_node", `{"room":"r1","body":"hi","to_human":"a b","target_node":"pc home"}`, toHumanMsg},
		{"dispatch with bad to_human", `{"room":"r1","body":"hi","kind":"dispatch","to_human":"a b"}`, toHumanMsg},
	}
	for _, tc := range bad {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"room_post","arguments":` + tc.args + `}`)})
		if resp.Error == nil || !strings.Contains(resp.Error.Message, tc.want) {
			t.Errorf("%s: got %+v, want %s", tc.name, resp.Error, tc.want)
		}
	}

	ok := []struct {
		name string
		args string
	}{
		{"to_human handle", `{"room":"r1","body":"hi","to_human":"xingyu"}`},
		{"to_human handle with at and padding", `{"room":"r1","body":"hi","to_human":"  @xingyu  "}`},
		{"to_human email", `{"room":"r1","body":"hi","to_human":"zhangqiang8vip@gmail.com"}`},
		{"to_human max bytes", `{"room":"r1","body":"hi","to_human":"` + strings.Repeat("a", mcpToHumanMaxBytes) + `"}`},
		{"target_node ascii", `{"room":"r1","body":"hi","target_node":"pc-office"}`},
		{"target_node cjk", `{"room":"r1","body":"hi","target_node":"家里台式机"}`},
		{"target_node max bytes", `{"room":"r1","body":"hi","target_node":"` + strings.Repeat("x", mcpTargetNodeMaxBytes) + `"}`},
		{"blank values mean omitted", `{"room":"r1","body":"hi","to_human":"  ","target_node":"  "}`},
	}
	for _, tc := range ok {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"room_post","arguments":` + tc.args + `}`)})
		if resp.Error == nil || !strings.Contains(resp.Error.Message, "db unavailable") {
			t.Errorf("%s: got %+v, want db unavailable", tc.name, resp.Error)
		}
	}

	// conversation_send forwards to room_post, so the same values are rejected there too.
	for _, args := range []string{
		`{"room":"r1","body":"hi","to_human":"a b"}`,
		`{"room":"r1","body":"hi","target_node":"pc home"}`,
	} {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"conversation_send","arguments":` + args + `}`)})
		if resp.Error == nil || (!strings.Contains(resp.Error.Message, toHumanMsg) && !strings.Contains(resp.Error.Message, targetNodeMsg)) {
			t.Errorf("conversation_send %s: got %+v, want to_human/target_node 400", args, resp.Error)
		}
	}
	resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"conversation_send","arguments":{"room":"r1","body":"hi","to_human":"@xingyu","target_node":"pc-office"}}`)})
	if resp.Error == nil || !strings.Contains(resp.Error.Message, "db unavailable") {
		t.Errorf("conversation_send valid targets: got %+v, want db unavailable", resp.Error)
	}
}

// TestRoomPostToHumanAndTargetNodeDescriptions guards the tool descriptions and product manual
// sentences that document the to_human/target_node validation rules.
func TestRoomPostToHumanAndTargetNodeDescriptions(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{ToolProfiles: []string{"reader", "writer"}}
	resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/list"})
	tools := resp.Result.(map[string]any)["tools"].([]ToolDef)
	byName := map[string]ToolDef{}
	for _, td := range tools {
		byName[td.Name] = td
	}
	wants := map[string][]string{
		"room_post": {
			"`to_human must be a human handle or email of at most 254 bytes without whitespace or control characters`",
			"`target_node must be a node id of at most 128 bytes without whitespace or control characters`",
		},
		"conversation_send": {
			"optional to_human and target_node follow the room_post rules (to_human at most 254 bytes, target_node at most 128 bytes, no whitespace or control characters, anything else rejected with 400)",
		},
	}
	for tool, phrases := range wants {
		td, ok := byName[tool]
		if !ok {
			t.Errorf("%s missing from tools/list", tool)
			continue
		}
		for _, p := range phrases {
			if !strings.Contains(td.Description, p) {
				t.Errorf("%s description missing %q", tool, p)
			}
		}
	}
	for _, p := range []string{
		"Optional `to_human` (human email or handle, one leading @ allowed) must be at most 254 bytes without whitespace or control characters",
		"optional `target_node` (relay node id) must be at most 128 bytes without whitespace or control characters",
		"`to_human` and `target_node` follow the room_post rules (to_human at most 254 bytes, target_node at most 128 bytes, no whitespace or control characters, otherwise 400)",
	} {
		if !strings.Contains(productManualMarkdown, p) {
			t.Errorf("product manual missing %q", p)
		}
	}
}

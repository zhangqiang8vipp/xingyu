package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func hasTool(tools []ToolDef, name string) bool {
	for _, t := range tools {
		if t.Name == name {
			return true
		}
	}
	return false
}

func TestConversationTaskFeatureGate(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{ToolProfiles: []string{"reader", "writer"}}
	ctx := WithToolset(context.Background(), "rooms")
	req := RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/list"}

	// nil snapshot means all enabled
	list := func() []ToolDef {
		return srv.Dispatch(ctx, pc, req).Result.(map[string]any)["tools"].([]ToolDef)
	}
	if !hasTool(list(), "conversation_task") {
		t.Fatal("conversation_task should be listed when feature snapshot is nil")
	}

	srv.SetFeatures(map[string]bool{"conv_tasks": false})
	if hasTool(list(), "conversation_task") {
		t.Fatal("conversation_task must be hidden when conv_tasks is disabled")
	}
	call := srv.Dispatch(ctx, pc, RPCRequest{
		JSONRPC: "2.0",
		ID:      []byte("2"),
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"conversation_task","arguments":{"conversation_id":"c0d4d5ee-cfaa-4f15-96c8-ce630a459a59","action":"list"}}`),
	})
	if call.Error == nil || call.Error.Code == 0 {
		t.Fatalf("expected feature-disabled error, got %+v", call)
	}

	srv.SetFeatures(map[string]bool{"conv_tasks": true})
	if !hasTool(list(), "conversation_task") {
		t.Fatal("conversation_task should be listed when conv_tasks is enabled")
	}
}

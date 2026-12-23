package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestConversationSearchToolAdvertisedInRoomsToolset(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{ToolProfiles: []string{"reader", "writer", "publisher", "admin"}}

	// Default core set stays at 11 and does not include conversation_search.
	def := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/list"})
	coreTools := def.Result.(map[string]any)["tools"].([]ToolDef)
	if len(coreTools) != 11 {
		t.Fatalf("expected 11 core tools, got %d", len(coreTools))
	}
	for _, td := range coreTools {
		if td.Name == "conversation_search" {
			t.Fatal("conversation_search must stay opt-in (?toolset=rooms), not in core")
		}
	}

	resp := srv.Dispatch(WithToolset(context.Background(), "rooms"), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("2"), Method: "tools/list"})
	tools := resp.Result.(map[string]any)["tools"].([]ToolDef)
	if len(tools) != 5 {
		t.Fatalf("expected 5 rooms toolset tools, got %d", len(tools))
	}
	var search *ToolDef
	for i := range tools {
		if tools[i].Name == "conversation_search" {
			search = &tools[i]
		}
	}
	if search == nil {
		t.Fatal("conversation_search missing from rooms toolset")
	}
	if search.Profile != "reader" || search.Toolset != "rooms" {
		t.Fatalf("unexpected tool meta: %+v", search)
	}
	if !strings.Contains(strings.ToLower(search.Description), "use ") {
		t.Fatal("conversation_search description should explain when to use it")
	}
	if ro, _ := search.Annotations["readOnlyHint"].(bool); !ro {
		t.Fatal("conversation_search should be readOnlyHint=true")
	}
	props, _ := search.InputSchema["properties"].(map[string]any)
	if _, ok := props["q"]; !ok {
		t.Fatal("conversation_search schema missing q")
	}
	req, _ := search.InputSchema["required"].([]string)
	if len(req) != 1 || req[0] != "q" {
		t.Fatalf("conversation_search required should be [q], got %v", req)
	}

	// Reader-only principal still sees the reader tool.
	reader := &domain.PrincipalContext{ToolProfiles: []string{"reader"}}
	rd := srv.Dispatch(WithToolset(context.Background(), "rooms"), reader, RPCRequest{JSONRPC: "2.0", ID: []byte("3"), Method: "tools/list"})
	rdTools := rd.Result.(map[string]any)["tools"].([]ToolDef)
	found := false
	for _, td := range rdTools {
		if td.Name == "conversation_search" {
			found = true
		}
	}
	if !found {
		t.Fatal("reader principal should see conversation_search")
	}
}

func TestConversationSearchValidationWithoutDB(t *testing.T) {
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
			Params: []byte(`{"name":"conversation_search","arguments":` + args + `}`),
		})
	}

	// q is required (blank / whitespace only).
	if r := call(`{}`); r.Error == nil || !strings.Contains(r.Error.Message, "q is required") {
		t.Fatalf("expected q required error, got %+v", r.Error)
	}
	if r := call(`{"q":"   "}`); r.Error == nil || !strings.Contains(r.Error.Message, "q is required") {
		t.Fatalf("expected q required error for blank q, got %+v", r.Error)
	}
	// conversation_id must be a uuid.
	if r := call(`{"q":"deploy","conversation_id":"nope"}`); r.Error == nil || !strings.Contains(r.Error.Message, "conversation_id must be a uuid") {
		t.Fatalf("expected conversation_id validation error, got %+v", r.Error)
	}
	// before must be a uuid.
	if r := call(`{"q":"deploy","before":"nope"}`); r.Error == nil || !strings.Contains(r.Error.Message, "invalid before cursor") {
		t.Fatalf("expected before cursor validation error, got %+v", r.Error)
	}
	// Valid arguments without a database return a clean 503 unavailable error.
	if r := call(`{"q":"deploy"}`); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
		t.Fatalf("expected db unavailable error, got %+v", r.Error)
	}
	if r := call(`{"q":"deploy","conversation_id":"` + uuid.NewString() + `","for_agent":"agy"}`); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
		t.Fatalf("expected db unavailable for scoped search, got %+v", r.Error)
	}
}

func TestConversationSearchRespectsFeatureFlag(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	srv.SetFeatures(map[string]bool{"conv_search": false})
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}

	resp := srv.Dispatch(context.Background(), pc, RPCRequest{
		JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
		Params: []byte(`{"name":"conversation_search","arguments":{"q":"deploy"}}`),
	})
	if resp.Error == nil || !strings.Contains(resp.Error.Message, "feature disabled: conv_search") {
		t.Fatalf("expected feature disabled error, got %+v", resp.Error)
	}
}

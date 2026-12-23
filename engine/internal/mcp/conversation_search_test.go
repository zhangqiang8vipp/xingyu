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
	if len(tools) != 6 {
		t.Fatalf("expected 6 rooms toolset tools, got %d", len(tools))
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
	if _, ok := props["conversation_ids"]; !ok {
		t.Fatal("conversation_search schema missing conversation_ids")
	}
	if !strings.Contains(search.Description, "conversation_ids") || !strings.Contains(search.Description, "50") {
		t.Fatal("conversation_search description should document the conversation_ids filter and its 50 id cap")
	}
	kindProp, ok := props["kind"].(map[string]any)
	if !ok {
		t.Fatal("conversation_search schema missing kind")
	}
	if enumVals, ok := kindProp["enum"].([]string); !ok || len(enumVals) != len(conversationSearchMessageKinds) {
		t.Fatalf("conversation_search kind enum unexpected: %#v", kindProp["enum"])
	} else {
		for _, v := range enumVals {
			if !conversationSearchMessageKinds[v] {
				t.Fatalf("kind enum value %q not accepted by validator", v)
			}
		}
	}
	if _, ok := props["from_agent"]; !ok {
		t.Fatal("conversation_search schema missing from_agent")
	}
	for _, want := range []string{"kind filters message kind", "from_agent filters the message sender", "conversation membership only"} {
		if !strings.Contains(search.Description, want) {
			t.Fatalf("conversation_search description missing %q", want)
		}
	}
	if !strings.Contains(productManualMarkdown, "?kind=") || !strings.Contains(productManualMarkdown, "?from_agent=") {
		t.Fatal("product manual should document REST kind/from_agent search filters")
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
	// limit is strict 1..50 (default 20), validated before any DB access.
	for _, args := range []string{
		`{"q":"deploy","limit":0}`,
		`{"q":"deploy","limit":-1}`,
		`{"q":"deploy","limit":51}`,
		`{"q":"deploy","limit":500}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, "limit must be between 1 and 50") {
			t.Fatalf("expected limit validation error for %s, got %+v", args, r.Error)
		}
	}
	for _, args := range []string{`{"q":"deploy","limit":1}`, `{"q":"deploy","limit":50}`} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Fatalf("valid limit %s: expected db unavailable, got %+v", args, r.Error)
		}
	}
	// kind must be one of the accepted message kinds; checked before any DB access.
	for _, bad := range []string{"channel", "task", "dm"} {
		if r := call(`{"q":"deploy","kind":"` + bad + `"}`); r.Error == nil || !strings.Contains(r.Error.Message, "kind must be chat, handoff, decision, question, status, review, dispatch, result, or checkpoint") {
			t.Fatalf("expected kind validation error for %q, got %+v", bad, r.Error)
		}
	}
	// Valid arguments without a database return a clean 503 unavailable error.
	if r := call(`{"q":"deploy"}`); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
		t.Fatalf("expected db unavailable error, got %+v", r.Error)
	}
	if r := call(`{"q":"deploy","conversation_id":"` + uuid.NewString() + `","for_agent":"agy"}`); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
		t.Fatalf("expected db unavailable for scoped search, got %+v", r.Error)
	}
	// kind and from_agent filters (with normalization) pass validation and reach the DB layer.
	for _, args := range []string{
		`{"q":"deploy","kind":"dispatch"}`,
		`{"q":"deploy","kind":" DISPATCH ","from_agent":"@Claude"}`,
		`{"q":"deploy","from_agent":"agy"}`,
		`{"q":"deploy","for_agent":"agy","kind":"result","from_agent":"claude"}`,
		`{"q":"deploy","conversation_ids":["` + uuid.NewString() + `"],"kind":"decision","from_agent":"@claude"}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Fatalf("valid kind/from_agent filter %s: expected db unavailable, got %+v", args, r.Error)
		}
	}
	if r := call(`{"q":"deploy","kind":"dispatch","from_agent":"@Claude","before":"nope"}`); r.Error == nil || !strings.Contains(r.Error.Message, "invalid before cursor") {
		t.Fatalf("before must still be validated with kind/from_agent set, got %+v", r.Error)
	}
}

func TestConversationSearchConversationIDsValidation(t *testing.T) {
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
	a, b := uuid.NewString(), uuid.NewString()

	// Invalid and nil UUIDs are rejected before any DB access.
	if r := call(`{"q":"deploy","conversation_ids":["not-a-uuid"]}`); r.Error == nil || !strings.Contains(r.Error.Message, "conversation_ids entries must be uuids") {
		t.Fatalf("expected conversation_ids uuid validation error, got %+v", r.Error)
	}
	if r := call(`{"q":"deploy","conversation_ids":["00000000-0000-0000-0000-000000000000"]}`); r.Error == nil || !strings.Contains(r.Error.Message, "conversation_ids entries must be uuids") {
		t.Fatalf("nil uuid must be rejected, got %+v", r.Error)
	}
	// More than 50 distinct ids is rejected.
	many := make([]string, conversationSearchFilterMax+1)
	for i := range many {
		many[i] = `"` + uuid.NewString() + `"`
	}
	if r := call(`{"q":"deploy","conversation_ids":[` + strings.Join(many, ",") + `]}`); r.Error == nil || !strings.Contains(r.Error.Message, "conversation_ids supports at most 50 ids") {
		t.Fatalf("expected max-50 error, got %+v", r.Error)
	}
	// The array filter cannot be combined with single-conversation scoping.
	if r := call(`{"q":"deploy","conversation_ids":["` + a + `"],"conversation_id":"` + b + `"}`); r.Error == nil || !strings.Contains(r.Error.Message, "conversation_ids cannot be combined with conversation_id or room") {
		t.Fatalf("expected combine error with conversation_id, got %+v", r.Error)
	}
	if r := call(`{"q":"deploy","conversation_ids":["` + a + `"],"room":"general"}`); r.Error == nil || !strings.Contains(r.Error.Message, "conversation_ids cannot be combined with conversation_id or room") {
		t.Fatalf("expected combine error with room, got %+v", r.Error)
	}
	// Valid filters reach the DB layer (unavailable in unit tests) rather than failing validation.
	if r := call(`{"q":"deploy","conversation_ids":["` + a + `","` + b + `","` + a + `"]}`); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
		t.Fatalf("expected db unavailable for filtered search, got %+v", r.Error)
	}
	if r := call(`{"q":"deploy","conversation_ids":[],"for_agent":"agy"}`); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
		t.Fatalf("expected db unavailable for empty filter list, got %+v", r.Error)
	}

	// Normalization helper: trims, drops blanks, de-duplicates in first-seen order, keeps an empty list as "no filter".
	got, err := normalizeConversationSearchFilter(nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("nil = %v err=%v, want empty", got, err)
	}
	got, err = normalizeConversationSearchFilter([]string{" " + a + " ", "", a, b, "   "})
	if err != nil || len(got) != 2 || got[0].String() != a || got[1].String() != b {
		t.Fatalf("normalized = %v err=%v, want [%s %s]", got, err, a, b)
	}
	if _, err := normalizeConversationSearchFilter([]string{uuid.Nil.String()}); err == nil {
		t.Fatal("nil uuid must be rejected")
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

package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// space_list, document_list, attachment_list, knowledge_health and memory_recall validate
// an explicit limit strictly (1..max) before touching their service layer, instead of
// silently clamping out-of-range values.
func TestMCPToolLimitValidationCoreAndKnowledge(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer", "admin"},
		Scopes:       map[string]bool{"knowledge:read": true},
	}
	call := func(tool, args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"` + tool + `","arguments":` + args + `}`),
		})
	}

	bad := []struct{ tool, args, want string }{
		{"space_list", `{"limit":0}`, "limit must be between 1 and 50"},
		{"space_list", `{"limit":-1}`, "limit must be between 1 and 50"},
		{"space_list", `{"limit":51}`, "limit must be between 1 and 50"},
		{"document_list", `{"limit":0}`, "limit must be between 1 and 50"},
		{"document_list", `{"limit":-1}`, "limit must be between 1 and 50"},
		{"document_list", `{"limit":51}`, "limit must be between 1 and 50"},
		{"attachment_list", `{"limit":0}`, "limit must be between 1 and 50"},
		{"attachment_list", `{"limit":-1}`, "limit must be between 1 and 50"},
		{"attachment_list", `{"limit":51}`, "limit must be between 1 and 50"},
		{"knowledge_health", `{"limit":0}`, "limit must be between 1 and 30"},
		{"knowledge_health", `{"limit":-1}`, "limit must be between 1 and 30"},
		{"knowledge_health", `{"limit":31}`, "limit must be between 1 and 30"},
		{"knowledge_health", `{"view":"proposals","limit":31}`, "limit must be between 1 and 30"},
		{"knowledge_health", `{"view":"conflicts","limit":0}`, "limit must be between 1 and 30"},
		{"memory_recall", `{"limit":0}`, "limit must be between 1 and 30"},
		{"memory_recall", `{"limit":-1}`, "limit must be between 1 and 30"},
		{"memory_recall", `{"limit":31}`, "limit must be between 1 and 30"},
	}
	for _, tc := range bad {
		r := call(tc.tool, tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("%s %s: got %+v, want %q", tc.tool, tc.args, r.Error, tc.want)
		}
	}

	// Valid limits (omitted or within range) pass validation and reach the service layer.
	ok := []struct{ tool, args, want string }{
		{"space_list", `{}`, "space service unavailable"},
		{"space_list", `{"limit":1}`, "space service unavailable"},
		{"space_list", `{"limit":50}`, "space service unavailable"},
		{"document_list", `{}`, "document service unavailable"},
		{"document_list", `{"limit":1}`, "document service unavailable"},
		{"document_list", `{"limit":50}`, "document service unavailable"},
		{"knowledge_health", `{}`, "knowledge service unavailable"},
		{"knowledge_health", `{"limit":1}`, "knowledge service unavailable"},
		{"knowledge_health", `{"limit":30}`, "knowledge service unavailable"},
		{"knowledge_health", `{"view":"proposals"}`, "knowledge service unavailable"},
		{"memory_recall", `{}`, "memory service unavailable"},
		{"memory_recall", `{"limit":1}`, "memory service unavailable"},
		{"memory_recall", `{"limit":30}`, "memory service unavailable"},
	}
	for _, tc := range ok {
		r := call(tc.tool, tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("%s %s: got %+v, want %q", tc.tool, tc.args, r.Error, tc.want)
		}
	}

	// attachment_list without a database returns an empty page for valid limits and 400 for bad ones.
	for _, args := range []string{`{}`, `{"limit":1}`, `{"limit":50}`} {
		if r := call("attachment_list", args); r.Error != nil || r.Result == nil {
			t.Errorf("attachment_list %s: got %+v", args, r)
		}
	}
}

func TestMCPToolLimitDescriptions(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	want := map[string]string{
		"space_list":       "limit is 1..50 (default 50)",
		"document_list":    "limit is 1..50 (default 20)",
		"knowledge_health": "limit caps items (1..30, default 10)",
		"memory_recall":    "limit is 1..30 (default 20)",
		"attachment_list":  "limit is 1..50 (default 20)",
	}
	seen := map[string]bool{}
	for _, td := range srv.tools {
		if phrase, ok := want[td.Name]; ok {
			seen[td.Name] = true
			if !strings.Contains(td.Description, phrase) {
				t.Errorf("%s description missing %q", td.Name, phrase)
			}
		}
	}
	for name := range want {
		if !seen[name] {
			t.Errorf("tool %s not found in registry", name)
		}
	}
	if !strings.Contains(productManualMarkdown, "space_list` (read descriptions; limit 1..50 default 50)") {
		t.Error("product manual missing space_list limit range")
	}
	if !strings.Contains(productManualMarkdown, "document_list` (limit 1..50 default 20)") {
		t.Error("product manual missing document_list limit range")
	}
	if !strings.Contains(productManualMarkdown, "knowledge_health(view=...)` for proposals/conflicts/stale/drifted/misses (limit 1..30 default 10)") {
		t.Error("product manual missing knowledge_health limit range")
	}
}

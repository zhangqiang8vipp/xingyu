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

// public_list and public_search validate an explicit limit strictly instead of silently
// clamping / falling back to the default, and document the range in their tool descriptions.
func TestPublicToolLimitValidation(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	call := func(tool, args string) RPCResponse {
		return srv.dispatchPublic(context.Background(), "xingyu", RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"` + tool + `","arguments":` + args + `}`),
		})
	}

	bad := []struct{ tool, args, want string }{
		{"public_list", `{"limit":0}`, "limit must be between 1 and 50"},
		{"public_list", `{"limit":-3}`, "limit must be between 1 and 50"},
		{"public_list", `{"limit":51}`, "limit must be between 1 and 50"},
		{"public_search", `{"query":"xingyu","limit":0}`, "limit must be between 1 and 20"},
		{"public_search", `{"query":"xingyu","limit":-1}`, "limit must be between 1 and 20"},
		{"public_search", `{"query":"xingyu","limit":21}`, "limit must be between 1 and 20"},
		{"public_search", `{"limit":0}`, "query is required"},
	}
	for _, tc := range bad {
		r := call(tc.tool, tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("%s %s: got %+v, want %q", tc.tool, tc.args, r.Error, tc.want)
		}
	}

	// Valid limits pass validation and reach the service layer (unavailable without a DB).
	ok := []struct{ tool, args, want string }{
		{"public_list", `{}`, "public service unavailable"},
		{"public_list", `{"limit":1}`, "public service unavailable"},
		{"public_list", `{"limit":50}`, "public service unavailable"},
		{"public_search", `{"query":"xingyu"}`, "public service unavailable"},
		{"public_search", `{"query":"xingyu","limit":1}`, "public service unavailable"},
		{"public_search", `{"query":"xingyu","limit":20}`, "public service unavailable"},
	}
	for _, tc := range ok {
		r := call(tc.tool, tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("%s %s: got %+v, want %q", tc.tool, tc.args, r.Error, tc.want)
		}
	}

	list := srv.dispatchPublic(context.Background(), "xingyu", RPCRequest{JSONRPC: "2.0", ID: []byte("2"), Method: "tools/list"})
	res, _ := list.Result.(map[string]any)
	tools, _ := res["tools"].([]ToolDef)
	want := map[string]string{
		"public_list":   "limit is 1..50, default 20",
		"public_search": "limit is 1..20, default 10",
	}
	for _, td := range tools {
		if phrase, has := want[td.Name]; has {
			if !strings.Contains(td.Description, phrase) {
				t.Errorf("%s description missing %q", td.Name, phrase)
			}
			delete(want, td.Name)
		}
	}
	for name := range want {
		t.Errorf("public tool %s not listed", name)
	}
}

// document_get(mode='history') and the legacy document_history tool validate an explicit
// limit strictly (1..50, default 20) before resolving the document or touching the DB.
func TestDocumentHistoryLimitValidation(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer"},
		Scopes:       map[string]bool{"knowledge:read": true},
	}
	call := func(tool, args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"` + tool + `","arguments":` + args + `}`),
		})
	}
	docID := uuid.New().String()

	bad := []struct{ tool, args, want string }{
		{"document_get", `{"mode":"history","document_id":"` + docID + `","limit":0}`, "limit must be between 1 and 50"},
		{"document_get", `{"mode":"history","document_id":"` + docID + `","limit":-1}`, "limit must be between 1 and 50"},
		{"document_get", `{"mode":"history","document_id":"` + docID + `","limit":51}`, "limit must be between 1 and 50"},
		{"document_get", `{"mode":"history","document_id":"missing-slug","limit":51}`, "limit must be between 1 and 50"},
		{"document_history", `{"document_id":"` + docID + `","limit":0}`, "limit must be between 1 and 50"},
		{"document_history", `{"document_id":"` + docID + `","limit":-2}`, "limit must be between 1 and 50"},
		{"document_history", `{"document_id":"` + docID + `","limit":51}`, "limit must be between 1 and 50"},
	}
	for _, tc := range bad {
		r := call(tc.tool, tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("%s %s: got %+v, want %q", tc.tool, tc.args, r.Error, tc.want)
		}
	}

	ok := []struct{ tool, args, want string }{
		{"document_get", `{"mode":"history","document_id":"` + docID + `"}`, "document service unavailable"},
		{"document_get", `{"mode":"history","document_id":"` + docID + `","limit":1}`, "document service unavailable"},
		{"document_get", `{"mode":"history","document_id":"` + docID + `","limit":50}`, "document service unavailable"},
		{"document_history", `{"document_id":"` + docID + `"}`, "document service unavailable"},
		{"document_history", `{"document_id":"` + docID + `","limit":1}`, "document service unavailable"},
		{"document_history", `{"document_id":"` + docID + `","limit":50}`, "document service unavailable"},
	}
	for _, tc := range ok {
		r := call(tc.tool, tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("%s %s: got %+v, want %q", tc.tool, tc.args, r.Error, tc.want)
		}
	}

	// The history limit range is documented on the tool description and in the product manual.
	found := false
	for _, td := range srv.tools {
		if td.Name == "document_get" {
			found = true
			if !strings.Contains(td.Description, "history (limit is 1..50, default 20)") {
				t.Errorf("document_get description missing history limit range: %s", td.Description)
			}
		}
	}
	if !found {
		t.Error("document_get not found in registry")
	}
	if !strings.Contains(productManualMarkdown, "history limit 1..50 default 20") {
		t.Error("product manual missing document history limit range")
	}
}

// knowledge_search and knowledge_check_contradictions validate an explicit top_k strictly
// (1..20 default 5, and 1..8 default 5) instead of silently clamping / falling back.
func TestKnowledgeTopKLimitValidation(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer"},
		Scopes:       map[string]bool{"knowledge:read": true},
	}
	call := func(tool, args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"` + tool + `","arguments":` + args + `}`),
		})
	}

	bad := []struct{ tool, args, want string }{
		{"knowledge_search", `{"query":"x","top_k":0}`, "top_k must be between 1 and 20"},
		{"knowledge_search", `{"query":"x","top_k":-1}`, "top_k must be between 1 and 20"},
		{"knowledge_search", `{"query":"x","top_k":21}`, "top_k must be between 1 and 20"},
		{"knowledge_search", `{"top_k":0}`, "query is required"},
		{"knowledge_check_contradictions", `{"statement":"x","top_k":0}`, "top_k must be between 1 and 8"},
		{"knowledge_check_contradictions", `{"statement":"x","top_k":-2}`, "top_k must be between 1 and 8"},
		{"knowledge_check_contradictions", `{"statement":"x","top_k":9}`, "top_k must be between 1 and 8"},
		{"knowledge_check_contradictions", `{"top_k":0}`, "statement is required"},
	}
	for _, tc := range bad {
		r := call(tc.tool, tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("%s %s: got %+v, want %q", tc.tool, tc.args, r.Error, tc.want)
		}
	}

	// Valid top_k values pass validation and reach the service layer (search unavailable without a DB).
	for _, args := range []string{`{"query":"x"}`, `{"query":"x","top_k":1}`, `{"query":"x","top_k":20}`} {
		r := call("knowledge_search", args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "search service unavailable") {
			t.Errorf("knowledge_search %s: got %+v, want search service unavailable", args, r)
		}
	}
	// Contradiction checks without any backing services return a clean consistent result.
	for _, args := range []string{`{"statement":"x"}`, `{"statement":"x","top_k":1}`, `{"statement":"x","top_k":8}`} {
		if r := call("knowledge_check_contradictions", args); r.Error != nil || r.Result == nil {
			t.Errorf("knowledge_check_contradictions %s: got %+v", args, r)
		}
	}

	want := map[string]string{
		"knowledge_search":               "top_k is 1..20 (default 5)",
		"knowledge_check_contradictions": "top_k is 1..8 (default 5)",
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
	if !strings.Contains(productManualMarkdown, "knowledge_search(query, space_id?, top_k 1..20 default 5; keep <=5)") {
		t.Error("product manual missing knowledge_search top_k range")
	}
	if !strings.Contains(productManualMarkdown, "knowledge_check_contradictions(statement, top_k 1..8 default 5)") {
		t.Error("product manual missing knowledge_check_contradictions top_k range")
	}
}

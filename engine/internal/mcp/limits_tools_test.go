package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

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

// knowledge_search max_snippet_chars (200..4000, default 1200) and context_pack token_budget
// (400..8000, default 1200) validate explicit values strictly instead of silently clamping.
func TestKnowledgeSnippetAndTokenBudgetValidation(t *testing.T) {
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
		{"knowledge_search", `{"query":"x","max_snippet_chars":0}`, "max_snippet_chars must be between 200 and 4000"},
		{"knowledge_search", `{"query":"x","max_snippet_chars":199}`, "max_snippet_chars must be between 200 and 4000"},
		{"knowledge_search", `{"query":"x","max_snippet_chars":4001}`, "max_snippet_chars must be between 200 and 4000"},
		{"knowledge_search", `{"query":"x","top_k":21,"max_snippet_chars":199}`, "top_k must be between 1 and 20"},
		{"context_pack", `{"query":"x","token_budget":0}`, "token_budget must be between 400 and 8000"},
		{"context_pack", `{"query":"x","token_budget":399}`, "token_budget must be between 400 and 8000"},
		{"context_pack", `{"query":"x","token_budget":8001}`, "token_budget must be between 400 and 8000"},
	}
	for _, tc := range bad {
		r := call(tc.tool, tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("%s %s: got %+v, want %q", tc.tool, tc.args, r.Error, tc.want)
		}
	}

	for _, args := range []string{`{"query":"x"}`, `{"query":"x","max_snippet_chars":200}`, `{"query":"x","max_snippet_chars":4000}`, `{"query":"x","top_k":1,"max_snippet_chars":2000}`} {
		r := call("knowledge_search", args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "search service unavailable") {
			t.Errorf("knowledge_search %s: got %+v, want search service unavailable", args, r)
		}
	}
	for _, tc := range []struct {
		args string
		want float64
	}{
		{`{"query":"x"}`, 1200},
		{`{"query":"x","token_budget":400}`, 400},
		{`{"query":"x","token_budget":8000}`, 8000},
	} {
		r := call("context_pack", tc.args)
		if r.Error != nil {
			t.Errorf("context_pack %s: unexpected error %+v", tc.args, r.Error)
			continue
		}
		res, _ := r.Result.(map[string]any)
		content, _ := res["content"].([]map[string]any)
		pack := map[string]any{}
		if len(content) > 0 {
			if txt, ok := content[0]["text"].(string); ok {
				_ = json.Unmarshal([]byte(txt), &pack)
			}
		}
		if pack["token_budget"] != tc.want {
			t.Errorf("context_pack %s: got %+v, want token_budget %v", tc.args, pack["token_budget"], tc.want)
		}
	}

	want := map[string]string{
		"knowledge_search": "max_snippet_chars is 200..4000 (default 1200)",
		"context_pack":     "token_budget is 400..8000, default 1200",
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
	if !strings.Contains(productManualMarkdown, "max_snippet_chars` (200..4000, default 1200)") {
		t.Error("product manual missing max_snippet_chars range")
	}
	if !strings.Contains(productManualMarkdown, "context_pack` bundles search + memories + relations (token_budget 400..8000 default 1200)") {
		t.Error("product manual missing token_budget range")
	}
}

// document_get(mode="hit") validates before/after (0..40, default 6) and max_chars
// (1..6000, default 1500) strictly instead of silently clamping them in buildHitItem.
func TestDocumentGetHitContextValidation(t *testing.T) {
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
			Params: []byte(`{"name":"document_get","arguments":` + args + `}`),
		})
	}
	chunk := uuid.NewString()

	bad := []struct{ args, want string }{
		{`{"mode":"hit","chunk_id":"` + chunk + `","before":-1}`, "before must be between 0 and 40"},
		{`{"mode":"hit","chunk_id":"` + chunk + `","before":41}`, "before must be between 0 and 40"},
		{`{"mode":"hit","chunk_id":"` + chunk + `","after":-1}`, "after must be between 0 and 40"},
		{`{"mode":"hit","chunk_id":"` + chunk + `","after":41}`, "after must be between 0 and 40"},
		{`{"mode":"hit","chunk_id":"` + chunk + `","max_chars":0}`, "max_chars must be between 1 and 6000"},
		{`{"mode":"hit","chunk_id":"` + chunk + `","max_chars":-5}`, "max_chars must be between 1 and 6000"},
		{`{"mode":"hit","chunk_id":"` + chunk + `","max_chars":6001}`, "max_chars must be between 1 and 6000"},
		{`{"chunk_id":"` + chunk + `","max_chars":6001}`, "max_chars must be between 1 and 6000"},
		{`{"mode":"hit","chunk_id":"` + chunk + `","before":41,"after":41,"max_chars":6001}`, "before must be between 0 and 40"},
		{`{"mode":"hit","chunk_id":"` + chunk + `","after":41,"max_chars":6001}`, "after must be between 0 and 40"},
		{`{"mode":"hit","chunk_ids":["` + chunk + `"],"before":-1}`, "before must be between 0 and 40"},
		{`{"mode":"hit","chunk_ids":["` + chunk + `"],"max_chars":0}`, "max_chars must be between 1 and 6000"},
	}
	for _, tc := range bad {
		r := call(tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("document_get %s: got %+v, want %q", tc.args, r.Error, tc.want)
		}
	}

	// Valid context values pass validation and reach the chunk lookup (no DB in unit tests).
	for _, args := range []string{
		`{"mode":"hit","chunk_id":"` + chunk + `"}`,
		`{"mode":"hit","chunk_id":"` + chunk + `","before":0,"after":0}`,
		`{"mode":"hit","chunk_id":"` + chunk + `","before":40,"after":40,"max_chars":6000}`,
		`{"mode":"hit","chunk_id":"` + chunk + `","max_chars":1}`,
		`{"chunk_id":"` + chunk + `","before":1,"after":1,"max_chars":1500}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "database unavailable") {
			t.Errorf("document_get %s: got %+v, want database unavailable", args, r.Error)
		}
	}
	if r := call(`{"mode":"hit","chunk_ids":["` + chunk + `"],"before":40,"after":0,"max_chars":6000}`); r.Error != nil || r.Result == nil {
		t.Errorf("document_get batch hit valid args: got %+v", r)
	}

	for _, td := range srv.tools {
		if td.Name == "document_get" && !strings.Contains(td.Description, "before/after are 0..40, default 6; max_chars is 1..6000, default 1500") {
			t.Errorf("document_get description missing hit context ranges: %s", td.Description)
		}
	}
	if !strings.Contains(productManualMarkdown, "before/after 0..40 default 6; max_chars 1..6000 default 1500") {
		t.Error("product manual missing document_get hit context ranges")
	}
}

// knowledge_health(view="proposals"|"conflicts") forwards the already-validated limit (default 10,
// 1..30) instead of the raw args, and the internal proposal_list/conflict_list handlers validate
// an explicit limit strictly (1..50, default 20) and guard a nil document service.
func TestKnowledgeHealthProposalConflictListLimits(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer"},
		Scopes:       map[string]bool{"knowledge:read": true},
	}
	dispatch := func(args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"knowledge_health","arguments":` + args + `}`),
		})
	}
	internal := func(tool, args string) error {
		_, err := srv.callTool(context.Background(), pc, tool, json.RawMessage(args))
		return err
	}

	for _, tool := range []string{"proposal_list", "conflict_list"} {
		for _, args := range []string{`{"limit":0}`, `{"limit":-1}`, `{"limit":51}`, `{"document_id":"x","limit":0}`, `{"document_id":"x","limit":51}`} {
			err := internal(tool, args)
			if err == nil || !strings.Contains(err.Error(), "limit must be between 1 and 50") {
				t.Errorf("%s %s: got %v, want limit must be between 1 and 50", tool, args, err)
			}
		}
		for _, args := range []string{`{}`, `{"limit":1}`, `{"limit":50}`, `{"document_id":"x"}`} {
			err := internal(tool, args)
			if err == nil || !strings.Contains(err.Error(), "document service unavailable") {
				t.Errorf("%s %s: got %v, want document service unavailable", tool, args, err)
			}
		}
	}

	// knowledge_health validates its own limit (1..30, default 10) before forwarding.
	for _, args := range []string{`{"view":"proposals","limit":0}`, `{"view":"proposals","limit":31}`, `{"view":"conflicts","limit":0}`, `{"view":"conflicts","limit":31}`} {
		r := dispatch(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "limit must be between 1 and 30") {
			t.Errorf("knowledge_health %s: got %+v, want limit must be between 1 and 30", args, r.Error)
		}
	}
	for _, args := range []string{`{"view":"proposals"}`, `{"view":"proposals","limit":30}`, `{"view":"conflicts"}`, `{"view":"conflicts","limit":30}`, `{"view":"conflicts","document_id":"x"}`} {
		r := dispatch(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "knowledge service unavailable") {
			t.Errorf("knowledge_health %s: got %+v, want knowledge service unavailable", args, r.Error)
		}
	}

	// Forwarded args carry the validated limit (default 10, upper bound 30) and document filter.
	for _, tc := range []struct {
		documentID string
		limit      int
	}{
		{"", 10},
		{"doc-1", 1},
		{"doc-2", 30},
	} {
		var got struct {
			DocumentID string `json:"document_id"`
			Limit      *int   `json:"limit"`
		}
		if err := json.Unmarshal(knowledgeHealthListArgs(tc.documentID, tc.limit), &got); err != nil {
			t.Fatalf("knowledgeHealthListArgs unreadable: %v", err)
		}
		if got.DocumentID != tc.documentID || got.Limit == nil || *got.Limit != tc.limit {
			t.Errorf("knowledgeHealthListArgs(%q, %d) = %+v", tc.documentID, tc.limit, got)
		}
	}
	if !strings.Contains(productManualMarkdown, "knowledge_health(view=...)` for proposals/conflicts/stale/drifted/misses (limit 1..30 default 10); view=proposals and view=conflicts forward that same limit (default 10) to the underlying proposal/conflict list.") {
		t.Error("product manual missing knowledge_health proposals/conflicts limit forwarding note")
	}
	if !strings.Contains(productManualMarkdown, "The limit is honored whether or not document_id is given.") {
		t.Error("product manual missing proposals/conflicts limit-with-document_id note")
	}
}

// public_get validates slug, mode and section line bounds strictly before touching the DB:
// unknown modes no longer fall through to a full-text dump and line bounds are no longer
// silently clamped.
func TestPublicGetArgumentValidation(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	call := func(args string) RPCResponse {
		return srv.dispatchPublic(context.Background(), "xingyu", RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"public_get","arguments":` + args + `}`),
		})
	}

	bad := []struct{ args, want string }{
		{`{}`, "slug is required"},
		{`{"slug":"  "}`, "slug is required"},
		{`{"slug":"x","mode":"bogus"}`, "mode must be one of outline, section, full"},
		{`{"slug":"x","mode":"bogus","start_line":0}`, "mode must be one of outline, section, full"},
		{`{"slug":"x","mode":"section","start_line":0}`, "start_line must be between 1 and 100000"},
		{`{"slug":"x","mode":"section","start_line":-1}`, "start_line must be between 1 and 100000"},
		{`{"slug":"x","mode":"section","start_line":100001}`, "start_line must be between 1 and 100000"},
		{`{"slug":"x","mode":"section","end_line":0}`, "end_line must be between 1 and 100000"},
		{`{"slug":"x","mode":"section","end_line":100001}`, "end_line must be between 1 and 100000"},
		{`{"slug":"x","mode":"section","start_line":5,"end_line":4}`, "end_line must be greater than or equal to start_line"},
		{`{"slug":"x","mode":"section","start_line":5,"end_line":1}`, "end_line must be greater than or equal to start_line"},
		{`{"slug":"x","mode":"outline","start_line":1}`, "start_line and end_line are only valid with mode=section"},
		{`{"slug":"x","mode":"full","end_line":10}`, "start_line and end_line are only valid with mode=section"},
		{`{"slug":"x","start_line":1}`, "start_line and end_line are only valid with mode=section"},
	}
	for _, tc := range bad {
		r := call(tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("public_get %s: got %+v, want %q", tc.args, r.Error, tc.want)
		}
	}

	ok := []string{
		`{"slug":"x"}`,
		`{"slug":"x","mode":"outline"}`,
		`{"slug":"x","mode":"full"}`,
		`{"slug":"x","mode":" SECTION "}`,
		`{"slug":"x","mode":"section"}`,
		`{"slug":"x","mode":"section","start_line":1}`,
		`{"slug":"x","mode":"section","start_line":1,"end_line":1}`,
		`{"slug":"x","mode":"section","start_line":100000,"end_line":100000}`,
		`{"slug":"x","mode":"section","end_line":5}`,
	}
	for _, args := range ok {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "public service unavailable") {
			t.Errorf("public_get %s: got %+v, want public service unavailable", args, r.Error)
		}
	}

	list := srv.dispatchPublic(context.Background(), "xingyu", RPCRequest{JSONRPC: "2.0", ID: []byte("2"), Method: "tools/list"})
	res, _ := list.Result.(map[string]any)
	tools, _ := res["tools"].([]ToolDef)
	found := false
	for _, td := range tools {
		if td.Name != "public_get" {
			continue
		}
		found = true
		for _, phrase := range []string{"outline|section|full", "1..100000", "only accepted with mode='section'"} {
			if !strings.Contains(td.Description, phrase) {
				t.Errorf("public_get description missing %q", phrase)
			}
		}
	}
	if !found {
		t.Error("public_get tool not listed")
	}
}

// document_get(mode="hit") rejects more than 10 chunk_ids instead of silently truncating the
// batch, and document_get(mode="section") validates an explicit max_chars strictly (1..6000,
// omitted = unlimited) instead of passing 0/negative/oversized values straight to the slicer.
func TestDocumentGetBatchAndSectionValidation(t *testing.T) {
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
			Params: []byte(`{"name":"document_get","arguments":` + args + `}`),
		})
	}
	ids := func(n int) string {
		parts := make([]string, 0, n)
		for i := 0; i < n; i++ {
			parts = append(parts, `"`+uuid.NewString()+`"`)
		}
		return "[" + strings.Join(parts, ",") + "]"
	}

	eleven := ids(11)
	for _, args := range []string{
		`{"mode":"hit","chunk_ids":` + eleven + `}`,
		`{"chunk_ids":` + eleven + `}`,
		`{"mode":"hit","chunk_ids":` + eleven + `,"before":2,"after":2,"max_chars":500}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "chunk_ids must contain at most 10 items") {
			t.Errorf("document_get %s: got %+v, want chunk_ids must contain at most 10 items", args, r.Error)
		}
	}
	if r := call(`{"mode":"hit","chunk_ids":` + eleven + `,"max_chars":0}`); r.Error == nil || !strings.Contains(r.Error.Message, "max_chars must be between 1 and 6000") {
		t.Errorf("11 chunk_ids + bad max_chars: got %+v, want max_chars error first", r.Error)
	}
	// Exactly 10 items is accepted and reaches the batch reader (no DB in unit tests).
	for _, args := range []string{
		`{"mode":"hit","chunk_ids":` + ids(10) + `}`,
		`{"chunk_ids":` + ids(10) + `,"max_chars":6000}`,
	} {
		if r := call(args); r.Error != nil || r.Result == nil {
			t.Errorf("document_get %s: got %+v, want batch result", args, r)
		}
	}

	// mode=section validates max_chars before resolving the document.
	for _, args := range []string{
		`{"mode":"section","max_chars":0}`,
		`{"mode":"section","max_chars":-5}`,
		`{"mode":"section","max_chars":6001}`,
		`{"mode":"section","document_id":"` + uuid.NewString() + `","max_chars":6001}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "max_chars must be between 1 and 6000") {
			t.Errorf("document_get %s: got %+v, want max_chars must be between 1 and 6000", args, r.Error)
		}
	}
	for _, args := range []string{
		`{"mode":"section"}`,
		`{"mode":"section","max_chars":1}`,
		`{"mode":"section","max_chars":6000}`,
		`{"mode":"section","start_line":2,"end_line":4,"max_chars":100}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "document_id is required") {
			t.Errorf("document_get %s: got %+v, want document_id is required after validation", args, r.Error)
		}
	}

	for _, td := range srv.tools {
		if td.Name == "document_get" {
			for _, phrase := range []string{"chunk_ids accepts at most 10 items", "optional max_chars 1..6000, omitted = unlimited"} {
				if !strings.Contains(td.Description, phrase) {
					t.Errorf("document_get description missing %q", phrase)
				}
			}
		}
	}
	for _, phrase := range []string{"chunk_ids accepts at most 10 items (more is rejected with 400)", "mode='section' accepts optional max_chars 1..6000, omitted = unlimited"} {
		if !strings.Contains(productManualMarkdown, phrase) {
			t.Errorf("product manual missing %q", phrase)
		}
	}
}

// document_get(mode="section") validates start_line/end_line strictly: line arguments are
// rejected outside section mode, out-of-range or inverted lines are 400 before any DB access,
// and the requested range must fit the actual document line count instead of being clamped.
func TestDocumentGetSectionLineValidation(t *testing.T) {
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
			Params: []byte(`{"name":"document_get","arguments":` + args + `}`),
		})
	}

	for _, args := range []string{
		`{"mode":"outline","start_line":1}`,
		`{"mode":"full","end_line":2}`,
		`{"mode":"hit","start_line":1,"chunk_id":"` + uuid.NewString() + `"}`,
		`{"mode":"history","end_line":1}`,
		`{"mode":"relations","start_line":1}`,
		`{"start_line":1}`,
		`{"end_line":1}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "start_line and end_line are only valid with mode=section") {
			t.Errorf("document_get %s: got %+v, want line-arguments-only error", args, r.Error)
		}
	}
	for _, args := range []string{
		`{"mode":"section","start_line":0}`,
		`{"mode":"section","start_line":-1}`,
		`{"mode":"section","start_line":100001}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "start_line must be between 1 and 100000") {
			t.Errorf("document_get %s: got %+v, want start_line range error", args, r.Error)
		}
	}
	for _, args := range []string{
		`{"mode":"section","end_line":0}`,
		`{"mode":"section","end_line":-1}`,
		`{"mode":"section","end_line":100001}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "end_line must be between 1 and 100000") {
			t.Errorf("document_get %s: got %+v, want end_line range error", args, r.Error)
		}
	}
	for _, args := range []string{
		`{"mode":"section","start_line":5,"end_line":4}`,
		`{"mode":"section","start_line":100000,"end_line":1}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "end_line must be greater than or equal to start_line") {
			t.Errorf("document_get %s: got %+v, want inverted range error", args, r.Error)
		}
	}
	if r := call(`{"mode":"section","start_line":0,"max_chars":0}`); r.Error == nil || !strings.Contains(r.Error.Message, "start_line must be between 1 and 100000") {
		t.Errorf("start_line error should come before max_chars: got %+v", r.Error)
	}
	// Valid line arguments pass validation and reach document resolution.
	for _, args := range []string{
		`{"mode":"section","start_line":1}`,
		`{"mode":"section","end_line":1}`,
		`{"mode":"section","start_line":1,"end_line":1}`,
		`{"mode":"section","start_line":5,"end_line":10}`,
		`{"mode":"section","start_line":100000}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "document_id is required") {
			t.Errorf("document_get %s: got %+v, want document_id is required after validation", args, r.Error)
		}
	}

	intPtr := func(v int) *int { return &v }
	if got := docLineCount("a\nb\n"); got != 3 {
		t.Errorf("docLineCount trailing newline = %d, want 3", got)
	}
	if got := docLineCount(""); got != 1 {
		t.Errorf("docLineCount empty = %d, want 1", got)
	}
	if got := docLineCount("a\nb"); got != 2 {
		t.Errorf("docLineCount = %d, want 2", got)
	}
	if s, e, err := resolveDocSectionRange(10, 1, nil); err != nil || s != 1 || e != 10 {
		t.Errorf("range 1..end = (%d,%d,%v), want (1,10,nil)", s, e, err)
	}
	if s, e, err := resolveDocSectionRange(10, 3, nil); err != nil || s != 3 || e != 10 {
		t.Errorf("range 3..end = (%d,%d,%v), want (3,10,nil)", s, e, err)
	}
	if s, e, err := resolveDocSectionRange(10, 3, intPtr(5)); err != nil || s != 3 || e != 5 {
		t.Errorf("range 3..5 = (%d,%d,%v), want (3,5,nil)", s, e, err)
	}
	if s, e, err := resolveDocSectionRange(10, 10, intPtr(10)); err != nil || s != 10 || e != 10 {
		t.Errorf("range 10..10 = (%d,%d,%v), want (10,10,nil)", s, e, err)
	}
	if _, _, err := resolveDocSectionRange(10, 0, nil); err == nil || !strings.Contains(err.Error(), "start_line must be between 1 and 10") {
		t.Errorf("start 0 on 10 lines: got %v", err)
	}
	if _, _, err := resolveDocSectionRange(10, 11, nil); err == nil || !strings.Contains(err.Error(), "start_line must be between 1 and 10") {
		t.Errorf("start 11 on 10 lines: got %v", err)
	}
	if _, _, err := resolveDocSectionRange(10, 3, intPtr(2)); err == nil || !strings.Contains(err.Error(), "end_line must be greater than or equal to start_line") {
		t.Errorf("inverted doc range: got %v", err)
	}
	if _, _, err := resolveDocSectionRange(10, 3, intPtr(11)); err == nil || !strings.Contains(err.Error(), "end_line must be between 1 and 10") {
		t.Errorf("end past doc length: got %v", err)
	}

	for _, td := range srv.tools {
		if td.Name == "document_get" {
			for _, phrase := range []string{"start_line 1..100000 default 1", "line arguments are only accepted with mode=section"} {
				if !strings.Contains(td.Description, phrase) {
					t.Errorf("document_get description missing %q", phrase)
				}
			}
		}
	}
	for _, phrase := range []string{"mode='section' accepts optional start_line/end_line 1..100000 within document lines", "line arguments are only accepted with mode=section (out-of-range is rejected with 400); mode='section' accepts optional max_chars 1..6000, omitted = unlimited"} {
		if !strings.Contains(productManualMarkdown, phrase) {
			t.Errorf("product manual missing %q", phrase)
		}
	}
}

// document_get rejects unknown modes instead of falling through to the full-document
// default, and rejects optional arguments that the selected mode does not use.
func TestDocumentGetModeAndArgumentScoping(t *testing.T) {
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
			Params: []byte(`{"name":"document_get","arguments":` + args + `}`),
		})
	}
	chunk := uuid.NewString()

	for _, args := range []string{
		`{"mode":"bogus"}`,
		`{"mode":"sec"}`,
		`{"mode":"bogus","document_id":"` + uuid.NewString() + `"}`,
		`{"mode":"bogus","chunk_id":"` + chunk + `"}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "mode must be one of hit, section, outline, history, relations, full") {
			t.Errorf("document_get %s: got %+v, want mode enum error", args, r.Error)
		}
	}
	for _, args := range []string{
		`{"mode":"outline","chunk_id":"` + chunk + `"}`,
		`{"mode":"section","chunk_ids":["` + chunk + `"]}`,
		`{"mode":"history","chunk_id":"` + chunk + `"}`,
		`{"mode":"full","chunk_ids":["` + chunk + `"]}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "chunk_id and chunk_ids are only valid with mode=hit") {
			t.Errorf("document_get %s: got %+v, want chunk arg scoping error", args, r.Error)
		}
	}
	for _, args := range []string{
		`{"mode":"outline","before":1}`,
		`{"mode":"full","after":2}`,
		`{"mode":"section","before":1}`,
		`{"mode":"history","after":1}`,
		`{"mode":"relations","before":0}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "before and after are only valid with mode=hit") {
			t.Errorf("document_get %s: got %+v, want before/after scoping error", args, r.Error)
		}
	}
	for _, args := range []string{
		`{"mode":"outline","max_chars":100}`,
		`{"mode":"full","max_chars":100}`,
		`{"mode":"history","max_chars":100}`,
		`{"mode":"relations","max_chars":100}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "max_chars is only valid with mode=hit or mode=section") {
			t.Errorf("document_get %s: got %+v, want max_chars scoping error", args, r.Error)
		}
	}
	for _, args := range []string{
		`{"mode":"outline","limit":10}`,
		`{"mode":"hit","chunk_id":"` + chunk + `","limit":10}`,
		`{"mode":"section","limit":10}`,
		`{"mode":"full","limit":10}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "limit is only valid with mode=history") {
			t.Errorf("document_get %s: got %+v, want limit scoping error", args, r.Error)
		}
	}
	for _, args := range []string{
		`{"mode":"section","include_related":true}`,
		`{"mode":"hit","chunk_id":"` + chunk + `","include_related":true}`,
		`{"mode":"history","include_related":true}`,
		`{"mode":"full","include_related":false}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "include_related is only valid with mode=outline") {
			t.Errorf("document_get %s: got %+v, want include_related scoping error", args, r.Error)
		}
	}

	// Earlier validations keep their priority.
	if r := call(`{"mode":"outline","start_line":1,"chunk_id":"` + chunk + `"}`); r.Error == nil || !strings.Contains(r.Error.Message, "start_line and end_line are only valid with mode=section") {
		t.Errorf("line-arg error should precede chunk error: got %+v", r.Error)
	}
	if r := call(`{"mode":"section","chunk_id":"` + chunk + `","max_chars":0}`); r.Error == nil || !strings.Contains(r.Error.Message, "chunk_id and chunk_ids are only valid with mode=hit") {
		t.Errorf("chunk error should precede max_chars error: got %+v", r.Error)
	}
	if r := call(`{"mode":"bogus","chunk_id":"` + chunk + `"}`); r.Error == nil || !strings.Contains(r.Error.Message, "mode must be one of") {
		t.Errorf("mode error should precede chunk error: got %+v", r.Error)
	}

	// Valid modes/arguments reach document resolution (no DB in unit tests).
	for _, args := range []string{
		`{"mode":"outline","include_related":true}`,
		`{"mode":" FULL "}`,
		`{"mode":"relations"}`,
		`{"mode":"section","start_line":1,"end_line":1,"max_chars":100}`,
		`{"mode":"outline"}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "document_id is required") {
			t.Errorf("document_get %s: got %+v, want document_id is required after validation", args, r.Error)
		}
	}
	for _, args := range []string{
		`{"mode":"history","limit":5}`,
		`{"mode":"history","document_id":"` + uuid.NewString() + `","limit":50}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "document service unavailable") {
			t.Errorf("document_get %s: got %+v, want document service unavailable", args, r.Error)
		}
	}

	for _, td := range srv.tools {
		if td.Name == "document_get" {
			for _, phrase := range []string{"mode must be one of hit, section, outline, history, relations, full", "limit only with history, include_related only with outline"} {
				if !strings.Contains(td.Description, phrase) {
					t.Errorf("document_get description missing %q", phrase)
				}
			}
		}
	}
	for _, phrase := range []string{"document_get mode must be one of hit, section, outline, history, relations, full", "limit only with history, include_related only with outline"} {
		if !strings.Contains(productManualMarkdown, phrase) {
			t.Errorf("product manual missing %q", phrase)
		}
	}
}

// room_read, conversation_read and conversation_search validate max_body_chars strictly
// (1..4000, default 480) instead of silently clamping out-of-range values.
func TestRoomAndSearchMaxBodyCharsValidation(t *testing.T) {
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

	bad := []struct{ tool, args string }{
		{"room_read", `{"max_body_chars":0}`},
		{"room_read", `{"max_body_chars":-1}`},
		{"room_read", `{"max_body_chars":4001}`},
		{"room_read", `{"full":true,"max_body_chars":0}`},
		{"conversation_read", `{"max_body_chars":0}`},
		{"conversation_read", `{"max_body_chars":-5}`},
		{"conversation_read", `{"max_body_chars":5000}`},
		{"conversation_search", `{"q":"x","max_body_chars":0}`},
		{"conversation_search", `{"q":"x","max_body_chars":-1}`},
		{"conversation_search", `{"q":"x","max_body_chars":4001}`},
		{"conversation_search", `{"q":"x","full":true,"max_body_chars":0}`},
	}
	for _, tc := range bad {
		r := call(tc.tool, tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "max_body_chars must be between 1 and 4000") {
			t.Errorf("%s %s: got %+v, want max_body_chars range error", tc.tool, tc.args, r.Error)
		}
	}

	// Valid bounds pass validation: room_read returns an empty page without a DB.
	for _, args := range []string{`{}`, `{"max_body_chars":1}`, `{"max_body_chars":4000}`, `{"full":true,"max_body_chars":4000}`} {
		if r := call("room_read", args); r.Error != nil || r.Result == nil {
			t.Errorf("room_read %s: got %+v, want empty page", args, r)
		}
	}
	// conversation_search valid bounds reach the DB check instead of failing validation.
	for _, args := range []string{`{"q":"x","max_body_chars":1}`, `{"q":"x","max_body_chars":4000}`, `{"q":"x","full":true,"max_body_chars":4000}`} {
		r := call("conversation_search", args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Errorf("conversation_search %s: got %+v, want db unavailable", args, r.Error)
		}
	}

	want := map[string]string{
		"room_read":           "max_body_chars is 1..4000 (default 480; anything else 400)",
		"conversation_read":   "max_body_chars is 1..4000 (default 480; anything else 400)",
		"conversation_search": "max_body_chars (1..4000, default 480; anything else is rejected with 400",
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
	if !strings.Contains(productManualMarkdown, "max_body_chars 1..4000 default 480") {
		t.Error("product manual missing max_body_chars range")
	}
}

// document_get(mode="hit") requires exactly one chunk selector: passing both chunk_id and
// chunk_ids used to silently ignore chunk_id, and passing neither used to surface a misleading
// "chunk_id must be a valid uuid" (or an empty batch result); blank chunk_ids items were skipped.
func TestDocumentGetHitSelectorValidation(t *testing.T) {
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
			Params: []byte(`{"name":"document_get","arguments":` + args + `}`),
		})
	}
	chunk := uuid.NewString()
	other := uuid.NewString()

	// Both selectors together: rejected instead of silently preferring chunk_ids.
	for _, args := range []string{
		`{"mode":"hit","chunk_id":"` + chunk + `","chunk_ids":["` + other + `"]}`,
		`{"chunk_id":"` + chunk + `","chunk_ids":["` + other + `"]}`,
		`{"mode":"hit","chunk_id":"` + chunk + `","chunk_ids":["` + chunk + `"],"before":1,"max_chars":200}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "chunk_id and chunk_ids cannot be used together") {
			t.Errorf("document_get %s: got %+v, want chunk_id and chunk_ids cannot be used together", args, r.Error)
		}
	}

	// Neither selector: explicit mode=hit without a chunk selector is rejected before any lookup.
	for _, args := range []string{
		`{"mode":"hit"}`,
		`{"mode":"hit","document_id":"` + uuid.NewString() + `"}`,
		`{"mode":"hit","chunk_id":"   "}`,
		`{"mode":"hit","chunk_ids":[]}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "mode=hit requires chunk_id or chunk_ids") {
			t.Errorf("document_get %s: got %+v, want mode=hit requires chunk_id or chunk_ids", args, r.Error)
		}
	}

	// Blank items inside chunk_ids used to be skipped silently.
	for _, args := range []string{
		`{"mode":"hit","chunk_ids":["` + chunk + `",""]}`,
		`{"mode":"hit","chunk_ids":["   "]}`,
		`{"chunk_ids":["` + chunk + `","  "]}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "chunk_ids must not contain empty items") {
			t.Errorf("document_get %s: got %+v, want chunk_ids must not contain empty items", args, r.Error)
		}
	}

	// Precedence: range errors and the batch cap keep winning over selector checks.
	if r := call(`{"mode":"hit","chunk_id":"` + chunk + `","chunk_ids":["` + other + `"],"before":41}`); r.Error == nil || !strings.Contains(r.Error.Message, "before must be between 0 and 40") {
		t.Errorf("before range should win over selector conflict: %+v", r.Error)
	}
	eleven := make([]string, 0, 11)
	for i := 0; i < 11; i++ {
		eleven = append(eleven, `"`+uuid.NewString()+`"`)
	}
	if r := call(`{"mode":"hit","chunk_id":"` + chunk + `","chunk_ids":[` + strings.Join(eleven, ",") + `]}`); r.Error == nil || !strings.Contains(r.Error.Message, "chunk_ids must contain at most 10 items") {
		t.Errorf("batch cap should win over selector conflict: %+v", r.Error)
	}

	// Single selector forms still work: valid single reaches the DB-unavailable branch, valid
	// batch returns the empty-item batch container.
	for _, args := range []string{
		`{"mode":"hit","chunk_id":"` + chunk + `"}`,
		`{"chunk_id":"  ` + chunk + `  "}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "database unavailable") {
			t.Errorf("document_get %s: got %+v, want database unavailable", args, r.Error)
		}
	}
	if r := call(`{"mode":"hit","chunk_ids":["  ` + chunk + `  "]}`); r.Error != nil || r.Result == nil {
		t.Errorf("document_get trimmed batch selector: got %+v", r)
	}

	for _, td := range srv.tools {
		if td.Name == "document_get" {
			for _, phrase := range []string{"mode=hit requires chunk_id or chunk_ids", "chunk_ids must not contain empty items"} {
				if !strings.Contains(td.Description, phrase) {
					t.Errorf("document_get description missing %q", phrase)
				}
			}
		}
	}
	for _, phrase := range []string{"mode='hit' requires chunk_id or chunk_ids (passing both together or neither is rejected with 400)", "chunk_ids must not contain empty items"} {
		if !strings.Contains(productManualMarkdown, phrase) {
			t.Errorf("product manual missing %q", phrase)
		}
	}
}

// q on conversation_search (MCP) and REST message search used to be silently truncated to the
// first 200 runes, while conversation_list accepted unbounded q; an overlong q is now rejected
// with 400 "q must be at most 200 characters" on all four surfaces (REST list/search, MCP
// conversation_list/conversation_search).
func TestConversationQueryMaxRunesValidation(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer"},
		Scopes:       map[string]bool{"knowledge:read": true},
	}
	call := func(name, args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"` + name + `","arguments":` + args + `}`),
		})
	}
	over := strings.Repeat("长", 201)
	exact := strings.Repeat("长", 200)

	for _, args := range []string{
		`{"q":"` + over + `"}`,
		`{"q":"  ` + over + `  "}`,
		`{"q":"` + strings.Repeat("a", 201) + `"}`,
		`{"q":"` + over + `","limit":10}`,
	} {
		r := call("conversation_search", args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "q must be at most 200 characters") {
			t.Errorf("conversation_search %.40s...: got %+v, want q must be at most 200 characters", args, r.Error)
		}
	}
	// Exactly 200 runes (multibyte counted as runes, trimmed) passes validation and reaches the
	// unavailable-database branch in unit tests.
	if r := call("conversation_search", `{"q":"  `+exact+`  "}`); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
		t.Errorf("conversation_search 200 runes: got %+v, want db unavailable after validation", r.Error)
	}
	if r := call("conversation_search", `{"q":"   "}`); r.Error == nil || !strings.Contains(r.Error.Message, "q is required") {
		t.Errorf("conversation_search blank q: got %+v, want q is required", r.Error)
	}

	if _, err := parseConversationListArgs([]byte(`{"q":"` + over + `"}`)); err == nil || !strings.Contains(err.Error(), "q must be at most 200 characters") {
		t.Errorf("parseConversationListArgs overlong q: got %v, want q must be at most 200 characters", err)
	}
	if _, err := parseConversationListArgs([]byte(`{"q":"` + over + `","limit":5}`)); err == nil || !strings.Contains(err.Error(), "q must be at most 200 characters") {
		t.Errorf("parseConversationListArgs overlong q with limit: got %v, want q must be at most 200 characters", err)
	}
	if in, err := parseConversationListArgs([]byte(`{"q":"  ` + exact + `  "}`)); err != nil || utf8.RuneCountInString(in.Query) != 200 {
		t.Errorf("parseConversationListArgs 200-rune q: err=%v runes=%d", err, utf8.RuneCountInString(in.Query))
	}
	if r := call("conversation_list", `{"q":"`+over+`"}`); r.Error == nil || !strings.Contains(r.Error.Message, "q must be at most 200 characters") {
		t.Errorf("conversation_list overlong q: got %+v, want q must be at most 200 characters", r.Error)
	}

	for _, td := range srv.tools {
		switch td.Name {
		case "conversation_search":
			if !strings.Contains(td.Description, "at most 200 characters, longer is rejected with 400") {
				t.Errorf("conversation_search description missing q length contract: %s", td.Description)
			}
		case "conversation_list":
			if !strings.Contains(td.Description, "q (title match; at most 200 characters, longer is rejected with 400)") {
				t.Errorf("conversation_list description missing q length contract: %s", td.Description)
			}
		}
	}
	for _, phrase := range []string{
		"`q` is required and at most 200 characters, longer is rejected with 400",
		"`q` at most 200 characters (longer is rejected with 400)",
	} {
		if !strings.Contains(productManualMarkdown, phrase) {
			t.Errorf("product manual missing %q", phrase)
		}
	}
}

// document_get only accepts private_key/reveal_vaults for modes that read document content
// (hit/section/outline/full); history and relations silently ignored them before. Non-history
// modes now also report "document service unavailable" instead of panicking on a nil doc service.
func TestDocumentGetKeyArgumentScopingAndNilServiceGuard(t *testing.T) {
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
			Params: []byte(`{"name":"document_get","arguments":` + args + `}`),
		})
	}
	docID := uuid.NewString()

	for _, args := range []string{
		`{"mode":"history","document_id":"` + docID + `","private_key":"00aa"}`,
		`{"mode":"history","document_id":"` + docID + `","reveal_vaults":true}`,
		`{"mode":"history","document_id":"` + docID + `","reveal_vaults":false}`,
		`{"mode":"relations","document_id":"` + docID + `","private_key":"00aa"}`,
		`{"mode":"relations","document_id":"` + docID + `","reveal_vaults":true}`,
		`{"mode":"relations","private_key":"00aa"}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "private_key and reveal_vaults are only valid with mode=hit, mode=section, mode=outline, or mode=full") {
			t.Errorf("document_get %s: got %+v, want key arg scoping error", args, r.Error)
		}
	}

	// Blank private_key is treated as absent; content-reading modes accept the key arguments and
	// reach document resolution (which now guards a nil doc service).
	for _, args := range []string{
		`{"mode":"history","document_id":"` + docID + `","private_key":"   "}`,
		`{"mode":"relations","document_id":"` + docID + `"}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "document service unavailable") {
			t.Errorf("document_get %s: got %+v, want document service unavailable", args, r.Error)
		}
	}
	for _, args := range []string{
		`{"mode":"outline","document_id":"` + docID + `","private_key":"00aa"}`,
		`{"mode":"section","document_id":"` + docID + `","reveal_vaults":true}`,
		`{"mode":"full","document_id":"` + docID + `","private_key":"00aa","reveal_vaults":false}`,
		`{"mode":"outline","document_id":"` + docID + `"}`,
		`{"mode":"full","document_id":"` + docID + `"}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "document service unavailable") {
			t.Errorf("document_get %s: got %+v, want document service unavailable", args, r.Error)
		}
	}
	// Missing document_id is still reported before the service check.
	for _, args := range []string{`{"mode":"outline","private_key":"00aa"}`, `{"mode":"full","reveal_vaults":true}`} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "document_id is required") {
			t.Errorf("document_get %s: got %+v, want document_id is required", args, r.Error)
		}
	}

	for _, td := range srv.tools {
		if td.Name == "document_get" && !strings.Contains(td.Description, "private_key/reveal_vaults only with hit, section, outline, or full (otherwise 400)") {
			t.Errorf("document_get description missing key arg scoping contract: %s", td.Description)
		}
	}
	if !strings.Contains(productManualMarkdown, "private_key/reveal_vaults only with hit, section, outline, or full (otherwise 400)") {
		t.Errorf("product manual missing document_get key arg scoping contract")
	}
}

// memory_recall accepts scope_id as an optional UUID filter (schema + runtime): a malformed or
// non-string scope_id is rejected with 400 before the service check, while omitted/blank/null
// values are treated as "no filter" and reach the nil memory service guard.
func TestMemoryRecallScopeIDValidation(t *testing.T) {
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
			Params: []byte(`{"name":"memory_recall","arguments":` + args + `}`),
		})
	}

	for _, args := range []string{
		`{"scope_id":"not-a-uuid"}`,
		`{"scope_id":"123"}`,
		`{"scope_id":"00000000-0000-0000-0000-00000000000g"}`,
		`{"scope_id":123}`,
		`{"scope_id":true}`,
		`{"scope_type":"workspace","scope_id":"bad uuid"}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "scope_id must be a valid uuid") {
			t.Errorf("memory_recall %s: got %+v, want scope_id must be a valid uuid", args, r.Error)
		}
	}

	// Limit validation keeps priority over scope_id validation.
	if r := call(`{"limit":0,"scope_id":"bad"}`); r.Error == nil || !strings.Contains(r.Error.Message, "limit must be between 1 and 30") {
		t.Errorf("memory_recall limit+scope_id: got %+v, want limit must be between 1 and 30", r.Error)
	}

	valid := uuid.NewString()
	for _, args := range []string{
		`{}`,
		`{"scope_id":""}`,
		`{"scope_id":"   "}`,
		`{"scope_id":null}`,
		`{"scope_id":"` + valid + `"}`,
		`{"scope_id":"  ` + valid + `  ","scope_type":"workspace","epistemic_filter":"confirmed_only"}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "memory service unavailable") {
			t.Errorf("memory_recall %s: got %+v, want memory service unavailable", args, r.Error)
		}
	}

	for _, td := range srv.tools {
		if td.Name != "memory_recall" {
			continue
		}
		if !strings.Contains(td.Description, "scope_type/scope_id/epistemic_filter") {
			t.Errorf("memory_recall description missing scope_id contract: %s", td.Description)
		}
		props, _ := td.InputSchema["properties"].(map[string]any)
		if _, ok := props["scope_id"]; !ok {
			t.Errorf("memory_recall input schema missing scope_id property: %+v", td.InputSchema)
		}
	}
}

// memory_recall validates scope_type (user|workspace|space|task) and epistemic_filter
// (confirmed_only|all) as closed enums: unknown or non-string values are rejected with 400
// before the service check; omitted/blank/null mean "no filter"; limit and scope_id keep
// priority over the enum checks.
func TestMemoryRecallEnumValidation(t *testing.T) {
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
			Params: []byte(`{"name":"memory_recall","arguments":` + args + `}`),
		})
	}
	wantScopeType := "scope_type must be one of user, workspace, space, task"
	wantEpistemic := "epistemic_filter must be one of confirmed_only, all"
	for _, args := range []string{
		`{"scope_type":"org"}`,
		`{"scope_type":"tenant"}`,
		`{"scope_type":"project"}`,
		`{"scope_type":"WORKSPACE"}`,
		`{"scope_type":123}`,
		`{"scope_type":true}`,
		`{"scope_type":["workspace"]}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, wantScopeType) {
			t.Errorf("memory_recall %s: got %+v, want %s", args, r.Error, wantScopeType)
		}
	}
	for _, args := range []string{
		`{"epistemic_filter":"confirmed"}`,
		`{"epistemic_filter":"inferred"}`,
		`{"epistemic_filter":"ALL"}`,
		`{"epistemic_filter":1}`,
		`{"epistemic_filter":false}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, wantEpistemic) {
			t.Errorf("memory_recall %s: got %+v, want %s", args, r.Error, wantEpistemic)
		}
	}

	// Precedence: limit > scope_id > scope_type > epistemic_filter.
	if r := call(`{"limit":0,"scope_id":"bad","scope_type":"bad","epistemic_filter":"bad"}`); r.Error == nil || !strings.Contains(r.Error.Message, "limit must be between 1 and 30") {
		t.Errorf("memory_recall limit precedence: got %+v", r.Error)
	}
	if r := call(`{"scope_id":"bad","scope_type":"bad","epistemic_filter":"bad"}`); r.Error == nil || !strings.Contains(r.Error.Message, "scope_id must be a valid uuid") {
		t.Errorf("memory_recall scope_id precedence: got %+v", r.Error)
	}
	if r := call(`{"scope_type":"bad","epistemic_filter":"bad"}`); r.Error == nil || !strings.Contains(r.Error.Message, wantScopeType) {
		t.Errorf("memory_recall scope_type precedence: got %+v", r.Error)
	}

	// Blank, null and every allowed value are treated as "no filter"/valid and reach the nil
	// memory service guard.
	for _, args := range []string{
		`{"scope_type":""}`,
		`{"scope_type":"   "}`,
		`{"scope_type":null}`,
		`{"epistemic_filter":""}`,
		`{"epistemic_filter":"   "}`,
		`{"epistemic_filter":null}`,
		`{"scope_type":"user"}`,
		`{"scope_type":" workspace "}`,
		`{"scope_type":"space"}`,
		`{"scope_type":"task"}`,
		`{"epistemic_filter":"confirmed_only"}`,
		`{"epistemic_filter":"all"}`,
		`{"scope_type":"space","epistemic_filter":"all"}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, "memory service unavailable") {
			t.Errorf("memory_recall %s: got %+v, want memory service unavailable", args, r.Error)
		}
	}

	for _, td := range srv.tools {
		if td.Name != "memory_recall" {
			continue
		}
		for _, want := range []string{
			"scope_type must be one of user, workspace, space, task (anything else is rejected with 400)",
			"epistemic_filter must be one of confirmed_only, all (anything else is rejected with 400)",
		} {
			if !strings.Contains(td.Description, want) {
				t.Errorf("memory_recall description missing %q: %s", want, td.Description)
			}
		}
	}
}

// memory_remember validates memory_type, scope_type and source_type as closed enums (matching
// the agent_memories CHECK constraints): bad or non-string values are rejected with 400 before
// the service check, while omitted/blank fields take their defaults and reach the nil memory
// service guard instead of panicking on it.
func TestMemoryRememberEnumValidation(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer"},
		Scopes:       map[string]bool{"knowledge:read": true, "knowledge:write": true},
	}
	call := func(args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"memory_remember","arguments":` + args + `}`),
		})
	}
	base := `"canonical_key":"k","content":{"v":"x"}`
	wantMemoryType := "memory_type must be one of episodic, semantic, procedural, contextual"
	wantScopeType := "scope_type must be one of user, workspace, space, task"
	wantSourceType := "source_type must be one of user_explicit, agent_inferred, document_extract, task_event"

	for _, args := range []string{
		`{"memory_type":"decision",` + base + `}`,
		`{"memory_type":"rule",` + base + `}`,
		`{"memory_type":"SEMANTIC",` + base + `}`,
		`{"memory_type":"   ",` + base + `}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, wantMemoryType) {
			t.Errorf("memory_remember %s: got %+v, want %s", args, r.Error, wantMemoryType)
		}
	}
	for _, args := range []string{
		`{"scope_type":"project",` + base + `}`,
		`{"scope_type":"org",` + base + `}`,
		`{"scope_type":"USER",` + base + `}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, wantScopeType) {
			t.Errorf("memory_remember %s: got %+v, want %s", args, r.Error, wantScopeType)
		}
	}
	for _, args := range []string{
		`{"source_type":"agent",` + base + `}`,
		`{"source_type":"user",` + base + `}`,
		`{"source_type":"AGENT_INFERRED",` + base + `}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, wantSourceType) {
			t.Errorf("memory_remember %s: got %+v, want %s", args, r.Error, wantSourceType)
		}
	}

	// Precedence: memory_type > scope_type > source_type.
	if r := call(`{"memory_type":"bad","scope_type":"bad","source_type":"bad",` + base + `}`); r.Error == nil || !strings.Contains(r.Error.Message, wantMemoryType) {
		t.Errorf("memory_remember memory_type precedence: got %+v", r.Error)
	}
	if r := call(`{"scope_type":"bad","source_type":"bad",` + base + `}`); r.Error == nil || !strings.Contains(r.Error.Message, wantScopeType) {
		t.Errorf("memory_remember scope_type precedence: got %+v", r.Error)
	}
	// Enum validation runs after the writer profile gate and JSON decoding, and reports before
	// the service guard: a valid payload with the nil service yields 503 instead of a panic.
	if r := call(`{"memory_type":"bad"}`); r.Error == nil || !strings.Contains(r.Error.Message, wantMemoryType) {
		t.Errorf("memory_remember missing canonical_key with bad enum: got %+v, want %s", r.Error, wantMemoryType)
	}
	if r := call(`{"memory_type":123,` + base + `}`); r.Error == nil {
		t.Errorf("memory_remember non-string memory_type: expected error")
	}
	for _, args := range []string{
		`{` + base + `}`,
		`{"memory_type":"episodic",` + base + `}`,
		`{"memory_type":"semantic",` + base + `}`,
		`{"memory_type":"procedural",` + base + `}`,
		`{"memory_type":"contextual",` + base + `}`,
		`{"scope_type":"user",` + base + `}`,
		`{"scope_type":"workspace",` + base + `}`,
		`{"scope_type":"space","scope_id":"` + uuid.NewString() + `",` + base + `}`,
		`{"scope_type":"task",` + base + `}`,
		`{"source_type":"user_explicit",` + base + `}`,
		`{"source_type":"agent_inferred",` + base + `}`,
		`{"source_type":"document_extract",` + base + `}`,
		`{"source_type":"task_event",` + base + `}`,
		`{"memory_type":" semantic ","scope_type":" workspace ","source_type":" document_extract ",` + base + `}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, "memory service unavailable") {
			t.Errorf("memory_remember %s: got %+v, want memory service unavailable", args, r.Error)
		}
	}

	for _, td := range srv.tools {
		if td.Name != "memory_remember" {
			continue
		}
		for _, want := range []string{
			"memory_type is one of episodic, semantic, procedural, contextual (default semantic)",
			"scope_type is one of user, workspace, space, task (default user)",
			"source_type is one of user_explicit, agent_inferred, document_extract, task_event (default agent_inferred)",
			"any other enum value is rejected with 400",
		} {
			if !strings.Contains(td.Description, want) {
				t.Errorf("memory_remember description missing %q: %s", want, td.Description)
			}
		}
		props, _ := td.InputSchema["properties"].(map[string]any)
		for _, prop := range []string{"memory_type", "scope_type", "scope_id", "source_type"} {
			if _, ok := props[prop]; !ok {
				t.Errorf("memory_remember input schema missing %s property: %+v", prop, td.InputSchema)
			}
		}
	}
}

// memory_recall query and template_list q are free-text keyword filters bounded to 200 runes
// after trimming (multibyte-safe), mirroring REST ?q=: non-string values are rejected with 400
// instead of being silently dropped, overlong values are rejected before any DB/service access,
// and valid values still reach the nil memory service guard / official catalog listing.
func TestMemoryRecallQueryAndTemplateListQValidation(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer"},
		Scopes:       map[string]bool{"knowledge:read": true, "knowledge:write": true},
	}
	call := func(name, args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"` + name + `","arguments":` + args + `}`),
		})
	}
	exact := strings.Repeat("记", 200)
	over := strings.Repeat("a", 201)
	wantQueryStr := "query must be a string"
	wantQueryLen := "query must be at most 200 characters"
	wantQStr := "q must be a string"
	wantQLen := "q must be at most 200 characters"

	// memory_recall: non-string query is rejected instead of silently dropped.
	for _, args := range []string{`{"query":123}`, `{"query":true}`, `{"query":["x"]}`, `{"query":{"a":1}}`} {
		if r := call("memory_recall", args); r.Error == nil || !strings.Contains(r.Error.Message, wantQueryStr) {
			t.Errorf("memory_recall %s: got %+v, want %s", args, r.Error, wantQueryStr)
		}
	}
	// Overlong after trimming (bytes vs runes, multibyte, padded) is rejected with 400.
	for _, args := range []string{
		`{"query":"` + over + `"}`,
		`{"query":"  ` + over + `  "}`,
		`{"query":"` + exact + `x"}`,
		`{"query":"  ` + exact + `x  "}`,
		`{"query":"` + strings.Repeat("记", 201) + `"}`,
	} {
		if r := call("memory_recall", args); r.Error == nil || !strings.Contains(r.Error.Message, wantQueryLen) {
			t.Errorf("memory_recall %s: got %+v, want %s", args, r.Error, wantQueryLen)
		}
	}
	// Precedence: limit > scope_id > scope_type > epistemic_filter > query type > query length.
	if r := call("memory_recall", `{"limit":0,"query":"`+over+`"}`); r.Error == nil || !strings.Contains(r.Error.Message, "limit must be between 1 and 30") {
		t.Errorf("memory_recall limit precedence: got %+v", r.Error)
	}
	if r := call("memory_recall", `{"scope_type":"bad","query":"`+over+`"}`); r.Error == nil || !strings.Contains(r.Error.Message, "scope_type must be one of") {
		t.Errorf("memory_recall scope_type precedence: got %+v", r.Error)
	}
	if r := call("memory_recall", `{"epistemic_filter":"bad","query":123}`); r.Error == nil || !strings.Contains(r.Error.Message, "epistemic_filter must be one of") {
		t.Errorf("memory_recall epistemic_filter precedence: got %+v", r.Error)
	}
	if r := call("memory_recall", `{"query":123}`); r.Error == nil || !strings.Contains(r.Error.Message, wantQueryStr) {
		t.Errorf("memory_recall query type precedence: got %+v", r.Error)
	}
	// Valid, blank, null and exactly 200 runes (after trim) pass and hit the nil service guard.
	for _, args := range []string{
		`{}`,
		`{"query":null}`,
		`{"query":""}`,
		`{"query":"   "}`,
		`{"query":"deploy"}`,
		`{"query":"  ` + exact + `  "}`,
		`{"query":"  ` + exact + `  ","limit":30}`,
	} {
		if r := call("memory_recall", args); r.Error == nil || !strings.Contains(r.Error.Message, "memory service unavailable") {
			t.Errorf("memory_recall %s: got %+v, want memory service unavailable", args, r.Error)
		}
	}

	// template_list: same strict q handling, validated after scope/limit/offset.
	for _, args := range []string{
		`{"scope":"official","q":123}`,
		`{"scope":"official","q":true}`,
		`{"scope":"official","q":["x"]}`,
	} {
		if r := call("template_list", args); r.Error == nil || !strings.Contains(r.Error.Message, wantQStr) {
			t.Errorf("template_list %s: got %+v, want %s", args, r.Error, wantQStr)
		}
	}
	for _, args := range []string{
		`{"scope":"official","q":"` + over + `"}`,
		`{"scope":"official","q":"  ` + exact + `x  "}`,
		`{"scope":"official","q":"` + strings.Repeat("评", 201) + `"}`,
	} {
		if r := call("template_list", args); r.Error == nil || !strings.Contains(r.Error.Message, wantQLen) {
			t.Errorf("template_list %s: got %+v, want %s", args, r.Error, wantQLen)
		}
	}
	if r := call("template_list", `{"scope":"bogus","q":"`+over+`"}`); r.Error == nil || !strings.Contains(r.Error.Message, "scope must be all, mine, org, or official") {
		t.Errorf("template_list scope precedence: got %+v", r.Error)
	}
	if r := call("template_list", `{"scope":"official","limit":0,"q":"`+over+`"}`); r.Error == nil || !strings.Contains(r.Error.Message, "limit must be between 1 and 100") {
		t.Errorf("template_list limit precedence: got %+v", r.Error)
	}
	if r := call("template_list", `{"scope":"official","offset":-1,"q":"`+over+`"}`); r.Error == nil || !strings.Contains(r.Error.Message, "offset must be greater than or equal to 0") {
		t.Errorf("template_list offset precedence: got %+v", r.Error)
	}
	for _, args := range []string{
		`{"scope":"official"}`,
		`{"scope":"official","q":null}`,
		`{"scope":"official","q":""}`,
		`{"scope":"official","q":"   "}`,
		`{"scope":"official","q":"评审"}`,
		`{"scope":"official","q":"  ` + exact + `  "}`,
	} {
		if r := call("template_list", args); r.Error != nil {
			t.Errorf("template_list %s: unexpected error %+v", args, r.Error)
		}
	}

	for _, td := range srv.tools {
		switch td.Name {
		case "memory_recall":
			if want := "query is a free-text keyword filter of at most 200 characters (non-string or longer is rejected with 400)"; !strings.Contains(td.Description, want) {
				t.Errorf("memory_recall description missing %q: %s", want, td.Description)
			}
		case "template_list":
			if want := "q is a free-text keyword filter of at most 200 characters (non-string or longer is rejected with 400)"; !strings.Contains(td.Description, want) {
				t.Errorf("template_list description missing %q: %s", want, td.Description)
			}
		}
	}
}

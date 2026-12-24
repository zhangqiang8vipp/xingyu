package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// MCP template_list mirrors REST GET /api/v1/workflow-templates: category is optional,
// trimmed/lowercased, and non-string or values not matching [a-z0-9][a-z0-9_-]{0,31}
// are rejected with 400 before any DB access.
func TestTemplateListCategoryValidation(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := templateTestPC()
	call := func(args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"template_list","arguments":` + args + `}`),
		})
	}

	invalidStrings := []string{"bad cat", "a/b", "-leading", "_leading", "eng.ops", "中文", strings.Repeat("a", 33), "  bad cat  "}
	for _, cat := range invalidStrings {
		raw, _ := json.Marshal(cat)
		resp := call(`{"scope":"official","category":` + string(raw) + `}`)
		if resp.Error == nil || !strings.Contains(resp.Error.Message, "category must match [a-z0-9][a-z0-9_-]{0,31}") {
			t.Errorf("category=%q: expected category validation error, got %+v", cat, resp.Error)
		}
	}
	for _, rawCat := range []string{`123`, `true`, `[]`, `{"x":1}`} {
		resp := call(`{"scope":"official","category":` + rawCat + `}`)
		if resp.Error == nil || !strings.Contains(resp.Error.Message, "category must be a string") {
			t.Errorf("category=%s: expected non-string error, got %+v", rawCat, resp.Error)
		}
	}

	parse := func(resp RPCResponse) (int, int) {
		var out struct {
			Templates []map[string]any `json:"templates"`
			Total     int              `json:"total"`
		}
		if err := json.Unmarshal([]byte(toolResultText(resp)), &out); err != nil {
			t.Fatalf("invalid template_list payload: %v (%s)", err, toolResultText(resp))
		}
		return len(out.Templates), out.Total
	}

	// Blank / omitted category lists all official templates.
	for _, args := range []string{`{"scope":"official"}`, `{"scope":"official","category":""}`, `{"scope":"official","category":"   "}`, `{"scope":"official","category":null}`} {
		resp := call(args)
		if resp.Error != nil {
			t.Fatalf("%s failed: %+v", args, resp.Error)
		}
		if n, total := parse(resp); n != 5 || total != 5 {
			t.Errorf("%s: len=%d total=%d, want 5/5", args, n, total)
		}
	}
	// Trimmed + lowercased values match.
	resp := call(`{"scope":"official","category":"  ENGINEERING "}`)
	if resp.Error != nil {
		t.Fatalf("uppercase category failed: %+v", resp.Error)
	}
	if n, total := parse(resp); n != 2 || total != 2 {
		t.Fatalf("uppercase category: len=%d total=%d, want 2/2", n, total)
	}
	// Valid but unknown category yields an empty page.
	resp = call(`{"scope":"official","category":"unknown-cat"}`)
	if resp.Error != nil {
		t.Fatalf("unknown category failed: %+v", resp.Error)
	}
	if n, total := parse(resp); n != 0 || total != 0 {
		t.Fatalf("unknown category: len=%d total=%d, want 0/0", n, total)
	}
	// 32-character boundary accepted.
	if resp := call(`{"scope":"official","category":"` + strings.Repeat("a", 32) + `"}`); resp.Error != nil {
		t.Fatalf("32-char category should be accepted: %+v", resp.Error)
	}
}

func TestTemplateListDescriptionDocumentsCategoryValidation(t *testing.T) {
	var desc string
	for _, td := range workflowTemplateTools() {
		if td.Name == "template_list" {
			desc = td.Description
		}
	}
	for _, want := range []string{
		"category is an optional filter that is trimmed and lowercased",
		"not matching [a-z0-9][a-z0-9_-]{0,31} is rejected with 400",
	} {
		if !strings.Contains(desc, want) {
			t.Errorf("template_list description missing %q: %s", want, desc)
		}
	}
	if !strings.Contains(productManualMarkdown, "category is optional and trimmed/lowercased") ||
		!strings.Contains(productManualMarkdown, "not matching [a-z0-9][a-z0-9_-]{0,31} is rejected with 400") {
		t.Error("product manual templates section missing category filter validation note")
	}
}

package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func templateTestPC(profiles ...string) *domain.PrincipalContext {
	if len(profiles) == 0 {
		profiles = []string{"reader", "writer", "publisher", "admin"}
	}
	return &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: profiles,
		Scopes:       map[string]bool{"knowledge:read": true, "knowledge:write": true},
	}
}

func TestWorkflowTemplateToolsAdvertisedInTemplatesToolset(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := templateTestPC()

	// Default core toolset must NOT include template tools (keeps core at 11).
	def := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/list"})
	coreTools := def.Result.(map[string]any)["tools"].([]ToolDef)
	for _, td := range coreTools {
		if strings.HasPrefix(td.Name, "template_") {
			t.Fatalf("template tool %q must not be in default core set", td.Name)
		}
	}

	resp := srv.Dispatch(WithToolset(context.Background(), "templates"), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("2"), Method: "tools/list"})
	tools := resp.Result.(map[string]any)["tools"].([]ToolDef)
	if len(tools) != 3 {
		t.Fatalf("expected 3 templates toolset tools, got %d", len(tools))
	}
	byName := map[string]ToolDef{}
	for _, td := range tools {
		byName[td.Name] = td
		if !strings.Contains(strings.ToLower(td.Description), "use ") {
			t.Fatalf("tool %q description should explain when to use it", td.Name)
		}
	}
	if byName["template_list"].Profile != "reader" || byName["template_get"].Profile != "reader" || byName["template_apply"].Profile != "writer" {
		t.Fatalf("unexpected profiles: %+v", byName)
	}
	if ro, _ := byName["template_list"].Annotations["readOnlyHint"].(bool); !ro {
		t.Fatal("template_list should be readOnlyHint=true")
	}
	if ro, _ := byName["template_apply"].Annotations["readOnlyHint"].(bool); ro {
		t.Fatal("template_apply must not be readOnlyHint=true")
	}

	// Reader-only principal sees list/get but not apply.
	reader := templateTestPC("reader")
	rd := srv.Dispatch(WithToolset(context.Background(), "templates"), reader, RPCRequest{JSONRPC: "2.0", ID: []byte("3"), Method: "tools/list"})
	rdTools := rd.Result.(map[string]any)["tools"].([]ToolDef)
	if len(rdTools) != 2 {
		t.Fatalf("reader should see 2 template tools, got %d", len(rdTools))
	}
}

func TestTemplateListAndGetBuiltinWithoutDB(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := templateTestPC()

	resp := srv.Dispatch(context.Background(), pc, RPCRequest{
		JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
		Params: []byte(`{"name":"template_list","arguments":{"scope":"official"}}`),
	})
	if resp.Error != nil {
		t.Fatalf("template_list failed: %+v", resp.Error)
	}
	text := toolResultText(resp)
	var list struct {
		Templates []map[string]any `json:"templates"`
		Total     int              `json:"total"`
	}
	if err := json.Unmarshal([]byte(text), &list); err != nil {
		t.Fatalf("invalid list payload: %v (%s)", err, text)
	}
	if list.Total != 5 || len(list.Templates) != 5 {
		t.Fatalf("expected 5 official templates, got total=%d len=%d", list.Total, len(list.Templates))
	}
	first := list.Templates[0]
	if first["kind"] != "builtin" || first["id"] == "" {
		t.Fatalf("unexpected first template: %+v", first)
	}
	if _, hasDef := first["definition"]; hasDef {
		t.Fatal("list entries should be compact (no definition)")
	}

	// Bad scope is rejected.
	bad := srv.Dispatch(context.Background(), pc, RPCRequest{
		JSONRPC: "2.0", ID: []byte("2"), Method: "tools/call",
		Params: []byte(`{"name":"template_list","arguments":{"scope":"bogus"}}`),
	})
	if bad.Error == nil || !strings.Contains(bad.Error.Message, "scope must be") {
		t.Fatalf("expected scope validation error, got %+v", bad.Error)
	}

	// Builtin get returns full definition.
	get := srv.Dispatch(context.Background(), pc, RPCRequest{
		JSONRPC: "2.0", ID: []byte("3"), Method: "tools/call",
		Params: []byte(`{"name":"template_get","arguments":{"id":"builtin:code-review"}}`),
	})
	if get.Error != nil {
		t.Fatalf("template_get failed: %+v", get.Error)
	}
	var got struct {
		Template struct {
			ID         string `json:"id"`
			Definition struct {
				SystemPrompt string   `json:"system_prompt"`
				Variables    []string `json:"variables"`
				Steps        []struct {
					Title string `json:"title"`
				} `json:"steps"`
			} `json:"definition"`
		} `json:"template"`
	}
	if err := json.Unmarshal([]byte(toolResultText(get)), &got); err != nil {
		t.Fatalf("invalid get payload: %v", err)
	}
	if got.Template.ID != "builtin:code-review" || len(got.Template.Definition.Steps) != 3 {
		t.Fatalf("unexpected template detail: %+v", got.Template)
	}
	if len(got.Template.Definition.Variables) != 2 {
		t.Fatalf("expected 2 variables, got %+v", got.Template.Definition.Variables)
	}

	// Non-builtin id must be a uuid; unknown template id without DB → not found.
	badID := srv.Dispatch(context.Background(), pc, RPCRequest{
		JSONRPC: "2.0", ID: []byte("4"), Method: "tools/call",
		Params: []byte(`{"name":"template_get","arguments":{"id":"nope"}}`),
	})
	if badID.Error == nil || !strings.Contains(badID.Error.Message, "builtin key or uuid") {
		t.Fatalf("expected uuid validation error, got %+v", badID.Error)
	}
	notFound := srv.Dispatch(context.Background(), pc, RPCRequest{
		JSONRPC: "2.0", ID: []byte("5"), Method: "tools/call",
		Params: []byte(`{"name":"template_get","arguments":{"id":"` + uuid.NewString() + `"}}`),
	})
	if notFound.Error == nil || !strings.Contains(notFound.Error.Message, "template not found") {
		t.Fatalf("expected not found, got %+v", notFound.Error)
	}
}

func TestTemplateApplyValidationWithoutDB(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := templateTestPC()

	// Reader-only principal cannot call template_apply even directly.
	reader := templateTestPC("reader")
	readerDenied := srv.Dispatch(context.Background(), reader, RPCRequest{
		JSONRPC: "2.0", ID: []byte("0"), Method: "tools/call",
		Params: []byte(`{"name":"template_apply","arguments":{"id":"builtin:meeting-notes","variables":{"topic":"x"}}}`),
	})
	if readerDenied.Error == nil || !strings.Contains(readerDenied.Error.Message, "writer profile required") {
		t.Fatalf("expected writer profile error, got %+v", readerDenied.Error)
	}

	// Missing variables are reported before DB access.
	resp := srv.Dispatch(context.Background(), pc, RPCRequest{
		JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
		Params: []byte(`{"name":"template_apply","arguments":{"id":"builtin:release-checklist","variables":{"service":"engine"}}}`),
	})
	if resp.Error == nil || !strings.Contains(resp.Error.Message, "missing template variables") || !strings.Contains(resp.Error.Message, "version") {
		t.Fatalf("expected missing variables error, got %+v", resp.Error)
	}

	// Unknown id format rejected.
	bad := srv.Dispatch(context.Background(), pc, RPCRequest{
		JSONRPC: "2.0", ID: []byte("2"), Method: "tools/call",
		Params: []byte(`{"name":"template_apply","arguments":{"id":"bogus"}}`),
	})
	if bad.Error == nil || !strings.Contains(bad.Error.Message, "builtin key or uuid") {
		t.Fatalf("expected id validation error, got %+v", bad.Error)
	}

	// Invalid variable names rejected.
	badVar := srv.Dispatch(context.Background(), pc, RPCRequest{
		JSONRPC: "2.0", ID: []byte("3"), Method: "tools/call",
		Params: []byte(`{"name":"template_apply","arguments":{"id":"builtin:meeting-notes","variables":{"Bad Name":"x"}}}`),
	})
	if badVar.Error == nil || !strings.Contains(badVar.Error.Message, "variable names must match") {
		t.Fatalf("expected variable name validation error, got %+v", badVar.Error)
	}

	// With valid variables, no DB yields a clean 503 unavailable error.
	unavail := srv.Dispatch(context.Background(), pc, RPCRequest{
		JSONRPC: "2.0", ID: []byte("4"), Method: "tools/call",
		Params: []byte(`{"name":"template_apply","arguments":{"id":"builtin:meeting-notes","variables":{"topic":"Q4 roadmap"}}}`),
	})
	if unavail.Error == nil || !strings.Contains(unavail.Error.Message, "db unavailable") {
		t.Fatalf("expected db unavailable error, got %+v", unavail.Error)
	}
}

func toolResultText(resp RPCResponse) string {
	res, ok := resp.Result.(map[string]any)
	if !ok {
		return ""
	}
	content, _ := res["content"].([]map[string]any)
	if len(content) == 0 {
		return ""
	}
	s, _ := content[0]["text"].(string)
	return s
}

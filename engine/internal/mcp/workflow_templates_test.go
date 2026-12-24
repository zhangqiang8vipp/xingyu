package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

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
	if len(tools) != 7 {
		t.Fatalf("expected 7 templates toolset tools, got %d", len(tools))
	}
	byName := map[string]ToolDef{}
	for _, td := range tools {
		byName[td.Name] = td
		if !strings.Contains(strings.ToLower(td.Description), "use ") {
			t.Fatalf("tool %q description should explain when to use it", td.Name)
		}
	}
	if byName["template_list"].Profile != "reader" || byName["template_get"].Profile != "reader" {
		t.Fatalf("unexpected reader profiles: %+v", byName)
	}
	for _, name := range []string{"template_apply", "template_create", "template_update", "template_delete", "template_run"} {
		if byName[name].Profile != "writer" {
			t.Fatalf("%s should require writer profile, got %q", name, byName[name].Profile)
		}
		if ro, _ := byName[name].Annotations["readOnlyHint"].(bool); ro {
			t.Fatalf("%s must not be readOnlyHint=true", name)
		}
	}
	if ro, _ := byName["template_list"].Annotations["readOnlyHint"].(bool); !ro {
		t.Fatal("template_list should be readOnlyHint=true")
	}

	// Reader-only principal sees list/get but no write tools.
	reader := templateTestPC("reader")
	rd := srv.Dispatch(WithToolset(context.Background(), "templates"), reader, RPCRequest{JSONRPC: "2.0", ID: []byte("3"), Method: "tools/list"})
	rdTools := rd.Result.(map[string]any)["tools"].([]ToolDef)
	if len(rdTools) != 2 {
		t.Fatalf("reader should see 2 template tools, got %d", len(rdTools))
	}
}

func TestTemplateWriteValidationWithoutDB(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := templateTestPC()
	call := func(id, params string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte(id), Method: "tools/call", Params: []byte(params)})
	}
	// Reader-only principal is denied on every write tool.
	reader := templateTestPC("reader")
	for _, params := range []string{
		`{"name":"template_create","arguments":{"name":"x","definition":{"steps":[{"title":"a","prompt":"b"}]}}}`,
		`{"name":"template_update","arguments":{"id":"` + uuid.NewString() + `"}}`,
		`{"name":"template_delete","arguments":{"id":"` + uuid.NewString() + `"}}`,
		`{"name":"template_run","arguments":{"action":"start","template_id":"builtin:code-review","conversation_id":"` + uuid.NewString() + `"}}`,
	} {
		denied := srv.Dispatch(context.Background(), reader, RPCRequest{JSONRPC: "2.0", ID: []byte("0"), Method: "tools/call", Params: []byte(params)})
		if denied.Error == nil || !strings.Contains(denied.Error.Message, "writer profile required") {
			t.Fatalf("expected writer profile error for %s, got %+v", params, denied.Error)
		}
	}

	// template_create: meta, visibility and definition validation run before DB access.
	cases := []struct {
		args string
		want string
	}{
		{`{"name":"","definition":{"system_prompt":"hi"}}`, "name is required"},
		{`{"name":"x","visibility":"public","definition":{"system_prompt":"hi"}}`, "visibility must be org or private"},
		{`{"name":"x"}`, "definition is required"},
		{`{"name":"x","definition":{"steps":[]} }`, "definition requires system_prompt or at least one step"},
		{`{"name":"x","definition":{"steps":[{"title":"a","prompt":""}]}}`, "step 1 prompt is required"},
		{`{"name":"x","definition":{"system_prompt":"hi"}}`, "db unavailable"},
	}
	for i, c := range cases {
		resp := call("c"+string(rune('0'+i)), `{"name":"template_create","arguments":`+c.args+`}`)
		if resp.Error == nil || !strings.Contains(resp.Error.Message, c.want) {
			t.Fatalf("template_create %s: want %q, got %+v", c.args, c.want, resp.Error)
		}
	}

	// template_update: built-ins are read-only, id format and visibility/status validated.
	for i, c := range []struct {
		args string
		want string
	}{
		{`{"id":"builtin:code-review","name":"x"}`, "built-in templates are read-only"},
		{`{"id":"nope"}`, "template id must be a uuid"},
		{`{}`, "id is required"},
		{`{"id":"` + uuid.NewString() + `","visibility":"public"}`, "db unavailable"},
	} {
		resp := call("u"+string(rune('0'+i)), `{"name":"template_update","arguments":`+c.args+`}`)
		if resp.Error == nil || !strings.Contains(resp.Error.Message, c.want) {
			t.Fatalf("template_update %s: want %q, got %+v", c.args, c.want, resp.Error)
		}
	}

	// template_delete: same read-only / validation rules.
	for i, c := range []struct {
		args string
		want string
	}{
		{`{"id":"builtin:meeting-notes"}`, "built-in templates are read-only"},
		{`{"id":"nope"}`, "template id must be a uuid"},
		{`{}`, "id is required"},
		{`{"id":"` + uuid.NewString() + `"}`, "db unavailable"},
	} {
		resp := call("d"+string(rune('0'+i)), `{"name":"template_delete","arguments":`+c.args+`}`)
		if resp.Error == nil || !strings.Contains(resp.Error.Message, c.want) {
			t.Fatalf("template_delete %s: want %q, got %+v", c.args, c.want, resp.Error)
		}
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

func TestTemplateListLimitAndOffsetValidation(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := templateTestPC()
	call := func(args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"template_list","arguments":` + args + `}`),
		})
	}
	for _, args := range []string{`{"scope":"official","limit":0}`, `{"scope":"official","limit":-1}`, `{"scope":"official","limit":101}`, `{"scope":"official","limit":500}`} {
		if resp := call(args); resp.Error == nil || !strings.Contains(resp.Error.Message, "limit must be between 1 and 100") {
			t.Fatalf("expected limit validation error for %s, got %+v", args, resp.Error)
		}
	}
	if resp := call(`{"scope":"official","offset":-1}`); resp.Error == nil || !strings.Contains(resp.Error.Message, "offset must be greater than or equal to 0") {
		t.Fatalf("expected offset validation error, got %+v", resp.Error)
	}
	var page struct {
		Templates []map[string]any `json:"templates"`
		Total     int              `json:"total"`
		Limit     int              `json:"limit"`
		Offset    int              `json:"offset"`
	}
	if err := json.Unmarshal([]byte(toolResultText(call(`{"scope":"official"}`))), &page); err != nil || page.Limit != 50 || page.Offset != 0 || page.Total != 5 {
		t.Fatalf("default page = %+v, err = %v", page, err)
	}
	if err := json.Unmarshal([]byte(toolResultText(call(`{"scope":"official","limit":1,"offset":2}`))), &page); err != nil || page.Limit != 1 || page.Offset != 2 || len(page.Templates) != 1 {
		t.Fatalf("paged page = %+v, err = %v", page, err)
	}
	if err := json.Unmarshal([]byte(toolResultText(call(`{"scope":"official","limit":100}`))), &page); err != nil || page.Limit != 100 || len(page.Templates) != 5 {
		t.Fatalf("max page = %+v, err = %v", page, err)
	}
}

func TestTemplateRunValidationAndStatus(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := templateTestPC()
	call := func(id, params string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte(id), Method: "tools/call", Params: []byte(params)})
	}
	for i, c := range []struct {
		args string
		want string
	}{
		{`{"action":"bogus"}`, "action must be start, get, list, or cancel"},
		{`{"action":"start","template_id":"builtin:code-review","conversation_id":"` + uuid.NewString() + `","idempotency_key":"bad key"}`, "idempotency_key must not contain whitespace or control characters"},
		{`{"action":"start","template_id":"builtin:code-review","conversation_id":"` + uuid.NewString() + `","idempotency_key":"` + strings.Repeat("a", 129) + `"}`, "idempotency_key must be at most 128 characters"},
		{`{"action":"start","template_id":"builtin:code-review","conversation_id":"` + uuid.NewString() + `"}`, "db unavailable"},
		{`{"action":"get","run_id":"nope"}`, "run_id must be a uuid"},
		{`{"action":"get","run_id":"` + uuid.NewString() + `"}`, "db unavailable"},
		{`{"action":"list","conversation_id":"` + uuid.NewString() + `","limit":0}`, "limit must be between 1 and 50"},
		{`{"action":"list","conversation_id":"` + uuid.NewString() + `","limit":51}`, "limit must be between 1 and 50"},
		{`{"action":"list","conversation_id":"` + uuid.NewString() + `","before":"nope"}`, "before must be a workflow run uuid"},
		{`{"action":"list","conversation_id":"` + uuid.NewString() + `"}`, "db unavailable"},
		{`{"action":"cancel","run_id":"nope"}`, "run_id must be a uuid"},
		{`{"action":"cancel","run_id":"` + uuid.NewString() + `"}`, "db unavailable"},
	} {
		resp := call("r"+string(rune('0'+i)), `{"name":"template_run","arguments":`+c.args+`}`)
		if resp.Error == nil || !strings.Contains(resp.Error.Message, c.want) {
			t.Fatalf("template_run %s: want %q, got %+v", c.args, c.want, resp.Error)
		}
	}

	now := time.Now()
	// Canceled wins over any step counts.
	if got := WorkflowRunStatus("canceled", &now, 3, 1, 0, 0, 1, 1); got != "canceled" {
		t.Fatalf("canceled status = %q", got)
	}
	// All steps done -> succeeded.
	if got := WorkflowRunStatus("running", nil, 3, 0, 0, 0, 3, 0); got != "succeeded" {
		t.Fatalf("succeeded status = %q", got)
	}
	// Failure with nothing open/claimed -> failed, even if blocked steps remain.
	if got := WorkflowRunStatus("running", nil, 3, 0, 1, 0, 1, 1); got != "failed" {
		t.Fatalf("failed status = %q", got)
	}
	// Failure but work still claimable/open -> still running.
	if got := WorkflowRunStatus("running", nil, 3, 1, 0, 0, 1, 1); got != "running" {
		t.Fatalf("failed-with-open status = %q", got)
	}
	// A failed step with a step still claimed is running.
	if got := WorkflowRunStatus("running", nil, 3, 0, 0, 1, 1, 1); got != "running" {
		t.Fatalf("failed-with-claimed status = %q", got)
	}
	// No steps yet stays running.
	if got := WorkflowRunStatus("running", nil, 0, 0, 0, 0, 0, 0); got != "running" {
		t.Fatalf("empty status = %q", got)
	}
}

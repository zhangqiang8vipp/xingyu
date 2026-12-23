package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func templateTestPC(scopes ...string) *domain.PrincipalContext {
	m := map[string]bool{}
	for _, s := range scopes {
		m[s] = true
	}
	return &domain.PrincipalContext{
		TenantID:  uuid.New(),
		ActorID:   uuid.New(),
		ActorType: "user",
		RequestID: "req-template-test",
		Scopes:    m,
	}
}

func TestNormalizeTemplateDefinition(t *testing.T) {
	raw := json.RawMessage(`{
		"system_prompt": "  Review {{repo}} changes  ",
		"model": " gpt-5 ",
		"steps": [{"prompt": "Check {{scope}} risks"}, {"title": "Tests", "prompt": "List missing tests for {{ repo }}", "agent": "reviewer"}],
		"starter_messages": ["Go: {{repo}}"],
		"variables": ["Repo", "blocker"]
	}`)
	def, out, err := normalizeTemplateDefinition(raw)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if def.SystemPrompt != "Review {{repo}} changes" || def.Model != "gpt-5" {
		t.Fatalf("trim mismatch: %+v", def)
	}
	if len(def.Steps) != 2 || def.Steps[0].Title != "步骤 1" || def.Steps[1].Title != "Tests" {
		t.Fatalf("step defaults mismatch: %+v", def.Steps)
	}
	wantVars := []string{"blocker", "repo", "scope"}
	if strings.Join(def.Variables, ",") != strings.Join(wantVars, ",") {
		t.Fatalf("variables = %v, want %v", def.Variables, wantVars)
	}
	var decoded map[string]any
	if err := json.Unmarshal(out, &decoded); err != nil {
		t.Fatalf("stored definition should be valid JSON: %v", err)
	}
	if decoded["system_prompt"] != "Review {{repo}} changes" {
		t.Fatalf("stored definition mismatch: %v", decoded)
	}

	cases := []struct {
		name string
		raw  string
	}{
		{"missing", ``},
		{"not object", `[1,2]`},
		{"no prompt source", `{"model":"x"}`},
		{"empty step prompt", `{"steps":[{"title":"t"}]}`},
		{"bad variable", `{"system_prompt":"hi","variables":["bad-name"]}`},
		{"too many steps", `{"steps":` + strings.Repeat(`{"prompt":"p"},`, templateMaxSteps) + `{"prompt":"over"}]}`},
		{"oversized", `{"system_prompt":"` + strings.Repeat("x", templateMaxDefinitionBytes) + `"}`},
	}
	for _, tc := range cases {
		if _, _, err := normalizeTemplateDefinition(json.RawMessage(tc.raw)); err == nil {
			t.Fatalf("case %q expected error", tc.name)
		}
	}
}

func TestRenderTemplateDefinitionAndMissingVars(t *testing.T) {
	def := templateDefinition{
		SystemPrompt:    "Service {{service}} v{{version}}",
		Model:           "m1",
		StarterMessages: []string{"Start {{service}}"},
		Steps: []templateStep{
			{Title: "Check {{service}}", Prompt: "Check {{ missing_placeholder }} and {{service}}"},
		},
		Variables: []string{"service", "version"},
	}
	vars := map[string]string{"service": "api", "version": "1.2.0"}
	if missing := missingTemplateVariables(def, vars); len(missing) != 0 {
		t.Fatalf("missing vars = %v", missing)
	}
	r := renderTemplateDefinition(def, vars)
	if r.SystemPrompt != "Service api v1.2.0" || r.StarterMessage != "Start api" {
		t.Fatalf("rendered mismatch: %+v", r)
	}
	if len(r.Steps) != 1 || r.Steps[0].Title != "Check api" || r.Steps[0].Prompt != "Check {{ missing_placeholder }} and api" {
		t.Fatalf("step rendering should substitute known keys and keep unknown placeholders: %+v", r.Steps)
	}
	blank := map[string]string{"service": "  "}
	if missing := missingTemplateVariables(def, blank); strings.Join(missing, ",") != "service,version" {
		t.Fatalf("blank value should count as missing, got %v", missing)
	}
}

func TestNormalizeTemplateVars(t *testing.T) {
	out, err := normalizeTemplateVars(map[string]string{"Repo": "x"})
	if err != nil || out["repo"] != "x" {
		t.Fatalf("normalize vars = %v, %v", out, err)
	}
	if _, err := normalizeTemplateVars(map[string]string{"bad-key": "v"}); err == nil {
		t.Fatal("bad key should fail")
	}
	if _, err := normalizeTemplateVars(map[string]string{"k": strings.Repeat("a", 5000)}); err == nil {
		t.Fatal("oversized value should fail")
	}
	tooMany := map[string]string{}
	for i := 0; i < 31; i++ {
		tooMany[fmt.Sprintf("v_%02d", i)] = "v"
	}
	if _, err := normalizeTemplateVars(tooMany); err == nil {
		t.Fatal("more than 30 variables should fail")
	}
}

func TestNormalizeTemplateMetaAndVisibility(t *testing.T) {
	name, desc, cat, icon, tags, err := normalizeTemplateMeta("  评审  ", " desc ", "", "🔍", []string{"研发", " 研发 ", "", "ops"})
	if err != nil {
		t.Fatalf("meta: %v", err)
	}
	if name != "评审" || desc != "desc" || cat != "general" || icon != "🔍" || strings.Join(tags, ",") != "研发,ops" {
		t.Fatalf("meta mismatch: %q %q %q %q %v", name, desc, cat, icon, tags)
	}
	if _, _, _, _, _, err := normalizeTemplateMeta("", "", "", "", nil); err == nil {
		t.Fatal("empty name should fail")
	}
	if _, _, _, _, _, err := normalizeTemplateMeta("n", "d", "Bad Cat", "", nil); err == nil {
		t.Fatal("invalid category should fail")
	}
	if v, ok := normalizeTemplateVisibility("workspace"); !ok || v != "org" {
		t.Fatalf("workspace => org, got %q %v", v, ok)
	}
	if v, ok := normalizeTemplateVisibility("personal"); !ok || v != "private" {
		t.Fatalf("personal => private, got %q %v", v, ok)
	}
	if _, ok := normalizeTemplateVisibility("public"); ok {
		t.Fatal("public should not be an accepted visibility")
	}
	if s, ok := templateScopeFilter("market"); !ok || s != "all" {
		t.Fatalf("market => all, got %q %v", s, ok)
	}
	if _, ok := templateScopeFilter("weird"); ok {
		t.Fatal("unknown scope should fail")
	}
}

func TestFilterTemplatesSortAndScope(t *testing.T) {
	now := time.Now().UTC()
	older := now.Add(-time.Hour)
	items := []templateView{
		{ID: "builtin:code-review", Kind: templateKindBuiltin, Name: "代码评审", Category: "engineering", Visibility: "official", Uses: 2, Tags: []string{"研发"}},
		{ID: "builtin:meeting-notes", Kind: templateKindBuiltin, Name: "会议纪要", Category: "productivity", Visibility: "official", Uses: 9, Tags: []string{"协作"}},
		{ID: "00000000-0000-0000-0000-000000000001", Kind: templateKindCustom, Name: "团队周报", Category: "productivity", Visibility: "org", IsOwner: true, Uses: 5, UpdatedAt: &older, Tags: []string{"周报"}},
		{ID: "00000000-0000-0000-0000-000000000002", Kind: templateKindCustom, Name: "我的草稿", Category: "engineering", Visibility: "private", IsOwner: true, Uses: 0, UpdatedAt: &now, Tags: []string{"草稿"}},
		{ID: "00000000-0000-0000-0000-000000000003", Kind: templateKindCustom, Name: "同事模板", Category: "engineering", Visibility: "org", IsOwner: false, Uses: 7, UpdatedAt: &now, Tags: []string{"评审"}},
	}

	all := filterTemplates(items, "all", "", "")
	if len(all) != 5 {
		t.Fatalf("all count = %d, want 5", len(all))
	}
	// Official templates first (ordered by uses desc), then custom ordered by uses desc.
	wantAll := []string{"builtin:meeting-notes", "builtin:code-review", "00000000-0000-0000-0000-000000000003", "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002"}
	for i, id := range wantAll {
		if all[i].ID != id {
			t.Fatalf("all order[%d] = %s, want %s", i, all[i].ID, id)
		}
	}

	mine := filterTemplates(items, "mine", "", "")
	if len(mine) != 2 || mine[0].ID != items[3].ID || mine[1].ID != items[2].ID {
		t.Fatalf("mine filter should only keep owned custom templates sorted by updated_at desc: %+v", mine)
	}
	org := filterTemplates(items, "org", "", "")
	if len(org) != 2 || org[0].ID != items[4].ID || org[1].ID != items[2].ID {
		t.Fatalf("org filter mismatch: %+v", org)
	}
	official := filterTemplates(items, "official", "纪要", "")
	if len(official) != 1 || official[0].ID != "builtin:meeting-notes" {
		t.Fatalf("official query mismatch: %+v", official)
	}
	byTag := filterTemplates(items, "all", "周报", "")
	if len(byTag) != 1 || byTag[0].Name != "团队周报" {
		t.Fatalf("tag query mismatch: %+v", byTag)
	}
	byCategory := filterTemplates(items, "all", "", "engineering")
	if len(byCategory) != 3 {
		t.Fatalf("category filter count = %d, want 3", len(byCategory))
	}
}

func TestBuiltinTemplatesCatalogValid(t *testing.T) {
	list := builtinTemplates()
	if len(list) < 5 {
		t.Fatalf("builtin catalog too small: %d", len(list))
	}
	seenID, seenName := map[string]bool{}, map[string]bool{}
	for _, tpl := range list {
		if !strings.HasPrefix(tpl.ID, "builtin:") {
			t.Fatalf("builtin id prefix missing: %s", tpl.ID)
		}
		if seenID[tpl.ID] || seenName[tpl.Name] {
			t.Fatalf("duplicate builtin template: %s / %s", tpl.ID, tpl.Name)
		}
		seenID[tpl.ID], seenName[tpl.Name] = true, true
		if tpl.Kind != templateKindBuiltin || tpl.Visibility != "official" || tpl.Status != "active" {
			t.Fatalf("builtin metadata mismatch: %+v", tpl)
		}
		raw, err := json.Marshal(tpl.Definition)
		if err != nil {
			t.Fatalf("marshal %s: %v", tpl.ID, err)
		}
		def, out, err := normalizeTemplateDefinition(raw)
		if err != nil {
			t.Fatalf("builtin %s definition invalid: %v", tpl.ID, err)
		}
		if len(def.Steps) == 0 || len(def.Variables) == 0 {
			t.Fatalf("builtin %s should declare steps and variables: %+v", tpl.ID, def)
		}
		declared := append([]string{}, tpl.Definition.Variables...)
		for i := range declared {
			declared[i] = strings.ToLower(declared[i])
		}
		sort.Strings(declared)
		if strings.Join(declared, ",") != strings.Join(def.Variables, ",") {
			t.Fatalf("builtin %s declared variables %v do not match inferred %v", tpl.ID, declared, def.Variables)
		}
		var back templateDefinition
		if err := json.Unmarshal(out, &back); err != nil || len(back.Steps) == 0 {
			t.Fatalf("builtin %s normalized definition re-decode failed: %v", tpl.ID, err)
		}
		if builtinTemplateByID(tpl.ID) == nil {
			t.Fatalf("builtin lookup failed for %s", tpl.ID)
		}
	}
	if builtinTemplateByID("builtin:not-exist") != nil {
		t.Fatal("unknown builtin should be nil")
	}
}

func TestWorkflowTemplateHandlersWithoutDB(t *testing.T) {
	r := &Router{svc: Services{}}

	// 1. Scope checks.
	rec := httptest.NewRecorder()
	r.listTemplates(rec, httptest.NewRequest(http.MethodGet, "/api/v1/workflow-templates", nil), templateTestPC("read"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("list without knowledge:read = %d, want 403", rec.Code)
	}

	pcRead := templateTestPC("knowledge:read")
	rec = httptest.NewRecorder()
	r.listTemplates(rec, httptest.NewRequest(http.MethodGet, "/api/v1/workflow-templates?scope=bogus", nil), pcRead)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("list bad scope = %d, want 400", rec.Code)
	}

	// Out-of-range limit / offset are rejected like MCP template_list instead of being clamped.
	for _, tc := range []struct{ query, wantMsg string }{
		{"limit=0", "limit must be between 1 and 100"},
		{"limit=101", "limit must be between 1 and 100"},
		{"limit=-3", "limit must be between 1 and 100"},
		{"limit=abc", "limit must be between 1 and 100"},
		{"offset=-1", "offset must be greater than or equal to 0"},
		{"offset=abc", "offset must be greater than or equal to 0"},
		{"q=" + strings.Repeat("a", 201), "q must be at most 200 characters"},
		{"q=" + url.QueryEscape("  "+strings.Repeat("评", 201)+"  "), "q must be at most 200 characters"},
		{"limit=0&q=" + strings.Repeat("a", 201), "limit must be between 1 and 100"},
		{"offset=-1&q=" + strings.Repeat("a", 201), "offset must be greater than or equal to 0"},
	} {
		rec = httptest.NewRecorder()
		r.listTemplates(rec, httptest.NewRequest(http.MethodGet, "/api/v1/workflow-templates?"+tc.query, nil), pcRead)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.wantMsg) {
			t.Fatalf("list %s = %d %s, want 400 %q", tc.query, rec.Code, rec.Body.String(), tc.wantMsg)
		}
	}
	// Boundary values still accepted (limit=100, offset=0, trimmed whitespace).
	for _, query := range []string{"limit=1", "limit=100", "offset=0", "limit=%2010%20", "offset=%205%20", "q=" + url.QueryEscape("  "+strings.Repeat("评", 200)+"  ")} {
		rec = httptest.NewRecorder()
		r.listTemplates(rec, httptest.NewRequest(http.MethodGet, "/api/v1/workflow-templates?scope=official&"+query, nil), pcRead)
		if rec.Code != http.StatusOK {
			t.Fatalf("list %s = %d %s, want 200", query, rec.Code, rec.Body.String())
		}
	}
	rec = httptest.NewRecorder()
	r.listTemplates(rec, httptest.NewRequest(http.MethodGet, "/api/v1/workflow-templates?scope=official&limit=2&offset=1", nil), pcRead)
	if rec.Code != http.StatusOK {
		t.Fatalf("official list = %d %s", rec.Code, rec.Body.String())
	}
	var listOut struct {
		Data   []templateView `json:"data"`
		Total  int            `json:"total"`
		Limit  int            `json:"limit"`
		Offset int            `json:"offset"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listOut); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if listOut.Total != len(builtinTemplates()) || listOut.Limit != 2 || listOut.Offset != 1 || len(listOut.Data) != 2 {
		t.Fatalf("official list pagination mismatch: %+v", listOut)
	}
	for _, it := range listOut.Data {
		if it.Kind != templateKindBuiltin || it.Status != "active" {
			t.Fatalf("unexpected non-builtin row without DB: %+v", it)
		}
	}

	rec = httptest.NewRecorder()
	r.listTemplates(rec, httptest.NewRequest(http.MethodGet, "/api/v1/workflow-templates?q=评审", nil), pcRead)
	if rec.Code != http.StatusOK {
		t.Fatalf("list query = %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listOut); err != nil {
		t.Fatalf("decode query list: %v", err)
	}
	if listOut.Total != 1 || listOut.Data[0].ID != "builtin:code-review" {
		t.Fatalf("query filter mismatch: %+v", listOut.Data)
	}

	// 3. Get builtin + id validation.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/workflow-templates/builtin:code-review", nil)
	req.SetPathValue("id", "builtin:code-review")
	rec = httptest.NewRecorder()
	r.getTemplate(rec, req, pcRead)
	if rec.Code != http.StatusOK {
		t.Fatalf("get builtin = %d %s", rec.Code, rec.Body.String())
	}
	var one struct {
		Data templateView `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil || one.Data.ID != "builtin:code-review" {
		t.Fatalf("get builtin decode mismatch: %v %+v", err, one.Data)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/workflow-templates/not-a-uuid", nil)
	req.SetPathValue("id", "not-a-uuid")
	rec = httptest.NewRecorder()
	r.getTemplate(rec, req, pcRead)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("get invalid id = %d, want 400", rec.Code)
	}

	// 4. Create validations (before touching the DB).
	pcWrite := templateTestPC("knowledge:read", "knowledge:write")
	badBodies := []string{
		`{`,
		`{"name":"","definition":{"system_prompt":"x"}}`,
		`{"name":"ok","definition":{"system_prompt":"x"},"visibility":"public"}`,
		`{"name":"ok","definition":{"steps":[{"title":"t"}]}}`,
	}
	for i, body := range badBodies {
		rec = httptest.NewRecorder()
		r.createTemplate(rec, httptest.NewRequest(http.MethodPost, "/api/v1/workflow-templates", strings.NewReader(body)), pcWrite)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("create bad body[%d] = %d, want 400: %s", i, rec.Code, rec.Body.String())
		}
	}
	rec = httptest.NewRecorder()
	r.createTemplate(rec, httptest.NewRequest(http.MethodPost, "/api/v1/workflow-templates", strings.NewReader(`{"name":"我的模板","description":"d","category":"ops","icon":"📌","tags":["a"],"visibility":"org","definition":{"system_prompt":"Do {{thing}}","steps":[{"title":"One","prompt":"Step {{thing}}"}]}}`)), pcWrite)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("create valid without DB = %d, want 503: %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	r.createTemplate(rec, httptest.NewRequest(http.MethodPost, "/api/v1/workflow-templates", strings.NewReader(`{"name":"x","definition":{"system_prompt":"x"}}`)), templateTestPC("knowledge:read"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("create without write scope = %d, want 403", rec.Code)
	}

	// 5. Builtin is read-only; malformed uuid rejected.
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/workflow-templates/builtin:code-review", strings.NewReader(`{"name":"x"}`))
	req.SetPathValue("id", "builtin:code-review")
	rec = httptest.NewRecorder()
	r.updateTemplate(rec, req, pcWrite)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("patch builtin = %d, want 403", rec.Code)
	}
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/workflow-templates/nope", strings.NewReader(`{}`))
	req.SetPathValue("id", "nope")
	rec = httptest.NewRecorder()
	r.updateTemplate(rec, req, pcWrite)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("patch invalid id = %d, want 400", rec.Code)
	}
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/workflow-templates/builtin:code-review", nil)
	req.SetPathValue("id", "builtin:code-review")
	rec = httptest.NewRecorder()
	r.deleteTemplate(rec, req, pcWrite)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("delete builtin = %d, want 403", rec.Code)
	}

	// 6. Apply validations: bad JSON, bad id, missing variables for builtin, then DB unavailable.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/workflow-templates/builtin:code-review/apply", strings.NewReader(`{`))
	req.SetPathValue("id", "builtin:code-review")
	rec = httptest.NewRecorder()
	r.applyTemplate(rec, req, pcRead)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("apply bad JSON = %d, want 400", rec.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/workflow-templates/what/apply", nil)
	req.SetPathValue("id", "what")
	rec = httptest.NewRecorder()
	r.applyTemplate(rec, req, pcRead)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("apply invalid id = %d, want 400", rec.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/workflow-templates/builtin:code-review/apply", strings.NewReader(`{"variables":{"repo":"xingyu"}}`))
	req.SetPathValue("id", "builtin:code-review")
	rec = httptest.NewRecorder()
	r.applyTemplate(rec, req, pcRead)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("apply missing var = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "missing_variables") || !strings.Contains(rec.Body.String(), "scope") {
		t.Fatalf("missing_variables details expected: %s", rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/workflow-templates/builtin:code-review/apply", strings.NewReader(`{"variables":{"repo":"xingyu","scope":"diff"}}`))
	req.SetPathValue("id", "builtin:code-review")
	rec = httptest.NewRecorder()
	r.applyTemplate(rec, req, pcRead)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("apply valid without DB = %d, want 503: %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, "/api/v1/workflow-templates/builtin:code-review/apply", strings.NewReader(`{"variables":{"repo":"x","scope":"y"}}`))
	req.SetPathValue("id", "builtin:code-review")
	rec = httptest.NewRecorder()
	r.applyTemplate(rec, req, templateTestPC("read"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("apply without read scope = %d, want 403", rec.Code)
	}
}

func TestTemplateAdminScopeAllowsManageFlag(t *testing.T) {
	if !templateIsAdmin(templateTestPC("admin:manage")) {
		t.Fatal("admin:manage should count as template admin")
	}
	if !templateIsAdmin(templateTestPC("*")) || templateIsAdmin(templateTestPC("knowledge:read")) {
		t.Fatal("templateIsAdmin scope matching mismatch")
	}
}

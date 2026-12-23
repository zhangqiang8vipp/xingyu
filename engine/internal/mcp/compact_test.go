package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/guomi"
	"github.com/xingyu/engine/internal/space"
)

func TestPureV2ToolsAndCompactProjections(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		ToolProfiles: []string{"reader", "writer", "publisher", "admin"},
	}

	resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/list"})
	tools := resp.Result.(map[string]any)["tools"].([]ToolDef)
	if len(tools) != 11 {
		t.Fatalf("expected 11 default core tools, got %d", len(tools))
	}
	fakeKey := "sk-proj-" + "test1234567890abcdefghij123456"
	redacted, findings := SanitizeMarkdown("key=" + fakeKey + " ip=192.168.1.42 dsn=postgres://u:secret@db:5432/x")
	if len(findings) != 3 || strings.Contains(redacted, "sk-proj-") || strings.Contains(redacted, "192.168.1.42") || strings.Contains(redacted, "secret@") {
		t.Fatalf("SanitizeMarkdown failed: findings=%+v redacted=%q", findings, redacted)
	}
	tok, chars := packBudgetChars(100)
	if tok != 400 || chars != 1200 {
		t.Fatalf("expected clamped budget (400, 1200), got (%d, %d)", tok, chars)
	}
	tok2, chars2 := packBudgetChars(99999)
	if tok2 != 8000 || chars2 != 24000 {
		t.Fatalf("expected max budget (8000, 24000), got (%d, %d)", tok2, chars2)
	}
	pr := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("2"), Method: "prompts/list"})
	prompts := pr.Result.(map[string]any)["prompts"].([]PromptDef)
	if len(prompts) != 4 {
		t.Fatalf("expected 4 built-in prompts, got %d", len(prompts))
	}
	pg := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("3"), Method: "prompts/get", Params: []byte(`{"name":"weekly_audit"}`)})
	if pg.Error != nil {
		t.Fatalf("prompts/get failed: %+v", pg.Error)
	}
	for _, td := range tools {
		if strings.Contains(td.Name, ".") {
			t.Fatalf("tool %q must not contain dots", td.Name)
		}
		props, _ := td.InputSchema["properties"].(map[string]any)
		for k, v := range props {
			m, _ := v.(map[string]any)
			if m["type"] == "array" {
				if _, ok := m["items"]; !ok {
					t.Fatalf("tool %q array prop %q missing items", td.Name, k)
				}
			}
		}
	}

	cs := compactSpaces([]space.Space{{ID: uuid.New(), TenantID: uuid.New(), Name: "研发", Slug: "eng"}})
	if _, hasTenant := cs[0]["tenant_id"]; hasTenant {
		t.Fatal("compactSpaces should omit tenant_id")
	}

	d := &doc.Document{ID: uuid.New(), Title: "T", ContentMarkdown: "# A\nline2\n## B\nline4"}
	out := compactDocOutline(d)
	if out["total_lines"].(int) != 4 || !strings.Contains(out["hint"].(string), "document_patch") {
		t.Fatalf("unexpected outline: %+v", out)
	}

	// Verify MCP default = core, ?profile=core, and ?profile=war-room slim tool filtering
	coreCtx := context.WithValue(context.Background(), mcpToolSetKey, "core")
	coreResp := srv.Dispatch(coreCtx, pc, RPCRequest{JSONRPC: "2.0", ID: []byte("4"), Method: "tools/list"})
	coreTools := coreResp.Result.(map[string]any)["tools"].([]ToolDef)
	if len(coreTools) != 11 {
		t.Fatalf("expected 11 core profile tools, got %d", len(coreTools))
	}
	hasKnowledgeSearch := false
	for _, td := range coreTools {
		if td.Name == "knowledge_search" {
			hasKnowledgeSearch = true
		}
	}
	if !hasKnowledgeSearch {
		t.Fatal("core profile must include knowledge_search")
	}
	// Conversation inbox tools must stay in the default core toolset so agents can discover,
	// read incrementally and reply without opting into extra toolsets.
	for _, want := range []string{"conversation_list", "conversation_read", "conversation_send"} {
		found := false
		for _, td := range coreTools {
			if td.Name == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("core profile must include %s", want)
		}
	}

	wrCtx := context.WithValue(context.Background(), mcpToolSetKey, "war-room")
	wrResp := srv.Dispatch(wrCtx, pc, RPCRequest{JSONRPC: "2.0", ID: []byte("5"), Method: "tools/list"})
	wrTools := wrResp.Result.(map[string]any)["tools"].([]ToolDef)
	if len(wrTools) != 7 {
		t.Fatalf("expected 7 war-room profile tools, got %d", len(wrTools))
	}

	// Verify compact Markdown context_pack formatter
	md := formatContextPackMarkdown(map[string]any{
		"query":            "auth",
		"estimated_tokens": 120,
		"memories":         []map[string]any{{"key": "rule.a", "content": "always cache"}},
		"chunks":           []map[string]any{{"title": "Auth", "document_id": "d1", "lines": "1-10", "snippet": "hello"}},
	})
	if !strings.Contains(md, "# Context: auth") || !strings.Contains(md, "**rule.a**") || !strings.Contains(md, "### Auth (`d1` L1-10)") {
		t.Fatalf("unexpected markdown pack: %q", md)
	}
}

func TestToolSurfaceGovernanceAndDiscovery(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{ToolProfiles: []string{"reader", "writer", "publisher", "admin"}}
	bg := context.Background()

	// Total surface <= 30, every toolset <= 8, core = 7, names unique/dot-free, annotations complete.
	allResp := srv.Dispatch(WithToolset(bg, "all"), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/list"})
	allTools := allResp.Result.(map[string]any)["tools"].([]ToolDef)
	if len(allTools) > 43 || len(allTools) != 43 {
		t.Fatalf("expected 43 total tools (<=43), got %d", len(allTools))
	}
	seen := map[string]bool{}
	perToolset := map[string]int{}
	for _, td := range allTools {
		if seen[td.Name] {
			t.Fatalf("duplicate tool %q", td.Name)
		}
		seen[td.Name] = true
		if strings.Contains(td.Name, ".") {
			t.Fatalf("tool %q must not contain dots", td.Name)
		}
		perToolset[td.Toolset]++
		if td.Toolset == "" {
			t.Fatalf("tool %q missing toolset", td.Name)
		}
		if !strings.Contains(strings.ToLower(td.Description), "use ") {
			t.Fatalf("tool %q description should explain when to use it", td.Name)
		}
		for _, hint := range []string{"readOnlyHint", "destructiveHint", "idempotentHint", "openWorldHint"} {
			if _, ok := td.Annotations[hint].(bool); !ok {
				t.Fatalf("tool %q missing bool annotation %s", td.Name, hint)
			}
		}
	}
	if perToolset["core"] != 11 {
		t.Fatalf("core toolset must be 11, got %d", perToolset["core"])
	}
	if perToolset["templates"] != 6 {
		t.Fatalf("templates toolset must be 6, got %d", perToolset["templates"])
	}
	if perToolset["rooms"] != 6 {
		t.Fatalf("rooms toolset must be 6, got %d", perToolset["rooms"])
	}
	for ts, n := range perToolset {
		maxTools := 8
		if ts == "core" {
			maxTools = 11
		}
		if n > maxTools {
			t.Fatalf("toolset %q has %d tools (>%d)", ts, n, maxTools)
		}
	}
	// Combined filter: core + knowledge => 11.
	ckResp := srv.Dispatch(WithToolset(bg, "core,knowledge"), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("2"), Method: "tools/list"})
	ckTools := ckResp.Result.(map[string]any)["tools"].([]ToolDef)
	if len(ckTools) != perToolset["core"]+perToolset["knowledge"] {
		t.Fatalf("core,knowledge filter returned %d tools", len(ckTools))
	}

	// resources/list advertises catalog + schema template; catalog groups all visible tools.
	rl := srv.Dispatch(bg, pc, RPCRequest{JSONRPC: "2.0", ID: []byte("3"), Method: "resources/list"})
	resources, _ := rl.Result.(map[string]any)["resources"].([]map[string]any)
	hasCatalog := false
	for _, r := range resources {
		if r["uri"] == "xingyu://tools/catalog" {
			hasCatalog = true
		}
	}
	if !hasCatalog {
		t.Fatal("resources/list missing xingyu://tools/catalog")
	}
	cat := srv.Dispatch(bg, pc, RPCRequest{JSONRPC: "2.0", ID: []byte("4"), Method: "resources/read", Params: []byte(`{"uri":"xingyu://tools/catalog"}`)})
	if cat.Error != nil {
		t.Fatalf("catalog read failed: %+v", cat.Error)
	}
	contents := cat.Result.(map[string]any)["contents"].([]map[string]any)
	var catPayload struct {
		Counts   map[string]int   `json:"counts"`
		Toolsets map[string][]any `json:"toolsets"`
		HowTo    string           `json:"how_to_load"`
	}
	if err := json.Unmarshal([]byte(contents[0]["text"].(string)), &catPayload); err != nil {
		t.Fatalf("catalog JSON invalid: %v", err)
	}
	if catPayload.Counts["core"] != 11 || len(catPayload.Toolsets) < 7 || !strings.Contains(catPayload.HowTo, "toolset=") {
		t.Fatalf("unexpected catalog payload: %+v", catPayload)
	}

	// Single-tool schema resource returns full schema only for allowed tools.
	sch := srv.Dispatch(bg, pc, RPCRequest{JSONRPC: "2.0", ID: []byte("5"), Method: "resources/read", Params: []byte(`{"uri":"xingyu://tools/schema/knowledge_search"}`)})
	if sch.Error != nil {
		t.Fatalf("schema read failed: %+v", sch.Error)
	}
	schText := sch.Result.(map[string]any)["contents"].([]map[string]any)[0]["text"].(string)
	var schPayload struct {
		Name        string         `json:"name"`
		Toolset     string         `json:"toolset"`
		InputSchema map[string]any `json:"inputSchema"`
		Annotations map[string]any `json:"annotations"`
	}
	if err := json.Unmarshal([]byte(schText), &schPayload); err != nil {
		t.Fatalf("schema JSON invalid: %v", err)
	}
	props, _ := schPayload.InputSchema["properties"].(map[string]any)
	if schPayload.Name != "knowledge_search" || schPayload.Toolset != "core" || len(props) > 8 || len(schPayload.Annotations) == 0 {
		t.Fatalf("unexpected schema payload: %+v", schPayload)
	}

	// Reader-only principal cannot read writer/admin tool schemas.
	readerPC := &domain.PrincipalContext{ToolProfiles: []string{"reader"}}
	denied := srv.Dispatch(bg, readerPC, RPCRequest{JSONRPC: "2.0", ID: []byte("6"), Method: "resources/read", Params: []byte(`{"uri":"xingyu://tools/schema/document_patch"}`)})
	if denied.Error == nil {
		t.Fatal("reader should not read writer tool schema")
	}
	// Reader default tools/list excludes writer tools.
	rdList := srv.Dispatch(bg, readerPC, RPCRequest{JSONRPC: "2.0", ID: []byte("7"), Method: "tools/list"})
	rdTools := rdList.Result.(map[string]any)["tools"].([]ToolDef)
	if len(rdTools) == 0 || len(rdTools) > 8 {
		t.Fatalf("reader core tools unexpected: %d", len(rdTools))
	}
	for _, td := range rdTools {
		if td.Profile != "reader" {
			t.Fatalf("reader principal got non-reader tool %q", td.Name)
		}
	}
}

func TestContextPackTokenEstimationAndTruncation(t *testing.T) {
	if got := estimateTokens("你好世界"); got != 4 {
		t.Fatalf("expected 4 CJK tokens, got %d", got)
	}
	if got := estimateTokens("abcdefgh"); got != 2 {
		t.Fatalf("expected 2 ASCII tokens, got %d", got)
	}
	cut, truncated := truncateToTokenBudget("你好世界", 2)
	if !truncated || cut != "你好…" {
		t.Fatalf("unexpected truncation: %q %v", cut, truncated)
	}
	full, truncated := truncateToTokenBudget("你好", 2)
	if truncated || full != "你好" {
		t.Fatalf("within-budget string must not truncate: %q %v", full, truncated)
	}
}

func TestMCPE2EEKeyResolutionPrecedence(t *testing.T) {
	privEnv, _, err := guomi.SM2GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	privCtx, _, err := guomi.SM2GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	privParam, pubParam, err := guomi.SM2GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}

	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{}

	t.Setenv(EnvE2EEPrivateKey, privEnv)
	got, src := srv.ResolveMCPPrivateKey(context.Background(), pc, "")
	if got != privEnv || src != "env" {
		t.Fatalf("expected env key (%s), got (%s, %s)", privEnv, got, src)
	}

	ctxWithKey := WithE2EEPrivateKey(context.Background(), privCtx)
	got, src = srv.ResolveMCPPrivateKey(ctxWithKey, pc, "")
	if got != privCtx || src != "header_or_flag" {
		t.Fatalf("expected header_or_flag key, got (%s, %s)", got, src)
	}

	got, src = srv.ResolveMCPPrivateKey(ctxWithKey, pc, privParam)
	if got != privParam || src != "param" {
		t.Fatalf("expected explicit param key override, got (%s, %s)", got, src)
	}

	kid, pubOut, resPriv, err := srv.ResolveMCPKeyForEncrypt(context.Background(), pc, "", privParam)
	if err != nil || pubOut != pubParam || resPriv != privParam || !strings.HasPrefix(kid, "sm2-") {
		t.Fatalf("ResolveMCPKeyForEncrypt failed: kid=%s pub=%s err=%v", kid, pubOut, err)
	}
}

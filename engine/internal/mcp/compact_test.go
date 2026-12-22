package mcp

import (
	"context"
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
	if len(tools) != 41 {
		t.Fatalf("expected 41 pure v2 tools, got %d", len(tools))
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

	// Verify MCP ?profile=core and ?profile=war-room slim tool filtering
	coreCtx := context.WithValue(context.Background(), mcpToolSetKey, "core")
	coreResp := srv.Dispatch(coreCtx, pc, RPCRequest{JSONRPC: "2.0", ID: []byte("4"), Method: "tools/list"})
	coreTools := coreResp.Result.(map[string]any)["tools"].([]ToolDef)
	if len(coreTools) != 14 {
		t.Fatalf("expected 14 core profile tools, got %d", len(coreTools))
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

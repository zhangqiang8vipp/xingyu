package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func TestAgentBootstrapMergePrecedenceMaskAndDedupe(t *testing.T) {
	layers := map[string]map[string]any{
		"xingyu": {
			"mcp": map[string]any{
				"xingyu": map[string]any{"version": "1", "config": map[string]any{"url": "https://global.example/mcp"}},
			},
			"rules": map[string]any{
				"shared":      map[string]any{"version": "1", "content": "global shared rule"},
				"global-only": map[string]any{"version": "1", "content": "global only rule"},
			},
		},
		"org": {
			"mcp": map[string]any{
				"xingyu": map[string]any{"version": "2", "config": map[string]any{"url": "https://org.example/mcp"}},
			},
			"rules": map[string]any{
				"shared":   map[string]any{"version": "2", "content": "org shared rule"},
				"org-only": map[string]any{"version": "1", "content": "org only rule"},
			},
			"skills": map[string]any{
				"dup-a": map[string]any{"version": "1", "content": "same duplicated skill content"},
				"dup-b": map[string]any{"version": "1", "content": "same duplicated skill content"},
			},
		},
		"project": {
			"rules": map[string]any{
				"shared":       map[string]any{"version": "3", "content": "project shared rule"},
				"project-only": map[string]any{"version": "1", "content": "project only rule"},
			},
			"skills": map[string]any{
				"project-skill": map[string]any{"version": "1", "content": "project skill content"},
			},
		},
		"personal": {
			"rules": map[string]any{
				"shared":       map[string]any{"version": "4", "content": "personal shared rule"},
				"project-only": map[string]any{"version": "2", "content": "personal overrides project rule"},
				"global-only":  map[string]any{"enabled": false},
			},
			"skills": map[string]any{
				"personal-skill": map[string]any{"version": "1", "content": "personal skill content"},
			},
		},
	}

	entries, effective := mergeBootstrapLayers(layers)
	byPair := map[string]bootstrapEntry{}
	for _, e := range entries {
		byPair[e.Kind+"\x00"+e.Key] = e
	}
	// personal > project > org > xingyu global
	if e := byPair["rules\x00shared"]; e.Source != "personal" || e.Content != "personal shared rule\n" {
		t.Fatalf("shared rule should come from personal, got %+v", e)
	}
	if e := byPair["rules\x00project-only"]; e.Source != "personal" || e.Content != "personal overrides project rule\n" {
		t.Fatalf("personal must override project, got %+v", e)
	}
	if e := byPair["mcp\x00xingyu"]; e.Source != "org" || e.Config["url"] != "https://org.example/mcp" {
		t.Fatalf("org must override xingyu global MCP, got %+v", e)
	}
	if _, found := byPair["rules\x00global-only"]; found {
		t.Fatal("personal enabled:false must mask lower-layer global-only rule")
	}
	if _, found := byPair["rules\x00org-only"]; !found {
		t.Fatal("org-only rule should survive")
	}
	// identical content hashes dedupe across keys
	dupCount := 0
	for _, e := range entries {
		if e.Kind == "skills" && e.Content == "same duplicated skill content\n" {
			dupCount++
		}
	}
	if dupCount != 1 {
		t.Fatalf("duplicate skill content should install once, got %d", dupCount)
	}

	// effective bundle stays installable ({mcp, rules, skills}).
	rules, _ := effective["rules"].(map[string]any)
	if _, ok := rules["shared"]; !ok {
		t.Fatalf("effective bundle missing shared rule: %+v", effective)
	}
	if _, ok := rules["global-only"]; ok {
		t.Fatalf("effective bundle must not include masked rule: %+v", rules)
	}
	shared, _ := rules["shared"].(map[string]any)
	if shared["source"] != "personal" || shared["content"] != "personal shared rule\n" {
		t.Fatalf("effective shared entry lost source/content: %+v", shared)
	}
}

func TestExtractJSONBundleFencedAndSkillPath(t *testing.T) {
	b, err := extractJSONBundle("prefix\n```json\n{\"rules\":{\"a\":{\"content\":\"x\"}}}\n```\n")
	if err != nil {
		t.Fatalf("extract fenced JSON: %v", err)
	}
	if _, ok := b["rules"]; !ok {
		t.Fatalf("unexpected parsed bundle: %+v", b)
	}
	if _, err := extractJSONBundle("{not-json"); err == nil {
		t.Fatal("invalid JSON should return an error")
	}
	if key := bootstrapSkillKeyFromPath("xingyu://skill/my-skill/SKILL.md?room=demo&agent=codex"); key != "my-skill" {
		t.Fatalf("unexpected skill key %q", key)
	}
	if key := bootstrapSkillKeyFromPath("xingyu://skill/xingyu-knowledge/manifest.json"); key != "" {
		t.Fatalf("manifest URI must not parse as SKILL.md, got %q", key)
	}
}

func TestAgentBootstrapToolAndResourcesAreAdvertised(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{ToolProfiles: []string{"reader", "writer"}}
	bg := context.Background()

	list := srv.Dispatch(bg, pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/list"})
	tools := list.Result.(map[string]any)["tools"].([]ToolDef)
	var boot ToolDef
	for _, td := range tools {
		if td.Name == "agent_bootstrap_get" {
			boot = td
		}
	}
	if boot.Name == "" || boot.Toolset != "core" || boot.Meta["anthropic/alwaysLoad"] != true {
		t.Fatalf("agent_bootstrap_get must be an always-loaded core tool: %+v", boot)
	}
	for _, kw := range []string{"XINGYU", "全局", "组织", "项目", "个人", "规则", "技能", "MCP", "优先级"} {
		if !containsFold(boot.Description, kw) && !containsFold(boot.Title, kw) {
			t.Fatalf("agent_bootstrap_get discovery metadata missing %q", kw)
		}
	}

	rl := srv.Dispatch(bg, pc, RPCRequest{JSONRPC: "2.0", ID: []byte("2"), Method: "resources/list"})
	resources := rl.Result.(map[string]any)["resources"].([]map[string]any)
	foundBootstrap, foundCatalog := false, false
	for _, r := range resources {
		switch r["uri"] {
		case "xingyu://bootstrap/current":
			foundBootstrap = true
		case "xingyu://skills/catalog":
			foundCatalog = true
		}
	}
	if !foundBootstrap || !foundCatalog {
		t.Fatalf("resources/list missing bootstrap resources: %+v", resources)
	}
	templates := rl.Result.(map[string]any)["resourceTemplates"].([]map[string]any)
	foundSkillTemplate := false
	for _, tmpl := range templates {
		if tmpl["uriTemplate"] == "xingyu://skill/{key}/SKILL.md{?room,agent}" {
			foundSkillTemplate = true
		}
	}
	if !foundSkillTemplate {
		t.Fatalf("resourceTemplates missing dynamic skill template: %+v", templates)
	}

	// Built-in skill resource still works through the dynamic bootstrap router.
	skill := srv.Dispatch(bg, pc, RPCRequest{JSONRPC: "2.0", ID: []byte("3"), Method: "resources/read", Params: []byte(`{"uri":"xingyu://skill/xingyu-knowledge/SKILL.md"}`)})
	if skill.Error != nil {
		t.Fatalf("built-in skill resource failed: %+v", skill.Error)
	}
	text := skill.Result.(map[string]any)["contents"].([]map[string]any)[0]["text"].(string)
	if !containsFold(text, "agent_bootstrap_get") || !containsFold(text, "个人 > 项目 > 组织内部 > XINGYU 全局") {
		t.Fatalf("built-in skill should document bootstrap path: %s", text)
	}

	// Without DB/doc services, the bootstrap resource fails cleanly instead of panicking.
	bootRead := srv.Dispatch(bg, pc, RPCRequest{JSONRPC: "2.0", ID: []byte("4"), Method: "resources/read", Params: []byte(`{"uri":"xingyu://bootstrap/current?room=demo&agent=codex"}`)})
	if bootRead.Error == nil {
		t.Fatal("bootstrap resource without services should return a JSON-RPC error")
	}
}

func TestAgentBootstrapToolCallWithoutServicesFailsCleanly(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{ToolProfiles: []string{"reader"}}
	params := json.RawMessage(`{"name":"agent_bootstrap_get","arguments":{"room":"demo","agent":"codex"}}`)
	resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: params})
	if resp.Error == nil {
		t.Fatalf("expected error without services, got %+v", resp.Result)
	}
}

func containsFold(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexFold(s, sub) >= 0)
}

func indexFold(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if equalFoldASCII(s[i:i+len(sub)], sub) {
			return i
		}
	}
	return -1
}

func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

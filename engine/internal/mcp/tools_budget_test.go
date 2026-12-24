package mcp

import (
	"strings"
	"testing"
)

// The default tools/list payload is the first token cost every MCP client pays.
// Keep the 11 always-loaded core tools on a strict description budget.
func TestCoreToolDescriptionsStayWithinTokenBudget(t *testing.T) {
	defs := registerCoreTools()
	coreCount := 0
	descBytes := 0
	for _, d := range defs {
		if d.Toolset != "core" {
			continue
		}
		coreCount++
		descBytes += len(d.Description)
	}
	if coreCount != 11 {
		t.Fatalf("core tool count = %d, want 11", coreCount)
	}
	if descBytes > 6000 {
		t.Fatalf("core tool descriptions = %d bytes, want <= 6000 (slim them or move detail to product-manual)", descBytes)
	}
	t.Logf("core tools=%d descriptions=%d bytes", coreCount, descBytes)
	if n := len(conversationManageTool().Description); n > 1200 {
		t.Fatalf("conversation_manage description = %d bytes, want <= 1200", n)
	}
}

func TestBootstrapEffectiveViewManifestByDefault(t *testing.T) {
	full := map[string]any{
		"mcp": map[string]any{
			"xingyu": map[string]any{"source": "org", "version": "2", "hash": "m1", "config": map[string]any{"url": "https://example.test/mcp"}},
		},
		"rules": map[string]any{
			"team": map[string]any{"source": "project", "version": "1", "hash": "r1", "content": "do not leak rule body"},
		},
		"skills": map[string]any{
			"kb": map[string]any{"source": "personal", "version": "1", "hash": "s1", "content": "SKILL BODY"},
		},
	}

	slim := bootstrapEffectiveView(full, false, "room-1", "codex")
	for _, kind := range bootstrapKinds {
		entries, _ := slim[kind].(map[string]any)
		for key, raw := range entries {
			item, _ := raw.(map[string]any)
			if _, ok := item["content"]; ok {
				t.Fatalf("default manifest leaked %s/%s content", kind, key)
			}
			if _, ok := item["config"]; ok {
				t.Fatalf("default manifest leaked %s/%s config", kind, key)
			}
			if item["hash"] == "" || item["source"] == "" {
				t.Fatalf("manifest %s/%s missing hash/source: %+v", kind, key, item)
			}
		}
	}
	skills, _ := slim["skills"].(map[string]any)
	kb, _ := skills["kb"].(map[string]any)
	uri, _ := kb["content_uri"].(string)
	if !strings.HasPrefix(uri, "xingyu://skill/kb/SKILL.md?") || !strings.Contains(uri, "room=room-1") || !strings.Contains(uri, "agent=codex") {
		t.Fatalf("skill manifest missing on-demand content_uri: %q", uri)
	}

	fullView := bootstrapEffectiveView(full, true, "room-1", "codex")
	mcpEntries, _ := fullView["mcp"].(map[string]any)
	x, _ := mcpEntries["xingyu"].(map[string]any)
	if x["config"] == nil {
		t.Fatalf("include_content should return MCP config: %+v", x)
	}
	rules, _ := fullView["rules"].(map[string]any)
	rule, _ := rules["team"].(map[string]any)
	if rule["content"] == nil {
		t.Fatalf("include_content should return rule content: %+v", rule)
	}
	skillsFull, _ := fullView["skills"].(map[string]any)
	kbFull, _ := skillsFull["kb"].(map[string]any)
	if kbFull["content"] != "SKILL BODY" {
		t.Fatalf("include_content should return skill content: %+v", kbFull)
	}
}

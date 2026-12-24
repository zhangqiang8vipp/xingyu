package mcp

import "strings"

// toolDocContains checks discovery/contract text in the tool description or the
// product playbook. Detailed validation contracts moved from tools/list into the
// playbook to keep the default MCP tool payload small.
func toolDocContains(td any, want string) bool {
	var desc string
	switch t := td.(type) {
	case ToolDef:
		desc = t.Description
	case *ToolDef:
		if t != nil {
			desc = t.Description
		}
	}
	if strings.Contains(desc, want) {
		return true
	}
	strip := func(s string) string { return strings.ReplaceAll(s, "`", "") }
	if strings.Contains(strip(desc), strip(want)) {
		return true
	}
	return strings.Contains(strip(productManualMarkdown), strip(want))
}

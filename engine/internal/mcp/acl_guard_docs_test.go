package mcp

import (
	"os"
	"strings"
	"testing"
)

// §148 tool descriptions and product manual must document the ACL grant / invitation guards.
func TestACLGuardDocs(t *testing.T) {
	raw, err := os.ReadFile("tools_registry.go")
	if err != nil {
		t.Fatalf("read tools_registry.go: %v", err)
	}
	reg := strings.ReplaceAll(string(raw), "\r\n", "\n")
	for _, want := range []string{
		"invite validates before DB access (§148): resource_type space|workspace|org_group",
		"role blank = viewer or one of owner|admin|editor|commenter|viewer|publisher|member, max_uses<=10000, ttl_hours<=8760 (400 otherwise)",
		"grant validates before DB access (§148): subject_type user|agent|group|public|share_token",
		"effect allow|deny (blank = allow), non-zero resource_id (400 otherwise)",
		"403 cannot grant a role higher than your own",
	} {
		if !strings.Contains(reg, want) {
			t.Errorf("tools_registry.go missing %q", want)
		}
	}
	for _, want := range []string{
		"Access writes (§148): `access_manage(action='grant')` and REST `POST /api/v1/spaces/{id}/acl` validate before DB access",
		"(403 cannot grant a role higher than your own)",
		"`space_manage(action='invite')` and REST `POST /api/v1/invitations` validate before DB access",
		"max_uses <= 10000, ttl_hours <= 8760 (400 otherwise)",
		"accepting an invitation bumps the resource authorization_epoch",
	} {
		if !strings.Contains(productManualMarkdown, want) {
			t.Errorf("product manual missing %q", want)
		}
	}
}

package mcp

import (
	"os"
	"strings"
	"testing"
)

// §149 tool descriptions and product manual must document the ACL grant / delegation revoke guards.
func TestACLRevokeGuardDocs(t *testing.T) {
	raw, err := os.ReadFile("tools_registry.go")
	if err != nil {
		t.Fatalf("read tools_registry.go: %v", err)
	}
	reg := strings.ReplaceAll(string(raw), "\r\n", "\n")
	for _, want := range []string{
		"revoke validates before DB access (§149): grant_id and delegation_id must not be the zero uuid (400 otherwise)",
		"revoking a grant requires administering the grant's resource and never revokes a role ranked above your own (403 cannot revoke a role higher than your own)",
		"a delegation can only be revoked by its delegating human or a tenant owner/admin",
	} {
		if !strings.Contains(reg, want) {
			t.Errorf("tools_registry.go missing %q", want)
		}
	}
	for _, want := range []string{
		"Revoke (§149): `access_manage(action='revoke')` validates before DB access",
		"grant_id and delegation_id must be non-zero uuids (400 otherwise)",
		"never revokes a role ranked above your own (403 cannot revoke a role higher than your own)",
		"a delegation can only be revoked by its delegating human or a tenant owner/admin",
	} {
		if !strings.Contains(productManualMarkdown, want) {
			t.Errorf("product manual missing %q", want)
		}
	}
	// The §148 grant/invite sentences must remain intact.
	if !strings.Contains(reg, "grant validates before DB access (§148)") || !strings.Contains(productManualMarkdown, "Access writes (§148)") {
		t.Error("§148 documentation was dropped")
	}
}

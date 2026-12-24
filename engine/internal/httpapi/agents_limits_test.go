package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

// TestListAgentsLimitsConfig pins the GET /api/v1/agents caps. The merged
// profile/relay loader treats a zero field as unbounded, so a regression to 0
// would silently drop the probe row and the truncation flags.
func TestListAgentsLimitsConfig(t *testing.T) {
	if listAgentsProfilesMax != 200 {
		t.Errorf("listAgentsProfilesMax = %d, want 200", listAgentsProfilesMax)
	}
	if listAgentsRelaysMax != 200 {
		t.Errorf("listAgentsRelaysMax = %d, want 200", listAgentsRelaysMax)
	}
	if listAgentsLoadLimits.profiles != listAgentsProfilesMax {
		t.Errorf("listAgentsLoadLimits.profiles = %d, want %d", listAgentsLoadLimits.profiles, listAgentsProfilesMax)
	}
	if listAgentsLoadLimits.relays != listAgentsRelaysMax {
		t.Errorf("listAgentsLoadLimits.relays = %d, want %d", listAgentsLoadLimits.relays, listAgentsRelaysMax)
	}
}

// TestListAgentsValidatesScopeBeforeDB checks listAgents keeps its read scope
// gate and scope enum validation ahead of any database access, and that valid
// requests reach the pool guard.
func TestListAgentsValidatesScopeBeforeDB(t *testing.T) {
	r := &Router{}
	readPC := templateTestPC("knowledge:read")
	t.Run("missing scope returns 403", func(t *testing.T) {
		rec := httptest.NewRecorder()
		r.listAgents(rec, httptest.NewRequest(http.MethodGet, "/api/v1/agents", nil), &domain.PrincipalContext{TenantID: readPC.TenantID, RequestID: "req-list-agents"})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d body=%s, want 403", rec.Code, rec.Body.String())
		}
	})
	t.Run("invalid scope returns 400", func(t *testing.T) {
		for _, scope := range []string{"bogus", "team", "mine,org"} {
			rec := httptest.NewRecorder()
			r.listAgents(rec, httptest.NewRequest(http.MethodGet, "/api/v1/agents?scope="+scope, nil), readPC)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("scope=%q status = %d body=%s, want 400", scope, rec.Code, rec.Body.String())
			}
			if msg := decodeBodyConsistencyError(t, rec); msg != "scope must be all, mine, or org" {
				t.Fatalf("scope=%q message = %q", scope, msg)
			}
		}
	})
	t.Run("valid scopes reach db guard", func(t *testing.T) {
		for _, path := range []string{"/api/v1/agents", "/api/v1/agents?scope=all", "/api/v1/agents?scope=mine", "/api/v1/agents?scope=org"} {
			rec := httptest.NewRecorder()
			r.listAgents(rec, httptest.NewRequest(http.MethodGet, path, nil), readPC)
			if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "db unavailable") {
				t.Fatalf("%s: status = %d body=%s, want 503 db unavailable", path, rec.Code, rec.Body.String())
			}
		}
	})
}

// TestListAgentsLimitsWireGuard locks listAgents onto the shared bounded
// loader: profiles and relays no longer have their own unbounded queries in
// conversations.go, the caps are passed through listAgentsLoadLimits and the
// truncation flags are surfaced on the response. The historical sender query
// keeps its LIMIT 200.
func TestListAgentsLimitsWireGuard(t *testing.T) {
	src, err := os.ReadFile("conversations.go")
	if err != nil {
		t.Fatalf("read conversations.go: %v", err)
	}
	text := strings.ReplaceAll(string(src), "\r\n", "\n")
	for _, check := range []struct {
		needle string
		want   int
	}{
		{"loadMergedAgentsAndRelays(req.Context(), tx, pc, listAgentsLoadLimits)", 1},
		{"profilesTruncated = profilesCut", 1},
		{"relaysTruncated = relaysCut", 1},
		{`"profiles_truncated": profilesTruncated,`, 1},
		{`"relays_truncated":   relaysTruncated,`, 1},
		{"SELECT DISTINCT from_agent FROM agent_room_messages", 1},
		{"LIMIT 200", 1},
		{`if r.svc.AppPool == nil {`, 1},
		{`"db unavailable"`, 1},
		{"FROM agent_relay_nodes", 0},
		{"ORDER BY a.display_name, a.handle", 0},
		{"ORDER BY last_seen_at DESC", 0},
		{"myID", 0},
	} {
		if got := strings.Count(text, check.needle); got != check.want {
			t.Errorf("conversations.go count(%q) = %d, want %d", check.needle, got, check.want)
		}
	}
	limitsSrc, err := os.ReadFile("agents_limits.go")
	if err != nil {
		t.Fatalf("read agents_limits.go: %v", err)
	}
	ls := string(limitsSrc)
	for _, needle := range []string{
		"listAgentsProfilesMax = 200",
		"listAgentsRelaysMax   = 200",
		"var listAgentsLoadLimits = agentLoadLimits{",
		"profiles: listAgentsProfilesMax",
		"relays:   listAgentsRelaysMax",
	} {
		if !strings.Contains(ls, needle) {
			t.Errorf("agents_limits.go missing %q", needle)
		}
	}
}

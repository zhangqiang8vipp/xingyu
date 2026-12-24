package httpapi

import (
	"os"
	"strings"
	"testing"
)

func TestAgentLoadBudget(t *testing.T) {
	t.Run("bounded overflow marks truncated and rejects probe row", func(t *testing.T) {
		b := agentLoadBudget{max: 3}
		for i := 0; i < 3; i++ {
			if !b.accept() {
				t.Fatalf("accept #%d = false, want true", i+1)
			}
		}
		if b.truncated {
			t.Fatal("truncated must stay false while within budget")
		}
		if b.accept() {
			t.Fatal("accept beyond budget = true, want false")
		}
		if !b.truncated {
			t.Fatal("truncated = false after rejecting a row, want true")
		}
		if b.accept() {
			t.Fatal("later accept = true, want false once truncated")
		}
	})

	t.Run("exact budget is not truncated", func(t *testing.T) {
		b := agentLoadBudget{max: 2}
		if !b.accept() || !b.accept() {
			t.Fatal("first two accepts must succeed")
		}
		if b.truncated {
			t.Fatal("reaching the cap exactly must not set truncated")
		}
	})

	t.Run("zero max is unbounded", func(t *testing.T) {
		b := agentLoadBudget{}
		for i := 0; i < 1000; i++ {
			if !b.accept() {
				t.Fatalf("unbounded accept #%d = false, want true", i+1)
			}
		}
		if b.truncated {
			t.Fatal("unbounded budget must never report truncation")
		}
	})
}

// TestDirectoryOverviewLimitsWireGuard locks the bounded side panels of
// directoryOverview: agent profiles and relay nodes are fetched with a probe
// row (LIMIT max+1) guarded by agentLoadBudget and surface truncation flags;
// human presence and contact annotations are scoped to the human page ids
// instead of scanning every row of their tables.
func TestDirectoryOverviewLimitsWireGuard(t *testing.T) {
	src, err := os.ReadFile("contacts.go")
	if err != nil {
		t.Fatalf("read contacts.go: %v", err)
	}
	text := strings.ReplaceAll(string(src), "\r\n", "\n")
	for _, check := range []struct {
		needle string
		want   int
	}{
		{`profilesSQL += "\n\t\tLIMIT $3"`, 1},
		{`relaysSQL += "\n\t\tLIMIT $2"`, 1},
		{"profileArgs = append(profileArgs, limits.profiles+1)", 1},
		{"relayArgs = append(relayArgs, limits.relays+1)", 1},
		{"profileBudget.accept()", 1},
		{"relayBudget.accept()", 1},
		{"profileBudget := agentLoadBudget{max: limits.profiles}", 1},
		{"relayBudget := agentLoadBudget{max: limits.relays}", 1},
		{"return agents, relays, profileBudget.truncated, relayBudget.truncated, nil", 1},
		{"loadMergedAgentsAndRelays(req.Context(), tx, pc, directoryOverviewAgentLoadLimits)", 1},
		{"agentsOut, relaysOut, agentsTruncated, relaysTruncated, err = r.loadMergedAgentsAndRelays", 1},
		{`"agents_truncated":        agentsTruncated`, 1},
		{`"relays_truncated":        relaysTruncated`, 1},
		{"loadHumanPresenceFor(req.Context(), tx, pc.TenantID, humanIDs)", 1},
		{"AND principal_id = ANY($2::uuid[])", 1},
		{"AND contact_principal_id = ANY($3::uuid[])", 1},
		{", pc.TenantID, me, humanIDs)", 1},
		{"len(humanIDs) > 0", 1},
		{"r.loadHumanPresence(req.Context(), tx, pc.TenantID)", 0}, // listContacts now uses loadHumanPresenceFor on page ids only
	} {
		if got := strings.Count(text, check.needle); got != check.want {
			t.Errorf("contacts.go count(%q) = %d, want %d", check.needle, got, check.want)
		}
	}
	// The overview annotation query must not keep its old unbounded shape.
	if strings.Contains(text, "WHERE tenant_id = $1 AND owner_principal_id = $2 AND contact_principal_id IS NOT NULL\n\t\t\t`, pc.TenantID, me)") {
		t.Error("contacts.go still has the unbounded user_contacts annotation query")
	}
	budgetSrc, err := os.ReadFile("directory_overview_limits.go")
	if err != nil {
		t.Fatalf("read directory_overview_limits.go: %v", err)
	}
	bs := string(budgetSrc)
	for _, needle := range []string{
		"directoryOverviewAgentsMax = 200",
		"directoryOverviewRelaysMax = 200",
		"var directoryOverviewAgentLoadLimits = agentLoadLimits{",
		"profiles: directoryOverviewAgentsMax",
		"relays:   directoryOverviewRelaysMax",
	} {
		if !strings.Contains(bs, needle) {
			t.Errorf("directory_overview_limits.go missing %q", needle)
		}
	}
}

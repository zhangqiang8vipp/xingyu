package httpapi

import (
	"os"
	"strings"
	"testing"
)

func TestOrgTreeRowBudget(t *testing.T) {
	t.Run("overflow marks truncated and rejects probe row", func(t *testing.T) {
		b := newOrgTreeRowBudget(3)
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
		b := newOrgTreeRowBudget(2)
		if !b.accept() || !b.accept() {
			t.Fatal("first two accepts must succeed")
		}
		if b.truncated {
			t.Fatal("reaching the cap exactly must not set truncated")
		}
	})

	t.Run("zero budget rejects immediately", func(t *testing.T) {
		b := newOrgTreeRowBudget(0)
		if b.accept() || !b.truncated {
			t.Fatalf("accept=%v truncated=%v, want false,true", b.accept(), b.truncated)
		}
	})
}

// TestDirectoryOverviewOrgTreeWireGuard locks the bounded organization tree
// loading in directoryOverview: each of the four queries must request
// directoryOverviewOrgTreeMax+1 rows with a deterministic (created_at, id)
// order, feed a budget that breaks on the probe row, and surface the combined
// truncation flag in the response.
func TestDirectoryOverviewOrgTreeWireGuard(t *testing.T) {
	src, err := os.ReadFile("contacts.go")
	if err != nil {
		t.Fatalf("read contacts.go: %v", err)
	}
	text := strings.ReplaceAll(string(src), "\r\n", "\n")
	for _, check := range []struct {
		needle string
		want   int
	}{
		{"ORDER BY created_at ASC, id ASC\n\t\t\tLIMIT $2", 4},
		{"pc.TenantID, directoryOverviewOrgTreeMax+1)", 4},
		{"newOrgTreeRowBudget(directoryOverviewOrgTreeMax)", 4},
		{"orgBudget.accept()", 1},
		{"unitBudget.accept()", 1},
		{"teamBudget.accept()", 1},
		{"memberBudget.accept()", 1},
		{"orgTreeTruncated := false", 1},
		{"orgTreeTruncated = orgBudget.truncated || unitBudget.truncated || teamBudget.truncated || memberBudget.truncated", 1},
		{`"organizations_truncated": orgTreeTruncated`, 1},
	} {
		if got := strings.Count(text, check.needle); got != check.want {
			t.Errorf("contacts.go count(%q) = %d, want %d", check.needle, got, check.want)
		}
	}
	for _, table := range []string{"organizations", "organization_units", "organization_teams", "organization_members"} {
		unbounded := "FROM " + table + "\n\t\t\tWHERE tenant_id = $1\n\t\t\tORDER BY created_at ASC\n"
		if strings.Contains(text, unbounded) {
			t.Errorf("contacts.go still has an unbounded %s query in directoryOverview", table)
		}
	}
	budgetSrc, err := os.ReadFile("directory_overview_orgtree.go")
	if err != nil {
		t.Fatalf("read directory_overview_orgtree.go: %v", err)
	}
	if !strings.Contains(string(budgetSrc), "const directoryOverviewOrgTreeMax = 200") {
		t.Error("directory_overview_orgtree.go must define directoryOverviewOrgTreeMax = 200")
	}
}

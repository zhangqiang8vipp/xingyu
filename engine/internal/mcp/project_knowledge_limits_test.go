package mcp

import (
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestProjectSpaceIDs(t *testing.T) {
	if got := projectSpaceIDs(nil); got != nil {
		t.Errorf("projectSpaceIDs(nil) = %v, want nil", got)
	}
	if got := projectSpaceIDs([]projectSpaceNode{}); got != nil {
		t.Errorf("projectSpaceIDs(empty) = %v, want nil", got)
	}
	a, b := uuid.New(), uuid.New()
	got := projectSpaceIDs([]projectSpaceNode{{ID: a}, {ID: b}})
	if len(got) != 2 || got[0] != a || got[1] != b {
		t.Errorf("projectSpaceIDs = %v, want [%v %v]", got, a, b)
	}
}

func TestProjectKnowledgeCountsScopedToSpaces(t *testing.T) {
	raw, err := os.ReadFile("project_knowledge.go")
	if err != nil {
		t.Fatalf("read project_knowledge.go: %v", err)
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	for _, want := range []string{
		"func projectSpaceIDs(nodes []projectSpaceNode) []uuid.UUID {",
		"if len(nodes) == 0 {\n\t\treturn nil\n\t}",
		"if len(nodes) == 0 {\n\t\treturn nodes, docs, nil\n\t}",
		"WHERE deleted_at IS NULL AND space_id = ANY($1::uuid[])",
		"GROUP BY space_id\n\t`, projectSpaceIDs(nodes))",
		"const projectSpaceScanLimit = 5000",
		"WHERE s.deleted_at IS NULL\n\t\tORDER BY s.created_at, s.id\n\t\tLIMIT $1\n\t`, projectSpaceScanLimit)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("project knowledge count guard missing %q", want)
		}
	}
	banned := []string{
		"FROM documents\n\t\tWHERE deleted_at IS NULL\n\t\tGROUP BY space_id",
		"JOIN workspaces w ON w.id = s.workspace_id\n\t\tWHERE s.deleted_at IS NULL\n\t`)",
	}
	for _, b := range banned {
		if strings.Contains(text, b) {
			t.Errorf("project knowledge still runs an unbounded query: %q", b)
		}
	}
}

package main

import (
	"path/filepath"
	"testing"
)

// Offline gate: the eval fixture must stay well-formed even when the live
// production eval cannot run (e.g. missing PAT secret or local unit tests).
func TestRetrievalEvalFixture(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "eval", "retrieval-eval.json")
	ef, err := loadCases(path)
	if err != nil {
		t.Fatalf("loadCases(%s): %v", path, err)
	}
	if len(ef.Cases) < 10 {
		t.Fatalf("eval fixture has %d cases, want >= 10", len(ef.Cases))
	}
	seen := map[string]bool{}
	for _, c := range ef.Cases {
		if c.ID == "" || c.Query == "" || c.Category == "" {
			t.Fatalf("incomplete eval case: %+v", c)
		}
		if seen[c.ID] {
			t.Fatalf("duplicate eval case id: %s", c.ID)
		}
		seen[c.ID] = true
		if len(c.AcceptedDocIDs) == 0 || c.ExpectedASTContains == "" {
			t.Fatalf("case %s missing accepted_doc_ids or expected_ast_contains", c.ID)
		}
	}
}

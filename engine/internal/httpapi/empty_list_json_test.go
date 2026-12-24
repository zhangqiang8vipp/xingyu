package httpapi

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestParityListHandlersInitializeEmptySlices guards against regressing the
// empty-list JSON contract ([] instead of null) in the parity list handlers.
func TestParityListHandlersInitializeEmptySlices(t *testing.T) {
	src, err := os.ReadFile("router_parity.go")
	if err != nil {
		t.Fatalf("read router_parity.go: %v", err)
	}
	text := string(src)
	if loc := regexp.MustCompile(`var out \[\]\w+`).FindStringIndex(text); loc != nil {
		t.Fatalf("router_parity.go still declares a nil out slice at byte %d: %q", loc[0], text[loc[0]:loc[1]])
	}
	rows := []string{"clientRow", "actRow", "blobRow", "linkRow", "catRow"}
	for _, row := range rows {
		want := "out := []" + row + "{}"
		if !regexp.MustCompile(regexp.QuoteMeta(want)).MatchString(text) {
			t.Errorf("router_parity.go missing empty-slice initialization %q", want)
		}
	}

	// The organization tree list handlers moved to organizations_tree_read.go
	// with keyset pagination; their pages start from make([]T, 0, limit) so an
	// empty result still serializes as [] rather than null.
	orgSrc, err := os.ReadFile("organizations_tree_read.go")
	if err != nil {
		t.Fatalf("read organizations_tree_read.go: %v", err)
	}
	if !strings.Contains(string(orgSrc), "out := make([]T, 0, limit)") {
		t.Errorf("organizations_tree_read.go missing empty-slice page initialization")
	}
}

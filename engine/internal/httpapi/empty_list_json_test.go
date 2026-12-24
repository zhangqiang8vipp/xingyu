package httpapi

import (
	"os"
	"regexp"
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
	rows := []string{"clientRow", "actRow", "blobRow", "linkRow", "catRow", "orgRow", "unitRow", "teamRow", "memberRow"}
	for _, row := range rows {
		want := "out := []" + row + "{}"
		if !regexp.MustCompile(regexp.QuoteMeta(want)).MatchString(text) {
			t.Errorf("router_parity.go missing empty-slice initialization %q", want)
		}
	}
}

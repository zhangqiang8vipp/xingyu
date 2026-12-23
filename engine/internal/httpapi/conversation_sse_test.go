package httpapi

import (
	"testing"

	"github.com/google/uuid"
)

func TestPrincipalIDsFromMembers(t *testing.T) {
	a := uuid.New()
	b := uuid.New()
	got := principalIDsFromMembers([]string{
		a.String(),
		"  " + a.String() + "  ", // duplicate with whitespace
		"doubao-app",             // agent handle, not a principal
		"not-a-uuid",
		"",
		b.String(),
		uuid.Nil.String(), // nil must never become a recipient
	})
	if len(got) != 2 {
		t.Fatalf("recipient count = %d, want 2: %v", len(got), got)
	}
	if _, ok := got[a]; !ok {
		t.Fatalf("missing %s", a)
	}
	if _, ok := got[b]; !ok {
		t.Fatalf("missing %s", b)
	}
	if _, ok := got[uuid.Nil]; ok {
		t.Fatalf("nil uuid must be skipped")
	}
}

func TestPrincipalIDsFromMembersEmpty(t *testing.T) {
	got := principalIDsFromMembers(nil)
	if got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil set, got %v", got)
	}
}

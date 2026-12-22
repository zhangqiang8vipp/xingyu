package httpapi

import "testing"

func TestNormalizeMemberID(t *testing.T) {
	cases := []struct {
		name string
		kind string
		in   string
		want string
		ok   bool
	}{
		{"agent handle", "agent:", "@agy-app", "agy-app", true},
		{"human uuid", "human:", " 1234 ", "1234", true},
		{"empty", "agent:", " @ ", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := normalizeMemberID(tc.kind, tc.in)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("normalizeMemberID(%q,%q) = (%q,%v), want (%q,%v)", tc.kind, tc.in, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestDMKeyForIsOrderIndependent(t *testing.T) {
	a := conversationMemberInput{ID: "User-A", Type: "human"}
	b := conversationMemberInput{ID: "agy-app", Type: "agent"}
	if dmKeyFor(a, b) != dmKeyFor(b, a) {
		t.Fatal("dm key must not depend on member order")
	}
	if dmKeyFor(a, b) == dmKeyFor(a, conversationMemberInput{ID: "codex", Type: "agent"}) {
		t.Fatal("different DM peers must not share a key")
	}
}

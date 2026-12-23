package httpapi

import (
	"reflect"
	"testing"
)

func TestContactRequestTransition(t *testing.T) {
	my, peer := contactRequestTransition(false)
	if my != "pending_outgoing" || peer != "pending_incoming" {
		t.Fatalf("new request = (%q,%q), want (pending_outgoing,pending_incoming)", my, peer)
	}
	my, peer = contactRequestTransition(true)
	if my != "accepted" || peer != "accepted" {
		t.Fatalf("reciprocal request = (%q,%q), want (accepted,accepted)", my, peer)
	}
}

func TestExtractAgentModels(t *testing.T) {
	caps := map[string]any{
		"models":        []any{"claude-opus-4-6", "claude-sonnet-4-5", "CLAUDE-OPUS-4-6", ""},
		"model":         "claude-haiku-4-5",
		"default_model": "claude-sonnet-4-5",
	}
	got := extractAgentModels(caps)
	want := []string{"claude-opus-4-6", "claude-sonnet-4-5", "claude-haiku-4-5"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("extractAgentModels = %v, want %v", got, want)
	}
	if got := extractAgentModels(nil); got != nil {
		t.Fatalf("expected nil for nil caps, got %v", got)
	}
}

func TestNormalizeOrgIDTag(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"", "", true},
		{"  org-core-01  ", "org-core-01", true},
		{"550e8400-e29b-41d4-a716-446655440000", "550e8400-e29b-41d4-a716-446655440000", true},
		{"bad id", "", false},
		{"组织", "", false},
	}
	for _, tc := range cases {
		got, ok := normalizeOrgIDTag(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("normalizeOrgIDTag(%q) = (%q,%v), want (%q,%v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestSanitizeContactTags(t *testing.T) {
	got := sanitizeContactTags([]string{" 核心 ", "core", "核心", "", "卫健委"})
	want := []string{"核心", "core", "卫健委"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sanitizeContactTags = %v, want %v", got, want)
	}
}

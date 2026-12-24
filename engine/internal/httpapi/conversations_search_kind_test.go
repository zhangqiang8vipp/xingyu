package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func TestParseConversationSearchKind(t *testing.T) {
	if got, err := parseConversationSearchKind("  "); err != nil || got != "" {
		t.Fatalf("blank kind = %q err=%v, want empty no error", got, err)
	}
	// Every message kind accepted by POST messages is accepted by the search filter, case-insensitively.
	for _, k := range []string{"chat", "handoff", "decision", "question", "status", "review", "dispatch", "result", "checkpoint"} {
		for _, raw := range []string{k, " " + strings.ToUpper(k) + " "} {
			got, err := parseConversationSearchKind(raw)
			if err != nil || got != k {
				t.Fatalf("kind %q = %q err=%v, want %q", raw, got, err, k)
			}
		}
		if !conversationMessageKinds[k] {
			t.Fatalf("conversationMessageKinds missing %q", k)
		}
	}
	for _, bad := range []string{"channel", "task", "dm", "GROUP", "all"} {
		_, err := parseConversationSearchKind(bad)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != conversationSearchKindError {
			t.Fatalf("bad kind %q err = %v, want 400 %q", bad, err, conversationSearchKindError)
		}
	}
	if !strings.Contains(conversationSearchKindError, "dispatch") || !strings.Contains(conversationSearchKindError, "checkpoint") {
		t.Fatalf("kind error message should list the accepted kinds: %q", conversationSearchKindError)
	}
}

func TestParseConversationSearchSender(t *testing.T) {
	cases := map[string]string{
		"":                      "",
		"   ":                   "",
		"@Claude":               "claude",
		"  @AGY  ":              "agy",
		"Claude":                "claude",
		"@@claude":              "@claude",
		"codex-reviewer":        "codex-reviewer",
		strings.Repeat("a", 64): strings.Repeat("a", 64),
	}
	for raw, want := range cases {
		got, err := parseConversationSearchSender(raw)
		if err != nil || got != want {
			t.Fatalf("parseConversationSearchSender(%q) = %q err=%v, want %q", raw, got, err, want)
		}
	}
	// Same handle rules as for_agent: present-but-empty, oversized or whitespace-containing
	// values are rejected with 400 instead of being sent to SQL as an arbitrary pattern.
	for _, bad := range []string{"@", " @ ", "a b", "claude\tx", "claude\nx", strings.Repeat("a", 65)} {
		_, err := parseConversationSearchSender(bad)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "from_agent must be an agent handle" {
			t.Fatalf("parseConversationSearchSender(%q) err = %v, want 400 from_agent must be an agent handle", bad, err)
		}
	}
	// parseConversationAgentHandle names the offending parameter for for_agent callers too.
	if _, err := parseConversationAgentHandle("for_agent", " "); err != nil {
		t.Fatalf("blank for_agent must mean no filter, got %v", err)
	}
	if _, err := parseConversationAgentHandle("for_agent", "a b"); err == nil {
		t.Fatal("for_agent with whitespace must be rejected")
	} else if appErr, ok := err.(*domain.AppError); !ok || appErr.Message != "for_agent must be an agent handle" {
		t.Fatalf("for_agent whitespace err = %v, want for_agent must be an agent handle", err)
	}
}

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
		"":               "",
		"   ":            "",
		"@Claude":        "claude",
		"  @AGY  ":       "agy",
		"Claude":         "claude",
		"@@claude":       "@claude",
		"codex-reviewer": "codex-reviewer",
	}
	for raw, want := range cases {
		if got := parseConversationSearchSender(raw); got != want {
			t.Fatalf("parseConversationSearchSender(%q) = %q, want %q", raw, got, want)
		}
	}
}

package httpapi

import (
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/mcp"
)

func TestValidateConversationTaskActionBodyP2(t *testing.T) {
	p4 := 4
	badPrio := 6
	due := "2026-12-25T10:00:00+08:00"
	badDue := "tomorrow"

	got, err := validateConversationTaskActionBody("update", conversationTaskActionBody{Priority: &p4, DueAt: &due})
	if err != nil {
		t.Fatalf("valid update rejected: %v", err)
	}
	if !got.HasPriority || got.Priority != 4 || !got.HasDueAt || got.DueAt != "2026-12-25T02:00:00Z" {
		t.Fatalf("unexpected parsed update: %+v", got)
	}
	clear := ""
	got, err = validateConversationTaskActionBody("update", conversationTaskActionBody{DueAt: &clear})
	if err != nil || !got.HasDueAt || got.DueAt != "" || got.HasPriority {
		t.Fatalf("clear due_at parsed: %+v err=%v", got, err)
	}
	for _, tc := range []struct {
		name   string
		action string
		body   conversationTaskActionBody
		want   string
	}{
		{"update empty", "update", conversationTaskActionBody{}, "update requires priority and/or due_at"},
		{"bad priority", "update", conversationTaskActionBody{Priority: &badPrio}, "priority must be between 1 and 5"},
		{"bad due", "update", conversationTaskActionBody{DueAt: &badDue}, "due_at must be an RFC3339 timestamp"},
		{"priority on claim", "claim", conversationTaskActionBody{Priority: &p4}, "priority is only supported with action=update"},
		{"due on claim", "claim", conversationTaskActionBody{DueAt: &due}, "due_at is only supported with action=update"},
		{"handoff on fail", "fail", conversationTaskActionBody{Handoff: &mcp.TaskHandoff{Summary: "x"}}, "handoff is only supported with action=complete"},
		{"usage on retry", "retry", conversationTaskActionBody{Usage: &mcp.TaskUsage{InputTokens: 1}}, "usage is only supported with action=complete or action=fail"},
		{"empty handoff", "complete", conversationTaskActionBody{Handoff: &mcp.TaskHandoff{}}, "handoff must include at least one"},
		{"empty usage", "complete", conversationTaskActionBody{Usage: &mcp.TaskUsage{}}, "usage must include model"},
	} {
		if _, err := validateConversationTaskActionBody(tc.action, tc.body); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", tc.name, tc.want, err)
		}
	}
	got, err = validateConversationTaskActionBody("complete", conversationTaskActionBody{
		Handoff: &mcp.TaskHandoff{Summary: "done", NextSteps: []string{" deploy "}},
		Usage:   &mcp.TaskUsage{InputTokens: 100, OutputTokens: 50, CostUSD: 0.02, Model: "gpt-x"},
	})
	if err != nil || got.Handoff["summary"] != "done" || got.Usage["input_tokens"] != int64(100) {
		t.Fatalf("valid complete bundle: %+v err=%v", got, err)
	}
}

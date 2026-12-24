package httpapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConversationMemberEventWiring(t *testing.T) {
	read := func(parts ...string) string {
		raw, err := os.ReadFile(filepath.Join(parts...))
		if err != nil {
			t.Fatalf("read %v: %v", parts, err)
		}
		return strings.ReplaceAll(string(raw), "\r\n", "\n")
	}
	httpCases := []struct {
		rel  string
		want []string
	}{
		{"conversation_sse.go", []string{
			"func conversationMemberPayload(convID uuid.UUID, action string, members []map[string]any, actor uuid.UUID) map[string]any {",
			`"conversation_id": convID.String(),`,
			`"action":          action,`,
			`"members":         members,`,
			`payload["actor_principal_id"] = actor.String()`,
		}},
		{"conversations.go", []string{
			`"conversation.member", conversationMemberPayload(convID, "added", membersPayload, pc.EffectiveUserID())`,
			`"conversation.member", conversationMemberPayload(convID, "removed", []map[string]any{removedMember}, pc.EffectiveUserID()), recipients)`,
			`"conversation.member", conversationMemberPayload(convID, "left", []map[string]any{{"member_type": "human", "member_id": actor}}, pc.EffectiveUserID()), recipients)`,
		}},
		{"conversation_invites.go", []string{
			`"conversation.member", conversationMemberPayload(convID, "joined",`,
		}},
	}
	for _, c := range httpCases {
		src := read(c.rel)
		for _, want := range c.want {
			if !strings.Contains(src, want) {
				t.Errorf("%s missing %q", c.rel, want)
			}
		}
	}
	mcpCases := []struct {
		rel  string
		want []string
	}{
		{"conversations.go", []string{
			"func conversationMemberEventPayload(convID uuid.UUID, action string, members []map[string]any, actor uuid.UUID) map[string]any {",
			`"conversation_id": convID.String(),`,
			`"action":          action,`,
			`payload["actor_principal_id"] = actor.String()`,
		}},
		{"conversation_manage.go", []string{
			`"conversation.member", conversationMemberEventPayload(convID, "added", added, pc.EffectiveUserID())`,
			`"conversation.member", conversationMemberEventPayload(convID, "removed",`,
		}},
		{"conversation_manage_members.go", []string{
			`"conversation.member", conversationMemberEventPayload(convID, "left",`,
		}},
		{"conversation_invites.go", []string{
			`"conversation.member", conversationMemberEventPayload(convID, "joined",`,
		}},
	}
	for _, c := range mcpCases {
		src := read("..", "mcp", c.rel)
		for _, want := range c.want {
			if !strings.Contains(src, want) {
				t.Errorf("mcp/%s missing %q", c.rel, want)
			}
		}
	}
	manual := read("..", "mcp", "prompts_resources.go")
	for _, want := range []string{
		"`conversation.member`",
		"`{conversation_id, action (added|removed|left|joined), members[], actor_principal_id?}`",
	} {
		if !strings.Contains(manual, want) {
			t.Errorf("product manual missing %q", want)
		}
	}
}

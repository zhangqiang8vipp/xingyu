package mcp

import (
	"testing"

	"github.com/google/uuid"
)

func TestConversationLifecycleWebhookAllowlist(t *testing.T) {
	for _, ev := range []string{"conversation.updated", "conversation.deleted", "conversation.task"} {
		if !conversationLifecycleWebhookEvents[ev] {
			t.Fatalf("expected %s to be mirrored to webhooks", ev)
		}
	}
	for _, ev := range []string{"conversation.message", "conversation.read", "conversation.mention", ""} {
		if conversationLifecycleWebhookEvents[ev] {
			t.Fatalf("%s must not be emitted as a lifecycle webhook", ev)
		}
	}
	var s *Server
	s.emitConversationLifecycleWebhook(t.Context(), uuid.New(), uuid.New(), "conversation.updated", map[string]any{})
	s.broadcastConversationEventToRecipients(t.Context(), nil, uuid.New(), "conversation.deleted", nil, nil)
}

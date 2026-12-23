package httpapi

import (
	"testing"

	"github.com/google/uuid"
)

func TestConversationLifecycleWebhookAllowlist(t *testing.T) {
	for _, ev := range []string{"conversation.updated", "conversation.deleted", "conversation.task"} {
		if !ConversationLifecycleWebhookEvents[ev] {
			t.Fatalf("expected %s to be mirrored to webhooks", ev)
		}
	}
	for _, ev := range []string{"conversation.message", "conversation.read", "conversation.join_request", "conversation.mention", "war_room.message", ""} {
		if ConversationLifecycleWebhookEvents[ev] {
			t.Fatalf("%s must not be emitted as a lifecycle webhook", ev)
		}
	}
	// Nil router / nil pool must be a safe no-op (no panic) so callers need no guards.
	var r *Router
	r.emitConversationLifecycleWebhook(t.Context(), uuid.New(), uuid.New(), "conversation.updated", map[string]any{})
	(&Router{}).emitConversationLifecycleWebhook(t.Context(), uuid.New(), uuid.New(), "conversation.updated", nil)
	r.broadcastConversationEventToRecipients(t.Context(), uuid.New(), uuid.New(), "conversation.deleted", map[string]any{"conversation_id": "x"}, nil)
}

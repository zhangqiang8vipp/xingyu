package mcp

import (
	"testing"

	"github.com/google/uuid"
)

func TestConversationMemberEventPayloadRoom(t *testing.T) {
	convID := uuid.New()
	actor := uuid.New()
	members := []map[string]any{{"member_type": "agent", "member_id": "@doubao-app", "role": "member"}}
	got := conversationMemberEventPayload(convID, " TrustmoreVulnerabilityFix ", "added", members, actor)
	if got == nil {
		t.Fatal("expected payload")
	}
	if got["conversation_id"] != convID.String() || got["room"] != "TrustmoreVulnerabilityFix" ||
		got["action"] != "added" || got["actor_principal_id"] != actor.String() {
		t.Fatalf("unexpected member payload: %v", got)
	}
	if ms, ok := got["members"].([]map[string]any); !ok || len(ms) != 1 {
		t.Fatalf("members = %#v", got["members"])
	}
	// Blank room falls back to the conversation id, matching the REST helper and
	// COALESCE(NULLIF(room, ''), id::text) room key resolution.
	got = conversationMemberEventPayload(convID, "  ", "left", nil, uuid.Nil)
	if got == nil {
		t.Fatal("expected payload")
	}
	if got["room"] != convID.String() {
		t.Fatalf("blank room must fall back to conversation id, got %v", got["room"])
	}
	if _, ok := got["actor_principal_id"]; ok {
		t.Fatalf("nil actor must be omitted: %v", got)
	}
	if ms, ok := got["members"].([]map[string]any); !ok || len(ms) != 0 {
		t.Fatalf("nil members must become empty list: %#v", got["members"])
	}
	if conversationMemberEventPayload(uuid.Nil, "room-1", "added", nil, actor) != nil {
		t.Fatal("nil conversation id must yield nil payload")
	}
	if conversationMemberEventPayload(convID, "room-1", "", nil, actor) != nil {
		t.Fatal("empty action must yield nil payload")
	}
}

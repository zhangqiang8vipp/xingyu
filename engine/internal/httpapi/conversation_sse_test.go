package httpapi

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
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

func TestConversationReadPayload(t *testing.T) {
	convID := uuid.New()
	readID := uuid.New()
	at := time.Date(2026, 12, 23, 8, 30, 0, 0, time.FixedZone("CST", 8*3600))
	got := conversationReadPayload(convID, "room-1", "user:abc", readID, at, 0, "rest")
	if got == nil {
		t.Fatalf("expected payload")
	}
	if got["conversation_id"] != convID.String() || got["room"] != "room-1" || got["reader"] != "user:abc" {
		t.Fatalf("unexpected identity fields: %v", got)
	}
	if got["last_read_id"] != readID.String() {
		t.Fatalf("last_read_id = %v", got["last_read_id"])
	}
	if got["last_read_at"] != "2026-12-23T00:30:00Z" {
		t.Fatalf("last_read_at must be UTC RFC3339, got %v", got["last_read_at"])
	}
	if got["unread"] != 0 || got["source"] != "rest" {
		t.Fatalf("unexpected unread/source: %v", got)
	}
	// Nothing to announce without an actual cursor target.
	if p := conversationReadPayload(convID, "room-1", "user:abc", uuid.Nil, at, 0, "rest"); p != nil {
		t.Fatalf("nil read id must yield nil payload, got %v", p)
	}
	if p := conversationReadPayload(uuid.Nil, "room-1", "user:abc", readID, at, 0, "rest"); p != nil {
		t.Fatalf("nil conversation id must yield nil payload, got %v", p)
	}
}

func TestConversationMemberPayload(t *testing.T) {
	convID := uuid.New()
	actor := uuid.New()
	members := []map[string]any{{"member_type": "human", "member_id": actor.String(), "role": "member"}}
	got := conversationMemberPayload(convID, "room-1", "added", members, actor)
	if got == nil {
		t.Fatal("expected payload")
	}
	if got["conversation_id"] != convID.String() || got["room"] != "room-1" || got["action"] != "added" || got["actor_principal_id"] != actor.String() {
		t.Fatalf("unexpected member payload: %v", got)
	}
	if ms, ok := got["members"].([]map[string]any); !ok || len(ms) != 1 {
		t.Fatalf("members = %#v", got["members"])
	}
	// Nil actor is omitted; nil members serialize as an empty list.
	got = conversationMemberPayload(convID, "  ", "left", nil, uuid.Nil)
	if got == nil {
		t.Fatal("expected payload")
	}
	if got["room"] != convID.String() {
		t.Fatalf("blank room must fall back to the conversation id, got %v", got["room"])
	}
	if _, ok := got["actor_principal_id"]; ok {
		t.Fatalf("nil actor must be omitted: %v", got)
	}
	if ms, ok := got["members"].([]map[string]any); !ok || len(ms) != 0 {
		t.Fatalf("nil members must become empty list: %#v", got["members"])
	}
	if conversationMemberPayload(uuid.Nil, "room-1", "added", nil, actor) != nil {
		t.Fatal("nil conversation id must yield nil payload")
	}
	if conversationMemberPayload(convID, "room-1", "", nil, actor) != nil {
		t.Fatal("empty action must yield nil payload")
	}
}

func TestSelfRecipients(t *testing.T) {
	if got := selfRecipients(nil); got != nil {
		t.Fatalf("nil principal must yield nil recipients, got %v", got)
	}
	if got := selfRecipients(&domain.PrincipalContext{}); got != nil {
		t.Fatalf("zero principal must yield nil recipients, got %v", got)
	}
	actor := uuid.New()
	got := selfRecipients(&domain.PrincipalContext{ActorID: actor})
	if len(got) != 1 {
		t.Fatalf("recipients = %v, want only actor", got)
	}
	if _, ok := got[actor]; !ok {
		t.Fatalf("missing actor %s", actor)
	}
	// On-behalf-of principals sync the effective user's devices, not the actor's.
	ob := uuid.New()
	got = selfRecipients(&domain.PrincipalContext{ActorID: actor, OnBehalfOfID: &ob})
	if len(got) != 1 {
		t.Fatalf("recipients = %v, want only on-behalf-of user", got)
	}
	if _, ok := got[ob]; !ok {
		t.Fatalf("missing on-behalf-of %s", ob)
	}
	if _, ok := got[actor]; ok {
		t.Fatalf("actor must not receive the on-behalf-of user's read event")
	}
}

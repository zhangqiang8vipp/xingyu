package httpapi

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestConversationMessageWebhookPayload(t *testing.T) {
	conv := uuid.New()
	msg := uuid.New()
	at := time.Date(2026, 12, 23, 9, 30, 0, 0, time.UTC)
	reply := "reply-1"
	session := "sess-1"
	model := "claude-opus"

	m := conversationMessage{
		ID: msg, ConversationID: conv, Room: "room-x", Kind: "dispatch", Status: "open",
		From: "human", Body: "hello @agy", At: at,
		To: "agy-app", ToAgents: []string{"agy-app"}, Mentions: []string{"agy-app"},
		ClientMsgID: "idem-1", ReplyTo: &reply, Session: &session, Model: &model,
	}
	p := conversationMessageWebhookPayload(m, "研发群", "group", []string{"user-1"}, "principal-9")
	raw, _ := json.Marshal(p)
	var d map[string]any
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"conversation_id": conv.String(), "room": "room-x", "conversation_title": "研发群",
		"conversation_kind": "group", "message_id": msg.String(), "kind": "dispatch", "status": "open",
		"from_agent": "human", "to_agent": "agy-app", "body": "hello @agy",
		"created_at": at.Format(time.RFC3339Nano), "sender_principal_id": "principal-9",
		"client_msg_id": "idem-1", "reply_to_id": "reply-1", "session": "sess-1", "model": "claude-opus",
	}
	for k, v := range want {
		if d[k] != v {
			t.Fatalf("payload[%q] = %v, want %q (payload=%s)", k, d[k], v, raw)
		}
	}
	if d["broadcast"] != false {
		t.Fatalf("directed message must not be broadcast: %s", raw)
	}
	if arr, ok := d["mentions"].([]any); !ok || len(arr) != 1 || arr[0] != "agy-app" {
		t.Fatalf("mentions wrong: %s", raw)
	}
	if arr, ok := d["mention_users"].([]any); !ok || len(arr) != 1 || arr[0] != "user-1" {
		t.Fatalf("mention_users wrong: %s", raw)
	}

	// Broadcast message with nil slices: broadcast inferred, arrays normalized, optional keys omitted.
	b := conversationMessage{ID: msg, ConversationID: conv, Room: "room-y", Kind: "chat", Status: "open", From: "human", Body: "hi all", At: at}
	p = conversationMessageWebhookPayload(b, "", "dm", nil, "")
	raw, _ = json.Marshal(p)
	d = nil
	_ = json.Unmarshal(raw, &d)
	if d["broadcast"] != true {
		t.Fatalf("empty recipients should be broadcast: %s", raw)
	}
	for _, k := range []string{"to_agents", "mentions"} {
		if arr, ok := d[k].([]any); !ok || len(arr) != 0 {
			t.Fatalf("%s should marshal as empty array: %s", k, raw)
		}
	}
	for _, k := range []string{"mention_users", "sender_principal_id", "client_msg_id", "reply_to_id", "session", "model"} {
		if _, ok := d[k]; ok {
			t.Fatalf("%s should be omitted when empty: %s", k, raw)
		}
	}

	// Explicit broadcast flag wins even when a recipient list is present.
	m2 := conversationMessage{ID: msg, ConversationID: conv, Room: "room-z", Kind: "status", Status: "open", From: "agy", Body: "b", At: at, Broadcast: true, ToAgents: []string{}}
	if p := conversationMessageWebhookPayload(m2, "t", "group", nil, ""); p["broadcast"] != true {
		t.Fatalf("explicit broadcast flag lost: %v", p["broadcast"])
	}
}

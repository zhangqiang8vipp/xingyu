package mcp

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestConversationWebhookMessagePayload(t *testing.T) {
	conv := uuid.New()
	msg := uuid.New()
	at := time.Date(2026, 12, 23, 9, 30, 0, 0, time.UTC)
	m := conversationWebhookMessage{
		ConversationID: conv, Room: "room-x", ConvTitle: "研发群", ConvKind: "group",
		MessageID: msg, FromAgent: "codex", ToAgent: "", ToAgents: []string{"agy-app"},
		Mentions: []string{"agy-app"}, MentionUsers: []string{"user-1"},
		Kind: "chat", Status: "open", Body: "@MCP通知冒烟 看一下\n@agy-app", CreatedAt: at,
		ReplyToID: "reply-9", Session: "s1", Model: "gpt-x", ClientMsgID: "idem-m-1",
	}
	raw, _ := json.Marshal(m.payload())
	var d map[string]any
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"conversation_id": conv.String(), "room": "room-x", "conversation_title": "研发群",
		"conversation_kind": "group", "message_id": msg.String(), "kind": "chat", "status": "open",
		"from_agent": "codex", "to_agent": "", "body": "@MCP通知冒烟 看一下\n@agy-app",
		"created_at": at.Format(time.RFC3339Nano), "client_msg_id": "idem-m-1",
		"reply_to_id": "reply-9", "session": "s1", "model": "gpt-x",
	}
	for k, v := range want {
		if d[k] != v {
			t.Fatalf("payload[%q] = %v, want %q (payload=%s)", k, d[k], v, raw)
		}
	}
	if d["broadcast"] != false {
		t.Fatalf("message with to_agents must not be broadcast: %s", raw)
	}
	if arr, ok := d["to_agents"].([]any); !ok || len(arr) != 1 || arr[0] != "agy-app" {
		t.Fatalf("to_agents wrong: %s", raw)
	}
	if arr, ok := d["mention_users"].([]any); !ok || len(arr) != 1 || arr[0] != "user-1" {
		t.Fatalf("mention_users wrong: %s", raw)
	}

	// Broadcast: no recipients, nil slices normalized, optional keys omitted.
	b := conversationWebhookMessage{ConversationID: conv, Room: "r", MessageID: msg, FromAgent: "agy", Kind: "status", Status: "open", Body: "all", CreatedAt: at}
	raw, _ = json.Marshal(b.payload())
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
	for _, k := range []string{"mention_users", "client_msg_id", "reply_to_id", "session", "model"} {
		if _, ok := d[k]; ok {
			t.Fatalf("%s should be omitted when empty: %s", k, raw)
		}
	}
}

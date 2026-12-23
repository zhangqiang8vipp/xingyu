package mcp

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xingyu/engine/internal/domain"
)

func TestMCPNormalizeClientMsgID(t *testing.T) {
	if got, err := mcpNormalizeClientMsgID("  "); err != nil || got != "" {
		t.Fatalf("blank key: got %q err %v", got, err)
	}
	if got, err := mcpNormalizeClientMsgID(" task-42 "); err != nil || got != "task-42" {
		t.Fatalf("trimmed key: got %q err %v", got, err)
	}
	if _, err := mcpNormalizeClientMsgID(strings.Repeat("x", 129)); err == nil {
		t.Fatal("129-char key should be rejected")
	}
	_, err := mcpNormalizeClientMsgID("bad\nkey")
	var ae *domain.AppError
	if !errors.As(err, &ae) || ae.HTTPStatus != 400 {
		t.Fatalf("control characters should be 400, got %v", err)
	}
}

func TestIsMCPClientMsgIDUniqueViolation(t *testing.T) {
	if isMCPClientMsgIDUniqueViolation(errors.New("x")) {
		t.Fatal("plain error must not match")
	}
	if !isMCPClientMsgIDUniqueViolation(&pgconn.PgError{Code: "23505", ConstraintName: "agent_room_messages_client_msg_sender_uidx"}) {
		t.Fatal("expected match")
	}
	if isMCPClientMsgIDUniqueViolation(&pgconn.PgError{Code: "23505", ConstraintName: "other"}) {
		t.Fatal("other constraint must not match")
	}
	if isMCPClientMsgIDUniqueViolation(&pgconn.PgError{Code: "23505", ConstraintName: "agent_room_messages_client_msg_uidx"}) {
		t.Fatal("retired room-scoped index must not match")
	}
}

func TestRoomPostDeduplicatedOutput(t *testing.T) {
	id := uuid.New()
	conv := uuid.New()
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

	// Conversation-bound message addressed to one agent with mentions.
	out := roomPostDeduplicatedOutput(roomPostExisting{
		ID: id, Room: "room-1", FromAgent: "codex", ToAgent: "agy-app", ToAgents: []string{"agy-app"},
		Mentions: []string{"agy-app"}, Kind: "dispatch", Status: "open", CreatedAt: at, ConversationID: &conv,
		ClientMsgID: "req-123",
	})
	raw, _ := json.Marshal(out)
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["message_id"] != id.String() || decoded["room"] != "room-1" || decoded["from_agent"] != "codex" {
		t.Fatalf("unexpected identity fields: %s", raw)
	}
	if decoded["deduplicated"] != true || decoded["broadcast"] != false {
		t.Fatalf("deduplicated/broadcast wrong: %s", raw)
	}
	if decoded["conversation_id"] != conv.String() {
		t.Fatalf("conversation_id missing: %s", raw)
	}
	if decoded["created_at"] != at.Format(time.RFC3339) {
		t.Fatalf("created_at format wrong: %s", raw)
	}
	if arr, ok := decoded["mentions"].([]any); !ok || len(arr) != 1 || arr[0] != "agy-app" {
		t.Fatalf("mentions wrong: %s", raw)
	}
	if decoded["client_msg_id"] != "req-123" {
		t.Fatalf("client_msg_id missing: %s", raw)
	}

	// Broadcast standalone room message: empty recipients, nil slices normalized, no conversation.
	out = roomPostDeduplicatedOutput(roomPostExisting{
		ID: id, Room: "default", FromAgent: "agent", Kind: "status", Status: "open", CreatedAt: at,
	})
	raw, _ = json.Marshal(out)
	decoded = nil
	_ = json.Unmarshal(raw, &decoded)
	if decoded["broadcast"] != true {
		t.Fatalf("empty recipients should be broadcast: %s", raw)
	}
	if arr, ok := decoded["to_agents"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("to_agents should marshal as empty array, got %s", raw)
	}
	if _, isset := decoded["conversation_id"]; isset {
		t.Fatalf("conversation_id should be omitted: %s", raw)
	}
	if _, isset := decoded["mentions"]; isset {
		t.Fatalf("empty mentions should be omitted: %s", raw)
	}
	if _, isset := decoded["client_msg_id"]; isset {
		t.Fatalf("empty client_msg_id should be omitted: %s", raw)
	}
}

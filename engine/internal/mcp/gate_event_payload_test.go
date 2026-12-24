package mcp

import "testing"

func TestEnrichGateCreateEventPayload(t *testing.T) {
	payload := map[string]any{"conversation_id": "conv-1", "room": "r1", "action": "gate_create"}
	result := map[string]any{
		"gate_id":  "gate-1",
		"question": "Deploy to production?",
		"options":  []string{"approve", "reject"},
		"status":   "blocked",
		"other":    "ignored",
	}
	got := enrichGateCreateEventPayload(payload, result, "msg-1", "dispatch", "blocked")
	if got["message_id"] != "msg-1" || got["task_id"] != "msg-1" {
		t.Fatalf("message/task id not mirrored: %v", got)
	}
	if got["kind"] != "dispatch" || got["status"] != "blocked" {
		t.Fatalf("kind/status = %v/%v", got["kind"], got["status"])
	}
	if got["gate_id"] != "gate-1" || got["question"] != "Deploy to production?" {
		t.Fatalf("gate fields missing: %v", got)
	}
	opts, ok := got["options"].([]string)
	if !ok || len(opts) != 2 || opts[0] != "approve" {
		t.Fatalf("options = %v", got["options"])
	}
	if _, exists := got["other"]; exists {
		t.Fatalf("unrelated result key copied: %v", got)
	}

	// Missing or nil gate fields are omitted, never stored as nil.
	got2 := enrichGateCreateEventPayload(map[string]any{}, map[string]any{"gate_id": nil}, "msg-2", "question", "blocked")
	if _, exists := got2["gate_id"]; exists {
		t.Fatalf("nil gate_id copied: %v", got2)
	}
	if _, exists := got2["question"]; exists {
		t.Fatalf("absent question copied: %v", got2)
	}
	if got2["task_id"] != "msg-2" {
		t.Fatalf("task_id = %v", got2["task_id"])
	}
}

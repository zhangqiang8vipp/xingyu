package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseSSEStreamFilter(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/v1/events/stream?room=TrustmoreVulnerabilityFix&for_agent=@AGY-APP", nil)
	room, agent, err := parseSSEStreamFilter(req)
	if err != nil || room != "TrustmoreVulnerabilityFix" || agent != "agy-app" {
		t.Fatalf("got (%q, %q, %v)", room, agent, err)
	}
	badAgent := httptest.NewRequest("GET", "/api/v1/events/stream?for_agent=a%20b", nil)
	if _, _, err := parseSSEStreamFilter(badAgent); err == nil {
		t.Fatal("expected bad for_agent error")
	}
	badRoom := httptest.NewRequest("GET", "/api/v1/events/stream?room="+strings.Repeat("x", 129), nil)
	if _, _, err := parseSSEStreamFilter(badRoom); err == nil {
		t.Fatal("expected overlong room error")
	}
}

func TestSSEEventMatchesFilter(t *testing.T) {
	msgBytes, _ := json.Marshal(map[string]any{
		"event": "war_room.message",
		"data": map[string]any{
			"room":      "Trustmore",
			"to_agent":  "agy-app,workbuddy-app",
			"to_agents": []string{"agy-app", "workbuddy-app"},
			"broadcast": false,
		},
	})
	if !sseEventMatchesFilter(msgBytes, "", "") {
		t.Fatal("empty filter must match everything")
	}
	if !sseEventMatchesFilter(msgBytes, "trustmore", "agy-app") {
		t.Fatal("should match case-insensitive room + recipient")
	}
	if sseEventMatchesFilter(msgBytes, "other-room", "agy-app") {
		t.Fatal("wrong room must not match")
	}
	if sseEventMatchesFilter(msgBytes, "Trustmore", "doubao-app") {
		t.Fatal("non-recipient must not match")
	}
	statusBytes, _ := json.Marshal(map[string]any{
		"event": "war_room.status",
		"data":  map[string]any{"room": "Trustmore", "room_status": "closed"},
	})
	if !sseEventMatchesFilter(statusBytes, "Trustmore", "doubao-app") {
		t.Fatal("room status close must reach room listeners even when for_agent is set")
	}
	broadcastBytes, _ := json.Marshal(map[string]any{
		"event": "war_room.message",
		"data":  map[string]any{"room": "Trustmore", "broadcast": true},
	})
	if !sseEventMatchesFilter(broadcastBytes, "Trustmore", "doubao-app") {
		t.Fatal("broadcast must match for_agent filter")
	}
}

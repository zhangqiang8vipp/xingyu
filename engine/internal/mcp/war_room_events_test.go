package mcp

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestWarRoomMessageEventPayload(t *testing.T) {
	msgID := uuid.New()
	resID := uuid.New()
	size := int64(512)
	arts := []roomArtifact{{Name: "engine.tar.gz", Path: "/dist/engine.tar.gz", SHA256: strings.Repeat("c", 64), Size: &size}}
	p := warRoomMessageEventPayload(
		"Trustmore", msgID, "review", "done", "active",
		"doubao-app", "agy-app,workbuddy-app", []string{"agy-app", "workbuddy-app"},
		strings.Repeat("x", 600), "reply-1", "s1", "", "cid-1", resID, arts,
		time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC),
	)
	if p["room"] != "Trustmore" || p["message_id"] != msgID.String() || p["broadcast"] != false {
		t.Fatalf("unexpected payload header: %#v", p)
	}
	if p["resolves_id"] != resID.String() || p["client_msg_id"] != "cid-1" || p["reply_to_id"] != "reply-1" {
		t.Fatalf("missing link fields: %#v", p)
	}
	if len([]rune(p["body_preview"].(string))) > 502 {
		t.Fatalf("body_preview not truncated: len=%d", len([]rune(p["body_preview"].(string))))
	}
	bc := warRoomMessageEventPayload("r1", msgID, "status", "done", "active", "agy-app", "", nil, "hi", "", "", "", "", uuid.Nil, nil, time.Now().UTC())
	if bc["broadcast"] != true {
		t.Fatalf("empty recipients must be broadcast=true: %#v", bc)
	}
}

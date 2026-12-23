package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestResolveRoomReaderKey(t *testing.T) {
	uid := uuid.New()
	other := uuid.New()
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uid, ToolProfiles: []string{"reader", "writer"}}

	cases := []struct {
		name     string
		pc       *domain.PrincipalContext
		forAgent string
		explicit string
		want     string
	}{
		{"human default canonical user key", pc, "", "", "user:" + uid.String()},
		{"human default trimmed reader empty", pc, "", "   ", "user:" + uid.String()},
		{"agent default lowercases handle", pc, "Claude", "", "agent:claude"},
		{"explicit named reader", pc, "", "codex-main", "reader:codex-main"},
		{"explicit prefixed reader wins", pc, "Claude", "agent:other", "agent:other"},
		{"explicit legacy principal key kept", pc, "", "principal:" + uid.String(), "principal:" + uid.String()},
		{"explicit own user key kept", pc, "", "user:" + uid.String(), "user:" + uid.String()},
		{"on behalf of uses effective user", &domain.PrincipalContext{ActorID: other, OnBehalfOfID: &uid}, "", "", "user:" + uid.String()},
		{"zero effective user falls back to legacy nil uuid", &domain.PrincipalContext{}, "", "", "principal:" + uuid.Nil.String()},
		{"nil principal", nil, "", "", "principal:" + uuid.Nil.String()},
		{"overlong named reader truncated", pc, "", strings.Repeat("x", 400), "reader:" + strings.Repeat("x", 153)},
	}
	for _, tc := range cases {
		if got := resolveRoomReaderKey(tc.pc, tc.forAgent, tc.explicit); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestLegacyRoomReaderKey(t *testing.T) {
	uid := uuid.New()
	other := uuid.New()
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uid, ToolProfiles: []string{"reader", "writer"}}

	if got := legacyRoomReaderKey("user:"+uid.String(), pc); got != "principal:"+uid.String() {
		t.Fatalf("canonical human key fallback = %q, want principal legacy key", got)
	}
	for _, key := range []string{
		"principal:" + uid.String(),
		"agent:" + uid.String(),
		"agent:claude",
		"reader:codex-main",
		"user:" + other.String(),
		"",
	} {
		if got := legacyRoomReaderKey(key, pc); got != "" {
			t.Errorf("legacy fallback for %q = %q, want empty", key, got)
		}
	}
	if got := legacyRoomReaderKey("user:"+uid.String(), &domain.PrincipalContext{}); got != "" {
		t.Errorf("zero effective user must not fall back, got %q", got)
	}
	if got := legacyRoomReaderKey("user:"+uid.String(), nil); got != "" {
		t.Errorf("nil principal must not fall back, got %q", got)
	}
}

func TestHandleRoomReadDefaultHumanReaderKey(t *testing.T) {
	uid := uuid.New()
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uid, ToolProfiles: []string{"reader", "writer"}}
	s := &Server{}

	read := func(payload string) map[string]any {
		t.Helper()
		res, err := s.handleRoomRead(context.Background(), pc, json.RawMessage(payload))
		if err != nil {
			t.Fatalf("handleRoomRead(%s): %v", payload, err)
		}
		m, ok := res.(map[string]any)
		if !ok {
			t.Fatalf("handleRoomRead(%s) unexpected result: %#v", payload, res)
		}
		return m
	}

	if got := read(`{"room":"r1"}`)["reader"]; got != "user:"+uid.String() {
		t.Fatalf("human default reader = %v, want canonical user key", got)
	}
	if got := read(`{"room":"r1","mark_read":true}`)["reader"]; got != "user:"+uid.String() {
		t.Fatalf("human mark_read default reader = %v, want canonical user key", got)
	}
	if got := read(`{"room":"r1","for_agent":"@Claude"}`)["reader"]; got != "agent:claude" {
		t.Fatalf("agent default reader = %v, want agent:claude", got)
	}
	if got := read(`{"room":"r1","reader":"codex-main"}`)["reader"]; got != "reader:codex-main" {
		t.Fatalf("named reader = %v, want reader:codex-main", got)
	}
}

func TestHandleConversationReadDefaultHumanReaderKey(t *testing.T) {
	uid := uuid.New()
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uid, ToolProfiles: []string{"reader", "writer"}}
	s := &Server{}

	call := func(payload string) map[string]any {
		t.Helper()
		res, err := s.handleConversationRead(context.Background(), pc, json.RawMessage(payload))
		if err != nil {
			t.Fatalf("handleConversationRead(%s): %v", payload, err)
		}
		m, ok := res.(map[string]any)
		if !ok {
			t.Fatalf("handleConversationRead(%s) unexpected result: %#v", payload, res)
		}
		return m
	}

	// Without for_agent the wrapper must not forward an empty "agent:" reader; the human
	// default canonical key must flow through exactly like REST /conversations/{id}/read.
	if got := call(`{"room":"r1"}`)["reader"]; got != "user:"+uid.String() {
		t.Fatalf("conversation_read human default reader = %v, want canonical user key", got)
	}
	if got := call(`{"room":"r1","mark_read":true}`)["reader"]; got != "user:"+uid.String() {
		t.Fatalf("conversation_read human mark_read reader = %v, want canonical user key", got)
	}
	if got := call(`{"room":"r1","for_agent":"Claude"}`)["reader"]; got != "agent:claude" {
		t.Fatalf("conversation_read agent reader = %v, want agent:claude", got)
	}
}

func TestReadCursorDocsMentionCanonicalHumanKey(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{ToolProfiles: []string{"reader", "writer"}}
	resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/list"})
	tools := resp.Result.(map[string]any)["tools"].([]ToolDef)
	var roomRead, convRead *ToolDef
	for i := range tools {
		switch tools[i].Name {
		case "room_read":
			roomRead = &tools[i]
		case "conversation_read":
			convRead = &tools[i]
		}
	}
	if roomRead == nil || convRead == nil {
		t.Fatal("room_read and conversation_read must be in the core toolset")
	}
	if !strings.Contains(roomRead.Description, "user:<uuid>") || !strings.Contains(roomRead.Description, "principal:<uuid>") {
		t.Fatalf("room_read description should document canonical and legacy human cursor keys: %q", roomRead.Description)
	}
	if !strings.Contains(convRead.Description, "user:<uuid>") {
		t.Fatalf("conversation_read description should document the canonical human cursor key: %q", convRead.Description)
	}
	if !strings.Contains(productManualMarkdown, "the human cursor defaults to `user:<uuid>`") {
		t.Fatal("product manual should document the canonical human cursor key for conversation_read")
	}
}

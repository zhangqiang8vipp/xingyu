package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestRoomMentionPredicate(t *testing.T) {
	uid := uuid.New()

	if p, a, ok := roomMentionPredicate("", "claude", uid); p != "" || a != nil || ok {
		t.Fatalf("empty mention must not filter: %q %v %v", p, a, ok)
	}
	if p, _, _ := roomMentionPredicate("all", "claude", uid); p != "" {
		t.Fatalf("non-me mention must not filter: %q", p)
	}

	// Agent reader: mentions[] handle match (case-insensitive, @ stripped) or mention_all.
	p, a, ok := roomMentionPredicate("me", "  @Claude ", uid)
	if !ok || a != "claude" {
		t.Fatalf("agent mention arg = %v (%v), want claude", a, ok)
	}
	if !strings.Contains(p, "unnest(mentions)") || !strings.Contains(p, "mention_all") || !strings.Contains(p, "$%d") {
		t.Fatalf("agent mention predicate unexpected: %q", p)
	}
	if sql := fmt.Sprintf(p, 7); !strings.Contains(sql, "$7") || strings.Contains(sql, "%!") {
		t.Fatalf("agent mention predicate formatting broken: %q", sql)
	}

	// Human reader: mention_users jsonb contains the calling principal uuid, or mention_all.
	hp, ha, hok := roomMentionPredicate("ME", "", uid)
	if !hok {
		t.Fatal("human mention must carry an arg")
	}
	if ha != `["`+uid.String()+`"]` {
		t.Fatalf("human mention arg = %v", ha)
	}
	if !strings.Contains(hp, "mention_users") || !strings.Contains(hp, "@> $%d::jsonb") || !strings.Contains(hp, "mention_all") {
		t.Fatalf("human mention predicate unexpected: %q", hp)
	}
	if sql := fmt.Sprintf(hp, 8); !strings.Contains(sql, "@> $8::jsonb") {
		t.Fatalf("human mention predicate formatting broken: %q", sql)
	}

	// Zero principal: only the mention_all branch remains, with no placeholder.
	zp, za, zok := roomMentionPredicate("me", "", uuid.Nil)
	if zok || za != nil || !strings.Contains(zp, "mention_all") || strings.Contains(zp, "$%d") {
		t.Fatalf("nil principal predicate unexpected: %q %v %v", zp, za, zok)
	}
}

func TestHandleRoomReadMentionValidation(t *testing.T) {
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader"}}
	s := &Server{}
	_, err := s.handleRoomRead(context.Background(), pc, json.RawMessage(`{"room":"r1","mention":"anyone"}`))
	if err == nil || !strings.Contains(err.Error(), "mention must be me") {
		t.Fatalf("invalid mention err = %v, want mention must be me", err)
	}
	var derr *domain.AppError
	if !errors.As(err, &derr) || derr.Code != domain.ErrBadRequest {
		t.Fatalf("invalid mention must be bad request, got %#v", err)
	}
	res, err := s.handleRoomRead(context.Background(), pc, json.RawMessage(`{"room":"r1","mention":"me"}`))
	if err != nil {
		t.Fatalf("mention=me without DB: %v", err)
	}
	if m, ok := res.(map[string]any); !ok || m["room"] != "default" {
		t.Fatalf("mention=me without DB unexpected result: %#v", res)
	}
}

func TestConversationReadToolAdvertisesMentionFilter(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{ToolProfiles: []string{"reader", "writer"}}
	resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/list"})
	tools := resp.Result.(map[string]any)["tools"].([]ToolDef)
	var read *ToolDef
	for i := range tools {
		if tools[i].Name == "conversation_read" {
			read = &tools[i]
		}
	}
	if read == nil {
		t.Fatal("conversation_read missing from core toolset")
	}
	props, _ := read.InputSchema["properties"].(map[string]any)
	if _, ok := props["mention"]; !ok {
		t.Fatal("conversation_read schema missing mention")
	}
	if !strings.Contains(read.Description, "mention=me") {
		t.Fatalf("conversation_read description should document mention=me: %q", read.Description)
	}
	if !strings.Contains(productManualMarkdown, "mention=me") {
		t.Fatal("product manual should document conversation_read mention=me")
	}
}

func TestHumanReaderPrincipal(t *testing.T) {
	uid := uuid.New()
	other := uuid.New()
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uid, ToolProfiles: []string{"reader", "writer"}}

	cases := []struct {
		name      string
		pc        *domain.PrincipalContext
		readerKey string
		wantID    uuid.UUID
		wantOK    bool
	}{
		{"rest user key", pc, "user:" + uid.String(), uid, true},
		{"mcp principal default", pc, "principal:" + uid.String(), uid, true},
		{"trimmed key", pc, "  user:" + uid.String() + " ", uid, true},
		{"agent cursor", pc, "agent:doubao-app", uuid.Nil, false},
		{"empty agent cursor", pc, "agent:", uuid.Nil, false},
		{"named reader cursor", pc, "reader:codex-main", uuid.Nil, false},
		{"foreign principal", pc, "principal:" + other.String(), uuid.Nil, false},
		{"empty key", pc, "", uuid.Nil, false},
		{"nil pc", nil, "user:" + uid.String(), uuid.Nil, false},
		{"on-behalf-of", &domain.PrincipalContext{ActorID: other, OnBehalfOfID: &uid}, "user:" + uid.String(), uid, true},
		{"zero effective user", &domain.PrincipalContext{}, "user:" + uuid.Nil.String(), uuid.Nil, false},
	}
	for _, tc := range cases {
		gotID, ok := humanReaderPrincipal(tc.pc, tc.readerKey)
		if ok != tc.wantOK || gotID != tc.wantID {
			t.Errorf("%s: got (%s, %v), want (%s, %v)", tc.name, gotID, ok, tc.wantID, tc.wantOK)
		}
	}
}

func TestAnnounceHumanConversationReadDegradesWithoutSSEOrDB(t *testing.T) {
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}
	s := &Server{}
	// No SSE hub and no DB pool: must be a silent no-op rather than panic.
	s.announceHumanConversationRead(context.Background(), pc, "room-1", "user:"+pc.ActorID.String(), uuid.New(), 0)
	// Agent cursors never announce even when everything else is wired.
	s.announceHumanConversationRead(context.Background(), pc, "room-1", "agent:doubao-app", uuid.New(), 0)
	s.announceHumanConversationRead(context.Background(), nil, "room-1", "user:"+pc.ActorID.String(), uuid.New(), 0)
}

func TestReadToolsLimitValidation(t *testing.T) {
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}
	s := &Server{}
	for _, raw := range []string{`{"room":"r1","limit":0}`, `{"room":"r1","limit":-1}`, `{"room":"r1","limit":51}`, `{"room":"r1","limit":500}`} {
		if _, err := s.handleRoomRead(context.Background(), pc, json.RawMessage(raw)); err == nil || !strings.Contains(err.Error(), "limit must be between 1 and 50") {
			t.Fatalf("room_read %s: err = %v, want 400 limit must be between 1 and 50", raw, err)
		}
		if _, err := s.handleConversationRead(context.Background(), pc, json.RawMessage(raw)); err == nil || !strings.Contains(err.Error(), "limit must be between 1 and 50") {
			t.Fatalf("conversation_read %s: err = %v, want 400 limit must be between 1 and 50", raw, err)
		}
	}
	for _, raw := range []string{`{"room":"r1"}`, `{"room":"r1","limit":1}`, `{"room":"r1","limit":50}`} {
		res, err := s.handleRoomRead(context.Background(), pc, json.RawMessage(raw))
		if err != nil {
			t.Fatalf("room_read %s without DB: %v", raw, err)
		}
		if m, ok := res.(map[string]any); !ok || m["room"] != "default" {
			t.Fatalf("room_read %s unexpected result: %#v", raw, res)
		}
		if _, err := s.handleConversationRead(context.Background(), pc, json.RawMessage(raw)); err != nil {
			t.Fatalf("conversation_read %s without DB: %v", raw, err)
		}
	}
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	for _, tool := range []string{"room_read", "conversation_read"} {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"` + tool + `","arguments":{"room":"r1","limit":51}}`),
		})
		if resp.Error == nil || !strings.Contains(resp.Error.Message, "limit must be between 1 and 50") {
			t.Fatalf("%s dispatch: expected limit validation error, got %+v", tool, resp.Error)
		}
	}
}

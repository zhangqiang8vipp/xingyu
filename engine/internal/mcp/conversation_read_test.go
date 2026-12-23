package mcp

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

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

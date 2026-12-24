package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func TestRelayPollValidationAndEmptyResult(t *testing.T) {
	ctx := context.Background()
	pc := &domain.PrincipalContext{}
	srv := &Server{}

	if _, err := srv.RelayPoll(ctx, pc, "", []string{"room"}, []string{"codex"}, nil); err == nil {
		t.Fatal("empty node_id should be rejected")
	}
	if _, err := srv.RelayPoll(ctx, pc, strings.Repeat("n", relayNodeIDMaxBytes+1), []string{"room"}, nil, nil); err == nil {
		t.Fatal("oversized node_id should be rejected")
	}
	if _, err := srv.RelayPoll(ctx, pc, "node", nil, []string{"codex"}, nil); err == nil {
		t.Fatal("empty rooms should be rejected")
	}
	if _, err := srv.RelayPoll(ctx, pc, "node", []string{strings.Repeat("r", mcpRoomArgMaxBytes+1)}, nil, nil); err == nil {
		t.Fatal("oversized room should be rejected")
	}
	if _, err := srv.RelayPoll(ctx, pc, "node", []string{"room"}, []string{"bad agent"}, nil); err == nil {
		t.Fatal("invalid agent handle should be rejected")
	}
	badLimit := 51
	if _, err := srv.RelayPoll(ctx, pc, "node", []string{"room"}, []string{"codex"}, &badLimit); err == nil {
		t.Fatal("limit above 50 should be rejected")
	}

	res, err := srv.RelayPoll(ctx, pc, "node-1", []string{"room-a", "room-a", "room-b"}, []string{"@Codex", "codex", "agy"}, nil)
	if err != nil {
		t.Fatalf("nil-pool RelayPoll returned error: %v", err)
	}
	rooms, ok := res["rooms"].(map[string]*RelayPollResult)
	if !ok {
		t.Fatalf("rooms result type = %T", res["rooms"])
	}
	if len(rooms) != 2 {
		t.Fatalf("deduped rooms = %d, want 2", len(rooms))
	}
	for _, name := range []string{"room-a", "room-b"} {
		rr, exists := rooms[name]
		if !exists || rr == nil {
			t.Fatalf("missing room result for %q", name)
		}
		if rr.PendingRewinds == nil || rr.Claims == nil {
			t.Fatalf("room %q should return empty slices, not nil", name)
		}
	}
}

package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// RelayHeartbeat bounds node_id, agent names and rooms_meta before the DB layer; overlong input is
// 400 even when the server has no database (nil pool would otherwise be 503).
func TestRelayHeartbeatRejectsOverlongFields(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}
	ctx := context.Background()

	cases := []struct {
		name          string
		nodeID        string
		rooms, agents []string
		meta          map[string]any
		want          string
	}{
		{"node_id overlong", strings.Repeat("a", relayNodeIDMaxBytes+1), nil, nil, nil, "node_id must be at most 128 bytes"},
		{"agent overlong", "node-1", nil, []string{strings.Repeat("a", relayAgentNameMaxBytes+1)}, nil, "agent must be at most 128 bytes"},
		{"rooms_meta too large", "node-1", nil, nil, map[string]any{"blob": strings.Repeat("a", relayRoomsMetaMaxBytes)}, "rooms_meta must be at most 65536 bytes"},
	}
	for _, tc := range cases {
		_, err := srv.RelayHeartbeat(ctx, pc, tc.nodeID, tc.rooms, tc.agents, tc.meta, false, false, "online")
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != 400 || appErr.Message != tc.want {
			t.Errorf("%s: err=%#v, want 400 %q", tc.name, err, tc.want)
		}
	}

	// Blank node_id keeps its specific 400 message.
	_, err := srv.RelayHeartbeat(ctx, pc, "   ", nil, nil, nil, false, false, "online")
	if appErr, ok := err.(*domain.AppError); !ok || appErr.HTTPStatus != 400 || appErr.Message != "node_id is required" {
		t.Errorf("blank node_id: err=%#v, want 400 node_id is required", err)
	}

	// Boundary payloads pass validation and reach the nil-pool 503 guard.
	atLimitMeta := map[string]any{"blob": strings.Repeat("a", relayRoomsMetaMaxBytes-len(`{"blob":""}`))}
	_, err = srv.RelayHeartbeat(ctx, pc, strings.Repeat("n", relayNodeIDMaxBytes), []string{strings.Repeat("r", mcpRoomArgMaxBytes)}, []string{strings.Repeat("a", relayAgentNameMaxBytes)}, atLimitMeta, false, false, "online")
	if appErr, ok := err.(*domain.AppError); !ok || appErr.HTTPStatus != 503 {
		t.Errorf("boundary payload: err=%#v, want 503 db unavailable", err)
	}

	// Existing room bound still reports its own message.
	_, err = srv.RelayHeartbeat(ctx, pc, "node-1", []string{strings.Repeat("r", mcpRoomArgMaxBytes+1)}, nil, nil, false, false, "online")
	if appErr, ok := err.(*domain.AppError); !ok || appErr.HTTPStatus != 400 || appErr.Message != "room must be at most 128 bytes" {
		t.Errorf("overlong room: err=%#v, want 400 room must be at most 128 bytes", err)
	}
}

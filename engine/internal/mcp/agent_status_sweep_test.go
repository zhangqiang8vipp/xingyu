package mcp

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestStaleRelayStatusChanges(t *testing.T) {
	t0 := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	t1 := t0.Add(20 * time.Second)
	set := func(items ...string) map[string]bool {
		out := make(map[string]bool, len(items))
		for _, it := range items {
			out[it] = true
		}
		return out
	}
	cases := []struct {
		name      string
		stale     []staleRelayNode
		elsewhere map[string]bool
		want      []staleRelayStatusChange
	}{
		{
			name:  "no stale nodes emits nothing",
			stale: nil,
			want:  []staleRelayStatusChange{},
		},
		{
			name:  "stale node agents go offline sorted and normalized",
			stale: []staleRelayNode{{NodeID: "node-a", Agents: []string{"Codex", " agy ", ""}, LastSeenAt: t0}},
			want: []staleRelayStatusChange{
				{Agent: "agy", NodeID: "node-a", LastSeenAt: t0},
				{Agent: "codex", NodeID: "node-a", LastSeenAt: t0},
			},
		},
		{
			name: "agent reported by two stale nodes uses most recent heartbeat",
			stale: []staleRelayNode{
				{NodeID: "node-a", Agents: []string{"agy"}, LastSeenAt: t0},
				{NodeID: "node-b", Agents: []string{"agy", "codex"}, LastSeenAt: t1},
			},
			want: []staleRelayStatusChange{
				{Agent: "agy", NodeID: "node-b", LastSeenAt: t1},
				{Agent: "codex", NodeID: "node-b", LastSeenAt: t1},
			},
		},
		{
			name: "equal heartbeat timestamps break ties on node id",
			stale: []staleRelayNode{
				{NodeID: "node-b", Agents: []string{"agy"}, LastSeenAt: t0},
				{NodeID: "node-a", Agents: []string{"agy"}, LastSeenAt: t0},
			},
			want: []staleRelayStatusChange{{Agent: "agy", NodeID: "node-a", LastSeenAt: t0}},
		},
		{
			name:      "agent still served by a fresh online node stays online",
			stale:     []staleRelayNode{{NodeID: "node-a", Agents: []string{"agy", "codex"}, LastSeenAt: t0}},
			elsewhere: set("agy"),
			want:      []staleRelayStatusChange{{Agent: "codex", NodeID: "node-a", LastSeenAt: t0}},
		},
		{
			name:      "all stale agents served elsewhere emits nothing",
			stale:     []staleRelayNode{{NodeID: "node-a", Agents: []string{"agy"}, LastSeenAt: t0}},
			elsewhere: set("agy"),
			want:      []staleRelayStatusChange{},
		},
	}
	for _, tc := range cases {
		got := staleRelayStatusChanges(tc.stale, tc.elsewhere)
		if len(got) != len(tc.want) {
			t.Fatalf("%s: got %v, want %v", tc.name, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("%s: got %v, want %v", tc.name, got, tc.want)
			}
		}
	}
}

func TestRelaySweepWiring(t *testing.T) {
	read := func(path string) string {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(raw), "\r\n", "\n")
	}
	sweep := read("agent_status_sweep.go")
	for _, want := range []string{
		"const RelaySweepInterval = 30 * time.Second",
		"func staleRelayStatusChanges(stale []staleRelayNode, onlineElsewhere map[string]bool) []staleRelayStatusChange {",
		"func (s *Server) SweepStaleRelays(ctx context.Context) int {",
		"SELECT id FROM tenants WHERE status = 'active'",
		"SET status = 'offline'",
		"AND status = 'online'",
		"AND last_seen_at <= NOW() - INTERVAL '90 seconds'",
		"RETURNING node_id, agents, last_seen_at",
		"AND status = 'online' AND last_seen_at > NOW() - INTERVAL '90 seconds'",
		"changes = staleRelayStatusChanges(stale, onlineElsewhere)",
		`s.sse.Broadcast(tenantID, "agent.status", map[string]any{`,
		`"status":       "offline",`,
		`"last_seen_at": ch.LastSeenAt.UTC().Format(time.RFC3339),`,
	} {
		if !strings.Contains(sweep, want) {
			t.Errorf("agent_status_sweep.go missing %q", want)
		}
	}
	server := read("server.go")
	for _, want := range []string{
		"adminPool     *db.Pool",
		"func (s *Server) SetAdminPool(pool *db.Pool) {",
	} {
		if !strings.Contains(server, want) {
			t.Errorf("server.go missing %q", want)
		}
	}
	mainGo := read("../../cmd/xingyu-engine/main.go")
	for _, want := range []string{
		"mcpSrv.SetAdminPool(adminPool)",
		"t := time.NewTicker(mcp.RelaySweepInterval)",
		"app.mcpServer.SweepStaleRelays(ctx)",
	} {
		if !strings.Contains(mainGo, want) {
			t.Errorf("main.go missing %q", want)
		}
	}
	manual := read("prompts_resources.go")
	for _, want := range []string{
		"relay nodes silent past the 90-second TTL are flipped offline by a 30-second sweep, which emits offline once for agents no longer served elsewhere",
	} {
		if !strings.Contains(manual, want) {
			t.Errorf("product manual missing %q", want)
		}
	}
}

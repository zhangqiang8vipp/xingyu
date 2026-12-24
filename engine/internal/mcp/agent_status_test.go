package mcp

import (
	"os"
	"strings"
	"testing"
)

func TestRelayAgentStatusChanges(t *testing.T) {
	set := func(items ...string) map[string]bool {
		out := make(map[string]bool, len(items))
		for _, it := range items {
			out[it] = true
		}
		return out
	}
	cases := []struct {
		name      string
		prev      map[string]bool
		next      map[string]bool
		elsewhere map[string]bool
		want      []agentStatusChange
	}{
		{
			name: "new agents come online sorted",
			prev: set(),
			next: set("codex", "agy"),
			want: []agentStatusChange{{Agent: "agy", Status: "online"}, {Agent: "codex", Status: "online"}},
		},
		{
			name: "steady heartbeat emits nothing",
			prev: set("agy"),
			next: set("agy"),
			want: nil,
		},
		{
			name: "removed agent goes offline",
			prev: set("agy", "codex"),
			next: set("agy"),
			want: []agentStatusChange{{Agent: "codex", Status: "offline"}},
		},
		{
			name: "offline heartbeat flips every fresh agent offline",
			prev: set("agy"),
			next: set(),
			want: []agentStatusChange{{Agent: "agy", Status: "offline"}},
		},
		{
			name:      "agent still served by another node stays online",
			prev:      set("agy"),
			next:      set("codex"),
			elsewhere: set("agy"),
			want:      []agentStatusChange{{Agent: "codex", Status: "online"}},
		},
		{
			name:      "new agent already online elsewhere is not re-announced",
			prev:      set(),
			next:      set("agy"),
			elsewhere: set("agy"),
			want:      nil,
		},
		{
			name: "switch online and offline together sorted by agent",
			prev: set("old"),
			next: set("new"),
			want: []agentStatusChange{{Agent: "new", Status: "online"}, {Agent: "old", Status: "offline"}},
		},
	}
	for _, tc := range cases {
		got := relayAgentStatusChanges(tc.prev, tc.next, tc.elsewhere)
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

func TestAgentStatusEventWiring(t *testing.T) {
	raw, err := os.ReadFile("war_room.go")
	if err != nil {
		t.Fatal(err)
	}
	src := strings.ReplaceAll(string(raw), "\r\n", "\n")
	for _, want := range []string{
		"func relayAgentStatusChanges(prevOnline, nextOnline, onlineElsewhere map[string]bool) []agentStatusChange {",
		"const relayOnlineTTL = 90 * time.Second",
		"SELECT agents, status, (last_seen_at > NOW() - INTERVAL '90 seconds')",
		"FOR UPDATE",
		"WHERE tenant_id = $1 AND node_id <> $2",
		"AND status = 'online' AND last_seen_at > NOW() - INTERVAL '90 seconds'",
		"AND LOWER(a) = ANY($3)",
		"statusChanges = relayAgentStatusChanges(prevOnline, nextOnline, onlineElsewhere)",
		`s.sse.Broadcast(pc.TenantID, "agent.status", map[string]any{`,
		`"agent":        ch.Agent,`,
		`"status":       ch.Status,`,
		`"node_id":      nid,`,
		`"last_seen_at": seen.UTC().Format(time.RFC3339),`,
		`s.sse.Broadcast(pc.TenantID, "war_room.heartbeat", map[string]any{`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("war_room.go missing %q", want)
		}
	}
	manual, err := os.ReadFile("prompts_resources.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"`agent.status`",
		"`{agent, status (online|offline), node_id, last_seen_at}`",
	} {
		if !strings.Contains(string(manual), want) {
			t.Errorf("product manual missing %q", want)
		}
	}
}

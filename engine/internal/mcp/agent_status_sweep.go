package mcp

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// RelaySweepInterval is how often the engine sweeps relay nodes that stopped heartbeating.
const RelaySweepInterval = 30 * time.Second

// staleRelayNode is a relay node row that fell past relayOnlineTTL and was flipped offline.
type staleRelayNode struct {
	NodeID     string
	Agents     []string
	LastSeenAt time.Time
}

// staleRelayStatusChange is one agent.status offline transition caused by the stale sweep.
type staleRelayStatusChange struct {
	Agent      string
	NodeID     string
	LastSeenAt time.Time
}

// staleRelayStatusChanges computes the agent.status offline events for relay nodes that
// expired past relayOnlineTTL. stale holds the rows just flipped from online to offline and
// onlineElsewhere holds agents still served by another fresh online node (those stay online
// and emit nothing). When several expired nodes listed the same agent, the node with the most
// recent heartbeat owns the event; ties break on node id. Output is sorted by agent handle.
func staleRelayStatusChanges(stale []staleRelayNode, onlineElsewhere map[string]bool) []staleRelayStatusChange {
	owner := make(map[string]staleRelayNode)
	for _, n := range stale {
		for _, raw := range n.Agents {
			agent := strings.ToLower(strings.TrimSpace(raw))
			if agent == "" || onlineElsewhere[agent] {
				continue
			}
			cur, ok := owner[agent]
			if !ok || n.LastSeenAt.After(cur.LastSeenAt) || (n.LastSeenAt.Equal(cur.LastSeenAt) && n.NodeID < cur.NodeID) {
				owner[agent] = n
			}
		}
	}
	out := make([]staleRelayStatusChange, 0, len(owner))
	for agent, n := range owner {
		out = append(out, staleRelayStatusChange{Agent: agent, NodeID: n.NodeID, LastSeenAt: n.LastSeenAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Agent < out[j].Agent })
	return out
}

// SweepStaleRelays marks relay nodes whose last heartbeat is older than relayOnlineTTL as
// offline and broadcasts agent.status offline for the agents they no longer serve elsewhere.
// Without the sweep a node that dies silently stays "online" in agent_relay_nodes forever and
// its agents never get an offline event. Flipping status makes the transition idempotent: a
// later sweep only selects status='online' rows, so no duplicate offline event is emitted,
// and a returning node sees status='offline' on its next heartbeat so its agents are
// re-announced as online. Returns the number of agent.status events broadcast.
func (s *Server) SweepStaleRelays(ctx context.Context) int {
	if s.adminPool == nil || s.appPool == nil {
		return 0
	}
	rows, err := s.adminPool.Query(ctx, `SELECT id FROM tenants WHERE status = 'active'`)
	if err != nil {
		slog.Warn("relay sweep list tenants failed", "err", err)
		return 0
	}
	var tenantIDs []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if serr := rows.Scan(&id); serr != nil {
			rows.Close()
			slog.Warn("relay sweep scan tenant failed", "err", serr)
			return 0
		}
		tenantIDs = append(tenantIDs, id)
	}
	if rerr := rows.Err(); rerr != nil {
		rows.Close()
		slog.Warn("relay sweep read tenants failed", "err", rerr)
		return 0
	}
	rows.Close()
	total := 0
	for _, tenantID := range tenantIDs {
		n, serr := s.sweepStaleRelaysTenant(ctx, tenantID)
		if serr != nil {
			slog.Warn("relay sweep tenant failed", "tenant_id", tenantID, "err", serr)
			continue
		}
		total += n
	}
	return total
}

// sweepStaleRelaysTenant sweeps one tenant inside a tenant-scoped transaction so RLS applies.
func (s *Server) sweepStaleRelaysTenant(ctx context.Context, tenantID uuid.UUID) (int, error) {
	var changes []staleRelayStatusChange
	err := s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		rows, qerr := tx.Query(ctx, `
			UPDATE agent_relay_nodes
			SET status = 'offline'
			WHERE tenant_id = $1
			  AND status = 'online'
			  AND last_seen_at <= NOW() - INTERVAL '90 seconds'
			RETURNING node_id, agents, last_seen_at
		`, tenantID)
		if qerr != nil {
			return qerr
		}
		stale := make([]staleRelayNode, 0)
		agentSeen := make(map[string]bool)
		agents := make([]string, 0)
		for rows.Next() {
			var n staleRelayNode
			if serr := rows.Scan(&n.NodeID, &n.Agents, &n.LastSeenAt); serr != nil {
				rows.Close()
				return serr
			}
			stale = append(stale, n)
			for _, raw := range n.Agents {
				agent := strings.ToLower(strings.TrimSpace(raw))
				if agent != "" && !agentSeen[agent] {
					agentSeen[agent] = true
					agents = append(agents, agent)
				}
			}
		}
		if rerr := rows.Err(); rerr != nil {
			rows.Close()
			return rerr
		}
		rows.Close()
		if len(stale) == 0 {
			return nil
		}
		sort.Strings(agents)
		onlineElsewhere := make(map[string]bool)
		if len(agents) > 0 {
			orows, oerr := tx.Query(ctx, `
				SELECT DISTINCT LOWER(a)
				FROM agent_relay_nodes, LATERAL unnest(agents) AS a
				WHERE tenant_id = $1
				  AND status = 'online' AND last_seen_at > NOW() - INTERVAL '90 seconds'
				  AND LOWER(a) = ANY($2)
			`, tenantID, agents)
			if oerr != nil {
				return oerr
			}
			for orows.Next() {
				var a string
				if serr := orows.Scan(&a); serr != nil {
					orows.Close()
					return serr
				}
				onlineElsewhere[a] = true
			}
			if rerr := orows.Err(); rerr != nil {
				orows.Close()
				return rerr
			}
			orows.Close()
		}
		changes = staleRelayStatusChanges(stale, onlineElsewhere)
		return nil
	})
	if err != nil {
		return 0, err
	}
	if s.sse != nil {
		for _, ch := range changes {
			s.sse.Broadcast(tenantID, "agent.status", map[string]any{
				"agent":        ch.Agent,
				"status":       "offline",
				"node_id":      ch.NodeID,
				"last_seen_at": ch.LastSeenAt.UTC().Format(time.RFC3339),
			})
		}
	}
	return len(changes), nil
}

package mcp

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TaskLeaseSweepInterval is how often the background lease sweeper reclaims expired
// task dispatches across active tenants. Lazy reclaim on read/claim still runs as a
// safety net; the sweeper keeps backlog/KPI accurate even when nobody is polling.
const TaskLeaseSweepInterval = 15 * time.Second

// SweepTaskLeases reclaims expired leases for every active tenant inside a tenant-scoped
// transaction (so RLS applies). It returns the number of task cards reopened or failed.
func (s *Server) SweepTaskLeases(ctx context.Context) int {
	if s == nil || s.adminPool == nil || s.appPool == nil {
		return 0
	}
	rows, err := s.adminPool.Query(ctx, `SELECT id FROM tenants WHERE status = 'active'`)
	if err != nil {
		slog.Warn("task lease sweep list tenants failed", "err", err)
		return 0
	}
	var tenantIDs []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if serr := rows.Scan(&id); serr != nil {
			rows.Close()
			slog.Warn("task lease sweep scan tenant failed", "err", serr)
			return 0
		}
		tenantIDs = append(tenantIDs, id)
	}
	if rerr := rows.Err(); rerr != nil {
		rows.Close()
		slog.Warn("task lease sweep read tenants failed", "err", rerr)
		return 0
	}
	rows.Close()
	total := 0
	for _, tenantID := range tenantIDs {
		var n int
		serr := s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
			c, rerr := reclaimStaleTasksTx(ctx, tx, tenantID)
			if rerr != nil {
				return rerr
			}
			n = c
			return nil
		})
		if serr != nil {
			slog.Warn("task lease sweep tenant failed", "tenant_id", tenantID, "err", serr)
			continue
		}
		total += n
	}
	if total > 0 {
		slog.Info("task lease sweep reclaimed expired dispatches", "tasks", total, "tenants", len(tenantIDs))
	}
	return total
}

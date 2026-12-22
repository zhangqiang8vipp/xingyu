package httpapi

import (
	"context"
	"fmt"
	"math"
	"net/http/httptest"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/components"
	"github.com/xingyu/engine/internal/config"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
	"github.com/xingyu/engine/internal/space"
)

// TestConversationPerfLive measures P50/P95/P99 for a 10k-message conversation
// against a real PostgreSQL instance. Enable with XINGYU_LIVE_DB_TEST=1.
func TestConversationPerfLive(t *testing.T) {
	if os.Getenv("XINGYU_LIVE_DB_TEST") != "1" {
		t.Skip("set XINGYU_LIVE_DB_TEST=1 to run live conversation perf test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	cfg := config.Load()
	adminPool, err := db.Connect(ctx, cfg.DatabaseMigratorURL)
	if err != nil {
		t.Fatalf("connect migrator db: %v", err)
	}
	defer adminPool.Close()
	if err := adminPool.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	appPool, err := db.Connect(ctx, cfg.DatabaseAppURL)
	if err != nil {
		t.Fatalf("connect app db: %v", err)
	}
	defer appPool.Close()
	authSvc := auth.NewService(appPool, adminPool)

	tenantID, userID, wsID := domain.NewID(), domain.NewID(), domain.NewID()
	suffix := domain.RandomHex(5)
	if _, err := adminPool.Exec(ctx, `INSERT INTO tenants (id, slug, name, tenant_type) VALUES ($1, $2, $3, 'personal')`, tenantID, "perf-"+suffix, "Perf Test"); err != nil {
		t.Fatalf("insert tenant: %v", err)
	}
	if _, err := adminPool.Exec(ctx, `INSERT INTO principals (id, principal_type, handle, display_name, email) VALUES ($1, 'user', $2, $3, $4)`, userID, "perf-"+suffix, "Perf Tester", "perf-"+suffix+"@xingyu.local"); err != nil {
		t.Fatalf("insert principal: %v", err)
	}
	defer func() {
		_ = adminPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
			for _, tbl := range []string{"principal_credentials", "agent_room_read_state", "agent_room_messages", "agent_conversation_members", "agent_conversations", "agent_profiles", "agent_relay_nodes"} {
				_, _ = tx.Exec(ctx, "DELETE FROM "+tbl+" WHERE tenant_id = $1", tenantID)
			}
			_, _ = tx.Exec(ctx, "DELETE FROM acl_grants WHERE tenant_id = $1", tenantID)
			_, _ = tx.Exec(ctx, "DELETE FROM space_closure WHERE tenant_id = $1", tenantID)
			_, _ = tx.Exec(ctx, "DELETE FROM spaces WHERE tenant_id = $1", tenantID)
			_, _ = tx.Exec(ctx, "DELETE FROM workspaces WHERE tenant_id = $1", tenantID)
			return nil
		})
		_, _ = adminPool.Exec(ctx, `DELETE FROM principals WHERE id = $1`, userID)
		_, _ = adminPool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenantID)
	}()

	if err := adminPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO workspaces (id, tenant_id, workspace_type, slug, name, owner_principal_id) VALUES ($1,$2,'personal','ws-perf','Perf WS',$3)`, wsID, tenantID, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO acl_grants (id, tenant_id, subject_type, subject_id, resource_type, resource_id, role, effect, grant_source) VALUES ($1,$2,'user',$3,'workspace',$4,'owner','allow','direct')`, domain.NewID(), tenantID, userID, wsID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO agent_relay_nodes (tenant_id, node_id, agents, rooms, status, last_seen_at) VALUES ($1, 'perf-pc', ARRAY['agy'], ARRAY['xingyu'], 'online', NOW())`, tenantID)
		return err
	}); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}

	catalog, err := components.LoadCoreCatalog()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	router := NewRouter(Services{
		AppPool: appPool, AdminPool: adminPool, Auth: authSvc,
		Space: space.NewService(appPool, authSvc, 8),
		Doc:   doc.NewService(appPool, authSvc, catalog),
		SSE:   events.NewSSEHub(),
	})
	srv := httptest.NewServer(router)
	defer srv.Close()
	token := issueTestPAT(t, ctx, authSvc, tenantID, userID, "perf")

	code, body := liveJSON(t, srv, "POST", "/api/v1/conversations", token, map[string]any{
		"kind":    "group",
		"title":   "Perf 10k",
		"members": []map[string]string{{"type": "agent", "id": "agy"}},
	})
	if code != 201 {
		t.Fatalf("create group = %d %v", code, body)
	}
	convID, _ := body["id"].(string)
	room, _ := body["room"].(string)
	if convID == "" || room == "" {
		t.Fatalf("missing conversation id/room: %v", body)
	}

	const total = 10000
	startSeed := time.Now()
	if err := adminPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO agent_room_messages (tenant_id, room, from_agent, kind, status, body, conversation_id, actor_id, created_at, updated_at)
			SELECT $1, $2, 'agy', 'chat', 'open', 'perf message ' || g, $3, $4,
			       NOW() - ((10001 - g) * interval '1 second'),
			       NOW() - ((10001 - g) * interval '1 second')
			FROM generate_series(1, $5) AS g`, tenantID, room, convID, userID, total)
		return err
	}); err != nil {
		t.Fatalf("seed messages: %v", err)
	}
	t.Logf("seeded %d messages in %s", total, time.Since(startSeed).Round(time.Millisecond))

	var midID string
	if err := adminPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id::text FROM agent_room_messages WHERE tenant_id=$1 AND conversation_id=$2 ORDER BY created_at ASC, id ASC OFFSET 5000 LIMIT 1`, tenantID, convID).Scan(&midID)
	}); err != nil {
		t.Fatalf("pick mid id: %v", err)
	}

	if c, tb := liveJSON(t, srv, "GET", fmt.Sprintf("/api/v1/conversations/%s/tasks", convID), token, nil); c != 200 || len(tb["tasks"].([]any)) != 0 {
		t.Fatalf("empty tasks = %d %v", c, tb)
	}
	if err := adminPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE agent_room_messages SET kind='dispatch' WHERE id=(SELECT id FROM agent_room_messages WHERE tenant_id=$1 AND conversation_id=$2 ORDER BY created_at DESC, id DESC LIMIT 1)`, tenantID, convID)
		return err
	}); err != nil {
		t.Fatalf("mark task: %v", err)
	}
	if c, tb := liveJSON(t, srv, "GET", fmt.Sprintf("/api/v1/conversations/%s/tasks?status=open", convID), token, nil); c != 200 || len(tb["tasks"].([]any)) != 1 {
		t.Fatalf("open tasks = %d %v", c, tb)
	}
	if c, tb := liveJSON(t, srv, "GET", fmt.Sprintf("/api/v1/conversations/%s/tasks?status=done", convID), token, nil); c != 200 || len(tb["tasks"].([]any)) != 0 {
		t.Fatalf("done tasks = %d %v", c, tb)
	}
	if c, _ := liveJSON(t, srv, "GET", fmt.Sprintf("/api/v1/conversations/%s/tasks?status=bogus", convID), token, nil); c != 400 {
		t.Fatalf("invalid status tasks = %d", c)
	}

	bench := func(name, path string, iters int) []float64 {
		// warmup
		if c, _ := liveJSON(t, srv, "GET", path, token, nil); c != 200 {
			t.Fatalf("%s warmup = %d", name, c)
		}
		samples := make([]float64, 0, iters)
		for i := 0; i < iters; i++ {
			start := time.Now()
			c, _ := liveJSON(t, srv, "GET", path, token, nil)
			elapsed := float64(time.Since(start).Microseconds()) / 1000.0
			if c != 200 {
				t.Fatalf("%s = %d", name, c)
			}
			samples = append(samples, elapsed)
		}
		sort.Float64s(samples)
		p := func(q float64) float64 {
			idx := int(math.Ceil(q*float64(len(samples)))) - 1
			if idx < 0 {
				idx = 0
			}
			if idx >= len(samples) {
				idx = len(samples) - 1
			}
			return samples[idx]
		}
		t.Logf("%s: P50=%.1fms P95=%.1fms P99=%.1fms (n=%d)", name, p(0.50), p(0.95), p(0.99), len(samples))
		return samples
	}

	const iters = 40
	listSamples := bench("list conversations (10k msgs)", fmt.Sprintf("/api/v1/conversations?limit=50"), iters)
	_ = listSamples
	bench("messages latest 80", fmt.Sprintf("/api/v1/conversations/%s/messages?limit=80", convID), iters)
	bench("messages deep page 80 before mid", fmt.Sprintf("/api/v1/conversations/%s/messages?limit=80&before=%s", convID, midID), iters)
	code, readBody := liveJSON(t, srv, "POST", fmt.Sprintf("/api/v1/conversations/%s/read", convID), token, map[string]any{})
	if code != 200 {
		t.Fatalf("read = %d %v", code, readBody)
	}
	bench("list conversations after read", fmt.Sprintf("/api/v1/conversations?limit=50"), iters)
}

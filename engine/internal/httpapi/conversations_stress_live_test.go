package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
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

func stressPercentile(samples []float64, q float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	sort.Float64s(samples)
	idx := int(math.Ceil(q*float64(len(samples)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(samples) {
		idx = len(samples) - 1
	}
	return samples[idx]
}

func stressJSON(client *http.Client, method, url, token string, body any) (int, map[string]any, error) {
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out, nil
}

// TestConversationStressLive measures concurrent message writes, concurrent reads
// under write load, and end-to-end SSE fanout for a conversation. Enable with
// XINGYU_LIVE_DB_TEST=1 against a real PostgreSQL.
func TestConversationStressLive(t *testing.T) {
	if os.Getenv("XINGYU_LIVE_DB_TEST") != "1" {
		t.Skip("set XINGYU_LIVE_DB_TEST=1 to run live conversation stress test")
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
	if _, err := adminPool.Exec(ctx, `INSERT INTO tenants (id, slug, name, tenant_type) VALUES ($1, $2, $3, 'personal')`, tenantID, "stress-"+suffix, "Stress Test"); err != nil {
		t.Fatalf("insert tenant: %v", err)
	}
	if _, err := adminPool.Exec(ctx, `INSERT INTO principals (id, principal_type, handle, display_name, email) VALUES ($1, 'user', $2, $3, $4)`, userID, "stress-"+suffix, "Stress Tester", "stress-"+suffix+"@xingyu.local"); err != nil {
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
		if _, err := tx.Exec(ctx, `INSERT INTO workspaces (id, tenant_id, workspace_type, slug, name, owner_principal_id) VALUES ($1,$2,'personal','ws-stress','Stress WS',$3)`, wsID, tenantID, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO acl_grants (id, tenant_id, subject_type, subject_id, resource_type, resource_id, role, effect, grant_source) VALUES ($1,$2,'user',$3,'workspace',$4,'owner','allow','direct')`, domain.NewID(), tenantID, userID, wsID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO agent_relay_nodes (tenant_id, node_id, agents, rooms, status, last_seen_at) VALUES ($1, 'stress-pc', ARRAY['agy'], ARRAY['xingyu'], 'online', NOW())`, tenantID)
		return err
	}); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}

	catalog, err := components.LoadCoreCatalog()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	hub := events.NewSSEHub()
	router := NewRouter(Services{
		AppPool: appPool, AdminPool: adminPool, Auth: authSvc,
		Space: space.NewService(appPool, authSvc, 8),
		Doc:   doc.NewService(appPool, authSvc, catalog),
		SSE:   hub,
	})
	srv := httptest.NewServer(router)
	defer srv.Close()
	token := issueTestPAT(t, ctx, authSvc, tenantID, userID, "stress")

	code, body := liveJSON(t, srv, "POST", "/api/v1/conversations", token, map[string]any{
		"kind":    "group",
		"title":   "Stress",
		"members": []map[string]string{{"type": "agent", "id": "agy"}},
	})
	if code != 201 {
		t.Fatalf("create group = %d %v", code, body)
	}
	convID, _ := body["id"].(string)
	if convID == "" {
		t.Fatalf("missing conversation id: %v", body)
	}
	client := &http.Client{Transport: &http.Transport{MaxIdleConns: 200, MaxIdleConnsPerHost: 100}}
	defer client.CloseIdleConnections()

	// Warm up the connection pool and conversation row before measuring.
	if c, _, err := stressJSON(client, "POST", srv.URL+"/api/v1/conversations/"+convID+"/messages", token, map[string]any{"body": "warmup", "kind": "chat"}); err != nil || c != 201 {
		t.Fatalf("warmup post = %d err=%v", c, err)
	}

	// Open the SSE stream and collect conversation.message events for this conversation.
	sseCtx, sseCancel := context.WithCancel(ctx)
	defer sseCancel()
	sseReq, err := http.NewRequestWithContext(sseCtx, "GET", srv.URL+"/api/v1/events/stream?access_token="+token, nil)
	if err != nil {
		t.Fatalf("sse request: %v", err)
	}
	sseReq.Header.Set("Accept", "text/event-stream")
	sseClient := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	sseResp, err := sseClient.Do(sseReq)
	if err != nil {
		t.Fatalf("sse connect: %v", err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != 200 {
		t.Fatalf("sse status = %d", sseResp.StatusCode)
	}
	connected := make(chan struct{})
	received := make(chan string, 256)
	go func() {
		scanner := bufio.NewScanner(sseResp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		eventName := ""
		connectedOnce := false
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				eventName = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				data := strings.TrimPrefix(line, "data: ")
				if eventName == "connected" && !connectedOnce {
					connectedOnce = true
					close(connected)
					continue
				}
				if eventName != "message" {
					continue
				}
				var envelope struct {
					Event string         `json:"event"`
					Data  map[string]any `json:"data"`
				}
				if json.Unmarshal([]byte(data), &envelope) != nil || envelope.Event != "conversation.message" {
					continue
				}
				if id, _ := envelope.Data["conversation_id"].(string); id != convID {
					continue
				}
				if mid, _ := envelope.Data["message_id"].(string); mid != "" {
					received <- mid
				}
			}
		}
	}()
	select {
	case <-connected:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for SSE connected event")
	}

	const workers = 10
	const perWorker = 10
	const total = workers * perWorker

	var writeMu sync.Mutex
	writeLatency := make([]float64, 0, total)
	writeErrs := make(chan string, total)
	readLatency := make([]float64, 0, 200)
	readErrs := make(chan string, 20)
	fanoutStart := time.Now()

	var writers sync.WaitGroup
	for w := 0; w < workers; w++ {
		writers.Add(1)
		go func(w int) {
			defer writers.Done()
			for i := 0; i < perWorker; i++ {
				start := time.Now()
				c, resp, err := stressJSON(client, "POST", srv.URL+"/api/v1/conversations/"+convID+"/messages", token, map[string]any{
					"body": fmt.Sprintf("stress %d-%d", w, i),
					"kind": "chat",
				})
				elapsed := float64(time.Since(start).Microseconds()) / 1000.0
				if err != nil || c != 201 || resp["id"] == nil {
					writeErrs <- fmt.Sprintf("w=%d i=%d status=%d err=%v", w, i, c, err)
					continue
				}
				writeMu.Lock()
				writeLatency = append(writeLatency, elapsed)
				writeMu.Unlock()
			}
		}(w)
	}

	readCtx, stopReads := context.WithCancel(ctx)
	var readers sync.WaitGroup
	for r := 0; r < 4; r++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-readCtx.Done():
					return
				default:
				}
				start := time.Now()
				c, _, err := stressJSON(client, "GET", srv.URL+"/api/v1/conversations/"+convID+"/messages?limit=50", token, nil)
				elapsed := float64(time.Since(start).Microseconds()) / 1000.0
				if err != nil || c != 200 {
					readErrs <- fmt.Sprintf("status=%d err=%v", c, err)
					return
				}
				writeMu.Lock()
				readLatency = append(readLatency, elapsed)
				writeMu.Unlock()
				time.Sleep(5 * time.Millisecond)
			}
		}()
	}

	writers.Wait()
	stopReads()
	readers.Wait()
	close(writeErrs)
	close(readErrs)
	for e := range writeErrs {
		t.Fatalf("write failed: %s", e)
	}
	for e := range readErrs {
		t.Fatalf("concurrent read failed: %s", e)
	}
	if len(writeLatency) != total {
		t.Fatalf("write samples = %d, want %d", len(writeLatency), total)
	}

	seen := map[string]bool{}
	deadline := time.After(5 * time.Second)
	for len(seen) < total {
		select {
		case id := <-received:
			seen[id] = true
		case <-deadline:
			t.Fatalf("SSE delivered %d/%d conversation.message events", len(seen), total)
		}
	}
	fanout := time.Since(fanoutStart)

	t.Logf("concurrent writes (%d goroutines x %d): P50=%.1fms P95=%.1fms P99=%.1fms (n=%d)",
		workers, perWorker,
		stressPercentile(writeLatency, 0.50), stressPercentile(writeLatency, 0.95), stressPercentile(writeLatency, 0.99), len(writeLatency))
	t.Logf("reads under write load (4 goroutines): P50=%.1fms P95=%.1fms P99=%.1fms (n=%d)",
		stressPercentile(readLatency, 0.50), stressPercentile(readLatency, 0.95), stressPercentile(readLatency, 0.99), len(readLatency))
	t.Logf("SSE fanout: delivered %d/%d conversation.message events in %s", len(seen), total, fanout.Round(time.Millisecond))

	// Final consistency check: all warmup + stress messages are persisted and depth-paginated.
	code, page := liveJSON(t, srv, "GET", "/api/v1/conversations/"+convID+"/messages?limit=100", token, nil)
	if code != 200 {
		t.Fatalf("final messages = %d %v", code, page)
	}
	rows, _ := page["data"].([]any)
	if len(rows) != 100 {
		t.Fatalf("final messages returned %d rows, want 100", len(rows))
	}
}

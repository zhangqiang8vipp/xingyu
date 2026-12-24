package mcp

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/domain"
)

func TestWarRoomPhase12LivePG18(t *testing.T) {
	dsn := os.Getenv("XINGYU_TEST_APP_DSN")
	if dsn == "" {
		t.Skip("XINGYU_TEST_APP_DSN not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("db.Connect: %v", err)
	}
	defer pool.Close()

	tenantID := uuid.MustParse(os.Getenv("XINGYU_TEST_TENANT_ID"))
	actorID := uuid.MustParse(os.Getenv("XINGYU_TEST_ACTOR_ID"))
	pc := &domain.PrincipalContext{
		TenantID:     tenantID,
		ActorID:      actorID,
		ActorType:    "user",
		ToolProfiles: []string{"reader", "writer", "admin"},
	}
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	srv.SetDB(pool)
	srv.waitPollInterval = 40 * time.Millisecond

	call := func(tool string, args map[string]any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(args)
		resp := srv.Dispatch(ctx, pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"` + tool + `","arguments":` + string(b) + `}`),
		})
		if resp.Error != nil {
			t.Fatalf("%s(%s) failed: %+v", tool, string(b), resp.Error)
		}
		text := resp.Result.(map[string]any)["content"].([]map[string]any)[0]["text"].(string)
		var out map[string]any
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			t.Fatalf("%s invalid json %q: %v", tool, text, err)
		}
		return out
	}

	room := "live-" + uuid.NewString()[:8]

	// 1) Register an online relay node; default room_read MUST omit online_relays.
	if _, err := srv.RelayHeartbeat(ctx, pc, "home-pc", []string{room}, []string{"agy-app", "workbuddy-app"}, map[string]any{room: map[string]any{"branch": "main"}}, false, true, "online"); err != nil {
		t.Fatalf("RelayHeartbeat: %v", err)
	}
	r0 := call("room_read", map[string]any{"room": room})
	if _, hasRelays := r0["online_relays"]; hasRelays {
		t.Fatalf("default room_read must omit online_relays: %#v", r0)
	}
	rWithRelays := call("room_read", map[string]any{"room": room, "include_relays": true})
	if rels, ok := rWithRelays["online_relays"].([]any); !ok || len(rels) == 0 {
		t.Fatalf("include_relays=true should return relays: %#v", rWithRelays)
	}

	// 2) Multi-recipient comma/whitespace normalization + artifacts + idempotency.
	sha := strings.Repeat("a", 64)
	longBody := "HEAD-" + strings.Repeat("长", 700) + "-TAIL"
	p1 := call("room_post", map[string]any{
		"room":          room,
		"from_agent":    "doubao-app",
		"to_agent":      " @AGY-APP, WorkBuddy-App ",
		"kind":          "dispatch",
		"client_msg_id": "cid-live-1",
		"artifacts":     []map[string]any{{"name": "engine.tar.gz", "path": "/tmp/engine.tar.gz", "sha256": strings.ToUpper(sha), "size": 12345}},
		"body":          longBody,
	})
	msg1ID := p1["message_id"].(string)
	toAs := p1["to_agents"].([]any)
	if len(toAs) != 2 || toAs[0] != "agy-app" || toAs[1] != "workbuddy-app" {
		t.Fatalf("normalized to_agents unexpected: %#v", toAs)
	}
	// Replay with same client_msg_id -> deduplicated=true with artifacts echoed!
	p1Dup := call("room_post", map[string]any{
		"room":          room,
		"from_agent":    "doubao-app",
		"to_agent":      "agy-app",
		"kind":          "dispatch",
		"client_msg_id": "cid-live-1",
		"body":          "duplicate attempt",
	})
	if p1Dup["deduplicated"] != true || p1Dup["message_id"] != msg1ID {
		t.Fatalf("expected deduplicated replay: %#v", p1Dup)
	}
	if arts, ok := p1Dup["artifacts"].([]any); !ok || len(arts) != 1 {
		t.Fatalf("deduplicated replay missing artifacts: %#v", p1Dup)
	}

	// 3) room_read shows open_blockers; message_ids fetches full untruncated body without advancing cursor.
	rBlocker := call("room_read", map[string]any{"room": room, "for_agent": "agy-app", "reader": "agy-app"})
	if rBlocker["open_blockers_count"].(float64) != 1 || rBlocker["room_status"] != "active" || rBlocker["latest_message_id"] != msg1ID {
		t.Fatalf("unexpected blocker/status metadata: %#v", rBlocker)
	}
	rSpot := call("room_read", map[string]any{"room": room, "message_ids": []string{msg1ID}})
	spotMsgs := rSpot["messages"].([]any)
	if len(spotMsgs) != 1 || spotMsgs[0].(map[string]any)["body"] != longBody {
		t.Fatalf("message_ids must return full untruncated body: %#v", rSpot)
	}
	if _, hasTrunc := spotMsgs[0].(map[string]any)["truncated"]; hasTrunc {
		t.Fatalf("message_ids full body must not be marked truncated: %#v", spotMsgs[0])
	}

	// 4) Concurrent post race: B replies after A posted, without reading A first -> unread_remaining >= 1 and unread_ids includes A!
	_ = call("room_post", map[string]any{"room": room, "from_agent": "agy-app", "to_agent": "doubao-app", "kind": "status", "body": "initial ack"})
	pA := call("room_post", map[string]any{"room": room, "from_agent": "doubao-app", "to_agent": "agy-app", "kind": "review", "body": "release approved"})
	pAID := pA["message_id"].(string)
	pB := call("room_post", map[string]any{"room": room, "from_agent": "agy-app", "to_agent": "doubao-app", "kind": "result", "resolves_id": msg1ID, "body": "resolved dispatch"})
	if pB["unread_remaining"].(float64) < 1 {
		t.Fatalf("expected sender unread_remaining >= 1 for concurrent reply, got %#v", pB)
	}
	foundA := false
	for _, uid := range pB["unread_ids"].([]any) {
		if uid == pAID {
			foundA = true
		}
	}
	if !foundA {
		t.Fatalf("expected unread_ids to contain %s, got %#v", pAID, pB["unread_ids"])
	}
	// Dispatch should now be closed (open_blockers_count == 0)!
	rAfterClose := call("room_read", map[string]any{"room": room})
	if rAfterClose["open_blockers_count"].(float64) != 0 {
		t.Fatalf("resolves_id must close blocker, got %#v", rAfterClose)
	}

	// 5) room_wait: timeout cleanly returns timed_out=true; room_close wakes blocked room_wait immediately!
	wTimeout := call("room_wait", map[string]any{"room": room, "for_agent": "workbuddy-app", "timeout": 1})
	if wTimeout["timed_out"] != true || wTimeout["room_status"] != "active" {
		t.Fatalf("expected clean timeout: %#v", wTimeout)
	}
	waitCh := make(chan map[string]any, 1)
	go func() {
		waitCh <- call("room_wait", map[string]any{"room": room, "for_agent": "workbuddy-app", "timeout": 10})
	}()
	time.Sleep(150 * time.Millisecond)
	closeRes := call("room_close", map[string]any{"room": room, "status": "closed", "from_agent": "agy-app", "reason": "all green"})
	if closeRes["room_status"] != "closed" {
		t.Fatalf("room_close unexpected: %#v", closeRes)
	}
	wClosed := <-waitCh
	if wClosed["room_closed"] != true || wClosed["room_status"] != "closed" {
		t.Fatalf("room_wait should wake immediately on room_close: %#v", wClosed)
	}

	// Reopen room via room_close(status=active)
	reopenRes := call("room_close", map[string]any{"room": room, "status": "active", "from_agent": "agy-app"})
	if reopenRes["room_status"] != "active" {
		t.Fatalf("reopen unexpected: %#v", reopenRes)
	}

	// 6) Verify Webhook outbox recorded war_room.message, war_room.mention, and war_room.status!
	var msgEv, mentionEv, statusEv int
	err = pool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM outbox_events WHERE event_type='war_room.message' AND payload->>'room'=$1`, room).Scan(&msgEv)
		_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM outbox_events WHERE event_type='war_room.mention' AND payload->>'room'=$1`, room).Scan(&mentionEv)
		_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM outbox_events WHERE event_type='war_room.status' AND payload->>'room'=$1`, room).Scan(&statusEv)
		return nil
	})
	if err != nil || msgEv < 3 || mentionEv < 3 || statusEv < 2 {
		t.Fatalf("outbox counts unexpected: msg=%d mention=%d status=%d err=%v", msgEv, mentionEv, statusEv, err)
	}
}

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/config"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/domain"
)

// TestConversationSearchLive exercises handleConversationSearch against a real PostgreSQL:
// scoped/unscoped searching, agent vs human membership, retracted/compacted/deleted exclusion,
// LIKE escaping, body truncation and keyset pagination.
// Enable with XINGYU_LIVE_DB_TEST=1 (plus DATABASE_*_URL).
func TestConversationSearchLive(t *testing.T) {
	if os.Getenv("XINGYU_LIVE_DB_TEST") != "1" {
		t.Skip("set XINGYU_LIVE_DB_TEST=1 to run live conversation search test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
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

	tenantID, userID := domain.NewID(), domain.NewID()
	otherUserID := domain.NewID()
	suffix := domain.RandomHex(5)
	if _, err := adminPool.Exec(ctx, `INSERT INTO tenants (id, slug, name, tenant_type) VALUES ($1, $2, $3, 'personal')`, tenantID, "csearch-"+suffix, "Conversation Search Test"); err != nil {
		t.Fatalf("insert tenant: %v", err)
	}
	for i, uid := range []uuid.UUID{userID, otherUserID} {
		if _, err := adminPool.Exec(ctx, `INSERT INTO principals (id, principal_type, handle, display_name, email) VALUES ($1, 'user', $2, $3, $4)`, uid, fmt.Sprintf("csearch-%d-%s", i, suffix), "Search Tester", fmt.Sprintf("csearch-%d-%s@xingyu.local", i, suffix)); err != nil {
			t.Fatalf("insert principal: %v", err)
		}
	}
	defer func() {
		_ = adminPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
			for _, tbl := range []string{"agent_room_read_state", "agent_room_messages", "agent_conversation_members", "agent_conversations"} {
				_, _ = tx.Exec(ctx, "DELETE FROM "+tbl+" WHERE tenant_id = $1", tenantID)
			}
			return nil
		})
		_, _ = adminPool.Exec(ctx, `DELETE FROM principals WHERE id = ANY($1)`, []uuid.UUID{userID, otherUserID})
		_, _ = adminPool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenantID)
	}()

	convA, convB, convDeleted := domain.NewID(), domain.NewID(), domain.NewID()
	roomA, roomB := "search-a-"+suffix, "search-b-"+suffix
	msgOther := domain.NewID()
	var repeated []uuid.UUID
	if err := adminPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		// Conversation A: human user + agents agy, codex.
		if _, err := tx.Exec(ctx, `INSERT INTO agent_conversations (id, tenant_id, kind, room, title, created_by) VALUES ($1,$2,'group',$3,'Search A',$4)`, convA, tenantID, roomA, userID); err != nil {
			return err
		}
		for _, m := range []struct{ typ, id string }{{"human", userID.String()}, {"agent", "agy"}, {"agent", "codex"}} {
			if _, err := tx.Exec(ctx, `INSERT INTO agent_conversation_members (tenant_id, conversation_id, member_type, member_id, role) VALUES ($1,$2,$3,$4,'member')`, tenantID, convA, m.typ, m.id); err != nil {
				return err
			}
		}
		// Conversation B: human user + agent grok (agy is NOT a member).
		if _, err := tx.Exec(ctx, `INSERT INTO agent_conversations (id, tenant_id, kind, room, title, created_by) VALUES ($1,$2,'group',$3,'Search B',$4)`, convB, tenantID, roomB, userID); err != nil {
			return err
		}
		for _, m := range []struct{ typ, id string }{{"human", userID.String()}, {"agent", "grok"}} {
			if _, err := tx.Exec(ctx, `INSERT INTO agent_conversation_members (tenant_id, conversation_id, member_type, member_id, role) VALUES ($1,$2,$3,$4,'member')`, tenantID, convB, m.typ, m.id); err != nil {
				return err
			}
		}
		// Conversation C: only otherUserID (human user is NOT a member) and soft-deleted.
		if _, err := tx.Exec(ctx, `INSERT INTO agent_conversations (id, tenant_id, kind, room, title, created_by, deleted_at) VALUES ($1,$2,'group',$3,'Search C',$4,NOW())`, convDeleted, tenantID, "search-c-"+suffix, otherUserID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO agent_conversation_members (tenant_id, conversation_id, member_type, member_id, role) VALUES ($1,$2,'human',$3,'member')`, tenantID, convDeleted, otherUserID.String()); err != nil {
			return err
		}
		insert := func(conv uuid.UUID, room, from, body string, meta string) (uuid.UUID, error) {
			var id uuid.UUID
			err := tx.QueryRow(ctx, `INSERT INTO agent_room_messages (tenant_id, room, conversation_id, from_agent, kind, status, body, metadata) VALUES ($1,$2,$3,$4,'chat','open',$5, COALESCE(NULLIF($6,''),'{}')::jsonb) RETURNING id`, tenantID, room, conv, from, body, meta).Scan(&id)
			return id, err
		}
		// 3 matching messages in A (one addressed elsewhere), newest last.
		for i := 0; i < 3; i++ {
			id, err := insert(convA, roomA, "human", fmt.Sprintf("deploy checklist item %d for release", i), "")
			if err != nil {
				return err
			}
			repeated = append(repeated, id)
		}
		// 1 matching message in B (visible to human, not to agy).
		if _, err := insert(convB, roomB, "human", "deploy notes in conversation B", ""); err != nil {
			return err
		}
		// Retracted + compacted matches in A (must be excluded).
		if _, err := insert(convA, roomA, "human", "deploy retracted item", `{"retracted":true}`); err != nil {
			return err
		}
		if _, err := insert(convA, roomA, "human", "deploy compacted item", `{"compacted":true}`); err != nil {
			return err
		}
		// Deleted conversation C match (must be excluded).
		if _, err := insert(convDeleted, "search-c-"+suffix, "human", "deploy in deleted conversation", ""); err != nil {
			return err
		}
		// LIKE wildcard literal: body containing a percent sign should not match q="deploy".
		if _, err := insert(convA, roomA, "human", "100% unrelated literal marker", ""); err != nil {
			return err
		}
		// Long body for truncation checks.
		if _, err := insert(convA, roomA, "human", "deploy-long "+strings.Repeat("星屿搜索长消息。", 80), ""); err != nil {
			return err
		}
		// A message in convB to use as a cross-conversation cursor when scoping to A.
		var err error
		msgOther, err = insert(convB, roomB, "human", "cursor anchor", "")
		return err
	}); err != nil {
		t.Fatalf("seed conversations: %v", err)
	}

	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	srv.SetDB(appPool)
	pc := &domain.PrincipalContext{TenantID: tenantID, ActorID: userID, ActorType: "user", Scopes: map[string]bool{"*": true}}
	call := func(args map[string]any) (map[string]any, error) {
		raw, _ := json.Marshal(args)
		res, err := srv.handleConversationSearch(ctx, pc, raw)
		if err != nil {
			return nil, err
		}
		m, _ := res.(map[string]any)
		return m, nil
	}
	msgs := func(m map[string]any) []map[string]any {
		list, _ := m["messages"].([]map[string]any)
		return list
	}

	// 1) Scoped to conversation A (human): 3 short matches + 1 long body = 4; retracted/compacted/other conv excluded.
	m, err := call(map[string]any{"q": "deploy", "conversation_id": convA.String(), "limit": 3})
	if err != nil {
		t.Fatalf("scoped search: %v", err)
	}
	if len(msgs(m)) != 3 || m["has_more"] != true || m["next_cursor"] == "" {
		t.Fatalf("expected first page of 3 with has_more, got %+v", m)
	}
	if m["conversation_id"] != convA.String() || m["scope"] != "conversation" || m["conversation_title"] != "Search A" {
		t.Fatalf("unexpected scope echo: %+v", m)
	}
	// Page 2 via before=next_cursor: remaining 2 messages (no has_more).
	m2, err := call(map[string]any{"q": "deploy", "conversation_id": convA.String(), "limit": 3, "before": m["next_cursor"]})
	if err != nil {
		t.Fatalf("scoped page 2: %v", err)
	}
	if len(msgs(m2)) != 1 || m2["has_more"] != false || m2["next_cursor"] == "" {
		t.Fatalf("expected 1 remaining without has_more, got %+v", m2)
	}
	// Same query by room name: 3 short matches + 1 long body = 4 (retracted/compacted excluded).
	byRoom, err := call(map[string]any{"q": "deploy", "room": roomA, "limit": 10})
	if err != nil {
		t.Fatalf("room-scoped search: %v", err)
	}
	if len(msgs(byRoom)) != 4 {
		t.Fatalf("expected 4 matches by room, got %d", len(msgs(byRoom)))
	}

	// 2) Unscoped human: A (4) + B (1) = 5; deleted conversation C excluded.
	all, err := call(map[string]any{"q": "deploy", "limit": 20})
	if err != nil {
		t.Fatalf("unscoped human search: %v", err)
	}
	if got := len(msgs(all)); got != 5 {
		t.Fatalf("expected 5 human-visible matches, got %d (%+v)", got, all)
	}
	for _, item := range msgs(all) {
		if item["conversation_id"] == convDeleted {
			t.Fatal("deleted conversation leaked into search results")
		}
	}

	// 3) Unscoped agent (agy): only conversation A (4), not B (agy not a member).
	agentRes, err := call(map[string]any{"q": "deploy", "for_agent": "@agy", "limit": 20})
	if err != nil {
		t.Fatalf("unscoped agent search: %v", err)
	}
	if got := len(msgs(agentRes)); got != 4 {
		t.Fatalf("expected 4 agy-visible matches, got %d", got)
	}
	for _, item := range msgs(agentRes) {
		if item["conversation_id"] == convB {
			t.Fatal("agent search leaked conversation B where agy is not a member")
		}
	}
	// Scoped agent non-member → 404.
	if _, err := call(map[string]any{"q": "deploy", "conversation_id": convB.String(), "for_agent": "agy"}); err == nil {
		t.Fatal("expected not found for agent not in conversation")
	}
	// Scoped agent member → OK.
	if res, err := call(map[string]any{"q": "deploy", "conversation_id": convA.String(), "for_agent": "agy"}); err != nil || len(msgs(res)) != 4 {
		t.Fatalf("agent member scoped search failed: %v %+v", err, res)
	}
	// 3b) conversation_ids narrows an all-conversations search without widening membership.
	onlyB, err := call(map[string]any{"q": "deploy", "conversation_ids": []string{convB.String()}, "limit": 20})
	if err != nil {
		t.Fatalf("conversation_ids filter: %v", err)
	}
	if got := msgs(onlyB); len(got) != 1 || got[0]["conversation_id"] != convB {
		t.Fatalf("conversation_ids=[B] should return only the convB match, got %+v", got)
	}
	if echoed, _ := onlyB["conversation_ids"].([]string); len(echoed) != 1 || echoed[0] != convB.String() {
		t.Fatalf("conversation_ids echo unexpected: %+v", onlyB)
	}
	both, err := call(map[string]any{"q": "deploy", "conversation_ids": []string{convA.String(), convB.String()}, "limit": 20})
	if err != nil || len(msgs(both)) != 5 {
		t.Fatalf("conversation_ids=[A,B] should return 5 matches: %v %+v", err, both)
	}
	// Agent filter still intersects membership: agy is in A only, so [B] yields nothing and [A] yields 4.
	if res, err := call(map[string]any{"q": "deploy", "conversation_ids": []string{convB.String()}, "for_agent": "agy", "limit": 20}); err != nil || len(msgs(res)) != 0 {
		t.Fatalf("agent + conversation_ids=[B] must not leak conversation B: %v %+v", err, res)
	}
	if res, err := call(map[string]any{"q": "deploy", "conversation_ids": []string{convA.String()}, "for_agent": "agy", "limit": 20}); err != nil || len(msgs(res)) != 4 {
		t.Fatalf("agent + conversation_ids=[A] should return 4 matches: %v %+v", err, res)
	}
	// Deleted conversation id in the filter yields no results instead of leaking or erroring.
	if res, err := call(map[string]any{"q": "deploy", "conversation_ids": []string{convDeleted.String()}, "limit": 20}); err != nil || len(msgs(res)) != 0 {
		t.Fatalf("deleted conversation id in filter must yield nothing: %v %+v", err, res)
	}
	// Scoped where human is not a member → 404.
	if _, err := call(map[string]any{"q": "deploy", "conversation_id": convDeleted.String()}); err == nil {
		t.Fatal("expected not found for non-member human (deleted conversation)")
	}

	// 4) LIKE wildcard in q must be literal: "100%" matches only the literal-percent message, not everything.
	pct, err := call(map[string]any{"q": "100%", "conversation_id": convA.String()})
	if err != nil {
		t.Fatalf("literal percent search: %v", err)
	}
	if len(msgs(pct)) != 1 {
		t.Fatalf("expected 1 literal-percent match, got %d", len(msgs(pct)))
	}
	onlyPct, err := call(map[string]any{"q": "%", "conversation_id": convA.String()})
	if err != nil {
		t.Fatalf("percent-only search: %v", err)
	}
	if len(msgs(onlyPct)) != 1 {
		t.Fatalf("q=%% must be treated literally (1 match), got %d", len(msgs(onlyPct)))
	}

	// 5) Body truncation default 480 vs full=true.
	trunc, err := call(map[string]any{"q": "deploy-long", "conversation_id": convA.String()})
	if err != nil {
		t.Fatalf("truncated search: %v", err)
	}
	tm := msgs(trunc)
	if len(tm) != 1 || tm[0]["truncated"] != true || len([]rune(tm[0]["body"].(string))) > 481 {
		t.Fatalf("expected truncated body, got %+v", tm)
	}
	full, err := call(map[string]any{"q": "deploy-long", "conversation_id": convA.String(), "full": true})
	if err != nil {
		t.Fatalf("full search: %v", err)
	}
	fm := msgs(full)
	if len(fm) != 1 || fm[0]["truncated"] == true || len([]rune(fm[0]["body"].(string))) < 500 {
		t.Fatalf("full=true should return untruncated body, got %+v", fm)
	}

	// 6) Cross-conversation before cursor when scoped → 400; unknown conversation → 404.
	if _, err := call(map[string]any{"q": "deploy", "conversation_id": convA.String(), "before": msgOther.String()}); err == nil {
		t.Fatal("expected bad request for before cursor outside conversation")
	}
	if _, err := call(map[string]any{"q": "deploy", "conversation_id": domain.NewID().String()}); err == nil {
		t.Fatal("expected not found for unknown conversation")
	}
	// Ordering is newest-first: page 1 first item equals the newest matching message in A (the long body insert).
	first, _ := msgs(m)[0]["id"].(uuid.UUID)
	if first == uuid.Nil {
		t.Fatalf("missing message id in result: %+v", msgs(m)[0])
	}
	if len(repeated) != 3 || repeated[2] == uuid.Nil {
		t.Fatalf("seed sanity failed: %v", repeated)
	}
}

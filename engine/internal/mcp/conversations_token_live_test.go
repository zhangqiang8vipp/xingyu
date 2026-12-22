package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/config"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/domain"
)

// TestConversationReadTokenSavingsLive measures what an agent actually receives from
// conversation_read(for_agent) versus an unfiltered room read in a busy multi-agent
// group. Enable with XINGYU_LIVE_DB_TEST=1 against a real PostgreSQL.
func TestConversationReadTokenSavingsLive(t *testing.T) {
	if os.Getenv("XINGYU_LIVE_DB_TEST") != "1" {
		t.Skip("set XINGYU_LIVE_DB_TEST=1 to run live token savings measurement")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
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

	tenantID, userID, convID := domain.NewID(), domain.NewID(), domain.NewID()
	suffix := domain.RandomHex(5)
	if _, err := adminPool.Exec(ctx, `INSERT INTO tenants (id, slug, name, tenant_type) VALUES ($1, $2, $3, 'personal')`, tenantID, "tokens-"+suffix, "Token Savings Test"); err != nil {
		t.Fatalf("insert tenant: %v", err)
	}
	if _, err := adminPool.Exec(ctx, `INSERT INTO principals (id, principal_type, handle, display_name, email) VALUES ($1, 'user', $2, $3, $4)`, userID, "tokens-"+suffix, "Token Tester", "tokens-"+suffix+"@xingyu.local"); err != nil {
		t.Fatalf("insert principal: %v", err)
	}
	defer func() {
		_ = adminPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
			for _, tbl := range []string{"agent_room_read_state", "agent_room_messages", "agent_conversation_members", "agent_conversations"} {
				_, _ = tx.Exec(ctx, "DELETE FROM "+tbl+" WHERE tenant_id = $1", tenantID)
			}
			return nil
		})
		_, _ = adminPool.Exec(ctx, `DELETE FROM principals WHERE id = $1`, userID)
		_, _ = adminPool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenantID)
	}()

	room := convID.String()
	bodyOther := strings.Repeat("星屿协作进度同步：其他智能体的任务上下文。", 8) + " %d"
	bodyTarget := strings.Repeat("星屿定向任务：只发给 agy 的执行指令。", 8) + " %d"
	bodyBroadcast := strings.Repeat("星屿广播通知：所有智能体都需要知道的事项。", 8) + " %d"
	if err := adminPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO agent_conversations (id, tenant_id, kind, room, title, created_by) VALUES ($1,$2,'group',$3,'Token Savings',$4)`, convID, tenantID, room, userID); err != nil {
			return err
		}
		members := []string{"agy", "codex", "grok", "claude", "gemini", "dsh", "hermes", "opencode", "openclaw", "doubao-app"}
		for _, m := range members {
			if _, err := tx.Exec(ctx, `INSERT INTO agent_conversation_members (tenant_id, conversation_id, member_type, member_id, role) VALUES ($1,$2,'agent',$3,'member')`, tenantID, convID, m); err != nil {
				return err
			}
		}
		insert := func(from, to, body string) error {
			var toAgent string
			toAgents := []string{}
			if to != "" {
				toAgent = to
				toAgents = []string{to}
			}
			_, err := tx.Exec(ctx, `
				INSERT INTO agent_room_messages (tenant_id, room, conversation_id, from_agent, to_agent, to_agents, kind, status, body, actor_id)
				VALUES ($1,$2,$3,$4,$5,$6,'chat','open',$7,$8)
			`, tenantID, room, convID, from, toAgent, toAgents, body, userID)
			return err
		}
		// 100 messages between other agents, 8 directed to agy, 4 broadcasts = 112 total.
		for i := 0; i < 100; i++ {
			other := []string{"codex", "grok", "claude", "gemini", "dsh", "hermes", "opencode", "openclaw", "doubao-app"}[i%9]
			if err := insert("human", other, fmt.Sprintf(bodyOther, i)); err != nil {
				return err
			}
		}
		for i := 0; i < 8; i++ {
			if err := insert("human", "agy", fmt.Sprintf(bodyTarget, i)); err != nil {
				return err
			}
		}
		for i := 0; i < 4; i++ {
			if err := insert("human", "", fmt.Sprintf(bodyBroadcast, i)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("seed conversation: %v", err)
	}

	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	srv.SetDB(appPool)
	pc := &domain.PrincipalContext{TenantID: tenantID, ActorID: userID, ActorType: "user", Scopes: map[string]bool{"*": true}}
	read := func(forAgent string) []map[string]any {
		raw, _ := json.Marshal(map[string]any{"conversation_id": convID.String(), "for_agent": forAgent, "limit": 50})
		res, err := srv.handleConversationRead(ctx, pc, raw)
		if err != nil {
			t.Fatalf("conversation_read for_agent=%q: %v", forAgent, err)
		}
		m, ok := res.(map[string]any)
		if !ok {
			t.Fatalf("unexpected response type %T", res)
		}
		msgs, _ := m["messages"].([]map[string]any)
		return msgs
	}
	summarize := func(msgs []map[string]any) (runes int, tokens int) {
		for _, m := range msgs {
			body, _ := m["body"].(string)
			runes += len([]rune(body))
			tokens += estimateTokens(body)
		}
		return runes, tokens
	}

	all := read("")
	agy := read("agy")
	if len(all) != 50 {
		t.Fatalf("unfiltered read returned %d messages, want 50", len(all))
	}
	if len(agy) != 12 {
		t.Fatalf("agy read returned %d messages, want 12 (8 direct + 4 broadcast)", len(agy))
	}
	for _, m := range agy {
		toAgent, _ := m["to_agent"].(string)
		if toAgent != "" && strings.ToLower(toAgent) != "agy" {
			t.Fatalf("agy read leaked message addressed to %q", toAgent)
		}
	}
	allRunes, allTokens := summarize(all)
	agyRunes, agyTokens := summarize(agy)
	if agyRunes >= allRunes || agyTokens >= allTokens {
		t.Fatalf("expected filtered read to be smaller: all=(%d runes,%d tok) agy=(%d runes,%d tok)", allRunes, allTokens, agyRunes, agyTokens)
	}
	msgCut := 100 * (len(all) - len(agy)) / len(all)
	tokenCut := 100 * (allTokens - agyTokens) / allTokens
	t.Logf("full room read (limit=50): %d messages, %d runes, ~%d tokens", len(all), allRunes, allTokens)
	t.Logf("conversation_read(for_agent=agy): %d messages, %d runes, ~%d tokens", len(agy), agyRunes, agyTokens)
	t.Logf("savings: messages -%d%%, body tokens ~%d%%", msgCut, tokenCut)
}

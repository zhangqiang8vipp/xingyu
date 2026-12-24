package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/components"
	"github.com/xingyu/engine/internal/config"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
	"github.com/xingyu/engine/internal/security"
	"github.com/xingyu/engine/internal/space"
)

func liveJSON(t *testing.T, srv *httptest.Server, method, path, token string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req, err := http.NewRequest(method, srv.URL+path, &buf)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestConversationLoopLive(t *testing.T) {
	if os.Getenv("XINGYU_LIVE_DB_TEST") != "1" {
		t.Skip("set XINGYU_LIVE_DB_TEST=1 to run live conversation integration test")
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
	authSvc := auth.NewService(appPool, adminPool)

	tenantID := domain.NewID()
	otherTenantID := domain.NewID()
	userID := domain.NewID()
	otherUserID := domain.NewID()
	colleagueID := domain.NewID()
	suffix := domain.RandomHex(5)
	email := "conv-" + suffix + "@xingyu.local"
	if _, err := adminPool.Exec(ctx, `INSERT INTO tenants (id, slug, name, tenant_type) VALUES ($1, $2, $3, 'personal')`, tenantID, "conv-"+suffix, "Conv Test"); err != nil {
		t.Fatalf("insert tenant: %v", err)
	}
	if _, err := adminPool.Exec(ctx, `INSERT INTO tenants (id, slug, name, tenant_type) VALUES ($1, $2, $3, 'personal')`, otherTenantID, "conv-other-"+suffix, "Conv Other"); err != nil {
		t.Fatalf("insert other tenant: %v", err)
	}
	if _, err := adminPool.Exec(ctx, `INSERT INTO principals (id, principal_type, handle, display_name, email) VALUES ($1, 'user', $2, $3, $4)`, userID, "conv-"+suffix, "Conv Tester", email); err != nil {
		t.Fatalf("insert principal: %v", err)
	}
	if _, err := adminPool.Exec(ctx, `INSERT INTO principals (id, principal_type, handle, display_name, email) VALUES ($1, 'user', $2, $3, $4)`, otherUserID, "conv-other-"+suffix, "Other", "other-"+email); err != nil {
		t.Fatalf("insert other principal: %v", err)
	}
	if _, err := adminPool.Exec(ctx, `INSERT INTO principals (id, principal_type, handle, display_name, email) VALUES ($1, 'user', $2, $3, $4)`, colleagueID, "colleague-"+suffix, "Colleague", "colleague-"+email); err != nil {
		t.Fatalf("insert colleague principal: %v", err)
	}
	defer func() {
		for _, tid := range []uuid.UUID{tenantID, otherTenantID} {
			_ = adminPool.WithTenantTx(ctx, tid, func(tx pgx.Tx) error {
				for _, tbl := range []string{"principal_credentials", "agent_room_read_state", "agent_room_messages", "agent_conversation_members", "agent_conversations", "agent_relay_nodes", "agent_profiles"} {
					_, _ = tx.Exec(ctx, "DELETE FROM "+tbl+" WHERE tenant_id = $1", tid)
				}
				return nil
			})
		}
		_, _ = adminPool.Exec(ctx, `DELETE FROM principals WHERE id = ANY($1)`, []uuid.UUID{userID, otherUserID, colleagueID})
		_, _ = adminPool.Exec(ctx, `DELETE FROM tenants WHERE id = ANY($1)`, []uuid.UUID{tenantID, otherTenantID})
	}()

	pc := &domain.PrincipalContext{TenantID: tenantID, ActorID: userID, ActorType: "user"}
	_ = pc
	_ = authSvc
	wsID := domain.NewID()
	digestSpaceID := domain.NewID()
	if err := adminPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO workspaces (id, tenant_id, workspace_type, slug, name, owner_principal_id) VALUES ($1,$2,'personal','ws-test','Test WS',$3)`, wsID, tenantID, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO spaces (id, tenant_id, workspace_id, slug, name, description) VALUES ($1,$2,$3,'digest-space','会话沉淀','digest target')`, digestSpaceID, tenantID, wsID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO space_closure (tenant_id, ancestor_id, descendant_id, depth) VALUES ($1,$2,$2,0)`, tenantID, digestSpaceID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO acl_grants (id, tenant_id, subject_type, subject_id, resource_type, resource_id, role, effect, grant_source) VALUES ($1,$2,'user',$3,'space',$4,'editor','allow','direct')`, domain.NewID(), tenantID, userID, digestSpaceID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO acl_grants (id, tenant_id, subject_type, subject_id, resource_type, resource_id, role, effect, grant_source) VALUES ($1,$2,'user',$3,'workspace',$4,'owner','allow','direct')`, domain.NewID(), tenantID, userID, wsID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO agent_relay_nodes (tenant_id, node_id, agents, rooms, status, last_seen_at) VALUES ($1, 'test-pc', ARRAY['agy','codex'], ARRAY['xingyu'], 'online', NOW())`, tenantID)
		if err != nil {
			return err
		}
		profiles := []struct {
			handle, display, owner, visibility string
		}{
			{"my-pub", "My Public Agent", userID.String(), "workspace"},
			{"my-priv", "My Private Agent", userID.String(), "private"},
			{"org-pub", "Org Public Agent", colleagueID.String(), "workspace"},
			{"org-priv", "Org Private Agent", colleagueID.String(), "private"},
			{"org-shared", "Org Shared Agent", "", "workspace"},
		}
		for _, p := range profiles {
			if _, err := tx.Exec(ctx, `INSERT INTO agent_profiles (tenant_id, handle, display_name, owner_principal_id, visibility) VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5)`, tenantID, p.handle, p.display, p.owner, p.visibility); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("insert relay node and profiles: %v", err)
	}

	catalog, err := components.LoadCoreCatalog()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	spaceSvc := space.NewService(appPool, authSvc, 8)
	docSvc := doc.NewService(appPool, authSvc, catalog)
	sseHub := events.NewSSEHub()
	router := NewRouter(Services{AppPool: appPool, AdminPool: adminPool, Auth: authSvc, Space: spaceSvc, Doc: docSvc, SSE: sseHub})
	srv := httptest.NewServer(router)
	defer srv.Close()

	token := issueTestPAT(t, ctx, authSvc, tenantID, userID, "main")
	_, adminToken, err := authSvc.CreatePAT(ctx, &domain.PrincipalContext{TenantID: tenantID, ActorID: userID, ActorType: "user"}, "admin", []string{"admin"}, []string{"reader", "writer"}, nil, 1)
	if err != nil {
		t.Fatalf("create admin pat: %v", err)
	}
	otherToken := issueTestPAT(t, ctx, authSvc, otherTenantID, otherUserID, "other")
	colleagueToken := issueTestPAT(t, ctx, authSvc, tenantID, colleagueID, "colleague")

	// 1. Agents: the roster includes the caller's own agents plus organization-wide agents
	// owned by other members and shared relay agents, while hiding other members' private agents.
	code, body := liveJSON(t, srv, "GET", "/api/v1/agents", token, nil)
	if code != 200 {
		t.Fatalf("GET agents = %d %v", code, body)
	}
	agentsByHandle := map[string]map[string]any{}
	if data, ok := body["data"].([]any); ok {
		for _, raw := range data {
			if m, ok := raw.(map[string]any); ok {
				if h, ok := m["handle"].(string); ok {
					agentsByHandle[strings.ToLower(h)] = m
				}
			}
		}
	}
	if agy := agentsByHandle["agy"]; agy == nil || agy["online"] != true || agy["scope"] != "org" {
		t.Fatalf("expected online org relay agent agy, got %v", agy)
	}
	if mine := agentsByHandle["my-pub"]; mine == nil || mine["scope"] != "mine" || mine["owner_principal_id"] != userID.String() {
		t.Fatalf("expected caller-owned agent my-pub with scope=mine, got %v", mine)
	}
	if minePriv := agentsByHandle["my-priv"]; minePriv == nil || minePriv["scope"] != "mine" {
		t.Fatalf("expected caller's own private agent my-priv, got %v", minePriv)
	}
	if org := agentsByHandle["org-pub"]; org == nil || org["scope"] != "org" || org["owner_name"] != "Colleague" {
		t.Fatalf("expected colleague's workspace agent org-pub with owner name, got %v", org)
	}
	if shared := agentsByHandle["org-shared"]; shared == nil || shared["scope"] != "org" {
		t.Fatalf("expected org shared agent org-shared, got %v", shared)
	}
	if _, leaked := agentsByHandle["org-priv"]; leaked {
		t.Fatalf("colleague private agent must not be listed: %v", agentsByHandle["org-priv"])
	}
	counts, _ := body["counts"].(map[string]any)
	if counts["mine"] != float64(2) || counts["org"] != float64(4) {
		t.Fatalf("expected counts mine=2 org=4, got %v", counts)
	}

	code, mineBody := liveJSON(t, srv, "GET", "/api/v1/agents?scope=mine", token, nil)
	if code != 200 || mineBody["total"] != float64(2) {
		t.Fatalf("GET agents?scope=mine = %d %v", code, mineBody)
	}
	for _, raw := range mineBody["data"].([]any) {
		if m := raw.(map[string]any); m["scope"] != "mine" {
			t.Fatalf("scope=mine returned non-mine agent: %v", m)
		}
	}
	code, orgBody := liveJSON(t, srv, "GET", "/api/v1/agents?scope=org", token, nil)
	if code != 200 || orgBody["total"] != float64(4) {
		t.Fatalf("GET agents?scope=org = %d %v", code, orgBody)
	}
	for _, raw := range orgBody["data"].([]any) {
		if m := raw.(map[string]any); m["scope"] != "org" {
			t.Fatalf("scope=org returned non-org agent: %v", m)
		}
	}
	if code, _ := liveJSON(t, srv, "GET", "/api/v1/agents?scope=bogus", token, nil); code != 400 {
		t.Fatalf("invalid scope status = %d, want 400", code)
	}
	if code, otherBody := liveJSON(t, srv, "GET", "/api/v1/agents", otherToken, nil); code != 200 || otherBody["total"] != float64(0) {
		t.Fatalf("other tenant must not see this tenant's agents: %d %v", code, otherBody)
	}

	// 1b. Agent profile management: register/update/disable with ownership enforcement.
	code, body = liveJSON(t, srv, "POST", "/api/v1/agents", token, map[string]any{
		"handle": "@DesignBot", "display_name": "设计助手", "runtime_kind": "remote", "visibility": "workspace",
		"capabilities": map[string]any{"model": "claude"},
	})
	if code != 201 {
		t.Fatalf("create agent profile = %d %v", code, body)
	}
	createdProfile, _ := body["data"].(map[string]any)
	if createdProfile["handle"] != "designbot" || createdProfile["scope"] != "mine" || createdProfile["owner_principal_id"] != userID.String() {
		t.Fatalf("unexpected created agent profile: %v", createdProfile)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/agents", token, map[string]any{"handle": "DesignBot", "display_name": "Dup"}); code != 409 {
		t.Fatalf("duplicate agent handle status = %d, want 409", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/agents", token, map[string]any{"handle": "bad handle", "display_name": "Bad"}); code != 400 {
		t.Fatalf("invalid handle status = %d, want 400", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/agents", token, map[string]any{"handle": "badkind", "runtime_kind": "magic"}); code != 400 {
		t.Fatalf("invalid runtime_kind status = %d, want 400", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/agents", token, map[string]any{"handle": "badvis", "visibility": "public"}); code != 400 {
		t.Fatalf("invalid visibility status = %d, want 400", code)
	}

	// A colleague sees the workspace-visible profile as an org agent but cannot edit it.
	code, colleagueAgents := liveJSON(t, srv, "GET", "/api/v1/agents", colleagueToken, nil)
	if code != 200 {
		t.Fatalf("colleague GET agents = %d %v", code, colleagueAgents)
	}
	colleagueSeen := map[string]map[string]any{}
	for _, raw := range colleagueAgents["data"].([]any) {
		m := raw.(map[string]any)
		colleagueSeen[strings.ToLower(m["handle"].(string))] = m
	}
	if db := colleagueSeen["designbot"]; db == nil || db["scope"] != "org" || db["owner_name"] != "Conv Tester" {
		t.Fatalf("colleague should see designbot as org agent owned by Conv Tester, got %v", db)
	}
	if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/agents/designbot", colleagueToken, map[string]any{"display_name": "Hijack"}); code != 403 {
		t.Fatalf("colleague editing another owner's profile status = %d, want 403", code)
	}

	// Owner updates visibility to private and removes org visibility.
	code, body = liveJSON(t, srv, "PATCH", "/api/v1/agents/designbot", token, map[string]any{"display_name": "设计助手 v2", "visibility": "private"})
	if code != 200 {
		t.Fatalf("patch agent profile = %d %v", code, body)
	}
	if patched := body["data"].(map[string]any); patched["display_name"] != "设计助手 v2" || patched["visibility"] != "private" {
		t.Fatalf("unexpected patched profile: %v", patched)
	}
	code, colleagueAfter := liveJSON(t, srv, "GET", "/api/v1/agents", colleagueToken, nil)
	if code != 200 {
		t.Fatalf("colleague GET agents after private = %d %v", code, colleagueAfter)
	}
	for _, raw := range colleagueAfter["data"].([]any) {
		if m := raw.(map[string]any); strings.EqualFold(m["handle"].(string), "designbot") {
			t.Fatalf("private profile must be hidden from colleague: %v", m)
		}
	}
	if code, _ := liveJSON(t, srv, "DELETE", "/api/v1/agents/designbot", colleagueToken, nil); code != 403 {
		t.Fatalf("colleague disabling another owner's profile status = %d, want 403", code)
	}
	if code, _ := liveJSON(t, srv, "DELETE", "/api/v1/agents/designbot", token, nil); code != 200 {
		t.Fatalf("owner disable profile status = %d, want 200", code)
	}
	code, afterDisable := liveJSON(t, srv, "GET", "/api/v1/agents?scope=mine", token, nil)
	if code != 200 {
		t.Fatalf("GET agents after disable = %d %v", code, afterDisable)
	}
	for _, raw := range afterDisable["data"].([]any) {
		if m := raw.(map[string]any); strings.EqualFold(m["handle"].(string), "designbot") {
			t.Fatalf("disabled profile must not be listed: %v", m)
		}
	}

	// 2. Create group conversation.
	code, body = liveJSON(t, srv, "POST", "/api/v1/conversations", token, map[string]any{
		"kind": "group",
		"members": []map[string]string{
			{"type": "agent", "id": "agy"},
			{"type": "agent", "id": "codex"},
		},
	})
	if code != 201 || body["created"] != true {
		t.Fatalf("create group = %d %v", code, body)
	}
	groupID, _ := body["id"].(string)
	groupRoom, _ := body["room"].(string)
	if groupID == "" || groupRoom != groupID {
		t.Fatalf("group conversation room must equal its id, got id=%q room=%q", groupID, groupRoom)
	}

	// 3. DM creation is idempotent.
	dmReq := map[string]any{"kind": "dm", "members": []map[string]string{{"type": "agent", "id": "agy"}}}
	code, dm1 := liveJSON(t, srv, "POST", "/api/v1/conversations", token, dmReq)
	if code != 201 {
		t.Fatalf("create dm = %d %v", code, dm1)
	}
	code, dm2 := liveJSON(t, srv, "POST", "/api/v1/conversations", token, dmReq)
	if code != 200 || dm2["id"] != dm1["id"] || dm2["created"] != false {
		t.Fatalf("second dm create = %d %v (first %v)", code, dm2, dm1["id"])
	}

	// 4. @mention routes only to mentioned agent.
	sseCh, unsubSSE := sseHub.Subscribe(tenantID)
	defer unsubSSE()
	code, msg := liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages", token, map[string]any{"body": "@agy 检查构建"})
	if code != 201 {
		t.Fatalf("post mention message = %d %v", code, msg)
	}
	select {
	case raw := <-sseCh:
		var ev map[string]any
		if err := json.Unmarshal(raw, &ev); err != nil || ev["event"] != "conversation.message" {
			t.Fatalf("unexpected SSE event: %s (err=%v)", string(raw), err)
		}
		evData, _ := ev["data"].(map[string]any)
		if evData["conversation_id"] != groupID || evData["message_id"] != msg["id"] {
			t.Fatalf("SSE event payload mismatch: %v", evData)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected conversation.message SSE event after posting")
	}
	md, _ := msg["data"].(map[string]any)
	if md["sender_id"] != userID.String() {
		t.Fatalf("sender_id = %v, want %v", md["sender_id"], userID)
	}
	if md["kind"] != "chat" {
		t.Fatalf("expected default kind chat, got %v", md["kind"])
	}
	if got := stringSlice(md["to_agents"]); len(got) != 1 || got[0] != "agy" {
		t.Fatalf("mention routing to_agents = %v", md["to_agents"])
	}
	if got := stringSlice(md["mentions"]); len(got) != 1 || got[0] != "agy" {
		t.Fatalf("mentions = %v", md["mentions"])
	}
	firstMsgID, _ := msg["id"].(string)

	// 5. Group chatter with no mention is broadcast.
	code, msg = liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages", token, map[string]any{"body": "大家同步一下"})
	if code != 201 {
		t.Fatalf("post broadcast = %d %v", code, msg)
	}
	md, _ = msg["data"].(map[string]any)
	if len(stringSlice(md["to_agents"])) != 0 || md["broadcast"] != true {
		t.Fatalf("expected broadcast, got %v", md)
	}

	// 6. Explicit multi-recipient.
	code, msg = liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages", token, map[string]any{"body": "交给 codex", "to_agents": []string{"@codex"}, "kind": "dispatch"})
	if code != 201 {
		t.Fatalf("post directed = %d %v", code, msg)
	}
	md, _ = msg["data"].(map[string]any)
	if got := stringSlice(md["to_agents"]); len(got) != 1 || got[0] != "codex" {
		t.Fatalf("explicit to_agents = %v", md["to_agents"])
	}
	lastMsgID, _ := msg["id"].(string)

	// 6b. Task card lifecycle: claim → complete → retry, with conflict guards.
	code, task := liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages/"+lastMsgID+"/claim", token, nil)
	if code != 200 || task["status"] != "claimed" {
		t.Fatalf("claim task = %d %v", code, task)
	}
	code, _ = liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages/"+lastMsgID+"/claim", token, nil)
	if code != 409 {
		t.Fatalf("double claim should be 409, got %d", code)
	}
	code, task = liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages/"+lastMsgID+"/complete", token, nil)
	if code != 200 || task["status"] != "done" {
		t.Fatalf("complete task = %d %v", code, task)
	}
	code, _ = liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages/"+lastMsgID+"/retry", token, nil)
	if code != 200 {
		t.Fatalf("retry task = %d", code)
	}
	code, _ = liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages/"+lastMsgID+"/retry", token, nil)
	if code != 409 {
		t.Fatalf("retry open task should be 409, got %d", code)
	}
	code, _ = liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages/"+firstMsgID+"/claim", token, nil)
	if code != 400 {
		t.Fatalf("claim chat message should be 400, got %d", code)
	}

	// 7. Timeline pagination: newest first, before cursor reaches older page.
	code, page1 := liveJSON(t, srv, "GET", "/api/v1/conversations/"+groupID+"/messages?limit=2", token, nil)
	if code != 200 || page1["has_more"] != true {
		t.Fatalf("messages page1 = %d %v", code, page1)
	}
	items := page1["data"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["id"] != lastMsgID {
		t.Fatalf("page1 order unexpected: %v", items)
	}
	cursor, _ := page1["next_cursor"].(string)
	code, page2 := liveJSON(t, srv, "GET", "/api/v1/conversations/"+groupID+"/messages?limit=2&before="+cursor, token, nil)
	if code != 200 {
		t.Fatalf("messages page2 = %d %v", code, page2)
	}
	items2 := page2["data"].([]any)
	if len(items2) != 1 || items2[0].(map[string]any)["id"] != firstMsgID || page2["has_more"] != false {
		t.Fatalf("page2 unexpected: %v", page2)
	}
	if int(page2["unread"].(float64)) != 3 {
		t.Fatalf("expected unread=3 before mark read, got %v", page2["unread"])
	}

	// 7b. Message search: in-conversation, wildcard escaping, global scope and tenant isolation.
	code, sr := liveJSON(t, srv, "GET", "/api/v1/conversations/"+groupID+"/messages/search?q="+url.QueryEscape("构建"), token, nil)
	if code != 200 {
		t.Fatalf("conversation search = %d %v", code, sr)
	}
	if hits, _ := sr["data"].([]any); len(hits) != 1 || hits[0].(map[string]any)["id"] != firstMsgID {
		t.Fatalf("conversation search hits unexpected: %v", sr)
	}
	code, sr = liveJSON(t, srv, "GET", "/api/v1/conversations/"+groupID+"/messages/search?q="+url.QueryEscape("%"), token, nil)
	if code != 200 || len(sr["data"].([]any)) != 0 {
		t.Fatalf("wildcard should be escaped: %d %v", code, sr)
	}
	code, gsr := liveJSON(t, srv, "GET", "/api/v1/conversations/messages/search?q=codex", token, nil)
	if code != 200 {
		t.Fatalf("global search = %d %v", code, gsr)
	}
	ghits, _ := gsr["data"].([]any)
	if len(ghits) != 1 || ghits[0].(map[string]any)["conversation_id"] != groupID {
		t.Fatalf("global search hits unexpected: %v", gsr)
	}
	// Global search narrowed by conversation_ids: matching id keeps the hit, another id excludes it.
	code, gsr = liveJSON(t, srv, "GET", "/api/v1/conversations/messages/search?q=codex&conversation_ids="+groupID, token, nil)
	if code != 200 || len(gsr["data"].([]any)) != 1 {
		t.Fatalf("global search conversation_ids match = %d %v", code, gsr)
	}
	if echoed, _ := gsr["conversation_ids"].([]any); len(echoed) != 1 || echoed[0] != groupID {
		t.Fatalf("global search conversation_ids echo unexpected: %v", gsr)
	}
	code, gsr = liveJSON(t, srv, "GET", "/api/v1/conversations/messages/search?q=codex&conversation_ids="+uuid.NewString(), token, nil)
	if code != 200 || len(gsr["data"].([]any)) != 0 {
		t.Fatalf("global search conversation_ids mismatch must exclude hit: %d %v", code, gsr)
	}
	if code, _ = liveJSON(t, srv, "GET", "/api/v1/conversations/messages/search?q=codex&conversation_ids=nope", token, nil); code != 400 {
		t.Fatalf("global search invalid conversation_ids = %d, want 400", code)
	}
	code, gsr = liveJSON(t, srv, "GET", "/api/v1/conversations/messages/search?q="+url.QueryEscape("构建"), otherToken, nil)
	if code != 200 || len(gsr["data"].([]any)) != 0 {
		t.Fatalf("global search must be tenant-isolated: %d %v", code, gsr)
	}

	// 8. Mark read clears unread.
	code, rd := liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/read", token, map[string]any{"message_id": lastMsgID})
	if code != 200 || rd["ok"] != true {
		t.Fatalf("mark read = %d %v", code, rd)
	}
	code, page3 := liveJSON(t, srv, "GET", "/api/v1/conversations/"+groupID+"/messages?limit=5", token, nil)
	if code != 200 || int(page3["unread"].(float64)) != 0 {
		t.Fatalf("unread after mark read = %v", page3["unread"])
	}

	// 9. Conversation list pagination (2 conversations: group + dm).
	code, l1 := liveJSON(t, srv, "GET", "/api/v1/conversations?limit=1", token, nil)
	if code != 200 || l1["has_more"] != true {
		t.Fatalf("list page1 = %d %v", code, l1)
	}
	next, _ := l1["next_cursor"].(string)
	code, l2 := liveJSON(t, srv, "GET", "/api/v1/conversations?limit=1&cursor="+next, token, nil)
	if code != 200 || len(l2["data"].([]any)) != 1 || l2["has_more"] != false {
		t.Fatalf("list page2 = %d %v", code, l2)
	}

	// 10. Members add/remove.
	code, add := liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/members", token, map[string]any{"member_type": "agent", "member_id": "grok"})
	if code != 200 || int(add["added"].(float64)) != 1 {
		t.Fatalf("add member = %d %v", code, add)
	}
	code, conv := liveJSON(t, srv, "GET", "/api/v1/conversations/"+groupID, token, nil)
	cd, _ := conv["data"].(map[string]any)
	if code != 200 || len(cd["members"].([]any)) != 4 {
		t.Fatalf("conversation after add = %d %v", code, conv)
	}
	code, rm := liveJSON(t, srv, "DELETE", "/api/v1/conversations/"+groupID+"/members/grok", token, nil)
	if code != 200 || rm["ok"] != true {
		t.Fatalf("remove member = %d %v", code, rm)
	}
	code, conv = liveJSON(t, srv, "GET", "/api/v1/conversations/"+groupID, token, nil)
	cd, _ = conv["data"].(map[string]any)
	if len(cd["members"].([]any)) != 3 {
		t.Fatalf("conversation after remove = %v", conv)
	}

	// 10b. V4 knowledge flywheel: digest conversation into a searchable, redacted doc.
	spaceID := digestSpaceID.String()
	// include a fake secret to verify digest auto-redaction
	code, _ = liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages", token, map[string]any{"body": "key=sk-proj-abcdefghijklmnopqrstuvwxyz1234567890 leaked"})
	if code != 200 && code != 201 {
		t.Fatalf("post secret msg = %d", code)
	}
	code, dg := liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/digest", token, map[string]any{"space_id": spaceID})
	if code != 201 {
		t.Fatalf("digest = %d %v", code, dg)
	}
	docID, _ := dg["document_id"].(string)
	if docID == "" || dg["redacted"] != true {
		t.Fatalf("digest missing doc or redaction: %v", dg)
	}
	code, docResp := liveJSON(t, srv, "GET", "/api/v1/documents/"+docID, token, nil)
	mdText, _ := docResp["content_markdown"].(string)
	if code != 200 || !strings.Contains(mdText, "对话时间线") || strings.Contains(mdText, "sk-proj-abcdefghijklmnopqrstuvwxyz1234567890") {
		t.Fatalf("digest doc not persisted/redacted: code=%d doc=%v", code, docResp)
	}
	// 10c. Per-conversation auto_digest switch: milestone messages auto-distill.
	code, ad := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+groupID, token, map[string]any{"auto_digest": true})
	if code != 200 {
		t.Fatalf("enable auto_digest = %d %v", code, ad)
	}
	if d, _ := ad["data"].(map[string]any); d == nil || d["auto_digest"] != true {
		t.Fatalf("auto_digest patch response mismatch: %v", ad)
	}
	code, conv = liveJSON(t, srv, "GET", "/api/v1/conversations/"+groupID, token, nil)
	if cd, _ := conv["data"].(map[string]any); code != 200 || cd == nil || cd["auto_digest"] != true {
		t.Fatalf("auto_digest GET mismatch: %d %v", code, conv)
	}
	code, autoMsg := liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages", token, map[string]any{"kind": "result", "body": "auto digest milestone"})
	autoDoc, _ := autoMsg["digest"].(map[string]any)
	if code != 201 || autoDoc == nil || autoDoc["document_id"] == "" {
		t.Fatalf("auto digest on result failed: %d %v", code, autoMsg)
	}
	code, off := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+groupID, token, map[string]any{"auto_digest": false})
	if code != 200 {
		t.Fatalf("disable auto_digest = %d %v", code, off)
	}
	code, manualMsg := liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages", token, map[string]any{"kind": "decision", "body": "no auto digest when off"})
	if code != 201 || manualMsg["digest"] != nil {
		t.Fatalf("auto digest should be off: %d %v", code, manualMsg)
	}
	code, _ = liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+groupID, token, map[string]any{})
	if code != 400 {
		t.Fatalf("empty patch should be 400, got %d", code)
	}
	// 10d. Message citations: references and sources round-trip through metadata.
	code, cited := liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages", token, map[string]any{
		"body":       "cites design doc",
		"references": []string{"doc-1", " doc-1 ", "https://example.com/spec"},
		"sources":    []string{"vault/design.md#L10"},
	})
	if code != 201 {
		t.Fatalf("post cited msg = %d %v", code, cited)
	}
	citedMsg, _ := cited["data"].(map[string]any)
	refs, _ := citedMsg["references"].([]any)
	srcs, _ := citedMsg["sources"].([]any)
	if len(refs) != 2 || len(srcs) != 1 {
		t.Fatalf("citation metadata not normalized/returned: %v", cited)
	}
	code, citedPage := liveJSON(t, srv, "GET", "/api/v1/conversations/"+groupID+"/messages?limit=1", token, nil)
	pageMsgs, _ := citedPage["data"].([]any)
	if code != 200 || len(pageMsgs) != 1 {
		t.Fatalf("cited page = %d %v", code, citedPage)
	}
	lastCited, _ := pageMsgs[0].(map[string]any)
	if lastCited["body"] != "cites design doc" || len(lastCited["sources"].([]any)) != 1 {
		t.Fatalf("cited message not persisted: %v", lastCited)
	}
	tooMany := make([]string, 21)
	for i := range tooMany {
		tooMany[i] = "doc-" + strconv.Itoa(i)
	}
	code, _ = liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages", token, map[string]any{
		"body": "too many refs", "references": tooMany,
	})
	if code != 400 {
		t.Fatalf("over-limit references = %d, want 400", code)
	}
	// 10e. Feature-flag overrides: env snapshot < tenant override < user override.
	code, _ = liveJSON(t, srv, "PUT", "/api/v1/features/"+FeatureConvSearch, token, map[string]any{"enabled": false})
	if code != 403 {
		t.Fatalf("non-admin feature override = %d, want 403", code)
	}
	code, _ = liveJSON(t, srv, "PUT", "/api/v1/features/"+FeatureConvSearch, adminToken, map[string]any{"enabled": false, "subject_type": "tenant"})
	if code != 200 {
		t.Fatalf("tenant override = %d", code)
	}
	code, flags := liveJSON(t, srv, "GET", "/api/v1/features", token, nil)
	if fd, _ := flags["data"].(map[string]any); code != 200 || fd == nil || fd[FeatureConvSearch] != false {
		t.Fatalf("tenant override not effective: %d %v", code, flags)
	}
	code, _ = liveJSON(t, srv, "GET", "/api/v1/conversations/"+groupID+"/messages/search?q=x", token, nil)
	if code != 404 {
		t.Fatalf("disabled search should be 404, got %d", code)
	}
	code, _ = liveJSON(t, srv, "PUT", "/api/v1/features/"+FeatureConvSearch, adminToken, map[string]any{"enabled": true, "subject_type": "user", "subject_id": userID.String()})
	if code != 200 {
		t.Fatalf("user override = %d", code)
	}
	code, flags = liveJSON(t, srv, "GET", "/api/v1/features", token, nil)
	if fd, _ := flags["data"].(map[string]any); code != 200 || fd == nil || fd[FeatureConvSearch] != true {
		t.Fatalf("user override should beat tenant: %d %v", code, flags)
	}
	code, _ = liveJSON(t, srv, "DELETE", "/api/v1/features/"+FeatureConvSearch+"?subject_type=user&subject_id="+userID.String(), adminToken, nil)
	if code != 200 {
		t.Fatalf("delete user override = %d", code)
	}
	code, flags = liveJSON(t, srv, "GET", "/api/v1/features", token, nil)
	if fd, _ := flags["data"].(map[string]any); code != 200 || fd == nil || fd[FeatureConvSearch] != false {
		t.Fatalf("fallback to tenant override failed: %d %v", code, flags)
	}
	code, _ = liveJSON(t, srv, "DELETE", "/api/v1/features/"+FeatureConvSearch, adminToken, nil)
	if code != 200 {
		t.Fatalf("delete tenant override = %d", code)
	}
	code, flags = liveJSON(t, srv, "GET", "/api/v1/features", token, nil)
	if fd, _ := flags["data"].(map[string]any); code != 200 || fd == nil || fd[FeatureConvSearch] != true {
		t.Fatalf("delete should restore snapshot: %d %v", code, flags)
	}
	// 11. Cross-tenant isolation: other user gets 404.
	code, _ = liveJSON(t, srv, "GET", "/api/v1/conversations/"+groupID, otherToken, nil)
	if code != 404 {
		t.Fatalf("cross-tenant GET should be 404, got %d", code)
	}
	code, _ = liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages", otherToken, map[string]any{"body": "intrusion"})
	if code != 404 {
		t.Fatalf("cross-tenant POST should be 404, got %d", code)
	}
	code, _ = liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages/"+lastMsgID+"/claim", otherToken, nil)
	if code != 404 {
		t.Fatalf("cross-tenant task claim should be 404, got %d", code)
	}

	// 11b. Rename conversation (title validation, cross-tenant isolation).
	code, renamed := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+groupID, token, map[string]any{"title": "  重命名验收群  "})
	if code != 200 {
		t.Fatalf("rename should succeed, got %d", code)
	}
	if d, _ := renamed["data"].(map[string]any); d == nil || d["title"] != "重命名验收群" {
		t.Fatalf("rename response mismatch: %v", renamed)
	}
	code, _ = liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+groupID, token, map[string]any{"title": "   "})
	if code != 400 {
		t.Fatalf("empty title should be 400, got %d", code)
	}
	code, _ = liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+groupID, token, map[string]any{"title": strings.Repeat("长", 81)})
	if code != 400 {
		t.Fatalf("long title should be 400, got %d", code)
	}
	code, _ = liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+groupID, otherToken, map[string]any{"title": "intrusion"})
	if code != 404 {
		t.Fatalf("cross-tenant rename should be 404, got %d", code)
	}
	// Announcement shares the PATCH endpoint and metadata; clearing uses an empty string.
	code, announced := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+groupID, token, map[string]any{"announcement": "  群公告：周五发版  "})
	if code != 200 {
		t.Fatalf("set announcement = %d %v", code, announced)
	}
	if d, _ := announced["data"].(map[string]any); d == nil || d["announcement"] != "群公告：周五发版" {
		t.Fatalf("announcement patch response mismatch: %v", announced)
	}
	code, conv = liveJSON(t, srv, "GET", "/api/v1/conversations/"+groupID, token, nil)
	if cd, _ := conv["data"].(map[string]any); code != 200 || cd == nil || cd["announcement"] != "群公告：周五发版" {
		t.Fatalf("announcement GET mismatch: %d %v", code, conv)
	}
	code, _ = liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+groupID, token, map[string]any{"announcement": strings.Repeat("长", 1001)})
	if code != 400 {
		t.Fatalf("long announcement should be 400, got %d", code)
	}
	code, cleared := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+groupID, token, map[string]any{"announcement": ""})
	if code != 200 {
		t.Fatalf("clear announcement = %d %v", code, cleared)
	}
	if d, _ := cleared["data"].(map[string]any); d == nil || d["announcement"] != "" {
		t.Fatalf("clear announcement response mismatch: %v", cleared)
	}
	// Per-conversation default model: set/trim/validate/clear via PATCH; messages inherit it
	// unless the message carries its own explicit model.
	code, modeled := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+groupID, token, map[string]any{"model": "  claude-opus-4.5  "})
	if code != 200 {
		t.Fatalf("set model = %d %v", code, modeled)
	}
	if d, _ := modeled["data"].(map[string]any); d == nil || d["model"] != "claude-opus-4.5" {
		t.Fatalf("model patch response mismatch: %v", modeled)
	}
	code, conv = liveJSON(t, srv, "GET", "/api/v1/conversations/"+groupID, token, nil)
	if cd, _ := conv["data"].(map[string]any); code != 200 || cd == nil || cd["model"] != "claude-opus-4.5" {
		t.Fatalf("model GET mismatch: %d %v", code, conv)
	}
	for _, badModel := range []string{"has space", strings.Repeat("m", 65), "modèle-中文"} {
		code, _ = liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+groupID, token, map[string]any{"model": badModel})
		if code != 400 {
			t.Fatalf("invalid model %q should be 400, got %d", badModel, code)
		}
	}
	code, inherited := liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages", token, map[string]any{"body": "继承会话默认模型"})
	if code != 201 {
		t.Fatalf("post message inheriting conversation model = %d %v", code, inherited)
	}
	if d, _ := inherited["data"].(map[string]any); d == nil || d["model"] != "claude-opus-4.5" {
		t.Fatalf("inherited message model mismatch: %v", inherited)
	}
	code, overriddenModel := liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages", token, map[string]any{"body": "显式覆盖模型", "model": " gpt-5.2-codex "})
	if code != 201 {
		t.Fatalf("post message with explicit model = %d %v", code, overriddenModel)
	}
	if d, _ := overriddenModel["data"].(map[string]any); d == nil || d["model"] != "gpt-5.2-codex" {
		t.Fatalf("explicit message model mismatch: %v", overriddenModel)
	}
	code, clearedModel := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+groupID, token, map[string]any{"model": ""})
	if code != 200 {
		t.Fatalf("clear model = %d %v", code, clearedModel)
	}
	if d, _ := clearedModel["data"].(map[string]any); d == nil || d["model"] != "" {
		t.Fatalf("clear model response mismatch: %v", clearedModel)
	}
	code, conv = liveJSON(t, srv, "GET", "/api/v1/conversations/"+groupID, token, nil)
	if cd, _ := conv["data"].(map[string]any); code != 200 || cd == nil {
		t.Fatalf("model cleared GET = %d %v", code, conv)
	} else if _, still := cd["model"]; still {
		t.Fatalf("cleared model should be omitted from GET: %v", conv)
	}
	code, plainModelMsg := liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages", token, map[string]any{"body": "无默认模型时消息不带模型"})
	if code != 201 {
		t.Fatalf("post message after model clear = %d %v", code, plainModelMsg)
	}
	if d, _ := plainModelMsg["data"].(map[string]any); d != nil {
		if v, has := d["model"]; has {
			t.Fatalf("message without explicit model should not carry one after clearing: %v", v)
		}
	}
	// Group profile: description and avatar_url stored in metadata, trimmed, validated and clearable.
	code, profiled := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+groupID, token, map[string]any{"description": "  周五发版前冻结需求  ", "avatar_url": "  https://example.com/group.png  "})
	if code != 200 {
		t.Fatalf("set group profile = %d %v", code, profiled)
	}
	if d, _ := profiled["data"].(map[string]any); d == nil || d["description"] != "周五发版前冻结需求" || d["avatar_url"] != "https://example.com/group.png" {
		t.Fatalf("group profile patch response mismatch: %v", profiled)
	}
	code, conv = liveJSON(t, srv, "GET", "/api/v1/conversations/"+groupID, token, nil)
	if cd, _ := conv["data"].(map[string]any); code != 200 || cd == nil || cd["description"] != "周五发版前冻结需求" || cd["avatar_url"] != "https://example.com/group.png" {
		t.Fatalf("group profile GET mismatch: %d %v", code, conv)
	}
	for _, bad := range []map[string]any{
		{"avatar_url": "ftp://example.com/a.png"},
		{"avatar_url": "javascript:alert(1)"},
		{"avatar_url": "not a url"},
		{"description": strings.Repeat("长", 501)},
		{"avatar_url": "https://example.com/" + strings.Repeat("a", 500)},
	} {
		if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+groupID, token, bad); code != 400 {
			t.Fatalf("invalid group profile %v should be 400, got %d", bad, code)
		}
	}
	if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+dm1["id"].(string), token, map[string]any{"description": "dm desc"}); code != 400 {
		t.Fatalf("dm description should be 400, got %d", code)
	}
	if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+dm1["id"].(string), token, map[string]any{"avatar_url": "https://example.com/a.png"}); code != 400 {
		t.Fatalf("dm avatar_url should be 400, got %d", code)
	}
	code, profCleared := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+groupID, token, map[string]any{"description": "", "avatar_url": ""})
	if code != 200 {
		t.Fatalf("clear group profile = %d %v", code, profCleared)
	}
	if d, _ := profCleared["data"].(map[string]any); d == nil || d["description"] != "" || d["avatar_url"] != "" {
		t.Fatalf("clear group profile response mismatch: %v", profCleared)
	}
	code, conv = liveJSON(t, srv, "GET", "/api/v1/conversations/"+groupID, token, nil)
	if cd, _ := conv["data"].(map[string]any); code != 200 || cd == nil || cd["description"] != nil || cd["avatar_url"] != nil {
		t.Fatalf("cleared group profile should be omitted from GET: %d %v", code, conv)
	}

	// 12. Post rate limit returns 429 once budget is exhausted.
	router.convPostLimiter = security.NewRateLimiter(2)
	for i := 0; i < 2; i++ {
		code, _ = liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages", token, map[string]any{"body": "rate-limit probe"})
		if code != 201 {
			t.Fatalf("rate-limit probe %d should succeed, got %d", i, code)
		}
	}
	code, _ = liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages", token, map[string]any{"body": "rate-limit exceeded"})
	if code != 429 {
		t.Fatalf("rate-limit exceeded should return 429, got %d", code)
	}
	router.convPostLimiter = security.NewRateLimiter(120)

	// 12. Persisted routing columns.
	if err := adminPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var toAgent string
		var toAgents []string
		var mentions []string
		if err := tx.QueryRow(ctx, `SELECT to_agent, to_agents, mentions FROM agent_room_messages WHERE id = $1`, firstMsgID).Scan(&toAgent, &toAgents, &mentions); err != nil {
			return err
		}
		if toAgent != "agy" || len(toAgents) != 1 || toAgents[0] != "agy" || len(mentions) != 1 {
			t.Fatalf("persisted routing mismatch to_agent=%q to_agents=%v mentions=%v", toAgent, toAgents, mentions)
		}
		var cnt int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM agent_room_messages WHERE room = $1 AND conversation_id = $2`, groupRoom, groupID).Scan(&cnt); err != nil {
			return err
		}
		if cnt != 12 {
			// 9 setup messages + 3 per-conversation model messages posted above.
			t.Fatalf("expected 12 conversation messages, got %d", cnt)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 12b. Message retraction: sender retracts own human message; owner retracts others; outsiders rejected.
	code, rg := liveJSON(t, srv, "POST", "/api/v1/conversations", token, map[string]any{
		"kind":    "group",
		"title":   "撤回验收群",
		"members": []map[string]string{{"type": "agent", "id": "agy"}},
	})
	if code != 201 {
		t.Fatalf("create retract group = %d %v", code, rg)
	}
	retractGroupID, _ := rg["id"].(string)
	code, _ = liveJSON(t, srv, "POST", "/api/v1/conversations/"+retractGroupID+"/members", token, map[string]any{"member_type": "human", "member_id": colleagueID.String()})
	if code != 200 {
		t.Fatalf("add colleague to retract group = %d", code)
	}
	code, colMsg := liveJSON(t, srv, "POST", "/api/v1/conversations/"+retractGroupID+"/messages", colleagueToken, map[string]any{"body": "colleague self retract"})
	if code != 201 {
		t.Fatalf("colleague post = %d %v", code, colMsg)
	}
	colMsgID, _ := colMsg["id"].(string)
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+retractGroupID+"/messages/"+colMsgID+"/retract", token, map[string]any{"reason": "owner retract"}); code != 200 {
		t.Fatalf("owner retract colleague message = %d", code)
	}
	code, ownMsg := liveJSON(t, srv, "POST", "/api/v1/conversations/"+retractGroupID+"/messages", token, map[string]any{"body": "owner message"})
	if code != 201 {
		t.Fatalf("owner post = %d %v", code, ownMsg)
	}
	ownMsgID, _ := ownMsg["id"].(string)
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+retractGroupID+"/messages/"+ownMsgID+"/retract", colleagueToken, nil); code != 403 {
		t.Fatalf("colleague retracting owner message = %d, want 403", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+retractGroupID+"/messages/"+ownMsgID+"/retract", token, nil); code != 200 {
		t.Fatalf("owner retract own message = %d", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+retractGroupID+"/messages/"+ownMsgID+"/retract", token, nil); code != 200 {
		t.Fatalf("repeat retract should be idempotent, got %d", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+retractGroupID+"/messages/"+uuid.NewString()+"/retract", token, nil); code != 404 {
		t.Fatalf("retract missing message = %d, want 404", code)
	}
	code, retractPage := liveJSON(t, srv, "GET", "/api/v1/conversations/"+retractGroupID+"/messages?limit=10", token, nil)
	if code != 200 {
		t.Fatalf("list retract messages = %d", code)
	}
	retractMsgs, _ := retractPage["data"].([]any)
	if len(retractMsgs) != 2 {
		t.Fatalf("expected two tombstone messages, got %d", len(retractMsgs))
	}
	for _, raw := range retractMsgs {
		if m, _ := raw.(map[string]any); m == nil || m["retracted"] != true {
			t.Fatalf("message should be marked retracted: %v", raw)
		}
	}
	code, retractSearch := liveJSON(t, srv, "GET", "/api/v1/conversations/"+retractGroupID+"/messages/search?q="+url.QueryEscape("retract"), token, nil)
	if code != 200 || len(retractSearch["data"].([]any)) != 0 {
		t.Fatalf("retracted messages must not appear in search: %d %v", code, retractSearch)
	}
	// 12b2. Message editing: only the sender edits; retracted messages 409; flags stamped; search sees the new body.
	code, editMsg := liveJSON(t, srv, "POST", "/api/v1/conversations/"+retractGroupID+"/messages", colleagueToken, map[string]any{"body": "edit draft original"})
	if code != 201 {
		t.Fatalf("post edit target = %d %v", code, editMsg)
	}
	editMsgID, _ := editMsg["id"].(string)
	editPath := "/api/v1/conversations/" + retractGroupID + "/messages/" + editMsgID
	if code, _ := liveJSON(t, srv, "PATCH", editPath, token, map[string]any{"body": "hijack"}); code != 403 {
		t.Fatalf("non-sender edit = %d, want 403", code)
	}
	code, edited := liveJSON(t, srv, "PATCH", editPath, colleagueToken, map[string]any{"body": "  edit final text  "})
	if code != 200 || edited["edited"] != true {
		t.Fatalf("sender edit = %d %v", code, edited)
	}
	if editedMsg, _ := edited["data"].(map[string]any); editedMsg == nil || editedMsg["body"] != "edit final text" || editedMsg["edit_count"] != float64(1) || editedMsg["edited_at"] == "" {
		t.Fatalf("edited message payload = %v", edited["data"])
	}
	if code, same := liveJSON(t, srv, "PATCH", editPath, colleagueToken, map[string]any{"body": "edit final text"}); code != 200 || same["edited"] != false {
		t.Fatalf("no-op edit = %d %v", code, same)
	} else if m, _ := same["data"].(map[string]any); m == nil || m["edit_count"] != float64(1) {
		t.Fatalf("no-op edit bumped count: %v", same["data"])
	}
	if code, _ := liveJSON(t, srv, "PATCH", editPath, colleagueToken, map[string]any{"body": strings.Repeat("x", 64001)}); code != 400 {
		t.Fatalf("too long edit = %d, want 400", code)
	}
	if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+retractGroupID+"/messages/"+uuid.NewString(), colleagueToken, map[string]any{"body": "x"}); code != 404 {
		t.Fatalf("missing message edit = %d, want 404", code)
	}
	if code, page := liveJSON(t, srv, "GET", "/api/v1/conversations/"+retractGroupID+"/messages?limit=10", token, nil); code != 200 {
		t.Fatalf("list after edit = %d", code)
	} else {
		found := false
		for _, raw := range page["data"].([]any) {
			if m, _ := raw.(map[string]any); m != nil && m["id"] == editMsgID && m["body"] == "edit final text" && m["edit_count"] == float64(1) && m["edited_at"] != "" {
				found = true
			}
		}
		if !found {
			t.Fatalf("edited message missing in list: %v", page["data"])
		}
	}
	if code, oldSearch := liveJSON(t, srv, "GET", "/api/v1/conversations/"+retractGroupID+"/messages/search?q="+url.QueryEscape("edit draft original"), colleagueToken, nil); code != 200 || len(oldSearch["data"].([]any)) != 0 {
		t.Fatalf("old body must not match search: %d %v", code, oldSearch)
	}
	if code, newSearch := liveJSON(t, srv, "GET", "/api/v1/conversations/"+retractGroupID+"/messages/search?q="+url.QueryEscape("edit final text"), colleagueToken, nil); code != 200 || len(newSearch["data"].([]any)) != 1 {
		t.Fatalf("new body must match search: %d %v", code, newSearch)
	}
	if code, _ := liveJSON(t, srv, "POST", editPath+"/retract", colleagueToken, nil); code != 200 {
		t.Fatalf("retract edited message = %d", code)
	}
	if code, _ := liveJSON(t, srv, "PATCH", editPath, colleagueToken, map[string]any{"body": "too late"}); code != 409 {
		t.Fatalf("edit retracted message = %d, want 409", code)
	}
	code, _ = liveJSON(t, srv, "DELETE", "/api/v1/conversations/"+retractGroupID, token, nil)
	if code != 200 {
		t.Fatalf("cleanup retract group = %d", code)
	}

	// 12c. Group roles & permission matrix: owner grants admin, admin is scoped, readonly is muted.
	code, roleGroup := liveJSON(t, srv, "POST", "/api/v1/conversations", token, map[string]any{
		"kind":    "group",
		"title":   "角色验收群",
		"members": []map[string]string{{"type": "agent", "id": "agy"}},
	})
	if code != 201 {
		t.Fatalf("create role group = %d %v", code, roleGroup)
	}
	roleGroupID, _ := roleGroup["id"].(string)
	memberPath := "/api/v1/conversations/" + roleGroupID + "/members/" + colleagueID.String()
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/members", token, map[string]any{"member_type": "human", "member_id": colleagueID.String()}); code != 200 {
		t.Fatalf("add colleague to role group = %d", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/members", token, map[string]any{"member_type": "human", "member_id": colleagueID.String()}); code != 200 {
		t.Fatalf("add colleague to role group = %d", code)
	}
	// 12b. Human directory: tenant members can be found by name/email for the add-member picker.
	if code, dir := liveJSON(t, srv, "GET", "/api/v1/directory/humans?q=Colleague", token, nil); code != 200 {
		t.Fatalf("human directory = %d %v", code, dir)
	} else if items, _ := dir["data"].([]any); len(items) == 0 {
		t.Fatalf("human directory missing colleague: %v", dir)
	} else {
		found := false
		for _, raw := range items {
			if m, ok := raw.(map[string]any); ok && m["id"] == colleagueID.String() {
				found = true
			}
		}
		if !found {
			t.Fatalf("human directory did not return colleague: %v", dir)
		}
	}
	if code, dir := liveJSON(t, srv, "GET", "/api/v1/directory/humans?q=colleague-"+suffix+"@xingyu.local", otherToken, nil); code != 200 {
		t.Fatalf("other tenant directory = %d %v", code, dir)
	} else if total, _ := dir["total"].(float64); total != 0 {
		t.Fatalf("human directory leaked other tenant users: %v", dir)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/members", token, map[string]any{"member_type": "human", "member_id": uuid.NewString()}); code != 404 {
		t.Fatalf("add unknown human = %d, want 404", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/members", colleagueToken, map[string]any{"member_type": "human", "member_id": uuid.NewString()}); code != 403 {
		t.Fatalf("member adding member = %d, want 403", code)
	}
	if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+roleGroupID, colleagueToken, map[string]any{"title": "hack"}); code != 403 {
		t.Fatalf("member renaming group = %d, want 403", code)
	}
	if code, _ := liveJSON(t, srv, "DELETE", "/api/v1/conversations/"+roleGroupID+"/members/"+userID.String()+"?type=human", colleagueToken, nil); code != 403 && code != 400 {
		t.Fatalf("member removing owner = %d, want 400/403", code)
	}
	// Owner promotes colleague to admin.
	if code, roleResp := liveJSON(t, srv, "PATCH", memberPath+"?type=human", token, map[string]any{"role": "admin"}); code != 200 {
		t.Fatalf("owner promote admin = %d %v", code, roleResp)
	}
	// Admin cannot change the owner's role and cannot grant owner.
	if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+roleGroupID+"/members/"+userID.String()+"?type=human", colleagueToken, map[string]any{"role": "member"}); code != 403 {
		t.Fatalf("admin changing owner role = %d, want 403", code)
	}
	if code, _ := liveJSON(t, srv, "PATCH", memberPath+"?type=human", token, map[string]any{"role": "owner"}); code != 400 {
		t.Fatalf("granting owner role = %d, want 400", code)
	}
	if code, _ := liveJSON(t, srv, "PATCH", memberPath+"?type=human", token, map[string]any{"role": "superuser"}); code != 400 {
		t.Fatalf("invalid role = %d, want 400", code)
	}
	if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+roleGroupID+"/members/"+uuid.NewString()+"?type=human", token, map[string]any{"role": "member"}); code != 404 {
		t.Fatalf("missing member role change = %d, want 404", code)
	}
	// Owner demotes admin to member; admin rights are revoked immediately.
	if code, _ := liveJSON(t, srv, "PATCH", memberPath+"?type=human", token, map[string]any{"role": "member"}); code != 200 {
		t.Fatalf("owner demote admin = %d", code)
	}
	if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+roleGroupID+"/members/"+userID.String()+"?type=human", colleagueToken, map[string]any{"role": "readonly"}); code != 403 {
		t.Fatalf("demoted member changing owner role = %d, want 403", code)
	}
	// Readonly cannot post; restoring member re-enables posting.
	if code, _ := liveJSON(t, srv, "PATCH", memberPath+"?type=human", token, map[string]any{"role": "readonly"}); code != 200 {
		t.Fatalf("set readonly = %d", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", colleagueToken, map[string]any{"body": "readonly should fail"}); code != 403 {
		t.Fatalf("readonly post = %d, want 403", code)
	}
	if code, _ := liveJSON(t, srv, "PATCH", memberPath+"?type=human", token, map[string]any{"role": "member"}); code != 200 {
		t.Fatalf("restore member = %d", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", colleagueToken, map[string]any{"body": "member post ok"}); code != 201 {
		t.Fatalf("member post after restore = %d, want 201", code)
	}
	// Group mute: owner can mute indefinitely or until a deadline; muted members cannot post; unmute restores.
	if code, muteResp := liveJSON(t, srv, "PATCH", memberPath+"?type=human", token, map[string]any{"muted": true}); code != 200 {
		t.Fatalf("owner mute = %d %v", code, muteResp)
	} else if m, _ := muteResp["member"].(map[string]any); m == nil || m["muted"] != true {
		t.Fatalf("mute response missing muted flag: %v", muteResp)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", colleagueToken, map[string]any{"body": "muted should fail"}); code != 403 {
		t.Fatalf("muted post = %d, want 403", code)
	}
	if code, _ := liveJSON(t, srv, "PATCH", memberPath+"?type=human", colleagueToken, map[string]any{"muted": true}); code != 400 {
		t.Fatalf("self mute = %d, want 400/403", code)
	}
	if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+roleGroupID+"/members/"+userID.String()+"?type=human", token, map[string]any{"muted": true}); code != 400 {
		t.Fatalf("mute self = %d, want 400", code)
	}
	if code, _ := liveJSON(t, srv, "PATCH", memberPath+"?type=human", token, map[string]any{"muted_until": "2000-01-01T00:00:00Z"}); code != 400 {
		t.Fatalf("past muted_until = %d, want 400", code)
	}
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	if code, untilResp := liveJSON(t, srv, "PATCH", memberPath+"?type=human", token, map[string]any{"muted_until": future}); code != 200 {
		t.Fatalf("timed mute = %d %v", code, untilResp)
	} else if m, _ := untilResp["member"].(map[string]any); m == nil || m["muted_until"] != future {
		t.Fatalf("timed mute response missing muted_until: %v", untilResp)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", colleagueToken, map[string]any{"body": "timed mute should fail"}); code != 403 {
		t.Fatalf("timed-muted post = %d, want 403", code)
	}
	if code, unmute := liveJSON(t, srv, "PATCH", memberPath+"?type=human", token, map[string]any{"muted": false}); code != 200 {
		t.Fatalf("owner unmute = %d %v", code, unmute)
	} else if m, _ := unmute["member"].(map[string]any); m == nil || m["muted"] != false {
		t.Fatalf("unmute response still muted: %v", unmute)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", colleagueToken, map[string]any{"body": "unmuted post ok"}); code != 201 {
		t.Fatalf("post after unmute = %d, want 201", code)
	}
	// @all / @全体成员: only owner/admin may broadcast-mention; expands to all active agents.
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", colleagueToken, map[string]any{"body": "@all standup"}); code != 403 {
		t.Fatalf("member @all post = %d, want 403", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", colleagueToken, map[string]any{"body": "explicit all", "mentions": []string{"all"}}); code != 403 {
		t.Fatalf("member explicit all mention = %d, want 403", code)
	}
	if code, allResp := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", token, map[string]any{"body": "@全体成员 开会"}); code != 201 {
		t.Fatalf("owner @all post = %d %v", code, allResp)
	} else if data, _ := allResp["data"].(map[string]any); data == nil {
		t.Fatalf("@all response missing data: %v", allResp)
	} else {
		found := false
		for _, h := range stringSlice(data["mentions"]) {
			if strings.EqualFold(h, "agy") {
				found = true
			}
		}
		if !found {
			t.Fatalf("@all mentions should include agy, got %v", data["mentions"])
		}
	}
	if code, _ := liveJSON(t, srv, "PATCH", memberPath+"?type=human", token, map[string]any{"role": "admin"}); code != 200 {
		t.Fatalf("promote admin for @all = %d", code)
	}
	if code, adminAll := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", colleagueToken, map[string]any{"body": "@all admin notice"}); code != 201 {
		t.Fatalf("admin @all post = %d %v", code, adminAll)
	}
	if code, _ := liveJSON(t, srv, "PATCH", memberPath+"?type=human", token, map[string]any{"role": "member"}); code != 200 {
		t.Fatalf("demote admin after @all = %d", code)
	}
	// @me filter: a human member named via @handle or Chinese display name sees it; @all counts for everyone.
	if _, err := adminPool.Exec(ctx, `UPDATE principals SET display_name = $2 WHERE id = $1`, colleagueID, "同事小星"); err != nil {
		t.Fatalf("update colleague display name: %v", err)
	}
	if code, detail := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID, token, nil); code != 200 {
		t.Fatalf("get conversation members = %d %v", code, detail)
	} else if conv, _ := detail["data"].(map[string]any); conv != nil {
		members, _ := conv["members"].([]any)
		foundHandle := false
		for _, raw := range members {
			m, _ := raw.(map[string]any)
			if m["member_id"] == colleagueID.String() {
				foundHandle = m["handle"] == "colleague-"+suffix && m["display_name"] == "同事小星"
			}
		}
		if !foundHandle {
			t.Fatalf("colleague handle/display_name missing from member payload: %v", conv)
		}
	}
	pingBody := "ping-colleague " + suffix
	code, pingResp := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", token, map[string]any{"body": "@colleague-" + suffix + " " + pingBody})
	if code != 201 {
		t.Fatalf("human @mention post = %d %v", code, pingResp)
	}
	pingData, _ := pingResp["data"].(map[string]any)
	pingID, _ := pingData["id"].(string)
	if pingID == "" {
		t.Fatalf("human @mention response missing id: %v", pingResp)
	}
	displayBody := "display-ping " + suffix
	code, displayPingResp := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", token, map[string]any{"body": "@同事小星 " + displayBody})
	if code != 201 {
		t.Fatalf("Chinese display-name @mention post = %d %v", code, displayPingResp)
	}
	displayPingData, _ := displayPingResp["data"].(map[string]any)
	displayPingID, _ := displayPingData["id"].(string)
	if displayPingID == "" {
		t.Fatalf("display-name mention response missing id: %v", displayPingResp)
	}
	if code, _ := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID+"/messages?mention=all", token, nil); code != 400 {
		t.Fatalf("invalid mention filter = %d, want 400", code)
	}
	if code, colPage := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID+"/messages?limit=100&mention=me", colleagueToken, nil); code != 200 {
		t.Fatalf("colleague mention=me = %d %v", code, colPage)
	} else {
		foundPing, foundDisplayPing, foundAll, leaked := false, false, false, false
		for _, raw := range colPage["data"].([]any) {
			m := raw.(map[string]any)
			id, _ := m["id"].(string)
			body, _ := m["body"].(string)
			if id == pingID || strings.Contains(body, pingBody) {
				foundPing = true
			}
			if id == displayPingID || strings.Contains(body, displayBody) {
				foundDisplayPing = true
			}
			if strings.Contains(body, "admin notice") || strings.Contains(body, "开会") {
				foundAll = true
			}
			if strings.Contains(body, "unmuted post ok") {
				leaked = true
			}
		}
		if !foundPing || !foundDisplayPing || !foundAll || leaked {
			t.Fatalf("colleague mention=me unexpected: ping=%v displayPing=%v all=%v leaked=%v page=%v", foundPing, foundDisplayPing, foundAll, leaked, colPage)
		}
	}
	if code, ownerPage := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID+"/messages?limit=100&mention=me", token, nil); code != 200 {
		t.Fatalf("owner mention=me = %d %v", code, ownerPage)
	} else {
		for _, raw := range ownerPage["data"].([]any) {
			m := raw.(map[string]any)
			if id, _ := m["id"].(string); id == pingID || id == displayPingID {
				t.Fatalf("owner mention=me leaked colleague mention: %v", m)
			}
		}
	}
	// Group-wide mute: owner/admin can mute everyone except themselves; regular members are blocked until unmuted.
	if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+roleGroupID, colleagueToken, map[string]any{"muted_all": true}); code != 403 {
		t.Fatalf("member muting all = %d, want 403", code)
	}
	if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+roleGroupID, token, map[string]any{"muted_all_until": "2000-01-01T00:00:00Z"}); code != 400 {
		t.Fatalf("past muted_all_until = %d, want 400", code)
	}
	if code, ga := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+roleGroupID, token, map[string]any{"muted_all": true}); code != 200 {
		t.Fatalf("owner mute all = %d %v", code, ga)
	} else if data, _ := ga["data"].(map[string]any); data == nil || data["muted_all"] != true {
		t.Fatalf("mute all response missing muted_all: %v", ga)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", colleagueToken, map[string]any{"body": "group muted should fail"}); code != 403 {
		t.Fatalf("member post under group mute = %d, want 403", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", token, map[string]any{"body": "owner can still talk"}); code != 201 {
		t.Fatalf("owner post under group mute = %d, want 201", code)
	}
	if code, gr := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID, token, nil); code != 200 {
		t.Fatalf("get role group under mute = %d", code)
	} else if data, _ := gr["data"].(map[string]any); data == nil || data["muted_all"] != true {
		t.Fatalf("expected muted_all true on read, got %v", gr["data"])
	}
	if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+roleGroupID, token, map[string]any{"muted_all": false}); code != 200 {
		t.Fatalf("owner unmute all = %d", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", colleagueToken, map[string]any{"body": "unmuted group post ok"}); code != 201 {
		t.Fatalf("member post after group unmute = %d, want 201", code)
	}
	// Slow mode: owner/admin configure seconds; regular members are throttled between messages.
	if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+roleGroupID, colleagueToken, map[string]any{"slow_mode_seconds": 5}); code != 403 {
		t.Fatalf("member setting slow mode = %d, want 403", code)
	}
	if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+roleGroupID, token, map[string]any{"slow_mode_seconds": 301}); code != 400 {
		t.Fatalf("slow mode out of range = %d, want 400", code)
	}
	if code, sm := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+roleGroupID, token, map[string]any{"slow_mode_seconds": 1}); code != 200 {
		t.Fatalf("owner set slow mode = %d %v", code, sm)
	} else if data, _ := sm["data"].(map[string]any); data == nil || data["slow_mode_seconds"] != float64(1) {
		t.Fatalf("slow mode response missing seconds: %v", sm)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", colleagueToken, map[string]any{"body": "too fast"}); code != 429 {
		t.Fatalf("member post within slow window = %d, want 429", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", token, map[string]any{"body": "owner ignores slow mode"}); code != 201 {
		t.Fatalf("owner post under slow mode = %d, want 201", code)
	}
	time.Sleep(1100 * time.Millisecond)
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", colleagueToken, map[string]any{"body": "after slow window"}); code != 201 {
		t.Fatalf("member post after slow window = %d, want 201", code)
	}
	if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+roleGroupID, token, map[string]any{"slow_mode_seconds": 0}); code != 200 {
		t.Fatalf("owner disable slow mode = %d", code)
	}
	// Pinned message: owner/admin pin or unpin; members cannot; retracted messages cannot be pinned.
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", colleagueToken, map[string]any{"body": "pin target"}); code != 201 {
		t.Fatalf("member post for pin = %d", code)
	}
	code, pinMsg := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", token, map[string]any{"body": "重要公告置顶候选"})
	if code != 201 {
		t.Fatalf("owner post for pin = %d", code)
	}
	pinMsgID, _ := pinMsg["data"].(map[string]any)["id"].(string)
	if pinMsgID == "" {
		t.Fatalf("pin target missing id: %v", pinMsg)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages/"+pinMsgID+"/pin", colleagueToken, nil); code != 403 {
		t.Fatalf("member pin = %d, want 403", code)
	}
	if code, pinResp := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages/"+pinMsgID+"/pin", token, nil); code != 200 {
		t.Fatalf("owner pin = %d %v", code, pinResp)
	} else if pinResp["pinned_message_id"] != pinMsgID {
		t.Fatalf("pin response id mismatch: %v", pinResp)
	}
	if code, convRead := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID, token, nil); code != 200 {
		t.Fatalf("get group after pin = %d", code)
	} else if data, _ := convRead["data"].(map[string]any); data == nil || data["pinned_message_id"] != pinMsgID || data["pinned_body"] != "重要公告置顶候选" {
		t.Fatalf("pinned fields not exposed: %v", convRead["data"])
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages/"+uuid.NewString()+"/pin", token, nil); code != 404 {
		t.Fatalf("pin missing message = %d, want 404", code)
	}
	if code, _ := liveJSON(t, srv, "DELETE", "/api/v1/conversations/"+roleGroupID+"/messages/"+uuid.NewString()+"/pin", token, nil); code != 404 {
		t.Fatalf("unpin non-pinned message = %d, want 404", code)
	}
	if code, _ := liveJSON(t, srv, "DELETE", "/api/v1/conversations/"+roleGroupID+"/messages/"+pinMsgID+"/pin", colleagueToken, nil); code != 403 {
		t.Fatalf("member unpin = %d, want 403", code)
	}
	if code, _ := liveJSON(t, srv, "DELETE", "/api/v1/conversations/"+roleGroupID+"/messages/"+pinMsgID+"/pin", token, nil); code != 200 {
		t.Fatalf("owner unpin = %d", code)
	}
	if code, convRead := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID, token, nil); code != 200 {
		t.Fatalf("get group after unpin = %d", code)
	} else if data, _ := convRead["data"].(map[string]any); data == nil || data["pinned_message_id"] != nil && data["pinned_message_id"] != "" {
		t.Fatalf("pinned_message_id should be cleared: %v", convRead["data"])
	}
	code, retractPinMsg := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", token, map[string]any{"body": "retract then pin"})
	if code != 201 {
		t.Fatalf("post retracted pin candidate = %d", code)
	}
	retractPinID, _ := retractPinMsg["data"].(map[string]any)["id"].(string)
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages/"+retractPinID+"/retract", token, nil); code != 200 {
		t.Fatalf("retract pin candidate = %d", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages/"+retractPinID+"/pin", token, nil); code != 400 {
		t.Fatalf("pin retracted message = %d, want 400", code)
	}
	// my_role is exposed on conversation reads.
	if code, convRead := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID, token, nil); code != 200 {
		t.Fatalf("get role group = %d", code)
	} else if data, _ := convRead["data"].(map[string]any); data == nil || data["my_role"] != "owner" {
		t.Fatalf("expected my_role owner, got %v", convRead["data"])
	}
	// Archive: only group, blocks posting for everyone until unarchived.
	if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+roleGroupID, token, map[string]any{"archived": true}); code != 200 {
		t.Fatalf("owner archive group = %d", code)
	}
	if code, convRead := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID, token, nil); code != 200 {
		t.Fatalf("get archived group = %d", code)
	} else if data, _ := convRead["data"].(map[string]any); data == nil || data["archived"] != true {
		t.Fatalf("expected archived=true, got %v", convRead["data"])
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", token, map[string]any{"body": "blocked while archived"}); code != 403 {
		t.Fatalf("owner post in archived group = %d, want 403", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", colleagueToken, map[string]any{"body": "blocked while archived"}); code != 403 {
		t.Fatalf("member post in archived group = %d, want 403", code)
	}
	if code, _ := liveJSON(t, srv, "PATCH", "/api/v1/conversations/"+roleGroupID, token, map[string]any{"archived": false}); code != 200 {
		t.Fatalf("owner unarchive group = %d", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/messages", token, map[string]any{"body": "back after unarchive"}); code != 201 {
		t.Fatalf("post after unarchive = %d, want 201", code)
	}
	// Leave + ownership transfer: owner must transfer first, then old owner becomes admin and can leave.
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/leave", token, nil); code != 400 {
		t.Fatalf("owner leave = %d, want 400", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/transfer-owner", colleagueToken, map[string]any{"member_id": userID.String()}); code != 403 {
		t.Fatalf("member transfer-owner = %d, want 403", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/transfer-owner", token, map[string]any{"member_id": userID.String()}); code != 400 {
		t.Fatalf("self transfer-owner = %d, want 400", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/transfer-owner", token, map[string]any{"member_id": uuid.NewString()}); code != 404 {
		t.Fatalf("transfer-owner missing member = %d, want 404", code)
	}
	if code, tr := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/transfer-owner", token, map[string]any{"member_id": colleagueID.String()}); code != 200 {
		t.Fatalf("owner transfer-owner = %d %v", code, tr)
	} else if tr["owner_id"] != colleagueID.String() || tr["previous_owner_id"] != userID.String() {
		t.Fatalf("transfer-owner response mismatch: %v", tr)
	}
	if code, convRead := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID, colleagueToken, nil); code != 200 {
		t.Fatalf("new owner get group = %d", code)
	} else if data, _ := convRead["data"].(map[string]any); data == nil || data["my_role"] != "owner" {
		t.Fatalf("expected new owner my_role=owner, got %v", convRead["data"])
	}
	if code, convRead := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID, token, nil); code != 200 {
		t.Fatalf("previous owner get group = %d", code)
	} else if data, _ := convRead["data"].(map[string]any); data == nil || data["my_role"] != "admin" {
		t.Fatalf("expected previous owner my_role=admin, got %v", convRead["data"])
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/leave", colleagueToken, nil); code != 400 {
		t.Fatalf("new owner leave = %d, want 400", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/leave", token, nil); code != 200 {
		t.Fatalf("admin leave group = %d", code)
	}
	if code, _ := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID, token, nil); code != 404 {
		t.Fatalf("left member get group = %d, want 404", code)
	}
	if code, _ := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID, colleagueToken, nil); code != 200 {
		t.Fatalf("remaining owner get group = %d, want 200", code)
	}

	// Invite links + join requests (owner colleague, non-member old owner token).
	if code, _ := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID+"/invites", colleagueToken, nil); code != 200 {
		t.Fatalf("owner list invites = %d, want 200", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/invites", token, map[string]any{}); code != 404 {
		t.Fatalf("non-member create invite = %d, want 404", code)
	}
	code, invResp := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/invites", colleagueToken, map[string]any{"max_uses": 1})
	if code != 201 {
		t.Fatalf("owner create invite = %d %v", code, invResp)
	}
	invObj, _ := invResp["invite"].(map[string]any)
	inviteToken, _ := invObj["token"].(string)
	inviteID, _ := invObj["id"].(string)
	if inviteToken == "" || inviteID == "" {
		t.Fatalf("missing invite token/id: %v", invResp)
	}
	if code, pv := liveJSON(t, srv, "GET", "/api/v1/conversation-invites/"+inviteToken, token, nil); code != 200 {
		t.Fatalf("preview invite = %d %v", code, pv)
	} else if data, _ := pv["data"].(map[string]any); data == nil || data["valid"] != true || data["already_member"] != false {
		t.Fatalf("unexpected invite preview: %v", pv)
	}
	if code, jr := liveJSON(t, srv, "POST", "/api/v1/conversation-invites/"+inviteToken+"/join", token, nil); code != 200 || jr["joined"] != true {
		t.Fatalf("join via invite = %d %v", code, jr)
	}
	if code, _ := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID, token, nil); code != 200 {
		t.Fatalf("joined member get group = %d, want 200", code)
	}
	if code, pv := liveJSON(t, srv, "GET", "/api/v1/conversation-invites/"+inviteToken, token, nil); code != 200 {
		t.Fatalf("preview exhausted invite = %d", code)
	} else if data, _ := pv["data"].(map[string]any); data == nil || data["valid"] != false || data["reason"] != "exhausted" {
		t.Fatalf("expected exhausted invite preview, got %v", pv)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/invites", token, map[string]any{}); code != 403 {
		t.Fatalf("member create invite = %d, want 403", code)
	}
	// Approval flow: member leaves, joins via approval invite, owner approves.
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/leave", token, nil); code != 200 {
		t.Fatalf("member leave before approval test = %d", code)
	}
	code, appInvResp := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/invites", colleagueToken, map[string]any{"requires_approval": true})
	if code != 201 {
		t.Fatalf("owner create approval invite = %d %v", code, appInvResp)
	}
	appObj, _ := appInvResp["invite"].(map[string]any)
	appToken, _ := appObj["token"].(string)
	if appToken == "" {
		t.Fatalf("missing approval invite token: %v", appInvResp)
	}
	reqID := ""
	if code, jr := liveJSON(t, srv, "POST", "/api/v1/conversation-invites/"+appToken+"/join", token, nil); code != 200 || jr["pending"] != true {
		t.Fatalf("join approval invite = %d %v", code, jr)
	} else if reqID, _ = jr["request_id"].(string); reqID == "" {
		t.Fatalf("missing request_id: %v", jr)
	}
	if code, _ := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID, token, nil); code != 404 {
		t.Fatalf("pending joiner get group = %d, want 404", code)
	}
	if code, lr := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID+"/join-requests", colleagueToken, nil); code != 200 {
		t.Fatalf("owner list join requests = %d %v", code, lr)
	} else if items, _ := lr["data"].([]any); len(items) == 0 {
		t.Fatalf("expected pending join request, got %v", lr)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/join-requests/"+reqID+"/approve", token, nil); code != 404 {
		t.Fatalf("pending user approve join request = %d, want 404", code)
	}
	if code, ar := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/join-requests/"+reqID+"/approve", colleagueToken, nil); code != 200 || ar["approved"] != true {
		t.Fatalf("owner approve join request = %d %v", code, ar)
	}
	if code, _ := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID, token, nil); code != 200 {
		t.Fatalf("approved member get group = %d, want 200", code)
	}
	// Revoke + rejected preview/join.
	code, revInvResp := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/invites", colleagueToken, map[string]any{})
	if code != 201 {
		t.Fatalf("owner create revoke invite = %d", code)
	}
	revObj, _ := revInvResp["invite"].(map[string]any)
	revToken, _ := revObj["token"].(string)
	revID, _ := revObj["id"].(string)
	if code, _ := liveJSON(t, srv, "DELETE", "/api/v1/conversations/"+roleGroupID+"/invites/"+revID, colleagueToken, nil); code != 200 {
		t.Fatalf("owner revoke invite = %d", code)
	}
	if code, pv := liveJSON(t, srv, "GET", "/api/v1/conversation-invites/"+revToken, token, nil); code != 200 {
		t.Fatalf("preview revoked invite = %d", code)
	} else if data, _ := pv["data"].(map[string]any); data == nil || data["valid"] != false || data["reason"] != "revoked" {
		t.Fatalf("expected revoked invite preview, got %v", pv)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversation-invites/"+revToken+"/join", token, nil); code != 400 {
		t.Fatalf("join revoked invite = %d, want 400", code)
	}
	if code, _ := liveJSON(t, srv, "DELETE", "/api/v1/conversations/"+roleGroupID+"/invites/"+revID, colleagueToken, nil); code != 404 {
		t.Fatalf("revoke already revoked invite = %d, want 404", code)
	}
	// Group audit log: owner/admin can read paginated events; plain members get 403.
	code, evResp := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID+"/events?limit=100", colleagueToken, nil)
	if code != 200 {
		t.Fatalf("owner list audit events = %d, want 200", code)
	}
	evSeen := map[string]bool{}
	if evs, _ := evResp["data"].([]any); evs != nil {
		for _, raw := range evs {
			if m, _ := raw.(map[string]any); m != nil {
				if a, _ := m["action"].(string); a != "" {
					evSeen[a] = true
				}
			}
		}
	}
	for _, want := range []string{"invite.created", "invite.revoked", "join_request.created", "join_request.approved", "member.joined", "conversation.updated"} {
		if !evSeen[want] {
			t.Fatalf("audit events missing %q: %v", want, evSeen)
		}
	}
	if code, page1 := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID+"/events?limit=1", colleagueToken, nil); code != 200 || page1["has_more"] != true {
		t.Fatalf("audit events limit=1 = %d %v, want has_more=true", code, page1)
	}
	if code, _ := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID+"/events", token, nil); code != 403 {
		t.Fatalf("plain member list audit events = %d, want 403", code)
	}

	// Group dissolve: owner only, group only; soft deletes the group, revokes invites,
	// records an audit event and broadcasts conversation.deleted.
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/dissolve", token, nil); code != 403 {
		t.Fatalf("member dissolve group = %d, want 403", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+dm1["id"].(string)+"/dissolve", token, nil); code != 400 {
		t.Fatalf("dissolve dm = %d, want 400", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/dissolve", colleagueToken, nil); code != 200 {
		t.Fatalf("owner dissolve group = %d, want 200", code)
	}
	if code, _ := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID, colleagueToken, nil); code != 404 {
		t.Fatalf("dissolved group GET = %d, want 404", code)
	}
	if code, _ := liveJSON(t, srv, "GET", "/api/v1/conversations/"+roleGroupID, token, nil); code != 404 {
		t.Fatalf("dissolved group member GET = %d, want 404", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversations/"+roleGroupID+"/dissolve", colleagueToken, nil); code != 404 {
		t.Fatalf("dissolve already dissolved group = %d, want 404", code)
	}
	if code, listResp := liveJSON(t, srv, "GET", "/api/v1/conversations?limit=50", colleagueToken, nil); code != 200 {
		t.Fatalf("list after dissolve = %d", code)
	} else if items, _ := listResp["data"].([]any); items != nil {
		for _, it := range items {
			if m, _ := it.(map[string]any); m != nil && m["id"] == roleGroupID {
				t.Fatalf("dissolved group still listed: %v", m)
			}
		}
	}
	// Invites issued before dissolve must no longer be previewable or joinable.
	if code, _ := liveJSON(t, srv, "GET", "/api/v1/conversation-invites/"+appToken, token, nil); code != 404 {
		t.Fatalf("preview invite of dissolved group = %d, want 404", code)
	}
	if code, _ := liveJSON(t, srv, "POST", "/api/v1/conversation-invites/"+appToken+"/join", token, nil); code != 404 {
		t.Fatalf("join via invite of dissolved group = %d, want 404", code)
	}
	var dissolvedAt string
	if err := adminPool.QueryRow(ctx, `SELECT COALESCE(metadata->>'dissolved_at', ''), COALESCE(metadata->>'dissolved_by', '') FROM agent_conversations WHERE tenant_id = $1 AND id = $2`, tenantID, roleGroupID).Scan(&dissolvedAt, new(string)); err != nil || dissolvedAt == "" {
		t.Fatalf("expected dissolved_at metadata on dissolved group, got %q err=%v", dissolvedAt, err)
	}
	var inviteRevoked int
	if err := adminPool.QueryRow(ctx, `SELECT COUNT(*) FROM agent_conversation_invites WHERE tenant_id = $1 AND conversation_id = $2 AND revoked_at IS NULL`, tenantID, roleGroupID).Scan(&inviteRevoked); err != nil || inviteRevoked != 0 {
		t.Fatalf("expected invites revoked after dissolve, active=%d err=%v", inviteRevoked, err)
	}
	var dissolvedEvents int
	if err := adminPool.QueryRow(ctx, `SELECT COUNT(*) FROM agent_conversation_events WHERE tenant_id = $1 AND conversation_id = $2 AND action = 'conversation.dissolved'`, tenantID, roleGroupID).Scan(&dissolvedEvents); err != nil || dissolvedEvents != 1 {
		t.Fatalf("expected conversation.dissolved audit event, got %d err=%v", dissolvedEvents, err)
	}

	// 13. Soft delete: conversation disappears from lists/search and rejects further access.
	code, _ = liveJSON(t, srv, "DELETE", "/api/v1/conversations/"+groupID, token, nil)
	if code != 200 {
		t.Fatalf("delete conversation should succeed, got %d", code)
	}
	code, _ = liveJSON(t, srv, "GET", "/api/v1/conversations/"+groupID, token, nil)
	if code != 404 {
		t.Fatalf("deleted conversation GET should be 404, got %d", code)
	}
	code, _ = liveJSON(t, srv, "POST", "/api/v1/conversations/"+groupID+"/messages", token, map[string]any{"body": "after delete"})
	if code != 404 {
		t.Fatalf("post to deleted conversation should be 404, got %d", code)
	}
	code, listResp := liveJSON(t, srv, "GET", "/api/v1/conversations?limit=50", token, nil)
	if code != 200 {
		t.Fatalf("list conversations failed: %d", code)
	}
	if items, _ := listResp["data"].([]any); items != nil {
		for _, it := range items {
			if m, _ := it.(map[string]any); m != nil && m["id"] == groupID {
				t.Fatalf("deleted conversation still listed: %v", m)
			}
		}
	}
	code, gsr = liveJSON(t, srv, "GET", "/api/v1/conversations/messages/search?q="+url.QueryEscape("构建"), token, nil)
	if code != 200 {
		t.Fatalf("search after delete failed: %d", code)
	}
	if items, _ := gsr["data"].([]any); len(items) != 0 {
		t.Fatalf("search should not return deleted conversation messages, got %d", len(items))
	}
	code, _ = liveJSON(t, srv, "DELETE", "/api/v1/conversations/"+groupID, token, nil)
	if code != 404 {
		t.Fatalf("second delete should be 404, got %d", code)
	}

	// 14. Re-creating a DM whose previous conversation was soft-deleted revives it in place
	// (the unique (tenant_id, dm_key) index also covers deleted rows).
	dmID := dm1["id"].(string)
	if code, _ := liveJSON(t, srv, "DELETE", "/api/v1/conversations/"+dmID, token, nil); code != 200 {
		t.Fatalf("delete dm = %d, want 200", code)
	}
	if code, _ := liveJSON(t, srv, "GET", "/api/v1/conversations/"+dmID, token, nil); code != 404 {
		t.Fatalf("deleted dm GET = %d, want 404", code)
	}
	code, dmRevived := liveJSON(t, srv, "POST", "/api/v1/conversations", token, dmReq)
	if code != 201 || dmRevived["id"] != dmID || dmRevived["created"] != true {
		t.Fatalf("recreate deleted dm = %d %v (want 201 revived id %v)", code, dmRevived, dmID)
	}
	if code, _ := liveJSON(t, srv, "GET", "/api/v1/conversations/"+dmID, token, nil); code != 200 {
		t.Fatalf("revived dm GET = %d, want 200", code)
	}
	if code, msg := liveJSON(t, srv, "POST", "/api/v1/conversations/"+dmID+"/messages", token, map[string]any{"body": "dm revived"}); code != 201 {
		t.Fatalf("post to revived dm = %d %v, want 201", code, msg)
	}
	code, listResp = liveJSON(t, srv, "GET", "/api/v1/conversations?limit=50", token, nil)
	if code != 200 {
		t.Fatalf("list after dm revive failed: %d", code)
	}
	foundRevived := false
	if items, _ := listResp["data"].([]any); items != nil {
		for _, it := range items {
			if m, _ := it.(map[string]any); m != nil && m["id"] == dmID {
				foundRevived = true
			}
		}
	}
	if !foundRevived {
		t.Fatalf("revived dm not listed")
	}
	var restoredEvents int
	if err := adminPool.QueryRow(ctx, `SELECT COUNT(*) FROM agent_conversation_events WHERE tenant_id = $1 AND conversation_id = $2 AND action = 'conversation.restored'`, tenantID, dmID).Scan(&restoredEvents); err != nil || restoredEvents < 1 {
		t.Fatalf("expected conversation.restored audit event, got %d err=%v", restoredEvents, err)
	}
}

func issueTestPAT(t *testing.T, ctx context.Context, authSvc *auth.Service, tenantID, userID uuid.UUID, label string) string {
	t.Helper()
	pc := &domain.PrincipalContext{TenantID: tenantID, ActorID: userID, ActorType: "user"}
	_, pat, err := authSvc.CreatePAT(ctx, pc, label, []string{"knowledge:read"}, []string{"reader", "writer"}, nil, 1)
	if err != nil {
		t.Fatalf("create pat %s: %v", label, err)
	}
	return pat
}

func stringSlice(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		if s, ok := it.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

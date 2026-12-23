package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/config"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/domain"
)

// TestWorkflowTemplatesLive exercises the workflow template marketplace against a real Postgres:
// built-in catalog, custom CRUD, visibility isolation, admin override, apply rendering and usage counters.
func TestWorkflowTemplatesLive(t *testing.T) {
	if os.Getenv("XINGYU_LIVE_DB_TEST") != "1" {
		t.Skip("set XINGYU_LIVE_DB_TEST=1 to run live workflow template integration test")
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
	authSvc := auth.NewService(appPool, adminPool)

	tenantID := domain.NewID()
	otherTenantID := domain.NewID()
	userID := domain.NewID()
	colleagueID := domain.NewID()
	outsiderID := domain.NewID()
	suffix := domain.RandomHex(5)
	email := "tpl-" + suffix + "@xingyu.local"
	for _, tid := range []struct {
		id   uuid.UUID
		slug string
	}{
		{tenantID, "tpl-" + suffix},
		{otherTenantID, "tpl-other-" + suffix},
	} {
		if _, err := adminPool.Exec(ctx, `INSERT INTO tenants (id, slug, name, tenant_type) VALUES ($1, $2, $3, 'personal')`, tid.id, tid.slug, "Template Test"); err != nil {
			t.Fatalf("insert tenant: %v", err)
		}
	}
	for _, p := range []struct {
		id      uuid.UUID
		handle  string
		display string
		mail    string
	}{
		{userID, "tpl-" + suffix, "Tpl Owner", email},
		{colleagueID, "tpl-col-" + suffix, "Tpl Colleague", "col-" + email},
		{outsiderID, "tpl-out-" + suffix, "Tpl Outsider", "out-" + email},
	} {
		if _, err := adminPool.Exec(ctx, `INSERT INTO principals (id, principal_type, handle, display_name, email) VALUES ($1, 'user', $2, $3, $4)`, p.id, p.handle, p.display, p.mail); err != nil {
			t.Fatalf("insert principal: %v", err)
		}
	}
	defer func() {
		for _, tid := range []uuid.UUID{tenantID, otherTenantID} {
			_ = adminPool.WithTenantTx(ctx, tid, func(tx pgx.Tx) error {
				for _, tbl := range []string{"workflow_template_uses", "workflow_templates", "agent_conversation_members", "agent_conversations", "agent_room_read_state", "agent_room_messages"} {
					_, _ = tx.Exec(ctx, "DELETE FROM "+tbl+" WHERE tenant_id = $1", tid)
				}
				return nil
			})
		}
		_, _ = adminPool.Exec(ctx, `DELETE FROM principals WHERE id = ANY($1)`, []uuid.UUID{userID, colleagueID, outsiderID})
		_, _ = adminPool.Exec(ctx, `DELETE FROM tenants WHERE id = ANY($1)`, []uuid.UUID{tenantID, otherTenantID})
	}()

	router := NewRouter(Services{AppPool: appPool, AdminPool: adminPool, Auth: authSvc})
	srv := httptest.NewServer(router)
	defer srv.Close()

	makePAT := func(tid, uid uuid.UUID, label string, scopes []string) string {
		pc := &domain.PrincipalContext{TenantID: tid, ActorID: uid, ActorType: "user"}
		_, pat, err := authSvc.CreatePAT(ctx, pc, label, scopes, []string{"reader", "writer"}, nil, 1)
		if err != nil {
			t.Fatalf("create pat %s: %v", label, err)
		}
		return pat
	}
	userToken := makePAT(tenantID, userID, "tpl-user", []string{"knowledge:read", "knowledge:write"})
	colleagueToken := makePAT(tenantID, colleagueID, "tpl-col", []string{"knowledge:read", "knowledge:write"})
	colleagueAdminToken := makePAT(tenantID, colleagueID, "tpl-col-admin", []string{"admin"})
	outsiderToken := makePAT(otherTenantID, outsiderID, "tpl-out", []string{"knowledge:read", "knowledge:write"})
	_ = colleagueAdminToken
	_ = outsiderToken

	// 1. Built-in catalog.
	code, body := liveJSON(t, srv, "GET", "/api/v1/workflow-templates?scope=official", userToken, nil)
	if code != 200 {
		t.Fatalf("list official = %d %v", code, body)
	}
	if total, _ := body["total"].(float64); int(total) != len(builtinTemplates()) {
		t.Fatalf("official total = %v, want %d", body["total"], len(builtinTemplates()))
	}

	// 2. Create an org template and a private template.
	code, body = liveJSON(t, srv, "POST", "/api/v1/workflow-templates", userToken, map[string]any{
		"name":        "发布教程 " + suffix,
		"description": "团队发布流程",
		"category":    "ops",
		"icon":        "📌",
		"tags":        []string{"发布", "团队"},
		"visibility":  "org",
		"definition": map[string]any{
			"system_prompt": "Help release {{service}} at {{env}}.",
			"steps":         []any{map[string]any{"title": "准备", "prompt": "Check {{service}} config for {{env}}"}},
		},
	})
	if code != 201 {
		t.Fatalf("create org template = %d %v", code, body)
	}
	orgID := strings.TrimSpace(body["data"].(map[string]any)["id"].(string))
	if orgID == "" || body["data"].(map[string]any)["kind"] != "custom" {
		t.Fatalf("unexpected created template: %v", body["data"])
	}
	vars := stringSlice(body["data"].(map[string]any)["definition"].(map[string]any)["variables"])
	if strings.Join(vars, ",") != "env,service" {
		t.Fatalf("inferred variables = %v", vars)
	}

	code, body = liveJSON(t, srv, "POST", "/api/v1/workflow-templates", userToken, map[string]any{
		"name":       "私密草稿 " + suffix,
		"visibility": "private",
		"definition": map[string]any{"system_prompt": "Private notes for {{topic}}"},
	})
	if code != 201 {
		t.Fatalf("create private template = %d %v", code, body)
	}
	privID := strings.TrimSpace(body["data"].(map[string]any)["id"].(string))

	// 3. Visibility: colleague sees org but not private; outsider sees neither.
	code, body = liveJSON(t, srv, "GET", "/api/v1/workflow-templates?q="+suffix, colleagueToken, nil)
	if code != 200 {
		t.Fatalf("colleague list = %d %v", code, body)
	}
	seenIDs := map[string]bool{}
	for _, raw := range body["data"].([]any) {
		seenIDs[raw.(map[string]any)["id"].(string)] = true
	}
	if !seenIDs[orgID] || seenIDs[privID] {
		t.Fatalf("colleague visibility mismatch: %v", seenIDs)
	}
	code, body = liveJSON(t, srv, "GET", "/api/v1/workflow-templates/"+privID, colleagueToken, nil)
	if code != 404 {
		t.Fatalf("colleague get private = %d %v, want 404", code, body)
	}
	code, body = liveJSON(t, srv, "POST", "/api/v1/workflow-templates/"+privID+"/apply", colleagueToken, map[string]any{"variables": map[string]string{"topic": "x"}})
	if code != 404 {
		t.Fatalf("colleague apply private = %d %v, want 404", code, body)
	}
	code, body = liveJSON(t, srv, "GET", "/api/v1/workflow-templates?q="+suffix, outsiderToken, nil)
	if code != 200 {
		t.Fatalf("outsider list = %d %v", code, body)
	}
	if total, _ := body["total"].(float64); int(total) != 0 {
		t.Fatalf("outsider should not see tenant templates: %v", body)
	}
	code, body = liveJSON(t, srv, "GET", "/api/v1/workflow-templates?scope=mine", userToken, nil)
	if code != 200 {
		t.Fatalf("mine list = %d %v", code, body)
	}
	if total, _ := body["total"].(float64); int(total) != 2 {
		t.Fatalf("owner mine total = %v, want 2", body["total"])
	}

	// 4. Ownership: colleague cannot edit user's org template; admin scope can.
	code, body = liveJSON(t, srv, "PATCH", "/api/v1/workflow-templates/"+orgID, colleagueToken, map[string]any{"description": "hack"})
	if code != 403 {
		t.Fatalf("colleague patch = %d %v, want 403", code, body)
	}
	code, body = liveJSON(t, srv, "PATCH", "/api/v1/workflow-templates/"+orgID, colleagueAdminToken, map[string]any{"description": "管理员更新"})
	if code != 200 {
		t.Fatalf("admin patch = %d %v, want 200", code, body)
	}

	// 5. Apply builtin: missing vars -> 400, then success with rendered output and usage counter.
	code, body = liveJSON(t, srv, "POST", "/api/v1/workflow-templates/builtin:code-review/apply", userToken, map[string]any{"variables": map[string]string{"repo": "xingyu"}})
	if code != 400 {
		t.Fatalf("apply builtin missing vars = %d %v, want 400", code, body)
	}
	code, body = liveJSON(t, srv, "POST", "/api/v1/workflow-templates/builtin:code-review/apply", userToken, map[string]any{"variables": map[string]string{"repo": "xingyu", "scope": "internal/httpapi"}})
	if code != 200 {
		t.Fatalf("apply builtin = %d %v", code, body)
	}
	applied := body["data"].(map[string]any)
	rendered := applied["rendered"].(map[string]any)
	if sp, _ := rendered["system_prompt"].(string); !strings.Contains(sp, "xingyu") || strings.Contains(sp, "{{") {
		t.Fatalf("rendered system_prompt mismatch: %v", rendered)
	}
	if uses, _ := applied["uses"].(float64); int(uses) != 1 {
		t.Fatalf("uses after first apply = %v, want 1", applied["uses"])
	}

	// 6. Apply custom org template with conversation binding.
	code, body = liveJSON(t, srv, "POST", "/api/v1/workflow-templates/"+orgID+"/apply", colleagueToken, map[string]any{
		"variables": map[string]string{"service": "engine", "env": "prod"},
	})
	if code != 200 {
		t.Fatalf("apply custom = %d %v", code, body)
	}
	rendered = body["data"].(map[string]any)["rendered"].(map[string]any)
	if sp, _ := rendered["system_prompt"].(string); !strings.Contains(sp, "engine") || !strings.Contains(sp, "prod") {
		t.Fatalf("custom rendered mismatch: %v", rendered)
	}

	convID := domain.NewID()
	if err := adminPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO agent_conversations (id, tenant_id, kind, title, created_by) VALUES ($1, $2, 'group', '模板测试群', $3)`, convID, tenantID, userID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO agent_conversation_members (tenant_id, conversation_id, member_type, member_id, role) VALUES ($1, $2, 'human', $3, 'owner')`, tenantID, convID, userID.String())
		return err
	}); err != nil {
		t.Fatalf("seed conversation: %v", err)
	}
	code, body = liveJSON(t, srv, "POST", "/api/v1/workflow-templates/builtin:code-review/apply", userToken, map[string]any{
		"variables":       map[string]string{"repo": "xingyu", "scope": "diff"},
		"conversation_id": convID.String(),
	})
	if code != 200 {
		t.Fatalf("apply with conversation = %d %v", code, body)
	}
	if cid, _ := body["data"].(map[string]any)["conversation_id"].(string); cid != convID.String() {
		t.Fatalf("conversation_id echo mismatch: %v", body["data"])
	}
	code, body = liveJSON(t, srv, "POST", "/api/v1/workflow-templates/builtin:code-review/apply", userToken, map[string]any{
		"variables":       map[string]string{"repo": "xingyu", "scope": "diff"},
		"conversation_id": domain.NewID().String(),
	})
	if code != 404 {
		t.Fatalf("apply with unknown conversation = %d %v, want 404", code, body)
	}

	// 7. Update definition & verify usage count on GET.
	code, body = liveJSON(t, srv, "PATCH", "/api/v1/workflow-templates/"+orgID, userToken, map[string]any{
		"definition": map[string]any{"system_prompt": "Release {{service}} safely", "steps": []any{map[string]any{"prompt": "Check {{service}}"}}},
	})
	if code != 200 {
		t.Fatalf("patch definition = %d %v", code, body)
	}
	code, body = liveJSON(t, srv, "GET", "/api/v1/workflow-templates/"+orgID, colleagueToken, nil)
	if code != 200 {
		t.Fatalf("get org template = %d %v", code, body)
	}
	if uses, _ := body["data"].(map[string]any)["uses"].(float64); int(uses) != 1 {
		t.Fatalf("custom template uses = %v, want 1", body["data"].(map[string]any)["uses"])
	}
	code, body = liveJSON(t, srv, "GET", "/api/v1/workflow-templates/builtin:code-review", userToken, nil)
	if code != 200 {
		t.Fatalf("get builtin = %d %v", code, body)
	}
	if uses, _ := body["data"].(map[string]any)["uses"].(float64); int(uses) != 2 {
		t.Fatalf("builtin uses = %v, want 2", body["data"].(map[string]any)["uses"])
	}

	// 8. Delete = soft disable; hidden from colleagues.
	code, body = liveJSON(t, srv, "DELETE", "/api/v1/workflow-templates/"+orgID, userToken, nil)
	if code != 200 {
		t.Fatalf("delete template = %d %v", code, body)
	}
	code, body = liveJSON(t, srv, "GET", "/api/v1/workflow-templates/"+orgID, colleagueToken, nil)
	if code != 404 {
		t.Fatalf("get disabled template = %d %v, want 404", code, body)
	}
	code, body = liveJSON(t, srv, "POST", "/api/v1/workflow-templates/"+orgID+"/apply", colleagueToken, map[string]any{"variables": map[string]string{"service": "x"}})
	if code != 404 {
		t.Fatalf("apply disabled template = %d %v, want 404", code, body)
	}

	// 9. Admin can restore via PATCH status=active.
	code, body = liveJSON(t, srv, "PATCH", "/api/v1/workflow-templates/"+orgID, colleagueAdminToken, map[string]any{"status": "active"})
	if code != 200 {
		t.Fatalf("admin restore = %d %v", code, body)
	}
	code, body = liveJSON(t, srv, "GET", "/api/v1/workflow-templates/"+orgID, colleagueToken, nil)
	if code != 200 {
		t.Fatalf("get restored template = %d %v", code, body)
	}
	_ = http.StatusOK
}

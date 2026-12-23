package internal_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/agent"
	"github.com/xingyu/engine/internal/artifacts"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/collab"
	"github.com/xingyu/engine/internal/commerce"
	"github.com/xingyu/engine/internal/components"
	"github.com/xingyu/engine/internal/config"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
	"github.com/xingyu/engine/internal/httpapi"
	"github.com/xingyu/engine/internal/ingest"
	"github.com/xingyu/engine/internal/mcp"
	"github.com/xingyu/engine/internal/memory"
	"github.com/xingyu/engine/internal/network"
	"github.com/xingyu/engine/internal/pub"
	"github.com/xingyu/engine/internal/rag"
	"github.com/xingyu/engine/internal/registry"
	"github.com/xingyu/engine/internal/space"
	"github.com/xingyu/engine/internal/storage"
)

func TestFullEndToEndAndAdversarialMatrix(t *testing.T) {
	if os.Getenv("XINGYU_LIVE_DB_TEST") != "1" {
		t.Skip("set XINGYU_LIVE_DB_TEST=1 to run live ParadeDB PG18 integration & adversarial tests")
	}
	ctx := context.Background()
	cfg := config.Load()

	// 1. Connect migrator and run idempotent advisory-locked migrations (0001..0005)
	adminPool, err := db.Connect(ctx, cfg.DatabaseMigratorURL)
	if err != nil {
		t.Fatalf("connect migrator db: %v", err)
	}
	defer adminPool.Close()
	if err := adminPool.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	// Clean slate for repeatable test runs (CASCADE covers all M1+M2+M3 tenant-scoped tables)
	_, err = adminPool.Exec(ctx, `TRUNCATE tenants, principals CASCADE`)
	if err != nil {
		t.Fatalf("truncate test state: %v", err)
	}

	appPool, err := db.Connect(ctx, cfg.DatabaseAppURL)
	if err != nil {
		t.Fatalf("connect app db: %v", err)
	}
	defer appPool.Close()

	workerPool, err := db.Connect(ctx, cfg.DatabaseWorkerURL)
	if err != nil {
		t.Fatalf("connect worker db: %v", err)
	}
	defer workerPool.Close()

	// 2. Doctor & 5-role FORCE RLS verification across all M1+M2+M3 tables (23+24+10 = 57)
	docRep, err := appPool.Doctor(ctx)
	if err != nil {
		t.Fatalf("doctor: %v", err)
	}
	t.Logf("DOCTOR: pg=%s role=%s bypass_rls=%v exts=%v rls_forced=%d bm25=%v",
		docRep.PGVersion, docRep.CurrentRole, docRep.RoleBypassRLS, docRep.Extensions, docRep.RLSForcedTables, docRep.HasBM25Index)
	if !docRep.Healthy || docRep.RoleBypassRLS || docRep.RLSForcedTables < 57 {
		t.Fatalf("doctor security check failed (expect >=57 FORCE RLS tables): %+v", docRep)
	}

	cat, err := components.LoadCoreCatalog()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	blobDir := t.TempDir()
	blobStore, err := storage.NewLocalVolumeStore(blobDir)
	if err != nil {
		t.Fatalf("blob store: %v", err)
	}

	authSvc := auth.NewService(appPool, adminPool)
	oauthSvc := auth.NewOAuthService(appPool, adminPool, cfg.PublicBaseURL, cfg.MCPPublicURL, true)
	spaceSvc := space.NewService(appPool, authSvc, 12)
	docSvc := doc.NewService(appPool, authSvc, cat)
	embedder := rag.NewOpenAICompatEmbedder("", "", "bge-m3", "default:bge-m3:v1:1024:cosine", 1024)
	ragSvc := rag.NewService(appPool, workerPool, authSvc, cat, embedder)
	chatSvc := rag.NewChatService(ragSvc, "", "", "")
	memSvc := memory.NewService(appPool, authSvc)
	pubSvc := pub.NewService(appPool, authSvc, cat, cfg.PublicBaseURL)
	statsCol := pub.NewStatsCollector()
	blobSvc := storage.NewService(appPool, blobStore, 10*1024*1024)
	taskRuntime := agent.NewTaskRuntime(appPool, authSvc)
	sseHub := events.NewSSEHub()
	webhookSvc := events.NewWebhookService(appPool, workerPool)
	collabSvc := collab.NewService(appPool, adminPool, authSvc, docSvc)
	ingestSvc := ingest.NewService(appPool, spaceSvc, docSvc, "")
	artifactSvc := artifacts.NewService(appPool)
	networkSvc := network.NewService(appPool, cfg.PublicBaseURL)
	registrySvc := registry.NewService(appPool, docSvc)
	commerceSvc := commerce.NewService(appPool, adminPool)
	mcpSrv := mcp.NewServer(authSvc, spaceSvc, docSvc, ragSvc, memSvc, pubSvc, taskRuntime, cat)
	mcpSrv.SetSSE(sseHub)

	router := httpapi.NewRouter(httpapi.Services{
		AppPool:   appPool,
		AdminPool: adminPool,
		Auth:      authSvc,
		OAuth:     oauthSvc,
		Space:     spaceSvc,
		Doc:       docSvc,
		RAG:       ragSvc,
		Chat:      chatSvc,
		Memory:    memSvc,
		Pub:       pubSvc,
		Stats:     statsCol,
		Blob:      blobSvc,
		Tasks:     taskRuntime,
		MCP:       mcpSrv,
		SSE:       sseHub,
		Webhooks:  webhookSvc,
		Collab:    collabSvc,
		Ingest:    ingestSvc,
		Artifacts: artifactSvc,
		Network:   networkSvc,
		Registry:  registrySvc,
		Commerce:  commerceSvc,
		Catalog:   cat,
		PublicRPM: 500,
		MCPRPM:    500,
	})

	// 3. BootstrapAdmin one-time lock test
	boot, err := authSvc.BootstrapAdmin(ctx, "admin@xingyu.local", "xingyu", "星屿主站", "SuperSecret!2026")
	if err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}
	if _, err := authSvc.BootstrapAdmin(ctx, "evil@xingyu.local", "evil", "Evil", "SuperSecret!2026"); err == nil {
		t.Fatalf("second bootstrap-admin MUST fail closed!")
	}
	adminPC, err := authSvc.AuthenticateBearer(ctx, boot.AdminPAT)
	if err != nil {
		t.Fatalf("auth admin PAT: %v", err)
	}

	// 4. ADVERSARIAL RLS TEST: raw query as xingyu_app WITHOUT SET LOCAL app.current_tenant_id MUST return 0 rows!
	var leakedSpaces int
	if err := appPool.QueryRow(ctx, `SELECT COUNT(*) FROM spaces`).Scan(&leakedSpaces); err != nil {
		t.Fatalf("raw rls query: %v", err)
	}
	if leakedSpaces != 0 {
		t.Fatalf("RLS LEAK! expected 0 rows without tenant context, got %d", leakedSpaces)
	}

	// 5. Space inheritance truncation (inherit_parent_acl = false) + ACL Leakage = 0
	inheritFalse := false
	secretSpace, err := spaceSvc.CreateSpace(ctx, adminPC, space.CreateSpaceInput{
		WorkspaceID:      boot.WorkspaceID,
		ParentSpaceID:    &boot.SpaceID,
		Slug:             "secret-vault",
		Name:             "机密研发库",
		InheritParentACL: &inheritFalse,
		WritePolicy:      "direct",
	})
	if err != nil {
		t.Fatalf("create secret space: %v", err)
	}

	guestID := domain.NewID()
	_, err = adminPool.Exec(ctx, `INSERT INTO principals (id, principal_type, handle, display_name, email) VALUES ($1, 'user', 'guest', 'Guest', 'guest@xingyu.local')`, guestID)
	if err != nil {
		t.Fatalf("create guest: %v", err)
	}
	_, _, err = authSvc.GrantACL(ctx, adminPC, "user", &guestID, "space", boot.SpaceID, "viewer", "allow")
	if err != nil {
		t.Fatalf("grant guest root viewer: %v", err)
	}
	guestPC := &domain.PrincipalContext{
		TenantID:     boot.TenantID,
		ActorID:      guestID,
		ActorType:    "user",
		ToolProfiles: []string{"reader"},
		Scopes:       map[string]bool{"knowledge:read": true},
	}

	pubDoc, err := docSvc.Create(ctx, adminPC, doc.CreateInput{
		SpaceID:         boot.SpaceID,
		Slug:            "go-concurrency-guide",
		Title:           "Go 1.27 高并发与 ParadeDB 架构实践",
		Summary:         "介绍 PostgreSQL 18 与 ParadeDB 中文混合检索。",
		ContentMarkdown: "# Go 1.27 高并发\n\n介绍 PostgreSQL权限隔离 与 ThreeWayMerge 以及 authorization_epoch。\n\n```xingyu-block\n{\"protocol\":\"xcdp/v1\",\"id\":\"blk-01\",\"catalog_id\":\"urn:xingyu:core\",\"kind\":\"callout\",\"schema_version\":\"1.0.0\",\"payload\":{\"title\":\"核心指标\",\"body\":\"ACL Leakage 必须为零\",\"tone\":\"info\"}}\n```\n",
		OwnershipType:   "personal",
	})
	if err != nil {
		t.Fatalf("create public-space doc: %v", err)
	}
	secretDoc, err := docSvc.Create(ctx, adminPC, doc.CreateInput{
		SpaceID:         secretSpace.ID,
		Slug:            "secret-roadmap",
		Title:           "绝密未公开路线图",
		ContentMarkdown: "# 绝密计划\n\n包含机密口令 SECRET_ALPHA_9988 与 PostgreSQL权限隔离 内部细节。",
		OwnershipType:   "org",
	})
	if err != nil {
		t.Fatalf("create secret doc: %v", err)
	}

	// 保留本层计数，累计值不能透露无权限的分支。
	for _, check := range []struct {
		pc       *domain.PrincipalContext
		children int
	}{{adminPC, 1}, {guestPC, 0}} {
		spaces, err := spaceSvc.ListReadableSpaces(ctx, check.pc, &boot.WorkspaceID, 50)
		if err != nil || len(spaces) != 1+check.children {
			t.Fatalf("directory size=%d, want %d: %v", len(spaces), 1+check.children, err)
		}
		for _, sp := range spaces {
			want := 0
			if sp.ID == boot.SpaceID {
				want = check.children
			}
			if sp.ChildCount != want || sp.DocumentCount != 1 || sp.DescendantCount != want || sp.TotalDocumentCount != 1+want {
				t.Fatalf("space %s: children=%d want %d, docs=%d want 1", sp.ID, sp.ChildCount, want, sp.DocumentCount)
			}
		}
	}

	nested, err := spaceSvc.CreateSpace(ctx, adminPC, space.CreateSpaceInput{
		ParentSpaceID: &secretSpace.ID, Slug: "nested", Name: "三级空间",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := docSvc.Create(ctx, adminPC, doc.CreateInput{
		SpaceID: nested.ID, Slug: "nested-note", Title: "三级笔记", ContentMarkdown: "三级测试", OwnershipType: "personal",
	}); err != nil {
		t.Fatal(err)
	}
	// 即便只取第一页的一个根节点，三级文档也要计入，访客仍看不到隔离的两层。
	for _, check := range []struct {
		pc    *domain.PrincipalContext
		total int
	}{{adminPC, 3}, {guestPC, 1}} {
		rows, err := spaceSvc.ListReadableSpaces(ctx, check.pc, &boot.WorkspaceID, 1)
		if err != nil || len(rows) != 1 || rows[0].ID != boot.SpaceID ||
			rows[0].DescendantCount != check.total-1 || rows[0].TotalDocumentCount != check.total {
			t.Fatalf("subtree count mismatch: %+v, err=%v", rows, err)
		}
	}

	if err := ragSvc.IndexDocument(ctx, boot.TenantID, pubDoc.ID); err != nil {
		t.Fatalf("index pubDoc: %v", err)
	}
	if err := ragSvc.IndexDocument(ctx, boot.TenantID, secretDoc.ID); err != nil {
		t.Fatalf("index secretDoc: %v", err)
	}

	// 6. Automated Chinese / English / Code RAG Evaluation Harness (Recall@10, MRR, ACL Leakage = 0)
	evalRep, err := ragSvc.Evaluate(ctx, guestPC, []rag.EvalCase{
		{Query: "PostgreSQL权限隔离", ExpectedDocID: pubDoc.ID, ForbiddenDocID: secretDoc.ID, Category: "zh_mixed"},
		{Query: "ThreeWayMerge", ExpectedDocID: pubDoc.ID, ForbiddenDocID: secretDoc.ID, Category: "code_ident"},
		{Query: "authorization_epoch", ExpectedDocID: pubDoc.ID, ForbiddenDocID: secretDoc.ID, Category: "code_ident"},
		{Query: "核心指标 ACL Leakage", ExpectedDocID: pubDoc.ID, ForbiddenDocID: secretDoc.ID, Category: "xcdp_block"},
		{Query: "高并发 ParadeDB", ExpectedDocID: pubDoc.ID, ForbiddenDocID: secretDoc.ID, Category: "zh_exact"},
	})
	if err != nil {
		t.Fatalf("rag evaluate: %v", err)
	}
	t.Logf("RAG_EVAL: cases=%d Recall@10=%.2f MRR=%.2f ACLLeakages=%d AvgLatency=%.2fms",
		evalRep.TotalCases, evalRep.RecallAt10, evalRep.MRR, evalRep.ACLLeakages, evalRep.AvgLatencyMs)
	if evalRep.ACLLeakages != 0 || evalRep.RecallAt10 < 0.80 {
		t.Fatalf("RAG eval gate failed: %+v", evalRep)
	}
	guestSearchSecret, err := ragSvc.Search(ctx, guestPC, rag.SearchRequest{Query: "SECRET_ALPHA_9988", TopK: 10})
	if err != nil || len(guestSearchSecret.Hits) != 0 {
		t.Fatalf("ACL LEAKAGE! guest retrieved secret doc: %+v err=%v", guestSearchSecret, err)
	}

	// 7. EXPLAIN (ANALYZE, BUFFERS) on ParadeDB BM25 search
	var planLines []string
	rows, err := adminPool.Query(ctx, `
		EXPLAIN (ANALYZE, BUFFERS)
		WITH bm25_hits AS (
			SELECT c.id, paradedb.score(c.id) AS bm25_score
			FROM document_chunks c
			WHERE c.search_tokens @@@ $2
			ORDER BY bm25_score DESC
			LIMIT 200
		)
		SELECT c.id, b.bm25_score
		FROM bm25_hits b
		JOIN document_chunks c ON c.id = b.id
		JOIN documents d ON d.id = c.document_id
		WHERE c.tenant_id = $1
		  AND c.is_public_snapshot = FALSE
		  AND c.space_id = ANY($3::uuid[])
		  AND d.lifecycle_status = 'active'
		ORDER BY b.bm25_score DESC
		LIMIT 10
	`, boot.TenantID, rag.TokenizeForSearch("PostgreSQL权限隔离"), []uuid.UUID{boot.SpaceID})
	if err != nil {
		t.Fatalf("explain analyze: %v", err)
	}
	for rows.Next() {
		var line string
		if rows.Scan(&line) == nil {
			planLines = append(planLines, line)
		}
	}
	rows.Close()
	t.Logf("EXPLAIN (ANALYZE, BUFFERS):\n%s", strings.Join(planLines, "\n"))

	// 8. ADR-01 ContentRelation + ADR-03 Memory Trust Boundary
	if _, _, err := docSvc.CreateRelation(ctx, adminPC, doc.CreateRelationInput{
		SourceDocumentID: pubDoc.ID,
		TargetDocumentID: &secretDoc.ID,
		TargetURI:        "xingyu://doc/" + secretDoc.ID.String(),
		RelationType:     "republish",
	}); err == nil {
		t.Fatalf("expected republish without license to fail closed")
	}
	m1, err := memSvc.Remember(ctx, adminPC, memory.RememberInput{
		MemoryType: "semantic", ScopeType: "user", CanonicalKey: "preferred_backend_lang",
		Content: map[string]any{"value": "Go 1.27"},
	})
	if err != nil || m1.EpistemicStatus != "inferred" {
		t.Fatalf("remember m1: %+v %v", m1, err)
	}
	if err := memSvc.Confirm(ctx, adminPC, m1.MemoryID); err != nil {
		t.Fatalf("confirm m1: %v", err)
	}
	m2, err := memSvc.Remember(ctx, adminPC, memory.RememberInput{
		MemoryType: "semantic", ScopeType: "user", CanonicalKey: "preferred_backend_lang",
		Content: map[string]any{"value": "Rust"},
	})
	if err != nil || m2.LifecycleStatus != "contested" {
		t.Fatalf("expected inferred conflict with confirmed fact to become contested: %+v %v", m2, err)
	}

	// 9. M2 Collaboration: W3C Annotations + Reanchor, Freshness, Org Group + Invitation, CRDT Session Flush
	ann, err := collabSvc.AddAnnotation(ctx, adminPC, collab.Annotation{
		DocumentID:   pubDoc.ID,
		QuoteExact:   "ThreeWayMerge",
		BodyMarkdown: "请补充三路合并冲突样例",
	})
	if err != nil || ann.Status != "open" {
		t.Fatalf("add annotation: %v", err)
	}
	anchored, orphaned, err := collabSvc.ReanchorAnnotations(ctx, adminPC, pubDoc.ID)
	if err != nil || anchored != 1 || orphaned != 0 {
		t.Fatalf("reanchor: anchored=%d orphaned=%d err=%v", anchored, orphaned, err)
	}
	if _, err := collabSvc.VerifyDocument(ctx, adminPC, pubDoc.ID, 90, "verified v2"); err != nil {
		t.Fatalf("verify document: %v", err)
	}
	if _, err := collabSvc.CreateOrgGroup(ctx, adminPC, "team", "platform-eng", "Platform Engineering", "Core infra", nil); err != nil {
		t.Fatalf("create org group: %v", err)
	}
	_, invToken, err := collabSvc.CreateInvitation(ctx, adminPC, "space", secretSpace.ID, "viewer", 1, 24)
	if err != nil {
		t.Fatalf("create invitation: %v", err)
	}
	inviteeID := domain.NewID()
	_, _ = adminPool.Exec(ctx, `INSERT INTO principals (id, principal_type, handle, display_name, email) VALUES ($1, 'user', 'invitee', 'Invitee', 'invitee@xingyu.local')`, inviteeID)
	if _, err := collabSvc.AcceptInvitation(ctx, inviteeID, invToken); err != nil {
		t.Fatalf("accept invitation: %v", err)
	}
	if _, err := collabSvc.AcceptInvitation(ctx, inviteeID, invToken); err == nil {
		t.Fatalf("exhausted invitation MUST fail closed!")
	}
	rtSess, err := collabSvc.StartRealtimeSession(ctx, adminPC, pubDoc.ID)
	if err != nil {
		t.Fatalf("start realtime session: %v", err)
	}
	flushRes, err := collabSvc.FlushRealtimeSession(ctx, adminPC, rtSess.ID, pubDoc.ContentMarkdown+"\n\n## CRDT 协同补充\n已落盘至 Git 级版本库。")
	if err != nil || flushRes.Status != "updated" {
		t.Fatalf("flush realtime session: %+v %v", flushRes, err)
	}

	// 10. M2 Webhooks (SSRF block), Notifications, Obsidian ZIP Ingestion, L3 Artifact Security Scan, Grounded Chat
	if _, _, err := webhookSvc.CreateWebhook(ctx, adminPC, "evil-ssrf", "http://127.0.0.1:8080/internal", nil, nil); err == nil {
		t.Fatalf("webhook SSRF to 127.0.0.1 MUST be blocked!")
	}
	if err := webhookSvc.Notify(ctx, boot.TenantID, adminPC.ActorID, "mention", "你被提及了", "在文档中被 @", "document", &pubDoc.ID); err != nil {
		t.Fatalf("notify: %v", err)
	}
	notifs, err := webhookSvc.ListNotifications(ctx, adminPC, true)
	if err != nil || len(notifs) != 1 {
		t.Fatalf("list notifications: %+v %v", notifs, err)
	}
	// Obsidian ZIP with [[wikilink]]
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f1, _ := zw.Create("notes/alpha.md")
	_, _ = f1.Write([]byte("# Alpha Note\n\nLinked to [[beta]]."))
	f2, _ := zw.Create("notes/beta.md")
	_, _ = f2.Write([]byte("# Beta Note\n\nTarget content."))
	_ = zw.Close()
	obsJob, err := ingestSvc.IngestObsidianZIP(ctx, adminPC, boot.SpaceID, zipBuf.Bytes())
	if err != nil || obsJob.ImportedDocs != 2 {
		t.Fatalf("obsidian zip ingest: %+v %v", obsJob, err)
	}
	// L3 Widget Artifact Static Security Scan (ADR-06)
	badScan := artifacts.StaticSecurityScan(`const x = eval("1+1"); console.log(document.cookie);`)
	if badScan.Passed || len(badScan.Findings) < 2 {
		t.Fatalf("L3 static scan MUST block eval & document.cookie: %+v", badScan)
	}
	goodScan := artifacts.StaticSecurityScan(`export function render(root, data) { root.textContent = data.title; }`)
	if !goodScan.Passed {
		t.Fatalf("L3 clean widget should pass scan: %+v", goodScan)
	}
	// Multi-turn Grounded Q&A + Search Misses
	chatSess, err := chatSvc.CreateSession(ctx, guestPC, "all_readable", nil, "架构问答")
	if err != nil {
		t.Fatalf("create chat session: %v", err)
	}
	chatReply, err := chatSvc.Ask(ctx, guestPC, chatSess.ID, "PostgreSQL权限隔离")
	if err != nil || len(chatReply.Citations) == 0 || !strings.Contains(chatReply.Content, "[1]") {
		t.Fatalf("grounded chat ask failed: %+v %v", chatReply, err)
	}
	// Trigger a search miss and verify analytics logs it
	_, _ = chatSvc.Ask(ctx, guestPC, chatSess.ID, "不存在的火星量子词条_ZZZ999")
	misses, err := ragSvc.ListSearchMisses(ctx, guestPC, 10)
	if err != nil || len(misses) == 0 {
		t.Fatalf("expected search miss to be logged: %+v %v", misses, err)
	}

	// 11. M3 Open Web Federation (Webmention SSRF, ActivityPub WebFinger/Actor), Component & Template Registry, Usage & SCIM 2.0
	if _, err := networkSvc.ReceiveWebmention(ctx, boot.TenantID, boot.SiteID, "http://169.254.169.254/latest/meta-data/", "https://xingyu.local/posts/a", false); err == nil {
		t.Fatalf("webmention SSRF to metadata IP MUST be blocked!")
	}
	if _, err := networkSvc.EnableActivityPub(ctx, adminPC, boot.SiteID, "xingyu"); err != nil {
		t.Fatalf("enable activitypub: %v", err)
	}
	compPkg, err := registrySvc.PublishComponent(ctx, adminPC, registry.PublishComponentInput{
		Namespace:   "community",
		Slug:        "kanban-board",
		Title:       "Kanban Board",
		Semver:      "1.0.0",
		PropsSchema: map[string]any{"type": "object"},
	})
	if err != nil || compPkg.IntegritySHA256 == "" {
		t.Fatalf("publish component: %+v %v", compPkg, err)
	}
	tpl, err := registrySvc.CreateTemplate(ctx, adminPC, "workspace", nil, "adr-tpl", "ADR Template", "Standard ADR", "# ADR: {{topic}}\nDate: {{date}}", []string{"topic", "date"})
	if err != nil {
		t.Fatalf("create template: %v", err)
	}
	instDoc, err := registrySvc.InstantiateTemplate(ctx, adminPC, tpl.ID, boot.SpaceID, "ADR-07 Cache", "adr-07-cache", map[string]string{"topic": "Hybrid Cache"})
	if err != nil || !strings.Contains(instDoc.ContentMarkdown, "Hybrid Cache") {
		t.Fatalf("instantiate template: %+v %v", instDoc, err)
	}
	if err := commerceSvc.RecordUsage(ctx, boot.TenantID, &adminPC.ActorID, "embed_tokens", "rag.embed", 1500, "token", nil); err != nil {
		t.Fatalf("record usage: %v", err)
	}
	usageSum, err := commerceSvc.GetUsageSummary(ctx, adminPC)
	if err != nil || usageSum.Used["embed_tokens"] != 1500 || !usageSum.WithinQuota {
		t.Fatalf("usage summary: %+v %v", usageSum, err)
	}
	if _, err := commerceSvc.RegisterSSOProvider(ctx, adminPC, "oidc", "Okta", "https://example.okta.com", "cid-1", "secret-1", []string{"xingyu.local"}); err != nil {
		t.Fatalf("register sso: %v", err)
	}
	_, scimToken, err := commerceSvc.CreateSCIMToken(ctx, adminPC, "okta-scim")
	if err != nil {
		t.Fatalf("create scim token: %v", err)
	}

	// 12. HTTP Server E2E: MCP 2026-07-28, Public Snapshot, 301 Redirect, JSON Feed, Sitemap, ActivityPub, WebFinger, SCIM 2.0, Stats Flush
	ts := httptest.NewServer(router)
	defer ts.Close()

	// SCIM 2.0 Provisioning via HTTP
	scimReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/scim/v2/Users", bytes.NewBufferString(`{"userName":"alice.scim@xingyu.local","displayName":"Alice SCIM","active":true}`))
	scimReq.Header.Set("Authorization", "Bearer "+scimToken)
	scimResp, err := http.DefaultClient.Do(scimReq)
	if err != nil || scimResp.StatusCode != http.StatusCreated {
		t.Fatalf("SCIM 2.0 user provisioning failed: %v %v", scimResp, err)
	}
	_ = scimResp.Body.Close()

	// ActivityPub WebFinger & Actor JSON-LD
	wfResp, err := http.Get(ts.URL + "/.well-known/webfinger?resource=acct:xingyu@xingyu.local")
	if err != nil || wfResp.StatusCode != http.StatusOK {
		t.Fatalf("webfinger failed: %v %v", wfResp, err)
	}
	_ = wfResp.Body.Close()
	apResp, err := http.Get(ts.URL + "/ap/actors/xingyu")
	if err != nil || apResp.StatusCode != http.StatusOK {
		t.Fatalf("activitypub actor failed: %v %v", apResp, err)
	}
	_ = apResp.Body.Close()

	// MCP 2026-07-28 header consistency check
	badHdrReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"server/discover"}`))
	badHdrReq.Header.Set("Authorization", "Bearer "+boot.AdminPAT)
	badHdrReq.Header.Set("Mcp-Method", "tools/list")
	resp, err := http.DefaultClient.Do(badHdrReq)
	if err != nil || resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on Mcp-Method mismatch, got %v %v", resp, err)
	}
	_ = resp.Body.Close()

	// Publish immutable snapshot + 301 Redirect + RSS + JSON Feed + Sitemap + Lock-Free Stats Flush
	published, err := pubSvc.Publish(ctx, adminPC, pub.PublishInput{
		SiteID:            boot.SiteID,
		DocumentID:        pubDoc.ID,
		DocumentVersionID: *pubDoc.HeadVersionID,
		Slug:              "go-concurrency-guide",
		Visibility:        "public",
	})
	if err != nil {
		t.Fatalf("publish snapshot: %v", err)
	}
	if err := pubSvc.RecordRedirect(ctx, adminPC, boot.SiteID, published.LogicalPublicationID, "old-go-guide", "go-concurrency-guide"); err != nil {
		t.Fatalf("record 301 redirect: %v", err)
	}
	noFollowClient := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	redirResp, err := noFollowClient.Get(ts.URL + "/public/v1/sites/xingyu/posts/old-go-guide")
	if err != nil || redirResp.StatusCode != http.StatusMovedPermanently {
		t.Fatalf("expected 301 redirect on old slug, got %v %v", redirResp, err)
	}
	_ = redirResp.Body.Close()

	for _, ep := range []string{"/public/v1/sites/xingyu/posts/go-concurrency-guide", "/public/v1/sites/xingyu/rss.xml", "/public/v1/sites/xingyu/feed.json", "/public/v1/sites/xingyu/sitemap.xml", "/public/v1/sites/xingyu/llms.txt"} {
		r, err := http.Get(ts.URL + ep)
		if err != nil || r.StatusCode != http.StatusOK {
			t.Fatalf("public endpoint %s failed: %v %v", ep, r, err)
		}
		_ = r.Body.Close()
	}
	flushed, err := statsCol.Flush(ctx, workerPool)
	if err != nil || flushed == 0 {
		t.Fatalf("stats flush failed: flushed=%d err=%v", flushed, err)
	}
	if _, err := pubSvc.SubmitComment(ctx, adminPool, boot.SiteID, boot.TenantID, published.LogicalPublicationID, "Reader", "写得非常透彻！"); err != nil {
		t.Fatalf("submit public comment: %v", err)
	}

	// Blob Magic Bytes guard + Public Publication Blob Whitelist Isolation
	sess, err := blobSvc.CreateUploadSession(ctx, adminPC, "malicious.html")
	if err != nil {
		t.Fatalf("blob session: %v", err)
	}
	if _, err := blobSvc.WriteAndFinalize(ctx, adminPC, sess.ID, strings.NewReader("<html><script>alert(1)</script></html>"), false); err == nil {
		t.Fatalf("expected Magic Bytes guard to reject HTML upload")
	}
	png1x1 := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
		0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00,
		0x0a, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00, 0x00, 0x00, 0x00, 0x49,
		0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
	}
	privBlobSess, err := blobSvc.CreateUploadSession(ctx, adminPC, "private-draft.png")
	if err != nil {
		t.Fatalf("private blob session: %v", err)
	}
	privBlob, err := blobSvc.WriteAndFinalize(ctx, adminPC, privBlobSess.ID, bytes.NewReader(png1x1), false)
	if err != nil {
		t.Fatalf("finalize private blob: %v", err)
	}
	pubBlobSess, err := blobSvc.CreateUploadSession(ctx, adminPC, "public-cover.png")
	if err != nil {
		t.Fatalf("public blob session: %v", err)
	}
	pubBlob, err := blobSvc.WriteAndFinalize(ctx, adminPC, pubBlobSess.ID, bytes.NewReader(png1x1), false)
	if err != nil {
		t.Fatalf("finalize public blob: %v", err)
	}
	imgDoc, err := docSvc.Create(ctx, adminPC, doc.CreateInput{
		SpaceID:         boot.SpaceID,
		Slug:            "post-with-embedded-blob",
		Title:           "图文公开发布附件鉴权验证",
		Summary:         "验证仅已发布文章引用的 Blob 允许匿名只读访问。",
		ContentMarkdown: fmt.Sprintf("# 图文测试\n\n![cover](/api/engine/api/v1/blobs/%s)\n", pubBlob.ID.String()),
		OwnershipType:   "personal",
	})
	if err != nil {
		t.Fatalf("create image doc: %v", err)
	}
	imgPub, err := pubSvc.Publish(ctx, adminPC, pub.PublishInput{
		SiteID:            boot.SiteID,
		DocumentID:        imgDoc.ID,
		DocumentVersionID: *imgDoc.HeadVersionID,
		Slug:              "post-with-embedded-blob",
		Visibility:        "public",
	})
	if err != nil {
		t.Fatalf("publish image doc: %v", err)
	}
	// Private unreferenced blob MUST reject anonymous GET with 401
	privResp, err := http.Get(ts.URL + "/api/v1/blobs/" + privBlob.ID.String())
	if err != nil || privResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on anonymous private blob read, got %v %v", privResp, err)
	}
	_ = privResp.Body.Close()
	// Published embedded blob MUST allow anonymous GET with 200 image/png
	pubBlobResp, err := http.Get(ts.URL + "/api/v1/blobs/" + pubBlob.ID.String())
	if err != nil || pubBlobResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on anonymous published blob read, got %v %v", pubBlobResp, err)
	}
	_ = pubBlobResp.Body.Close()
	// Retracting the post MUST immediately revoke anonymous blob access
	if err := pubSvc.Retract(ctx, adminPC, imgPub.LogicalPublicationID); err != nil {
		t.Fatalf("retract image post: %v", err)
	}
	revokedResp, err := http.Get(ts.URL + "/api/v1/blobs/" + pubBlob.ID.String())
	if err != nil || revokedResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after retracting post, got %v %v", revokedResp, err)
	}
	_ = revokedResp.Body.Close()

	// 13. Reproducible Concurrency Benchmark (50 goroutines × 4 requests = 200 ops each)
	benchSearch := runConcurrentBench(50, 4, func() error {
		_, err := ragSvc.Search(ctx, adminPC, rag.SearchRequest{Query: "PostgreSQL权限隔离", TopK: 10})
		return err
	})
	benchMCP := runConcurrentBench(50, 4, func() error {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Authorization", "Bearer "+boot.AdminPAT)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("status %d", resp.StatusCode)
		}
		return nil
	})
	benchPublic := runConcurrentBench(50, 4, func() error {
		resp, err := http.Get(ts.URL + "/public/v1/sites/xingyu/posts/go-concurrency-guide")
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("status %d", resp.StatusCode)
		}
		return nil
	})
	t.Logf("BENCH_LOCAL_DOCKER (50 conc, 200 ops each):")
	t.Logf("  Hybrid/BM25 ACL Search : P50=%v P95=%v P99=%v errors=%d", benchSearch.P50, benchSearch.P95, benchSearch.P99, benchSearch.Errors)
	t.Logf("  MCP 2026-07-28 HTTP    : P50=%v P95=%v P99=%v errors=%d", benchMCP.P50, benchMCP.P95, benchMCP.P99, benchMCP.Errors)
	t.Logf("  Public Snapshot GET    : P50=%v P95=%v P99=%v errors=%d", benchPublic.P50, benchPublic.P95, benchPublic.P99, benchPublic.Errors)
	if benchSearch.Errors > 0 || benchMCP.Errors > 0 || benchPublic.Errors > 0 {
		t.Fatalf("benchmark encountered errors: search=%d mcp=%d pub=%d", benchSearch.Errors, benchMCP.Errors, benchPublic.Errors)
	}
}

type benchStats struct {
	P50    time.Duration
	P95    time.Duration
	P99    time.Duration
	Errors int
}

func runConcurrentBench(concurrency, itersPerWorker int, fn func() error) benchStats {
	total := concurrency * itersPerWorker
	latencies := make([]time.Duration, 0, total)
	var mu sync.Mutex
	var errs int
	var wg sync.WaitGroup
	wg.Add(concurrency)
	for w := 0; w < concurrency; w++ {
		go func() {
			defer wg.Done()
			for i := 0; i < itersPerWorker; i++ {
				st := time.Now()
				err := fn()
				d := time.Since(st)
				mu.Lock()
				if err != nil {
					errs++
				} else {
					latencies = append(latencies, d)
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	pct := func(p float64) time.Duration {
		if len(latencies) == 0 {
			return 0
		}
		idx := int(float64(len(latencies)-1) * p)
		return latencies[idx]
	}
	return benchStats{P50: pct(0.50), P95: pct(0.95), P99: pct(0.99), Errors: errs}
}

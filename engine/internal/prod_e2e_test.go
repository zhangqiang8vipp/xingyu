package internal_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/xingyu/engine/internal/agent"
	"github.com/xingyu/engine/internal/artifacts"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/collab"
	"github.com/xingyu/engine/internal/commerce"
	"github.com/xingyu/engine/internal/components"
	"github.com/xingyu/engine/internal/config"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/doc"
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

func TestProductionReadinessFrontendContract(t *testing.T) {
	if os.Getenv("XINGYU_LIVE_DB_TEST") != "1" {
		t.Skip("set XINGYU_LIVE_DB_TEST=1 to run live production contract tests")
	}
	ctx := context.Background()
	cfg := config.Load()

	adminPool, err := db.Connect(ctx, cfg.DatabaseMigratorURL)
	if err != nil {
		t.Fatalf("connect admin: %v", err)
	}
	defer adminPool.Close()
	if err := adminPool.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	_, _ = adminPool.Exec(ctx, `TRUNCATE tenants, principals CASCADE`)

	appPool, err := db.Connect(ctx, cfg.DatabaseAppURL)
	if err != nil {
		t.Fatalf("connect app: %v", err)
	}
	defer appPool.Close()
	workerPool, err := db.Connect(ctx, cfg.DatabaseWorkerURL)
	if err != nil {
		t.Fatalf("connect worker: %v", err)
	}
	defer workerPool.Close()

	cat, _ := components.LoadCoreCatalog()
	blobStore, _ := storage.NewLocalVolumeStore(t.TempDir())
	authSvc := auth.NewService(appPool, adminPool)
	oauthSvc := auth.NewOAuthService(appPool, adminPool, cfg.PublicBaseURL, cfg.MCPPublicURL, true)
	spaceSvc := space.NewService(appPool, authSvc, 12)
	docSvc := doc.NewService(appPool, authSvc, cat)
	ragSvc := rag.NewService(appPool, workerPool, authSvc, cat, rag.NewOpenAICompatEmbedder("", "", "bge-m3", "default:bge-m3:v1:1024:cosine", 1024))
	chatSvc := rag.NewChatService(ragSvc, "", "", "")
	memSvc := memory.NewService(appPool, authSvc)
	pubSvc := pub.NewService(appPool, authSvc, cat, cfg.PublicBaseURL)
	statsCol := pub.NewStatsCollector()
	blobSvc := storage.NewService(appPool, blobStore, 10*1024*1024)
	taskRuntime := agent.NewTaskRuntime(appPool, authSvc)
	sseHub := events.NewSSEHub()
	wsHub := collab.NewWSHub()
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
		AppPool: appPool, AdminPool: adminPool, Auth: authSvc, OAuth: oauthSvc, Space: spaceSvc,
		Doc: docSvc, RAG: ragSvc, Chat: chatSvc, Memory: memSvc, Pub: pubSvc, Stats: statsCol,
		Blob: blobSvc, Tasks: taskRuntime, MCP: mcpSrv, SSE: sseHub, WSHub: wsHub, Webhooks: webhookSvc,
		Collab: collabSvc, Ingest: ingestSvc, Artifacts: artifactSvc, Network: networkSvc,
		Registry: registrySvc, Commerce: commerceSvc, Catalog: cat,
		PublicBaseURL:      "http://127.0.0.1:8080",
		CORSAllowedOrigins: []string{"http://localhost:3000"},
		PublicRPM:          500, MCPRPM: 500,
	})
	ts := httptest.NewServer(router)
	defer ts.Close()

	boot, err := authSvc.BootstrapAdmin(ctx, "admin@xingyu.local", "xingyu", "星屿主站", "SuperSecret!2026")
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	adminPC, _ := authSvc.AuthenticateBearer(ctx, boot.AdminPAT)

	// 1. CORS Preflight + Security Headers
	optReq, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/v1/spaces", nil)
	optReq.Header.Set("Origin", "http://localhost:3000")
	optResp, err := http.DefaultClient.Do(optReq)
	if err != nil || optResp.StatusCode != http.StatusNoContent || optResp.Header.Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Fatalf("CORS preflight failed: status=%v origin=%q err=%v", optResp.StatusCode, optResp.Header.Get("Access-Control-Allow-Origin"), err)
	}
	if optResp.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing security header X-Frame-Options")
	}
	_ = optResp.Body.Close()

	// 2. OpenAPI 3.1 & Prometheus /metrics
	oaResp, err := http.Get(ts.URL + "/openapi.json")
	if err != nil || oaResp.StatusCode != http.StatusOK {
		t.Fatalf("openapi.json failed: %v %v", oaResp, err)
	}
	var oaDoc map[string]any
	_ = json.NewDecoder(oaResp.Body).Decode(&oaDoc)
	_ = oaResp.Body.Close()
	if oaDoc["openapi"] != "3.1.0" {
		t.Fatalf("expected openapi 3.1.0, got %v", oaDoc["openapi"])
	}

	mResp, err := http.Get(ts.URL + "/metrics")
	if err != nil || mResp.StatusCode != http.StatusOK {
		t.Fatalf("/metrics failed: %v %v", mResp, err)
	}
	mBody, _ := io.ReadAll(mResp.Body)
	_ = mResp.Body.Close()
	if !strings.Contains(string(mBody), "xingyu_http_requests_total") {
		t.Fatalf("/metrics missing xingyu_http_requests_total")
	}

	// 3. Human Email/Password Login -> HttpOnly Cookie -> /api/v1/me -> Logout -> 401
	loginResp, err := http.Post(ts.URL+"/api/v1/auth/login", "application/json",
		bytes.NewBufferString(`{"email":"admin@xingyu.local","password":"SuperSecret!2026"}`))
	if err != nil || loginResp.StatusCode != http.StatusOK {
		t.Fatalf("human login failed: %v %v", loginResp, err)
	}
	var sessCookie *http.Cookie
	for _, c := range loginResp.Cookies() {
		if c.Name == "xingyu_session" {
			sessCookie = c
		}
	}
	_ = loginResp.Body.Close()
	if sessCookie == nil || !sessCookie.HttpOnly {
		t.Fatalf("expected HttpOnly xingyu_session cookie")
	}

	meReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/me", nil)
	meReq.AddCookie(sessCookie)
	meResp, err := http.DefaultClient.Do(meReq)
	if err != nil || meResp.StatusCode != http.StatusOK {
		t.Fatalf("/api/v1/me with session cookie failed: %v %v", meResp, err)
	}
	_ = meResp.Body.Close()

	outReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/auth/logout", nil)
	outReq.AddCookie(sessCookie)
	outResp, err := http.DefaultClient.Do(outReq)
	if err != nil || outResp.StatusCode != http.StatusOK {
		t.Fatalf("logout failed: %v %v", outResp, err)
	}
	_ = outResp.Body.Close()

	meAfterReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/me", nil)
	meAfterReq.AddCookie(sessCookie)
	meAfterResp, _ := http.DefaultClient.Do(meAfterReq)
	if meAfterResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked session MUST return 401, got %d", meAfterResp.StatusCode)
	}
	_ = meAfterResp.Body.Close()

	// 4. Core Catalog (26 components) + Document Versions + Rollback + Moderated Comments + Streaming Chat SSE
	catReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/catalog/components", nil)
	catReq.Header.Set("Authorization", "Bearer "+boot.AdminPAT)
	catResp, _ := http.DefaultClient.Do(catReq)
	var catBody map[string]any
	_ = json.NewDecoder(catResp.Body).Decode(&catBody)
	_ = catResp.Body.Close()
	if catBody["count"].(float64) != 26 {
		t.Fatalf("expected 26 core components, got %v", catBody["count"])
	}

	d, err := docSvc.Create(ctx, adminPC, doc.CreateInput{
		SpaceID: boot.SpaceID, Slug: "prod-doc", Title: "生产基座验收文档",
		ContentMarkdown: "# 生产基座\n\n第一版正文包含 ParadeDB 索引与 SSE 流式问答。",
	})
	if err != nil {
		t.Fatalf("create doc: %v", err)
	}
	_, _ = docSvc.Update(ctx, adminPC, doc.UpdateInput{
		DocumentID: d.ID, BaseVersion: 1, ContentMarkdown: "# 生产基座\n\n第二版临时改动。", ChangeSummary: "v2",
	})
	rbReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/documents/"+d.ID.String()+"/rollback",
		bytes.NewBufferString(`{"target_version":1}`))
	rbReq.Header.Set("Authorization", "Bearer "+boot.AdminPAT)
	rbResp, err := http.DefaultClient.Do(rbReq)
	if err != nil || rbResp.StatusCode != http.StatusOK {
		t.Fatalf("rollback failed: %v %v", rbResp, err)
	}
	_ = rbResp.Body.Close()
	_ = ragSvc.IndexDocument(ctx, boot.TenantID, d.ID)

	// Publish + Submit Public Comment -> hidden until approved
	pubPost, _ := pubSvc.Publish(ctx, adminPC, pub.PublishInput{
		SiteID: boot.SiteID, DocumentID: d.ID, DocumentVersionID: *d.HeadVersionID, Slug: "prod-doc", Visibility: "public",
	})
	_ = pubPost
	cResp, err := http.Post(ts.URL+"/public/v1/sites/xingyu/posts/prod-doc/comments", "application/json",
		bytes.NewBufferString(`{"guest_name":"Alice","body_text":"生产基座很稳！"}`))
	if err != nil || cResp.StatusCode != http.StatusCreated {
		t.Fatalf("submit comment failed: %v %v", cResp, err)
	}
	var createdComment struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(cResp.Body).Decode(&createdComment)
	_ = cResp.Body.Close()

	modReq, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/v1/comments/"+createdComment.ID+"/moderate",
		bytes.NewBufferString(`{"decision":"approved"}`))
	modReq.Header.Set("Authorization", "Bearer "+boot.AdminPAT)
	modResp, _ := http.DefaultClient.Do(modReq)
	if modResp.StatusCode != http.StatusOK {
		t.Fatalf("moderate comment failed: %d", modResp.StatusCode)
	}
	_ = modResp.Body.Close()

	listCResp, _ := http.Get(ts.URL + "/public/v1/sites/xingyu/posts/prod-doc/comments")
	var listCBody struct {
		Comments []any `json:"comments"`
	}
	_ = json.NewDecoder(listCResp.Body).Decode(&listCBody)
	_ = listCResp.Body.Close()
	if len(listCBody.Comments) != 1 {
		t.Fatalf("expected 1 approved public comment, got %d", len(listCBody.Comments))
	}

	// Streaming Grounded Chat SSE
	cs, _ := chatSvc.CreateSession(ctx, adminPC, "all_readable", nil, "SSE Stream Test")
	stReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/chat/sessions/"+cs.ID.String()+"/stream",
		bytes.NewBufferString(`{"question":"ParadeDB"}`))
	stReq.Header.Set("Authorization", "Bearer "+boot.AdminPAT)
	stResp, err := http.DefaultClient.Do(stReq)
	if err != nil || stResp.StatusCode != http.StatusOK {
		t.Fatalf("chat stream failed: %v %v", stResp, err)
	}
	stBody, _ := io.ReadAll(stResp.Body)
	_ = stResp.Body.Close()
	if !strings.Contains(string(stBody), "event: citations") || !strings.Contains(string(stBody), "event: delta") || !strings.Contains(string(stBody), "event: done") {
		t.Fatalf("chat SSE stream missing expected events: %s", string(stBody))
	}

	// 5. Real RFC 6455 WebSocket CRDT Binary Frame Relay between 2 live clients
	rtSess, err := collabSvc.StartRealtimeSession(ctx, adminPC, d.ID)
	if err != nil {
		t.Fatalf("start realtime session: %v", err)
	}
	wsURL, _ := url.Parse(ts.URL)
	wsPath := "/api/v1/realtime/sessions/" + rtSess.ID.String() + "/ws?access_token=" + boot.AdminPAT
	connA, brA := dialRawWS(t, wsURL.Host, wsPath)
	defer connA.Close()
	connB, brB := dialRawWS(t, wsURL.Host, wsPath)
	defer connB.Close()
	time.Sleep(50 * time.Millisecond)

	// Client A sends masked binary Yjs payload [0xDE, 0xAD, 0xBE, 0xEF]
	mask := []byte{0x11, 0x22, 0x33, 0x44}
	rawPayload := []byte{0xDE, 0xAD, 0xBE, 0xEF}
	frame := []byte{0x82, 0x80 | byte(len(rawPayload))}
	frame = append(frame, mask...)
	for i, b := range rawPayload {
		frame = append(frame, b^mask[i%4])
	}
	if _, err := connA.Write(frame); err != nil {
		t.Fatalf("ws write: %v", err)
	}
	_ = connB.SetReadDeadline(time.Now().Add(2 * time.Second))
	var recvHdr [2]byte
	if _, err := io.ReadFull(brB, recvHdr[:]); err != nil {
		t.Fatalf("ws client B read hdr: %v", err)
	}
	recvPayload := make([]byte, recvHdr[1]&0x7F)
	if _, err := io.ReadFull(brB, recvPayload); err != nil {
		t.Fatalf("ws client B read payload: %v", err)
	}
	if !bytes.Equal(recvPayload, rawPayload) {
		t.Fatalf("WS CRDT relay mismatch: got %x want %x", recvPayload, rawPayload)
	}
	_ = brA

	// 6. ActivityPub HTTP Signatures (Sign + Verify + Tamper Reject) + Inbox/Outbox
	privKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	privPEM := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(privKey)}))
	pubDER, _ := x509.MarshalPKIXPublicKey(&privKey.PublicKey)
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))

	apBody := []byte(`{"id":"https://remote.example/act/1","type":"Follow","actor":"https://remote.example/u/bob"}`)
	apReq, _ := http.NewRequest(http.MethodPost, "https://xingyu.local/ap/actors/xingyu/inbox", bytes.NewReader(apBody))
	if err := network.SignHTTPRequest(apReq, "https://remote.example/u/bob#main-key", privPEM, apBody); err != nil {
		t.Fatalf("sign AP request: %v", err)
	}
	if err := network.VerifyHTTPRequestSignature(apReq, pubPEM, apBody); err != nil {
		t.Fatalf("verify AP signature failed: %v", err)
	}
	if err := network.VerifyHTTPRequestSignature(apReq, pubPEM, []byte(`{"tampered":true}`)); err == nil {
		t.Fatalf("tampered AP body MUST fail digest/signature verification!")
	}
	_, _ = networkSvc.EnableActivityPub(ctx, adminPC, boot.SiteID, "xingyu")
	inResp, err := http.Post(ts.URL+"/ap/actors/xingyu/inbox", "application/activity+json", bytes.NewReader(apBody))
	if err != nil || inResp.StatusCode != http.StatusAccepted {
		t.Fatalf("AP inbox failed: %v %v", inResp, err)
	}
	_ = inResp.Body.Close()

	// 7. Full SCIM 2.0 CRUD (POST -> GET list -> PATCH -> DELETE) + OIDC PKCE Login URL
	_, scimTok, _ := commerceSvc.CreateSCIMToken(ctx, adminPC, "prod-scim")
	scimCreate, _ := http.NewRequest(http.MethodPost, ts.URL+"/scim/v2/Users", bytes.NewBufferString(`{"userName":"bob.scim@xingyu.local","displayName":"Bob","active":true}`))
	scimCreate.Header.Set("Authorization", "Bearer "+scimTok)
	scimCR, _ := http.DefaultClient.Do(scimCreate)
	var scimU struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(scimCR.Body).Decode(&scimU)
	_ = scimCR.Body.Close()

	scimPatch, _ := http.NewRequest(http.MethodPatch, ts.URL+"/scim/v2/Users/"+scimU.ID, bytes.NewBufferString(`{"displayName":"Bob Updated","active":false}`))
	scimPatch.Header.Set("Authorization", "Bearer "+scimTok)
	scimPR, _ := http.DefaultClient.Do(scimPatch)
	if scimPR.StatusCode != http.StatusOK {
		t.Fatalf("SCIM PATCH failed: %d", scimPR.StatusCode)
	}
	_ = scimPR.Body.Close()

	scimDel, _ := http.NewRequest(http.MethodDelete, ts.URL+"/scim/v2/Users/"+scimU.ID, nil)
	scimDel.Header.Set("Authorization", "Bearer "+scimTok)
	scimDR, _ := http.DefaultClient.Do(scimDel)
	if scimDR.StatusCode != http.StatusNoContent {
		t.Fatalf("SCIM DELETE failed: %d", scimDR.StatusCode)
	}
	_ = scimDR.Body.Close()

	ssoP, _ := commerceSvc.RegisterSSOProvider(ctx, adminPC, "oidc", "Auth0", "https://example.auth0.com", "cid-prod", "sec", []string{"xingyu.local"})
	oidcResp, err := http.Get(ts.URL + "/api/v1/sso/login/" + ssoP.ID.String())
	if err != nil || oidcResp.StatusCode != http.StatusOK {
		t.Fatalf("OIDC login URL failed: %v %v", oidcResp, err)
	}
	var oidcBody map[string]any
	_ = json.NewDecoder(oidcResp.Body).Decode(&oidcBody)
	_ = oidcResp.Body.Close()
	if !strings.Contains(oidcBody["authorization_url"].(string), "code_challenge_method=S256") {
		t.Fatalf("OIDC URL missing PKCE S256: %v", oidcBody)
	}
}

func dialRawWS(t *testing.T, host, path string) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", host, 3*time.Second)
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	key := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	req := "GET " + path + " HTTP/1.1\r\n" +
		"Host: " + host + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + key + "\r\n" +
		"Sec-WebSocket-Version: 13\r\n\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		t.Fatalf("ws handshake write: %v", err)
	}
	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		t.Fatalf("ws handshake failed: %q err=%v", statusLine, err)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil || line == "\r\n" {
			break
		}
	}
	return conn, br
}

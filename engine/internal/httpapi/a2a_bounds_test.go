package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func a2aInvoke(t *testing.T, r *Router, pc *domain.PrincipalContext, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/a2a", bytes.NewBufferString(body))
	r.handleA2A(rec, req, pc)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("invalid json response: %v body=%s", err, rec.Body.String())
	}
	return rec, out
}

func a2aErrCode(out map[string]any) (int, string) {
	obj, _ := out["error"].(map[string]any)
	if obj == nil {
		return 0, ""
	}
	code, _ := obj["code"].(float64)
	msg, _ := obj["message"].(string)
	return int(code), msg
}

func a2aPC(profiles ...string) *domain.PrincipalContext {
	return &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ActorType:    "user",
		ToolProfiles: profiles,
	}
}

func a2aSendBody(body string, parts []map[string]any, contextID string, metadata map[string]any) string {
	if parts == nil {
		parts = []map[string]any{{"kind": "text", "text": body}}
	}
	msg := map[string]any{"parts": parts}
	if contextID != "" {
		msg["contextId"] = contextID
	}
	if metadata != nil {
		msg["metadata"] = metadata
	}
	raw, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "message/send",
		"params": map[string]any{"message": msg},
	})
	return string(raw)
}

func TestA2AConstantsAndHelperBounds(t *testing.T) {
	if a2aBodyMaxBytes != 64000 {
		t.Fatalf("a2aBodyMaxBytes = %d, want 64000", a2aBodyMaxBytes)
	}
	if a2aAgentHandleMaxBytes != 64 {
		t.Fatalf("a2aAgentHandleMaxBytes = %d, want 64", a2aAgentHandleMaxBytes)
	}
	if got, ok := normalizeA2AToAgent("  @Writer "); !ok || got != "writer" {
		t.Fatalf("normalizeA2AToAgent @Writer = %q, %v", got, ok)
	}
	if got, ok := normalizeA2AToAgent("   "); !ok || got != "" {
		t.Fatalf("blank to_agent should be empty: %q, %v", got, ok)
	}
	for _, bad := range []string{"@", "writer,other", "writer other", "writer\tother", "writer\nother", strings.Repeat("a", 65), "writer\x01"} {
		if _, ok := normalizeA2AToAgent(bad); ok {
			t.Fatalf("to_agent %q should be rejected", bad)
		}
	}
	if _, ok := normalizeA2AToAgent(strings.Repeat("a", 64)); !ok {
		t.Fatalf("64-byte to_agent should be accepted")
	}
	if !validA2ARoomKey("TrustmoreVulnerabilityFix") || !validA2ARoomKey(strings.Repeat("a", roomKeyMaxBytes)) {
		t.Fatalf("valid room keys rejected")
	}
	for _, bad := range []string{"", strings.Repeat("a", roomKeyMaxBytes+1), "bad\x07room", "bad\nroom"} {
		if validA2ARoomKey(bad) {
			t.Fatalf("room key %q should be rejected", bad)
		}
	}
}

func TestA2ASendBoundsBeforeDB(t *testing.T) {
	r := &Router{}
	pc := a2aPC("reader", "writer")

	// Overlong single-part text -> -32602 before any DB access.
	rec, out := a2aInvoke(t, r, pc, a2aSendBody(strings.Repeat("a", a2aBodyMaxBytes+1), nil, "xingyu", nil))
	if code, msg := a2aErrCode(out); code != -32602 || msg != "message text too long (max 64000 bytes)" {
		t.Fatalf("overlong body -> %d %q", code, msg)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("missing no-store: %q", rec.Header().Get("Cache-Control"))
	}

	// Multi-part text whose joined length exceeds the cap -> same error.
	bigPart := map[string]any{"kind": "text", "text": strings.Repeat("a", 40000)}
	_, out = a2aInvoke(t, r, pc, a2aSendBody("", []map[string]any{bigPart, bigPart}, "xingyu", nil))
	if code, msg := a2aErrCode(out); code != -32602 || msg != "message text too long (max 64000 bytes)" {
		t.Fatalf("multi-part overlong body -> %d %q", code, msg)
	}

	// Exactly 64000 bytes passes validation and reaches the nil-pool guard.
	_, out = a2aInvoke(t, r, pc, a2aSendBody(strings.Repeat("a", a2aBodyMaxBytes), nil, "xingyu", nil))
	if code, msg := a2aErrCode(out); code != -32000 || msg != "db unavailable" {
		t.Fatalf("exact cap should pass bounds: %d %q", code, msg)
	}

	// Invalid recipient metadata -> -32602.
	for _, bad := range []string{"@", "writer,other", "writer other", strings.Repeat("a", 65)} {
		_, out = a2aInvoke(t, r, pc, a2aSendBody("hello", nil, "xingyu", map[string]any{"to_agent": bad}))
		if code, msg := a2aErrCode(out); code != -32602 || msg != "metadata.to_agent must be an agent handle" {
			t.Fatalf("to_agent %q -> %d %q", bad, code, msg)
		}
	}
	// Valid recipient passes validation and reaches the nil-pool guard.
	_, out = a2aInvoke(t, r, pc, a2aSendBody("hello", nil, "xingyu", map[string]any{"to_agent": "@Writer"}))
	if code, msg := a2aErrCode(out); code != -32000 || msg != "db unavailable" {
		t.Fatalf("valid to_agent should pass: %d %q", code, msg)
	}

	// Invalid room keys -> -32602.
	for _, bad := range []string{strings.Repeat("a", roomKeyMaxBytes+1), "bad\x07room"} {
		_, out = a2aInvoke(t, r, pc, a2aSendBody("hello", nil, bad, nil))
		if code, msg := a2aErrCode(out); code != -32602 || msg != "contextId must be a room key of at most 128 bytes without control characters" {
			t.Fatalf("contextId %q -> %d %q", bad, code, msg)
		}
	}

	// Reader profile cannot send even with a valid payload.
	_, out = a2aInvoke(t, r, a2aPC("reader"), a2aSendBody("hello", nil, "xingyu", nil))
	if code, msg := a2aErrCode(out); code != -32001 || msg != "writer profile required" {
		t.Fatalf("reader send -> %d %q", code, msg)
	}
}

func TestA2ATaskMethodsValidationAndNoErrorLeak(t *testing.T) {
	r := &Router{}
	writer := a2aPC("writer")
	reader := a2aPC("reader")
	randomID := uuid.New().String()

	_, out := a2aInvoke(t, r, writer, `{"jsonrpc":"2.0","id":2,"method":"tasks/get","params":{"id":"not-a-uuid"}}`)
	if code, msg := a2aErrCode(out); code != -32602 || msg != "invalid task id" {
		t.Fatalf("tasks/get bad id -> %d %q", code, msg)
	}
	_, out = a2aInvoke(t, r, writer, `{"jsonrpc":"2.0","id":3,"method":"tasks/get","params":{"id":"`+randomID+`"}}`)
	if code, msg := a2aErrCode(out); code != -32000 || msg != "db unavailable" {
		t.Fatalf("tasks/get nil pool -> %d %q", code, msg)
	}

	_, out = a2aInvoke(t, r, reader, `{"jsonrpc":"2.0","id":4,"method":"tasks/cancel","params":{"id":"`+randomID+`"}}`)
	if code, msg := a2aErrCode(out); code != -32001 || msg != "writer profile required" {
		t.Fatalf("reader cancel -> %d %q", code, msg)
	}
	_, out = a2aInvoke(t, r, writer, `{"jsonrpc":"2.0","id":5,"method":"tasks/cancel","params":{"id":"bad"}}`)
	if code, msg := a2aErrCode(out); code != -32602 || msg != "invalid task id" {
		t.Fatalf("cancel bad id -> %d %q", code, msg)
	}
	_, out = a2aInvoke(t, r, writer, `{"jsonrpc":"2.0","id":6,"method":"tasks/cancel","params":{"id":"`+randomID+`"}}`)
	if code, msg := a2aErrCode(out); code != -32000 || msg != "db unavailable" {
		t.Fatalf("cancel nil pool -> %d %q", code, msg)
	}

	// parse error / invalid request keep JSON-RPC shapes
	_, out = a2aInvoke(t, r, writer, `{`)
	if code, _ := a2aErrCode(out); code != -32700 {
		t.Fatalf("parse error -> %d", code)
	}
	_, out = a2aInvoke(t, r, writer, `{"jsonrpc":"1.0","id":7,"method":"tasks/get","params":{}}`)
	if code, _ := a2aErrCode(out); code != -32600 {
		t.Fatalf("invalid request -> %d", code)
	}
}

func TestA2AAdapterSecurityInvariants(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		return string(b)
	}
	src := read("a2a.go")
	auth := read("a2a_auth.go")
	router := read("router.go")

	// Internal DB errors must never be echoed to A2A callers.
	for name, body := range map[string]string{"a2a.go": src, "a2a_auth.go": auth} {
		if strings.Contains(body, "err.Error()") || strings.Contains(body, "qerr.Error()") {
			t.Fatalf("%s leaks raw error strings", name)
		}
	}
	if strings.Contains(src, "(metadata->>'canceled')::boolean") {
		t.Fatalf("unsafe boolean cast of metadata.canceled still present")
	}
	if !strings.Contains(src, "LOWER(COALESCE(metadata->>'canceled', '')) IN ('true', 't', '1', 'yes', 'on')") {
		t.Fatalf("safe canceled parsing missing")
	}
	if !strings.Contains(src, `writeA2ADBError(w, rpc.ID, `) {
		t.Fatalf("A2A DB errors should go through writeA2ADBError")
	}

	// All three DB paths authorize the room for human callers.
	sendStart := strings.Index(src, `case "message/send":`)
	getStart := strings.Index(src, `case "tasks/get":`)
	cancelStart := strings.Index(src, `case "tasks/cancel":`)
	defaultStart := cancelStart + strings.Index(src[cancelStart:], "\n\tdefault:")
	if !(sendStart >= 0 && getStart > sendStart && cancelStart > getStart && defaultStart > cancelStart) {
		t.Fatalf("unexpected handler layout")
	}
	sendBlock := src[sendStart:getStart]
	getBlock := src[getStart:cancelStart]
	cancelBlock := src[cancelStart:defaultStart]
	for name, block := range map[string]string{"message/send": sendBlock, "tasks/get": getBlock, "tasks/cancel": cancelBlock} {
		if !strings.Contains(block, "authorizeA2ARoomTx(req.Context(), tx, pc, room)") {
			t.Fatalf("%s must call authorizeA2ARoomTx", name)
		}
	}

	// message/send validates bounds before nil AppPool guard and inserts A2A-tagged dispatch rows.
	if !(strings.Index(sendBlock, "len(body) > a2aBodyMaxBytes") < strings.Index(sendBlock, "r.svc.AppPool == nil")) {
		t.Fatalf("body cap must be checked before DB pool guard")
	}
	if !strings.Contains(sendBlock, `'a2a'`) || !strings.Contains(sendBlock, `'{"source":"a2a"}'::jsonb`) {
		t.Fatalf("message/send insert must keep A2A tag columns")
	}

	// tasks/get and tasks/cancel only address A2A-created dispatch cards.
	scope := `AND kind = 'dispatch' AND from_agent = 'a2a' AND COALESCE(metadata->>'source', '') = 'a2a'`
	if got := strings.Count(src, scope); got != 2 {
		t.Fatalf("A2A scope filter occurrences = %d, want 2", got)
	}
	if !strings.Contains(getBlock, "authorizeA2ARoomTx") {
		t.Fatalf("tasks/get must authorize the returned room")
	}
	// tasks/cancel locks + authorizes before updating.
	for _, needle := range []string{
		"SELECT room FROM agent_room_messages",
		"FOR UPDATE",
		"authorizeA2ARoomTx(req.Context(), tx, pc, room)",
		"UPDATE agent_room_messages",
		"SET status = 'failed'",
	} {
		if !strings.Contains(cancelBlock, needle) {
			t.Fatalf("tasks/cancel missing %q", needle)
		}
	}
	if !(strings.Index(cancelBlock, "FOR UPDATE") < strings.Index(cancelBlock, "authorizeA2ARoomTx") &&
		strings.Index(cancelBlock, "authorizeA2ARoomTx") < strings.Index(cancelBlock, "UPDATE agent_room_messages")) {
		t.Fatalf("tasks/cancel must SELECT ... FOR UPDATE, authorize, then UPDATE")
	}

	// Shared helper semantics.
	for _, needle := range []string{
		"a2aBodyMaxBytes        = 64000",
		"a2aAgentHandleMaxBytes = 64",
		"errA2ARoomForbidden = errors.New(\"not a member of this room's project\")",
		"SELECT workspace_id FROM agent_room_projects WHERE room = $1",
		"SELECT owner_principal_id FROM workspaces WHERE id = $1",
		"SELECT role FROM acl_grants",
		"grant_status = 'active' AND revoked_at IS NULL",
		"pc.ActorType != \"user\"",
		`writeA2AError(w, id, -32003, "not a member of this room's project")`,
		`writeA2AError(w, id, -32000, "internal error")`,
	} {
		if !strings.Contains(auth, needle) {
			t.Fatalf("a2a_auth.go missing %q", needle)
		}
	}
	if !strings.Contains(router, `r.mux.HandleFunc("POST /a2a", r.withAuth(r.handleA2A))`) {
		t.Fatalf("POST /a2a must stay behind withAuth")
	}
}

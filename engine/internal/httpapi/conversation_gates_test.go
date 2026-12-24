package httpapi

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestConversationGatesValidationBeforeDB(t *testing.T) {
	r := &Router{}
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		Scopes:       map[string]bool{"knowledge:read": true, "knowledge:write": true},
		ToolProfiles: []string{"writer"},
		RequestID:    "req-gate-test",
	}

	// Bad status query param on GET /gates
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/conversations/"+uuid.NewString()+"/gates?status=bogus", nil)
	reqList.SetPathValue("id", uuid.NewString())
	recList := httptest.NewRecorder()
	r.listConversationGates(recList, reqList, pc)
	if recList.Code != http.StatusBadRequest {
		t.Fatalf("bad status code = %d, want 400", recList.Code)
	}

	// Invalid gate UUID on POST /resolve
	reqBadID := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/"+uuid.NewString()+"/gates/not-a-uuid/resolve", bytes.NewBufferString(`{"resolution":"允许一次"}`))
	reqBadID.SetPathValue("id", uuid.NewString())
	reqBadID.SetPathValue("gateID", "not-a-uuid")
	recBadID := httptest.NewRecorder()
	r.resolveConversationGate(recBadID, reqBadID, pc)
	if recBadID.Code != http.StatusBadRequest {
		t.Fatalf("bad gate id code = %d, want 400", recBadID.Code)
	}

	// Empty resolution
	reqEmpty := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/"+uuid.NewString()+"/gates/"+uuid.NewString()+"/resolve", bytes.NewBufferString(`{"resolution":"  "}`))
	reqEmpty.SetPathValue("id", uuid.NewString())
	reqEmpty.SetPathValue("gateID", uuid.NewString())
	recEmpty := httptest.NewRecorder()
	r.resolveConversationGate(recEmpty, reqEmpty, pc)
	if recEmpty.Code != http.StatusBadRequest {
		t.Fatalf("empty resolution code = %d, want 400", recEmpty.Code)
	}

	// Overlong resolution (>120 runes)
	reqLong := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/"+uuid.NewString()+"/gates/"+uuid.NewString()+"/resolve", bytes.NewBufferString(`{"resolution":"`+strings.Repeat("x", 121)+`"}`))
	reqLong.SetPathValue("id", uuid.NewString())
	reqLong.SetPathValue("gateID", uuid.NewString())
	recLong := httptest.NewRecorder()
	r.resolveConversationGate(recLong, reqLong, pc)
	if recLong.Code != http.StatusBadRequest {
		t.Fatalf("overlong resolution code = %d, want 400", recLong.Code)
	}
	if got := recLong.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
}

func TestResolveConversationGateRequiresWriterProfile(t *testing.T) {
	r := &Router{}
	reader := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		Scopes:       map[string]bool{"knowledge:read": true, "knowledge:write": true, "admin": true},
		ToolProfiles: []string{"reader"},
		RequestID:    "req-gate-reader",
	}
	// Even a reader-profile token holding knowledge:write/admin scopes must not resolve a gate
	// (consistent with REST task actions and MCP conversation_task gate_resolve).
	req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/"+uuid.NewString()+"/gates/not-a-uuid/resolve", bytes.NewBufferString(`{"resolution":"允许一次"}`))
	req.SetPathValue("id", uuid.NewString())
	req.SetPathValue("gateID", "not-a-uuid")
	rec := httptest.NewRecorder()
	r.resolveConversationGate(rec, req, reader)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reader resolve code = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "writer profile required") {
		t.Fatalf("reader resolve body = %s, want writer profile required", rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	// Writer guard must run before path/body validation: malformed gate id + malformed JSON is 403.
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/"+uuid.NewString()+"/gates/"+uuid.NewString()+"/resolve", bytes.NewBufferString("{"))
	reqBad.SetPathValue("id", uuid.NewString())
	reqBad.SetPathValue("gateID", uuid.NewString())
	recBad := httptest.NewRecorder()
	r.resolveConversationGate(recBad, reqBad, reader)
	if recBad.Code != http.StatusForbidden || !strings.Contains(recBad.Body.String(), "writer profile required") {
		t.Fatalf("reader malformed resolve code = %d body=%s, want 403 writer profile required", recBad.Code, recBad.Body.String())
	}
}

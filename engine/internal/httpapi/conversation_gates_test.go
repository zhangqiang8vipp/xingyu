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
		TenantID:  uuid.New(),
		ActorID:   uuid.New(),
		Scopes:    map[string]bool{"knowledge:read": true, "knowledge:write": true},
		RequestID: "req-gate-test",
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
}

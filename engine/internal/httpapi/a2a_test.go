package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestA2AAgentCardAndStateMapping(t *testing.T) {
	r := &Router{svc: Services{PublicBaseURL: "https://mcp.example.test"}}
	card := r.a2aAgentCard()
	if card["url"] != "https://mcp.example.test/a2a" {
		t.Fatalf("unexpected url: %v", card["url"])
	}
	if card["name"] != "XINGYU" {
		t.Fatalf("unexpected name: %v", card["name"])
	}
	if got := mapTaskStateToA2A("claimed", false); got != "working" {
		t.Fatalf("claimed -> %q", got)
	}
	if got := mapTaskStateToA2A("done", false); got != "completed" {
		t.Fatalf("done -> %q", got)
	}
	if got := mapTaskStateToA2A("blocked", false); got != "input-required" {
		t.Fatalf("blocked -> %q", got)
	}
	if got := mapTaskStateToA2A("failed", true); got != "canceled" {
		t.Fatalf("canceled -> %q", got)
	}
}

func TestA2ARPCValidation(t *testing.T) {
	r := &Router{}
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer"},
	}

	// Unknown method -> -32601
	rec := httptest.NewRecorder()
	r.handleA2A(rec, httptest.NewRequest(http.MethodPost, "/a2a", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"unknown/op","params":{}}`)), pc)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	errObj, _ := out["error"].(map[string]any)
	if int(errObj["code"].(float64)) != -32601 {
		t.Fatalf("expected -32601, got %v", out)
	}

	// Empty message text -> -32602
	rec2 := httptest.NewRecorder()
	r.handleA2A(rec2, httptest.NewRequest(http.MethodPost, "/a2a", bytes.NewBufferString(`{"jsonrpc":"2.0","id":2,"method":"message/send","params":{"message":{"parts":[{"kind":"text","text":"   "}]}}}`)), pc)
	var out2 map[string]any
	_ = json.Unmarshal(rec2.Body.Bytes(), &out2)
	errObj2, _ := out2["error"].(map[string]any)
	if int(errObj2["code"].(float64)) != -32602 {
		t.Fatalf("expected -32602, got %v", out2)
	}
}

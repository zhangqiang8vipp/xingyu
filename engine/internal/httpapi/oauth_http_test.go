package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/auth"
)

func TestOAuthDiscoveryAndErrorContract(t *testing.T) {
	oauthSvc := auth.NewOAuthService(nil, nil, "https://zhangwansen.click", "https://mcp.zhangwansen.click/mcp", true)
	r := NewRouter(Services{
		OAuth:         oauthSvc,
		PublicBaseURL: "https://zhangwansen.click",
	})

	// PRM must point at the actual MCP host, not the site host.
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-protected-resource/mcp", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("PRM status = %d body=%s", rec.Code, rec.Body.String())
	}
	var prm map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &prm); err != nil {
		t.Fatal(err)
	}
	if prm["resource"] != "https://mcp.zhangwansen.click/mcp" {
		t.Fatalf("PRM resource = %v", prm["resource"])
	}

	// 401 challenge must advertise the mcp-host metadata URL.
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("mcp unauth status = %d body=%s", rec.Code, rec.Body.String())
	}
	challenge := rec.Header().Get("WWW-Authenticate")
	if !strings.Contains(challenge, `resource_metadata="https://mcp.zhangwansen.click/.well-known/oauth-protected-resource/mcp"`) {
		t.Fatalf("WWW-Authenticate = %q", challenge)
	}
	var oe map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &oe)
	if oe["error"] != "invalid_token" {
		t.Fatalf("401 error body = %v", oe)
	}

	// Token errors must use RFC 6749 string error shape, not the API envelope.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader("grant_type=password"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("token status = %d body=%s", rec.Code, rec.Body.String())
	}
	var tokErr map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &tokErr)
	if tokErr["error"] != "unsupported_grant_type" {
		t.Fatalf("token error = %v", tokErr)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("token Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
}

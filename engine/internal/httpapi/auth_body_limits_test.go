package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/security"
)

// TestNoInlineMaxBytesReaderDecoderRemains guards the §118 cleanup: handlers
// that wrapped req.Body in their own 64 KiB http.MaxBytesReader and fed it to
// json.NewDecoder now go through decodeRequiredJSONBody, so an oversized body
// is reported as 413 instead of 400 `invalid JSON`.
func TestNoInlineMaxBytesReaderDecoderRemains(t *testing.T) {
	files := []string{
		"router.go", "router_v2.go", "router_parity.go", "router_e2ee.go",
		"studio.go", "webhooks.go", "middleware.go",
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		if strings.Contains(string(src), "json.NewDecoder(http.MaxBytesReader(") {
			t.Errorf("%s still decodes a body through json.NewDecoder(http.MaxBytesReader(...))", f)
		}
	}
	src, err := os.ReadFile("router_v2.go")
	if err != nil {
		t.Fatalf("read router_v2.go: %v", err)
	}
	if strings.Contains(string(src), "req.Body = http.MaxBytesReader(w, req.Body, 64*1024)") {
		t.Error("router_v2.go still wraps req.Body in a manual 64 KiB MaxBytesReader")
	}
}

func TestJSONBodyTooLarge(t *testing.T) {
	oversized := decodeRequiredJSONBody(strings.NewReader(strings.Repeat("a", 65<<10)), 64<<10, &optionalBodyProbe{})
	if oversized == nil || !jsonBodyTooLarge(oversized) {
		t.Fatalf("oversized decode err = %v, want jsonBodyTooLarge=true", oversized)
	}
	malformed := decodeRequiredJSONBody(strings.NewReader("{"), 64<<10, &optionalBodyProbe{})
	if malformed == nil || jsonBodyTooLarge(malformed) {
		t.Fatalf("malformed decode err = %v, want jsonBodyTooLarge=false", malformed)
	}
	if jsonBodyTooLarge(errors.New("boom")) {
		t.Fatal("plain error must not be reported as too large")
	}
}

func TestOAuthJSONBodyErrorMapping(t *testing.T) {
	malformed := decodeRequiredJSONBody(strings.NewReader(`{"client_name":`), 64<<10, &optionalBodyProbe{})
	wrapped := oauthJSONBodyError("invalid_client_metadata", malformed)
	var oe *auth.OAuthError
	if !errors.As(wrapped, &oe) {
		t.Fatalf("wrapped = %T, want *auth.OAuthError", wrapped)
	}
	if oe.Status != http.StatusBadRequest || oe.Code != "invalid_client_metadata" || oe.Description != "invalid JSON" {
		t.Fatalf("wrapped = %+v, want 400 invalid_client_metadata / invalid JSON", oe)
	}

	oversized := decodeRequiredJSONBody(strings.NewReader(strings.Repeat("a", 65<<10)), 64<<10, &optionalBodyProbe{})
	if oversized == nil {
		t.Fatal("oversized decode unexpectedly succeeded")
	}
	got := oauthJSONBodyError("invalid_client_metadata", oversized)
	var ae *domain.AppError
	if !errors.As(got, &ae) || ae.HTTPStatus != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized wrapped = %v, want passthrough *domain.AppError 413", got)
	}
}

type oauthErrorBody struct {
	Code        string `json:"error"`
	Description string `json:"error_description"`
}

func TestOAuthRegisterSeparatesParseErrorsFromService(t *testing.T) {
	r := &Router{
		mux:          http.NewServeMux(),
		oauthLimiter: security.NewRateLimiter(600),
		authLimiter:  security.NewRateLimiter(600),
	}
	r.registerParityRoutes()
	r.registerExtendedRoutes()
	cases := []struct {
		name     string
		path     string
		body     string
		status   int
		wantCode string
		wantDesc string
	}{
		{"register malformed", "/oauth/register", `{"client_name":`, http.StatusBadRequest, "invalid_client_metadata", "invalid JSON"},
		{"register oversized", "/oauth/register", strings.Repeat("a", 65<<10), http.StatusRequestEntityTooLarge, "invalid_request", "request body too large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			r.mux.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.status, rec.Body.String())
			}
			var out oauthErrorBody
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatalf("decode oauth error: %v (%s)", err, rec.Body.String())
			}
			if out.Code != tc.wantCode || out.Description != tc.wantDesc {
				t.Fatalf("got code=%q desc=%q, want code=%q desc=%q", out.Code, out.Description, tc.wantCode, tc.wantDesc)
			}
		})
	}
}

func TestLoginAndRegisterSeparateParseErrorsFromService(t *testing.T) {
	r := &Router{
		mux:          http.NewServeMux(),
		oauthLimiter: security.NewRateLimiter(600),
		authLimiter:  security.NewRateLimiter(600),
	}
	r.registerParityRoutes()
	r.registerExtendedRoutes()
	cases := []struct {
		name    string
		path    string
		body    string
		status  int
		wantMsg string
	}{
		{"login malformed", "/api/v1/auth/login", `{"email":`, http.StatusBadRequest, "invalid JSON"},
		{"login wrong type", "/api/v1/auth/login", `{"email":123}`, http.StatusBadRequest, "invalid JSON"},
		{"login oversized", "/api/v1/auth/login", strings.Repeat("a", 65<<10), http.StatusRequestEntityTooLarge, "request body too large"},
		{"register malformed", "/api/v1/auth/register", `{"email":`, http.StatusBadRequest, "invalid JSON"},
		{"register oversized", "/api/v1/auth/register", strings.Repeat("a", 65<<10), http.StatusRequestEntityTooLarge, "request body too large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			r.mux.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.status, rec.Body.String())
			}
			if got := decodeBodyConsistencyError(t, rec); got != tc.wantMsg {
				t.Fatalf("message = %q, want %q", got, tc.wantMsg)
			}
		})
	}
}

package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCORSSSENullOriginScopedWithoutCredentials(t *testing.T) {
	r := &Router{
		svc: Services{
			CORSAllowedOrigins: []string{"https://zhangwansen.click", "http://localhost:3000"},
		},
	}

	// 1) OPTIONS preflight on SSE stream with Origin: null -> allowed WITHOUT credentials
	reqOpt := httptest.NewRequest(http.MethodOptions, "/api/v1/events/stream?room=xingyu&for_agent=doubao-app", nil)
	reqOpt.Header.Set("Origin", "null")
	reqOpt.Header.Set("Access-Control-Request-Method", "GET")
	reqOpt.Header.Set("Access-Control-Request-Headers", "Authorization, Cache-Control, Accept")
	recOpt := httptest.NewRecorder()
	if handled := r.applyCORS(recOpt, reqOpt); !handled {
		t.Fatalf("expected OPTIONS preflight to be handled")
	}
	if recOpt.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recOpt.Code)
	}
	if got := recOpt.Header().Get("Access-Control-Allow-Origin"); got != "null" {
		t.Fatalf("ACAO = %q, want %q", got, "null")
	}
	if got := recOpt.Header().Get("Access-Control-Allow-Credentials"); got != "" {
		t.Fatalf("ACAC must be empty for Origin: null, got %q", got)
	}
	if got := recOpt.Header().Get("Access-Control-Allow-Methods"); got != "GET, OPTIONS" {
		t.Fatalf("ACAM = %q, want GET, OPTIONS", got)
	}
	if got := recOpt.Header().Get("Access-Control-Allow-Headers"); got != "Accept, Authorization, Cache-Control, Last-Event-ID, traceparent" {
		t.Fatalf("ACAH = %q, want Accept, Authorization, Cache-Control, Last-Event-ID, traceparent", got)
	}
	if got := recOpt.Header().Get("Vary"); got != "Origin" {
		t.Fatalf("Vary = %q, want Origin", got)
	}

	// 2) GET on SSE stream with Origin: null -> ACAO: null, NO ACAC
	reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/events/stream?room=xingyu&for_agent=doubao-app", nil)
	reqGet.Header.Set("Origin", "null")
	recGet := httptest.NewRecorder()
	if handled := r.applyCORS(recGet, reqGet); handled {
		t.Fatalf("GET should not short-circuit")
	}
	if got := recGet.Header().Get("Access-Control-Allow-Origin"); got != "null" {
		t.Fatalf("GET ACAO = %q, want %q", got, "null")
	}
	if got := recGet.Header().Get("Access-Control-Allow-Credentials"); got != "" {
		t.Fatalf("GET ACAC must be empty for Origin: null, got %q", got)
	}

	// 2b) OPTIONS & GET on /api/v1/war-room/rooms (auto-discovery) with Origin: null -> allowed WITHOUT credentials
	for _, method := range []string{http.MethodOptions, http.MethodGet} {
		req := httptest.NewRequest(method, "/api/v1/war-room/rooms?for_agent=doubao-app&status=active", nil)
		req.Header.Set("Origin", "null")
		rec := httptest.NewRecorder()
		r.applyCORS(rec, req)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "null" {
			t.Fatalf("%s /api/v1/war-room/rooms ACAO = %q, want null", method, got)
		}
		if got := rec.Header().Get("Access-Control-Allow-Credentials"); got != "" {
			t.Fatalf("%s /api/v1/war-room/rooms ACAC must be empty, got %q", method, got)
		}
	}

	// 3) Non-SSE routes with Origin: null MUST NOT receive CORS headers
	for _, tc := range []struct{ method, path string }{
		{http.MethodOptions, "/api/v1/conversations"},
		{http.MethodPost, "/api/v1/events/stream"},
		{http.MethodGet, "/api/v1/documents"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Origin", "null")
		rec := httptest.NewRecorder()
		r.applyCORS(rec, req)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("%s %s with Origin: null unexpectedly set ACAO=%q", tc.method, tc.path, got)
		}
		if got := rec.Header().Get("Access-Control-Allow-Credentials"); got != "" {
			t.Fatalf("%s %s with Origin: null unexpectedly set ACAC=%q", tc.method, tc.path, got)
		}
	}

	// 4) Untrusted non-null origin on SSE stream MUST NOT receive CORS headers
	reqEvil := httptest.NewRequest(http.MethodOptions, "/api/v1/events/stream", nil)
	reqEvil.Header.Set("Origin", "https://untrusted.example")
	recEvil := httptest.NewRecorder()
	r.applyCORS(recEvil, reqEvil)
	if got := recEvil.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("untrusted origin unexpectedly set ACAO=%q", got)
	}
}

package httpapi

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMutationBodyExempt(t *testing.T) {
	cases := []struct {
		method string
		path   string
		want   bool
	}{
		{"PUT", "/api/v1/blobs/abc/content", true},
		{"PUT", "/api/v1/blobs/abc/content/", true},
		{"PUT", "/api/v1/blobs/abc", false},
		{"PUT", "/api/v1/pages/home", true},
		{"PUT", "/api/v1/tenant/members/abc", false},
		{"POST", "/mcp", true},
		{"POST", "/mcp/", true},
		{"POST", "/mcp/public", true},
		{"POST", "/api/v1/documents", true},
		{"PATCH", "/api/v1/documents/abc", true},
		{"PATCH", "/api/v1/documents", false},
		{"POST", "/api/v1/documents/abc/patch", true},
		{"POST", "/api/v1/documents/abc/rollback", false},
		{"POST", "/api/v1/ingest/obsidian", true},
		{"POST", "/api/v1/ingest/url", false},
		{"POST", "/public/v1/views/home", true},
		{"POST", "/api/v1/artifacts", true},
		{"POST", "/api/v1/registry/components", true},
		{"POST", "/api/v1/templates", true},
		{"POST", "/api/v1/templates/abc/instantiate", false},
		{"POST", "/api/v1/e2ee/chunks", true},
		{"POST", "/api/v1/e2ee/embed", true},
		{"POST", "/api/v1/e2ee/rotate-batch", true},
		{"POST", "/api/v1/e2ee/keys", false},
		{"POST", "/api/v1/pats", false},
		{"POST", "/api/v1/conversations", false},
		{"PATCH", "/api/v1/conversations/abc", false},
		{"DELETE", "/api/v1/conversations/abc", false},
		{"GET", "/api/v1/documents", false},
	}
	for _, tc := range cases {
		if got := mutationBodyExempt(tc.method, tc.path); got != tc.want {
			t.Errorf("mutationBodyExempt(%s %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

func newBodyLimitRouter() (*Router, *bool, *error) {
	called := new(bool)
	readErr := new(error)
	r := &Router{metrics: NewMetrics(), mux: http.NewServeMux()}
	r.mux.HandleFunc("POST /api/v1/pats", func(w http.ResponseWriter, req *http.Request) {
		*called = true
		_, err := io.ReadAll(req.Body)
		*readErr = err
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusCreated)
	})
	r.mux.HandleFunc("PUT /api/v1/blobs/{id}/content", func(w http.ResponseWriter, req *http.Request) {
		*called = true
		_, err := io.ReadAll(req.Body)
		*readErr = err
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusCreated)
	})
	return r, called, readErr
}

func TestMutationBodyLimitRejectsDeclaredOverflow(t *testing.T) {
	r, called, _ := newBodyLimitRouter()
	body := bytes.Repeat([]byte("a"), defaultMaxMutationBodyBytes+1)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/pats", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413, body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "request body must be at most 1048576 bytes") {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
	if *called {
		t.Fatal("handler must not run when declared body exceeds the cap")
	}
}

func TestMutationBodyLimitAcceptsExactCap(t *testing.T) {
	r, called, readErr := newBodyLimitRouter()
	body := bytes.Repeat([]byte("a"), defaultMaxMutationBodyBytes)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/pats", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", rec.Code)
	}
	if !*called || *readErr != nil {
		t.Fatalf("called=%v readErr=%v", *called, *readErr)
	}
}

func TestMutationBodyLimitBoundsChunkedBody(t *testing.T) {
	r, called, readErr := newBodyLimitRouter()
	body := bytes.Repeat([]byte("a"), defaultMaxMutationBodyBytes+1)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/pats", io.NopCloser(bytes.NewReader(body)))
	req.ContentLength = -1
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 from handler read error", rec.Code)
	}
	if !*called || *readErr == nil || !strings.Contains((*readErr).Error(), "request body too large") {
		t.Fatalf("called=%v readErr=%v", *called, *readErr)
	}
}

func TestMutationBodyLimitExemptRouteBypassesCap(t *testing.T) {
	r, called, readErr := newBodyLimitRouter()
	body := bytes.Repeat([]byte("a"), defaultMaxMutationBodyBytes+1)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/blobs/abc/content", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", rec.Code)
	}
	if !*called || *readErr != nil {
		t.Fatalf("called=%v readErr=%v", *called, *readErr)
	}
}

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
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/messages", func(w http.ResponseWriter, req *http.Request) {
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
	req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/c1/messages", bytes.NewReader(body))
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
	req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/c1/messages", bytes.NewReader(body))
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
	req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/c1/messages", io.NopCloser(bytes.NewReader(body)))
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

func TestCompactMutationRoute(t *testing.T) {
	cases := []struct {
		method string
		path   string
		want   bool
	}{
		{"POST", "/api/v1/pats", true},
		{"DELETE", "/api/v1/pats/abc", true},
		{"POST", "/api/v1/agents", true},
		{"PATCH", "/api/v1/agents/helper", true},
		{"DELETE", "/api/v1/agents/helper/", true},
		{"POST", "/api/v1/search", true},
		{"GET", "/api/v1/search", false},
		{"PUT", "/api/v1/features/chat_v2", true},
		{"POST", "/api/v1/rooms/heartbeat", true},
		{"POST", "/api/v1/rooms/relay_poll", true},
		{"POST", "/api/v1/war-room/read", true},
		{"POST", "/api/v1/war-room/presence", true},
		{"POST", "/api/v1/war-room/invite", true},
		{"POST", "/api/v1/war-room/claim", true},
		{"DELETE", "/api/v1/war-room/rooms/main", true},
		{"POST", "/api/v1/war-room/rewind", false},
		{"POST", "/api/v1/war-room/stream", false},
		{"POST", "/api/v1/workflow-templates", true},
		{"PATCH", "/api/v1/workflow-templates/abc", true},
		{"POST", "/api/v1/workflow-templates/abc/apply", true},
		{"POST", "/api/v1/conversations", true},
		{"PATCH", "/api/v1/conversations/abc", true},
		{"DELETE", "/api/v1/conversations/abc", true},
		{"POST", "/api/v1/conversations/abc/messages", false},
		{"PATCH", "/api/v1/conversations/abc/messages/m1", false},
		{"POST", "/api/v1/conversations/abc/messages/m1/retract", true},
		{"POST", "/api/v1/conversations/abc/messages/m1/claim", true},
		{"POST", "/api/v1/conversations/abc/read", true},
		{"DELETE", "/api/v1/conversations/abc/read", true},
		{"PATCH", "/api/v1/conversations/abc/preferences", true},
		{"POST", "/api/v1/conversations/abc/digest", true},
		{"POST", "/api/v1/conversations/abc/members", true},
		{"PATCH", "/api/v1/conversations/abc/members/m1", true},
		{"DELETE", "/api/v1/conversations/abc/members/m1", true},
		{"POST", "/api/v1/conversations/abc/transfer-owner", true},
		{"POST", "/api/v1/conversations/abc/leave", true},
		{"POST", "/api/v1/conversations/abc/dissolve", true},
		{"POST", "/api/v1/conversations/abc/invites", true},
		{"DELETE", "/api/v1/conversations/abc/invites/i1", true},
		{"POST", "/api/v1/conversations/abc/join-requests/r1/approve", true},
		{"POST", "/api/v1/conversations/abc/join-requests/r1/reject", true},
		{"GET", "/api/v1/conversations/abc/join-requests", false},
		{"POST", "/api/v1/conversation-invites/tok/join", true},
		{"GET", "/api/v1/conversation-invites/tok", false},
		{"POST", "/api/v1/blobs/upload-sessions", true},
		{"PUT", "/api/v1/blobs/abc/content", false},
		{"POST", "/api/v1/spaces", true},
		{"PATCH", "/api/v1/spaces/abc", true},
		{"DELETE", "/api/v1/spaces/abc", true},
		{"POST", "/api/v1/spaces/abc/acl", true},
		{"PUT", "/api/v1/tenant/members/p1", true},
		{"DELETE", "/api/v1/tenant/members/p1", true},
		{"POST", "/api/v1/notifications/read-all", true},
		{"POST", "/api/v1/notifications/n1/read", true},
		{"POST", "/api/v1/invitations", true},
		{"POST", "/api/v1/invitations/accept", true},
		{"POST", "/api/v1/webhooks", true},
		{"PATCH", "/api/v1/webhooks/w1", true},
		{"DELETE", "/api/v1/webhooks/w1", true},
		{"POST", "/api/v1/webhooks/w1/deliveries/d1/retry", true},
		{"POST", "/api/v1/webhooks/w1/test", true},
		{"POST", "/api/v1/organizations", true},
		{"PATCH", "/api/v1/organizations/o1/members/m1", true},
		{"DELETE", "/api/v1/organizations/o1/teams/t1", true},
		{"POST", "/api/v1/categories", true},
		{"DELETE", "/api/v1/categories/c1", true},
		{"POST", "/api/v1/contacts/requests", true},
		{"POST", "/api/v1/contacts/c1/accept", true},
		{"POST", "/api/v1/contacts/c1/reject", true},
		{"PATCH", "/api/v1/contacts/c1", true},
		{"DELETE", "/api/v1/contacts/c1", true},
		{"GET", "/api/v1/contacts", false},
		{"POST", "/api/v1/documents/d1/rollback", true},
		{"POST", "/api/v1/documents/d1/proposals", false},
		{"POST", "/api/v1/documents/d1/relations", true},
		{"POST", "/api/v1/documents/d1/reanchor", true},
		{"POST", "/api/v1/documents/d1/preview-links", true},
		{"PATCH", "/api/v1/documents/d1", false},
		{"POST", "/api/v1/conflicts/c1/resolve", true},
		{"PATCH", "/api/v1/comments/c1/moderate", true},
		{"POST", "/api/v1/ops/outbox/dead-letters/d1/requeue", true},
		{"POST", "/api/v1/memories", false},
		{"POST", "/api/v1/annotations", false},
		{"POST", "/api/v1/verifications", false},
		{"POST", "/api/v1/export", false},
		{"POST", "/api/v1/ingest/url", false},
		{"POST", "/api/v1/chat/sessions", false},
		{"POST", "/public/v1/sites/h/posts/s/comments", false},
		{"POST", "/ap/actors/a/inbox", false},
		{"POST", "/api/v1/templates/t1/instantiate", false},
		{"POST", "/api/v1/auth/login", false},
		{"POST", "/mcp", false},
	}
	for _, tc := range cases {
		if got := compactMutationRoute(tc.method, tc.path); got != tc.want {
			t.Errorf("compactMutationRoute(%s %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
	for _, tc := range cases {
		wantLimit := int64(defaultMaxMutationBodyBytes)
		if tc.want {
			wantLimit = compactMutationBodyBytes
		}
		if got := mutationBodyLimitFor(tc.method, tc.path); got != wantLimit {
			t.Errorf("mutationBodyLimitFor(%s %s) = %d, want %d", tc.method, tc.path, got, wantLimit)
		}
	}
}

func TestCompactMutationBodyLimitRejectsDeclaredOverflow(t *testing.T) {
	r, called, _ := newBodyLimitRouter()
	body := bytes.Repeat([]byte("a"), compactMutationBodyBytes+1)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/pats", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413, body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "request body must be at most 65536 bytes") {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
	if *called {
		t.Fatal("handler must not run when declared body exceeds the compact cap")
	}
}

func TestCompactMutationBodyLimitAcceptsExactCap(t *testing.T) {
	r, called, readErr := newBodyLimitRouter()
	body := bytes.Repeat([]byte("a"), compactMutationBodyBytes)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/pats", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201, body=%s", rec.Code, rec.Body.String())
	}
	if !*called || *readErr != nil {
		t.Fatalf("called=%v readErr=%v", *called, *readErr)
	}
}

func TestCompactMutationBodyLimitBoundsChunkedBody(t *testing.T) {
	r, called, readErr := newBodyLimitRouter()
	body := bytes.Repeat([]byte("a"), compactMutationBodyBytes+1)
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

func TestContentRouteKeepsGenericMutationCap(t *testing.T) {
	r, called, readErr := newBodyLimitRouter()
	body := bytes.Repeat([]byte("a"), compactMutationBodyBytes+1)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/c1/messages", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (64 KiB+1 must pass on generic 1 MiB routes), body=%s", rec.Code, rec.Body.String())
	}
	if !*called || *readErr != nil {
		t.Fatalf("called=%v readErr=%v", *called, *readErr)
	}
	// The same route still rejects bodies above the generic 1 MiB ceiling.
	big := bytes.Repeat([]byte("a"), defaultMaxMutationBodyBytes+1)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/conversations/c1/messages", bytes.NewReader(big))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "at most 1048576 bytes") {
		t.Fatalf("status = %d body=%s, want 413 1048576", rec.Code, rec.Body.String())
	}
}

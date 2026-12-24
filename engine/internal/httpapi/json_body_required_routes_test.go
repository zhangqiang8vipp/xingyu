package httpapi

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// TestNoLimitReaderJSONDecoderRemains guards the §117 cleanup: handlers that
// decode a required JSON body must go through decodeRequiredJSONBody so an
// oversized body is rejected with 413 instead of being truncated into a
// misleading 400 `invalid JSON`.
func TestNoLimitReaderJSONDecoderRemains(t *testing.T) {
	files := []string{
		"conversations.go", "contacts.go", "rooms.go", "router.go",
		"router_v2.go", "tenant_members.go", "conversation_preferences.go",
	}
	const needle = "json.NewDecoder(io.LimitReader("
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		if strings.Contains(string(src), needle) {
			t.Errorf("%s still decodes a body through %s", f, needle)
		}
	}
}

func TestDecodeJSONBodyMapsMaxBytesReaderTo413(t *testing.T) {
	decoders := map[string]func(io.Reader, int64, any) error{
		"optional": decodeOptionalJSONBody,
		"required": decodeRequiredJSONBody,
	}
	for name, decode := range decoders {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			capped := http.MaxBytesReader(rec, io.NopCloser(strings.NewReader(strings.Repeat("x", 64))), 16)
			err := decode(capped, 1<<20, &optionalBodyProbe{})
			var appErr *domain.AppError
			if !errors.As(err, &appErr) {
				t.Fatalf("err = %v, want *domain.AppError", err)
			}
			if appErr.HTTPStatus != http.StatusRequestEntityTooLarge || appErr.Message != "request body too large" {
				t.Fatalf("got status=%d message=%q, want 413 \"request body too large\"", appErr.HTTPStatus, appErr.Message)
			}
		})
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

func TestDecodeJSONBodyKeepsReadErrorsAs400(t *testing.T) {
	for name, decode := range map[string]func(io.Reader, int64, any) error{
		"optional": decodeOptionalJSONBody,
		"required": decodeRequiredJSONBody,
	} {
		t.Run(name, func(t *testing.T) {
			err := decode(brokenReader{}, 1<<20, &optionalBodyProbe{})
			var appErr *domain.AppError
			if !errors.As(err, &appErr) {
				t.Fatalf("err = %v, want *domain.AppError", err)
			}
			if appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "invalid JSON" {
				t.Fatalf("got status=%d message=%q, want 400 \"invalid JSON\"", appErr.HTTPStatus, appErr.Message)
			}
		})
	}
}

func TestDecodeTenantMemberInputSeparatesParseErrors(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		wantCode int
		wantMsg  string
	}{
		{"malformed json", `{"role":`, http.StatusBadRequest, "invalid JSON"},
		{"empty body", ``, http.StatusBadRequest, "invalid JSON"},
		{"array json", `["x"]`, http.StatusBadRequest, "invalid JSON"},
		{"oversized", strings.Repeat("x", 16*1024+1), http.StatusRequestEntityTooLarge, "request body too large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, "/api/v1/tenant/members/x", strings.NewReader(tc.body))
			_, err := decodeTenantMemberInput(req)
			var appErr *domain.AppError
			if !errors.As(err, &appErr) {
				t.Fatalf("err = %v, want *domain.AppError", err)
			}
			if appErr.HTTPStatus != tc.wantCode || appErr.Message != tc.wantMsg {
				t.Fatalf("got status=%d message=%q, want %d %q", appErr.HTTPStatus, appErr.Message, tc.wantCode, tc.wantMsg)
			}
		})
	}
}

func TestParseConversationPreferencesSeparatesParseErrors(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		wantCode int
		wantMsg  string
	}{
		{"malformed json", `{"pinned":`, http.StatusBadRequest, "invalid JSON"},
		{"empty body", ``, http.StatusBadRequest, "invalid JSON"},
		{"oversized", strings.Repeat("x", 4*1024+1), http.StatusRequestEntityTooLarge, "request body too large"},
		{"empty object reaches field validation", `{}`, http.StatusBadRequest, "pinned or notify_muted is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseConversationPreferences(strings.NewReader(tc.body))
			var appErr *domain.AppError
			if !errors.As(err, &appErr) {
				t.Fatalf("err = %v, want *domain.AppError", err)
			}
			if appErr.HTTPStatus != tc.wantCode || appErr.Message != tc.wantMsg {
				t.Fatalf("got status=%d message=%q, want %d %q", appErr.HTTPStatus, appErr.Message, tc.wantCode, tc.wantMsg)
			}
		})
	}
}

func TestConversationHandlersSeparateParseErrorsBeforeDB(t *testing.T) {
	type handlerFn func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext)
	cases := []struct {
		name     string
		method   string
		path     string
		pv       map[string]string
		handler  handlerFn
		body     string
		wantCode int
		wantMsg  string
	}{
		// createAgentProfile — 1 MiB ceiling.
		{"createAgentProfile malformed", http.MethodPost, "/api/v1/agents", nil,
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.createAgentProfile(w, req, pc)
			},
			`{"handle":`, http.StatusBadRequest, "invalid JSON"},
		{"createAgentProfile oversized", http.MethodPost, "/api/v1/agents", nil,
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.createAgentProfile(w, req, pc)
			},
			strings.Repeat("x", 1<<20+1), http.StatusRequestEntityTooLarge, "request body too large"},
		{"createAgentProfile empty object reaches handle validation", http.MethodPost, "/api/v1/agents", nil,
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.createAgentProfile(w, req, pc)
			},
			`{}`, http.StatusBadRequest, "handle must be 1-32 lowercase letters, digits, or . _ - (not starting with punctuation)"},

		// updateAgentProfile — 1 MiB ceiling.
		{"updateAgentProfile malformed", http.MethodPatch, "/api/v1/agents/bad!", map[string]string{"handle": "bad!"},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.updateAgentProfile(w, req, pc)
			},
			`{"display_name":`, http.StatusBadRequest, "invalid JSON"},
		{"updateAgentProfile oversized", http.MethodPatch, "/api/v1/agents/bad!", map[string]string{"handle": "bad!"},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.updateAgentProfile(w, req, pc)
			},
			strings.Repeat("x", 1<<20+1), http.StatusRequestEntityTooLarge, "request body too large"},
		{"updateAgentProfile empty object reaches handle validation", http.MethodPatch, "/api/v1/agents/bad!", map[string]string{"handle": "bad!"},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.updateAgentProfile(w, req, pc)
			},
			`{}`, http.StatusBadRequest, "invalid agent handle"},

		// createConversation — 64 KiB ceiling.
		{"createConversation malformed", http.MethodPost, "/api/v1/conversations", nil,
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.createConversation(w, req, pc)
			},
			`{"kind":`, http.StatusBadRequest, "invalid JSON"},
		{"createConversation oversized", http.MethodPost, "/api/v1/conversations", nil,
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.createConversation(w, req, pc)
			},
			strings.Repeat("x", 64*1024+1), http.StatusRequestEntityTooLarge, "request body too large"},
		{"createConversation bad kind reaches kind validation", http.MethodPost, "/api/v1/conversations", nil,
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.createConversation(w, req, pc)
			},
			`{"kind":"bogus"}`, http.StatusBadRequest, "kind must be dm, group, or room"},

		// postConversationMessage — 256 KiB ceiling.
		{"postConversationMessage malformed", http.MethodPost, "/api/v1/conversations/x/messages", map[string]string{"id": uuid.NewString()},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.postConversationMessage(w, req, pc)
			},
			`{"body":`, http.StatusBadRequest, "invalid JSON"},
		{"postConversationMessage oversized", http.MethodPost, "/api/v1/conversations/x/messages", map[string]string{"id": uuid.NewString()},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.postConversationMessage(w, req, pc)
			},
			strings.Repeat("x", 256*1024+1), http.StatusRequestEntityTooLarge, "request body too large"},
		{"postConversationMessage empty object reaches body validation", http.MethodPost, "/api/v1/conversations/x/messages", map[string]string{"id": uuid.NewString()},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.postConversationMessage(w, req, pc)
			},
			`{}`, http.StatusBadRequest, "body is required"},

		// editConversationMessage — 256 KiB ceiling.
		{"editConversationMessage malformed", http.MethodPatch, "/api/v1/conversations/x/messages/y", map[string]string{"messageID": uuid.NewString()},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.editConversationMessage(w, req, pc)
			},
			`{"body":`, http.StatusBadRequest, "invalid JSON"},
		{"editConversationMessage oversized", http.MethodPatch, "/api/v1/conversations/x/messages/y", map[string]string{"messageID": uuid.NewString()},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.editConversationMessage(w, req, pc)
			},
			strings.Repeat("x", 256*1024+1), http.StatusRequestEntityTooLarge, "request body too large"},
		{"editConversationMessage empty object reaches body validation", http.MethodPatch, "/api/v1/conversations/x/messages/y", map[string]string{"messageID": uuid.NewString()},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.editConversationMessage(w, req, pc)
			},
			`{}`, http.StatusBadRequest, "body is required"},

		// addConversationMembers — 32 KiB ceiling.
		{"addConversationMembers malformed", http.MethodPost, "/api/v1/conversations/x/members", nil,
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.addConversationMembers(w, req, pc)
			},
			`{"members":`, http.StatusBadRequest, "invalid JSON"},
		{"addConversationMembers oversized", http.MethodPost, "/api/v1/conversations/x/members", nil,
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.addConversationMembers(w, req, pc)
			},
			strings.Repeat("x", 32*1024+1), http.StatusRequestEntityTooLarge, "request body too large"},
		{"addConversationMembers empty object reaches member validation", http.MethodPost, "/api/v1/conversations/x/members", nil,
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.addConversationMembers(w, req, pc)
			},
			`{}`, http.StatusBadRequest, "no valid members"},

		// renameConversation — 16 KiB ceiling.
		{"renameConversation malformed", http.MethodPatch, "/api/v1/conversations/x", map[string]string{"id": uuid.NewString()},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.renameConversation(w, req, pc)
			},
			`{"title":`, http.StatusBadRequest, "invalid JSON"},
		{"renameConversation oversized", http.MethodPatch, "/api/v1/conversations/x", map[string]string{"id": uuid.NewString()},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.renameConversation(w, req, pc)
			},
			strings.Repeat("x", 16*1024+1), http.StatusRequestEntityTooLarge, "request body too large"},
		{"renameConversation empty object reaches field validation", http.MethodPatch, "/api/v1/conversations/x", map[string]string{"id": uuid.NewString()},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.renameConversation(w, req, pc)
			},
			`{}`, http.StatusBadRequest, "title, auto_digest, announcement, description, avatar_url, model, organization_id, muted_all, slow_mode_seconds, or archived is required"},

		// transferConversationOwner — 4 KiB ceiling.
		{"transferConversationOwner malformed", http.MethodPost, "/api/v1/conversations/x/transfer-owner", map[string]string{"id": uuid.NewString()},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.transferConversationOwner(w, req, pc)
			},
			`{"member_id":`, http.StatusBadRequest, "invalid JSON"},
		{"transferConversationOwner oversized", http.MethodPost, "/api/v1/conversations/x/transfer-owner", map[string]string{"id": uuid.NewString()},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.transferConversationOwner(w, req, pc)
			},
			strings.Repeat("x", 4*1024+1), http.StatusRequestEntityTooLarge, "request body too large"},
		{"transferConversationOwner empty object reaches member validation", http.MethodPost, "/api/v1/conversations/x/transfer-owner", map[string]string{"id": uuid.NewString()},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.transferConversationOwner(w, req, pc)
			},
			`{}`, http.StatusBadRequest, "member_id is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &Router{}
			pc := templateTestPC("knowledge:read", "knowledge:write")
			pc.ToolProfiles = []string{"writer"}
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			for k, v := range tc.pv {
				req.SetPathValue(k, v)
			}
			rec := httptest.NewRecorder()
			tc.handler(r, rec, req, pc)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.wantCode, rec.Body.String())
			}
			if got := decodeBodyConsistencyError(t, rec); got != tc.wantMsg {
				t.Fatalf("message = %q, want %q", got, tc.wantMsg)
			}
		})
	}
}

func TestContactAndRoomHandlersSeparateParseErrorsBeforeDB(t *testing.T) {
	type handlerFn func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext)
	cases := []struct {
		name     string
		method   string
		path     string
		pv       map[string]string
		handler  handlerFn
		body     string
		wantCode int
		wantMsg  string
	}{
		// createContactRequest — 16 KiB ceiling.
		{"createContactRequest malformed", http.MethodPost, "/api/v1/contacts/requests", nil,
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.createContactRequest(w, req, pc)
			},
			`{"handle":`, http.StatusBadRequest, "invalid JSON"},
		{"createContactRequest oversized", http.MethodPost, "/api/v1/contacts/requests", nil,
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.createContactRequest(w, req, pc)
			},
			strings.Repeat("x", 16*1024+1), http.StatusRequestEntityTooLarge, "request body too large"},
		{"createContactRequest empty tags reach label validation", http.MethodPost, "/api/v1/contacts/requests", nil,
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.createContactRequest(w, req, pc)
			},
			`{"tags":[""]}`, http.StatusBadRequest, "tag must not be empty"},

		// updateContact — 16 KiB ceiling.
		{"updateContact malformed", http.MethodPatch, "/api/v1/contacts/x", map[string]string{"id": uuid.NewString()},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.updateContact(w, req, pc)
			},
			`{"tags":`, http.StatusBadRequest, "invalid JSON"},
		{"updateContact oversized", http.MethodPatch, "/api/v1/contacts/x", map[string]string{"id": uuid.NewString()},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.updateContact(w, req, pc)
			},
			strings.Repeat("x", 16*1024+1), http.StatusRequestEntityTooLarge, "request body too large"},
		{"updateContact empty tags reach label validation", http.MethodPatch, "/api/v1/contacts/x", map[string]string{"id": uuid.NewString()},
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.updateContact(w, req, pc)
			},
			`{"tags":[""]}`, http.StatusBadRequest, "tag must not be empty"},

		// roomMarkRead — 16 KiB ceiling.
		{"roomMarkRead malformed", http.MethodPost, "/api/v1/rooms/heartbeat", nil,
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.roomMarkRead(w, req, pc)
			},
			`{"room":`, http.StatusBadRequest, "invalid JSON"},
		{"roomMarkRead oversized", http.MethodPost, "/api/v1/rooms/heartbeat", nil,
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.roomMarkRead(w, req, pc)
			},
			strings.Repeat("x", 16*1024+1), http.StatusRequestEntityTooLarge, "request body too large"},
		{"roomMarkRead empty object reaches room validation", http.MethodPost, "/api/v1/rooms/heartbeat", nil,
			func(r *Router, w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
				r.roomMarkRead(w, req, pc)
			},
			`{}`, http.StatusBadRequest, "room is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &Router{}
			pc := templateTestPC("knowledge:read", "knowledge:write")
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			for k, v := range tc.pv {
				req.SetPathValue(k, v)
			}
			rec := httptest.NewRecorder()
			tc.handler(r, rec, req, pc)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.wantCode, rec.Body.String())
			}
			if got := decodeBodyConsistencyError(t, rec); got != tc.wantMsg {
				t.Fatalf("message = %q, want %q", got, tc.wantMsg)
			}
		})
	}
}

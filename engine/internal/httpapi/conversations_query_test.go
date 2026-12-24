package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// q on conversation lists and message search is bounded to 200 runes (counted after trimming,
// multibyte-safe): longer values used to be silently cut to the first 200 runes on message
// search and passed through unbounded on the list endpoint; both are now 400.
func TestTrimConversationQuery(t *testing.T) {
	if got, err := trimConversationQuery("  deplo  "); err != nil || got != "deplo" {
		t.Fatalf("trimConversationQuery simple: got %q err=%v", got, err)
	}
	if got, err := trimConversationQuery("   "); err != nil || got != "" {
		t.Fatalf("trimConversationQuery blank: got %q err=%v", got, err)
	}
	exact := strings.Repeat("长", 200)
	if got, err := trimConversationQuery("  " + exact + "  "); err != nil || got != exact {
		t.Fatalf("trimConversationQuery 200 runes: err=%v runes=%d", err, len([]rune(got)))
	}
	for _, over := range []string{
		strings.Repeat("长", 201),
		"  " + strings.Repeat("长", 201) + "  ",
		strings.Repeat("a", 201),
	} {
		got, err := trimConversationQuery(over)
		if got != "" {
			t.Errorf("trimConversationQuery overlong returned value %q", got)
		}
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "q must be at most 200 characters" {
			t.Errorf("trimConversationQuery overlong: err=%#v, want 400 q must be at most 200 characters", err)
		}
	}
}

// listConversations rejects an overlong q with 400 before touching the database (nil Router
// fields: any DB access would panic, so reaching a clean 400 proves the ordering).
func TestListConversationsRejectsOverlongQuery(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	req := httptest.NewRequest("GET", "/api/v1/conversations?q="+strings.Repeat("%E9%95%BF", 201), nil)
	rec := httptest.NewRecorder()
	r.listConversations(rec, req, pc)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "q must be at most 200 characters") {
		t.Fatalf("overlong q: code=%d body=%s, want 400 q must be at most 200 characters", rec.Code, rec.Body.String())
	}
}

// listConversations validates the project_id filter and the cursor length before touching the
// database: a malformed/zero project_id is 400 project_id must be a uuid (matching the create
// contract) and an oversized cursor is 400 invalid cursor.
func TestListConversationsRejectsBadProjectIDAndCursor(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	cases := []struct {
		name string
		path string
		want string
	}{
		{"non-uuid project_id", "/api/v1/conversations?project_id=p1", "project_id must be a uuid"},
		{"zero project_id", "/api/v1/conversations?project_id=00000000-0000-0000-0000-000000000000", "project_id must be a uuid"},
		{"overlong cursor", "/api/v1/conversations?cursor=" + strings.Repeat("A", conversationCursorMaxBytes+1), "invalid cursor"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest("GET", tc.path, nil)
		rec := httptest.NewRecorder()
		r.listConversations(rec, req, pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s: code=%d body=%s, want 400 %q", tc.name, rec.Code, rec.Body.String(), tc.want)
		}
	}
}

// decodeConversationCursor rejects oversized cursors before base64 decoding; a normal cursor
// stays accepted (upper bound in bytes, whitespace trimmed).
func TestConversationCursorLengthCap(t *testing.T) {
	id := uuid.New()
	at := time.Now().UTC().Truncate(time.Nanosecond)
	cur := encodeConversationCursor(true, at, id)
	if len(cur) > conversationCursorMaxBytes {
		t.Fatalf("legit cursor unexpectedly long: %d", len(cur))
	}
	if gotPinned, gotAt, gotID, ok := decodeConversationCursor("  " + cur + "  "); !ok || !gotPinned || gotID != id || !gotAt.Equal(at) {
		t.Fatalf("trimmed valid cursor must decode, got ok=%v", ok)
	}
	for _, raw := range []string{
		strings.Repeat("A", conversationCursorMaxBytes+1),
		strings.Repeat("A", conversationCursorMaxBytes) + cur,
	} {
		if _, _, _, ok := decodeConversationCursor(raw); ok {
			t.Fatalf("oversized cursor accepted: len=%d", len(raw))
		}
	}
}

// REST search and task-list handlers validate agent handles (from_agent / for_agent) before
// touching the database: whitespace, bare "@" and >64-byte values are clean 400s, not SQL filters.
func TestConversationAgentHandleRejectsBadQueries(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	over := strings.Repeat("a", 65)
	cases := []struct {
		name   string
		path   string
		handle func(http.ResponseWriter, *http.Request, *domain.PrincipalContext)
		want   string
	}{
		{"search in conversation from_agent", "/api/v1/conversations/c1/messages/search?q=deploy&from_agent=a+b", r.searchConversationMessages, "from_agent must be an agent handle"},
		{"cross-conversation search from_agent", "/api/v1/conversations/messages/search?q=deploy&from_agent=" + over, r.searchAllConversationMessages, "from_agent must be an agent handle"},
		{"task list for_agent", "/api/v1/conversations/c1/tasks?for_agent=%40", r.listConversationTasks, "for_agent must be an agent handle"},
		{"task list for_agent overlong", "/api/v1/conversations/c1/tasks?for_agent=" + over, r.listConversationTasks, "for_agent must be an agent handle"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest("GET", tc.path, nil)
		req.SetPathValue("id", "c1")
		rec := httptest.NewRecorder()
		tc.handle(rec, req, pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s: code=%d body=%s, want 400 %q", tc.name, rec.Code, rec.Body.String(), tc.want)
		}
	}
}

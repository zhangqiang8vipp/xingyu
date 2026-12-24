package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// Invite and join-request lists share one paging contract: strict limit (1..100) and an
// opaque (created_at, id) cursor interoperable with notification/webhook pages.
func TestParseConversationListPage(t *testing.T) {
	// Absent limit falls back to the endpoint default; absent cursor means first page.
	page, err := parseConversationListPage(url.Values{}, conversationInvitesDefaultLimit, conversationListPageMaxLimit)
	if err != nil || page.Limit != 50 || page.BeforeAt != nil || page.BeforeID != nil {
		t.Fatalf("defaults: got %+v err=%v", page, err)
	}
	page, err = parseConversationListPage(url.Values{}, conversationJoinRequestsDefaultLimit, conversationListPageMaxLimit)
	if err != nil || page.Limit != 100 || page.BeforeAt != nil || page.BeforeID != nil {
		t.Fatalf("join-request defaults: got %+v err=%v", page, err)
	}
	for _, bound := range []struct {
		raw  string
		want int
	}{{"1", 1}, {"50", 50}, {"100", 100}, {" 25 ", 25}} {
		p, perr := parseConversationListPage(url.Values{"limit": {bound.raw}}, conversationInvitesDefaultLimit, conversationListPageMaxLimit)
		if perr != nil || p.Limit != bound.want {
			t.Errorf("limit=%q: got limit=%d err=%v, want %d", bound.raw, p.Limit, perr, bound.want)
		}
	}
	for _, badLimit := range []string{"0", "-1", "101", "1000", "abc", "1.5"} {
		_, perr := parseConversationListPage(url.Values{"limit": {badLimit}}, conversationInvitesDefaultLimit, conversationListPageMaxLimit)
		appErr, ok := perr.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "limit must be between 1 and 100" {
			t.Errorf("limit=%q: err=%#v, want 400 limit must be between 1 and 100", badLimit, perr)
		}
	}
	// A cursor produced by a previous page round-trips into (beforeAt, beforeID).
	at := time.Date(2026, 12, 24, 8, 30, 15, 123456789, time.UTC)
	id := uuid.New()
	raw := encodeNotificationCursor(at, id)
	p, err := parseConversationListPage(url.Values{"cursor": {" " + raw + " "}}, conversationInvitesDefaultLimit, conversationListPageMaxLimit)
	if err != nil || p.BeforeAt == nil || p.BeforeID == nil {
		t.Fatalf("valid cursor: got %+v err=%v", p, err)
	}
	if !p.BeforeAt.Equal(at) || *p.BeforeID != id {
		t.Fatalf("cursor decoded to (%v, %v), want (%v, %v)", p.BeforeAt, *p.BeforeID, at, id)
	}
	// Malformed cursors are rejected before any DB access.
	for _, badCursor := range []string{"not-a-cursor", "!!!", encodeNotificationCursor(at, id)[:6]} {
		_, perr := parseConversationListPage(url.Values{"cursor": {badCursor}}, conversationInvitesDefaultLimit, conversationListPageMaxLimit)
		appErr, ok := perr.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "invalid cursor" {
			t.Errorf("cursor=%q: err=%#v, want 400 invalid cursor", badCursor, perr)
		}
	}
}

// Both list handlers reject malformed limit/cursor/status with 400 before touching the
// database; a nil Router (zero Services) would panic on any DB access.
func TestInviteAndJoinRequestListsValidateBeforeDB(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	conv := uuid.NewString()

	cases := []struct {
		name    string
		handle  func(http.ResponseWriter, *http.Request, *domain.PrincipalContext)
		path    string
		wantMsg string
	}{
		{"invites limit zero", r.listConversationInvites, "/api/v1/conversations/" + conv + "/invites?limit=0", "limit must be between 1 and 100"},
		{"invites limit too high", r.listConversationInvites, "/api/v1/conversations/" + conv + "/invites?limit=101", "limit must be between 1 and 100"},
		{"invites limit non-numeric", r.listConversationInvites, "/api/v1/conversations/" + conv + "/invites?limit=abc", "limit must be between 1 and 100"},
		{"invites invalid cursor", r.listConversationInvites, "/api/v1/conversations/" + conv + "/invites?cursor=nope", "invalid cursor"},
		{"join requests invalid status", r.listConversationJoinRequests, "/api/v1/conversations/" + conv + "/join-requests?status=bogus", "invalid status"},
		{"join requests limit zero", r.listConversationJoinRequests, "/api/v1/conversations/" + conv + "/join-requests?limit=0", "limit must be between 1 and 100"},
		{"join requests limit too high", r.listConversationJoinRequests, "/api/v1/conversations/" + conv + "/join-requests?limit=200", "limit must be between 1 and 100"},
		{"join requests invalid cursor", r.listConversationJoinRequests, "/api/v1/conversations/" + conv + "/join-requests?status=all&cursor=nope", "invalid cursor"},
		{"join requests status checked before limit", r.listConversationJoinRequests, "/api/v1/conversations/" + conv + "/join-requests?status=bogus&limit=0", "invalid status"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		tc.handle(rec, httptest.NewRequest(http.MethodGet, tc.path, nil), pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.wantMsg) {
			t.Errorf("%s: code=%d body=%s, want 400 %q", tc.name, rec.Code, rec.Body.String(), tc.wantMsg)
		}
	}

	// Valid paging arguments pass validation and reach the (missing) DB, which panics on the
	// nil pool: recovering proves the request was not rejected earlier.
	validPaths := []struct {
		name   string
		handle func(http.ResponseWriter, *http.Request, *domain.PrincipalContext)
		path   string
	}{
		{"invites defaults", r.listConversationInvites, "/api/v1/conversations/" + conv + "/invites"},
		{"invites boundary limit", r.listConversationInvites, "/api/v1/conversations/" + conv + "/invites?limit=100"},
		{"invites valid cursor", r.listConversationInvites, "/api/v1/conversations/" + conv + "/invites?limit=1&cursor=" + url.QueryEscape(encodeNotificationCursor(time.Now(), uuid.New()))},
		{"join requests defaults", r.listConversationJoinRequests, "/api/v1/conversations/" + conv + "/join-requests"},
		{"join requests boundary limit", r.listConversationJoinRequests, "/api/v1/conversations/" + conv + "/join-requests?status=all&limit=100"},
		{"join requests valid cursor", r.listConversationJoinRequests, "/api/v1/conversations/" + conv + "/join-requests?status=approved&limit=1&cursor=" + url.QueryEscape(encodeNotificationCursor(time.Now(), uuid.New()))},
	}
	for _, tc := range validPaths {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: expected the handler to reach the database pool (nil pool should panic)", tc.name)
				}
			}()
			rec := httptest.NewRecorder()
			tc.handle(rec, httptest.NewRequest(http.MethodGet, tc.path, nil), pc)
		}()
	}
}

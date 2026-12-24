package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
)

// list_invites / list_join_requests share one paging contract: strict limit (1..100) and the
// opaque (created_at, id) cursor returned as next_cursor (interoperable with REST).
func TestParseConversationInviteListArgs(t *testing.T) {
	limit, at, id, err := parseConversationInviteListArgs(nil, "", conversationInvitesDefaultLimit, conversationInviteListMaxLimit)
	if err != nil || limit != 50 || at != nil || id != nil {
		t.Fatalf("invite defaults: got limit=%d at=%v id=%v err=%v", limit, at, id, err)
	}
	limit, _, _, err = parseConversationInviteListArgs(nil, "", conversationJoinRequestsDefaultLimit, conversationInviteListMaxLimit)
	if err != nil || limit != 100 {
		t.Fatalf("join-request defaults: got limit=%d err=%v", limit, err)
	}
	for _, bound := range []struct {
		v    int
		want int
	}{{1, 1}, {50, 50}, {100, 100}} {
		v := bound.v
		got, _, _, perr := parseConversationInviteListArgs(&v, "", conversationInvitesDefaultLimit, conversationInviteListMaxLimit)
		if perr != nil || got != bound.want {
			t.Errorf("limit=%d: got %d err=%v, want %d", bound.v, got, perr, bound.want)
		}
	}
	for _, bad := range []int{0, -1, 101, 1000} {
		v := bad
		_, _, _, perr := parseConversationInviteListArgs(&v, "", conversationInvitesDefaultLimit, conversationInviteListMaxLimit)
		appErr, ok := perr.(*domain.AppError)
		if !ok || appErr.HTTPStatus != 400 || appErr.Message != "limit must be between 1 and 100" {
			t.Errorf("limit=%d: err=%#v, want 400 limit must be between 1 and 100", bad, perr)
		}
	}
	ts := time.Date(2026, 12, 24, 9, 0, 0, 987654321, time.UTC)
	rowID := uuid.New()
	raw := events.EncodeNotificationCursor(ts, rowID)
	_, gotAt, gotID, err := parseConversationInviteListArgs(nil, " "+raw+" ", conversationInvitesDefaultLimit, conversationInviteListMaxLimit)
	if err != nil || gotAt == nil || gotID == nil || !gotAt.Equal(ts) || *gotID != rowID {
		t.Fatalf("cursor roundtrip: at=%v id=%v err=%v", gotAt, gotID, err)
	}
	for _, badCursor := range []string{"nope", "!!!", raw[:6]} {
		_, _, _, perr := parseConversationInviteListArgs(nil, badCursor, conversationInvitesDefaultLimit, conversationInviteListMaxLimit)
		appErr, ok := perr.(*domain.AppError)
		if !ok || appErr.HTTPStatus != 400 || appErr.Message != "invalid cursor" {
			t.Errorf("cursor=%q: err=%#v, want 400 invalid cursor", badCursor, perr)
		}
	}
}

// conversation_manage validates list_invites / list_join_requests paging before the
// db-unavailable check, so malformed calls always fail with a deterministic 400.
func TestConversationManageInviteListPagingValidationWithoutDB(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ToolProfiles: []string{"reader", "writer", "publisher", "admin"},
		Scopes:       map[string]bool{"knowledge:read": true},
	}
	call := func(args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"conversation_manage","arguments":` + args + `}`),
		})
	}
	conv := uuid.NewString()
	for _, tc := range []struct {
		name string
		args string
		want string
	}{
		{"invites limit zero", `{"action":"list_invites","conversation_id":"` + conv + `","limit":0}`, "limit must be between 1 and 100"},
		{"invites limit too high", `{"action":"list_invites","conversation_id":"` + conv + `","limit":101}`, "limit must be between 1 and 100"},
		{"invites invalid cursor", `{"action":"list_invites","conversation_id":"` + conv + `","cursor":"nope"}`, "invalid cursor"},
		{"join requests invalid status", `{"action":"list_join_requests","conversation_id":"` + conv + `","status":"bogus"}`, "status must be pending, approved, rejected, or all"},
		{"join requests limit zero", `{"action":"list_join_requests","conversation_id":"` + conv + `","limit":0}`, "limit must be between 1 and 100"},
		{"join requests limit too high", `{"action":"list_join_requests","conversation_id":"` + conv + `","limit":200}`, "limit must be between 1 and 100"},
		{"join requests invalid cursor", `{"action":"list_join_requests","conversation_id":"` + conv + `","cursor":"nope"}`, "invalid cursor"},
		{"join requests status checked before limit", `{"action":"list_join_requests","conversation_id":"` + conv + `","status":"bogus","limit":0}`, "status must be pending, approved, rejected, or all"},
	} {
		r := call(tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("%s: got %+v, want error containing %q", tc.name, r.Error, tc.want)
		}
		if r.Error != nil && strings.Contains(r.Error.Message, "db unavailable") {
			t.Errorf("%s: paging validation must run before the db check, got %q", tc.name, r.Error.Message)
		}
	}
	// Valid paging arguments pass validation and hit the db-unavailable guard.
	cursor := events.EncodeNotificationCursor(time.Now(), uuid.New())
	for _, args := range []string{
		`{"action":"list_invites","conversation_id":"` + conv + `"}`,
		`{"action":"list_invites","conversation_id":"` + conv + `","limit":100,"cursor":"` + cursor + `"}`,
		`{"action":"list_join_requests","conversation_id":"` + conv + `","limit":1,"status":"all","cursor":"` + cursor + `"}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Errorf("valid args %s: got %+v, want db unavailable", args, r.Error)
		}
	}
}

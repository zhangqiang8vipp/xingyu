package mcp

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
)

func TestConversationManageToolAdvertisedInRoomsToolset(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{ToolProfiles: []string{"reader", "writer", "publisher", "admin"}}

	// Stays opt-in: not part of the 11 default core tools.
	def := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/list"})
	coreTools := def.Result.(map[string]any)["tools"].([]ToolDef)
	for _, td := range coreTools {
		if td.Name == "conversation_manage" {
			t.Fatal("conversation_manage must stay opt-in (?toolset=rooms), not in core")
		}
	}

	resp := srv.Dispatch(WithToolset(context.Background(), "rooms"), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("2"), Method: "tools/list"})
	tools := resp.Result.(map[string]any)["tools"].([]ToolDef)
	var manage *ToolDef
	for i := range tools {
		if tools[i].Name == "conversation_manage" {
			manage = &tools[i]
		}
	}
	if manage == nil {
		t.Fatal("conversation_manage missing from rooms toolset")
	}
	if manage.Profile != "writer" || manage.Toolset != "rooms" {
		t.Fatalf("unexpected tool meta: %+v", manage)
	}
	if !strings.Contains(strings.ToLower(manage.Description), "use ") {
		t.Fatal("conversation_manage description should explain when to use it")
	}
	if ro, _ := manage.Annotations["readOnlyHint"].(bool); ro {
		t.Fatal("conversation_manage is a writer tool and must not be readOnlyHint")
	}
	props, _ := manage.InputSchema["properties"].(map[string]any)
	actionProp, _ := props["action"].(map[string]any)
	enumVals, _ := actionProp["enum"].([]string)
	if strings.Join(enumVals, ",") != "create,add_members,remove_member,rename,update_member,update_settings,leave,transfer_owner,dissolve,set_preferences,edit_message,retract_message,create_invite,list_invites,revoke_invite,list_join_requests,approve_join_request,reject_join_request,pin_message,unpin_message,list_events,get,digest,mark_unread" {
		t.Fatalf("conversation_manage action enum = %v", actionProp["enum"])
	}
	for _, prop := range []string{"space_id", "message_id", "body", "reason", "announcement", "description", "avatar_url", "model", "auto_digest", "muted_all", "muted_all_until", "slow_mode_seconds", "archived", "invite_id", "request_id", "requires_approval", "expires_in_seconds", "max_uses", "status", "before", "cursor", "limit"} {
		if _, ok := props[prop]; !ok {
			t.Fatalf("conversation_manage schema missing %q", prop)
		}
	}
	req, _ := manage.InputSchema["required"].([]string)
	if len(req) != 1 || req[0] != "action" {
		t.Fatalf("conversation_manage required should be [action], got %v", req)
	}

	// Reader-only principal must not see the writer tool.
	reader := &domain.PrincipalContext{ToolProfiles: []string{"reader"}}
	rd := srv.Dispatch(WithToolset(context.Background(), "rooms"), reader, RPCRequest{JSONRPC: "2.0", ID: []byte("3"), Method: "tools/list"})
	for _, td := range rd.Result.(map[string]any)["tools"].([]ToolDef) {
		if td.Name == "conversation_manage" {
			t.Fatal("reader principal should not see conversation_manage")
		}
	}
}

func TestConversationManageValidationWithoutDB(t *testing.T) {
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
	if r := call(`{}`); r.Error == nil || !strings.Contains(r.Error.Message, "action must be create, add_members, remove_member, rename, update_member, update_settings, leave, transfer_owner, dissolve, set_preferences, edit_message, retract_message, create_invite, list_invites, revoke_invite, list_join_requests, approve_join_request, reject_join_request, pin_message, unpin_message, list_events, get, digest or mark_unread") {
		t.Fatalf("expected action validation error, got %+v", r.Error)
	}
	if r := call(`{"action":"explode"}`); r.Error == nil || !strings.Contains(r.Error.Message, "action must be") {
		t.Fatalf("expected action validation error for unknown action, got %+v", r.Error)
	}
	for _, args := range []string{
		`{"action":"create","members":["agent:agy-app"]}`,
		`{"action":"add_members","conversation_id":"` + uuid.NewString() + `","members":["agy-app"]}`,
		`{"action":"remove_member","conversation_id":"` + uuid.NewString() + `","member":"agent:agy-app"}`,
		`{"action":"rename","conversation_id":"` + uuid.NewString() + `","title":"x"}`,
		`{"action":"update_member","conversation_id":"` + uuid.NewString() + `","member":"human:` + uuid.NewString() + `","role":"admin"}`,
		`{"action":"leave","conversation_id":"` + uuid.NewString() + `"}`,
		`{"action":"transfer_owner","conversation_id":"` + uuid.NewString() + `","member":"human:` + uuid.NewString() + `"}`,
		`{"action":"dissolve","conversation_id":"` + uuid.NewString() + `"}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Fatalf("expected db unavailable for %s, got %+v", args, r.Error)
		}
	}

	self := pc.EffectiveUserID().String()
	if self == uuid.Nil.String() || self == "00000000-0000-0000-0000-000000000000" {
		t.Fatalf("test principal needs an actor id, got %s", self)
	}
	if r := call(`{"action":"transfer_owner","conversation_id":"` + uuid.NewString() + `","member":"agent:agy-app"}`); r.Error == nil || !strings.Contains(r.Error.Message, "member is required (human:<uuid>)") {
		t.Fatalf("expected human member validation for transfer_owner, got %+v", r.Error)
	}
	if r := call(`{"action":"transfer_owner","conversation_id":"` + uuid.NewString() + `","member":"human:` + self + `"}`); r.Error == nil || !strings.Contains(r.Error.Message, "cannot transfer ownership to yourself") {
		t.Fatalf("expected self-transfer validation, got %+v", r.Error)
	}
	// update_member pre-DB validation (deterministic 400 before the db unavailable check).
	conv := uuid.NewString()
	other := uuid.NewString()
	updateCases := []struct {
		args string
		want string
	}{
		{`{"action":"update_member","conversation_id":"` + conv + `","member":"human:` + other + `"}`, "role, muted, or muted_until is required"},
		{`{"action":"update_member","conversation_id":"` + conv + `","member":"agent:agy-app","role":"admin"}`, "member is required (human:<uuid>)"},
		{`{"action":"update_member","conversation_id":"` + conv + `","member":"human:` + other + `","role":"owner"}`, "use transfer_owner to change group ownership"},
		{`{"action":"update_member","conversation_id":"` + conv + `","member":"human:` + other + `","role":"superuser"}`, "role must be admin, member, or readonly"},
		{`{"action":"update_member","conversation_id":"` + conv + `","member":"human:` + other + `","muted_until":"not-a-time"}`, "muted_until must be RFC3339"},
		{`{"action":"update_member","conversation_id":"` + conv + `","member":"human:` + other + `","muted_until":"2020-01-01T00:00:00Z"}`, "muted_until must be in the future"},
		{`{"action":"update_member","conversation_id":"` + conv + `","member":"human:` + self + `","muted":true}`, "cannot mute yourself"},
		{`{"action":"update_member","conversation_id":"` + conv + `","member":"human:` + self + `","role":"readonly"}`, "cannot change your own role"},
	}
	for _, tc := range updateCases {
		if r := call(tc.args); r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Fatalf("expected %q for %s, got %+v", tc.want, tc.args, r.Error)
		}
	}
	// set_preferences pre-DB validation and dispatch.
	if r := call(`{"action":"set_preferences","conversation_id":"` + conv + `"}`); r.Error == nil || !strings.Contains(r.Error.Message, "pinned or notify_muted is required") {
		t.Fatalf("expected set_preferences empty payload validation, got %+v", r.Error)
	}
	if r := call(`{"action":"set_preferences","conversation_id":"` + conv + `","pinned":true,"notify_muted":true}`); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
		t.Fatalf("expected db unavailable for set_preferences, got %+v", r.Error)
	}
	if r := call(`{"action":"set_preferences","conversation_id":"not-a-uuid","pinned":false}`); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
		// Without a DB the pool check fires before the conversation_id is parsed; keep this guard so a
		// future reorder does not turn it into a panic.
		t.Logf("set_preferences without db = %+v", r.Error)
	}
	// edit_message / retract_message pre-DB validation.
	msg := uuid.NewString()
	editCases := []struct {
		args string
		want string
	}{
		{`{"action":"edit_message","conversation_id":"` + conv + `","from_agent":"a","body":"x"}`, "message_id must be a uuid"},
		{`{"action":"edit_message","conversation_id":"` + conv + `","from_agent":"a","message_id":"` + uuid.Nil.String() + `","body":"x"}`, "message_id must be a uuid"},
		{`{"action":"edit_message","conversation_id":"` + conv + `","from_agent":"a","message_id":"` + msg + `"}`, "body is required"},
		{`{"action":"edit_message","conversation_id":"` + conv + `","from_agent":"a","message_id":"` + msg + `","body":"  \n\t "}`, "body is required"},
		{`{"action":"edit_message","conversation_id":"` + conv + `","from_agent":"a","message_id":"` + msg + `","body":"` + strings.Repeat("a", 64001) + `"}`, "body too long"},
		{`{"action":"edit_message","conversation_id":"` + conv + `","message_id":"` + msg + `","body":"x"}`, "from_agent is required for edit_message"},
		{`{"action":"retract_message","conversation_id":"` + conv + `"}`, "message_id must be a uuid"},
		{`{"action":"retract_message","conversation_id":"` + conv + `","message_id":"bad"}`, "message_id must be a uuid"},
		{`{"action":"retract_message","conversation_id":"` + conv + `","message_id":"` + msg + `","reason":"` + strings.Repeat("长", 201) + `"}`, "reason too long"},
	}
	for _, tc := range editCases {
		if r := call(tc.args); r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Fatalf("expected %q for %s, got %+v", tc.want, tc.args, r.Error)
		}
	}
	if r := call(`{"action":"edit_message","conversation_id":"` + conv + `","from_agent":"@Agent-One","message_id":"` + msg + `","body":" hi "}`); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
		t.Fatalf("expected db unavailable for edit_message, got %+v", r.Error)
	}
	if r := call(`{"action":"retract_message","conversation_id":"` + conv + `","message_id":"` + msg + `","reason":"dup"}`); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
		t.Fatalf("expected db unavailable for retract_message, got %+v", r.Error)
	}
	// pin_message / unpin_message pre-DB validation then db unavailable dispatch.
	for _, tc := range []struct {
		args string
		want string
	}{
		{`{"action":"pin_message","conversation_id":"` + conv + `"}`, "message_id must be a uuid"},
		{`{"action":"pin_message","conversation_id":"` + conv + `","message_id":"bad"}`, "message_id must be a uuid"},
		{`{"action":"pin_message","conversation_id":"` + conv + `","message_id":"` + uuid.Nil.String() + `"}`, "message_id must be a uuid"},
		{`{"action":"unpin_message","room":"group:` + conv + `"}`, "message_id must be a uuid"},
		{`{"action":"unpin_message","conversation_id":"` + conv + `","message_id":"nope"}`, "message_id must be a uuid"},
	} {
		if r := call(tc.args); r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Fatalf("expected %q for %s, got %+v", tc.want, tc.args, r.Error)
		}
	}
	for _, args := range []string{
		`{"action":"pin_message","conversation_id":"` + conv + `","message_id":"` + msg + `"}`,
		`{"action":"pin_message","conversation_id":"` + conv + `","message_id":"` + msg + `","from_agent":"Owner-Bot"}`,
		`{"action":"unpin_message","room":"group:` + conv + `","message_id":"` + msg + `"}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Fatalf("expected db unavailable for %s, got %+v", args, r.Error)
		}
	}
	// list_events pre-DB validation then db unavailable dispatch.
	eventCases := []struct {
		args string
		want string
	}{
		{`{"action":"list_events","conversation_id":"` + conv + `","limit":0}`, "limit must be between 1 and 200"},
		{`{"action":"list_events","conversation_id":"` + conv + `","limit":-1}`, "limit must be between 1 and 200"},
		{`{"action":"list_events","conversation_id":"` + conv + `","limit":201}`, "limit must be between 1 and 200"},
		{`{"action":"list_events","conversation_id":"` + conv + `","before":"not-a-time"}`, "before must be RFC3339"},
		{`{"action":"list_events","conversation_id":"` + conv + `","before":"2026-12-23"}`, "before must be RFC3339"},
		{`{"action":"list_events","conversation_id":"` + conv + `","cursor":"nope"}`, "invalid cursor"},
		{`{"action":"list_events","conversation_id":"` + conv + `","before":"2026-12-23T00:00:00Z","cursor":"` + events.EncodeNotificationCursor(time.Now(), uuid.New()) + `"}`, "cursor and before cannot be combined"},
	}
	for _, tc := range eventCases {
		if r := call(tc.args); r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Fatalf("expected %q for %s, got %+v", tc.want, tc.args, r.Error)
		}
	}
	for _, args := range []string{
		`{"action":"list_events","conversation_id":"` + conv + `"}`,
		`{"action":"list_events","room":"group:` + conv + `","limit":200,"before":"2026-12-23T00:00:00Z"}`,
		`{"action":"list_events","conversation_id":"` + conv + `","from_agent":"Owner-Bot"}`,
		`{"action":"list_events","conversation_id":"` + conv + `","limit":1,"cursor":"` + events.EncodeNotificationCursor(time.Now(), uuid.New()) + `"}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Fatalf("expected db unavailable for %s, got %+v", args, r.Error)
		}
	}
	// update_settings pre-DB validation (mirrors REST PATCH /conversations/{id}).
	settingsCases := []struct {
		args string
		want string
	}{
		{`{"action":"update_settings","conversation_id":"` + conv + `"}`, "announcement, description, avatar_url, model, auto_digest, muted_all, muted_all_until, slow_mode_seconds, or archived is required"},
		{`{"action":"update_settings","conversation_id":"` + conv + `","announcement":"` + strings.Repeat("公", 1001) + `"}`, "announcement too long"},
		{`{"action":"update_settings","conversation_id":"` + conv + `","description":"` + strings.Repeat("d", 501) + `"}`, "description too long"},
		{`{"action":"update_settings","conversation_id":"` + conv + `","avatar_url":"ftp://x/y"}`, "avatar_url must be an http(s) URL"},
		{`{"action":"update_settings","conversation_id":"` + conv + `","avatar_url":"` + strings.Repeat("u", 501) + `"}`, "avatar_url too long"},
		{`{"action":"update_settings","conversation_id":"` + conv + `","model":"has space"}`, "model must be printable ASCII without spaces"},
		{`{"action":"update_settings","conversation_id":"` + conv + `","model":"` + strings.Repeat("m", 65) + `"}`, "model must be at most 64 characters"},
		{`{"action":"update_settings","conversation_id":"` + conv + `","slow_mode_seconds":-1}`, "slow_mode_seconds must be between 0 and 300"},
		{`{"action":"update_settings","conversation_id":"` + conv + `","slow_mode_seconds":301}`, "slow_mode_seconds must be between 0 and 300"},
		{`{"action":"update_settings","conversation_id":"` + conv + `","muted_all_until":"not-a-time"}`, "muted_all_until must be RFC3339"},
		{`{"action":"update_settings","conversation_id":"` + conv + `","muted_all_until":"2020-01-01T00:00:00Z"}`, "muted_all_until must be in the future"},
	}
	for _, tc := range settingsCases {
		if r := call(tc.args); r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Fatalf("expected %q for %s, got %+v", tc.want, tc.args, r.Error)
		}
	}
	if r := call(`{"action":"update_settings","conversation_id":"` + conv + `","announcement":" 公告 ","slow_mode_seconds":30,"archived":true,"auto_digest":true}`); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
		t.Fatalf("expected db unavailable for update_settings, got %+v", r.Error)
	}
	// Group invites and join requests: pre-DB validation then db unavailable dispatch.
	invite := uuid.NewString()
	reqID := uuid.NewString()
	inviteCases := []struct {
		args string
		want string
	}{
		{`{"action":"create_invite","conversation_id":"` + conv + `","expires_in_seconds":-1}`, "expires_in_seconds must be between 0 and 2592000"},
		{`{"action":"create_invite","conversation_id":"` + conv + `","expires_in_seconds":2592001}`, "expires_in_seconds must be between 0 and 2592000"},
		{`{"action":"create_invite","conversation_id":"` + conv + `","max_uses":-1}`, "max_uses must be between 0 and 10000"},
		{`{"action":"create_invite","conversation_id":"` + conv + `","max_uses":10001}`, "max_uses must be between 0 and 10000"},
		{`{"action":"revoke_invite","conversation_id":"` + conv + `"}`, "invite_id must be a uuid"},
		{`{"action":"revoke_invite","conversation_id":"` + conv + `","invite_id":"bad"}`, "invite_id must be a uuid"},
		{`{"action":"revoke_invite","conversation_id":"` + conv + `","invite_id":"` + uuid.Nil.String() + `"}`, "invite_id must be a uuid"},
		{`{"action":"list_join_requests","conversation_id":"` + conv + `","status":"weird"}`, "status must be pending, approved, rejected, or all"},
		{`{"action":"approve_join_request","conversation_id":"` + conv + `"}`, "request_id must be a uuid"},
		{`{"action":"approve_join_request","conversation_id":"` + conv + `","request_id":"bad"}`, "request_id must be a uuid"},
		{`{"action":"reject_join_request","conversation_id":"` + conv + `","request_id":"` + uuid.Nil.String() + `"}`, "request_id must be a uuid"},
	}
	for _, tc := range inviteCases {
		if r := call(tc.args); r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Fatalf("expected %q for %s, got %+v", tc.want, tc.args, r.Error)
		}
	}
	for _, args := range []string{
		`{"action":"create_invite","conversation_id":"` + conv + `"}`,
		`{"action":"create_invite","conversation_id":"` + conv + `","requires_approval":true,"expires_in_seconds":3600,"max_uses":5,"from_agent":"Owner-Bot"}`,
		`{"action":"list_invites","room":"group:` + conv + `"}`,
		`{"action":"revoke_invite","conversation_id":"` + conv + `","invite_id":"` + invite + `"}`,
		`{"action":"list_join_requests","conversation_id":"` + conv + `"}`,
		`{"action":"list_join_requests","conversation_id":"` + conv + `","status":"ALL"}`,
		`{"action":"approve_join_request","conversation_id":"` + conv + `","request_id":"` + reqID + `"}`,
		`{"action":"reject_join_request","conversation_id":"` + conv + `","request_id":"` + reqID + `"}`,
	} {
		if r := call(args); r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Fatalf("expected db unavailable for %s, got %+v", args, r.Error)
		}
	}
}

func TestConversationInviteHelpers(t *testing.T) {
	for _, ok := range [][2]int{{0, 0}, {3600, 5}, {2592000, 10000}} {
		if err := validateConversationInviteOptions(ok[0], ok[1]); err != nil {
			t.Fatalf("validateConversationInviteOptions(%d, %d) = %v, want nil", ok[0], ok[1], err)
		}
	}
	for _, bad := range [][2]int{{-1, 0}, {2592001, 0}, {0, -1}, {0, 10001}} {
		err := validateConversationInviteOptions(bad[0], bad[1])
		if err == nil {
			t.Fatalf("validateConversationInviteOptions(%d, %d) = nil, want error", bad[0], bad[1])
		}
		if appErr, ok := err.(*domain.AppError); !ok || appErr.HTTPStatus != 400 {
			t.Fatalf("error for (%d, %d) = %v, want 400 AppError", bad[0], bad[1], err)
		}
	}
	for raw, want := range map[string]string{"": "pending", " PENDING ": "pending", "approved": "approved", "Rejected": "rejected", "ALL": "all"} {
		got, err := normalizeConversationJoinRequestStatus(raw)
		if err != nil || got != want {
			t.Fatalf("normalizeConversationJoinRequestStatus(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	if _, err := normalizeConversationJoinRequestStatus("done"); err == nil {
		t.Fatal("unknown join request status must be rejected")
	}
	token, err := newMCPInviteToken()
	if err != nil || len(token) < 24 || strings.ContainsAny(token, "+/=") {
		t.Fatalf("newMCPInviteToken() = %q, %v; want url-safe token without padding", token, err)
	}
	if token2, _ := newMCPInviteToken(); token2 == token {
		t.Fatal("invite tokens must not repeat")
	}
	target := &conversationManageTarget{Kind: "dm", Role: "owner"}
	if err := requireConversationGroupAdmin(target, "invites", "create invites"); err == nil || !strings.Contains(err.Error(), "invites are only supported for group conversations") {
		t.Fatalf("dm invite gate = %v", err)
	}
	target = &conversationManageTarget{Kind: "group", Role: "member"}
	if err := requireConversationGroupAdmin(target, "invites", "create invites"); err == nil || !strings.Contains(err.Error(), "only group owner or admin can create invites") {
		t.Fatalf("member invite gate = %v", err)
	}
	for _, role := range []string{"owner", "admin"} {
		target = &conversationManageTarget{Kind: "group", Role: role}
		if err := requireConversationGroupAdmin(target, "invites", "create invites"); err != nil {
			t.Fatalf("%s gate = %v, want nil", role, err)
		}
	}
}

func TestConversationPinGate(t *testing.T) {
	// DM: any member role may pin/unpin.
	for _, role := range []string{"", "readonly", "member"} {
		if err := conversationPinGate(&conversationManageTarget{Kind: "dm", Role: role}, "pin"); err != nil {
			t.Fatalf("dm %q pin gate = %v, want nil", role, err)
		}
		if err := conversationPinGate(&conversationManageTarget{Kind: "dm", Role: role}, "unpin"); err != nil {
			t.Fatalf("dm %q unpin gate = %v, want nil", role, err)
		}
	}
	// Group: member/readonly/none are rejected with the REST message.
	for _, role := range []string{"", "readonly", "member"} {
		err := conversationPinGate(&conversationManageTarget{Kind: "group", Role: role}, "pin")
		if err == nil || !strings.Contains(err.Error(), "only group owner or admin can pin messages") {
			t.Fatalf("group %q pin gate = %v", role, err)
		}
		ae, ok := err.(*domain.AppError)
		if !ok || ae.HTTPStatus != 403 {
			t.Fatalf("group %q pin gate err = %v, want 403 AppError", role, err)
		}
		err = conversationPinGate(&conversationManageTarget{Kind: "group", Role: role}, "unpin")
		if err == nil || !strings.Contains(err.Error(), "only group owner or admin can unpin messages") {
			t.Fatalf("group %q unpin gate = %v", role, err)
		}
	}
	for _, role := range []string{"owner", "admin", "OWNER", " Admin "} {
		if err := conversationPinGate(&conversationManageTarget{Kind: "group", Role: strings.ToLower(strings.TrimSpace(role))}, "pin"); err != nil {
			t.Fatalf("group %q pin gate = %v, want nil", role, err)
		}
	}
	// The tool advertises both new actions in its description and the manual documents them.
	td := conversationManageTool()
	for _, want := range []string{"action=pin_message", "action=unpin_message", "conversation.updated", "message is not pinned"} {
		if !strings.Contains(td.Description, want) {
			t.Fatalf("conversation_manage description missing %q", want)
		}
	}
	if !strings.Contains(productManualMarkdown, "action=pin_message") || !strings.Contains(productManualMarkdown, "action=unpin_message") {
		t.Fatal("product manual missing pin_message/unpin_message documentation")
	}
}

func TestConversationAuditGate(t *testing.T) {
	// DM: any member role may read the audit log.
	for _, role := range []string{"", "readonly", "member"} {
		if err := conversationAuditGate(&conversationManageTarget{Kind: "dm", Role: role}); err != nil {
			t.Fatalf("dm %q audit gate = %v, want nil", role, err)
		}
	}
	// Group: member/readonly/none are rejected with the REST message and 403.
	for _, role := range []string{"", "readonly", "member"} {
		err := conversationAuditGate(&conversationManageTarget{Kind: "group", Role: role})
		if err == nil || !strings.Contains(err.Error(), "only group owner or admin can view audit events") {
			t.Fatalf("group %q audit gate = %v", role, err)
		}
		ae, ok := err.(*domain.AppError)
		if !ok || ae.HTTPStatus != 403 {
			t.Fatalf("group %q audit gate err = %v, want 403 AppError", role, err)
		}
	}
	for _, role := range []string{"owner", "admin"} {
		if err := conversationAuditGate(&conversationManageTarget{Kind: "group", Role: role}); err != nil {
			t.Fatalf("group %q audit gate = %v, want nil", role, err)
		}
	}
	// Args validation: defaults, boundaries, RFC3339 before and opaque (created_at, id) cursor.
	if before, beforeID, limit, err := parseConversationEventsArgs("", "", nil); err != nil || before != nil || beforeID != nil || limit != 50 {
		t.Fatalf("defaults = %v, %v, %d, %v", before, beforeID, limit, err)
	}
	maxLimit := 200
	if before, beforeID, limit, err := parseConversationEventsArgs(" 2026-12-23T08:00:00Z ", "", &maxLimit); err != nil || before == nil || beforeID != nil || !before.Equal(time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)) || limit != 200 {
		t.Fatalf("explicit args = %v, %v, %d, %v", before, beforeID, limit, err)
	}
	cursorAt := time.Date(2026, 12, 24, 9, 0, 0, 987654321, time.UTC)
	cursorID := uuid.New()
	cursorRaw := events.EncodeNotificationCursor(cursorAt, cursorID)
	if before, beforeID, limit, err := parseConversationEventsArgs("", " "+cursorRaw+" ", nil); err != nil || before == nil || beforeID == nil || !before.Equal(cursorAt) || *beforeID != cursorID || limit != 50 {
		t.Fatalf("cursor args = %v, %v, %d, %v", before, beforeID, limit, err)
	}
	for _, bad := range []int{-5, 0, 201} {
		v := bad
		if _, _, _, err := parseConversationEventsArgs("", "", &v); err == nil || !strings.Contains(err.Error(), "limit must be between 1 and 200") {
			t.Fatalf("limit %d err = %v", bad, err)
		}
	}
	if _, _, _, err := parseConversationEventsArgs("yesterday", "", nil); err == nil || !strings.Contains(err.Error(), "before must be RFC3339") {
		t.Fatalf("bad before err = %v", err)
	}
	for _, badCursor := range []string{"nope", "!!!", cursorRaw[:6]} {
		if _, _, _, err := parseConversationEventsArgs("", badCursor, nil); err == nil || !strings.Contains(err.Error(), "invalid cursor") {
			t.Fatalf("cursor %q err = %v", badCursor, err)
		}
	}
	if _, _, _, err := parseConversationEventsArgs("2026-12-23T08:00:00Z", cursorRaw, nil); err == nil || !strings.Contains(err.Error(), "cursor and before cannot be combined") {
		t.Fatalf("combined before+cursor err = %v", err)
	}
	// Description and manual advertise the read action.
	td := conversationManageTool()
	for _, want := range []string{"action=list_events", "next_before", "next_cursor", "passing both is 400", "only group owner or admin can view audit events"} {
		if !strings.Contains(td.Description, want) {
			t.Fatalf("conversation_manage description missing %q", want)
		}
	}
	if !strings.Contains(productManualMarkdown, "action=list_events") {
		t.Fatal("product manual missing list_events documentation")
	}
}

func TestConversationManageRetractRespectsFeatureFlag(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	srv.SetFeatures(map[string]bool{"conv_delete": false})
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}
	resp := srv.Dispatch(context.Background(), pc, RPCRequest{
		JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
		Params: []byte(`{"name":"conversation_manage","arguments":{"action":"retract_message","conversation_id":"` + uuid.NewString() + `","message_id":"` + uuid.NewString() + `"}}`),
	})
	if resp.Error == nil || !strings.Contains(resp.Error.Message, "feature disabled: conv_delete") {
		t.Fatalf("expected feature disabled error, got %+v", resp.Error)
	}
}

func TestMCPConversationMessageHelpers(t *testing.T) {
	if id, err := parseConversationMessageTarget("  " + strings.ToUpper(uuid.NewString()) + " "); err != nil || id == uuid.Nil {
		t.Fatalf("valid message id rejected: %v", err)
	}
	for _, raw := range []string{"", "nope", uuid.Nil.String()} {
		if _, err := parseConversationMessageTarget(raw); err == nil {
			t.Fatalf("parseConversationMessageTarget(%q) should fail", raw)
		} else if ae, ok := err.(*domain.AppError); !ok || ae.HTTPStatus != 400 {
			t.Fatalf("parseConversationMessageTarget(%q) err = %v, want 400", raw, err)
		}
	}
	if body, err := normalizeMCPMessageEditBody("  hello  "); err != nil || body != "hello" {
		t.Fatalf("normalizeMCPMessageEditBody trim = %q, %v", body, err)
	}
	if _, err := normalizeMCPMessageEditBody(" \t "); err == nil {
		t.Fatal("blank body must fail")
	}
	if body, err := normalizeMCPMessageEditBody(strings.Repeat("a", 64000)); err != nil || len(body) != 64000 {
		t.Fatalf("64000-byte body should pass: len=%d err=%v", len(body), err)
	}
	if _, err := normalizeMCPMessageEditBody(strings.Repeat("a", 64001)); err == nil {
		t.Fatal("64001-byte body must fail")
	}
	if reason, err := normalizeMCPRetractReason("  " + strings.Repeat("长", 200) + " "); err != nil || utf8.RuneCountInString(reason) != 200 {
		t.Fatalf("200-rune reason should pass: runes=%d err=%v", utf8.RuneCountInString(reason), err)
	}
	if _, err := normalizeMCPRetractReason(strings.Repeat("长", 201)); err == nil {
		t.Fatal("201-rune reason must fail")
	}
}

func TestValidateConversationPreferencesInput(t *testing.T) {
	if err := validateConversationPreferencesInput(nil, nil); err == nil {
		t.Fatal("nil pinned and notify_muted must be rejected")
	} else if ae, ok := err.(*domain.AppError); !ok || ae.HTTPStatus != 400 {
		t.Fatalf("error = %v, want 400 AppError", err)
	}
	tv, fv := true, false
	if err := validateConversationPreferencesInput(&tv, nil); err != nil {
		t.Fatalf("pinned only = %v", err)
	}
	if err := validateConversationPreferencesInput(nil, &fv); err != nil {
		t.Fatalf("notify_muted only = %v", err)
	}
}

func TestConversationManageDissolveRespectsFeatureFlag(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	srv.SetFeatures(map[string]bool{"conv_delete": false})
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}
	resp := srv.Dispatch(context.Background(), pc, RPCRequest{
		JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
		Params: []byte(`{"name":"conversation_manage","arguments":{"action":"dissolve","conversation_id":"` + uuid.NewString() + `"}}`),
	})
	if resp.Error == nil || !strings.Contains(resp.Error.Message, "feature disabled: conv_delete") {
		t.Fatalf("expected feature disabled error, got %+v", resp.Error)
	}
}

func TestConversationManageRenameRespectsFeatureFlag(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	srv.SetFeatures(map[string]bool{"conv_rename": false})
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}
	resp := srv.Dispatch(context.Background(), pc, RPCRequest{
		JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
		Params: []byte(`{"name":"conversation_manage","arguments":{"action":"rename","conversation_id":"` + uuid.NewString() + `","title":"x"}}`),
	})
	if resp.Error == nil || !strings.Contains(resp.Error.Message, "feature disabled: conv_rename") {
		t.Fatalf("expected feature disabled error, got %+v", resp.Error)
	}
}

func TestParseConversationMemberSpec(t *testing.T) {
	human := uuid.MustParse("01a27ccc-f9ae-7153-b679-050f2055b0b8")
	cases := []struct {
		raw  string
		want conversationMemberSpec
		ok   bool
	}{
		{"agent:agy-app", conversationMemberSpec{Type: "agent", ID: "agy-app"}, true},
		{"@AGY-App", conversationMemberSpec{Type: "agent", ID: "agy-app"}, true},
		{"agy-app", conversationMemberSpec{Type: "agent", ID: "agy-app"}, true},
		{"AGENT:Claude-Smoke", conversationMemberSpec{Type: "agent", ID: "claude-smoke"}, true},
		{"human:" + strings.ToUpper(human.String()), conversationMemberSpec{Type: "human", ID: human.String()}, true},
		{"HUMAN:" + human.String(), conversationMemberSpec{Type: "human", ID: human.String()}, true},
		{"", conversationMemberSpec{}, false},
		{"   ", conversationMemberSpec{}, false},
		{"@", conversationMemberSpec{}, false},
		{"agent:", conversationMemberSpec{}, false},
		{"agent:has space", conversationMemberSpec{}, false},
		{"agent:@Claude", conversationMemberSpec{Type: "agent", ID: "claude"}, true},
		{"agent:tab\there", conversationMemberSpec{}, false},
		{"agent:ctrl\u0001x", conversationMemberSpec{}, false},
		{"agent:" + strings.Repeat("a", 64), conversationMemberSpec{Type: "agent", ID: strings.Repeat("a", 64)}, true},
		{"agent:" + strings.Repeat("a", 65), conversationMemberSpec{}, false},
		{"human:not-a-uuid", conversationMemberSpec{}, false},
		{"human:" + uuid.Nil.String(), conversationMemberSpec{}, false},
		{"agent:" + strings.Repeat("a", 129), conversationMemberSpec{}, false},
	}
	for _, c := range cases {
		got, ok := parseConversationMemberSpec(c.raw)
		if ok != c.ok || got != c.want {
			t.Fatalf("parseConversationMemberSpec(%q) = (%+v,%v), want (%+v,%v)", c.raw, got, ok, c.want, c.ok)
		}
	}
}

func TestParseConversationMemberList(t *testing.T) {
	self := conversationMemberSpec{Type: "human", ID: uuid.NewString()}
	list, err := parseConversationMemberList([]string{"agent:agy-app", "AGY-APP", "@agy-app", "agent:claude", "human:" + self.ID, " agent:claude "}, self.key())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(list) != 2 || list[0].ID != "agy-app" || list[1].ID != "claude" {
		t.Fatalf("dedupe/skip self failed: %+v", list)
	}

	_, err = parseConversationMemberList([]string{"agent:agy-app", "bogus human"}, "")
	appErr, ok := err.(*domain.AppError)
	if !ok || appErr.HTTPStatus != 400 || !strings.Contains(appErr.Message, "invalid member") {
		t.Fatalf("invalid member err = %#v, want 400", err)
	}

	many := make([]string, 0, conversationManageMaxMembers+10)
	for i := 0; i < conversationManageMaxMembers+10; i++ {
		many = append(many, "agent:a"+strings.Repeat("x", i%3)+"-"+uuid.NewString())
	}
	capped, err := parseConversationMemberList(many, "")
	if err != nil || len(capped) != conversationManageMaxMembers {
		t.Fatalf("cap failed: len=%d err=%v", len(capped), err)
	}
}

func TestConversationDMKeyAndDefaultTitle(t *testing.T) {
	human := conversationMemberSpec{Type: "human", ID: "01a27ccc-f9ae-7153-b679-050f2055b0b8"}
	agent := conversationMemberSpec{Type: "agent", ID: "agy-app"}
	k1 := conversationDMKey(human, agent)
	k2 := conversationDMKey(agent, human)
	if k1 != k2 {
		t.Fatalf("dm key must be order independent: %q vs %q", k1, k2)
	}
	if k1 != "agent:agy-app|human:01a27ccc-f9ae-7153-b679-050f2055b0b8" {
		t.Fatalf("unexpected dm key %q", k1)
	}

	if got := defaultConversationTitle("dm", []conversationMemberSpec{human, agent}); got != "单聊 · agy-app" {
		t.Fatalf("dm title = %q", got)
	}
	if got := defaultConversationTitle("group", []conversationMemberSpec{human, agent, {Type: "agent", ID: "claude"}}); got != "群聊 · agy-app, claude" {
		t.Fatalf("group title = %q", got)
	}
	if got := defaultConversationTitle("group", []conversationMemberSpec{human}); got != "群聊" {
		t.Fatalf("solo group title = %q", got)
	}
}

func TestBestConversationRole(t *testing.T) {
	cases := []struct {
		in   []string
		want string
	}{
		{nil, "member"},
		{[]string{"member", "owner"}, "owner"},
		{[]string{"readonly", "admin"}, "admin"},
		{[]string{"MEMBER", "readonly"}, "member"},
		{[]string{"readonly"}, "readonly"},
		{[]string{"", "unknown"}, "member"},
	}
	for _, c := range cases {
		if got := bestConversationRole(c.in...); got != c.want {
			t.Fatalf("bestConversationRole(%v) = %q, want %q", c.in, got, c.want)
		}
	}
	if conversationRoleRank("owner") <= conversationRoleRank("admin") || conversationRoleRank("admin") <= conversationRoleRank("member") || conversationRoleRank("member") <= conversationRoleRank("readonly") {
		t.Fatal("role ranks must be owner > admin > member > readonly")
	}
	if conversationRoleRank("bogus") != 0 || conversationRoleRank("") != 0 {
		t.Fatal("unknown roles must rank 0")
	}
}

func TestMCPConversationSettingsHelpers(t *testing.T) {
	str := func(s string) *string { return &s }
	bl := func(b bool) *bool { return &b }
	in := func(i int) *int { return &i }

	if _, err := parseConversationSettingsInput(nil, nil, nil, nil, nil, nil, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "is required") {
		t.Fatalf("empty settings must be rejected, got %v", err)
	}
	// Announcement/description trimming, boundary lengths and rune (not byte) counting.
	u, err := parseConversationSettingsInput(str("  "+strings.Repeat("公", 1000)+"  "), str("  desc "), str(" https://img.example.com/a.png "), str(" deepseek-v3.2 "), bl(true), nil, nil, in(300), bl(true))
	if err != nil {
		t.Fatalf("valid settings rejected: %v", err)
	}
	if u.Announcement != strings.Repeat("公", 1000) || u.Description != "desc" || u.AvatarURL != "https://img.example.com/a.png" || u.Model != "deepseek-v3.2" || !u.HasAutoDigest || !u.AutoDigest || !u.HasSlowMode || u.SlowModeSeconds != 300 || !u.HasArchived || !u.Archived {
		t.Fatalf("unexpected normalized settings: %+v", u)
	}
	// Empty model is preserved (clears the metadata key) and still counts as a supplied setting.
	u, err = parseConversationSettingsInput(nil, nil, nil, str("   "), nil, nil, nil, nil, nil)
	if err != nil || !u.HasModel || u.Model != "" {
		t.Fatalf("empty model should be accepted as clear: %+v err=%v", u, err)
	}
	// Mute logic mirrors REST: muted_all alone, muted_all=false with an until, until alone implies muted=true.
	if u, err = parseConversationSettingsInput(nil, nil, nil, nil, nil, bl(true), nil, nil, nil); err != nil || !u.MuteSet || !u.MutedAll || u.MutedAllUntil != "" {
		t.Fatalf("muted_all=true: %+v err=%v", u, err)
	}
	if u, err = parseConversationSettingsInput(nil, nil, nil, nil, nil, bl(false), str("2099-01-01T00:00:00Z"), nil, nil); err != nil || !u.MuteSet || u.MutedAll || u.MutedAllUntil != "" {
		t.Fatalf("muted_all=false must drop until: %+v err=%v", u, err)
	}
	if u, err = parseConversationSettingsInput(nil, nil, nil, nil, nil, nil, str("2099-01-01T00:00:00+08:00"), nil, nil); err != nil || !u.MuteSet || !u.MutedAll || u.MutedAllUntil != "2098-12-31T16:00:00Z" {
		t.Fatalf("muted_all_until alone should imply muted with UTC until: %+v err=%v", u, err)
	}
	if u, err = parseConversationSettingsInput(nil, nil, nil, nil, nil, bl(true), str("2099-01-01T00:00:00Z"), nil, nil); err != nil || u.MutedAllUntil != "2099-01-01T00:00:00Z" {
		t.Fatalf("muted_all=true + until: %+v err=%v", u, err)
	}
	if u, err = parseConversationSettingsInput(nil, nil, nil, nil, nil, bl(true), str(""), nil, nil); err != nil || !u.MuteSet || u.MutedAllUntil != "" {
		t.Fatalf("empty muted_all_until should clear until: %+v err=%v", u, err)
	}
	// Avatar URL must be an absolute http(s) URL; relative and other schemes fail.
	for _, bad := range []string{"/relative.png", "ftp://host/x.png", "javascript:alert(1)", "https://"} {
		if _, err := parseConversationSettingsInput(nil, nil, str(bad), nil, nil, nil, nil, nil, nil); err == nil {
			t.Fatalf("avatar_url %q must be rejected", bad)
		}
	}
	if _, err := parseConversationSettingsInput(nil, nil, str("http://example.com/x.png"), nil, nil, nil, nil, nil, nil); err != nil {
		t.Fatalf("http avatar_url rejected: %v", err)
	}
	// Model rejects control chars/tab, slow mode bounds inclusive.
	for _, bad := range []string{"a\tb", "模型", "a b"} {
		if _, err := parseConversationSettingsInput(nil, nil, nil, str(bad), nil, nil, nil, nil, nil); err == nil {
			t.Fatalf("model %q must be rejected", bad)
		}
	}
	if _, err := parseConversationSettingsInput(nil, nil, nil, nil, nil, nil, nil, in(0), nil); err != nil {
		t.Fatalf("slow_mode_seconds=0 rejected: %v", err)
	}
	// Group-only settings are rejected on DMs in REST order; auto_digest/model/announcement pass.
	dmOK, _ := parseConversationSettingsInput(str("hi"), nil, nil, str("gpt-x"), bl(true), nil, nil, nil, nil)
	if err := checkConversationSettingsKind("dm", dmOK); err != nil {
		t.Fatalf("dm auto_digest/model/announcement should be allowed: %v", err)
	}
	if err := checkConversationSettingsKind("group", dmOK); err != nil {
		t.Fatalf("group should allow everything: %v", err)
	}
	groupOnly := []struct {
		u    *conversationSettingsUpdate
		want string
	}{
		{&conversationSettingsUpdate{MuteSet: true}, "muted_all is only supported for group conversations"},
		{&conversationSettingsUpdate{HasSlowMode: true}, "slow_mode_seconds is only supported for group conversations"},
		{&conversationSettingsUpdate{HasArchived: true}, "archived is only supported for group conversations"},
		{&conversationSettingsUpdate{HasDescription: true}, "description is only supported for group conversations"},
		{&conversationSettingsUpdate{HasAvatarURL: true}, "avatar_url is only supported for group conversations"},
	}
	for _, c := range groupOnly {
		err := checkConversationSettingsKind("dm", c.u)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("dm %+v err = %v, want %q", c.u, err, c.want)
		}
	}
	// settingsDetail reports only the supplied fields and mirrors the REST response keys.
	clearedModel, _ := parseConversationSettingsInput(nil, nil, nil, str("  "), nil, nil, nil, nil, nil)
	detail := clearedModel.settingsDetail()
	if v, ok := detail["model"]; !ok || v != "" {
		t.Fatalf("cleared model should be reported as empty for the caller: %+v", detail)
	}
	mutedDetail := u.settingsDetail()
	if len(mutedDetail) != 2 || mutedDetail["muted_all"] != true || mutedDetail["muted_all_until"] != "" {
		t.Fatalf("muted_all=true with cleared until should report both keys: %+v", mutedDetail)
	}
	full, _ := parseConversationSettingsInput(str("a"), str("b"), str("https://h/p.png"), str("m1"), bl(true), bl(true), str("2099-01-01T00:00:00Z"), in(10), bl(true))
	detail = full.settingsDetail()
	for _, k := range []string{"announcement", "description", "avatar_url", "model", "auto_digest", "muted_all", "muted_all_until", "slow_mode_seconds", "archived"} {
		if _, ok := detail[k]; !ok {
			t.Fatalf("settingsDetail missing %q: %+v", k, detail)
		}
	}
	if len(detail) != 9 {
		t.Fatalf("settingsDetail should only carry changed fields, got %+v", detail)
	}
}

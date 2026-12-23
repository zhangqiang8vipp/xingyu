package mcp

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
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
	if strings.Join(enumVals, ",") != "create,add_members,remove_member,rename,update_member,leave,transfer_owner,dissolve,set_preferences,edit_message,retract_message" {
		t.Fatalf("conversation_manage action enum = %v", actionProp["enum"])
	}
	for _, prop := range []string{"message_id", "body", "reason"} {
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
	if r := call(`{}`); r.Error == nil || !strings.Contains(r.Error.Message, "action must be create, add_members, remove_member, rename, update_member, leave, transfer_owner, dissolve, set_preferences, edit_message or retract_message") {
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

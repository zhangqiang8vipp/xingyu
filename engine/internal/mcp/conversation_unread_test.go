package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestValidateConversationMarkUnreadMessageID(t *testing.T) {
	if id, err := validateConversationMarkUnreadMessageID("  "); err != nil || id != uuid.Nil {
		t.Fatalf("blank message_id = %v err=%v, want nil uuid no error", id, err)
	}
	want := uuid.New()
	if id, err := validateConversationMarkUnreadMessageID(" " + strings.ToUpper(want.String()) + " "); err != nil || id != want {
		t.Fatalf("valid message_id = %v err=%v, want %s", id, err, want)
	}
	for _, bad := range []string{"nope", "123", uuid.Nil.String()} {
		_, err := validateConversationMarkUnreadMessageID(bad)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != 400 || appErr.Message != "message_id must be a uuid" {
			t.Fatalf("bad message_id %q err = %v, want 400 message_id must be a uuid", bad, err)
		}
	}
}

func TestConversationManageMarkUnreadValidationWithoutDB(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}, Scopes: map[string]bool{"knowledge:read": true}}
	call := func(args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"conversation_manage","arguments":` + args + `}`)})
	}
	conv := uuid.NewString()
	cases := []struct {
		args string
		want string
	}{
		{`{"action":"mark_unread"}`, "conversation_id or room is required"},
		{`{"action":"mark_unread","conversation_id":"nope"}`, "conversation_id must be a uuid"},
		{`{"action":"mark_unread","conversation_id":"` + conv + `","message_id":"nope"}`, "message_id must be a uuid"},
		{`{"action":"mark_unread","room":"r1","message_id":"` + uuid.Nil.String() + `"}`, "message_id must be a uuid"},
	}
	for _, c := range cases {
		r := call(c.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, c.want) {
			t.Fatalf("args %s err = %+v, want %q", c.args, r.Error, c.want)
		}
	}
	// Valid shapes pass validation and hit the nil-pool 503.
	for _, args := range []string{
		`{"action":"mark_unread","conversation_id":"` + conv + `"}`,
		`{"action":"mark_unread","room":"r1","from_agent":"claude"}`,
		`{"action":"mark_unread","conversation_id":"` + conv + `","message_id":"` + uuid.NewString() + `","from_agent":"@Claude"}`,
	} {
		r := call(args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Fatalf("valid args %s err = %+v, want 503 db unavailable", args, r.Error)
		}
	}
}

func TestConversationManageAdvertisesMarkUnread(t *testing.T) {
	td := conversationManageTool()
	desc := td.Description
	for _, want := range []string{"action=mark_unread", "DELETE /api/v1/conversations/{id}/read", "message not found in conversation", "reset"} {
		if !strings.Contains(desc, want) {
			t.Fatalf("conversation_manage description missing %q", want)
		}
	}
	props, _ := td.InputSchema["properties"].(map[string]any)
	actionProp, _ := props["action"].(map[string]any)
	enumVals, _ := actionProp["enum"].([]string)
	found := false
	for _, v := range enumVals {
		if v == "mark_unread" {
			found = true
		}
	}
	if !found {
		t.Fatalf("conversation_manage action enum missing mark_unread: %v", enumVals)
	}
	if len(enumVals) != 24 {
		t.Fatalf("conversation_manage action enum = %d values, want 24", len(enumVals))
	}
	for _, want := range []string{"action=mark_unread", "DELETE /api/v1/conversations/{id}/read", "reset=true"} {
		if !strings.Contains(productManualMarkdown, want) {
			t.Fatalf("product manual missing %q", want)
		}
	}
}

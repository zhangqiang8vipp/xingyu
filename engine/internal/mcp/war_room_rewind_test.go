package mcp

import (
	"strings"
	"testing"
)

// Every retraction path must release the sender's client_msg_id idempotency key, otherwise a
// later send reusing that key replays the retracted/superseded tombstone instead of posting a
// fresh message (master plan §24 for explicit retraction, §34 for rewind/supersede).
func TestRetractionPathsReleaseClientMsgID(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want []string
	}{
		{
			name: "room_rewind retract",
			sql:  rewindRetractUpdateSQL,
			want: []string{"'retracted', true", "client_msg_id = NULL", "WHERE id = ANY($1::uuid[])"},
		},
		{
			name: "room_post supersedes_id",
			sql:  supersedeRetractUpdateSQL,
			want: []string{"'retracted', true", "'superseded_by'", "client_msg_id = NULL", "WHERE id = $1 AND room = $3"},
		},
	}
	for _, tc := range cases {
		for _, w := range tc.want {
			if !strings.Contains(tc.sql, w) {
				t.Errorf("%s SQL missing %q:\n%s", tc.name, w, tc.sql)
			}
		}
		if strings.Index(tc.sql, "client_msg_id = NULL") > strings.Index(tc.sql, "WHERE") {
			t.Errorf("%s SQL must clear client_msg_id in the SET clause before WHERE", tc.name)
		}
	}
}

func TestConversationSendAdvertisesSupersedesAndRewindAck(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	tools := srv.tools
	var send, rewind *ToolDef
	for i := range tools {
		switch tools[i].Name {
		case "conversation_send":
			send = &tools[i]
		case "room_rewind":
			rewind = &tools[i]
		}
	}
	if send == nil || rewind == nil {
		t.Fatal("conversation_send/room_rewind missing from toolset")
	}
	props, _ := send.InputSchema["properties"].(map[string]any)
	for _, key := range []string{"supersedes_id", "rewind_ack_id"} {
		if _, ok := props[key]; !ok {
			t.Errorf("conversation_send schema missing %s", key)
		}
	}
	if !strings.Contains(send.Description, "supersedes_id") || !strings.Contains(send.Description, "release their key") {
		t.Errorf("conversation_send description should document supersedes_id and key release: %q", send.Description)
	}
	if !strings.Contains(rewind.Description, "client_msg_id") {
		t.Errorf("room_rewind description should document client_msg_id release: %q", rewind.Description)
	}
	if !strings.Contains(productManualMarkdown, "supersedes_id") || !strings.Contains(productManualMarkdown, "retracted or superseded messages release their key") {
		t.Error("product manual should document supersedes_id and key release")
	}
}

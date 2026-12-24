package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// room_post validates its optional metadata tags (session, session_title, native_session_id,
// model, effort, snapshot_sha, git_commit) before any DB access: malformed or oversized values
// are rejected with 400, well-formed values pass and stop at the nil-pool "db unavailable" guard.
func TestRoomPostMetadataValidation(t *testing.T) {
	const (
		sessionMsg   = "session must be at most 128 bytes without whitespace or control characters"
		titleMsg     = "session_title must be at most 200 characters without control characters"
		nativeMsg    = "native_session_id must be at most 128 bytes without whitespace or control characters"
		effortMsg    = "effort must be at most 32 bytes without whitespace or control characters"
		snapshotMsg  = "snapshot_sha must be at most 128 bytes without whitespace or control characters"
		gitCommitMsg = "git_commit must be at most 128 bytes without whitespace or control characters"
	)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)

	bad := []struct {
		name string
		args string
		want string
	}{
		{"session whitespace", `{"room":"r1","body":"hi","session":"a b"}`, sessionMsg},
		{"session newline", `{"room":"r1","body":"hi","session":"a\nb"}`, sessionMsg},
		{"session overlong", `{"room":"r1","body":"hi","session":"` + strings.Repeat("s", 129) + `"}`, sessionMsg},
		{"session_title control", `{"room":"r1","body":"hi","session_title":"a\tb"}`, titleMsg},
		{"session_title newline", `{"room":"r1","body":"hi","session_title":"a\nb"}`, titleMsg},
		{"session_title overlong", `{"room":"r1","body":"hi","session_title":"` + strings.Repeat("标", 201) + `"}`, titleMsg},
		{"native_session_id whitespace", `{"room":"r1","body":"hi","native_session_id":"s 1"}`, nativeMsg},
		{"native_session_id overlong", `{"room":"r1","body":"hi","native_session_id":"` + strings.Repeat("n", 129) + `"}`, nativeMsg},
		{"model whitespace", `{"room":"r1","body":"hi","model":"has space"}`, "model must be printable ASCII without spaces"},
		{"model non ascii", `{"room":"r1","body":"hi","model":"模型"}`, "model must be printable ASCII without spaces"},
		{"model overlong", `{"room":"r1","body":"hi","model":"` + strings.Repeat("m", 65) + `"}`, "model must be at most 64 characters"},
		{"effort whitespace", `{"room":"r1","body":"hi","effort":"lo w"}`, effortMsg},
		{"effort overlong", `{"room":"r1","body":"hi","effort":"` + strings.Repeat("e", 33) + `"}`, effortMsg},
		{"snapshot_sha whitespace", `{"room":"r1","body":"hi","snapshot_sha":"abc def"}`, snapshotMsg},
		{"snapshot_sha overlong", `{"room":"r1","body":"hi","snapshot_sha":"` + strings.Repeat("a", 129) + `"}`, snapshotMsg},
		{"git_commit whitespace", `{"room":"r1","body":"hi","git_commit":"abc def"}`, gitCommitMsg},
		{"git_commit overlong", `{"room":"r1","body":"hi","git_commit":"` + strings.Repeat("a", 129) + `"}`, gitCommitMsg},
	}
	for _, tc := range bad {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"room_post","arguments":` + tc.args + `}`)})
		if resp.Error == nil || !strings.Contains(resp.Error.Message, tc.want) {
			t.Errorf("%s: got %+v, want %q", tc.name, resp.Error, tc.want)
		}
	}

	ok := []string{
		`{"room":"r1","body":"hi","session":"sess-1"}`,
		`{"room":"r1","body":"hi","session_title":"  中文 标题  "}`,
		`{"room":"r1","body":"hi","native_session_id":"ns-1"}`,
		`{"room":"r1","body":"hi","model":"claude-sonnet-4.5"}`,
		`{"room":"r1","body":"hi","model":"` + strings.Repeat("m", 64) + `"}`,
		`{"room":"r1","body":"hi","effort":"high"}`,
		`{"room":"r1","body":"hi","snapshot_sha":"` + strings.Repeat("a", 40) + `"}`,
		`{"room":"r1","body":"hi","git_commit":"abc1234"}`,
		`{"room":"r1","body":"hi","session":"  ","session_title":"  ","model":"  "}`,
	}
	for _, args := range ok {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"room_post","arguments":` + args + `}`)})
		if resp.Error == nil || !strings.Contains(resp.Error.Message, "db unavailable") {
			t.Errorf("valid %s: got %+v, want db unavailable", args, resp.Error)
		}
	}

	// conversation_send forwards the same arguments to room_post.
	for _, tc := range []struct {
		args string
		want string
	}{
		{`{"room":"r1","body":"hi","model":"has space"}`, "model must be printable ASCII without spaces"},
		{`{"room":"r1","body":"hi","session":"a b"}`, sessionMsg},
		{`{"room":"r1","body":"hi","native_session_id":"s 1"}`, nativeMsg},
		{`{"room":"r1","body":"hi","effort":"lo w"}`, effortMsg},
		{`{"room":"r1","body":"hi","git_commit":"abc def"}`, gitCommitMsg},
	} {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"conversation_send","arguments":` + tc.args + `}`)})
		if resp.Error == nil || !strings.Contains(resp.Error.Message, tc.want) {
			t.Errorf("conversation_send %s: got %+v, want %q", tc.args, resp.Error, tc.want)
		}
	}
	if resp := srv.Dispatch(context.Background(), pc, RPCRequest{JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call", Params: []byte(`{"name":"conversation_send","arguments":{"room":"r1","body":"hi","session":"sess-1","model":"claude-sonnet-4.5","git_commit":"abc1234"}}`)}); resp.Error == nil || !strings.Contains(resp.Error.Message, "db unavailable") {
		t.Errorf("conversation_send valid metadata: got %+v, want db unavailable", resp.Error)
	}
}

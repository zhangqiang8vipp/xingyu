package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestNormalizeRoomStripsLeadingHash(t *testing.T) {
	cases := map[string]string{
		"":         "default",
		"   ":      "default",
		"#":        "default",
		"##  ":     "default",
		"#xingyu":  "xingyu",
		"##xingyu": "xingyu",
		" #alpha ": "alpha",
		"xingyu":   "xingyu",
	}
	for in, want := range cases {
		if got := normalizeRoom(in); got != want {
			t.Fatalf("normalizeRoom(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRoomReadDefaultOmitsRelaysAndReturnsLifecycleFields(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}

	res, err := srv.handleRoomRead(context.Background(), pc, json.RawMessage(`{"room":"r1"}`))
	if err != nil {
		t.Fatalf("handleRoomRead error: %v", err)
	}
	m := res.(map[string]any)
	if _, hasRelays := m["online_relays"]; hasRelays {
		t.Fatalf("default room_read must omit online_relays, got %#v", m)
	}
	if m["room_status"] != "active" || m["latest_message_id"] != "" {
		t.Fatalf("missing lifecycle fields: %#v", m)
	}
	if m["open_blockers_count"] != 0 {
		t.Fatalf("expected open_blockers_count=0, got %#v", m["open_blockers_count"])
	}
}

func TestRoomReadMessageIDsValidation(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}

	if _, err := srv.handleRoomRead(context.Background(), pc, json.RawMessage(`{"room":"r1","message_ids":["not-a-uuid"]}`)); err == nil || !strings.Contains(err.Error(), "message_ids must contain valid uuids") {
		t.Fatalf("expected bad uuid error, got %v", err)
	}
	if _, err := srv.handleRoomRead(context.Background(), pc, json.RawMessage(`{"room":"r1","message_ids":["00000000-0000-0000-0000-000000000000"]}`)); err == nil || !strings.Contains(err.Error(), "message_ids must contain valid uuids") {
		t.Fatalf("expected nil uuid error, got %v", err)
	}
	tooMany := make([]string, roomMaxMessageIDs+1)
	for i := range tooMany {
		tooMany[i] = uuid.NewString()
	}
	rawTooMany, _ := json.Marshal(map[string]any{"room": "r1", "message_ids": tooMany})
	if _, err := srv.handleRoomRead(context.Background(), pc, rawTooMany); err == nil || !strings.Contains(err.Error(), "at most 20 items") {
		t.Fatalf("expected max items error, got %v", err)
	}
	validRaw, _ := json.Marshal(map[string]any{"room": "r1", "message_ids": []string{uuid.NewString()}})
	if _, err := srv.handleRoomRead(context.Background(), pc, validRaw); err != nil {
		t.Fatalf("valid message_ids failed: %v", err)
	}
}

func TestRoomPostArtifactsResolvesIDAndCloseValidation(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}
	validSHA := strings.Repeat("a", 64)
	call := func(tool, args string) RPCResponse {
		return srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"` + tool + `","arguments":` + args + `}`),
		})
	}

	bad := []struct {
		args string
		want string
	}{
		{`{"room":"r1","body":"ok","resolves_id":"bad"}`, "resolves_id must be a uuid"},
		{`{"room":"r1","body":"ok","resolves_id":"00000000-0000-0000-0000-000000000000"}`, "resolves_id must be a uuid"},
		{`{"room":"r1","body":"ok","artifacts":[{"name":""}]}`, "artifacts[0].name is required"},
		{`{"room":"r1","body":"ok","artifacts":[{"name":"a\nb"}]}`, "artifacts[0].name is required"},
		{`{"room":"r1","body":"ok","artifacts":[{"name":"engine.tar.gz","sha256":"xyz"}]}`, "64-character hex string"},
		{`{"room":"r1","body":"ok","artifacts":[{"name":"engine.tar.gz","size":-1}]}`, "must be non-negative"},
	}
	for _, tc := range bad {
		r := call("room_post", tc.args)
		if r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("room_post %s: got %+v, want %q", tc.args, r.Error, tc.want)
		}
	}
	// Too many artifacts
	arts := make([]roomArtifact, roomMaxArtifacts+1)
	for i := range arts {
		arts[i] = roomArtifact{Name: "f"}
	}
	tooManyRaw, _ := json.Marshal(map[string]any{"room": "r1", "body": "ok", "artifacts": arts})
	if r := call("room_post", string(tooManyRaw)); r.Error == nil || !strings.Contains(r.Error.Message, "at most 20 items") {
		t.Errorf("too many artifacts: got %+v", r.Error)
	}

	// Valid resolves_id, artifacts and kind=close reach nil-pool guard on both room_post and conversation_send.
	for _, tool := range []string{"room_post", "conversation_send"} {
		args := `{"room":"r1","body":"done","kind":"close","resolves_id":"` + uuid.NewString() + `","artifacts":[{"name":"engine.tar.gz","path":"/tmp/engine.tar.gz","sha256":"` + strings.ToUpper(validSHA) + `","size":1024}]}`
		r := call(tool, args)
		if r.Error == nil || !strings.Contains(r.Error.Message, "db unavailable") {
			t.Errorf("%s valid payload: got %+v, want db unavailable", tool, r.Error)
		}
	}
	// Normalization lowercases SHA256 and trims fields.
	size := int64(42)
	gotArts, err := parseMCPArtifacts([]roomArtifact{{Name: " engine.conf ", Path: " /etc/engine.conf ", SHA256: " " + strings.ToUpper(validSHA) + " ", Size: &size}})
	if err != nil || len(gotArts) != 1 || gotArts[0].Name != "engine.conf" || gotArts[0].Path != "/etc/engine.conf" || gotArts[0].SHA256 != validSHA || *gotArts[0].Size != 42 {
		t.Fatalf("unexpected normalized artifacts: %+v err=%v", gotArts, err)
	}
}

func TestRoomWaitValidationAndGracefulTimeout(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	srv.waitPollInterval = 5 * time.Millisecond
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}

	for _, args := range []string{
		`{"room":"r1","timeout":0}`,
		`{"room":"r1","timeout":-5}`,
		`{"room":"r1","timeout":241}`,
	} {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"room_wait","arguments":` + args + `}`),
		})
		if resp.Error == nil || !strings.Contains(resp.Error.Message, "timeout must be between 1 and 240") {
			t.Fatalf("room_wait %s: got %+v, want timeout bounds 400", args, resp.Error)
		}
	}
	if _, err := srv.handleRoomWait(context.Background(), pc, json.RawMessage(`{"room":"r1","after":"bad"}`)); err == nil || !strings.Contains(err.Error(), "after must be a uuid") {
		t.Fatalf("bad after err = %v", err)
	}
	// Nil-pool returns timed_out=true with empty messages normally (no error).
	res, err := srv.handleRoomWait(context.Background(), pc, json.RawMessage(`{"room":"r1","for_agent":"@agy-app","timeout":120}`))
	if err != nil {
		t.Fatalf("room_wait must not error on timeout: %v", err)
	}
	m := res.(map[string]any)
	if m["timed_out"] != true || m["room_status"] != "active" || m["reader"] != "agent:agy-app" {
		t.Fatalf("unexpected room_wait response: %#v", m)
	}
	if msgs, ok := m["messages"].([]any); !ok || len(msgs) != 0 {
		t.Fatalf("expected empty messages slice, got %#v", m["messages"])
	}
}

func TestRoomCloseValidation(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}

	if _, err := srv.handleRoomClose(context.Background(), pc, json.RawMessage(`{"room":"r1","status":"paused"}`)); err == nil || !strings.Contains(err.Error(), "status must be active, closed, or archived") {
		t.Fatalf("invalid status err = %v", err)
	}
	if _, err := srv.handleRoomClose(context.Background(), pc, json.RawMessage(`{"room":"r1","from_agent":"a b"}`)); err == nil || !strings.Contains(err.Error(), "from_agent must be an agent handle") {
		t.Fatalf("invalid from_agent err = %v", err)
	}
	for _, st := range []string{"closed", "archived", "active"} {
		resp := srv.Dispatch(context.Background(), pc, RPCRequest{
			JSONRPC: "2.0", ID: []byte("1"), Method: "tools/call",
			Params: []byte(`{"name":"room_close","arguments":{"room":"r1","status":"` + st + `"}}`),
		})
		if resp.Error == nil || !strings.Contains(resp.Error.Message, "db unavailable") {
			t.Errorf("room_close status=%s: got %+v, want db unavailable", st, resp.Error)
		}
	}
	readerPC := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader"}}
	if _, err := srv.handleRoomClose(context.Background(), readerPC, json.RawMessage(`{"room":"r1"}`)); err == nil || !strings.Contains(err.Error(), "writer profile required") {
		t.Fatalf("reader must not close room, got %v", err)
	}
}

func TestRoomReadMessageItemIncludesStructuredFields(t *testing.T) {
	id := uuid.New()
	resID := uuid.New()
	size := int64(2048)
	arts := []roomArtifact{{Name: "engine.tar.gz", Path: "/dist/engine.tar.gz", SHA256: strings.Repeat("b", 64), Size: &size}}
	artsJSON, _ := json.Marshal(arts)
	metaJSON := []byte(`{"reply_to_id":"parent-1","references":["ref-a"],"sources":["src-1"],"resolved_by_agent":"agy-app"}`)
	longBody := strings.Repeat("中", 600)

	truncated := roomReadMessageItem(id, "doubao-app", "agy-app,workbuddy-app", []string{"agy-app", "workbuddy-app"}, "result", "done", nil, longBody, false, 100, "", "", "cid-1", &resID, artsJSON, metaJSON, time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC))
	if truncated["truncated"] != true || truncated["resolves_id"] != resID.String() || truncated["client_msg_id"] != "cid-1" || truncated["reply_to_id"] != "parent-1" || truncated["resolved_by_agent"] != "agy-app" {
		t.Fatalf("unexpected truncated item: %#v", truncated)
	}
	if _, ok := truncated["artifacts"].([]roomArtifact); !ok {
		t.Fatalf("missing artifacts in item: %#v", truncated)
	}
	full := roomReadMessageItem(id, "doubao-app", "agy-app", []string{"agy-app"}, "result", "done", nil, longBody, true, 100, "", "", "", nil, nil, nil, time.Now().UTC())
	if _, hasTrunc := full["truncated"]; hasTrunc || full["body"] != longBody {
		t.Fatalf("full item must not truncate: len=%d trunc=%v", len([]rune(full["body"].(string))), full["truncated"])
	}
}

func TestRoomWaitInMemoryDoorbellNotify(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	ch, unsub := srv.subscribeRoomWait("Trustmore")
	srv.notifyRoomWaiters("trustmore")
	select {
	case <-ch:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("expected immediate case-insensitive room wake-up")
	}
	unsub()
	srv.notifyRoomWaiters("Trustmore")
	select {
	case <-ch:
		t.Fatal("unsubscribed waiter must not be notified")
	default:
	}
	if roomWaitDefaultPoll < 10*time.Second || roomWaitDefaultPoll > 15*time.Second {
		t.Fatalf("roomWaitDefaultPoll = %v, want 10..15s", roomWaitDefaultPoll)
	}
}

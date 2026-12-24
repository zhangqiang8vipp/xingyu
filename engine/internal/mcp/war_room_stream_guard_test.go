package mcp

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// War Room live stream guards (master plan §152).
//
// HandleWarRoomStreamPost (REST POST /api/v1/war-room/stream, no MCP tool) used to dereference pc
// through pc.HasProfile before any nil guard, accept unbounded session/agent/phase/task_id/
// reply_to_id/model/effort/node_id strings (up to the 256 KiB REST body) straight into the tenant
// in-memory stream map and the tenant-wide war_room.stream SSE broadcast, never ran authorizeRoom
// for rooms bound to a workspace project, and let one writer grow the per-tenant map without bound
// inside the 45 s TTL window. Now a nil principal is 401 "unauthenticated" before the writer
// profile check, every string field is bounded with 400 before the map is touched, bound rooms
// follow the workspace ACL, and each tenant keeps at most warRoomStreamMaxPerTenant entries.
//
// VisibleWarRoomStreams is the read counterpart: GET /api/v1/war-room/stream and the
// WarRoomOverview live_streams list now hide streams of bound rooms the caller cannot access.

func TestWarRoomStreamNilPrincipalAndInputGuards(t *testing.T) {
	ctx := context.Background()
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	writer := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ActorType:    "user",
		ToolProfiles: []string{"reader", "writer"},
	}
	readerOnly := &domain.PrincipalContext{
		TenantID:     writer.TenantID,
		ActorID:      uuid.New(),
		ActorType:    "user",
		ToolProfiles: []string{"reader"},
	}

	checkErr := func(name string, err error, status int, msg string) {
		t.Helper()
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != status || appErr.Message != msg {
			t.Errorf("%s: err = %v, want %d %s", name, err, status, msg)
		}
	}

	// nil principal -> 401 before the writer profile check; missing profile -> 403.
	_, err := srv.HandleWarRoomStreamPost(ctx, nil, []byte(`{"room":"demo","agent":"claude"}`))
	checkErr("nil principal", err, http.StatusUnauthorized, "unauthenticated")
	_, err = srv.HandleWarRoomStreamPost(ctx, readerOnly, []byte(`{"room":"demo","agent":"claude"}`))
	checkErr("reader only", err, http.StatusForbidden, "writer profile required")

	// A nil server reports 503 instead of panicking on s.streamMu.
	var nilSrv *Server
	_, err = nilSrv.HandleWarRoomStreamPost(ctx, writer, []byte(`{"room":"demo","agent":"claude"}`))
	checkErr("nil server", err, http.StatusServiceUnavailable, "stream service unavailable")

	post := func(body string) (map[string]any, error) {
		return srv.HandleWarRoomStreamPost(ctx, writer, []byte(body))
	}

	_, err = post(`{`)
	checkErr("invalid JSON", err, http.StatusBadRequest, "invalid stream JSON")
	_, err = post(fmt.Sprintf(`{"room":"%s","agent":"claude"}`, strings.Repeat("r", mcpRoomArgMaxBytes+1)))
	checkErr("overlong room", err, http.StatusBadRequest, "room must be at most 128 bytes")

	tokenMsg := func(name string, max int) string {
		return fmt.Sprintf("%s must be at most %d bytes without whitespace or control characters", name, max)
	}
	_, err = post(fmt.Sprintf(`{"room":"demo","agent":"claude","session":"%s"}`, strings.Repeat("s", warRoomStreamSessionMaxBytes+1)))
	checkErr("overlong session", err, http.StatusBadRequest, tokenMsg("session", warRoomStreamSessionMaxBytes))
	_, err = post(`{"room":"demo","agent":"claude","session":"two words"}`)
	checkErr("session with whitespace", err, http.StatusBadRequest, tokenMsg("session", warRoomStreamSessionMaxBytes))
	_, err = post(`{"room":"demo"}`)
	checkErr("missing agent", err, http.StatusBadRequest, "agent is required")
	_, err = post(`{"room":"demo","agent":"   "}`)
	checkErr("blank agent", err, http.StatusBadRequest, "agent is required")
	_, err = post(fmt.Sprintf(`{"room":"demo","agent":"%s"}`, strings.Repeat("a", warRoomStreamAgentMaxBytes+1)))
	checkErr("overlong agent", err, http.StatusBadRequest, tokenMsg("agent", warRoomStreamAgentMaxBytes))
	_, err = post(`{"room":"demo","agent":"two agents"}`)
	checkErr("agent with whitespace", err, http.StatusBadRequest, tokenMsg("agent", warRoomStreamAgentMaxBytes))
	_, err = post(fmt.Sprintf(`{"room":"demo","agent":"claude","phase":"%s"}`, strings.Repeat("p", warRoomStreamPhaseMaxBytes+1)))
	checkErr("overlong phase", err, http.StatusBadRequest, tokenMsg("phase", warRoomStreamPhaseMaxBytes))
	_, err = post(fmt.Sprintf(`{"room":"demo","agent":"claude","task_id":"%s"}`, strings.Repeat("t", warRoomStreamTaskIDMaxBytes+1)))
	checkErr("overlong task_id", err, http.StatusBadRequest, tokenMsg("task_id", warRoomStreamTaskIDMaxBytes))
	_, err = post(fmt.Sprintf(`{"room":"demo","agent":"claude","reply_to_id":"%s"}`, strings.Repeat("t", warRoomStreamReplyToMaxBytes+1)))
	checkErr("overlong reply_to_id", err, http.StatusBadRequest, tokenMsg("reply_to_id", warRoomStreamReplyToMaxBytes))
	_, err = post(`{"room":"demo","agent":"claude","model":"bad model"}`)
	checkErr("model with whitespace", err, http.StatusBadRequest, "model must be printable ASCII without spaces")
	_, err = post(fmt.Sprintf(`{"room":"demo","agent":"claude","model":"%s"}`, strings.Repeat("m", 65)))
	checkErr("overlong model", err, http.StatusBadRequest, "model must be at most 64 characters")
	_, err = post(fmt.Sprintf(`{"room":"demo","agent":"claude","effort":"%s"}`, strings.Repeat("e", warRoomStreamEffortMaxBytes+1)))
	checkErr("overlong effort", err, http.StatusBadRequest, tokenMsg("effort", warRoomStreamEffortMaxBytes))
	_, err = post(fmt.Sprintf(`{"room":"demo","agent":"claude","node_id":"%s"}`, strings.Repeat("n", warRoomStreamNodeIDMaxBytes+1)))
	checkErr("overlong node_id", err, http.StatusBadRequest, tokenMsg("node_id", warRoomStreamNodeIDMaxBytes))

	// Valid post with a nil pool: defaults applied, values normalized, stream stored in memory.
	out, err := post(`{"room":"  Demo  ","agent":"  Claude ","phase":" WORKING ","session":"   ","task_id":" t1 ","model":"gpt-5","effort":"high","node_id":"node-1"}`)
	if err != nil {
		t.Fatalf("valid post: unexpected err=%v", err)
	}
	for k, want := range map[string]any{"ok": true, "done": false, "room": "Demo", "session": "default", "agent": "claude", "phase": "working"} {
		if out[k] != want {
			t.Errorf("valid post: %s = %#v, want %#v", k, out[k], want)
		}
	}
	srv.streamMu.RLock()
	bucket := srv.liveStreams[writer.TenantID]
	st, ok := bucket["demo:default:claude"]
	srv.streamMu.RUnlock()
	if !ok {
		t.Fatalf("valid post: stream key demo:default:claude not stored (bucket=%v)", bucket)
	}
	if st.TaskID != "t1" || st.Model != "gpt-5" || st.Effort != "high" || st.NodeID != "node-1" {
		t.Errorf("valid post: unexpected stored stream %+v", st)
	}

	// A "done" phase removes the stream entry instead of storing it.
	if _, err := post(`{"room":"demo","agent":"claude","phase":"done"}`); err != nil {
		t.Fatalf("done post: unexpected err=%v", err)
	}
	srv.streamMu.RLock()
	bucket = srv.liveStreams[writer.TenantID]
	srv.streamMu.RUnlock()
	if _, ok := bucket["demo:default:claude"]; ok {
		t.Error("done post: stream entry still present after phase=done")
	}

	// VisibleWarRoomStreams: nil principal / nil server are empty, nil pool lists what was stored.
	if got, err := srv.VisibleWarRoomStreams(ctx, nil, ""); err != nil || len(got) != 0 {
		t.Errorf("VisibleWarRoomStreams nil principal: got=%v err=%v", got, err)
	}
	if got, err := nilSrv.VisibleWarRoomStreams(ctx, writer, ""); err != nil || len(got) != 0 {
		t.Errorf("VisibleWarRoomStreams nil server: got=%v err=%v", got, err)
	}
	if _, err := post(`{"room":"demo","agent":"codex"}`); err != nil {
		t.Fatalf("second post: unexpected err=%v", err)
	}
	got, err := srv.VisibleWarRoomStreams(ctx, writer, "")
	if err != nil || len(got) != 1 || got[0].Agent != "codex" {
		t.Errorf("VisibleWarRoomStreams nil pool: got=%+v err=%v, want 1 codex stream", got, err)
	}
	if got, err := srv.VisibleWarRoomStreams(ctx, writer, "other"); err != nil || len(got) != 0 {
		t.Errorf("VisibleWarRoomStreams room filter: got=%+v err=%v", got, err)
	}
}

func TestWarRoomStreamCapsPerTenantEntries(t *testing.T) {
	ctx := context.Background()
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ActorType:    "user",
		ToolProfiles: []string{"writer"},
	}
	otherTenant := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		ActorType:    "user",
		ToolProfiles: []string{"writer"},
	}

	total := warRoomStreamMaxPerTenant + 44
	for i := 0; i < total; i++ {
		body := fmt.Sprintf(`{"room":"caproom","agent":"a%d"}`, i)
		if _, err := srv.HandleWarRoomStreamPost(ctx, pc, []byte(body)); err != nil {
			t.Fatalf("post %d: unexpected err=%v", i, err)
		}
		srv.streamMu.RLock()
		n := len(srv.liveStreams[pc.TenantID])
		srv.streamMu.RUnlock()
		if n > warRoomStreamMaxPerTenant {
			t.Fatalf("post %d: per-tenant bucket grew to %d entries, cap is %d", i, n, warRoomStreamMaxPerTenant)
		}
	}
	newest := fmt.Sprintf("caproom:default:a%d", total-1)
	srv.streamMu.RLock()
	bucket := srv.liveStreams[pc.TenantID]
	_, hasNewest := bucket[newest]
	n := len(bucket)
	srv.streamMu.RUnlock()
	if n != warRoomStreamMaxPerTenant {
		t.Errorf("after %d posts: bucket has %d entries, want %d", total, n, warRoomStreamMaxPerTenant)
	}
	if !hasNewest {
		t.Errorf("newest stream %q was evicted", newest)
	}

	// Updating an existing key never evicts another entry.
	if _, err := srv.HandleWarRoomStreamPost(ctx, pc, []byte(fmt.Sprintf(`{"room":"caproom","agent":"a%d","current_action":"still here"}`, total-1))); err != nil {
		t.Fatalf("update post: unexpected err=%v", err)
	}
	srv.streamMu.RLock()
	n = len(srv.liveStreams[pc.TenantID])
	srv.streamMu.RUnlock()
	if n != warRoomStreamMaxPerTenant {
		t.Errorf("update existing key: bucket has %d entries, want %d", n, warRoomStreamMaxPerTenant)
	}

	// Another tenant is capped independently.
	if _, err := srv.HandleWarRoomStreamPost(ctx, otherTenant, []byte(`{"room":"caproom","agent":"solo"}`)); err != nil {
		t.Fatalf("other tenant post: unexpected err=%v", err)
	}
	srv.streamMu.RLock()
	nOther := len(srv.liveStreams[otherTenant.TenantID])
	srv.streamMu.RUnlock()
	if nOther != 1 {
		t.Errorf("other tenant bucket has %d entries, want 1", nOther)
	}
}

func TestWarRoomStreamBoundRoomAuthorizeGuards(t *testing.T) {
	raw, err := os.ReadFile("war_room_stream.go")
	if err != nil {
		t.Fatalf("read war_room_stream.go: %v", err)
	}
	src := strings.ReplaceAll(string(raw), "\r\n", "\n")

	between := func(name, startMarker, endMarker string) string {
		t.Helper()
		start := strings.Index(src, startMarker)
		if start < 0 {
			t.Fatalf("%s: start marker %q not found", name, startMarker)
		}
		fn := src[start+len(startMarker):]
		if end := strings.Index(fn, endMarker); end >= 0 {
			fn = fn[:end]
		}
		return fn
	}
	assertOrder := func(name, fn string, markers []string) {
		t.Helper()
		prev := -1
		for _, m := range markers {
			idx := strings.Index(fn, m)
			if idx < 0 {
				t.Errorf("%s: marker %q not found", name, m)
				return
			}
			if idx <= prev {
				t.Errorf("%s: marker %q must come after previous marker", name, m)
				return
			}
			prev = idx
		}
	}

	handler := between("HandleWarRoomStreamPost", "func (s *Server) HandleWarRoomStreamPost(", "// ActiveWarRoomStreams")
	assertOrder("HandleWarRoomStreamPost", handler, []string{
		"if pc == nil {",
		`if !pc.HasProfile("writer") {`,
		"if s == nil {",
		"json.Unmarshal(raw, &in)",
		"validateRoomKeyLength(in.Room)",
		`parseMCPBoundedToken("session"`,
		`parseMCPBoundedToken("agent"`,
		`parseMCPBoundedToken("phase"`,
		`parseMCPBoundedToken("task_id"`,
		`parseMCPBoundedToken("reply_to_id"`,
		"parseMCPModel(in.Model)",
		`parseMCPBoundedToken("effort"`,
		`parseMCPBoundedToken("node_id"`,
		"clipTailRunes(in.ThoughtTail, 600)",
		"s.authorizeRoom(ctx, pc, in.Room)",
		"s.streamMu.Lock()",
		"for len(bucket) >= warRoomStreamMaxPerTenant {",
	})

	visible := between("VisibleWarRoomStreams", "func (s *Server) VisibleWarRoomStreams(", "// ActiveWarRoomStreams")
	for _, want := range []string{
		"if pc == nil || s == nil {",
		`s.appPool == nil || pc.ActorType != "user"`,
		"s.authorizeRoom(ctx, pc, roomFilter)",
		"FROM agent_room_projects b JOIN workspaces w ON w.id = b.workspace_id",
		`"db unavailable"`,
		"!bound[st.Room] || allowed[st.Room]",
	} {
		if !strings.Contains(visible, want) {
			t.Errorf("VisibleWarRoomStreams missing %q", want)
		}
	}
	if !strings.Contains(src, "§152") {
		t.Error("war_room_stream.go missing the §152 contract note")
	}

	rawWar, err := os.ReadFile("war_room.go")
	if err != nil {
		t.Fatalf("read war_room.go: %v", err)
	}
	war := strings.ReplaceAll(string(rawWar), "\r\n", "\n")
	if strings.Contains(war, `"live_streams":      s.ActiveWarRoomStreams(pc, roomFilter),`) {
		t.Error("WarRoomOverview still returns unfiltered live_streams")
	}
	ovStart := strings.Index(war, "liveStreams := s.ActiveWarRoomStreams(pc, roomFilter)")
	if ovStart < 0 {
		t.Fatal("WarRoomOverview liveStreams assignment not found")
	}
	assertOrder("WarRoomOverview live_streams", war[ovStart:], []string{
		"if len(boundRooms) > 0 {",
		"if canSee(st.Room) {",
		`"live_streams":      liveStreams,`,
	})

	rawRouter, err := os.ReadFile("../httpapi/router.go")
	if err != nil {
		t.Fatalf("read router.go: %v", err)
	}
	router := strings.ReplaceAll(string(rawRouter), "\r\n", "\n")
	if strings.Contains(router, `"live_streams": r.svc.MCP.ActiveWarRoomStreams(pc, room),`) {
		t.Error("GET /war-room/stream still returns unfiltered live_streams")
	}
	if !strings.Contains(router, "live, err := r.svc.MCP.VisibleWarRoomStreams(req.Context(), pc, room)") {
		t.Error("GET /war-room/stream does not call VisibleWarRoomStreams")
	}
}

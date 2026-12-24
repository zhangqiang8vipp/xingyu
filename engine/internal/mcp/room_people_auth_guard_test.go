package mcp

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// War Room human endpoint guards (master plan §151).
//
// RoomPeople (REST GET /api/v1/war-room/people) lists project members, online humans and open
// human dispatches for a room. Rooms bound to a project workspace must follow the workspace ACL:
// before §151 any authenticated tenant member could read the workspace member roster (display
// names, handles, emails), online presence and open dispatches of a bound room that
// RecordRoomPresence already refused to heartbeat into. RoomPeople now runs authorizeRoom after
// the nil-principal guard and the nil-pool short circuit, so non-members get 403 "not a member of
// this room's project" while unbound rooms keep the legacy tenant-wide behaviour.
//
// The nil-principal guard and argument validation of RecordRoomPresence, RoomPeople,
// TransitionRoomTask and DeleteRoom now all run before any pool or database access; a nil
// principal returns 401 "unauthenticated" instead of panicking on pc.ActorType / pc.TenantID.

func TestWarRoomPeopleNilPrincipalGuards(t *testing.T) {
	ctx := context.Background()
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ActorType: "user"}
	agent := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ActorType: "agent"}

	checkErr := func(name string, err error, status int, msg string) {
		t.Helper()
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != status || appErr.Message != msg {
			t.Errorf("%s: err = %v, want %d %s", name, err, status, msg)
		}
	}

	// RoomPeople: room key first, then nil principal, then the nil-pool short circuit.
	_, err := srv.RoomPeople(ctx, nil, strings.Repeat("r", mcpRoomArgMaxBytes+1))
	checkErr("RoomPeople overlong room + nil principal", err, http.StatusBadRequest, "room must be at most 128 bytes")
	_, err = srv.RoomPeople(ctx, nil, "demo")
	checkErr("RoomPeople nil principal", err, http.StatusUnauthorized, "unauthenticated")
	out, err := srv.RoomPeople(ctx, pc, "  demo  ")
	if err != nil {
		t.Fatalf("RoomPeople nil pool: unexpected err=%v", err)
	}
	if out["room"] != "demo" || out["room_project"] != nil {
		t.Errorf("RoomPeople nil pool: room=%v room_project=%v", out["room"], out["room_project"])
	}
	for _, key := range []string{"online_humans", "room_members", "pending_human_dispatches"} {
		items, ok := out[key].([]any)
		if !ok || len(items) != 0 {
			t.Errorf("RoomPeople nil pool: %s = %#v, want empty []any", key, out[key])
		}
	}

	// RecordRoomPresence: nil principal is rejected before the nil-pool short circuit.
	_, err = srv.RecordRoomPresence(ctx, nil, "demo", "online")
	checkErr("RecordRoomPresence nil principal", err, http.StatusUnauthorized, "unauthenticated")
	// A nil pool keeps the legacy {"ok": true} short circuit for any non-nil principal.
	if res, err := srv.RecordRoomPresence(ctx, pc, "demo", "online"); err != nil || len(res) != 1 || res["ok"] != true {
		t.Errorf("RecordRoomPresence nil pool: res=%v err=%v", res, err)
	}
	if res, err := srv.RecordRoomPresence(ctx, agent, "demo", "away"); err != nil || len(res) != 1 || res["ok"] != true {
		t.Errorf("RecordRoomPresence nil pool agent: res=%v err=%v", res, err)
	}

	// TransitionRoomTask / ClaimRoomMessage: message id and action validate before the principal
	// and the pool; nil principal is 401 and a nil pool is 503.
	id := uuid.New().String()
	_, err = srv.ClaimRoomMessage(ctx, nil, "not-a-uuid")
	checkErr("ClaimRoomMessage bad id", err, http.StatusBadRequest, "invalid message id")
	_, err = srv.ClaimRoomMessage(ctx, nil, "  "+id+"  ")
	checkErr("ClaimRoomMessage nil principal", err, http.StatusUnauthorized, "unauthenticated")
	_, err = srv.TransitionRoomTask(ctx, nil, id, "bogus")
	checkErr("TransitionRoomTask bad action", err, http.StatusBadRequest, "unsupported task action")
	_, err = srv.TransitionRoomTask(ctx, agent, id, "claim")
	checkErr("TransitionRoomTask nil pool", err, http.StatusServiceUnavailable, "db unavailable")
	_, err = srv.TransitionRoomTask(ctx, &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ActorType: "agent"}, id, "complete")
	checkErr("TransitionRoomTask agent nil pool", err, http.StatusServiceUnavailable, "db unavailable")

	// DeleteRoom: room key -> nil principal -> actor type -> room name -> pool.
	_, err = srv.DeleteRoom(ctx, nil, strings.Repeat("r", mcpRoomArgMaxBytes+1), false, "")
	checkErr("DeleteRoom overlong room + nil principal", err, http.StatusBadRequest, "room must be at most 128 bytes")
	_, err = srv.DeleteRoom(ctx, nil, "demo", false, "")
	checkErr("DeleteRoom nil principal", err, http.StatusUnauthorized, "unauthenticated")
	_, err = srv.DeleteRoom(ctx, agent, "demo", false, "")
	checkErr("DeleteRoom agent principal", err, http.StatusForbidden, "human account required")
	_, err = srv.DeleteRoom(ctx, pc, "   ", false, "")
	checkErr("DeleteRoom empty room", err, http.StatusBadRequest, "room is required")
	_, err = srv.DeleteRoom(ctx, pc, "demo", false, "")
	checkErr("DeleteRoom nil pool", err, http.StatusServiceUnavailable, "db unavailable")
}

func TestWarRoomPeopleAuthorizesBoundRooms(t *testing.T) {
	raw, err := os.ReadFile("war_room_people.go")
	if err != nil {
		t.Fatalf("read war_room_people.go: %v", err)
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
				t.Errorf("%s: marker %q (at %d) must come after previous marker (at %d)", name, m, idx, prev)
				return
			}
			prev = idx
		}
	}

	people := between("RoomPeople", "func (s *Server) RoomPeople(", "// InviteRoomMember grants")
	assertOrder("RoomPeople", people, []string{
		"validateRoomKeyLength(room)",
		"if pc == nil {",
		"if s == nil || s.appPool == nil {",
		"s.authorizeRoom(ctx, pc, room)",
		"s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {",
	})
	if strings.Contains(people, "\tif s.appPool == nil {") {
		t.Error("RoomPeople still dereferences s.appPool without the nil-receiver guard")
	}

	presence := between("RecordRoomPresence", "func (s *Server) RecordRoomPresence(", "// RoomPeople lists")
	assertOrder("RecordRoomPresence", presence, []string{
		"validateRoomKeyLength(room)",
		"if pc == nil {",
		"if s == nil || s.appPool == nil {",
		`pc.ActorType != "user"`,
		"s.authorizeRoom(ctx, pc, room)",
		"s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {",
	})

	transition := between("TransitionRoomTask", "func (s *Server) TransitionRoomTask(", "// ClaimRoomMessage lets")
	assertOrder("TransitionRoomTask", transition, []string{
		"uuid.Parse(strings.TrimSpace(messageID))",
		`action != "claim" && action != "complete" && action != "retry"`,
		"if pc == nil {",
		"if s == nil || s.appPool == nil {",
		`pc.ActorType != "user"`,
		"s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {",
	})

	rawDel, err := os.ReadFile("war_room_delete.go")
	if err != nil {
		t.Fatalf("read war_room_delete.go: %v", err)
	}
	delSrc := strings.ReplaceAll(string(rawDel), "\r\n", "\n")
	start := strings.Index(delSrc, "func (s *Server) DeleteRoom(")
	if start < 0 {
		t.Fatal("DeleteRoom not found")
	}
	delFn := delSrc[start:]
	assertOrder("DeleteRoom", delFn, []string{
		"validateRoomKeyLength(room)",
		"if pc == nil {",
		`pc.ActorType != "user"`,
		"raw := strings.TrimSpace(room)",
		`"room is required"`,
		"if s == nil || s.appPool == nil {",
		"err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {",
	})
	if strings.Contains(delFn, "if pc == nil || pc.ActorType != \"user\" {") {
		t.Error("DeleteRoom still folds a nil principal into the 403 actor-type branch")
	}

	// authorizeRoom is the shared gate: bound rooms require a workspace role for human callers.
	auth := between("authorizeRoom", "func (s *Server) authorizeRoom(", "// RecordRoomPresence upserts")
	for _, want := range []string{
		`if s.appPool == nil || pc == nil || pc.TenantID == uuid.Nil || pc.ActorType != "user" {`,
		"wsID, err := s.roomWorkspaceTx(ctx, tx, room)",
		`if role == "" {`,
		`return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "not a member of this room's project", nil)`,
	} {
		if !strings.Contains(auth, want) {
			t.Errorf("authorizeRoom missing %q", want)
		}
	}
	// The RoomPeople doc comment records the §151 contract.
	docStart := strings.Index(src, "// RoomPeople lists project members")
	if docStart < 0 || !strings.Contains(src[docStart:docStart+900], "§151") || !strings.Contains(src[docStart:docStart+900], "workspace ACL") {
		t.Error("RoomPeople doc comment missing the §151 workspace ACL note")
	}
}

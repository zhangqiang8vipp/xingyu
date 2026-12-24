package mcp

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
)

// War Room SSE audience scoping (master plan §153).
//
// War-room SSE events used to be tenant-wide broadcasts, so a tenant member subscribed to
// GET /api/v1/events/stream received room keys, message ids/kinds, lease keys and live stream
// payloads for rooms bound to workspace projects they cannot access (the REST read side was
// closed in §151/§152). Every room-scoped broadcast now goes through broadcastRoomEvent /
// broadcastRoomEventTo: bound rooms fan out only to the workspace owner plus active human ACL
// grantees, unbound rooms keep the tenant-wide broadcast, and DeleteRoom resolves the audience
// before it deletes the room's binding rows.

func TestRoomSseScopeAudienceDelivery(t *testing.T) {
	ctx := context.Background()
	tenant := uuid.New()
	member := uuid.New()
	other := uuid.New()
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)

	// Real hub delivery: bound room reaches the grantee only, unbound reaches everyone.
	hub := events.NewSSEHub()
	srv.SetSSE(hub)
	memberCh, unsubMember := hub.SubscribeScoped(tenant, member)
	defer unsubMember()
	otherCh, unsubOther := hub.SubscribeScoped(tenant, other)
	defer unsubOther()
	unscopedCh, unsubUnscoped := hub.Subscribe(tenant)
	defer unsubUnscoped()

	srv.broadcastRoomEventTo(tenant, "war_room.stream", map[string]any{"room": "proj-a"}, roomAudience{
		bound:      true,
		recipients: map[uuid.UUID]struct{}{member: {}},
	})
	select {
	case msg := <-memberCh:
		if !strings.Contains(string(msg), `"event":"war_room.stream"`) || !strings.Contains(string(msg), `"proj-a"`) {
			t.Fatalf("unexpected member event: %s", string(msg))
		}
	case <-time.After(time.Second):
		t.Fatal("workspace member did not receive the bound-room event")
	}
	select {
	case msg := <-otherCh:
		t.Fatalf("non-member received a bound-room event: %s", string(msg))
	case <-time.After(80 * time.Millisecond):
	}
	select {
	case <-unscopedCh:
	case <-time.After(time.Second):
		t.Fatal("unscoped internal subscriber should still receive scoped events")
	}

	// Fail closed: a bound room with zero resolvable recipients reaches no scoped subscriber.
	empty := map[uuid.UUID]struct{}{}
	srv.broadcastRoomEventTo(tenant, "war_room.message", map[string]any{"room": "proj-a"}, roomAudience{bound: true, recipients: empty})
	for name, ch := range map[string]chan []byte{"member": memberCh, "other": otherCh} {
		select {
		case msg := <-ch:
			t.Fatalf("%s received an event for a bound room with no recipients: %s", name, string(msg))
		case <-time.After(80 * time.Millisecond):
		}
	}
	select {
	case <-unscopedCh:
	case <-time.After(time.Second):
		t.Fatal("unscoped internal subscriber missed the empty-audience event")
	}

	// Unbound room keeps the legacy tenant-wide broadcast.
	srv.broadcastRoomEventTo(tenant, "war_room.message", map[string]any{"room": "legacy"}, roomAudience{})
	for name, ch := range map[string]chan []byte{"member": memberCh, "other": otherCh} {
		select {
		case msg := <-ch:
			if !strings.Contains(string(msg), `"legacy"`) {
				t.Fatalf("%s got unexpected payload: %s", name, string(msg))
			}
		case <-time.After(time.Second):
			t.Fatalf("%s missed the unbound-room tenant-wide event", name)
		}
	}
	<-unscopedCh

	// No pool (offline tests) cannot consult bindings: legacy tenant-wide delivery.
	srv2 := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	hub2 := events.NewSSEHub()
	srv2.SetSSE(hub2)
	chA, unsubA := hub2.SubscribeScoped(tenant, member)
	defer unsubA()
	chB, unsubB := hub2.SubscribeScoped(tenant, other)
	defer unsubB()
	pc := &domain.PrincipalContext{TenantID: tenant, ActorID: other, ActorType: "user"}
	srv2.broadcastRoomEvent(context.Background(), pc, "room-x", "war_room.lease", map[string]any{"room": "room-x"})
	for name, ch := range map[string]chan []byte{"member": chA, "other": chB} {
		select {
		case <-ch:
		case <-time.After(time.Second):
			t.Fatalf("%s missed the nil-pool legacy broadcast", name)
		}
	}
	// Heartbeat without a pool (offline) keeps the legacy single tenant-wide event.
	srv2.broadcastRoomHeartbeat(ctx, pc, "node-1", "online", []string{"room-x", "room-y"})
	for name, ch := range map[string]chan []byte{"member": chA, "other": chB} {
		select {
		case msg := <-ch:
			if !strings.Contains(string(msg), `"event":"war_room.heartbeat"`) || !strings.Contains(string(msg), "room-y") {
				t.Fatalf("%s got unexpected heartbeat: %s", name, string(msg))
			}
		case <-time.After(time.Second):
			t.Fatalf("%s missed the nil-pool heartbeat", name)
		}
	}
}

func TestRoomSseScopeNilGuards(t *testing.T) {
	ctx := context.Background()
	tenant := uuid.New()
	pc := &domain.PrincipalContext{TenantID: tenant, ActorID: uuid.New(), ActorType: "user"}

	// nil server / nil hub / nil principal / zero tenant are no-ops without panicking.
	var nilSrv *Server
	nilSrv.broadcastRoomEvent(ctx, pc, "room", "war_room.message", nil)
	nilSrv.broadcastRoomEventTo(tenant, "war_room.message", nil, roomAudience{})

	rec := &recordingBroadcaster{}
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	srv.broadcastRoomEvent(ctx, pc, "room", "war_room.message", nil)
	srv.broadcastRoomEventTo(tenant, "war_room.message", nil, roomAudience{})
	if len(rec.broadcasts)+len(rec.scoped) != 0 {
		t.Fatalf("nil hub recorded events")
	}
	srv.SetSSE(rec)
	srv.broadcastRoomEvent(ctx, nil, "room", "war_room.message", nil)
	srv.broadcastRoomEventTo(uuid.Nil, "war_room.message", nil, roomAudience{})
	if len(rec.broadcasts)+len(rec.scoped) != 0 {
		t.Fatalf("nil principal / zero tenant recorded events: %+v", rec)
	}

	// Audience allow check.
	u1, u2 := uuid.New(), uuid.New()
	if !(roomAudience{}).allows(u2) {
		t.Fatal("unbound audience should allow everyone")
	}
	bound := roomAudience{bound: true, recipients: map[uuid.UUID]struct{}{u1: {}}}
	if !bound.allows(u1) || bound.allows(u2) {
		t.Fatal("bound audience allow check is wrong")
	}

	// nil-pool lookups resolve to the legacy unbound audience.
	aud, err := srv.roomAudienceFor(ctx, tenant, "room")
	if err != nil || aud.bound {
		t.Fatalf("nil-pool roomAudienceFor = %+v, %v", aud, err)
	}
	recips, err := roomWorkspaceRecipientsTx(ctx, nil, uuid.Nil)
	if err != nil || len(recips) != 0 || recips == nil {
		t.Fatalf("zero workspace recipients = %v, %v", recips, err)
	}
}

func TestRoomSseScopeSourceGuards(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	mustContain := func(name, src string, needles ...string) {
		t.Helper()
		for _, n := range needles {
			if !strings.Contains(src, n) {
				t.Fatalf("%s missing %q", name, n)
			}
		}
	}
	mustNotContain := func(name, src string, needles ...string) {
		t.Helper()
		for _, n := range needles {
			if strings.Contains(src, n) {
				t.Fatalf("%s still contains %q", name, n)
			}
		}
	}

	scope := read("room_sse_scope.go")
	mustContain("room_sse_scope.go", scope,
		"func (s *Server) broadcastRoomEvent(",
		"func (s *Server) broadcastRoomEventTo(",
		"func (s *Server) broadcastRoomHeartbeat(",
		"func (s *Server) roomAudienceFor(",
		"func roomWorkspaceRecipientsTx(",
		"BroadcastScoped(tenantID, eventType, payload, aud.recipients)",
		"mcp room sse audience lookup failed",
		"§153",
	)

	stream := read("war_room_stream.go")
	mustContain("war_room_stream.go", stream,
		`s.broadcastRoomEvent(ctx, pc, in.Room, "war_room.stream"`,
		"§153",
	)
	mustNotContain("war_room_stream.go", stream, `s.sse.Broadcast(pc.TenantID, "war_room.stream"`)

	wr := read("war_room.go")
	mustContain("war_room.go", wr,
		`s.broadcastRoomEvent(ctx, pc, room, "war_room.message"`,
		`s.broadcastRoomEvent(ctx, pc, room, "war_room.lease"`,
		`s.broadcastRoomHeartbeat(ctx, pc, nid, st, normRooms)`,
	)
	mustNotContain("war_room.go", wr, `s.sse.Broadcast(pc.TenantID, "war_room.message"`, `s.sse.Broadcast(pc.TenantID, "war_room.lease"`, `s.sse.Broadcast(pc.TenantID, "war_room.heartbeat"`)

	people := read("war_room_people.go")
	mustContain("war_room_people.go", people,
		`s.broadcastRoomEvent(ctx, pc, room, "war_room.people"`,
		`roomOut, _ := out["room"].(string)`,
		`s.broadcastRoomEvent(ctx, pc, roomOut, "war_room.message"`,
	)
	mustNotContain("war_room_people.go", people, `s.sse.Broadcast(pc.TenantID, "war_room.`)

	rewind := read("war_room_rewind.go")
	mustContain("war_room_rewind.go", rewind,
		`s.broadcastRoomEvent(ctx, pc, room, "war_room.rewind"`,
		`s.broadcastRoomEvent(ctx, pc, room, "war_room.rewind_restored"`,
	)
	mustNotContain("war_room_rewind.go", rewind, `s.sse.Broadcast(pc.TenantID, "war_room.`)

	relay := read("relay_poll.go")
	mustContain("relay_poll.go", relay,
		`evRoom, _ := ev["room"].(string)`,
		`s.broadcastRoomEvent(ctx, pc, evRoom, "war_room.message", ev)`,
	)
	mustNotContain("relay_poll.go", relay, `s.sse.Broadcast(pc.TenantID, "war_room.`)

	del := read("war_room_delete.go")
	mustContain("war_room_delete.go", del,
		"aud := roomAudience{}",
		"recipients, rerr := roomWorkspaceRecipientsTx(ctx, tx, wsID)",
		"aud = roomAudience{bound: true, recipients: recipients}",
		`s.broadcastRoomEventTo(pc.TenantID, "war_room.room_deleted"`,
		"}, aud)",
	)
	mustNotContain("war_room_delete.go", del, `s.sse.Broadcast(pc.TenantID, "war_room.`)

	// Sweep: no file in package mcp may still tenant-broadcast a war_room.* SSE event.
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || name == "room_sse_scope.go" {
			continue
		}
		src := read(name)
		if strings.Contains(src, `s.sse.Broadcast(pc.TenantID, "war_room.`) || strings.Contains(src, `s.sse.Broadcast(tenantID, "war_room.`) {
			t.Fatalf("%s still broadcasts a war_room event tenant-wide", name)
		}
	}
}

type recordingBroadcaster struct {
	broadcasts []string
	scoped     []string
}

func (r *recordingBroadcaster) Broadcast(tenantID uuid.UUID, eventType string, payload any) {
	r.broadcasts = append(r.broadcasts, eventType)
}

func (r *recordingBroadcaster) BroadcastScoped(tenantID uuid.UUID, eventType string, payload any, recipients map[uuid.UUID]struct{}) {
	r.scoped = append(r.scoped, eventType)
}

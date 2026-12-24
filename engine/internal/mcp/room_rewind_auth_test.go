package mcp

import (
	"os"
	"strings"
	"testing"
)

// TestRoomRewindAuthorizesBoundRooms guards §170: rewind/retract and restore must run the shared
// bound-room workspace ACL check inside the mutation transaction before any UPDATE, including all
// rooms touched by a restore batch and the checkpoint card room.
func TestRoomRewindAuthorizesBoundRooms(t *testing.T) {
	raw, err := os.ReadFile("war_room_rewind.go")
	if err != nil {
		t.Fatalf("read war_room_rewind.go: %v", err)
	}
	src := strings.ReplaceAll(string(raw), "\r\n", "\n")
	mainStart := strings.Index(src, "func (s *Server) HandleRoomRewind(")
	restoreStart := strings.Index(src, "func (s *Server) handleRoomRewindRestore(")
	if mainStart < 0 || restoreStart <= mainStart {
		t.Fatal("rewind function boundaries not found")
	}
	mainFn := src[mainStart:restoreStart]
	restoreFn := src[restoreStart:]

	if got := strings.Count(mainFn, "s.authorizeRoomTx(ctx, tx, pc, room)"); got != 1 {
		t.Fatalf("rewind/retract authorize calls = %d, want 1", got)
	}
	idxMain := func(marker string) int { return strings.Index(mainFn, marker) }
	mismatch := idxMain("target message does not belong to specified room")
	auth := idxMain("s.authorizeRoomTx(ctx, tx, pc, room)")
	scan := idxMain("sess = strings.TrimSpace(in.Session)")
	retractExec := idxMain("tx.Exec(ctx, rewindRetractUpdateSQL")
	for name, v := range map[string]int{"mismatch": mismatch, "auth": auth, "scan": scan, "retractExec": retractExec} {
		if v < 0 {
			t.Fatalf("rewind marker %s not found", name)
		}
	}
	if !(mismatch < auth && auth < scan && auth < retractExec) {
		t.Fatalf("rewind auth ordering wrong: mismatch=%d auth=%d scan=%d retractExec=%d", mismatch, auth, scan, retractExec)
	}

	if got := strings.Count(restoreFn, "s.authorizeRoomTx(ctx, tx, pc, r)"); got != 1 {
		t.Fatalf("restore authorize calls = %d, want 1", got)
	}
	idxRestore := func(marker string) int { return strings.Index(restoreFn, marker) }
	retractRooms := idxRestore("SELECT DISTINCT room FROM agent_room_messages")
	cpQuery := idxRestore("SELECT id, room, metadata")
	cpRoom := idxRestore("authRooms[cpRoom] = true")
	authLoop := idxRestore("s.authorizeRoomTx(ctx, tx, pc, r)")
	update := idxRestore("tag, uerr := tx.Exec(ctx,")
	for name, v := range map[string]int{"retractRooms": retractRooms, "cpQuery": cpQuery, "cpRoom": cpRoom, "authLoop": authLoop, "update": update} {
		if v < 0 {
			t.Fatalf("restore marker %s not found", name)
		}
	}
	if !(retractRooms < authLoop && cpQuery < cpRoom && cpRoom < authLoop && authLoop < update) {
		t.Fatalf("restore auth ordering wrong: retractRooms=%d cpQuery=%d cpRoom=%d authLoop=%d update=%d", retractRooms, cpQuery, cpRoom, authLoop, update)
	}
	if strings.Count(restoreFn, "tx.Exec(ctx,") < 2 {
		t.Fatal("restore should still perform the retract and checkpoint updates")
	}

	peopleRaw, err := os.ReadFile("war_room_people.go")
	if err != nil {
		t.Fatalf("read war_room_people.go: %v", err)
	}
	people := strings.ReplaceAll(string(peopleRaw), "\r\n", "\n")
	authStart := strings.Index(people, "func (s *Server) authorizeRoom(")
	txStart := strings.Index(people, "func (s *Server) authorizeRoomTx(")
	if authStart < 0 || txStart <= authStart {
		t.Fatal("authorizeRoom helpers not found")
	}
	authRoomFn := people[authStart:txStart]
	if !strings.Contains(authRoomFn, "return s.authorizeRoomTx(ctx, tx, pc, room)") {
		t.Fatal("authorizeRoom must delegate to authorizeRoomTx")
	}
	authTxFn := people[txStart:]
	if !strings.Contains(authTxFn, "wsID, err := s.roomWorkspaceTx(ctx, tx, room)") ||
		!strings.Contains(authTxFn, `return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "not a member of this room's project", nil)`) {
		t.Fatal("authorizeRoomTx missing bound-room workspace ACL enforcement")
	}
	if !strings.Contains(authTxFn, `if pc == nil || pc.TenantID == uuid.Nil || pc.ActorType != "user" {`) {
		t.Fatal("authorizeRoomTx must keep agent/service and legacy unbound-room passthrough")
	}
}

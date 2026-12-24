package mcp

import (
	"os"
	"strings"
	"testing"
)

// TestRoomReadAndLeaseAuthorizeBoundRooms guards §173: bound rooms must enforce the project
// workspace ACL before room_read reads/cursor writes/claims, before compactRoomMessages folds
// messages or writes its checkpoint, and before room_lease acquires/renews/releases a lease.
// Compaction and lease SQL also filter explicitly by tenant_id.
func TestRoomReadAndLeaseAuthorizeBoundRooms(t *testing.T) {
	raw, err := os.ReadFile("war_room.go")
	if err != nil {
		t.Fatalf("read war_room.go: %v", err)
	}
	src := strings.ReplaceAll(string(raw), "\r\n", "\n")

	readStart := strings.Index(src, "func (s *Server) handleRoomRead(")
	readEnd := strings.Index(src, "func (s *Server) compactRoomMessages(")
	if readStart < 0 || readEnd <= readStart {
		t.Fatal("handleRoomRead boundaries not found")
	}
	readFn := src[readStart:readEnd]
	if got := strings.Count(readFn, "s.authorizeRoomTx(ctx, tx, pc, room)"); got != 1 {
		t.Fatalf("handleRoomRead authorize calls = %d, want 1", got)
	}
	idxRead := func(marker string) int { return strings.Index(readFn, marker) }
	auth := idxRead("s.authorizeRoomTx(ctx, tx, pc, room)")
	loadStatus := idxRead("loadRoomStatusTx(ctx, tx, pc.TenantID, room)")
	claim := strings.LastIndex(readFn, "FOR UPDATE SKIP LOCKED")
	compactCall := idxRead("s.compactRoomMessages(ctx, pc, room, 5)")
	for name, v := range map[string]int{"auth": auth, "loadStatus": loadStatus, "claim": claim, "compactCall": compactCall} {
		if v < 0 {
			t.Fatalf("handleRoomRead marker %s not found", name)
		}
	}
	if !(auth < loadStatus && auth < claim) {
		t.Fatalf("handleRoomRead auth must precede cursor/claim state: auth=%d loadStatus=%d claim=%d", auth, loadStatus, claim)
	}
	if compactCall < 0 || !strings.Contains(readFn, "compactedCount, _ = s.compactRoomMessages(ctx, pc, room, 5)") {
		t.Fatal("handleRoomRead should keep best-effort compaction call")
	}

	compactStart := readEnd
	compactEnd := strings.Index(src, "func (s *Server) summarizeRoomWithLLM(")
	if compactEnd <= compactStart {
		t.Fatal("compactRoomMessages boundaries not found")
	}
	compactFn := src[compactStart:compactEnd]
	if got := strings.Count(compactFn, "s.authorizeRoomTx(ctx, tx, pc, room)"); got != 2 {
		t.Fatalf("compactRoomMessages authorize calls = %d, want 2", got)
	}
	secondTx := strings.Index(compactFn, "err = s.appPool.WithTenantTx")
	if secondTx < 0 {
		t.Fatal("compactRoomMessages second transaction not found")
	}
	firstTx := compactFn[:secondTx]
	writeTx := compactFn[secondTx:]
	if !strings.Contains(firstTx, "s.authorizeRoomTx(ctx, tx, pc, room)") ||
		strings.Index(firstTx, "s.authorizeRoomTx(ctx, tx, pc, room)") > strings.Index(firstTx, "SELECT id, from_agent, to_agent, kind, body") {
		t.Fatal("compaction read transaction must authorize before selecting messages")
	}
	if !strings.Contains(firstTx, "WHERE tenant_id = $1 AND room = $2 AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE") ||
		!strings.Contains(firstTx, "`, pc.TenantID, room)") {
		t.Fatal("compaction read must filter explicitly by tenant_id and room")
	}
	if !strings.Contains(writeTx, "s.authorizeRoomTx(ctx, tx, pc, room)") ||
		strings.Index(writeTx, "s.authorizeRoomTx(ctx, tx, pc, room)") > strings.Index(writeTx, "UPDATE agent_room_messages") {
		t.Fatal("compaction write transaction must authorize before updates/checkpoint")
	}
	if !strings.Contains(writeTx, "WHERE tenant_id = $1 AND id = $2 AND room = $3") ||
		!strings.Contains(writeTx, "`, pc.TenantID, id, room); uerr != nil {") ||
		!strings.Contains(writeTx, "return uerr") {
		t.Fatal("compaction update must be tenant/room scoped and propagate errors")
	}
	if strings.Contains(writeTx, "_, _ = tx.Exec") {
		t.Fatal("compaction must not swallow update errors")
	}
	if !strings.Contains(writeTx, "INSERT INTO agent_room_messages (tenant_id, room, from_agent, to_agent, kind, status, body, metadata, actor_id)") {
		t.Fatal("compaction must keep writing the folded checkpoint")
	}

	leaseStart := strings.Index(src, "func (s *Server) handleRoomLease(")
	if leaseStart < 0 {
		t.Fatal("handleRoomLease not found")
	}
	leaseTail := src[leaseStart+1:]
	leaseEnd := strings.Index(leaseTail, "\nfunc (s *Server) ")
	if leaseEnd < 0 {
		t.Fatal("handleRoomLease end not found")
	}
	leaseFn := src[leaseStart : leaseStart+1+leaseEnd]
	if got := strings.Count(leaseFn, "s.authorizeRoomTx(ctx, tx, pc, room)"); got != 2 {
		t.Fatalf("handleRoomLease authorize calls = %d, want 2", got)
	}
	idxLease := func(marker string) int { return strings.Index(leaseFn, marker) }
	auth1 := idxLease("s.authorizeRoomTx(ctx, tx, pc, room)")
	del := idxLease("DELETE FROM agent_resource_leases")
	auth2 := strings.LastIndex(leaseFn, "s.authorizeRoomTx(ctx, tx, pc, room)")
	sel := idxLease("SELECT holder_agent, expires_at FROM agent_resource_leases")
	if auth1 < 0 || del < 0 || auth2 <= auth1 || sel < 0 {
		t.Fatalf("lease markers missing: auth1=%d del=%d auth2=%d sel=%d", auth1, del, auth2, sel)
	}
	if !(auth1 < del && auth2 < sel) {
		t.Fatalf("lease auth ordering wrong: auth1=%d del=%d auth2=%d sel=%d", auth1, del, auth2, sel)
	}
	if !strings.Contains(leaseFn, "DELETE FROM agent_resource_leases WHERE tenant_id = $1 AND room = $2 AND resource_key = $3 AND LOWER(holder_agent) = LOWER($4)") ||
		!strings.Contains(leaseFn, "`, pc.TenantID, room, rk, agentName)") {
		t.Fatal("lease release must filter explicitly by tenant_id")
	}
	if !strings.Contains(leaseFn, "WHERE tenant_id = $1 AND room = $2 AND resource_key = $3 AND expires_at > NOW()") ||
		!strings.Contains(leaseFn, "`, pc.TenantID, room, rk).Scan(&existingHolder, &existingExp)") {
		t.Fatal("lease acquire must filter explicitly by tenant_id")
	}
}

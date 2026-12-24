package httpapi

import (
	"os"
	"strings"
	"testing"
)

// TestRoomListLooseScanGuard pins the roomActivity tenant room listing to the
// recursive loose index scan over idx_agent_room_msg_room_created instead of a
// DISTINCT over every message row of the tenant.
func TestRoomListLooseScanGuard(t *testing.T) {
	raw, err := os.ReadFile("rooms.go")
	if err != nil {
		t.Fatalf("read rooms.go: %v", err)
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	for _, want := range []string{
		"const roomListLooseScanSQL = `",
		"WITH RECURSIVE room_list AS (",
		"SELECT MIN(room) AS room",
		"SELECT MIN(m.room)",
		"WHERE m.tenant_id = $1 AND m.room > room_list.room",
		"WHERE room_list.room IS NOT NULL",
		"COALESCE(ARRAY(SELECT room FROM room_list WHERE room IS NOT NULL ORDER BY room), ARRAY[]::text[])",
		"tx.QueryRow(req.Context(), roomListLooseScanSQL, pc.TenantID).Scan(&rooms)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("roomActivity loose scan guard missing %q", want)
		}
	}
	for _, banned := range []string{
		"SELECT ARRAY(SELECT DISTINCT room FROM agent_room_messages",
		"SELECT DISTINCT room FROM agent_room_messages",
	} {
		if strings.Contains(text, banned) {
			t.Errorf("roomActivity still lists rooms with a full DISTINCT: %q", banned)
		}
	}
}

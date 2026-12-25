package mcp

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestRoomCloseSummaryBoundsBeforeDB(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}

	tooLong := strings.Repeat("a", roomPostBodyMaxBytes+1)
	raw, _ := json.Marshal(map[string]any{"room": "r1", "status": "closed", "summary": tooLong})
	if _, err := srv.handleRoomClose(context.Background(), pc, raw); err == nil || !strings.Contains(err.Error(), "summary must be at most 64000 bytes") {
		t.Fatalf("oversized summary err = %v", err)
	}

	exact := strings.Repeat("a", roomPostBodyMaxBytes)
	raw, _ = json.Marshal(map[string]any{"room": "r1", "status": "closed", "summary": exact})
	if _, err := srv.handleRoomClose(context.Background(), pc, raw); err == nil || !strings.Contains(err.Error(), "db unavailable") {
		t.Fatalf("summary at limit must pass validation and reach db guard, got %v", err)
	}
}

func TestRoomCloseAuthorizesGatesAndNotifiesConversation(t *testing.T) {
	raw, err := os.ReadFile("war_room_enhancements.go")
	if err != nil {
		t.Fatal(err)
	}
	src := strings.ReplaceAll(string(raw), "\r\n", "\n")
	start := strings.Index(src, "func (s *Server) handleRoomClose(")
	if start < 0 {
		t.Fatal("handleRoomClose not found")
	}
	fn := src[start:]
	if end := strings.Index(fn, "// subscribeRoomWait"); end >= 0 {
		fn = fn[:end]
	}
	order := []string{
		`if len(summary) > roomPostBodyMaxBytes {`,
		`s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {`,
		`s.authorizeRoomTx(ctx, tx, pc, room)`,
		`postBody := summary`,
		`SELECT id FROM agent_conversations`,
		`if qerr != nil && !errors.Is(qerr, pgx.ErrNoRows) {`,
		`enforceConversationPostGatesTx(ctx, tx, pc, convID, fromAgent)`,
		`upsertRoomStatusTx(ctx, tx, pc.TenantID, room, status, fromAgent, reason)`,
		`INSERT INTO agent_room_messages`,
		`UPDATE agent_conversations SET updated_at = NOW()`,
		`closeRoomBlockersTx(ctx, tx, pc.TenantID, room, msgID, fromAgent, status)`,
		`loadLatestMessageIDTx(ctx, tx, pc.TenantID, room)`,
	}
	prev := -1
	for _, marker := range order {
		idx := strings.Index(fn, marker)
		if idx < 0 {
			t.Fatalf("handleRoomClose missing marker %q", marker)
		}
		if idx <= prev {
			t.Fatalf("handleRoomClose marker %q out of order", marker)
		}
		prev = idx
	}
	if got := strings.Count(fn, "s.authorizeRoomTx(ctx, tx, pc, room)"); got != 1 {
		t.Fatalf("authorizeRoomTx calls = %d, want 1", got)
	}
	if got := strings.Count(fn, "enforceConversationPostGatesTx(ctx, tx, pc, convID, fromAgent)"); got != 1 {
		t.Fatalf("gate calls = %d, want 1", got)
	}
	if strings.Contains(fn, "s.authorizeRoom(ctx, pc, room)") {
		t.Fatal("handleRoomClose must authorize inside the write transaction, not before it")
	}
	statusIdx := strings.Index(fn, "s.emitWarRoomEventWebhook(ctx, pc.TenantID, warRoomStatusWebhookEvent")
	sseIdx := strings.Index(fn, `s.broadcastConversationEvent(ctx, pc, boundConvID, "conversation.message"`)
	if sseIdx < 0 || statusIdx < 0 || sseIdx > statusIdx {
		t.Fatal("conversation.message SSE must be emitted after the transaction commits and before the room status webhook")
	}
	if !strings.Contains(fn, `"kind":            "close"`) || !strings.Contains(fn, `"from_agent":      fromAgent`) {
		t.Fatal("conversation.message payload must carry close kind and sender")
	}
	if !strings.Contains(fn, `if status == "closed" || status == "archived"`) || !strings.Contains(fn, `out["closed_blockers_count"] = closedBlockers`) || !strings.Contains(fn, `statusPayload["closed_blockers_count"] = closedBlockers`) {
		t.Fatal("handleRoomClose must auto-close open blockers only on closed/archived and report closed_blockers_count")
	}
	helperStart := strings.Index(src, "func closeRoomBlockersTx(")
	if helperStart < 0 || helperStart > start {
		t.Fatal("closeRoomBlockersTx helper not found before handleRoomClose")
	}
	helper := src[helperStart:start]
	for _, want := range []string{
		`SET status = 'done'`,
		`kind IN ('dispatch', 'handoff', 'question', 'review')`,
		`status IN ('open', 'claimed')`,
		`COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE`,
		`COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE`,
		`"resolved_reason":   "room_" + status`,
	} {
		if !strings.Contains(helper, want) {
			t.Fatalf("closeRoomBlockersTx missing guard %q", want)
		}
	}
}

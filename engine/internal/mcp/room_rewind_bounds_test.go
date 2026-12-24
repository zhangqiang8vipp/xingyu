package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// room_rewind bounds (master plan §146): session/reason/batch_id are validated before any DB
// access and one rewind call may retract at most 2000 messages.
func TestRoomRewindBoundsConstants(t *testing.T) {
	if rewindMaxRetractMessages != 2000 {
		t.Errorf("rewindMaxRetractMessages = %d, want 2000", rewindMaxRetractMessages)
	}
	if rewindReasonMaxChars != 500 {
		t.Errorf("rewindReasonMaxChars = %d, want 500", rewindReasonMaxChars)
	}
	if rewindBatchIDMaxBytes != 64 {
		t.Errorf("rewindBatchIDMaxBytes = %d, want 64", rewindBatchIDMaxBytes)
	}
}

func TestRoomRewindRejectsMalformedArgsBeforeDB(t *testing.T) {
	const (
		sessionMsg = "session must be at most 128 bytes without whitespace or control characters"
		reasonMsg  = "reason must be at most 500 characters without control characters"
		batchMsg   = "batch_id must be at most 64 bytes without whitespace or control characters"
	)
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}
	anchor := uuid.NewString()

	bad := []struct {
		name string
		body string
		want string
	}{
		{"session whitespace", `{"room":"r1","action":"rewind_to","to_message_id":"` + anchor + `","session":"a b"}`, sessionMsg},
		{"session newline", `{"room":"r1","action":"retract_one","retract_id":"` + anchor + `","session":"a\nb"}`, sessionMsg},
		{"session overlong", `{"room":"r1","action":"rewind_to","to_message_id":"` + anchor + `","session":"` + strings.Repeat("s", 129) + `"}`, sessionMsg},
		{"reason newline", `{"room":"r1","action":"rewind_to","to_message_id":"` + anchor + `","reason":"line1\nline2"}`, reasonMsg},
		{"reason tab", `{"room":"r1","action":"retract_one","retract_id":"` + anchor + `","reason":"a\tb"}`, reasonMsg},
		{"reason overlong", `{"room":"r1","action":"rewind_to","to_message_id":"` + anchor + `","reason":"` + strings.Repeat("字", 501) + `"}`, reasonMsg},
		{"restore batch whitespace", `{"room":"r1","action":"restore","batch_id":"rw 1234"}`, batchMsg},
		{"restore batch overlong", `{"room":"r1","action":"rewind_to","batch_id":"` + strings.Repeat("b", 65) + `"}`, batchMsg},
		{"restore batch missing", `{"room":"r1","action":"restore"}`, "batch_id is required for action=restore"},
	}
	for _, tc := range bad {
		_, err := srv.HandleRoomRewind(context.Background(), pc, json.RawMessage(tc.body))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err=%v, want %q", tc.name, err, tc.want)
		}
		var ae *domain.AppError
		if errors.As(err, &ae) && ae.HTTPStatus != http.StatusBadRequest {
			t.Errorf("%s: HTTPStatus=%d, want 400", tc.name, ae.HTTPStatus)
		}
	}

	// Boundary values pass validation and reach the nil-pool "db unavailable" guard.
	ok := []string{
		`{"room":"r1","action":"rewind_to","to_message_id":"` + anchor + `","session":"` + strings.Repeat("s", 128) + `"}`,
		`{"room":"r1","action":"rewind_to","to_message_id":"` + anchor + `","reason":"` + strings.Repeat("字", 500) + `"}`,
		`{"room":"r1","action":"restore","batch_id":"` + strings.Repeat("b", 64) + `"}`,
		`{"room":"r1","action":"restore","batch_id":"rw-1a2b3c4d"}`,
	}
	for _, body := range ok {
		_, err := srv.HandleRoomRewind(context.Background(), pc, json.RawMessage(body))
		if err == nil || !strings.Contains(err.Error(), "db unavailable") {
			t.Errorf("boundary request %s: err=%v, want db unavailable", body[:min(len(body), 90)], err)
		}
	}
}

func TestRoomRewindBoundsGuards(t *testing.T) {
	raw, err := os.ReadFile("war_room_rewind.go")
	if err != nil {
		t.Fatalf("read war_room_rewind.go: %v", err)
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	for _, want := range []string{
		"rewindMaxRetractMessages = 2000",
		"rewindReasonMaxChars     = 500",
		"rewindBatchIDMaxBytes    = 64",
		`sessArg, err := parseMCPBoundedToken("session", in.Session, 128)`,
		`reasonArg, err := parseMCPTextNoControl("reason", in.Reason, rewindReasonMaxChars)`,
		`badBoundToken(batchArg, rewindBatchIDMaxBytes)`,
		"ORDER BY created_at ASC, id ASC\n\t\t\t\tLIMIT $4\n\t\t\t`, room, sess, cutoffTime, rewindMaxRetractMessages+1)",
		"ORDER BY created_at ASC, id ASC\n\t\t\t\tLIMIT $4\n\t\t\t`, room, anchorID, anchorID.String(), rewindMaxRetractMessages+1)",
		"if len(retractIDs) > rewindMaxRetractMessages {\n\t\t\treturn domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf(\"too many messages to rewind (max %d); choose a later checkpoint or narrow the session\", rewindMaxRetractMessages), nil)\n\t\t}",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("room_rewind bound guard missing %q", want)
		}
	}
	banned := []string{
		"ORDER BY created_at ASC\n\t\t\t`, room, sess, cutoffTime)",
		"COALESCE((metadata->>'rewind_event')::boolean, FALSE) = FALSE\n\t\t\t`, room, anchorID, anchorID.String())",
	}
	for _, b := range banned {
		if strings.Contains(text, b) {
			t.Errorf("room_rewind still runs an unbounded message scan: %q", b)
		}
	}
	capIdx := strings.Index(text, "if len(retractIDs) > rewindMaxRetractMessages {")
	execIdx := strings.Index(text, "tx.Exec(ctx, rewindRetractUpdateSQL")
	if capIdx < 0 || execIdx < 0 || capIdx > execIdx {
		t.Errorf("fan-out cap must run before the retract UPDATE (cap=%d exec=%d)", capIdx, execIdx)
	}

	reg, err := os.ReadFile("tools_registry.go")
	if err != nil {
		t.Fatalf("read tools_registry.go: %v", err)
	}
	if !strings.Contains(string(reg), "one rewind_to/retract_one call retracts at most 2000 messages") {
		t.Error("room_rewind tool description missing retract cap")
	}
	if !strings.Contains(productManualMarkdown, "one rewind_to/retract_one call retracts at most 2000 messages") {
		t.Error("product manual missing room_rewind retract cap")
	}
}

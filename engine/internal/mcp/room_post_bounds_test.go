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

// room_post / conversation_send input bounds (master plan §147): the message body and the
// assembled metadata mirror the REST send limits and are rejected with 400 before DB access.
func TestRoomPostBoundsConstants(t *testing.T) {
	if roomPostBodyMaxBytes != 64000 {
		t.Errorf("roomPostBodyMaxBytes = %d, want 64000", roomPostBodyMaxBytes)
	}
	if roomPostMetadataMaxBytes != 65536 {
		t.Errorf("roomPostMetadataMaxBytes = %d, want 65536", roomPostMetadataMaxBytes)
	}
}

func TestRoomPostRejectsOversizedBodyAndMetadataBeforeDB(t *testing.T) {
	const metaMsg = "metadata is too large (max 65536 bytes)"
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader", "writer"}}

	bigBody, _ := json.Marshal(map[string]any{"room": "r1", "body": strings.Repeat("a", roomPostBodyMaxBytes+1)})
	bigMeta, _ := json.Marshal(map[string]any{
		"room":     "r1",
		"body":     "hello",
		"metadata": map[string]any{"blob": strings.Repeat("a", roomPostMetadataMaxBytes)},
	})
	bigAssembled, _ := json.Marshal(map[string]any{
		"room":                  "r1",
		"body":                  "hello",
		"rejected_alternatives": repeatedStrings(30, 3000),
	})

	bad := []struct {
		name string
		raw  json.RawMessage
		want string
	}{
		{"oversized body", bigBody, "body too long"},
		{"oversized metadata", bigMeta, metaMsg},
		{"assembled metadata via rejected_alternatives", bigAssembled, metaMsg},
	}
	for _, tc := range bad {
		_, err := srv.handleRoomPost(context.Background(), pc, tc.raw)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err=%v, want %q", tc.name, err, tc.want)
			continue
		}
		var ae *domain.AppError
		if errors.As(err, &ae) && ae.HTTPStatus != http.StatusBadRequest {
			t.Errorf("%s: HTTPStatus=%d, want 400", tc.name, ae.HTTPStatus)
		}
	}

	// conversation_send funnels into handleRoomPost: an oversized body is 400 before the nil-pool 503.
	convBig, _ := json.Marshal(map[string]any{"room": "r1", "body": strings.Repeat("a", roomPostBodyMaxBytes+1)})
	if _, err := srv.handleConversationSend(context.Background(), pc, convBig); err == nil || !strings.Contains(err.Error(), "body too long") {
		t.Errorf("conversation_send oversized body: err=%v, want body too long", err)
	}

	// Boundary values pass the bounds and reach the nil-pool "db unavailable" guard.
	// json.Marshal({"blob":"..."}) adds 11 bytes of framing, so 65525 'a's marshal to exactly 65536 bytes.
	exactMeta, _ := json.Marshal(map[string]any{
		"room":     "r1",
		"body":     "hello",
		"metadata": map[string]any{"blob": strings.Repeat("a", roomPostMetadataMaxBytes-11)},
	})
	ok := []json.RawMessage{
		json.RawMessage(`{"room":"r1","body":"` + strings.Repeat("a", roomPostBodyMaxBytes) + `"}`),
		json.RawMessage(`{"room":"r1","body":"  ` + strings.Repeat("a", roomPostBodyMaxBytes) + `  "}`),
		exactMeta,
	}
	for i, raw := range ok {
		_, err := srv.handleRoomPost(context.Background(), pc, raw)
		if err == nil || !strings.Contains(err.Error(), "db unavailable") {
			t.Errorf("boundary request %d: err=%v, want db unavailable", i, err)
		}
	}
}

func repeatedStrings(n, size int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = string(rune('a'+i%26)) + strings.Repeat("x", size-1)
	}
	return out
}

func TestRoomPostBoundsGuards(t *testing.T) {
	raw, err := os.ReadFile("war_room.go")
	if err != nil {
		t.Fatalf("read war_room.go: %v", err)
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	for _, want := range []string{
		"roomPostBodyMaxBytes     = 64000",
		"roomPostMetadataMaxBytes = 64 * 1024",
		"if len(body) > roomPostBodyMaxBytes {\n\t\treturn nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, \"body too long\", nil)\n\t}",
		"if len(metaJSON) > roomPostMetadataMaxBytes {\n\t\treturn nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, \"metadata is too large (max 65536 bytes)\", nil)\n\t}",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("room_post bound guard missing %q", want)
		}
	}
	start := strings.Index(text, "func (s *Server) handleRoomPost(")
	if start < 0 {
		t.Fatal("handleRoomPost not found")
	}
	fn := text[start:]
	bodyIdx := strings.Index(fn, "if len(body) > roomPostBodyMaxBytes {")
	dupIdx := strings.Index(fn, "if s.appPool == nil {")
	metaIdx := strings.Index(fn, "if len(metaJSON) > roomPostMetadataMaxBytes {")
	structIdx := strings.Index(fn, "type relayCandidate struct {")
	txIdx := strings.Index(fn, "s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {")
	if bodyIdx < 0 || dupIdx < 0 || bodyIdx > dupIdx {
		t.Errorf("body bound must run before the nil-pool guard (body=%d dup=%d)", bodyIdx, dupIdx)
	}
	if metaIdx < 0 || structIdx < 0 || txIdx < 0 || metaIdx > structIdx || metaIdx > txIdx {
		t.Errorf("metadata bound must run before relay candidate setup and the DB transaction (meta=%d struct=%d tx=%d)", metaIdx, structIdx, txIdx)
	}
	if metaIdx > dupIdx {
		t.Errorf("metadata bound must run before the nil-pool guard (meta=%d dup=%d)", metaIdx, dupIdx)
	}
	docIdx := strings.Index(fn, "s.resolveDocByAnyID(ctx, pc, in.DocumentID)")
	if docIdx < 0 || docIdx < dupIdx {
		t.Errorf("document resolution must stay after the nil-pool and room authorization guards (doc=%d dup=%d)", docIdx, dupIdx)
	}

	reg, err := os.ReadFile("tools_registry.go")
	if err != nil {
		t.Fatalf("read tools_registry.go: %v", err)
	}
	if got := strings.Count(string(reg), "body<=64000 bytes、metadata<=65536 bytes"); got != 2 {
		t.Errorf("room_post/conversation_send tool descriptions carry the bounds %d times, want 2", got)
	}
	if !strings.Contains(productManualMarkdown, "The message body is at most 64000 bytes (400 body too long) and the assembled metadata at most 65536 bytes") {
		t.Error("product manual missing room_post body/metadata bounds")
	}
}

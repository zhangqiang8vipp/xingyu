package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func claimBodyAppErr(t *testing.T, err error) *domain.AppError {
	t.Helper()
	if err == nil {
		t.Fatal("expected an AppError, got nil")
	}
	appErr, ok := err.(*domain.AppError)
	if !ok {
		t.Fatalf("expected *domain.AppError, got %#v", err)
	}
	return appErr
}

func TestDecodeConversationTasksClaimBody(t *testing.T) {
	// Empty / whitespace body keeps defaults.
	for _, raw := range []string{"", "   ", "\n\t"} {
		in, err := decodeConversationTasksClaimBody(strings.NewReader(raw))
		if err != nil {
			t.Fatalf("empty body %q err=%v", raw, err)
		}
		if len(in.MessageIDs) != 0 || in.ForAgent != "" || in.Limit != nil || in.LeaseSeconds != nil {
			t.Fatalf("empty body %q must keep zero values: %+v", raw, in)
		}
	}

	// Full body parses into the typed struct.
	full := `{"message_ids":["11111111-1111-1111-1111-111111111111"],"for_agent":"@writer","limit":5,"lease_seconds":120}`
	in, err := decodeConversationTasksClaimBody(strings.NewReader(full))
	if err != nil {
		t.Fatalf("full body err=%v", err)
	}
	if len(in.MessageIDs) != 1 || in.MessageIDs[0] != "11111111-1111-1111-1111-111111111111" {
		t.Fatalf("message_ids=%v", in.MessageIDs)
	}
	if in.ForAgent != "@writer" || in.Limit == nil || *in.Limit != 5 || in.LeaseSeconds == nil || *in.LeaseSeconds != 120 {
		t.Fatalf("parsed body=%+v", in)
	}

	// Malformed JSON and wrong field types are the standard 400 `invalid JSON`, not 413,
	// and not the old ad-hoc `invalid request body` message.
	for _, raw := range []string{"{", `{"message_ids":`, `{"limit":"x"}`, `{"lease_seconds":"60"}`, `{"message_ids":{}}`} {
		_, err := decodeConversationTasksClaimBody(strings.NewReader(raw))
		if err == nil {
			t.Fatalf("malformed body %q accepted", raw)
		}
		if jsonBodyTooLarge(err) {
			t.Fatalf("malformed body %q reported as too large", raw)
		}
		appErr := claimBodyAppErr(t, err)
		if appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "invalid JSON" {
			t.Fatalf("malformed body %q -> %d %q, want 400 invalid JSON", raw, appErr.HTTPStatus, appErr.Message)
		}
		if strings.Contains(err.Error(), "invalid request body") {
			t.Fatalf("malformed body %q still uses legacy invalid request body", raw)
		}
	}

	// Bodies above the 64 KiB cap are 413 request body too large.
	oversized := `{"for_agent":"` + strings.Repeat("a", conversationTasksClaimBodyMaxBytes) + `"}`
	if _, err := decodeConversationTasksClaimBody(strings.NewReader(oversized)); err == nil || !jsonBodyTooLarge(err) {
		t.Fatalf("oversized body err=%v, want 413 too large", err)
	} else if appErr := claimBodyAppErr(t, err); appErr.HTTPStatus != http.StatusRequestEntityTooLarge || appErr.Message != "request body too large" {
		t.Fatalf("oversized body -> %d %q, want 413 request body too large", appErr.HTTPStatus, appErr.Message)
	}

	// A valid body exactly at the limit is accepted.
	pad := conversationTasksClaimBodyMaxBytes - len(`{"for_agent":""}`)
	atLimit := `{"for_agent":""}` + strings.Repeat(" ", pad)
	if len(atLimit) != conversationTasksClaimBodyMaxBytes {
		t.Fatalf("test setup: atLimit len=%d want %d", len(atLimit), conversationTasksClaimBodyMaxBytes)
	}
	if _, err := decodeConversationTasksClaimBody(strings.NewReader(atLimit)); err != nil {
		t.Fatalf("body exactly at limit rejected: %v", err)
	}

	// Nil reader behaves like an empty body.
	if _, err := decodeConversationTasksClaimBody(nil); err != nil {
		t.Fatalf("nil reader err=%v", err)
	}
}

func TestBatchClaimHandlerUsesSharedOptionalBodyDecoder(t *testing.T) {
	raw, err := os.ReadFile("conversations.go")
	if err != nil {
		t.Fatalf("read conversations.go: %v", err)
	}
	src := string(raw)
	start := strings.Index(src, "func (r *Router) batchClaimConversationTasks(")
	if start < 0 {
		t.Fatal("batchClaimConversationTasks not found")
	}
	end := strings.Index(src[start:], "func (r *Router) conversationTaskStats(")
	if end < 0 {
		t.Fatal("conversationTaskStats not found after batchClaimConversationTasks")
	}
	region := src[start : start+end]
	decodeIdx := strings.Index(region, "decodeConversationTasksClaimBody(req.Body)")
	if decodeIdx < 0 {
		t.Fatal("batchClaimConversationTasks does not use decodeConversationTasksClaimBody")
	}
	idsIdx := strings.Index(region, "mcp.ParseTaskMessageIDs(in.MessageIDs)")
	if idsIdx < 0 || decodeIdx > idsIdx {
		t.Fatal("body must be decoded before ParseTaskMessageIDs")
	}
	for _, stale := range []string{
		"json.NewDecoder(http.MaxBytesReader",
		"1<<20",
		`"invalid request body"`,
	} {
		if strings.Contains(region, stale) {
			t.Fatalf("batchClaimConversationTasks still contains %q", stale)
		}
	}
	for _, want := range []string{
		"in, decodeErr := decodeConversationTasksClaimBody(req.Body)",
		"domain.WriteError(w, pc.RequestID, decodeErr)",
		"mcp.ParseTaskMessageIDs(in.MessageIDs)",
		"parseConversationForAgent(in.ForAgent)",
		"mcp.TaskLeaseSeconds(in.LeaseSeconds)",
		"mcp.ClaimNextOpenTasksTx(",
	} {
		if !strings.Contains(region, want) {
			t.Fatalf("batchClaimConversationTasks missing %q", want)
		}
	}
}

// TestNoAdHocMaxBytesReaderDecoderAnywhere extends the §118 guard to every non-test
// handler file in httpapi (the earlier list missed conversations.go, where the
// orchestration v2 batch claim kept an inline 1 MiB MaxBytesReader decoder).
func TestNoAdHocMaxBytesReaderDecoderAnywhere(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		src := string(raw)
		checked++
		for _, line := range strings.Split(src, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "//") {
				continue // body-limit docs mention the old pattern by name
			}
			for _, banned := range []string{
				"json.NewDecoder(http.MaxBytesReader(",
				"json.NewDecoder(req.Body)",
			} {
				if strings.Contains(line, banned) {
					t.Errorf("%s still decodes a request body through %s", f, banned)
				}
			}
		}
	}
	if checked < 20 {
		t.Fatalf("only %d non-test httpapi files checked", checked)
	}
}

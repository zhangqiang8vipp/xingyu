package httpapi

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func requireTaskActionAppError(t *testing.T, err error, status int, msg string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error %d %q, got nil", status, msg)
	}
	appErr, ok := err.(*domain.AppError)
	if !ok {
		t.Fatalf("expected *domain.AppError, got %#v", err)
	}
	if appErr.HTTPStatus != status {
		t.Fatalf("HTTPStatus = %d, want %d (err=%v)", appErr.HTTPStatus, status, err)
	}
	if msg != "" && appErr.Message != msg {
		t.Fatalf("Message = %q, want %q", appErr.Message, msg)
	}
}

func TestValidateConversationTaskActionBodyDefaults(t *testing.T) {
	for _, action := range []string{"claim", "complete", "fail", "retry"} {
		got, err := validateConversationTaskActionBody(action, conversationTaskActionBody{})
		if err != nil {
			t.Fatalf("%s empty body err = %v", action, err)
		}
		if got.LeaseSeconds != 900 || got.LeaseOverride {
			t.Fatalf("%s default lease = %d override=%v, want 900 false", action, got.LeaseSeconds, got.LeaseOverride)
		}
		if got.HasDispatchID || got.Outcome != "" {
			t.Fatalf("%s empty body must not set dispatch_id/outcome: %+v", action, got)
		}
	}
}

func TestValidateConversationTaskActionBodyLeaseSeconds(t *testing.T) {
	for _, want := range []int{30, 900, 86400} {
		v := want
		got, err := validateConversationTaskActionBody("claim", conversationTaskActionBody{LeaseSeconds: &v})
		if err != nil {
			t.Fatalf("lease %d err = %v", want, err)
		}
		if got.LeaseSeconds != want || !got.LeaseOverride {
			t.Fatalf("lease %d -> %d override=%v", want, got.LeaseSeconds, got.LeaseOverride)
		}
	}
	for _, bad := range []int{29, 0, -1, 86401} {
		v := bad
		_, err := validateConversationTaskActionBody("claim", conversationTaskActionBody{LeaseSeconds: &v})
		requireTaskActionAppError(t, err, http.StatusBadRequest, "lease_seconds must be between 30 and 86400")
	}
	v := 60
	for _, action := range []string{"complete", "fail", "retry"} {
		_, err := validateConversationTaskActionBody(action, conversationTaskActionBody{LeaseSeconds: &v})
		requireTaskActionAppError(t, err, http.StatusBadRequest, "lease_seconds is only supported with action=claim")
	}
}

func TestValidateConversationTaskActionBodyDispatchID(t *testing.T) {
	id := uuid.New()
	got, err := validateConversationTaskActionBody("complete", conversationTaskActionBody{DispatchID: "  " + strings.ToUpper(id.String()) + "  "})
	if err != nil || !got.HasDispatchID || got.DispatchID != id {
		t.Fatalf("valid dispatch_id -> %+v err=%v, want %s", got, err, id)
	}
	for _, bad := range []string{"not-a-uuid", "123", uuid.Nil.String()} {
		_, err := validateConversationTaskActionBody("complete", conversationTaskActionBody{DispatchID: bad})
		requireTaskActionAppError(t, err, http.StatusBadRequest, "dispatch_id must be a uuid")
	}
	for _, action := range []string{"claim", "fail", "retry"} {
		_, err := validateConversationTaskActionBody(action, conversationTaskActionBody{DispatchID: id.String()})
		requireTaskActionAppError(t, err, http.StatusBadRequest, "dispatch_id is only supported with action=complete")
	}
}

func TestValidateConversationTaskActionBodyOutcome(t *testing.T) {
	for _, action := range []string{"complete", "fail"} {
		got, err := validateConversationTaskActionBody(action, conversationTaskActionBody{Outcome: "  shipped  "})
		if err != nil || got.Outcome != "shipped" {
			t.Fatalf("%s outcome -> %q err=%v", action, got.Outcome, err)
		}
		// 500 runes (multi-byte) accepted.
		max := strings.Repeat("成", conversationTaskActionMaxOutcomeRunes)
		if got, err := validateConversationTaskActionBody(action, conversationTaskActionBody{Outcome: max}); err != nil || got.Outcome != max {
			t.Fatalf("%s 500-rune outcome rejected: err=%v len=%d", action, err, len([]rune(got.Outcome)))
		}
		// 501 runes rejected.
		over := strings.Repeat("成", conversationTaskActionMaxOutcomeRunes+1)
		_, err = validateConversationTaskActionBody(action, conversationTaskActionBody{Outcome: over})
		requireTaskActionAppError(t, err, http.StatusBadRequest, "outcome must be at most 500 characters")
	}
	for _, action := range []string{"claim", "retry"} {
		_, err := validateConversationTaskActionBody(action, conversationTaskActionBody{Outcome: "ok"})
		requireTaskActionAppError(t, err, http.StatusBadRequest, "outcome is only supported with action=complete or action=fail")
	}
}

func TestConversationTaskActionRESTBodyWiring(t *testing.T) {
	raw, err := os.ReadFile("conversations.go")
	if err != nil {
		t.Fatalf("read conversations.go: %v", err)
	}
	src := string(raw)
	start := strings.Index(src, "func (r *Router) conversationTaskAction(")
	if start < 0 {
		t.Fatal("conversationTaskAction not found")
	}
	end := strings.Index(src[start:], "func (r *Router) claimConversationTask(")
	if end < 0 {
		t.Fatal("claimConversationTask not found after conversationTaskAction")
	}
	region := src[start : start+end]
	ordered := []string{
		"decodeOptionalJSONBody(req.Body, conversationTaskActionBodyMaxBytes, &body)",
		"validateConversationTaskActionBody(action, body)",
		`extra := map[string]any{}`,
		"r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {",
	}
	pos := 0
	for _, want := range ordered {
		idx := strings.Index(region[pos:], want)
		if idx < 0 {
			t.Fatalf("missing or out-of-order %q in conversationTaskAction", want)
		}
		pos += idx + len(want)
	}
	for _, want := range []string{
		"make_interval(secs => $5::int)",
		"make_interval(secs => $6::int)",
		"RETURNING id, attempt_no, lease_expires_at",
		`extra["dispatch_id"] = dispatchID.String()`,
		`extra["attempt_no"] = attemptNo`,
		`extra["lease_seconds"] = act.LeaseSeconds`,
		`extra["lease_expires_at"] = leaseExpires.UTC().Format(time.RFC3339)`,
		"if act.HasDispatchID {",
		`"no active dispatch for this task"`,
		`"dispatch is stale: active dispatch is "+activeID.String()`,
		"SET status = 'succeeded', outcome = $3, finished_at = NOW()",
		"SET status = 'failed', outcome = $3, finished_at = NOW()",
		`'last_error', $5::text`,
		`extra["outcome"] = finalOutcome`,
		`extra["unlocked"] = unlocked`,
		`resp := map[string]any{"data": updated, "status": updated.Status}`,
		`for k, v := range extra {`,
	} {
		if !strings.Contains(region, want) {
			t.Fatalf("conversationTaskAction missing %q", want)
		}
	}
	for _, stale := range []string{
		"'lease_seconds', 900",
		"INTERVAL '900 seconds'",
		"SET status = 'succeeded', outcome = 'succeeded'",
		"SET status = 'failed', outcome = 'failed'",
		"'last_error', 'failed'",
	} {
		if strings.Contains(region, stale) {
			t.Fatalf("conversationTaskAction still contains hardcoded %q", stale)
		}
	}
	// The body is decoded before the task row is locked or any DB transaction starts.
	txPos := strings.Index(region, "r.svc.AppPool.WithTenantTx")
	if strings.Contains(region[:txPos], "req.Body") == false {
		t.Fatal("request body must be decoded before WithTenantTx")
	}
}

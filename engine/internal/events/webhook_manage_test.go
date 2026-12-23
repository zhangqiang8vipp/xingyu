package events

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func TestNormalizeWebhookEvents(t *testing.T) {
	got, err := NormalizeWebhookEvents([]string{" conversation.updated ", "conversation.updated", "", "conversation.deleted", "conversation.task"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"conversation.updated", "conversation.deleted", "conversation.task"}
	if len(got) != len(want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("events = %v, want %v", got, want)
		}
	}

	for _, bad := range [][]string{nil, {}, {"", "   "}} {
		if _, err := NormalizeWebhookEvents(bad); err == nil {
			t.Fatalf("events %v must be rejected", bad)
		} else {
			var appErr *domain.AppError
			if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusBadRequest {
				t.Fatalf("events %v error = %v, want 400 AppError", bad, err)
			}
		}
	}

	if _, err := NormalizeWebhookEvents([]string{strings.Repeat("a", 129)}); err == nil {
		t.Fatal("overlong event name must be rejected")
	}
	tooMany := make([]string, 65)
	for i := range tooMany {
		tooMany[i] = strings.Repeat("a", i+1)
	}
	if _, err := NormalizeWebhookEvents(tooMany); err == nil {
		t.Fatal("more than 64 event names must be rejected")
	}
}

func TestValidateWebhookUpdate(t *testing.T) {
	str := func(s string) *string { return &s }
	ev := func(v []string) *[]string { return &v }

	if _, _, _, err := validateWebhookUpdate(UpdateWebhookInput{}); err == nil {
		t.Fatal("empty update must be rejected")
	} else {
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusBadRequest {
			t.Fatalf("empty update error = %v, want 400", err)
		}
	}

	// name only: trimmed, other fields stay nil.
	name, target, events, err := validateWebhookUpdate(UpdateWebhookInput{Name: str("  alerts  ")})
	if err != nil || name == nil || *name != "alerts" || target != nil || events != nil {
		t.Fatalf("name update = (%v,%v,%v,%v)", name, target, events, err)
	}
	if _, _, _, err := validateWebhookUpdate(UpdateWebhookInput{Name: str("   ")}); err == nil {
		t.Fatal("blank name must be rejected")
	}
	if _, _, _, err := validateWebhookUpdate(UpdateWebhookInput{Name: str(strings.Repeat("n", 201))}); err == nil {
		t.Fatal("overlong name must be rejected")
	}
	if _, _, _, err := validateWebhookUpdate(UpdateWebhookInput{Name: str(strings.Repeat("n", 200))}); err != nil {
		t.Fatalf("200-char name must be accepted: %v", err)
	}

	// target_url: SSRF validation applies on update as well.
	if _, _, _, err := validateWebhookUpdate(UpdateWebhookInput{TargetURL: str("http://127.0.0.1:8080/hook")}); err == nil {
		t.Fatal("loopback target_url must be rejected")
	} else {
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusUnprocessableEntity {
			t.Fatalf("loopback error = %v, want 422 SSRF", err)
		}
	}
	if _, _, _, err := validateWebhookUpdate(UpdateWebhookInput{TargetURL: str("")}); err == nil {
		t.Fatal("empty target_url must be rejected")
	}
	_, target, _, err = validateWebhookUpdate(UpdateWebhookInput{TargetURL: str("  https://example.com/hook  ")})
	if err != nil || target == nil || *target != "https://example.com/hook" {
		t.Fatalf("valid target_url = (%v,%v)", target, err)
	}

	// subscribed_events normalized; enabled passes through unchanged.
	enabled := false
	_, _, events, err = validateWebhookUpdate(UpdateWebhookInput{SubscribedEvents: ev([]string{"*", " * "}), Enabled: &enabled})
	if err != nil || events == nil || len(*events) != 1 || (*events)[0] != "*" {
		t.Fatalf("events update = (%v,%v)", events, err)
	}
	if _, _, _, err := validateWebhookUpdate(UpdateWebhookInput{SubscribedEvents: ev([]string{" "})}); err == nil {
		t.Fatal("empty subscribed_events must be rejected")
	}
}

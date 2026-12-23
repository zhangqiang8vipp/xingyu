package events

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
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

func TestNormalizeWebhookConversationIDs(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	got, err := NormalizeWebhookConversationIDs([]string{" " + a.String() + " ", a.String(), "", "NOT-A-UUID"})
	if err == nil {
		t.Fatalf("invalid uuid must be rejected, got %v", got)
	} else {
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusBadRequest {
			t.Fatalf("invalid uuid error = %v, want 400", err)
		}
	}

	// Empty or blank lists normalize to an empty filter (matches every conversation).
	if got, err := NormalizeWebhookConversationIDs(nil); err != nil || len(got) != 0 {
		t.Fatalf("nil filter = (%v,%v)", got, err)
	}
	if got, err := NormalizeWebhookConversationIDs([]string{"", "   "}); err != nil || len(got) != 0 {
		t.Fatalf("blank filter = (%v,%v)", got, err)
	}

	got, err = NormalizeWebhookConversationIDs([]string{" " + a.String() + " ", a.String(), "", b.String()})
	if err != nil || len(got) != 2 || got[0] != a || got[1] != b {
		t.Fatalf("filter = (%v,%v), want [%v %v]", got, err, a, b)
	}

	if _, err := NormalizeWebhookConversationIDs([]string{uuid.Nil.String()}); err == nil {
		t.Fatal("nil uuid must be rejected")
	}

	tooMany := make([]string, WebhookConversationFilterMax+1)
	for i := range tooMany {
		tooMany[i] = uuid.New().String()
	}
	if _, err := NormalizeWebhookConversationIDs(tooMany); err == nil {
		t.Fatal("more than 50 conversation ids must be rejected")
	}
}

func TestWebhookConversationFilterAllows(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	if !WebhookConversationFilterAllows(nil, a) || !WebhookConversationFilterAllows([]uuid.UUID{}, c) {
		t.Fatal("empty filter must allow every aggregate")
	}
	filter := []uuid.UUID{a, b}
	if !WebhookConversationFilterAllows(filter, a) || !WebhookConversationFilterAllows(filter, b) {
		t.Fatal("listed conversations must be allowed")
	}
	if WebhookConversationFilterAllows(filter, c) {
		t.Fatal("unlisted conversation must be rejected")
	}
	if WebhookConversationFilterAllows(filter, uuid.Nil) {
		t.Fatal("nil aggregate must be rejected by a non-empty filter")
	}
}

func TestValidateWebhookUpdate(t *testing.T) {
	str := func(s string) *string { return &s }
	ev := func(v []string) *[]string { return &v }

	if _, _, _, _, err := validateWebhookUpdate(UpdateWebhookInput{}); err == nil {
		t.Fatal("empty update must be rejected")
	} else {
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusBadRequest {
			t.Fatalf("empty update error = %v, want 400", err)
		}
	}

	// name only: trimmed, other fields stay nil.
	name, target, events, convIDs, err := validateWebhookUpdate(UpdateWebhookInput{Name: str("  alerts  ")})
	if err != nil || name == nil || *name != "alerts" || target != nil || events != nil || convIDs != nil {
		t.Fatalf("name update = (%v,%v,%v,%v,%v)", name, target, events, convIDs, err)
	}
	if _, _, _, _, err := validateWebhookUpdate(UpdateWebhookInput{Name: str("   ")}); err == nil {
		t.Fatal("blank name must be rejected")
	}
	if _, _, _, _, err := validateWebhookUpdate(UpdateWebhookInput{Name: str(strings.Repeat("n", 201))}); err == nil {
		t.Fatal("overlong name must be rejected")
	}
	if _, _, _, _, err := validateWebhookUpdate(UpdateWebhookInput{Name: str(strings.Repeat("n", 200))}); err != nil {
		t.Fatalf("200-char name must be accepted: %v", err)
	}

	// target_url: SSRF validation applies on update as well.
	if _, _, _, _, err := validateWebhookUpdate(UpdateWebhookInput{TargetURL: str("http://127.0.0.1:8080/hook")}); err == nil {
		t.Fatal("loopback target_url must be rejected")
	} else {
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusUnprocessableEntity {
			t.Fatalf("loopback error = %v, want 422 SSRF", err)
		}
	}
	if _, _, _, _, err := validateWebhookUpdate(UpdateWebhookInput{TargetURL: str("")}); err == nil {
		t.Fatal("empty target_url must be rejected")
	}
	_, target, _, _, err = validateWebhookUpdate(UpdateWebhookInput{TargetURL: str("  https://example.com/hook  ")})
	if err != nil || target == nil || *target != "https://example.com/hook" {
		t.Fatalf("valid target_url = (%v,%v)", target, err)
	}

	// subscribed_events normalized; enabled passes through unchanged.
	enabled := false
	_, _, events, _, err = validateWebhookUpdate(UpdateWebhookInput{SubscribedEvents: ev([]string{"*", " * "}), Enabled: &enabled})
	if err != nil || events == nil || len(*events) != 1 || (*events)[0] != "*" {
		t.Fatalf("events update = (%v,%v)", events, err)
	}
	if _, _, _, _, err := validateWebhookUpdate(UpdateWebhookInput{SubscribedEvents: ev([]string{" "})}); err == nil {
		t.Fatal("empty subscribed_events must be rejected")
	}

	// conversation_ids: normalized, explicit empty slice clears the filter, bad ids rejected.
	c1, c2 := uuid.New(), uuid.New()
	_, _, _, convIDs, err = validateWebhookUpdate(UpdateWebhookInput{ConversationIDs: ev([]string{c1.String(), " " + c1.String(), c2.String(), ""})})
	if err != nil || convIDs == nil || len(*convIDs) != 2 || (*convIDs)[0] != c1 || (*convIDs)[1] != c2 {
		t.Fatalf("conversation_ids update = (%v,%v)", convIDs, err)
	}
	_, _, _, convIDs, err = validateWebhookUpdate(UpdateWebhookInput{ConversationIDs: ev([]string{})})
	if err != nil || convIDs == nil || len(*convIDs) != 0 {
		t.Fatalf("empty conversation_ids must clear the filter: (%v,%v)", convIDs, err)
	}
	if _, _, _, _, err := validateWebhookUpdate(UpdateWebhookInput{ConversationIDs: ev([]string{"not-a-uuid"})}); err == nil {
		t.Fatal("invalid conversation_ids must be rejected")
	}
}

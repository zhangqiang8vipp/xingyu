package network

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func assertAppErr(t *testing.T, err error, wantStatus int, wantMsg string) {
	t.Helper()
	var ae *domain.AppError
	if !errors.As(err, &ae) || ae.HTTPStatus != wantStatus || ae.Message != wantMsg {
		t.Fatalf("err=%#v, want %d %q", err, wantStatus, wantMsg)
	}
}

// normalizeWebFingerResource trims the resource query value and caps it at 256 bytes.
func TestNormalizeWebFingerResource(t *testing.T) {
	if got, err := normalizeWebFingerResource("  acct:xingyu@xingyu.local  "); err != nil || got != "acct:xingyu@xingyu.local" {
		t.Fatalf("normalize simple: got %q err=%v", got, err)
	}
	exact := strings.Repeat("a", webFingerResourceMaxBytes)
	if got, err := normalizeWebFingerResource("  " + exact + "  "); err != nil || len(got) != webFingerResourceMaxBytes {
		t.Fatalf("normalize at limit: len=%d err=%v", len(got), err)
	}
	for _, over := range []string{
		strings.Repeat("a", webFingerResourceMaxBytes+1),
		"  " + strings.Repeat("a", webFingerResourceMaxBytes+1) + "  ",
		strings.Repeat("号", 86), // 258 bytes
	} {
		_, err := normalizeWebFingerResource(over)
		assertAppErr(t, err, http.StatusBadRequest, "resource must be at most 256 bytes")
	}
}

// ResolveWebFinger rejects overlong resources and handles before any DB access (zero Service).
func TestResolveWebFingerRejectsOverlongInput(t *testing.T) {
	svc := &Service{}
	ctx := context.Background()

	for _, over := range []string{
		strings.Repeat("a", webFingerResourceMaxBytes+1),
		"acct:" + strings.Repeat("a", webFingerResourceMaxBytes+1) + "@x",
	} {
		_, err := svc.ResolveWebFinger(ctx, over)
		assertAppErr(t, err, http.StatusBadRequest, "resource must be at most 256 bytes")
	}

	// Long handle inside a short-enough resource still hits the 128-byte handle bound.
	_, err := svc.ResolveWebFinger(ctx, "acct:"+strings.Repeat("a", publicActorHandleMaxBytes+1)+"@x")
	assertAppErr(t, err, http.StatusBadRequest, "handle must be at most 128 bytes")

	// Prefix and format checks keep working on trimmed input.
	_, err = svc.ResolveWebFinger(ctx, "  https://example.com/@x  ")
	assertAppErr(t, err, http.StatusBadRequest, "resource must start with acct:")
	_, err = svc.ResolveWebFinger(ctx, "acct:noat")
	assertAppErr(t, err, http.StatusBadRequest, "invalid acct format")

	// A 256-byte resource with a valid handle passes validation and only then reaches the DB.
	exactHandle := strings.Repeat("a", publicActorHandleMaxBytes)
	pad := webFingerResourceMaxBytes - len("acct:") - len(exactHandle) - len("@example.com")
	atLimit := "acct:" + exactHandle + "@" + strings.Repeat("b", pad) + "example.com"
	if len(atLimit) != webFingerResourceMaxBytes {
		t.Fatalf("test resource length = %d, want %d", len(atLimit), webFingerResourceMaxBytes)
	}
	func() {
		defer func() {
			if r := recover(); r != nil {
				return // nil appPool proves validation passed and DB access was attempted
			}
			t.Fatal("ResolveWebFinger at limit unexpectedly returned without touching the DB")
		}()
		_, _ = svc.ResolveWebFinger(ctx, atLimit)
	}()
}

// Public ActivityPub handle entry points reject overlong handles with 400 before any DB access.
func TestPublicActorHandlesRejectOverlong(t *testing.T) {
	svc := &Service{}
	ctx := context.Background()
	over := strings.Repeat("a", publicActorHandleMaxBytes+1)
	exact := strings.Repeat("a", publicActorHandleMaxBytes)

	for name, fn := range map[string]func(string) error{
		"GetPublicActor":  func(h string) error { _, err := svc.GetPublicActor(ctx, h); return err },
		"GetPublicOutbox": func(h string) error { _, err := svc.GetPublicOutbox(ctx, h); return err },
		"ReceiveInboxActivity": func(h string) error {
			_, err := svc.ReceiveInboxActivity(ctx, h, []byte(`{"type":"Follow","actor":"https://x/a"}`))
			return err
		},
	} {
		assertAppErr(t, fn(over), http.StatusBadRequest, "handle must be at most 128 bytes")
		assertAppErr(t, fn("  "+over+"  "), http.StatusBadRequest, "handle must be at most 128 bytes")

		func() {
			defer func() {
				if r := recover(); r != nil {
					return // nil appPool proves the 128-byte handle passed validation
				}
				t.Fatalf("%s at limit unexpectedly returned without touching the DB", name)
			}()
			_ = fn(exact)
		}()
	}

	// Payload validation still precedes DB access for short handles.
	_, err := svc.ReceiveInboxActivity(ctx, "demo", []byte(`{"type":""}`))
	assertAppErr(t, err, http.StatusBadRequest, "invalid ActivityPub payload")
}

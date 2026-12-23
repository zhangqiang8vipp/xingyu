package httpapi

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestConversationMentionNotifyTargets(t *testing.T) {
	sender := uuid.New()
	a := uuid.New()
	b := uuid.New()
	got := conversationMentionNotifyTargets(sender, []string{
		a.String(),
		" " + a.String() + " ", // duplicate with whitespace
		sender.String(),        // sender never notifies self
		"not-a-uuid",
		"",
		b.String(),
		uuid.Nil.String(),
	}, false, nil)
	if len(got) != 2 {
		t.Fatalf("targets = %v, want [a b]", got)
	}
	if got[0] != a || got[1] != b {
		t.Fatalf("targets order = %v, want [%s %s]", got, a, b)
	}

	// @all notifies every active human member except the sender.
	got = conversationMentionNotifyTargets(sender, []string{a.String()}, true, []uuid.UUID{sender, a, b, a, uuid.Nil})
	if len(got) != 2 || got[0] != a || got[1] != b {
		t.Fatalf("mention-all targets = %v, want [a b]", got)
	}

	// Empty inputs produce an empty (non-nil) slice.
	got = conversationMentionNotifyTargets(uuid.Nil, nil, false, nil)
	if got == nil || len(got) != 0 {
		t.Fatalf("expected empty slice, got %v", got)
	}
}

func TestConversationMentionNotifyTargetsCap(t *testing.T) {
	ids := make([]uuid.UUID, conversationMentionNotifyMax+25)
	for i := range ids {
		ids[i] = uuid.New()
	}
	got := conversationMentionNotifyTargets(uuid.Nil, nil, true, ids)
	if len(got) != conversationMentionNotifyMax {
		t.Fatalf("target count = %d, want cap %d", len(got), conversationMentionNotifyMax)
	}
}

func TestConversationMentionSnippet(t *testing.T) {
	if got := conversationMentionSnippet("  hello\n\tworld  "); got != "hello world" {
		t.Fatalf("whitespace not collapsed: %q", got)
	}
	long := strings.Repeat("星", 130)
	got := conversationMentionSnippet(long)
	runes := []rune(got)
	if len(runes) != 121 || runes[120] != '…' {
		t.Fatalf("expected 120 runes + ellipsis, got %d runes", len(runes))
	}
	if !strings.HasPrefix(got, strings.Repeat("星", 120)) {
		t.Fatalf("unexpected truncated prefix: %q", got[:20])
	}
}

func TestConversationMentionNotification(t *testing.T) {
	title, body := conversationMentionNotification("张鑫淼", "研发群", "group", false, "  请看下\n这个 PR  ")
	if title != "张鑫淼 在「研发群」@ 了你" {
		t.Fatalf("title = %q", title)
	}
	if body != "请看下 这个 PR" {
		t.Fatalf("body = %q", body)
	}
	title, _ = conversationMentionNotification("张鑫淼", "研发群", "group", true, "通知全员")
	if title != "张鑫淼 在「研发群」@ 了所有人" {
		t.Fatalf("mention-all title = %q", title)
	}
	if title, _ := conversationMentionNotification("", "", "dm", false, "hi"); title != "成员 在「单聊」@ 了你" {
		t.Fatalf("dm fallback title = %q", title)
	}
	if title, _ := conversationMentionNotification("Alice", "  ", "group", false, "hi"); title != "Alice 在「群聊」@ 了你" {
		t.Fatalf("group fallback title = %q", title)
	}
}

func TestNotifyConversationMentionsNoop(t *testing.T) {
	r := &Router{}
	// No webhook service, nil conversation or empty targets: silent no-op, no panic.
	r.notifyConversationMentions(context.Background(), uuid.New(), uuid.New(), []uuid.UUID{uuid.New()}, false, "a", "t", "group", "hi")
	r.notifyConversationMentions(context.Background(), uuid.New(), uuid.New(), nil, false, "a", "t", "group", "hi")
}

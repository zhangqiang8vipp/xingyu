package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestMCPNormalizeMentions(t *testing.T) {
	got := mcpNormalizeMentions([]string{" @Alice ", "alice", "", "@", "bob", "@Bob"})
	if len(got) != 2 || got[0] != "Alice" || got[1] != "bob" {
		t.Fatalf("got %#v, want [Alice bob]", got)
	}
}

func TestMCPExtractHandleMentions(t *testing.T) {
	handles := []string{"agy-app", "claude_us"}
	body := "@agy-app please check, @unknown and @CLAUDE_US! again @agy-app"
	got := mcpExtractHandleMentions(body, handles)
	if len(got) != 2 || got[0] != "agy-app" || got[1] != "claude_us" {
		t.Fatalf("got %#v, want [agy-app claude_us]", got)
	}
	if len(mcpExtractHandleMentions("no mentions here", handles)) != 0 {
		t.Fatal("expected no mentions")
	}
}

func TestMCPExtractDisplayNameMentions(t *testing.T) {
	nameToIDs := map[string][]string{
		"张鑫淼":   {"uid-1"},
		"alice": {"uid-2"},
	}
	body := "@张鑫淼 看一下 @alicex 不应匹配 @alice, 还有 x@张鑫淼 也不匹配"
	got := mcpExtractDisplayNameMentions(body, nameToIDs)
	found := map[string]int{}
	for _, id := range got {
		found[id]++
	}
	if found["uid-1"] != 1 {
		t.Fatalf("expected uid-1 once, got %#v (%q)", got, body)
	}
	if found["uid-2"] != 1 {
		t.Fatalf("expected uid-2 once (alicex must not match), got %#v", got)
	}
}

func TestConversationMentionSnippet(t *testing.T) {
	if got := conversationMentionSnippet("  hello\n\tworld  "); got != "hello world" {
		t.Fatalf("got %q", got)
	}
	long := strings.Repeat("星", 150)
	got := conversationMentionSnippet(long)
	if r := []rune(got); len(r) != conversationMentionSnippetMax+1 || r[len(r)-1] != '…' {
		t.Fatalf("unexpected truncation length=%d suffix=%q", len(r), r[len(r)-1])
	}
}

func TestConversationMentionNotification(t *testing.T) {
	title, body := conversationMentionNotification("claude", "研发群", "group", "@张鑫淼 看这个 PR\n第二行", false)
	if title != "claude 在「研发群」@ 了你" || body != "@张鑫淼 看这个 PR 第二行" {
		t.Fatalf("title=%q body=%q", title, body)
	}
	title, _ = conversationMentionNotification("", "", "dm", "hi", false)
	if title != "成员 在「单聊」@ 了你" {
		t.Fatalf("dm fallback title=%q", title)
	}
	title, _ = conversationMentionNotification("agy-app", " ", "group", "hi", false)
	if title != "agy-app 在「群聊」@ 了你" {
		t.Fatalf("group fallback title=%q", title)
	}
	title, body = conversationMentionNotification("claude", "研发群", "group", "全员注意", true)
	if title != "claude 在「研发群」@ 了所有人" || body != "全员注意" {
		t.Fatalf("mentionAll title=%q body=%q", title, body)
	}
}

func TestConversationMentionTargets(t *testing.T) {
	sender := uuid.New()
	a, b := uuid.New(), uuid.New()
	targets := conversationMentionTargets(sender, []string{sender.String(), a.String(), "not-a-uuid", "", a.String(), b.String()})
	if len(targets) != 2 || targets[0] != a || targets[1] != b {
		t.Fatalf("targets = %v", targets)
	}
	// Cap at conversationMentionNotifyMax.
	many := make([]string, 0, conversationMentionNotifyMax+10)
	for i := 0; i < conversationMentionNotifyMax+10; i++ {
		many = append(many, uuid.New().String())
	}
	if got := conversationMentionTargets(sender, many); len(got) != conversationMentionNotifyMax {
		t.Fatalf("cap len = %d, want %d", len(got), conversationMentionNotifyMax)
	}
}

func TestConversationBroadcastTargets(t *testing.T) {
	sender, a, b := uuid.New(), uuid.New(), uuid.New()
	got := conversationBroadcastTargets(sender, []uuid.UUID{sender, a, uuid.Nil, a, b})
	if len(got) != 2 || got[0] != a || got[1] != b {
		t.Fatalf("broadcast targets = %v, want [%v %v]", got, a, b)
	}
	// Mute filtering composes with broadcast targets.
	if filtered := excludeMutedNotifyTargets(got, map[uuid.UUID]bool{a: true}); len(filtered) != 1 || filtered[0] != b {
		t.Fatalf("muted broadcast targets = %v", filtered)
	}
	// Cap at conversationMentionNotifyMax.
	many := make([]uuid.UUID, 0, conversationMentionNotifyMax+10)
	for i := 0; i < conversationMentionNotifyMax+10; i++ {
		many = append(many, uuid.New())
	}
	if capped := conversationBroadcastTargets(sender, many); len(capped) != conversationMentionNotifyMax {
		t.Fatalf("broadcast cap len = %d, want %d", len(capped), conversationMentionNotifyMax)
	}
}

func TestNotifyConversationMentionsNoop(t *testing.T) {
	s := &Server{}
	// No pool, nil conversation, or no targets must never panic.
	s.notifyConversationMentions(context.Background(), uuid.New(), uuid.New(), []uuid.UUID{uuid.New()}, false, "a", "t", "group", "body")
	s.notifyConversationMentions(context.Background(), uuid.New(), uuid.Nil, []uuid.UUID{uuid.New()}, true, "a", "t", "group", "body")
	s.notifyConversationMentions(context.Background(), uuid.New(), uuid.New(), nil, true, "a", "t", "group", "body")
}

func TestExcludeMutedNotifyTargets(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	targets := []uuid.UUID{a, b, c}
	if got := excludeMutedNotifyTargets(targets, nil); len(got) != 3 {
		t.Fatalf("no muted set changed targets: %v", got)
	}
	got := excludeMutedNotifyTargets(targets, map[uuid.UUID]bool{c: true})
	if len(got) != 2 || got[0] != a || got[1] != b {
		t.Fatalf("exclude muted = %v, want [%v %v]", got, a, b)
	}
	if got := excludeMutedNotifyTargets(nil, map[uuid.UUID]bool{a: true}); len(got) != 0 {
		t.Fatalf("nil targets = %v", got)
	}
}

package httpapi

import (
	"encoding/base64"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestNormalizeMemberID(t *testing.T) {
	cases := []struct {
		name string
		kind string
		in   string
		want string
		ok   bool
	}{
		{"agent handle", "agent:", "@agy-app", "agy-app", true},
		{"human uuid", "human:", " 11111111-1111-4111-8111-111111111111 ", "11111111-1111-4111-8111-111111111111", true},
		{"human uuid uppercase canonicalized", "human:", "AAAAAAAA-BBBB-4CCC-8DDD-EEEEEEEEEEEE", "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee", true},
		{"human uuid bare at", "human:", "@11111111-1111-4111-8111-111111111111", "11111111-1111-4111-8111-111111111111", true},
		{"human not uuid", "human:", "1234", "", false},
		{"human nil uuid", "human:", "00000000-0000-0000-0000-000000000000", "", false},
		{"human empty", "human:", "  ", "", false},
		{"empty", "agent:", " @ ", "", false},
		{"agent handle uppercase", "agent:", "Claude", "claude", true},
		{"agent prefixed", "agent:", "AGENT:@Claude", "claude", true},
		{"agent handle overlong", "agent:", strings.Repeat("a", 65), "", false},
		{"agent handle space", "agent:", "a b", "", false},
		{"agent handle control", "agent:", "a\u0001b", "", false},
		{"human prefixed", "human:", "HUMAN:11111111-1111-4111-8111-111111111111", "11111111-1111-4111-8111-111111111111", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := normalizeMemberID(tc.kind, tc.in)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("normalizeMemberID(%q,%q) = (%q,%v), want (%q,%v)", tc.kind, tc.in, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestDMKeyForIsOrderIndependent(t *testing.T) {
	a := conversationMemberInput{ID: "User-A", Type: "human"}
	b := conversationMemberInput{ID: "agy-app", Type: "agent"}
	if dmKeyFor(a, b) != dmKeyFor(b, a) {
		t.Fatal("dm key must not depend on member order")
	}
	if dmKeyFor(a, b) == dmKeyFor(a, conversationMemberInput{ID: "codex", Type: "agent"}) {
		t.Fatal("different DM peers must not share a key")
	}
}

func TestConversationCursorRoundTrip(t *testing.T) {
	id := uuid.New()
	at := time.Now().UTC().Truncate(time.Nanosecond)
	for _, pinned := range []bool{false, true} {
		cur := encodeConversationCursor(pinned, at, id)
		gotPinned, gotAt, gotID, ok := decodeConversationCursor(cur)
		if !ok || gotID != id || !gotAt.Equal(at) || gotPinned != pinned {
			t.Fatalf("cursor round trip = (%v,%v,%v,%v), want (%v,%v,%v,true)", gotPinned, gotAt, gotID, ok, pinned, at, id)
		}
	}
	if _, _, _, ok := decodeConversationCursor("not-base64!!"); ok {
		t.Fatal("garbage cursor must be rejected")
	}
	// Legacy v1 cursor (no pinned flag) still decodes as unpinned.
	legacy := base64.RawURLEncoding.EncodeToString([]byte(at.Format(time.RFC3339Nano) + "|" + id.String()))
	if pinned, gotAt, gotID, ok := decodeConversationCursor(legacy); !ok || pinned || gotID != id || !gotAt.Equal(at) {
		t.Fatalf("legacy cursor decode = (%v,%v,%v,%v)", pinned, gotAt, gotID, ok)
	}
	// Unknown version or bogus pinned flag is rejected.
	badFlag := base64.RawURLEncoding.EncodeToString([]byte("v2|x|" + at.Format(time.RFC3339Nano) + "|" + id.String()))
	if _, _, _, ok := decodeConversationCursor(badFlag); ok {
		t.Fatal("cursor with bogus pinned flag must be rejected")
	}
}

func TestNormalizeAndExtractMentions(t *testing.T) {
	if got := normalizeMentions([]string{"@agy", "AGY", " codex ", ""}); !reflect.DeepEqual(got, []string{"agy", "codex"}) {
		t.Fatalf("normalizeMentions = %v", got)
	}
	handles := []string{"agy-app", "Codex", "claude-us"}
	got := extractMentions("请 @agy-app 和 @codex 一起看，@claude-us 复核；@unknown 忽略，邮件 a@b.com", handles)
	if !reflect.DeepEqual(got, []string{"agy-app", "Codex", "claude-us"}) {
		t.Fatalf("extractMentions = %v", got)
	}
	if got := extractMentions("没有提及任何人", handles); len(got) != 0 {
		t.Fatalf("expected no mentions, got %v", got)
	}
}

func TestResolveConversationRecipients(t *testing.T) {
	members := []conversationMemberRow{
		{Type: "human", ID: "u1"},
		{Type: "agent", ID: "agy-app"},
		{Type: "agent", ID: "codex"},
	}
	// Explicit multi-recipient wins over mentions.
	to, list := resolveConversationRecipients("group", "", []string{"@codex", "agy-app", "CODEX"}, false, []string{"agy-app"}, members)
	if to != "codex,agy-app" || !reflect.DeepEqual(list, []string{"codex", "agy-app"}) {
		t.Fatalf("explicit recipients = (%q,%v)", to, list)
	}
	// Explicit broadcast clears everyone.
	to, list = resolveConversationRecipients("group", "codex", []string{"agy-app"}, true, nil, members)
	if to != "" || len(list) != 0 {
		t.Fatalf("broadcast should clear recipients, got (%q,%v)", to, list)
	}
	// Mentions route when no explicit recipients.
	to, list = resolveConversationRecipients("group", "", nil, false, []string{"agy-app"}, members)
	if to != "agy-app" || !reflect.DeepEqual(list, []string{"agy-app"}) {
		t.Fatalf("mention routing = (%q,%v)", to, list)
	}
	// DM defaults to its agent peer.
	to, list = resolveConversationRecipients("dm", "", nil, false, nil, members)
	if to != "agy-app,codex" || len(list) != 2 {
		t.Fatalf("dm default routing = (%q,%v)", to, list)
	}
	// Group chatter with no mention is broadcast (empty recipients = everyone).
	to, list = resolveConversationRecipients("group", "", nil, false, nil, members)
	if to != "" || len(list) != 0 {
		t.Fatalf("group default should be broadcast, got (%q,%v)", to, list)
	}
}

func TestRestrictMentionsToMembers(t *testing.T) {
	handles := []string{"agy-app", "Codex"}
	in := []string{"@AGY-APP", "codex", "@unknown", "agy-app", "", "@Codex"}
	got := restrictMentionsToMembers(in, handles)
	if !reflect.DeepEqual(got, []string{"agy-app", "Codex"}) {
		t.Fatalf("restrictMentionsToMembers = %v", got)
	}
	if got := restrictMentionsToMembers([]string{"ghost"}, nil); len(got) != 0 {
		t.Fatalf("expected no mentions without members, got %v", got)
	}
}

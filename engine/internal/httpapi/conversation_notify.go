package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// conversationMentionNotifyMax caps how many recipients a single message can notify so an @all
// in a very large group cannot fan out unbounded notification rows/worker-pool transactions.
const conversationMentionNotifyMax = 100

// conversationMentionNotifyTargets lists the human principals that should receive an in-app
// notification for one message: explicitly mentioned humans, or every active human member when
// @all was used, minus the sender. Order is preserved, duplicates are dropped and the result is
// capped at conversationMentionNotifyMax.
func conversationMentionNotifyTargets(sender uuid.UUID, mentionUsers []string, mentionAll bool, humanIDs []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	if sender != uuid.Nil {
		seen[sender] = true
	}
	out := make([]uuid.UUID, 0, len(mentionUsers))
	add := func(id uuid.UUID) {
		if id == uuid.Nil || seen[id] || len(out) >= conversationMentionNotifyMax {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	if mentionAll {
		for _, id := range humanIDs {
			add(id)
		}
		return out
	}
	for _, raw := range mentionUsers {
		id, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil {
			continue
		}
		add(id)
	}
	return out
}

// excludeMutedNotifyTargets drops humans whose conversation membership has notify_muted set
// (免打扰): they remain mentionable and still see the mention metadata, but no in-app
// conversation.mention notification is created for them. Order is preserved.
func excludeMutedNotifyTargets(targets []uuid.UUID, muted map[uuid.UUID]bool) []uuid.UUID {
	if len(targets) == 0 || len(muted) == 0 {
		return targets
	}
	out := make([]uuid.UUID, 0, len(targets))
	for _, id := range targets {
		if muted[id] {
			continue
		}
		out = append(out, id)
	}
	return out
}

// conversationMentionSnippet collapses whitespace and truncates a message body for display in
// the notification center. Truncation is rune-safe.
func conversationMentionSnippet(body string) string {
	text := strings.Join(strings.Fields(body), " ")
	const maxRunes = 120
	if utf8.RuneCountInString(text) <= maxRunes {
		return text
	}
	r := []rune(text)
	return string(r[:maxRunes]) + "…"
}

// conversationMentionNotification builds the title/body stored in the notification center for a
// conversation.mention notification.
func conversationMentionNotification(senderName, convTitle, convKind string, mentionAll bool, body string) (string, string) {
	sender := strings.TrimSpace(senderName)
	if sender == "" {
		sender = "成员"
	}
	label := strings.TrimSpace(convTitle)
	if label == "" {
		if strings.EqualFold(strings.TrimSpace(convKind), "dm") {
			label = "单聊"
		} else {
			label = "群聊"
		}
	}
	action := "@ 了你"
	if mentionAll {
		action = "@ 了所有人"
	}
	return fmt.Sprintf("%s 在「%s」%s", sender, label, action), conversationMentionSnippet(body)
}

// notifyConversationMentions writes conversation.mention rows into the notification center for
// the mentioned humans of a freshly posted message. Best-effort: a notification failure is logged
// and never fails the message send.
func (r *Router) notifyConversationMentions(ctx context.Context, tenantID, convID uuid.UUID, targets []uuid.UUID, mentionAll bool, senderName, convTitle, convKind, body string) {
	if r.svc.Webhooks == nil || convID == uuid.Nil || len(targets) == 0 {
		return
	}
	nTitle, nBody := conversationMentionNotification(senderName, convTitle, convKind, mentionAll, body)
	for _, uid := range targets {
		if err := r.svc.Webhooks.Notify(ctx, tenantID, uid, "conversation.mention", nTitle, nBody, "conversation", &convID); err != nil {
			slog.Warn("conversation mention notification failed",
				"conversation_id", convID.String(), "recipient", uid.String(), "error", err)
		}
	}
}

package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

const (
	conversationMentionNotifyMax  = 100
	conversationMentionSnippetMax = 120
)

// conversationMentionResolution captures what a conversation-bound room_post/@mention
// resolves to: agent members addressed via @handle or mentions[], human members that
// should receive a conversation.mention notification, and the conversation header used
// to compose that notification.
type conversationMentionResolution struct {
	agentMentions []string
	mentionUsers  []string
	notifyTargets []uuid.UUID
	// broadcastNotifyTargets lists every active human member (minus the sender and muted
	// members) for broadcast=true messages: broadcast addresses everyone, so every human
	// member is notified as an @all-style conversation.mention.
	broadcastNotifyTargets []uuid.UUID
	convTitle              string
	convKind               string
}

func mcpNormalizeMentions(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, raw := range in {
		v := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@"))
		if v == "" {
			continue
		}
		key := strings.ToLower(v)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, v)
	}
	return out
}

func mcpIsMentionAllToken(raw string) bool {
	v := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@")))
	switch v {
	case "all", "全体", "全体成员", "所有人":
		return true
	}
	return false
}

// mcpExtractHandleMentions scans body for @handle tokens present in handles
// (case-insensitive) and returns the canonical spelling once per token.
func mcpExtractHandleMentions(body string, handles []string) []string {
	if body == "" || len(handles) == 0 {
		return nil
	}
	known := map[string]string{}
	for _, h := range handles {
		h = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(h), "@"))
		if h != "" {
			known[strings.ToLower(h)] = h
		}
	}
	if len(known) == 0 {
		return nil
	}
	out := make([]string, 0)
	seen := map[string]bool{}
	for i := 0; i < len(body); i++ {
		if body[i] != '@' {
			continue
		}
		j := i + 1
		for j < len(body) {
			ch := body[j]
			if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' || ch == '.' {
				j++
				continue
			}
			break
		}
		if j == i+1 {
			continue
		}
		token := strings.ToLower(body[i+1 : j])
		if canonical, ok := known[token]; ok && !seen[token] {
			seen[token] = true
			out = append(out, canonical)
		}
		i = j - 1
	}
	return out
}

func mcpIsMentionWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// mcpExtractDisplayNameMentions matches literal @显示名 tokens for human members,
// including non-ASCII names that the handle-only scanner cannot read.
func mcpExtractDisplayNameMentions(body string, nameToIDs map[string][]string) []string {
	if body == "" || len(nameToIDs) == 0 {
		return nil
	}
	out := make([]string, 0)
	for i := 0; i < len(body); i++ {
		if body[i] != '@' {
			continue
		}
		if i > 0 {
			if prev, _ := utf8.DecodeLastRuneInString(body[:i]); mcpIsMentionWordRune(prev) {
				continue
			}
		}
		for name, ids := range nameToIDs {
			if name == "" {
				continue
			}
			end := i + 1 + len(name)
			if end > len(body) || !strings.EqualFold(body[i+1:end], name) {
				continue
			}
			if end < len(body) {
				if next, _ := utf8.DecodeRuneInString(body[end:]); mcpIsMentionWordRune(next) {
					continue
				}
			}
			out = append(out, ids...)
		}
	}
	return out
}

func conversationMentionSnippet(body string) string {
	collapsed := strings.Join(strings.Fields(body), " ")
	if utf8.RuneCountInString(collapsed) <= conversationMentionSnippetMax {
		return collapsed
	}
	runes := []rune(collapsed)
	return string(runes[:conversationMentionSnippetMax]) + "…"
}

func conversationMentionNotification(senderName, convTitle, convKind, body string, mentionAll bool) (string, string) {
	senderName = strings.TrimSpace(senderName)
	if senderName == "" {
		senderName = "成员"
	}
	convTitle = strings.TrimSpace(convTitle)
	if convTitle == "" {
		if strings.EqualFold(strings.TrimSpace(convKind), "dm") {
			convTitle = "单聊"
		} else {
			convTitle = "群聊"
		}
	}
	action := "@ 了你"
	if mentionAll {
		action = "@ 了所有人"
	}
	return fmt.Sprintf("%s 在「%s」%s", senderName, convTitle, action), conversationMentionSnippet(body)
}

// conversationMentionTargets turns resolved human mention ids into notification
// recipients: excludes the sender, de-duplicates, caps the fan-out. A direct
// human assignee (to_human) is delivered by the dispatch flow, so only explicit
// mentions land here.
func conversationMentionTargets(sender uuid.UUID, mentionUsers []string) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(mentionUsers))
	seen := map[uuid.UUID]bool{}
	for _, raw := range mentionUsers {
		uid, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil || uid == uuid.Nil || uid == sender || seen[uid] {
			continue
		}
		seen[uid] = true
		out = append(out, uid)
		if len(out) >= conversationMentionNotifyMax {
			break
		}
	}
	return out
}

// conversationBroadcastTargets turns the conversation's active human member ids into
// broadcast notification recipients: excludes the sender, de-duplicates and caps the
// fan-out like conversationMentionTargets. Mute filtering is applied by the caller.
func conversationBroadcastTargets(sender uuid.UUID, humanIDs []uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(humanIDs))
	seen := map[uuid.UUID]bool{}
	for _, uid := range humanIDs {
		if uid == uuid.Nil || uid == sender || seen[uid] {
			continue
		}
		seen[uid] = true
		out = append(out, uid)
		if len(out) >= conversationMentionNotifyMax {
			break
		}
	}
	return out
}

// excludeMutedNotifyTargets drops humans whose membership has notify_muted set (免打扰): they
// stay mentionable but no conversation.mention notification row is created for them.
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

// resolveConversationMentions reads the conversation's active members inside tx and
// resolves mentions from the explicit mentions[] argument and @handle/@显示名 tokens in
// body. Agent mentions are restricted to active agent members; human mentions are
// restricted to active human members (principal_type=user, status=active).
func (s *Server) resolveConversationMentions(ctx context.Context, tx pgx.Tx, tenantID, convID, sender uuid.UUID, body string, explicit []string) (conversationMentionResolution, error) {
	var res conversationMentionResolution
	if convID == uuid.Nil {
		return res, nil
	}
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(title, ''), COALESCE(kind, '')
		FROM agent_conversations
		WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL
	`, tenantID, convID).Scan(&res.convTitle, &res.convKind); err != nil {
		if err == pgx.ErrNoRows {
			return res, nil
		}
		return res, err
	}
	rows, err := tx.Query(ctx, `
		SELECT member_type, member_id, notify_muted
		FROM agent_conversation_members
		WHERE tenant_id = $1 AND conversation_id = $2 AND left_at IS NULL
	`, tenantID, convID)
	if err != nil {
		return res, err
	}
	agentHandles := make([]string, 0)
	humanIDs := make([]uuid.UUID, 0)
	mutedHumans := map[uuid.UUID]bool{}
	for rows.Next() {
		var mt, mid string
		var notifyMuted bool
		if err := rows.Scan(&mt, &mid, &notifyMuted); err != nil {
			rows.Close()
			return res, err
		}
		switch mt {
		case "agent":
			if h := strings.TrimSpace(mid); h != "" {
				agentHandles = append(agentHandles, h)
			}
		case "human":
			if uid, uerr := uuid.Parse(strings.TrimSpace(mid)); uerr == nil && uid != uuid.Nil {
				humanIDs = append(humanIDs, uid)
				if notifyMuted {
					mutedHumans[uid] = true
				}
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}

	// Agents: mentions[] and body @handle tokens restricted to active agent members.
	agentCanonical := map[string]string{}
	for _, h := range agentHandles {
		h = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(h), "@"))
		if h != "" {
			if _, ok := agentCanonical[strings.ToLower(h)]; !ok {
				agentCanonical[strings.ToLower(h)] = h
			}
		}
	}
	seenAgent := map[string]bool{}
	addAgent := func(raw string) {
		key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@")))
		if key == "" || mcpIsMentionAllToken(key) || seenAgent[key] {
			return
		}
		canonical, ok := agentCanonical[key]
		if !ok {
			return
		}
		seenAgent[key] = true
		res.agentMentions = append(res.agentMentions, canonical)
	}
	for _, raw := range mcpNormalizeMentions(explicit) {
		addAgent(raw)
	}
	for _, h := range mcpExtractHandleMentions(body, agentHandles) {
		addAgent(h)
	}

	// Humans: addressable by @handle, @显示名 or principal uuid; active members only.
	if len(humanIDs) > 0 {
		humanHandleToID := map[string]string{}
		humanNameToIDs := map[string][]string{}
		humanIDSet := map[string]bool{}
		humanHandles := make([]string, 0)
		hrows, herr := tx.Query(ctx, `
			SELECT id, COALESCE(handle, ''), COALESCE(display_name, '')
			FROM principals
			WHERE id = ANY($1) AND principal_type = 'user' AND status = 'active'
		`, humanIDs)
		if herr != nil {
			return res, herr
		}
		for hrows.Next() {
			var hid uuid.UUID
			var handle, displayName string
			if err := hrows.Scan(&hid, &handle, &displayName); err != nil {
				hrows.Close()
				return res, err
			}
			id := hid.String()
			humanIDSet[id] = true
			if h := strings.ToLower(strings.TrimSpace(handle)); h != "" {
				humanHandleToID[h] = id
				humanHandles = append(humanHandles, h)
			}
			if n := strings.ToLower(strings.TrimSpace(displayName)); n != "" {
				humanNameToIDs[n] = append(humanNameToIDs[n], id)
			}
		}
		hrows.Close()
		if err := hrows.Err(); err != nil {
			return res, err
		}
		seenUser := map[string]bool{}
		addUser := func(id string) {
			if id != "" && !seenUser[id] {
				seenUser[id] = true
				res.mentionUsers = append(res.mentionUsers, id)
			}
		}
		for _, raw := range explicit {
			v := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@")))
			if id, ok := humanHandleToID[v]; ok {
				addUser(id)
			}
			for _, id := range humanNameToIDs[v] {
				addUser(id)
			}
			if humanIDSet[v] {
				addUser(v)
			}
		}
		for _, h := range mcpExtractHandleMentions(body, humanHandles) {
			if id, ok := humanHandleToID[strings.ToLower(h)]; ok {
				addUser(id)
			}
		}
		for _, id := range mcpExtractDisplayNameMentions(body, humanNameToIDs) {
			addUser(id)
		}
		res.notifyTargets = excludeMutedNotifyTargets(conversationMentionTargets(sender, res.mentionUsers), mutedHumans)
		// broadcast=true targets every active human member of the conversation (not just
		// mentioned ones), so precompute that recipient list with the same mute filter.
		activeHumanIDs := make([]uuid.UUID, 0, len(humanIDs))
		for _, id := range humanIDs {
			if humanIDSet[id.String()] {
				activeHumanIDs = append(activeHumanIDs, id)
			}
		}
		res.broadcastNotifyTargets = excludeMutedNotifyTargets(conversationBroadcastTargets(sender, activeHumanIDs), mutedHumans)
	}
	return res, nil
}

// notifyConversationMentions writes one conversation.mention row per recipient after
// the message transaction commits. mentionAll switches the wording to "@ 了所有人" (used
// for broadcast=true messages). Best effort: failures are logged, never surfaced to
// the caller, matching REST behaviour.
func (s *Server) notifyConversationMentions(ctx context.Context, tenantID, convID uuid.UUID, targets []uuid.UUID, mentionAll bool, senderName, convTitle, convKind, body string) {
	if s.appPool == nil || convID == uuid.Nil || len(targets) == 0 {
		return
	}
	title, text := conversationMentionNotification(senderName, convTitle, convKind, body, mentionAll)
	err := s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		for _, uid := range targets {
			if _, err := tx.Exec(ctx, `
				INSERT INTO notifications (id, tenant_id, recipient_id, event_type, title, body, resource_type, resource_id)
				VALUES ($1, $2, $3, 'conversation.mention', $4, $5, 'conversation', $6)
			`, domain.NewID(), tenantID, uid, title, text, convID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		slog.Warn("conversation mention notify failed", "conversation_id", convID.String(), "targets", len(targets), "error", err)
	}
}

package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/space"
)

// ConversationDigestTarget is the resolved conversation needed to render a digest document.
type ConversationDigestTarget struct {
	ID    uuid.UUID
	Kind  string
	Room  string
	Title string
}

// digestMessage is the message projection used to render the digest markdown.
type digestMessage struct {
	ID         uuid.UUID
	Kind       string
	From       string
	To         string
	ToAgents   []string
	Body       string
	At         time.Time
	References []string
	Sources    []string
	Broadcast  bool
}

const conversationDigestMessagesSQL = `
	SELECT id, kind, COALESCE(from_agent, ''), COALESCE(to_agent, ''), to_agents, body, created_at,
	       ARRAY(SELECT jsonb_array_elements_text(COALESCE(metadata->'references', '[]'::jsonb))),
	       ARRAY(SELECT jsonb_array_elements_text(COALESCE(metadata->'sources', '[]'::jsonb)))
	FROM agent_room_messages
	WHERE tenant_id = $1 AND conversation_id = $2
	ORDER BY created_at DESC, id DESC
	LIMIT 500`

const conversationDigestExistingSQL = `
	SELECT id FROM documents
	WHERE tenant_id = $1 AND legacy_source_system = 'xingyu-conversation' AND legacy_source_id = $2
	LIMIT 1`

// normalizeConversationDigestTitle applies the REST digest title rules: fall back to the
// conversation title, then to the default, and append " · 会话沉淀" unless already a digest title.
func normalizeConversationDigestTitle(convTitle, title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		title = strings.TrimSpace(convTitle)
	}
	if title == "" {
		title = "会话沉淀"
	}
	if !strings.Contains(title, "沉淀") && !strings.Contains(title, "纪要") {
		title += " · 会话沉淀"
	}
	return title
}

func digestRecipientLabel(m digestMessage) string {
	if m.Broadcast {
		return "全体"
	}
	if len(m.ToAgents) > 1 {
		return strings.Join(m.ToAgents, ",")
	}
	if m.To != "" {
		return m.To
	}
	if len(m.ToAgents) == 1 {
		return m.ToAgents[0]
	}
	return "会话"
}

func digestShortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// renderConversationDigestMarkdown renders the digest body (decisions/results/reviews first,
// then the full chronological timeline with message ids) and returns it with the highlight count.
func renderConversationDigestMarkdown(target ConversationDigestTarget, messages []digestMessage, title string) (string, int) {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "> 来源：星屿 Agent 台会话 `%s`（%s，房间 `%s`）· 消息 %d 条 · 区间 %s → %s\n\n",
		target.ID, target.Kind, target.Room, len(messages),
		messages[0].At.Format("2006-01-02 15:04"), messages[len(messages)-1].At.Format("2006-01-02 15:04"))
	b.WriteString("> 本文由会话自动沉淀：结论与结果置顶，完整时间线保留消息 id 以便追溯。发布前可经 publication preview 脱敏。\n\n")

	// decisions & results first (flywheel summary)
	highlights := make([]digestMessage, 0)
	for _, m := range messages {
		switch strings.ToLower(m.Kind) {
		case "decision", "result", "review":
			highlights = append(highlights, m)
		}
	}
	if len(highlights) > 0 {
		b.WriteString("## 决策与结果\n\n")
		for _, m := range highlights {
			fmt.Fprintf(&b, "- **%s** · `%s`（%s）%s：%s\n", m.At.Format("01-02 15:04"), m.From, m.Kind, digestRecipientLabel(m), truncateRunes(strings.TrimSpace(m.Body), 600))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 对话时间线\n\n")
	for _, m := range messages {
		evidence := ""
		if len(m.References) > 0 {
			evidence += " · 引用：" + strings.Join(m.References, "、")
		}
		if len(m.Sources) > 0 {
			evidence += " · 来源：" + strings.Join(m.Sources, "、")
		}
		fmt.Fprintf(&b, "- `%s` **%s** → %s（%s）%s：%s%s\n",
			digestShortID(m.ID.String()), m.At.Format("01-02 15:04"), digestRecipientLabel(m), m.Kind, m.From, strings.ReplaceAll(strings.TrimSpace(m.Body), "\n", "\n  "), evidence)
	}
	b.WriteString("\n")
	return b.String(), len(highlights)
}

// BuildConversationDigest turns a resolved DM/group/room conversation into a traceable
// knowledge document. It is shared by REST POST /api/v1/conversations/{id}/digest (plus the
// auto_digest hook) and MCP conversation_manage action=digest, so both surfaces produce the
// same markdown, redaction receipt, and single updatable digest document per conversation.
func BuildConversationDigest(ctx context.Context, pool *db.Pool, docSvc *doc.Service, spaceSvc *space.Service, pc *domain.PrincipalContext, target ConversationDigestTarget, spaceID uuid.UUID, title string) (map[string]any, error) {
	var messages []digestMessage
	err := pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, conversationDigestMessagesSQL, pc.TenantID, target.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m digestMessage
			if err := rows.Scan(&m.ID, &m.Kind, &m.From, &m.To, &m.ToAgents, &m.Body, &m.At, &m.References, &m.Sources); err != nil {
				return err
			}
			if m.To == "" && len(m.ToAgents) == 0 {
				m.Broadcast = true
			}
			messages = append(messages, m)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	// reverse into chronological order
	for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
		messages[i], messages[j] = messages[j], messages[i]
	}
	if len(messages) == 0 {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "conversation has no messages to digest", nil)
	}

	if spaceID == uuid.Nil {
		spaces, err := spaceSvc.ListReadableSpaces(ctx, pc, nil, 20)
		if err != nil {
			return nil, err
		}
		for _, sp := range spaces {
			spaceID = sp.ID
			break
		}
		if spaceID == uuid.Nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "no readable space available; create a space first", nil)
		}
	}

	title = normalizeConversationDigestTitle(target.Title, title)
	markdown, highlightCount := renderConversationDigestMarkdown(target, messages, title)
	redacted, findings := SanitizeMarkdown(markdown)
	summary := fmt.Sprintf("%s 会话沉淀：%d 条消息，%d 条决策/结果。", target.Kind, len(messages), highlightCount)
	tags := []string{"agent-session", "conversation-digest"}
	result := map[string]any{
		"message_count": len(messages), "highlights": highlightCount,
		"redacted": len(findings) > 0, "redaction_findings": len(findings),
		"source_conversation_id": target.ID, "source_room": target.Room,
		"hint": "Document is now searchable via knowledge_search/context_pack. Use publication_preview + publication_publish(auto_redact=true) to publish safely.",
	}

	// Re-digesting a conversation updates the single traceable digest document instead of
	// violating uq_documents_legacy_source; auto_digest can therefore run on every milestone.
	var existingID uuid.UUID
	err = pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		qerr := tx.QueryRow(ctx, conversationDigestExistingSQL, pc.TenantID, target.ID.String()).Scan(&existingID)
		if errors.Is(qerr, pgx.ErrNoRows) {
			return nil
		}
		return qerr
	})
	if err != nil {
		return nil, err
	}
	if existingID != uuid.Nil {
		cur, gerr := docSvc.Get(ctx, pc, existingID)
		if gerr != nil {
			return nil, gerr
		}
		upd, uerr := docSvc.Update(ctx, pc, doc.UpdateInput{
			DocumentID:      existingID,
			BaseVersion:     cur.HeadVersion,
			Title:           title,
			Summary:         &summary,
			ContentMarkdown: redacted,
			Tags:            tags,
			ChangeSummary:   "会话沉淀更新",
		})
		if uerr != nil {
			return nil, uerr
		}
		result["document_id"] = existingID
		result["space_id"] = cur.SpaceID
		result["title"] = title
		result["slug"] = cur.Slug
		result["head_version"] = upd.HeadVersion
		if upd.HeadVersionID != nil {
			result["head_version_id"] = *upd.HeadVersionID
		}
		result["updated"] = upd.Status == "updated"
		return result, nil
	}

	d, err := docSvc.Create(ctx, pc, doc.CreateInput{
		SpaceID:            spaceID,
		Title:              title,
		Summary:            summary,
		ContentMarkdown:    redacted,
		OwnershipType:      "shared",
		Tags:               tags,
		LegacySourceSystem: "xingyu-conversation",
		LegacySourceID:     target.ID.String(),
		LegacySourceURI:    "/studio?view=chat&conversation=" + target.ID.String(),
	})
	if err != nil {
		return nil, err
	}
	result["document_id"] = d.ID
	result["space_id"] = d.SpaceID
	result["title"] = d.Title
	result["slug"] = d.Slug
	result["head_version"] = d.HeadVersion
	result["head_version_id"] = d.HeadVersionID
	return result, nil
}

// conversationManageDigest implements action=digest: distill one conversation into the
// knowledge space through the same builder as REST POST /api/v1/conversations/{id}/digest.
// Any active member (human caller or the for_agent agent) may digest; non-members get 404.
func (s *Server) conversationManageDigest(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent, rawSpaceID, rawTitle string) (any, error) {
	var spaceID uuid.UUID
	if sp := strings.TrimSpace(rawSpaceID); sp != "" {
		id, err := uuid.Parse(sp)
		if err != nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "space_id must be a uuid", nil)
		}
		spaceID = id
	}
	if s.docSvc == nil || s.spaceSvc == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "digest service unavailable", nil)
	}
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	var target ConversationDigestTarget
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		t, lerr := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if lerr != nil {
			return lerr
		}
		target = ConversationDigestTarget{ID: t.ID, Kind: t.Kind, Room: t.Room, Title: t.Title}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return BuildConversationDigest(ctx, s.appPool, s.docSvc, s.spaceSvc, pc, target, spaceID, rawTitle)
}

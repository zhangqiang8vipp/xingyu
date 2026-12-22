package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/mcp"
)

// digestConversation turns a DM/group/room conversation into a traceable knowledge document.
// This is the V4 "battle -> knowledge" flywheel entry: one call produces a readable markdown
// record (decisions/results highlighted, full transcript linked to message ids) that is
// immediately searchable, shareable across AIs through MCP, and publishable via publications.
func (r *Router) digestConversation(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	var in struct {
		SpaceID string `json:"space_id"`
		Title   string `json:"title"`
	}
	_ = json.NewDecoder(io.LimitReader(req.Body, 16*1024)).Decode(&in)

	var spaceID uuid.UUID
	if s := strings.TrimSpace(in.SpaceID); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid space_id", nil))
			return
		}
		spaceID = id
	}
	convID, err := uuid.Parse(strings.TrimSpace(req.PathValue("id")))
	if err != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid conversation id", nil))
		return
	}
	res, err := r.createConversationDigest(req.Context(), pc, convID, spaceID, in.Title)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusCreated, res)
}

// createConversationDigest builds (or re-builds) the knowledge document for a conversation.
// When spaceID is uuid.Nil the first readable space is used; when title is empty the
// conversation title + "会话沉淀" is used. It is shared by the manual digest endpoint and
// the per-conversation auto_digest switch.
func (r *Router) createConversationDigest(ctx context.Context, pc *domain.PrincipalContext, convID, spaceID uuid.UUID, title string) (map[string]any, error) {
	var scope *conversationScope
	var messages []conversationMessage
	err := r.svc.AppPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var err error
		scope, err = r.requireConversationMemberByID(ctx, tx, pc, convID)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT `+conversationMessageCols+`
			FROM agent_room_messages
			WHERE tenant_id=$1 AND conversation_id=$2
			ORDER BY created_at DESC, id DESC
			LIMIT 500
		`, pc.TenantID, scope.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			m, err := scanConversationMessage(rows)
			if err != nil {
				return err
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
		spaces, err := r.svc.Space.ListReadableSpaces(ctx, pc, nil, 20)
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

	title = strings.TrimSpace(title)
	if title == "" {
		title = strings.TrimSpace(scope.Title)
	}
	if title == "" {
		title = "会话沉淀"
	}
	if !strings.Contains(title, "沉淀") && !strings.Contains(title, "纪要") {
		title += " · 会话沉淀"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "> 来源：星屿 Agent 台会话 `%s`（%s，房间 `%s`）· 消息 %d 条 · 区间 %s → %s\n\n",
		scope.ID, scope.Kind, scope.Room, len(messages),
		messages[0].At.Format("2006-01-02 15:04"), messages[len(messages)-1].At.Format("2006-01-02 15:04"))
	b.WriteString("> 本文由会话自动沉淀：结论与结果置顶，完整时间线保留消息 id 以便追溯。发布前可经 publication preview 脱敏。\n\n")

	// decisions & results first (flywheel summary)
	var highlights []conversationMessage
	for _, m := range messages {
		switch strings.ToLower(m.Kind) {
		case "decision", "result", "review":
			highlights = append(highlights, m)
		}
	}
	if len(highlights) > 0 {
		b.WriteString("## 决策与结果\n\n")
		for _, m := range highlights {
			fmt.Fprintf(&b, "- **%s** · `%s`（%s）%s：%s\n", m.At.Format("01-02 15:04"), m.From, m.Kind, recipientLabel(m), truncateRunes(strings.TrimSpace(m.Body), 600))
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
			shortID(m.ID.String()), m.At.Format("01-02 15:04"), recipientLabel(m), m.Kind, m.From, strings.ReplaceAll(strings.TrimSpace(m.Body), "\n", "\n  "), evidence)
	}
	b.WriteString("\n")

	redacted, findings := mcp.SanitizeMarkdown(b.String())
	summary := fmt.Sprintf("%s 会话沉淀：%d 条消息，%d 条决策/结果。", scope.Kind, len(messages), len(highlights))
	tags := []string{"agent-session", "conversation-digest"}
	result := map[string]any{
		"message_count": len(messages), "highlights": len(highlights),
		"redacted": len(findings) > 0, "redaction_findings": len(findings),
		"source_conversation_id": scope.ID, "source_room": scope.Room,
		"hint": "Document is now searchable via knowledge_search/context_pack. Use publication_preview + publication_publish(auto_redact=true) to publish safely.",
	}

	// Re-digesting a conversation updates the single traceable digest document instead of
	// violating uq_documents_legacy_source; auto_digest can therefore run on every milestone.
	var existingID uuid.UUID
	err = r.svc.AppPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		qerr := tx.QueryRow(ctx, `
			SELECT id FROM documents
			WHERE tenant_id = $1 AND legacy_source_system = 'xingyu-conversation' AND legacy_source_id = $2
			LIMIT 1
		`, pc.TenantID, scope.ID.String()).Scan(&existingID)
		if errors.Is(qerr, pgx.ErrNoRows) {
			return nil
		}
		return qerr
	})
	if err != nil {
		return nil, err
	}
	if existingID != uuid.Nil {
		cur, gerr := r.svc.Doc.Get(ctx, pc, existingID)
		if gerr != nil {
			return nil, gerr
		}
		upd, uerr := r.svc.Doc.Update(ctx, pc, doc.UpdateInput{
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

	d, err := r.svc.Doc.Create(ctx, pc, doc.CreateInput{
		SpaceID:            spaceID,
		Title:              title,
		Summary:            summary,
		ContentMarkdown:    redacted,
		OwnershipType:      "shared",
		Tags:               tags,
		LegacySourceSystem: "xingyu-conversation",
		LegacySourceID:     scope.ID.String(),
		LegacySourceURI:    "/studio?view=chat&conversation=" + scope.ID.String(),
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

func recipientLabel(m conversationMessage) string {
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

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

var _ = time.Now

package rag

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// AskContext 描述前端发起随时提问时的实时屏幕上下文与级联检索控制参数。
// 检索顺序严格遵循：划选片段 (selection) -> 当前焦点内容 (current) -> 同空间关联文档 (space) -> 全局可读空间 (global)。
type AskContext struct {
	FocusOnly     bool       `json:"focus_only,omitempty"`
	SelectionText string     `json:"selection_text,omitempty"`
	DocumentID    *uuid.UUID `json:"document_id,omitempty"`
	SpaceID       *uuid.UUID `json:"space_id,omitempty"`
	SpaceName     string     `json:"space_name,omitempty"`
	FocusTitle    string     `json:"focus_title,omitempty"`
	FocusContent  string     `json:"focus_content,omitempty"`
	FocusKind     string     `json:"focus_kind,omitempty"`
}

// PublicAskDoc 表示某个公开博客站点下已发布的单篇公开文章快照，用于公开博客场景隔离问答。
type PublicAskDoc struct {
	DocumentID uuid.UUID
	Slug       string
	Title      string
	Summary    string
	Markdown   string
}

// PublicAskResponse 表示公开博客场景下的问答结果。
type PublicAskResponse struct {
	Answer    string         `json:"answer"`
	Citations []ChatCitation `json:"citations"`
}

const (
	maxSelectionRunes    = 2400
	maxFocusContentRunes = 32000
	maxTieredCitations   = 6
)

func truncateRunes(s string, limit int) string {
	s = strings.TrimSpace(s)
	if limit <= 0 || utf8.RuneCountInString(s) <= limit {
		return s
	}
	runes := []rune(s)
	return string(runes[:limit]) + "…"
}

type markdownSection struct {
	heading string
	text    string
}

// splitMarkdownSections 将 Markdown 文本按标题层级与段落切分为可评分的语义片段。
func splitMarkdownSections(title, md string) []markdownSection {
	cleaned := strings.ReplaceAll(strings.TrimSpace(md), "\r\n", "\n")
	if cleaned == "" {
		return nil
	}
	lines := strings.Split(cleaned, "\n")
	curHeading := strings.TrimSpace(title)
	var paraLines []string
	var sections []markdownSection

	flush := func() {
		if len(paraLines) == 0 {
			return
		}
		block := strings.TrimSpace(strings.Join(paraLines, "\n"))
		paraLines = nil
		if block == "" {
			return
		}
		if utf8.RuneCountInString(block) <= 520 {
			sections = append(sections, markdownSection{heading: curHeading, text: block})
			return
		}
		// 超长段落按句号或换行切块，避免单条引用过长
		runes := []rune(block)
		for start := 0; start < len(runes); start += 420 {
			end := start + 460
			if end > len(runes) {
				end = len(runes)
			}
			sections = append(sections, markdownSection{
				heading: curHeading,
				text:    strings.TrimSpace(string(runes[start:end])),
			})
			if end == len(runes) {
				break
			}
		}
	}

	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "#") {
			flush()
			h := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			if h != "" {
				curHeading = h
			}
			continue
		}
		if trimmed == "" {
			flush()
			continue
		}
		paraLines = append(paraLines, trimmed)
	}
	flush()
	return sections
}

var focusStopwords = map[string]struct{}{
	"什么": {}, "怎么": {}, "如何": {}, "哪些": {}, "为什么": {}, "这个": {}, "这篇": {},
	"当前": {}, "页面": {}, "内容": {}, "文章": {}, "文档": {}, "一下": {}, "可以": {},
	"请问": {}, "帮我": {}, "the": {}, "what": {}, "how": {}, "why": {}, "this": {}, "that": {},
	"from": {}, "with": {}, "about": {}, "does": {},
}

// extractQueryTokens 提取中英文检索词元（英文/代码标识符 + 中文双字词与核心单字）。
func extractQueryTokens(question string) []string {
	q := strings.ToLower(strings.TrimSpace(question))
	if q == "" {
		return nil
	}
	seen := make(map[string]struct{})
	var tokens []string
	add := func(tok string) {
		if tok == "" {
			return
		}
		if _, skip := focusStopwords[tok]; skip {
			return
		}
		if _, exists := seen[tok]; !exists {
			seen[tok] = struct{}{}
			tokens = append(tokens, tok)
		}
	}

	var asciiBuf []rune
	var cjkBuf []rune
	flushASCII := func() {
		if len(asciiBuf) >= 2 {
			add(string(asciiBuf))
		}
		asciiBuf = nil
	}
	flushCJK := func() {
		if len(cjkBuf) == 1 {
			add(string(cjkBuf))
		} else if len(cjkBuf) >= 2 {
			for i := 0; i < len(cjkBuf)-1; i++ {
				add(string(cjkBuf[i : i+2]))
			}
		}
		cjkBuf = nil
	}

	for _, r := range q {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-':
			flushCJK()
			asciiBuf = append(asciiBuf, r)
		case unicode.Is(unicode.Han, r):
			flushASCII()
			cjkBuf = append(cjkBuf, r)
		default:
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return tokens
}

// isBroadFocusIntent 判断用户是否在询问当前内容的整体总结、核心观点或风险提炼。
func isBroadFocusIntent(question string) bool {
	q := strings.ToLower(strings.TrimSpace(question))
	cues := []string{
		"总结", "概括", "提炼", "核心", "要点", "大意", "讲了什么", "主要内容", "解读",
		"解释", "风险", "待办", "结论", "当前", "这篇", "本文", "这段",
		"summarize", "summary", "key points", "overview", "explain", "tl;dr", "current",
	}
	for _, cue := range cues {
		if strings.Contains(q, cue) {
			return true
		}
	}
	return false
}

func scoreSection(sec markdownSection, docTitle string, tokens []string) float64 {
	if len(tokens) == 0 {
		return 0
	}
	hay := strings.ToLower(sec.text)
	head := strings.ToLower(sec.heading + " " + docTitle)
	var score float64
	for _, tok := range tokens {
		if strings.Contains(head, tok) {
			score += 3.0
		}
		if strings.Contains(hay, tok) {
			score += 1.5
		}
	}
	return score
}

// selectFocusPassages 从当前实时文档或页面上下文中挑选最匹配的 1~2 段证据。
// 当用户询问概括类问题或词元未直接命中但用户正在查看当前页时，自动提取当前内容的导语与核心段落作为第一优先级上下文。
func selectFocusPassages(title, content, question string, maxPassages int, alwaysIncludeLead bool) []markdownSection {
	sections := splitMarkdownSections(title, truncateRunes(content, maxFocusContentRunes))
	if len(sections) == 0 || maxPassages <= 0 {
		return nil
	}
	tokens := extractQueryTokens(question)
	type scored struct {
		idx   int
		sec   markdownSection
		score float64
	}
	ranked := make([]scored, 0, len(sections))
	for i, s := range sections {
		ranked = append(ranked, scored{idx: i, sec: s, score: scoreSection(s, title, tokens)})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].idx < ranked[j].idx
	})

	var out []markdownSection
	for _, item := range ranked {
		if item.score <= 0 {
			break
		}
		out = append(out, item.sec)
		if len(out) >= maxPassages {
			return out
		}
	}

	if len(out) == 0 && (alwaysIncludeLead || isBroadFocusIntent(question)) {
		limit := maxPassages
		if limit > len(sections) {
			limit = len(sections)
		}
		return sections[:limit]
	}
	return out
}

// loadSingleDocumentPassages 在用户未传入实时草稿但指定了 DocumentID 时，在租户与空间读权限校验下直接读取该文档内容切片。
func (c *ChatService) loadSingleDocumentPassages(ctx context.Context, pc *domain.PrincipalContext, docID uuid.UUID, question string) ([]ChatCitation, *uuid.UUID) {
	var spaceID uuid.UUID
	var title, slug, md, lifecycle string
	var deletedAt *time.Time
	err := c.ragSvc.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT space_id, title, slug, content_markdown, lifecycle_status, deleted_at
			FROM documents WHERE id = $1
		`, docID).Scan(&spaceID, &title, &slug, &md, &lifecycle, &deletedAt)
	})
	if err != nil || lifecycle != "active" || deletedAt != nil {
		return nil, nil
	}
	if c.ragSvc.authSvc != nil {
		if readable, err := c.ragSvc.authSvc.ReadableSpaceIDs(ctx, pc, []uuid.UUID{spaceID}); err != nil || len(readable) == 0 {
			return nil, nil
		}
	}
	passages := selectFocusPassages(title, md, question, 2, isBroadFocusIntent(question))
	out := make([]ChatCitation, 0, len(passages))
	for _, p := range passages {
		spCopy := spaceID
		out = append(out, ChatCitation{
			DocumentID:  docID,
			SpaceID:     &spCopy,
			Slug:        slug,
			Title:       title,
			HeadingPath: p.heading,
			Snippet:     truncateRunes(p.text, 460),
			Score:       1.0,
			Tier:        "current",
			TierLabel:   "当前内容",
		})
	}
	return out, &spaceID
}

// resolveTieredCitations 执行工作台三级级联检索：
// 1. 眼前焦点（划选文字 + 当前打开的实时文档/多端协作输出/单篇文档）
// 2. 同空间关联文档（当前 space_id 下的其他可读文档）
// 3. 跨空间可读全库（当前账号 ACL 允许读取的其他空间文档）
func (c *ChatService) resolveTieredCitations(
	ctx context.Context,
	pc *domain.PrincipalContext,
	scopeMode string,
	scopeID *uuid.UUID,
	question string,
	askCtx *AskContext,
) ([]ChatCitation, string, int, error) {
	t0 := time.Now()
	var citations []ChatCitation
	seenDocSnippets := make(map[string]struct{})
	var focusDocID *uuid.UUID
	var focusSpaceID *uuid.UUID

	if askCtx != nil {
		focusDocID = askCtx.DocumentID
		focusSpaceID = askCtx.SpaceID
	}
	if scopeMode == "document" && scopeID != nil && focusDocID == nil {
		focusDocID = scopeID
	}
	if scopeMode == "space" && scopeID != nil && focusSpaceID == nil {
		focusSpaceID = scopeID
	}

	appendUnique := func(cit ChatCitation) {
		if len(citations) >= maxTieredCitations {
			return
		}
		key := cit.DocumentID.String() + "::" + cit.HeadingPath + "::" + truncateRunes(cit.Snippet, 80)
		if _, dup := seenDocSnippets[key]; dup {
			return
		}
		seenDocSnippets[key] = struct{}{}
		cit.Index = len(citations) + 1
		citations = append(citations, cit)
	}

	// 第 0a 层：用户鼠标划选文本（最高优先级）
	if askCtx != nil && strings.TrimSpace(askCtx.SelectionText) != "" {
		docUUID := uuid.Nil
		if focusDocID != nil {
			docUUID = *focusDocID
		}
		title := strings.TrimSpace(askCtx.FocusTitle)
		if title == "" {
			title = "当前页面划选内容"
		}
		appendUnique(ChatCitation{
			DocumentID:  docUUID,
			SpaceID:     focusSpaceID,
			Title:       title,
			HeadingPath: "划选片段",
			Snippet:     truncateRunes(askCtx.SelectionText, maxSelectionRunes),
			Score:       1.2,
			Tier:        "selection",
			TierLabel:   "划选片段",
		})
	}

	// 第 0b 层：当前打开页面的实时内容或指定单篇文档
	if askCtx != nil && strings.TrimSpace(askCtx.FocusContent) != "" {
		docUUID := uuid.Nil
		if focusDocID != nil {
			docUUID = *focusDocID
		}
		title := strings.TrimSpace(askCtx.FocusTitle)
		if title == "" {
			title = "当前浏览内容"
		}
		for _, p := range selectFocusPassages(title, askCtx.FocusContent, question, 2, isBroadFocusIntent(question)) {
			appendUnique(ChatCitation{
				DocumentID:  docUUID,
				SpaceID:     focusSpaceID,
				Title:       title,
				HeadingPath: p.heading,
				Snippet:     truncateRunes(p.text, 460),
				Score:       1.0,
				Tier:        "current",
				TierLabel:   "当前内容",
			})
		}
	} else if focusDocID != nil {
		docCits, inferredSpace := c.loadSingleDocumentPassages(ctx, pc, *focusDocID, question)
		if focusSpaceID == nil && inferredSpace != nil {
			focusSpaceID = inferredSpace
		}
		for _, dc := range docCits {
			appendUnique(dc)
		}
	}

	focusOnly := (askCtx != nil && askCtx.FocusOnly) || scopeMode == "document"
	strategyUsed := "focus_only"

	// 第 1 层：同空间关联内容
	if !focusOnly && focusSpaceID != nil && len(citations) < maxTieredCitations {
		spaceRes, err := c.ragSvc.Search(ctx, pc, SearchRequest{
			Query:    question,
			SpaceIDs: []uuid.UUID{*focusSpaceID},
			TopK:     5,
		})
		if err != nil {
			return nil, "", 0, err
		}
		strategyUsed = string(spaceRes.StrategyUsed)
		tierLabel := "同空间"
		if askCtx != nil && strings.TrimSpace(askCtx.SpaceName) != "" {
			tierLabel = "同空间 · " + strings.TrimSpace(askCtx.SpaceName)
		}
		for _, h := range spaceRes.Hits {
			if focusDocID != nil && h.DocumentID == *focusDocID && len(citations) > 0 {
				continue
			}
			spCopy := h.SpaceID
			appendUnique(ChatCitation{
				DocumentID:  h.DocumentID,
				SpaceID:     &spCopy,
				Title:       h.Title,
				HeadingPath: h.ASTPath,
				Snippet:     h.Snippet,
				Score:       h.Score,
				Tier:        "space",
				TierLabel:   tierLabel,
			})
		}
	}

	// 第 2 层：跨空间全局可读知识库
	if !focusOnly && scopeMode != "space" && len(citations) < maxTieredCitations {
		globalRes, err := c.ragSvc.Search(ctx, pc, SearchRequest{
			Query: question,
			TopK:  6,
		})
		if err != nil {
			return nil, "", 0, err
		}
		strategyUsed = string(globalRes.StrategyUsed)
		for _, h := range globalRes.Hits {
			if focusDocID != nil && h.DocumentID == *focusDocID {
				continue
			}
			if focusSpaceID != nil && h.SpaceID == *focusSpaceID {
				continue
			}
			spCopy := h.SpaceID
			tier := "global"
			label := "跨空间"
			if focusSpaceID == nil && focusDocID == nil && (askCtx == nil || strings.TrimSpace(askCtx.FocusContent) == "") {
				label = "知识库"
			}
			appendUnique(ChatCitation{
				DocumentID:  h.DocumentID,
				SpaceID:     &spCopy,
				Title:       h.Title,
				HeadingPath: h.ASTPath,
				Snippet:     h.Snippet,
				Score:       h.Score,
				Tier:        tier,
				TierLabel:   label,
			})
		}
	}

	return citations, strategyUsed, int(time.Since(t0).Milliseconds()), nil
}

func formatTieredContextBlock(citations []ChatCitation) string {
	var sb strings.Builder
	for _, c := range citations {
		tag := c.TierLabel
		if tag == "" {
			tag = "知识库"
		}
		head := c.Title
		if c.HeadingPath != "" && c.HeadingPath != c.Title {
			head = fmt.Sprintf("%s / %s", c.Title, c.HeadingPath)
		}
		sb.WriteString(fmt.Sprintf("[%d] 【%s】%s: %s\n", c.Index, tag, head, c.Snippet))
	}
	return sb.String()
}

func buildTieredExtractiveAnswer(question string, citations []ChatCitation, focusOnly bool) string {
	if len(citations) == 0 {
		if focusOnly {
			return "在当前页面内容中未找到与该问题直接匹配的段落。你可以关闭「仅限当前页」以扩展检索关联知识库。"
		}
		return "未在当前可用范围内找到与该问题直接相关的依据。"
	}

	var currentGroup []ChatCitation
	var extendedGroup []ChatCitation
	for _, c := range citations {
		if c.Tier == "selection" || c.Tier == "current" {
			currentGroup = append(currentGroup, c)
		} else {
			extendedGroup = append(extendedGroup, c)
		}
	}

	var sb strings.Builder
	if len(currentGroup) > 0 {
		sb.WriteString("**基于当前内容的直接依据：**\n\n")
		for _, c := range currentGroup {
			sb.WriteString(fmt.Sprintf("- **%s** [%d]：%s\n", c.Title, c.Index, c.Snippet))
		}
	}
	if len(extendedGroup) > 0 {
		if sb.Len() > 0 {
			sb.WriteString("\n**关联知识补充：**\n\n")
		} else {
			sb.WriteString(fmt.Sprintf("当前焦点未直接包含「%s」，已从关联范围检索到以下依据：\n\n", question))
		}
		for _, c := range extendedGroup {
			badge := c.TierLabel
			if badge != "" {
				sb.WriteString(fmt.Sprintf("- *(%s)* **%s** [%d]：%s\n", badge, c.Title, c.Index, c.Snippet))
			} else {
				sb.WriteString(fmt.Sprintf("- **%s** [%d]：%s\n", c.Title, c.Index, c.Snippet))
			}
		}
	}
	return strings.TrimSpace(sb.String())
}

// AskWithContext 在已鉴权的工作台会话中执行带实时焦点优先级的三级级联检索问答。
func (c *ChatService) AskWithContext(ctx context.Context, pc *domain.PrincipalContext, sessionID uuid.UUID, question string, askCtx *AskContext) (*ChatMessage, error) {
	if strings.TrimSpace(question) == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "question required", nil)
	}
	var scopeMode string
	var scopeID *uuid.UUID
	var ownerID uuid.UUID
	err := c.ragSvc.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT owner_principal_id, scope_mode, scope_id FROM chat_sessions WHERE id = $1
		`, sessionID).Scan(&ownerID, &scopeMode, &scopeID)
	})
	if err != nil {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "chat session not found", nil)
	}
	if ownerID != pc.ActorID {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "cannot access another principal's chat session", nil)
	}

	citations, strategy, latencyMs, err := c.resolveTieredCitations(ctx, pc, scopeMode, scopeID, question, askCtx)
	if err != nil {
		return nil, err
	}

	topScore := float32(0)
	if len(citations) > 0 {
		topScore = float32(citations[0].Score)
	}
	_ = c.ragSvc.LogQuery(ctx, pc, question, strategy, len(citations), topScore, latencyMs, len(citations) == 0)

	focusOnly := (askCtx != nil && askCtx.FocusOnly) || scopeMode == "document"
	var answer string
	if len(citations) == 0 {
		answer = buildTieredExtractiveAnswer(question, nil, focusOnly)
	} else if c.llmBaseURL != "" && c.llmAPIKey != "" {
		answer, err = c.callTieredLLM(ctx, question, formatTieredContextBlock(citations))
		if err != nil {
			answer = buildTieredExtractiveAnswer(question, citations, focusOnly)
		}
	} else {
		answer = buildTieredExtractiveAnswer(question, citations, focusOnly)
	}

	citBytes, _ := marshalCitations(citations)
	asstMsg := &ChatMessage{
		SessionID: sessionID,
		Role:      "assistant",
		Content:   answer,
		Citations: citations,
	}
	err = c.ragSvc.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO chat_messages (tenant_id, session_id, role, content, citations)
			VALUES ($1, $2, 'user', $3, '[]'::jsonb)
		`, pc.TenantID, sessionID, question); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO chat_messages (tenant_id, session_id, role, content, citations)
			VALUES ($1, $2, 'assistant', $3, $4)
			RETURNING id, created_at
		`, pc.TenantID, sessionID, answer, citBytes).Scan(&asstMsg.ID, &asstMsg.CreatedAt); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE chat_sessions SET updated_at = NOW() WHERE id = $1`, sessionID)
		return err
	})
	return asstMsg, err
}

// AskStreamWithContext 通过 SSE 流式返回带层级标识的引用证据与回答片段。
func (c *ChatService) AskStreamWithContext(
	ctx context.Context,
	pc *domain.PrincipalContext,
	sessionID uuid.UUID,
	question string,
	askCtx *AskContext,
	onCitations func([]ChatCitation),
	onDelta func(string),
) (*ChatMessage, error) {
	if strings.TrimSpace(question) == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "question required", nil)
	}
	var scopeMode string
	var scopeID *uuid.UUID
	var ownerID uuid.UUID
	err := c.ragSvc.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT owner_principal_id, scope_mode, scope_id FROM chat_sessions WHERE id = $1`, sessionID).Scan(&ownerID, &scopeMode, &scopeID)
	})
	if err != nil {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "chat session not found", nil)
	}
	if ownerID != pc.ActorID {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "cannot access another principal's chat session", nil)
	}

	citations, strategy, latencyMs, err := c.resolveTieredCitations(ctx, pc, scopeMode, scopeID, question, askCtx)
	if err != nil {
		return nil, err
	}
	topScore := float32(0)
	if len(citations) > 0 {
		topScore = float32(citations[0].Score)
	}
	_ = c.ragSvc.LogQuery(ctx, pc, question, strategy, len(citations), topScore, latencyMs, len(citations) == 0)

	if onCitations != nil {
		onCitations(citations)
	}

	focusOnly := (askCtx != nil && askCtx.FocusOnly) || scopeMode == "document"
	var fullAnswer strings.Builder
	if len(citations) == 0 {
		msg := buildTieredExtractiveAnswer(question, nil, focusOnly)
		fullAnswer.WriteString(msg)
		if onDelta != nil {
			onDelta(msg)
		}
	} else if c.llmBaseURL != "" && c.llmAPIKey != "" {
		if err := c.streamTieredLLM(ctx, question, formatTieredContextBlock(citations), func(delta string) {
			fullAnswer.WriteString(delta)
			if onDelta != nil {
				onDelta(delta)
			}
		}); err != nil {
			fallback := buildTieredExtractiveAnswer(question, citations, focusOnly)
			fullAnswer.WriteString(fallback)
			if onDelta != nil {
				onDelta(fallback)
			}
		}
	} else {
		answer := buildTieredExtractiveAnswer(question, citations, focusOnly)
		for _, line := range strings.SplitAfter(answer, "\n") {
			if line == "" {
				continue
			}
			fullAnswer.WriteString(line)
			if onDelta != nil {
				onDelta(line)
			}
		}
	}

	citBytes, _ := marshalCitations(citations)
	asstMsg := &ChatMessage{SessionID: sessionID, Role: "assistant", Content: fullAnswer.String(), Citations: citations}
	err = c.ragSvc.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO chat_messages (tenant_id, session_id, role, content, citations) VALUES ($1, $2, 'user', $3, '[]'::jsonb)`, pc.TenantID, sessionID, question); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO chat_messages (tenant_id, session_id, role, content, citations) VALUES ($1, $2, 'assistant', $3, $4) RETURNING id, created_at`, pc.TenantID, sessionID, asstMsg.Content, citBytes).Scan(&asstMsg.ID, &asstMsg.CreatedAt); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE chat_sessions SET updated_at = NOW() WHERE id = $1`, sessionID)
		return err
	})
	return asstMsg, err
}

const tieredSystemPrompt = "你是星屿 XINGYU 随身知识助手。证据按优先级从高到低排列，带有【划选片段】、【当前内容】、【同空间】、【同博主公开文章】或【跨空间】标记。请优先依据【划选片段】与【当前内容】直接回答用户关于眼前内容的问题；当需要背景补充或当前内容未涵盖时，再结合关联证据补充说明。严格基于给定证据作答，使用 [1]、[2] 标注出处，不得编造证据之外的事实。"

func (c *ChatService) callTieredLLM(ctx context.Context, question, contextBlock string) (string, error) {
	return c.callLLMWithSystem(ctx, tieredSystemPrompt, question, contextBlock)
}

func (c *ChatService) streamTieredLLM(ctx context.Context, question, contextBlock string, onDelta func(string)) error {
	return c.streamLLMWithSystem(ctx, tieredSystemPrompt, question, contextBlock, onDelta)
}

// AnswerPublicSite 在公开博客场景下执行严格隔离的二级检索问答：
// 第一优先级：用户划选片段 + 当前正在阅读的博文 (focusSlug)
// 第二优先级：该博主 (siteHandle) 已发布的其他公开文章
// 绝不读取任何工作台私密草稿或其他博主的文章。
func (c *ChatService) AnswerPublicSite(
	ctx context.Context,
	siteHandle string,
	docs []PublicAskDoc,
	question string,
	focusSlug string,
	focusTitle string,
	focusContent string,
	selectionText string,
	focusOnly bool,
) (*PublicAskResponse, error) {
	q := strings.TrimSpace(question)
	if q == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "question required", nil)
	}

	var citations []ChatCitation
	appendCit := func(cit ChatCitation) {
		if len(citations) >= maxTieredCitations {
			return
		}
		cit.Index = len(citations) + 1
		citations = append(citations, cit)
	}

	var currentDoc *PublicAskDoc
	for i := range docs {
		if focusSlug != "" && docs[i].Slug == focusSlug {
			currentDoc = &docs[i]
			break
		}
	}

	// 1. 划选片段（仅当 focusSlug 命中已发布公开文章时才接受，避免匿名请求凭空注入引用文本）
	if currentDoc != nil && strings.TrimSpace(selectionText) != "" {
		title := currentDoc.Title
		slug := currentDoc.Slug
		docID := currentDoc.DocumentID
		appendCit(ChatCitation{
			DocumentID:  docID,
			Slug:        slug,
			Title:       title,
			HeadingPath: "划选片段",
			Snippet:     truncateRunes(selectionText, maxSelectionRunes),
			Score:       1.2,
			Tier:        "selection",
			TierLabel:   "划选片段",
		})
	}

	// 2. 当前正在阅读的这篇公开博文
	activeTitle := strings.TrimSpace(focusTitle)
	activeBody := strings.TrimSpace(focusContent)
	activeDocID := uuid.Nil
	if currentDoc != nil {
		if activeTitle == "" {
			activeTitle = currentDoc.Title
		}
		if activeBody == "" {
			activeBody = strings.TrimSpace(currentDoc.Markdown)
			if activeBody == "" {
				activeBody = currentDoc.Summary
			}
		}
		activeDocID = currentDoc.DocumentID
	}
	if activeBody != "" {
		for _, p := range selectFocusPassages(activeTitle, activeBody, q, 2, isBroadFocusIntent(q)) {
			appendCit(ChatCitation{
				DocumentID:  activeDocID,
				Slug:        focusSlug,
				Title:       activeTitle,
				HeadingPath: p.heading,
				Snippet:     truncateRunes(p.text, 460),
				Score:       1.0,
				Tier:        "current",
				TierLabel:   "当前博文",
			})
		}
	}

	// 3. 同博主已发布的其他公开文章（严格限于传入的当前站点公开列表）
	if !focusOnly && len(citations) < maxTieredCitations {
		tokens := extractQueryTokens(q)
		type candidateHit struct {
			doc   PublicAskDoc
			sec   markdownSection
			score float64
		}
		var hits []candidateHit
		broad := isBroadFocusIntent(q) && focusSlug == ""
		for _, d := range docs {
			if focusSlug != "" && d.Slug == focusSlug {
				continue
			}
			body := strings.TrimSpace(d.Markdown)
			if body == "" {
				body = d.Summary
			}
			secs := splitMarkdownSections(d.Title, d.Summary+"\n\n"+body)
			if len(secs) == 0 {
				continue
			}
			best := secs[0]
			bestScore := scoreSection(best, d.Title, tokens)
			for _, s := range secs[1:] {
				if sc := scoreSection(s, d.Title, tokens); sc > bestScore {
					best = s
					bestScore = sc
				}
			}
			if bestScore > 0 || broad {
				hits = append(hits, candidateHit{doc: d, sec: best, score: bestScore})
			}
		}
		sort.SliceStable(hits, func(i, j int) bool {
			return hits[i].score > hits[j].score
		})
		for _, h := range hits {
			if len(citations) >= maxTieredCitations {
				break
			}
			tier := "blog"
			label := "同博主公开文章"
			if focusSlug == "" && activeBody == "" {
				label = "本站公开文章"
			}
			appendCit(ChatCitation{
				DocumentID:  h.doc.DocumentID,
				Slug:        h.doc.Slug,
				Title:       h.doc.Title,
				HeadingPath: h.sec.heading,
				Snippet:     truncateRunes(h.sec.text, 460),
				Score:       h.score,
				Tier:        tier,
				TierLabel:   label,
			})
		}
	}

	var answer string
	if len(citations) == 0 {
		if focusOnly {
			answer = "在当前文章中未找到直接匹配的段落，可关闭「仅限当前页」检索该博主的其他公开文章。"
		} else {
			answer = fmt.Sprintf("在 @%s 已公开发布的文章中暂未检索到与该问题直接匹配的内容。", siteHandle)
		}
	} else if c != nil && c.llmBaseURL != "" && c.llmAPIKey != "" {
		if llmAns, err := c.callTieredLLM(ctx, q, formatTieredContextBlock(citations)); err == nil && strings.TrimSpace(llmAns) != "" {
			answer = llmAns
		} else {
			answer = buildTieredExtractiveAnswer(q, citations, focusOnly)
		}
	} else {
		answer = buildTieredExtractiveAnswer(q, citations, focusOnly)
	}

	return &PublicAskResponse{
		Answer:    answer,
		Citations: citations,
	}, nil
}

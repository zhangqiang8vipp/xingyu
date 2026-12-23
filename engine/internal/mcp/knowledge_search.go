package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/rag"
)

const (
	defaultSearchTopK      = 5
	maxSearchTopK          = 20
	maxChunkMergeGapLines  = 2 // merge same-doc hits whose line ranges are within this gap
	defaultPreviewChars    = 80
	maxPreviewChars        = 200
	defaultMaxSnippetChars = 1200
	minSnippetChars        = 200
	maxSnippetChars        = 4000
	// Auto mode gives the top hit a little more room: merged adjacent chunks can exceed the
	// per-chunk 1200-char cap, and truncating the answer-ready top1 would force a second read.
	defaultAutoTop1SnippetChars = 2000
	defaultSearchDetail         = "auto"
)

type knowledgeSearchInput struct {
	Query           string   `json:"query"`
	SpaceID         spaceRef `json:"space_id"` // accepts a single space reference or an array
	Tier            string   `json:"tier"`
	TopK            *int     `json:"top_k"`
	Detail          string   `json:"detail"` // auto (default) | brief | compact | full
	MaxSnippetChars *int     `json:"max_snippet_chars"`
	MinScoreRatio   float64  `json:"min_score_ratio"`
	PrivateKey      string   `json:"private_key"`
}

// spaceRef accepts either a JSON string or an array of strings for space_id.
type spaceRef struct {
	Refs []string
}

func (s *spaceRef) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		s.Refs = nil
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var one string
		if err := json.Unmarshal(data, &one); err != nil {
			return err
		}
		if v := strings.TrimSpace(one); v != "" {
			s.Refs = []string{v}
		}
		return nil
	}
	var many []string
	if err := json.Unmarshal(data, &many); err != nil {
		return fmt.Errorf("space_id must be a string or an array of strings")
	}
	for _, m := range many {
		if v := strings.TrimSpace(m); v != "" {
			s.Refs = append(s.Refs, v)
		}
	}
	return nil
}

// resolveSearchDetail normalizes the progressive-disclosure level:
//   - "auto" (default): top1 is compact (answer-ready), remaining hits are brief directory rows
//   - "brief": directory layer only (title, ast_path, lines, ~80-char preview)
//   - "compact": citation-ready fields incl. full chunk snippet for every hit
//   - "full": everything incl. score/space_id/block_id/source/timings
//
// An explicit unknown value is rejected with 400 instead of silently degrading to "auto".
func resolveSearchDetail(in knowledgeSearchInput) (string, error) {
	switch v := strings.ToLower(strings.TrimSpace(in.Detail)); v {
	case "", "auto":
		return defaultSearchDetail, nil
	case "brief", "compact", "full":
		return v, nil
	default:
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "detail must be one of auto, brief, compact, full", nil)
	}
}

// handleKnowledgeSearch is the token-frugal MCP wrapper around the hybrid RAG search:
//   - space_id scopes the search to one or more spaces (uuid, slug or name; string or array)
//   - default top_k is 5 (not 10) to keep payloads small
//   - adjacent / overlapping hits in the same document are merged and fully-contained hits dropped
//   - optional relative score cutoff (min_score_ratio) trims low-relevance tail hits
//   - default detail=auto: top1 full chunk (answer-ready), remaining hits brief directory rows
func (s *Server) handleKnowledgeSearch(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	var in knowledgeSearchInput
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid knowledge_search arguments", nil)
	}
	if strings.TrimSpace(in.Query) == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "query is required", nil)
	}
	topK, err := parseMCPBound("top_k", in.TopK, defaultSearchTopK, maxSearchTopK)
	if err != nil {
		return nil, err
	}
	snippetChars, err := parseMCPRange("max_snippet_chars", in.MaxSnippetChars, defaultMaxSnippetChars, minSnippetChars, maxSnippetChars)
	if err != nil {
		return nil, err
	}
	detail, err := resolveSearchDetail(in)
	if err != nil {
		return nil, err
	}
	if s.ragSvc == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrBadRequest, "search service unavailable", nil)
	}
	searchStart := time.Now()

	spaceIDs, err := s.resolveSearchSpaceIDs(ctx, pc, in.SpaceID.Refs)
	if err != nil {
		return nil, err
	}

	// E2EE: resolve private key (param > header/flag > env > studio RAM lease) so unlocked
	// blinded E2EE hits are included alongside plaintext hits.
	privHex, _ := s.ResolveMCPPrivateKey(ctx, pc, in.PrivateKey)

	res, err := s.ragSvc.Search(ctx, pc, rag.SearchRequest{
		Query:          in.Query,
		SpaceIDs:       spaceIDs,
		Tier:           in.Tier,
		TopK:           topK,
		E2EEPrivateKey: privHex,
	})
	if err != nil {
		return nil, err
	}
	topScore := float32(0)
	if len(res.Hits) > 0 {
		topScore = float32(res.Hits[0].Score)
	}
	s.logSearchQueryAsync(pc, in.Query, string(res.StrategyUsed), len(res.Hits), topScore, int(time.Since(searchStart).Milliseconds()), in.PrivateKey == "")

	hits := mergeAdjacentHits(res.Hits)
	hits = filterHitsByScoreRatio(hits, in.MinScoreRatio)

	previewChars := defaultPreviewChars
	items := make([]map[string]any, 0, len(hits))
	anyTruncated := false
	top1SnippetChars := snippetChars
	if detail == "auto" && in.MaxSnippetChars == nil && top1SnippetChars < defaultAutoTop1SnippetChars {
		top1SnippetChars = defaultAutoTop1SnippetChars
	}
	for i, h := range hits {
		var item map[string]any
		switch detail {
		case "brief":
			item = projectSearchHitBrief(h, previewChars)
		case "auto":
			if i == 0 {
				item = projectSearchHitCapped(h, true, top1SnippetChars)
			} else {
				item = projectSearchHitBrief(h, previewChars)
			}
		case "full":
			item = projectSearchHitCapped(h, false, snippetChars)
		default:
			item = projectSearchHitCapped(h, true, snippetChars)
		}
		if v, ok := item["snippet_truncated"].(bool); ok && v {
			anyTruncated = true
		}
		items = append(items, item)
	}

	// total/detail/hint echo request metadata or tool-description guidance; omit them by default to
	// keep every payload lean. Only truncation (an actionable anomaly) adds a hint.
	out := map[string]any{"hits": items, "elapsed_ms": time.Since(searchStart).Milliseconds()}
	if anyTruncated {
		out["hint"] = "Truncated: raise max_snippet_chars (200..4000) or document_get(mode='hit', before=0, after=0)."
	}
	if len(res.AutoScopedSpaces) > 0 {
		ids := make([]string, 0, len(res.AutoScopedSpaces))
		for _, id := range res.AutoScopedSpaces {
			ids = append(ids, id.String())
		}
		out["auto_scoped_space_ids"] = ids
	}
	// Diagnostics (strategy/timings) are only paid for when explicitly requested; normal
	// agent search payloads stay lean.
	if detail == "full" {
		out["strategy_used"] = res.StrategyUsed
		out["total_ms"] = res.TotalMS
		if res.CacheHit {
			out["cache_hit"] = true
		}
		out["timings"] = map[string]any{
			"embed_ms":  res.EmbedMS,
			"bm25_ms":   res.BM25MS,
			"vec_ms":    res.VecMS,
			"rerank_ms": res.RerankMS,
		}
	}
	return out, nil
}

// logSearchQueryAsync records MCP knowledge_search traffic in rag_query_logs for real-query
// evaluation and miss analysis. E2EE-key searches are skipped so key-bearing queries are never
// persisted. Logging is best-effort and off the response path.
func (s *Server) logSearchQueryAsync(pc *domain.PrincipalContext, query, strategy string, hitCount int, topScore float32, latencyMs int, allow bool) {
	if !allow || s.appPool == nil || s.ragSvc == nil || pc == nil || strings.TrimSpace(query) == "" {
		return
	}
	q := []rune(query)
	if len(q) > 500 {
		query = string(q[:500])
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.ragSvc.LogQuery(ctx, pc, query, strategy, hitCount, topScore, latencyMs, hitCount == 0)
	}()
}

// resolveSearchSpaceIDs turns space_id references (uuid, slug or name) into UUIDs.
// When empty it returns nil, meaning "search every readable space".
func (s *Server) resolveSearchSpaceIDs(ctx context.Context, pc *domain.PrincipalContext, refs []string) ([]uuid.UUID, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	seen := make(map[uuid.UUID]bool, len(refs))
	out := make([]uuid.UUID, 0, len(refs))
	for _, ref := range refs {
		if id, err := uuid.Parse(ref); err == nil {
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
			continue
		}
		sp, err := s.resolveSpaceByAnyID(ctx, pc, ref)
		if err != nil {
			return nil, err
		}
		if !seen[sp.ID] {
			seen[sp.ID] = true
			out = append(out, sp.ID)
		}
	}
	return out, nil
}

// mergeAdjacentHits collapses same-document hits that are contiguous or within a small line gap.
// Fully-contained hits are dropped. A hit whose StartLine precedes the current hit is never merged
// backwards (that would append earlier text after later text and corrupt line anchors).
//
// Snippet completeness is explicit: contiguous complete chunks stay snippet_complete=true; if a
// gap is skipped or either side was already truncated, the merged snippet is marked incomplete so
// callers never cite a partial chunk as if it were whole.
func mergeAdjacentHits(hits []rag.SearchHit) []rag.SearchHit {
	if len(hits) <= 1 {
		return hits
	}
	used := make([]bool, len(hits))
	out := make([]rag.SearchHit, 0, len(hits))
	for i := range hits {
		if used[i] {
			continue
		}
		cur := hits[i]
		used[i] = true
		for j := i + 1; j < len(hits); j++ {
			if used[j] {
				continue
			}
			h := hits[j]
			if h.DocumentID != cur.DocumentID {
				continue
			}
			if h.StartLine < cur.StartLine {
				// Out-of-order preceding range: keep it as its own hit instead of appending it.
				continue
			}
			if h.EndLine <= cur.EndLine {
				// Entirely inside the already-kept range: duplicate coverage, drop it.
				used[j] = true
				continue
			}
			if h.StartLine <= cur.EndLine {
				// Overlaps but extends past cur.EndLine: merging would duplicate overlap text.
				continue
			}
			if h.StartLine > cur.EndLine+maxChunkMergeGapLines {
				continue
			}
			gap := h.StartLine - cur.EndLine - 1
			cur.Snippet = strings.TrimRight(cur.Snippet, "\n") + "\n" + strings.TrimLeft(h.Snippet, "\n")
			cur.EndLine = h.EndLine
			if gap == 0 {
				cur.SnippetComplete = cur.SnippetComplete && h.SnippetComplete
			} else {
				cur.SnippetComplete = false
			}
			if h.Score > cur.Score {
				cur.Score = h.Score
			}
			used[j] = true
		}
		out = append(out, cur)
	}
	return out
}

// filterHitsByScoreRatio drops tail hits whose score is below ratio * topScore.
// ratio <= 0 or ratio >= 1 disables the filter.
func filterHitsByScoreRatio(hits []rag.SearchHit, ratio float64) []rag.SearchHit {
	if len(hits) <= 1 || ratio <= 0 || ratio >= 1 {
		return hits
	}
	top := 0.0
	for _, h := range hits {
		if h.Score > top {
			top = h.Score
		}
	}
	if top <= 0 {
		return hits
	}
	minScore := top * ratio
	out := make([]rag.SearchHit, 0, len(hits))
	for _, h := range hits {
		if h.Score >= minScore {
			out = append(out, h)
		}
	}
	return out
}

// projectSearchHit shapes a hit for MCP output using the default snippet cap.
func projectSearchHit(h rag.SearchHit, compact bool) map[string]any {
	return projectSearchHitCapped(h, compact, defaultMaxSnippetChars)
}

// projectSearchHitCapped shapes a hit and bounds the snippet to maxSnippetChars runes. When the
// snippet is cut, snippet_complete is forced to false and snippet_truncated=true is emitted so
// callers do not cite a partial chunk as complete.
func projectSearchHitCapped(h rag.SearchHit, compact bool, maxSnippetChars int) map[string]any {
	snippet := h.Snippet
	complete := h.SnippetComplete
	truncated := false
	if maxSnippetChars > 0 {
		snippet, truncated = limitRunes(snippet, maxSnippetChars, maxSnippetChars)
		if truncated {
			complete = false
		}
	}
	item := map[string]any{
		"chunk_id":         h.ChunkID.String(),
		"document_id":      h.DocumentID.String(),
		"space_id":         h.SpaceID.String(),
		"title":            h.Title,
		"ast_path":         stripDocTitleFromASTPath(h.Title, h.ASTPath),
		"lines":            fmt.Sprintf("%d-%d", h.StartLine, h.EndLine),
		"snippet":          snippet,
		"snippet_complete": complete,
	}
	if truncated {
		item["snippet_truncated"] = true
	}
	if compact {
		return item
	}
	item["block_id"] = h.BlockID
	item["score"] = h.Score
	item["source"] = h.Source
	return item
}

// projectSearchHitBrief is the directory-level (Skill L1) projection: enough metadata to pick
// a candidate (title, heading path, line anchor, short preview) without the body text.
func projectSearchHitBrief(h rag.SearchHit, previewChars int) map[string]any {
	preview := briefPreviewText(h.Snippet)
	r := []rune(preview)
	if len(r) > previewChars {
		preview = string(r[:previewChars]) + "…"
	}
	return map[string]any{
		"chunk_id":    h.ChunkID.String(),
		"document_id": h.DocumentID.String(),
		"space_id":    h.SpaceID.String(),
		"title":       h.Title,
		"ast_path":    stripDocTitleFromASTPath(h.Title, h.ASTPath),
		"lines":       fmt.Sprintf("%d-%d", h.StartLine, h.EndLine),
		"preview":     preview,
	}
}

// briefPreviewText drops a leading Markdown heading line (its heading is already in ast_path)
// so the short preview shows body content instead of repeating the section title.
func briefPreviewText(snippet string) string {
	lines := strings.Split(strings.TrimSpace(snippet), "\n")
	for len(lines) > 0 {
		line := strings.TrimSpace(lines[0])
		if line == "" || strings.HasPrefix(line, "#") {
			lines = lines[1:]
			continue
		}
		break
	}
	if len(lines) == 0 {
		return collapseWhitespace(snippet)
	}
	return collapseWhitespace(strings.Join(lines, " "))
}

// stripDocTitleFromASTPath removes the leading document-root segment from ast_path because the
// separate "title" field already carries it. The root segment may differ slightly from the title
// (e.g. a shortened title without "综合"), so equality or a long shared prefix is accepted.
func stripDocTitleFromASTPath(title, astPath string) string {
	astPath = strings.TrimSpace(astPath)
	parts := strings.Split(astPath, " > ")
	if len(parts) < 2 {
		return astPath
	}
	if !sameDocRoot(title, parts[0]) {
		return astPath
	}
	return strings.TrimSpace(strings.Join(parts[1:], " > "))
}

func sameDocRoot(title, root string) bool {
	a, b := normalizeRoot(title), normalizeRoot(root)
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	ra, rb := []rune(a), []rune(b)
	n := len(ra)
	if len(rb) < n {
		n = len(rb)
	}
	if n < 8 {
		return false
	}
	prefix := 0
	for prefix < n && ra[prefix] == rb[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < n-prefix && ra[len(ra)-1-suffix] == rb[len(rb)-1-suffix] {
		suffix++
	}
	// Titles are sometimes shortened in the middle (e.g. "视频安防平台..." vs
	// "视频安防综合治理平台..."), so accept prefix + suffix coverage rather than prefix alone.
	return prefix+suffix >= 8 && (prefix+suffix)*100 >= n*60
}

func normalizeRoot(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func collapseWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

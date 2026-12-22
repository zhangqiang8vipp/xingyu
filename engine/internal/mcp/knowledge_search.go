package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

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
)

type knowledgeSearchInput struct {
	Query           string   `json:"query"`
	SpaceID         string   `json:"space_id"`
	SpaceIDs        []string `json:"space_ids"`
	Tier            string   `json:"tier"`
	TopK            int      `json:"top_k"`
	Compact         *bool    `json:"compact"`
	Detail          string   `json:"detail"` // brief | compact | full (progressive disclosure levels)
	PreviewChars    int      `json:"preview_chars"`
	MaxSnippetChars int      `json:"max_snippet_chars"`
	MinScoreRatio   float64  `json:"min_score_ratio"`
	PrivateKey      string   `json:"private_key"`
}

// resolveSearchDetail normalizes the progressive-disclosure level:
//   - "brief": directory layer only (title, ast_path, lines, ~80-char preview) — Skill L1 metadata
//   - "compact" (default): citation-ready fields incl. full chunk snippet — Skill L2 body
//   - "auto": top1 is compact (answer-ready), remaining hits are brief (directory rows)
//   - "full": everything incl. score/space_id/block_id/source
func resolveSearchDetail(in knowledgeSearchInput) string {
	switch strings.ToLower(strings.TrimSpace(in.Detail)) {
	case "brief":
		return "brief"
	case "auto":
		return "auto"
	case "full":
		return "full"
	case "compact":
		return "compact"
	}
	if in.Compact != nil && !*in.Compact {
		return "full"
	}
	return "compact"
}

// handleKnowledgeSearch is the token-frugal MCP wrapper around the hybrid RAG search:
//   - space_id / space_ids scope the search to specific spaces (uuid, slug or name)
//   - default top_k is 5 (not 10) to keep payloads small
//   - adjacent / overlapping hits in the same document are merged and fully-contained hits dropped
//   - optional relative score cutoff (min_score_ratio) trims low-relevance tail hits
//   - compact output (default true) keeps only the fields an agent needs to cite or drill down
func (s *Server) handleKnowledgeSearch(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	var in knowledgeSearchInput
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid knowledge_search arguments", nil)
	}
	if strings.TrimSpace(in.Query) == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "query is required", nil)
	}
	if s.ragSvc == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrBadRequest, "search service unavailable", nil)
	}

	topK := in.TopK
	if topK <= 0 {
		topK = defaultSearchTopK
	}
	if topK > maxSearchTopK {
		topK = maxSearchTopK
	}

	spaceIDs, err := s.resolveSearchSpaceIDs(ctx, pc, in.SpaceID, in.SpaceIDs)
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

	hits := mergeAdjacentHits(res.Hits)
	hits = filterHitsByScoreRatio(hits, in.MinScoreRatio)

	detail := resolveSearchDetail(in)
	previewChars := in.PreviewChars
	if previewChars <= 0 {
		previewChars = defaultPreviewChars
	}
	if previewChars > maxPreviewChars {
		previewChars = maxPreviewChars
	}
	snippetChars := in.MaxSnippetChars
	if snippetChars <= 0 {
		snippetChars = defaultMaxSnippetChars
	}
	if snippetChars < minSnippetChars {
		snippetChars = minSnippetChars
	}
	if snippetChars > maxSnippetChars {
		snippetChars = maxSnippetChars
	}
	items := make([]map[string]any, 0, len(hits))
	for i, h := range hits {
		switch detail {
		case "brief":
			items = append(items, projectSearchHitBrief(h, previewChars))
		case "auto":
			if i == 0 {
				items = append(items, projectSearchHitCapped(h, true, snippetChars))
			} else {
				items = append(items, projectSearchHitBrief(h, previewChars))
			}
		case "full":
			items = append(items, projectSearchHitCapped(h, false, snippetChars))
		default:
			items = append(items, projectSearchHitCapped(h, true, snippetChars))
		}
	}

	hint := "snippet_complete=true: cite snippet directly. Need context: document_get(mode='hit', chunk_id, before=6, after=6). snippet_truncated=true: raise max_snippet_chars (<=4000) or read hit with max_chars=4000."
	if detail == "brief" {
		hint = "Directory rows only: pick chunk_id, then document_get(mode='hit', chunk_id, before=0, after=0) for full chunk."
	}
	if detail == "auto" {
		hint = "Top hit is compact (cite if snippet_complete); rest are directory rows. Use document_get(mode='hit', chunk_id, before=0, after=0) only for rows you need."
	}

	out := map[string]any{
		"hits":          items,
		"total":         len(items),
		"detail":        detail,
		"strategy_used": res.StrategyUsed,
		"total_ms":      res.TotalMS,
		"timings": map[string]any{
			"embed_ms":  res.EmbedMS,
			"bm25_ms":   res.BM25MS,
			"vec_ms":    res.VecMS,
			"rerank_ms": res.RerankMS,
		},
		"hint": hint,
	}
	if len(res.AutoScopedSpaces) > 0 {
		ids := make([]string, 0, len(res.AutoScopedSpaces))
		for _, id := range res.AutoScopedSpaces {
			ids = append(ids, id.String())
		}
		out["auto_scoped_space_ids"] = ids
		out["hint"] = hint + " Auto-scoped to named space; pass space_id/space_ids to override."
	}
	return out, nil
}

// resolveSearchSpaceIDs turns space_id / space_ids references (uuid, slug or name) into UUIDs.
// When all inputs are empty it returns nil, meaning "search every readable space".
func (s *Server) resolveSearchSpaceIDs(ctx context.Context, pc *domain.PrincipalContext, single string, multi []string) ([]uuid.UUID, error) {
	refs := make([]string, 0, len(multi)+1)
	if v := strings.TrimSpace(single); v != "" {
		refs = append(refs, v)
	}
	for _, m := range multi {
		if v := strings.TrimSpace(m); v != "" {
			refs = append(refs, v)
		}
	}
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
		"title":            h.Title,
		"ast_path":         h.ASTPath,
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
	item["space_id"] = h.SpaceID.String()
	item["block_id"] = h.BlockID
	item["score"] = h.Score
	item["source"] = h.Source
	return item
}

// projectSearchHitBrief is the directory-level (Skill L1) projection: enough metadata to pick
// a candidate (title, heading path, line anchor, short preview) without the body text.
func projectSearchHitBrief(h rag.SearchHit, previewChars int) map[string]any {
	preview := collapseWhitespace(h.Snippet)
	r := []rune(preview)
	if len(r) > previewChars {
		preview = string(r[:previewChars]) + "…"
	}
	return map[string]any{
		"chunk_id":    h.ChunkID.String(),
		"document_id": h.DocumentID.String(),
		"title":       h.Title,
		"ast_path":    h.ASTPath,
		"lines":       fmt.Sprintf("%d-%d", h.StartLine, h.EndLine),
		"preview":     preview,
	}
}

func collapseWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

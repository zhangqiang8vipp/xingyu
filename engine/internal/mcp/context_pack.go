package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/memory"
	"github.com/xingyu/engine/internal/rag"
)

// packBudgetChars converts a token budget into an approximate rune budget (mixed CN/EN ~2.5-3 runes/token).
// Kept for API compatibility; buildContextPack now accounts CJK tokens explicitly via estimateTokens.
func packBudgetChars(tokenBudget int) (int, int) {
	if tokenBudget <= 0 {
		tokenBudget = 1200
	}
	if tokenBudget < 400 {
		tokenBudget = 400
	}
	if tokenBudget > 8000 {
		tokenBudget = 8000
	}
	return tokenBudget, tokenBudget * 3
}

func isCJKRune(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)
}

// estimateTokens gives a conservative CJK-aware token count: each CJK rune counts as one token
// (Chinese is commonly ~1 token per character for OpenAI tokenizers) while Latin/digits count
// as roughly 4 characters per token. This avoids the previous chars/3 heuristic undercounting
// Chinese payloads by 2-3x.
func estimateTokens(s string) int {
	if s == "" {
		return 0
	}
	cjk, other := 0, 0
	for _, r := range s {
		if isCJKRune(r) {
			cjk++
		} else {
			other++
		}
	}
	return cjk + (other+3)/4
}

// truncateToTokenBudget cuts s at a rune boundary so its estimateTokens stays <= maxTokens.
func truncateToTokenBudget(s string, maxTokens int) (string, bool) {
	if maxTokens <= 0 {
		if s == "" {
			return s, false
		}
		return "…", true
	}
	units := maxTokens * 4
	used := 0
	var b strings.Builder
	for _, r := range s {
		cost := 1
		if isCJKRune(r) {
			cost = 4
		}
		if used+cost > units {
			return strings.TrimSpace(b.String()) + "…", true
		}
		b.WriteRune(r)
		used += cost
	}
	return s, false
}

func (s *Server) buildContextPack(ctx context.Context, pc *domain.PrincipalContext, query string, spaceIDs []uuid.UUID, tier string, tokenBudget int, includeMemories, includeRelations bool) (map[string]any, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "query is required", nil)
	}
	budgetTok, _ := packBudgetChars(tokenBudget)
	usedTok := 0
	truncated := false

	// 1. Recall relevant long-term memories (up to 25% of budget). The memory query, recent ADR
	// query and hybrid RAG search are independent, so all three run concurrently.
	var memCh chan []memory.Memory
	if includeMemories && s.memSvc != nil {
		memCh = make(chan []memory.Memory, 1)
		go func() {
			mems, _ := s.memSvc.Recall(ctx, pc, memory.RecallInput{Query: q, Limit: 6})
			memCh <- mems
		}()
	}
	var decCh chan []recentDecisionRow
	if s.appPool != nil {
		decCh = make(chan []recentDecisionRow, 1)
		go func() {
			decCh <- s.fetchRecentDecisions(ctx, pc.TenantID)
		}()
	}

	packedMemories := make([]map[string]any, 0)
	if memCh != nil {
		memLimitTok := budgetTok / 4
		memUsedTok := 0
		for _, m := range <-memCh {
			b, _ := json.Marshal(m.Content)
			summary := truncateRunes(string(b), 220)
			cost := estimateTokens(m.CanonicalKey) + estimateTokens(summary) + 12
			if memUsedTok+cost > memLimitTok || usedTok+cost > budgetTok {
				truncated = true
				break
			}
			memUsedTok += cost
			usedTok += cost
			packedMemories = append(packedMemories, map[string]any{
				"key":       m.CanonicalKey,
				"scope":     m.ScopeType,
				"epistemic": m.EpistemicStatus,
				"content":   summary,
			})
		}
	}

	// Reserve budget for citation relations and recent decisions before packing chunks so those
	// sections can no longer silently push the pack over token_budget.
	relationReserve := 0
	if includeRelations {
		relationReserve = 200
		if budgetTok/10 < relationReserve {
			relationReserve = budgetTok / 10
		}
	}
	decisionReserve := 300
	if budgetTok/4 < decisionReserve {
		decisionReserve = budgetTok / 4
	}
	chunkAllowance := budgetTok - usedTok - relationReserve - decisionReserve
	if chunkAllowance < 80 {
		chunkAllowance = 80
	}
	chunkLimitTok := usedTok + chunkAllowance

	// 2. Hybrid BM25 + pgvector RRF search
	packedChunks := make([]map[string]any, 0)
	strategy := ""
	seenChunk := make(map[string]bool)
	topDocIDs := make([]uuid.UUID, 0, 3)
	seenDoc := make(map[uuid.UUID]bool)

	if s.ragSvc != nil {
		privHex, _ := s.ResolveMCPPrivateKey(ctx, pc, "")
		res, err := s.ragSvc.Search(ctx, pc, rag.SearchRequest{
			Query:          q,
			SpaceIDs:       spaceIDs,
			Tier:           tier,
			TopK:           10,
			E2EEPrivateKey: privHex,
		})
		if err != nil {
			return nil, err
		}
		strategy = string(res.StrategyUsed)
		for _, h := range res.Hits {
			key := fmt.Sprintf("%s:%d:%d", h.DocumentID, h.StartLine, h.EndLine)
			if seenChunk[key] {
				continue
			}
			seenChunk[key] = true
			if !seenDoc[h.DocumentID] && len(topDocIDs) < 3 {
				seenDoc[h.DocumentID] = true
				topDocIDs = append(topDocIDs, h.DocumentID)
			}
			if usedTok >= chunkLimitTok {
				truncated = true
				break
			}
			remaining := chunkLimitTok - usedTok
			overhead := estimateTokens(h.Title) + estimateTokens(h.ASTPath) + 10
			maxSnipTok := remaining - overhead
			if maxSnipTok < 24 {
				truncated = true
				break
			}
			snip := strings.TrimSpace(h.Snippet)
			snip, snipTrunc := truncateToTokenBudget(snip, maxSnipTok)
			if snipTrunc {
				truncated = true
			}
			cost := estimateTokens(snip) + overhead
			usedTok += cost
			packedChunks = append(packedChunks, map[string]any{
				"document_id": h.DocumentID,
				"title":       h.Title,
				"path":        h.ASTPath,
				"lines":       fmt.Sprintf("%d-%d", h.StartLine, h.EndLine),
				"score":       h.Score,
				"source":      h.Source,
				"snippet":     snip,
			})
		}
	}

	// 3. Citation Graph relations for top matched documents (fetched concurrently)
	packedRels := make([]map[string]any, 0)
	if includeRelations && s.docSvc != nil && len(topDocIDs) > 0 {
		relsByDoc := make([][]doc.RelationItem, len(topDocIDs))
		var wg sync.WaitGroup
		for i, did := range topDocIDs {
			wg.Add(1)
			go func(i int, did uuid.UUID) {
				defer wg.Done()
				relsByDoc[i], _ = s.docSvc.ListRelations(ctx, pc, did)
			}(i, did)
		}
		wg.Wait()
		relLimitTok := budgetTok - decisionReserve
	relationLoop:
		for _, rels := range relsByDoc {
			for _, rel := range rels {
				if len(packedRels) >= 8 {
					break
				}
				cost := estimateTokens(rel.TargetURI) + estimateTokens(rel.RelationType) + 14
				if usedTok+cost > relLimitTok {
					truncated = true
					break relationLoop
				}
				usedTok += cost
				packedRels = append(packedRels, map[string]any{
					"source_document_id": rel.SourceDocumentID,
					"target_uri":         rel.TargetURI,
					"relation_type":      rel.RelationType,
				})
			}
		}
	}

	// 4. Recent ADR Decisions (Decision Lineage from War Room)
	recentDecisions := make([]map[string]any, 0)
	var decRows []recentDecisionRow
	if decCh != nil {
		decRows = <-decCh
	}
	for _, dr := range decRows {
		item := map[string]any{
			"room":       dr.room,
			"from_agent": dr.fromAgent,
			"body":       truncateRunes(strings.TrimSpace(dr.body), 180),
			"at":         dr.at.Format(time.RFC3339),
		}
		cost := estimateTokens(dr.room) + estimateTokens(dr.fromAgent) + estimateTokens(item["body"].(string)) + estimateTokens(item["at"].(string)) + 10
		if gc, ok := dr.meta["git_commit"].(string); ok && gc != "" {
			item["git_commit"] = gc
			cost += estimateTokens(gc) + 2
		}
		if rej, ok := dr.meta["rejected_alternatives"]; ok && rej != nil {
			rb, _ := json.Marshal(rej)
			rejCost := estimateTokens(string(rb)) + 2
			if usedTok+cost+rejCost <= budgetTok {
				item["rejected_alternatives"] = rej
				cost += rejCost
			} else {
				truncated = true
			}
		}
		if usedTok+cost > budgetTok {
			truncated = true
			break
		}
		usedTok += cost
		recentDecisions = append(recentDecisions, item)
	}

	estTok := usedTok
	if estTok < 1 && (len(packedChunks) > 0 || len(packedMemories) > 0 || len(recentDecisions) > 0 || len(packedRels) > 0) {
		estTok = 1
	}

	return map[string]any{
		"query":            q,
		"strategy":         strategy,
		"token_budget":     budgetTok,
		"estimated_tokens": estTok,
		"truncated":        truncated,
		"memories":         packedMemories,
		"chunks":           packedChunks,
		"relations":        packedRels,
		"recent_decisions": recentDecisions,
		"hint":             "Use document_get(section) or document_patch.",
	}, nil
}

// formatContextPackMarkdown renders a compact Markdown brief (saves ~35% tokens vs escaped JSON).
func formatContextPackMarkdown(pack map[string]any) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Context: %v (est~%v tok)\n", pack["query"], pack["estimated_tokens"])
	if mems, ok := pack["memories"].([]map[string]any); ok && len(mems) > 0 {
		b.WriteString("\n## Memories\n")
		for _, m := range mems {
			fmt.Fprintf(&b, "- **%v**: %v\n", m["key"], m["content"])
		}
	}
	if chunks, ok := pack["chunks"].([]map[string]any); ok && len(chunks) > 0 {
		b.WriteString("\n## Docs\n")
		for _, c := range chunks {
			fmt.Fprintf(&b, "### %v (`%v` L%v)\n%v\n\n", c["title"], c["document_id"], c["lines"], c["snippet"])
		}
	}
	if decs, ok := pack["recent_decisions"].([]map[string]any); ok && len(decs) > 0 {
		b.WriteString("## Recent ADRs\n")
		for _, d := range decs {
			fmt.Fprintf(&b, "- [%v @%v] %v\n", d["room"], d["from_agent"], d["body"])
		}
	}
	if rels, ok := pack["relations"].([]map[string]any); ok && len(rels) > 0 {
		b.WriteString("\n## Relations\n")
		for _, r := range rels {
			fmt.Fprintf(&b, "- `%v` --(%v)--> %v\n", r["source_document_id"], r["relation_type"], r["target_uri"])
		}
	}
	return strings.TrimSpace(b.String())
}

type recentDecisionRow struct {
	room      string
	fromAgent string
	body      string
	meta      map[string]any
	at        time.Time
}

func (s *Server) fetchRecentDecisions(ctx context.Context, tenantID uuid.UUID) []recentDecisionRow {
	out := make([]recentDecisionRow, 0, 5)
	if s.appPool == nil {
		return out
	}
	_ = s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		rows, qerr := tx.Query(ctx, `
			SELECT room, from_agent, body, metadata, created_at
			FROM agent_room_messages
			WHERE kind = 'decision'
			  AND COALESCE((metadata->>'compacted')::boolean, FALSE) = FALSE
			  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
			ORDER BY created_at DESC
			LIMIT 5
		`)
		if qerr != nil {
			return qerr
		}
		defer rows.Close()
		for rows.Next() {
			var r recentDecisionRow
			var metaBytes []byte
			if rows.Scan(&r.room, &r.fromAgent, &r.body, &metaBytes, &r.at) == nil {
				_ = json.Unmarshal(metaBytes, &r.meta)
				out = append(out, r)
			}
		}
		return rows.Err()
	})
	return out
}

func (s *Server) detectDriftedDocs(ctx context.Context, pc *domain.PrincipalContext, limit int) []map[string]any {
	drifted := make([]map[string]any, 0)
	if s.appPool == nil {
		return drifted
	}
	changedFiles := make(map[string]bool)
	_ = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT rooms_meta FROM agent_relay_nodes
			WHERE last_seen_at > NOW() - INTERVAL '7 days'
			ORDER BY last_seen_at DESC LIMIT 10
		`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var b []byte
			if rows.Scan(&b) == nil {
				var allMeta map[string]map[string]any
				if json.Unmarshal(b, &allMeta) == nil {
					for _, rm := range allMeta {
						if arr, ok := rm["recent_changed_files"].([]any); ok {
							for _, item := range arr {
								if fp, ok := item.(string); ok {
									fp = strings.TrimSpace(strings.ReplaceAll(fp, "\\", "/"))
									if strings.Contains(fp, "/") {
										changedFiles[fp] = true
									}
								}
							}
						}
					}
				}
			}
		}
		rows.Close()

		if len(changedFiles) == 0 {
			return nil
		}
		// Inspect docs referencing changed files via content_relations or markdown mentions
		drows, derr := tx.Query(ctx, `
			SELECT d.id, d.title, d.updated_at, d.content_markdown,
			       COALESCE((SELECT string_agg(r.target_uri, E'\n') FROM content_relations r WHERE r.source_document_id = d.id), '')
			FROM documents d
			WHERE d.deleted_at IS NULL
			ORDER BY d.updated_at DESC
			LIMIT 80
		`)
		if derr != nil {
			return derr
		}
		defer drows.Close()
		for drows.Next() {
			if len(drifted) >= limit {
				break
			}
			var id uuid.UUID
			var title, md, relURIs string
			var updatedAt time.Time
			if drows.Scan(&id, &title, &updatedAt, &md, &relURIs) == nil {
				matched := make([]string, 0)
				for fp := range changedFiles {
					if strings.Contains(relURIs, fp) || strings.Contains(md, fp) {
						matched = append(matched, fp)
					}
				}
				if len(matched) > 0 {
					drifted = append(drifted, map[string]any{
						"document_id":   id,
						"title":         title,
						"updated_at":    updatedAt.Format(time.RFC3339),
						"changed_files": matched,
						"status":        "drift_suspected",
					})
				}
			}
		}
		return nil
	})
	return drifted
}

func (s *Server) buildKnowledgeHealth(ctx context.Context, pc *domain.PrincipalContext, limit int) (map[string]any, error) {
	if limit <= 0 || limit > 30 {
		limit = 10
	}
	proposals, _ := s.docSvc.ListOpenProposals(ctx, pc, limit)
	conflicts, _ := s.docSvc.ListOpenConflicts(ctx, pc, limit)

	var stale any = []any{}
	staleCount := 0
	if s.collabSvc != nil {
		if st, err := s.collabSvc.ListStaleDocuments(ctx, pc); err == nil {
			stale = st
			staleCount = len(st)
		}
	}

	var misses any = []any{}
	missCount := 0
	if s.ragSvc != nil {
		if ms, err := s.ragSvc.ListSearchMisses(ctx, pc, limit); err == nil {
			misses = ms
			missCount = len(ms)
		}
	}

	drifted := s.detectDriftedDocs(ctx, pc, limit)

	return map[string]any{
		"summary": map[string]int{
			"open_proposals":  len(proposals),
			"open_conflicts":  len(conflicts),
			"stale_documents": staleCount,
			"drifted_docs":    len(drifted),
			"search_misses":   missCount,
		},
		"open_proposals":  proposals,
		"open_conflicts":  conflicts,
		"stale_documents": stale,
		"drifted_docs":    drifted,
		"search_misses":   misses,
	}, nil
}

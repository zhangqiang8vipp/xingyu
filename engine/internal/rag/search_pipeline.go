package rag

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	searchCandidateLimit = 40   // candidate pool per retriever before RRF fusion (same as legacy SQL)
	searchFusionK        = 60.0 // standard RRF constant
	searchHeadingBoost   = 0.20 // max relative boost for hits whose title/ast_path matches query terms
	embedCacheTTL        = 3 * time.Minute
	embedCacheMaxEntries = 512
	candCountCacheTTL    = 30 * time.Second
	candCountCacheMax    = 256
)

type embedCacheEntry struct {
	vec []float32
	at  time.Time
}

type candCountCacheEntry struct {
	count int
	at    time.Time
}

func newSearchCaches(s *Service) {
	s.embedCache = make(map[string]embedCacheEntry)
	s.candCountCache = make(map[string]candCountCacheEntry)
}

// embedQueryCached embeds a single query with a short-TTL in-memory cache so repeated or
// near-simultaneous searches do not hit the embedding API again.
func (s *Service) embedQueryCached(ctx context.Context, q string) ([]float32, bool) {
	if s.embedder == nil || !s.embedder.Enabled() {
		return nil, false
	}
	key := s.embedder.SpaceID() + "|" + s.embedder.ModelID() + "|" + q
	now := time.Now()

	s.embedCacheMu.Lock()
	if e, ok := s.embedCache[key]; ok && now.Sub(e.at) < embedCacheTTL && len(e.vec) > 0 {
		s.embedCacheMu.Unlock()
		return e.vec, true
	}
	s.embedCacheMu.Unlock()

	vecs, err := s.embedder.Embed(ctx, []string{q})
	if err != nil || len(vecs) != 1 || len(vecs[0]) == 0 {
		return nil, false
	}
	vec := vecs[0]

	s.embedCacheMu.Lock()
	if len(s.embedCache) >= embedCacheMaxEntries {
		for k, e := range s.embedCache {
			if now.Sub(e.at) >= embedCacheTTL {
				delete(s.embedCache, k)
			}
		}
		if len(s.embedCache) >= embedCacheMaxEntries {
			s.embedCache = make(map[string]embedCacheEntry)
		}
	}
	s.embedCache[key] = embedCacheEntry{vec: vec, at: now}
	s.embedCacheMu.Unlock()
	return vec, false
}

// authorizedCandidateCount caches COUNT(*) over readable spaces to decide exact vs iterative HNSW.
func (s *Service) authorizedCandidateCount(ctx context.Context, tenantID uuid.UUID, spaces []uuid.UUID) int {
	key := candidateCountKey(tenantID, spaces)
	now := time.Now()
	s.candCountMu.Lock()
	if e, ok := s.candCountCache[key]; ok && now.Sub(e.at) < candCountCacheTTL {
		s.candCountMu.Unlock()
		return e.count
	}
	s.candCountMu.Unlock()

	var count int
	_ = s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT COUNT(*) FROM document_chunks
			WHERE is_public_snapshot = FALSE AND space_id = ANY($1::uuid[])
		`, spaces).Scan(&count)
	})

	s.candCountMu.Lock()
	if len(s.candCountCache) >= candCountCacheMax {
		s.candCountCache = make(map[string]candCountCacheEntry)
	}
	s.candCountCache[key] = candCountCacheEntry{count: count, at: now}
	s.candCountMu.Unlock()
	return count
}

func candidateCountKey(tenantID uuid.UUID, spaces []uuid.UUID) string {
	ids := make([]string, len(spaces))
	for i, sp := range spaces {
		ids[i] = sp.String()
	}
	sort.Strings(ids)
	return tenantID.String() + "|" + strings.Join(ids, ",")
}

const tierFilterSQL = `
	AND (
		$TIER = ''
		OR ($TIER = 'raw' AND d.slug LIKE 'raw-%')
		OR ($TIER = 'daily' AND d.slug LIKE 'daily-%')
		OR ($TIER = 'weekly' AND d.slug LIKE 'weekly-%')
		OR ($TIER = 'monthly' AND d.slug LIKE 'monthly-%')
		OR ($TIER = 'canonical' AND d.slug NOT LIKE 'raw-%' AND d.slug NOT LIKE 'daily-%' AND d.slug NOT LIKE 'weekly-%' AND d.slug NOT LIKE 'monthly-%')
	)`

// fetchBM25Candidates runs the tenant-verified ParadeDB BM25 scan for up to limit candidates.
// It runs concurrently with the query embedding call in Search.
func (s *Service) fetchBM25Candidates(ctx context.Context, tenantID uuid.UUID, readableSpaces []uuid.UUID, qTokens, tierFilter string, limit int) ([]SearchHit, error) {
	var hits []SearchHit
	err := s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT b.chunk_id, b.document_id, b.space_id, b.block_id, b.title, b.ast_path,
			       b.start_line, b.end_line, b.raw_content, b.score
			FROM search_chunks_bm25($1, $2, $3, $4) b
			JOIN documents d ON d.id = b.document_id
			JOIN document_chunks dc ON dc.id = b.chunk_id
			WHERE d.e2ee_enabled = FALSE
			  AND dc.e2ee_enabled = FALSE
			  AND d.lifecycle_status = 'active' AND d.deleted_at IS NULL
			`+strings.ReplaceAll(tierFilterSQL, "$TIER", "$5")+`
			ORDER BY b.score DESC
			LIMIT $4
		`, tenantID, readableSpaces, qTokens, limit, tierFilter)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var h SearchHit
			if err := rows.Scan(&h.ChunkID, &h.DocumentID, &h.SpaceID, &h.BlockID, &h.Title, &h.ASTPath, &h.StartLine, &h.EndLine, &h.Snippet, &h.Score); err != nil {
				return err
			}
			h.Source = "bm25"
			h.SnippetComplete = true
			hits = append(hits, h)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return hits, nil
}

// fetchVectorCandidates runs the ACL-scoped vector ANN query for up to limit candidates.
func (s *Service) fetchVectorCandidates(ctx context.Context, tenantID uuid.UUID, readableSpaces []uuid.UUID, queryVecLit, embedSpace, tierFilter string, iterative bool, limit int) ([]SearchHit, error) {
	var hits []SearchHit
	err := s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		if iterative {
			_, _ = tx.Exec(ctx, `SET LOCAL hnsw.iterative_scan = relaxed_order`)
		}
		rows, err := tx.Query(ctx, `
			WITH authorized_chunks AS MATERIALIZED (
				SELECT c.id, c.document_id, c.space_id, c.block_id, d.title, c.ast_path,
				       c.start_line, c.end_line, c.raw_content
				FROM document_chunks c
				JOIN documents d ON d.id = c.document_id
				WHERE c.is_public_snapshot = FALSE
				  AND c.e2ee_enabled = FALSE
				  AND c.space_id = ANY($1::uuid[])
				  AND d.e2ee_enabled = FALSE
				  AND d.lifecycle_status = 'active'
				  AND d.deleted_at IS NULL
				  `+strings.ReplaceAll(tierFilterSQL, "$TIER", "$4")+`
			)
			SELECT ac.id, ac.document_id, ac.space_id, ac.block_id, ac.title, ac.ast_path,
			       ac.start_line, ac.end_line, ac.raw_content, (e.embedding <=> $2::vector) AS dist
			FROM authorized_chunks ac
			JOIN chunk_embeddings e ON e.chunk_id = ac.id AND e.embedding_space = $3
			ORDER BY dist
			LIMIT $5
		`, readableSpaces, queryVecLit, embedSpace, tierFilter, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var h SearchHit
			if err := rows.Scan(&h.ChunkID, &h.DocumentID, &h.SpaceID, &h.BlockID, &h.Title, &h.ASTPath, &h.StartLine, &h.EndLine, &h.Snippet, &h.Score); err != nil {
				return err
			}
			h.Source = "hybrid"
			h.SnippetComplete = true
			hits = append(hits, h)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return hits, nil
}

type fusedCandidate struct {
	hit   SearchHit
	score float64
	rBM25 int
	rVec  int
}

// fuseHybridHits merges BM25 and vector candidate lists with Reciprocal Rank Fusion (k=60) and
// applies a heading/title lexical boost: when several query terms appear in ast_path/title
// (e.g. section heading "边缘模拟告警接口"), that hit outranks incidental body matches
// (e.g. a change log that merely mentions the same words).
func fuseHybridHits(bm25Hits, vecHits []SearchHit, query string, topK int) []SearchHit {
	byID := make(map[uuid.UUID]*fusedCandidate, len(bm25Hits)+len(vecHits))
	order := make([]uuid.UUID, 0, len(bm25Hits)+len(vecHits))

	for i := range bm25Hits {
		h := bm25Hits[i]
		h.Source = "hybrid"
		h.SnippetComplete = true
		if _, ok := byID[h.ChunkID]; !ok {
			order = append(order, h.ChunkID)
		}
		byID[h.ChunkID] = &fusedCandidate{hit: h, rBM25: i + 1}
	}
	for i := range vecHits {
		h := vecHits[i]
		if f, ok := byID[h.ChunkID]; ok {
			f.rVec = i + 1
			continue
		}
		h.Source = "hybrid"
		h.SnippetComplete = true
		order = append(order, h.ChunkID)
		byID[h.ChunkID] = &fusedCandidate{hit: h, rVec: i + 1}
	}

	terms := headingTerms(query)
	cands := make([]*fusedCandidate, 0, len(order))
	for _, id := range order {
		f := byID[id]
		score := 0.0
		if f.rBM25 > 0 {
			score += 1.0 / (searchFusionK + float64(f.rBM25))
		}
		if f.rVec > 0 {
			score += 1.0 / (searchFusionK + float64(f.rVec))
		}
		if len(terms) > 0 {
			hay := strings.ToLower(f.hit.Title + " " + f.hit.ASTPath)
			matched := 0
			for _, t := range terms {
				if strings.Contains(hay, t) {
					matched++
				}
			}
			if matched > 0 {
				coverage := float64(matched) / float64(len(terms))
				score *= 1.0 + searchHeadingBoost*coverage
			}
		}
		f.score = score
		f.hit.Score = score
		cands = append(cands, f)
	}

	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].score != cands[j].score {
			return cands[i].score > cands[j].score
		}
		ri, rj := cands[i].rBM25, cands[j].rBM25
		if ri == 0 {
			ri = 1 << 30
		}
		if rj == 0 {
			rj = 1 << 30
		}
		if ri != rj {
			return ri < rj
		}
		vi, vj := cands[i].rVec, cands[j].rVec
		if vi == 0 {
			vi = 1 << 30
		}
		if vj == 0 {
			vj = 1 << 30
		}
		return vi < vj
	})

	if topK <= 0 || topK > len(cands) {
		topK = len(cands)
	}
	out := make([]SearchHit, 0, topK)
	for i := 0; i < topK; i++ {
		out = append(out, cands[i].hit)
	}
	return out
}

// headingTerms extracts unique multi-rune query tokens (bigrams/trigrams/latin words) used for
// the title/ast_path boost. Single CJK unigrams are skipped to avoid noisy matches.
func headingTerms(query string) []string {
	seen := make(map[string]bool)
	var terms []string
	for _, t := range strings.Fields(TokenizeForSearch(query)) {
		if len([]rune(t)) < 2 || seen[t] {
			continue
		}
		seen[t] = true
		terms = append(terms, t)
	}
	return terms
}

// truncateBM25Hits keeps the top-K BM25-only hits (used when embeddings are unavailable).
func truncateBM25Hits(hits []SearchHit, topK int) []SearchHit {
	if topK <= 0 || topK >= len(hits) {
		out := make([]SearchHit, len(hits))
		copy(out, hits)
		return out
	}
	out := make([]SearchHit, topK)
	copy(out, hits[:topK])
	return out
}

// embedCacheStats is exposed for tests.
func (s *Service) embedCacheSize() int {
	s.embedCacheMu.Lock()
	defer s.embedCacheMu.Unlock()
	return len(s.embedCache)
}

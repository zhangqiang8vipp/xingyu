package rag

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/components"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/guomi"
)

// RetrievalStrategy classifies the adaptive ACL-safe retrieval path.
type RetrievalStrategy string

const (
	StrategyExactFiltered RetrievalStrategy = "exact_filtered"
	StrategyHNSWIterative RetrievalStrategy = "hnsw_iterative"
	StrategyHNSWPublic    RetrievalStrategy = "hnsw_public"
	StrategyBM25Only      RetrievalStrategy = "bm25_only"
)

type SearchRequest struct {
	Query          string      `json:"query"`
	SpaceIDs       []uuid.UUID `json:"space_ids,omitempty"`
	Tier           string      `json:"tier,omitempty"` // optional: canonical | monthly | weekly | daily | raw
	TopK           int         `json:"top_k,omitempty"`
	ExpandParent   bool        `json:"expand_parent,omitempty"`
	E2EEPrivateKey string      `json:"-"`
}

type SearchHit struct {
	ChunkID    uuid.UUID `json:"chunk_id"`
	DocumentID uuid.UUID `json:"document_id"`
	SpaceID    uuid.UUID `json:"space_id"`
	BlockID    string    `json:"block_id,omitempty"`
	Title      string    `json:"title"`
	ASTPath    string    `json:"ast_path"`
	StartLine  int       `json:"start_line"`
	EndLine    int       `json:"end_line"`
	Snippet    string    `json:"snippet"`
	Score      float64   `json:"score"`
	Source     string    `json:"source"` // hybrid | bm25 | hot_fallback
	// SnippetComplete is true when Snippet is the complete chunk text (not a truncated preview),
	// so callers can cite it directly without a follow-up document_get.
	SnippetComplete bool `json:"snippet_complete"`
}

type SearchResponse struct {
	Hits         []SearchHit       `json:"hits"`
	StrategyUsed RetrievalStrategy `json:"strategy_used"`
	TotalMS      int64             `json:"total_ms"`
	CacheHit     bool              `json:"cache_hit,omitempty"`
	// Per-stage timings for observability (milliseconds). EmbedMS is the time the critical path
	// actually waited for the query embedding (0 on cache hit, capped at the wait budget).
	BM25MS   int64 `json:"bm25_ms,omitempty"`
	EmbedMS  int64 `json:"embed_ms,omitempty"`
	VecMS    int64 `json:"vec_ms,omitempty"`
	RerankMS int64 `json:"rerank_ms,omitempty"`
	// AutoScopedSpaces is non-empty when the query explicitly named one or more readable spaces
	// and the search was automatically narrowed to them.
	AutoScopedSpaces []uuid.UUID `json:"auto_scoped_spaces,omitempty"`
}

type Service struct {
	appPool    *db.Pool
	workerPool *db.Pool
	authSvc    *auth.Service
	catalog    *components.Catalog
	embedder   EmbeddingAdapter
	reranker   Reranker

	unlockMu   sync.RWMutex
	mcpUnlocks map[string]*MCPUnlockSession

	embedCacheMu   sync.Mutex
	embedCache     map[string]embedCacheEntry
	embedInflight  map[string]*embedInflightCall
	embedSem       chan struct{}
	candCountMu    sync.Mutex
	candCountCache map[string]candCountCacheEntry
	spaceMetaMu    sync.Mutex
	spaceMetaCache map[uuid.UUID]spaceMetaCacheEntry

	searchCacheMu  sync.Mutex
	searchCache    map[string]searchCacheEntry
	searchCacheGen map[uuid.UUID]uint64
}

func (s *Service) SetReranker(r Reranker) {
	s.reranker = r
}

func NewService(appPool, workerPool *db.Pool, authSvc *auth.Service, catalog *components.Catalog, embedder EmbeddingAdapter) *Service {
	svc := &Service{
		appPool:    appPool,
		workerPool: workerPool,
		authSvc:    authSvc,
		catalog:    catalog,
		embedder:   embedder,
	}
	newSearchCaches(svc)
	return svc
}

// IndexDocument indexes or purges chunks for a document with monotonic version watermark & SHA-256 embedding reuse.
func (s *Service) IndexDocument(ctx context.Context, tenantID, docID uuid.UUID) error {
	// Any document (re)index invalidates cached search results for this tenant.
	s.bumpSearchCacheGeneration(tenantID)
	var workspaceID, spaceID, headVerID uuid.UUID
	var headVer int
	var slug, title, md, lifecycle string
	var deletedAt *time.Time
	var e2eeEnabled bool

	err := s.workerPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT workspace_id, space_id, head_version, head_version_id, slug, title, content_markdown, lifecycle_status, deleted_at, e2ee_enabled
			FROM documents WHERE id = $1
		`, docID).Scan(&workspaceID, &spaceID, &headVer, &headVerID, &slug, &title, &md, &lifecycle, &deletedAt, &e2eeEnabled)
	})
	if err != nil {
		return err
	}

	// If document is E2EE or withdrawn/trashed/archived, purge plaintext chunks immediately (never index E2EE ciphertext with plaintext pipeline)
	if e2eeEnabled || lifecycle != "active" || deletedAt != nil {
		return s.workerPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `DELETE FROM document_chunks WHERE document_id = $1 AND is_public_snapshot = FALSE AND e2ee_enabled = FALSE`, docID)
			return err
		})
	}

	// Watermark check: never overwrite a newer indexed version with a stale outbox event
	var maxIndexedVer int
	_ = s.workerPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT COALESCE(MAX(document_version), 0) FROM document_chunks WHERE document_id = $1 AND is_public_snapshot = FALSE
		`, docID).Scan(&maxIndexedVer)
	})
	if maxIndexedVer > headVer {
		return nil
	}

	chunks := ChunkDocument(s.catalog, title, "", md)
	policy := ParseFrontmatterPolicy(slug, md)
	shouldEmbed := policy.Vectorize && s.embedder != nil && s.embedder.Enabled()

	// Load existing content_sha256 -> embedding cache to avoid redundant Embedding API calls
	existingVecs := make(map[string]string)
	if shouldEmbed {
		_ = s.workerPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `
				SELECT c.content_sha256, e.embedding::text
				FROM document_chunks c
				JOIN chunk_embeddings e ON e.chunk_id = c.id AND e.embedding_space = $2
				WHERE c.document_id = $1 AND c.is_public_snapshot = FALSE
			`, docID, s.embedder.SpaceID())
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var h, v string
				if rows.Scan(&h, &v) == nil {
					existingVecs[h] = v
				}
			}
			return nil
		})
	}

	// Batch-embed only chunks whose content_sha256 is not already cached
	var toEmbedIdx []int
	var toEmbedTexts []string
	if shouldEmbed {
		for i, ch := range chunks {
			if _, ok := existingVecs[ch.ContentSHA256]; !ok {
				toEmbedIdx = append(toEmbedIdx, i)
				toEmbedTexts = append(toEmbedTexts, ch.ContextualText)
			}
		}
		if len(toEmbedTexts) > 0 {
			vecs, err := s.embedder.Embed(ctx, toEmbedTexts)
			if err == nil {
				for j, idx := range toEmbedIdx {
					if j < len(vecs) && len(vecs[j]) > 0 {
						existingVecs[chunks[idx].ContentSHA256] = FormatVector(vecs[j])
					}
				}
			}
		}
	}

	// Atomic replacement inside a short tenant transaction
	return s.workerPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM document_chunks WHERE document_id = $1 AND is_public_snapshot = FALSE`, docID); err != nil {
			return err
		}
		for _, ch := range chunks {
			chunkID := domain.NewID()
			if _, err := tx.Exec(ctx, `
				INSERT INTO document_chunks (
					id, tenant_id, workspace_id, space_id, document_id, document_version, document_version_id,
					chunk_index, block_id, ast_path, start_line, end_line, raw_content, contextual_text,
					search_tokens, title_text, content_sha256, analyzer_version, dictionary_version, is_public_snapshot
				) VALUES (
					$1, $2, $3, $4, $5, $6, $7,
					$8, $9, $10, $11, $12, $13, $14,
					$15, $16, $17, $18, $19, FALSE
				)
			`, chunkID, tenantID, workspaceID, spaceID, docID, headVer, headVerID,
				ch.Index, ch.BlockID, ch.ASTPath, ch.StartLine, ch.EndLine, ch.RawContent, ch.ContextualText,
				ch.SearchTokens, ch.TitleText, ch.ContentSHA256, AnalyzerVersion, DictionaryVersion); err != nil {
				return err
			}
			if shouldEmbed {
				if vecLit, ok := existingVecs[ch.ContentSHA256]; ok {
					if _, err := tx.Exec(ctx, `
						INSERT INTO chunk_embeddings (id, tenant_id, chunk_id, embedding_space, model_id, dimension, embedding)
						VALUES ($1, $2, $3, $4, $5, $6, $7::vector)
					`, domain.NewID(), tenantID, chunkID, s.embedder.SpaceID(), s.embedder.ModelID(), s.embedder.Dimension(), vecLit); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
}

// Search executes ACL-enforced hybrid RAG (BM25 + Adaptive Vector + RRF) with hot-doc fallback.
// Invariant: ACL Leakage = 0. Only spaces returned by authSvc.ReadableSpaceIDs are ever queried.
func (s *Service) Search(ctx context.Context, pc *domain.PrincipalContext, req SearchRequest) (*SearchResponse, error) {
	start := time.Now()
	q := strings.TrimSpace(req.Query)
	if q == "" {
		return &SearchResponse{Hits: []SearchHit{}, StrategyUsed: StrategyBM25Only}, nil
	}
	topK := req.TopK
	if topK <= 0 || topK > 20 {
		topK = 10
	}

	// Step 1: Hard Fail-Closed ACL boundary
	readableSpaces, err := s.authSvc.ReadableSpaceIDs(ctx, pc, req.SpaceIDs)
	if err != nil {
		return nil, err
	}
	if len(readableSpaces) == 0 {
		return &SearchResponse{Hits: []SearchHit{}, StrategyUsed: StrategyBM25Only, TotalMS: time.Since(start).Milliseconds()}, nil
	}

	tierFilter := normalizeTierFilter(req.Tier)
	strategy := StrategyBM25Only

	// Short-lived per-tenant result cache for repeated identical queries. Only plaintext searches
	// (no E2EE key/unlock session) are cached; key includes tenant, sorted readable spaces,
	// query, tier, topK and cache generation (bumped on every IndexDocument).
	cacheEligible := strings.TrimSpace(req.E2EEPrivateKey) == ""
	if cacheEligible {
		if _, ok := s.GetMCPUnlock(pc.TenantID, pc.EffectiveUserID()); ok {
			cacheEligible = false
		}
	}
	cacheKey := ""
	if cacheEligible {
		cacheKey = s.searchResultCacheKey(pc.TenantID, readableSpaces, req.Tier, topK, req.ExpandParent, q)
		if cached, ok := s.getSearchResultCache(cacheKey); ok {
			cached.TotalMS = time.Since(start).Milliseconds()
			cached.CacheHit = true
			return cached, nil
		}
	}

	// Kick off query embedding FIRST (detached context) so the external API call overlaps both
	// the space-routing metadata lookup and the local BM25 scan. If we stop waiting for it (see
	// embedBudgetFast) the goroutine keeps running and warms the cache for the next query.
	type embedOutcome struct {
		vec []float32
		ok  bool
		ms  int64
	}
	var queryVec []float32
	vectorEligible := tierFilter != "raw" && s.embedder != nil && s.embedder.Enabled()
	var embedCh chan embedOutcome
	embedStart := time.Now()
	if vectorEligible {
		embedCh = make(chan embedOutcome, 1)
		go func() {
			eCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), embedBackgroundTimeout)
			defer cancel()
			t0 := time.Now()
			vec, _ := s.embedQueryCached(eCtx, q)
			embedCh <- embedOutcome{vec: vec, ok: len(vec) > 0, ms: time.Since(t0).Milliseconds()}
		}()
	}

	// Auto space routing: when the caller did not pin spaces and the query explicitly names a
	// readable space (by name or distinctive slug token), search only that space. This prevents
	// cross-space false positives (e.g. "xingyu 部署 端口" hitting a 卫健委 manual). If the scoped
	// search returns nothing we transparently fall back to searching every readable space.
	searchSpaces := readableSpaces
	var autoScoped []uuid.UUID
	if len(req.SpaceIDs) == 0 {
		if scoped := s.autoScopeSpaces(ctx, pc.TenantID, readableSpaces, q); len(scoped) > 0 {
			searchSpaces = scoped
			autoScoped = scoped
		}
	}

	// BM25 query tokens: filler phrases stripped. Start with the precise primary tokens; only
	// widen to synonym expansions when the primary search finds too few candidates, so synonym
	// terms never dilute the ranking of normal queries.
	qTokens := BM25QueryTokens(q)

	// Tier filters are applied outside search_chunks_bm25, so ask for a wider BM25 window when a
	// tier is pinned; otherwise a narrow 40-row window can be exhausted by other tiers.
	bm25Limit := searchCandidateLimit
	if tierFilter != "" {
		bm25Limit = 100
	}

	bm25Start := time.Now()
	bm25Hits, bm25Err := s.fetchBM25Candidates(ctx, pc.TenantID, searchSpaces, qTokens, tierFilter, bm25Limit)
	if bm25Err != nil {
		// embedCh is buffered (cap 1) so the goroutine finishes without leaking even unread.
		return nil, fmt.Errorf("rag search: %w", bm25Err)
	}
	if len(bm25Hits) < 3 {
		if expanded := BM25ExpandedQueryTokens(q); expanded != qTokens {
			exHits, exErr := s.fetchBM25Candidates(ctx, pc.TenantID, searchSpaces, expanded, tierFilter, bm25Limit)
			if exErr == nil && len(exHits) > len(bm25Hits) {
				bm25Hits = exHits
				qTokens = expanded
			}
		}
	}
	bm25MS := time.Since(bm25Start).Milliseconds()

	var vecHits []SearchHit
	var embedMS, vecMS int64
	if embedCh != nil {
		// Adaptive wait budget: when BM25 already has enough candidates (keyword-answerable query)
		// we only wait briefly for the embedding; when BM25 is empty/weak (semantic-only query)
		// the vector branch carries recall, so wait longer.
		budget := embedBudgetFast
		if len(bm25Hits) < 3 {
			budget = embedBudgetRecallNeed
		}
		timer := time.NewTimer(budget)
		select {
		case eo := <-embedCh:
			timer.Stop()
			embedMS = eo.ms
			if eo.ok {
				queryVec = eo.vec
				candCount := s.authorizedCandidateCount(ctx, pc.TenantID, searchSpaces)
				iterative := candCount > 5000
				if iterative {
					strategy = StrategyHNSWIterative
				} else {
					strategy = StrategyExactFiltered
				}
				vecStart := time.Now()
				vh, verr := s.fetchVectorCandidates(ctx, pc.TenantID, searchSpaces, FormatVector(eo.vec), s.embedder.SpaceID(), tierFilter, len(eo.vec), iterative, searchCandidateLimit)
				vecMS = time.Since(vecStart).Milliseconds()
				if verr == nil {
					vecHits = vh
				} else {
					// Vector branch failure degrades gracefully to BM25-only results.
					strategy = StrategyBM25Only
				}
			}
		case <-timer.C:
			// Answer with BM25 now; embedding keeps running in background and populates the cache.
			embedMS = time.Since(embedStart).Milliseconds()
		}
	}

	var hits []SearchHit
	if len(vecHits) > 0 {
		hits = fuseHybridHits(bm25Hits, vecHits, q, topK)
	} else {
		hits = rankBM25Hits(bm25Hits, q, topK)
	}

	// Auto-scope safety net: when narrowing to the named space produced no results (or only a
	// weak single/penalized hit), search all readable spaces so a space-name mention in a query
	// never hides valid results elsewhere. Reuse the query embedding when it is already available.
	if len(autoScoped) > 0 && shouldFallbackAutoScope(hits) {
		var broadHits []SearchHit
		if fb, fbErr := s.fetchBM25Candidates(ctx, pc.TenantID, readableSpaces, qTokens, tierFilter, bm25Limit); fbErr == nil {
			var fbVec []SearchHit
			if queryVec != nil && vectorEligible {
				candCount := s.authorizedCandidateCount(ctx, pc.TenantID, readableSpaces)
				if vh, verr := s.fetchVectorCandidates(ctx, pc.TenantID, readableSpaces, FormatVector(queryVec), s.embedder.SpaceID(), tierFilter, len(queryVec), candCount > 5000, searchCandidateLimit); verr == nil {
					fbVec = vh
				}
			}
			if len(fbVec) > 0 {
				broadHits = fuseHybridHits(fb, fbVec, q, topK)
			} else {
				broadHits = rankBM25Hits(fb, q, topK)
			}
		}
		if len(broadHits) > 0 {
			hits = mergeBroadWithScoped(broadHits, hits, topK)
			searchSpaces = readableSpaces
			autoScoped = nil
		}
	}

	// Hot-doc exact fallback for documents updated in the last 30s that haven't finished async indexing
	if len(hits) < topK {
		escaped := escapeLike(q)
		_ = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `
				SELECT d.id, d.space_id, d.title, LEFT(d.content_markdown, 400)
				FROM documents d
				WHERE d.space_id = ANY($1::uuid[])
				  AND d.e2ee_enabled = FALSE
				  AND d.lifecycle_status = 'active'
				  AND d.deleted_at IS NULL
				  AND d.updated_at >= NOW() - INTERVAL '30 seconds'
				  AND (d.title ILIKE $2 ESCAPE '\' OR d.content_markdown ILIKE $2 ESCAPE '\')
				LIMIT $3
			`, searchSpaces, "%"+escaped+"%", topK-len(hits))
			if err != nil {
				return err
			}
			defer rows.Close()
			seen := make(map[uuid.UUID]bool, len(hits))
			for _, h := range hits {
				seen[h.DocumentID] = true
			}
			for rows.Next() {
				var docID, spID uuid.UUID
				var title, snippet string
				if rows.Scan(&docID, &spID, &title, &snippet) == nil && !seen[docID] {
					hits = append(hits, SearchHit{
						DocumentID: docID,
						SpaceID:    spID,
						Title:      title,
						StartLine:  1,
						EndLine:    10,
						Snippet:    snippet,
						Score:      0.01,
						Source:     "hot_fallback",
					})
				}
			}
			return nil
		})
	}

	var e2eeSess *MCPUnlockSession
	if cleanPriv := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(req.E2EEPrivateKey)), "0x"); cleanPriv != "" {
		if pubHex, pErr := guomi.SM2PublicFromPrivate(cleanPriv); pErr == nil {
			if fp, fErr := guomi.SM2Fingerprint(pubHex); fErr == nil {
				if seedHex, sErr := guomi.DeriveSearchSeedHex(cleanPriv); sErr == nil {
					e2eeSess = &MCPUnlockSession{
						TenantID:      pc.TenantID,
						PrincipalID:   pc.EffectiveUserID(),
						KID:           "sm2-" + fp[:8],
						Fingerprint:   fp,
						PrivateHex:    cleanPriv,
						SearchSeedHex: seedHex,
					}
				}
			}
		}
	} else if sess, ok := s.GetMCPUnlock(pc.TenantID, pc.EffectiveUserID()); ok {
		e2eeSess = sess
	}

	if e2eeSess != nil {
		if e2eeHits := s.searchE2EEUnlocked(ctx, pc, q, queryVec, searchSpaces, topK, e2eeSess); len(e2eeHits) > 0 {
			hits = append(hits, e2eeHits...)
			sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
			if len(hits) > topK {
				hits = hits[:topK]
			}
		}
	}

	var rerankMS int64
	if len(hits) > 1 {
		rStart := time.Now()
		hits = lightweightRerank(q, hits)
		rerankMS = time.Since(rStart).Milliseconds()
	}
	if s.reranker != nil && s.reranker.Enabled() && len(hits) > 1 {
		rStart := time.Now()
		if reranked, err := s.reranker.Rerank(ctx, q, hits, topK); err == nil && len(reranked) > 0 {
			hits = reranked
		}
		rerankMS += time.Since(rStart).Milliseconds()
	}

	resp := &SearchResponse{
		Hits:             hits,
		StrategyUsed:     strategy,
		TotalMS:          time.Since(start).Milliseconds(),
		BM25MS:           bm25MS,
		EmbedMS:          embedMS,
		VecMS:            vecMS,
		RerankMS:         rerankMS,
		AutoScopedSpaces: autoScoped,
	}
	if cacheKey != "" && ctx.Err() == nil {
		s.putSearchResultCache(cacheKey, resp)
	}
	return resp, nil
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

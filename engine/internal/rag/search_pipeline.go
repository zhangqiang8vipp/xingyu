package rag

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	searchCandidateLimit = 40   // candidate pool per retriever before RRF fusion (same as legacy SQL)
	searchFusionK        = 60.0 // standard RRF constant
	searchHeadingBoost   = 0.20 // max relative boost for hits whose title/ast_path matches query terms

	// lexicalNoOverlapPenalty demotes a BM25-only candidate whose title/ast_path/snippet does not
	// contain ANY core (stopword-filtered) query term, i.e. it only matched leftover single
	// characters or filler words.
	lexicalNoOverlapPenalty = 0.55

	embedCacheTTL        = 30 * time.Minute
	embedCacheMaxEntries = 2048
	embedMaxConcurrent   = 8
	candCountCacheTTL    = 30 * time.Second
	candCountCacheMax    = 256

	spaceMetaCacheTTL = 60 * time.Second
	spaceMetaCacheMax = 4096

	// Full search-response cache: only serves repeated identical plaintext queries within a very
	// short window, and every IndexDocument bumps the tenant generation to invalidate it.
	searchResultCacheTTL = 5 * time.Second
	searchResultCacheMax = 512
	localRerankTieBand   = 0.005

	// Query embedding is an external API call (measured ~210-320ms from the Oracle VPS, worst
	// ~1s) while BM25 is a local index scan (~10-20ms). When BM25 already produced enough
	// candidates we wait this long for the embedding before answering BM25-only; the embedding
	// keeps running in the background and warms the cache. 400ms catches the observed 300-320ms
	// tail so cold queries land on the hybrid path (avoiding BM25-only top1 drift) while keeping
	// the worst case bounded. When BM25 found nothing (semantic-only query) we wait longer because
	// the vector branch is needed for recall.
	embedBudgetFast        = 400 * time.Millisecond
	embedBudgetRecallNeed  = 2500 * time.Millisecond
	embedBackgroundTimeout = 20 * time.Second
)

type embedCacheEntry struct {
	vec []float32
	at  time.Time
}

type embedInflightCall struct {
	done chan struct{}
	vec  []float32
}

type candCountCacheEntry struct {
	count int
	at    time.Time
}

type spaceMetaCacheEntry struct {
	name string
	slug string
	at   time.Time
}

type searchCacheEntry struct {
	resp *SearchResponse
	at   time.Time
}

func newSearchCaches(s *Service) {
	s.embedCache = make(map[string]embedCacheEntry)
	s.embedInflight = make(map[string]*embedInflightCall)
	s.embedSem = make(chan struct{}, embedMaxConcurrent)
	s.candCountCache = make(map[string]candCountCacheEntry)
	s.spaceMetaCache = make(map[uuid.UUID]spaceMetaCacheEntry)
	s.searchCache = make(map[string]searchCacheEntry)
	s.searchCacheGen = make(map[uuid.UUID]uint64)
}

func cloneSearchResponse(in *SearchResponse) *SearchResponse {
	if in == nil {
		return nil
	}
	out := *in
	out.Hits = append([]SearchHit(nil), in.Hits...)
	out.AutoScopedSpaces = append([]uuid.UUID(nil), in.AutoScopedSpaces...)
	return &out
}

func (s *Service) bumpSearchCacheGeneration(tenantID uuid.UUID) {
	s.searchCacheMu.Lock()
	if s.searchCacheGen == nil {
		s.searchCacheGen = make(map[uuid.UUID]uint64)
	}
	s.searchCacheGen[tenantID]++
	s.searchCacheMu.Unlock()
}

func (s *Service) searchResultCacheKey(tenantID uuid.UUID, readableSpaces []uuid.UUID, tier string, topK int, expandParent bool, q string) string {
	ids := make([]string, len(readableSpaces))
	for i, id := range readableSpaces {
		ids[i] = id.String()
	}
	sort.Strings(ids)
	s.searchCacheMu.Lock()
	gen := s.searchCacheGen[tenantID]
	s.searchCacheMu.Unlock()
	return fmt.Sprintf("%s|g%d|%s|%s|%d|%t|%s", tenantID, gen, strings.Join(ids, ","), normalizeTierFilter(tier), topK, expandParent, normalizeEmbedCacheKey(q))
}

func (s *Service) getSearchResultCache(key string) (*SearchResponse, bool) {
	now := time.Now()
	s.searchCacheMu.Lock()
	defer s.searchCacheMu.Unlock()
	e, ok := s.searchCache[key]
	if !ok || now.Sub(e.at) >= searchResultCacheTTL || e.resp == nil {
		if ok {
			delete(s.searchCache, key)
		}
		return nil, false
	}
	return cloneSearchResponse(e.resp), true
}

func (s *Service) putSearchResultCache(key string, resp *SearchResponse) {
	if key == "" || resp == nil {
		return
	}
	now := time.Now()
	s.searchCacheMu.Lock()
	if s.searchCache == nil {
		s.searchCache = make(map[string]searchCacheEntry)
	}
	if len(s.searchCache) >= searchResultCacheMax {
		for k, e := range s.searchCache {
			if now.Sub(e.at) >= searchResultCacheTTL {
				delete(s.searchCache, k)
			}
		}
		if len(s.searchCache) >= searchResultCacheMax {
			type kv struct {
				k  string
				at time.Time
			}
			all := make([]kv, 0, len(s.searchCache))
			for k, e := range s.searchCache {
				all = append(all, kv{k, e.at})
			}
			sort.Slice(all, func(i, j int) bool { return all[i].at.Before(all[j].at) })
			for i := 0; i < len(all)/4; i++ {
				delete(s.searchCache, all[i].k)
			}
		}
	}
	s.searchCache[key] = searchCacheEntry{resp: cloneSearchResponse(resp), at: now}
	s.searchCacheMu.Unlock()
}

// normalizeEmbedCacheKey canonicalizes whitespace/case so "Xingyu  部署" and "xingyu 部署"
// share one cached query embedding.
func normalizeEmbedCacheKey(q string) string {
	return strings.ToLower(strings.Join(strings.Fields(q), " "))
}

// embedQueryCached embeds a single query with an in-memory cache, singleflight deduplication and
// a bounded concurrency semaphore so repeated/burst queries do not hit the embedding API again.
// When the cache is full, expired entries are dropped first and then the oldest quarter is
// evicted (LRU-ish by timestamp).
func (s *Service) embedQueryCached(ctx context.Context, q string) ([]float32, bool) {
	if s.embedder == nil || !s.embedder.Enabled() {
		return nil, false
	}
	key := s.embedder.SpaceID() + "|" + s.embedder.ModelID() + "|" + normalizeEmbedCacheKey(q)
	now := time.Now()

	s.embedCacheMu.Lock()
	if s.embedCache == nil {
		s.embedCache = make(map[string]embedCacheEntry)
	}
	if e, ok := s.embedCache[key]; ok && now.Sub(e.at) < embedCacheTTL && len(e.vec) > 0 {
		s.embedCacheMu.Unlock()
		return e.vec, true
	}
	if s.embedInflight == nil {
		s.embedInflight = make(map[string]*embedInflightCall)
	}
	if call, ok := s.embedInflight[key]; ok {
		s.embedCacheMu.Unlock()
		select {
		case <-call.done:
			return call.vec, len(call.vec) > 0
		case <-ctx.Done():
			return nil, false
		}
	}
	call := &embedInflightCall{done: make(chan struct{})}
	s.embedInflight[key] = call
	s.embedCacheMu.Unlock()

	// Cleanup runs exactly once whether the API call succeeds, fails, or context expires.
	finish := func(vec []float32) {
		call.vec = vec
		s.embedCacheMu.Lock()
		delete(s.embedInflight, key)
		close(call.done)
		s.embedCacheMu.Unlock()
	}

	if s.embedSem == nil {
		s.embedSem = make(chan struct{}, embedMaxConcurrent)
	}
	select {
	case s.embedSem <- struct{}{}:
		defer func() { <-s.embedSem }()
	case <-ctx.Done():
		finish(nil)
		return nil, false
	}

	var vecs [][]float32
	var err error
	if qe, ok := s.embedder.(QueryEmbedder); ok {
		vecs, err = qe.EmbedQuery(ctx, []string{q})
	} else {
		vecs, err = s.embedder.Embed(ctx, []string{q})
	}
	if err != nil || len(vecs) != 1 || len(vecs[0]) == 0 {
		finish(nil)
		return nil, false
	}
	vec := vecs[0]

	now = time.Now()
	s.embedCacheMu.Lock()
	if s.embedCache == nil {
		s.embedCache = make(map[string]embedCacheEntry)
	}
	if len(s.embedCache) >= embedCacheMaxEntries {
		for k, e := range s.embedCache {
			if now.Sub(e.at) >= embedCacheTTL {
				delete(s.embedCache, k)
			}
		}
		if len(s.embedCache) >= embedCacheMaxEntries {
			type kv struct {
				k  string
				at time.Time
			}
			all := make([]kv, 0, len(s.embedCache))
			for k, e := range s.embedCache {
				all = append(all, kv{k, e.at})
			}
			sort.Slice(all, func(i, j int) bool { return all[i].at.Before(all[j].at) })
			for i := 0; i < len(all)/4; i++ {
				delete(s.embedCache, all[i].k)
			}
		}
	}
	s.embedCache[key] = embedCacheEntry{vec: vec, at: now}
	call.vec = vec
	delete(s.embedInflight, key)
	close(call.done)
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

// --- query cleaning -------------------------------------------------------------------------

// queryStopPhrases are interrogative / filler phrases stripped before tokenization so generic
// words like "怎么" or "如何" neither dilute BM25 scoring nor trigger title heading boosts
// (e.g. a doc heading "怎么打包" should not match a query "录像回放怎么办").
// Longest phrases come first.
var queryStopPhrases = []string{
	"可不可以", "怎么办", "怎么样", "为什么", "是什么", "能不能", "有没有", "是不是",
	"怎么", "怎样", "如何", "什么", "为何", "哪些", "哪个", "哪里", "请问", "帮我", "帮忙",
	"一下", "一个", "这个", "那个", "可以", "能否", "是否", "应该", "需要", "关于", "对于",
	"时候", "东西", "问题", "方法", "具体", "直接",
}

// stripQueryFillers removes standalone filler phrases from a query. A phrase embedded in a
// meaningful compound is preserved (e.g. "使用方法" keeps 方法, "不需要" keeps 需要) so the
// global replacement cannot flip a query's meaning. Returns the original query when stripping
// would leave nothing (e.g. the query is literally "怎么办").
func stripQueryFillers(q string) string {
	out := q
	for _, p := range queryStopPhrases {
		out = replaceStopPhrase(out, p)
	}
	out = strings.TrimSpace(out)
	if out == "" {
		return q
	}
	return out
}

func replaceStopPhrase(s, phrase string) string {
	pr := []rune(phrase)
	sr := []rune(s)
	if len(pr) == 0 || len(sr) < len(pr) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(sr); {
		if i+len(pr) <= len(sr) && string(sr[i:i+len(pr)]) == phrase && !protectStopPhrase(sr, i, phrase) {
			b.WriteRune(' ')
			i += len(pr)
			continue
		}
		b.WriteRune(sr[i])
		i++
	}
	return b.String()
}

func protectStopPhrase(r []rune, idx int, phrase string) bool {
	var prev, next rune
	if idx > 0 {
		prev = r[idx-1]
	}
	if idx+len([]rune(phrase)) < len(r) {
		next = r[idx+len([]rune(phrase))]
	}
	switch phrase {
	case "需要":
		return prev == '不' || prev == '无' || next == '性'
	case "可以":
		return prev == '不' || prev == '还' || next == '性'
	case "方法":
		return prev == '用' || prev == '解' || prev == '做' || prev == '想' || prev == '办'
	case "一个":
		return prev == '第' || prev == '另' || prev == '每'
	case "什么":
		return prev == '没'
	}
	return false
}

// QueryTokensForSearch returns stopword-cleaned BM25 query tokens. Falls back to raw tokens when
// stripping leaves nothing tokenizable.
func QueryTokensForSearch(q string) string {
	cleaned := strings.TrimSpace(TokenizeForSearch(stripQueryFillers(q)))
	if cleaned == "" {
		return TokenizeForSearch(q)
	}
	return cleaned
}

// querySynonymGroups maps domain vocabulary across Chinese/English and common alternative
// wordings. If any term of a group is mentioned in the query, the remaining terms are appended
// to the BM25 query (and to the lexical coverage guard) so "报警推送怎么配" also finds docs that
// only say "告警通知"/"alarm notify". Groups are symmetric; keep them precise — generic words
// like "问题/方法" or overly broad English tokens ("key", "image") must not appear here.
var querySynonymGroups = [][]string{
	{"告警", "报警", "预警", "alarm", "alert"},
	{"发送", "发布", "触发", "send", "publish", "trigger"},
	{"推送", "通知", "notify", "notification"},
	{"部署", "上线", "发布", "deploy", "release"},
	{"端口", "port"},
	{"证书", "cert", "certificate"},
	{"网关", "gateway"},
	{"登录", "登陆", "login"},
	{"录像", "回放", "rtsp", "playback"},
	{"数据库", "postgres", "postgresql", "paradedb"},
	{"索引", "index"},
	{"缓存", "cache"},
	{"配置", "config", "configuration"},
	{"加密", "解密", "encrypt", "decrypt"},
	{"权限", "鉴权", "acl", "permission"},
	{"报错", "错误", "error"},
	{"密钥", "私钥", "privatekey"},
	{"日志", "log", "logs"},
	{"重启", "restart"},
	{"升级", "upgrade"},
}

func isCJKTerm(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// expansionTerms returns the synonym tokens triggered by the query (never including tokens that
// are already present in the cleaned query). CJK triggers match as substrings; Latin triggers
// must match a whole query token so "port" doesn't fire on "report"/"support".
func expansionTerms(query string) []string {
	cleaned := stripQueryFillers(query)
	lower := strings.ToLower(cleaned)
	if lower == "" {
		return nil
	}
	have := make(map[string]bool)
	for _, t := range strings.Fields(TokenizeForSearch(lower)) {
		have[t] = true
	}
	seen := make(map[string]bool)
	var out []string
	for _, group := range querySynonymGroups {
		matched := false
		for _, term := range group {
			if isCJKTerm(term) {
				if strings.Contains(lower, term) {
					matched = true
					break
				}
			} else if have[term] {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		for _, term := range group {
			for _, tok := range strings.Fields(TokenizeForSearch(term)) {
				if len([]rune(tok)) < 2 || have[tok] || seen[tok] || trailingGenericTerms[tok] {
					continue
				}
				seen[tok] = true
				out = append(out, tok)
			}
		}
	}
	return out
}

// BM25QueryTokens returns the stopword-cleaned BM25 tokens for the PRIMARY search. Synonym
// expansions are deliberately NOT included here: the BM25 index query ORs every token, so
// appending synonyms changes term statistics and dilutes the ranking of precise queries.
func BM25QueryTokens(q string) string {
	return QueryTokensForSearch(q)
}

// BM25ExpandedQueryTokens returns the primary tokens plus synonym expansions. It is used only as
// a recall fallback when the primary BM25 search returns too few candidates (e.g. the doc uses
// "告警通知" while the query says "报警推送").
func BM25ExpandedQueryTokens(q string) string {
	base := QueryTokensForSearch(q)
	exp := expansionTerms(q)
	if len(exp) == 0 {
		return base
	}
	return base + " " + strings.Join(exp, " ")
}

// trailingGenericTerms are bigrams/trigrams left over from colloquial phrasing that carry no
// retrieval signal even after phrase stripping (e.g. "出来" from "调不出来").
var trailingGenericTerms = map[string]bool{
	"出来": true, "不起": true, "起来": true, "下来": true, "上去": true, "不了": true, "得到": true,
	"知道": true, "觉得": true, "告诉": true, "看看": true, "试试": true, "的话": true, "这边": true,
	"那边": true, "这里": true, "那里": true, "现在": true, "已经": true, "还是": true, "或者": true,
	"但是": true, "因为": true, "所以": true, "如果": true, "然后": true, "就是": true, "只是": true,
	"不是": true, "没有": true, "以及": true, "进行": true, "通过": true, "使用": true, "这个": true,
	"那个": true, "我们": true, "你们": true, "他们": true, "自己": true, "时候": true, "东西": true,
}

// --- heading / lexical scoring ---------------------------------------------------------------

// headingTerms extracts unique multi-rune core query tokens (bigrams/trigrams/latin words) used
// for the title/ast_path boost. Single CJK unigrams and filler bigrams are skipped to avoid
// noisy matches.
func headingTerms(query string) []string {
	seen := make(map[string]bool)
	var terms []string
	for _, t := range strings.Fields(QueryTokensForSearch(query)) {
		if len([]rune(t)) < 2 || seen[t] || trailingGenericTerms[t] {
			continue
		}
		seen[t] = true
		terms = append(terms, t)
	}
	return terms
}

// coreTerms is headingTerms plus synonym expansions: the set used by the lexical precision guard
// so a candidate that only matches a synonym ("报警" for query "告警") is not treated as noise.
func coreTerms(query string) []string {
	terms := headingTerms(query)
	seen := make(map[string]bool, len(terms))
	for _, t := range terms {
		seen[t] = true
	}
	for _, t := range expansionTerms(query) {
		if !seen[t] {
			seen[t] = true
			terms = append(terms, t)
		}
	}
	return terms
}

// lexicalMatchCounts counts how many original query terms appear in the hit's heading
// (title+ast_path) and how many core (original + synonyms) terms appear in its full text.
func lexicalMatchCounts(h SearchHit, headTerms, lexTerms []string) (headMatched, contentMatched int) {
	if len(lexTerms) == 0 {
		return 0, 0
	}
	head := strings.ToLower(h.Title + " " + h.ASTPath)
	body := strings.ToLower(head + " " + h.Snippet)
	for _, t := range headTerms {
		if strings.Contains(head, t) {
			headMatched++
		}
	}
	for _, t := range lexTerms {
		if strings.Contains(body, t) {
			contentMatched++
		}
	}
	return headMatched, contentMatched
}

// candidateScore combines RRF ranks with a heading boost and a lexical precision guard.
//   - heading boost: up to +20% when original query terms appear in title/ast_path
//     (e.g. heading "边缘模拟告警接口")
//   - lexical guard: a BM25-only candidate (not present in vector results) that contains none of
//     the core query terms (incl. synonyms) in its text is demoted — it only matched leftover
//     unigrams/fillers.
//   - concept completeness: when a multi-concept query has a candidate matching every concept
//     (exact term or proximity-verified domain synonym, e.g. 发送告警 -> 通道发布告警成功), that
//     candidate gets a strong boost so a high-frequency partial match (e.g. a screenshot list that
//     only repeats 卫健委/告警) cannot beat the chunk that actually answers all parts of the query.
func candidateScore(rBM25, rVec, headMatched, contentMatched, nHeadTerms, nCoreTerms, conceptMatched, conceptCount int) float64 {
	score := 0.0
	if rBM25 > 0 {
		score += 1.0 / (searchFusionK + float64(rBM25))
	}
	if rVec > 0 {
		score += 1.0 / (searchFusionK + float64(rVec))
	}
	if nHeadTerms > 0 && headMatched > 0 {
		coverage := float64(headMatched) / float64(nHeadTerms)
		score *= 1.0 + searchHeadingBoost*coverage
	}
	if rBM25 > 0 && rVec == 0 {
		if contentMatched == 0 && nCoreTerms >= 2 {
			score *= lexicalNoOverlapPenalty
		} else if conceptCount >= 2 && conceptMatched == 0 {
			// A single synonym somewhere in the text (e.g. "发布" in a packaging guide) can
			// satisfy the raw core-term guard; still demote BM25-only hits that cover none of
			// the query concepts.
			score *= lexicalNoOverlapPenalty
		}
	}
	score *= conceptCoverageFactor(conceptMatched, conceptCount)
	return score
}

// conceptCoverageFactor rewards candidates that cover every concept of a multi-concept query.
// Partial matches keep a mild decay; a full match gets a 2.25x boost, which is enough to beat a
// stronger RRF score from a candidate that misses one query concept (e.g. a vector-only hit).
func conceptCoverageFactor(matched, total int) float64 {
	if total < 2 {
		return 1.0
	}
	if matched >= total {
		return 2.25
	}
	// Partial coverage stays neutral: a small reward here perturbs near-tied
	// hybrid scores and caused unrelated docs to flip ahead of the expected top1.
	return 1.0
}

// queryConcept is one semantic unit of a query. Exact variants match anywhere in the hit text;
// synonyms (domain vocabulary swaps such as 发送 -> 发布/触发) must appear near another concept's
// variant so an unrelated "手册未发布 … 告警表" sentence does not count as "发送告警".
type queryConcept struct {
	exact    []string
	synonyms []string
}

const conceptProximityWindowBytes = 24 // ~8 CJK characters in UTF-8

// queryConcepts splits a cleaned query into semantic units:
//   - synonym-group triggers in a field become concepts (e.g. "报警推送" -> alarm + push)
//   - remaining non-filler segments become exact concepts (e.g. "卫健委")
//
// Synonyms are emitted only in the query language (CJK triggers -> CJK synonyms) so English code
// identifiers like publish.do in an MQTT chunk do not accidentally satisfy a Chinese 发送 concept.
func queryConcepts(query string) []queryConcept {
	cleaned := strings.TrimSpace(stripQueryFillers(query))
	fields := strings.Fields(cleaned)
	if len(fields) == 0 {
		return nil
	}
	var out []queryConcept
	seen := make(map[string]bool)
	add := func(c queryConcept) {
		c.exact = uniqueStrings(c.exact)
		c.synonyms = uniqueStrings(c.synonyms)
		if len(c.exact) == 0 && len(c.synonyms) == 0 {
			return
		}
		key := strings.Join(c.exact, "|") + "#" + strings.Join(c.synonyms, "|")
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, c)
	}
	for _, field := range fields {
		lower := strings.ToLower(field)
		fieldHasCJK := isCJKTerm(lower)
		matchedGroups := make([]int, 0, 2)
		for gi, group := range querySynonymGroups {
			for _, term := range group {
				lt := strings.ToLower(term)
				if isCJKTerm(lt) {
					if strings.Contains(lower, lt) {
						matchedGroups = append(matchedGroups, gi)
						break
					}
				} else if containsLatinToken(lower, lt) {
					matchedGroups = append(matchedGroups, gi)
					break
				}
			}
		}
		if len(matchedGroups) == 0 {
			if len([]rune(lower)) >= 2 && !trailingGenericTerms[lower] {
				add(queryConcept{exact: []string{lower}})
			}
			continue
		}
		residual := lower
		for _, gi := range matchedGroups {
			group := querySynonymGroups[gi]
			var c queryConcept
			for _, term := range group {
				lt := strings.ToLower(term)
				if isCJKTerm(lt) {
					if strings.Contains(lower, lt) {
						c.exact = append(c.exact, lt)
					} else if fieldHasCJK {
						c.synonyms = append(c.synonyms, lt)
					}
				} else if containsLatinToken(lower, lt) {
					c.exact = append(c.exact, lt)
				} else if !fieldHasCJK {
					c.synonyms = append(c.synonyms, lt)
				}
			}
			add(c)
			for _, term := range group {
				lt := strings.ToLower(term)
				if isCJKTerm(lt) {
					residual = strings.ReplaceAll(residual, lt, " ")
				} else {
					residual = replaceLatinToken(residual, lt, " ")
				}
			}
		}
		for _, seg := range strings.FieldsFunc(residual, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}) {
			if len([]rune(seg)) >= 2 && !trailingGenericTerms[seg] {
				add(queryConcept{exact: []string{seg}})
			}
		}
	}
	return out
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func containsLatinToken(text, token string) bool {
	if token == "" {
		return false
	}
	for _, part := range strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-'
	}) {
		if part == token {
			return true
		}
	}
	return false
}

func replaceLatinToken(text, token, repl string) string {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-'
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f == token {
			continue
		}
		out = append(out, f)
	}
	return strings.Join(out, " ")
}

func conceptMatched(text string, c queryConcept, others []string) bool {
	if containsAnyString(text, c.exact) {
		return true
	}
	if len(c.synonyms) == 0 {
		return false
	}
	if len(others) == 0 {
		return containsAnyString(text, c.synonyms)
	}
	return containsNearAny(text, c.synonyms, others, conceptProximityWindowBytes)
}

func containsAnyString(text string, needles []string) bool {
	for _, n := range needles {
		if n != "" && strings.Contains(text, n) {
			return true
		}
	}
	return false
}

func containsNearAny(text string, needles, others []string, window int) bool {
	for _, n := range needles {
		if n == "" {
			continue
		}
		start := 0
		for {
			idx := strings.Index(text[start:], n)
			if idx < 0 {
				break
			}
			pos := start + idx
			lo := pos - window
			if lo < 0 {
				lo = 0
			}
			hi := pos + len(n) + window
			if hi > len(text) {
				hi = len(text)
			}
			windowText := text[lo:hi]
			for _, o := range others {
				if o != "" && o != n && strings.Contains(windowText, o) {
					return true
				}
			}
			start = pos + 1
		}
	}
	return false
}

func conceptMatchCount(h SearchHit, concepts []queryConcept) int {
	if len(concepts) == 0 {
		return 0
	}
	text := strings.ToLower(h.Title + " " + h.ASTPath + " " + h.Snippet)
	variants := make([][]string, len(concepts))
	for i, c := range concepts {
		variants[i] = append(append([]string(nil), c.exact...), c.synonyms...)
	}
	matched := 0
	for i, c := range concepts {
		var others []string
		for j := range concepts {
			if j == i {
				continue
			}
			others = append(others, variants[j]...)
		}
		if conceptMatched(text, c, others) {
			matched++
		}
	}
	return matched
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
// queryDim enables the typed expression path that can use the HNSW index (currently 1536);
// other dimensions keep the untyped vector ordering.
func (s *Service) fetchVectorCandidates(ctx context.Context, tenantID uuid.UUID, readableSpaces []uuid.UUID, queryVecLit, embedSpace, tierFilter string, queryDim int, iterative bool, limit int) ([]SearchHit, error) {
	var hits []SearchHit
	err := s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		if iterative {
			_, _ = tx.Exec(ctx, `SET LOCAL hnsw.iterative_scan = relaxed_order`)
		}
		selectExpr := `(e.embedding <=> $2::vector)`
		extraFilter := ``
		if queryDim == 1536 {
			selectExpr = `(e.embedding::vector(1536) <=> $2::vector(1536))`
			extraFilter = ` AND vector_dims(e.embedding) = 1536`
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
			       ac.start_line, ac.end_line, ac.raw_content, `+selectExpr+` AS dist
			FROM authorized_chunks ac
			JOIN chunk_embeddings e ON e.chunk_id = ac.id AND e.embedding_space = $3
			WHERE TRUE`+extraFilter+`
			ORDER BY `+selectExpr+`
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
	lexTerms := coreTerms(query)
	concepts := queryConcepts(query)
	cands := make([]*fusedCandidate, 0, len(order))
	for _, id := range order {
		f := byID[id]
		headMatched, contentMatched := lexicalMatchCounts(f.hit, terms, lexTerms)
		conceptMatched := conceptMatchCount(f.hit, concepts)
		f.score = candidateScore(f.rBM25, f.rVec, headMatched, contentMatched, len(terms), len(lexTerms), conceptMatched, len(concepts))
		f.hit.Score = f.score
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

// rankBM25Hits orders BM25-only candidates (vector branch unavailable or timed out) with the
// same heading boost and lexical precision guard used by hybrid fusion. Source stays "bm25".
func rankBM25Hits(hits []SearchHit, query string, topK int) []SearchHit {
	if len(hits) == 0 {
		return nil
	}
	if len(hits) == 1 {
		out := make([]SearchHit, 1)
		copy(out, hits)
		return out
	}
	terms := headingTerms(query)
	lexTerms := coreTerms(query)
	concepts := queryConcepts(query)
	cands := make([]fusedCandidate, len(hits))
	for i := range hits {
		h := hits[i]
		headMatched, contentMatched := lexicalMatchCounts(h, terms, lexTerms)
		conceptMatched := conceptMatchCount(h, concepts)
		sc := candidateScore(i+1, 0, headMatched, contentMatched, len(terms), len(lexTerms), conceptMatched, len(concepts))
		h.Score = sc
		cands[i] = fusedCandidate{hit: h, score: sc, rBM25: i + 1}
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].score != cands[j].score {
			return cands[i].score > cands[j].score
		}
		return cands[i].rBM25 < cands[j].rBM25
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

// lightweightRerank is a zero-network local reranker: it only reorders near-tied candidates
// (within 0.5% of their group leader) using exact heading phrase, term coverage and adjacent-term
// proximity. Far-apart scores keep the fused order, so this improves ambiguous tie cases without
// destabilising strong Top1 hits or adding an external model round-trip.
func lightweightRerank(query string, hits []SearchHit) []SearchHit {
	if len(hits) <= 1 || strings.TrimSpace(stripQueryFillers(query)) == "" {
		return hits
	}
	out := append([]SearchHit(nil), hits...)
	for i := 0; i < len(out)-1; {
		if out[i].Score <= 0 {
			break
		}
		floor := out[i].Score * (1 - localRerankTieBand)
		j := i + 1
		for j < len(out) && out[j].Score >= floor {
			j++
		}
		if j-i > 1 {
			sub := append([]SearchHit(nil), out[i:j]...)
			sort.SliceStable(sub, func(a, b int) bool {
				sa, sb := localRerankScore(query, sub[a]), localRerankScore(query, sub[b])
				if sa != sb {
					return sa > sb
				}
				return false
			})
			copy(out[i:j], sub)
		}
		i = j
	}
	return out
}

func localRerankScore(query string, h SearchHit) float64 {
	cleaned := strings.ToLower(strings.Join(strings.Fields(stripQueryFillers(query)), " "))
	if cleaned == "" {
		return 0
	}
	compactQ := strings.ReplaceAll(cleaned, " ", "")
	head := h.Title + " " + h.ASTPath
	body := head + " " + h.Snippet
	score := 0.0
	if len([]rune(compactQ)) >= 3 {
		if strings.Contains(compactSearchText(head), compactQ) {
			score += 1.0
		}
		if strings.Contains(compactSearchText(h.Snippet), compactQ) {
			score += 0.2
		}
	}
	terms := headingTerms(query)
	if len(terms) > 0 {
		hm, cm := lexicalMatchCounts(h, terms, terms)
		score += 0.35*float64(hm)/float64(len(terms)) + 0.25*float64(cm)/float64(len(terms))
	}
	if len(terms) >= 2 {
		lowerBody := strings.ToLower(body)
		adjacent := 0
		for i := 0; i < len(terms)-1; i++ {
			if containsNearAny(lowerBody, []string{terms[i]}, []string{terms[i+1]}, 64) {
				adjacent++
			}
		}
		score += 0.35 * float64(adjacent) / float64(len(terms)-1)
	}
	return score
}

func compactSearchText(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// truncateBM25Hits keeps the top-K BM25-only hits in their original order.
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

// shouldFallbackAutoScope decides whether a space-scoped result set is too weak to trust on its
// own. Besides empty results, a single hit or a top RRF score below the lexical-penalty floor
// triggers a broad fallback so a named space never hides a strong answer in another space.
func shouldFallbackAutoScope(hits []SearchHit) bool {
	if len(hits) < 2 {
		return true
	}
	return hits[0].Score > 0 && hits[0].Score < 0.012
}

// mergeBroadWithScoped puts the broad fallback hits first and appends scoped hits that the broad
// pass did not already return, deduplicated by chunk (or document+line range when chunk is empty).
func mergeBroadWithScoped(broad, scoped []SearchHit, topK int) []SearchHit {
	seen := make(map[string]bool, len(broad)+len(scoped))
	key := func(h SearchHit) string {
		if h.ChunkID != uuid.Nil {
			return h.ChunkID.String()
		}
		return fmt.Sprintf("%s:%d:%d", h.DocumentID, h.StartLine, h.EndLine)
	}
	out := make([]SearchHit, 0, len(broad)+len(scoped))
	for _, h := range broad {
		k := key(h)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, h)
	}
	for _, h := range scoped {
		k := key(h)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, h)
	}
	if topK > 0 && len(out) > topK {
		out = out[:topK]
	}
	return out
}

// --- auto space routing ---------------------------------------------------------------------

var spaceSlugGenericParts = map[string]bool{
	"space": true, "public": true, "private": true, "default": true, "docs": true,
	"blog": true, "root": true, "main": true, "demo": true, "test": true,
}

// normalizeSpaceKey lowercases and drops spaces / punctuation so "Clash Verge" matches "clashverge".
func normalizeSpaceKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// spaceSlugKeys returns distinctive latin tokens of a slug (len >= 4, not generic).
// E.g. "xingyu-war-room-log" -> ["xingyu", "room"]; "卫健委-65" -> nil.
func spaceSlugKeys(slug string) []string {
	var keys []string
	for _, part := range strings.FieldsFunc(strings.ToLower(slug), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if len([]rune(part)) >= 4 && !spaceSlugGenericParts[part] {
			keys = append(keys, part)
		}
	}
	return keys
}

// spaceMetas returns cached space name/slug metadata for the given space IDs, loading misses
// from the spaces table in one query.
func (s *Service) spaceMetas(ctx context.Context, tenantID uuid.UUID, ids []uuid.UUID) map[uuid.UUID]spaceMetaCacheEntry {
	now := time.Now()
	out := make(map[uuid.UUID]spaceMetaCacheEntry, len(ids))
	var missing []uuid.UUID
	s.spaceMetaMu.Lock()
	for _, id := range ids {
		if e, ok := s.spaceMetaCache[id]; ok && now.Sub(e.at) < spaceMetaCacheTTL && e.name != "" {
			out[id] = e
		} else {
			missing = append(missing, id)
		}
	}
	s.spaceMetaMu.Unlock()
	if len(missing) == 0 || s.appPool == nil {
		return out
	}
	_ = s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, name, slug FROM spaces
			WHERE id = ANY($1::uuid[]) AND deleted_at IS NULL
		`, missing)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var name, slug string
			if rows.Scan(&id, &name, &slug) != nil {
				continue
			}
			e := spaceMetaCacheEntry{name: name, slug: slug, at: now}
			out[id] = e
			s.spaceMetaMu.Lock()
			if s.spaceMetaCache == nil || len(s.spaceMetaCache) >= spaceMetaCacheMax {
				s.spaceMetaCache = make(map[uuid.UUID]spaceMetaCacheEntry)
			}
			s.spaceMetaCache[id] = e
			s.spaceMetaMu.Unlock()
		}
		return rows.Err()
	})
	return out
}

// autoScopeSpaces returns the readable spaces whose name or distinctive slug token is explicitly
// mentioned in the query (e.g. query "卫健委 告警 发送" -> the 卫健委 space; "xingyu 部署" ->
// xingyu spaces). An empty result means "no explicit space mention — search everything".
// Only spaces already in the caller's readable set are ever returned (ACL boundary unchanged).
func (s *Service) autoScopeSpaces(ctx context.Context, tenantID uuid.UUID, readable []uuid.UUID, query string) []uuid.UUID {
	if len(readable) <= 1 {
		return nil
	}
	nq := normalizeSpaceKey(query)
	if len([]rune(nq)) < 2 {
		return nil
	}
	metas := s.spaceMetas(ctx, tenantID, readable)
	var out []uuid.UUID
	for _, id := range readable {
		m, ok := metas[id]
		if !ok {
			continue
		}
		nameKey := normalizeSpaceKey(m.name)
		hit := len([]rune(nameKey)) >= 2 && strings.Contains(nq, nameKey)
		if !hit {
			for _, key := range spaceSlugKeys(m.slug) {
				if strings.Contains(nq, key) {
					hit = true
					break
				}
			}
		}
		if hit {
			out = append(out, id)
		}
	}
	return out
}

// embedCacheStats is exposed for tests.
func (s *Service) embedCacheSize() int {
	s.embedCacheMu.Lock()
	defer s.embedCacheMu.Unlock()
	return len(s.embedCache)
}

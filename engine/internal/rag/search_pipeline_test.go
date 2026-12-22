package rag

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeEmbedder struct {
	calls int32
	vec   []float32
}

func (f *fakeEmbedder) Enabled() bool   { return true }
func (f *fakeEmbedder) ModelID() string { return "fake-model" }
func (f *fakeEmbedder) SpaceID() string { return "fake-space" }
func (f *fakeEmbedder) Dimension() int  { return len(f.vec) }
func (f *fakeEmbedder) Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	atomic.AddInt32(&f.calls, 1)
	out := make([][]float32, len(inputs))
	for i := range inputs {
		out[i] = append([]float32(nil), f.vec...)
	}
	return out, nil
}

func TestEmbedQueryCached(t *testing.T) {
	fe := &fakeEmbedder{vec: []float32{0.1, 0.2, 0.3}}
	s := &Service{embedder: fe}
	newSearchCaches(s)

	v1, cached := s.embedQueryCached(context.Background(), "卫健委 告警")
	if len(v1) != 3 || cached {
		t.Fatalf("first embed should call API: vec=%v cached=%v", v1, cached)
	}
	v2, cached := s.embedQueryCached(context.Background(), "卫健委 告警")
	if len(v2) != 3 || !cached {
		t.Fatalf("second embed should hit cache: vec=%v cached=%v", v2, cached)
	}
	if got := atomic.LoadInt32(&fe.calls); got != 1 {
		t.Fatalf("expected 1 embedder API call, got %d", got)
	}
	_, _ = s.embedQueryCached(context.Background(), "另一条查询")
	if got := atomic.LoadInt32(&fe.calls); got != 2 {
		t.Fatalf("different query must miss cache, got %d calls", got)
	}
	if s.embedCacheSize() != 2 {
		t.Fatalf("expected cache size 2, got %d", s.embedCacheSize())
	}
}

func TestFuseHybridHitsHeadingBoostFlipsRank(t *testing.T) {
	chunkLog := uuid.New()
	chunkManual := uuid.New()
	docID := uuid.New()
	spID := uuid.New()

	// Near-tie: chunkLog ranks 1st in BM25, chunkManual ranks 2nd (same in vector).
	// Without boost, chunkLog wins; the manual's ast_path matches "告警" so heading boost flips it.
	bm25 := []SearchHit{
		{ChunkID: chunkLog, DocumentID: docID, SpaceID: spID, Title: "卫健委平台交接原稿汇编", ASTPath: "第一部分 > 2. 接手后的工作 > 2.9 12-21", Snippet: "日志", Score: 2.9},
		{ChunkID: chunkManual, DocumentID: docID, SpaceID: spID, Title: "卫健委平台交接原稿汇编", ASTPath: "六 > 5. 边缘模拟告警接口（验证全链路）", Snippet: "curl ...", Score: 2.8},
	}
	vec := []SearchHit{
		{ChunkID: chunkLog, DocumentID: docID, SpaceID: spID, Title: "卫健委平台交接原稿汇编", ASTPath: "第一部分 > 2. 接手后的工作 > 2.9 12-21"},
		{ChunkID: chunkManual, DocumentID: docID, SpaceID: spID, Title: "卫健委平台交接原稿汇编", ASTPath: "六 > 5. 边缘模拟告警接口（验证全链路）"},
	}
	// Sanity: without boost terms, BM25-first hit wins.
	noBoost := fuseHybridHits(bm25, vec, "zzz", 2)
	if noBoost[0].ChunkID != chunkLog {
		t.Fatalf("without heading match expected BM25-first hit first, got %s", noBoost[0].ChunkID)
	}

	got := fuseHybridHits(bm25, vec, "卫健委 告警 发送", 2)
	if len(got) != 2 {
		t.Fatalf("expected 2 hits, got %d", len(got))
	}
	if got[0].ChunkID != chunkManual {
		t.Fatalf("heading match should outrank log chunk, got first=%s", got[0].ChunkID)
	}
	if got[0].Source != "hybrid" || !got[0].SnippetComplete {
		t.Fatalf("fused hit must be hybrid + snippet_complete: %+v", got[0])
	}
	if got[1].ChunkID != chunkLog {
		t.Fatalf("expected log chunk second, got %s", got[1].ChunkID)
	}
}

func TestFuseHybridHitsUnionAndTopK(t *testing.T) {
	docID := uuid.New()
	spID := uuid.New()
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	bm25 := []SearchHit{{ChunkID: a, DocumentID: docID, SpaceID: spID}, {ChunkID: b, DocumentID: docID, SpaceID: spID}}
	vec := []SearchHit{{ChunkID: b, DocumentID: docID, SpaceID: spID}, {ChunkID: c, DocumentID: docID, SpaceID: spID}}

	got := fuseHybridHits(bm25, vec, "", 2)
	if len(got) != 2 {
		t.Fatalf("topK=2 should cap output, got %d", len(got))
	}
	if got[0].ChunkID != b {
		t.Fatalf("hit present in both lists should rank first (RRF), got %s", got[0].ChunkID)
	}
	all := fuseHybridHits(bm25, vec, "", 10)
	if len(all) != 3 {
		t.Fatalf("union should contain 3 unique chunks, got %d", len(all))
	}
}

func TestHeadingTermsAndTruncateBM25(t *testing.T) {
	terms := headingTerms("卫健委 告警 发送")
	joined := strings.Join(terms, ",")
	for _, want := range []string{"卫健委", "告警", "发送"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected heading term %q in %q", want, joined)
		}
	}
	for _, term := range terms {
		if len([]rune(term)) < 2 {
			t.Fatalf("single-rune term leaked into heading terms: %q", term)
		}
	}

	hits := []SearchHit{{ChunkID: uuid.New()}, {ChunkID: uuid.New()}, {ChunkID: uuid.New()}}
	if got := truncateBM25Hits(hits, 2); len(got) != 2 || got[0].ChunkID != hits[0].ChunkID {
		t.Fatalf("truncateBM25Hits broken: %+v", got)
	}
	if got := truncateBM25Hits(hits, 0); len(got) != 3 {
		t.Fatalf("topK=0 should keep all, got %d", len(got))
	}
}

func TestQueryFillersStripped(t *testing.T) {
	toks := QueryTokensForSearch("录像回放 调不出来 怎么办")
	for _, bad := range []string{"怎么", "么办", "怎么办"} {
		if strings.Contains(" "+toks+" ", " "+bad+" ") {
			t.Fatalf("filler token %q leaked into BM25 query: %s", bad, toks)
		}
	}
	for _, good := range []string{"录像", "回放", "调不"} {
		if !strings.Contains(toks, good) {
			t.Fatalf("core token %q missing from BM25 query: %s", good, toks)
		}
	}
	// Heading terms must not carry fillers either.
	for _, term := range headingTerms("录像回放 调不出来 怎么办") {
		if term == "怎么" || term == "么办" || term == "怎么办" || term == "出来" {
			t.Fatalf("filler term %q leaked into heading terms", term)
		}
	}
	// A query made only of fillers falls back to raw tokens instead of returning empty.
	if got := QueryTokensForSearch("怎么办"); got == "" {
		t.Fatalf("all-filler query must fall back to raw tokens")
	}
}

func TestRankBM25HitsPrecisionGuardAndHeadingBoost(t *testing.T) {
	spID := uuid.New()
	noise := uuid.New()
	good := uuid.New()
	heading := uuid.New()

	// noise: BM25 rank 1 but only contains leftover filler (no core query term).
	// good: BM25 rank 2, contains "边缘"/"告警" in body only.
	// heading: BM25 rank 3, has the terms in ast_path (heading).
	hits := []SearchHit{
		{ChunkID: noise, SpaceID: spID, Title: "打包发布指南", ASTPath: "场景四：镜像包", Snippet: "怎么打包、怎么部署更新镜像", Source: "bm25"},
		{ChunkID: good, SpaceID: spID, Title: "运维手册", ASTPath: "六 > 排障", Snippet: "在边缘调用模拟告警接口即可验证全链路", Source: "bm25"},
		{ChunkID: heading, SpaceID: spID, Title: "运维手册", ASTPath: "六 > 5. 边缘模拟告警接口（验证全链路）", Snippet: "curl http://edge/16084/alarm", Source: "bm25"},
	}
	got := rankBM25Hits(hits, "录像回放 怎么触发边缘模拟告警", 3)
	if len(got) != 3 {
		t.Fatalf("expected 3 hits, got %d", len(got))
	}
	if got[0].ChunkID != heading {
		t.Fatalf("heading hit should rank first after boost, got %s", got[0].ChunkID)
	}
	if got[2].ChunkID != noise {
		t.Fatalf("noise hit (zero core-term overlap) should be demoted to last, got %s (order: %v)", got[2].ChunkID, []uuid.UUID{got[0].ChunkID, got[1].ChunkID, got[2].ChunkID})
	}
	for _, h := range got {
		if h.Source != "bm25" {
			t.Fatalf("rankBM25Hits must keep source=bm25, got %q", h.Source)
		}
	}
}

func TestFuseHybridHitsPenalizesBM25OnlyNoise(t *testing.T) {
	spID := uuid.New()
	noise, vecOnly := uuid.New(), uuid.New()
	bm25 := []SearchHit{
		{ChunkID: noise, SpaceID: spID, Title: "打包指南", ASTPath: "怎么打包", Snippet: "怎么加固与部署"},
		{ChunkID: vecOnly, SpaceID: spID, Title: "告警手册", ASTPath: "排障", Snippet: "边缘模拟告警接口"},
	}
	// Vector list contains a semantically relevant chunk that has no lexical overlap with the query.
	vec := []SearchHit{
		{ChunkID: uuid.New(), SpaceID: spID, Title: "录像回放指南", ASTPath: "回放", Snippet: "rtsp 拉流失败"},
	}
	got := fuseHybridHits(bm25, vec, "录像回放怎么做", 3)
	if got[0].ChunkID == noise {
		t.Fatalf("BM25-only noise hit with zero core overlap must not outrank relevant hits: %+v", got[0])
	}
	// Vector-only hit is not penalized by the lexical guard.
	foundVec := false
	for _, h := range got {
		if h.ChunkID == vec[0].ChunkID {
			foundVec = true
		}
	}
	if !foundVec {
		t.Fatalf("vector-only hit should remain in results")
	}
}

func TestFuseHybridHitsFullConceptCoverageBeatsPartialLexicalFrequency(t *testing.T) {
	query := "卫健委 告警 发送"
	concepts := queryConcepts(query)
	if len(concepts) != 3 {
		t.Fatalf("expected 3 query concepts (卫健委/告警/发送), got %d: %+v", len(concepts), concepts)
	}
	if got := conceptCoverageFactor(2, 3); got != 1.0 {
		t.Fatalf("partial coverage must stay neutral to avoid flipping near-tied hits, got %v", got)
	}

	spID := uuid.New()
	wrong := SearchHit{
		ChunkID: uuid.New(), SpaceID: spID,
		Title: "卫健委平台交接原稿汇编（2026-12-21）", ASTPath: "23.3 13 张截图",
		Snippet: "01 告警事件列表 10 条；07 中心告警详情弹窗；11 中心告警弹窗；12 边缘告警弹窗",
	}
	// Contains both 告警 and 发布, but in unrelated clauses far apart: must NOT count as 发送告警.
	incidental := SearchHit{
		ChunkID: uuid.New(), SpaceID: spID,
		Title: "卫健委平台交接原稿汇编（2026-12-21）", ASTPath: "5. 当时遗留（现状见台账六）",
		Snippet: "P1：两张告警表膨胀；首页 countToOrgVo 全表 group by 慢；24 个 504 节点待确认；京西离线；NVR-240 硬盘；证书未重签。P3：手册未发布；reports 中间 docx 待清理。",
	}
	filler := SearchHit{ChunkID: uuid.New(), SpaceID: spID, Title: "卫健委平台交接原稿汇编", ASTPath: "7. 对接人", Snippet: "告警表联系人"}
	answer := SearchHit{
		ChunkID: uuid.New(), SpaceID: spID,
		Title: "丰台卫健委视频安防综合治理平台运维与交接手册（综合版）", ASTPath: "六、通用原理与排障 > 5. 边缘模拟告警接口（验证全链路）",
		Snippet: "在边缘 16084 调 channelAlarm.do；通道发布告警成功；验完立刻 remove",
	}

	if got := conceptMatchCount(incidental, concepts); got != 2 {
		t.Fatalf("incidental mention (发布 far from 告警) must cover only 2/3 concepts, got %d", got)
	}
	if got := conceptMatchCount(answer, concepts); got != 3 {
		t.Fatalf("answer chunk (发布告警 adjacent) must cover all 3 concepts, got %d", got)
	}

	// BM25 ranks incidental #1 and answer #4; the vector branch ranks the screenshot list #1.
	bm25 := []SearchHit{incidental, wrong, filler, answer}
	vec := []SearchHit{wrong}
	got := fuseHybridHits(bm25, vec, query, 4)
	if len(got) != 4 {
		t.Fatalf("expected 4 hits, got %d", len(got))
	}
	if got[0].ChunkID != answer.ChunkID {
		t.Fatalf("full-concept answer must outrank partial screenshot list, got first=%s (%s)", got[0].ChunkID, got[0].ASTPath)
	}
}

func TestSynonymExpansion(t *testing.T) {
	// Primary BM25 tokens stay precise: synonyms must NOT be appended here, otherwise the OR
	// query picks up extra low-signal terms that reshuffle the top results.
	primary := " " + BM25QueryTokens("报警推送怎么配置") + " "
	for _, bad := range []string{"告警", "通知", "config", "怎么"} {
		if strings.Contains(primary, " "+bad+" ") {
			t.Fatalf("primary BM25 tokens must not contain %q: %s", bad, primary)
		}
	}
	// Expanded tokens are the recall fallback and carry the synonym terms.
	toks := " " + BM25ExpandedQueryTokens("报警推送怎么配置") + " "
	for _, want := range []string{"告警", "通知", "config"} {
		if !strings.Contains(toks, " "+want+" ") {
			t.Fatalf("expected synonym %q in expanded BM25 tokens: %s", want, toks)
		}
	}
	for _, bad := range []string{"怎么"} {
		if strings.Contains(toks, " "+bad+" ") {
			t.Fatalf("filler %q leaked into expanded BM25 tokens: %s", bad, toks)
		}
	}
	// Latin trigger must match a whole query token: "report"/"deployment" must NOT fire "deploy".
	noTrigger := " " + BM25ExpandedQueryTokens("report deployment") + " "
	for _, bad := range []string{"部署", "上线", "deploy"} {
		if strings.Contains(noTrigger, " "+bad+" ") {
			t.Fatalf("latin trigger %q falsely fired: %s", bad, noTrigger)
		}
	}
	// coreTerms (used by the coverage guard) includes synonyms; headingTerms does not.
	core := coreTerms("报警")
	hasSyn := false
	for _, term := range core {
		if term == "告警" {
			hasSyn = true
		}
	}
	if !hasSyn {
		t.Fatalf("coreTerms must include synonym 告警, got %v", core)
	}
	for _, term := range headingTerms("报警") {
		if term == "告警" || term == "alarm" {
			t.Fatalf("headingTerms must stay original-only, got %q", term)
		}
	}
	// Synonym match in body must satisfy the precision guard (not treated as noise).
	spID := uuid.New()
	synDoc := SearchHit{ChunkID: uuid.New(), SpaceID: spID, Title: "运维手册", ASTPath: "告警", Snippet: "报警接口调用说明"}
	noiseDoc := SearchHit{ChunkID: uuid.New(), SpaceID: spID, Title: "杂项", ASTPath: "其他", Snippet: "无关内容"}
	hm, cm := lexicalMatchCounts(synDoc, headingTerms("告警 发送"), coreTerms("告警 发送"))
	if hm == 0 || cm == 0 {
		t.Fatalf("synonym-matched doc should match head/content terms: hm=%d cm=%d", hm, cm)
	}
	if _, cm := lexicalMatchCounts(noiseDoc, headingTerms("告警 发送"), coreTerms("告警 发送")); cm != 0 {
		t.Fatalf("noise doc must have zero core-term overlap, got %d", cm)
	}
}

func TestAutoScopeSpacesNameAndSlug(t *testing.T) {
	now := time.Now()
	spWS := uuid.New()
	spXY := uuid.New()
	spXYLog := uuid.New()
	spOther := uuid.New()
	s := &Service{}
	newSearchCaches(s)
	s.spaceMetaCache[spWS] = spaceMetaCacheEntry{name: "卫健委", slug: "卫健委-65", at: now}
	s.spaceMetaCache[spXY] = spaceMetaCacheEntry{name: "xingyu", slug: "xingyu", at: now}
	s.spaceMetaCache[spXYLog] = spaceMetaCacheEntry{name: "作战实验室 · 自动记录", slug: "xingyu-war-room-log", at: now}
	s.spaceMetaCache[spOther] = spaceMetaCacheEntry{name: "Clash Verge", slug: "clash-verge-62", at: now}
	readable := []uuid.UUID{spWS, spXY, spXYLog, spOther}

	got := s.autoScopeSpaces(context.Background(), uuid.New(), readable, "卫健委 告警 发送")
	if len(got) != 1 || got[0] != spWS {
		t.Fatalf("expected 卫健委 space only, got %v", got)
	}
	got = s.autoScopeSpaces(context.Background(), uuid.New(), readable, "xingyu 引擎 部署 端口")
	if len(got) != 2 {
		t.Fatalf("expected both xingyu spaces, got %v", got)
	}
	got = s.autoScopeSpaces(context.Background(), uuid.New(), readable, "clash verge 日志")
	if len(got) != 1 || got[0] != spOther {
		t.Fatalf("expected Clash Verge space, got %v", got)
	}
	got = s.autoScopeSpaces(context.Background(), uuid.New(), readable, "录像回放 调不出来")
	if len(got) != 0 {
		t.Fatalf("no space mentioned -> no auto scope, got %v", got)
	}
}

type slowFakeEmbedder struct {
	calls int32
	delay time.Duration
	vec   []float32
}

func (f *slowFakeEmbedder) Enabled() bool   { return true }
func (f *slowFakeEmbedder) ModelID() string { return "slow-fake" }
func (f *slowFakeEmbedder) SpaceID() string { return "slow-space" }
func (f *slowFakeEmbedder) Dimension() int  { return len(f.vec) }
func (f *slowFakeEmbedder) Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	atomic.AddInt32(&f.calls, 1)
	time.Sleep(f.delay)
	out := make([][]float32, len(inputs))
	for i := range inputs {
		out[i] = append([]float32(nil), f.vec...)
	}
	return out, nil
}

func TestEmbedQuerySingleflight(t *testing.T) {
	fe := &slowFakeEmbedder{delay: 20 * time.Millisecond, vec: []float32{0.1, 0.2, 0.3}}
	s := &Service{embedder: fe}
	newSearchCaches(s)
	const n = 8
	var wg sync.WaitGroup
	errs := make(chan string, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, _ := s.embedQueryCached(context.Background(), "同一查询")
			if len(v) != 3 {
				errs <- "bad vector"
			}
		}()
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Fatal(msg)
	}
	if got := atomic.LoadInt32(&fe.calls); got != 1 {
		t.Fatalf("singleflight should collapse concurrent misses into 1 API call, got %d", got)
	}
}

func TestStripQueryFillersProtectsCompounds(t *testing.T) {
	if got := stripQueryFillers("不需要配置"); !strings.Contains(got, "需要") || !strings.Contains(got, "配置") {
		t.Fatalf("negative compound must keep 需要: %q", got)
	}
	if got := stripQueryFillers("使用方法"); !strings.Contains(got, "方法") {
		t.Fatalf("compound 使用方法 must keep 方法: %q", got)
	}
	if got := stripQueryFillers("怎么办"); got != "怎么办" {
		t.Fatalf("all-filler query must fall back to original, got %q", got)
	}
}

func TestAutoScopeFallbackHelpers(t *testing.T) {
	if !shouldFallbackAutoScope(nil) {
		t.Fatal("empty hits must fallback")
	}
	if !shouldFallbackAutoScope([]SearchHit{{Score: 0.02}}) {
		t.Fatal("single hit must fallback")
	}
	if shouldFallbackAutoScope([]SearchHit{{Score: 0.02}, {Score: 0.015}}) {
		t.Fatal("two healthy hits must not fallback")
	}
	if !shouldFallbackAutoScope([]SearchHit{{Score: 0.005}, {Score: 0.004}}) {
		t.Fatal("penalized top score must fallback")
	}
	docID := uuid.New()
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	broad := []SearchHit{{ChunkID: a, DocumentID: docID}, {ChunkID: b, DocumentID: docID}}
	scoped := []SearchHit{{ChunkID: b, DocumentID: docID}, {ChunkID: c, DocumentID: docID}}
	got := mergeBroadWithScoped(broad, scoped, 10)
	if len(got) != 3 || got[0].ChunkID != a || got[1].ChunkID != b || got[2].ChunkID != c {
		t.Fatalf("unexpected merged hit order/dedup: %+v", got)
	}
}

func TestTruncateRerankDoc(t *testing.T) {
	if got := truncateRerankDoc("一二三四五", 3); got != "一二三" {
		t.Fatalf("expected rune truncation, got %q", got)
	}
	if got := truncateRerankDoc("短文本", 10); got != "短文本" {
		t.Fatalf("short doc should not change, got %q", got)
	}
}

func TestSearchResultCacheKeyAndInvalidation(t *testing.T) {
	s := &Service{}
	newSearchCaches(s)
	tenant := uuid.New()
	sp1, sp2 := uuid.New(), uuid.New()
	resp := &SearchResponse{
		Hits:             []SearchHit{{ChunkID: uuid.New(), Title: "a"}},
		StrategyUsed:     StrategyBM25Only,
		AutoScopedSpaces: []uuid.UUID{sp1},
	}
	k1 := s.searchResultCacheKey(tenant, []uuid.UUID{sp1, sp2}, "canonical", 5, false, "卫健委 告警")
	k2 := s.searchResultCacheKey(tenant, []uuid.UUID{sp2, sp1}, "canonical ", 5, false, " 卫健委   告警 ")
	if k1 != k2 {
		t.Fatalf("cache key should normalize space order/query/tier: %q vs %q", k1, k2)
	}
	s.putSearchResultCache(k1, resp)
	got, ok := s.getSearchResultCache(k1)
	if !ok || len(got.Hits) != 1 {
		t.Fatalf("expected cache hit, ok=%v", ok)
	}
	got.Hits[0].Title = "mutated"
	got.AutoScopedSpaces[0] = uuid.Nil
	again, _ := s.getSearchResultCache(k1)
	if again.Hits[0].Title != "a" || again.AutoScopedSpaces[0] != sp1 {
		t.Fatalf("cached response must be returned as a defensive clone")
	}
	s.bumpSearchCacheGeneration(tenant)
	k3 := s.searchResultCacheKey(tenant, []uuid.UUID{sp1, sp2}, "canonical", 5, false, "卫健委 告警")
	if k3 == k1 {
		t.Fatalf("generation bump must change cache key")
	}
	if _, ok := s.getSearchResultCache(k3); ok {
		t.Fatalf("new generation key must miss after invalidation bump")
	}
}

func TestLightweightRerankNearTieUsesLexicalProximity(t *testing.T) {
	docID, spID := uuid.New(), uuid.New()
	noise := SearchHit{ChunkID: uuid.New(), DocumentID: docID, SpaceID: spID, Title: "杂项记录", ASTPath: "附录", Snippet: "无关内容", Score: 1.00}
	best := SearchHit{ChunkID: uuid.New(), DocumentID: docID, SpaceID: spID, Title: "卫健委接口手册", ASTPath: "六、通用原理与排障 > 5. 边缘模拟告警接口", Snippet: "卫健委 告警 发送", Score: 0.998}
	got := lightweightRerank("卫健委 告警 发送", []SearchHit{noise, best})
	if got[0].ChunkID != best.ChunkID {
		t.Fatalf("near-tie group should promote exact heading/phrase match, got %s", got[0].Title)
	}
	// Clear leader must never be reordered by the tie-band reranker.
	leader := noise
	leader.Score = 2.0
	got2 := lightweightRerank("卫健委 告警 发送", []SearchHit{leader, best})
	if got2[0].ChunkID != leader.ChunkID {
		t.Fatalf("non-near-tie leader must keep rank 1")
	}
}

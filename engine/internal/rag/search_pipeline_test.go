package rag

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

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

package rag

import (
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/components"
)

func TestChineseMixedCodeTokenizerAndChunker(t *testing.T) {
	toks := TokenizeForSearch("PostgreSQL权限隔离与 ThreeWayMerge 以及 authorization_epoch")
	for _, want := range []string{"postgresql", "权限", "隔离", "threewaymerge", "three", "way", "merge", "authorization", "epoch"} {
		if !strings.Contains(toks, want) {
			t.Fatalf("expected token %q in %q", want, toks)
		}
	}

	cat, err := components.LoadCoreCatalog()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	md := "# 总览\n\n介绍星屿架构。\n\n## 权限设计\n\n```go\nfunc Authorize() {}\n```\n\n```xingyu-block\n{\"protocol\":\"xcdp/v1\",\"id\":\"b1\",\"kind\":\"callout\",\"payload\":{\"title\":\"核心原则\",\"body\":\"零越权泄露\",\"tone\":\"info\"}}\n```\n"
	chunks := ChunkDocument(cat, "架构文档", "技术/核心", md)
	if len(chunks) < 2 {
		t.Fatalf("expected multiple structured chunks, got %d", len(chunks))
	}
	foundBlock := false
	for _, ch := range chunks {
		if ch.BlockID == "b1" && strings.Contains(ch.ContextualText, "零越权泄露") {
			foundBlock = true
		}
	}
	if !foundBlock {
		t.Fatalf("expected XCDP block_id b1 semantic chunk in %+v", chunks)
	}

	// Dirty SQL LIKE wildcard escaping
	esc := escapeLike(`100%_test\path`)
	if esc != `100\%\_test\\path` {
		t.Fatalf("unexpected escapeLike: %q", esc)
	}
}

func TestChunkerBoundsOversizedUnbrokenSections(t *testing.T) {
	cat, err := components.LoadCoreCatalog()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	// No blank lines anywhere after the heading: the old chunker would emit one giant chunk.
	var b strings.Builder
	b.WriteString("# 大表\n\n")
	for i := 0; i < 200; i++ {
		b.WriteString("这是一行没有空行的超长表格内容，用来验证分块上限不会被无限撑大。\n")
	}
	chunks := ChunkDocument(cat, "大表", "技术/核心", b.String())
	if len(chunks) < 3 {
		t.Fatalf("expected oversized section to be split into multiple chunks, got %d", len(chunks))
	}
	for i, ch := range chunks {
		// Pre-append flushing guarantees no multi-line chunk exceeds the hard cap at all.
		if n := len([]rune(strings.TrimSpace(ch.RawContent))); n > maxChunkRunes {
			t.Fatalf("chunk %d still oversized: %d runes (cap %d)", i, n, maxChunkRunes)
		}
	}
}

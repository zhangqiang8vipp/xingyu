package rag

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/xingyu/engine/internal/components"
	"github.com/xingyu/engine/internal/security"
)

// Chunk is a structured, heading-aware, XCDP-extracted retrieval unit.
type Chunk struct {
	Index          int
	BlockID        string
	ASTPath        string
	StartLine      int
	EndLine        int
	RawContent     string
	ContextualText string
	SearchTokens   string
	TitleText      string
	ContentSHA256  string
}

const (
	targetChunkRunes = 650
	// maxChunkRunes bounds a single retrieval chunk even when a document has no blank-line
	// paragraph breaks (long tables/lists/code fences). Oversized chunks blow up the context
	// window of every knowledge_search hit and make snippets expensive to cite.
	maxChunkRunes = 1200
)

// ChunkDocument slices Markdown + XCDP blocks without splitting code fences, tables, or XCDP blocks.
// L1/L2/L3 blocks are extracted into clean natural language (never executing JS).
func ChunkDocument(catalog *components.Catalog, docTitle, spacePath, markdown string) []Chunk {
	lines := strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n")

	// Pre-extract XCDP blocks indexed by start line
	extracted, _ := catalog.ParseAndValidate(markdown)
	blockByStart := make(map[int]components.ExtractedBlock, len(extracted))
	for _, b := range extracted {
		blockByStart[b.StartLine] = b
	}

	var chunks []Chunk
	var headingStack []string
	var curBuf strings.Builder
	curRunes := 0
	curStart := 1
	inCode := false

	emit := func(endLine int, blockID string, content string) {
		content = strings.TrimSpace(content)
		if content == "" {
			return
		}
		astPath := strings.Join(headingStack, " > ")
		prefix := fmt.Sprintf("[文档: %s", docTitle)
		if spacePath != "" {
			prefix += " | 空间: " + spacePath
		}
		if astPath != "" {
			prefix += " | 章节: " + astPath
		}
		prefix += "]\n"
		ctxText := prefix + content
		chunks = append(chunks, Chunk{
			Index:          len(chunks),
			BlockID:        blockID,
			ASTPath:        astPath,
			StartLine:      curStart,
			EndLine:        max(curStart, endLine),
			RawContent:     content,
			ContextualText: ctxText,
			SearchTokens:   TokenizeForSearch(ctxText),
			TitleText:      docTitle + " " + astPath,
			ContentSHA256:  security.SHA256Hex(ctxText),
		})
	}

	for i := 0; i < len(lines); i++ {
		lineNum := i + 1
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		// If this line starts an XCDP block, flush current prose and emit the block's semantic chunk
		if blk, ok := blockByStart[lineNum]; ok && !inCode {
			if curBuf.Len() > 0 {
				emit(lineNum-1, "", curBuf.String())
				curBuf.Reset()
				curRunes = 0
			}
			curStart = blk.StartLine
			emit(blk.EndLine, blk.BlockID, blk.SemanticText)
			i = blk.EndLine - 1 // jump past closing fence
			curStart = blk.EndLine + 1
			curRunes = 0
			continue
		}

		if strings.HasPrefix(trimmed, "```") {
			inCode = !inCode
		}

		// Heading boundary outside code fence
		if !inCode && strings.HasPrefix(trimmed, "#") {
			lvl := 0
			for lvl < len(trimmed) && trimmed[lvl] == '#' {
				lvl++
			}
			if lvl >= 1 && lvl <= 4 && lvl < len(trimmed) && trimmed[lvl] == ' ' {
				if curBuf.Len() > 0 {
					emit(lineNum-1, "", curBuf.String())
					curBuf.Reset()
					curRunes = 0
				}
				hTitle := strings.TrimSpace(trimmed[lvl+1:])
				if len(headingStack) >= lvl {
					headingStack = headingStack[:lvl-1]
				}
				headingStack = append(headingStack, hTitle)
				curStart = lineNum
			}
		}

		if curBuf.Len() == 0 {
			curStart = lineNum
			curRunes = 0
		} else if curRunes+utf8.RuneCountInString(line)+1 > maxChunkRunes {
			// Flush BEFORE appending the line that would push the chunk over the hard cap.
			// The old post-append check overshot by the last line's length (nearly every long
			// code block / table produced 1200-1350-rune chunks, which then got truncated by
			// the 1200-char snippet cap). Only a single physical line longer than the cap can
			// still produce an oversized chunk.
			emit(lineNum-1, "", curBuf.String())
			curBuf.Reset()
			curStart = lineNum
			curRunes = 0
		}
		curBuf.WriteString(line)
		curBuf.WriteByte('\n')
		curRunes += utf8.RuneCountInString(line) + 1

		// Flush on paragraph break once target size is reached, or immediately for a single
		// physical line that alone exceeds the hard cap.
		if curRunes >= maxChunkRunes || (!inCode && trimmed == "" && curRunes >= targetChunkRunes) {
			emit(lineNum, "", curBuf.String())
			curBuf.Reset()
			curRunes = 0
			curStart = lineNum + 1
		}
	}

	if curBuf.Len() > 0 {
		emit(len(lines), "", curBuf.String())
	}
	if len(chunks) == 0 && strings.TrimSpace(docTitle) != "" {
		curStart = 1
		emit(1, "", docTitle)
	}
	return chunks
}

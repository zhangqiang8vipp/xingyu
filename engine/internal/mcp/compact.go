package mcp

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/space"
)

func (s *Server) resolveDocByAnyID(ctx context.Context, pc *domain.PrincipalContext, rawID string) (*doc.Document, error) {
	ref := strings.TrimSpace(rawID)
	if ref == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "document_id is required", nil)
	}
	if id, err := uuid.Parse(ref); err == nil {
		return s.docSvc.Get(ctx, pc, id)
	}
	spaces, err := s.spaceSvc.ListReadableSpaces(ctx, pc, nil, 50)
	if err != nil {
		return nil, err
	}
	for _, sp := range spaces {
		docs, _ := s.docSvc.ListBySpace(ctx, pc, sp.ID, 100)
		for _, d := range docs {
			if d.Slug == ref || d.ID.String() == ref {
				return s.docSvc.Get(ctx, pc, d.ID)
			}
		}
	}
	return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "document not found: "+ref, nil)
}

func (s *Server) resolveSpaceByAnyID(ctx context.Context, pc *domain.PrincipalContext, rawID string) (*space.Space, error) {
	ref := strings.TrimSpace(rawID)
	if ref == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "space_id is required", nil)
	}
	spaces, err := s.spaceSvc.ListReadableSpaces(ctx, pc, nil, 100)
	if err != nil {
		return nil, err
	}
	if id, err := uuid.Parse(ref); err == nil {
		for i := range spaces {
			if spaces[i].ID == id {
				return &spaces[i], nil
			}
		}
	}
	for i := range spaces {
		if strings.EqualFold(spaces[i].Slug, ref) || strings.EqualFold(spaces[i].Name, ref) {
			return &spaces[i], nil
		}
	}
	return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "space not found: "+ref, nil)
}

func truncateRunes(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes]) + "…"
}

func compactSpaces(spaces []space.Space) []map[string]any {
	out := make([]map[string]any, 0, len(spaces))
	for _, sp := range spaces {
		item := map[string]any{
			"id":   sp.ID,
			"name": sp.Name,
			"slug": sp.Slug,
		}
		if sp.ParentSpaceID != nil {
			item["parent_space_id"] = sp.ParentSpaceID
		}
		if sp.Depth > 0 {
			item["depth"] = sp.Depth
		}
		if desc := strings.TrimSpace(sp.Description); desc != "" {
			// Space descriptions are Skill-style trigger metadata ("what lives here, when to search here").
			item["description"] = truncateRunes(desc, 200)
		}
		out = append(out, item)
	}
	return out
}

func compactSpace(sp *space.Space) map[string]any {
	if sp == nil {
		return nil
	}
	arr := compactSpaces([]space.Space{*sp})
	return arr[0]
}

func compactDocs(docs []doc.DocumentSummary) []map[string]any {
	out := make([]map[string]any, 0, len(docs))
	for _, d := range docs {
		item := map[string]any{
			"id":           d.ID,
			"space_id":     d.SpaceID,
			"title":        d.Title,
			"slug":         d.Slug,
			"head_version": d.HeadVersion,
		}
		if sum := strings.TrimSpace(d.Summary); sum != "" {
			item["summary"] = truncateRunes(sum, 160)
		}
		if !d.UpdatedAt.IsZero() {
			item["updated_at"] = d.UpdatedAt.Format("2006-01-02T15:04:05Z")
		}
		out = append(out, item)
	}
	return out
}

func compactDocOutline(d *doc.Document) map[string]any {
	lines := strings.Split(d.ContentMarkdown, "\n")
	headings := doc.ExtractOutline(d.ContentMarkdown)
	if headings == nil {
		headings = []doc.OutlineHeading{}
	}
	return map[string]any{
		"document_id":  d.ID,
		"space_id":     d.SpaceID,
		"title":        d.Title,
		"slug":         d.Slug,
		"head_version": d.HeadVersion,
		"total_lines":  len(lines),
		"total_chars":  len([]rune(d.ContentMarkdown)),
		"headings":     headings,
		"preview":      truncateRunes(d.ContentMarkdown, 240),
		"hint":         "Outline mode (token-saving default). Call with mode='section' (start_line..end_line) or mode='full' to read body, or document_patch for partial edits.",
	}
}

// compactDocSection returns lines [startLine..endLine]. When maxChars > 0 the content is
// truncated to at most maxChars runes and flagged with truncated=true.
func compactDocSection(d *doc.Document, startLine, endLine, maxChars int) map[string]any {
	lines := strings.Split(d.ContentMarkdown, "\n")
	if startLine < 1 {
		startLine = 1
	}
	if endLine <= 0 || endLine > len(lines) {
		endLine = len(lines)
	}
	content, truncated := limitRunes(doc.SliceLines(d.ContentMarkdown, startLine, endLine), maxChars, 0)
	out := map[string]any{
		"document_id":  d.ID,
		"title":        d.Title,
		"head_version": d.HeadVersion,
		"total_lines":  len(lines),
		"start_line":   startLine,
		"end_line":     endLine,
		"content":      content,
	}
	if truncated {
		out["truncated"] = true
	}
	return out
}

// limitRunes truncates s to maxChars runes (appending "…"). maxChars <= 0 means unlimited,
// unless hardMax > 0 which acts as a clamp when a request exceeds it.
func limitRunes(s string, maxChars, hardMax int) (string, bool) {
	if maxChars <= 0 {
		if hardMax <= 0 {
			return s, false
		}
		maxChars = hardMax
	}
	if hardMax > 0 && maxChars > hardMax {
		maxChars = hardMax
	}
	r := []rune(s)
	if len(r) <= maxChars {
		return s, false
	}
	return string(r[:maxChars]) + "…", true
}

const (
	defaultHitContextLines = 6
	maxHitContextLines     = 40
	defaultHitMaxChars     = 1500
	maxHitMaxChars         = 6000
)

const maxHitBatchChunks = 10

// readDocumentHit implements document_get(mode="hit") for a single chunk_id.
func (s *Server) readDocumentHit(ctx context.Context, pc *domain.PrincipalContext, chunkRef string, beforePtr, afterPtr *int, maxChars int, explicitKey string, revealVaults *bool) (any, error) {
	return s.readDocumentHitCore(ctx, pc, chunkRef, beforePtr, afterPtr, maxChars, explicitKey, revealVaults)
}

// readDocumentHits implements the batch form document_get(mode="hit", chunk_ids=[...]):
// one call reads small windows around up to maxHitBatchChunks search hits.
// Per-item failures (missing chunk, ACL denied) are reported inline instead of failing the batch.
func (s *Server) readDocumentHits(ctx context.Context, pc *domain.PrincipalContext, chunkRefs []string, beforePtr, afterPtr *int, maxChars int, explicitKey string, revealVaults *bool) (any, error) {
	if len(chunkRefs) > maxHitBatchChunks {
		chunkRefs = chunkRefs[:maxHitBatchChunks]
	}
	items := make([]map[string]any, 0, len(chunkRefs))
	for _, ref := range chunkRefs {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			continue
		}
		item, err := s.readDocumentHitCore(ctx, pc, ref, beforePtr, afterPtr, maxChars, explicitKey, revealVaults)
		if err != nil {
			items = append(items, map[string]any{"chunk_id": ref, "error": err.Error()})
			continue
		}
		items = append(items, item)
	}
	return map[string]any{"mode": "hit", "total": len(items), "items": items}, nil
}

// readDocumentHitCore: given a chunk_id from knowledge_search, return a small, token-capped
// window of surrounding lines instead of the whole section/chapter.
func (s *Server) readDocumentHitCore(ctx context.Context, pc *domain.PrincipalContext, chunkRef string, beforePtr, afterPtr *int, maxChars int, explicitKey string, revealVaults *bool) (map[string]any, error) {
	chunkID, err := uuid.Parse(strings.TrimSpace(chunkRef))
	if err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "chunk_id must be a valid uuid (take it from knowledge_search hits)", nil)
	}
	if s.appPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrBadRequest, "database unavailable", nil)
	}
	var docID uuid.UUID
	var cStart, cEnd int
	var astPath, blockID string
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT document_id, start_line, end_line, ast_path, block_id
			FROM document_chunks
			WHERE id = $1 AND tenant_id = $2 AND is_public_snapshot = FALSE
			LIMIT 1
		`, chunkID, pc.TenantID).Scan(&docID, &cStart, &cEnd, &astPath, &blockID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "chunk not found: "+chunkRef, nil)
	}
	if err != nil {
		return nil, err
	}
	// docSvc.Get enforces real-time fail-closed space ACL.
	d, err := s.docSvc.Get(ctx, pc, docID)
	if err != nil {
		return nil, err
	}
	d, _ = s.openDocForRead(ctx, pc, d, explicitKey, revealVaults)

	before, after := defaultHitContextLines, defaultHitContextLines
	if beforePtr != nil {
		before = *beforePtr
	}
	if afterPtr != nil {
		after = *afterPtr
	}
	if before < 0 {
		before = 0
	}
	if before > maxHitContextLines {
		before = maxHitContextLines
	}
	if after < 0 {
		after = 0
	}
	if after > maxHitContextLines {
		after = maxHitContextLines
	}

	totalLines := len(strings.Split(d.ContentMarkdown, "\n"))
	start := cStart - before
	if start < 1 {
		start = 1
	}
	end := cEnd + after
	if end > totalLines {
		end = totalLines
	}
	limit := maxChars
	if limit <= 0 {
		limit = defaultHitMaxChars
	}
	if limit > maxHitMaxChars {
		limit = maxHitMaxChars
	}
	content, truncated := limitRunes(doc.SliceLines(d.ContentMarkdown, start, end), limit, maxHitMaxChars)

	out := map[string]any{
		"document_id":      d.ID,
		"title":            d.Title,
		"head_version":     d.HeadVersion,
		"mode":             "hit",
		"chunk_id":         chunkID,
		"ast_path":         astPath,
		"start_line":       start,
		"end_line":         end,
		"chunk_start_line": cStart,
		"chunk_end_line":   cEnd,
		"total_lines":      totalLines,
		"content":          content,
	}
	if blockID != "" {
		out["block_id"] = blockID
	}
	if truncated {
		out["truncated"] = true
	}
	return out, nil
}

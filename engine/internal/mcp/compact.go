package mcp

import (
	"context"
	"errors"
	"fmt"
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
	if s.docSvc == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "document service unavailable", nil)
	}
	if id, err := uuid.Parse(ref); err == nil {
		return s.docSvc.Get(ctx, pc, id)
	}
	return s.docSvc.GetBySlug(ctx, pc, ref)
}

func (s *Server) resolveSpaceByAnyID(ctx context.Context, pc *domain.PrincipalContext, rawID string) (*space.Space, error) {
	ref := strings.TrimSpace(rawID)
	if ref == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "space_id is required", nil)
	}
	parsedID, parseErr := uuid.Parse(ref)
	hasID := parseErr == nil
	if s.appPool != nil && s.authSvc != nil {
		ids, err := s.authSvc.ReadableSpaceIDs(ctx, pc, nil)
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "space not found: "+ref, nil)
		}
		var sp space.Space
		var idArg any
		if hasID {
			idArg = parsedID
		}
		err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `
				SELECT id, tenant_id, workspace_id, parent_space_id, slug, name, description,
				       depth, sort_key, inherit_parent_acl, write_policy, authorization_epoch, created_at
				FROM spaces
				WHERE id = ANY($1::uuid[]) AND deleted_at IS NULL
				  AND (($2::uuid IS NOT NULL AND id = $2::uuid)
				       OR ($2::uuid IS NULL AND (lower(slug) = lower($3) OR lower(name) = lower($3))))
				ORDER BY CASE
					WHEN $2::uuid IS NOT NULL AND id = $2::uuid THEN 0
					WHEN lower(slug) = lower($3) THEN 1
					ELSE 2
				END, depth, sort_key
				LIMIT 1
			`, ids, idArg, ref).Scan(&sp.ID, &sp.TenantID, &sp.WorkspaceID, &sp.ParentSpaceID, &sp.Slug, &sp.Name, &sp.Description,
				&sp.Depth, &sp.SortKey, &sp.InheritParentACL, &sp.WritePolicy, &sp.AuthorizationEpoch, &sp.CreatedAt)
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "space not found: "+ref, nil)
		}
		if err != nil {
			return nil, err
		}
		return &sp, nil
	}
	if s.spaceSvc == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "space service unavailable", nil)
	}
	spaces, err := s.spaceSvc.ListReadableSpaces(ctx, pc, nil, 100)
	if err != nil {
		return nil, err
	}
	if hasID {
		for i := range spaces {
			if spaces[i].ID == parsedID {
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
		"hint":         "Outline is a fallback after knowledge_search. Prefer knowledge_search or mode='hit' (chunk_id from search); use mode='section' (start_line..end_line) for known lines, or document_patch for partial edits.",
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

// truncatedDocView is the mode=full document payload when max_chars is given: every Document
// field is promoted flat, with content_markdown replaced by the bounded excerpt and truncation
// metadata added.
type truncatedDocView struct {
	*doc.Document
	ContentMarkdown string `json:"content_markdown"`
	Truncated       bool   `json:"truncated"`
	TotalChars      int    `json:"total_chars"`
	MaxChars        int    `json:"max_chars"`
}

// truncatedDocViewOf bounds a full document read to maxChars runes (maxChars must be > 0).
func truncatedDocViewOf(d *doc.Document, maxChars int) any {
	if d == nil {
		return nil
	}
	if maxChars <= 0 {
		return d
	}
	content, truncated := limitRunes(d.ContentMarkdown, maxChars, 0)
	return truncatedDocView{
		Document:        d,
		ContentMarkdown: content,
		Truncated:       truncated,
		TotalChars:      len([]rune(d.ContentMarkdown)),
		MaxChars:        maxChars,
	}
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

// validDocumentGetMode reports whether mode (already trimmed/lowercased) is a supported
// document_get mode.
func validDocumentGetMode(mode string) bool {
	switch mode {
	case "hit", "section", "outline", "history", "relations", "full":
		return true
	}
	return false
}

// maxDocSectionLine bounds start_line/end_line for document_get(mode="section"); values above
// this are rejected with 400 before the document is loaded.
const maxDocSectionLine = 100000

// docLineCount returns the line count used by SliceLines (strings.Split on "\n", so a trailing
// newline yields one final empty line); callers only use it for bounds checks.
func docLineCount(markdown string) int {
	return len(strings.Split(markdown, "\n"))
}

// resolveDocSectionRange validates a section request against the real document line count.
// startLine is required to be >= 1; a nil endLine means "to the end of the document". Both must
// be within 1..totalLines, and endLine (when present) must be >= startLine.
func resolveDocSectionRange(totalLines, startLine int, endLine *int) (int, int, error) {
	if totalLines < 1 {
		totalLines = 1
	}
	if startLine < 1 || startLine > totalLines {
		return 0, 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("start_line must be between 1 and %d", totalLines), nil)
	}
	if endLine == nil {
		return startLine, totalLines, nil
	}
	if *endLine < startLine {
		return 0, 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "end_line must be greater than or equal to start_line", nil)
	}
	if *endLine > totalLines {
		return 0, 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("end_line must be between 1 and %d", totalLines), nil)
	}
	return startLine, *endLine, nil
}

// readDocumentHit implements document_get(mode="hit") for a single chunk_id.
func (s *Server) readDocumentHit(ctx context.Context, pc *domain.PrincipalContext, chunkRef string, beforePtr, afterPtr *int, maxChars int, explicitKey string, revealVaults *bool) (any, error) {
	return s.readDocumentHitCore(ctx, pc, chunkRef, beforePtr, afterPtr, maxChars, explicitKey, revealVaults)
}

// readDocumentHits implements the batch form document_get(mode="hit", chunk_ids=[...]):
// one call reads small windows around up to maxHitBatchChunks search hits. Chunks and documents
// are loaded in two batched SQL round-trips (instead of one query per chunk/doc) and the read
// key is resolved once. Per-item failures (missing chunk, ACL denied) are reported inline
// instead of failing the batch.
func (s *Server) readDocumentHits(ctx context.Context, pc *domain.PrincipalContext, chunkRefs []string, beforePtr, afterPtr *int, maxChars int, explicitKey string, revealVaults *bool) (any, error) {
	if len(chunkRefs) > maxHitBatchChunks {
		chunkRefs = chunkRefs[:maxHitBatchChunks]
	}
	type refEntry struct {
		ref      string
		id       uuid.UUID
		parseErr error
	}
	entries := make([]refEntry, 0, len(chunkRefs))
	uniqueIDs := make([]uuid.UUID, 0, len(chunkRefs))
	seenID := make(map[uuid.UUID]bool, len(chunkRefs))
	for _, ref := range chunkRefs {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			continue
		}
		id, err := uuid.Parse(ref)
		if err != nil {
			entries = append(entries, refEntry{ref: ref, parseErr: domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "chunk_id must be a valid uuid (take it from knowledge_search hits)", nil)})
			continue
		}
		entries = append(entries, refEntry{ref: ref, id: id})
		if !seenID[id] {
			seenID[id] = true
			uniqueIDs = append(uniqueIDs, id)
		}
	}
	if len(entries) == 0 {
		return map[string]any{"mode": "hit", "total": 0, "items": []map[string]any{}}, nil
	}
	if s.appPool == nil {
		items := make([]map[string]any, 0, len(entries))
		for _, e := range entries {
			if e.parseErr != nil {
				items = append(items, map[string]any{"chunk_id": e.ref, "error": e.parseErr.Error()})
				continue
			}
			items = append(items, map[string]any{"chunk_id": e.ref, "error": "database unavailable"})
		}
		return map[string]any{"mode": "hit", "total": len(items), "items": items}, nil
	}

	chunks := make(map[uuid.UUID]hitChunkLoc, len(uniqueIDs))
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, qerr := tx.Query(ctx, `
			SELECT id, document_id, start_line, end_line, ast_path, block_id
			FROM document_chunks
			WHERE id = ANY($1::uuid[]) AND tenant_id = $2 AND is_public_snapshot = FALSE
		`, uniqueIDs, pc.TenantID)
		if qerr != nil {
			return qerr
		}
		defer rows.Close()
		for rows.Next() {
			var c hitChunkLoc
			if rows.Scan(&c.ChunkID, &c.DocumentID, &c.StartLine, &c.EndLine, &c.ASTPath, &c.BlockID) == nil {
				chunks[c.ChunkID] = c
			}
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}

	docIDs := make([]uuid.UUID, 0, len(chunks))
	seenDoc := make(map[uuid.UUID]bool, len(chunks))
	for _, c := range chunks {
		if !seenDoc[c.DocumentID] {
			seenDoc[c.DocumentID] = true
			docIDs = append(docIDs, c.DocumentID)
		}
	}
	docs := map[uuid.UUID]*doc.Document{}
	docErrs := map[uuid.UUID]error{}
	if len(docIDs) > 0 {
		if s.docSvc == nil {
			unavailable := domain.NewError(http.StatusServiceUnavailable, domain.ErrBadRequest, "document service unavailable", nil)
			for _, id := range docIDs {
				docErrs[id] = unavailable
			}
		} else {
			docs, docErrs = s.docSvc.GetMany(ctx, pc, docIDs)
		}
	}
	privHex, _ := s.ResolveMCPPrivateKey(ctx, pc, explicitKey)

	items := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		if e.parseErr != nil {
			items = append(items, map[string]any{"chunk_id": e.ref, "error": e.parseErr.Error()})
			continue
		}
		c, ok := chunks[e.id]
		if !ok {
			items = append(items, map[string]any{"chunk_id": e.ref, "error": domain.NewError(http.StatusNotFound, domain.ErrNotFound, "chunk not found: "+e.ref, nil).Error()})
			continue
		}
		d := docs[c.DocumentID]
		if d == nil {
			derr := docErrs[c.DocumentID]
			if derr == nil {
				derr = domain.NewError(http.StatusNotFound, domain.ErrNotFound, "document not found", nil)
			}
			items = append(items, map[string]any{"chunk_id": e.ref, "error": derr.Error()})
			continue
		}
		d = s.openDocForReadWithKey(d, privHex, revealVaults)
		items = append(items, buildHitItem(d, c, beforePtr, afterPtr, maxChars))
	}
	return map[string]any{"mode": "hit", "total": len(items), "items": items}, nil
}

type hitChunkLoc struct {
	ChunkID    uuid.UUID
	DocumentID uuid.UUID
	StartLine  int
	EndLine    int
	ASTPath    string
	BlockID    string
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
	var c hitChunkLoc
	c.ChunkID = chunkID
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT document_id, start_line, end_line, ast_path, block_id
			FROM document_chunks
			WHERE id = $1 AND tenant_id = $2 AND is_public_snapshot = FALSE
			LIMIT 1
		`, chunkID, pc.TenantID).Scan(&c.DocumentID, &c.StartLine, &c.EndLine, &c.ASTPath, &c.BlockID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "chunk not found: "+chunkRef, nil)
	}
	if err != nil {
		return nil, err
	}
	// docSvc.Get enforces real-time fail-closed space ACL.
	d, err := s.docSvc.Get(ctx, pc, c.DocumentID)
	if err != nil {
		return nil, err
	}
	d, _ = s.openDocForRead(ctx, pc, d, explicitKey, revealVaults)
	return buildHitItem(d, c, beforePtr, afterPtr, maxChars), nil
}

func buildHitItem(d *doc.Document, c hitChunkLoc, beforePtr, afterPtr *int, maxChars int) map[string]any {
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
	start := c.StartLine - before
	if start < 1 {
		start = 1
	}
	end := c.EndLine + after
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
		"chunk_id":         c.ChunkID,
		"ast_path":         c.ASTPath,
		"start_line":       start,
		"end_line":         end,
		"chunk_start_line": c.StartLine,
		"chunk_end_line":   c.EndLine,
		"total_lines":      totalLines,
		"content":          content,
	}
	if c.BlockID != "" {
		out["block_id"] = c.BlockID
	}
	if truncated {
		out["truncated"] = true
	}
	return out
}

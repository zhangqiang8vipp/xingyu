package pub

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/components"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/rag"
	"github.com/xingyu/engine/internal/security"
)

type Site struct {
	ID               uuid.UUID   `json:"id"`
	TenantID         uuid.UUID   `json:"tenant_id"`
	Handle           string      `json:"handle"`
	CustomDomain     *string     `json:"custom_domain,omitempty"`
	Title            string      `json:"title"`
	Subtitle         string      `json:"subtitle"`
	OwnerPrincipalID uuid.UUID   `json:"owner_principal_id"`
	BoundSpaceIDs    []uuid.UUID `json:"bound_space_ids"`
	Status           string      `json:"status"`
	CreatedAt        time.Time   `json:"created_at"`
}

type AuthorCredit struct {
	PrincipalID      uuid.UUID `json:"principal_id"`
	DisplayName      string    `json:"display_name"`
	Role             string    `json:"role"` // author | co_author | editor | ai_assisted
	ContributionNote string    `json:"contribution_note,omitempty"`
	// principalIDProvided records whether the JSON payload carried a principal_id key at all,
	// so an explicit zero uuid can be rejected instead of being confused with an omitted field.
	principalIDProvided bool
}

// UnmarshalJSON tracks whether principal_id was explicitly present in the payload.
func (a *AuthorCredit) UnmarshalJSON(data []byte) error {
	type plain AuthorCredit
	aux := struct {
		*plain
		PrincipalID *uuid.UUID `json:"principal_id"`
	}{plain: (*plain)(a)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if aux.PrincipalID != nil {
		a.PrincipalID = *aux.PrincipalID
		a.principalIDProvided = true
	}
	return nil
}

type Publication struct {
	ID                   uuid.UUID      `json:"id"`
	SiteID               uuid.UUID      `json:"site_id"`
	LogicalPublicationID uuid.UUID      `json:"logical_publication_id"`
	Revision             int            `json:"revision"`
	Slug                 string         `json:"slug"`
	SourceDocumentID     uuid.UUID      `json:"source_document_id"`
	DocumentVersionID    uuid.UUID      `json:"document_version_id"`
	CanonicalURL         *string        `json:"canonical_url,omitempty"`
	Visibility           string         `json:"visibility"`
	Title                string         `json:"title"`
	Summary              string         `json:"summary"`
	CoverImage           string         `json:"cover_image,omitempty"`
	ReadingMinutes       int            `json:"reading_minutes,omitempty"`
	SnapshotMarkdown     string         `json:"snapshot_markdown,omitempty"`
	FallbackMarkdown     string         `json:"fallback_markdown,omitempty"`
	SnapshotHash         string         `json:"snapshot_hash"`
	Authors              []AuthorCredit `json:"authors"`
	Tags                 []string       `json:"tags"`
	PublishedAt          time.Time      `json:"published_at"`
	WithdrawnAt          *time.Time     `json:"withdrawn_at,omitempty"`
}

type publicListCacheEntry struct {
	site      *Site
	posts     []Publication
	expiresAt time.Time
}

type publicListInflight struct {
	done  chan struct{}
	site  *Site
	posts []Publication
	err   error
}

type publicBlobCacheEntry struct {
	tenantID  uuid.UUID
	ok        bool
	expiresAt time.Time
}

type publicBlobInflight struct {
	done     chan struct{}
	tenantID uuid.UUID
	ok       bool
}

type publicPostCacheEntry struct {
	site      *Site
	post      *Publication
	expiresAt time.Time
}

type publicPostInflight struct {
	done chan struct{}
	site *Site
	post *Publication
	err  error
}

type Service struct {
	appPool      *db.Pool
	authSvc      *auth.Service
	catalog      *components.Catalog
	publicBase   string
	listMu       sync.Mutex
	listCache    map[string]publicListCacheEntry
	listInflight map[string]*publicListInflight
	blobMu       sync.Mutex
	blobCache    map[uuid.UUID]publicBlobCacheEntry
	blobInflight map[uuid.UUID]*publicBlobInflight
	postMu       sync.Mutex
	postCache    map[string]publicPostCacheEntry
	postInflight map[string]*publicPostInflight
}

func (s *Service) invalidatePublicListCache() {
	s.listMu.Lock()
	s.listCache = nil
	s.listMu.Unlock()
	s.blobMu.Lock()
	s.blobCache = nil
	s.blobMu.Unlock()
	s.postMu.Lock()
	s.postCache = nil
	s.postMu.Unlock()
}

func NewService(appPool *db.Pool, authSvc *auth.Service, catalog *components.Catalog, publicBase string) *Service {
	return &Service{
		appPool:    appPool,
		authSvc:    authSvc,
		catalog:    catalog,
		publicBase: strings.TrimRight(publicBase, "/"),
	}
}

type PublishInput struct {
	SiteID            uuid.UUID      `json:"site_id"`
	DocumentID        uuid.UUID      `json:"document_id"`
	DocumentVersionID uuid.UUID      `json:"document_version_id"`
	Slug              string         `json:"slug"`
	Visibility        string         `json:"visibility"` // public | unlisted | members_only | password
	CanonicalURL      string         `json:"canonical_url,omitempty"`
	Authors           []AuthorCredit `json:"authors,omitempty"`
}

type PreviewResult struct {
	PreviewHash       string               `json:"preview_hash"`
	SnapshotTitle     string               `json:"snapshot_title"`
	Visibility        string               `json:"visibility"`
	TargetURL         string               `json:"target_url"`
	ComponentWarnings []components.Warning `json:"component_warnings,omitempty"`
	RequiresApproval  bool                 `json:"requires_approval"`
}

// NormalizeVisibility trims/lower-cases the requested visibility and
// defaults an omitted value to "public". Anything outside the values accepted by
// the publications.visibility CHECK constraint is rejected with 400 up front so
// callers (REST publish and MCP publication_preview/publication_apply) never hit
// a database constraint error.
func NormalizeVisibility(v string) (string, error) {
	vis := strings.ToLower(strings.TrimSpace(v))
	switch vis {
	case "":
		return "public", nil
	case "public", "unlisted", "members_only", "password":
		return vis, nil
	default:
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "visibility must be one of public, unlisted, members_only, password", nil)
	}
}

var publishSlugRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$`)

const (
	publishCanonicalURLMaxBytes = 2048
	publishAuthorsMax           = 20
)

// NormalizePublishInput validates and normalizes the publish payload shared by REST
// POST /api/v1/publications/publish and MCP publication_preview/publication_apply. All checks run
// before any DB access: visibility is normalized to the DB-accepted set, slug (when given) must be
// URL-safe, canonical_url (when given) must be an absolute http(s) URL, and authors are bounded
// with a valid role and display_name.
func NormalizePublishInput(in PublishInput) (PublishInput, error) {
	vis, err := NormalizeVisibility(in.Visibility)
	if err != nil {
		return in, err
	}
	in.Visibility = vis
	slug := strings.TrimSpace(in.Slug)
	if slug != "" && !publishSlugRe.MatchString(slug) {
		return in, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "slug must be 1-80 characters of letters, digits, '.', '_' or '-' and start with a letter or digit", nil)
	}
	in.Slug = slug
	canon := strings.TrimSpace(in.CanonicalURL)
	if canon != "" {
		bad := len(canon) > publishCanonicalURLMaxBytes || strings.IndexFunc(canon, func(r rune) bool {
			return unicode.IsSpace(r) || unicode.IsControl(r)
		}) >= 0
		if !bad {
			u, perr := url.Parse(canon)
			bad = perr != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https")
		}
		if bad {
			return in, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "canonical_url must be an absolute http(s) URL (max 2048 characters)", nil)
		}
	}
	in.CanonicalURL = canon
	if len(in.Authors) > publishAuthorsMax {
		return in, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("too many authors (max %d)", publishAuthorsMax), nil)
	}
	if len(in.Authors) > 0 {
		authors := make([]AuthorCredit, len(in.Authors))
		copy(authors, in.Authors)
		for i := range authors {
			a := &authors[i]
			if a.principalIDProvided && a.PrincipalID == uuid.Nil {
				return in, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("authors[%d].principal_id must not be the zero uuid", i), nil)
			}
			a.DisplayName = strings.TrimSpace(a.DisplayName)
			if a.DisplayName == "" {
				return in, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("authors[%d].display_name is required", i), nil)
			}
			if utf8.RuneCountInString(a.DisplayName) > 200 {
				return in, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("authors[%d].display_name too long (max 200 characters)", i), nil)
			}
			role := strings.ToLower(strings.TrimSpace(a.Role))
			if role == "" {
				role = "author"
			}
			switch role {
			case "author", "co_author", "editor", "ai_assisted":
			default:
				return in, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("authors[%d].role must be one of author, co_author, editor, ai_assisted", i), nil)
			}
			a.Role = role
			a.ContributionNote = strings.TrimSpace(a.ContributionNote)
			if utf8.RuneCountInString(a.ContributionNote) > 500 {
				return in, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("authors[%d].contribution_note too long (max 500 characters)", i), nil)
			}
		}
		in.Authors = authors
	}
	return in, nil
}

// Preview performs a read-only dry-run of publishing a specific immutable document version.
func (s *Service) Preview(ctx context.Context, pc *domain.PrincipalContext, in PublishInput) (*PreviewResult, error) {
	in, err := NormalizePublishInput(in)
	if err != nil {
		return nil, err
	}
	var spaceID uuid.UUID
	var title, md, siteHandle string
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT handle FROM publication_sites WHERE id = $1 AND status = 'active'`, in.SiteID).Scan(&siteHandle); err != nil {
			return domain.WrapError(http.StatusNotFound, domain.ErrNotFound, "publication site not found", err)
		}
		return tx.QueryRow(ctx, `
			SELECT d.space_id, dv.title, COALESCE(dv.snapshot_markdown, d.content_markdown)
			FROM documents d
			JOIN document_versions dv ON dv.id = $2 AND dv.document_id = d.id
			WHERE d.id = $1 AND d.deleted_at IS NULL
		`, in.DocumentID, in.DocumentVersionID).Scan(&spaceID, &title, &md)
	})
	if err != nil {
		return nil, domain.WrapError(http.StatusNotFound, domain.ErrNotFound, "document version not found", err)
	}
	if _, err := s.authSvc.AuthorizeSpace(ctx, pc, spaceID, "viewer"); err != nil {
		return nil, err
	}
	_, warnings := s.catalog.ParseAndValidate(md)
	slug := strings.TrimSpace(in.Slug)
	if slug == "" {
		slug = "post-" + domain.RandomHex(3)
	}
	return &PreviewResult{
		PreviewHash:       security.SHA256Hex(md),
		SnapshotTitle:     title,
		Visibility:        in.Visibility,
		TargetURL:         fmt.Sprintf("%s/public/v1/sites/%s/posts/%s", s.publicBase, siteHandle, slug),
		ComponentWarnings: warnings,
		RequiresApproval:  pc.RequireApproval != nil && pc.RequireApproval["publication.publish"],
	}, nil
}

// Publish freezes an explicit immutable document_version into a Publication Snapshot and indexes public chunks.
func (s *Service) Publish(ctx context.Context, pc *domain.PrincipalContext, in PublishInput) (*Publication, error) {
	in, err := NormalizePublishInput(in)
	if err != nil {
		return nil, err
	}
	var spaceID, workspaceID uuid.UUID
	var title, summary, md string
	var tags []string
	var e2eeEnabled bool
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT d.workspace_id, d.space_id, dv.title, d.summary, COALESCE(dv.snapshot_markdown, d.content_markdown), d.tags, d.e2ee_enabled
			FROM documents d
			JOIN document_versions dv ON dv.id = $2 AND dv.document_id = d.id
			WHERE d.id = $1 AND d.deleted_at IS NULL AND d.lifecycle_status = 'active'
		`, in.DocumentID, in.DocumentVersionID).Scan(&workspaceID, &spaceID, &title, &summary, &md, &tags, &e2eeEnabled)
	})
	if err != nil {
		return nil, domain.WrapError(http.StatusNotFound, domain.ErrNotFound, "document version not found", err)
	}
	if e2eeEnabled && (in.Visibility == "public" || in.Visibility == "unlisted") {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "encrypted_doc_cannot_publish_public", nil)
	}
	if _, err := s.authSvc.AuthorizeSpace(ctx, pc, spaceID, "editor"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Slug) == "" {
		in.Slug = "post-" + domain.RandomHex(4)
	}
	snapHash := security.SHA256Hex(md)
	authorsJSON, _ := json.Marshal(in.Authors)
	pubID := domain.NewID()
	var logicalID uuid.UUID
	var rev int
	var publishedAt time.Time

	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		// Check if this (site_id, source_document_id) already has a logical_publication_id
		var existingLogical uuid.UUID
		var maxRev int
		err := tx.QueryRow(ctx, `
			SELECT logical_publication_id, MAX(revision)
			FROM publications
			WHERE site_id = $1 AND source_document_id = $2
			GROUP BY logical_publication_id
		`, in.SiteID, in.DocumentID).Scan(&existingLogical, &maxRev)
		if err == nil {
			logicalID = existingLogical
			rev = maxRev + 1
			_, _ = tx.Exec(ctx, `UPDATE publications SET is_current = FALSE WHERE logical_publication_id = $1 AND is_current = TRUE`, logicalID)
		} else {
			logicalID = domain.NewID()
			rev = 1
		}

		var canon *string
		if strings.TrimSpace(in.CanonicalURL) != "" {
			c := strings.TrimSpace(in.CanonicalURL)
			canon = &c
		}

		if err := tx.QueryRow(ctx, `
			INSERT INTO publications (
				id, tenant_id, site_id, logical_publication_id, revision, is_current, slug,
				source_document_id, document_version_id, canonical_url, visibility,
				snapshot_title, snapshot_summary, snapshot_markdown, snapshot_hash,
				authors_snapshot, tags_snapshot, published_by
			) VALUES (
				$1, $2, $3, $4, $5, TRUE, $6,
				$7, $8, $9, $10,
				$11, $12, $13, $14,
				$15, $16, $17
			) RETURNING published_at
		`, pubID, pc.TenantID, in.SiteID, logicalID, rev, in.Slug,
			in.DocumentID, in.DocumentVersionID, canon, in.Visibility,
			title, summary, md, snapHash,
			authorsJSON, tags, pc.ActorID).Scan(&publishedAt); err != nil {
			// A slug already used by another current, non-withdrawn publication on the same site
			// (uq_pub_site_slug_current) or a concurrent publish racing MAX(revision)+1
			// (publications_logical_publication_id_revision_key) is surfaced as 409, not a raw 500.
			return MapPublishConflict(err, in.Slug)
		}

		// Index physically isolated public snapshot chunks (only for public visibility)
		_, _ = tx.Exec(ctx, `DELETE FROM document_chunks WHERE document_id = $1 AND is_public_snapshot = TRUE AND publication_site_id = $2`, in.DocumentID, in.SiteID)
		if in.Visibility == "public" {
			chunks := rag.ChunkDocument(s.catalog, title, "", md)
			for _, ch := range chunks {
				_, _ = tx.Exec(ctx, `
					INSERT INTO document_chunks (
						id, tenant_id, workspace_id, space_id, document_id, document_version, document_version_id,
						chunk_index, block_id, ast_path, start_line, end_line, raw_content, contextual_text,
						search_tokens, title_text, content_sha256, is_public_snapshot, publication_site_id
					) VALUES (
						$1, $2, $3, $4, $5, $6, $7,
						$8, $9, $10, $11, $12, $13, $14,
						$15, $16, $17, TRUE, $18
					)
				`, domain.NewID(), pc.TenantID, workspaceID, spaceID, in.DocumentID, rev, in.DocumentVersionID,
					ch.Index, ch.BlockID, ch.ASTPath, ch.StartLine, ch.EndLine, ch.RawContent, ch.ContextualText,
					ch.SearchTokens, ch.TitleText, ch.ContentSHA256, in.SiteID)
			}
		}

		return s.authSvc.WriteAuditTx(ctx, tx, pc, "publication.publish", "publication", &pubID, "allow", "", map[string]any{"site_id": in.SiteID, "revision": rev, "visibility": in.Visibility})
	})
	if err != nil {
		return nil, err
	}
	s.invalidatePublicListCache()
	return &Publication{
		ID:                   pubID,
		SiteID:               in.SiteID,
		LogicalPublicationID: logicalID,
		Revision:             rev,
		Slug:                 in.Slug,
		SourceDocumentID:     in.DocumentID,
		DocumentVersionID:    in.DocumentVersionID,
		Visibility:           in.Visibility,
		Title:                title,
		Summary:              summary,
		SnapshotMarkdown:     md,
		FallbackMarkdown:     s.catalog.RenderFallbackMarkdown(md),
		SnapshotHash:         snapHash,
		Authors:              in.Authors,
		Tags:                 tags,
		PublishedAt:          publishedAt,
	}, nil
}

// Retract immediately blocks public access, bumps security_epoch, and purges public chunks.
func (s *Service) Retract(ctx context.Context, pc *domain.PrincipalContext, logicalPubID uuid.UUID) error {
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var siteID, docID uuid.UUID
		err := tx.QueryRow(ctx, `
			UPDATE publications
			SET withdrawn_at = NOW(), security_epoch = security_epoch + 1
			WHERE logical_publication_id = $1 AND is_current = TRUE AND withdrawn_at IS NULL
			RETURNING site_id, source_document_id
		`, logicalPubID).Scan(&siteID, &docID)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "active publication not found", nil)
		}
		if err != nil {
			return err
		}
		_, _ = tx.Exec(ctx, `DELETE FROM document_chunks WHERE document_id = $1 AND is_public_snapshot = TRUE AND publication_site_id = $2`, docID, siteID)
		return s.authSvc.WriteAuditTx(ctx, tx, pc, "publication.retract", "publication", &logicalPubID, "allow", "", nil)
	})
	if err == nil {
		s.invalidatePublicListCache()
	}
	return err
}

// ListPublicPosts reads ONLY published public snapshots via WithPublicReadTx (never touches private documents!).
// Uses 5s bounded micro-cache + in-flight singleflight deduplication; invalidated immediately on Publish/Retract.
func (s *Service) ListPublicPosts(ctx context.Context, handleOrHost string, limit int) (*Site, []Publication, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	key := fmt.Sprintf("%s:%d", strings.ToLower(strings.TrimSpace(handleOrHost)), limit)
	now := time.Now()

	s.listMu.Lock()
	if s.listCache != nil {
		if hit, ok := s.listCache[key]; ok && now.Before(hit.expiresAt) {
			s.listMu.Unlock()
			return hit.site, hit.posts, nil
		}
	}
	if s.listInflight != nil {
		if call, ok := s.listInflight[key]; ok {
			s.listMu.Unlock()
			select {
			case <-call.done:
				return call.site, call.posts, call.err
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			}
		}
	} else {
		s.listInflight = make(map[string]*publicListInflight)
	}
	call := &publicListInflight{done: make(chan struct{})}
	s.listInflight[key] = call
	s.listMu.Unlock()

	var site Site
	var posts []Publication
	var err error
	defer func() {
		call.site, call.posts, call.err = &site, posts, err
		s.listMu.Lock()
		delete(s.listInflight, key)
		if err == nil {
			if s.listCache == nil || len(s.listCache) >= 128 {
				s.listCache = make(map[string]publicListCacheEntry)
			}
			s.listCache[key] = publicListCacheEntry{site: &site, posts: posts, expiresAt: time.Now().Add(5 * time.Second)}
		}
		s.listMu.Unlock()
		close(call.done)
	}()

	err = s.appPool.WithPublicReadTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT id, tenant_id, handle, custom_domain, title, subtitle, owner_principal_id, bound_space_ids, status, created_at
			FROM publication_sites
			WHERE (handle = $1 OR custom_domain = $1) AND status = 'active'
		`, strings.ToLower(strings.TrimSpace(handleOrHost))).Scan(&site.ID, &site.TenantID, &site.Handle, &site.CustomDomain, &site.Title, &site.Subtitle, &site.OwnerPrincipalID, &site.BoundSpaceIDs, &site.Status, &site.CreatedAt)
		if err != nil {
			return domain.WrapError(http.StatusNotFound, domain.ErrNotFound, "public site not found", err)
		}
		rows, err := tx.Query(ctx, `
			SELECT id, site_id, logical_publication_id, revision, slug, source_document_id, document_version_id,
			       canonical_url, visibility, snapshot_title, snapshot_summary, snapshot_markdown, snapshot_hash,
			       authors_snapshot, tags_snapshot, published_at
			FROM publications
			WHERE site_id = $1 AND is_current = TRUE AND visibility = 'public' AND withdrawn_at IS NULL
			ORDER BY published_at DESC
			LIMIT $2
		`, site.ID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p Publication
			var authorsRaw []byte
			if err := rows.Scan(&p.ID, &p.SiteID, &p.LogicalPublicationID, &p.Revision, &p.Slug, &p.SourceDocumentID, &p.DocumentVersionID,
				&p.CanonicalURL, &p.Visibility, &p.Title, &p.Summary, &p.SnapshotMarkdown, &p.SnapshotHash,
				&authorsRaw, &p.Tags, &p.PublishedAt); err != nil {
				return err
			}
			_ = json.Unmarshal(authorsRaw, &p.Authors)
			p.FallbackMarkdown = s.catalog.RenderFallbackMarkdown(p.SnapshotMarkdown)
			posts = append(posts, p)
		}
		return rows.Err()
	})
	return &site, posts, err
}

var (
	reMDImage   = regexp.MustCompile(`!\[[^\]]*\]\((https?://[^)\s]+|/[^)\s]+)\)`)
	reHTMLImage = regexp.MustCompile(`(?i)<img[^>]+src=["'](https?://[^"'\s]+|/[^"'\s]+)["']`)
)

// StripMarkdownForList extracts lightweight cover_image & reading_minutes and drops full markdown bodies
// for list endpoints (?summary_only=1), cutting JSON payload by ~95%.
func StripMarkdownForList(posts []Publication) []Publication {
	out := make([]Publication, len(posts))
	for i, p := range posts {
		body := p.SnapshotMarkdown
		if body == "" {
			body = p.FallbackMarkdown
		}
		if p.CoverImage == "" && body != "" {
			if m := reMDImage.FindStringSubmatch(body); len(m) > 1 {
				p.CoverImage = m[1]
			} else if m := reHTMLImage.FindStringSubmatch(body); len(m) > 1 {
				p.CoverImage = m[1]
			}
		}
		if p.ReadingMinutes <= 0 {
			n := utf8.RuneCountInString(strings.TrimSpace(body))
			mins := (n + 449) / 450
			if mins < 1 {
				mins = 1
			}
			p.ReadingMinutes = mins
		}
		p.SnapshotMarkdown = ""
		p.FallbackMarkdown = ""
		out[i] = p
	}
	return out
}

// ResolvePublicBlobTenant checks whether blobID is explicitly referenced as a /blobs/<uuid> asset URL
// inside at least one active, non-withdrawn public or unlisted publication snapshot.
// Private workspace blobs not embedded in an active published snapshot return (uuid.Nil, false).
func (s *Service) ResolvePublicBlobTenant(ctx context.Context, blobID uuid.UUID) (uuid.UUID, bool) {
	if blobID == uuid.Nil {
		return uuid.Nil, false
	}

	now := time.Now()
	s.blobMu.Lock()
	if s.blobCache != nil {
		if entry, ok := s.blobCache[blobID]; ok && now.Before(entry.expiresAt) {
			s.blobMu.Unlock()
			return entry.tenantID, entry.ok
		}
	}
	if s.blobInflight == nil {
		s.blobInflight = make(map[uuid.UUID]*publicBlobInflight)
	}
	if inflight, ok := s.blobInflight[blobID]; ok {
		s.blobMu.Unlock()
		select {
		case <-inflight.done:
			return inflight.tenantID, inflight.ok
		case <-ctx.Done():
			return uuid.Nil, false
		}
	}
	inflight := &publicBlobInflight{done: make(chan struct{})}
	s.blobInflight[blobID] = inflight
	s.blobMu.Unlock()

	defer func() {
		s.blobMu.Lock()
		delete(s.blobInflight, blobID)
		s.blobMu.Unlock()
		close(inflight.done)
	}()

	needle := "/blobs/" + strings.ToLower(blobID.String())
	var tenantID uuid.UUID
	err := s.appPool.WithPublicReadTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT p.tenant_id
			FROM publications p
			JOIN publication_sites s ON s.id = p.site_id
			WHERE s.status = 'active'
			  AND p.is_current = TRUE
			  AND p.withdrawn_at IS NULL
			  AND p.visibility IN ('public', 'unlisted')
			  AND strpos(lower(p.snapshot_markdown), $1) > 0
			LIMIT 1
		`, needle).Scan(&tenantID)
	})
	ok := err == nil && tenantID != uuid.Nil
	if !ok {
		tenantID = uuid.Nil
	}
	inflight.tenantID = tenantID
	inflight.ok = ok

	// Only cache when context was not cancelled so transient aborts don't poison negative cache.
	if ctx.Err() == nil {
		ttl := 30 * time.Second
		if !ok {
			ttl = 5 * time.Second
		}
		s.blobMu.Lock()
		if s.blobCache == nil || len(s.blobCache) >= 1024 {
			s.blobCache = make(map[uuid.UUID]publicBlobCacheEntry, 64)
		}
		s.blobCache[blobID] = publicBlobCacheEntry{
			tenantID:  tenantID,
			ok:        ok,
			expiresAt: time.Now().Add(ttl),
		}
		s.blobMu.Unlock()
	}

	return tenantID, ok
}

// GetPublicPost reads a single public or unlisted post snapshot via WithPublicReadTx
// with a bounded 15s micro-cache + panic-safe singleflight (invalidated on Publish/Withdraw).
func (s *Service) GetPublicPost(ctx context.Context, handleOrHost, slug string) (*Site, *Publication, error) {
	normHandle := strings.ToLower(strings.TrimSpace(handleOrHost))
	cacheKey := normHandle + "\x00" + slug

	now := time.Now()
	s.postMu.Lock()
	if s.postCache != nil {
		if entry, ok := s.postCache[cacheKey]; ok && now.Before(entry.expiresAt) {
			s.postMu.Unlock()
			siteCopy := *entry.site
			postCopy := *entry.post
			return &siteCopy, &postCopy, nil
		}
	}
	if s.postInflight == nil {
		s.postInflight = make(map[string]*publicPostInflight)
	}
	if inflight, ok := s.postInflight[cacheKey]; ok {
		s.postMu.Unlock()
		select {
		case <-inflight.done:
			if inflight.err != nil {
				return nil, nil, inflight.err
			}
			siteCopy := *inflight.site
			postCopy := *inflight.post
			return &siteCopy, &postCopy, nil
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
	inflight := &publicPostInflight{done: make(chan struct{})}
	s.postInflight[cacheKey] = inflight
	s.postMu.Unlock()

	defer func() {
		s.postMu.Lock()
		delete(s.postInflight, cacheKey)
		s.postMu.Unlock()
		close(inflight.done)
	}()

	var site Site
	var p Publication
	err := s.appPool.WithPublicReadTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			SELECT id, tenant_id, handle, custom_domain, title, subtitle, owner_principal_id, bound_space_ids, status, created_at
			FROM publication_sites
			WHERE (handle = $1 OR custom_domain = $1) AND status = 'active'
		`, normHandle).Scan(&site.ID, &site.TenantID, &site.Handle, &site.CustomDomain, &site.Title, &site.Subtitle, &site.OwnerPrincipalID, &site.BoundSpaceIDs, &site.Status, &site.CreatedAt); err != nil {
			return domain.WrapError(http.StatusNotFound, domain.ErrNotFound, "public site not found", err)
		}
		var authorsRaw []byte
		if err := tx.QueryRow(ctx, `
			SELECT id, site_id, logical_publication_id, revision, slug, source_document_id, document_version_id,
			       canonical_url, visibility, snapshot_title, snapshot_summary, snapshot_markdown, snapshot_hash,
			       authors_snapshot, tags_snapshot, published_at
			FROM publications
			WHERE site_id = $1 AND slug = $2 AND is_current = TRUE AND withdrawn_at IS NULL AND visibility IN ('public', 'unlisted')
		`, site.ID, slug).Scan(&p.ID, &p.SiteID, &p.LogicalPublicationID, &p.Revision, &p.Slug, &p.SourceDocumentID, &p.DocumentVersionID,
			&p.CanonicalURL, &p.Visibility, &p.Title, &p.Summary, &p.SnapshotMarkdown, &p.SnapshotHash,
			&authorsRaw, &p.Tags, &p.PublishedAt); err != nil {
			return domain.WrapError(http.StatusNotFound, domain.ErrNotFound, "public post not found", err)
		}
		_ = json.Unmarshal(authorsRaw, &p.Authors)
		p.FallbackMarkdown = s.catalog.RenderFallbackMarkdown(p.SnapshotMarkdown)
		return nil
	})
	if err != nil {
		inflight.err = err
		return &site, &p, err
	}

	siteStored := site
	postStored := p
	inflight.site = &siteStored
	inflight.post = &postStored

	s.postMu.Lock()
	if s.postCache == nil || len(s.postCache) >= 512 {
		s.postCache = make(map[string]publicPostCacheEntry, 32)
	}
	s.postCache[cacheKey] = publicPostCacheEntry{
		site:      &siteStored,
		post:      &postStored,
		expiresAt: time.Now().Add(15 * time.Second),
	}
	s.postMu.Unlock()

	return &site, &p, nil
}

// RenderRSS generates a clean RSS 2.0 XML feed using static fallback markdown (never raw JS widgets).
func (s *Service) RenderRSS(site *Site, posts []Publication) ([]byte, error) {
	type rssItem struct {
		Title       string `xml:"title"`
		Link        string `xml:"link"`
		GUID        string `xml:"guid"`
		PubDate     string `xml:"pubDate"`
		Description string `xml:"description"`
	}
	type rssChannel struct {
		Title       string    `xml:"title"`
		Link        string    `xml:"link"`
		Description string    `xml:"description"`
		Items       []rssItem `xml:"item"`
	}
	type rssDoc struct {
		XMLName xml.Name   `xml:"rss"`
		Version string     `xml:"version,attr"`
		Channel rssChannel `xml:"channel"`
	}

	items := make([]rssItem, 0, len(posts))
	for _, p := range posts {
		link := fmt.Sprintf("%s/public/v1/sites/%s/posts/%s", s.publicBase, site.Handle, p.Slug)
		desc := p.Summary
		if desc == "" {
			desc = p.FallbackMarkdown
		}
		items = append(items, rssItem{
			Title:       p.Title,
			Link:        link,
			GUID:        p.LogicalPublicationID.String(),
			PubDate:     p.PublishedAt.Format(time.RFC1123Z),
			Description: desc,
		})
	}
	doc := rssDoc{
		Version: "2.0",
		Channel: rssChannel{
			Title:       site.Title,
			Link:        fmt.Sprintf("%s/public/v1/sites/%s/posts", s.publicBase, site.Handle),
			Description: site.Subtitle,
			Items:       items,
		},
	}
	out, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), out...), nil
}

// RenderLLMsTxt generates an AI-friendly llms.txt index of public posts only.
func (s *Service) RenderLLMsTxt(site *Site, posts []Publication) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n> %s\n\n## Published Articles\n\n", site.Title, site.Subtitle)
	for _, p := range posts {
		fmt.Fprintf(&b, "- [%s](%s/public/v1/sites/%s/posts/%s): %s\n", p.Title, s.publicBase, site.Handle, p.Slug, p.Summary)
	}
	return b.String()
}

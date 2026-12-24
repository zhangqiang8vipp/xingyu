package pub

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

const (
	// SiteListDefaultLimit and SiteListMaxLimit bound GET /api/v1/sites.
	SiteListDefaultLimit = 50
	SiteListMaxLimit     = 200
)

// SiteListOptions selects one keyset page of publication sites ordered by
// (created_at ASC, id ASC). Limit must be within [1, SiteListMaxLimit].
type SiteListOptions struct {
	Limit   int
	AfterAt time.Time
	AfterID uuid.UUID
}

// SitePage is one keyset page of publication sites plus the tenant-wide total.
type SitePage struct {
	Sites   []Site
	HasMore bool
	Total   int64
}

// ListSitesPage returns one keyset page of publication sites ordered by
// (created_at ASC, id ASC) together with the total number of sites in the
// tenant. ListSites used to return every site row at once; it is now keyset
// paginated so a tenant with many sites cannot load all rows in one response.
func (s *Service) ListSitesPage(ctx context.Context, pc *domain.PrincipalContext, opts SiteListOptions) (*SitePage, error) {
	limit := opts.Limit
	if limit <= 0 || limit > SiteListMaxLimit {
		limit = SiteListDefaultLimit
	}
	hasAfter := opts.AfterID != uuid.Nil
	page := &SitePage{Sites: []Site{}}
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, tenant_id, handle, title, COALESCE(subtitle, ''), custom_domain, status, created_at
			FROM publication_sites
			WHERE (NOT $1::boolean
			       OR created_at > $2
			       OR (created_at = $2 AND id > $3))
			ORDER BY created_at ASC, id ASC
			LIMIT $4
		`, hasAfter, opts.AfterAt, opts.AfterID, limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var st Site
			if err := rows.Scan(&st.ID, &st.TenantID, &st.Handle, &st.Title, &st.Subtitle, &st.CustomDomain, &st.Status, &st.CreatedAt); err != nil {
				return err
			}
			if len(page.Sites) == limit {
				page.HasMore = true
				break
			}
			page.Sites = append(page.Sites, st)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		return tx.QueryRow(ctx, `SELECT COUNT(*) FROM publication_sites`).Scan(&page.Total)
	})
	if err != nil {
		return nil, err
	}
	return page, nil
}

func (s *Service) ListPublicComments(ctx context.Context, handleOrHost, slug string) ([]PublicComment, error) {
	site, post, err := s.GetPublicPost(ctx, handleOrHost, slug)
	if err != nil {
		return nil, err
	}
	var out []PublicComment
	err = s.appPool.WithPublicReadTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, logical_publication_id, guest_name, body_text, status, created_at
			FROM publication_comments
			WHERE site_id = $1 AND logical_publication_id = $2 AND status = 'approved'
			ORDER BY created_at ASC LIMIT 100
		`, site.ID, post.LogicalPublicationID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c PublicComment
			if rows.Scan(&c.ID, &c.LogicalPublicationID, &c.GuestName, &c.BodyText, &c.Status, &c.CreatedAt) == nil {
				out = append(out, c)
			}
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) ModerateComment(ctx context.Context, pc *domain.PrincipalContext, commentID uuid.UUID, decision string) error {
	if decision != "approved" && decision != "rejected" && decision != "spam" {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "decision must be approved|rejected|spam", nil)
	}
	return s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE publication_comments SET status = $2 WHERE id = $1`, commentID, decision)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "comment not found", nil)
		}
		return nil
	})
}

func (s *Service) PublishedPosts(ctx context.Context, pc *domain.PrincipalContext, siteID uuid.UUID) ([]Publication, error) {
	out := make([]Publication, 0)
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, site_id, logical_publication_id, revision, slug, source_document_id, document_version_id,
			       canonical_url, visibility, snapshot_title, snapshot_summary, snapshot_markdown, snapshot_hash,
			       authors_snapshot, tags_snapshot, published_at
			FROM publications
			WHERE site_id = $1 AND is_current = TRUE AND withdrawn_at IS NULL
			ORDER BY published_at DESC LIMIT 100
		`, siteID)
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
			out = append(out, p)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) ModerationQueue(ctx context.Context, pc *domain.PrincipalContext, logicalPubID uuid.UUID) ([]PublicComment, error) {
	out := make([]PublicComment, 0)
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, logical_publication_id, guest_name, body_text, status, created_at
			FROM publication_comments
			WHERE logical_publication_id = $1
			ORDER BY created_at DESC LIMIT 100
		`, logicalPubID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c PublicComment
			if err := rows.Scan(&c.ID, &c.LogicalPublicationID, &c.GuestName, &c.BodyText, &c.Status, &c.CreatedAt); err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

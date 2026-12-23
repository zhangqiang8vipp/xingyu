package doc

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// GetBySlug resolves a readable document by slug without listing every space/document.
func (s *Service) GetBySlug(ctx context.Context, pc *domain.PrincipalContext, slug string) (*Document, error) {
	ref := strings.TrimSpace(slug)
	if ref == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "document slug is required", nil)
	}
	ids, err := s.authSvc.ReadableSpaceIDs(ctx, pc, nil)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "document not found: "+ref, nil)
	}
	var docID uuid.UUID
	err = s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id FROM documents
			WHERE slug = $1 AND space_id = ANY($2::uuid[])
			  AND deleted_at IS NULL AND lifecycle_status != 'withdrawn'
			ORDER BY updated_at DESC
			LIMIT 1
		`, ref, ids).Scan(&docID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "document not found: "+ref, nil)
	}
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, pc, docID)
}

// GetBySpaceAndSlug resolves one readable document by (space_id, slug). Unlike GetBySlug, this
// disambiguates duplicate slugs such as `xingyu-bootstrap-project` across multiple project spaces.
func (s *Service) GetBySpaceAndSlug(ctx context.Context, pc *domain.PrincipalContext, spaceID uuid.UUID, slug string) (*Document, error) {
	ref := strings.TrimSpace(slug)
	if ref == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "document slug is required", nil)
	}
	if _, err := s.authSvc.AuthorizeSpace(ctx, pc, spaceID, "viewer"); err != nil {
		return nil, err
	}
	var docID uuid.UUID
	err := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id FROM documents
			WHERE space_id = $1 AND slug = $2
			  AND deleted_at IS NULL AND lifecycle_status != 'withdrawn'
			ORDER BY updated_at DESC
			LIMIT 1
		`, spaceID, ref).Scan(&docID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "document not found: "+ref, nil)
	}
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, pc, docID)
}

// GetMany fetches documents in one SQL round-trip and applies the same fail-closed readable-space
// check as Get. Per-document failures (missing or forbidden) are returned separately so batch
// callers can report them inline without failing the whole batch.
func (s *Service) GetMany(ctx context.Context, pc *domain.PrincipalContext, ids []uuid.UUID) (map[uuid.UUID]*Document, map[uuid.UUID]error) {
	docs := make(map[uuid.UUID]*Document, len(ids))
	errs := make(map[uuid.UUID]error)
	if len(ids) == 0 {
		return docs, errs
	}
	unique := make([]uuid.UUID, 0, len(ids))
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	readable, err := s.authSvc.ReadableSpaceIDs(ctx, pc, nil)
	if err != nil {
		for _, id := range unique {
			errs[id] = err
		}
		return docs, errs
	}
	allowed := make(map[uuid.UUID]bool, len(readable))
	for _, id := range readable {
		allowed[id] = true
	}

	txErr := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, qerr := tx.Query(ctx, `
			SELECT id, tenant_id, workspace_id, space_id, slug, title, summary, ownership_type, owner_principal_id,
			       head_version, head_version_id, content_markdown, content_sha256, component_warnings, tags,
			       e2ee_enabled, e2ee_kid, e2ee_alg, lifecycle_status, security_epoch, created_at, updated_at
			FROM documents
			WHERE id = ANY($1::uuid[]) AND deleted_at IS NULL AND lifecycle_status != 'withdrawn'
		`, unique)
		if qerr != nil {
			return qerr
		}
		defer rows.Close()
		for rows.Next() {
			var d Document
			var warnRaw []byte
			if serr := rows.Scan(&d.ID, &d.TenantID, &d.WorkspaceID, &d.SpaceID, &d.Slug, &d.Title, &d.Summary, &d.OwnershipType, &d.OwnerPrincipalID,
				&d.HeadVersion, &d.HeadVersionID, &d.ContentMarkdown, &d.ContentSHA256, &warnRaw, &d.Tags,
				&d.E2EEEnabled, &d.E2EEKID, &d.E2EEAlg, &d.LifecycleStatus, &d.SecurityEpoch, &d.CreatedAt, &d.UpdatedAt); serr != nil {
				continue
			}
			if !allowed[d.SpaceID] {
				errs[d.ID] = domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "insufficient space permission (need viewer)", nil)
				continue
			}
			_ = json.Unmarshal(warnRaw, &d.ComponentWarnings)
			cp := d
			docs[d.ID] = &cp
		}
		return rows.Err()
	})
	if txErr != nil {
		for _, id := range unique {
			if docs[id] == nil && errs[id] == nil {
				errs[id] = txErr
			}
		}
		return docs, errs
	}

	for _, id := range unique {
		if _, ok := docs[id]; ok {
			continue
		}
		if _, ok := errs[id]; !ok {
			errs[id] = domain.NewError(http.StatusNotFound, domain.ErrNotFound, "document not found", nil)
		}
	}
	return docs, errs
}

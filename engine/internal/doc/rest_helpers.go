package doc

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

type DocumentSummary struct {
	ID              uuid.UUID `json:"id"`
	SpaceID         uuid.UUID `json:"space_id"`
	Slug            string    `json:"slug"`
	Title           string    `json:"title"`
	Summary         string    `json:"summary"`
	HeadVersion     int       `json:"head_version"`
	E2EEEnabled     bool      `json:"e2ee_enabled"`
	E2EEKID         string    `json:"e2ee_kid,omitempty"`
	LifecycleStatus string    `json:"lifecycle_status"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (s *Service) ListBySpace(ctx context.Context, pc *domain.PrincipalContext, spaceID uuid.UUID, limit int) ([]DocumentSummary, error) {
	if _, err := s.authSvc.AuthorizeSpace(ctx, pc, spaceID, "viewer"); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var out []DocumentSummary
	err := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, space_id, slug, title, summary, head_version, e2ee_enabled, e2ee_kid, lifecycle_status, updated_at
			FROM documents
			WHERE space_id = $1 AND deleted_at IS NULL
			ORDER BY updated_at DESC LIMIT $2
		`, spaceID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d DocumentSummary
			if rows.Scan(&d.ID, &d.SpaceID, &d.Slug, &d.Title, &d.Summary, &d.HeadVersion, &d.E2EEEnabled, &d.E2EEKID, &d.LifecycleStatus, &d.UpdatedAt) == nil {
				out = append(out, d)
			}
		}
		return rows.Err()
	})
	return out, err
}

// RollbackVersion reconstructs targetVersion and commits it as a new forward head_version (never destroys history).
func (s *Service) RollbackVersion(ctx context.Context, pc *domain.PrincipalContext, docID uuid.UUID, targetVersion int) (*UpdateResult, error) {
	cur, err := s.Get(ctx, pc, docID)
	if err != nil {
		return nil, err
	}
	md, err := s.ReconstructVersion(ctx, pc.TenantID, docID, targetVersion)
	if err != nil {
		return nil, err
	}
	return s.Update(ctx, pc, UpdateInput{
		DocumentID:      docID,
		BaseVersion:     cur.HeadVersion,
		ContentMarkdown: md,
		ChangeSummary:   fmt.Sprintf("rollback to version %d", targetVersion),
	})
}

type ProposalSummary struct {
	ID            uuid.UUID `json:"id"`
	DocumentID    uuid.UUID `json:"document_id"`
	BaseVersion   int       `json:"base_version"`
	ProposedTitle string    `json:"proposed_title"`
	Rationale     string    `json:"rationale"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
}

// docListLimit normalizes a per-document list limit; 1..50 is honored as given and anything
// outside falls back to the legacy 50 as a last-resort guard (REST and MCP validate strictly
// before calling).
func docListLimit(limit int) int {
	if limit <= 0 || limit > 50 {
		return 50
	}
	return limit
}

func (s *Service) ListProposals(ctx context.Context, pc *domain.PrincipalContext, docID uuid.UUID, limit int) ([]ProposalSummary, error) {
	if _, err := s.Get(ctx, pc, docID); err != nil {
		return nil, err
	}
	limit = docListLimit(limit)
	var out []ProposalSummary
	err := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, document_id, base_version, proposed_title, rationale, status, created_at
			FROM document_proposals WHERE document_id = $1 ORDER BY created_at DESC LIMIT $2
		`, docID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p ProposalSummary
			if rows.Scan(&p.ID, &p.DocumentID, &p.BaseVersion, &p.ProposedTitle, &p.Rationale, &p.Status, &p.CreatedAt) == nil {
				out = append(out, p)
			}
		}
		return rows.Err()
	})
	return out, err
}

// ListOpenProposals lists open proposals across the tenant (filtered to spaces readable by pc).
func (s *Service) ListOpenProposals(ctx context.Context, pc *domain.PrincipalContext, limit int) ([]ProposalSummary, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	out := make([]ProposalSummary, 0)
	err := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, document_id, base_version, proposed_title, rationale, status, created_at
			FROM document_proposals WHERE status = 'open' ORDER BY created_at DESC LIMIT $1
		`, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p ProposalSummary
			if rows.Scan(&p.ID, &p.DocumentID, &p.BaseVersion, &p.ProposedTitle, &p.Rationale, &p.Status, &p.CreatedAt) == nil {
				out = append(out, p)
			}
		}
		return rows.Err()
	})
	return out, err
}

// ReviewProposal approves (merges into trunk via Update) or rejects an open document proposal.
func (s *Service) ReviewProposal(ctx context.Context, pc *domain.PrincipalContext, proposalID uuid.UUID, decision, note string) (map[string]any, error) {
	dec := strings.ToLower(strings.TrimSpace(decision))
	if dec != "approve" && dec != "merge" && dec != "reject" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "decision must be 'approve' or 'reject'", nil)
	}
	var docID uuid.UUID
	var baseVer int
	var propTitle, propMD, status string
	err := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT document_id, base_version, proposed_title, proposed_markdown, status
			FROM document_proposals WHERE id = $1
		`, proposalID).Scan(&docID, &baseVer, &propTitle, &propMD, &status)
	})
	if err != nil {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "proposal not found", nil)
	}
	if status != "open" {
		return nil, domain.NewError(http.StatusConflict, domain.ErrConflict, "proposal is already "+status, nil)
	}
	existing, err := s.Get(ctx, pc, docID)
	if err != nil {
		return nil, err
	}
	if _, err := s.authSvc.AuthorizeSpace(ctx, pc, existing.SpaceID, "editor"); err != nil {
		return nil, err
	}
	if dec == "reject" {
		err = s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			_, e := tx.Exec(ctx, `
				UPDATE document_proposals SET status = 'rejected', reviewed_by = $2, review_note = $3, resolved_at = NOW()
				WHERE id = $1
			`, proposalID, pc.ActorID, strings.TrimSpace(note))
			return e
		})
		return map[string]any{"proposal_id": proposalID, "document_id": docID, "status": "rejected"}, err
	}
	// Approve & merge via standard Update (preserves 3-way merge & conflict safety)
	upd, err := s.Update(ctx, pc, UpdateInput{
		DocumentID:      docID,
		BaseVersion:     baseVer,
		Title:           propTitle,
		ContentMarkdown: propMD,
		ChangeSummary:   "merged proposal " + proposalID.String()[:8],
	})
	if err != nil {
		return nil, err
	}
	if upd.Status == "conflict" {
		return map[string]any{"proposal_id": proposalID, "document_id": docID, "status": "conflict", "conflict_id": upd.ConflictID}, nil
	}
	_ = s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `
			UPDATE document_proposals SET status = 'merged', reviewed_by = $2, review_note = $3, merged_version = $4, resolved_at = NOW()
			WHERE id = $1
		`, proposalID, pc.ActorID, strings.TrimSpace(note), upd.HeadVersion)
		return e
	})
	return map[string]any{"proposal_id": proposalID, "document_id": docID, "status": "merged", "head_version": upd.HeadVersion}, nil
}

type ConflictSummary struct {
	ID          uuid.UUID `json:"id"`
	DocumentID  uuid.UUID `json:"document_id"`
	BaseVersion int       `json:"base_version"`
	HeadVersion int       `json:"head_version"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

func (s *Service) ListConflicts(ctx context.Context, pc *domain.PrincipalContext, docID uuid.UUID, limit int) ([]ConflictSummary, error) {
	if _, err := s.Get(ctx, pc, docID); err != nil {
		return nil, err
	}
	limit = docListLimit(limit)
	var out []ConflictSummary
	err := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, document_id, base_version, head_version, status, created_at
			FROM document_conflicts WHERE document_id = $1 ORDER BY created_at DESC LIMIT $2
		`, docID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c ConflictSummary
			if rows.Scan(&c.ID, &c.DocumentID, &c.BaseVersion, &c.HeadVersion, &c.Status, &c.CreatedAt) == nil {
				out = append(out, c)
			}
		}
		return rows.Err()
	})
	return out, err
}

// ListOpenConflicts lists open 3-way merge conflict tickets across the tenant.
func (s *Service) ListOpenConflicts(ctx context.Context, pc *domain.PrincipalContext, limit int) ([]ConflictSummary, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	out := make([]ConflictSummary, 0)
	err := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, document_id, base_version, head_version, status, created_at
			FROM document_conflicts WHERE status = 'open' ORDER BY created_at DESC LIMIT $1
		`, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c ConflictSummary
			if rows.Scan(&c.ID, &c.DocumentID, &c.BaseVersion, &c.HeadVersion, &c.Status, &c.CreatedAt) == nil {
				out = append(out, c)
			}
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) ResolveConflict(ctx context.Context, pc *domain.PrincipalContext, conflictID uuid.UUID, resolvedMarkdown string) (*UpdateResult, error) {
	var docID uuid.UUID
	err := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT document_id FROM document_conflicts WHERE id = $1 AND status = 'open'`, conflictID).Scan(&docID)
	})
	if err != nil {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "open conflict not found", nil)
	}
	cur, err := s.Get(ctx, pc, docID)
	if err != nil {
		return nil, err
	}
	res, err := s.Update(ctx, pc, UpdateInput{
		DocumentID:      docID,
		BaseVersion:     cur.HeadVersion,
		ContentMarkdown: resolvedMarkdown,
		ChangeSummary:   "resolved merge conflict",
	})
	if err != nil {
		return nil, err
	}
	if res.Status == "updated" {
		_ = s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE document_conflicts SET status = 'resolved', resolved_by = $2, resolved_at = NOW() WHERE id = $1`, conflictID, pc.EffectiveUserID())
			return err
		})
	}
	return res, nil
}

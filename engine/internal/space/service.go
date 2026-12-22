package space

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/domain"
)

// Space represents a knowledge governance boundary.
type Space struct {
	ID                 uuid.UUID  `json:"id"`
	TenantID           uuid.UUID  `json:"tenant_id"`
	WorkspaceID        uuid.UUID  `json:"workspace_id"`
	ParentSpaceID      *uuid.UUID `json:"parent_space_id,omitempty"`
	Slug               string     `json:"slug"`
	Name               string     `json:"name"`
	Description        string     `json:"description"`
	Depth              int        `json:"depth"`
	SortKey            string     `json:"sort_key"`
	InheritParentACL   bool       `json:"inherit_parent_acl"`
	WritePolicy        string     `json:"write_policy"`
	AuthorizationEpoch int64      `json:"authorization_epoch"`
	EffectiveRole      string     `json:"effective_role,omitempty"`
	ChildCount         int        `json:"child_count"`
	DocumentCount      int        `json:"document_count"`
	CreatedAt          time.Time  `json:"created_at"`
}

type Service struct {
	pool     *db.Pool
	authSvc  *auth.Service
	maxDepth int
}

func NewService(pool *db.Pool, authSvc *auth.Service, maxDepth int) *Service {
	if maxDepth <= 0 {
		maxDepth = 12
	}
	return &Service{pool: pool, authSvc: authSvc, maxDepth: maxDepth}
}

type CreateSpaceInput struct {
	WorkspaceID      uuid.UUID  `json:"workspace_id"`
	ParentSpaceID    *uuid.UUID `json:"parent_space_id,omitempty"`
	Slug             string     `json:"slug"`
	Name             string     `json:"name"`
	Description      string     `json:"description"`
	InheritParentACL *bool      `json:"inherit_parent_acl,omitempty"`
	WritePolicy      string     `json:"write_policy"`
}

func (s *Service) CreateSpace(ctx context.Context, pc *domain.PrincipalContext, in CreateSpaceInput) (*Space, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Slug = strings.ToLower(strings.TrimSpace(in.Slug))
	if in.Name == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "space name is required", nil)
	}
	if in.Slug == "" {
		in.Slug = slugify(in.Name)
	}
	if in.WritePolicy == "" {
		in.WritePolicy = "direct"
	}
	inherit := true
	if in.InheritParentACL != nil {
		inherit = *in.InheritParentACL
	}

	depth := 0
	if in.ParentSpaceID != nil {
		if _, err := s.authSvc.AuthorizeSpace(ctx, pc, *in.ParentSpaceID, "admin"); err != nil {
			return nil, err
		}
		err := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT workspace_id, depth FROM spaces WHERE id = $1 AND deleted_at IS NULL`, *in.ParentSpaceID).Scan(&in.WorkspaceID, &depth)
		})
		if err != nil {
			return nil, domain.WrapError(http.StatusNotFound, domain.ErrNotFound, "parent space not found", err)
		}
		depth++
		if depth > s.maxDepth {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("max space nesting depth (%d) exceeded", s.maxDepth), nil)
		}
	}

	sp := &Space{
		ID:                 domain.NewID(),
		TenantID:           pc.TenantID,
		WorkspaceID:        in.WorkspaceID,
		ParentSpaceID:      in.ParentSpaceID,
		Slug:               in.Slug,
		Name:               in.Name,
		Description:        in.Description,
		Depth:              depth,
		SortKey:            "a0",
		InheritParentACL:   inherit,
		WritePolicy:        in.WritePolicy,
		AuthorizationEpoch: 1,
	}

	err := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO spaces (id, tenant_id, workspace_id, parent_space_id, slug, name, description, depth, sort_key, inherit_parent_acl, write_policy)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			RETURNING created_at
		`, sp.ID, sp.TenantID, sp.WorkspaceID, sp.ParentSpaceID, sp.Slug, sp.Name, sp.Description, sp.Depth, sp.SortKey, sp.InheritParentACL, sp.WritePolicy).Scan(&sp.CreatedAt); err != nil {
			return err
		}
		// Maintain space_closure: self-link + copy parent ancestors
		if _, err := tx.Exec(ctx, `
			INSERT INTO space_closure (tenant_id, ancestor_id, descendant_id, depth) VALUES ($1, $2, $2, 0)
		`, sp.TenantID, sp.ID); err != nil {
			return err
		}
		if sp.ParentSpaceID != nil {
			if _, err := tx.Exec(ctx, `
				INSERT INTO space_closure (tenant_id, ancestor_id, descendant_id, depth)
				SELECT tenant_id, ancestor_id, $1, depth + 1
				FROM space_closure
				WHERE descendant_id = $2
			`, sp.ID, *sp.ParentSpaceID); err != nil {
				return err
			}
		}
		// Creator receives direct owner grant when inherit_parent_acl is false or root space
		if !sp.InheritParentACL || sp.ParentSpaceID == nil {
			if _, err := tx.Exec(ctx, `
				INSERT INTO acl_grants (id, tenant_id, subject_type, subject_id, resource_type, resource_id, role, effect, grant_source, grant_status, granted_by)
				VALUES ($1, $2, 'user', $3, 'space', $4, 'owner', 'allow', 'direct', 'active', $3)
			`, domain.NewID(), sp.TenantID, pc.EffectiveUserID(), sp.ID); err != nil {
				return err
			}
		}
		return s.authSvc.WriteAuditTx(ctx, tx, pc, "space.create", "space", &sp.ID, "allow", "", map[string]any{"name": sp.Name})
	})
	if err != nil {
		return nil, err
	}
	return sp, nil
}

// ListReadableSpaces 返回可读空间及其直属可见子空间数、本层未删除文档数，计数不受列表条数限制。
func (s *Service) ListReadableSpaces(ctx context.Context, pc *domain.PrincipalContext, workspaceID *uuid.UUID, limit int) ([]Space, error) {
	if limit <= 0 || limit > 50 {
		limit = 50
	}
	ids, err := s.authSvc.ReadableSpaceIDs(ctx, pc, nil)
	if err != nil || len(ids) == 0 {
		return []Space{}, err
	}
	var out []Space
	err = s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, tenant_id, workspace_id, parent_space_id, slug, name, description, depth, sort_key, inherit_parent_acl, write_policy, authorization_epoch, created_at,
			       (SELECT count(*) FROM spaces c WHERE c.workspace_id = s.workspace_id AND c.parent_space_id = s.id
			          AND c.deleted_at IS NULL AND c.id = ANY($1::uuid[])),
			       (SELECT count(*) FROM documents d WHERE d.tenant_id = s.tenant_id AND d.space_id = s.id AND d.deleted_at IS NULL)
			FROM spaces s
			WHERE id = ANY($1::uuid[])
			  AND deleted_at IS NULL
			  AND ($2::uuid IS NULL OR workspace_id = $2)
			ORDER BY depth ASC, sort_key ASC, created_at ASC
			LIMIT $3
		`, ids, workspaceID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var sp Space
			if err := rows.Scan(&sp.ID, &sp.TenantID, &sp.WorkspaceID, &sp.ParentSpaceID, &sp.Slug, &sp.Name, &sp.Description, &sp.Depth, &sp.SortKey, &sp.InheritParentACL, &sp.WritePolicy, &sp.AuthorizationEpoch, &sp.CreatedAt, &sp.ChildCount, &sp.DocumentCount); err != nil {
				return err
			}
			out = append(out, sp)
		}
		return rows.Err()
	})
	return out, err
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if r == ' ' || r == '-' || r == '_' {
			b.WriteRune('-')
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		return "space-" + domain.RandomHex(3)
	}
	return res
}

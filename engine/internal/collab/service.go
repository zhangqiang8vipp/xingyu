package collab

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/security"
)

type Annotation struct {
	ID                uuid.UUID   `json:"id"`
	DocumentID        uuid.UUID   `json:"document_id"`
	ParentID          *uuid.UUID  `json:"parent_id,omitempty"`
	HeadingPath       string      `json:"heading_path"`
	QuoteExact        string      `json:"quote_exact"`
	QuotePrefix       string      `json:"quote_prefix"`
	QuoteSuffix       string      `json:"quote_suffix"`
	LineHint          int         `json:"line_hint"`
	BodyMarkdown      string      `json:"body_markdown"`
	Mentions          []uuid.UUID `json:"mentions"`
	Status            string      `json:"status"` // open | resolved | orphaned
	AuthorPrincipalID uuid.UUID   `json:"author_principal_id"`
	CreatedAt         time.Time   `json:"created_at"`
}

type VerificationRecord struct {
	DocumentID         uuid.UUID `json:"document_id"`
	VerifyIntervalDays int       `json:"verify_interval_days"`
	VerifiedBy         uuid.UUID `json:"verified_by"`
	VerifiedAt         time.Time `json:"verified_at"`
	VerifiedUntil      time.Time `json:"verified_until"`
	Notes              string    `json:"notes"`
}

type RealtimeSession struct {
	ID               uuid.UUID   `json:"id"`
	DocumentID       uuid.UUID   `json:"document_id"`
	BaseVersion      int         `json:"base_version"`
	Protocol         string      `json:"protocol"`
	StateVectorB64   string      `json:"state_vector_b64"`
	Participants     []uuid.UUID `json:"active_participants"`
	Status           string      `json:"status"`
	CommittedVersion *int        `json:"committed_version,omitempty"`
}

type Service struct {
	appPool   *db.Pool
	adminPool *db.Pool
	authSvc   *auth.Service
	docSvc    *doc.Service
}

func NewService(appPool, adminPool *db.Pool, authSvc *auth.Service, docSvc *doc.Service) *Service {
	return &Service{appPool: appPool, adminPool: adminPool, authSvc: authSvc, docSvc: docSvc}
}

// AddAnnotation creates a W3C Web Annotation with elastic quote/prefix/suffix anchors.
func (s *Service) AddAnnotation(ctx context.Context, pc *domain.PrincipalContext, in Annotation) (*Annotation, error) {
	d, err := s.docSvc.Get(ctx, pc, in.DocumentID)
	if err != nil {
		return nil, err
	}
	if _, err := s.authSvc.AuthorizeSpace(ctx, pc, d.SpaceID, "commenter"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.BodyMarkdown) == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "annotation body is required", nil)
	}
	in.ID = domain.NewID()
	in.Status = "open"
	in.AuthorPrincipalID = pc.ActorID
	if in.Mentions == nil {
		in.Mentions = []uuid.UUID{}
	}
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO document_annotations (
				id, tenant_id, document_id, parent_id, heading_path, quote_exact, quote_prefix, quote_suffix,
				line_hint, body_markdown, mentions, status, author_principal_id
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, 'open', $12)
			RETURNING created_at
		`, in.ID, pc.TenantID, in.DocumentID, in.ParentID, in.HeadingPath, in.QuoteExact, in.QuotePrefix, in.QuoteSuffix,
			in.LineHint, in.BodyMarkdown, in.Mentions, in.AuthorPrincipalID).Scan(&in.CreatedAt)
	})
	return &in, err
}

// ReanchorAnnotations checks open annotations against current document Markdown;
// marks annotations whose quote_exact disappeared as 'orphaned' without losing discussion history.
func (s *Service) ReanchorAnnotations(ctx context.Context, pc *domain.PrincipalContext, docID uuid.UUID) (anchored int, orphaned int, err error) {
	d, err := s.docSvc.Get(ctx, pc, docID)
	if err != nil {
		return 0, 0, err
	}
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, quote_exact FROM document_annotations WHERE document_id = $1 AND status = 'open'
		`, docID)
		if err != nil {
			return err
		}
		type item struct {
			id    uuid.UUID
			quote string
		}
		var list []item
		for rows.Next() {
			var it item
			if rows.Scan(&it.id, &it.quote) == nil {
				list = append(list, it)
			}
		}
		rows.Close()
		for _, it := range list {
			if it.quote == "" || strings.Contains(d.ContentMarkdown, it.quote) {
				anchored++
			} else {
				_, _ = tx.Exec(ctx, `UPDATE document_annotations SET status = 'orphaned', updated_at = NOW() WHERE id = $1`, it.id)
				orphaned++
			}
		}
		return nil
	})
	return anchored, orphaned, err
}

// VerifyDocument records or refreshes knowledge freshness verification.
func (s *Service) VerifyDocument(ctx context.Context, pc *domain.PrincipalContext, docID uuid.UUID, intervalDays int, notes string) (*VerificationRecord, error) {
	d, err := s.docSvc.Get(ctx, pc, docID)
	if err != nil {
		return nil, err
	}
	if _, err := s.authSvc.AuthorizeSpace(ctx, pc, d.SpaceID, "editor"); err != nil {
		return nil, err
	}
	if intervalDays <= 0 {
		intervalDays = 90
	}
	now := time.Now().UTC()
	until := now.Add(time.Duration(intervalDays) * 24 * time.Hour)
	rec := &VerificationRecord{
		DocumentID:         docID,
		VerifyIntervalDays: intervalDays,
		VerifiedBy:         pc.EffectiveUserID(),
		VerifiedAt:         now,
		VerifiedUntil:      until,
		Notes:              notes,
	}
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO verification_records (id, tenant_id, document_id, verify_interval_days, verified_by, verified_at, verified_until, notes)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (document_id) DO UPDATE
			SET verify_interval_days = EXCLUDED.verify_interval_days,
			    verified_by = EXCLUDED.verified_by,
			    verified_at = EXCLUDED.verified_at,
			    verified_until = EXCLUDED.verified_until,
			    notes = EXCLUDED.notes
		`, domain.NewID(), pc.TenantID, docID, intervalDays, rec.VerifiedBy, now, until, notes)
		return err
	})
	return rec, err
}

// ListStaleDocuments returns documents whose verification window has expired.
func (s *Service) ListStaleDocuments(ctx context.Context, pc *domain.PrincipalContext) ([]VerificationRecord, error) {
	var out []VerificationRecord
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT document_id, verify_interval_days, verified_by, verified_at, verified_until, notes
			FROM verification_records
			WHERE verified_until < NOW()
			ORDER BY verified_until ASC
			LIMIT 50
		`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r VerificationRecord
			if rows.Scan(&r.DocumentID, &r.VerifyIntervalDays, &r.VerifiedBy, &r.VerifiedAt, &r.VerifiedUntil, &r.Notes) == nil {
				out = append(out, r)
			}
		}
		return rows.Err()
	})
	return out, err
}

// CreateOrgGroup creates an optional unit/team group inside a tenant.
func (s *Service) CreateOrgGroup(ctx context.Context, pc *domain.PrincipalContext, groupType, slug, name, desc string, parentID *uuid.UUID) (uuid.UUID, error) {
	id := domain.NewID()
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO org_groups (id, tenant_id, parent_group_id, group_type, slug, name, description)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
		`, id, pc.TenantID, parentID, groupType, slug, name, desc)
		return err
	})
	return id, err
}

// CreateInvitation generates a time-limited, usage-limited, revocable invite link token.
// Arguments are validated before any database access and only administrators of the target
// resource may create invitations, within their own role ceiling (§148).
func (s *Service) CreateInvitation(ctx context.Context, pc *domain.PrincipalContext, resourceType string, resourceID uuid.UUID, role string, maxUses, ttlHours int) (uuid.UUID, string, error) {
	in, err := normalizeInvitationInput(pc, resourceType, resourceID, role, maxUses, ttlHours)
	if err != nil {
		return uuid.Nil, "", err
	}
	if s == nil || s.appPool == nil {
		return uuid.Nil, "", domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	if err := s.authorizeInvitation(ctx, pc, in); err != nil {
		return uuid.Nil, "", err
	}
	id := domain.NewID()
	plain := "xy_inv_" + domain.RandomHex(20)
	hash := security.SHA256Hex(plain)
	exp := time.Now().UTC().Add(time.Duration(in.ttlHours) * time.Hour)
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO workspace_invitations (id, tenant_id, resource_type, resource_id, role, token_hash, max_uses, created_by, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		`, id, pc.TenantID, in.resourceType, in.resourceID, in.role, hash, in.maxUses, pc.EffectiveUserID(), exp)
		return err
	})
	return id, plain, err
}

// AcceptInvitation atomically redeems an invite token and grants ACL to the joining user.
func (s *Service) AcceptInvitation(ctx context.Context, joiningPrincipalID uuid.UUID, rawToken string) (uuid.UUID, error) {
	if len(rawToken) > invitationTokenMaxBytes {
		return uuid.Nil, invitationBadRequest("token must be at most 4096 bytes")
	}
	if s == nil || s.adminPool == nil {
		return uuid.Nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	hash := security.SHA256Hex(rawToken)
	var invID, tenantID, resID uuid.UUID
	var resType, role string
	var maxUses, usedCount int
	var exp time.Time

	tx, err := s.adminPool.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	err = tx.QueryRow(ctx, `
		SELECT id, tenant_id, resource_type, resource_id, role, max_uses, used_count, expires_at
		FROM workspace_invitations
		WHERE token_hash = $1 AND revoked_at IS NULL
		FOR UPDATE
	`, hash).Scan(&invID, &tenantID, &resType, &resID, &role, &maxUses, &usedCount, &exp)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "invitation invalid or revoked", nil)
	}
	if err != nil {
		return uuid.Nil, err
	}
	if exp.Before(time.Now().UTC()) || usedCount >= maxUses {
		return uuid.Nil, domain.NewError(http.StatusConflict, domain.ErrConflict, "invitation expired or exhausted", nil)
	}
	_, _ = tx.Exec(ctx, `SELECT set_config('app.current_tenant_id', $1, true)`, tenantID.String())
	_, _ = tx.Exec(ctx, `UPDATE workspace_invitations SET used_count = used_count + 1 WHERE id = $1`, invID)

	grantID := domain.NewID()
	if resType == "org_group" {
		_, err = tx.Exec(ctx, `
			INSERT INTO org_group_members (tenant_id, group_id, principal_id, role)
			VALUES ($1, $2, $3, 'member') ON CONFLICT DO NOTHING
		`, tenantID, resID, joiningPrincipalID)
	} else {
		_, err = tx.Exec(ctx, `
			INSERT INTO acl_grants (id, tenant_id, subject_type, subject_id, resource_type, resource_id, role, effect, grant_source, grant_status)
			VALUES ($1, $2, 'user', $3, $4, $5, $6, 'allow', 'invitation', 'active')
		`, grantID, tenantID, joiningPrincipalID, resType, resID, role)
	}
	if err != nil {
		return uuid.Nil, err
	}
	// Redeeming an invitation changes the resource ACL: bump its authorization_epoch so cached
	// authorization decisions are invalidated (mirrors InviteRoomMember, §148).
	if resType != "org_group" {
		switch resType {
		case "space":
			_, _ = tx.Exec(ctx, `UPDATE spaces SET authorization_epoch = authorization_epoch + 1, updated_at = NOW() WHERE id = $1`, resID)
		case "workspace":
			_, _ = tx.Exec(ctx, `UPDATE workspaces SET authorization_epoch = authorization_epoch + 1, updated_at = NOW() WHERE id = $1`, resID)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, err
	}
	return resID, nil
}

// StartRealtimeSession opens a pluggable CRDT/Yjs editing session anchored to the document's current head_version.
func (s *Service) StartRealtimeSession(ctx context.Context, pc *domain.PrincipalContext, docID uuid.UUID) (*RealtimeSession, error) {
	d, err := s.docSvc.Get(ctx, pc, docID)
	if err != nil {
		return nil, err
	}
	if _, err := s.authSvc.AuthorizeSpace(ctx, pc, d.SpaceID, "editor"); err != nil {
		return nil, err
	}
	sess := &RealtimeSession{
		ID:           domain.NewID(),
		DocumentID:   docID,
		BaseVersion:  d.HeadVersion,
		Protocol:     "yjs/v1",
		Participants: []uuid.UUID{pc.ActorID},
		Status:       "active",
	}
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO realtime_sessions (id, tenant_id, document_id, base_version, protocol, active_participants, status)
			VALUES ($1, $2, $3, $4, $5, $6, 'active')
		`, sess.ID, pc.TenantID, docID, sess.BaseVersion, sess.Protocol, sess.Participants)
		return err
	})
	return sess, err
}

// FlushRealtimeSession commits converged Markdown from a CRDT session back into the Git-level document_versions SOT.
func (s *Service) FlushRealtimeSession(ctx context.Context, pc *domain.PrincipalContext, sessionID uuid.UUID, convergedMarkdown string) (*doc.UpdateResult, error) {
	var docID uuid.UUID
	var baseVer int
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT document_id, base_version FROM realtime_sessions WHERE id = $1 AND status = 'active'`, sessionID).Scan(&docID, &baseVer)
	})
	if err != nil {
		return nil, domain.WrapError(http.StatusNotFound, domain.ErrNotFound, "active realtime session not found", err)
	}
	res, err := s.docSvc.Update(ctx, pc, doc.UpdateInput{
		DocumentID:      docID,
		BaseVersion:     baseVer,
		ContentMarkdown: convergedMarkdown,
		ChangeSummary:   "crdt session flush",
	})
	if err != nil {
		return nil, err
	}
	if res.Status == "updated" {
		_ = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `
				UPDATE realtime_sessions SET status = 'flushed', committed_version = $2, updated_at = NOW() WHERE id = $1
			`, sessionID, res.HeadVersion)
			return err
		})
	}
	return res, nil
}

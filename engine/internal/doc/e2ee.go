package doc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/guomi"
	"github.com/xingyu/engine/internal/security"
)

type E2EEKeyRecord struct {
	ID              uuid.UUID  `json:"id"`
	PrincipalID     uuid.UUID  `json:"principal_id"`
	KID             string     `json:"kid"`
	Label           string     `json:"label"`
	Algorithm       string     `json:"algorithm"`
	PublicKey       string     `json:"public_key"`
	Fingerprint     string     `json:"fingerprint"`
	EncryptedBackup string     `json:"encrypted_backup,omitempty"`
	Status          string     `json:"status"`
	CreatedAt       time.Time  `json:"created_at"`
	RotatedAt       *time.Time `json:"rotated_at,omitempty"`
	RevokedAt       *time.Time `json:"revoked_at,omitempty"`
}

type RegisterE2EEKeyInput struct {
	KID             string `json:"kid"`
	Label           string `json:"label"`
	PublicKey       string `json:"public_key"`
	EncryptedBackup string `json:"encrypted_backup,omitempty"`
}

// E2EE key listing limits bound GET /api/v1/e2ee/keys. The endpoint used to
// return every key in one response; it now serves keyset pages ordered by
// ((principal_id = caller) DESC, created_at DESC, id DESC).
const (
	E2EEKeyListDefaultLimit = 100
	E2EEKeyListMaxLimit     = 200
)

// E2EEKeyListOptions selects one keyset page of E2EE keys. Scope "tenant"
// lists every principal's active keys with the caller's keys first; any other
// scope lists the caller's own keys in every status. BeforeOwn/BeforeAt/
// BeforeID form the keyset position and are ignored unless BeforeID is set.
type E2EEKeyListOptions struct {
	Scope     string
	Limit     int
	BeforeOwn bool
	BeforeAt  time.Time
	BeforeID  uuid.UUID
}

// E2EEKeyPage is one keyset page of E2EE keys plus the caller-visible total.
type E2EEKeyPage struct {
	Keys    []E2EEKeyRecord
	HasMore bool
	Total   int64
}

// ListE2EEKeysPage returns one keyset page of E2EE keys together with the
// total count matching the same scope.
func (s *Service) ListE2EEKeysPage(ctx context.Context, pc *domain.PrincipalContext, opts E2EEKeyListOptions) (*E2EEKeyPage, error) {
	limit := opts.Limit
	if limit <= 0 || limit > E2EEKeyListMaxLimit {
		limit = E2EEKeyListDefaultLimit
	}
	hasBefore := opts.BeforeID != uuid.Nil
	caller := pc.EffectiveUserID()
	page := &E2EEKeyPage{Keys: []E2EEKeyRecord{}}
	err := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var (
			rows pgx.Rows
			qErr error
		)
		if opts.Scope == "tenant" {
			rows, qErr = tx.Query(ctx, `
				SELECT id, principal_id, kid, label, algorithm, public_key, fingerprint,
				       CASE WHEN principal_id = $1 THEN encrypted_backup ELSE '' END,
				       status, created_at, rotated_at, revoked_at
				FROM user_e2ee_keys
				WHERE status = 'active'
				  AND (NOT $2::boolean
				       OR ((principal_id = $1), created_at, id) < ($3::boolean, $4::timestamptz, $5::uuid))
				ORDER BY (principal_id = $1) DESC, created_at DESC, id DESC
				LIMIT $6
			`, caller, hasBefore, opts.BeforeOwn, opts.BeforeAt, opts.BeforeID, limit+1)
		} else {
			rows, qErr = tx.Query(ctx, `
				SELECT id, principal_id, kid, label, algorithm, public_key, fingerprint,
				       encrypted_backup, status, created_at, rotated_at, revoked_at
				FROM user_e2ee_keys
				WHERE principal_id = $1
				  AND (NOT $2::boolean
				       OR (created_at, id) < ($3::timestamptz, $4::uuid))
				ORDER BY created_at DESC, id DESC
				LIMIT $5
			`, caller, hasBefore, opts.BeforeAt, opts.BeforeID, limit+1)
		}
		if qErr != nil {
			return qErr
		}
		for rows.Next() {
			var r E2EEKeyRecord
			if err := rows.Scan(
				&r.ID, &r.PrincipalID, &r.KID, &r.Label, &r.Algorithm, &r.PublicKey, &r.Fingerprint,
				&r.EncryptedBackup, &r.Status, &r.CreatedAt, &r.RotatedAt, &r.RevokedAt,
			); err != nil {
				rows.Close()
				return err
			}
			if len(page.Keys) == limit {
				page.HasMore = true
				break
			}
			page.Keys = append(page.Keys, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if opts.Scope == "tenant" {
			return tx.QueryRow(ctx, `SELECT COUNT(*) FROM user_e2ee_keys WHERE status = 'active'`).Scan(&page.Total)
		}
		return tx.QueryRow(ctx, `SELECT COUNT(*) FROM user_e2ee_keys WHERE principal_id = $1`, caller).Scan(&page.Total)
	})
	if err != nil {
		return nil, err
	}
	return page, nil
}

// ListE2EEKeys returns at most one max-sized page of E2EE keys for internal
// callers (MCP key resolution). HTTP listing uses ListE2EEKeysPage.
func (s *Service) ListE2EEKeys(ctx context.Context, pc *domain.PrincipalContext, scope string) ([]E2EEKeyRecord, error) {
	page, err := s.ListE2EEKeysPage(ctx, pc, E2EEKeyListOptions{Scope: scope, Limit: E2EEKeyListMaxLimit})
	if err != nil {
		return nil, err
	}
	return page.Keys, nil
}

// E2EE key registration caps. A principal may keep at most
// E2EEKeyActiveMaxPerPrincipal active keys (rotating or revoking frees a slot)
// and at most E2EEKeyTotalMaxPerPrincipal rows in any status, so repeated
// register/revoke cycles cannot grow storage without bound.
const (
	E2EEKeyActiveMaxPerPrincipal = 32
	E2EEKeyTotalMaxPerPrincipal  = 200
)

func (s *Service) RegisterE2EEKey(ctx context.Context, pc *domain.PrincipalContext, in RegisterE2EEKeyInput) (*E2EEKeyRecord, error) {
	kid := strings.TrimSpace(in.KID)
	if len(kid) > 128 {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "kid must be at most 128 bytes", nil)
	}
	label := strings.TrimSpace(in.Label)
	if utf8.RuneCountInString(label) > 120 {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "label must be at most 120 characters", nil)
	}
	_, normPub, err := guomi.ParseSM2Public(in.PublicKey)
	if err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid SM2 public key: "+err.Error(), nil)
	}
	fp, err := guomi.SM2Fingerprint(normPub)
	if err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, err.Error(), nil)
	}
	if kid == "" {
		kid = "sm2-" + fp[:8]
	}
	if label == "" {
		label = "主私钥"
	}
	backup := strings.TrimSpace(in.EncryptedBackup)
	if backup != "" {
		var tmp map[string]any
		if json.Unmarshal([]byte(backup), &tmp) != nil || tmp["type"] != "xingyu-keyring-backup" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid encrypted_backup envelope", nil)
		}
	}

	var rec E2EEKeyRecord
	err = s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		// Serialize registrations per principal so concurrent calls cannot both
		// pass the caps below and overshoot them.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('e2ee_keys:' || $1::text))`, pc.EffectiveUserID()); err != nil {
			return err
		}
		var keyActive, keyTotal int
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*) FILTER (WHERE status = 'active' AND kid <> $2),
			       COUNT(*) FILTER (WHERE kid <> $2)
			FROM user_e2ee_keys WHERE principal_id = $1
		`, pc.EffectiveUserID(), kid).Scan(&keyActive, &keyTotal); err != nil {
			return err
		}
		if keyActive >= E2EEKeyActiveMaxPerPrincipal {
			return domain.NewError(http.StatusConflict, domain.ErrConflict, fmt.Sprintf("active E2EE key limit reached (max %d); rotate or revoke a key first", E2EEKeyActiveMaxPerPrincipal), nil)
		}
		if keyTotal >= E2EEKeyTotalMaxPerPrincipal {
			return domain.NewError(http.StatusConflict, domain.ErrConflict, fmt.Sprintf("E2EE key limit reached (max %d); reuse an existing kid", E2EEKeyTotalMaxPerPrincipal), nil)
		}
		return tx.QueryRow(ctx, `
			INSERT INTO user_e2ee_keys (id, tenant_id, principal_id, kid, label, algorithm, public_key, fingerprint, encrypted_backup, status)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'active')
			ON CONFLICT (tenant_id, principal_id, kid) DO UPDATE
			SET label = EXCLUDED.label,
			    public_key = EXCLUDED.public_key,
			    fingerprint = EXCLUDED.fingerprint,
			    encrypted_backup = CASE WHEN EXCLUDED.encrypted_backup <> '' THEN EXCLUDED.encrypted_backup ELSE user_e2ee_keys.encrypted_backup END,
			    status = 'active',
			    rotated_at = NULL,
			    revoked_at = NULL
			RETURNING id, principal_id, kid, label, algorithm, public_key, fingerprint, encrypted_backup, status, created_at, rotated_at, revoked_at
		`, domain.NewID(), pc.TenantID, pc.EffectiveUserID(), kid, label, guomi.SuiteID, normPub, fp, backup).Scan(
			&rec.ID, &rec.PrincipalID, &rec.KID, &rec.Label, &rec.Algorithm, &rec.PublicKey, &rec.Fingerprint,
			&rec.EncryptedBackup, &rec.Status, &rec.CreatedAt, &rec.RotatedAt, &rec.RevokedAt,
		)
	})
	if err != nil {
		return nil, err
	}
	_ = s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return s.authSvc.WriteAuditTx(ctx, tx, pc, "e2ee.key_register", "e2ee_key", &rec.ID, "allow", "", map[string]any{"kid": kid, "fp": fp})
	})
	return &rec, nil
}

func (s *Service) UpdateE2EEKeyStatus(ctx context.Context, pc *domain.PrincipalContext, kid, nextStatus string) error {
	if nextStatus != "rotated" && nextStatus != "revoked" {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "status must be rotated or revoked", nil)
	}
	return s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var resErr error
		if nextStatus == "rotated" {
			_, resErr = tx.Exec(ctx, `UPDATE user_e2ee_keys SET status = 'rotated', rotated_at = NOW() WHERE principal_id = $1 AND kid = $2`, pc.EffectiveUserID(), kid)
		} else {
			_, resErr = tx.Exec(ctx, `UPDATE user_e2ee_keys SET status = 'revoked', revoked_at = NOW() WHERE principal_id = $1 AND kid = $2`, pc.EffectiveUserID(), kid)
		}
		if resErr != nil {
			return resErr
		}
		return s.authSvc.WriteAuditTx(ctx, tx, pc, "e2ee.key_"+nextStatus, "e2ee_key", nil, "allow", "", map[string]any{"kid": kid})
	})
}

// PurgePlaintextHistory destroys all historical document_versions & plaintext chunks for an active E2EE document,
// leaving only the current encrypted head snapshot so stolen DB backups contain zero prior plaintext.
func (s *Service) PurgePlaintextHistory(ctx context.Context, pc *domain.PrincipalContext, docID uuid.UUID) (int64, error) {
	var spaceID uuid.UUID
	var e2eeEnabled bool
	var headVer int
	var headVerID uuid.UUID
	var contentMD, title, sha string

	err := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT space_id, e2ee_enabled, head_version, head_version_id, content_markdown, title, content_sha256
			FROM documents WHERE id = $1 AND deleted_at IS NULL
		`, docID).Scan(&spaceID, &e2eeEnabled, &headVer, &headVerID, &contentMD, &title, &sha)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "document not found", nil)
	}
	if err != nil {
		return 0, err
	}
	if _, err := s.authSvc.AuthorizeSpace(ctx, pc, spaceID, "editor"); err != nil {
		return 0, err
	}
	hasVault := strings.Contains(contentMD, "```"+"xingyu-vault") || strings.Contains(contentMD, "`xyv1:")
	if !e2eeEnabled && !hasVault {
		return 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "only e2ee_enabled or vault-embedded documents can purge plaintext history", nil)
	}
	if e2eeEnabled {
		if _, err := guomi.ParseDocEnvelope(contentMD); err != nil {
			return 0, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "head content is not a valid E2EE envelope", nil)
		}
	}

	var deletedVersions int64
	err = s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		// Null out parent_version_id on head before deleting older versions
		if _, err := tx.Exec(ctx, `
			UPDATE document_versions
			SET parent_version_id = NULL, is_snapshot = TRUE, snapshot_markdown = $2, reverse_patch = NULL, title = $3, content_sha256 = $4
			WHERE id = $1
		`, headVerID, contentMD, title, sha); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM document_versions WHERE document_id = $1 AND id <> $2`, docID, headVerID)
		if err != nil {
			return err
		}
		deletedVersions = tag.RowsAffected()
		if e2eeEnabled {
			_, _ = tx.Exec(ctx, `DELETE FROM document_chunks WHERE document_id = $1 AND (is_public_snapshot = TRUE OR e2ee_enabled = FALSE)`, docID)
			_, _ = tx.Exec(ctx, `DELETE FROM document_proposals WHERE document_id = $1`, docID)
			_, _ = tx.Exec(ctx, `DELETE FROM document_conflicts WHERE document_id = $1`, docID)
			_, _ = tx.Exec(ctx, `UPDATE publications SET withdrawn_at = NOW(), is_current = FALSE WHERE source_document_id = $1 AND withdrawn_at IS NULL`, docID)
		}
		return s.authSvc.WriteAuditTx(ctx, tx, pc, "document.purge_plaintext", "document", &docID, "allow", "", map[string]any{"purged_versions": deletedVersions, "head_version": headVer, "e2ee": e2eeEnabled})
	})
	return deletedVersions, err
}

// ListVaultDocuments returns all active documents in caller's readable spaces that are E2EE or embed xingyu-vault blocks.
func (s *Service) ListVaultDocuments(ctx context.Context, pc *domain.PrincipalContext) ([]Document, error) {
	readable, err := s.authSvc.ReadableSpaceIDs(ctx, pc, nil)
	if err != nil || len(readable) == 0 {
		return []Document{}, err
	}
	out := make([]Document, 0)
	err = s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT id, tenant_id, workspace_id, space_id, slug, title, summary, ownership_type, owner_principal_id, head_version, head_version_id, content_markdown, content_sha256, tags, e2ee_enabled, e2ee_kid, e2ee_alg, lifecycle_status, security_epoch, created_at, updated_at FROM documents WHERE space_id = ANY($1::uuid[]) AND deleted_at IS NULL AND lifecycle_status = 'active' AND (e2ee_enabled = TRUE OR content_markdown LIKE '%```xingyu-vault%' OR content_markdown LIKE '%`xyv1:%') ORDER BY updated_at DESC LIMIT 200", readable)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d Document
			if err := rows.Scan(
				&d.ID, &d.TenantID, &d.WorkspaceID, &d.SpaceID, &d.Slug, &d.Title, &d.Summary, &d.OwnershipType, &d.OwnerPrincipalID,
				&d.HeadVersion, &d.HeadVersionID, &d.ContentMarkdown, &d.ContentSHA256, &d.Tags,
				&d.E2EEEnabled, &d.E2EEKID, &d.E2EEAlg, &d.LifecycleStatus, &d.SecurityEpoch, &d.CreatedAt, &d.UpdatedAt,
			); err != nil {
				return err
			}
			out = append(out, d)
		}
		return rows.Err()
	})
	return out, err
}

type RotateDocEntry struct {
	DocumentID      uuid.UUID `json:"document_id"`
	BaseVersion     int       `json:"base_version"`
	Title           string    `json:"title,omitempty"`
	ContentMarkdown string    `json:"content_markdown"`
	E2EEEnabled     bool      `json:"e2ee_enabled"`
}

type RotateBatchInput struct {
	OldKID       string           `json:"old_kid"`
	NewKID       string           `json:"new_kid"`
	PurgeHistory bool             `json:"purge_history"`
	Documents    []RotateDocEntry `json:"documents"`
}

func (s *Service) RotateE2EEBatch(ctx context.Context, pc *domain.PrincipalContext, in RotateBatchInput) (int, error) {
	updated := 0
	for _, entry := range in.Documents {
		if entry.E2EEEnabled {
			if _, err := guomi.ParseDocEnvelope(entry.ContentMarkdown); err != nil {
				return updated, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "plaintext_private_rejected: "+err.Error(), nil)
			}
		}
		e2eeFlag := entry.E2EEEnabled
		res, err := s.Update(ctx, pc, UpdateInput{
			DocumentID:      entry.DocumentID,
			BaseVersion:     entry.BaseVersion,
			Title:           entry.Title,
			ContentMarkdown: entry.ContentMarkdown,
			E2EEEnabled:     &e2eeFlag,
			ChangeSummary:   "e2ee key rotation",
		})
		if err != nil {
			return updated, err
		}
		if res.Status == "conflict" {
			return updated, domain.NewError(http.StatusConflict, domain.ErrVersionMismatch, "conflict during key rotation on "+entry.DocumentID.String(), nil)
		}
		if entry.E2EEEnabled && in.PurgeHistory {
			_, _ = s.PurgePlaintextHistory(ctx, pc, entry.DocumentID)
		}
		updated++
	}
	if strings.TrimSpace(in.OldKID) != "" && strings.TrimSpace(in.OldKID) != strings.TrimSpace(in.NewKID) {
		_ = s.UpdateE2EEKeyStatus(ctx, pc, strings.TrimSpace(in.OldKID), "rotated")
	}
	return updated, nil
}

// ComputeContentSHA exposes SHA256 hex helper cleanly for E2EE batch flows.
func ComputeContentSHA(s string) string {
	return security.SHA256Hex(s)
}

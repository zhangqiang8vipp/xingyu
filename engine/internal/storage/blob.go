package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/domain"
)

// BlobStore abstracts Local Volume and S3/R2 compatible object storage.
type BlobStore interface {
	Put(ctx context.Context, key string, r io.Reader) (size int64, sha256Hex string, sniffedMIME string, err error)
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
	ProviderName() string
}

// LocalVolumeStore stores content-addressed objects on disk under a root directory.
type LocalVolumeStore struct {
	root string
}

func NewLocalVolumeStore(root string) (*LocalVolumeStore, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("init blob dir: %w", err)
	}
	return &LocalVolumeStore{root: root}, nil
}

func (s *LocalVolumeStore) ProviderName() string { return "local" }

func (s *LocalVolumeStore) fullPath(key string) (string, error) {
	cleaned := filepath.Clean(key)
	if strings.HasPrefix(cleaned, "..") || filepath.IsAbs(cleaned) {
		return "", fmt.Errorf("invalid object key: %s", key)
	}
	return filepath.Join(s.root, cleaned), nil
}

func (s *LocalVolumeStore) Put(_ context.Context, key string, r io.Reader) (int64, string, string, error) {
	p, err := s.fullPath(key)
	if err != nil {
		return 0, "", "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return 0, "", "", err
	}
	tmp := p + ".tmp." + domain.RandomHex(6)
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, "", "", err
	}

	hasher := sha256.New()
	var head [512]byte
	headN := 0
	var total int64
	buf := make([]byte, 32*1024)

	for {
		n, readErr := r.Read(buf)
		if n > 0 {
			if headN < len(head) {
				cp := copy(head[headN:], buf[:n])
				headN += cp
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = f.Close()
				_ = os.Remove(tmp)
				return 0, "", "", werr
			}
			_, _ = hasher.Write(buf[:n])
			total += int64(n)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			return 0, "", "", readErr
		}
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return 0, "", "", err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return 0, "", "", err
	}
	mimeType := http.DetectContentType(head[:headN])
	return total, hex.EncodeToString(hasher.Sum(nil)), mimeType, nil
}

func (s *LocalVolumeStore) Open(_ context.Context, key string) (io.ReadCloser, error) {
	p, err := s.fullPath(key)
	if err != nil {
		return nil, err
	}
	return os.Open(p)
}

func (s *LocalVolumeStore) Delete(_ context.Context, key string) error {
	p, err := s.fullPath(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// BlobRecord represents a row in the blobs table.
type BlobRecord struct {
	ID               uuid.UUID  `json:"id"`
	TenantID         uuid.UUID  `json:"tenant_id"`
	ContentSHA256    string     `json:"content_sha256"`
	ObjectKey        string     `json:"object_key"`
	StorageProvider  string     `json:"storage_provider"`
	MIMEType         string     `json:"mime_type"`
	SizeBytes        int64      `json:"size_bytes"`
	OriginalFilename string     `json:"original_filename"`
	LifecycleState   string     `json:"lifecycle_state"`
	UploadedBy       uuid.UUID  `json:"uploaded_by"`
	CreatedAt        time.Time  `json:"created_at"`
	FinalizedAt      *time.Time `json:"finalized_at,omitempty"`
}

// Service implements 2-phase blob upload, MIME validation, tenant dedup & orphan GC.
type Service struct {
	pool           *db.Pool
	store          BlobStore
	maxUploadBytes int64
}

func NewService(pool *db.Pool, store BlobStore, maxUploadBytes int64) *Service {
	if maxUploadBytes <= 0 {
		maxUploadBytes = 25 * 1024 * 1024
	}
	return &Service{pool: pool, store: store, maxUploadBytes: maxUploadBytes}
}

// AllowedMIMEType checks Magic-Bytes sniffed MIME and rejects dangerous active HTML/JS.
func AllowedMIMEType(sniffed, filename string) (string, bool) {
	base := strings.ToLower(strings.TrimSpace(strings.Split(sniffed, ";")[0]))
	ext := strings.ToLower(filepath.Ext(filename))
	// Reject executable HTML unless explicitly stored as L3 widget_source via dedicated path
	if base == "text/html" && ext != ".md" && ext != ".txt" && ext != ".json" {
		return base, false
	}
	if ext == ".svg" {
		return "image/svg+xml", true
	}
	switch {
	case strings.HasPrefix(base, "image/"),
		strings.HasPrefix(base, "audio/"),
		strings.HasPrefix(base, "video/"),
		base == "application/pdf",
		base == "application/json",
		base == "application/zip",
		base == "application/octet-stream",
		strings.HasPrefix(base, "text/plain"),
		strings.HasPrefix(base, "text/csv"):
		return base, true
	default:
		return base, false
	}
}

// CreateUploadSession creates a pending blob record (Phase 1).
func (s *Service) CreateUploadSession(ctx context.Context, pc *domain.PrincipalContext, filename string) (*BlobRecord, error) {
	if filename == "" {
		filename = "unnamed.bin"
	}
	id := domain.NewID()
	key := fmt.Sprintf("%s/%s/%s", pc.TenantID.String(), time.Now().UTC().Format("20060102"), id.String())
	rec := &BlobRecord{
		ID:               id,
		TenantID:         pc.TenantID,
		ObjectKey:        key,
		StorageProvider:  s.store.ProviderName(),
		MIMEType:         "application/octet-stream",
		OriginalFilename: filepath.Base(filename),
		LifecycleState:   "pending",
		UploadedBy:       pc.ActorID,
	}
	err := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO blobs (id, tenant_id, content_sha256, object_key, storage_provider, mime_type, size_bytes, original_filename, lifecycle_state, uploaded_by)
			VALUES ($1, $2, '', $3, $4, $5, 0, $6, 'pending', $7)
			RETURNING created_at
		`, rec.ID, rec.TenantID, rec.ObjectKey, rec.StorageProvider, rec.MIMEType, rec.OriginalFilename, rec.UploadedBy).Scan(&rec.CreatedAt)
	})
	if err != nil {
		return nil, err
	}
	return rec, nil
}

// WriteAndFinalize streams content to BlobStore, validates Magic Bytes & size, and finalizes (Phase 2).
func (s *Service) WriteAndFinalize(ctx context.Context, pc *domain.PrincipalContext, blobID uuid.UUID, r io.Reader, allowWidgetCode bool) (*BlobRecord, error) {
	var rec BlobRecord
	err := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id, tenant_id, object_key, storage_provider, original_filename, lifecycle_state, uploaded_by, created_at
			FROM blobs WHERE id = $1
		`, blobID).Scan(&rec.ID, &rec.TenantID, &rec.ObjectKey, &rec.StorageProvider, &rec.OriginalFilename, &rec.LifecycleState, &rec.UploadedBy, &rec.CreatedAt)
	})
	if err != nil {
		return nil, domain.WrapError(http.StatusNotFound, domain.ErrNotFound, "blob session not found", err)
	}
	if rec.UploadedBy != pc.ActorID && !pc.HasScope("admin") {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "blob session belongs to another uploader", nil)
	}
	if rec.LifecycleState != "pending" {
		return nil, domain.NewError(http.StatusConflict, domain.ErrConflict, "blob is not in pending state", nil)
	}

	limited := io.LimitReader(r, s.maxUploadBytes+1)
	size, shaHex, sniffed, err := s.store.Put(ctx, rec.ObjectKey, limited)
	if err != nil {
		return nil, domain.WrapError(http.StatusInternalServerError, domain.ErrInternal, "store blob failed", err)
	}
	if size > s.maxUploadBytes {
		_ = s.store.Delete(ctx, rec.ObjectKey)
		return nil, domain.NewError(http.StatusRequestEntityTooLarge, domain.ErrQuotaExceeded, "upload exceeds max size limit", nil)
	}
	mimeType := sniffed
	if !allowWidgetCode {
		var ok bool
		mimeType, ok = AllowedMIMEType(sniffed, rec.OriginalFilename)
		if !ok {
			_ = s.store.Delete(ctx, rec.ObjectKey)
			return nil, domain.NewError(http.StatusUnprocessableEntity, domain.ErrInvalidBlobMIME, "disallowed file MIME type: "+sniffed, nil)
		}
	}

	now := time.Now().UTC()
	rec.ContentSHA256 = shaHex
	rec.SizeBytes = size
	rec.MIMEType = mimeType
	rec.LifecycleState = "finalized"
	rec.FinalizedAt = &now

	err = s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE blobs
			SET content_sha256 = $2, mime_type = $3, size_bytes = $4, lifecycle_state = 'finalized', finalized_at = $5
			WHERE id = $1 AND lifecycle_state = 'pending'
		`, rec.ID, rec.ContentSHA256, rec.MIMEType, rec.SizeBytes, now)
		return err
	})
	if err != nil {
		_ = s.store.Delete(ctx, rec.ObjectKey)
		return nil, err
	}
	return &rec, nil
}

// OpenBlob opens a finalized blob stream and returns its metadata.
func (s *Service) OpenBlob(ctx context.Context, tenantID, blobID uuid.UUID) (*BlobRecord, io.ReadCloser, error) {
	var rec BlobRecord
	err := s.pool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id, tenant_id, content_sha256, object_key, storage_provider, mime_type, size_bytes, original_filename, lifecycle_state, uploaded_by, created_at, finalized_at
			FROM blobs WHERE id = $1 AND lifecycle_state = 'finalized' AND deleted_at IS NULL
		`, blobID).Scan(&rec.ID, &rec.TenantID, &rec.ContentSHA256, &rec.ObjectKey, &rec.StorageProvider, &rec.MIMEType, &rec.SizeBytes, &rec.OriginalFilename, &rec.LifecycleState, &rec.UploadedBy, &rec.CreatedAt, &rec.FinalizedAt)
	})
	if err != nil {
		return nil, nil, domain.WrapError(http.StatusNotFound, domain.ErrNotFound, "blob not found", err)
	}
	rc, err := s.store.Open(ctx, rec.ObjectKey)
	if err != nil {
		return nil, nil, domain.WrapError(http.StatusInternalServerError, domain.ErrInternal, "open blob object failed", err)
	}
	return &rec, rc, nil
}

// BlobAccessInfo returns a finalized blob's uploader plus the live documents that reference it.
type BlobAccessInfo struct {
	UploadedBy uuid.UUID
	DocSpaces  []uuid.UUID
}

// BlobAccess loads ownership and referencing-document spaces for authorization checks.
func (s *Service) BlobAccess(ctx context.Context, tenantID, blobID uuid.UUID) (*BlobAccessInfo, error) {
	info := &BlobAccessInfo{}
	err := s.pool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			SELECT uploaded_by FROM blobs
			WHERE id = $1 AND lifecycle_state = 'finalized' AND deleted_at IS NULL
		`, blobID).Scan(&info.UploadedBy); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT DISTINCT d.space_id
			FROM blob_refs br
			JOIN documents d ON d.id = br.document_id
			WHERE br.blob_id = $1 AND d.deleted_at IS NULL AND d.lifecycle_status != 'withdrawn'
		`, blobID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var spaceID uuid.UUID
			if err := rows.Scan(&spaceID); err != nil {
				return err
			}
			info.DocSpaces = append(info.DocSpaces, spaceID)
		}
		return rows.Err()
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "blob not found", nil)
		}
		return nil, err
	}
	return info, nil
}

// CleanupOrphans deletes stale pending blobs (>24h) and unreferenced orphan_marked blobs.
func (s *Service) CleanupOrphans(ctx context.Context, adminPool *db.Pool) (int, error) {
	rows, err := adminPool.Query(ctx, `
		SELECT id, object_key FROM blobs
		WHERE (lifecycle_state = 'pending' AND created_at < NOW() - INTERVAL '24 hours')
		   OR (lifecycle_state = 'orphan_marked' AND created_at < NOW() - INTERVAL '7 days')
		LIMIT 100
	`)
	if err != nil {
		return 0, err
	}
	type item struct {
		id  uuid.UUID
		key string
	}
	var items []item
	for rows.Next() {
		var it item
		if rows.Scan(&it.id, &it.key) == nil {
			items = append(items, it)
		}
	}
	rows.Close()

	deleted := 0
	for _, it := range items {
		_ = s.store.Delete(ctx, it.key)
		_, err := adminPool.Exec(ctx, `UPDATE blobs SET lifecycle_state = 'deleted', deleted_at = NOW() WHERE id = $1`, it.id)
		if err == nil {
			deleted++
		}
	}
	return deleted, nil
}

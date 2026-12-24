package doc

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

const documentListCursorMaxBytes = 256

// DocumentListCursor is the keyset position (updated_at DESC, id DESC) of a document listing.
type DocumentListCursor struct {
	UpdatedAt time.Time
	ID        uuid.UUID
}

// EncodeDocumentListCursor encodes the keyset position into the opaque next_cursor token
// shared by MCP document_list and REST GET /api/v1/spaces/{id}/documents.
func EncodeDocumentListCursor(at time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte("v1|" + at.UTC().Format(time.RFC3339Nano) + "|" + id.String()))
}

// DecodeDocumentListCursor decodes an opaque next_cursor token; ok is false when the value
// is not a token produced by EncodeDocumentListCursor (bad base64, unknown version, bad
// timestamp, bad or zero uuid, or overlong input).
func DecodeDocumentListCursor(raw string) (DocumentListCursor, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > documentListCursorMaxBytes {
		return DocumentListCursor{}, false
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return DocumentListCursor{}, false
	}
	parts := strings.Split(string(b), "|")
	if len(parts) != 3 || parts[0] != "v1" {
		return DocumentListCursor{}, false
	}
	at, err := time.Parse(time.RFC3339Nano, parts[1])
	if err != nil {
		return DocumentListCursor{}, false
	}
	id, err := uuid.Parse(parts[2])
	if err != nil || id == uuid.Nil {
		return DocumentListCursor{}, false
	}
	return DocumentListCursor{UpdatedAt: at, ID: id}, true
}

// ListPage lists documents across the given spaces newest first (updated_at DESC, id DESC)
// with keyset pagination: when cursor is set only documents strictly older than the cursor
// are returned, so walking next_cursor pages never repeats or skips rows, including rows
// that share the same updated_at. It returns up to limit documents and whether older
// documents remain. Every space id is authorized for viewer access first.
func (s *Service) ListPage(ctx context.Context, pc *domain.PrincipalContext, spaceIDs []uuid.UUID, limit int, cursor *DocumentListCursor) ([]DocumentSummary, bool, error) {
	out := make([]DocumentSummary, 0)
	if limit < 1 || limit > 100 {
		return nil, false, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "limit must be between 1 and 100", nil)
	}
	if len(spaceIDs) == 0 {
		return out, false, nil
	}
	for _, sid := range spaceIDs {
		if _, err := s.authSvc.AuthorizeSpace(ctx, pc, sid, "viewer"); err != nil {
			return nil, false, err
		}
	}
	hasMore := false
	err := s.pool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		query := `
			SELECT id, space_id, slug, title, summary, head_version, e2ee_enabled, e2ee_kid, lifecycle_status, updated_at
			FROM documents
			WHERE space_id = ANY($1::uuid[]) AND deleted_at IS NULL`
		args := []any{spaceIDs, limit + 1}
		if cursor != nil {
			query += ` AND (updated_at, id) < ($3, $4)`
			args = append(args, cursor.UpdatedAt, cursor.ID)
		}
		query += ` ORDER BY updated_at DESC, id DESC LIMIT $2`
		rows, err := tx.Query(ctx, query, args...)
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
		if err := rows.Err(); err != nil {
			return err
		}
		if len(out) > limit {
			out = out[:limit]
			hasMore = true
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return out, hasMore, nil
}

package workflowtpl

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xingyu/engine/internal/domain"
)

// ActiveNameIndex is the partial unique index (migration 0034) enforcing that at most one active
// tenant template uses a given name (case-insensitive) inside a tenant.
const ActiveNameIndex = "uq_workflow_templates_active_name"

// NameConflictErr is the 409 Conflict returned when another active template in the same tenant
// already uses name (case-insensitive).
func NameConflictErr(name string) error {
	return domain.NewError(http.StatusConflict, domain.ErrConflict, "template name already exists", map[string]any{"name": name})
}

// IsActiveNameUniqueViolation reports whether err is a PostgreSQL unique violation on
// ActiveNameIndex (the concurrent create/rename race that slipped past the pre-check).
func IsActiveNameUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	return pgErr.Code == "23505" && pgErr.ConstraintName == ActiveNameIndex
}

// MapActiveNameConflict converts the unique-index violation into the user facing 409 conflict.
func MapActiveNameConflict(err error, name string) error {
	if IsActiveNameUniqueViolation(err) {
		return NameConflictErr(name)
	}
	return err
}

// EnsureActiveNameAvailable returns NameConflictErr when another active (status='active') tenant
// template in the same tenant already uses name case-insensitively. excludeID skips the template
// being updated; pass uuid.Nil on create. Disabled templates never block a name, so a name can be
// reused after the previous template is disabled.
func EnsureActiveNameAvailable(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, name string, excludeID uuid.UUID) error {
	var ex any
	if excludeID != uuid.Nil {
		ex = excludeID
	}
	var existing uuid.UUID
	err := tx.QueryRow(ctx, `
		SELECT id FROM workflow_templates
		WHERE tenant_id = $1 AND lower(name) = lower($2) AND status = 'active'
		  AND ($3::uuid IS NULL OR id <> $3::uuid)
		LIMIT 1
	`, tenantID, name, ex).Scan(&existing)
	if err == nil {
		return NameConflictErr(name)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

package pub

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xingyu/engine/internal/domain"
)

// SlugCurrentIndex is the partial unique index (migration 0001) enforcing that at most one
// current, non-withdrawn publication on a site uses a given slug.
const SlugCurrentIndex = "uq_pub_site_slug_current"

// SlugConflictErr is the 409 Conflict returned when another current (not withdrawn) publication
// on the same site already uses slug. Previously the raw unique-index violation surfaced as a
// generic 500 internal error.
func SlugConflictErr(slug string) error {
	return domain.NewError(http.StatusConflict, domain.ErrConflict, "slug already exists", map[string]any{"slug": slug})
}

// IsSlugUniqueViolation reports whether err is a PostgreSQL unique violation on SlugCurrentIndex
// (the concurrent publish race that slipped past any pre-check).
func IsSlugUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	return pgErr.Code == "23505" && pgErr.ConstraintName == SlugCurrentIndex
}

// MapSlugConflict converts the unique-index violation into the user-facing 409 conflict; any
// other error is returned unchanged.
func MapSlugConflict(err error, slug string) error {
	if IsSlugUniqueViolation(err) {
		return SlugConflictErr(slug)
	}
	return err
}

// RevisionUniqueConstraint is the UNIQUE (logical_publication_id, revision) constraint on
// publications. Two concurrent publishes of the same document can both read MAX(revision) and
// race to insert revision N+1; the loser hits this constraint.
const RevisionUniqueConstraint = "publications_logical_publication_id_revision_key"

// IsRevisionUniqueViolation reports whether err is a PostgreSQL unique violation on
// RevisionUniqueConstraint.
func IsRevisionUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	return pgErr.Code == "23505" && pgErr.ConstraintName == RevisionUniqueConstraint
}

// RevisionConflictErr is the retryable 409 Conflict returned when a concurrent publish raced
// the revision number; nothing was committed and the caller can simply publish again.
func RevisionConflictErr() error {
	return domain.NewError(http.StatusConflict, domain.ErrConflict, "concurrent publish conflict, retry publish", nil)
}

// MapPublishConflict maps both known publications unique-index races to 409 conflicts: a
// duplicate current slug first, then a concurrent revision allocation. Any other error is
// returned unchanged.
func MapPublishConflict(err error, slug string) error {
	if IsSlugUniqueViolation(err) {
		return SlugConflictErr(slug)
	}
	if IsRevisionUniqueViolation(err) {
		return RevisionConflictErr()
	}
	return err
}

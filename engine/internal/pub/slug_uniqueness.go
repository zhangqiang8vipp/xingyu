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

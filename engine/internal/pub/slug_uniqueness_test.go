package pub

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xingyu/engine/internal/domain"
)

type wrappedSlugErr struct{ inner error }

func (e wrappedSlugErr) Error() string { return "wrapped: " + e.inner.Error() }
func (e wrappedSlugErr) Unwrap() error { return e.inner }

func TestIsSlugUniqueViolation(t *testing.T) {
	if IsSlugUniqueViolation(nil) {
		t.Fatal("nil must not match")
	}
	if IsSlugUniqueViolation(errors.New("boom")) {
		t.Fatal("plain error must not match")
	}
	hit := &pgconn.PgError{Code: "23505", ConstraintName: SlugCurrentIndex}
	if !IsSlugUniqueViolation(hit) {
		t.Fatal("23505 on uq_pub_site_slug_current should match")
	}
	if !IsSlugUniqueViolation(fmt.Errorf("publish: %w", hit)) {
		t.Fatal("wrapped 23505 on uq_pub_site_slug_current should match")
	}
	if !IsSlugUniqueViolation(wrappedSlugErr{hit}) {
		t.Fatal("custom-wrapped 23505 on uq_pub_site_slug_current should match")
	}
	// Same SQLSTATE on a different constraint (e.g. the (logical_publication_id, revision) UNIQUE)
	// must keep its original error instead of being reported as a slug conflict.
	if IsSlugUniqueViolation(&pgconn.PgError{Code: "23505", ConstraintName: "publications_logical_publication_id_revision_key"}) {
		t.Fatal("23505 on another constraint must not match")
	}
	if IsSlugUniqueViolation(&pgconn.PgError{Code: "23505", ConstraintName: ""}) {
		t.Fatal("23505 without a constraint name must not match")
	}
	if IsSlugUniqueViolation(&pgconn.PgError{Code: "23503", ConstraintName: SlugCurrentIndex}) {
		t.Fatal("non-23505 code must not match")
	}
}

func TestMapSlugConflict(t *testing.T) {
	mapped := MapSlugConflict(&pgconn.PgError{Code: "23505", ConstraintName: SlugCurrentIndex}, "my-post")
	if mapped == nil {
		t.Fatal("expected 409 AppError, got nil")
	}
	var ae *domain.AppError
	if !errors.As(mapped, &ae) {
		t.Fatalf("expected *domain.AppError, got %T", mapped)
	}
	if ae.HTTPStatus != http.StatusConflict || ae.Code != domain.ErrConflict {
		t.Fatalf("status/code = %d %q, want 409 %q", ae.HTTPStatus, ae.Code, domain.ErrConflict)
	}
	if ae.Message != "slug already exists" {
		t.Fatalf("message = %q, want %q", ae.Message, "slug already exists")
	}
	if ae.Details["slug"] != "my-post" {
		t.Fatalf("details.slug = %v, want my-post", ae.Details["slug"])
	}
	if mapped.Error() != SlugConflictErr("my-post").Error() {
		t.Fatalf("mapped error = %q", mapped.Error())
	}

	// Unrelated errors pass through untouched (same error value, no AppError).
	plain := errors.New("boom")
	if got := MapSlugConflict(plain, "my-post"); got != plain {
		t.Fatalf("plain error rewritten: %v", got)
	}
	other := &pgconn.PgError{Code: "23505", ConstraintName: "publications_logical_publication_id_revision_key"}
	if got := MapSlugConflict(other, "my-post"); got != other {
		t.Fatalf("other constraint rewritten: %v", got)
	}
	if got := MapSlugConflict(nil, "my-post"); got != nil {
		t.Fatalf("nil rewritten: %v", got)
	}
}

package workflowtpl

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xingyu/engine/internal/domain"
)

func TestNameConflictErr(t *testing.T) {
	err := NameConflictErr("Weekly Report")
	var appErr *domain.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("NameConflictErr must be an *domain.AppError, got %T", err)
	}
	if appErr.HTTPStatus != http.StatusConflict {
		t.Fatalf("HTTPStatus = %d, want 409", appErr.HTTPStatus)
	}
	if appErr.Code != domain.ErrConflict {
		t.Fatalf("Code = %q, want %q", appErr.Code, domain.ErrConflict)
	}
	if appErr.Message != "template name already exists" {
		t.Fatalf("Message = %q", appErr.Message)
	}
}

func TestIsActiveNameUniqueViolation(t *testing.T) {
	match := &pgconn.PgError{Code: "23505", ConstraintName: ActiveNameIndex}
	if !IsActiveNameUniqueViolation(match) {
		t.Fatal("unique violation on the active-name index must match")
	}
	wrapped := fmt.Errorf("insert template: %w", match)
	if !IsActiveNameUniqueViolation(wrapped) {
		t.Fatal("wrapped unique violation must match")
	}
	otherIndex := &pgconn.PgError{Code: "23505", ConstraintName: "workflow_templates_pkey"}
	if IsActiveNameUniqueViolation(otherIndex) {
		t.Fatal("unique violation on another constraint must not match")
	}
	otherCode := &pgconn.PgError{Code: "23503", ConstraintName: ActiveNameIndex}
	if IsActiveNameUniqueViolation(otherCode) {
		t.Fatal("non-unique SQLSTATE must not match")
	}
	if IsActiveNameUniqueViolation(errors.New("boom")) {
		t.Fatal("plain error must not match")
	}
	if IsActiveNameUniqueViolation(nil) {
		t.Fatal("nil must not match")
	}
}

func TestMapActiveNameConflict(t *testing.T) {
	mapped := MapActiveNameConflict(&pgconn.PgError{Code: "23505", ConstraintName: ActiveNameIndex}, "Dup")
	var appErr *domain.AppError
	if !errors.As(mapped, &appErr) || appErr.HTTPStatus != http.StatusConflict {
		t.Fatalf("unique violation must map to 409, got %v", mapped)
	}
	plain := errors.New("other")
	if got := MapActiveNameConflict(plain, "Dup"); got != plain {
		t.Fatalf("unrelated error must pass through unchanged, got %v", got)
	}
}

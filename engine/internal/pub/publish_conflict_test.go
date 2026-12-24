package pub

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xingyu/engine/internal/domain"
)

// An explicit zero principal_id in authors[] is rejected with 400; an omitted principal_id is
// still accepted as an unattributed author credit.
func TestPublishAuthorsZeroPrincipalID(t *testing.T) {
	const want = "authors[1].principal_id must not be the zero uuid"
	var in PublishInput
	payload := `{"authors":[{"display_name":"A"},{"display_name":"B","principal_id":"00000000-0000-0000-0000-000000000000"}]}`
	if err := json.Unmarshal([]byte(payload), &in); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	_, err := NormalizePublishInput(in)
	if err == nil {
		t.Fatal("explicit zero principal_id accepted")
	}
	var ae *domain.AppError
	if !errors.As(err, &ae) || ae.HTTPStatus != http.StatusBadRequest || ae.Message != want {
		t.Fatalf("got %v, want 400 %q", err, want)
	}

	var okIn PublishInput
	if err := json.Unmarshal([]byte(`{"authors":[{"display_name":"A","principal_id":"`+uuid.New().String()+`"},{"display_name":"B"}]}`), &okIn); err != nil {
		t.Fatalf("unmarshal ok: %v", err)
	}
	if _, err := NormalizePublishInput(okIn); err != nil {
		t.Fatalf("valid authors rejected: %v", err)
	}
}

// A concurrent publish racing MAX(revision)+1 hits the (logical_publication_id, revision) unique
// constraint; it must be mapped to a retryable 409 instead of a raw 500, while the slug conflict
// mapping keeps precedence.
func TestMapPublishConflict(t *testing.T) {
	revErr := &pgconn.PgError{Code: "23505", ConstraintName: RevisionUniqueConstraint}
	if !IsRevisionUniqueViolation(revErr) || !IsRevisionUniqueViolation(fmt.Errorf("publish: %w", revErr)) {
		t.Fatal("23505 on the revision constraint should match")
	}
	if IsRevisionUniqueViolation(&pgconn.PgError{Code: "23505", ConstraintName: SlugCurrentIndex}) || IsRevisionUniqueViolation(nil) {
		t.Fatal("unrelated errors must not match the revision rule")
	}
	mapped := MapPublishConflict(fmt.Errorf("publish: %w", revErr), "my-post")
	var ae *domain.AppError
	if !errors.As(mapped, &ae) || ae.HTTPStatus != http.StatusConflict || ae.Code != domain.ErrConflict || !strings.Contains(ae.Message, "retry publish") {
		t.Fatalf("revision conflict mapped to %#v", mapped)
	}
	slugMapped := MapPublishConflict(&pgconn.PgError{Code: "23505", ConstraintName: SlugCurrentIndex}, "my-post")
	if !errors.As(slugMapped, &ae) || ae.HTTPStatus != http.StatusConflict || ae.Message != "slug already exists" {
		t.Fatalf("slug conflict mapped to %#v", slugMapped)
	}
	if other := MapPublishConflict(errors.New("boom"), "my-post"); other == nil || other.Error() != "boom" {
		t.Fatalf("unrelated error altered: %v", other)
	}
}

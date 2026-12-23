package doc

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func assertBadRequest(t *testing.T, err error, wantMsg string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected 400 %q, got nil error", wantMsg)
	}
	var ae *domain.AppError
	if !errors.As(err, &ae) {
		t.Fatalf("expected *domain.AppError, got %T: %v", err, err)
	}
	if ae.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("expected HTTP 400, got %d (%s)", ae.HTTPStatus, ae.Message)
	}
	if ae.Message != wantMsg {
		t.Fatalf("expected message %q, got %q", wantMsg, ae.Message)
	}
}

// Unknown ownership_type used to reach the documents CHECK constraint and surface as a 500.
// Service.Create now rejects it with a deterministic 400 before any authorization or DB work.
func TestCreateRejectsUnknownOwnershipType(t *testing.T) {
	svc := &Service{}
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}
	const want = "ownership_type must be one of personal, shared, org"
	for _, v := range []string{"team", "public", "org-team", "personal,shared"} {
		_, err := svc.Create(context.Background(), pc, CreateInput{
			SpaceID:       uuid.New(),
			Title:         "t",
			OwnershipType: v,
		})
		assertBadRequest(t, err, want)
	}
}

// Unknown relation_type used to reach the content_relations CHECK constraint (500).
// Service.CreateRelation now rejects it with 400 before resolving the source document.
func TestCreateRelationRejectsUnknownRelationType(t *testing.T) {
	svc := &Service{}
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}
	const want = "relation_type must be one of reference, embed, snapshot, republish, derived"
	for _, v := range []string{"", "cites", "republish-all", "embed,reference"} {
		_, _, err := svc.CreateRelation(context.Background(), pc, CreateRelationInput{
			SourceDocumentID: uuid.New(),
			TargetURI:        "https://example.com/x",
			RelationType:     v,
		})
		assertBadRequest(t, err, want)
	}
}

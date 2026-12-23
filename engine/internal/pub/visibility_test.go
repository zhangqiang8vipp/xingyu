package pub

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// Unknown visibility values used to reach the publications.visibility CHECK constraint and
// surface as a 500 on Publish, while Preview silently echoed the unknown value back.
// Both paths now normalize and reject anything outside the DB-accepted set with a 400.
func TestPublicationVisibilityValidation(t *testing.T) {
	const want = "visibility must be one of public, unlisted, members_only, password"
	assertBadRequest := func(t *testing.T, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("expected 400 %q, got nil", want)
		}
		var ae *domain.AppError
		if !errors.As(err, &ae) {
			t.Fatalf("expected *domain.AppError, got %T: %v", err, err)
		}
		if ae.HTTPStatus != http.StatusBadRequest || ae.Message != want {
			t.Fatalf("expected 400 %q, got %d %q", want, ae.HTTPStatus, ae.Message)
		}
	}

	// NormalizeVisibility: omitted/blank default to public, values are trimmed and lower-cased.
	for in, outs := range map[string]string{
		"": "public", "  ": "public", "PUBLIC": "public", " unlisted ": "unlisted",
		"members_only": "members_only", "Password": "password",
	} {
		got, err := NormalizeVisibility(in)
		if err != nil || got != outs {
			t.Errorf("NormalizeVisibility(%q) = %q, %v; want %q, nil", in, got, err, outs)
		}
	}
	for _, bad := range []string{"private", "draft", "public,unlisted", "members-only", "internal"} {
		if _, err := NormalizeVisibility(bad); err != nil {
			assertBadRequest(t, err)
		} else {
			t.Errorf("NormalizeVisibility(%q) accepted unknown visibility", bad)
		}
	}

	// Preview and Publish reject unknown visibility before touching the DB (zero-value Service).
	svc := &Service{}
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}
	for _, bad := range []string{"private", "team", "members-only"} {
		in := PublishInput{SiteID: uuid.New(), DocumentID: uuid.New(), DocumentVersionID: uuid.New(), Visibility: bad}
		if _, err := svc.Preview(context.Background(), pc, in); err != nil {
			assertBadRequest(t, err)
		} else {
			t.Errorf("Preview accepted visibility %q", bad)
		}
		if _, err := svc.Publish(context.Background(), pc, in); err != nil {
			assertBadRequest(t, err)
		} else {
			t.Errorf("Publish accepted visibility %q", bad)
		}
	}
}

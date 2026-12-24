package pub

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestNormalizePublishInput(t *testing.T) {
	assertBad := func(t *testing.T, label string, err error, want string) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s: expected 400 %q, got nil", label, want)
		}
		var ae *domain.AppError
		if !errors.As(err, &ae) {
			t.Fatalf("%s: expected *domain.AppError, got %T: %v", label, err, err)
		}
		if ae.HTTPStatus != http.StatusBadRequest || ae.Message != want {
			t.Fatalf("%s: expected 400 %q, got %d %q", label, want, ae.HTTPStatus, ae.Message)
		}
	}

	// Valid inputs are trimmed/normalized.
	got, err := NormalizePublishInput(PublishInput{
		Slug:         "  My-Post_1.2  ",
		Visibility:   " PUBLIC ",
		CanonicalURL: " https://example.com/posts/1?x=1 ",
		Authors:      []AuthorCredit{{PrincipalID: uuid.New(), DisplayName: " 张鑫淼 ", Role: " EDITOR ", ContributionNote: " note "}},
	})
	if err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}
	if got.Slug != "My-Post_1.2" || got.Visibility != "public" || got.CanonicalURL != "https://example.com/posts/1?x=1" {
		t.Fatalf("normalized input = %+v", got)
	}
	if len(got.Authors) != 1 || got.Authors[0].DisplayName != "张鑫淼" || got.Authors[0].Role != "editor" || got.Authors[0].ContributionNote != "note" {
		t.Fatalf("normalized authors = %+v", got.Authors)
	}
	// Empty slug (auto-generated later), empty canonical_url, default role and default visibility.
	got, err = NormalizePublishInput(PublishInput{Authors: []AuthorCredit{{DisplayName: "A"}}})
	if err != nil {
		t.Fatalf("defaults rejected: %v", err)
	}
	if got.Slug != "" || got.CanonicalURL != "" || got.Visibility != "public" || got.Authors[0].Role != "author" {
		t.Fatalf("defaults = %+v", got)
	}
	// Boundary values are accepted.
	if _, err := NormalizePublishInput(PublishInput{
		Slug:         strings.Repeat("a", 80),
		CanonicalURL: "http://example.com/" + strings.Repeat("x", 2048-len("http://example.com/")),
		Authors:      make([]AuthorCredit, 20),
	}); err == nil {
		// make() leaves display_name empty; that must fail with the author error, not slug/canonical_url.
		t.Fatal("empty author display_name accepted")
	}
	if _, err := NormalizePublishInput(PublishInput{
		Slug:         strings.Repeat("a", 80),
		CanonicalURL: "http://example.com/" + strings.Repeat("x", 2048-len("http://example.com/")),
		Authors:      []AuthorCredit{{DisplayName: strings.Repeat("名", 200), Role: "ai_assisted", ContributionNote: strings.Repeat("注", 500)}},
	}); err != nil {
		t.Fatalf("boundary values rejected: %v", err)
	}

	const slugErr = "slug must be 1-80 characters of letters, digits, '.', '_' or '-' and start with a letter or digit"
	for _, bad := range []string{"has space", "a/b", "-leading", "_leading", ".hidden", "中文", "a?b", strings.Repeat("a", 81)} {
		_, err := NormalizePublishInput(PublishInput{Slug: bad})
		assertBad(t, "slug "+bad, err, slugErr)
	}

	const canonErr = "canonical_url must be an absolute http(s) URL (max 2048 characters)"
	for _, bad := range []string{
		"ftp://example.com/x", "example.com/x", "/relative", "http://", "https://exa mple.com", "javascript:alert(1)",
		"https://example.com/" + strings.Repeat("x", 2048),
	} {
		_, err := NormalizePublishInput(PublishInput{CanonicalURL: bad})
		assertBad(t, "canonical_url "+bad, err, canonErr)
	}

	_, err = NormalizePublishInput(PublishInput{Authors: make([]AuthorCredit, 21)})
	assertBad(t, "too many authors", err, "too many authors (max 20)")

	_, err = NormalizePublishInput(PublishInput{Authors: []AuthorCredit{{DisplayName: "  "}}})
	assertBad(t, "empty display_name", err, "authors[0].display_name is required")

	_, err = NormalizePublishInput(PublishInput{Authors: []AuthorCredit{{DisplayName: "A"}, {DisplayName: strings.Repeat("名", 201)}}})
	assertBad(t, "long display_name", err, "authors[1].display_name too long (max 200 characters)")

	_, err = NormalizePublishInput(PublishInput{Authors: []AuthorCredit{{DisplayName: "A", Role: "owner"}}})
	assertBad(t, "bad role", err, "authors[0].role must be one of author, co_author, editor, ai_assisted")

	_, err = NormalizePublishInput(PublishInput{Authors: []AuthorCredit{{DisplayName: "A", ContributionNote: strings.Repeat("注", 501)}}})
	assertBad(t, "long note", err, "authors[0].contribution_note too long (max 500 characters)")
}

// Preview and Publish share NormalizePublishInput, so malformed slug/canonical_url/authors are
// rejected with 400 before touching the DB (zero-value Service would panic after validation).
func TestPreviewAndPublishRejectMalformedInputBeforeDB(t *testing.T) {
	svc := &Service{}
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}
	cases := []struct {
		in   PublishInput
		want string
	}{
		{PublishInput{Slug: "bad slug"}, "slug must be 1-80 characters"},
		{PublishInput{CanonicalURL: "ftp://example.com"}, "canonical_url must be an absolute http(s) URL"},
		{PublishInput{Authors: []AuthorCredit{{DisplayName: "A", Role: "boss"}}}, "authors[0].role must be one of"},
	}
	for _, tc := range cases {
		_, err := svc.Preview(context.Background(), pc, tc.in)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Preview(%+v) = %v, want 400 containing %q", tc.in, err, tc.want)
		}
		_, err = svc.Publish(context.Background(), pc, tc.in)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Publish(%+v) = %v, want 400 containing %q", tc.in, err, tc.want)
		}
	}
}

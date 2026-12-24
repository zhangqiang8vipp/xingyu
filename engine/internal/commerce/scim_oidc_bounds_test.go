package commerce

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// BuildOIDCAuthURL bounds redirect_uri at 2048 bytes before the provider lookup (zero Service).
func TestBuildOIDCAuthURLRejectsOverlongRedirect(t *testing.T) {
	svc := &Service{}
	ctx := context.Background()
	pid := uuid.New()

	for _, over := range []string{
		strings.Repeat("a", oidcRedirectURIMaxBytes+1),
		"  " + strings.Repeat("a", oidcRedirectURIMaxBytes+1) + "  ",
		"https://example.com/cb?x=" + strings.Repeat("号", 700),
	} {
		_, err := svc.BuildOIDCAuthURL(ctx, pid, over)
		var ae *domain.AppError
		if !errors.As(err, &ae) || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "redirect_uri must be at most 2048 bytes" {
			t.Errorf("BuildOIDCAuthURL overlong (len=%d): err=%#v, want 400 redirect_uri must be at most 2048 bytes", len(over), err)
		}
	}

	// Exactly 2048 bytes (trimmed) passes validation and falls through to the provider lookup,
	// which panics on the nil admin pool of a zero Service.
	exact := "https://example.com/cb?x=" + strings.Repeat("a", oidcRedirectURIMaxBytes-len("https://example.com/cb?x="))
	if len(exact) != oidcRedirectURIMaxBytes {
		t.Fatalf("exact redirect length = %d, want %d", len(exact), oidcRedirectURIMaxBytes)
	}
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("BuildOIDCAuthURL at limit unexpectedly returned without touching the DB")
		}
	}()
	_, _ = svc.BuildOIDCAuthURL(ctx, pid, "  "+exact+"  ")
}

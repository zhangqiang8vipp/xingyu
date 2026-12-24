package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// panics reports whether fn panicked. A nil adminPool panics once validation passes and the
// service tries to reach the database, so a panic proves the rejected-input boundary was passed.
func panics(fn func()) (didPanic bool) {
	defer func() {
		if recover() != nil {
			didPanic = true
		}
	}()
	fn()
	return false
}

func expectAppError(t *testing.T, err error, status int, msg string) {
	t.Helper()
	var ae *domain.AppError
	if !errors.As(err, &ae) {
		t.Fatalf("err = %v, want *domain.AppError", err)
	}
	if ae.HTTPStatus != status || ae.Message != msg {
		t.Fatalf("err = (%d, %q), want (%d, %q)", ae.HTTPStatus, ae.Message, status, msg)
	}
}

func TestAuthenticateBearerTokenBounds(t *testing.T) {
	svc := &Service{}
	ctx := context.Background()

	_, err := svc.AuthenticateBearer(ctx, strings.Repeat("a", authTokenMaxBytes+1))
	expectAppError(t, err, http.StatusUnauthorized, "token too long")

	_, err = svc.AuthenticateBearer(ctx, "   "+strings.Repeat("a", authTokenMaxBytes+1)+"   ")
	expectAppError(t, err, http.StatusUnauthorized, "token too long")

	_, err = svc.AuthenticateBearer(ctx, "   ")
	expectAppError(t, err, http.StatusUnauthorized, "missing bearer token")

	// Exactly at the cap (with surrounding whitespace) passes validation and reaches the DB layer.
	if !panics(func() { _, _ = svc.AuthenticateBearer(ctx, " "+strings.Repeat("a", authTokenMaxBytes)+" ") }) {
		t.Fatal("expected token at cap to pass validation and reach the database")
	}
}

func TestAuthenticateSessionTokenBounds(t *testing.T) {
	svc := &Service{}
	ctx := context.Background()

	for _, tok := range []string{"", "   ", strings.Repeat("s", authTokenMaxBytes+1)} {
		_, err := svc.AuthenticateSession(ctx, tok)
		expectAppError(t, err, http.StatusUnauthorized, "session invalid or expired")
	}

	if !panics(func() { _, _ = svc.AuthenticateSession(ctx, strings.Repeat("s", authTokenMaxBytes)) }) {
		t.Fatal("expected session token at cap to pass validation and reach the database")
	}
}

func TestLoginPasswordInputBounds(t *testing.T) {
	svc := &Service{}
	ctx := context.Background()

	_, err := svc.LoginPassword(ctx, strings.Repeat("a", authEmailMaxBytes+1), "password123", "", "")
	expectAppError(t, err, http.StatusBadRequest, "email must be at most 254 bytes")

	_, err = svc.LoginPassword(ctx, "user@example.com", strings.Repeat("p", authPasswordMaxBytes+1), "", "")
	expectAppError(t, err, http.StatusBadRequest, "password must be at most 1024 bytes")

	_, err = svc.LoginPassword(ctx, "", "password123", "", "")
	expectAppError(t, err, http.StatusBadRequest, "email and password are required")

	if !panics(func() {
		_, _ = svc.LoginPassword(ctx, strings.Repeat("a", authEmailMaxBytes-10)+"@x.com", strings.Repeat("p", authPasswordMaxBytes), "", "")
	}) {
		t.Fatal("expected email/password at cap to pass validation and reach the database")
	}
}

func TestRegisterPersonalInputBounds(t *testing.T) {
	svc := &Service{}
	ctx := context.Background()

	err := svc.RegisterPersonal(ctx, strings.Repeat("a", authEmailMaxBytes+1)+"@x.com", "Name", "password123")
	expectAppError(t, err, http.StatusBadRequest, "email must be at most 254 bytes")

	err = svc.RegisterPersonal(ctx, "  USER@Example.com  ", "Name", strings.Repeat("p", authPasswordMaxBytes+1))
	expectAppError(t, err, http.StatusBadRequest, "password must be at most 1024 bytes")

	err = svc.RegisterPersonal(ctx, "user@example.com", strings.Repeat("名", 86), "password123")
	expectAppError(t, err, http.StatusBadRequest, "display_name must be at most 256 bytes")

	if !panics(func() {
		_ = svc.RegisterPersonal(ctx, "user@example.com", strings.Repeat("名", 85), strings.Repeat("p", authPasswordMaxBytes))
	}) {
		t.Fatal("expected register inputs at cap to pass validation and reach the database")
	}
}

func TestResetPasswordInputBounds(t *testing.T) {
	svc := &Service{}
	ctx := context.Background()

	err := svc.ResetPassword(ctx, strings.Repeat("t", 513), "password123")
	expectAppError(t, err, http.StatusBadRequest, "重置码无效或已过期")

	err = svc.ResetPassword(ctx, strings.Repeat("t", 16), strings.Repeat("p", authPasswordMaxBytes+1))
	expectAppError(t, err, http.StatusBadRequest, "password must be at most 1024 bytes")

	if !panics(func() {
		_ = svc.ResetPassword(ctx, strings.Repeat("t", 512), strings.Repeat("p", authPasswordMaxBytes))
	}) {
		t.Fatal("expected reset inputs at cap to pass validation and reach the database")
	}
}

func TestPATAndDelegationInputBounds(t *testing.T) {
	svc := &Service{}
	ctx := context.Background()
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}

	_, _, err := svc.CreatePAT(ctx, pc, strings.Repeat("l", authLabelMaxBytes+1), nil, nil, nil, 1)
	expectAppError(t, err, http.StatusBadRequest, "label must be at most 256 bytes")

	if !panics(func() {
		_, _, _ = svc.CreatePAT(ctx, pc, strings.Repeat("l", authLabelMaxBytes), nil, nil, nil, 1)
	}) {
		t.Fatal("expected PAT label at cap to pass validation and reach the database")
	}

	_, _, err = svc.CreateDelegation(ctx, pc, strings.Repeat("a", authAgentNameMaxBytes+1), nil, nil, nil, nil)
	expectAppError(t, err, http.StatusBadRequest, "agent_name must be at most 256 bytes")

	if !panics(func() {
		_, _, _ = svc.CreateDelegation(ctx, pc, strings.Repeat("a", authAgentNameMaxBytes), nil, nil, nil, nil)
	}) {
		t.Fatal("expected agent name at cap to pass validation and reach the database")
	}
}

func expectOAuthErr(t *testing.T, err error, code string) {
	t.Helper()
	var oe *OAuthError
	if !errors.As(err, &oe) {
		t.Fatalf("err = %v, want *OAuthError", err)
	}
	if oe.Status != http.StatusBadRequest || oe.Code != code {
		t.Fatalf("err = (%d, %q), want (%d, %q)", oe.Status, oe.Code, http.StatusBadRequest, code)
	}
}

func TestOAuthTokenExchangeBounds(t *testing.T) {
	o := &OAuthService{}
	ctx := context.Background()

	_, err := o.ExchangeAuthCode(ctx, strings.Repeat("c", oauthCodeMaxBytes+1), "v", "", "client", "")
	expectOAuthErr(t, err, "invalid_grant")

	_, err = o.ExchangeAuthCode(ctx, "code", strings.Repeat("v", oauthVerifierMaxBytes+1), "", "client", "")
	expectOAuthErr(t, err, "invalid_grant")

	_, err = o.ExchangeAuthCode(ctx, "code", "v", strings.Repeat("r", oauthRedirectMaxBytes+1), "client", "")
	expectOAuthErr(t, err, "invalid_grant")

	_, err = o.ExchangeAuthCode(ctx, "code", "v", "", strings.Repeat("c", oauthClientIDMaxBytes+1), "")
	expectOAuthErr(t, err, "invalid_grant")

	_, err = o.ExchangeAuthCode(ctx, "code", "v", "", "client", strings.Repeat("r", oauthResourceMaxBytes+1))
	expectOAuthErr(t, err, "invalid_target")

	// Exactly at the caps passes validation and reaches the database layer.
	if !panics(func() {
		_, _ = o.ExchangeAuthCode(ctx, strings.Repeat("c", oauthCodeMaxBytes), strings.Repeat("v", oauthVerifierMaxBytes), strings.Repeat("r", oauthRedirectMaxBytes), strings.Repeat("c", oauthClientIDMaxBytes), "https://example.com/mcp")
	}) {
		t.Fatal("expected exchange inputs at cap to pass validation and reach the database")
	}

	_, err = o.RotateRefreshToken(ctx, strings.Repeat("t", oauthCodeMaxBytes+1), "client", "")
	expectOAuthErr(t, err, "invalid_grant")

	_, err = o.RotateRefreshToken(ctx, "token", strings.Repeat("c", oauthClientIDMaxBytes+1), "")
	expectOAuthErr(t, err, "invalid_grant")

	_, err = o.RotateRefreshToken(ctx, "token", "client", strings.Repeat("r", oauthResourceMaxBytes+1))
	expectOAuthErr(t, err, "invalid_target")

	if !panics(func() {
		_, _ = o.RotateRefreshToken(ctx, strings.Repeat("t", oauthCodeMaxBytes), strings.Repeat("c", oauthClientIDMaxBytes), "https://example.com/mcp")
	}) {
		t.Fatal("expected refresh inputs at cap to pass validation and reach the database")
	}
}

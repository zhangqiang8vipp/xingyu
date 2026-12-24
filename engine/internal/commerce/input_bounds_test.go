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

// panics reports whether fn panicked. Validation errors return before touching the nil pools,
// so a panic proves the boundary case passed validation and reached the database layer.
func panics(fn func()) (didPanic bool) {
	defer func() {
		if recover() != nil {
			didPanic = true
		}
	}()
	fn()
	return false
}

func expectCommerceErr(t *testing.T, err error, status int, msg string) {
	t.Helper()
	var ae *domain.AppError
	if !errors.As(err, &ae) {
		t.Fatalf("err = %v, want *domain.AppError", err)
	}
	if ae.HTTPStatus != status || ae.Message != msg {
		t.Fatalf("err = (%d, %q), want (%d, %q)", ae.HTTPStatus, ae.Message, status, msg)
	}
}

func TestAuthenticateSCIMBounds(t *testing.T) {
	svc := &Service{}
	ctx := context.Background()

	for _, tok := range []string{"", "   ", strings.Repeat("t", scimTokenMaxBytes+1)} {
		_, err := svc.AuthenticateSCIM(ctx, tok)
		expectCommerceErr(t, err, http.StatusUnauthorized, "invalid SCIM token")
	}
	if !panics(func() { _, _ = svc.AuthenticateSCIM(ctx, strings.Repeat("t", scimTokenMaxBytes)) }) {
		t.Fatal("expected token at cap to pass validation and reach the database")
	}
}

func TestSCIMProvisionAndPatchBounds(t *testing.T) {
	svc := &Service{}
	ctx := context.Background()
	tid := uuid.New()

	_, err := svc.ProvisionSCIMUser(ctx, tid, strings.Repeat("a", scimEmailMaxBytes+1)+"@x.com", "Name", true)
	expectCommerceErr(t, err, http.StatusBadRequest, "userName must be at most 254 bytes")

	_, err = svc.ProvisionSCIMUser(ctx, tid, "not-an-email", "Name", true)
	expectCommerceErr(t, err, http.StatusBadRequest, "userName must be a valid email")

	_, err = svc.ProvisionSCIMUser(ctx, tid, "user@example.com", strings.Repeat("名", 86), true)
	expectCommerceErr(t, err, http.StatusBadRequest, "displayName must be at most 256 bytes")

	if !panics(func() {
		_, _ = svc.ProvisionSCIMUser(ctx, tid, strings.Repeat("a", scimEmailMaxBytes-6)+"@x.com", strings.Repeat("名", 85), true)
	}) {
		t.Fatal("expected SCIM user at cap to pass validation and reach the database")
	}

	over := strings.Repeat("名", 86)
	_, err = svc.PatchSCIMUser(ctx, tid, uuid.New(), &over, nil)
	expectCommerceErr(t, err, http.StatusBadRequest, "displayName must be at most 256 bytes")

	exact := strings.Repeat("名", 85)
	if !panics(func() { _, _ = svc.PatchSCIMUser(ctx, tid, uuid.New(), &exact, nil) }) {
		t.Fatal("expected PATCH displayName at cap to pass validation and reach the database")
	}

	pc := &domain.PrincipalContext{TenantID: tid, ActorID: uuid.New()}
	_, _, err = svc.CreateSCIMToken(ctx, pc, strings.Repeat("l", scimTokenLabelMaxBytes+1))
	expectCommerceErr(t, err, http.StatusBadRequest, "label must be at most 256 bytes")
	if !panics(func() { _, _, _ = svc.CreateSCIMToken(ctx, pc, strings.Repeat("l", scimTokenLabelMaxBytes)) }) {
		t.Fatal("expected SCIM token label at cap to pass validation and reach the database")
	}
}

func TestRegisterSSOProviderBounds(t *testing.T) {
	svc := &Service{}
	ctx := context.Background()
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}

	_, err := svc.RegisterSSOProvider(ctx, pc, "ldap", "idp", "https://idp", "cid", "secret", nil)
	expectCommerceErr(t, err, http.StatusBadRequest, "protocol must be oidc or saml")

	cases := []struct {
		name   string
		proto  string
		nameV  string
		issuer string
		cid    string
		secret string
		rdoms  []string
		want   string
	}{
		{"name", "oidc", strings.Repeat("n", ssoNameMaxBytes+1), "https://idp", "cid", "secret", nil, "name must be at most 256 bytes"},
		{"issuer", "saml", "idp", strings.Repeat("u", ssoIssuerURLMaxBytes+1), "cid", "secret", nil, "issuer_url must be at most 2048 bytes"},
		{"client_id", " oidc ", "idp", "https://idp", strings.Repeat("c", ssoClientIDMaxBytes+1), "secret", nil, "client_id must be at most 256 bytes"},
		{"client_secret", "oidc", "idp", "https://idp", "cid", strings.Repeat("s", ssoClientSecretMaxBytes+1), nil, "client_secret must be at most 4096 bytes"},
		{"too many domains", "oidc", "idp", "https://idp", "cid", "secret", make([]string, ssoAllowedDomainsMax+1), "allowed_domains supports at most 50 items"},
		{"domain too long", "oidc", "idp", "https://idp", "cid", "secret", []string{strings.Repeat("d", ssoAllowedDomainMaxBytes+1)}, "allowed domain must be at most 253 bytes"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.RegisterSSOProvider(ctx, pc, tc.proto, tc.nameV, tc.issuer, tc.cid, tc.secret, tc.rdoms)
			expectCommerceErr(t, err, http.StatusBadRequest, tc.want)
		})
	}

	// Exactly at each cap passes validation and reaches the database layer.
	domains := make([]string, ssoAllowedDomainsMax)
	for i := range domains {
		domains[i] = "example.com"
	}
	if !panics(func() {
		_, _ = svc.RegisterSSOProvider(ctx, pc, " OIDC ", strings.Repeat("n", ssoNameMaxBytes), "https://idp", strings.Repeat("c", ssoClientIDMaxBytes), strings.Repeat("s", ssoClientSecretMaxBytes), domains)
	}) {
		t.Fatal("expected SSO provider at cap to pass validation and reach the database")
	}
}

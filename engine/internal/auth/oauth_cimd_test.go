package auth

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestSessionPrincipalAuthMethod(t *testing.T) {
	pc := buildUserPrincipalContext(uuid.New(), uuid.New(), TenantRoleOwner)
	if pc.AuthMethod != "session" {
		t.Fatalf("session auth method = %q, want session", pc.AuthMethod)
	}
}

func TestCanonicalizeResourceAcceptsLegacySameOriginMCP(t *testing.T) {
	o := &OAuthService{issuer: "https://zhangwansen.click", resource: "https://mcp.zhangwansen.click/mcp"}
	for _, in := range []string{"", "https://mcp.zhangwansen.click/mcp/", "https://zhangwansen.click/mcp"} {
		got, ok := o.CanonicalizeResource(in)
		if !ok || got != "https://mcp.zhangwansen.click/mcp" {
			t.Fatalf("CanonicalizeResource(%q) = %q, %v", in, got, ok)
		}
	}
	if _, ok := o.CanonicalizeResource("https://evil.example/mcp"); ok {
		t.Fatal("foreign resource must be rejected")
	}
}

func TestOAuthMetadataUsesMCPResource(t *testing.T) {
	svc := NewOAuthService(nil, nil, "https://zhangwansen.click/", "https://mcp.zhangwansen.click/mcp/", true)
	prm := svc.ProtectedResourceMetadata()
	if prm["resource"] != "https://mcp.zhangwansen.click/mcp" {
		t.Fatalf("resource = %v, want mcp public URL", prm["resource"])
	}
	asm := svc.AuthorizationServerMetadata()
	if asm["issuer"] != "https://zhangwansen.click" {
		t.Fatalf("issuer = %v", asm["issuer"])
	}
	scopes, _ := asm["scopes_supported"].([]string)
	if slices.Contains(scopes, "admin") || slices.Contains(scopes, "*") {
		t.Fatalf("privileged scope was advertised: %v", scopes)
	}
	if svc.ProtectedResourceMetadataURL() != "https://mcp.zhangwansen.click/.well-known/oauth-protected-resource/mcp" {
		t.Fatalf("metadata URL = %s", svc.ProtectedResourceMetadataURL())
	}
}

func TestNormalizeOAuthScopesAndProfiles(t *testing.T) {
	got, err := NormalizeOAuthScopes([]string{"mcp:read", "xingyu.draft", "offline_access"}, PublicOAuthScopes())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	want := []string{"knowledge:read", "knowledge:write", "offline_access"}
	if !slices.Equal(got, want) {
		t.Fatalf("scopes = %v, want %v", got, want)
	}
	for _, bad := range [][]string{{"admin"}, {"*"}, {"knowledge:read", "admin"}, {"unknown:scope"}} {
		if _, err := NormalizeOAuthScopes(bad, PublicOAuthScopes()); err == nil {
			t.Fatalf("expected rejection for %v", bad)
		}
	}
	if _, err := NormalizeOAuthScopes([]string{"knowledge:write"}, []string{"knowledge:read"}); err == nil {
		t.Fatal("client allowlist was not enforced")
	}
	defaulted, err := NormalizeOAuthScopes(nil, []string{"knowledge:read"})
	if err != nil || !slices.Equal(defaulted, []string{"knowledge:read"}) {
		t.Fatalf("default scopes should be filtered by client allowlist: got %v err=%v", defaulted, err)
	}

	readerProfiles := OAuthProfilesForScopes([]string{"knowledge:read"})
	if !slices.Equal(readerProfiles, []string{"reader"}) {
		t.Fatalf("read profiles = %v", readerProfiles)
	}
	writeProfiles := OAuthProfilesForScopes([]string{"knowledge:read", "knowledge:write"})
	if !slices.Equal(writeProfiles, []string{"reader", "writer"}) {
		t.Fatalf("write profiles = %v", writeProfiles)
	}
	pubProfiles := OAuthProfilesForScopes([]string{"publication:publish"})
	if !slices.Equal(pubProfiles, []string{"reader", "publisher"}) {
		t.Fatalf("publish profiles = %v", pubProfiles)
	}
	if slices.Contains(OAuthProfilesForScopes(PublicOAuthScopes()), "admin") {
		t.Fatal("OAuth must never derive the admin profile")
	}
}

func TestValidateRedirectURI(t *testing.T) {
	valid := []string{
		"https://example.com/callback",
		"http://127.0.0.1:9000/callback",
		"http://localhost:3000/cb",
		"http://[::1]:4455/cb",
		"cursor://anysphere.cursor/callback",
	}
	for _, raw := range valid {
		if err := ValidateRedirectURI(raw); err != nil {
			t.Errorf("expected valid %q, got %v", raw, err)
		}
	}
	invalid := []string{
		"",
		"http://evil.com/callback",
		"javascript:alert(1)",
		"https://example.com/cb#frag",
		"https://user:pass@example.com/cb",
		"/relative",
		"file:///etc/passwd",
	}
	for _, raw := range invalid {
		if err := ValidateRedirectURI(raw); err == nil {
			t.Errorf("expected invalid %q", raw)
		}
	}
}

func TestVerifyPKCES256(t *testing.T) {
	// RFC 7636 Appendix B test vector.
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	challenge := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	if !verifyPKCES256(verifier, challenge) {
		t.Fatal("RFC 7636 vector should verify")
	}
	if verifyPKCES256(strings.Repeat("a", 43), challenge) {
		t.Fatal("wrong verifier must fail")
	}
	if verifyPKCES256("too-short", challenge) {
		t.Fatal("short verifier must fail")
	}
}

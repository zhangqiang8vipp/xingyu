package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func assertOrgBadRequest(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error %q, got nil", want)
	}
	appErr, ok := err.(*domain.AppError)
	if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != want {
		t.Fatalf("error = %#v, want 400 %q", err, want)
	}
}

func TestValidateOrgCreate(t *testing.T) {
	name, slug, desc, err := validateOrgCreate("  Xingyu HQ  ", "  xingyu-hq_1  ", "  main org  ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if name != "Xingyu HQ" || slug != "xingyu-hq_1" || desc != "main org" {
		t.Fatalf("trimmed = (%q,%q,%q)", name, slug, desc)
	}
	// Empty slug is allowed here; the handler fills in a generated default.
	if _, slug, _, err := validateOrgCreate("HQ", "  ", ""); err != nil || slug != "" {
		t.Fatalf("empty slug: slug=%q err=%v", slug, err)
	}

	bad := []struct {
		name, slug, desc, want string
	}{
		{"", "", "", "name required"},
		{"   ", "", "", "name required"},
		{strings.Repeat("名", orgNameMaxRunes+1), "", "", "name must be at most 120 characters"},
		{"HQ", "", strings.Repeat("d", orgDescriptionMaxRunes+1), "description must be at most 1000 characters"},
		{"HQ", strings.Repeat("s", orgSlugMaxRunes+1), "", "slug must be at most 64 characters"},
		{"HQ", "has space", "", "slug must contain only ASCII letters, digits, hyphens, or underscores"},
		{"HQ", "has/slash", "", "slug must contain only ASCII letters, digits, hyphens, or underscores"},
		{"HQ", "组织", "", "slug must contain only ASCII letters, digits, hyphens, or underscores"},
	}
	for _, tc := range bad {
		_, _, _, err := validateOrgCreate(tc.name, tc.slug, tc.desc)
		assertOrgBadRequest(t, err, tc.want)
	}

	// Exactly at the limits must pass (multi-byte rune counting).
	if _, _, _, err := validateOrgCreate(strings.Repeat("名", orgNameMaxRunes), strings.Repeat("s", orgSlugMaxRunes), strings.Repeat("d", orgDescriptionMaxRunes)); err != nil {
		t.Fatalf("boundary input rejected: %v", err)
	}
}

func TestValidateOrgTreeText(t *testing.T) {
	name, desc, err := validateOrgTreeText("  Platform  ", "  infra  ")
	if err != nil || name != "Platform" || desc != "infra" {
		t.Fatalf("trimmed = (%q,%q,%v)", name, desc, err)
	}
	_, _, err = validateOrgTreeText("   ", "")
	assertOrgBadRequest(t, err, "name required")
	_, _, err = validateOrgTreeText(strings.Repeat("x", orgUnitNameMaxRunes+1), "")
	assertOrgBadRequest(t, err, "name must be at most 120 characters")
	_, _, err = validateOrgTreeText("Platform", strings.Repeat("y", orgDescriptionMaxRunes+1))
	assertOrgBadRequest(t, err, "description must be at most 1000 characters")
	if _, _, err := validateOrgTreeText(strings.Repeat("队", orgUnitNameMaxRunes), ""); err != nil {
		t.Fatalf("boundary name rejected: %v", err)
	}
}

func TestNormalizeOrgRole(t *testing.T) {
	for _, role := range []string{"owner", "ADMIN", " member ", "viewer", "readonly"} {
		got, err := normalizeOrgRole(role, false)
		if err != nil {
			t.Fatalf("role %q rejected: %v", role, err)
		}
		if got != strings.ToLower(strings.TrimSpace(role)) {
			t.Fatalf("role %q normalized to %q", role, got)
		}
	}
	if got, err := normalizeOrgRole("", true); err != nil || got != "member" {
		t.Fatalf("empty default = (%q,%v)", got, err)
	}
	if _, err := normalizeOrgRole("  ", false); err == nil {
		t.Fatalf("empty role without default must fail")
	}
	assertOrgBadRequest(t, func() error { _, err := normalizeOrgRole("  ", false); return err }(), "role is required")
	for _, bad := range []string{"superuser", "root", "admin2", strings.Repeat("a", orgMemberRoleMaxRunes+1)} {
		_, err := normalizeOrgRole(bad, false)
		assertOrgBadRequest(t, err, "role must be one of owner, admin, member, viewer, readonly")
	}
}

func TestValidateOrgMemberInput(t *testing.T) {
	email, display, role, err := validateOrgMemberInput("  Alice@Example.COM ", "  Alice  ", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if email != "alice@example.com" || display != "Alice" || role != "member" {
		t.Fatalf("normalized = (%q,%q,%q)", email, display, role)
	}
	// Omitted display name falls back to the normalized email.
	_, display, _, err = validateOrgMemberInput("bob@example.com", "   ", "admin")
	if err != nil || display != "bob@example.com" {
		t.Fatalf("default display = (%q,%v)", display, err)
	}

	bad := []struct {
		email, display, role, want string
	}{
		{"", "Bob", "", "email required"},
		{"   ", "Bob", "", "email required"},
		{strings.Repeat("a", orgMemberEmailMaxRunes) + "@x.com", "Bob", "", "email must be at most 254 characters"},
		{"not-an-email", "Bob", "", "email is not a valid address"},
		{"a@b@c.com", "Bob", "", "email is not a valid address"},
		{"@example.com", "Bob", "", "email is not a valid address"},
		{"bob@", "Bob", "", "email is not a valid address"},
		{"bob@localhost", "Bob", "", "email is not a valid address"},
		{"bob@.example.com", "Bob", "", "email is not a valid address"},
		{"bob@example.com.", "Bob", "", "email is not a valid address"},
		{"bob@example..com", "Bob", "", "email is not a valid address"},
		{"bo b@example.com", "Bob", "", "email is not a valid address"},
		{"bob@example.com", strings.Repeat("名", orgMemberDisplayNameMaxRunes+1), "", "display_name must be at most 120 characters"},
		{"bob@example.com", "Bob", "superuser", "role must be one of owner, admin, member, viewer, readonly"},
	}
	for _, tc := range bad {
		_, _, _, err := validateOrgMemberInput(tc.email, tc.display, tc.role)
		assertOrgBadRequest(t, err, tc.want)
	}

	if _, display, _, err := validateOrgMemberInput("a@x.com", strings.Repeat("名", orgMemberDisplayNameMaxRunes), ""); err != nil || display == "" {
		t.Fatalf("boundary display name rejected: %v", err)
	}
	// 254-byte email at the limit: 60*4 + "a@b.cn" = 246 -> pad local part to make exactly 254.
	at := "@x.com"
	local := strings.Repeat("a", orgMemberEmailMaxRunes-len(at))
	if _, _, _, err := validateOrgMemberInput(local+at, "x", ""); err != nil {
		t.Fatalf("boundary email rejected: %v", err)
	}
}

func TestLooksLikeEmail(t *testing.T) {
	good := []string{"a@b.co", "first.last+tag@sub.example.com", "用户@例子.公司"}
	for _, s := range good {
		if !looksLikeEmail(s) {
			t.Fatalf("looksLikeEmail(%q) = false, want true", s)
		}
	}
	bad := []string{"", "plain", "a@b", "a@@b.com", "a @b.com", "a@b.com\n", "a@b..com"}
	for _, s := range bad {
		if looksLikeEmail(s) {
			t.Fatalf("looksLikeEmail(%q) = true, want false", s)
		}
	}
}

package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/xingyu/engine/internal/domain"
)

// Size limits for the organization tree write endpoints (organizations, units,
// teams, members). Request bodies are already capped by the compact mutation
// body limit middleware; these bounds keep individual columns readable and
// consistent with the rest of the API's "reject overlong input with 400"
// contract instead of silently truncating.
const (
	orgNameMaxRunes        = 120
	orgSlugMaxRunes        = 64
	orgDescriptionMaxRunes = 1000

	orgUnitNameMaxRunes = 120
	orgTeamNameMaxRunes = 120

	orgMemberEmailMaxRunes       = 254
	orgMemberDisplayNameMaxRunes = 120
	orgMemberRoleMaxRunes        = 32
)

// validOrgMemberRoles lists the role values understood by tenant role
// resolution (see internal/auth/tenant_roles.go). Anything else degrades to
// "member" silently there, so reject it up front.
var validOrgMemberRoles = map[string]bool{
	"owner":    true,
	"admin":    true,
	"member":   true,
	"viewer":   true,
	"readonly": true,
}

func orgTextError(field string, max int) error {
	return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest,
		field+" must be at most "+strconv.Itoa(max)+" characters", nil)
}

// validateOrgCreate trims the organization name/slug/description and enforces
// non-empty name plus length and slug character rules.
func validateOrgCreate(name, slug, description string) (string, string, string, error) {
	name = strings.TrimSpace(name)
	slug = strings.TrimSpace(slug)
	description = strings.TrimSpace(description)
	if name == "" {
		return "", "", "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "name required", nil)
	}
	if utf8.RuneCountInString(name) > orgNameMaxRunes {
		return "", "", "", orgTextError("name", orgNameMaxRunes)
	}
	if utf8.RuneCountInString(description) > orgDescriptionMaxRunes {
		return "", "", "", orgTextError("description", orgDescriptionMaxRunes)
	}
	if slug != "" {
		if utf8.RuneCountInString(slug) > orgSlugMaxRunes {
			return "", "", "", orgTextError("slug", orgSlugMaxRunes)
		}
		for _, r := range slug {
			if r > unicode.MaxASCII {
				return "", "", "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "slug must contain only ASCII letters, digits, hyphens, or underscores", nil)
			}
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
				continue
			}
			return "", "", "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "slug must contain only ASCII letters, digits, hyphens, or underscores", nil)
		}
	}
	return name, slug, description, nil
}

// validateOrgTreeText validates a unit or team name/description pair.
func validateOrgTreeText(name, description string) (string, string, error) {
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	if name == "" {
		return "", "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "name required", nil)
	}
	if utf8.RuneCountInString(name) > orgUnitNameMaxRunes {
		return "", "", orgTextError("name", orgUnitNameMaxRunes)
	}
	if utf8.RuneCountInString(description) > orgDescriptionMaxRunes {
		return "", "", orgTextError("description", orgDescriptionMaxRunes)
	}
	return name, description, nil
}

// normalizeOrgRole trims and lowercases a member role, rejecting anything not
// recognized by tenant role resolution. An empty value falls back to "member"
// when defaultEmpty is true.
func normalizeOrgRole(role string, defaultEmpty bool) (string, error) {
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "" {
		if defaultEmpty {
			return "member", nil
		}
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "role is required", nil)
	}
	if utf8.RuneCountInString(role) > orgMemberRoleMaxRunes || !validOrgMemberRoles[role] {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "role must be one of owner, admin, member, viewer, readonly", nil)
	}
	return role, nil
}

// validateOrgMemberInput validates the fields of a new organization member.
// DisplayName falls back to the normalized email when omitted.
func validateOrgMemberInput(email, displayName, role string) (string, string, string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	displayName = strings.TrimSpace(displayName)
	if email == "" {
		return "", "", "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "email required", nil)
	}
	if utf8.RuneCountInString(email) > orgMemberEmailMaxRunes {
		return "", "", "", orgTextError("email", orgMemberEmailMaxRunes)
	}
	if !looksLikeEmail(email) {
		return "", "", "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "email is not a valid address", nil)
	}
	if displayName == "" {
		displayName = email
	}
	if utf8.RuneCountInString(displayName) > orgMemberDisplayNameMaxRunes {
		return "", "", "", orgTextError("display_name", orgMemberDisplayNameMaxRunes)
	}
	role, err := normalizeOrgRole(role, true)
	if err != nil {
		return "", "", "", err
	}
	return email, displayName, role, nil
}

// looksLikeEmail performs a deliberately lightweight shape check: exactly one
// "@", non-empty local and domain parts, a dot inside the domain, and no
// whitespace or control characters anywhere.
func looksLikeEmail(s string) bool {
	if s == "" || strings.Count(s, "@") != 1 {
		return false
	}
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || unicode.IsControl(r) || unicode.IsSpace(r) {
			return false
		}
	}
	at := strings.IndexByte(s, '@')
	local, domainPart := s[:at], s[at+1:]
	if local == "" || domainPart == "" {
		return false
	}
	if strings.HasPrefix(domainPart, ".") || strings.HasSuffix(domainPart, ".") || strings.Contains(domainPart, "..") {
		return false
	}
	return strings.Contains(domainPart, ".")
}

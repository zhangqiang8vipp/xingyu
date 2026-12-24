package mcp

import (
	"net/http"
	"strings"
	"unicode"

	"github.com/xingyu/engine/internal/domain"
)

// Room member invitation bounds (§150).
//
// InviteRoomMember (REST POST /api/v1/war-room/invite; also called directly by tests) used to
// accept any non-empty string containing '@' as the invitee email — no length cap (the REST body
// allows up to 32 KiB) and no shape check beyond a single '@' somewhere — normalized role case
// nowhere, and dereferenced pc before any nil guard. Now the room key, principal, email and role
// are all validated before any database or pool access: the email is trimmed, lowercased and must
// be at most 254 bytes, contain no whitespace or control characters, and split into a non-empty
// local part plus a dotted domain around exactly one '@'.

const inviteEmailMaxBytes = 254

func inviteBadRequest(msg string) error {
	return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, msg, nil)
}

// normalizeInviteEmail trims, lowercases and validates the invitee email without touching the
// database.
func normalizeInviteEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if email == "" || !strings.Contains(email, "@") {
		return "", inviteBadRequest("valid email is required")
	}
	if len(email) > inviteEmailMaxBytes {
		return "", inviteBadRequest("email must be at most 254 bytes")
	}
	if strings.IndexFunc(email, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return "", inviteBadRequest("valid email is required")
	}
	at := strings.IndexByte(email, '@')
	if at <= 0 || at != strings.LastIndexByte(email, '@') {
		return "", inviteBadRequest("valid email is required")
	}
	domainPart := email[at+1:]
	if domainPart == "" || !strings.Contains(domainPart, ".") ||
		strings.HasPrefix(domainPart, ".") || strings.HasSuffix(domainPart, ".") || strings.Contains(domainPart, "..") {
		return "", inviteBadRequest("valid email is required")
	}
	return email, nil
}

// normalizeInviteRole trims, lowercases and validates the workspace role granted to the invitee;
// blank and the legacy "member" alias both map to "editor".
func normalizeInviteRole(raw string) (string, error) {
	role := strings.ToLower(strings.TrimSpace(raw))
	switch role {
	case "admin", "editor", "viewer":
		return role, nil
	case "", "member":
		return "editor", nil
	default:
		return "", inviteBadRequest("role must be admin, editor, or viewer")
	}
}

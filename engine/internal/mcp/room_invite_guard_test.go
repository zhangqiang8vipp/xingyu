package mcp

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// Room member invite argument guards (master plan §150): InviteRoomMember validates the room key,
// principal, invitee email and role before any database or pool access.
func TestNormalizeInviteEmail(t *testing.T) {
	valid := []struct{ raw, want string }{
		{"  Alice@Example.COM ", "alice@example.com"},
		{"a@b.cn", "a@b.cn"},
		{"user.name+tag@sub.example.co.uk", "user.name+tag@sub.example.co.uk"},
		{"alice@example.com", "alice@example.com"},
		{strings.Repeat("a", inviteEmailMaxBytes-len("@example.com")) + "@example.com", strings.Repeat("a", inviteEmailMaxBytes-len("@example.com")) + "@example.com"},
	}
	for _, tc := range valid {
		got, err := normalizeInviteEmail(tc.raw)
		if err != nil || got != tc.want {
			t.Errorf("normalizeInviteEmail(%q) = %q err=%v, want %q", tc.raw, got, err, tc.want)
		}
	}
	invalid := []string{
		"", "   ", "alice", "@example.com", "alice@", "alice@example",
		"alice@@example.com", "a@b@c.com", "alice smith@example.com", "alice@exa\tmple.com",
		"alice@example..com", "alice@.example.com", "alice@example.com.", "alice\x00@example.com", "alice\n@example.com",
	}
	for _, raw := range invalid {
		_, err := normalizeInviteEmail(raw)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "valid email is required" {
			t.Errorf("normalizeInviteEmail(%q) err = %v, want 400 valid email is required", raw, err)
		}
	}
	over := strings.Repeat("a", inviteEmailMaxBytes-len("@example.com")+1) + "@example.com"
	_, err := normalizeInviteEmail(over)
	appErr, ok := err.(*domain.AppError)
	if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "email must be at most 254 bytes" {
		t.Errorf("normalizeInviteEmail(255 bytes) err = %v, want 400 email must be at most 254 bytes", err)
	}
}

func TestNormalizeInviteRole(t *testing.T) {
	valid := map[string]string{
		"":        "editor",
		"member":  "editor",
		" Member": "editor",
		" Admin ": "admin",
		"EDITOR":  "editor",
		"viewer":  "viewer",
	}
	for raw, want := range valid {
		got, err := normalizeInviteRole(raw)
		if err != nil || got != want {
			t.Errorf("normalizeInviteRole(%q) = %q err=%v, want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{"owner", "superuser", "reader", "admin,editor"} {
		_, err := normalizeInviteRole(raw)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "role must be admin, editor, or viewer" {
			t.Errorf("normalizeInviteRole(%q) err = %v, want 400 role must be admin, editor, or viewer", raw, err)
		}
	}
}

func TestInviteRoomMemberRejectsInvalidInputBeforeDB(t *testing.T) {
	ctx := context.Background()
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ActorType: "user"}

	checkErr := func(name string, err error, status int, msg string) {
		t.Helper()
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != status || appErr.Message != msg {
			t.Errorf("%s: err = %v, want %d %s", name, err, status, msg)
		}
	}

	_, err := srv.InviteRoomMember(ctx, nil, "demo", "a@example.com", "editor")
	checkErr("nil principal", err, http.StatusUnauthorized, "unauthenticated")

	_, err = srv.InviteRoomMember(ctx, pc, strings.Repeat("r", mcpRoomArgMaxBytes+1), "a@example.com", "editor")
	checkErr("overlong room", err, http.StatusBadRequest, "room must be at most 128 bytes")

	for _, bad := range []string{"", "alice", "@example.com", "alice@", "alice@example", "a b@example.com", "alice@example..com"} {
		_, err = srv.InviteRoomMember(ctx, pc, "demo", bad, "editor")
		checkErr("bad email "+bad, err, http.StatusBadRequest, "valid email is required")
	}
	over := strings.Repeat("a", inviteEmailMaxBytes-len("@example.com")+1) + "@example.com"
	_, err = srv.InviteRoomMember(ctx, pc, "demo", over, "editor")
	checkErr("overlong email", err, http.StatusBadRequest, "email must be at most 254 bytes")

	for _, badRole := range []string{"owner", "superuser", "reader"} {
		_, err = srv.InviteRoomMember(ctx, pc, "demo", "a@example.com", badRole)
		checkErr("bad role "+badRole, err, http.StatusBadRequest, "role must be admin, editor, or viewer")
	}

	// Valid arguments pass every argument check and stop at the nil-pool guard.
	for _, tc := range []struct{ email, role string }{
		{"a@example.com", "editor"},
		{"  Alice@Example.COM ", ""},
		{"a@example.com", "member"},
		{"a@example.com", " Admin "},
		{"a@example.com", "viewer"},
	} {
		_, err = srv.InviteRoomMember(ctx, pc, "demo", tc.email, tc.role)
		checkErr("valid "+tc.email+"/"+tc.role, err, http.StatusServiceUnavailable, "db unavailable")
	}

	var nilSrv *Server
	_, err = nilSrv.InviteRoomMember(ctx, pc, "demo", "a@example.com", "editor")
	checkErr("nil server", err, http.StatusServiceUnavailable, "db unavailable")
}

func TestInviteRoomMemberGuardOrder(t *testing.T) {
	raw, err := os.ReadFile("war_room_people.go")
	if err != nil {
		t.Fatalf("read war_room_people.go: %v", err)
	}
	src := strings.ReplaceAll(string(raw), "\r\n", "\n")
	start := strings.Index(src, "func (s *Server) InviteRoomMember(")
	if start < 0 {
		t.Fatal("InviteRoomMember not found")
	}
	fn := src[start:]
	if end := strings.Index(fn, "// TransitionRoomTask transitions a War Room task message"); end > 0 {
		fn = fn[:end]
	}
	iRoom := strings.Index(fn, "validateRoomKeyLength(room)")
	iPcNil := strings.Index(fn, "if pc == nil {")
	iEmail := strings.Index(fn, "normalizeInviteEmail(email)")
	iRole := strings.Index(fn, "normalizeInviteRole(role)")
	iPool := strings.Index(fn, "if s == nil || s.appPool == nil {")
	iActor := strings.Index(fn, "pc.ActorType != \"user\"")
	iTx := strings.Index(fn, "s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {")
	if iRoom < 0 || iPcNil < 0 || iEmail < 0 || iRole < 0 || iPool < 0 || iActor < 0 || iTx < 0 {
		t.Fatalf("InviteRoomMember guard markers missing: room=%d pcNil=%d email=%d role=%d pool=%d actor=%d tx=%d", iRoom, iPcNil, iEmail, iRole, iPool, iActor, iTx)
	}
	if !(iRoom < iPcNil && iPcNil < iEmail && iEmail < iRole && iRole < iPool && iPool < iActor && iActor < iTx) {
		t.Errorf("InviteRoomMember order must be room -> pc nil -> email -> role -> pool guard -> actor type -> tx: room=%d pcNil=%d email=%d role=%d pool=%d actor=%d tx=%d", iRoom, iPcNil, iEmail, iRole, iPool, iActor, iTx)
	}
	for _, stale := range []string{`strings.Contains(email, "@")`, `strings.ToLower(strings.TrimSpace(email))`, `switch role {`} {
		if strings.Contains(fn, stale) {
			t.Errorf("InviteRoomMember still contains inline legacy validation %q", stale)
		}
	}

	rawGuard, err := os.ReadFile("room_invite_guard.go")
	if err != nil {
		t.Fatalf("read room_invite_guard.go: %v", err)
	}
	guard := strings.ReplaceAll(string(rawGuard), "\r\n", "\n")
	for _, want := range []string{
		`inviteEmailMaxBytes = 254`,
		`"valid email is required"`,
		`"email must be at most 254 bytes"`,
		`"role must be admin, editor, or viewer"`,
		`strings.LastIndexByte(email, '@')`,
		`unicode.IsSpace(r) || unicode.IsControl(r)`,
		`strings.HasPrefix(domainPart, ".")`,
		`strings.HasSuffix(domainPart, ".")`,
		`strings.Contains(domainPart, "..")`,
		`case "", "member":`,
		`return "editor", nil`,
	} {
		if !strings.Contains(guard, want) {
			t.Errorf("room_invite_guard.go missing %q", want)
		}
	}
}

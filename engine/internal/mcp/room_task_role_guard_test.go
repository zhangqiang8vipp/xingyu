package mcp

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// War Room task transition role guards (master plan §154).
//
// TransitionRoomTask (REST POST /api/v1/war-room/claim and
// /api/v1/war-room/messages/{id}/{claim|complete|retry}) accepted any workspace member for a room
// bound to a workspace project: a read-only viewer/commenter could claim an unassigned task and
// anyone in the project could complete or retry a task assigned to someone else. Bound rooms now
// require a work role (member/editor/publisher/admin/owner) to claim an unassigned task and the
// assignee or a project admin (owner/admin) to complete or retry; unbound rooms keep the legacy
// tenant-wide behaviour.

func TestRoomTaskTransitionRoleGuard(t *testing.T) {
	caller := uuid.New()
	other := uuid.New()
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: caller, ActorType: "user"}
	assignedToCaller := caller
	assignedToOther := other

	check := func(name, role, action string, assignee *uuid.UUID, wantErr bool, wantMsg string) {
		t.Helper()
		err := authorizeRoomTaskTransition(pc, role, action, assignee)
		if !wantErr {
			if err != nil {
				t.Fatalf("%s: unexpected error %v", name, err)
			}
			return
		}
		if err == nil {
			t.Fatalf("%s: expected error %q, got nil", name, wantMsg)
		}
		de, ok := err.(*domain.AppError)
		if !ok {
			t.Fatalf("%s: expected *domain.AppError, got %T", name, err)
		}
		if de.HTTPStatus != http.StatusForbidden || !strings.Contains(de.Message, wantMsg) {
			t.Fatalf("%s: got status=%d msg=%q, want 403 containing %q", name, de.HTTPStatus, de.Message, wantMsg)
		}
	}

	// claim: unassigned tasks need a work role; viewer/commenter are read-only.
	for _, role := range []string{"owner", "admin", "editor", "member", "publisher"} {
		check("claim unassigned as "+role, role, "claim", nil, false, "")
	}
	for _, role := range []string{"viewer", "commenter"} {
		check("claim unassigned as "+role, role, "claim", nil, true, "your project role cannot claim tasks (need member, editor, admin or owner)")
	}
	// claim: an explicit assignee may claim their own task even with a read-only role.
	check("claim assigned-to-self as viewer", "viewer", "claim", &assignedToCaller, false, "")
	check("claim assigned-to-self as member", "member", "claim", &assignedToCaller, false, "")

	// complete / retry: only the assignee or a project admin.
	for _, action := range []string{"complete", "retry"} {
		check(action+" as assignee (member)", "member", action, &assignedToCaller, false, "")
		check(action+" as assignee (viewer)", "viewer", action, &assignedToCaller, false, "")
		check(action+" as owner (unassigned)", "owner", action, nil, false, "")
		check(action+" as admin (assigned to other)", "admin", action, &assignedToOther, false, "")
		check(action+" as editor (assigned to other)", "editor", action, &assignedToOther, true, "only the assignee or a project admin can "+action+" this task")
		check(action+" as member (unassigned)", "member", action, nil, true, "only the assignee or a project admin can "+action+" this task")
		check(action+" as viewer (assigned to other)", "viewer", action, &assignedToOther, true, "only the assignee or a project admin can "+action+" this task")
		check(action+" as commenter (unassigned)", "commenter", action, nil, true, "only the assignee or a project admin can "+action+" this task")
	}

	// Unsupported action and nil principal.
	if err := authorizeRoomTaskTransition(pc, "owner", "explode", nil); err == nil || !strings.Contains(err.Error(), "unsupported task action") {
		t.Fatalf("unsupported action: %v", err)
	}
	if err := authorizeRoomTaskTransition(nil, "owner", "claim", nil); err == nil || !strings.Contains(err.Error(), "unauthenticated") {
		t.Fatalf("nil principal: %v", err)
	}

	// Role table: exactly the work roles are allowed.
	for _, role := range []string{"owner", "admin", "editor", "member", "publisher"} {
		if !roleAllowsTaskWork(role) {
			t.Fatalf("roleAllowsTaskWork(%q) = false", role)
		}
	}
	for _, role := range []string{"", "viewer", "commenter", "guest"} {
		if roleAllowsTaskWork(role) {
			t.Fatalf("roleAllowsTaskWork(%q) = true", role)
		}
	}
}

func TestRoomTaskTransitionRoleGuardWiring(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	guard := read("room_task_role_guard.go")
	for _, want := range []string{
		"func roleAllowsTaskWork(role string) bool {",
		"func authorizeRoomTaskTransition(pc *domain.PrincipalContext, role, action string, assignee *uuid.UUID) error {",
		"your project role cannot claim tasks (need member, editor, admin or owner)",
		"only the assignee or a project admin can %s this task",
		"§154",
	} {
		if !strings.Contains(guard, want) {
			t.Fatalf("room_task_role_guard.go missing %q", want)
		}
	}

	src := read("war_room_people.go")
	start := strings.Index(src, "func (s *Server) TransitionRoomTask(")
	if start < 0 {
		t.Fatal("TransitionRoomTask not found")
	}
	end := strings.Index(src[start:], "// ClaimRoomMessage lets")
	if end < 0 {
		t.Fatal("TransitionRoomTask end not found")
	}
	fn := src[start : start+end]
	order := []string{
		"uuid.Parse(strings.TrimSpace(messageID))",
		`action != "claim" && action != "complete" && action != "retry"`,
		"if pc == nil {",
		"if s == nil || s.appPool == nil {",
		`pc.ActorType != "user"`,
		"s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {",
		"wsID, err := s.roomWorkspaceTx(ctx, tx, room)",
		"var role string",
		"role, rerr = workspaceRoleTx(ctx, tx, pc, wsID)",
		`if role == "" {`,
		`if action == "claim" && assignee != nil && *assignee != pc.EffectiveUserID() {`,
		"// §154: bound rooms also require a work role to claim and the assignee or a project admin to complete/retry.",
		"if wsID != uuid.Nil {",
		"if terr := authorizeRoomTaskTransition(pc, role, action, assignee); terr != nil {",
		"return terr",
	}
	pos := 0
	for _, want := range order {
		idx := strings.Index(fn[pos:], want)
		if idx < 0 {
			t.Fatalf("TransitionRoomTask missing or out of order: %q", want)
		}
		pos += idx + len(want)
	}
	// The role guard must run before any UPDATE touches the message.
	upd := strings.Index(fn, "UPDATE agent_room_messages")
	guardIdx := strings.Index(fn, "authorizeRoomTaskTransition(pc, role, action, assignee)")
	if guardIdx < 0 || upd < 0 || guardIdx > upd {
		t.Fatalf("role guard must run before UPDATE (guard=%d update=%d)", guardIdx, upd)
	}
	// The guard only applies to bound rooms: it sits inside an `if wsID != uuid.Nil` block.
	before := guardIdx - 160
	if before < 0 {
		before = 0
	}
	if !strings.Contains(fn[before:guardIdx], "if wsID != uuid.Nil {") {
		t.Fatal("authorizeRoomTaskTransition is not wrapped in a bound-room (wsID != uuid.Nil) branch")
	}
	// The legacy claim-assignee check stays in place for every room.
	if strings.Count(fn, `"this task is assigned to another member"`) != 1 {
		t.Fatal("claim assignee check should stay exactly once")
	}
}

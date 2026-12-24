package mcp

import (
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

// War Room task transition authorization (master plan §154).
//
// TransitionRoomTask (shared by REST POST /api/v1/war-room/claim and
// /api/v1/war-room/messages/{id}/{claim|complete|retry}) used to accept any workspace member for a
// bound room: a read-only viewer or commenter could claim an unassigned task, and anyone in the
// project could complete or retry a task that was assigned to someone else. Unbound rooms keep
// the legacy tenant-wide behaviour (there is no project membership to consult).
//
// Bound rooms now require:
//   - claim: an explicit assignee may claim their own task; otherwise the caller needs a work
//     role (member, editor, publisher, admin or owner). viewer/commenter cannot claim.
//   - complete / retry: the task's assignee or a project admin (owner/admin).
func roleAllowsTaskWork(role string) bool {
	switch role {
	case "owner", "admin", "editor", "publisher", "member":
		return true
	}
	return false
}

// authorizeRoomTaskTransition enforces the bound-room role rules for a task transition. The
// "assigned to another member" check for claim runs before this helper in TransitionRoomTask.
func authorizeRoomTaskTransition(pc *domain.PrincipalContext, role, action string, assignee *uuid.UUID) error {
	if pc == nil {
		return domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "unauthenticated", nil)
	}
	uid := pc.EffectiveUserID()
	isAdmin := roleAllowsAdmin(role)
	isAssignee := assignee != nil && *assignee == uid
	switch action {
	case "claim":
		if assignee == nil && !roleAllowsTaskWork(role) {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "your project role cannot claim tasks (need member, editor, admin or owner)", nil)
		}
	case "complete", "retry":
		if !isAdmin && !isAssignee {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, fmt.Sprintf("only the assignee or a project admin can %s this task", action), nil)
		}
	default:
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "unsupported task action", nil)
	}
	return nil
}

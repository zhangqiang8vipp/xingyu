package collab

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/domain"
)

// Invitation creation bounds and authorization guards (§148).
//
// CreateInvitation used to validate nothing except the "space" resource type: any authenticated
// caller could mint an invitation for an arbitrary resource_type/role (the row check constraint
// even accepts 'workspace') and AcceptInvitation wrote that role straight into acl_grants, where
// an active role=owner grant also promotes the user to an implicit tenant owner. Invitations are
// now validated before any database access and only administrators of the target resource may
// create them, within their own role ceiling.

const (
	invitationMaxUsesLimit  = 10000
	invitationMaxTTLHours   = 8760
	invitationTokenMaxBytes = 4096
	invitationDefaultRole   = "viewer"
	invitationRoleList      = "owner, admin, editor, commenter, viewer, publisher, member"
	invitationResourceList  = "space, workspace, org_group"
)

type invitationInput struct {
	resourceType string
	resourceID   uuid.UUID
	role         string
	maxUses      int
	ttlHours     int
}

func invitationBadRequest(msg string) error {
	return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, msg, nil)
}

func invitationForbidden(msg string) error {
	return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, msg, nil)
}

// normalizeInvitationInput trims, lowercases and validates every CreateInvitation argument without
// touching the database. A blank role defaults to the least-privileged "viewer" role; non-positive
// maxUses/ttlHours keep their historical defaults (1 use, 72 hours).
func normalizeInvitationInput(pc *domain.PrincipalContext, resourceType string, resourceID uuid.UUID, role string, maxUses, ttlHours int) (invitationInput, error) {
	var in invitationInput
	if pc == nil {
		return in, domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "unauthenticated", nil)
	}
	resourceType = strings.ToLower(strings.TrimSpace(resourceType))
	switch resourceType {
	case "space", "workspace", "org_group":
	default:
		return in, invitationBadRequest("resource_type must be one of " + invitationResourceList)
	}
	if resourceID == uuid.Nil {
		return in, invitationBadRequest("resource_id is required")
	}
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "" {
		role = invitationDefaultRole
	}
	if _, ok := auth.RoleRank[role]; !ok {
		return in, invitationBadRequest("role must be one of " + invitationRoleList)
	}
	if maxUses > invitationMaxUsesLimit {
		return in, invitationBadRequest("max_uses must be at most 10000")
	}
	if ttlHours > invitationMaxTTLHours {
		return in, invitationBadRequest("ttl_hours must be at most 8760")
	}
	if maxUses <= 0 {
		maxUses = 1
	}
	if ttlHours <= 0 {
		ttlHours = 72
	}
	in = invitationInput{
		resourceType: resourceType,
		resourceID:   resourceID,
		role:         role,
		maxUses:      maxUses,
		ttlHours:     ttlHours,
	}
	return in, nil
}

// authorizeInvitation enforces who may create an invitation for a resource and applies the role
// ceiling: the invited role can never be ranked above the caller's own effective role.
func (s *Service) authorizeInvitation(ctx context.Context, pc *domain.PrincipalContext, in invitationInput) error {
	if s.authSvc == nil {
		return domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "auth service unavailable", nil)
	}
	switch in.resourceType {
	case "space":
		callerRole, err := s.authSvc.AuthorizeSpace(ctx, pc, in.resourceID, "admin")
		if err != nil {
			return err
		}
		if auth.RoleRank[in.role] > auth.RoleRank[callerRole] {
			return invitationForbidden("cannot invite with a role higher than your own")
		}
		return nil
	case "workspace":
		callerRole, err := s.authSvc.WorkspaceRole(ctx, pc, in.resourceID)
		if err != nil {
			return err
		}
		if callerRole != "owner" && callerRole != "admin" {
			return invitationForbidden("insufficient workspace permission (need admin)")
		}
		if auth.RoleRank[in.role] > auth.RoleRank[callerRole] {
			return invitationForbidden("cannot invite with a role higher than your own")
		}
		return nil
	default: // org_group: membership is always written as "member", so only tenant admins may invite
		_, err := s.authSvc.RequireTenantAdmin(ctx, pc)
		return err
	}
}

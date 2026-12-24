package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// ACL grant input bounds and authorization guards (§148).
//
// GrantACL used to insert acl_grants rows without checking the caller's authority or validating
// the role/resource/subject/effect arguments, and tenant role resolution derives an implicit
// tenant owner from any active role=owner grant. These helpers validate every argument before any
// database access and require the caller to administer the target resource (space admin,
// workspace owner/admin, or tenant owner/admin for other resource types); a caller can never
// grant a role ranked above their own effective role on that resource.

var aclGrantSubjectTypes = map[string]bool{
	"user": true, "agent": true, "group": true, "public": true, "share_token": true,
}

var aclGrantResourceTypes = map[string]bool{
	"tenant": true, "workspace": true, "space": true, "document": true, "publication_site": true,
}

const (
	aclGrantRoleList         = "owner, admin, editor, commenter, viewer, publisher, member"
	aclGrantSubjectTypeList  = "user, agent, group, public, share_token"
	aclGrantResourceTypeList = "tenant, workspace, space, document, publication_site"
)

type aclGrantInput struct {
	subjectType  string
	subjectID    *uuid.UUID
	resourceType string
	resourceID   uuid.UUID
	role         string
	effect       string
}

func aclBadRequest(msg string) error {
	return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, msg, nil)
}

func aclForbidden(msg string) error {
	return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, msg, nil)
}

func aclRoleRank(role string) int {
	return RoleRank[strings.ToLower(strings.TrimSpace(role))]
}

// normalizeACLGrantInput trims, lowercases and validates every GrantACL argument without touching
// the database.
func normalizeACLGrantInput(pc *domain.PrincipalContext, subjectType string, subjectID *uuid.UUID, resourceType string, resourceID uuid.UUID, role, effect string) (aclGrantInput, error) {
	var in aclGrantInput
	if pc == nil {
		return in, domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "unauthenticated", nil)
	}
	effect = strings.ToLower(strings.TrimSpace(effect))
	if effect == "" {
		effect = "allow"
	}
	if effect != "allow" && effect != "deny" {
		return in, aclBadRequest("effect must be allow or deny")
	}
	subjectType = strings.ToLower(strings.TrimSpace(subjectType))
	if !aclGrantSubjectTypes[subjectType] {
		return in, aclBadRequest("subject_type must be one of " + aclGrantSubjectTypeList)
	}
	if subjectID != nil && *subjectID == uuid.Nil {
		return in, aclBadRequest("subject_id must not be the zero uuid")
	}
	if subjectType != "public" && subjectType != "share_token" && subjectID == nil {
		return in, aclBadRequest("subject_id is required")
	}
	role = strings.ToLower(strings.TrimSpace(role))
	if _, ok := RoleRank[role]; !ok {
		return in, aclBadRequest("role must be one of " + aclGrantRoleList)
	}
	resourceType = strings.ToLower(strings.TrimSpace(resourceType))
	if !aclGrantResourceTypes[resourceType] {
		return in, aclBadRequest("resource_type must be one of " + aclGrantResourceTypeList)
	}
	if resourceID == uuid.Nil {
		return in, aclBadRequest("resource_id is required")
	}
	in = aclGrantInput{
		subjectType:  subjectType,
		subjectID:    subjectID,
		resourceType: resourceType,
		resourceID:   resourceID,
		role:         role,
		effect:       effect,
	}
	return in, nil
}

// authorizeACLGrant enforces who may write ACL grants for a resource and applies the role ceiling:
// the granted role can never be ranked above the caller's own effective role on that resource.
func (s *Service) authorizeACLGrant(ctx context.Context, pc *domain.PrincipalContext, in aclGrantInput) error {
	switch in.resourceType {
	case "space":
		callerRole, err := s.AuthorizeSpace(ctx, pc, in.resourceID, "admin")
		if err != nil {
			return err
		}
		if aclRoleRank(in.role) > aclRoleRank(callerRole) {
			return aclForbidden("cannot grant a role higher than your own")
		}
		return nil
	case "workspace":
		callerRole, err := s.WorkspaceRole(ctx, pc, in.resourceID)
		if err != nil {
			return err
		}
		if callerRole != "owner" && callerRole != "admin" {
			return aclForbidden("insufficient workspace permission (need admin)")
		}
		if aclRoleRank(in.role) > aclRoleRank(callerRole) {
			return aclForbidden("cannot grant a role higher than your own")
		}
		return nil
	default:
		callerRole, err := s.RequireTenantAdmin(ctx, pc)
		if err != nil {
			return err
		}
		if aclRoleRank(in.role) > tenantRoleCapRank(callerRole) {
			return aclForbidden("cannot grant a role higher than your own")
		}
		return nil
	}
}

// tenantRoleCapRank maps a normalized tenant role onto the highest ACL role rank it may grant.
func tenantRoleCapRank(tenantRole string) int {
	switch NormalizeTenantRole(tenantRole) {
	case TenantRoleOwner:
		return RoleRank["owner"]
	case TenantRoleAdmin:
		return RoleRank["admin"]
	default:
		return 0
	}
}

// WorkspaceRole returns the caller's effective role on a workspace: "owner" when the caller owns
// it, otherwise the highest active allow grant role for the caller ("" when none or when the
// workspace is not visible in the caller's tenant). It mirrors the War Room workspace role check.
func (s *Service) WorkspaceRole(ctx context.Context, pc *domain.PrincipalContext, workspaceID uuid.UUID) (string, error) {
	if s == nil || s.appPool == nil || pc == nil || workspaceID == uuid.Nil {
		return "", nil
	}
	var role string
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var owner uuid.UUID
		err := tx.QueryRow(ctx, `SELECT owner_principal_id FROM workspaces WHERE id = $1`, workspaceID).Scan(&owner)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if owner == pc.EffectiveUserID() {
			role = "owner"
			return nil
		}
		err = tx.QueryRow(ctx, `
			SELECT role FROM acl_grants
			WHERE resource_type = 'workspace' AND resource_id = $1
			  AND subject_type = 'user' AND subject_id = $2
			  AND effect = 'allow' AND grant_status = 'active' AND revoked_at IS NULL
			  AND (expires_at IS NULL OR expires_at > NOW())
			ORDER BY CASE role
				WHEN 'owner' THEN 5 WHEN 'admin' THEN 4 WHEN 'editor' THEN 3
				WHEN 'publisher' THEN 3 WHEN 'commenter' THEN 2 WHEN 'member' THEN 2
				WHEN 'viewer' THEN 1 ELSE 0 END DESC
			LIMIT 1
		`, workspaceID, pc.EffectiveUserID()).Scan(&role)
		if errors.Is(err, pgx.ErrNoRows) {
			role = ""
			return nil
		}
		return err
	})
	if err != nil {
		return "", err
	}
	return role, nil
}

// RequireTenantAdmin verifies that the caller's effective tenant role is owner or admin and
// returns the normalized role; anything else (including suspended or unknown roles) is 403.
func (s *Service) RequireTenantAdmin(ctx context.Context, pc *domain.PrincipalContext) (string, error) {
	if pc == nil {
		return "", domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "unauthenticated", nil)
	}
	role, err := s.ResolveTenantRole(ctx, pc.TenantID, pc.EffectiveUserID())
	if err != nil {
		return "", err
	}
	normalized := NormalizeTenantRole(role)
	if normalized != TenantRoleOwner && normalized != TenantRoleAdmin {
		return "", aclForbidden("insufficient tenant permission (need admin)")
	}
	return normalized, nil
}

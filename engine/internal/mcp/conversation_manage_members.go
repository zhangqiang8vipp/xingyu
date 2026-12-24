package mcp

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// Membership & preference actions for Agent Desk conversations: role/mute updates,
// leave, ownership transfer, dissolve and per-member preferences.
// Split from conversation_manage.go to keep the dispatch file reviewable.

func parseUpdateMemberInput(pc *domain.PrincipalContext, rawMember string, rawRole *string, muted *bool, rawUntil *string) (*conversationMemberUpdate, error) {
	roleGiven := rawRole != nil && strings.TrimSpace(*rawRole) != ""
	untilGiven := rawUntil != nil && strings.TrimSpace(*rawUntil) != ""
	muteChange := muted != nil || untilGiven
	if rawRole == nil && muted == nil && rawUntil == nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "role, muted, or muted_until is required", nil)
	}
	if !roleGiven && !muteChange {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "role, muted, or muted_until is required", nil)
	}
	spec, ok := parseConversationMemberSpec(rawMember)
	if !ok || spec.Type != "human" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "member is required (human:<uuid>)", nil)
	}
	u := &conversationMemberUpdate{Member: spec, HasRole: roleGiven, MuteChange: muteChange}
	if roleGiven {
		role := strings.ToLower(strings.TrimSpace(*rawRole))
		switch role {
		case "owner":
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "use transfer_owner to change group ownership", nil)
		case "admin", "member", "readonly":
			u.Role = role
		default:
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "role must be admin, member, or readonly", nil)
		}
	}
	if muted != nil {
		u.Muted = *muted
	}
	if untilGiven {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(*rawUntil))
		if err != nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "muted_until must be RFC3339", nil)
		}
		if !t.After(time.Now()) {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "muted_until must be in the future", nil)
		}
		u.Muted = true
		u.MutedUntil = &t
	}
	self := strings.EqualFold(spec.ID, pc.EffectiveUserID().String())
	if u.MuteChange && self {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "cannot mute yourself", nil)
	}
	if u.HasRole && self {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "cannot change your own role", nil)
	}
	return u, nil
}

// conversationManageUpdateMember changes a human member's group role and/or mute state,
// mirroring REST PATCH /conversations/{id}/members/{memberID}: group only, caller must be
// owner/admin (human principal or from_agent role), the owner cannot be changed, admins
// cannot manage admins or grant admin, and neither your own role nor your own mute can change.
func (s *Server) conversationManageUpdateMember(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent, rawMember string, rawRole *string, muted *bool, rawUntil *string) (any, error) {
	upd, err := parseUpdateMemberInput(pc, rawMember, rawRole, muted, rawUntil)
	if err != nil {
		return nil, err
	}
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	var (
		target   conversationManageTarget
		targetID string
		newRole  string
		newMuted bool
		newUntil *time.Time
	)
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		t, lerr := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if lerr != nil {
			return lerr
		}
		target = *t
		if t.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "roles and mute are only supported in group conversations", nil)
		}
		if conversationRoleRank(t.Role) < conversationRoleRank("admin") {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can change roles", nil)
		}
		var current string
		var curMuted bool
		var curUntil *time.Time
		qerr := tx.QueryRow(ctx, `
			SELECT member_id, COALESCE(NULLIF(role, ''), 'member'), muted, muted_until FROM agent_conversation_members
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
			FOR UPDATE
		`, pc.TenantID, convID, upd.Member.ID).Scan(&targetID, &current, &curMuted, &curUntil)
		if errors.Is(qerr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "member not found", nil)
		}
		if qerr != nil {
			return qerr
		}
		current = strings.ToLower(strings.TrimSpace(current))
		if current == "owner" {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "the group owner cannot be changed", nil)
		}
		if t.Role == "admin" && current == "admin" {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the group owner can manage admins", nil)
		}
		newRole = current
		if upd.HasRole {
			if t.Role == "admin" && upd.Role == "admin" {
				return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the group owner can manage admin roles", nil)
			}
			newRole = upd.Role
		}
		newMuted, newUntil = curMuted, curUntil
		if upd.MuteChange {
			newMuted, newUntil = upd.Muted, upd.MutedUntil
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversation_members SET role = $4, muted = $5, muted_until = $6
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
		`, pc.TenantID, convID, targetID, newRole, newMuted, newUntil); err != nil {
			return err
		}
		if upd.HasRole && newRole != current {
			recordMCPConversationEvent(ctx, tx, pc, convID, "member.role_changed", "human", targetID, map[string]any{"from": current, "to": newRole, "via": "mcp"})
		}
		if upd.MuteChange {
			action := "member.unmuted"
			detail := map[string]any{"via": "mcp"}
			if newMuted {
				action = "member.muted"
				if newUntil != nil {
					detail["muted_until"] = newUntil.UTC().Format(time.RFC3339)
				}
			}
			recordMCPConversationEvent(ctx, tx, pc, convID, action, "human", targetID, detail)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	memberPayload := map[string]any{"member_type": "human", "member_id": targetID, "role": newRole, "muted": newMuted}
	if newUntil != nil {
		memberPayload["muted_until"] = newUntil.UTC().Format(time.RFC3339)
	}
	s.broadcastConversationEvent(ctx, pc, convID, "conversation.updated", map[string]any{
		"conversation_id": convID.String(),
		"member":          memberPayload,
	})
	return map[string]any{"conversation_id": convID.String(), "room": target.Room, "member": memberPayload, "via": "mcp"}, nil
}

// humanConversationMembershipRole returns the calling human's own active role in a conversation,
// independent of any from_agent membership. Lifecycle actions (leave / transfer_owner / dissolve)
// follow the REST handlers and act on the human principal, so they check this role rather than
// the best role across human and agent memberships.
func humanConversationMembershipRole(ctx context.Context, tx pgx.Tx, tenantID, convID, humanID uuid.UUID) (string, error) {
	var role string
	err := tx.QueryRow(ctx, `
		SELECT COALESCE(NULLIF(role, ''), 'member') FROM agent_conversation_members
		WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human'
		  AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
	`, tenantID, convID, humanID.String()).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
	}
	if err != nil {
		return "", err
	}
	return strings.ToLower(strings.TrimSpace(role)), nil
}

// conversationManageLeave makes the calling human leave a group (left_at = NOW()), mirroring
// REST POST /conversations/{id}/leave. DMs are not leavable and the owner must transfer first.
// Recipients are resolved before the membership row closes so the leaver also gets the event.
func (s *Server) conversationManageLeave(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room string) (any, error) {
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	actor := pc.EffectiveUserID().String()
	var (
		target     conversationManageTarget
		recipients map[uuid.UUID]struct{}
	)
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var role string
		if role, err = humanConversationMembershipRole(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID()); err != nil {
			return err
		}
		t, lerr := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), "")
		if lerr != nil {
			return lerr
		}
		target = *t
		if t.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "leave is only supported for group conversations", nil)
		}
		if role == "owner" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "group owner must transfer ownership before leaving", nil)
		}
		if recipients, err = conversationRecipientIDsTx(ctx, tx, pc.TenantID, convID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversation_members SET left_at = NOW()
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
		`, pc.TenantID, convID, actor); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE agent_conversations SET updated_at = NOW() WHERE tenant_id = $1 AND id = $2`, pc.TenantID, convID); err != nil {
			return err
		}
		recordMCPConversationEvent(ctx, tx, pc, convID, "member.left", "human", actor, map[string]any{"via": "mcp"})
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.broadcastConversationEventToRecipients(ctx, pc, convID, "conversation.member", conversationMemberEventPayload(convID, target.Room, "left", []map[string]any{{"member_type": "human", "member_id": actor}}, pc.EffectiveUserID()), recipients)
	s.broadcastConversationEventToRecipients(ctx, pc, convID, "conversation.updated", map[string]any{
		"conversation_id": convID.String(),
		"left":            true,
		"member_id":       actor,
	}, recipients)
	return map[string]any{"conversation_id": convID.String(), "room": target.Room, "left": true, "member_id": actor, "via": "mcp"}, nil
}

// conversationManageTransferOwner hands group ownership to another active human member,
// mirroring REST POST /conversations/{id}/transfer-owner: owner only, target must be a human
// member other than the caller, and the previous owner is demoted to admin.
func (s *Server) conversationManageTransferOwner(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, rawMember string) (any, error) {
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	spec, ok := parseConversationMemberSpec(rawMember)
	if !ok || spec.Type != "human" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "member is required (human:<uuid>)", nil)
	}
	actor := pc.EffectiveUserID().String()
	if strings.EqualFold(spec.ID, actor) {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "cannot transfer ownership to yourself", nil)
	}
	var target conversationManageTarget
	var targetID string
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		role, rerr := humanConversationMembershipRole(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID())
		if rerr != nil {
			return rerr
		}
		t, lerr := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), "")
		if lerr != nil {
			return lerr
		}
		target = *t
		if t.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "ownership transfer is only supported in group conversations", nil)
		}
		if role != "owner" {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the group owner can transfer ownership", nil)
		}
		var currentRole string
		qerr := tx.QueryRow(ctx, `
			SELECT member_id, COALESCE(NULLIF(role, ''), 'member') FROM agent_conversation_members
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
			FOR UPDATE
		`, pc.TenantID, convID, spec.ID).Scan(&targetID, &currentRole)
		if errors.Is(qerr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "member not found", nil)
		}
		if qerr != nil {
			return qerr
		}
		if strings.EqualFold(currentRole, "owner") {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "member is already the group owner", nil)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversation_members SET role = 'owner'
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
		`, pc.TenantID, convID, targetID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversation_members SET role = 'admin'
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = LOWER($3) AND left_at IS NULL
		`, pc.TenantID, convID, actor); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE agent_conversations SET updated_at = NOW() WHERE tenant_id = $1 AND id = $2`, pc.TenantID, convID); err != nil {
			return err
		}
		recordMCPConversationEvent(ctx, tx, pc, convID, "owner.transferred", "human", targetID, map[string]any{"previous_owner_id": actor, "via": "mcp"})
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.broadcastConversationEvent(ctx, pc, convID, "conversation.updated", map[string]any{
		"conversation_id":   convID.String(),
		"owner_id":          targetID,
		"previous_owner_id": actor,
		"member":            map[string]any{"member_type": "human", "member_id": targetID, "role": "owner"},
	})
	return map[string]any{"conversation_id": convID.String(), "room": target.Room, "owner_id": targetID, "previous_owner_id": actor, "via": "mcp"}, nil
}

// conversationManageDissolve closes a group for every member, mirroring REST
// POST /conversations/{id}/dissolve (gated by conv_delete, owner only): the conversation row is
// soft-deleted so history stays for audit, all memberships close and pending invites are revoked.
func (s *Server) conversationManageDissolve(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room string) (any, error) {
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	actor := pc.EffectiveUserID().String()
	var (
		target     conversationManageTarget
		recipients map[uuid.UUID]struct{}
	)
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		role, rerr := humanConversationMembershipRole(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID())
		if rerr != nil {
			return rerr
		}
		t, lerr := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), "")
		if lerr != nil {
			return lerr
		}
		target = *t
		if t.Kind != "group" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "dissolve is only supported for group conversations", nil)
		}
		if role != "owner" {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the group owner can dissolve the group", nil)
		}
		// Resolve recipients before all membership rows are closed so every member receives the event.
		if recipients, err = conversationRecipientIDsTx(ctx, tx, pc.TenantID, convID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversations
			SET deleted_at = NOW(),
			    updated_at = NOW(),
			    metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(
			      'dissolved_at', NOW()::text,
			      'dissolved_by', $3::text,
			      'deleted_by', $3::text
			    )
			WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL
		`, pc.TenantID, convID, actor); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversation_members SET left_at = COALESCE(left_at, NOW())
			WHERE tenant_id = $1 AND conversation_id = $2
		`, pc.TenantID, convID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversation_invites SET revoked_at = NOW()
			WHERE tenant_id = $1 AND conversation_id = $2 AND revoked_at IS NULL
		`, pc.TenantID, convID); err != nil {
			return err
		}
		recordMCPConversationEvent(ctx, tx, pc, convID, "conversation.dissolved", "conversation", convID.String(), map[string]any{"dissolved_by": actor, "via": "mcp"})
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.broadcastConversationEventToRecipients(ctx, pc, convID, "conversation.deleted", map[string]any{
		"conversation_id": convID.String(),
		"dissolved":       true,
		"dissolved_by":    actor,
	}, recipients)
	return map[string]any{"conversation_id": convID.String(), "room": target.Room, "dissolved": true, "dissolved_by": actor, "via": "mcp"}, nil
}

// validateConversationPreferencesInput rejects a set_preferences call that changes nothing before
// any database access.
func validateConversationPreferencesInput(pinned, notifyMuted *bool) error {
	if pinned == nil && notifyMuted == nil {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "pinned or notify_muted is required", nil)
	}
	return nil
}

// conversationManageSetPreferences updates the calling user's own per-member preferences
// (pinned / notify_muted) on a conversation they belong to, mirroring REST
// PATCH /api/v1/conversations/{id}/preferences. Preferences are private: no SSE or event is emitted.
func (s *Server) conversationManageSetPreferences(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room string, pinned, notifyMuted *bool) (any, error) {
	if err := validateConversationPreferencesInput(pinned, notifyMuted); err != nil {
		return nil, err
	}
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	humanID := strings.ToLower(pc.EffectiveUserID().String())
	var out map[string]any
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var exists int
		err := tx.QueryRow(ctx, `
			SELECT 1 FROM agent_conversations WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL
		`, pc.TenantID, convID).Scan(&exists)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
		}
		if err != nil {
			return err
		}
		var curPinned, curMuted bool
		var curPinnedAt *time.Time
		err = tx.QueryRow(ctx, `
			SELECT pinned, pinned_at, notify_muted FROM agent_conversation_members
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = $3 AND left_at IS NULL
			FOR UPDATE
		`, pc.TenantID, convID, humanID).Scan(&curPinned, &curPinnedAt, &curMuted)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
		}
		if err != nil {
			return err
		}
		nextPinned, nextPinnedAt, nextMuted := curPinned, curPinnedAt, curMuted
		if pinned != nil {
			if *pinned {
				if !nextPinned || nextPinnedAt == nil {
					t := time.Now().UTC()
					nextPinnedAt = &t
				}
				nextPinned = true
			} else {
				nextPinned = false
				nextPinnedAt = nil
			}
		}
		if notifyMuted != nil {
			nextMuted = *notifyMuted
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversation_members SET pinned = $4, pinned_at = $5, notify_muted = $6
			WHERE tenant_id = $1 AND conversation_id = $2 AND member_type = 'human' AND LOWER(member_id) = $3 AND left_at IS NULL
		`, pc.TenantID, convID, humanID, nextPinned, nextPinnedAt, nextMuted); err != nil {
			return err
		}
		out = map[string]any{
			"conversation_id": convID.String(),
			"pinned":          nextPinned,
			"notify_muted":    nextMuted,
			"via":             "mcp",
		}
		if nextPinnedAt != nil {
			out["conversation_pinned_at"] = nextPinnedAt.UTC().Format(time.RFC3339)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// conversationManageCreate creates a group (default) or a one-to-one DM. The calling human is
// always the owner; members[] adds active agent/human members. An existing DM pair (including a
// soft-deleted one) is reused/revived in place, matching the REST create semantics.

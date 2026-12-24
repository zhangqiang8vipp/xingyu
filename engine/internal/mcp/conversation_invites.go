package mcp

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
)

// Group invites and join requests through MCP conversation_manage. These mirror the REST
// endpoints in internal/httpapi/conversation_invites.go (create/list/revoke invite and
// list/approve/reject join requests) so an agent acting as a group owner/admin can generate
// invite links for humans and decide pending join requests without the Web UI.

const (
	conversationInviteMaxTTLSeconds = 2592000 // 30 days, same cap as REST
	conversationInviteMaxUses       = 10000
	// Paging caps for list_invites / list_join_requests (same as REST: invites default 50,
	// join requests default 100, both max 100).
	conversationInvitesDefaultLimit      = 50
	conversationJoinRequestsDefaultLimit = 100
	conversationInviteListMaxLimit       = 100
)

// parseConversationInviteListArgs validates list_invites / list_join_requests paging without
// touching the database: an explicit limit outside 1..max (or non-integer) is 400, and cursor
// must decode as the opaque (created_at, id) token returned as next_cursor (same encoding as
// REST and notifications, so cursors interoperate).
func parseConversationInviteListArgs(rawLimit *int, rawCursor string, def, max int) (int, *time.Time, *uuid.UUID, error) {
	limit := def
	if rawLimit != nil {
		if *rawLimit < 1 || *rawLimit > max {
			return 0, nil, nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, fmt.Sprintf("limit must be between 1 and %d", max), nil)
		}
		limit = *rawLimit
	}
	var beforeAt *time.Time
	var beforeID *uuid.UUID
	if c := strings.TrimSpace(rawCursor); c != "" {
		at, id, ok := events.DecodeNotificationCursor(c)
		if !ok {
			return 0, nil, nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil)
		}
		beforeAt, beforeID = &at, &id
	}
	return limit, beforeAt, beforeID, nil
}

// validateConversationInviteOptions validates create_invite arguments without touching the
// database so malformed calls fail with a deterministic 400 even when the DB is unavailable.
func validateConversationInviteOptions(expiresInSeconds, maxUses int) error {
	if expiresInSeconds < 0 || expiresInSeconds > conversationInviteMaxTTLSeconds {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "expires_in_seconds must be between 0 and 2592000", nil)
	}
	if maxUses < 0 || maxUses > conversationInviteMaxUses {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "max_uses must be between 0 and 10000", nil)
	}
	return nil
}

// normalizeConversationJoinRequestStatus validates the list_join_requests status filter
// (empty means pending, "all" returns every decided and pending row).
func normalizeConversationJoinRequestStatus(raw string) (string, error) {
	status := strings.ToLower(strings.TrimSpace(raw))
	if status == "" {
		status = "pending"
	}
	switch status {
	case "pending", "approved", "rejected", "all":
		return status, nil
	}
	return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "status must be pending, approved, rejected, or all", nil)
}

func newMCPInviteToken() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

type conversationInviteView struct {
	ID               uuid.UUID  `json:"id"`
	ConversationID   uuid.UUID  `json:"conversation_id"`
	Token            string     `json:"token"`
	RequiresApproval bool       `json:"requires_approval"`
	ExpiresAt        *time.Time `json:"expires_at,omitempty"`
	MaxUses          int        `json:"max_uses"`
	Uses             int        `json:"uses"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	JoinPath         string     `json:"join_path"`
}

type conversationJoinRequestView struct {
	ID          string  `json:"id"`
	UserID      string  `json:"user_id"`
	DisplayName string  `json:"display_name"`
	Status      string  `json:"status"`
	InviteID    string  `json:"invite_id,omitempty"`
	CreatedAt   string  `json:"created_at"`
	DecidedAt   *string `json:"decided_at,omitempty"`
	DecidedBy   string  `json:"decided_by,omitempty"`
}

// requireConversationGroupAdmin enforces the group-only + owner/admin gate shared by every
// invite and join-request action (same messages as REST).
func requireConversationGroupAdmin(t *conversationManageTarget, kindLabel, verb string) error {
	if t.Kind != "group" {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, kindLabel+" are only supported for group conversations", nil)
	}
	if conversationRoleRank(t.Role) < conversationRoleRank("admin") {
		return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only group owner or admin can "+verb, nil)
	}
	return nil
}

// conversationManageCreateInvite mirrors POST /api/v1/conversations/{id}/invites.
func (s *Server) conversationManageCreateInvite(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent string, requiresApproval bool, expiresInSeconds, maxUses int) (any, error) {
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	token, err := newMCPInviteToken()
	if err != nil {
		return nil, err
	}
	var view conversationInviteView
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		t, err := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if err != nil {
			return err
		}
		if err := requireConversationGroupAdmin(t, "invites", "create invites"); err != nil {
			return err
		}
		var expires any
		if expiresInSeconds > 0 {
			expires = time.Now().Add(time.Duration(expiresInSeconds) * time.Second)
		}
		view = conversationInviteView{
			ConversationID:   t.ID,
			Token:            token,
			RequiresApproval: requiresApproval,
			MaxUses:          maxUses,
			JoinPath:         "/studio?view=chat&invite=" + token,
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO agent_conversation_invites (tenant_id, conversation_id, token, created_by, requires_approval, expires_at, max_uses)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id, expires_at, created_at
		`, pc.TenantID, t.ID, token, pc.EffectiveUserID(), requiresApproval, expires, maxUses).Scan(&view.ID, &view.ExpiresAt, &view.CreatedAt); err != nil {
			return err
		}
		recordMCPConversationEvent(ctx, tx, pc, t.ID, "invite.created", "invite", view.ID.String(), map[string]any{"requires_approval": requiresApproval, "max_uses": maxUses, "via": "mcp"})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "conversation_id": view.ConversationID.String(), "invite": view}, nil
}

// conversationManageListInvites mirrors GET /api/v1/conversations/{id}/invites.
func (s *Server) conversationManageListInvites(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent string, rawLimit *int, rawCursor string) (any, error) {
	limit, beforeAt, beforeID, err := parseConversationInviteListArgs(rawLimit, rawCursor, conversationInvitesDefaultLimit, conversationInviteListMaxLimit)
	if err != nil {
		return nil, err
	}
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	invites := make([]conversationInviteView, 0)
	hasMore := false
	var target conversationManageTarget
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		t, err := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if err != nil {
			return err
		}
		if err := requireConversationGroupAdmin(t, "invites", "view invites"); err != nil {
			return err
		}
		target = *t
		rows, err := tx.Query(ctx, `
			SELECT id, conversation_id, token, requires_approval, expires_at, max_uses, uses, revoked_at, created_at
			FROM agent_conversation_invites
			WHERE tenant_id = $1 AND conversation_id = $2
			  AND ($3::timestamptz IS NULL OR (created_at, id) < ($3, $4::uuid))
			ORDER BY created_at DESC, id DESC
			LIMIT $5
		`, pc.TenantID, t.ID, beforeAt, beforeID, limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if len(invites) >= limit {
				hasMore = true
				break
			}
			var it conversationInviteView
			if err := rows.Scan(&it.ID, &it.ConversationID, &it.Token, &it.RequiresApproval, &it.ExpiresAt, &it.MaxUses, &it.Uses, &it.RevokedAt, &it.CreatedAt); err != nil {
				return err
			}
			it.JoinPath = "/studio?view=chat&invite=" + it.Token
			invites = append(invites, it)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	nextCursor := ""
	if hasMore && len(invites) > 0 {
		last := invites[len(invites)-1]
		nextCursor = events.EncodeNotificationCursor(last.CreatedAt, last.ID)
	}
	return map[string]any{"conversation_id": target.ID.String(), "room": target.Room, "invites": invites, "count": len(invites), "limit": limit, "has_more": hasMore, "next_cursor": nextCursor}, nil
}

// conversationManageRevokeInvite mirrors DELETE /api/v1/conversations/{id}/invites/{inviteID}.
func (s *Server) conversationManageRevokeInvite(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent string, inviteID uuid.UUID) (any, error) {
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		t, err := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if err != nil {
			return err
		}
		if err := requireConversationGroupAdmin(t, "invites", "revoke invites"); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE agent_conversation_invites SET revoked_at = NOW()
			WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3 AND revoked_at IS NULL
		`, pc.TenantID, t.ID, inviteID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "invite not found", nil)
		}
		recordMCPConversationEvent(ctx, tx, pc, t.ID, "invite.revoked", "invite", inviteID.String(), map[string]any{"via": "mcp"})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "revoked": true, "invite_id": inviteID.String(), "conversation_id": convID.String()}, nil
}

// conversationManageListJoinRequests mirrors GET /api/v1/conversations/{id}/join-requests.
func (s *Server) conversationManageListJoinRequests(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent, status string, rawLimit *int, rawCursor string) (any, error) {
	limit, beforeAt, beforeID, err := parseConversationInviteListArgs(rawLimit, rawCursor, conversationJoinRequestsDefaultLimit, conversationInviteListMaxLimit)
	if err != nil {
		return nil, err
	}
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	requests := make([]conversationJoinRequestView, 0)
	hasMore := false
	var lastCreated time.Time
	var lastID uuid.UUID
	var target conversationManageTarget
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		t, err := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if err != nil {
			return err
		}
		if err := requireConversationGroupAdmin(t, "join requests", "view join requests"); err != nil {
			return err
		}
		target = *t
		rows, err := tx.Query(ctx, `
			SELECT j.id, j.user_id, COALESCE(p.display_name, ''), j.status, COALESCE(j.invite_id::text, ''),
			       j.created_at, j.decided_at, COALESCE(j.decided_by::text, '')
			FROM agent_conversation_join_requests j
			LEFT JOIN principals p ON p.id = j.user_id
			WHERE j.tenant_id = $1 AND j.conversation_id = $2 AND ($3 = 'all' OR j.status = $3)
			  AND ($4::timestamptz IS NULL OR (j.created_at, j.id) < ($4, $5::uuid))
			ORDER BY j.created_at DESC, j.id DESC
			LIMIT $6
		`, pc.TenantID, t.ID, status, beforeAt, beforeID, limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if len(requests) >= limit {
				hasMore = true
				break
			}
			var it conversationJoinRequestView
			var created time.Time
			var decided *time.Time
			if err := rows.Scan(&it.ID, &it.UserID, &it.DisplayName, &it.Status, &it.InviteID, &created, &decided, &it.DecidedBy); err != nil {
				return err
			}
			it.CreatedAt = created.UTC().Format(time.RFC3339)
			if decided != nil {
				s := decided.UTC().Format(time.RFC3339)
				it.DecidedAt = &s
			}
			lastCreated = created
			if id, perr := uuid.Parse(it.ID); perr == nil {
				lastID = id
			}
			requests = append(requests, it)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	nextCursor := ""
	if hasMore && len(requests) > 0 && lastID != uuid.Nil {
		nextCursor = events.EncodeNotificationCursor(lastCreated, lastID)
	}
	return map[string]any{"conversation_id": target.ID.String(), "room": target.Room, "status": status, "join_requests": requests, "count": len(requests), "limit": limit, "has_more": hasMore, "next_cursor": nextCursor}, nil
}

// conversationManageDecideJoinRequest mirrors POST /api/v1/conversations/{id}/join-requests/{requestID}/approve
// and .../reject. Approving upserts the requester as an active human member (role member), consumes
// one invite use when the request came from an invite, and broadcasts conversation.updated.
func (s *Server) conversationManageDecideJoinRequest(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent string, requestID uuid.UUID, approve bool) (any, error) {
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	var convRoom string
	var targetUser string
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		t, err := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if err != nil {
			return err
		}
		convRoom = t.Room
		if err := requireConversationGroupAdmin(t, "join requests", "decide join requests"); err != nil {
			return err
		}
		var status string
		var inviteID *uuid.UUID
		err = tx.QueryRow(ctx, `
			SELECT user_id::text, status, invite_id FROM agent_conversation_join_requests
			WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3
			FOR UPDATE
		`, pc.TenantID, t.ID, requestID).Scan(&targetUser, &status, &inviteID)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "join request not found", nil)
		}
		if err != nil {
			return err
		}
		if status != "pending" {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "join request is already decided", nil)
		}
		if approve {
			if _, err := tx.Exec(ctx, `
				INSERT INTO agent_conversation_members (tenant_id, conversation_id, member_type, member_id, role)
				VALUES ($1, $2, 'human', $3, 'member')
				ON CONFLICT (conversation_id, member_type, member_id) DO UPDATE SET
					left_at = NULL,
					role = CASE WHEN agent_conversation_members.left_at IS NULL AND agent_conversation_members.role IN ('owner', 'admin')
					            THEN agent_conversation_members.role ELSE 'member' END,
					muted = FALSE, muted_until = NULL
			`, pc.TenantID, t.ID, targetUser); err != nil {
				return err
			}
			if inviteID != nil {
				if _, err := tx.Exec(ctx, `
					UPDATE agent_conversation_invites SET uses = uses + 1 WHERE tenant_id = $1 AND id = $2 AND (max_uses = 0 OR uses < max_uses)
				`, pc.TenantID, *inviteID); err != nil {
					return err
				}
			}
		}
		newStatus := "rejected"
		action := "join_request.rejected"
		if approve {
			newStatus = "approved"
			action = "join_request.approved"
		}
		if _, err := tx.Exec(ctx, `
			UPDATE agent_conversation_join_requests SET status = $4, decided_by = $5, decided_at = NOW()
			WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3
		`, pc.TenantID, t.ID, requestID, newStatus, pc.EffectiveUserID()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE agent_conversations SET updated_at = NOW() WHERE tenant_id = $1 AND id = $2`, pc.TenantID, t.ID); err != nil {
			return err
		}
		recordMCPConversationEvent(ctx, tx, pc, t.ID, action, "join_request", requestID.String(), map[string]any{"user_id": targetUser, "via": "mcp"})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if approve {
		memberPayload := map[string]any{"member_type": "human", "member_id": targetUser, "role": "member"}
		s.broadcastConversationEvent(ctx, pc, convID, "conversation.member", conversationMemberEventPayload(convID, convRoom, "joined", []map[string]any{memberPayload}, pc.EffectiveUserID()))
		s.broadcastConversationEvent(ctx, pc, convID, "conversation.updated", map[string]any{
			"conversation_id": convID.String(),
			"member":          memberPayload,
		})
	}
	return map[string]any{
		"ok": true, "approved": approve, "rejected": !approve,
		"request_id": requestID.String(), "member_id": targetUser, "conversation_id": convID.String(),
	}, nil
}

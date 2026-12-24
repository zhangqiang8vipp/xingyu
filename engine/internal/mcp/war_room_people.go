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

// Humans in the War Room.
//
// A war-room "room" (the project key used by relays, e.g. "xingyu") can be bound to an existing
// workspace (organization project). Access to a bound room follows the workspace ACL
// (workspace owner + active user grants in acl_grants). Unbound rooms keep the legacy tenant-wide
// behaviour so existing deployments never lose visibility.
//
// Human presence is a lightweight heartbeat; dispatch messages can name a human assignee
// (agent_room_messages.assignee_principal_id) who can claim the task.

const humanPresenceTTL = 45 * time.Second

type roomProjectInfo struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	OwnerID   uuid.UUID `json:"owner_id"`
	OwnerName string    `json:"owner_name"`
}

func (s *Server) roomWorkspaceTx(ctx context.Context, tx pgx.Tx, room string) (uuid.UUID, error) {
	var wsID uuid.UUID
	err := tx.QueryRow(ctx, `SELECT workspace_id FROM agent_room_projects WHERE room = $1`, room).Scan(&wsID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, nil
	}
	return wsID, err
}

// workspaceRoleTx returns the caller's effective role on a workspace ("" when the caller has no access).
func workspaceRoleTx(ctx context.Context, tx pgx.Tx, pc *domain.PrincipalContext, wsID uuid.UUID) (string, error) {
	uid := pc.EffectiveUserID()
	var owner uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT owner_principal_id FROM workspaces WHERE id = $1`, wsID).Scan(&owner); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return "", err
	}
	if owner == uid {
		return "owner", nil
	}
	var role string
	err := tx.QueryRow(ctx, `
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
	`, wsID, uid).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return role, err
}

func roleAllowsAdmin(role string) bool {
	return role == "owner" || role == "admin"
}

// authorizeRoom enforces workspace membership for bound rooms. Agent/service principals (relays)
// and legacy unbound rooms are allowed through unchanged.
func (s *Server) authorizeRoom(ctx context.Context, pc *domain.PrincipalContext, room string) error {
	if s.appPool == nil || pc == nil || pc.TenantID == uuid.Nil || pc.ActorType != "user" {
		return nil
	}
	room = normalizeRoom(room)
	return s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		return s.authorizeRoomTx(ctx, tx, pc, room)
	})
}

// authorizeRoomTx applies the bound-room workspace ACL check inside a caller-owned transaction so
// multi-step room mutations (rewind/retract/restore) authorize before any write.
func (s *Server) authorizeRoomTx(ctx context.Context, tx pgx.Tx, pc *domain.PrincipalContext, room string) error {
	if pc == nil || pc.TenantID == uuid.Nil || pc.ActorType != "user" {
		return nil
	}
	room = normalizeRoom(room)
	wsID, err := s.roomWorkspaceTx(ctx, tx, room)
	if err != nil || wsID == uuid.Nil {
		return err
	}
	role, err := workspaceRoleTx(ctx, tx, pc, wsID)
	if err != nil {
		return err
	}
	if role == "" {
		return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "not a member of this room's project", nil)
	}
	return nil
}

// RecordRoomPresence upserts the caller's human presence heartbeat.
func (s *Server) RecordRoomPresence(ctx context.Context, pc *domain.PrincipalContext, room, status string) (map[string]any, error) {
	if err := validateRoomKeyLength(room); err != nil {
		return nil, err
	}
	if pc == nil {
		return nil, domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "unauthenticated", nil)
	}
	if s == nil || s.appPool == nil {
		return map[string]any{"ok": true}, nil
	}
	if pc.ActorType != "user" {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "human account required", nil)
	}
	room = strings.TrimSpace(room)
	if room != "" {
		if err := s.authorizeRoom(ctx, pc, room); err != nil {
			return nil, err
		}
	}
	if status != "away" {
		status = "online"
	}
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO agent_room_presence (tenant_id, principal_id, room, status, last_seen_at)
			VALUES ($1, $2, $3, $4, NOW())
			ON CONFLICT (tenant_id, principal_id) DO UPDATE
			SET room = EXCLUDED.room, status = EXCLUDED.status, last_seen_at = NOW()
		`, pc.TenantID, pc.EffectiveUserID(), room, status)
		return err
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "room": room, "status": status}, nil
}

// RoomPeople lists project members, currently online humans and open human dispatches for a room.
// A room bound to a project workspace follows the workspace ACL (§151): only the workspace owner
// and active grantees may read its roster, presence and open dispatches; unbound rooms keep the
// legacy tenant-wide behaviour.
func (s *Server) RoomPeople(ctx context.Context, pc *domain.PrincipalContext, room string) (map[string]any, error) {
	if err := validateRoomKeyLength(room); err != nil {
		return nil, err
	}
	if pc == nil {
		return nil, domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "unauthenticated", nil)
	}
	room = strings.TrimSpace(room)
	out := map[string]any{
		"room":                     room,
		"room_project":             nil,
		"online_humans":            []any{},
		"room_members":             []any{},
		"pending_human_dispatches": []any{},
	}
	if s == nil || s.appPool == nil {
		return out, nil
	}
	if err := s.authorizeRoom(ctx, pc, room); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		wsID, err := s.roomWorkspaceTx(ctx, tx, room)
		if err != nil {
			return err
		}
		if wsID != uuid.Nil {
			var proj roomProjectInfo
			if err := tx.QueryRow(ctx, `
				SELECT w.id, w.name, w.slug, w.owner_principal_id, COALESCE(p.display_name, '')
				FROM workspaces w LEFT JOIN principals p ON p.id = w.owner_principal_id
				WHERE w.id = $1
			`, wsID).Scan(&proj.ID, &proj.Name, &proj.Slug, &proj.OwnerID, &proj.OwnerName); err == nil {
				out["room_project"] = proj
			}
			if rows, qerr := tx.Query(ctx, `
				WITH people AS (
					SELECT w.owner_principal_id AS principal_id, 'owner' AS role FROM workspaces w WHERE w.id = $1
					UNION
					SELECT g.subject_id, g.role FROM acl_grants g
					WHERE g.resource_type = 'workspace' AND g.resource_id = $1
					  AND g.subject_type = 'user' AND g.effect = 'allow' AND g.grant_status = 'active'
					  AND g.revoked_at IS NULL AND g.subject_id IS NOT NULL
					  AND (g.expires_at IS NULL OR g.expires_at > NOW())
				)
				SELECT p.id, p.display_name, COALESCE(p.handle, ''), COALESCE(p.email, ''),
				       MIN(CASE people.role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 WHEN 'editor' THEN 2
				           WHEN 'publisher' THEN 2 WHEN 'commenter' THEN 3 WHEN 'member' THEN 3 ELSE 4 END),
				       COALESCE(MAX(pr.room), ''), COALESCE(MAX(pr.status), ''), MAX(pr.last_seen_at)
				FROM people
				JOIN principals p ON p.id = people.principal_id
				LEFT JOIN agent_room_presence pr ON pr.principal_id = p.id
				WHERE p.status = 'active'
				GROUP BY p.id, p.display_name, p.handle, p.email
				ORDER BY 5 ASC, p.display_name ASC
				LIMIT 50
			`, wsID); qerr == nil {
				defer rows.Close()
				members := make([]map[string]any, 0)
				for rows.Next() {
					var id uuid.UUID
					var name, handle, email, role, prRoom, prStatus string
					var rank int
					var seen *time.Time
					if rows.Scan(&id, &name, &handle, &email, &rank, &prRoom, &prStatus, &seen) == nil {
						switch rank {
						case 0:
							role = "owner"
						case 1:
							role = "admin"
						case 2:
							role = "editor"
						case 3:
							role = "member"
						default:
							role = "viewer"
						}
						online := seen != nil && now.Sub(*seen) <= humanPresenceTTL && (room == "" || prRoom == room)
						item := map[string]any{
							"id": id, "display_name": name, "handle": handle, "email": email,
							"role": role, "online": online,
						}
						if prRoom != "" {
							item["room"] = prRoom
						}
						if prStatus != "" {
							item["status"] = prStatus
						}
						if seen != nil {
							item["last_seen_at"] = seen.UTC().Format(time.RFC3339)
						}
						members = append(members, item)
					}
				}
				rows.Close()
				out["room_members"] = members
			}
		}
		if rows, qerr := tx.Query(ctx, `
			SELECT p.id, p.display_name, COALESCE(p.handle, ''), COALESCE(p.email, ''), pr.room, pr.status, pr.last_seen_at
			FROM agent_room_presence pr
			JOIN principals p ON p.id = pr.principal_id
			WHERE pr.last_seen_at > NOW() - INTERVAL '45 seconds' AND p.status = 'active'
			  AND ($1 = '' OR pr.room = $1)
			ORDER BY pr.last_seen_at DESC
			LIMIT 30
		`, room); qerr == nil {
			defer rows.Close()
			humans := make([]map[string]any, 0)
			for rows.Next() {
				var id uuid.UUID
				var name, handle, email, prRoom, prStatus string
				var seen time.Time
				if rows.Scan(&id, &name, &handle, &email, &prRoom, &prStatus, &seen) == nil {
					humans = append(humans, map[string]any{
						"id": id, "display_name": name, "handle": handle, "email": email,
						"room": prRoom, "status": prStatus, "online": true,
						"last_seen_at": seen.UTC().Format(time.RFC3339),
					})
				}
			}
			rows.Close()
			out["online_humans"] = humans
		}
		if rows, qerr := tx.Query(ctx, `
			SELECT m.id, m.room, m.from_agent, m.to_agent, m.body, m.created_at,
			       m.assignee_principal_id, COALESCE(p.display_name, '')
			FROM agent_room_messages m
			LEFT JOIN principals p ON p.id = m.assignee_principal_id
			WHERE m.kind IN ('dispatch', 'handoff') AND m.status = 'open'
			  AND m.assignee_principal_id IS NOT NULL
			  AND COALESCE((m.metadata->>'retracted')::boolean, FALSE) = FALSE
			  AND ($1 = '' OR m.room = $1)
			ORDER BY m.created_at DESC
			LIMIT 30
		`, room); qerr == nil {
			defer rows.Close()
			items := make([]map[string]any, 0)
			for rows.Next() {
				var id, assigneeID uuid.UUID
				var rm, fromA, toA, body, assigneeName string
				var ts time.Time
				if rows.Scan(&id, &rm, &fromA, &toA, &body, &ts, &assigneeID, &assigneeName) == nil {
					items = append(items, map[string]any{
						"id": id, "room": rm, "from_agent": fromA, "to_agent": toA,
						"body": truncateRunes(body, 220), "at": ts.UTC().Format(time.RFC3339),
						"assignee_id": assigneeID, "assignee_name": assigneeName, "status": "open",
					})
				}
			}
			rows.Close()
			out["pending_human_dispatches"] = items
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// InviteRoomMember grants an existing Xingyu account access to the room's bound project workspace.
// When the room is not bound yet, the caller's own workspace (preferring the one named like the
// room) is bound automatically so the invite flow works in one step. The room key, principal,
// email and role are validated before any database or pool access (§150).
func (s *Server) InviteRoomMember(ctx context.Context, pc *domain.PrincipalContext, room, email, role string) (map[string]any, error) {
	if err := validateRoomKeyLength(room); err != nil {
		return nil, err
	}
	if pc == nil {
		return nil, domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "unauthenticated", nil)
	}
	room = normalizeRoom(room)
	email, err := normalizeInviteEmail(email)
	if err != nil {
		return nil, err
	}
	role, err = normalizeInviteRole(role)
	if err != nil {
		return nil, err
	}
	if s == nil || s.appPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	if pc.ActorType != "user" {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "human account required", nil)
	}

	var result map[string]any
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		wsID, err := s.roomWorkspaceTx(ctx, tx, room)
		if err != nil {
			return err
		}
		if wsID == uuid.Nil {
			err = tx.QueryRow(ctx, `
				SELECT id FROM workspaces
				WHERE owner_principal_id = $1 AND archived_at IS NULL
				ORDER BY (slug = $2) DESC, created_at ASC
				LIMIT 1
			`, pc.EffectiveUserID(), room).Scan(&wsID)
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "这个房间还没有绑定项目，且当前账号名下没有可绑定的工作区", nil)
			}
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO agent_room_projects (tenant_id, room, workspace_id, created_by)
				VALUES ($1, $2, $3, $4)
				ON CONFLICT (tenant_id, room) DO NOTHING
			`, pc.TenantID, room, wsID, pc.EffectiveUserID()); err != nil {
				return err
			}
		}
		callerRole, err := workspaceRoleTx(ctx, tx, pc, wsID)
		if err != nil {
			return err
		}
		if !roleAllowsAdmin(callerRole) {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "只有项目负责人或管理员可以邀请成员", nil)
		}

		var targetID uuid.UUID
		var displayName, handle string
		err = tx.QueryRow(ctx, `
			SELECT id, display_name, COALESCE(handle, '')
			FROM principals
			WHERE LOWER(email) = $1 AND principal_type = 'user' AND status = 'active'
			LIMIT 1
		`, email).Scan(&targetID, &displayName, &handle)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "这个邮箱还没有星屿账号，请对方先注册", nil)
		}
		if err != nil {
			return err
		}

		var ownerID uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT owner_principal_id FROM workspaces WHERE id = $1`, wsID).Scan(&ownerID); err != nil {
			return err
		}
		if ownerID != targetID {
			var existing int
			if err := tx.QueryRow(ctx, `
				SELECT COUNT(*) FROM acl_grants
				WHERE resource_type = 'workspace' AND resource_id = $1
				  AND subject_type = 'user' AND subject_id = $2
				  AND effect = 'allow' AND grant_status = 'active' AND revoked_at IS NULL
				  AND (expires_at IS NULL OR expires_at > NOW())
			`, wsID, targetID).Scan(&existing); err != nil {
				return err
			}
			if existing == 0 {
				if _, err := tx.Exec(ctx, `
					INSERT INTO acl_grants (id, tenant_id, subject_type, subject_id, resource_type, resource_id, role, effect, grant_source, grant_status, granted_by)
					VALUES ($1, $2, 'user', $3, 'workspace', $4, $5, 'allow', 'invitation', 'active', $6)
				`, domain.NewID(), pc.TenantID, targetID, wsID, role, pc.EffectiveUserID()); err != nil {
					return err
				}
				_, _ = tx.Exec(ctx, `UPDATE workspaces SET authorization_epoch = authorization_epoch + 1, updated_at = NOW() WHERE id = $1`, wsID)
			}
		}

		result = map[string]any{
			"id": targetID, "display_name": displayName, "handle": handle, "email": email,
			"role": role, "workspace_id": wsID, "online": false,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if s.sse != nil {
		s.broadcastRoomEvent(ctx, pc, room, "war_room.people", map[string]any{"room": room, "event": "member.invited"})
	}
	return result, nil
}

// TransitionRoomTask transitions a War Room task message (dispatch/handoff/question)
// across claim / complete / retry with row-level locking and SSE fan-out.
// Argument validation (message id, action) and the nil-principal guard run before any pool or
// database access (§151); the pool/actor checks come next and the transaction last.
func (s *Server) TransitionRoomTask(ctx context.Context, pc *domain.PrincipalContext, messageID, action string) (map[string]any, error) {
	id, err := uuid.Parse(strings.TrimSpace(messageID))
	if err != nil {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid message id", nil)
	}
	action = strings.ToLower(strings.TrimSpace(action))
	if action != "claim" && action != "complete" && action != "retry" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "unsupported task action", nil)
	}
	if pc == nil {
		return nil, domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "unauthenticated", nil)
	}
	if s == nil || s.appPool == nil {
		return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
	}
	if pc.ActorType != "user" {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "human account required", nil)
	}
	var out map[string]any
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var room, kind, status, toAgent string
		var assignee *uuid.UUID
		var retracted bool
		err := tx.QueryRow(ctx, `
			SELECT room, kind, status, to_agent, assignee_principal_id, COALESCE((metadata->>'retracted')::boolean, FALSE)
			FROM agent_room_messages WHERE id = $1 FOR UPDATE
		`, id).Scan(&room, &kind, &status, &toAgent, &assignee, &retracted)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "message not found", nil)
		}
		if err != nil {
			return err
		}
		if retracted || (kind != "dispatch" && kind != "handoff" && kind != "question") {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "message is not a task card", nil)
		}
		wsID, err := s.roomWorkspaceTx(ctx, tx, room)
		if err != nil {
			return err
		}
		var role string
		if wsID != uuid.Nil {
			var rerr error
			role, rerr = workspaceRoleTx(ctx, tx, pc, wsID)
			if rerr != nil {
				return rerr
			}
			if role == "" {
				return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "not a member of this room's project", nil)
			}
		}
		if action == "claim" && assignee != nil && *assignee != pc.EffectiveUserID() {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "this task is assigned to another member", nil)
		}
		// §154: bound rooms also require a work role to claim and the assignee or a project admin to complete/retry.
		if wsID != uuid.Nil {
			if terr := authorizeRoomTaskTransition(pc, role, action, assignee); terr != nil {
				return terr
			}
		}
		switch action {
		case "claim":
			if status == "done" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already closed", nil)
			}
			if status == "claimed" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already claimed", nil)
			}
		case "complete":
			if status == "done" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already closed", nil)
			}
		case "retry":
			if status == "open" {
				return domain.NewError(http.StatusConflict, domain.ErrConflict, "task is already open", nil)
			}
		}
		var displayName string
		_ = tx.QueryRow(ctx, `SELECT display_name FROM principals WHERE id = $1`, pc.EffectiveUserID()).Scan(&displayName)
		if displayName == "" {
			displayName = pc.EffectiveUserID().String()
		}
		nextStatus := "open"
		switch action {
		case "claim":
			nextStatus = "claimed"
			_, err = tx.Exec(ctx, `
				UPDATE agent_room_messages
				SET status = 'claimed',
				    metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(
				      'claimed_by_human', $2::text,
				      'claimed_by_name', $3::text,
				      'claimed_at', NOW()::text
				    ),
				    updated_at = NOW()
				WHERE id = $1
			`, id, pc.EffectiveUserID().String(), displayName)
		case "complete":
			nextStatus = "done"
			_, err = tx.Exec(ctx, `
				UPDATE agent_room_messages
				SET status = 'done',
				    metadata = (COALESCE(metadata, '{}'::jsonb) - 'retry_at') || jsonb_build_object(
				      'completed_by_human', $2::text,
				      'completed_by_name', $3::text,
				      'completed_at', NOW()::text
				    ),
				    updated_at = NOW()
				WHERE id = $1
			`, id, pc.EffectiveUserID().String(), displayName)
		case "retry":
			nextStatus = "open"
			_, err = tx.Exec(ctx, `
				UPDATE agent_room_messages
				SET status = 'open',
				    claimed_by_node = '',
				    metadata = ((COALESCE(metadata, '{}'::jsonb) - 'claimed_by_human' - 'claimed_by_name' - 'claimed_at'
				      - 'completed_by_human' - 'completed_by_name' - 'completed_at')
				      || jsonb_build_object('retry_count', COALESCE((metadata->>'retry_count')::int, 0) + 1, 'retried_at', NOW()::text)),
				    updated_at = NOW()
				WHERE id = $1
			`, id)
		}
		if err != nil {
			return err
		}
		out = map[string]any{
			"ok": true, "message_id": id, "room": room, "status": nextStatus, "action": action, "claimed_by": displayName,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if s.sse != nil {
		roomOut, _ := out["room"].(string)
		s.broadcastRoomEvent(ctx, pc, roomOut, "war_room.message", map[string]any{
			"room": out["room"], "message_id": id, "status": out["status"], "action": action,
		})
	}
	return out, nil
}

// ClaimRoomMessage lets a human assignee claim an open dispatch/handoff aimed at them.
func (s *Server) ClaimRoomMessage(ctx context.Context, pc *domain.PrincipalContext, messageID string) (map[string]any, error) {
	return s.TransitionRoomTask(ctx, pc, messageID, "claim")
}

package mcp

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// Room-scoped SSE delivery (master plan §153).
//
// War-room SSE events (war_room.message / war_room.stream / war_room.rewind /
// war_room.rewind_restored / war_room.lease / war_room.people / war_room.room_deleted) used to
// call sse.Broadcast, which fans every event out to every subscriber of the tenant. §151/§152
// closed the REST read side for rooms bound to a workspace project, but a non-member human
// subscribed to GET /api/v1/events/stream still received room keys, message ids/kinds, agent
// names, lease keys and live stream thought/output tails for bound rooms.
//
// A room bound to a workspace project now fans out only to the workspace owner and the active
// human ACL grantees of that workspace (the same audience authorizeRoom and
// VisibleWarRoomStreams accept). Unbound rooms keep the legacy tenant-wide broadcast. When the
// audience lookup fails the event is dropped and logged (fail closed) rather than widened to the
// whole tenant.

// roomAudience describes who may receive SSE events for a room.
// bound=false means the room is not bound to a workspace project (tenant-wide delivery).
type roomAudience struct {
	bound      bool
	recipients map[uuid.UUID]struct{}
}

// allows reports whether principalID is in the audience. Unbound rooms allow everyone.
func (a roomAudience) allows(principalID uuid.UUID) bool {
	if !a.bound {
		return true
	}
	_, ok := a.recipients[principalID]
	return ok
}

// roomWorkspaceRecipientsTx lists the humans allowed on a workspace: its owner plus every
// active allow user grant on the workspace (mirrors workspaceRoleTx).
func roomWorkspaceRecipientsTx(ctx context.Context, tx pgx.Tx, wsID uuid.UUID) (map[uuid.UUID]struct{}, error) {
	recipients := map[uuid.UUID]struct{}{}
	if wsID == uuid.Nil {
		return recipients, nil
	}
	var owner uuid.UUID
	err := tx.QueryRow(ctx, `SELECT owner_principal_id FROM workspaces WHERE id = $1`, wsID).Scan(&owner)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return recipients, nil
		}
		return nil, err
	}
	if owner != uuid.Nil {
		recipients[owner] = struct{}{}
	}
	rows, err := tx.Query(ctx, `
		SELECT subject_id FROM acl_grants
		WHERE resource_type = 'workspace' AND resource_id = $1
		  AND subject_type = 'user'
		  AND effect = 'allow' AND grant_status = 'active' AND revoked_at IS NULL
		  AND (expires_at IS NULL OR expires_at > NOW())
	`, wsID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var uid uuid.UUID
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		if uid != uuid.Nil {
			recipients[uid] = struct{}{}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return recipients, nil
}

// roomAudienceFor resolves the SSE audience for a room: unbound rooms return bound=false,
// bound rooms return the workspace owner plus active human grantees.
func (s *Server) roomAudienceFor(ctx context.Context, tenantID uuid.UUID, room string) (roomAudience, error) {
	if tenantID == uuid.Nil || strings.TrimSpace(room) == "" || s == nil || s.appPool == nil {
		return roomAudience{}, nil
	}
	var aud roomAudience
	err := s.appPool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		wsID, err := s.roomWorkspaceTx(ctx, tx, normalizeRoom(room))
		if err != nil || wsID == uuid.Nil {
			return err
		}
		recipients, err := roomWorkspaceRecipientsTx(ctx, tx, wsID)
		if err != nil {
			return err
		}
		aud = roomAudience{bound: true, recipients: recipients}
		return nil
	})
	if err != nil {
		return roomAudience{}, err
	}
	return aud, nil
}

// broadcastRoomEvent fans a war-room SSE event out to the room's audience (see roomAudience).
// Without an SSE hub or principal it is a no-op; without a database pool (offline unit tests)
// it keeps the legacy tenant-wide broadcast because no binding table can be consulted.
func (s *Server) broadcastRoomEvent(ctx context.Context, pc *domain.PrincipalContext, room, eventType string, payload any) {
	if s == nil || s.sse == nil || pc == nil || pc.TenantID == uuid.Nil {
		return
	}
	if s.appPool == nil {
		s.sse.Broadcast(pc.TenantID, eventType, payload)
		return
	}
	aud, err := s.roomAudienceFor(ctx, pc.TenantID, room)
	if err != nil {
		slog.Warn("mcp room sse audience lookup failed", "event", eventType, "room", normalizeRoom(room), "error", err)
		return
	}
	s.broadcastRoomEventTo(pc.TenantID, eventType, payload, aud)
}

// broadcastRoomHeartbeat fans a relay heartbeat out per audience: unbound rooms are announced
// tenant-wide in one event (legacy shape) while each bound room is announced only to its own
// project audience. A lookup failure drops that room from the announcement (fail closed).
func (s *Server) broadcastRoomHeartbeat(ctx context.Context, pc *domain.PrincipalContext, nodeID, status string, rooms []string) {
	if s == nil || s.sse == nil || pc == nil || pc.TenantID == uuid.Nil {
		return
	}
	if s.appPool == nil || len(rooms) == 0 {
		s.sse.Broadcast(pc.TenantID, "war_room.heartbeat", map[string]any{
			"node_id": nodeID,
			"status":  status,
			"rooms":   rooms,
		})
		return
	}
	unbound := make([]string, 0, len(rooms))
	for _, r := range rooms {
		aud, err := s.roomAudienceFor(ctx, pc.TenantID, r)
		if err != nil {
			slog.Warn("mcp room sse audience lookup failed", "event", "war_room.heartbeat", "room", normalizeRoom(r), "error", err)
			continue
		}
		if !aud.bound {
			unbound = append(unbound, r)
			continue
		}
		s.broadcastRoomEventTo(pc.TenantID, "war_room.heartbeat", map[string]any{
			"node_id": nodeID,
			"status":  status,
			"rooms":   []string{r},
		}, aud)
	}
	if len(unbound) > 0 {
		s.sse.Broadcast(pc.TenantID, "war_room.heartbeat", map[string]any{
			"node_id": nodeID,
			"status":  status,
			"rooms":   unbound,
		})
	}
}

// broadcastRoomEventTo delivers a room event to a pre-resolved audience. DeleteRoom resolves the
// audience before it deletes the room's binding rows and calls this afterwards.
func (s *Server) broadcastRoomEventTo(tenantID uuid.UUID, eventType string, payload any, aud roomAudience) {
	if s == nil || s.sse == nil || tenantID == uuid.Nil {
		return
	}
	if !aud.bound {
		s.sse.Broadcast(tenantID, eventType, payload)
		return
	}
	// A bound room with no resolvable recipients stays empty: BroadcastScoped with a non-nil
	// empty map reaches no scoped subscriber (fail closed).
	s.sse.BroadcastScoped(tenantID, eventType, payload, aud.recipients)
}

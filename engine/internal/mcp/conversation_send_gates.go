package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// conversationPostGate carries the conversation state needed to decide whether a message may
// be posted into a conversation, mirroring the REST send gates (archived group, readonly
// member, muted member, group muted-all, slow mode). It is separated from the SQL lookup so
// the decision is unit-testable.
type conversationPostGate struct {
	Kind            string
	Archived        bool
	MutedAll        bool
	MutedAllUntil   *time.Time
	SlowModeSeconds int
	// HasMembership is false when neither the acting agent handle nor the calling human has
	// an active membership row; such posts are not gated (legacy room behaviour).
	HasMembership bool
	Role          string
	Muted         bool
	MutedUntil    *time.Time
	// FromAgent is the effective sender handle of the post; slow mode applies to human posts
	// (from_agent "human"/empty) only, like REST.
	FromAgent string
	// ElapsedSeconds is the time since the caller's last human post in this conversation and is
	// only consulted when the slow-mode wait applies.
	ElapsedSeconds float64
}

// evaluateConversationPostGate returns the REST-equivalent 403/429 error for a post into a
// conversation, or nil when the post is allowed. The order and messages mirror the REST send
// handler: archived group, readonly member, muted member, group muted by an admin, slow mode.
func evaluateConversationPostGate(g conversationPostGate, now time.Time) error {
	if g.Kind == "group" && g.Archived {
		return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "group is archived", nil)
	}
	if !g.HasMembership {
		return nil
	}
	role := strings.ToLower(strings.TrimSpace(g.Role))
	if role == "" {
		role = "member"
	}
	if role == "readonly" {
		return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "readonly members cannot send messages", nil)
	}
	if g.Muted && (g.MutedUntil == nil || g.MutedUntil.After(now)) {
		return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "you are muted in this conversation", nil)
	}
	if g.Kind == "group" && role != "owner" && role != "admin" && g.MutedAll && (g.MutedAllUntil == nil || g.MutedAllUntil.After(now)) {
		return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "group is muted by an admin", nil)
	}
	from := strings.ToLower(strings.TrimSpace(g.FromAgent))
	if g.Kind == "group" && role != "owner" && role != "admin" && g.SlowModeSeconds > 0 && (from == "" || from == "human") {
		if g.ElapsedSeconds < float64(g.SlowModeSeconds) {
			wait := int(float64(g.SlowModeSeconds) - g.ElapsedSeconds)
			if wait < 1 {
				wait = 1
			}
			return domain.NewError(http.StatusTooManyRequests, domain.ErrRateLimited, fmt.Sprintf("slow mode: wait %ds", wait), nil)
		}
	}
	return nil
}

// enforceConversationPostGatesTx loads the conversation gate state inside the posting
// transaction (honouring the idempotent-replay short circuit that runs before it) and applies
// evaluateConversationPostGate. The acting member is the agent membership matching from_agent
// when present, otherwise the calling human's own membership.
func enforceConversationPostGatesTx(ctx context.Context, tx pgx.Tx, pc *domain.PrincipalContext, convID uuid.UUID, fromAgent string) error {
	var g conversationPostGate
	var mutedAllUntil *time.Time
	if err := tx.QueryRow(ctx, `
		SELECT c.kind,
		       COALESCE((c.metadata->>'archived')::boolean, FALSE),
		       COALESCE((c.metadata->>'muted_all')::boolean, FALSE),
		       NULLIF(c.metadata->>'muted_all_until', '')::timestamptz,
		       COALESCE((c.metadata->>'slow_mode_seconds')::int, 0)
		FROM agent_conversations c
		WHERE c.tenant_id = $1 AND c.id = $2
	`, pc.TenantID, convID).Scan(&g.Kind, &g.Archived, &g.MutedAll, &mutedAllUntil, &g.SlowModeSeconds); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
		}
		return err
	}
	g.MutedAllUntil = mutedAllUntil
	g.FromAgent = fromAgent
	agent := conversationCallerAgentHandle(fromAgent)
	humanID := strings.ToLower(pc.EffectiveUserID().String())
	rows, err := tx.Query(ctx, `
		SELECT member_type, COALESCE(NULLIF(role, ''), 'member'), muted, muted_until
		FROM agent_conversation_members
		WHERE tenant_id = $1 AND conversation_id = $2 AND left_at IS NULL
		  AND ((member_type = 'human' AND LOWER(member_id) = $3)
		    OR (member_type = 'agent' AND $4 <> '' AND LOWER(member_id) = $4))
	`, pc.TenantID, convID, humanID, agent)
	if err != nil {
		return err
	}
	defer rows.Close()
	var (
		humanRole  string
		humanHas   bool
		humanMuted bool
		humanUntil *time.Time
		agentRole  string
		agentHas   bool
		agentMuted bool
		agentUntil *time.Time
	)
	for rows.Next() {
		var mt, role string
		var muted bool
		var until *time.Time
		if err := rows.Scan(&mt, &role, &muted, &until); err != nil {
			return err
		}
		if mt == "agent" {
			agentHas, agentRole, agentMuted, agentUntil = true, role, muted, until
		} else {
			humanHas, humanRole, humanMuted, humanUntil = true, role, muted, until
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	switch {
	case agentHas:
		g.HasMembership, g.Role, g.Muted, g.MutedUntil = true, agentRole, agentMuted, agentUntil
	case humanHas:
		g.HasMembership, g.Role, g.Muted, g.MutedUntil = true, humanRole, humanMuted, humanUntil
	}
	if g.HasMembership && g.Kind == "group" && g.SlowModeSeconds > 0 {
		role := strings.ToLower(strings.TrimSpace(g.Role))
		from := strings.ToLower(strings.TrimSpace(fromAgent))
		if role != "owner" && role != "admin" && (from == "" || from == "human") {
			var elapsed float64
			if qerr := tx.QueryRow(ctx, `
				SELECT COALESCE(EXTRACT(EPOCH FROM (NOW() - MAX(created_at))), 1000000)::float8
				FROM agent_room_messages
				WHERE tenant_id = $1 AND conversation_id = $2 AND from_agent = 'human' AND actor_id = $3
				  AND COALESCE((metadata->>'retracted')::boolean, FALSE) = FALSE
			`, pc.TenantID, convID, pc.ActorID).Scan(&elapsed); qerr != nil {
				return qerr
			}
			g.ElapsedSeconds = elapsed
		}
	}
	return evaluateConversationPostGate(g, time.Now())
}

// EnforceConversationPostGatesTx exposes the shared conversation post gates to HTTP adapters
// (such as the A2A JSON-RPC endpoint) that write conversation-bound room messages outside the
// mcp package while keeping one gate implementation for REST, MCP, ACP and workflow writes.
func EnforceConversationPostGatesTx(ctx context.Context, tx pgx.Tx, pc *domain.PrincipalContext, convID uuid.UUID, fromAgent string) error {
	return enforceConversationPostGatesTx(ctx, tx, pc, convID, fromAgent)
}

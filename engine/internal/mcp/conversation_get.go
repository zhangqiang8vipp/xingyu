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

// conversationManageGetSQL reads the full metadata/settings view of a conversation (the MCP
// counterpart of REST GET /api/v1/conversations/{id}). Membership is checked separately by
// loadConversationManageTarget so non-members get "conversation not found".
const conversationManageGetSQL = `
	SELECT c.kind, COALESCE(NULLIF(c.room, ''), c.id::text), c.title,
	       COALESCE(c.project_id::text, ''), c.created_at, c.updated_at,
	       COALESCE((c.metadata->>'archived')::boolean, FALSE),
	       COALESCE(c.metadata->>'announcement', ''),
	       COALESCE(c.metadata->>'description', ''),
	       COALESCE(c.metadata->>'avatar_url', ''),
	       COALESCE(c.metadata->>'model', ''),
	       COALESCE((c.metadata->>'auto_digest')::boolean, FALSE),
	       COALESCE((c.metadata->>'muted_all')::boolean, FALSE),
	       COALESCE(c.metadata->>'muted_all_until', ''),
	       COALESCE((c.metadata->>'slow_mode_seconds')::int, 0),
	       COALESCE(c.metadata->>'pinned_message_id', ''),
	       COALESCE(c.metadata->>'pinned_by', ''),
	       COALESCE(c.metadata->>'pinned_at', '')
	FROM agent_conversations c
	WHERE c.tenant_id = $1 AND c.id = $2 AND c.deleted_at IS NULL
`

// conversationManageGetMembersSQL lists active members with their governance state and per-member
// preferences, plus the human principal display name when available.
const conversationManageGetMembersSQL = `
	SELECT m.member_type, m.member_id, COALESCE(NULLIF(m.role, ''), 'member'),
	       COALESCE(m.muted, FALSE), m.muted_until, COALESCE(m.notify_muted, FALSE), COALESCE(m.pinned, FALSE),
	       m.pinned_at, m.joined_at,
	       COALESCE(p.display_name, '')
	FROM agent_conversation_members m
	LEFT JOIN principals p ON m.member_type = 'human' AND p.id::text = LOWER(m.member_id)
	WHERE m.tenant_id = $1 AND m.conversation_id = $2 AND m.left_at IS NULL
	ORDER BY m.joined_at, m.member_id
`

// conversationManageGetCallerSQL returns the caller's own active membership rows: the human
// principal row (when present) and the acting agent row (when from_agent is set).
const conversationManageGetCallerSQL = `
	SELECT member_type, COALESCE(NULLIF(role, ''), 'member'),
	       COALESCE(muted, FALSE), muted_until, COALESCE(notify_muted, FALSE), COALESCE(pinned, FALSE), pinned_at
	FROM agent_conversation_members
	WHERE tenant_id = $1 AND conversation_id = $2 AND left_at IS NULL
	  AND ((member_type = 'human' AND LOWER(member_id) = LOWER($3))
	    OR (member_type = 'agent' AND $4 <> '' AND LOWER(member_id) = LOWER($4)))
	ORDER BY member_type
`

// conversationManageUnreadSQL counts unread messages for one reader cursor; for an agent reader
// ($5 <> ”) only messages addressed to that agent or broadcasts count, matching
// conversation_list and conversation_read.
const conversationManageUnreadSQL = `
	SELECT COUNT(*)
	FROM agent_room_messages msg
	LEFT JOIN agent_room_read_state rs
	  ON rs.tenant_id = msg.tenant_id AND rs.room = $3 AND rs.reader = $4
	WHERE msg.tenant_id = $1 AND msg.conversation_id = $2
	  AND COALESCE((msg.metadata->>'compacted')::boolean, FALSE) = FALSE
	  AND COALESCE((msg.metadata->>'retracted')::boolean, FALSE) = FALSE
	  AND ($5 = '' OR LOWER(msg.to_agent) = LOWER($5) OR msg.to_agent = '' OR EXISTS (SELECT 1 FROM unnest(msg.to_agents) ta WHERE LOWER(ta) = LOWER($5)))
	  AND (rs.last_read_at IS NULL OR (msg.created_at, msg.id) > (rs.last_read_at, rs.last_read_id))
`

// validateConversationManageSelector mirrors resolveManageTargetID's selector rules without a DB
// round trip, so action=get rejects a missing or malformed selector before the pool check.
func validateConversationManageSelector(rawConvID, room string) error {
	if idStr := strings.TrimSpace(rawConvID); idStr != "" {
		if _, err := uuid.Parse(idStr); err != nil {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "conversation_id must be a uuid", nil)
		}
		return nil
	}
	if strings.TrimSpace(room) == "" {
		return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "conversation_id or room is required", nil)
	}
	return nil
}

// conversationManageGet implements action=get: it returns the conversation metadata/settings,
// active members with roles and preferences, the caller's own role/preferences and unread count
// for any active member (human principal, or the acting agent via from_agent). Non-members get
// 404 conversation not found, matching REST GET /api/v1/conversations/{id}.
func (s *Server) conversationManageGet(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent string) (any, error) {
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		target, lerr := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if lerr != nil {
			return lerr
		}
		var (
			projectID, title, kind, roomKey                        string
			announcement, description, avatarURL, model            string
			mutedAllUntil, pinnedMessageID, pinnedBy, pinnedAtText string
			createdAt, updatedAt                                   time.Time
			archived, autoDigest, mutedAll                         bool
			slowMode                                               int
		)
		err := tx.QueryRow(ctx, conversationManageGetSQL, pc.TenantID, convID).Scan(
			&kind, &roomKey, &title, &projectID, &createdAt, &updatedAt,
			&archived, &announcement, &description, &avatarURL, &model,
			&autoDigest, &mutedAll, &mutedAllUntil, &slowMode,
			&pinnedMessageID, &pinnedBy, &pinnedAtText,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
		}
		if err != nil {
			return err
		}
		// Active members.
		rows, err := tx.Query(ctx, conversationManageGetMembersSQL, pc.TenantID, convID)
		if err != nil {
			return err
		}
		members := make([]map[string]any, 0)
		for rows.Next() {
			var (
				memberType, memberID, role, displayName string
				muted, notifyMuted, pinned              bool
				mutedUntil, pinnedAt                    *time.Time
				joinedAt                                time.Time
			)
			if err := rows.Scan(&memberType, &memberID, &role, &muted, &mutedUntil, &notifyMuted, &pinned, &pinnedAt, &joinedAt, &displayName); err != nil {
				rows.Close()
				return err
			}
			m := map[string]any{
				"member_type":  memberType,
				"member_id":    memberID,
				"role":         role,
				"muted":        muted,
				"notify_muted": notifyMuted,
				"pinned":       pinned,
				"joined_at":    joinedAt.UTC().Format(time.RFC3339),
			}
			if displayName != "" {
				m["display_name"] = displayName
			}
			if mutedUntil != nil {
				m["muted_until"] = mutedUntil.UTC().Format(time.RFC3339)
			}
			if pinnedAt != nil {
				m["pinned_at"] = pinnedAt.UTC().Format(time.RFC3339)
			}
			members = append(members, m)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		// Caller membership rows (human and optionally agent).
		crows, err := tx.Query(ctx, conversationManageGetCallerSQL, pc.TenantID, convID, pc.EffectiveUserID().String(), agent)
		if err != nil {
			return err
		}
		humanRole, agentRole := "", ""
		humanPinned, humanNotifyMuted := false, false
		var humanMutedUntil, humanPinnedAt *time.Time
		for crows.Next() {
			var (
				memberType, role        string
				muted, notifyMuted, pin bool
				mutedUntil, pinnedAt    *time.Time
			)
			if err := crows.Scan(&memberType, &role, &muted, &mutedUntil, &notifyMuted, &pin, &pinnedAt); err != nil {
				crows.Close()
				return err
			}
			if memberType == "human" {
				humanRole, humanMutedUntil, humanNotifyMuted, humanPinned, humanPinnedAt = role, mutedUntil, notifyMuted, pin, pinnedAt
			} else if memberType == "agent" {
				agentRole = role
			}
		}
		if err := crows.Err(); err != nil {
			crows.Close()
			return err
		}
		crows.Close()

		// Unread count for the effective reader (agent reader when from_agent is set).
		reader := "user:" + pc.EffectiveUserID().String()
		unreadAgent := ""
		if agent != "" {
			reader = "agent:" + agent
			unreadAgent = agent
		}
		var unread int
		if err := tx.QueryRow(ctx, conversationManageUnreadSQL, pc.TenantID, convID, roomKey, reader, unreadAgent).Scan(&unread); err != nil {
			return err
		}

		out = map[string]any{
			"conversation_id":   convID.String(),
			"room":              target.Room,
			"title":             title,
			"kind":              kind,
			"project_id":        projectID,
			"created_at":        createdAt.UTC().Format(time.RFC3339),
			"updated_at":        updatedAt.UTC().Format(time.RFC3339),
			"archived":          archived,
			"auto_digest":       autoDigest,
			"muted_all":         mutedAll,
			"slow_mode_seconds": slowMode,
			"my_role":           target.Role,
			"human_role":        humanRole,
			"pinned":            humanPinned,
			"notify_muted":      humanNotifyMuted,
			"unread":            unread,
			"reader":            reader,
			"members":           members,
			"member_count":      len(members),
			"via":               "mcp",
		}
		if description != "" {
			out["description"] = description
		}
		if announcement != "" {
			out["announcement"] = announcement
		}
		if avatarURL != "" {
			out["avatar_url"] = avatarURL
		}
		if model != "" {
			out["model"] = model
		}
		if mutedAllUntil != "" {
			out["muted_all_until"] = mutedAllUntil
		}
		if humanMutedUntil != nil {
			out["muted_until"] = humanMutedUntil.UTC().Format(time.RFC3339)
		}
		if humanPinnedAt != nil {
			out["conversation_pinned_at"] = humanPinnedAt.UTC().Format(time.RFC3339)
		}
		if pinnedMessageID != "" {
			out["pinned_message_id"] = pinnedMessageID
		}
		if pinnedBy != "" {
			out["pinned_by"] = pinnedBy
		}
		if pinnedAtText != "" {
			out["pinned_at"] = pinnedAtText
		}
		if agent != "" {
			out["from_agent"] = agent
			out["agent_role"] = agentRole
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

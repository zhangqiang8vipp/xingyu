package mcp

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// parseConversationMessageTarget validates a message_id argument for the message-level
// conversation_manage actions (edit_message / retract_message) before any database access.
func parseConversationMessageTarget(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil || id == uuid.Nil {
		return uuid.Nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "message_id must be a uuid", nil)
	}
	return id, nil
}

// normalizeMCPMessageEditBody trims and validates a replacement message body, mirroring the REST
// edit/send limits: non-empty after trimming, at most 64000 bytes.
func normalizeMCPMessageEditBody(raw string) (string, error) {
	body := strings.TrimSpace(raw)
	if body == "" {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "body is required", nil)
	}
	if len(body) > 64000 {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "body too long", nil)
	}
	return body, nil
}

// normalizeMCPRetractReason trims an optional retract reason and enforces the REST limit
// (<=200 runes).
func normalizeMCPRetractReason(raw string) (string, error) {
	reason := strings.TrimSpace(raw)
	if utf8.RuneCountInString(reason) > 200 {
		return "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "reason too long", nil)
	}
	return reason, nil
}

// conversationManageEditMessage is the MCP counterpart of REST PATCH
// /api/v1/conversations/{id}/messages/{messageID}. Only the agent that sent the message (the
// calling agent handle passed as from_agent, matching a non-human from_agent value) may edit
// it; human messages stay editable only through REST by their human sender. Edits keep
// created_at, client_msg_id, mentions and routing untouched (no mention re-notify, no webhook),
// stamp metadata.edited_at/edit_count, write a message.edited audit row and broadcast SSE
// conversation.message with edited=true. Re-sending the stored body is a no-op (edited=false).
func (s *Server) conversationManageEditMessage(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent, rawMessageID, rawBody string) (any, error) {
	msgID, err := parseConversationMessageTarget(rawMessageID)
	if err != nil {
		return nil, err
	}
	body, err := normalizeMCPMessageEditBody(rawBody)
	if err != nil {
		return nil, err
	}
	if agent == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "from_agent is required for edit_message", nil)
	}
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	edited := false
	var editedAt string
	var editCount int
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		t, lerr := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if lerr != nil {
			return lerr
		}
		if t.Kind == "group" && t.Archived {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "group is archived", nil)
		}
		if t.Role == "readonly" {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "readonly members cannot edit messages", nil)
		}
		var fromAgent, currentBody string
		var retracted bool
		var curCount int
		lerr = tx.QueryRow(ctx, `
			SELECT from_agent, COALESCE((metadata->>'retracted')::boolean, FALSE), body,
			       COALESCE((metadata->>'edit_count')::int, 0)
			FROM agent_room_messages
			WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3
			FOR UPDATE
		`, pc.TenantID, convID, msgID).Scan(&fromAgent, &retracted, &currentBody, &curCount)
		if errors.Is(lerr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "message not found", nil)
		}
		if lerr != nil {
			return lerr
		}
		self := fromAgent != "human" && strings.EqualFold(strings.TrimSpace(fromAgent), agent)
		if !self {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the sender can edit this message", nil)
		}
		if retracted {
			return domain.NewError(http.StatusConflict, domain.ErrConflict, "retracted message cannot be edited", nil)
		}
		editCount = curCount
		if currentBody != body {
			editedAt = time.Now().UTC().Format(time.RFC3339)
			if _, uerr := tx.Exec(ctx, `
				UPDATE agent_room_messages
				SET body = $4,
				    metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(
				        'edited', true,
				        'edited_at', $5::text,
				        'edit_count', $6::int
				    ),
				    updated_at = NOW()
				WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3
			`, pc.TenantID, convID, msgID, body, editedAt, curCount+1); uerr != nil {
				return uerr
			}
			editCount = curCount + 1
			edited = true
			recordMCPConversationEvent(ctx, tx, pc, convID, "message.edited", "message", msgID.String(), map[string]any{
				"edit_count": editCount,
				"via":        "mcp",
			})
		} else {
			_ = tx.QueryRow(ctx, `
				SELECT COALESCE(metadata->>'edited_at', '') FROM agent_room_messages WHERE tenant_id = $1 AND id = $2
			`, pc.TenantID, msgID).Scan(&editedAt)
		}
		out = map[string]any{
			"conversation_id": convID.String(),
			"message_id":      msgID.String(),
			"body":            body,
			"edited":          edited,
			"edit_count":      editCount,
			"via":             "mcp",
		}
		if editedAt != "" {
			out["edited_at"] = editedAt
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if edited {
		s.broadcastConversationEvent(ctx, pc, convID, "conversation.message", map[string]any{
			"conversation_id": convID.String(),
			"message_id":      msgID.String(),
			"edited":          true,
			"edit_count":      editCount,
			"edited_at":       editedAt,
		})
	}
	return out, nil
}

// conversationManageRetractMessage is the MCP counterpart of REST
// DELETE /api/v1/conversations/{id}/messages/{messageID}. The sender (calling human for human
// messages, or the calling agent handle passed as from_agent for agent messages) or a group
// owner/admin may retract a message; gated by conv_delete. The row is kept as a tombstone with
// metadata.retracted/retracted_at/retract_reason (plus retracted_by / retracted_by_agent),
// writes a message.retracted audit row and broadcasts SSE conversation.message with
// retracted=true. Retracting an already retracted message is idempotent (200).
func (s *Server) conversationManageRetractMessage(ctx context.Context, pc *domain.PrincipalContext, rawConvID, room, agent, rawMessageID, rawReason string) (any, error) {
	msgID, err := parseConversationMessageTarget(rawMessageID)
	if err != nil {
		return nil, err
	}
	reason, err := normalizeMCPRetractReason(rawReason)
	if err != nil {
		return nil, err
	}
	convID, err := s.resolveManageTargetID(ctx, pc, rawConvID, room)
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"ok":              true,
		"conversation_id": convID.String(),
		"message_id":      msgID.String(),
		"retracted":       true,
		"via":             "mcp",
	}
	if reason != "" {
		out["reason"] = reason
	}
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		t, lerr := loadConversationManageTarget(ctx, tx, pc.TenantID, convID, pc.EffectiveUserID(), agent)
		if lerr != nil {
			return lerr
		}
		var fromAgent string
		var actorID *uuid.UUID
		var retracted bool
		lerr = tx.QueryRow(ctx, `
			SELECT from_agent, actor_id, COALESCE((metadata->>'retracted')::boolean, FALSE)
			FROM agent_room_messages
			WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3
			FOR UPDATE
		`, pc.TenantID, convID, msgID).Scan(&fromAgent, &actorID, &retracted)
		if errors.Is(lerr, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "message not found", nil)
		}
		if lerr != nil {
			return lerr
		}
		userID := pc.EffectiveUserID()
		humanSelf := fromAgent == "human" && actorID != nil && *actorID == userID
		agentSelf := agent != "" && fromAgent != "human" && strings.EqualFold(strings.TrimSpace(fromAgent), agent)
		owner := t.Kind == "group" && conversationRoleRank(t.Role) >= conversationRoleRank("admin")
		if !humanSelf && !agentSelf && !owner {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the sender, group owner, or admin can retract this message", nil)
		}
		if retracted {
			out["already_retracted"] = true
			return nil
		}
		byAgent := ""
		if agentSelf && agent != "" {
			byAgent = agent
		}
		if _, uerr := tx.Exec(ctx, `
			UPDATE agent_room_messages
			SET metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(
			        'retracted', true,
			        'retracted_by', $4::text,
			        'retracted_at', to_char(NOW() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
			        'retract_reason', $5::text
			    ) || CASE WHEN $6::text = '' THEN '{}'::jsonb ELSE jsonb_build_object('retracted_by_agent', $6::text) END,
			    client_msg_id = NULL,
			    updated_at = NOW()
			WHERE tenant_id = $1 AND conversation_id = $2 AND id = $3
		`, pc.TenantID, convID, msgID, userID.String(), reason, byAgent); uerr != nil {
			return uerr
		}
		detail := map[string]any{"via": "mcp"}
		if reason != "" {
			detail["reason"] = reason
		}
		if byAgent != "" {
			detail["agent"] = byAgent
		}
		recordMCPConversationEvent(ctx, tx, pc, convID, "message.retracted", "message", msgID.String(), detail)
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.broadcastConversationEvent(ctx, pc, convID, "conversation.message", map[string]any{
		"conversation_id": convID.String(),
		"message_id":      msgID.String(),
		"retracted":       true,
	})
	return out, nil
}

package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// ACP (Agent Client Protocol) bridge over HTTP JSON-RPC 2.0.
//
// ACP clients (editors/IDEs) speak JSON-RPC methods such as initialize, session/new,
// session/load, session/prompt and session/cancel. XINGYU maps an ACP session directly onto
// a conversation: sessionId IS the conversation_id. Prompts become normal dispatch task cards
// (from_agent='acp', status='open', metadata.acp=true) so existing workers claim them through
// conversation_task / REST / the background lease sweeper with zero extra plumbing.

const (
	acpProtocolVersion = 1
	acpMaxPromptBytes  = 64000
	acpJSONRPCParse    = -32700
	acpJSONRPCInvalid  = -32600
	acpJSONRPCMethod   = -32601
	acpJSONRPCParams   = -32602
	acpJSONRPCInternal = -32000
)

type acpRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type acpMeta struct {
	ConversationID string `json:"conversation_id"`
	Room           string `json:"room"`
	Agent          string `json:"agent"`
	Priority       *int   `json:"priority"`
	DueAt          string `json:"due_at"`
}

type acpSessionParams struct {
	ConversationID string  `json:"conversation_id"`
	Room           string  `json:"room"`
	SessionID      string  `json:"sessionId"`
	Meta           acpMeta `json:"_meta"`
}

type acpPromptBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type acpPromptParams struct {
	SessionID string           `json:"sessionId"`
	Prompt    []acpPromptBlock `json:"prompt"`
	Meta      acpMeta          `json:"_meta"`
}

func acpRPCError(id json.RawMessage, code int, message string) map[string]any {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}}
}

func acpRPCResult(id json.RawMessage, result any) map[string]any {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return map[string]any{"jsonrpc": "2.0", "id": id, "result": result}
}

func acpDomainErrorText(err error) string {
	var de *domain.AppError
	if errors.As(err, &de) && de.Message != "" {
		return de.Message
	}
	return err.Error()
}

// acpPromptText joins ACP prompt content blocks into the task card body. Only text blocks are
// supported because initialize advertises image/audio/embeddedContext as false.
func acpPromptText(blocks []acpPromptBlock) (string, *rpcFault) {
	if len(blocks) == 0 {
		return "", &rpcFault{code: acpJSONRPCParams, message: "prompt must contain at least one text block"}
	}
	parts := make([]string, 0, len(blocks))
	for i, b := range blocks {
		if strings.ToLower(strings.TrimSpace(b.Type)) != "text" {
			return "", &rpcFault{code: acpJSONRPCParams, message: fmt.Sprintf("prompt[%d].type must be text (image/audio/embeddedContext are not supported)", i)}
		}
		parts = append(parts, b.Text)
	}
	text := strings.TrimSpace(strings.Join(parts, "\n"))
	if text == "" {
		return "", &rpcFault{code: acpJSONRPCParams, message: "prompt text is empty"}
	}
	if len(text) > acpMaxPromptBytes {
		return "", &rpcFault{code: acpJSONRPCParams, message: fmt.Sprintf("prompt text exceeds %d bytes", acpMaxPromptBytes)}
	}
	return text, nil
}

type rpcFault struct {
	code    int
	message string
}

func acpNormalizeAgent(raw string) (string, *rpcFault) {
	handle := strings.TrimSpace(raw)
	if handle == "" {
		handle = "acp"
	}
	parsed, err := parseMCPAgentHandle("agent", handle)
	if err != nil {
		return "", &rpcFault{code: acpJSONRPCParams, message: "agent must be an agent handle (optional leading @, <=64 bytes, no whitespace)"}
	}
	return parsed, nil
}

func acpSessionParamsFrom(raw json.RawMessage) (acpSessionParams, *rpcFault) {
	var p acpSessionParams
	if len(raw) == 0 || string(raw) == "null" {
		return p, nil
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, &rpcFault{code: acpJSONRPCParams, message: "invalid params"}
	}
	return p, nil
}

// HandleACPRPC handles one JSON-RPC 2.0 ACP request over HTTP. It returns the HTTP status and
// the response object (nil payload means 202 Accepted with an empty body, used for JSON-RPC
// notifications such as session/cancel without an id).
func (s *Server) HandleACPRPC(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (int, any) {
	if s == nil {
		return http.StatusOK, acpRPCError(nil, acpJSONRPCInternal, "db unavailable")
	}
	if !s.featureEnabled(ctx, pc, "conv_tasks") {
		return http.StatusOK, acpRPCError(nil, acpJSONRPCInternal, "feature disabled: conv_tasks")
	}
	var req acpRPCRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return http.StatusOK, acpRPCError(nil, acpJSONRPCParse, "parse error: invalid JSON")
	}
	notification := len(req.ID) == 0
	if strings.TrimSpace(req.JSONRPC) != "2.0" || strings.TrimSpace(req.Method) == "" {
		return http.StatusOK, acpRPCError(req.ID, acpJSONRPCInvalid, "invalid request: jsonrpc must be 2.0 and method is required")
	}
	if notification && req.Method != "session/cancel" {
		return http.StatusOK, acpRPCError(req.ID, acpJSONRPCInvalid, "invalid request: notifications are only supported for session/cancel")
	}
	switch req.Method {
	case "initialize", "ping":
	case "session/new", "session/load", "session/prompt", "session/cancel", "xingyu/tasks/list":
		if s.appPool == nil {
			return http.StatusOK, acpRPCError(req.ID, acpJSONRPCInternal, "db unavailable")
		}
	default:
		return http.StatusOK, acpRPCError(req.ID, acpJSONRPCMethod, "method not found: "+req.Method)
	}
	switch req.Method {
	case "ping":
		return http.StatusOK, acpRPCResult(req.ID, map[string]any{})
	case "initialize":
		return http.StatusOK, acpRPCResult(req.ID, map[string]any{
			"protocolVersion": acpProtocolVersion,
			"agentCapabilities": map[string]any{
				"loadSession":        false,
				"promptCapabilities": map[string]any{"image": false, "audio": false, "embeddedContext": false},
			},
			"authMethods": []any{},
			"_meta":       map[string]any{"name": "xingyu-acp-bridge", "conversationBacked": true},
		})
	case "session/new", "session/load":
		result, fault := s.acpSessionOpen(ctx, pc, req.Params)
		if fault != nil {
			return http.StatusOK, acpRPCError(req.ID, fault.code, fault.message)
		}
		return http.StatusOK, acpRPCResult(req.ID, result)
	case "session/prompt":
		result, fault := s.acpSessionPrompt(ctx, pc, req.Params)
		if fault != nil {
			return http.StatusOK, acpRPCError(req.ID, fault.code, fault.message)
		}
		return http.StatusOK, acpRPCResult(req.ID, result)
	case "session/cancel":
		canceled, fault := s.acpSessionCancel(ctx, pc, req.Params)
		if fault != nil {
			return http.StatusOK, acpRPCError(req.ID, fault.code, fault.message)
		}
		if notification {
			return http.StatusAccepted, nil
		}
		return http.StatusOK, acpRPCResult(req.ID, map[string]any{"canceled": canceled})
	case "xingyu/tasks/list":
		tasks, fault := s.acpTasksList(ctx, pc, req.Params)
		if fault != nil {
			return http.StatusOK, acpRPCError(req.ID, fault.code, fault.message)
		}
		return http.StatusOK, acpRPCResult(req.ID, map[string]any{"tasks": tasks})
	default:
		return http.StatusOK, acpRPCError(req.ID, acpJSONRPCMethod, "method not found: "+req.Method)
	}
}

func (s *Server) acpSessionOpen(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (map[string]any, *rpcFault) {
	p, fault := acpSessionParamsFrom(raw)
	if fault != nil {
		return nil, fault
	}
	convID := strings.TrimSpace(firstNonEmpty(p.ConversationID, p.Meta.ConversationID, p.SessionID))
	room := strings.TrimSpace(firstNonEmpty(p.Room, p.Meta.Room))
	if convID == "" && room == "" {
		return nil, &rpcFault{code: acpJSONRPCParams, message: "conversation_id or room is required (params or _meta)"}
	}
	agent, fault := acpNormalizeAgent(p.Meta.Agent)
	if fault != nil {
		return nil, fault
	}
	var cid uuid.UUID
	var roomKey string
	err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var err error
		cid, roomKey, err = resolveWorkflowRunConversationTx(ctx, tx, pc, convID, room)
		return err
	})
	if err != nil {
		return nil, &rpcFault{code: acpJSONRPCInternal, message: acpDomainErrorText(err)}
	}
	if roomKey == "" {
		roomKey = cid.String()
	}
	return map[string]any{
		"sessionId": cid.String(),
		"_meta":     map[string]any{"conversation_id": cid.String(), "room": roomKey, "agent": agent},
	}, nil
}

func (s *Server) acpSessionPrompt(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (map[string]any, *rpcFault) {
	var p acpPromptParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, &rpcFault{code: acpJSONRPCParams, message: "invalid params"}
	}
	sid := strings.TrimSpace(p.SessionID)
	cid, err := uuid.Parse(sid)
	if err != nil || cid == uuid.Nil {
		return nil, &rpcFault{code: acpJSONRPCParams, message: "sessionId must be a conversation uuid"}
	}
	body, fault := acpPromptText(p.Prompt)
	if fault != nil {
		return nil, fault
	}
	agent, fault := acpNormalizeAgent(p.Meta.Agent)
	if fault != nil {
		return nil, fault
	}
	priority, hasPriority, perr := NormalizeTaskPriority(p.Meta.Priority)
	if perr != nil {
		return nil, &rpcFault{code: acpJSONRPCParams, message: acpDomainErrorText(perr)}
	}
	dueAt, derr := NormalizeTaskDueAt(p.Meta.DueAt)
	if derr != nil {
		return nil, &rpcFault{code: acpJSONRPCParams, message: acpDomainErrorText(derr)}
	}
	var msgID uuid.UUID
	var room string
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		resolved, roomKey, rerr := resolveWorkflowRunConversationTx(ctx, tx, pc, sid, "")
		if rerr != nil {
			return rerr
		}
		room = roomKey
		// ACP prompts materialize task cards in the conversation, so they must honor the same
		// post gates as REST conversation sends and room_post: archived groups, readonly members,
		// muted members and admin muted-all. Without this, a readonly or muted member could keep
		// injecting dispatch tasks through POST /api/v1/acp after losing send permission.
		if gerr := enforceConversationPostGatesTx(ctx, tx, pc, resolved, "acp"); gerr != nil {
			return gerr
		}
		meta := map[string]any{
			"acp":            true,
			"acp_session_id": sid,
			"source":         "acp",
			"agent":          agent,
		}
		if hasPriority {
			meta["priority"] = priority
		}
		if dueAt != "" {
			meta["due_at"] = dueAt
		}
		metaJSON, _ := json.Marshal(meta)
		if ierr := tx.QueryRow(ctx, `
			INSERT INTO agent_room_messages
			  (tenant_id, conversation_id, room, from_agent, to_agent, kind, status, body, metadata, actor_id)
			VALUES ($1, $2, $3, 'acp', $4, 'dispatch', 'open', $5, $6::jsonb, $7)
			RETURNING id`, pc.TenantID, resolved, room, agent, body, string(metaJSON), pc.EffectiveUserID()).Scan(&msgID); ierr != nil {
			return ierr
		}
		_, uerr := tx.Exec(ctx, `UPDATE agent_conversations SET updated_at = NOW() WHERE id = $1 AND tenant_id = $2`, resolved, pc.TenantID)
		return uerr
	})
	if err != nil {
		return nil, &rpcFault{code: acpJSONRPCInternal, message: acpDomainErrorText(err)}
	}
	s.broadcastConversationEvent(ctx, pc, cid, "conversation.task", map[string]any{
		"conversation_id": cid.String(), "room": room, "message_id": msgID.String(),
		"kind": "dispatch", "status": "open", "action": "acp_prompt", "at": time.Now().UTC().Format(time.RFC3339),
	})
	s.notifyRoomWaiters(room)
	return map[string]any{
		"stopReason": "end_turn",
		"_meta": map[string]any{
			"task_id": msgID.String(), "message_id": msgID.String(),
			"conversation_id": cid.String(), "room": room, "agent": agent, "status": "open",
		},
	}, nil
}

func (s *Server) acpSessionCancel(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (int, *rpcFault) {
	p, fault := acpSessionParamsFrom(raw)
	if fault != nil {
		return 0, fault
	}
	sid := strings.TrimSpace(p.SessionID)
	cid, err := uuid.Parse(sid)
	if err != nil || cid == uuid.Nil {
		return 0, &rpcFault{code: acpJSONRPCParams, message: "sessionId must be a conversation uuid"}
	}
	var canceled int
	var resolvedConv uuid.UUID
	var cancelRoom string
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		resolved, roomKey, rerr := resolveWorkflowRunConversationTx(ctx, tx, pc, sid, "")
		if rerr != nil {
			return rerr
		}
		resolvedConv = resolved
		cancelRoom = roomKey
		qerr := tx.QueryRow(ctx, `
			WITH targets AS (
				SELECT id FROM agent_room_messages
				WHERE tenant_id = $1 AND conversation_id = $2
				  AND kind IN ('dispatch', 'handoff', 'question')
				  AND status IN ('open', 'blocked', 'claimed')
				  AND metadata->>'acp' = 'true'
				  AND COALESCE(metadata->>'acp_session_id', '') = $3
				FOR UPDATE
			), released AS (
				UPDATE agent_task_dispatches
				SET status = 'released', outcome = 'canceled', finished_at = NOW()
				WHERE tenant_id = $1 AND status = 'active' AND task_id IN (SELECT id FROM targets)
				RETURNING task_id
			), gates AS (
				UPDATE agent_task_gates
				SET status = 'resolved', resolution = 'canceled', resolved_by = $4, resolved_at = NOW()
				WHERE tenant_id = $1 AND status = 'open' AND task_id IN (SELECT id FROM targets)
				RETURNING task_id
			), canceled_tasks AS (
				UPDATE agent_room_messages m
				SET status = 'failed', updated_at = NOW(), claimed_by_node = '', claimed_at = NULL,
				    metadata = ((COALESCE(m.metadata, '{}'::jsonb) - 'claimed_by_human' - 'claimed_by_name' - 'claimed_at' - 'dispatch_id' - 'lease_seconds' - 'lease_expires_at' - 'retry_after_epoch' - 'retry_backoff_seconds')
				      || jsonb_build_object('canceled', true, 'canceled_by_human', $4::text, 'canceled_at', NOW()::text, 'last_error', 'canceled'))
				WHERE m.tenant_id = $1 AND m.id IN (SELECT id FROM targets)
				RETURNING m.id
			)
			SELECT COUNT(*) FROM canceled_tasks`, pc.TenantID, resolved, sid, pc.EffectiveUserID().String()).Scan(&canceled)
		if qerr != nil {
			return qerr
		}
		if canceled > 0 {
			_, uerr := tx.Exec(ctx, `UPDATE agent_conversations SET updated_at = NOW() WHERE id = $1 AND tenant_id = $2`, resolved, pc.TenantID)
			return uerr
		}
		return nil
	})
	if err != nil {
		return 0, &rpcFault{code: acpJSONRPCInternal, message: acpDomainErrorText(err)}
	}
	if canceled > 0 {
		// Canceling releases leases and resolves open gates; notify conversation members (and
		// webhook outbox) so approval cards/task timelines refresh instead of staying stale.
		s.broadcastConversationEvent(ctx, pc, resolvedConv, "conversation.task", map[string]any{
			"conversation_id": resolvedConv.String(),
			"room":            cancelRoom,
			"action":          "acp_cancel",
			"status":          "failed",
			"canceled":        canceled,
			"at":              time.Now().UTC().Format(time.RFC3339),
		})
	}
	return canceled, nil
}

func (s *Server) acpTasksList(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) ([]map[string]any, *rpcFault) {
	var p struct {
		SessionID string `json:"sessionId"`
		Status    string `json:"status"`
		Limit     *int   `json:"limit"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, &rpcFault{code: acpJSONRPCParams, message: "invalid params"}
	}
	sid := strings.TrimSpace(p.SessionID)
	cid, err := uuid.Parse(sid)
	if err != nil || cid == uuid.Nil {
		return nil, &rpcFault{code: acpJSONRPCParams, message: "sessionId must be a conversation uuid"}
	}
	status := strings.ToLower(strings.TrimSpace(p.Status))
	if status != "" && !isValidTaskStatus(status) {
		return nil, &rpcFault{code: acpJSONRPCParams, message: "invalid status (open|blocked|claimed|done|failed)"}
	}
	limit := 50
	if p.Limit != nil {
		if *p.Limit < 1 || *p.Limit > 200 {
			return nil, &rpcFault{code: acpJSONRPCParams, message: "limit must be between 1 and 200"}
		}
		limit = *p.Limit
	}
	tasks := make([]map[string]any, 0)
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		resolved, _, rerr := resolveWorkflowRunConversationTx(ctx, tx, pc, sid, "")
		if rerr != nil {
			return rerr
		}
		where := "tenant_id = $1 AND conversation_id = $2 AND metadata->>'acp' = 'true' AND COALESCE(metadata->>'acp_session_id','') = $3"
		args := []any{pc.TenantID, resolved, sid}
		if status != "" {
			where += " AND status = $4"
			args = append(args, status)
		}
		args = append(args, limit)
		rows, qerr := tx.Query(ctx, fmt.Sprintf(`
			SELECT id, kind, status, COALESCE(body,''), to_agent, COALESCE(metadata->>'priority',''), COALESCE(metadata->>'due_at',''), created_at, updated_at
			FROM agent_room_messages WHERE %s ORDER BY created_at DESC, id DESC LIMIT $%d`, where, len(args)), args...)
		if qerr != nil {
			return qerr
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var kind, st, body, agent, prioRaw, dueRaw string
			var created, updated any
			if serr := rows.Scan(&id, &kind, &st, &body, &agent, &prioRaw, &dueRaw, &created, &updated); serr != nil {
				return serr
			}
			item := map[string]any{
				"task_id": id.String(), "message_id": id.String(), "conversation_id": resolved.String(),
				"kind": kind, "status": st, "body": body, "agent": agent, "created_at": created, "updated_at": updated,
			}
			if prioRaw != "" {
				item["priority"] = prioRaw
			}
			if dueRaw != "" {
				item["due_at"] = dueRaw
			}
			tasks = append(tasks, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, &rpcFault{code: acpJSONRPCInternal, message: acpDomainErrorText(err)}
	}
	return tasks, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// Keep utf8 imported for future prompt validation helpers and to mirror task text bounds.
var _ = utf8.RuneCountInString

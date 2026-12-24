package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/mcp"
)

// A2A (Agent2Agent Protocol) discovery Agent Card & thin JSON-RPC 2.0 adapter.
// Internally reuses agent_room_messages so external A2A agents join the same tenant-isolated
// War Room & task orchestration backbone without a duplicate database table.

func (r *Router) a2aAgentCard() map[string]any {
	base := strings.TrimRight(strings.TrimSpace(r.svc.PublicBaseURL), "/")
	if base == "" {
		base = "https://mcp.zhangwansen.click"
	}
	return map[string]any{
		"name":        "XINGYU",
		"description": "Multi-tenant AI War Room, task DAG orchestration, knowledge retrieval (BM25 + pgvector), and workflow execution hub.",
		"url":         base + "/a2a",
		"version":     "1.0.0",
		"capabilities": map[string]any{
			"streaming":              true,
			"pushNotifications":      true,
			"stateTransitionHistory": true,
		},
		"defaultInputModes":  []string{"text"},
		"defaultOutputModes": []string{"text", "data"},
		"authentication": map[string]any{
			"schemes": []string{"Bearer"},
		},
		"skills": []map[string]any{
			{"id": "knowledge_search", "name": "Knowledge Search", "description": "Hybrid BM25 + vector search over tenant knowledge spaces.", "tags": []string{"rag", "knowledge"}},
			{"id": "war_room", "name": "War Room Messaging", "description": "Multi-agent room messaging with cursor reads, idempotency, and artifacts.", "tags": []string{"collaboration", "rooms"}},
			{"id": "task_orchestration", "name": "Task Orchestration", "description": "DAG task cards with leases, priority, decision gates, and usage metrics.", "tags": []string{"tasks", "dag"}},
			{"id": "workflow_runs", "name": "Workflow Runs", "description": "Instantiate parameterized workflow templates as tracked task DAGs.", "tags": []string{"workflows"}},
		},
	}
}

func mapTaskStateToA2A(status string, canceled bool) string {
	if canceled {
		return "canceled"
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "claimed":
		return "working"
	case "done":
		return "completed"
	case "failed":
		return "failed"
	case "blocked":
		return "input-required"
	default:
		return "submitted"
	}
}

type a2aRPCReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func writeA2AError(w http.ResponseWriter, id json.RawMessage, code int, msg string) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": code, "message": msg},
	})
}

func extractA2AText(parts []map[string]any) string {
	var b []string
	for _, p := range parts {
		if t, ok := p["text"].(string); ok && strings.TrimSpace(t) != "" {
			b = append(b, strings.TrimSpace(t))
		}
	}
	return strings.Join(b, "\n")
}

func (r *Router) handleA2A(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	w.Header().Set("Cache-Control", "no-store")
	var rpc a2aRPCReq
	if err := decodeRequiredJSONBody(req.Body, 256<<10, &rpc); err != nil {
		writeA2AError(w, nil, -32700, "parse error")
		return
	}
	if rpc.JSONRPC != "2.0" || strings.TrimSpace(rpc.Method) == "" {
		writeA2AError(w, rpc.ID, -32600, "invalid request")
		return
	}
	switch rpc.Method {
	case "message/send":
		if !pc.HasProfile("writer") {
			writeA2AError(w, rpc.ID, -32001, "writer profile required")
			return
		}
		var params struct {
			Message struct {
				ContextID string           `json:"contextId"`
				Parts     []map[string]any `json:"parts"`
				Metadata  map[string]any   `json:"metadata"`
			} `json:"message"`
		}
		if err := json.Unmarshal(rpc.Params, &params); err != nil {
			writeA2AError(w, rpc.ID, -32602, "invalid params")
			return
		}
		body := strings.TrimSpace(extractA2AText(params.Message.Parts))
		if body == "" {
			writeA2AError(w, rpc.ID, -32602, "message.parts must contain non-empty text")
			return
		}
		if len(body) > a2aBodyMaxBytes {
			writeA2AError(w, rpc.ID, -32602, "message text too long (max 64000 bytes)")
			return
		}
		room := strings.TrimSpace(params.Message.ContextID)
		if room == "" {
			room = "a2a"
		}
		if !validA2ARoomKey(room) {
			writeA2AError(w, rpc.ID, -32602, "contextId must be a room key of at most 128 bytes without control characters")
			return
		}
		toAgent := ""
		if v, ok := params.Message.Metadata["to_agent"].(string); ok {
			normalized, valid := normalizeA2AToAgent(v)
			if !valid {
				writeA2AError(w, rpc.ID, -32602, "metadata.to_agent must be an agent handle")
				return
			}
			toAgent = normalized
		}
		toAgents := []string{}
		if toAgent != "" {
			toAgents = []string{toAgent}
		}
		if r.svc.AppPool == nil {
			writeA2AError(w, rpc.ID, -32000, "db unavailable")
			return
		}
		var taskID uuid.UUID
		var createdAt time.Time
		var boundConv uuid.UUID
		err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			boundConv = uuid.Nil
			if aerr := authorizeA2ARoomTx(req.Context(), tx, pc, room); aerr != nil {
				return aerr
			}
			// Bind to the live conversation for this room like room_post: a bare A2A send into a
			// conversation room must land on the conversation timeline, and when bound it obeys
			// the same archived/readonly/muted/muted-all gates as every other conversation writer.
			if qerr := tx.QueryRow(req.Context(), `
				SELECT id FROM agent_conversations
				WHERE tenant_id = $1 AND room = $2 AND deleted_at IS NULL
			`, pc.TenantID, room).Scan(&boundConv); qerr != nil && !errors.Is(qerr, pgx.ErrNoRows) {
				return qerr
			}
			var convPtr *uuid.UUID
			if boundConv != uuid.Nil {
				if gerr := mcp.EnforceConversationPostGatesTx(req.Context(), tx, pc, boundConv, "a2a"); gerr != nil {
					return gerr
				}
				convPtr = &boundConv
			}
			if qerr := tx.QueryRow(req.Context(), `
				INSERT INTO agent_room_messages (tenant_id, room, from_agent, to_agent, to_agents, mentions, target_node, kind, status, body, metadata, actor_id, conversation_id)
				VALUES ($1, $2, 'a2a', $3, $4, '{}', '', 'dispatch', 'open', $5, '{"source":"a2a"}'::jsonb, $6, $7)
				RETURNING id, created_at
			`, pc.TenantID, room, toAgent, toAgents, body, pc.ActorID, convPtr).Scan(&taskID, &createdAt); qerr != nil {
				return qerr
			}
			if boundConv != uuid.Nil {
				if _, uerr := tx.Exec(req.Context(), `UPDATE agent_conversations SET updated_at = NOW() WHERE tenant_id = $1 AND id = $2`, pc.TenantID, boundConv); uerr != nil {
					return uerr
				}
			}
			return nil
		})
		if err != nil {
			writeA2ADBError(w, rpc.ID, err)
			return
		}
		if boundConv != uuid.Nil {
			r.broadcastConversationEvent(req.Context(), pc.TenantID, boundConv, "conversation.message", map[string]any{
				"conversation_id": boundConv.String(),
				"room":            room,
				"message_id":      taskID.String(),
				"kind":            "dispatch",
				"from_agent":      "a2a",
				"to_agent":        toAgent,
				"to_agents":       toAgents,
				"broadcast":       toAgent == "",
				"at":              createdAt,
			})
		}
		if r.svc.MCP != nil {
			r.svc.MCP.NotifyRoomWaiters(room)
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{
			"jsonrpc": "2.0",
			"id":      rpc.ID,
			"result": map[string]any{
				"id":        taskID.String(),
				"contextId": room,
				"kind":      "task",
				"status": map[string]any{
					"state":     "submitted",
					"timestamp": createdAt.UTC().Format(time.RFC3339),
				},
			},
		})
	case "tasks/get":
		var params struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(rpc.Params, &params); err != nil {
			writeA2AError(w, rpc.ID, -32602, "invalid params")
			return
		}
		taskID, err := uuid.Parse(strings.TrimSpace(params.ID))
		if err != nil || taskID == uuid.Nil {
			writeA2AError(w, rpc.ID, -32602, "invalid task id")
			return
		}
		if r.svc.AppPool == nil {
			writeA2AError(w, rpc.ID, -32000, "db unavailable")
			return
		}
		var room, status, body string
		var canceled bool
		var updatedAt time.Time
		qerr := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			if err := tx.QueryRow(req.Context(), `
				SELECT room, status, body, LOWER(COALESCE(metadata->>'canceled', '')) IN ('true', 't', '1', 'yes', 'on'), updated_at
				FROM agent_room_messages
				WHERE tenant_id = $1 AND id = $2
				  AND kind = 'dispatch' AND from_agent = 'a2a' AND COALESCE(metadata->>'source', '') = 'a2a'
			`, pc.TenantID, taskID).Scan(&room, &status, &body, &canceled, &updatedAt); err != nil {
				return err
			}
			return authorizeA2ARoomTx(req.Context(), tx, pc, room)
		})
		if errors.Is(qerr, pgx.ErrNoRows) {
			writeA2AError(w, rpc.ID, -32004, "task not found")
			return
		}
		if qerr != nil {
			writeA2ADBError(w, rpc.ID, qerr)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{
			"jsonrpc": "2.0",
			"id":      rpc.ID,
			"result": map[string]any{
				"id":        taskID.String(),
				"contextId": room,
				"kind":      "task",
				"status": map[string]any{
					"state":     mapTaskStateToA2A(status, canceled),
					"timestamp": updatedAt.UTC().Format(time.RFC3339),
				},
				"metadata": map[string]any{"body": body},
			},
		})
	case "tasks/cancel":
		if !pc.HasProfile("writer") {
			writeA2AError(w, rpc.ID, -32001, "writer profile required")
			return
		}
		var params struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(rpc.Params, &params); err != nil {
			writeA2AError(w, rpc.ID, -32602, "invalid params")
			return
		}
		taskID, err := uuid.Parse(strings.TrimSpace(params.ID))
		if err != nil || taskID == uuid.Nil {
			writeA2AError(w, rpc.ID, -32602, "invalid task id")
			return
		}
		if r.svc.AppPool == nil {
			writeA2AError(w, rpc.ID, -32000, "db unavailable")
			return
		}
		var room string
		var boundConv uuid.UUID
		var canceledCount int64
		qerr := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			boundConv = uuid.Nil
			canceledCount = 0
			if err := tx.QueryRow(req.Context(), `
				SELECT room FROM agent_room_messages
				WHERE tenant_id = $1 AND id = $2
				  AND kind = 'dispatch' AND from_agent = 'a2a' AND COALESCE(metadata->>'source', '') = 'a2a'
				  AND status IN ('open', 'blocked', 'claimed')
				FOR UPDATE
			`, pc.TenantID, taskID).Scan(&room); err != nil {
				return err
			}
			if aerr := authorizeA2ARoomTx(req.Context(), tx, pc, room); aerr != nil {
				return aerr
			}
			tag, err := tx.Exec(req.Context(), `
				UPDATE agent_room_messages
				SET status = 'failed',
				    metadata = COALESCE(metadata, '{}'::jsonb) || '{"canceled": true}'::jsonb,
				    updated_at = NOW()
				WHERE tenant_id = $1 AND id = $2 AND status IN ('open', 'blocked', 'claimed')
			`, pc.TenantID, taskID)
			if err != nil {
				return err
			}
			canceledCount = tag.RowsAffected()
			if canceledCount > 0 {
				if qerr := tx.QueryRow(req.Context(), `
					SELECT id FROM agent_conversations
					WHERE tenant_id = $1 AND room = $2 AND deleted_at IS NULL
				`, pc.TenantID, room).Scan(&boundConv); qerr != nil && !errors.Is(qerr, pgx.ErrNoRows) {
					return qerr
				}
				if boundConv != uuid.Nil {
					if _, uerr := tx.Exec(req.Context(), `UPDATE agent_conversations SET updated_at = NOW() WHERE tenant_id = $1 AND id = $2`, pc.TenantID, boundConv); uerr != nil {
						return uerr
					}
				}
			}
			return nil
		})
		if errors.Is(qerr, pgx.ErrNoRows) {
			writeA2AError(w, rpc.ID, -32004, "task not found or already finished")
			return
		}
		if qerr != nil {
			writeA2ADBError(w, rpc.ID, qerr)
			return
		}
		if boundConv != uuid.Nil && canceledCount > 0 {
			r.broadcastConversationEvent(req.Context(), pc.TenantID, boundConv, "conversation.task", map[string]any{
				"conversation_id": boundConv.String(),
				"room":            room,
				"message_id":      taskID.String(),
				"kind":            "dispatch",
				"status":          "failed",
				"action":          "a2a_cancel",
				"canceled":        canceledCount,
				"at":              time.Now().UTC().Format(time.RFC3339),
			})
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{
			"jsonrpc": "2.0",
			"id":      rpc.ID,
			"result": map[string]any{
				"id":        taskID.String(),
				"contextId": room,
				"kind":      "task",
				"status":    map[string]any{"state": "canceled", "timestamp": time.Now().UTC().Format(time.RFC3339)},
			},
		})
	default:
		writeA2AError(w, rpc.ID, -32601, "method not found: "+rpc.Method)
	}
}

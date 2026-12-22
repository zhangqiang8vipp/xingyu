package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/agent"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/collab"
	"github.com/xingyu/engine/internal/components"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/guomi"
	"github.com/xingyu/engine/internal/ingest"
	"github.com/xingyu/engine/internal/memory"
	"github.com/xingyu/engine/internal/pub"
	"github.com/xingyu/engine/internal/rag"
	"github.com/xingyu/engine/internal/space"
)

const ProtocolVersion = "2026-07-28"

type mcpCtxKey string

const mcpToolSetKey mcpCtxKey = "mcp_tool_set"

// rawTextResponse lets a tool return pre-formatted compact Markdown directly without JSON-string escaping.
type rawTextResponse string

var mcpCoreToolSet = map[string]bool{
	"context_pack":     true,
	"document_get":     true,
	"document_patch":   true,
	"document_create":  true,
	"document_list":    true,
	"space_list":       true,
	"memory_recall":    true,
	"memory_remember":  true,
	"room_read":        true,
	"room_post":        true,
	"room_rewind":      true,
	"room_lease":       true,
	"knowledge_health": true,
}

var mcpWarRoomToolSet = map[string]bool{
	"room_read":      true,
	"room_post":      true,
	"room_rewind":    true,
	"room_lease":     true,
	"context_pack":   true,
	"document_get":   true,
	"document_patch": true,
}

func toolAllowedByProfile(name, profile string) bool {
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "core", "slim":
		return mcpCoreToolSet[name]
	case "war-room", "warroom", "rooms":
		return mcpWarRoomToolSet[name]
	default:
		return true
	}
}

// RPCRequest is a JSON-RPC 2.0 request envelope.
type RPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// RPCResponse is a JSON-RPC 2.0 response envelope.
// ID uses json.RawMessage without omitempty so numeric 0 (used by Python/OpenAI MCP clients) is NEVER dropped!
type RPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

func isNotificationID(id json.RawMessage) bool {
	s := strings.TrimSpace(string(id))
	return s == "" || s == "null"
}

type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type ToolDef struct {
	Name        string         `json:"name"`
	Profile     string         `json:"-"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// EventBroadcaster 向租户实时事件流广播协作房间状态变更，避免 mcp 与 events 包耦合。
type EventBroadcaster interface {
	Broadcast(tenantID uuid.UUID, eventType string, payload any)
}

// Server implements MCP 2026-07-28 stateless Streamable HTTP + stdio over the 19 core tools and 4 XCDP resources.
type Server struct {
	authSvc       *auth.Service
	spaceSvc      *space.Service
	docSvc        *doc.Service
	ragSvc        *rag.Service
	memSvc        *memory.Service
	pubSvc        *pub.Service
	tasks         *agent.TaskRuntime
	catalog       *components.Catalog
	ingestSvc     *ingest.Service
	collabSvc     *collab.Service
	sse           EventBroadcaster
	streamMu      sync.RWMutex
	liveStreams   map[uuid.UUID]map[string]LiveAgentStream
	publicBaseURL string
	llmBaseURL    string
	llmAPIKey     string
	llmModel      string
	appPool       *db.Pool
	tools         []ToolDef
}

func (s *Server) SetDB(pool *db.Pool) {
	s.appPool = pool
}

func (s *Server) SetSSE(b EventBroadcaster) {
	s.sse = b
}

func (s *Server) SetIngest(svc *ingest.Service) {
	s.ingestSvc = svc
}

func (s *Server) SetCollab(svc *collab.Service) {
	s.collabSvc = svc
}

func (s *Server) SetPublicBaseURL(baseURL string) {
	s.publicBaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
}

func (s *Server) SetLLM(baseURL, apiKey, model string) {
	s.llmBaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	s.llmAPIKey = strings.TrimSpace(apiKey)
	s.llmModel = strings.TrimSpace(model)
}

func NewServer(authSvc *auth.Service, spaceSvc *space.Service, docSvc *doc.Service, ragSvc *rag.Service, memSvc *memory.Service, pubSvc *pub.Service, tasks *agent.TaskRuntime, catalog *components.Catalog) *Server {
	s := &Server{
		authSvc:  authSvc,
		spaceSvc: spaceSvc,
		docSvc:   docSvc,
		ragSvc:   ragSvc,
		memSvc:   memSvc,
		pubSvc:   pubSvc,
		tasks:    tasks,
		catalog:  catalog,
	}
	s.tools = registerCoreTools()
	return s
}

func registerCoreTools() []ToolDef {
	obj := func(props map[string]any, req ...string) map[string]any {
		m := map[string]any{"type": "object", "properties": props}
		if len(req) > 0 {
			m["required"] = req
		}
		return m
	}
	str := map[string]any{"type": "string"}
	num := map[string]any{"type": "integer"}
	return []ToolDef{
		// Reader (18)
		{Name: "identity_whoami", Profile: "reader", Description: "Current actor, tenant, profiles, auth epoch", InputSchema: obj(map[string]any{})},
		{Name: "space_list", Profile: "reader", Description: "List readable knowledge spaces. Treat space.description as trigger metadata (what lives here / when to search here): pick the matching space_id first, then scope knowledge_search or context_pack with it instead of searching all spaces.", InputSchema: obj(map[string]any{"workspace_id": str, "limit": num})},
		{Name: "document_list", Profile: "reader", Description: "List document summaries (title, summary, slug) in a space (or all readable spaces). Use it as the directory layer: pick candidates here, then document_get(mode='outline') before reading a section.", InputSchema: obj(map[string]any{"space_id": str, "limit": num})},
		{Name: "knowledge_search", Profile: "reader", Description: "Pinpoint hybrid BM25+Vector search. Scope with space_id (uuid/slug/name) or space_ids. detail: 'compact' (default, citation-ready: snippet is the complete chunk text when snippet_complete=true — cite directly, do NOT re-read), 'brief' (directory layer only: title+lines+short preview; follow up with document_get(mode='hit', chunk_id) for the body), 'auto' (top1 compact + rest brief), 'full' (adds score/source/space_id). Only use document_get(mode='hit', chunk_id, before, after) when surrounding lines are needed. min_score_ratio (0-1) trims low-relevance tail hits. tier: canonical/monthly/weekly/daily/raw. Optionally pass private_key or set XINGYU_E2EE_PRIVATE_KEY / X-Xingyu-E2EE-Key to include decrypted E2EE hits.", InputSchema: obj(map[string]any{"query": str, "space_id": str, "space_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "tier": str, "top_k": num, "detail": str, "preview_chars": num, "compact": map[string]any{"type": "boolean"}, "min_score_ratio": map[string]any{"type": "number"}, "private_key": str}, "query")},
		{Name: "context_pack", Profile: "reader", Description: "1-call budgeted context pack: hybrid search + memories + relations + ADR decisions (format='markdown' saves ~35% tokens). Supports optional private_key / XINGYU_E2EE_PRIVATE_KEY for E2EE docs.", InputSchema: obj(map[string]any{"query": str, "space_id": str, "tier": str, "token_budget": num, "format": str, "include_memories": map[string]any{"type": "boolean"}, "include_relations": map[string]any{"type": "boolean"}, "private_key": str}, "query")},
		{Name: "knowledge_health", Profile: "reader", Description: "1-call workspace audit: open proposals, conflicts, stale/drifted docs, search misses", InputSchema: obj(map[string]any{"limit": num})},
		{Name: "knowledge_check_contradictions", Profile: "reader", Description: "Check if a statement/decision contradicts existing docs or memories", InputSchema: obj(map[string]any{"statement": str, "space_id": str, "top_k": num}, "statement")},
		{Name: "room_read", Profile: "reader", Description: "Read War Room messages, active leases & online relays (compact=true folds history; full=true disables body cap; claim_for+node_id claims tasks)", InputSchema: obj(map[string]any{"room": str, "session": str, "for_agent": str, "kind": str, "only_open": map[string]any{"type": "boolean"}, "claim_for": str, "node_id": str, "compact": map[string]any{"type": "boolean"}, "full": map[string]any{"type": "boolean"}, "max_body_chars": num, "include_archived": map[string]any{"type": "boolean"}, "limit": num})},
		{Name: "document_get", Profile: "reader", Description: "Read doc: outline (default, saves tokens), section (start_line..end_line, optional max_chars), hit (chunk_id OR chunk_ids[] from knowledge_search + before/after: small token-capped window around hit(s); batch reads up to 10 chunks in one call), or full. document_id only needed for outline/section/full. Supports optional private_key / XINGYU_E2EE_PRIVATE_KEY to decrypt E2EE docs & embedded vault blocks.", InputSchema: obj(map[string]any{"document_id": str, "chunk_id": str, "chunk_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "mode": str, "start_line": num, "end_line": num, "before": num, "after": num, "max_chars": num, "private_key": str, "reveal_vaults": map[string]any{"type": "boolean"}})},
		{Name: "document_history", Profile: "reader", Description: "List document version history", InputSchema: obj(map[string]any{"document_id": str, "limit": num}, "document_id")},
		{Name: "relation_list", Profile: "reader", Description: "List citation relations for a document", InputSchema: obj(map[string]any{"document_id": str}, "document_id")},
		{Name: "memory_recall", Profile: "reader", Description: "Recall scoped agent memories", InputSchema: obj(map[string]any{"query": str, "scope_type": str, "epistemic_filter": str, "limit": num})},
		{Name: "category_list", Profile: "reader", Description: "List tenant categories", InputSchema: obj(map[string]any{})},
		{Name: "page_get", Profile: "reader", Description: "Read standalone site page by slug (e.g. about, connect)", InputSchema: obj(map[string]any{"slug": str}, "slug")},
		{Name: "attachment_list", Profile: "reader", Description: "List uploaded media attachments", InputSchema: obj(map[string]any{"limit": num})},
		{Name: "proposal_list", Profile: "reader", Description: "List open document proposals (optional document_id)", InputSchema: obj(map[string]any{"document_id": str, "limit": num})},
		{Name: "conflict_list", Profile: "reader", Description: "List open 3-way merge conflicts (optional document_id)", InputSchema: obj(map[string]any{"document_id": str, "limit": num})},
		{Name: "space_members", Profile: "reader", Description: "List collaborators & ACL grants for a space", InputSchema: obj(map[string]any{"space_id": str}, "space_id")},
		// Writer (16)
		{Name: "space_create", Profile: "writer", Description: "Create a space (or child space via parent_space_id)", InputSchema: obj(map[string]any{"name": str, "slug": str, "parent_space_id": str, "description": str}, "name")},
		{Name: "space_update", Profile: "writer", Description: "Update space metadata or write_policy (direct/ai_propose_only/all_propose)", InputSchema: obj(map[string]any{"space_id": str, "name": str, "description": str, "parent_space_id": str, "write_policy": str}, "space_id")},
		{Name: "space_invite", Profile: "writer", Description: "Create space invite URL (role: viewer/editor/admin)", InputSchema: obj(map[string]any{"space_id": str, "role": str, "max_uses": num, "ttl_hours": num}, "space_id")},
		{Name: "document_create", Profile: "writer", Description: "Create Markdown doc (ownership_type: personal/shared/org). Set encrypt=true to store zero-knowledge SM2+SM4 E2EE (with optional public_key / private_key / mask_title or XINGYU_E2EE_PRIVATE_KEY env).", InputSchema: obj(map[string]any{"space_id": str, "title": str, "slug": str, "content_markdown": str, "summary": str, "tags": map[string]any{"type": "array", "items": str}, "ownership_type": str, "encrypt": map[string]any{"type": "boolean"}, "mask_title": str, "public_key": str, "private_key": str, "idempotency_key": str}, "space_id", "title", "content_markdown")},
		{Name: "document_patch", Profile: "writer", Description: "Primary incremental edit (ops: replace_text/replace_lines/replace_section/append/insert_after_heading). Prefer over document_update.", InputSchema: obj(map[string]any{
			"document_id":    str,
			"base_version":   num,
			"title":          str,
			"change_summary": str,
			"ops": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"op":           str,
						"old_text":     str,
						"new_text":     str,
						"replace_all":  map[string]any{"type": "boolean"},
						"start_line":   num,
						"end_line":     num,
						"heading":      str,
						"keep_heading": map[string]any{"type": "boolean"},
					},
					"required": []string{"op"},
				},
			},
		}, "document_id", "ops")},
		{Name: "document_update", Profile: "writer", Description: "Full-doc overwrite (expensive; prefer document_patch for standard docs). Set encrypt=true to store as E2EE (or encrypt=false to downgrade to plaintext), preserving E2EE automatically if existing doc is E2EE.", InputSchema: obj(map[string]any{"document_id": str, "base_version": num, "title": str, "content_markdown": str, "ops": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}, "encrypt": map[string]any{"type": "boolean"}, "mask_title": str, "public_key": str, "private_key": str, "change_summary": str, "idempotency_key": str}, "document_id")},
		{Name: "document_propose", Profile: "writer", Description: "Submit PR-style document modification proposal", InputSchema: obj(map[string]any{"document_id": str, "base_version": num, "proposed_title": str, "proposed_markdown": str, "rationale": str, "idempotency_key": str}, "document_id", "proposed_markdown")},
		{Name: "proposal_review", Profile: "writer", Description: "Approve or reject an open proposal", InputSchema: obj(map[string]any{"proposal_id": str, "decision": str, "note": str}, "proposal_id", "decision")},
		{Name: "conflict_resolve", Profile: "writer", Description: "Resolve a 3-way merge conflict with converged Markdown", InputSchema: obj(map[string]any{"conflict_id": str, "resolved_markdown": str}, "conflict_id", "resolved_markdown")},
		{Name: "document_ingest_url", Profile: "writer", Description: "Fetch web URL safely as Markdown into a space", InputSchema: obj(map[string]any{"space_id": str, "url": str}, "space_id", "url")},
		{Name: "room_post", Profile: "writer", Description: "Post War Room message (handoff/decision/question/status/review/dispatch/result). Supports session, session_title, native_session_id, auto_attach, model (or model@effort), effort, snapshot_sha, turn_watermark, supersedes_id, rewind_ack_id, target_node, confirm_stale, git_commit, rejected_alternatives.", InputSchema: obj(map[string]any{"room": str, "session": str, "session_title": str, "native_session_id": str, "auto_attach": map[string]any{"type": "boolean"}, "model": str, "effort": str, "snapshot_sha": str, "turn_watermark": num, "supersedes_id": str, "rewind_ack_id": str, "git_commit": str, "rejected_alternatives": map[string]any{"type": "array", "items": str}, "from_agent": str, "to_agent": str, "target_node": str, "confirm_stale": map[string]any{"type": "boolean"}, "kind": str, "document_id": str, "reply_to_id": str, "body": str}, "body")},
		{Name: "room_rewind", Profile: "writer", Description: "Checkpoint rewind / retract in War Room (action: rewind_to|retract_one|restore; mode: full|messages_and_docs|messages). Retracts messages & bad decisions cleanly, rolls back knowledge docs, and signals Relay to restore git worktree & fork/rewind CLI session.", InputSchema: obj(map[string]any{"room": str, "session": str, "action": str, "to_message_id": str, "retract_id": str, "batch_id": str, "mode": str, "reason": str})},
		{Name: "room_lease", Profile: "writer", Description: "Acquire/renew/release advisory file or resource lease in a room", InputSchema: obj(map[string]any{"room": str, "resource_key": str, "agent_name": str, "action": str, "ttl_minutes": num, "note": str}, "resource_key", "agent_name")},
		{Name: "document_archive", Profile: "writer", Description: "Transition doc lifecycle (archive/trash/withdraw/restore)", InputSchema: obj(map[string]any{"document_id": str, "action": str, "idempotency_key": str}, "document_id", "action")},
		{Name: "relation_create", Profile: "writer", Description: "Create citation relation (reference/embed/snapshot/republish/derived)", InputSchema: obj(map[string]any{"source_document_id": str, "target_uri": str, "target_document_id": str, "relation_type": str, "idempotency_key": str}, "source_document_id", "target_uri", "relation_type")},
		{Name: "memory_remember", Profile: "writer", Description: "Store durable agent memory candidate", InputSchema: obj(map[string]any{"memory_type": str, "scope_type": str, "canonical_key": str, "content": map[string]any{"type": "object"}, "source_ref": str, "idempotency_key": str}, "canonical_key", "content")},
		{Name: "page_update", Profile: "writer", Description: "Update standalone site page by slug", InputSchema: obj(map[string]any{"slug": str, "title": str, "subtitle": str, "content_markdown": str}, "slug", "content_markdown")},
		// Publisher (3)
		{Name: "publication_preview", Profile: "publisher", Description: "Dry-run publish preview with secret/PII scan", InputSchema: obj(map[string]any{"site_id": str, "document_id": str, "document_version_id": str, "slug": str, "visibility": str}, "site_id", "document_id", "document_version_id")},
		{Name: "publication_publish", Profile: "publisher", Description: "Publish immutable snapshot (auto_redact=true sanitizes secrets/private IPs)", InputSchema: obj(map[string]any{"site_id": str, "document_id": str, "document_version_id": str, "slug": str, "visibility": str, "canonical_url": str, "auto_redact": map[string]any{"type": "boolean"}, "idempotency_key": str}, "site_id", "document_id", "document_version_id")},
		{Name: "publication_retract", Profile: "publisher", Description: "Retract public publication snapshot", InputSchema: obj(map[string]any{"logical_publication_id": str, "idempotency_key": str}, "logical_publication_id")},
		// Admin (3)
		{Name: "access_grant", Profile: "admin", Description: "Grant allow/deny ACL on a resource", InputSchema: obj(map[string]any{"subject_type": str, "subject_id": str, "resource_type": str, "resource_id": str, "role": str, "effect": str, "idempotency_key": str}, "subject_type", "resource_type", "resource_id", "role")},
		{Name: "access_revoke", Profile: "admin", Description: "Revoke an ACL grant or agent delegation", InputSchema: obj(map[string]any{"grant_id": str, "delegation_id": str, "idempotency_key": str})},
		{Name: "audit_query", Profile: "admin", Description: "Query security and agent audit events", InputSchema: obj(map[string]any{"limit": num})},
	}
}

// HandleHTTP serves stateless MCP Streamable HTTP POST /mcp (and DELETE session close) requests.
func (s *Server) HandleHTTP(w http.ResponseWriter, r *http.Request, pc *domain.PrincipalContext) {
	if r.Method == http.MethodDelete {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST, DELETE, OPTIONS")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
	if err != nil {
		domain.WriteJSON(w, http.StatusBadRequest, RPCResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &RPCError{Code: -32700, Message: "parse error"}})
		return
	}
	trimmed := strings.TrimSpace(string(rawBody))
	if trimmed == "" {
		domain.WriteJSON(w, http.StatusBadRequest, RPCResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &RPCError{Code: -32700, Message: "empty body"}})
		return
	}
	respPV := strings.TrimSpace(r.Header.Get("MCP-Protocol-Version"))
	if respPV == "" {
		respPV = "2025-03-26"
	}
	reqCtx := r.Context()
	if prof := strings.TrimSpace(r.URL.Query().Get("profile")); prof != "" {
		reqCtx = context.WithValue(reqCtx, mcpToolSetKey, prof)
	} else if prof := strings.TrimSpace(r.Header.Get("X-Xingyu-MCP-Profile")); prof != "" {
		reqCtx = context.WithValue(reqCtx, mcpToolSetKey, prof)
	}
	if e2eeHdr := strings.TrimSpace(r.Header.Get(HeaderE2EEPrivateKey)); e2eeHdr != "" {
		reqCtx = WithE2EEPrivateKey(reqCtx, e2eeHdr)
	}
	// Support JSON-RPC 2.0 batch arrays ([...]) per MCP Streamable HTTP spec
	if strings.HasPrefix(trimmed, "[") {
		var batch []RPCRequest
		if err := json.Unmarshal([]byte(trimmed), &batch); err != nil {
			domain.WriteJSON(w, http.StatusBadRequest, RPCResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &RPCError{Code: -32700, Message: "parse error"}})
			return
		}
		responses := make([]RPCResponse, 0, len(batch))
		for _, item := range batch {
			if isNotificationID(item.ID) {
				continue
			}
			responses = append(responses, s.Dispatch(reqCtx, pc, item))
		}
		if len(responses) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("MCP-Protocol-Version", respPV)
		domain.WriteJSON(w, http.StatusOK, responses)
		return
	}
	var req RPCRequest
	if err := json.Unmarshal([]byte(trimmed), &req); err != nil {
		domain.WriteJSON(w, http.StatusBadRequest, RPCResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &RPCError{Code: -32700, Message: "parse error"}})
		return
	}
	// Any JSON-RPC message without ID (e.g. notifications/initialized) MUST return 202 Accepted with empty body
	if isNotificationID(req.ID) {
		slog.Info("mcp_rpc", "method", req.Method, "notification", true)
		w.WriteHeader(http.StatusAccepted)
		return
	}
	// Validate optional Mcp-Method header consistency
	if hdrMethod := strings.TrimSpace(r.Header.Get("Mcp-Method")); hdrMethod != "" && hdrMethod != req.Method {
		domain.WriteJSON(w, http.StatusBadRequest, RPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &RPCError{Code: -32600, Message: "Mcp-Method header does not match JSON-RPC method"}})
		return
	}
	resp := s.Dispatch(reqCtx, pc, req)
	slog.Info("mcp_rpc", "method", req.Method, "id", string(req.ID), "has_err", resp.Error != nil)
	if req.Method == "initialize" {
		if m, ok := resp.Result.(map[string]any); ok {
			if pv, ok := m["protocolVersion"].(string); ok && pv != "" {
				respPV = pv
			}
		}
	}
	w.Header().Set("MCP-Protocol-Version", respPV)
	domain.WriteJSON(w, http.StatusOK, resp)
}

// ServeStdio runs local stdio MCP transport for Claude Desktop / Cursor / Codex.
func (s *Server) ServeStdio(ctx context.Context, pc *domain.PrincipalContext, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(out)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req RPCRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(RPCResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &RPCError{Code: -32700, Message: "parse error"}})
			continue
		}
		resp := s.Dispatch(ctx, pc, req)
		if !isNotificationID(req.ID) {
			_ = enc.Encode(resp)
		}
	}
	return scanner.Err()
}

func (s *Server) Dispatch(ctx context.Context, pc *domain.PrincipalContext, req RPCRequest) RPCResponse {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		pv := strings.TrimSpace(p.ProtocolVersion)
		if pv == "" {
			pv = ProtocolVersion
		}
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": pv,
				"serverInfo":      map[string]any{"name": "xingyu-engine", "version": "2.0.0"},
				"instructions":    "XINGYU Knowledge OS & War Room. Rules: (1) Token-first reading (progressive disclosure): discover spaces via space_list descriptions (trigger metadata) and scope with space_id; for broad candidate lists call knowledge_search(detail='brief') (directory layer: title+lines+preview) then document_get(mode='hit', chunk_id) for the body; for direct answers use context_pack(query, space_id) or knowledge_search(query, space_id, top_k<=5) and trust hits with snippet_complete=true as the complete chunk text (cite directly, never re-read); document_get(outline->section/full) for docs, document_patch for edits. (2) War Room real-time streaming: BEFORE starting any multi-agent discussion or task (even pre-repo), immediately post kickoff via room_post (or run `xingyu.py discuss --room <room> -p <agent>:<model>@<effort>`) and post each agent's result via room_post the moment that agent finishes—NEVER run multi-CLI tasks silently into local scratch files waiting for all agents. When dispatching to online_relays, call room_read first and ask user if >=2 PCs online. (3) Full playbook on demand: resource xingyu://guide/product-manual.",
				"capabilities": map[string]any{
					"tools":     map[string]any{"listChanged": true},
					"resources": map[string]any{"listChanged": false},
					"prompts":   map[string]any{"listChanged": false},
				},
			},
		}
	case "ping":
		return RPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "prompts/list":
		return RPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"prompts": builtInPrompts()}}
	case "prompts/get":
		var p struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		_ = json.Unmarshal(req.Params, &p)
		return s.getPrompt(req.ID, p.Name, p.Arguments)
	case "tools/list":
		profileFilter, _ := ctx.Value(mcpToolSetKey).(string)
		allowed := make([]ToolDef, 0, len(s.tools))
		for _, t := range s.tools {
			if (pc.HasProfile(t.Profile) || (t.Profile == "reader" && len(pc.ToolProfiles) > 0)) && toolAllowedByProfile(t.Name, profileFilter) {
				allowed = append(allowed, t)
			}
		}
		return RPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": allowed}}
	case "resources/list":
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"resources": []map[string]any{
					{"uri": "xingyu://guide/product-manual", "name": "XINGYU Product Manual & Workflow Playbook (Read Once)", "mimeType": "text/markdown"},
					{"uri": "xingyu://spaces/tree", "name": "Readable Knowledge Spaces Tree", "mimeType": "application/json"},
					{"uri": "xingyu://memories/confirmed", "name": "Scoped Long-Term Memories", "mimeType": "application/json"},
					{"uri": "xingyu://capabilities/content-protocol/v1", "name": "XCDP v1 Protocol", "mimeType": "application/json"},
					{"uri": "xingyu://capabilities/catalogs/core/v1", "name": "Core Component Catalog v1 (27 components)", "mimeType": "application/json"},
					{"uri": "xingyu://capabilities/artifacts/policy/v1", "name": "L3 Sandboxed Artifact Policy", "mimeType": "application/json"},
					{"uri": "xingyu://capabilities/components", "name": "Core Components (compat alias)", "mimeType": "application/json"},
				},
			},
		}
	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		_ = json.Unmarshal(req.Params, &p)
		if resp, ok := s.readDynamicResource(ctx, pc, req.ID, p.URI); ok {
			return resp
		}
		return s.readResource(req.ID, p.URI)
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return RPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &RPCError{Code: -32602, Message: "invalid tool call params"}}
		}
		res, err := s.callTool(ctx, pc, p.Name, p.Arguments)
		if err != nil {
			return RPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &RPCError{Code: -32000, Message: err.Error()}}
		}
		var text string
		if raw, ok := res.(rawTextResponse); ok {
			text = string(raw)
		} else {
			b, _ := json.Marshal(res)
			text = string(b)
		}
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{{"type": "text", "text": text}},
			},
		}
	default:
		return RPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &RPCError{Code: -32601, Message: "method not found: " + req.Method}}
	}
}

func (s *Server) readResource(id json.RawMessage, uri string) RPCResponse {
	var payload []byte
	switch uri {
	case "xingyu://capabilities/content-protocol/v1":
		payload = s.catalog.ContentProtocolSpecJSON()
	case "xingyu://capabilities/catalogs/core/v1", "xingyu://capabilities/components":
		payload = s.catalog.CoreCatalogJSON()
	case "xingyu://capabilities/artifacts/policy/v1":
		payload = s.catalog.ArtifactPolicyJSON()
	default:
		return RPCResponse{JSONRPC: "2.0", ID: id, Error: &RPCError{Code: -32002, Message: "resource not found: " + uri}}
	}
	return RPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result: map[string]any{
			"contents": []map[string]any{{"uri": uri, "mimeType": "application/json", "text": string(payload)}},
		},
	}
}

func (s *Server) callTool(ctx context.Context, pc *domain.PrincipalContext, name string, raw json.RawMessage) (any, error) {
	// Normalize underscore v2 tool names (identity_whoami -> identity.whoami) while preserving v1 compat tools
	v2Alias := map[string]string{
		"identity_whoami": "identity.whoami", "space_list": "space.list", "knowledge_search": "knowledge.search",
		"document_get": "document.get", "document_history": "document.history", "relation_list": "relation.list",
		"memory_recall": "memory.recall", "document_create": "document.create", "document_patch": "document.patch", "document_update": "document.update",
		"document_propose": "document.propose", "document_archive": "document.archive", "relation_create": "relation.create",
		"memory_remember": "memory.remember", "publication_preview": "publication.preview",
		"publication_publish": "publication.publish", "publication_retract": "publication.retract",
		"access_grant": "access.grant", "access_revoke": "access.revoke", "audit_query": "audit.query",
	}
	if mapped, ok := v2Alias[name]; ok {
		name = mapped
	}
	switch name {
	case "identity.whoami":
		return map[string]any{
			"actor_principal_id": pc.ActorID,
			"actor_type":         pc.ActorType,
			"on_behalf_of":       pc.OnBehalfOfID,
			"tenant_id":          pc.TenantID,
			"tool_profiles":      pc.ToolProfiles,
			"auth_method":        pc.AuthMethod,
			"principal_epoch":    pc.PrincipalEpoch,
			"delegation_epoch":   pc.DelegationEpoch,
		}, nil

	case "space.list":
		var in struct {
			WorkspaceID *uuid.UUID `json:"workspace_id"`
			Limit       int        `json:"limit"`
		}
		_ = json.Unmarshal(raw, &in)
		spaces, err := s.spaceSvc.ListReadableSpaces(ctx, pc, in.WorkspaceID, in.Limit)
		if err != nil {
			return nil, err
		}
		return map[string]any{"total": len(spaces), "spaces": compactSpaces(spaces), "hint": "Space descriptions are trigger metadata: pick the matching space by name/description, then scope knowledge_search or context_pack with its space_id instead of searching all spaces."}, nil

	case "knowledge.search":
		return s.handleKnowledgeSearch(ctx, pc, raw)

	case "document.get":
		var in struct {
			DocumentID   string   `json:"document_id"`
			ChunkID      string   `json:"chunk_id"`
			ChunkIDs     []string `json:"chunk_ids"`
			Mode         string   `json:"mode"`
			StartLine    int      `json:"start_line"`
			EndLine      int      `json:"end_line"`
			Before       *int     `json:"before"`
			After        *int     `json:"after"`
			MaxChars     int      `json:"max_chars"`
			PrivateKey   string   `json:"private_key"`
			RevealVaults *bool    `json:"reveal_vaults"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		mode := strings.ToLower(strings.TrimSpace(in.Mode))
		if mode == "" {
			if strings.TrimSpace(in.ChunkID) != "" || len(in.ChunkIDs) > 0 {
				mode = "hit"
			} else {
				mode = "outline"
			}
		}
		if mode == "hit" {
			if len(in.ChunkIDs) > 0 {
				return s.readDocumentHits(ctx, pc, in.ChunkIDs, in.Before, in.After, in.MaxChars, in.PrivateKey, in.RevealVaults)
			}
			return s.readDocumentHit(ctx, pc, in.ChunkID, in.Before, in.After, in.MaxChars, in.PrivateKey, in.RevealVaults)
		}
		d, err := s.resolveDocByAnyID(ctx, pc, in.DocumentID)
		if err != nil {
			return nil, err
		}
		d, _ = s.openDocForRead(ctx, pc, d, in.PrivateKey, in.RevealVaults)
		switch mode {
		case "outline":
			out := compactDocOutline(d)
			backlinks, related := s.findBacklinksAndRelated(ctx, pc, d)
			if len(backlinks) > 0 {
				out["backlinks"] = backlinks
			}
			if len(related) > 0 {
				out["related_docs"] = related
			}
			return out, nil
		case "section":
			return compactDocSection(d, in.StartLine, in.EndLine, in.MaxChars), nil
		default:
			return d, nil
		}

	case "document.history":
		var in struct {
			DocumentID uuid.UUID `json:"document_id"`
			Limit      int       `json:"limit"`
		}
		_ = json.Unmarshal(raw, &in)
		vers, err := s.docSvc.ListHistory(ctx, pc, in.DocumentID, in.Limit)
		return map[string]any{"versions": vers}, err

	case "relation.list":
		var in struct {
			DocumentID uuid.UUID `json:"document_id"`
		}
		_ = json.Unmarshal(raw, &in)
		rels, err := s.docSvc.ListRelations(ctx, pc, in.DocumentID)
		return map[string]any{"relations": rels}, err

	case "memory.recall":
		var in memory.RecallInput
		_ = json.Unmarshal(raw, &in)
		mems, err := s.memSvc.Recall(ctx, pc, in)
		return map[string]any{"memories": mems}, err

	case "document.create":
		if !pc.HasProfile("writer") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
		}
		var in struct {
			doc.CreateInput
			Encrypt    bool   `json:"encrypt"`
			MaskTitle  string `json:"mask_title"`
			PublicKey  string `json:"public_key"`
			PrivateKey string `json:"private_key"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		if !in.Encrypt && !in.E2EEEnabled {
			return s.docSvc.Create(ctx, pc, in.CreateInput)
		}
		kid, pubHex, resolvedPriv, err := s.ResolveMCPKeyForEncrypt(ctx, pc, in.PublicKey, in.PrivateKey)
		if err != nil {
			return nil, err
		}
		payload := guomi.DocPayload{
			Title:           in.Title,
			Summary:         in.Summary,
			Tags:            in.Tags,
			ContentMarkdown: in.ContentMarkdown,
		}
		env, sealedJSON, err := guomi.SealDocEnvelope(payload, kid, pubHex, in.MaskTitle)
		if err != nil {
			return nil, err
		}
		in.CreateInput.E2EEEnabled = true
		in.CreateInput.E2EEKID = env.KID
		in.CreateInput.E2EEAlg = guomi.SuiteID
		in.CreateInput.Title = env.MaskTitle
		in.CreateInput.Summary = ""
		in.CreateInput.Tags = nil
		in.CreateInput.ContentMarkdown = sealedJSON
		created, err := s.docSvc.Create(ctx, pc, in.CreateInput)
		if err != nil {
			return nil, err
		}
		indexed := s.IndexEncryptedDocForMCP(ctx, pc, created.ID, payload, env.KID, pubHex, resolvedPriv)
		return map[string]any{
			"document":             created,
			"e2ee_enabled":         true,
			"e2ee_kid":             env.KID,
			"mask_title":           env.MaskTitle,
			"blind_chunks_indexed": indexed,
		}, nil

	case "document.patch":
		if !pc.HasProfile("writer") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
		}
		var in struct {
			DocumentID    string        `json:"document_id"`
			ID            string        `json:"id"`
			BaseVersion   int           `json:"base_version"`
			Title         string        `json:"title"`
			Ops           []doc.PatchOp `json:"ops"`
			ChangeSummary string        `json:"change_summary"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		ref := strings.TrimSpace(in.DocumentID)
		if ref == "" {
			ref = strings.TrimSpace(in.ID)
		}
		existing, err := s.resolveDocByAnyID(ctx, pc, ref)
		if err != nil {
			return nil, err
		}
		return s.docSvc.Patch(ctx, pc, doc.PatchInput{
			DocumentID:    existing.ID,
			BaseVersion:   in.BaseVersion,
			Title:         in.Title,
			Ops:           in.Ops,
			ChangeSummary: in.ChangeSummary,
		})

	case "document.update":
		if !pc.HasProfile("writer") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
		}
		var in struct {
			DocumentID      string        `json:"document_id"`
			BaseVersion     int           `json:"base_version"`
			Title           string        `json:"title"`
			ContentMarkdown string        `json:"content_markdown"`
			Ops             []doc.PatchOp `json:"ops"`
			ChangeSummary   string        `json:"change_summary"`
			Encrypt         *bool         `json:"encrypt"`
			MaskTitle       string        `json:"mask_title"`
			PublicKey       string        `json:"public_key"`
			PrivateKey      string        `json:"private_key"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		existing, err := s.resolveDocByAnyID(ctx, pc, in.DocumentID)
		if err != nil {
			return nil, err
		}
		if len(in.Ops) > 0 {
			return s.docSvc.Patch(ctx, pc, doc.PatchInput{
				DocumentID:    existing.ID,
				BaseVersion:   in.BaseVersion,
				Title:         in.Title,
				Ops:           in.Ops,
				ChangeSummary: in.ChangeSummary,
			})
		}
		if in.ContentMarkdown == "" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "provide ops[] (preferred, token-saving) or content_markdown", nil)
		}
		baseVer := in.BaseVersion
		if baseVer <= 0 {
			baseVer = existing.HeadVersion
		}
		wantEncrypt := existing.E2EEEnabled
		if in.Encrypt != nil {
			wantEncrypt = *in.Encrypt
		}
		if wantEncrypt {
			// If caller already sent valid xingyu-doc-e2ee JSON, persist as-is; otherwise seal plaintext automatically!
			if envParsed, parseErr := guomi.ParseDocEnvelope(in.ContentMarkdown); parseErr == nil {
				eTrue := true
				return s.docSvc.Update(ctx, pc, doc.UpdateInput{
					DocumentID:      existing.ID,
					BaseVersion:     baseVer,
					Title:           in.Title,
					ContentMarkdown: in.ContentMarkdown,
					E2EEEnabled:     &eTrue,
					E2EEKID:         envParsed.KID,
					E2EEAlg:         guomi.SuiteID,
					ChangeSummary:   in.ChangeSummary,
				})
			}
			kid, pubHex, resolvedPriv, err := s.ResolveMCPKeyForEncrypt(ctx, pc, in.PublicKey, in.PrivateKey)
			if err != nil {
				return nil, err
			}
			plainTitle := strings.TrimSpace(in.Title)
			if plainTitle == "" {
				plainTitle = existing.Title
			}
			payload := guomi.DocPayload{
				Title:           plainTitle,
				Summary:         existing.Summary,
				Tags:            existing.Tags,
				ContentMarkdown: in.ContentMarkdown,
			}
			env, sealedJSON, err := guomi.SealDocEnvelope(payload, kid, pubHex, in.MaskTitle)
			if err != nil {
				return nil, err
			}
			eTrue := true
			res, err := s.docSvc.Update(ctx, pc, doc.UpdateInput{
				DocumentID:      existing.ID,
				BaseVersion:     baseVer,
				Title:           env.MaskTitle,
				ContentMarkdown: sealedJSON,
				E2EEEnabled:     &eTrue,
				E2EEKID:         env.KID,
				E2EEAlg:         guomi.SuiteID,
				ChangeSummary:   in.ChangeSummary,
			})
			if err != nil {
				return nil, err
			}
			indexed := s.IndexEncryptedDocForMCP(ctx, pc, existing.ID, payload, env.KID, pubHex, resolvedPriv)
			return map[string]any{
				"result":               res,
				"e2ee_enabled":         true,
				"e2ee_kid":             env.KID,
				"mask_title":           env.MaskTitle,
				"blind_chunks_indexed": indexed,
			}, nil
		}
		var eFlag *bool
		if in.Encrypt != nil && !*in.Encrypt && existing.E2EEEnabled {
			eFalse := false
			eFlag = &eFalse
		}
		return s.docSvc.Update(ctx, pc, doc.UpdateInput{
			DocumentID:      existing.ID,
			BaseVersion:     baseVer,
			Title:           in.Title,
			ContentMarkdown: in.ContentMarkdown,
			E2EEEnabled:     eFlag,
			ChangeSummary:   in.ChangeSummary,
		})

	case "document.propose":
		if !pc.HasProfile("writer") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
		}
		var in struct {
			DocumentID       uuid.UUID `json:"document_id"`
			BaseVersion      int       `json:"base_version"`
			ProposedTitle    string    `json:"proposed_title"`
			ProposedMarkdown string    `json:"proposed_markdown"`
			Rationale        string    `json:"rationale"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		pid, warnings, err := s.docSvc.CreateProposal(ctx, pc, in.DocumentID, in.BaseVersion, in.ProposedTitle, in.ProposedMarkdown, in.Rationale)
		return map[string]any{"proposal_id": pid, "status": "open", "component_warnings": warnings}, err

	case "document.archive":
		if !pc.HasProfile("writer") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
		}
		var in struct {
			DocumentID uuid.UUID `json:"document_id"`
			Action     string    `json:"action"`
		}
		_ = json.Unmarshal(raw, &in)
		st, err := s.docSvc.TransitionLifecycle(ctx, pc, in.DocumentID, in.Action)
		return map[string]any{"document_id": in.DocumentID, "lifecycle_status": st}, err

	case "relation.create":
		if !pc.HasProfile("writer") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
		}
		var in doc.CreateRelationInput
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		id, basis, err := s.docSvc.CreateRelation(ctx, pc, in)
		return map[string]any{"relation_id": id, "authorization_basis": basis}, err

	case "memory.remember":
		if !pc.HasProfile("writer") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
		}
		var in memory.RememberInput
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		return s.memSvc.Remember(ctx, pc, in)

	case "publication.preview":
		if !pc.HasProfile("publisher") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "publisher profile required", nil)
		}
		var in pub.PublishInput
		_ = json.Unmarshal(raw, &in)
		prev, err := s.pubSvc.Preview(ctx, pc, in)
		if err != nil {
			return nil, err
		}
		if d, derr := s.docSvc.Get(ctx, pc, in.DocumentID); derr == nil {
			_, findings := SanitizeMarkdown(d.ContentMarkdown)
			return map[string]any{
				"preview": prev,
				"security_scan": map[string]any{
					"safe":           len(findings) == 0,
					"findings_count": len(findings),
					"findings":       findings,
					"hint":           "Pass auto_redact=true to publication_publish to automatically sanitize detected secrets/private IPs.",
				},
			}, nil
		}
		return prev, nil

	case "publication.publish":
		if !pc.HasProfile("publisher") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "publisher profile required", nil)
		}
		var in struct {
			pub.PublishInput
			AutoRedact     bool   `json:"auto_redact"`
			IdempotencyKey string `json:"idempotency_key"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		// Security Sanitize Guard: scan before publishing to public web
		var findings []SanitizeFinding
		if d, derr := s.docSvc.Get(ctx, pc, in.DocumentID); derr == nil {
			var redacted string
			redacted, findings = SanitizeMarkdown(d.ContentMarkdown)
			if len(findings) > 0 {
				if !in.AutoRedact {
					return nil, domain.NewError(http.StatusConflict, domain.ErrConflict,
						fmt.Sprintf("publish blocked: detected %d sensitive secret/internal-IP pattern(s); review via publication_preview or re-call with auto_redact=true", len(findings)),
						map[string]any{"findings": findings})
				}
				upd, uerr := s.docSvc.Update(ctx, pc, doc.UpdateInput{
					DocumentID:      d.ID,
					BaseVersion:     d.HeadVersion,
					ContentMarkdown: redacted,
					ChangeSummary:   fmt.Sprintf("auto-redacted %d sensitive pattern(s) before publish", len(findings)),
				})
				if uerr != nil {
					return nil, uerr
				}
				if upd.HeadVersionID != nil {
					in.PublishInput.DocumentVersionID = *upd.HeadVersionID
				}
			}
		}
		// If delegation requires human approval, park inside agent_tasks with approval_digest
		if pc.RequireApproval != nil && pc.RequireApproval["publication.publish"] {
			var payload map[string]any
			_ = json.Unmarshal(raw, &payload)
			task, err := s.tasks.SubmitApprovalTask(ctx, pc, "publication.publish", "publisher", in.IdempotencyKey, payload)
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"task_id":         task.ID,
				"task_status":     task.TaskStatus,
				"mcp_task_state":  "working",
				"status_message":  "Waiting for explicit human approval via CLI or admin API",
				"approval_digest": task.ApprovalDigest,
			}, nil
		}
		pubRes, err := s.pubSvc.Publish(ctx, pc, in.PublishInput)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"publication": pubRes,
			"security_receipt": map[string]any{
				"auto_redacted":  len(findings) > 0 && in.AutoRedact,
				"findings_count": len(findings),
				"findings":       findings,
			},
		}, nil

	case "publication.retract":
		if !pc.HasProfile("publisher") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "publisher profile required", nil)
		}
		var in struct {
			LogicalPublicationID uuid.UUID `json:"logical_publication_id"`
		}
		_ = json.Unmarshal(raw, &in)
		if err := s.pubSvc.Retract(ctx, pc, in.LogicalPublicationID); err != nil {
			return nil, err
		}
		return map[string]any{"logical_publication_id": in.LogicalPublicationID, "public_access_blocked": true}, nil

	case "access.grant":
		if !pc.HasProfile("admin") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "admin profile required", nil)
		}
		var in struct {
			SubjectType  string     `json:"subject_type"`
			SubjectID    *uuid.UUID `json:"subject_id"`
			ResourceType string     `json:"resource_type"`
			ResourceID   uuid.UUID  `json:"resource_id"`
			Role         string     `json:"role"`
			Effect       string     `json:"effect"`
		}
		_ = json.Unmarshal(raw, &in)
		gid, epoch, err := s.authSvc.GrantACL(ctx, pc, in.SubjectType, in.SubjectID, in.ResourceType, in.ResourceID, in.Role, in.Effect)
		return map[string]any{"grant_id": gid, "new_epoch": epoch}, err

	case "access.revoke":
		if !pc.HasProfile("admin") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "admin profile required", nil)
		}
		var in struct {
			GrantID      *uuid.UUID `json:"grant_id"`
			DelegationID *uuid.UUID `json:"delegation_id"`
		}
		_ = json.Unmarshal(raw, &in)
		if in.DelegationID != nil {
			ep, err := s.authSvc.RevokeDelegation(ctx, pc, *in.DelegationID)
			return map[string]any{"revoked": true, "new_epoch": ep}, err
		}
		if in.GrantID != nil {
			ep, err := s.authSvc.RevokeACL(ctx, pc, *in.GrantID)
			return map[string]any{"revoked": true, "new_epoch": ep}, err
		}
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "grant_id or delegation_id is required", nil)

	case "audit.query":
		if !pc.HasProfile("admin") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "admin profile required", nil)
		}
		return map[string]any{"status": "ok", "note": "use REST /api/v1/audit or CLI for paginated audit export"}, nil

	case "context_pack":
		var in struct {
			Query            string `json:"query"`
			SpaceID          string `json:"space_id"`
			Tier             string `json:"tier"`
			TokenBudget      int    `json:"token_budget"`
			Format           string `json:"format"`
			IncludeMemories  *bool  `json:"include_memories"`
			IncludeRelations *bool  `json:"include_relations"`
			PrivateKey       string `json:"private_key"`
		}
		_ = json.Unmarshal(raw, &in)
		if strings.TrimSpace(in.PrivateKey) != "" {
			ctx = WithE2EEPrivateKey(ctx, in.PrivateKey)
		}
		var spaceIDs []uuid.UUID
		if strings.TrimSpace(in.SpaceID) != "" {
			sp, err := s.resolveSpaceByAnyID(ctx, pc, in.SpaceID)
			if err != nil {
				return nil, err
			}
			spaceIDs = []uuid.UUID{sp.ID}
		}
		incMem := true
		if in.IncludeMemories != nil {
			incMem = *in.IncludeMemories
		}
		incRel := true
		if in.IncludeRelations != nil {
			incRel = *in.IncludeRelations
		}
		pack, err := s.buildContextPack(ctx, pc, in.Query, spaceIDs, in.Tier, in.TokenBudget, incMem, incRel)
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(strings.TrimSpace(in.Format), "markdown") || strings.EqualFold(strings.TrimSpace(in.Format), "md") {
			return rawTextResponse(formatContextPackMarkdown(pack)), nil
		}
		return pack, nil

	case "knowledge_health":
		var in struct {
			Limit int `json:"limit"`
		}
		_ = json.Unmarshal(raw, &in)
		return s.buildKnowledgeHealth(ctx, pc, in.Limit)

	case "knowledge_check_contradictions":
		return s.handleCheckContradictions(ctx, pc, raw)

	case "room_post":
		return s.handleRoomPost(ctx, pc, raw)

	case "room_rewind":
		return s.HandleRoomRewind(ctx, pc, raw)

	case "room_read":
		return s.handleRoomRead(ctx, pc, raw)

	case "room_lease":
		return s.handleRoomLease(ctx, pc, raw)

	case "space_members":
		var in struct {
			SpaceID string `json:"space_id"`
		}
		_ = json.Unmarshal(raw, &in)
		sp, err := s.resolveSpaceByAnyID(ctx, pc, in.SpaceID)
		if err != nil {
			return nil, err
		}
		if s.appPool == nil {
			return map[string]any{"space_id": sp.ID, "total": 0, "members": []any{}}, nil
		}
		items := make([]map[string]any, 0)
		err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			rows, e := tx.Query(ctx, `
				SELECT id, subject_type, subject_id, role, effect, grant_source, created_at
				FROM acl_grants
				WHERE resource_type = 'space' AND resource_id = $1 AND grant_status = 'active' AND revoked_at IS NULL
				ORDER BY created_at DESC LIMIT 50
			`, sp.ID)
			if e != nil {
				return e
			}
			defer rows.Close()
			for rows.Next() {
				var id uuid.UUID
				var subID *uuid.UUID
				var subType, role, effect, src string
				var ts any
				if rows.Scan(&id, &subType, &subID, &role, &effect, &src, &ts) == nil {
					items = append(items, map[string]any{"grant_id": id, "subject_type": subType, "subject_id": subID, "role": role, "effect": effect, "source": src, "created_at": ts})
				}
			}
			return nil
		})
		return map[string]any{"space_id": sp.ID, "space_name": sp.Name, "total": len(items), "members": items}, err

	case "space_invite":
		if !pc.HasProfile("writer") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
		}
		if s.collabSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "collab service unavailable", nil)
		}
		var in struct {
			SpaceID  string `json:"space_id"`
			Role     string `json:"role"`
			MaxUses  int    `json:"max_uses"`
			TTLHours int    `json:"ttl_hours"`
		}
		_ = json.Unmarshal(raw, &in)
		sp, err := s.resolveSpaceByAnyID(ctx, pc, in.SpaceID)
		if err != nil {
			return nil, err
		}
		role := strings.TrimSpace(in.Role)
		if role == "" {
			role = "editor"
		}
		invID, rawToken, err := s.collabSvc.CreateInvitation(ctx, pc, "space", sp.ID, role, in.MaxUses, in.TTLHours)
		if err != nil {
			return nil, err
		}
		out := map[string]any{
			"invitation_id": invID,
			"space_id":      sp.ID,
			"space_name":    sp.Name,
			"role":          role,
			"token":         rawToken,
		}
		if s.publicBaseURL != "" {
			out["invite_url"] = fmt.Sprintf("%s/space-invite?token=%s", s.publicBaseURL, rawToken)
		}
		return out, nil

	case "conflict_list":
		var in struct {
			DocumentID string `json:"document_id"`
			Limit      int    `json:"limit"`
		}
		_ = json.Unmarshal(raw, &in)
		if strings.TrimSpace(in.DocumentID) != "" {
			d, err := s.resolveDocByAnyID(ctx, pc, in.DocumentID)
			if err != nil {
				return nil, err
			}
			cs, err := s.docSvc.ListConflicts(ctx, pc, d.ID)
			return map[string]any{"total": len(cs), "conflicts": cs}, err
		}
		cs, err := s.docSvc.ListOpenConflicts(ctx, pc, in.Limit)
		return map[string]any{"total": len(cs), "conflicts": cs}, err

	case "conflict_resolve":
		if !pc.HasProfile("writer") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
		}
		var in struct {
			ConflictID       string `json:"conflict_id"`
			ResolvedMarkdown string `json:"resolved_markdown"`
		}
		_ = json.Unmarshal(raw, &in)
		cid, err := uuid.Parse(strings.TrimSpace(in.ConflictID))
		if err != nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "valid conflict_id is required", nil)
		}
		return s.docSvc.ResolveConflict(ctx, pc, cid, in.ResolvedMarkdown)

	case "document_list":
		var in struct {
			SpaceID string `json:"space_id"`
			Limit   int    `json:"limit"`
		}
		_ = json.Unmarshal(raw, &in)
		if in.Limit <= 0 {
			in.Limit = 20
		}
		if in.Limit > 50 {
			in.Limit = 50
		}
		if strings.TrimSpace(in.SpaceID) != "" {
			sp, err := s.resolveSpaceByAnyID(ctx, pc, in.SpaceID)
			if err != nil {
				return nil, err
			}
			docs, err := s.docSvc.ListBySpace(ctx, pc, sp.ID, in.Limit)
			if err != nil {
				return nil, err
			}
			return map[string]any{"space_id": sp.ID, "space_name": sp.Name, "total": len(docs), "documents": compactDocs(docs), "hint": "Directory layer: pick candidate documents by title/summary, then document_get(mode='outline') to see headings before reading a bounded section or hit window."}, nil
		}
		spaces, err := s.spaceSvc.ListReadableSpaces(ctx, pc, nil, 50)
		if err != nil {
			return nil, err
		}
		var all []doc.DocumentSummary
		for _, sp := range spaces {
			docs, _ := s.docSvc.ListBySpace(ctx, pc, sp.ID, in.Limit)
			for _, d := range docs {
				all = append(all, d)
				if len(all) >= in.Limit {
					return map[string]any{"total": len(all), "documents": compactDocs(all), "hint": "Directory layer: pick candidate documents by title/summary, then document_get(mode='outline') to see headings before reading a bounded section or hit window."}, nil
				}
			}
		}
		return map[string]any{"total": len(all), "documents": compactDocs(all), "hint": "Directory layer: pick candidate documents by title/summary, then document_get(mode='outline') to see headings before reading a bounded section or hit window."}, nil

	case "space_create":
		if !pc.HasProfile("writer") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
		}
		var in struct {
			Name          string `json:"name"`
			Slug          string `json:"slug"`
			ParentSpaceID string `json:"parent_space_id"`
			Description   string `json:"description"`
		}
		_ = json.Unmarshal(raw, &in)
		if strings.TrimSpace(in.Name) == "" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "name is required", nil)
		}
		spaces, _ := s.spaceSvc.ListReadableSpaces(ctx, pc, nil, 20)
		var wsID uuid.UUID
		if len(spaces) > 0 {
			wsID = spaces[0].WorkspaceID
		}
		var parentPtr *uuid.UUID
		if strings.TrimSpace(in.ParentSpaceID) != "" {
			psp, err := s.resolveSpaceByAnyID(ctx, pc, in.ParentSpaceID)
			if err != nil {
				return nil, err
			}
			parentPtr = &psp.ID
		}
		slug := strings.TrimSpace(in.Slug)
		if slug == "" {
			slug = "space-" + uuid.NewString()[:8]
		}
		sp, err := s.spaceSvc.CreateSpace(ctx, pc, space.CreateSpaceInput{
			WorkspaceID:   wsID,
			ParentSpaceID: parentPtr,
			Name:          strings.TrimSpace(in.Name),
			Slug:          slug,
			Description:   strings.TrimSpace(in.Description),
		})
		if err != nil {
			return nil, err
		}
		return compactSpace(sp), nil

	case "space_update":
		if !pc.HasProfile("writer") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
		}
		var in struct {
			SpaceID       string `json:"space_id"`
			Name          string `json:"name"`
			Description   string `json:"description"`
			ParentSpaceID string `json:"parent_space_id"`
			WritePolicy   string `json:"write_policy"`
		}
		_ = json.Unmarshal(raw, &in)
		sp, err := s.resolveSpaceByAnyID(ctx, pc, in.SpaceID)
		if err != nil {
			return nil, err
		}
		if s.appPool != nil {
			err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
				if nm := strings.TrimSpace(in.Name); nm != "" {
					if _, e := tx.Exec(ctx, `UPDATE spaces SET name = $1, updated_at = NOW() WHERE id = $2`, nm, sp.ID); e != nil {
						return e
					}
					sp.Name = nm
				}
				if desc := strings.TrimSpace(in.Description); desc != "" {
					if _, e := tx.Exec(ctx, `UPDATE spaces SET description = $1, updated_at = NOW() WHERE id = $2`, desc, sp.ID); e != nil {
						return e
					}
					sp.Description = desc
				}
				if pidStr := strings.TrimSpace(in.ParentSpaceID); pidStr != "" {
					psp, perr := s.resolveSpaceByAnyID(ctx, pc, pidStr)
					if perr != nil {
						return perr
					}
					if _, e := tx.Exec(ctx, `UPDATE spaces SET parent_space_id = $1, updated_at = NOW() WHERE id = $2`, psp.ID, sp.ID); e != nil {
						return e
					}
					sp.ParentSpaceID = &psp.ID
				}
				if wp := strings.TrimSpace(in.WritePolicy); wp != "" {
					if wp != "direct" && wp != "ai_propose_only" && wp != "all_propose" {
						return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "write_policy must be direct, ai_propose_only, or all_propose", nil)
					}
					if _, e := tx.Exec(ctx, `UPDATE spaces SET write_policy = $1, updated_at = NOW() WHERE id = $2`, wp, sp.ID); e != nil {
						return e
					}
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
		return compactSpace(sp), nil

	case "proposal_list":
		var in struct {
			DocumentID string `json:"document_id"`
			Limit      int    `json:"limit"`
		}
		_ = json.Unmarshal(raw, &in)
		if strings.TrimSpace(in.DocumentID) != "" {
			d, err := s.resolveDocByAnyID(ctx, pc, in.DocumentID)
			if err != nil {
				return nil, err
			}
			props, err := s.docSvc.ListProposals(ctx, pc, d.ID)
			return map[string]any{"total": len(props), "proposals": props}, err
		}
		props, err := s.docSvc.ListOpenProposals(ctx, pc, in.Limit)
		return map[string]any{"total": len(props), "proposals": props}, err

	case "proposal_review":
		if !pc.HasProfile("writer") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
		}
		var in struct {
			ProposalID string `json:"proposal_id"`
			Decision   string `json:"decision"`
			Note       string `json:"note"`
		}
		_ = json.Unmarshal(raw, &in)
		pid, err := uuid.Parse(strings.TrimSpace(in.ProposalID))
		if err != nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "valid proposal_id is required", nil)
		}
		return s.docSvc.ReviewProposal(ctx, pc, pid, in.Decision, in.Note)

	case "document_ingest_url":
		if !pc.HasProfile("writer") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
		}
		if s.ingestSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "ingest service unavailable", nil)
		}
		var in struct {
			SpaceID string `json:"space_id"`
			URL     string `json:"url"`
		}
		_ = json.Unmarshal(raw, &in)
		sp, err := s.resolveSpaceByAnyID(ctx, pc, in.SpaceID)
		if err != nil {
			return nil, err
		}
		job, created, err := s.ingestSvc.IngestURL(ctx, pc, sp.ID, strings.TrimSpace(in.URL))
		if err != nil {
			return nil, err
		}
		out := map[string]any{"job_id": job.ID, "status": job.Status, "space_id": sp.ID}
		if created != nil {
			out["document_id"] = created.ID
			out["title"] = created.Title
			out["slug"] = created.Slug
		}
		return out, nil

	case "category_list":
		if s.appPool == nil {
			return map[string]any{"total": 0, "categories": []any{}}, nil
		}
		items := make([]map[string]any, 0)
		err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			rows, e := tx.Query(ctx, `SELECT id, name, slug, description, sort_order FROM categories ORDER BY sort_order ASC, created_at ASC`)
			if e != nil {
				return e
			}
			defer rows.Close()
			for rows.Next() {
				var id uuid.UUID
				var nm, sl, desc string
				var ord int
				if rows.Scan(&id, &nm, &sl, &desc, &ord) == nil {
					item := map[string]any{"id": id, "name": nm, "slug": sl, "sort_order": ord}
					if desc != "" {
						item["description"] = desc
					}
					items = append(items, item)
				}
			}
			return nil
		})
		return map[string]any{"total": len(items), "categories": items}, err

	case "page_get":
		var in struct {
			Slug string `json:"slug"`
		}
		_ = json.Unmarshal(raw, &in)
		if s.appPool == nil {
			return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "page not found", nil)
		}
		var out map[string]any
		err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			var title, subtitle, md string
			if e := tx.QueryRow(ctx, `SELECT title, subtitle, content_markdown FROM site_pages WHERE slug = $1`, in.Slug).Scan(&title, &subtitle, &md); e != nil {
				return e
			}
			out = map[string]any{"slug": in.Slug, "title": title, "subtitle": subtitle, "content_markdown": md}
			return nil
		})
		return out, err

	case "page_update":
		if !pc.HasProfile("writer") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
		}
		var in struct {
			Slug            string `json:"slug"`
			Title           string `json:"title"`
			Subtitle        string `json:"subtitle"`
			ContentMarkdown string `json:"content_markdown"`
		}
		_ = json.Unmarshal(raw, &in)
		if strings.TrimSpace(in.Slug) == "" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "slug is required", nil)
		}
		title := strings.TrimSpace(in.Title)
		if title == "" {
			title = in.Slug
		}
		if s.appPool != nil {
			err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
				_, e := tx.Exec(ctx, `
					INSERT INTO site_pages (tenant_id, slug, title, subtitle, content_markdown)
					VALUES ($1, $2, $3, $4, $5)
					ON CONFLICT (tenant_id, slug) DO UPDATE SET title = EXCLUDED.title, subtitle = EXCLUDED.subtitle, content_markdown = EXCLUDED.content_markdown, updated_at = NOW()`,
					pc.TenantID, in.Slug, title, in.Subtitle, in.ContentMarkdown)
				return e
			})
			if err != nil {
				return nil, err
			}
		}
		return map[string]any{"slug": in.Slug, "updated": true}, nil

	case "attachment_list":
		if s.appPool == nil {
			return map[string]any{"total": 0, "attachments": []any{}}, nil
		}
		var in struct {
			Limit int `json:"limit"`
		}
		_ = json.Unmarshal(raw, &in)
		if in.Limit <= 0 {
			in.Limit = 20
		}
		if in.Limit > 50 {
			in.Limit = 50
		}
		items := make([]map[string]any, 0)
		err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			rows, e := tx.Query(ctx, `SELECT id, original_filename, mime_type, size_bytes, created_at FROM blobs WHERE deleted_at IS NULL ORDER BY created_at DESC LIMIT $1`, in.Limit)
			if e != nil {
				return e
			}
			defer rows.Close()
			for rows.Next() {
				var id uuid.UUID
				var fn, mt string
				var sz int64
				var ts any
				if rows.Scan(&id, &fn, &mt, &sz, &ts) == nil {
					items = append(items, map[string]any{"id": id, "filename": fn, "mime_type": mt, "size_bytes": sz, "created_at": ts})
				}
			}
			return nil
		})
		return map[string]any{"total": len(items), "attachments": items}, err

	default:
		return nil, fmt.Errorf("unknown tool: %s", name)
	}
}

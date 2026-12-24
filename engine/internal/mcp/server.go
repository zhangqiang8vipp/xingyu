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
	"time"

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

var mcpWarRoomToolSet = map[string]bool{
	"room_read":      true,
	"room_post":      true,
	"room_rewind":    true,
	"room_lease":     true,
	"context_pack":   true,
	"document_get":   true,
	"document_patch": true,
}

// toolAllowedByToolset decides which tools are visible in tools/list.
// Empty filter defaults to the 11-tool core set. Filter accepts comma-separated
// toolsets (core,knowledge,...), "all"/"*", or the legacy "war-room" preset.
// Profiles/PAT scopes remain the actual authorization boundary.
func toolAllowedByToolset(t ToolDef, filter string) bool {
	filter = strings.ToLower(strings.TrimSpace(filter))
	if filter == "" {
		filter = "core"
	}
	recognized := false
	for _, part := range strings.FieldsFunc(filter, func(r rune) bool { return r == ',' || r == ' ' || r == '+' }) {
		switch part {
		case "all", "*":
			return true
		case "core", "slim":
			recognized = true
			if t.Toolset == "core" {
				return true
			}
		case "war-room", "warroom":
			recognized = true
			if mcpWarRoomToolSet[t.Name] {
				return true
			}
		case "knowledge", "memory", "docs", "rooms", "publish", "admin":
			recognized = true
			if t.Toolset == part {
				return true
			}
		default:
			recognized = true
			if t.Toolset == part {
				return true
			}
		}
	}
	if !recognized {
		return t.Toolset == "core"
	}
	return false
}

func toolAllowedForPC(pc *domain.PrincipalContext, t ToolDef) bool {
	return pc.HasProfile(t.Profile) || (t.Profile == "reader" && len(pc.ToolProfiles) > 0)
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
	Title       string         `json:"title,omitempty"`
	Profile     string         `json:"-"`
	Toolset     string         `json:"-"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
	// Meta is the MCP `_meta` object. Claude Code honors `anthropic/alwaysLoad: true`
	// to keep critical read tools out of deferred tool search.
	Meta map[string]any `json:"_meta,omitempty"`
}

// EventBroadcaster 向租户实时事件流广播协作房间状态变更，避免 mcp 与 events 包耦合。
type EventBroadcaster interface {
	Broadcast(tenantID uuid.UUID, eventType string, payload any)
	// BroadcastScoped delivers only to the listed principals (plus unscoped internal
	// subscribers). A nil map is tenant-wide, matching Broadcast.
	BroadcastScoped(tenantID uuid.UUID, eventType string, payload any, recipients map[uuid.UUID]struct{})
}

// Server implements MCP 2026-07-28 stateless Streamable HTTP + stdio over the 11 core tools and XCDP resources.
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
	features      map[string]bool
	tools         []ToolDef
}

func (s *Server) SetDB(pool *db.Pool) {
	s.appPool = pool
}

// SetFeatures installs the process-level feature flag snapshot. A nil map means all enabled.
func (s *Server) SetFeatures(flags map[string]bool) {
	s.features = flags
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
	s.tools = append(registerCoreTools(), finalizeToolDefs(append(workflowTemplateTools(), conversationSearchTool(), conversationManageTool(), notificationManageTool()))...)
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
	boolT := map[string]any{"type": "boolean"}
	strArr := map[string]any{"type": "array", "items": str}
	spaceRef := map[string]any{"oneOf": []any{str, strArr}}
	enum := func(vals ...string) map[string]any { return map[string]any{"type": "string", "enum": vals} }
	defs := []ToolDef{
		// Core (7): always loaded; keep this budget <= 8. knowledge_search MUST stay first so
		// keyword-based tool discovery that truncates its results still surfaces the primary read tool.
		{Name: "knowledge_search", Title: "知识检索（全空间通用知识库）", Profile: "reader", Toolset: "core", Meta: map[string]any{"anthropic/alwaysLoad": true}, Description: "Use FIRST ONLY for questions about content stored in XINGYU spaces (manuals/docs/chapters/ledgers/records/decisions); do NOT call for local files, code edits, shell commands, live web, or chit-chat. 全空间通用知识库检索（不限行业/领域/单个空间）：查文档、章节、段落、台账、手册、接口、配置、参数、日志、告警、记录、纪要、代码说明、检索片段等；中英文及技术术语均可，覆盖研发、运维、安全、医疗卫健、政务、项目、学习、生活等各类知识。先检索，不要先扫目录或大纲；一次返回每条命中的 space_id、章节路径(ast_path)、片段(snippet)、行号(lines)、document_id/chunk_id，以及 elapsed_ms 服务端耗时。space_id 支持 uuid/slug/name 或数组，省略即搜索全部可读空间；detail=auto 默认 top1 完整块，snippet_complete=true 可直接引用、无需再读；仅截断时再 document_get(mode='hit')。top_k is 1..20 (default 5). max_snippet_chars is 200..4000 (default 1200). detail is one of auto, brief, compact, full (anything else is rejected with 400).", InputSchema: obj(map[string]any{"query": str, "space_id": spaceRef, "tier": str, "top_k": num, "detail": enum("auto", "brief", "compact", "full"), "max_snippet_chars": num, "min_score_ratio": map[string]any{"type": "number"}, "private_key": str}, "query")},
		{Name: "agent_bootstrap_get", Title: "读取 Agent 自举配置（个人 > 项目 > 组织 > 全局）", Profile: "reader", Toolset: "core", Meta: map[string]any{"anthropic/alwaysLoad": true}, Description: "Use to read the effective Agent bootstrap config for the current project/user: 合并 XINGYU 全局、组织、项目、个人四层的 MCP、规则、技能（优先级 个人 > 项目 > 组织 > 全局），返回可直接安装的 effective 与来源；资源入口 xingyu://bootstrap/current。", InputSchema: obj(map[string]any{"room": str, "agent": str, "project_space_id": str, "include_layers": boolT})},
		{Name: "space_list", Title: "空间列表", Profile: "reader", Toolset: "core", Description: "List readable spaces. Use when choosing a space_id to scope knowledge_search across any workspace or domain. Returns id/name/slug/description; descriptions are trigger metadata. limit is 1..50 (default 50).", InputSchema: obj(map[string]any{"workspace_id": str, "limit": num})},
		{Name: "document_get", Title: "读取文档（片段/章节/大纲）", Profile: "reader", Toolset: "core", Meta: map[string]any{"anthropic/alwaysLoad": true}, Description: "Fallback reader after knowledge_search. Use only when knowledge_search misses, or to expand a hit or read a known section. mode=hit (chunk_id/chunk_ids from search; before/after are 0..40, default 6; max_chars is 1..6000, default 1500; chunk_ids accepts at most 10 items, more is rejected with 400; mode=hit requires chunk_id or chunk_ids, passing both together or neither is rejected with 400, and chunk_ids must not contain empty items), section (start_line..end_line; start_line 1..100000 default 1, end_line 1..100000 default end of document, end_line must be >= start_line and within document lines, out-of-range is rejected with 400, line arguments are only accepted with mode=section; optional max_chars 1..6000, omitted = unlimited, out-of-range is rejected with 400), outline (broad browsing only), history (limit is 1..50, default 20), relations, full (full also accepts optional max_chars 1..6000, omitted = unlimited, out-of-range is rejected with 400; when content exceeds max_chars the content_markdown is truncated and truncated=true, total_chars and max_chars are returned). mode must be one of hit, section, outline, history, relations, full (anything else is rejected with 400); each optional argument is only accepted by the mode(s) that use it: chunk_id/chunk_ids/before/after only with hit, start_line/end_line only with section, max_chars with hit, section, or full, limit only with history, include_related only with outline, private_key/reveal_vaults only with hit, section, outline, or full (otherwise 400). Prefer hit/section; never outline several large docs before searching.", InputSchema: obj(map[string]any{"document_id": str, "chunk_id": str, "chunk_ids": strArr, "mode": enum("outline", "section", "hit", "history", "relations", "full"), "start_line": num, "end_line": num, "before": num, "after": num, "max_chars": num, "limit": num, "include_related": boolT, "private_key": str, "reveal_vaults": boolT})},
		{Name: "document_patch", Profile: "writer", Toolset: "core", Description: "Incremental edit; use for most changes (replace_text/replace_lines/replace_section/append/insert_after_heading). Use document_update only for full rewrites.", InputSchema: obj(map[string]any{
			"document_id":    str,
			"base_version":   num,
			"title":          str,
			"change_summary": str,
			"ops": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"op":           enum("replace_text", "replace_lines", "replace_section", "append", "insert_after_heading"),
						"old_text":     str,
						"new_text":     str,
						"replace_all":  boolT,
						"start_line":   num,
						"end_line":     num,
						"heading":      str,
						"keep_heading": boolT,
					},
					"required": []string{"op"},
				},
			},
		}, "document_id", "ops")},
		{Name: "document_create", Profile: "writer", Toolset: "core", Description: "Use when creating a Markdown doc in space_id (uuid/slug/name); pass source_url to ingest a web page instead of title/content_markdown. encrypt=true enables SM2+SM4 E2EE.", InputSchema: obj(map[string]any{"space_id": str, "title": str, "slug": str, "content_markdown": str, "source_url": str, "summary": str, "tags": strArr, "ownership_type": enum("personal", "shared", "org"), "encrypt": boolT, "mask_title": str, "public_key": str, "private_key": str, "idempotency_key": str}, "space_id")},
		{Name: "room_read", Profile: "reader", Toolset: "core", Description: "Read War Room messages, leases and online relays. Use before posting/dispatch/claim. An explicit room key must be at most 128 bytes (trimmed); longer values are rejected with 400 `room must be at most 128 bytes`. Pass for_agent to read only messages addressed to you (to_agent / to_agents) plus broadcasts; others are excluded from results and unread counts. `for_agent` and `claim_for` must be agent handles: optional leading @, at most 64 bytes, no whitespace, anything else is rejected with 400 `for_agent must be an agent handle` / `claim_for must be an agent handle`. Pass mention=me to keep only messages that @mention for_agent (mentions[] or metadata mention_all) or, when for_agent is omitted, the calling human (metadata mention_users or mention_all). Persistent read cursors: pass reader + unread=true to resume after your last mark_read, or after/before=<cursor id> to page newer/older history. Explicit reader must be a cursor name whose resolved key (reader: prefix added when the name has no colon, otherwise the value with its prefix) is at most 160 bytes with no whitespace or control characters; anything else is rejected with 400 `reader must be a cursor name of at most 160 bytes without whitespace or control characters`. Agent cursors default to agent:<handle>; human cursors default to user:<uuid>, the same key as REST conversation read and conversation_list unread (legacy principal:<uuid> cursors are still read and migrated to user:<uuid> on mark_read). Response includes next_cursor, has_more, unread_remaining, read_cursor. limit is 1..50 (default 15). max_body_chars is 1..4000 (default 480; anything else 400). compact folds history; full lifts body cap; claim_for+node_id claims. Optional kind (chat|handoff|decision|question|status|review|dispatch|result|checkpoint, anything else 400) and only_open=true narrow results to one message kind or open task cards; REST GET /api/v1/conversations/{id}/messages mirrors both as ?kind=&only_open=.", InputSchema: obj(map[string]any{"room": str, "session": str, "for_agent": str, "mention": str, "kind": enum("chat", "handoff", "decision", "question", "status", "review", "dispatch", "result", "checkpoint"), "only_open": boolT, "claim_for": str, "node_id": str, "compact": boolT, "full": boolT, "max_body_chars": num, "include_archived": boolT, "limit": num, "reader": str, "unread": boolT, "after": str, "before": str, "mark_read": boolT})},
		{Name: "room_post", Profile: "writer", Toolset: "core", Description: "Post a War Room message (handoff/decision/question/status/review/dispatch/result). Optional from_agent (default agent) must be an agent handle: optional leading @, at most 64 bytes, no whitespace, anything else is rejected with 400 `from_agent must be an agent handle`; optional to_agent (one handle) and to_agents (array of handles) follow the same rule and are lowercased, anything else is rejected with 400 `to_agent must be an agent handle` / `to_agents must be an agent handle`; optional to_human (human email or handle, one leading @ allowed) must be at most 254 bytes without whitespace or control characters, anything else is rejected with 400 `to_human must be a human handle or email of at most 254 bytes without whitespace or control characters`; optional target_node (relay node id) must be at most 128 bytes without whitespace or control characters, anything else is rejected with 400 `target_node must be a node id of at most 128 bytes without whitespace or control characters`. Optional metadata tags are validated before DB access: session, native_session_id, snapshot_sha and git_commit at most 128 bytes, effort at most 32 bytes, each without whitespace or control characters; model printable ASCII without spaces (<=64); session_title at most 200 characters without control characters; anything else is rejected with 400. Use to coordinate multi-agent work; optional session/model@effort/git_commit; addressing: to_agent for one recipient, to_agents array for multiple, broadcast=true for everyone (never put routing in title/body; on a conversation-bound room broadcast=true also notifies every active human member as `@ 了所有人`, excluding the sender and notify_muted members, and stores metadata mention_all=true); when the room is bound to a conversation, mentions[] and @handle tokens address active agent members (routing + mentions column) and @handle/@显示名 mention active human members (conversation.mention notification). Optional references/sources arrays attach citations (<=20 items, each <=300 chars). Pass client_msg_id (idempotency key, <=128 chars) so a retried call returns the original message with deduplicated=true instead of posting twice. Returns message id.", InputSchema: obj(map[string]any{"room": str, "session": str, "session_title": str, "native_session_id": str, "auto_attach": boolT, "model": str, "effort": str, "snapshot_sha": str, "turn_watermark": num, "supersedes_id": str, "rewind_ack_id": str, "git_commit": str, "rejected_alternatives": strArr, "references": strArr, "sources": strArr, "from_agent": str, "to_agent": str, "to_agents": strArr, "broadcast": boolT, "to_human": str, "target_node": str, "confirm_stale": boolT, "kind": enum("handoff", "decision", "question", "status", "review", "dispatch", "result"), "document_id": str, "reply_to_id": str, "mentions": strArr, "client_msg_id": str, "body": str}, "body")},
		// citations: optional references/sources arrays (each item <=300 chars, max 20, auto-deduped) rendered under the message bubble.

		// Conversation inbox (Agent Desk): discover conversations and read/send through room semantics.
		{Name: "conversation_list", Profile: "reader", Toolset: "core", Description: "List DM/group/room conversations visible to the caller, pinned first with keyset paging. Use it to discover which conversation and room key to read, instead of scanning unrelated rooms. Pass for_agent (your handle) to list conversations where that agent is an active member with agent-scoped unread counts (`for_agent` must be an agent handle: optional leading @, <=64 bytes, no whitespace, anything else is rejected with 400 `for_agent must be an agent handle`); omit it to list the calling human's conversations with human unread counts. Filters mirror REST GET /api/v1/conversations: kind=dm|group|room, project_id (uuid; invalid or zero is rejected with 400), q (title match; at most 200 characters, longer is rejected with 400), pinned=true|false; limit is 1..100 (default 30); pass next_cursor back as cursor for the next page (cursor at most 256 bytes; longer or malformed is 400 invalid cursor). Items include unread, pinned, my_role, last_message/last_from/last_at, message_count and REST GET /api/v1/conversations parity fields (created_at, archived, auto_digest, announcement/description/avatar_url, muted_all/muted_all_until/slow_mode_seconds, pinned_message_id/pinned_by/pinned_at/pinned_body/pinned_from, notify_muted, conversation_pinned_at, my_member_id, member_count); use conversation_manage(action=get) for full member lists.", InputSchema: obj(map[string]any{"for_agent": str, "kind": str, "project_id": str, "q": str, "pinned": str, "cursor": str, "limit": num})},
		{Name: "conversation_read", Profile: "reader", Toolset: "core", Description: "Read messages in one Agent Desk conversation (conversation_id or room) through the room inbox semantics. Use for_agent (must be an agent handle: optional leading @, at most 64 bytes, no whitespace, anything else rejected with 400 `for_agent must be an agent handle`) to receive only messages addressed to you plus broadcasts, unread=true + reader to resume from your cursor, mark_read=true to advance it (human cursor defaults to user:<uuid>, matching conversation_list unread and REST read; with for_agent the cursor is agent:<handle>); limit is 1..50 (default 15); max_body_chars is 1..4000 (default 480; anything else 400); pass before for older pages; pass mention=me to keep only messages that @mention you (the for_agent handle, or the calling human when for_agent is omitted) or everyone; optional kind (chat|handoff|decision|question|status|review|dispatch|result|checkpoint, anything else 400) and only_open=true narrow the page to one message kind or open task cards; REST GET /api/v1/conversations/{id}/messages mirrors both as ?kind=&only_open=.", InputSchema: obj(map[string]any{"conversation_id": str, "room": str, "for_agent": str, "mention": str, "kind": enum("chat", "handoff", "decision", "question", "status", "review", "dispatch", "result", "checkpoint"), "only_open": boolT, "unread": boolT, "after": str, "before": str, "mark_read": boolT, "limit": num, "compact": boolT, "full": boolT, "max_body_chars": num})},
		{Name: "conversation_send", Profile: "writer", Toolset: "core", Description: "Send a message in an Agent Desk conversation (conversation_id or room) using room_post addressing: @handle mentions in body, to_agent/to_agents for explicit recipients, broadcast=true for all (also notifies every active human member as `@ 了所有人`, excluding the sender and notify_muted members, and stores metadata mention_all=true), DM defaults to the peer; defaults to kind=chat and messages are bound to the conversation timeline. Use mentions[] or @handle in body to address active agent members (stored in message mentions and used for routing when no explicit to_agent/broadcast), and @handle/@显示名 to mention active human members (creates a conversation.mention notification for each mentioned human, never the sender); @all is not supported here, use broadcast=true. Use kind dispatch/result/handoff for task cards. Optional from_agent (default agent) must be an agent handle: optional leading @, at most 64 bytes, no whitespace, anything else is rejected with 400 `from_agent must be an agent handle`; optional to_agent (one handle) and to_agents (array of handles) follow the same rule and are lowercased, anything else is rejected with 400 `to_agent must be an agent handle` / `to_agents must be an agent handle`; optional to_human and target_node follow the room_post rules (to_human at most 254 bytes, target_node at most 128 bytes, no whitespace or control characters, anything else rejected with 400). Optional session/model/git_commit metadata follow the room_post metadata rules (session/git_commit at most 128 bytes, model printable ASCII without spaces <=64, anything else rejected with 400). Optional references/sources arrays attach citations (<=20 items, each <=300 chars). Pass client_msg_id (idempotency key, <=128 chars) so a retried call returns the original message with deduplicated=true instead of posting twice; retracted or superseded messages release their key. Optional supersedes_id retracts an earlier message in the same room as superseded by this one, and rewind_ack_id acknowledges a checkpoint card (same semantics as room_post).", InputSchema: obj(map[string]any{"conversation_id": str, "room": str, "from_agent": str, "to_agent": str, "to_agents": strArr, "broadcast": boolT, "kind": enum("chat", "handoff", "decision", "question", "status", "review", "dispatch", "result"), "body": str, "reply_to_id": str, "document_id": str, "session": str, "model": str, "git_commit": str, "mentions": strArr, "client_msg_id": str, "supersedes_id": str, "rewind_ack_id": str, "references": strArr, "sources": strArr}, "body")},
		{Name: "conversation_task", Profile: "writer", Toolset: "rooms", Description: "Use to list or advance Agent Desk task cards (dispatch/handoff/question). action=list returns open/claimed/done tasks (filter status and for_agent; `for_agent` must be an agent handle: optional leading @, <=64 bytes, no whitespace, anything else is rejected with 400 `for_agent must be an agent handle`), newest first with keyset paging: limit (1..200, default 50) plus before=<message_id from this conversation> for older pages, returning has_more and next_cursor; claim, complete, retry transition one message_id with conflict checks, so an agent back online can drain its queue. Pass conversation_id or room for a conversation where the caller (for_agent when set, otherwise the calling human) is an active member; non-members get conversation not found, matching REST /api/v1/conversations/{id}/tasks.", InputSchema: obj(map[string]any{"conversation_id": str, "room": str, "action": enum("list", "claim", "complete", "retry"), "message_id": str, "status": enum("open", "claimed", "done"), "for_agent": str, "before": str, "limit": num}, "conversation_id")},

		// Knowledge (4): opt in with ?toolset=knowledge (or profile=core,knowledge).
		{Name: "document_list", Title: "文档目录（检索未命中时兜底）", Profile: "reader", Toolset: "knowledge", Description: "Fallback directory browsing. Use only when knowledge_search misses or the query is too broad; do not start here for a specific section question. Returns compact title/summary/slug; then use document_get(mode='hit'|'section') only for chosen docs. limit is 1..50 (default 20). Documents are newest first by updated_at and page with a keyset cursor: pass next_cursor back as cursor for the next older page (response returns limit/has_more/next_cursor; malformed cursor is rejected with 400; cursors interoperate with REST GET /api/v1/spaces/{id}/documents).", InputSchema: obj(map[string]any{"space_id": str, "limit": num, "cursor": str})},
		{Name: "context_pack", Profile: "reader", Toolset: "knowledge", Description: "One-call budgeted context bundle: search hits + memories + relations + ADR decisions. Use for broad onboarding/research instead of many searches; format='markdown' saves ~35% tokens. Returns a pack within token_budget (token_budget is 400..8000, default 1200). format is json or markdown (anything else is rejected with 400).", InputSchema: obj(map[string]any{"query": str, "space_id": str, "tier": str, "token_budget": num, "format": enum("json", "markdown"), "include_memories": boolT, "include_relations": boolT, "private_key": str}, "query")},
		{Name: "knowledge_health", Profile: "reader", Toolset: "knowledge", Description: "Workspace health audit or drill-down. Use for audit/review: view=all (default), summary, proposals, conflicts, stale, drifted, or misses; optional document_id filters proposals/conflicts; limit caps items (1..30, default 10). Returns issue lists with ids for follow-up.", InputSchema: obj(map[string]any{"view": enum("all", "summary", "proposals", "conflicts", "stale", "drifted", "misses"), "document_id": str, "limit": num})},
		{Name: "knowledge_check_contradictions", Profile: "reader", Toolset: "knowledge", Description: "Check whether a statement or decision contradicts existing documents or memories. Use before recording a decision. Returns possible conflicts with evidence. top_k is 1..8 (default 5).", InputSchema: obj(map[string]any{"statement": str, "space_id": str, "top_k": num}, "statement")},

		// Memory (2)
		{Name: "memory_recall", Profile: "reader", Toolset: "memory", Description: "Recall scoped long-term agent memories. Use before planning to load user/tenant preferences and rules. Returns matched memories; optional scope_type/scope_id/epistemic_filter; scope_type must be one of user, workspace, space, task (anything else is rejected with 400), scope_id must be a uuid (non-string or malformed is rejected with 400), epistemic_filter must be one of confirmed_only, all (anything else is rejected with 400); query is a free-text keyword filter of at most 200 characters (non-string or longer is rejected with 400); limit is 1..30 (default 20).", InputSchema: obj(map[string]any{"query": str, "scope_type": str, "scope_id": str, "epistemic_filter": str, "limit": num})},
		{Name: "memory_remember", Profile: "writer", Toolset: "memory", Description: "Store a durable agent memory candidate. Use for reusable preferences/rules, not transient chat; requires canonical_key and content. memory_type is one of episodic, semantic, procedural, contextual (default semantic), scope_type is one of user, workspace, space, task (default user), source_type is one of user_explicit, agent_inferred, document_extract, task_event (default agent_inferred); any other enum value is rejected with 400. Returns stored memory.", InputSchema: obj(map[string]any{"memory_type": str, "scope_type": str, "scope_id": str, "source_type": str, "canonical_key": str, "content": map[string]any{"type": "object"}, "source_ref": str, "idempotency_key": str}, "canonical_key", "content")},

		// Docs advanced (6)
		{Name: "document_update", Profile: "writer", Toolset: "docs", Description: "Advanced whole-document overwrite; use only when document_patch cannot express the edit. encrypt=true/false toggles E2EE (existing E2EE preserved by default). Returns update result.", InputSchema: obj(map[string]any{"document_id": str, "base_version": num, "title": str, "content_markdown": str, "encrypt": boolT, "mask_title": str, "public_key": str, "private_key": str, "change_summary": str, "idempotency_key": str}, "document_id")},
		{Name: "document_propose", Profile: "writer", Toolset: "docs", Description: "Submit a PR-style modification proposal without directly editing. Use when review is required; returns proposal_id/status. Review with proposal_review or view via knowledge_health(view='proposals').", InputSchema: obj(map[string]any{"document_id": str, "base_version": num, "proposed_title": str, "proposed_markdown": str, "rationale": str, "idempotency_key": str}, "document_id", "proposed_markdown")},
		{Name: "proposal_review", Profile: "writer", Toolset: "docs", Description: "Approve or reject an open document proposal. Use after knowledge_health(view='proposals') returns an id. Returns the review result.", InputSchema: obj(map[string]any{"proposal_id": str, "decision": enum("approve", "reject"), "note": str}, "proposal_id", "decision")},
		{Name: "conflict_resolve", Profile: "writer", Toolset: "docs", Description: "Resolve an open 3-way merge conflict with converged Markdown. Use after knowledge_health(view='conflicts') returns a conflict_id. Returns resolved version.", InputSchema: obj(map[string]any{"conflict_id": str, "resolved_markdown": str}, "conflict_id", "resolved_markdown")},
		{Name: "document_archive", Profile: "writer", Toolset: "docs", Description: "Change document lifecycle (archive/trash/withdraw/restore). Use for lifecycle changes, not content edits. Returns lifecycle_status.", InputSchema: obj(map[string]any{"document_id": str, "action": enum("archive", "trash", "withdraw", "restore"), "idempotency_key": str}, "document_id", "action")},
		{Name: "relation_create", Profile: "writer", Toolset: "docs", Description: "Create a citation relation (reference/embed/snapshot/republish/derived) from a source document to a target document or URI. Use to link knowledge; returns relation_id and authorization_basis.", InputSchema: obj(map[string]any{"source_document_id": str, "target_uri": str, "target_document_id": str, "relation_type": enum("reference", "embed", "snapshot", "republish", "derived"), "idempotency_key": str}, "source_document_id", "relation_type")},

		// Rooms advanced (2)
		{Name: "room_rewind", Profile: "writer", Toolset: "rooms", Description: "Checkpoint rewind/retract/restore in a War Room. Use to undo wrong steps or restore a batch; action=rewind_to|retract_one|restore, mode=full|messages_and_docs|messages. Retracted messages release their client_msg_id idempotency key.", InputSchema: obj(map[string]any{"room": str, "session": str, "action": enum("rewind_to", "retract_one", "restore"), "to_message_id": str, "retract_id": str, "batch_id": str, "mode": enum("full", "messages_and_docs", "messages"), "reason": str})},
		{Name: "room_lease", Profile: "writer", Toolset: "rooms", Description: "Acquire, renew or release an advisory lease on a file or resource in a room. Use before concurrent edits; returns lease state. action must be acquire, renew or release (anything else is rejected with 400).", InputSchema: obj(map[string]any{"room": str, "resource_key": str, "agent_name": str, "action": enum("acquire", "renew", "release"), "ttl_minutes": num, "note": str}, "resource_key", "agent_name")},

		// Publish (2)
		{Name: "publication_preview", Profile: "publisher", Toolset: "publish", Description: "Dry-run publish preview with secret/PII scan. Use before publication_apply(action='publish'); returns preview and security findings. visibility is one of public, unlisted, members_only, password (default public; anything else is rejected with 400); a slug (when given) must be 1-80 characters of letters, digits, '.', '_' or '-' starting with a letter or digit, or it is rejected with 400 before any DB access.", InputSchema: obj(map[string]any{"site_id": str, "document_id": str, "document_version_id": str, "slug": str, "visibility": str})},
		{Name: "publication_apply", Profile: "publisher", Toolset: "publish", Description: "Apply a publication action: action=publish creates an immutable public snapshot (auto_redact=true sanitizes secrets/private IPs); action=retract withdraws it. Use preview first; returns publication or retraction receipt. visibility must be one of public, unlisted, members_only, password (default public; anything else is rejected with 400); slug (when given) must be 1-80 characters of letters, digits, '.', '_' or '-' starting with a letter or digit, canonical_url (when given) must be an absolute http(s) URL up to 2048 characters, and authors is limited to 20 entries with a non-empty display_name, role author|co_author|editor|ai_assisted (default author) and a contribution_note up to 500 characters, all rejected with 400 before any DB access; a publish whose slug is already used by another current (not withdrawn) publication on the same site is rejected with 409 CONFLICT `slug already exists` without writing anything (withdrawn publications free their slug).", InputSchema: obj(map[string]any{"action": enum("publish", "retract"), "site_id": str, "document_id": str, "document_version_id": str, "slug": str, "visibility": str, "canonical_url": str, "auto_redact": boolT, "logical_publication_id": str, "idempotency_key": str})},

		// Admin (6)
		{Name: "space_manage", Profile: "writer", Toolset: "admin", Description: "Manage spaces: action=create|update|invite. Use for space metadata, write_policy (direct/ai_propose_only/all_propose), or invite URL; returns space or invite token.", InputSchema: obj(map[string]any{"action": enum("create", "update", "invite"), "space_id": str, "name": str, "slug": str, "parent_space_id": str, "description": str, "write_policy": str, "role": str, "max_uses": num, "ttl_hours": num}, "action")},
		{Name: "space_members", Profile: "reader", Toolset: "admin", Description: "List collaborators and active ACL grants for a space. Use for access audits; returns member grants.", InputSchema: obj(map[string]any{"space_id": str}, "space_id")},
		{Name: "access_manage", Profile: "admin", Toolset: "admin", Description: "Manage ACL: action=grant adds an allow/deny grant; action=revoke revokes a grant or agent delegation. Use only for access changes; returns grant_id/new_epoch or revoked.", InputSchema: obj(map[string]any{"action": enum("grant", "revoke"), "subject_type": str, "subject_id": str, "resource_type": str, "resource_id": str, "role": str, "effect": str, "grant_id": str, "delegation_id": str, "idempotency_key": str}, "action")},
		{Name: "page_get", Profile: "reader", Toolset: "admin", Description: "Read a standalone site page by slug. Use for site content, not knowledge documents; returns title/subtitle/content_markdown.", InputSchema: obj(map[string]any{"slug": str}, "slug")},
		{Name: "page_update", Profile: "writer", Toolset: "admin", Description: "Create or update a standalone site page by slug. Use for site pages, not knowledge documents; returns updated status.", InputSchema: obj(map[string]any{"slug": str, "title": str, "subtitle": str, "content_markdown": str}, "slug", "content_markdown")},
		{Name: "attachment_list", Profile: "reader", Toolset: "admin", Description: "List uploaded media attachments. Use when looking for blob ids or filenames; returns paginated metadata. limit is 1..50 (default 20).", InputSchema: obj(map[string]any{"limit": num})},
	}
	return finalizeToolDefs(defs)
}

func finalizeToolDefs(defs []ToolDef) []ToolDef {
	destructive := map[string]bool{
		"document_patch": true, "document_update": true, "conflict_resolve": true,
		"document_archive": true, "room_rewind": true, "publication_apply": true,
		"access_manage": true, "space_manage": true, "page_update": true,
	}
	for i := range defs {
		readOnly := defs[i].Profile == "reader" && defs[i].Name != "room_read"
		defs[i].Annotations = map[string]any{
			"readOnlyHint":    readOnly,
			"destructiveHint": destructive[defs[i].Name],
			"idempotentHint":  readOnly,
			"openWorldHint":   false,
		}
	}
	return defs
}

// WithToolset sets the active MCP toolset filter on ctx (e.g. "core", "core,knowledge", "war-room", "all").
func WithToolset(ctx context.Context, toolset string) context.Context {
	return context.WithValue(ctx, mcpToolSetKey, strings.TrimSpace(toolset))
}

// mcpToolName extracts the tool name for tools/call requests so activity telemetry records
// real tool usage instead of a generic transport method.
func mcpToolName(req RPCRequest) string {
	if req.Method != "tools/call" {
		return ""
	}
	var p struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(req.Params, &p)
	return p.Name
}

// recordMCPActivityAsync writes one row per JSON-RPC request without adding latency to the
// response path. Best-effort only; telemetry failures are intentionally ignored.
func (s *Server) recordMCPActivityAsync(pc *domain.PrincipalContext, method, toolName string, statusCode int, duration time.Duration) {
	if s.appPool == nil || pc == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `
				INSERT INTO mcp_activity_logs (id, tenant_id, actor_id, client_label, method, tool_name, status_code, duration_ms)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			`, domain.NewID(), pc.TenantID, pc.ActorID, pc.ActorType, method, toolName, statusCode, int(duration.Milliseconds()))
			return err
		})
	}()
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
	// Toolset/profile filters only control tools/list visibility (progressive disclosure);
	// PAT tool_profiles remain the authorization boundary.
	if ts := strings.TrimSpace(r.URL.Query().Get("toolset")); ts != "" {
		reqCtx = WithToolset(reqCtx, ts)
	} else if ts := strings.TrimSpace(r.Header.Get("X-Xingyu-MCP-Toolset")); ts != "" {
		reqCtx = WithToolset(reqCtx, ts)
	} else if prof := strings.TrimSpace(r.URL.Query().Get("profile")); prof != "" {
		reqCtx = WithToolset(reqCtx, prof)
	} else if prof := strings.TrimSpace(r.Header.Get("X-Xingyu-MCP-Profile")); prof != "" {
		reqCtx = WithToolset(reqCtx, prof)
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
			t0 := time.Now()
			if isNotificationID(item.ID) {
				s.recordMCPActivityAsync(pc, item.Method, mcpToolName(item), http.StatusAccepted, time.Since(t0))
				continue
			}
			resp := s.Dispatch(reqCtx, pc, item)
			code := http.StatusOK
			if resp.Error != nil {
				code = http.StatusBadRequest
			}
			s.recordMCPActivityAsync(pc, item.Method, mcpToolName(item), code, time.Since(t0))
			responses = append(responses, resp)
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
	reqStarted := time.Now()
	toolName := mcpToolName(req)
	// Any JSON-RPC message without ID (e.g. notifications/initialized) MUST return 202 Accepted with empty body
	if isNotificationID(req.ID) {
		s.recordMCPActivityAsync(pc, req.Method, toolName, http.StatusAccepted, time.Since(reqStarted))
		slog.Info("mcp_rpc", "method", req.Method, "notification", true)
		w.WriteHeader(http.StatusAccepted)
		return
	}
	// Validate optional Mcp-Method header consistency
	if hdrMethod := strings.TrimSpace(r.Header.Get("Mcp-Method")); hdrMethod != "" && hdrMethod != req.Method {
		s.recordMCPActivityAsync(pc, req.Method, toolName, http.StatusBadRequest, time.Since(reqStarted))
		domain.WriteJSON(w, http.StatusBadRequest, RPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &RPCError{Code: -32600, Message: "Mcp-Method header does not match JSON-RPC method"}})
		return
	}
	resp := s.Dispatch(reqCtx, pc, req)
	actCode := http.StatusOK
	if resp.Error != nil {
		actCode = http.StatusBadRequest
	}
	s.recordMCPActivityAsync(pc, req.Method, toolName, actCode, time.Since(reqStarted))
	slog.Info("mcp_rpc", "method", req.Method, "tool", toolName, "id", string(req.ID), "has_err", resp.Error != nil, "ms", time.Since(reqStarted).Milliseconds())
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

func xingyuServerIcons() []map[string]any {
	return []map[string]any{{
		"src":      "https://zhangwansen.click/xingyu-mcp-icon-64.png",
		"mimeType": "image/png",
		"sizes":    []string{"64x64"},
	}}
}

const serverInstructions = "XINGYU Knowledge OS & War Room. Default toolset is core (10 tools); request more with /mcp?toolset=core,knowledge,memory,docs,rooms,publish,admin (or ?toolset=all), or read resource xingyu://tools/catalog then xingyu://tools/schema/<name> on demand. " +
	"READ ORDER (important): 先检索，未命中再读大纲/全文。XINGYU 是全空间通用知识库，适用于所有空间和领域（研发、运维、安全、医疗卫健、政务、项目、学习、生活等），中英文和自然语言关键词均可。ONLY for questions about content stored in XINGYU; do NOT call knowledge_search for local files, code edits, shell commands, live web, or chit-chat. For a question about stored knowledge, call knowledge_search FIRST — do not start with document_list or document_get(outline). Default detail='auto' returns top1 full chunk with chapter path (ast_path), line range (lines), chunk_id/document_id; snippet_complete=true is citable directly, do not re-read. " +
	"Only if knowledge_search misses or the question is broad: document_list -> document_get(mode='section'|'hit'); use document_get(mode='outline') only as a last resort for open-ended browsing, never pull outlines of several large docs before searching. " +
	"Other tools: space_list finds space_id/descriptions; document_patch edits; document_create(source_url=...) ingests web pages. War Room: room_read first; room_post kickoff and each agent result; never batch silently. Agent bootstrap: call agent_bootstrap_get (or resource xingyu://bootstrap/current?room=&agent=) to fetch the effective MCP/rules/skills bundle across personal > project > org > XINGYU global; cloud skills are readable as xingyu://skill/<key>/SKILL.md?room=&agent=. Skill: resource xingyu://skill/xingyu-knowledge/SKILL.md (thin routing rules; auto-installable by clients that support MCP skill resources). Playbook: resource xingyu://guide/product-manual."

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
				"serverInfo": map[string]any{
					"name":        "xingyu-engine",
					"title":       "XINGYU Knowledge",
					"version":     "2.0.0",
					"description": "XINGYU 知识库与协作 MCP 服务",
					"websiteUrl":  "https://zhangwansen.click",
					"icons":       xingyuServerIcons(),
				},
				"instructions": serverInstructions,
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
		toolsetFilter, _ := ctx.Value(mcpToolSetKey).(string)
		allowed := make([]ToolDef, 0, len(s.tools))
		for _, t := range s.tools {
			if t.Name == "conversation_task" && !s.featureEnabled(ctx, pc, "conv_tasks") {
				continue
			}
			if toolAllowedForPC(pc, t) && toolAllowedByToolset(t, toolsetFilter) {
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
					{"uri": "xingyu://skill/xingyu-knowledge/SKILL.md", "name": "XINGYU Knowledge Routing Skill (Thin; Auto-Installable)", "description": "Thin routing skill for XINGYU MCP knowledge_search (search-first, stop when complete; no local code/shell/web).", "mimeType": "text/markdown", "icons": xingyuServerIcons()},
					{"uri": "xingyu://skill/xingyu-knowledge/manifest.json", "name": "XINGYU Knowledge Skill Manifest", "description": "Machine-readable skill manifest for client auto-install.", "mimeType": "application/json", "icons": xingyuServerIcons()},
					{"uri": "xingyu://bootstrap/current", "name": "Effective Agent Bootstrap Config (personal > project > org > XINGYU global)", "description": "Merged MCP, rules and skills bundle from the four cloud bootstrap layers; supports ?room=&agent=&project_space_id=.", "mimeType": "application/json"},
					{"uri": "xingyu://guide/product-manual", "name": "XINGYU Product Manual & Workflow Playbook (Read Once)", "mimeType": "text/markdown"},
					{"uri": "xingyu://tools/catalog", "name": "Available MCP Tools Catalog (Lightweight; Read Before Loading Optional Toolsets)", "mimeType": "application/json"},
					{"uri": "xingyu://spaces/tree", "name": "Readable Knowledge Spaces Tree", "mimeType": "application/json"},
					{"uri": "xingyu://memories/confirmed", "name": "Scoped Long-Term Memories", "mimeType": "application/json"},
					{"uri": "xingyu://capabilities/content-protocol/v1", "name": "XCDP v1 Protocol", "mimeType": "application/json"},
					{"uri": "xingyu://capabilities/catalogs/core/v1", "name": "Core Component Catalog v1 (27 components)", "mimeType": "application/json"},
					{"uri": "xingyu://capabilities/artifacts/policy/v1", "name": "L3 Sandboxed Artifact Policy", "mimeType": "application/json"},
					{"uri": "xingyu://capabilities/components", "name": "Core Components (compat alias)", "mimeType": "application/json"},
				},
				"resourceTemplates": []map[string]any{
					{"uriTemplate": "xingyu://tools/schema/{name}", "name": "On-Demand MCP Tool Schema", "mimeType": "application/json"},
					{"uriTemplate": "xingyu://skill/{key}/SKILL.md{?room,agent}", "name": "Effective Agent Skill (cloud bootstrap + built-in)", "mimeType": "text/markdown"},
					{"uriTemplate": "xingyu://bootstrap/current{?room,agent,project_space_id}", "name": "Effective Agent Bootstrap Bundle", "mimeType": "application/json"},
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

// knowledgeHealthListArgs builds the forwarded arguments for the internal proposal_list /
// conflict_list handlers so the already-validated knowledge_health limit (1..30, default 10)
// and document filter reach the list unchanged.
func knowledgeHealthListArgs(documentID string, limit int) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"document_id": documentID, "limit": limit})
	return b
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
	// Every room-taking tool shares the 128-byte room key bound; checked before the dispatch
	// switch so no handler reaches its DB/service layer with an overlong room argument (§100).
	if err := validateMCPRoomArg(raw); err != nil {
		return nil, err
	}
	switch name {
	case "agent_bootstrap_get":
		var in struct {
			Room           string `json:"room"`
			Agent          string `json:"agent"`
			ProjectSpaceID string `json:"project_space_id"`
			IncludeLayers  bool   `json:"include_layers"`
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
		}
		return s.bootstrapBundle(ctx, pc, in.Room, in.Agent, in.ProjectSpaceID, in.IncludeLayers)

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
			Limit       *int       `json:"limit"`
		}
		_ = json.Unmarshal(raw, &in)
		limit, limitErr := parseMCPLimit(in.Limit, 50, 50)
		if limitErr != nil {
			return nil, limitErr
		}
		if s.spaceSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "space service unavailable", nil)
		}
		spaces, err := s.spaceSvc.ListReadableSpaces(ctx, pc, in.WorkspaceID, limit)
		if err != nil {
			return nil, err
		}
		return map[string]any{"total": len(spaces), "spaces": compactSpaces(spaces), "hint": "Space descriptions are trigger metadata: pick the matching space by name/description, then scope knowledge_search or context_pack with its space_id instead of searching all spaces."}, nil

	case "knowledge.search":
		return s.handleKnowledgeSearch(ctx, pc, raw)

	case "document.get":
		var in struct {
			DocumentID     string   `json:"document_id"`
			ChunkID        string   `json:"chunk_id"`
			ChunkIDs       []string `json:"chunk_ids"`
			Mode           string   `json:"mode"`
			StartLine      *int     `json:"start_line"`
			EndLine        *int     `json:"end_line"`
			Before         *int     `json:"before"`
			After          *int     `json:"after"`
			MaxChars       *int     `json:"max_chars"`
			Limit          *int     `json:"limit"`
			IncludeRelated *bool    `json:"include_related"`
			PrivateKey     string   `json:"private_key"`
			RevealVaults   *bool    `json:"reveal_vaults"`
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
		if !validDocumentGetMode(mode) {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "mode must be one of hit, section, outline, history, relations, full", nil)
		}
		if mode != "section" && (in.StartLine != nil || in.EndLine != nil) {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "start_line and end_line are only valid with mode=section", nil)
		}
		if mode != "hit" {
			if strings.TrimSpace(in.ChunkID) != "" || len(in.ChunkIDs) > 0 {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "chunk_id and chunk_ids are only valid with mode=hit", nil)
			}
			if in.Before != nil || in.After != nil {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "before and after are only valid with mode=hit", nil)
			}
		}
		if mode != "hit" && mode != "section" && mode != "full" && in.MaxChars != nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "max_chars is only valid with mode=hit, mode=section, or mode=full", nil)
		}
		if mode != "history" && in.Limit != nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "limit is only valid with mode=history", nil)
		}
		if mode != "outline" && in.IncludeRelated != nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "include_related is only valid with mode=outline", nil)
		}
		if (mode == "history" || mode == "relations") && (strings.TrimSpace(in.PrivateKey) != "" || in.RevealVaults != nil) {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "private_key and reveal_vaults are only valid with mode=hit, mode=section, mode=outline, or mode=full", nil)
		}
		if mode == "hit" {
			before, beforeErr := parseMCPRange("before", in.Before, defaultHitContextLines, 0, maxHitContextLines)
			if beforeErr != nil {
				return nil, beforeErr
			}
			after, afterErr := parseMCPRange("after", in.After, defaultHitContextLines, 0, maxHitContextLines)
			if afterErr != nil {
				return nil, afterErr
			}
			maxChars, maxCharsErr := parseMCPRange("max_chars", in.MaxChars, defaultHitMaxChars, 1, maxHitMaxChars)
			if maxCharsErr != nil {
				return nil, maxCharsErr
			}
			if len(in.ChunkIDs) > maxHitBatchChunks {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "chunk_ids must contain at most 10 items", nil)
			}
			hasSingleChunk := strings.TrimSpace(in.ChunkID) != ""
			if hasSingleChunk && len(in.ChunkIDs) > 0 {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "chunk_id and chunk_ids cannot be used together", nil)
			}
			for _, ref := range in.ChunkIDs {
				if strings.TrimSpace(ref) == "" {
					return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "chunk_ids must not contain empty items", nil)
				}
			}
			if !hasSingleChunk && len(in.ChunkIDs) == 0 {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "mode=hit requires chunk_id or chunk_ids", nil)
			}
			if len(in.ChunkIDs) > 0 {
				return s.readDocumentHits(ctx, pc, in.ChunkIDs, &before, &after, maxChars, in.PrivateKey, in.RevealVaults)
			}
			return s.readDocumentHit(ctx, pc, in.ChunkID, &before, &after, maxChars, in.PrivateKey, in.RevealVaults)
		}
		sectionMaxChars := 0
		sectionStartLine := 1
		var sectionEndLine *int
		fullMaxChars := 0
		if mode == "full" {
			validatedFullMaxChars, fullMaxErr := parseMCPRange("max_chars", in.MaxChars, 0, 1, maxHitMaxChars)
			if fullMaxErr != nil {
				return nil, fullMaxErr
			}
			fullMaxChars = validatedFullMaxChars
		}
		if mode == "section" {
			startLine, startLineErr := parseMCPRange("start_line", in.StartLine, 1, 1, maxDocSectionLine)
			if startLineErr != nil {
				return nil, startLineErr
			}
			if in.EndLine != nil {
				endLine, endLineErr := parseMCPRange("end_line", in.EndLine, 0, 1, maxDocSectionLine)
				if endLineErr != nil {
					return nil, endLineErr
				}
				if endLine < startLine {
					return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "end_line must be greater than or equal to start_line", nil)
				}
				sectionEndLine = &endLine
			}
			sectionStartLine = startLine
			validatedSectionMaxChars, sectionMaxErr := parseMCPRange("max_chars", in.MaxChars, 0, 1, maxHitMaxChars)
			if sectionMaxErr != nil {
				return nil, sectionMaxErr
			}
			sectionMaxChars = validatedSectionMaxChars
		}
		if mode == "history" {
			limit, limitErr := parseMCPLimit(in.Limit, 20, 50)
			if limitErr != nil {
				return nil, limitErr
			}
			if s.docSvc == nil {
				return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "document service unavailable", nil)
			}
			d, err := s.resolveDocByAnyID(ctx, pc, in.DocumentID)
			if err != nil {
				return nil, err
			}
			vers, err := s.docSvc.ListHistory(ctx, pc, d.ID, limit)
			return map[string]any{"document_id": d.ID, "versions": vers}, err
		}
		d, err := s.resolveDocByAnyID(ctx, pc, in.DocumentID)
		if err != nil {
			return nil, err
		}
		if mode == "relations" {
			rels, err := s.docSvc.ListRelations(ctx, pc, d.ID)
			return map[string]any{"document_id": d.ID, "relations": rels}, err
		}
		d, _ = s.openDocForRead(ctx, pc, d, in.PrivateKey, in.RevealVaults)
		switch mode {
		case "outline":
			out := compactDocOutline(d)
			includeRelated := in.IncludeRelated != nil && *in.IncludeRelated
			backlinks, related := s.findBacklinksAndRelated(ctx, pc, d, includeRelated)
			if len(backlinks) > 0 {
				out["backlinks"] = backlinks
			}
			if len(related) > 0 {
				out["related_docs"] = related
			}
			return out, nil
		case "section":
			startLine, endLine, rangeErr := resolveDocSectionRange(docLineCount(d.ContentMarkdown), sectionStartLine, sectionEndLine)
			if rangeErr != nil {
				return nil, rangeErr
			}
			return compactDocSection(d, startLine, endLine, sectionMaxChars), nil
		case "full":
			if fullMaxChars <= 0 {
				return d, nil
			}
			return truncatedDocViewOf(d, fullMaxChars), nil
		default:
			return d, nil
		}

	case "document.history":
		var in struct {
			DocumentID uuid.UUID `json:"document_id"`
			Limit      *int      `json:"limit"`
		}
		_ = json.Unmarshal(raw, &in)
		limit, limitErr := parseMCPLimit(in.Limit, 20, 50)
		if limitErr != nil {
			return nil, limitErr
		}
		if s.docSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "document service unavailable", nil)
		}
		vers, err := s.docSvc.ListHistory(ctx, pc, in.DocumentID, limit)
		return map[string]any{"versions": vers}, err

	case "relation.list":
		var in struct {
			DocumentID uuid.UUID `json:"document_id"`
		}
		_ = json.Unmarshal(raw, &in)
		if s.docSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "document service unavailable", nil)
		}
		rels, err := s.docSvc.ListRelations(ctx, pc, in.DocumentID)
		return map[string]any{"relations": rels}, err

	case "memory.recall":
		var in memory.RecallInput
		_ = json.Unmarshal(raw, &in)
		var limitArg struct {
			Limit *int `json:"limit"`
		}
		_ = json.Unmarshal(raw, &limitArg)
		limit, limitErr := parseMCPLimit(limitArg.Limit, 20, 30)
		if limitErr != nil {
			return nil, limitErr
		}
		in.Limit = limit
		// scope_id is a UUID filter; a non-string or malformed value must be rejected instead of
		// silently dropped by the RecallInput unmarshal.
		var scopeArg struct {
			ScopeID json.RawMessage `json:"scope_id"`
		}
		_ = json.Unmarshal(raw, &scopeArg)
		in.ScopeID = nil
		if len(scopeArg.ScopeID) > 0 && string(scopeArg.ScopeID) != "null" {
			var rawID string
			if uerr := json.Unmarshal(scopeArg.ScopeID, &rawID); uerr != nil {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "scope_id must be a valid uuid", nil)
			}
			if rawID = strings.TrimSpace(rawID); rawID != "" {
				id, perr := uuid.Parse(rawID)
				if perr != nil {
					return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "scope_id must be a valid uuid", nil)
				}
				in.ScopeID = &id
			}
		}
		// scope_type and epistemic_filter are closed enums: unknown values used to silently match
		// nothing (scope_type) or behave like "all" (epistemic_filter), so reject them strictly.
		var enumArg struct {
			ScopeType       json.RawMessage `json:"scope_type"`
			EpistemicFilter json.RawMessage `json:"epistemic_filter"`
		}
		_ = json.Unmarshal(raw, &enumArg)
		scopeType, scopeTypeErr := parseMCPEnumArg("scope_type", enumArg.ScopeType, "user", "workspace", "space", "task")
		if scopeTypeErr != nil {
			return nil, scopeTypeErr
		}
		in.ScopeType = scopeType
		epistemicFilter, epistemicErr := parseMCPEnumArg("epistemic_filter", enumArg.EpistemicFilter, "confirmed_only", "all")
		if epistemicErr != nil {
			return nil, epistemicErr
		}
		in.EpistemicFilter = epistemicFilter
		// query is a free-text keyword filter: a non-string must be rejected rather than dropped
		// and the trimmed keyword is bounded to 200 runes, mirroring REST GET /api/v1/memories?q=.
		var queryArg struct {
			Query json.RawMessage `json:"query"`
		}
		_ = json.Unmarshal(raw, &queryArg)
		queryRaw, queryRawErr := parseMCPStringArg("query", queryArg.Query)
		if queryRawErr != nil {
			return nil, queryRawErr
		}
		queryText, queryErr := parseMCPBoundedText("query", queryRaw, memoryRecallQueryMaxRunes)
		if queryErr != nil {
			return nil, queryErr
		}
		in.Query = queryText
		if s.memSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "memory service unavailable", nil)
		}
		mems, err := s.memSvc.Recall(ctx, pc, in)
		return map[string]any{"memories": mems}, err

	case "document.create":
		if !pc.HasProfile("writer") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
		}
		var in struct {
			SpaceID         string   `json:"space_id"`
			Slug            string   `json:"slug"`
			Title           string   `json:"title"`
			Summary         string   `json:"summary"`
			ContentMarkdown string   `json:"content_markdown"`
			SourceURL       string   `json:"source_url"`
			OwnershipType   string   `json:"ownership_type"`
			Tags            []string `json:"tags"`
			Encrypt         bool     `json:"encrypt"`
			E2EEEnabled     bool     `json:"e2ee_enabled"`
			E2EEKID         string   `json:"e2ee_kid"`
			E2EEAlg         string   `json:"e2ee_alg"`
			MaskTitle       string   `json:"mask_title"`
			PublicKey       string   `json:"public_key"`
			PrivateKey      string   `json:"private_key"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		sp, err := s.resolveSpaceByAnyID(ctx, pc, in.SpaceID)
		if err != nil {
			return nil, err
		}
		if src := strings.TrimSpace(in.SourceURL); src != "" {
			if s.ingestSvc == nil {
				return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "URL ingestion is not configured on this server", nil)
			}
			job, created, err := s.ingestSvc.IngestURL(ctx, pc, sp.ID, src)
			if err != nil {
				return nil, err
			}
			return map[string]any{"job": job, "document": created, "ingested_from": src}, nil
		}
		if s.docSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "document service unavailable", nil)
		}
		createIn := doc.CreateInput{
			SpaceID:         sp.ID,
			Slug:            in.Slug,
			Title:           in.Title,
			Summary:         in.Summary,
			ContentMarkdown: in.ContentMarkdown,
			OwnershipType:   in.OwnershipType,
			Tags:            in.Tags,
			E2EEEnabled:     in.E2EEEnabled,
			E2EEKID:         in.E2EEKID,
			E2EEAlg:         in.E2EEAlg,
		}
		if !in.Encrypt && !in.E2EEEnabled {
			return s.docSvc.Create(ctx, pc, createIn)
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
		createIn.E2EEEnabled = true
		createIn.E2EEKID = env.KID
		createIn.E2EEAlg = guomi.SuiteID
		createIn.Title = env.MaskTitle
		createIn.Summary = ""
		createIn.Tags = nil
		createIn.ContentMarkdown = sealedJSON
		created, err := s.docSvc.Create(ctx, pc, createIn)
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
		if s.docSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "document service unavailable", nil)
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
		if s.docSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "document service unavailable", nil)
		}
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
		if s.docSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "document service unavailable", nil)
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
		if err := memory.ValidateRememberInput(&in); err != nil {
			return nil, err
		}
		if s.memSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "memory service unavailable", nil)
		}
		return s.memSvc.Remember(ctx, pc, in)

	case "publication.preview":
		if !pc.HasProfile("publisher") {
			return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "publisher profile required", nil)
		}
		var in pub.PublishInput
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid arguments", nil)
		}
		normalized, verr := pub.NormalizePublishInput(in)
		if verr != nil {
			return nil, verr
		}
		in = normalized
		if s.pubSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "publication service unavailable", nil)
		}
		prev, err := s.pubSvc.Preview(ctx, pc, in)
		if err != nil {
			return nil, err
		}
		if s.docSvc != nil {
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
		normalized, verr := pub.NormalizePublishInput(in.PublishInput)
		if verr != nil {
			return nil, verr
		}
		in.PublishInput = normalized
		if s.pubSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "publication service unavailable", nil)
		}
		// Security Sanitize Guard: scan before publishing to public web
		var findings []SanitizeFinding
		if s.docSvc != nil {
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
		}
		// If delegation requires human approval, park inside agent_tasks with approval_digest
		if pc.RequireApproval != nil && pc.RequireApproval["publication.publish"] {
			if s.tasks == nil {
				return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "task service unavailable", nil)
			}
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
		if s.pubSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "publication service unavailable", nil)
		}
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
		if s.authSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "auth service unavailable", nil)
		}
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
		if in.DelegationID == nil && in.GrantID == nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "grant_id or delegation_id is required", nil)
		}
		if s.authSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "auth service unavailable", nil)
		}
		if in.DelegationID != nil {
			ep, err := s.authSvc.RevokeDelegation(ctx, pc, *in.DelegationID)
			return map[string]any{"revoked": true, "new_epoch": ep}, err
		}
		ep, err := s.authSvc.RevokeACL(ctx, pc, *in.GrantID)
		return map[string]any{"revoked": true, "new_epoch": ep}, err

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
			TokenBudget      *int   `json:"token_budget"`
			Format           string `json:"format"`
			IncludeMemories  *bool  `json:"include_memories"`
			IncludeRelations *bool  `json:"include_relations"`
			PrivateKey       string `json:"private_key"`
		}
		_ = json.Unmarshal(raw, &in)
		tokenBudget, budgetErr := parseMCPRange("token_budget", in.TokenBudget, 1200, 400, 8000)
		if budgetErr != nil {
			return nil, budgetErr
		}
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
		format := strings.ToLower(strings.TrimSpace(in.Format))
		switch format {
		case "", "json", "markdown", "md":
		default:
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "format must be json or markdown", nil)
		}
		pack, err := s.buildContextPack(ctx, pc, in.Query, spaceIDs, in.Tier, tokenBudget, incMem, incRel)
		if err != nil {
			return nil, err
		}
		if format == "markdown" || format == "md" {
			return rawTextResponse(formatContextPackMarkdown(pack)), nil
		}
		return pack, nil

	case "knowledge_health":
		var in struct {
			View       string `json:"view"`
			DocumentID string `json:"document_id"`
			Limit      *int   `json:"limit"`
		}
		_ = json.Unmarshal(raw, &in)
		limit, limitErr := parseMCPLimit(in.Limit, 10, 30)
		if limitErr != nil {
			return nil, limitErr
		}
		if s.docSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "knowledge service unavailable", nil)
		}
		view := strings.ToLower(strings.TrimSpace(in.View))
		switch view {
		case "proposals":
			return s.callTool(ctx, pc, "proposal_list", knowledgeHealthListArgs(in.DocumentID, limit))
		case "conflicts":
			return s.callTool(ctx, pc, "conflict_list", knowledgeHealthListArgs(in.DocumentID, limit))
		}
		health, err := s.buildKnowledgeHealth(ctx, pc, limit)
		if err != nil {
			return nil, err
		}
		switch view {
		case "", "all":
			return health, nil
		case "summary":
			return map[string]any{"summary": health["summary"]}, nil
		case "stale":
			return map[string]any{"stale_documents": health["stale_documents"]}, nil
		case "drifted":
			return map[string]any{"drifted_docs": health["drifted_docs"]}, nil
		case "misses":
			return map[string]any{"search_misses": health["search_misses"]}, nil
		default:
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "view must be one of all, summary, proposals, conflicts, stale, drifted, misses", nil)
		}

	case "space_manage":
		var in struct {
			Action string `json:"action"`
		}
		_ = json.Unmarshal(raw, &in)
		switch strings.ToLower(strings.TrimSpace(in.Action)) {
		case "create":
			return s.callTool(ctx, pc, "space_create", raw)
		case "update":
			return s.callTool(ctx, pc, "space_update", raw)
		case "invite":
			return s.callTool(ctx, pc, "space_invite", raw)
		default:
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "action must be create, update or invite", nil)
		}

	case "access_manage":
		var in struct {
			Action string `json:"action"`
		}
		_ = json.Unmarshal(raw, &in)
		switch strings.ToLower(strings.TrimSpace(in.Action)) {
		case "grant":
			return s.callTool(ctx, pc, "access_grant", raw)
		case "revoke":
			return s.callTool(ctx, pc, "access_revoke", raw)
		default:
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "action must be grant or revoke", nil)
		}

	case "publication_apply":
		var in struct {
			Action string `json:"action"`
		}
		_ = json.Unmarshal(raw, &in)
		switch strings.ToLower(strings.TrimSpace(in.Action)) {
		case "publish":
			return s.callTool(ctx, pc, "publication_publish", raw)
		case "retract":
			return s.callTool(ctx, pc, "publication_retract", raw)
		default:
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "action must be publish or retract", nil)
		}

	case "knowledge_check_contradictions":
		return s.handleCheckContradictions(ctx, pc, raw)

	case "conversation_list":
		return s.handleConversationList(ctx, pc, raw)

	case "conversation_read":
		return s.handleConversationRead(ctx, pc, raw)

	case "conversation_send":
		return s.handleConversationSend(ctx, pc, raw)
	case "conversation_task":
		return s.handleConversationTask(ctx, pc, raw)
	case "conversation_search":
		return s.handleConversationSearch(ctx, pc, raw)
	case "conversation_manage":
		return s.handleConversationManage(ctx, pc, raw)
	case "notification_manage":
		return s.handleNotificationManage(ctx, pc, raw)

	case "template_list":
		return s.handleTemplateList(ctx, pc, raw)

	case "template_get":
		return s.handleTemplateGet(ctx, pc, raw)

	case "template_apply":
		return s.handleTemplateApply(ctx, pc, raw)

	case "template_create":
		return s.handleTemplateCreate(ctx, pc, raw)

	case "template_update":
		return s.handleTemplateUpdate(ctx, pc, raw)

	case "template_delete":
		return s.handleTemplateDelete(ctx, pc, raw)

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
			Limit      *int   `json:"limit"`
		}
		_ = json.Unmarshal(raw, &in)
		limit, limitErr := parseMCPLimit(in.Limit, 20, 50)
		if limitErr != nil {
			return nil, limitErr
		}
		if s.docSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "document service unavailable", nil)
		}
		if strings.TrimSpace(in.DocumentID) != "" {
			d, err := s.resolveDocByAnyID(ctx, pc, in.DocumentID)
			if err != nil {
				return nil, err
			}
			cs, err := s.docSvc.ListConflicts(ctx, pc, d.ID, limit)
			return map[string]any{"total": len(cs), "conflicts": cs}, err
		}
		cs, err := s.docSvc.ListOpenConflicts(ctx, pc, limit)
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
			Limit   *int   `json:"limit"`
			Cursor  string `json:"cursor"`
		}
		_ = json.Unmarshal(raw, &in)
		limit, limitErr := parseMCPLimit(in.Limit, 20, 50)
		if limitErr != nil {
			return nil, limitErr
		}
		var listCursor *doc.DocumentListCursor
		if rawCursor := strings.TrimSpace(in.Cursor); rawCursor != "" {
			c, ok := doc.DecodeDocumentListCursor(rawCursor)
			if !ok {
				return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid cursor", nil)
			}
			listCursor = &c
		}
		if s.docSvc == nil || s.spaceSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "document service unavailable", nil)
		}
		var spaceIDs []uuid.UUID
		spaceID, spaceName := "", ""
		if strings.TrimSpace(in.SpaceID) != "" {
			sp, err := s.resolveSpaceByAnyID(ctx, pc, in.SpaceID)
			if err != nil {
				return nil, err
			}
			spaceID, spaceName = sp.ID.String(), sp.Name
			spaceIDs = []uuid.UUID{sp.ID}
		} else {
			spaces, err := s.spaceSvc.ListReadableSpaces(ctx, pc, nil, 50)
			if err != nil {
				return nil, err
			}
			for _, sp := range spaces {
				spaceIDs = append(spaceIDs, sp.ID)
			}
		}
		docs, hasMore, err := s.docSvc.ListPage(ctx, pc, spaceIDs, limit, listCursor)
		if err != nil {
			return nil, err
		}
		nextCursor := ""
		if hasMore && len(docs) > 0 {
			last := docs[len(docs)-1]
			nextCursor = doc.EncodeDocumentListCursor(last.UpdatedAt, last.ID)
		}
		resp := map[string]any{
			"total": len(docs), "documents": compactDocs(docs),
			"limit": limit, "has_more": hasMore, "next_cursor": nextCursor,
			"hint": "Fallback directory: use knowledge_search first for specific questions. Documents are newest first by updated_at; when has_more is true pass next_cursor back as cursor for the next older page. If browsing, pick candidate docs by title/summary, then document_get(mode='hit'|'section') only for the chosen doc; avoid pulling outlines of many large docs.",
		}
		if spaceID != "" {
			resp["space_id"] = spaceID
			resp["space_name"] = spaceName
		}
		return resp, nil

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
		if s.spaceSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "space service unavailable", nil)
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
			Limit      *int   `json:"limit"`
		}
		_ = json.Unmarshal(raw, &in)
		limit, limitErr := parseMCPLimit(in.Limit, 20, 50)
		if limitErr != nil {
			return nil, limitErr
		}
		if s.docSvc == nil {
			return nil, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "document service unavailable", nil)
		}
		if strings.TrimSpace(in.DocumentID) != "" {
			d, err := s.resolveDocByAnyID(ctx, pc, in.DocumentID)
			if err != nil {
				return nil, err
			}
			props, err := s.docSvc.ListProposals(ctx, pc, d.ID, limit)
			return map[string]any{"total": len(props), "proposals": props}, err
		}
		props, err := s.docSvc.ListOpenProposals(ctx, pc, limit)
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
		var in struct {
			Limit *int `json:"limit"`
		}
		_ = json.Unmarshal(raw, &in)
		limit, limitErr := parseMCPLimit(in.Limit, 20, 50)
		if limitErr != nil {
			return nil, limitErr
		}
		if s.appPool == nil {
			return map[string]any{"total": 0, "attachments": []any{}}, nil
		}
		items := make([]map[string]any, 0)
		err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			rows, e := tx.Query(ctx, `SELECT id, original_filename, mime_type, size_bytes, created_at FROM blobs WHERE deleted_at IS NULL ORDER BY created_at DESC LIMIT $1`, limit)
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

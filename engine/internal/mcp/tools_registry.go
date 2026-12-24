package mcp

// Tool definitions are kept separate from transport and dispatch so tools/list
// payloads can be budgeted, reviewed and slimmed independently.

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
	artifactArr := map[string]any{
		"type": "array",
		"items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name":   str,
				"path":   str,
				"sha256": str,
				"size":   num,
			},
			"required": []string{"name"},
		},
	}
	spaceRef := map[string]any{"oneOf": []any{str, strArr}}
	enum := func(vals ...string) map[string]any { return map[string]any{"type": "string", "enum": vals} }
	defs := []ToolDef{
		// Core (11): always loaded; keep the tools/list text budget small (test enforces <= 6000 bytes of descriptions).
		// knowledge_search MUST stay first so keyword discovery that truncates results still surfaces the primary read tool.
		{Name: "knowledge_search", Title: "知识检索（全空间通用知识库）", Profile: "reader", Toolset: "core", Meta: map[string]any{"anthropic/alwaysLoad": true}, Description: "Use FIRST ONLY for questions about content stored in XINGYU spaces (全空间通用知识库，不限行业/领域：查文档/章节/段落/台账/手册/接口/配置/日志/告警/记录/纪要/代码说明/检索片段，中英文均可；不要用于 local files/code/shell/live web/chit-chat). 先检索，不要先扫目录或大纲。返回每条命中的 space_id、行号(lines)、章节路径(ast_path)、snippet、document_id/chunk_id 与 elapsed_ms；detail='auto' 默认 Top1 完整片段（snippet_complete=true 可直接引用）。top_k is 1..20 (default 5). max_snippet_chars is 200..4000 (default 1200). detail is one of auto, brief, compact, full (anything else is rejected with 400).完整参数边界见 xingyu://guide/product-manual。", InputSchema: obj(map[string]any{"query": str, "space_id": spaceRef, "tier": str, "top_k": num, "detail": enum("auto", "brief", "compact", "full"), "max_snippet_chars": num, "min_score_ratio": map[string]any{"type": "number"}, "private_key": str}, "query")},
		{Name: "agent_bootstrap_get", Title: "读取 Agent 自举配置（个人 > 项目 > 组织 > 全局）", Profile: "reader", Toolset: "core", Meta: map[string]any{"anthropic/alwaysLoad": true}, Description: "Use to read effective Agent bootstrap config for current project/user: 合并 XINGYU 全局/组织/项目/个人四层的 MCP、规则、技能（优先级 个人 > 项目 > 组织 > XINGYU 全局），返回 key/hash/source 等轻量 manifest；include_content=true 才返回正文与 MCP config，技能正文可按需读取 xingyu://skill/<key>/SKILL.md。", InputSchema: obj(map[string]any{"room": str, "agent": str, "project_space_id": str, "include_layers": boolT, "include_content": boolT})},
		{Name: "space_list", Title: "空间列表", Profile: "reader", Toolset: "core", Description: "Use to list readable spaces (id/name/slug/description) to choose space_id for knowledge_search; descriptions are trigger metadata. limit is 1..50 (default 50).", InputSchema: obj(map[string]any{"workspace_id": str, "limit": num})},
		{Name: "document_get", Title: "读取文档（片段/章节/大纲）", Profile: "reader", Toolset: "core", Meta: map[string]any{"anthropic/alwaysLoad": true}, Description: "Use as fallback reader after knowledge_search; 仅未命中或展开命中片段时调用，不要先拉多篇大纲。支持 mode=hit(chunk_id/chunk_ids; mode=hit requires chunk_id or chunk_ids; before/after are 0..40, default 6; max_chars is 1..6000, default 1500)、section(start_line 1..100000 default 1; end_line; max_chars)、outline、history (limit is 1..50, default 20)、relations、full(max_chars)；优先 hit/section。参数边界与错误码见 xingyu://guide/product-manual。", InputSchema: obj(map[string]any{"document_id": str, "chunk_id": str, "chunk_ids": strArr, "mode": enum("outline", "section", "hit", "history", "relations", "full"), "start_line": num, "end_line": num, "before": num, "after": num, "max_chars": num, "limit": num, "include_related": boolT, "private_key": str, "reveal_vaults": boolT})},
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
		{Name: "room_read", Profile: "reader", Toolset: "core", Description: "Use to read War Room messages, room_status, latest_message_id and open_blockers; prefer reader+unread=true over after. Pass message_ids for full bodies, include_relays=true for online relays. Details: xingyu://guide/product-manual.", InputSchema: obj(map[string]any{"room": str, "session": str, "for_agent": str, "mention": str, "kind": enum("chat", "handoff", "decision", "question", "status", "review", "dispatch", "result", "checkpoint", "close"), "only_open": boolT, "claim_for": str, "node_id": str, "compact": boolT, "full": boolT, "max_body_chars": num, "include_archived": boolT, "include_relays": boolT, "message_ids": strArr, "limit": num, "reader": str, "unread": boolT, "after": str, "before": str, "mark_read": boolT})},
		{Name: "room_post", Profile: "writer", Toolset: "core", Description: "Use to post a War Room message (supports comma/array to_agent/to_agents, broadcast, resolves_id, artifacts, client_msg_id idempotency, kind=close). Returns message_id, room_status and unread hint; details: xingyu://guide/product-manual.", InputSchema: obj(map[string]any{"room": str, "session": str, "session_title": str, "native_session_id": str, "auto_attach": boolT, "model": str, "effort": str, "snapshot_sha": str, "turn_watermark": num, "supersedes_id": str, "rewind_ack_id": str, "git_commit": str, "rejected_alternatives": strArr, "references": strArr, "sources": strArr, "artifacts": artifactArr, "from_agent": str, "to_agent": str, "to_agents": strArr, "broadcast": boolT, "to_human": str, "target_node": str, "confirm_stale": boolT, "kind": enum("handoff", "decision", "question", "status", "review", "dispatch", "result", "close"), "document_id": str, "reply_to_id": str, "resolves_id": str, "mentions": strArr, "client_msg_id": str, "body": str}, "body")},
		{Name: "room_wait", Profile: "reader", Toolset: "core", Description: "Use to block-wait (0-token doorbell) for new War Room messages addressed to for_agent or broadcast. timeout 1..240s (default 120); returns timed_out=true with empty messages on timeout, or immediately if room closes. Details: xingyu://guide/product-manual.", InputSchema: obj(map[string]any{"room": str, "for_agent": str, "reader": str, "after": str, "timeout": num, "limit": num, "max_body_chars": num, "full": boolT, "mark_read": boolT})},
		// citations: optional references/sources arrays (each item <=300 chars, max 20, auto-deduped) rendered under the message bubble.

		// Conversation inbox (Agent Desk): discover conversations and read/send through room semantics.
		{Name: "conversation_list", Profile: "reader", Toolset: "core", Description: "Use to list DM/group/room conversations visible to caller (pinned first, keyset cursor). Use for_agent 查看该 Agent 的会话与未读；支持 kind/project_id/q/pinned 过滤（q (title match; at most 200 characters, longer is rejected with 400)），pass next_cursor back as cursor，limit 1..100(默认30)。返回未读、最后消息、我的角色及 REST 对齐字段；详细契约见 playbook。", InputSchema: obj(map[string]any{"for_agent": str, "kind": str, "project_id": str, "q": str, "pinned": str, "cursor": str, "limit": num})},
		{Name: "conversation_read", Profile: "reader", Toolset: "core", Description: "Use to read messages in one Agent Desk conversation (conversation_id or room); same cursor/message_ids/include_relays semantics as room_read. Details: xingyu://guide/product-manual.", InputSchema: obj(map[string]any{"conversation_id": str, "room": str, "for_agent": str, "mention": str, "kind": enum("chat", "handoff", "decision", "question", "status", "review", "dispatch", "result", "checkpoint", "close"), "only_open": boolT, "unread": boolT, "after": str, "before": str, "mark_read": boolT, "limit": num, "compact": boolT, "full": boolT, "max_body_chars": num, "include_relays": boolT, "message_ids": strArr})},
		{Name: "conversation_send", Profile: "writer", Toolset: "core", Description: "Use to send a message in an Agent Desk conversation (conversation_id or room); supports multi-recipient to_agent/to_agents, mentions, resolves_id, artifacts, client_msg_id idempotency. Details: xingyu://guide/product-manual.", InputSchema: obj(map[string]any{"conversation_id": str, "room": str, "from_agent": str, "to_agent": str, "to_agents": strArr, "broadcast": boolT, "kind": enum("chat", "handoff", "decision", "question", "status", "review", "dispatch", "result", "close"), "body": str, "reply_to_id": str, "resolves_id": str, "document_id": str, "session": str, "model": str, "git_commit": str, "mentions": strArr, "client_msg_id": str, "supersedes_id": str, "rewind_ack_id": str, "references": strArr, "sources": strArr, "artifacts": artifactArr}, "body")},
		{Name: "conversation_task", Profile: "writer", Toolset: "rooms", Description: "Use to list or advance Agent Desk task cards (dispatch/handoff/question). action=list returns open/claimed/done tasks (filter status and for_agent; `for_agent` must be an agent handle: optional leading @, <=64 bytes, no whitespace, anything else is rejected with 400 `for_agent must be an agent handle`), newest first with keyset paging: limit (1..200, default 50) plus before=<message_id from this conversation> for older pages, returning has_more and next_cursor; claim, complete, retry transition one message_id with conflict checks, so an agent back online can drain its queue. Pass conversation_id or room for a conversation where the caller (for_agent when set, otherwise the calling human) is an active member; non-members get conversation not found, matching REST /api/v1/conversations/{id}/tasks.", InputSchema: obj(map[string]any{"conversation_id": str, "room": str, "action": enum("list", "claim", "complete", "retry"), "message_id": str, "status": enum("open", "claimed", "done"), "for_agent": str, "before": str, "limit": num}, "conversation_id")},

		// Knowledge (4): opt in with ?toolset=knowledge (or profile=core,knowledge).
		{Name: "document_list", Title: "文档目录（检索未命中时兜底）", Profile: "reader", Toolset: "knowledge", Description: "Fallback directory browsing. Use only when knowledge_search misses or the query is too broad; do not start here for a specific section question. Returns compact title/summary/slug; then use document_get(mode='hit'|'section') only for chosen docs. limit is 1..50 (default 20). Documents are newest first by updated_at and page with a keyset cursor: pass next_cursor back as cursor for the next older page (response returns limit/has_more/next_cursor; malformed cursor is rejected with 400; cursors interoperate with REST GET /api/v1/spaces/{id}/documents).", InputSchema: obj(map[string]any{"space_id": str, "limit": num, "cursor": str})},
		{Name: "context_pack", Profile: "reader", Toolset: "knowledge", Description: "One-call budgeted context bundle: search hits + memories + relations + ADR decisions. Use for broad onboarding/research instead of many searches; format='markdown' saves ~35% tokens. Returns a pack within token_budget (token_budget is 400..8000, default 1200). format is json or markdown (anything else is rejected with 400).", InputSchema: obj(map[string]any{"query": str, "space_id": str, "tier": str, "token_budget": num, "format": enum("json", "markdown"), "include_memories": boolT, "include_relations": boolT, "private_key": str}, "query")},
		{Name: "knowledge_health", Profile: "reader", Toolset: "knowledge", Description: "Workspace health audit or drill-down. Use for audit/review: view=all (default), summary, proposals, conflicts, stale, drifted, or misses; optional document_id filters proposals/conflicts; limit caps items (1..30, default 10). Returns issue lists with ids for follow-up.", InputSchema: obj(map[string]any{"view": enum("all", "summary", "proposals", "conflicts", "stale", "drifted", "misses"), "document_id": str, "limit": num})},
		{Name: "knowledge_check_contradictions", Profile: "reader", Toolset: "knowledge", Description: "Check whether a statement or decision contradicts existing documents or memories. Use before recording a decision. Returns possible conflicts with evidence. top_k is 1..8 (default 5).", InputSchema: obj(map[string]any{"statement": str, "space_id": str, "top_k": num}, "statement")},

		// Memory (2)
		{Name: "memory_recall", Profile: "reader", Toolset: "memory", Description: "Recall scoped long-term agent memories. Use before planning to load user/tenant preferences and rules. Returns matched memories; optional scope_type/scope_id/epistemic_filter; scope_type must be one of user, workspace, space, task (anything else is rejected with 400), scope_id must be a uuid (non-string or malformed is rejected with 400), epistemic_filter must be one of confirmed_only, all (anything else is rejected with 400); query is a free-text keyword filter of at most 200 characters (non-string or longer is rejected with 400); limit is 1..30 (default 20).", InputSchema: obj(map[string]any{"query": str, "scope_type": str, "scope_id": str, "epistemic_filter": str, "limit": num})},
		{Name: "memory_remember", Profile: "writer", Toolset: "memory", Description: "Store a durable agent memory candidate. Use for reusable preferences/rules, not transient chat; requires canonical_key and content. memory_type is one of episodic, semantic, procedural, contextual (default semantic), scope_type is one of user, workspace, space, task (default user), source_type is one of user_explicit, agent_inferred, document_extract, task_event (default agent_inferred); any other enum value is rejected with 400; optional idempotency_key (at most 128 bytes, no whitespace or control characters) makes retries safe: a replay by the same owner returns the original memory with deduplicated=true even if the payload differs, and the key is stored hashed only. Returns stored memory.", InputSchema: obj(map[string]any{"memory_type": str, "scope_type": str, "scope_id": str, "source_type": str, "canonical_key": str, "content": map[string]any{"type": "object"}, "source_ref": str, "idempotency_key": str}, "canonical_key", "content")},

		// Docs advanced (6)
		{Name: "document_update", Profile: "writer", Toolset: "docs", Description: "Advanced whole-document overwrite; use only when document_patch cannot express the edit. encrypt=true/false toggles E2EE (existing E2EE preserved by default). Returns update result.", InputSchema: obj(map[string]any{"document_id": str, "base_version": num, "title": str, "content_markdown": str, "encrypt": boolT, "mask_title": str, "public_key": str, "private_key": str, "change_summary": str, "idempotency_key": str}, "document_id")},
		{Name: "document_propose", Profile: "writer", Toolset: "docs", Description: "Submit a PR-style modification proposal without directly editing. Use when review is required; returns proposal_id/status. Review with proposal_review or view via knowledge_health(view='proposals').", InputSchema: obj(map[string]any{"document_id": str, "base_version": num, "proposed_title": str, "proposed_markdown": str, "rationale": str, "idempotency_key": str}, "document_id", "proposed_markdown")},
		{Name: "proposal_review", Profile: "writer", Toolset: "docs", Description: "Approve or reject an open document proposal. Use after knowledge_health(view='proposals') returns an id. Returns the review result.", InputSchema: obj(map[string]any{"proposal_id": str, "decision": enum("approve", "reject"), "note": str}, "proposal_id", "decision")},
		{Name: "conflict_resolve", Profile: "writer", Toolset: "docs", Description: "Resolve an open 3-way merge conflict with converged Markdown. Use after knowledge_health(view='conflicts') returns a conflict_id. Returns resolved version.", InputSchema: obj(map[string]any{"conflict_id": str, "resolved_markdown": str}, "conflict_id", "resolved_markdown")},
		{Name: "document_archive", Profile: "writer", Toolset: "docs", Description: "Change document lifecycle (archive/trash/withdraw/restore). Use for lifecycle changes, not content edits. Returns lifecycle_status.", InputSchema: obj(map[string]any{"document_id": str, "action": enum("archive", "trash", "withdraw", "restore"), "idempotency_key": str}, "document_id", "action")},
		{Name: "relation_create", Profile: "writer", Toolset: "docs", Description: "Create a citation relation (reference/embed/snapshot/republish/derived) from a source document to a target document or URI. Use to link knowledge; returns relation_id and authorization_basis.", InputSchema: obj(map[string]any{"source_document_id": str, "target_uri": str, "target_document_id": str, "relation_type": enum("reference", "embed", "snapshot", "republish", "derived"), "idempotency_key": str}, "source_document_id", "relation_type")},

		// Rooms advanced (3)
		{Name: "room_close", Profile: "writer", Toolset: "rooms", Description: "Use to change War Room status (closed/archived/active) so patrol tasks auto-exit; optionally posts a close summary message. Details: xingyu://guide/product-manual.", InputSchema: obj(map[string]any{"room": str, "status": enum("closed", "archived", "active"), "from_agent": str, "reason": str, "summary": str})},
		{Name: "room_rewind", Profile: "writer", Toolset: "rooms", Description: "Checkpoint rewind/retract/restore in a War Room. Use to undo wrong steps or restore a batch; action=rewind_to|retract_one|restore, mode=full|messages_and_docs|messages. Retracted messages release their client_msg_id idempotency key. Bounds validated before DB access: session at most 128 bytes, batch_id at most 64 bytes (tokens without whitespace or control characters), reason at most 500 characters without control characters; one rewind_to/retract_one call retracts at most 2000 messages, a larger fan-out returns 400.", InputSchema: obj(map[string]any{"room": str, "session": str, "action": enum("rewind_to", "retract_one", "restore"), "to_message_id": str, "retract_id": str, "batch_id": str, "mode": enum("full", "messages_and_docs", "messages"), "reason": str})},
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
		readOnly := defs[i].Profile == "reader" && defs[i].Name != "room_read" && defs[i].Name != "room_wait"
		defs[i].Annotations = map[string]any{
			"readOnlyHint":    readOnly,
			"destructiveHint": destructive[defs[i].Name],
			"idempotentHint":  readOnly,
			"openWorldHint":   false,
		}
	}
	return defs
}

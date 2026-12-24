package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/memory"
	"github.com/xingyu/engine/internal/rag"
)

type PromptArg struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Required    bool   `json:"required,omitempty"`
}

type PromptDef struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Arguments   []PromptArg `json:"arguments,omitempty"`
}

func builtInPrompts() []PromptDef {
	return []PromptDef{
		{
			Name:        "capture_conversation",
			Description: "Distill the current conversation into a structured XINGYU document, extract durable preferences into memory_remember, and link related notes.",
			Arguments: []PromptArg{
				{Name: "topic", Description: "Topic or title of the note to capture", Required: true},
				{Name: "space_hint", Description: "Optional target space name or slug"},
			},
		},
		{
			Name:        "weekly_audit",
			Description: "Run knowledge_health to review open proposals, merge conflicts, stale documents, and search misses, then produce a prioritized cleanup checklist.",
			Arguments: []PromptArg{
				{Name: "focus", Description: "Optional focus area (proposals, conflicts, stale, misses)"},
			},
		},
		{
			Name:        "team_brief",
			Description: "Generate an onboarding / context brief for a studio space using space_list, document_list, and context_pack.",
			Arguments: []PromptArg{
				{Name: "space_id", Description: "Target space UUID, slug, or name", Required: true},
				{Name: "goal", Description: "Optional task or question to focus the brief"},
			},
		},
		{
			Name:        "deep_research_note",
			Description: "Synthesize a cited decision memo by packing internal knowledge via context_pack and optionally clipping external references via document_ingest_url.",
			Arguments: []PromptArg{
				{Name: "query", Description: "Research question or decision topic", Required: true},
			},
		},
	}
}

func (s *Server) getPrompt(id json.RawMessage, name string, args map[string]string) RPCResponse {
	arg := func(k, fallback string) string {
		if v := strings.TrimSpace(args[k]); v != "" {
			return v
		}
		return fallback
	}
	var desc, text string
	switch strings.TrimSpace(name) {
	case "capture_conversation":
		topic := arg("topic", "本次对话沉淀")
		spaceHint := arg("space_hint", "最匹配的现有空间")
		desc = "Capture conversation into XINGYU"
		text = fmt.Sprintf(
			"请把当前对话的核心结论、架构决策、踩坑与代码要点沉淀到星屿知识库（主题：%s，目标空间提示：%s）：\n"+
				"1. 先调用 context_pack(query=%q, token_budget=1200) 检查是否已有相关旧文档；\n"+
				"2. 若已有相关文档，优先用 document_patch 增量补充（不要全文重写）；否则先 space_list 确定 space_id，再用 document_create 新建；\n"+
				"3. 把可复用的长期偏好/规范用 memory_remember 记录下来；\n"+
				"4. 若有关联旧文档，用 relation_create 建立 reference 引用。",
			topic, spaceHint, topic,
		)
	case "weekly_audit":
		focus := arg("focus", "全部维度")
		desc = "Weekly knowledge base health audit"
		text = fmt.Sprintf(
			"请对星屿知识库执行一次健康体检（关注维度：%s）：\n"+
				"1. 调用 knowledge_health(limit=15) 获取待审提案、三方冲突、过期文档与搜索盲区；\n"+
				"2. 汇总成一份简洁的行动清单，标明建议直接 proposal_review 合并或补充文档的条目；\n"+
				"3. 未经我确认前不要执行删除或合并写入。",
			focus,
		)
	case "team_brief":
		sid := arg("space_id", "")
		goal := arg("goal", "快速了解本空间核心规范与架构")
		desc = "Studio space onboarding brief"
		text = fmt.Sprintf(
			"请为团队成员生成空间 %q 的速览简报（目标：%s）：\n"+
				"1. 调用 document_list(space_id=%q, limit=20) 获取目录；\n"+
				"2. 调用 context_pack(query=%q, space_id=%q, token_budget=2500) 一次性拉取核心切片、团队记忆与引用关系；\n"+
				"3. 输出结构化简报，并附上关键文档的 document_id 供进一步阅读。",
			sid, goal, sid, goal, sid,
		)
	case "deep_research_note":
		q := arg("query", "")
		desc = "Cited research memo from internal + external knowledge"
		text = fmt.Sprintf(
			"请围绕主题 %q 产出一份带引用的调研与决策备忘：\n"+
				"1. 先调用 context_pack(query=%q, token_budget=3000) 收集内部知识库与长期记忆；\n"+
				"2. 如我提供了外部参考链接，用 document_ingest_url 先归档再综合；\n"+
				"3. 输出结论、方案对比、风险与明确引用来源（标注文档标题与行号）。",
			q, q,
		)
	default:
		return RPCResponse{JSONRPC: "2.0", ID: id, Error: &RPCError{Code: -32602, Message: "unknown prompt: " + name}}
	}
	return RPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result: map[string]any{
			"description": desc,
			"messages": []map[string]any{
				{
					"role":    "user",
					"content": map[string]any{"type": "text", "text": text},
				},
			},
		},
	}
}

const xingyuSkillMarkdown = `---
name: xingyu-knowledge
description: 当问题涉及 XINGYU 知识库、项目文档、手册、章节、台账、规范、历史决策，或用户提到查知识库 / XINGYU 时使用；本地代码、终端命令、本地文件、实时网络、闲聊不要使用。
---

# XINGYU Knowledge Routing (Thin Skill)

## 触发边界
- 使用：问题涉及 XINGYU 中已沉淀的资料（手册、文档、章节、台账、规范、项目记录、历史决策、配置说明），或用户明确要求查 XINGYU / 知识库。
- 不使用：改本地代码、执行终端命令、部署、读本地文件、查实时网络、闲聊、计算、普通概念解释。
- 不确定时最多试一次 knowledge_search，未命中就停，不要反复换关键词。

## 最短路径
1. 已知 XINGYU 已连接时，优先直接调用 mcp__XINGYU__knowledge_search（实际工具名以当前工具列表为准）；句柄未加载时只用精确名搜一次，再用 execute_defer_tool，禁止用 XINGYU / 告警 / webhook 等泛词多轮 tool_search。
2. 需要当前项目生效的 MCP / 规则 / 技能配置时，先调用 agent_bootstrap_get(room, agent) 或读取资源 xingyu://bootstrap/current?room=&agent= 获取轻量 manifest（key/hash/source）；安装时传 include_content=true 取 rules/skills 正文与 MCP config，或按 content_uri 读取单个技能。不要逐层扫描配置文档。四层优先级固定为 个人 > 项目 > 组织内部 > XINGYU 全局。
3. 云端技能用 xingyu://skill/<key>/SKILL.md?room=&agent=；bootstrap 默认只返回 manifest，安装时传 include_content=true 取 rules/skills 正文和 MCP config，技能正文可按需读取。
4. 已知 space_id 就带上；不知道就不带（搜索全部可读空间），不要为了拿 space_id 先扫目录。
5. 默认 detail='auto'：Top1 返回完整片段、章节路径 ast_path、行号 lines、space_id、document_id/chunk_id 和 snippet_complete。
6. 若 hits[0].snippet_complete=true，直接回答并标注标题 + ast_path + lines，不再调用 document_get。
7. 只有 Top1 被截断时，才用 document_get(mode='hit', chunk_id, before=0, after=0) 或提高 max_snippet_chars。
8. 只有未命中或问题太宽泛时，才回退 document_list / document_get(mode='section')；不要先拉 3 篇大纲再逐段读。
9. 多个独立问题并行发起 knowledge_search；结果够用就停，不做多余验证轮。
10. 本地资料只按已知路径直接 Read，禁止全目录递归 grep；本地只作可选补充，不放在主路径。

## 输出
- 引用格式：文档标题 + 章节路径 ast_path + 行号 lines。
- 不猜未命中的内容；没搜到就明确说没搜到。
`

const xingyuSkillManifest = `{"name":"xingyu-knowledge","version":"1.0.0","description":"Thin routing skill for XINGYU MCP knowledge_search (search-first, stop when complete; no local code/shell/web).","entrypoint":"SKILL.md","skill_uri":"xingyu://skill/xingyu-knowledge/SKILL.md","playbook_uri":"xingyu://guide/product-manual","triggers":["XINGYU","知识库","文档","手册","章节","台账","规范","历史决策","项目记录"],"non_triggers":["local code","shell","deployment","local files","live web","chit-chat"]}`

const productManualMarkdown = "# XINGYU Playbook (Compact)\n\n## 0. Toolsets & Merges\n- Default `tools/list` = 12 core, with `knowledge_search` first: `knowledge_search`, `agent_bootstrap_get`, `space_list`, `document_get`, `document_patch`, `document_create`, `room_read`, `room_post`, `room_wait`, `conversation_list`, `conversation_read`, `conversation_send`.\n- Optional toolsets: `knowledge` (`document_list`, `context_pack`, `knowledge_health`, `knowledge_check_contradictions`), `memory`, `docs` (`document_update`, `document_propose`, `proposal_review`, `conflict_resolve`, `document_archive`, `relation_create`), `rooms` (`conversation_search`, `conversation_task`, `conversation_manage`, `notification_manage`, `room_close`, `room_rewind`, `room_lease`), `templates` (`template_list`, `template_get`, `template_apply`, `template_create`, `template_update`, `template_delete`, `template_run`), `publish` (`publication_preview`, `publication_apply`), `admin` (`space_manage`, `space_members`, `access_manage`, `page_get`, `page_update`, `attachment_list`).\n- Load with `/mcp?toolset=core,knowledge` (or `all`; legacy `?profile=war-room`) or stdio `-toolset`; no reload: read `xingyu://tools/catalog`, then `xingyu://tools/schema/<name>`.\n- Merges: history/relations -> `document_get(mode='history'|'relations')` (history limit 1..50 default 20); proposals/conflicts -> `knowledge_health(view='proposals'|'conflicts')`; space create/update/invite -> `space_manage(action=...)`; ACL grant/revoke -> `access_manage(action=...)`; publish/retract -> `publication_apply(action=...)`; URL ingest -> `document_create(source_url=...)`. `document_update` is only for full rewrites. Access writes (§148): `access_manage(action='grant')` and REST `POST /api/v1/spaces/{id}/acl` validate before DB access — subject_type one of user|agent|group|public|share_token (subject_id required and non-zero except public/share_token), role one of owner|admin|editor|commenter|viewer|publisher|member, effect allow|deny (blank = allow), resource_type one of tenant|workspace|space|document|publication_site, non-zero resource_id (400 otherwise); the caller must administer the target resource (space admin, workspace owner/admin, or tenant owner/admin for other resource types) and can never grant a role ranked above their own (403 cannot grant a role higher than your own). `space_manage(action='invite')` and REST `POST /api/v1/invitations` validate before DB access — resource_type one of space|workspace|org_group, non-zero resource_id, role blank = viewer or one of owner|admin|editor|commenter|viewer|publisher|member, max_uses <= 10000, ttl_hours <= 8760 (400 otherwise); only resource administrators may invite (space admin, workspace owner/admin, tenant owner/admin for org_group) and never with a role ranked above their own (403 cannot invite with a role higher than your own); accepting an invitation bumps the resource authorization_epoch. Revoke (§149): `access_manage(action='revoke')` validates before DB access — grant_id and delegation_id must be non-zero uuids (400 otherwise); revoking a grant requires administering the grant's resource and never revokes a role ranked above your own (403 cannot revoke a role higher than your own); a delegation can only be revoked by its delegating human or a tenant owner/admin.\n\n## 1. Read & Edit (Search-First, Token-First)\n- START HERE for any factual question in any space/domain (全空间通用知识库: 文档/章节/段落/台账/手册/接口/配置/参数/日志/告警/记录/纪要/代码说明/检索片段 etc.; 中英文均可): call `knowledge_search(query, space_id?, top_k 1..20 default 5; keep <=5)` FIRST. Do not start with `document_list` or `document_get(outline)`.\n- Default `detail='auto'` returns top1 full chunk + brief rows for the rest. Each hit carries `ast_path` (chapter path), `lines` (line range), `snippet`, `chunk_id`, `document_id`. `snippet_complete=true` is citable directly — do not re-read.\n- Only if the top chunk is truncated: `document_get(mode='hit', chunk_id, before=0, after=0)` or raise `max_snippet_chars` (200..4000, default 1200). Use `detail='brief'` only for a candidate list before reading; `detail='compact'` returns full chunks for every hit; `full` adds timings. Use `min_score_ratio` (e.g. 0.6) to trim low-relevance tail. `context_pack` bundles search + memories + relations (token_budget 400..8000 default 1200).\n- Fallback only when `knowledge_search` misses or question is broad: `space_list` (read descriptions; limit 1..50 default 50) -> `document_list` (limit 1..50 default 20) (newest first by updated_at; pass cursor=next_cursor for older pages, malformed cursor is 400) -> `document_get(mode='section'|'hit')`. `document_get` defaults to outline; use outline only for open-ended browsing, never outline several large docs before searching. Hit context: `mode='hit', before=6, after=6, max_chars=1500` (before/after 0..40 default 6; max_chars 1..6000 default 1500; out-of-range values are rejected with 400); chunk_ids accepts at most 10 items (more is rejected with 400); mode='hit' requires chunk_id or chunk_ids (passing both together or neither is rejected with 400) and chunk_ids must not contain empty items; mode='section' accepts optional start_line/end_line 1..100000 within document lines, default start_line 1 and end_line end of document, end_line must be >= start_line, line arguments are only accepted with mode=section (out-of-range is rejected with 400); mode='section' accepts optional max_chars 1..6000, omitted = unlimited (out-of-range is rejected with 400); mode='full' also accepts optional max_chars 1..6000, omitted = unlimited, and when the content exceeds it content_markdown is truncated with truncated=true plus total_chars and max_chars (out-of-range is rejected with 400). document_get mode must be one of hit, section, outline, history, relations, full (anything else is rejected with 400), and each optional argument is only accepted by the modes that use it: chunk_id/chunk_ids/before/after only with hit, start_line/end_line only with section, max_chars with hit, section, or full, limit only with history, include_related only with outline, private_key/reveal_vaults only with hit, section, outline, or full (otherwise 400).\n- Edit: `document_patch` (`replace_text/replace_lines/replace_section/insert_after_heading/append`). Create: `document_create` (or `source_url` to ingest a web page; `encrypt=true` for E2EE).\n- Truth: `knowledge_check_contradictions(statement, top_k 1..8 default 5)` before decisions; `knowledge_health(view=...)` for proposals/conflicts/stale/drifted/misses (limit 1..30 default 10); view=proposals and view=conflicts forward that same limit (default 10) to the underlying proposal/conflict list. The limit is honored whether or not document_id is given.\n- Publish: `publication_preview` first, then `publication_apply(action='publish', auto_redact=true)` or `action='retract'`. Visibility is `public`, `unlisted`, `members_only` or `password` (default `public`; anything else is rejected with 400). A publish whose slug is already used by another current (not withdrawn) publication on the same site is rejected with 409 `slug already exists` without writing anything; withdrawn publications free their slug.\n- Memory (memory toolset): `memory_recall` takes an optional query keyword of at most 200 characters (non-string or longer is rejected with 400), optional scope_type user|workspace|space|task, scope_id uuid, epistemic_filter confirmed_only|all (anything else rejected with 400) and limit 1..30 (default 20); `memory_remember` requires canonical_key and content, with memory_type episodic|semantic|procedural|contextual (default semantic), scope_type user|workspace|space|task (default user) and source_type user_explicit|agent_inferred|document_extract|task_event (default agent_inferred) — any other enum value is rejected with 400. `memory_remember` also accepts optional `idempotency_key` (at most 128 bytes without whitespace or control characters; anything else rejected with 400): a replay by the same owner returns the original memory with `deduplicated=true` even when the payload differs, the key is stored only as a hash (`source_hash`) and is never echoed. REST `GET /api/v1/memories` (q at most 200 characters) and `POST /api/v1/memories` mirror these contracts.\n\n## 2. War Room & Relay\n- Stream multi-agent work in real time: post kickoff (`room_post(kind='status')` + per-agent `kind='handoff'`) before launching, and each result (`kind='result'`, `reply_to_id=...`) immediately when it finishes; never batch silently.\n- Roster & reading: `room_read(room)` (room keys on every MCP room/conversation tool are at most 128 bytes; longer values are rejected with 400 `room must be at most 128 bytes`) before dispatch (limit 1..50 default 15; max_body_chars is 1..4000 (default 480; anything else 400); `for_agent` and `claim_for` must be agent handles: optional leading @, at most 64 bytes, no whitespace, anything else rejected with 400; explicit `reader` must be a cursor name whose resolved key (reader: prefix added when the name has no colon, otherwise the value with its prefix) is at most 160 bytes with no whitespace or control characters, anything else rejected with 400 `reader must be a cursor name of at most 160 bytes without whitespace or control characters`). `online_relays` is omitted by default to prevent payload bloat; pass `include_relays=true` when checking connected PCs/CLIs (never dispatch to an agent absent from `online_relays[].agents`). Fetch full message bodies directly by ID with `message_ids=[...]` (max 20 UUIDs; defaults `full=true`, skips cursor updates). Responses always include `room_status` (`active|closed|archived`), `latest_message_id`, `open_blockers_count`, and `open_blockers` (oldest open/claimed dispatch/handoff/question/review items, max 10). For busy rooms prefer `for_agent=\"my-agent\", reader=\"my-agent\", unread=true, mark_read=true` instead of `after=<own_message_id>` (avoids skipping concurrent replies; response returns `next_cursor`, `has_more`, `unread_remaining`, `read_cursor`). Page older history with `before=<next_cursor>`, newer with `after=<cursor>`. If >=2 PCs online, confirm `target_node`; stale Git needs `confirm_stale=true`. Reuse sessions with `native_session_id`/`auto_attach=true`; use `compact=true` for chatter. Addressing: `to_agent` or `to_agents=[...]` (comma/whitespace-separated handles are auto-split, trimmed, `@`-stripped, lowercased, and deduplicated into a canonical array, max 50 unique recipients), or `broadcast=true` for everyone; keep routing out of title/body.\n- Blocking doorbell & lifecycle: `room_wait(room, for_agent?, reader?, after?, timeout=120)` (core toolset) blocks with 0 polling tokens until a matching message arrives or `room_status` leaves `active`; `timeout` is 1..240s (default 120; Doubao HTTPS recommends <=120s) and timeouts return normally with `{timed_out: true, room_status, latest_message_id, messages: []}` without throwing. `room_close(room, status='closed'|'archived'|'active', from_agent?, reason?, summary?)` or `room_post(kind='close', ...)` marks room lifecycle state so patrol jobs auto-exit on non-active rooms or unchanged `latest_message_id`.\n- `room_post` optional `from_agent` (default `agent`) must be an agent handle (optional leading @, at most 64 bytes, no whitespace; anything else rejected with 400 `from_agent must be an agent handle`). Optional `to_agent` (single or comma/whitespace-separated handles) and `to_agents` (array of handles, comma/whitespace-separated items allowed) are auto-split, trimmed, lowercased, and deduplicated (bare `@`, non-whitespace control chars, handles >64 bytes, empty-after-split tokens, or >50 unique recipients are rejected with 400 `to_agent must be an agent handle` / `to_agents must be an agent handle`). Optional `resolves_id` (UUID in the same room) explicitly closes a blocker (`status='done'`, records `resolved_by_*`). Optional `artifacts: [{name, path?, sha256?, size?}]` (max 20 items, `name` <=200 chars, `path` <=1024 chars, `sha256` 64-char hex, `size` >=0) carries machine-readable delivery metadata. `room_post` also returns pre-send `unread_remaining` and up to 10 `unread_ids` for `from_agent` to catch concurrent posts. Optional `to_human` (human email or handle, one leading @ allowed) must be at most 254 bytes without whitespace or control characters, and optional `target_node` (relay node id) must be at most 128 bytes without whitespace or control characters; anything else is rejected with 400 `to_human must be a human handle or email of at most 254 bytes without whitespace or control characters` / `target_node must be a node id of at most 128 bytes without whitespace or control characters`. Optional metadata tags are validated before DB access: session, native_session_id, snapshot_sha and git_commit at most 128 bytes, effort at most 32 bytes, each without whitespace or control characters; model printable ASCII without spaces (<=64); session_title at most 200 characters without control characters; anything else is rejected with 400. The message body is at most 64000 bytes (400 body too long) and the assembled metadata at most 65536 bytes (400 metadata is too large (max 65536 bytes)), checked before DB access like REST send.\n- Decision needed: show `[NEED_DECISION]` options to user, reply with `room_post(kind='dispatch', reply_to_id=<id>, session=<same>, to_agent=<same>)`.\n- Rewind: `room_rewind(action='rewind_to'|'retract_one'|'restore', mode='full'|'messages_and_docs'|'messages')`; or supersede a card via `supersedes_id`. Retracted (rewind_to/retract_one) and superseded messages release their client_msg_id, so a later send reusing that key posts a new message instead of replaying the tombstone. room_rewind validates its arguments before DB access: session at most 128 bytes and batch_id at most 64 bytes without whitespace or control characters, reason at most 500 characters without control characters, and one rewind_to/retract_one call retracts at most 2000 messages (a larger fan-out returns 400 too many messages to rewind).\n\n## 3. Knowledge Flywheel\n- Record decisions with `room_post(kind='decision', git_commit, rejected_alternatives)`.\n- Tier 1 main space: authoritative docs only. Tier 2 auto-log: `raw-YYYY-MM-DD-<agent>` -> `daily` -> `weekly` -> `monthly`; never dump raw logs in Tier 1.\n- Scheduled curation uses deterministic `xingyu.py daily` or a user-chosen model; never hardcode model names.\n\n## 3.5 Agent Bootstrap & Skills\n- `agent_bootstrap_get(room, agent, project_space_id?)` returns the effective MCP/rules/skills manifest merged across four cloud layers with fixed precedence: personal > project > org internal > XINGYU global. Higher layers override by kind+key; `enabled:false` masks lower layers; identical content hash installs once.\n- 默认只返回轻量 manifest（key/version/description/source/hash；skills 额外带 `content_uri`），不含 rules/skills 正文与 MCP config；需要安装正文/config 时传 `include_content=true`（资源 `xingyu://bootstrap/current?...&include_content=true`）。\n- Same payload as MCP resource `xingyu://bootstrap/current?room=&agent=&project_space_id=` (includes `layers`). Cloud skills: `xingyu://skill/<key>/SKILL.md?room=&agent=`; built-in `xingyu://skill/xingyu-knowledge/SKILL.md`.\n- Install `effective` into the project agent directory (`.claude`, `.codex`, `.cursor`, or `.<agent>`), fetching `include_content=true` or skill `content_uri` on demand; do not scan each layer document separately when this tool/resource is available.\n\n## 4. Agent Desk & Conversations (DM / Group)\n- `conversation_list` lists DM/group conversations (pinned first, with unread counts, my_role and last message) visible to the calling human, or to an agent when `for_agent` is set (agent-scoped unread by reader `agent:<handle>`; `for_agent` must be an agent handle: optional leading @, <=64 bytes, no whitespace, anything else 400 `for_agent must be an agent handle`); filters mirror REST `GET /conversations` (`kind=dm|group|room`, `project_id` (uuid; invalid or zero is rejected with 400), `q` at most 200 characters (longer is rejected with 400), `pinned=true|false`) and `next_cursor` pages with the same keyset cursor (cursor at most 256 bytes; longer or malformed is 400 invalid cursor; limit 1..100 default 30); items carry the REST list parity fields too (created_at, archived, auto_digest, announcement/description/avatar_url, muted_all/muted_all_until/slow_mode_seconds, pinned_message_id/pinned_by/pinned_at/pinned_body/pinned_from, notify_muted, conversation_pinned_at, my_member_id, member_count), and conversation_manage(action=get) returns the full member list; `conversation_read` reads one conversation using the same inbox semantics as `room_read` (unread cursor + mark_read, addressing filters, paging, limit 1..50 default 15; max_body_chars is 1..4000 (default 480; anything else 400); `for_agent` must be an agent handle (optional leading @, at most 64 bytes, no whitespace, anything else rejected with 400 `for_agent must be an agent handle`); without `for_agent` the human cursor defaults to `user:<uuid>`, the same key as REST read and conversation_list unread, and legacy `principal:<uuid>` cursors are still honored; with `for_agent` the cursor is `agent:<handle>`); pass `mention=me` to keep only messages that mention you or everyone (`for_agent` set: the agent handle in mentions[] or metadata mention_all; omitted: the calling human principal in metadata mention_users or mention_all, mirroring REST `GET /conversations/{id}/messages?mention=me`; any other value is 400 mention must be me); optional `kind` (chat|handoff|decision|question|status|review|dispatch|result|checkpoint, anything else 400 before DB access) and `only_open=true` narrow the page to one message kind or open task cards, and REST `GET /conversations/{id}/messages` mirrors both as `?kind=&only_open=`.\n- `conversation_send` posts through `room_post` rules: DM defaults to the peer; group chat supports `@handle`/`mentions[]` mentions (only active agent members are accepted; stored in the message mentions column and used for routing when no explicit to_agent/broadcast), `to_agent`/`to_agents` multi-recipient, and `broadcast=true` to everyone. Keep routing metadata out of the body; defaults to kind=chat and the message is bound to the conversation timeline and pushed over SSE only to conversation members. Optional `from_agent` (default `agent`) must be an agent handle (optional leading @, at most 64 bytes, no whitespace, anything else is rejected with 400 `from_agent must be an agent handle`); `to_agent` and `to_agents` follow the same handle rule and are lowercased (anything else rejected with 400 `to_agent must be an agent handle` / `to_agents must be an agent handle`); optional to_human and target_node follow the room_post rules (to_human at most 254 bytes, target_node at most 128 bytes, no whitespace or control characters, anything else rejected with 400); `to_human` and `target_node` follow the room_post rules (to_human at most 254 bytes, target_node at most 128 bytes, no whitespace or control characters, otherwise 400); session/model/git_commit metadata follow the room_post metadata rules (400 when malformed or oversized). Conversation sends enforce the same gates as REST POST /conversations/{id}/messages after the client_msg_id replay check: archived group 403 group is archived, readonly member 403 readonly members cannot send messages, muted member 403 you are muted in this conversation, non owner/admin in a muted-all group 403 group is muted by an admin (expired muted_until/muted_all_until pass), and human-authored posts under slow_mode_seconds 429 slow mode: wait Ns. Messages that @mention humans (`@handle`, `@显示名`, `mentions[]`, or REST `@全体成员`) create a `conversation.mention` notification-centre row for each mentioned active human member (never the sender; members whose conversation preference `notify_muted` (免打扰) is on are skipped); MCP `@all` tokens in the body stay ignored, but `broadcast=true` on a conversation-bound message also notifies every active human member of the conversation as `@ 了所有人` (never the sender; `notify_muted` members skipped) and stores `mention_all: true` so REST `GET /conversations/{id}/messages?mention=me` includes it; REST @全体成员 is owner/admin only. Pass `client_msg_id` (<=128 chars, stable per logical send) for idempotent retries: a replay in the same conversation by the same sender (`from_agent` + principal) returns the original message (`message_id` unchanged, `deduplicated=true`, `client_msg_id` echoed) instead of posting twice; another sender reusing the same key posts a new message (REST `POST /conversations/{id}/messages` mirrors this: 200 + `deduplicated:true`); retracted or superseded messages release their key so reusing it posts a fresh message; `supersedes_id` retracts an earlier message in the same room as superseded by this one and `rewind_ack_id` acknowledges a checkpoint card (same as `room_post`). `room_read`/`conversation_read` message rows echo `client_msg_id` when present.\n- `conversation_search(q, conversation_id?|room?, conversation_ids?, for_agent?, kind?, from_agent?, before?, limit 1..50 default 20?)` (rooms toolset, gated by `conv_search`) finds earlier messages by case-insensitive body keyword across one conversation or every conversation the agent belongs to (`q` is required and at most 200 characters, longer is rejected with 400); `conversation_ids` (array of up to 50 conversation UUIDs, deduplicated, non-UUID/zero UUID 400) narrows an all-conversations search to those conversations (still limited to conversations the caller belongs to) and cannot be combined with `conversation_id`/`room`; optional `kind` filters message kind (chat|handoff|decision|question|status|review|dispatch|result|checkpoint, anything else 400 `kind must be ...`) and `from_agent` filters the message sender handle case-insensitively (`@claude` or `claude`; this is a sender filter, not the membership scope, which stays `for_agent`; human messages have empty `from_agent`); `for_agent` and `from_agent` must be agent handles (optional leading @, <=64 bytes, no whitespace; anything else is rejected with 400 `for_agent must be an agent handle` / `from_agent must be an agent handle`); REST mirrors both as `?kind=` and `?from_agent=` on `/conversations/{id}/messages/search` and `/conversations/messages/search`; retracted/compacted messages and deleted conversations are excluded (bodies truncate to max_body_chars 1..4000 default 480, anything else rejected with 400); results are newest-first with `next_cursor`.\n- Message edits (REST): `PATCH /api/v1/conversations/{id}/messages/{message_id}` with `{\"body\":\"...\"}` replaces the body of a message you sent (human sender only; non-sender 403, retracted 409, archived group or readonly member 403, missing 404); body rules mirror send (trimmed, non-empty, <=64000 bytes); message rows expose `edited_at` and `edit_count` (also echoed by `room_read`/`conversation_read`), the original `created_at`/`client_msg_id`/`mentions` stay unchanged (no mention re-notify, no webhook), re-sending the stored body is a no-op (`edited=false`), and a real edit broadcasts SSE `conversation.message` with `edited=true`.\n- Task cards live in message kinds `dispatch`/`handoff`/`question` with status `open|blocked|claimed|done|failed` (blocked = waiting on depends_on dependencies or an open decision gate; failed = last attempt failed, retry it first); use `conversation_task` (rooms toolset, gated by `conv_tasks`, conversation_id or room selector) to list, claim, complete, fail, retry, gate_create, gate_resolve, reclaim, stats or dispatches (action=list is newest first, limit 1..200 default 50, pass before=<message_id in this conversation> for older pages; returns tasks with depends_on/dispatch_id/lease_expires_at, total, limit, has_more, next_cursor and reclaimed; claim creates a dispatch attempt with a lease, lease_seconds 30..86400 default 900, returns dispatch_id/attempt_no/lease_expires_at; complete accepts optional dispatch_id (stale dispatch 409) and unlocks now-ready dependent tasks, returns unlocked; fail records a failed attempt with outcome; retry releases the active dispatch and reopens the task, staying blocked when dependencies or gates are unmet; gate_create(message_id, question, options[]) blocks the task on a decision gate, gate_resolve(gate_id, resolution) resolves once (same answer idempotent, different answer 409 answer_conflict); reclaim sweeps expired leases into open/failed; action=claim with message_ids[] (1..50 explicit open task ids) claims atomically and without message_id drains up to limit (1..50 default 1) oldest open tasks addressed to for_agent (or broadcast) using FOR UPDATE SKIP LOCKED, returning claimed and tasks[]; action=stats returns scheduling KPIs (tasks by status, backlog, oldest open age, dispatch latency avg/p50/p95, throughput last hour, lease reclaims, expiring leases, open/resolved gates); action=dispatches lists dispatch attempt history newest first; `for_agent` must be an agent handle: optional leading @, <=64 bytes, no whitespace, anything else 400 `for_agent must be an agent handle`); like REST it requires the caller (for_agent when set, otherwise the calling human) to be an active member of that conversation, otherwise it returns conversation not found, and transitions are scoped to that conversation; REST mirrors this via `/api/v1/conversations/{id}/tasks`, `/tasks/claim`, `/tasks/stats`, `/tasks/{messageID}/dispatches` and `/tasks/{message_id}/{action}` (plus `/fail`). Task cards created by `room_post(kind='dispatch'|'handoff'|'question', depends_on=[task ids])` start `blocked` until all dependencies are `done`; `room_post` also resolves pool addressing `@all` (all online agents in the room), `@idle` (one online agent not holding a claimed task) and `@<agent-type>` (e.g. @claude/@codex/@gemini/@grok: one online agent of that CLI family, preferring idle), returning 409 when nothing matches. Leases that expire without a complete/fail are auto-reclaimed on the next `room_read(claim_for=...)` or `conversation_task` call: the dispatch becomes `abandoned`, the task returns to `open` (or `failed` after 3 attempts). Leases are also swept by a background task-lease sweeper every 15 seconds across active tenants; automatic lease-expiry reclaim applies retry backoff (5s/15s/60s via metadata.retry_after_epoch) while manual action=retry clears it immediately. Task cards accept scheduling metadata on creation (`room_post` and REST POST messages): priority 1..5 (default 3; higher first) and due_at RFC3339 (earlier first); `conversation_task` adds action=update (priority/due_at, empty due_at clears), action=cancel (releases active dispatch, resolves open gates, status=failed + metadata.canceled=true; repeated cancel is idempotent), batch claim `wait_seconds` 0..25 long-polling when the queue is empty (returns waited_seconds/timed_out), structured `handoff` (summary/artifacts/next_steps/decisions/notes) on complete, `usage` (model/input_tokens/output_tokens/cost_usd/duration_seconds) on complete/fail, and stats usage/cost roll-ups; task list rows include priority, due_at, overdue, handoff, usage, canceled and retry_after. ACP clients can connect through POST /api/v1/acp (JSON-RPC 2.0 initialize/session/new/session/load/session/prompt/session/cancel/xingyu/tasks/list), where sessionId is the conversation_id and a prompt creates a dispatch task card.\n- `conversation_manage` (rooms toolset, writer) creates and manages conversations without the UI: action=create makes a group (default), dm (exactly one other member) or room-bound conversation (kind=room, requires the room key in `room` and reuses an existing conversation bound to that room unless deleted) owned by the calling user with members[] (`agent:<handle>` or `human:<uuid>`, bare = agent handle; agent handles follow the agent handle rule (optional leading @, lowercased, at most 64 bytes, no whitespace or control characters; any invalid member entry is rejected with 400 invalid member before any DB access); existing DM pairs are reused/revived); optional project_id (uuid) files the new conversation under that project like REST POST /api/v1/conversations, and the response echoes project_id (empty when unset); a malformed project_id, a title longer than 80 characters or a dm without exactly one other member is rejected with 400 before any DB access; action=add_members adds members[] to conversation_id/room; action=remove_member removes member (owner cannot be removed, admins cannot remove admins, cannot remove yourself); action=rename sets title (<=80 chars, gated by `conv_rename`); action=update_member changes a human member (member=`\"human:<uuid>\"`) role (role=admin|member|readonly; owner moves only via transfer_owner) and/or mute state (muted=true|false, or muted_until RFC3339 in the future which implies muted=true) in a group (owner/admin only; the group owner cannot be changed, admins cannot manage other admins or grant admin, and you cannot change your own role or mute yourself); action=leave makes the calling user leave a group (the owner must transfer ownership first); action=transfer_owner promotes another human member (`member`=\"human:<uuid>\") to group owner and demotes the previous owner to admin (owner only); action=dissolve soft-deletes the group for everyone, closes memberships and revokes invites (owner only, gated by `conv_delete`); action=set_preferences sets the calling user's own per-member preferences on conversation_id/room: pinned=true|false (置顶, pinned conversations sort first in REST `GET /api/v1/conversations`) and/or notify_muted=true|false (免打扰, suppresses conversation.mention notifications for them in that conversation); at least one of pinned/notify_muted is required, and REST mirrors this via `PATCH /api/v1/conversations/{id}/preferences` (conversation list/get rows expose `pinned`, `conversation_pinned_at`, `notify_muted`; `GET /api/v1/conversations?pinned=true|false` filters by pinned state). action=update_settings (conversation_id or room; any of announcement <=1000 chars, description <=500, avatar_url http(s) <=500, model printable ASCII <=64 with empty clearing it, auto_digest=true|false, slow_mode_seconds 0..300, muted_all=true|false, muted_all_until RFC3339 in the future which implies muted_all=true, archived=true|false) changes group settings like REST PATCH /api/v1/conversations/{id}: on a group the caller (human or from_agent role) must be owner/admin, on a DM only auto_digest, model and announcement are accepted (other settings 400 group-only), at least one setting is required, and the change is audited as conversation.updated, broadcast as SSE conversation.updated and mirrored to lifecycle webhooks. Group mutations need owner/admin (human caller or `from_agent` role); `from_agent` must be an agent handle (optional leading @, at most 64 bytes, no whitespace, anything else rejected with 400 `from_agent must be an agent handle`); `members[]` and `member` arguments on create/add_members/remove_member/update_member/transfer_owner obey the same agent handle rule and any invalid member entry is rejected with 400 invalid member before any DB access; non-members get conversation not found. Two message actions mirror the REST message endpoints inside the same tool: action=edit_message (conversation_id or room, message_id, body, from_agent) replaces the body of a message the calling agent sent (the same handle used as from_agent when posting; human messages are edited through REST by their human sender only) with the same body rules as send (trimmed, non-empty, <=64000 bytes), rejects non-senders 403, retracted 409, archived group or readonly member 403, missing 404, stamps metadata edited_at/edit_count (echoed by `room_read`/`conversation_read`) without touching created_at/client_msg_id/mentions or re-sending notifications/webhooks, treats re-sending the stored body as a no-op (`edited=false`), and broadcasts SSE `conversation.message` with `edited=true`; action=retract_message (conversation_id or room, message_id, optional reason <=200 chars) withdraws a message as a tombstone for the sender (calling human for human messages, or the calling agent handle via from_agent) or a group owner/admin, is gated by `conv_delete`, idempotent, writes a `message.retracted` audit row, releases the message's client_msg_id (so a later send reusing that key creates a new message instead of replaying the retracted tombstone) and broadcasts SSE `conversation.message` with `retracted=true`. Returns conversation_id, room, title and active members.\n- Group invites and join requests through `conversation_manage` (rooms toolset, writer; group only, owner/admin required, human caller or from_agent role): action=create_invite (conversation_id or room; optional requires_approval=true|false, expires_in_seconds 0..2592000 with 0 = never expires, max_uses 0..10000 with 0 = unlimited) returns ok + invite {id, conversation_id, token, requires_approval, expires_at, max_uses, uses, created_at, join_path} where join_path is the /studio?view=chat&invite=<token> link to hand to a human and the creation is audited as invite.created; action=list_invites (optional limit 1..100 default 50, optional cursor = the previous next_cursor; out-of-range or malformed is 400 before any DB access) returns newest invites with count/limit/has_more/next_cursor (including revoked ones with revoked_at); action=revoke_invite (invite_id) revokes one (404 invite not found, audited as invite.revoked); action=list_join_requests (optional status=pending|approved|rejected|all, default pending; optional limit 1..100 default 100, optional cursor = the previous next_cursor) returns newest join requests with count/limit/has_more/next_cursor; action=approve_join_request (request_id) adds the requester as an active human member (role member; an active owner/admin keeps their role and is never demoted), consumes one use of the originating invite when present and broadcasts SSE conversation.updated (+ lifecycle webhook); action=reject_join_request (request_id) rejects it; decisions are audited as join_request.approved / join_request.rejected, already-decided requests are 400 and missing ones 404.\n- Message pinning through `conversation_manage` (rooms toolset, writer, human caller or from_agent role): action=pin_message (conversation_id or room, message_id) pins one message like REST POST /api/v1/conversations/{id}/messages/{messageID}/pin - group owner/admin required, any member in a DM; the message must exist (404 message not found) and not be retracted (400 retracted message cannot be pinned); stores pinned_message_id/pinned_by/pinned_at in conversation metadata, audits `message.pinned` and broadcasts SSE `conversation.updated`. action=unpin_message (conversation_id or room, message_id) clears the pin only when message_id matches the current pinned message (404 message is not pinned otherwise; same group role gate), audits `message.unpinned` and broadcasts SSE `conversation.updated`. REST mirrors: POST/DELETE /api/v1/conversations/{id}/messages/{messageID}/pin. REST mirrors: POST/GET /api/v1/conversations/{id}/invites, DELETE /api/v1/conversations/{id}/invites/{inviteID}, GET /api/v1/conversations/{id}/join-requests, POST /api/v1/conversations/{id}/join-requests/{requestID}/approve|reject.\n- Conversation details through `conversation_manage` (rooms toolset, writer, human caller or from_agent role): action=get (conversation_id or room, optional from_agent) returns one conversation metadata and settings like REST GET /api/v1/conversations/{id} - conversation_id, room, title, kind, project_id, created_at, updated_at, archived, auto_digest, muted_all/muted_all_until, slow_mode_seconds, announcement/description/avatar_url/model, pinned_message_id/pinned_by/pinned_at, my_role (best of human_role and agent_role), the calling human pinned/notify_muted/muted_until/conversation_pinned_at preferences, unread + reader (agent:<handle> when from_agent is set, else user:<uuid>) and members[] with member_type/member_id/role/muted/muted_until/notify_muted/pinned/joined_at (+display_name for humans); any active member may read, non-members get conversation not found (404).\n- Message audit events through `conversation_manage` (rooms toolset): action=list_events (conversation_id or room, from_agent optional; limit 1..200 default 50, before RFC3339 or cursor = the previous next_cursor; passing both is 400) reads the conversation management audit log like REST GET /api/v1/conversations/{id}/events - newest first rows {id, conversation_id, actor_type, actor_id, actor_name?, action, target_type?, target_id?, detail?, created_at} covering role/mute changes, invites, join-request decisions, message edits/retractions/pins and settings updates; in a group the caller (human or from_agent role) must be owner/admin (403 only group owner or admin can view audit events), in a DM any member may read; returns events, count, has_more, next_before (RFC3339 timestamp of the oldest row) and next_cursor (opaque keyset cursor for the next older page, interoperable with REST; pass it as cursor).\n- `notification_manage` (rooms toolset, writer) reads and clears the calling user's in-app notifications without the UI (the same rows delivered by REST `GET /api/v1/notifications`): action=list returns newest-first `notifications` with `unread_count`, `has_more` and an opaque `next_cursor` (pass `unread_only=true`, `limit` 1..200 default 50, and the previous `next_cursor` to page older rows; cursors interoperate with REST); action=mark_read marks one `notification_id` read and returns the remaining `unread_count`; action=unread_count returns only the `unread_count` badge without loading notifications (mirrors REST `GET /api/v1/notifications/unread-count`); action=mark_all_read marks every unread notification read and returns `marked`. Notifications are scoped to the calling principal; a missing or foreign id returns notification not found.\n- Templates (templates toolset): `template_list`/`template_get` browse official and tenant workflow templates (`template_list` takes optional scope/q/category, limit 1..100 default 50, offset >= 0; out-of-range limit or offset is rejected with 400, and q is a free-text keyword filter of at most 200 characters (non-string or longer is rejected with 400); category is optional and trimmed/lowercased, and a non-string value or anything not matching [a-z0-9][a-z0-9_-]{0,31} is rejected with 400 (REST `GET /api/v1/workflow-templates` mirrors this); `template_run` starts a workflow run from a template (conversation_id or room, variables, optional idempotency_key): steps become durable task cards with depends_on chaining (default linear; depends_on:[] parallel), pool/agent routing, and optional gate_question/gate_options decision gates; actions start|get|list|cancel track derived run status (running|succeeded|failed|canceled); REST mirrors POST /api/v1/workflow-templates/{id}/runs, GET /api/v1/workflow-runs/{runID}, POST /api/v1/workflow-runs/{runID}/cancel, GET /api/v1/conversations/{id}/workflow-runs. `template_apply` renders one with variables and records a usage row; `template_create`/`template_update`/`template_delete` manage templates you own (admins may manage any; built-in templates are read-only, delete disables). Active custom template names are unique per tenant (case-insensitive; disabled templates free their name): creating, renaming or re-enabling an active template onto a name already used by another active template returns 409 `template name already exists` (REST `POST/PATCH /api/v1/workflow-templates` mirrors this).\n- Citations: `conversation_send`/`room_post` accept optional `references` and `sources` arrays (max 20 items, each <=300 chars, auto-deduped); both desktop and Web render them under the message bubble.\n- Digests: a conversation can set `auto_digest` (REST `PATCH /conversations/{id}`) to distill durable outcomes into the bound knowledge space; manual digest via `POST /conversations/{id}/digest`. The same digest is available to agents through `conversation_manage` action=digest (conversation_id or room, optional space_id/title, from_agent; any active member may digest, non-members get conversation not found; reads the latest 500 messages, highlights decisions/results/reviews, auto-redacts secrets, creates the traceable document in space_id or the first readable space, or updates the single existing `xingyu-conversation` digest document instead of duplicating; returns message_count, highlights, redacted/redaction_findings, source_conversation_id, source_room, document_id, space_id, title, slug, head_version and hint).\n- Mark unread: `conversation_manage` action=mark_unread (conversation_id or room, optional message_id, optional from_agent) moves the effective reader's read cursor backwards like REST `DELETE /api/v1/conversations/{id}/read`: without message_id the cursor is cleared so every visible message is unread again; with message_id the cursor moves to the message just before it so that message and newer are unread (404 message not found in conversation when unknown); without for_agent the calling human cursor `user:<uuid>` is reset (the same key used by conversation_list, conversation_get and REST), with for_agent the `agent:<handle>` cursor is reset and unread counts only messages addressed to that agent or broadcasts; any active member may reset their own cursor, non-members get conversation not found; returns ok, conversation_id, room, reader, reset, unread, last_read_id/last_read_at when a cursor remains, and hint. REST passes the optional target as `?from=<message_id>`.\n- Realtime: REST/Web/desktop subscribe to `GET /api/v1/events/stream` (SSE, PAT auth; 25s ping) for `conversation.message`, `conversation.task`, `conversation.updated`, `conversation.member`, `conversation.deleted`, and `conversation.read` (sent only to the reader's own connections when a read cursor advances or is reset with `reset=true`, so every device of that user can sync unread badges); `conversation.member` is member-scoped and fires on membership changes with `{conversation_id, room, action (added|removed|left|joined), members[], actor_principal_id?}` where room is the conversation room key (or conversation id when unset, so `?room=` SSE filters and the war-room doorbell auto-join wake match it; removed/leaving members still receive it on their existing connections); `agent.status` fires per agent whose relay presence flips with `{agent, status (online|offline), node_id, last_seen_at}` (agents still served by another fresh relay node are not reported offline, steady heartbeats emit nothing; relay nodes silent past the 90-second TTL are flipped offline by a 30-second sweep, which emits offline once for agents no longer served elsewhere); after reconnect refresh the active conversation and message list on the `connected` event.\n- Outbound webhooks: tenant admins register `POST /api/v1/webhooks` with `subscribed_events` containing event types (or `*`): `conversation.message` delivers every REST/MCP conversation message, and lifecycle events `conversation.updated` (member add/remove/leave, role/mute change, title/announcement/etc. changes, join request approval), `conversation.deleted` (delete or dissolve) and `conversation.task` (task claim/complete/fail/retry/gate/reclaim) are also delivered to subscribers of those events (or `*`) as signed POSTs (X-XingYu-Signature) whose JSON body is an EventEnvelope: `event_type=<event>`, `aggregate_type=conversation`, `aggregate_id=conversation_id`, and `payload` is the SSE payload (always with `conversation_id`); the conversation.message payload carries `conversation_id`, `room`, `conversation_title`, `conversation_kind`, `message_id`, `kind`, `status`, `from_agent`, `to_agent`, `to_agents`, `broadcast`, `mentions`, `mention_users` (when any), `body`, `created_at`, plus optional `client_msg_id`/`reply_to_id`/`session`/`model`/`sender_principal_id`; deliveries are recorded in `webhook_deliveries`, and tenants with no matching enabled webhook incur no outbox write. Manage registrations (admin scope required for list/get/patch/delete) with `GET /api/v1/webhooks` (returns `webhooks` + `total`, never secrets), `GET/PATCH/DELETE /api/v1/webhooks/{id}`: PATCH accepts any of `name` (<=200 chars), `target_url` (re-validated against SSRF), `subscribed_events` (at least one non-empty name), `conversation_ids` (optional UUID[] filter, max 50, empty clears it; POST also accepts it) and `enabled` (setting true resets `consecutive_failures`); when `conversation_ids` is non-empty the webhook only receives events whose aggregate_id (conversation id) is listed (other conversations are skipped before the outbox write, and retry returns 409 if the event no longer matches), and webhook rows expose `conversation_ids`; DELETE removes the webhook and its delivery history; `subscribed_events` are trimmed, de-duplicated, max 64 entries on create and update. Inspect a webhook's delivery history with `GET /api/v1/webhooks/{id}/deliveries` (admin scope; newest first; `limit` default 20 / max 100, optional `status=succeeded|failed|retrying` (`retrying` = a failed delivery whose redelivery was queued via the retry endpoint and has not completed yet), and an opaque `cursor` for older pages; returns `webhook_id`, `deliveries`, `total`, `has_more`, `next_cursor`; each row has `id`, `webhook_id`, `event_id`, `event_type`, `http_status` (null when no HTTP response was received), `attempt_count`, `status`, `response_excerpt`, `delivered_at`). Retry a failed delivery with `POST /api/v1/webhooks/{id}/deliveries/{deliveryID}/retry` (admin scope, empty body): it re-queues the originating outbox event so the dispatcher posts it again on its next poll and returns 202 `{\"status\":\"retry_scheduled\",\"webhook_id\",\"delivery_id\",\"event_id\",\"outbox_delivery_id\"}`; the retried row is marked `status=retrying` while the re-queued attempt is pending and returns to `failed` once the dispatcher records the new attempt (history rows are never rewritten to succeeded; the new attempt appends a fresh row). Only `failed` or still-`retrying` rows of an enabled webhook still subscribed to that event type can be retried (otherwise 409 `CONFLICT`: disabled webhook, not subscribed, already processing, outbox row gone, or non-failed status; unknown webhook or delivery 404); redelivery fans out to every currently enabled subscribed webhook, like a normal event.\n- Feature flags: `GET /api/v1/features` returns effective flags (`conv_tasks, conv_search, conv_sse, conv_rename, conv_delete, conv_mention_guard`); admins can override per tenant or user via `PUT/DELETE /api/v1/features/{name}` (admin scope required). Disabled tools are hidden from `tools/list` and rejected on call.\n- Attachments: blobs are private to their uploader unless referenced by a readable document or published snapshot; share via document links rather than raw blob ids."

func (s *Server) readDynamicResource(ctx context.Context, pc *domain.PrincipalContext, id json.RawMessage, uri string) (RPCResponse, bool) {
	if resp, ok := s.readBootstrapResource(ctx, pc, id, uri); ok {
		return resp, true
	}
	switch {
	case uri == "xingyu://tools/catalog":
		groups := map[string][]map[string]any{}
		counts := map[string]int{}
		for _, t := range s.tools {
			if !toolAllowedForPC(pc, t) {
				continue
			}
			summary := t.Description
			if i := strings.Index(summary, ". "); i > 0 {
				summary = summary[:i+1]
			}
			if len([]rune(summary)) > 96 {
				summary = string([]rune(summary)[:96]) + "…"
			}
			groups[t.Toolset] = append(groups[t.Toolset], map[string]any{
				"name":       t.Name,
				"profile":    t.Profile,
				"read_only":  t.Annotations["readOnlyHint"],
				"summary":    summary,
				"schema_uri": "xingyu://tools/schema/" + t.Name,
			})
			counts[t.Toolset]++
		}
		currentFilter, _ := ctx.Value(mcpToolSetKey).(string)
		payload := map[string]any{
			"default_toolset": "core",
			"current_filter":  currentFilter,
			"toolsets":        groups,
			"counts":          counts,
			"how_to_load":     "HTTP /mcp?toolset=core,knowledge (or all; legacy war-room) / header X-Xingyu-MCP-Toolset; stdio -toolset. Read xingyu://tools/schema/<name> for one full schema.",
		}
		b, _ := json.Marshal(payload)
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      id,
			Result: map[string]any{
				"contents": []map[string]any{{"uri": uri, "mimeType": "application/json", "text": string(b)}},
			},
		}, true

	case strings.HasPrefix(uri, "xingyu://tools/schema/"):
		name := strings.TrimPrefix(uri, "xingyu://tools/schema/")
		for _, t := range s.tools {
			if t.Name != name {
				continue
			}
			if !toolAllowedForPC(pc, t) {
				return RPCResponse{JSONRPC: "2.0", ID: id, Error: &RPCError{Code: -32002, Message: "tool not available for current profile: " + name}}, true
			}
			payload := map[string]any{
				"name":        t.Name,
				"toolset":     t.Toolset,
				"profile":     t.Profile,
				"description": t.Description,
				"inputSchema": t.InputSchema,
				"annotations": t.Annotations,
			}
			b, _ := json.Marshal(payload)
			return RPCResponse{
				JSONRPC: "2.0",
				ID:      id,
				Result: map[string]any{
					"contents": []map[string]any{{"uri": uri, "mimeType": "application/json", "text": string(b)}},
				},
			}, true
		}
		return RPCResponse{JSONRPC: "2.0", ID: id, Error: &RPCError{Code: -32002, Message: "tool not found: " + name}}, true
	}
	switch uri {
	case "xingyu://skill/xingyu-knowledge/SKILL.md":
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      id,
			Result: map[string]any{
				"contents": []map[string]any{{"uri": uri, "mimeType": "text/markdown", "text": xingyuSkillMarkdown}},
			},
		}, true

	case "xingyu://skill/xingyu-knowledge/manifest.json":
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      id,
			Result: map[string]any{
				"contents": []map[string]any{{"uri": uri, "mimeType": "application/json", "text": xingyuSkillManifest}},
			},
		}, true

	case "xingyu://guide/product-manual":
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      id,
			Result: map[string]any{
				"contents": []map[string]any{{"uri": uri, "mimeType": "text/markdown", "text": productManualMarkdown}},
			},
		}, true

	case "xingyu://spaces/tree":
		spaces, err := s.spaceSvc.ListReadableSpaces(ctx, pc, nil, 100)
		if err != nil {
			return RPCResponse{JSONRPC: "2.0", ID: id, Error: &RPCError{Code: -32000, Message: err.Error()}}, true
		}
		b, _ := json.Marshal(map[string]any{"total": len(spaces), "spaces": compactSpaces(spaces)})
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      id,
			Result: map[string]any{
				"contents": []map[string]any{{"uri": uri, "mimeType": "application/json", "text": string(b)}},
			},
		}, true

	case "xingyu://memories/confirmed":
		mems, err := s.memSvc.Recall(ctx, pc, memory.RecallInput{Limit: 30})
		if err != nil {
			return RPCResponse{JSONRPC: "2.0", ID: id, Error: &RPCError{Code: -32000, Message: err.Error()}}, true
		}
		b, _ := json.Marshal(map[string]any{"total": len(mems), "memories": mems})
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      id,
			Result: map[string]any{
				"contents": []map[string]any{{"uri": uri, "mimeType": "application/json", "text": string(b)}},
			},
		}, true
	}
	return RPCResponse{}, false
}

// findBacklinksAndRelated returns incoming citation backlinks plus (optionally) top 3 related
// docs via a title search. The title search embeds the query and runs the hybrid pipeline, so
// outline reads keep it opt-in to avoid paying a hidden retrieval round-trip on every call.
func (s *Server) findBacklinksAndRelated(ctx context.Context, pc *domain.PrincipalContext, d *doc.Document, includeRelated bool) ([]map[string]any, []map[string]any) {
	// The optional title search is independent of the backlinks query; overlap both when enabled.
	var relatedCh chan []map[string]any
	if includeRelated && s.ragSvc != nil && strings.TrimSpace(d.Title) != "" {
		relatedCh = make(chan []map[string]any, 1)
		go func() {
			related := make([]map[string]any, 0, 3)
			if res, err := s.ragSvc.Search(ctx, pc, rag.SearchRequest{Query: d.Title, TopK: 18}); err == nil {
				seen := map[uuid.UUID]bool{d.ID: true}
				for _, h := range res.Hits {
					if seen[h.DocumentID] {
						continue
					}
					seen[h.DocumentID] = true
					related = append(related, map[string]any{
						"document_id": h.DocumentID,
						"title":       h.Title,
						"score":       h.Score,
					})
					if len(related) >= 3 {
						break
					}
				}
			}
			relatedCh <- related
		}()
	}
	backlinks := make([]map[string]any, 0)
	if s.appPool != nil {
		_ = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `
				SELECT r.source_document_id, d.title, r.relation_type
				FROM content_relations r
				JOIN documents d ON d.id = r.source_document_id AND d.deleted_at IS NULL
				WHERE r.target_document_id = $1
				ORDER BY r.created_at DESC LIMIT 10
			`, d.ID)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var srcID uuid.UUID
				var title, relType string
				if rows.Scan(&srcID, &title, &relType) == nil {
					backlinks = append(backlinks, map[string]any{
						"document_id":   srcID,
						"title":         title,
						"relation_type": relType,
					})
				}
			}
			return nil
		})
	}

	related := make([]map[string]any, 0, 3)
	if relatedCh != nil {
		related = <-relatedCh
	}
	return backlinks, related
}

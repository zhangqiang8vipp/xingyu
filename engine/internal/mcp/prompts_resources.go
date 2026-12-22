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

const productManualMarkdown = "# XINGYU Playbook (Compact)\n\n## 0. Toolsets (Progressive Disclosure)\n- Default `tools/list` exposes only **core** (7 tools): `space_list`, `knowledge_search`, `document_get`, `document_patch`, `document_create`, `room_read`, `room_post`.\n- Optional toolsets loaded on demand: `knowledge` (`document_list`, `context_pack`, `knowledge_health`, `knowledge_check_contradictions`), `memory` (`memory_recall`, `memory_remember`), `docs` (`document_update`, `document_propose`, `proposal_review`, `conflict_resolve`, `document_archive`, `relation_create`), `rooms` (`room_rewind`, `room_lease`), `publish` (`publication_preview`, `publication_apply`), `admin` (`space_manage`, `space_members`, `access_manage`, `page_get`, `page_update`, `attachment_list`).\n- Load with HTTP `/mcp?toolset=core,knowledge` (or `?toolset=all`; legacy `?profile=war-room`) or stdio `-toolset`. Without reloading, read resource `xingyu://tools/catalog` then `xingyu://tools/schema/<name>`.\n- Common merges: history/relations -> `document_get(mode='history'|'relations')`; proposals/conflicts -> `knowledge_health(view='proposals'|'conflicts')`; space create/update/invite -> `space_manage(action=...)`; access grant/revoke -> `access_manage(action=...)`; publish/retract -> `publication_apply(action=...)`; URL ingest -> `document_create(source_url=...)`.\n\n## 1. Read & Edit (Token-First, Progressive Disclosure)\n- **Discover (L1 metadata)**: Call `space_list` and read each `space.description` (what lives here / when to search here) to pick the right `space_id`; call `document_list` (knowledge toolset) for the document directory (title + summary).\n- **Directory search (L1)**: For broad or uncertain queries use `knowledge_search(query, space_id, detail='brief')` — returns only title, path, lines and a short preview; pick `chunk_id` then call `document_get(mode='hit', chunk_id, before=0, after=0)` for the body. `detail='auto'` (default) returns top1 full chunk + the rest brief; `chunk_ids=[...]` batch-reads up to 10 hit windows in one call.\n- **Pinpoint answer (L2)**: `knowledge_search(query, space_id (string or array), top_k<=5)` (default `detail='auto'`: top1 is the full chunk, remaining hits are brief directory rows; pass `detail='compact'` only when you need full chunks for every hit). Hits with `snippet_complete=true` are the complete chunk text, cite them directly and do NOT call `document_get` again. Use `min_score_ratio` (e.g. 0.6) to trim low-relevance tail hits. `context_pack(query, space_id, token_budget)` is the one-call search+memories+relations alternative.\n- **Read (L3)**: `document_get` defaults to `outline` (saves tokens); fetch a bounded range with `mode=\"section\", start_line, end_line, max_chars`; for a search hit that needs surrounding context use `mode=\"hit\", chunk_id, before=6, after=6, max_chars=1500` (small window, never the whole chapter). Use `mode='history'` for version history and `mode='relations'` for citation edges.\n- **Edit**: Always use `document_patch` (`replace_text/replace_lines/replace_section/insert_after_heading/append`); reserve `document_update` (docs toolset) for full rewrites.\n- **Clip**: `document_create(space_id, source_url)` fetches a web page safely as Markdown.\n\n## 2. Truth, Health & Publishing\n- Check conflicts before major decisions: `knowledge_check_contradictions(statement)` (knowledge toolset).\n- Audit proposals, conflicts, stale/drifted docs & search misses: `knowledge_health(view='all'|'summary'|'proposals'|'conflicts'|'stale'|'drifted'|'misses')`.\n- Preview before publishing (`publication_preview`, publish toolset); pass `auto_redact=true` to `publication_apply(action='publish')` to sanitize secrets/private IPs; `action='retract'` withdraws.\n\n## 3. Multi-Agent War Room & Relay\n- **Real-Time Streaming (Mandatory)**: NEVER run multi-CLI discussions or sub-tasks silently into local scratch files waiting for all agents to finish before reporting.\n  - For repo-optional multi-model roundtables (algorithm/architecture/review panels, even before a Git repo exists), run: `uv run python engine/scripts/xingyu.py discuss --room <room> -p <cli>:<model>@<effort> -p ... --topic \"...\"`. It auto-ensures Tier-1/Tier-2 spaces, posts kickoff immediately, and streams each agent's result via `room_post` the instant that agent finishes.\n  - If orchestrating manually, post kickoff (`room_post(kind=\"status\")` + per-agent `kind=\"handoff\"`) BEFORE launching CLIs, and post each agent's `room_post(kind=\"result\", reply_to_id=...)` immediately upon completion.\n- **Reasoning Effort**: `room_post` and `xingyu.py` support `effort` (`low/medium/high/xhigh/max`) and `model@effort` shorthand.\n- Call `room_read(room)` first when dispatching to `online_relays` (available `agents`, Git freshness, existing `sessions`) and `active_leases`; **never** dispatch (`kind=\"dispatch\"`) to an agent missing from `online_relays[].agents`.\n- If >=2 PCs are online for the room, ask the user which `target_node` to run on. Stale-Git PCs require `confirm_stale=true`.\n- Reuse existing local CLI sessions via `native_session_id` or `auto_attach=true`; pass `session_title` for unified `[XY:<room>/<session>] <title>` naming.\n- When a CLI posts `kind=\"question\"` (`[NEED_DECISION]`), show options to the user and reply with `room_post(kind=\"dispatch\", reply_to_id=<id>, session=<same>, to_agent=<same>)`.\n- Pass `compact=true` to `room_read` to fold old chatter.\n- **Checkpoint Rewind**: Call `room_rewind` (rooms toolset; `action='rewind_to'|'retract_one'|'restore'`, `mode='full'|'messages_and_docs'|'messages'`) to retract wrong steps/decisions, roll back docs, and signal Relay to restore Git worktrees & CLI sessions; or pass `supersedes_id` in `room_post` to replace an outdated card.\n\n## 4. Knowledge Flywheel & Two-Tier Isolation\n- Record major choices with `room_post(kind=\"decision\", git_commit, rejected_alternatives)`.\n- **Tier 1 (Main Space)**: authoritative docs & confirmed rules only. Never dump raw logs here.\n- **Tier 2 (Auto-Log Subspace)**: `raw-YYYY-MM-DD-<agent>` -> `daily` -> `weekly` -> `monthly`.\n- Never hardcode model names for scheduled curation; let the user pick or use deterministic `xingyu.py daily`."

func (s *Server) readDynamicResource(ctx context.Context, pc *domain.PrincipalContext, id json.RawMessage, uri string) (RPCResponse, bool) {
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
			if len([]rune(summary)) > 160 {
				summary = string([]rune(summary)[:160]) + "…"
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
			"how_to_load":     "HTTP /mcp?toolset=core,knowledge (comma-separated toolsets; all=everything; legacy war-room preset) or header X-Xingyu-MCP-Toolset; stdio -toolset / XINGYU_MCP_TOOLSET. Or read xingyu://tools/schema/<name> for a single full schema without reloading.",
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

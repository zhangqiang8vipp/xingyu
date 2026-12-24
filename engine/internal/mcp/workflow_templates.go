package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/workflowtpl"
)

// Workflow template marketplace MCP tools (V5).
// These are thin wrappers over the shared internal/workflowtpl helpers so agents
// can discover official/tenant templates and apply one with variables to get
// rendered prompts, without going through the REST endpoints.

// templateListQueryMaxRunes bounds the template_list q keyword filter (matches REST ?q=).
const templateListQueryMaxRunes = 200

func workflowTemplateTools() []ToolDef {
	return []ToolDef{
		{
			Name:    "template_list",
			Title:   "工作流模板列表（官方 + 组织）",
			Profile: "reader",
			Toolset: "templates",
			Description: "Use to browse workflow templates (official built-ins plus your tenant's shared/private templates) before applying one. " +
				"Pass scope=all|official|org|mine, optional q/category, limit is 1..100 (default 50), offset is >= 0 (out-of-range limit or offset is rejected with 400); q is a free-text keyword filter of at most 200 characters (non-string or longer is rejected with 400); category is an optional filter that is trimmed and lowercased, and a non-string value or anything not matching [a-z0-9][a-z0-9_-]{0,31} is rejected with 400. Returns id/kind/name/description/category/tags/variables/uses; call template_get for the full definition.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"scope":    map[string]any{"type": "string", "enum": []any{"all", "official", "org", "mine"}},
					"q":        map[string]any{"type": "string"},
					"category": map[string]any{"type": "string"},
					"limit":    map[string]any{"type": "integer"},
					"offset":   map[string]any{"type": "integer"},
				},
			},
		},
		{
			Name:        "template_get",
			Title:       "读取工作流模板详情",
			Profile:     "reader",
			Toolset:     "templates",
			Description: "Use to read one workflow template (built-in id like builtin:code-review or a custom uuid) including its definition (system_prompt, steps, starter_messages, variables) before applying it.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"id": map[string]any{"type": "string"}},
				"required":   []string{"id"},
			},
		},
		{
			Name:    "template_apply",
			Title:   "应用工作流模板并渲染提示词",
			Profile: "writer",
			Toolset: "templates",
			Description: "Use to apply a workflow template with variables (map of name to value); returns rendered system_prompt/steps/starter_message and records a usage row. " +
				"Missing required variables return an error listing missing_variables. Optional conversation_id links the usage to a conversation you belong to.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":              map[string]any{"type": "string"},
					"variables":       map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
					"conversation_id": map[string]any{"type": "string"},
				},
				"required": []string{"id"},
			},
		},
		{
			Name:    "template_create",
			Title:   "创建自定义工作流模板",
			Profile: "writer",
			Toolset: "templates",
			Description: "Use to publish a new workflow template owned by you in this tenant. Provide name and definition (system_prompt/steps/variables); optional description/category/icon/tags/visibility (org shares with the tenant, private keeps it to you). " +
				"Active template names must be unique per tenant (case-insensitive; disabled templates free their name); a duplicate name returns 409 template name already exists. " +
				"Returns the created template with its uuid id, which members can read with template_get and apply with template_apply.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":        map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
					"category":    map[string]any{"type": "string"},
					"icon":        map[string]any{"type": "string"},
					"tags":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"definition":  map[string]any{"type": "object"},
					"visibility":  map[string]any{"type": "string", "enum": []any{"org", "private"}},
				},
				"required": []string{"name", "definition"},
			},
		},
		{
			Name:    "template_update",
			Title:   "更新自定义工作流模板",
			Profile: "writer",
			Toolset: "templates",
			Description: "Use to edit a tenant workflow template you own (admins may edit any); built-in templates are read-only. Only the fields you pass are changed. " +
				"visibility is org|private and status is active|disabled; an active template's name must stay unique per tenant (case-insensitive, 409 template name already exists); returns the updated template.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":          map[string]any{"type": "string"},
					"name":        map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
					"category":    map[string]any{"type": "string"},
					"icon":        map[string]any{"type": "string"},
					"tags":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"definition":  map[string]any{"type": "object"},
					"visibility":  map[string]any{"type": "string", "enum": []any{"org", "private"}},
					"status":      map[string]any{"type": "string", "enum": []any{"active", "disabled"}},
				},
				"required": []string{"id"},
			},
		},
		{
			Name:        "template_delete",
			Title:       "停用自定义工作流模板",
			Profile:     "writer",
			Toolset:     "templates",
			Description: "Use to disable (soft-delete) a tenant workflow template you own (admins may disable any); built-in templates are read-only. Disabled templates disappear from template_list and cannot be applied until re-enabled with template_update(status=active).",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"id": map[string]any{"type": "string"}},
				"required":   []string{"id"},
			},
		},
		{
			Name:    "template_run",
			Title:   "将工作流模板运行为任务卡 DAG（Workflow Run）",
			Profile: "writer",
			Toolset: "templates",
			Description: "Use to instantiate a workflow template into durable task cards (agent_room_messages kind=dispatch) inside a conversation you belong to, forming a dependency DAG. " +
				"action=start (default): template_id (builtin id or custom uuid) + conversation_id or room + optional variables (missing required variables return missing_variables) + optional idempotency_key (<=128 chars, no whitespace/control chars; same tenant+key replays and returns the existing run with idempotent=true). " +
				"Steps run in order: a step without depends_on depends on the previous step (step 0 starts open), depends_on:[] starts open in parallel, explicit depends_on indexes must refer to earlier steps; each step's agent is routed as a pool directive (@all/@idle/@claude/@codex...) or static handle; a step with gate_question (optional gate_options) is created blocked behind a decision gate (gate_id). " +
				"Rendered text is re-checked after variable expansion before any row is written: prompt <=64000 bytes, title <=80 chars, gate_question <=500 chars, gate_options entries <=120 chars and <=8 distinct items, and a non-directive agent must stay a single handle <=64 chars without whitespace, commas or control characters (oversized expansion returns a 400 validation error). " +
				"action=get: run_id -> steps with status/depends_on/gate_id plus derived run status (running|succeeded|failed|canceled), counts (open/blocked/claimed/done/failed), done_steps/failed_steps. " +
				"action=list: conversation_id or room, optional limit 1..50 (default 20) + before=run uuid keyset cursor -> newest-first runs with has_more/next_cursor. " +
				"action=cancel: run_id -> cancels an unfinished run: active dispatches settle failed(workflow_canceled), open gates resolve canceled, and unfinished task cards become failed; canceling a finished or already canceled run is 409/returns the canceled run.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":          map[string]any{"type": "string", "enum": []any{"start", "get", "list", "cancel"}},
					"template_id":     map[string]any{"type": "string"},
					"id":              map[string]any{"type": "string"},
					"run_id":          map[string]any{"type": "string"},
					"conversation_id": map[string]any{"type": "string"},
					"room":            map[string]any{"type": "string"},
					"variables":       map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
					"idempotency_key": map[string]any{"type": "string"},
					"limit":           map[string]any{"type": "integer"},
					"before":          map[string]any{"type": "string"},
				},
			},
		},
	}
}

func templateDBUnavailable() error {
	return domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil)
}

func compactTemplateView(v workflowtpl.View) map[string]any {
	out := map[string]any{
		"id":          v.ID,
		"kind":        v.Kind,
		"name":        v.Name,
		"description": v.Description,
		"category":    v.Category,
		"tags":        v.Tags,
		"visibility":  v.Visibility,
		"status":      v.Status,
		"is_owner":    v.IsOwner,
		"uses":        v.Uses,
		"variables":   v.Definition.Variables,
	}
	if v.Icon != "" {
		out["icon"] = v.Icon
	}
	if v.OwnerID != "" {
		out["owner_id"] = v.OwnerID
	}
	return out
}

// handleTemplateList returns official built-ins plus tenant custom templates visible to the caller.
func (s *Server) handleTemplateList(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	var in struct {
		Scope  string `json:"scope"`
		Q      string `json:"q"`
		Limit  *int   `json:"limit"`
		Offset int    `json:"offset"`
	}
	_ = json.Unmarshal(raw, &in)
	scope, ok := workflowtpl.ScopeFilter(in.Scope)
	if !ok {
		return nil, workflowtpl.ValidationErr("scope must be all, mine, org, or official")
	}
	limit, err := parseMCPLimit(in.Limit, 50, 100)
	if err != nil {
		return nil, err
	}
	if in.Offset < 0 {
		return nil, workflowtpl.ValidationErr("offset must be greater than or equal to 0")
	}
	offset := in.Offset
	// q is a free-text keyword filter: reject non-string values instead of silently dropping
	// them and bound the trimmed keyword to 200 runes, mirroring REST GET /api/v1/workflow-templates.
	var qArg struct {
		Q json.RawMessage `json:"q"`
	}
	_ = json.Unmarshal(raw, &qArg)
	queryRaw, qRawErr := parseMCPStringArg("q", qArg.Q)
	if qRawErr != nil {
		return nil, qRawErr
	}
	query, qErr := parseMCPBoundedText("q", queryRaw, templateListQueryMaxRunes)
	if qErr != nil {
		return nil, qErr
	}
	// category is validated with the same rule as template create/update before any DB access.
	var catArg struct {
		Category json.RawMessage `json:"category"`
	}
	_ = json.Unmarshal(raw, &catArg)
	categoryRaw, cRawErr := parseMCPStringArg("category", catArg.Category)
	if cRawErr != nil {
		return nil, cRawErr
	}
	category, cErr := workflowtpl.NormalizeCategoryFilter(categoryRaw)
	if cErr != nil {
		return nil, cErr
	}
	me := pc.EffectiveUserID()
	isAdmin := workflowtpl.IsAdmin(pc)

	uses := map[string]int64{}
	var custom []workflowtpl.View
	if scope != "official" && s.appPool != nil && pc.TenantID != uuid.Nil {
		err := s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
			// Page through every visible custom template with a keyset cursor instead of a
			// single LIMIT 500 window, so tenants with more than 500 templates are no longer
			// silently truncated before the in-memory scope/q/category filter and pagination.
			var curUpdatedAt *time.Time
			var curID uuid.UUID
			for {
				var rows pgx.Rows
				var err error
				if curUpdatedAt == nil {
					rows, err = tx.Query(ctx, `
						SELECT `+workflowtpl.SelectColumns+`
						WHERE t.tenant_id = $1 AND t.status = 'active'
						  AND (t.visibility = 'org' OR t.owner_id = $2 OR $3::boolean)
						ORDER BY t.updated_at DESC, t.id DESC
						LIMIT 500
					`, pc.TenantID, me, isAdmin)
				} else {
					rows, err = tx.Query(ctx, `
						SELECT `+workflowtpl.SelectColumns+`
						WHERE t.tenant_id = $1 AND t.status = 'active'
						  AND (t.visibility = 'org' OR t.owner_id = $2 OR $3::boolean)
						  AND (t.updated_at, t.id) < ($4, $5)
						ORDER BY t.updated_at DESC, t.id DESC
						LIMIT 500
					`, pc.TenantID, me, isAdmin, *curUpdatedAt, curID)
				}
				if err != nil {
					return err
				}
				batch := 0
				for rows.Next() {
					v, err := workflowtpl.ScanTemplateRow(rows, me.String())
					if err != nil {
						rows.Close()
						return err
					}
					custom = append(custom, v)
					batch++
					if v.UpdatedAt != nil {
						t := *v.UpdatedAt
						curUpdatedAt = &t
					}
					if id, perr := uuid.Parse(v.ID); perr == nil {
						curID = id
					}
				}
				rows.Close()
				if err := rows.Err(); err != nil {
					return err
				}
				if batch < 500 || curUpdatedAt == nil || curID == uuid.Nil {
					break
				}
			}
			ids := make([]string, 0, len(custom)+8)
			for _, t := range workflowtpl.BuiltinTemplates() {
				ids = append(ids, t.ID)
			}
			for _, t := range custom {
				ids = append(ids, t.ID)
			}
			urows, err := tx.Query(ctx, `
				SELECT template_id, COUNT(*) FROM workflow_template_uses
				WHERE tenant_id = $1 AND template_id = ANY($2)
				GROUP BY template_id
			`, pc.TenantID, ids)
			if err != nil {
				return err
			}
			defer urows.Close()
			for urows.Next() {
				var tid string
				var n int64
				if err := urows.Scan(&tid, &n); err != nil {
					return err
				}
				uses[tid] = n
			}
			return urows.Err()
		})
		if err != nil {
			return nil, err
		}
	}
	items := make([]workflowtpl.View, 0, 16)
	builtins := workflowtpl.BuiltinTemplates()
	for i := range builtins {
		builtins[i].Uses = uses[builtins[i].ID]
	}
	if scope == "all" || scope == "official" {
		items = append(items, builtins...)
	}
	for i := range custom {
		custom[i].Uses = uses[custom[i].ID]
		items = append(items, custom[i])
	}
	filtered := workflowtpl.Filter(items, scope, query, category)
	total := len(filtered)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	page := make([]map[string]any, 0, end-offset)
	for _, v := range filtered[offset:end] {
		page = append(page, compactTemplateView(v))
	}
	return map[string]any{
		"templates": page,
		"total":     total,
		"limit":     limit,
		"offset":    offset,
		"hint":      "Call template_get for the full definition, then template_apply with variables to render prompts.",
	}, nil
}

// handleTemplateGet returns one built-in or custom template visible to the caller.
func (s *Server) handleTemplateGet(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, workflowtpl.ValidationErr("invalid arguments")
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, workflowtpl.ValidationErr("id is required")
	}
	if b := workflowtpl.BuiltinByID(id); b != nil {
		if s.appPool != nil && pc.TenantID != uuid.Nil {
			_ = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
				n, err := workflowtpl.UsesCount(ctx, tx, pc.TenantID, id)
				if err != nil {
					return err
				}
				b.Uses = n
				return nil
			})
		}
		return map[string]any{"template": b}, nil
	}
	tid, err := uuid.Parse(id)
	if err != nil {
		return nil, workflowtpl.ValidationErr("template id must be a builtin key or uuid")
	}
	if s.appPool == nil {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
	}
	me := pc.EffectiveUserID()
	isAdmin := workflowtpl.IsAdmin(pc)
	var out workflowtpl.View
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		row, err := workflowtpl.ScanTemplateRow(tx.QueryRow(ctx, `
			SELECT `+workflowtpl.SelectColumns+`
			WHERE t.tenant_id = $1 AND t.id = $2
		`, pc.TenantID, tid), me.String())
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
		}
		if err != nil {
			return err
		}
		canManage := row.IsOwner || isAdmin
		if !canManage && (row.Status != "active" || row.Visibility == "private") {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
		}
		n, err := workflowtpl.UsesCount(ctx, tx, pc.TenantID, row.ID)
		if err != nil {
			return err
		}
		row.Uses = n
		out = row
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"template": out}, nil
}

// handleTemplateApply renders a template with caller-supplied variables and records a usage row.
func (s *Server) handleTemplateApply(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	if !pc.HasProfile("writer") {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
	}
	var in struct {
		ID             string            `json:"id"`
		Variables      map[string]string `json:"variables"`
		ConversationID string            `json:"conversation_id"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, workflowtpl.ValidationErr("invalid arguments")
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, workflowtpl.ValidationErr("id is required")
	}
	vars, err := workflowtpl.NormalizeVars(in.Variables)
	if err != nil {
		return nil, err
	}
	builtin := workflowtpl.BuiltinByID(id)
	var tid uuid.UUID
	if builtin != nil {
		if missing := workflowtpl.MissingVariables(builtin.Definition, vars); len(missing) > 0 {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "missing template variables: "+strings.Join(missing, ", "), map[string]any{"missing_variables": missing})
		}
	} else {
		parsed, err := uuid.Parse(id)
		if err != nil {
			return nil, workflowtpl.ValidationErr("template id must be a builtin key or uuid")
		}
		tid = parsed
	}
	if s.appPool == nil {
		return nil, templateDBUnavailable()
	}
	me := pc.EffectiveUserID()
	isAdmin := workflowtpl.IsAdmin(pc)

	var (
		view      workflowtpl.View
		rendered  workflowtpl.Rendered
		convID    *uuid.UUID
		useID     uuid.UUID
		usedAt    time.Time
		usesTotal int64
		varsJSON  []byte
	)
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		if builtin != nil {
			view = *builtin
		} else {
			row, err := workflowtpl.ScanTemplateRow(tx.QueryRow(ctx, `
				SELECT `+workflowtpl.SelectColumns+`
				WHERE t.tenant_id = $1 AND t.id = $2
			`, pc.TenantID, tid), me.String())
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
			}
			if err != nil {
				return err
			}
			canManage := row.IsOwner || isAdmin
			if row.Status != "active" || (row.Visibility == "private" && !canManage) {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
			}
			view = row
		}
		missing := workflowtpl.MissingVariables(view.Definition, vars)
		if len(missing) > 0 {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "missing template variables: "+strings.Join(missing, ", "), map[string]any{"missing_variables": missing})
		}
		rendered = workflowtpl.RenderDefinition(view.Definition, vars)
		cid, err := workflowtpl.ValidateConversation(ctx, tx, pc.TenantID, me.String(), in.ConversationID)
		if err != nil {
			return err
		}
		convID = cid
		varsJSON, err = json.Marshal(vars)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO workflow_template_uses (tenant_id, template_id, used_by, conversation_id, variables)
			VALUES ($1, $2, $3, $4, $5::jsonb)
			RETURNING id, created_at
		`, pc.TenantID, view.ID, me, convID, varsJSON).Scan(&useID, &usedAt); err != nil {
			return err
		}
		n, err := workflowtpl.UsesCount(ctx, tx, pc.TenantID, view.ID)
		if err != nil {
			return err
		}
		usesTotal = n
		return nil
	})
	if err != nil {
		return nil, err
	}
	payload := map[string]any{
		"use_id":      useID.String(),
		"template_id": view.ID,
		"kind":        view.Kind,
		"title":       view.Name,
		"rendered":    rendered,
		"variables":   vars,
		"uses":        usesTotal,
		"used_at":     usedAt,
		"hint":        "Send the rendered prompts via conversation_send or use them as task instructions.",
	}
	if convID != nil {
		payload["conversation_id"] = convID.String()
	}
	return payload, nil
}

// handleTemplateCreate creates a tenant custom workflow template owned by the caller.
func (s *Server) handleTemplateCreate(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	if !pc.HasProfile("writer") {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
	}
	var in struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Category    string          `json:"category"`
		Icon        string          `json:"icon"`
		Tags        []string        `json:"tags"`
		Definition  json.RawMessage `json:"definition"`
		Visibility  string          `json:"visibility"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, workflowtpl.ValidationErr("invalid arguments")
	}
	name, description, category, icon, tags, err := workflowtpl.NormalizeMeta(in.Name, in.Description, in.Category, in.Icon, in.Tags)
	if err != nil {
		return nil, err
	}
	vis, ok := workflowtpl.NormalizeVisibility(in.Visibility)
	if !ok {
		return nil, workflowtpl.ValidationErr("visibility must be org or private")
	}
	_, defJSON, err := workflowtpl.NormalizeDefinition(in.Definition)
	if err != nil {
		return nil, err
	}
	if s.appPool == nil {
		return nil, templateDBUnavailable()
	}
	me := pc.EffectiveUserID()
	var out workflowtpl.View
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		if err := workflowtpl.EnsureActiveNameAvailable(ctx, tx, pc.TenantID, name, uuid.Nil); err != nil {
			return err
		}
		var id uuid.UUID
		var createdAt, updatedAt time.Time
		if err := tx.QueryRow(ctx, `
			INSERT INTO workflow_templates (tenant_id, owner_id, name, description, category, icon, tags, definition, visibility)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9)
			RETURNING id, created_at, updated_at
		`, pc.TenantID, me, name, description, category, icon, tags, defJSON, vis).Scan(&id, &createdAt, &updatedAt); err != nil {
			return workflowtpl.MapActiveNameConflict(err, name)
		}
		out = workflowtpl.ViewFromDefinitionRow(id, name, description, category, icon, tags, defJSON, vis, "active",
			me.String(), "", createdAt, updatedAt, me.String())
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"template": out,
		"hint":     "Share the template id so members can template_get it and template_apply it with variables.",
	}, nil
}

// handleTemplateUpdate edits a custom template (owner or admin only); built-ins are read-only.
func (s *Server) handleTemplateUpdate(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	if !pc.HasProfile("writer") {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
	}
	var in struct {
		ID          string          `json:"id"`
		Name        *string         `json:"name"`
		Description *string         `json:"description"`
		Category    *string         `json:"category"`
		Icon        *string         `json:"icon"`
		Tags        *[]string       `json:"tags"`
		Definition  json.RawMessage `json:"definition"`
		Visibility  *string         `json:"visibility"`
		Status      *string         `json:"status"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, workflowtpl.ValidationErr("invalid arguments")
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, workflowtpl.ValidationErr("id is required")
	}
	if workflowtpl.BuiltinByID(id) != nil {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "built-in templates are read-only", nil)
	}
	tid, err := uuid.Parse(id)
	if err != nil {
		return nil, workflowtpl.ValidationErr("template id must be a uuid")
	}
	if len(bytes.TrimSpace(in.Definition)) == 0 {
		in.Definition = nil
	}
	if s.appPool == nil {
		return nil, templateDBUnavailable()
	}
	me := pc.EffectiveUserID()
	isAdmin := workflowtpl.IsAdmin(pc)
	var out workflowtpl.View
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		row, err := workflowtpl.ScanTemplateRow(tx.QueryRow(ctx, `
			SELECT `+workflowtpl.SelectColumns+`
			WHERE t.tenant_id = $1 AND t.id = $2
		`, pc.TenantID, tid), me.String())
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
		}
		if err != nil {
			return err
		}
		canManage := row.IsOwner || isAdmin
		if !canManage {
			if row.Visibility == "private" || row.Status != "active" {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
			}
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the owner or an admin can update this template", nil)
		}
		name, description, category, icon := row.Name, row.Description, row.Category, row.Icon
		if in.Name != nil {
			name = *in.Name
		}
		if in.Description != nil {
			description = *in.Description
		}
		if in.Category != nil {
			category = *in.Category
		}
		if in.Icon != nil {
			icon = *in.Icon
		}
		tags := row.Tags
		if in.Tags != nil {
			tags = *in.Tags
		}
		name, description, category, icon, tags, err = workflowtpl.NormalizeMeta(name, description, category, icon, tags)
		if err != nil {
			return err
		}
		vis, status := row.Visibility, row.Status
		if in.Visibility != nil {
			v, ok := workflowtpl.NormalizeVisibility(*in.Visibility)
			if !ok {
				return workflowtpl.ValidationErr("visibility must be org or private")
			}
			vis = v
		}
		if in.Status != nil {
			st := strings.ToLower(strings.TrimSpace(*in.Status))
			if st != "active" && st != "disabled" {
				return workflowtpl.ValidationErr("status must be active or disabled")
			}
			status = st
		}
		defJSON, err := json.Marshal(row.Definition)
		if err != nil {
			return err
		}
		if in.Definition != nil {
			_, normJSON, err := workflowtpl.NormalizeDefinition(in.Definition)
			if err != nil {
				return err
			}
			defJSON = normJSON
		}
		if status == "active" {
			if err := workflowtpl.EnsureActiveNameAvailable(ctx, tx, pc.TenantID, name, tid); err != nil {
				return err
			}
		}
		var updatedAt time.Time
		if err := tx.QueryRow(ctx, `
			UPDATE workflow_templates
			SET name = $3, description = $4, category = $5, icon = $6, tags = $7, definition = $8::jsonb,
			    visibility = $9, status = $10, updated_at = NOW()
			WHERE tenant_id = $1 AND id = $2
			RETURNING updated_at
		`, pc.TenantID, tid, name, description, category, icon, tags, defJSON, vis, status).Scan(&updatedAt); err != nil {
			return workflowtpl.MapActiveNameConflict(err, name)
		}
		n, err := workflowtpl.UsesCount(ctx, tx, pc.TenantID, tid.String())
		if err != nil {
			return err
		}
		createdAt := updatedAt
		if row.CreatedAt != nil {
			createdAt = *row.CreatedAt
		}
		out = workflowtpl.ViewFromDefinitionRow(tid, name, description, category, icon, tags, defJSON, vis, status,
			row.OwnerID, row.OwnerName, createdAt, updatedAt, me.String())
		out.Uses = n
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"template": out}, nil
}

// handleTemplateDelete soft-disables a custom template (owner or admin only).
func (s *Server) handleTemplateDelete(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	if !pc.HasProfile("writer") {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrScopeInsufficient, "writer profile required", nil)
	}
	var in struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, workflowtpl.ValidationErr("invalid arguments")
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return nil, workflowtpl.ValidationErr("id is required")
	}
	if workflowtpl.BuiltinByID(id) != nil {
		return nil, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "built-in templates are read-only", nil)
	}
	tid, err := uuid.Parse(id)
	if err != nil {
		return nil, workflowtpl.ValidationErr("template id must be a uuid")
	}
	if s.appPool == nil {
		return nil, templateDBUnavailable()
	}
	me := pc.EffectiveUserID()
	isAdmin := workflowtpl.IsAdmin(pc)
	err = s.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		var ownerID, visibility string
		err := tx.QueryRow(ctx, `
			SELECT COALESCE(owner_id::text, ''), visibility FROM workflow_templates WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, tid).Scan(&ownerID, &visibility)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
		}
		if err != nil {
			return err
		}
		canManage := ownerID != "" && strings.EqualFold(ownerID, me.String()) || isAdmin
		if !canManage {
			if visibility == "private" {
				return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil)
			}
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "only the owner or an admin can disable this template", nil)
		}
		_, err = tx.Exec(ctx, `
			UPDATE workflow_templates SET status = 'disabled', updated_at = NOW() WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, tid)
		return err
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"ok":     true,
		"id":     tid.String(),
		"status": "disabled",
		"hint":   "Re-enable with template_update(status=active) if this was a mistake.",
	}, nil
}

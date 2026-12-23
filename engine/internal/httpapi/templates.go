package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// Workflow template marketplace (V5).
//
// Built-in "official" templates are defined in code and visible to every tenant.
// Tenant members can publish custom templates (visibility org|private), edit or
// disable their own (admins may manage any), and apply a template with variables,
// which renders the prompts and records a usage row (workflow_template_uses).

const (
	templateKindBuiltin = "builtin"
	templateKindCustom  = "custom"

	templateMaxDefinitionBytes = 32 * 1024
	templateMaxSteps           = 20
	templateMaxVariables       = 20
	templateMaxTextRunes       = 4000
)

var (
	templatePlaceholderRe = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_]{1,32})\s*\}\}`)
	templateVarNameRe     = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
	templateCategoryRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
)

type templateStep struct {
	Title  string `json:"title"`
	Prompt string `json:"prompt"`
	Agent  string `json:"agent,omitempty"`
}

type templateDefinition struct {
	SystemPrompt    string         `json:"system_prompt,omitempty"`
	Model           string         `json:"model,omitempty"`
	Steps           []templateStep `json:"steps,omitempty"`
	StarterMessages []string       `json:"starter_messages,omitempty"`
	Variables       []string       `json:"variables,omitempty"`
}

// templateView is the REST representation of a built-in or custom template.
type templateView struct {
	ID          string             `json:"id"`
	Kind        string             `json:"kind"`
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Category    string             `json:"category"`
	Icon        string             `json:"icon"`
	Tags        []string           `json:"tags"`
	Definition  templateDefinition `json:"definition"`
	Visibility  string             `json:"visibility"`
	Status      string             `json:"status"`
	OwnerID     string             `json:"owner_id,omitempty"`
	OwnerName   string             `json:"owner_name,omitempty"`
	IsOwner     bool               `json:"is_owner"`
	Uses        int64              `json:"uses"`
	CreatedAt   *time.Time         `json:"created_at,omitempty"`
	UpdatedAt   *time.Time         `json:"updated_at,omitempty"`
}

type templateRendered struct {
	SystemPrompt   string         `json:"system_prompt,omitempty"`
	Model          string         `json:"model,omitempty"`
	StarterMessage string         `json:"starter_message,omitempty"`
	Steps          []templateStep `json:"steps,omitempty"`
}

func templateValidationErr(msg string) error {
	return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, msg, nil)
}

func templateIsAdmin(pc *domain.PrincipalContext) bool {
	return pc != nil && (pc.HasScope("admin") || pc.HasScope("admin:manage"))
}

// normalizeTemplateDefinition validates and canonicalizes a definition payload,
// returning the normalized definition plus its JSON encoding for storage.
// Declared variables are merged with {{placeholder}} names inferred from texts.
func normalizeTemplateDefinition(raw json.RawMessage) (templateDefinition, []byte, error) {
	var def templateDefinition
	if len(bytes.TrimSpace(raw)) == 0 {
		return def, nil, templateValidationErr("definition is required")
	}
	if len(raw) > templateMaxDefinitionBytes {
		return def, nil, templateValidationErr("definition must be under 32KB")
	}
	if err := json.Unmarshal(raw, &def); err != nil {
		return def, nil, templateValidationErr("definition must be a JSON object")
	}
	def.SystemPrompt = strings.TrimSpace(def.SystemPrompt)
	if utf8.RuneCountInString(def.SystemPrompt) > templateMaxTextRunes {
		return def, nil, templateValidationErr("system_prompt is too long (max 4000 chars)")
	}
	def.Model = strings.TrimSpace(def.Model)
	if utf8.RuneCountInString(def.Model) > 120 {
		return def, nil, templateValidationErr("model is too long (max 120 chars)")
	}
	if len(def.Steps) > templateMaxSteps {
		return def, nil, templateValidationErr(fmt.Sprintf("steps cannot exceed %d items", templateMaxSteps))
	}
	steps := make([]templateStep, 0, len(def.Steps))
	for i, s := range def.Steps {
		title := strings.TrimSpace(s.Title)
		if title == "" {
			title = fmt.Sprintf("步骤 %d", i+1)
		}
		if utf8.RuneCountInString(title) > 80 {
			return def, nil, templateValidationErr("step title is too long (max 80 chars)")
		}
		prompt := strings.TrimSpace(s.Prompt)
		if prompt == "" {
			return def, nil, templateValidationErr(fmt.Sprintf("step %d prompt is required", i+1))
		}
		if utf8.RuneCountInString(prompt) > templateMaxTextRunes {
			return def, nil, templateValidationErr(fmt.Sprintf("step %d prompt is too long (max 4000 chars)", i+1))
		}
		agent := strings.TrimSpace(s.Agent)
		if utf8.RuneCountInString(agent) > 64 {
			return def, nil, templateValidationErr("step agent is too long (max 64 chars)")
		}
		steps = append(steps, templateStep{Title: title, Prompt: prompt, Agent: agent})
	}
	def.Steps = steps
	if len(def.StarterMessages) > 10 {
		return def, nil, templateValidationErr("starter_messages cannot exceed 10 items")
	}
	starters := make([]string, 0, len(def.StarterMessages))
	for i, m := range def.StarterMessages {
		msg := strings.TrimSpace(m)
		if msg == "" {
			return def, nil, templateValidationErr(fmt.Sprintf("starter_messages[%d] cannot be empty", i))
		}
		if utf8.RuneCountInString(msg) > 1000 {
			return def, nil, templateValidationErr(fmt.Sprintf("starter_messages[%d] is too long (max 1000 chars)", i))
		}
		starters = append(starters, msg)
	}
	def.StarterMessages = starters
	if def.SystemPrompt == "" && len(def.Steps) == 0 {
		return def, nil, templateValidationErr("definition requires system_prompt or at least one step")
	}

	seen := map[string]bool{}
	vars := make([]string, 0, len(def.Variables))
	addVar := func(v string) error {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" {
			return nil
		}
		if !templateVarNameRe.MatchString(v) {
			return templateValidationErr("variable names must match [a-z0-9_]{1,32}: " + v)
		}
		if !seen[v] {
			seen[v] = true
			vars = append(vars, v)
		}
		return nil
	}
	for _, v := range def.Variables {
		if err := addVar(v); err != nil {
			return def, nil, err
		}
	}
	texts := make([]string, 0, len(def.Steps)+len(def.StarterMessages)+1)
	texts = append(texts, def.SystemPrompt)
	for _, s := range def.Steps {
		texts = append(texts, s.Prompt)
	}
	texts = append(texts, def.StarterMessages...)
	for _, text := range texts {
		for _, m := range templatePlaceholderRe.FindAllStringSubmatch(text, -1) {
			if err := addVar(m[1]); err != nil {
				return def, nil, err
			}
		}
	}
	if len(vars) > templateMaxVariables {
		return def, nil, templateValidationErr(fmt.Sprintf("variables cannot exceed %d", templateMaxVariables))
	}
	sort.Strings(vars)
	def.Variables = vars
	out, err := json.Marshal(def)
	if err != nil {
		return def, nil, templateValidationErr("definition cannot be encoded")
	}
	return def, out, nil
}

func renderTemplateText(text string, vars map[string]string) string {
	if !strings.Contains(text, "{{") {
		return text
	}
	return templatePlaceholderRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := templatePlaceholderRe.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		if v, ok := vars[strings.ToLower(sub[1])]; ok {
			return v
		}
		return m
	})
}

func normalizeTemplateVars(in map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(in))
	if len(in) > 30 {
		return nil, templateValidationErr("variables cannot exceed 30 entries")
	}
	for k, v := range in {
		name := strings.ToLower(strings.TrimSpace(k))
		if !templateVarNameRe.MatchString(name) {
			return nil, templateValidationErr("variable names must match [a-z0-9_]{1,32}: " + k)
		}
		if utf8.RuneCountInString(v) > templateMaxTextRunes {
			return nil, templateValidationErr("variable value is too long (max 4000 chars): " + name)
		}
		out[name] = v
	}
	return out, nil
}

// missingTemplateVariables lists declared variables that were not supplied (or blank).
func missingTemplateVariables(def templateDefinition, vars map[string]string) []string {
	missing := make([]string, 0)
	for _, name := range def.Variables {
		if strings.TrimSpace(vars[name]) == "" {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	return missing
}

func renderTemplateDefinition(def templateDefinition, vars map[string]string) templateRendered {
	out := templateRendered{
		SystemPrompt: renderTemplateText(def.SystemPrompt, vars),
		Model:        def.Model,
	}
	if len(def.StarterMessages) > 0 {
		out.StarterMessage = renderTemplateText(def.StarterMessages[0], vars)
	}
	for _, s := range def.Steps {
		out.Steps = append(out.Steps, templateStep{
			Title:  renderTemplateText(s.Title, vars),
			Prompt: renderTemplateText(s.Prompt, vars),
			Agent:  s.Agent,
		})
	}
	return out
}

func normalizeTemplateVisibility(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "org", "workspace", "tenant":
		return "org", true
	case "private", "me", "personal":
		return "private", true
	}
	return "", false
}

func templateScopeFilter(scope string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "", "all", "market":
		return "all", true
	case "mine":
		return "mine", true
	case "org", "workspace":
		return "org", true
	case "official", "builtin":
		return "official", true
	}
	return "", false
}

func normalizeTemplateMeta(name, description, category, icon string, tags []string) (string, string, string, string, []string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", "", "", "", nil, templateValidationErr("name is required")
	}
	if utf8.RuneCountInString(name) > 80 {
		return "", "", "", "", nil, templateValidationErr("name is too long (max 80 chars)")
	}
	description = strings.TrimSpace(description)
	if utf8.RuneCountInString(description) > 500 {
		return "", "", "", "", nil, templateValidationErr("description is too long (max 500 chars)")
	}
	category = strings.ToLower(strings.TrimSpace(category))
	if category == "" {
		category = "general"
	}
	if !templateCategoryRe.MatchString(category) {
		return "", "", "", "", nil, templateValidationErr("category must match [a-z0-9][a-z0-9_-]{0,31}")
	}
	icon = strings.TrimSpace(icon)
	if utf8.RuneCountInString(icon) > 8 {
		return "", "", "", "", nil, templateValidationErr("icon is too long (max 8 chars)")
	}
	if len(tags) > 10 {
		return "", "", "", "", nil, templateValidationErr("tags cannot exceed 10 items")
	}
	cleanTags := make([]string, 0, len(tags))
	seen := map[string]bool{}
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if utf8.RuneCountInString(t) > 24 {
			return "", "", "", "", nil, templateValidationErr("tag is too long (max 24 chars): " + t)
		}
		key := strings.ToLower(t)
		if seen[key] {
			continue
		}
		seen[key] = true
		cleanTags = append(cleanTags, t)
	}
	return name, description, category, icon, cleanTags, nil
}

func templateMatchesQuery(t templateView, q string) bool {
	for _, field := range []string{t.ID, t.Name, t.Description, t.Category, t.Visibility, t.Kind} {
		if strings.Contains(strings.ToLower(field), q) {
			return true
		}
	}
	for _, tag := range t.Tags {
		if strings.Contains(strings.ToLower(tag), q) {
			return true
		}
	}
	return false
}

func templateTimeOrZero(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// filterTemplates applies scope/query/category filters and deterministic ordering.
func filterTemplates(items []templateView, scope, query, category string) []templateView {
	q := strings.ToLower(strings.TrimSpace(query))
	cat := strings.ToLower(strings.TrimSpace(category))
	out := make([]templateView, 0, len(items))
	for _, it := range items {
		switch scope {
		case "mine":
			if it.Kind != templateKindCustom || !it.IsOwner {
				continue
			}
		case "org":
			if it.Kind != templateKindCustom || it.Visibility != "org" {
				continue
			}
		case "official":
			if it.Kind != templateKindBuiltin {
				continue
			}
		}
		if cat != "" && it.Category != cat {
			continue
		}
		if q != "" && !templateMatchesQuery(it, q) {
			continue
		}
		out = append(out, it)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if scope == "mine" {
			ta, tb := templateTimeOrZero(a.UpdatedAt), templateTimeOrZero(b.UpdatedAt)
			if !ta.Equal(tb) {
				return ta.After(tb)
			}
		} else {
			aBuiltin, bBuiltin := a.Kind == templateKindBuiltin, b.Kind == templateKindBuiltin
			if aBuiltin != bBuiltin {
				return aBuiltin
			}
			if a.Uses != b.Uses {
				return a.Uses > b.Uses
			}
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	return out
}

func templateUsesCount(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, templateID string) (int64, error) {
	var n int64
	err := tx.QueryRow(ctx, `
		SELECT COUNT(*) FROM workflow_template_uses WHERE tenant_id = $1 AND template_id = $2
	`, tenantID, templateID).Scan(&n)
	return n, err
}

func templateValidateConversation(ctx context.Context, tx pgx.Tx, pc *domain.PrincipalContext, raw string) (*uuid.UUID, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	cid, err := uuid.Parse(raw)
	if err != nil {
		return nil, templateValidationErr("conversation_id must be a uuid")
	}
	var ok bool
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM agent_conversations c
			JOIN agent_conversation_members m
			  ON m.conversation_id = c.id AND m.tenant_id = c.tenant_id
			WHERE c.tenant_id = $1 AND c.id = $2 AND c.deleted_at IS NULL
			  AND m.member_type = 'human' AND m.member_id = $3 AND m.left_at IS NULL
		)
	`, pc.TenantID, cid, pc.EffectiveUserID().String()).Scan(&ok)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
	}
	return &cid, nil
}

func templateViewFromDefinitionRow(id uuid.UUID, name, description, category, icon string, tags []string, defJSON []byte,
	visibility, status, ownerID, ownerName string, createdAt, updatedAt time.Time, me string) templateView {
	var def templateDefinition
	_ = json.Unmarshal(defJSON, &def)
	if tags == nil {
		tags = []string{}
	}
	if def.Variables == nil {
		def.Variables = []string{}
	}
	ca, ua := createdAt, updatedAt
	return templateView{
		ID:          id.String(),
		Kind:        templateKindCustom,
		Name:        name,
		Description: description,
		Category:    category,
		Icon:        icon,
		Tags:        tags,
		Definition:  def,
		Visibility:  visibility,
		Status:      status,
		OwnerID:     ownerID,
		OwnerName:   ownerName,
		IsOwner:     ownerID != "" && strings.EqualFold(ownerID, me),
		CreatedAt:   &ca,
		UpdatedAt:   &ua,
	}
}

// scanTemplateRow reads the canonical workflow_templates projection.
func scanTemplateRow(row pgx.Row, me string) (templateView, error) {
	var (
		id                                     uuid.UUID
		name, description, category, icon      string
		tags                                   []string
		defJSON                                []byte
		visibility, status, ownerID, ownerName string
		createdAt, updatedAt                   time.Time
	)
	if err := row.Scan(&id, &name, &description, &category, &icon, &tags, &defJSON, &visibility, &status,
		&ownerID, &ownerName, &createdAt, &updatedAt); err != nil {
		return templateView{}, err
	}
	return templateViewFromDefinitionRow(id, name, description, category, icon, tags, defJSON,
		visibility, status, ownerID, ownerName, createdAt, updatedAt, me), nil
}

const templateSelectColumns = `
	t.id, t.name, t.description, t.category, t.icon, t.tags, t.definition,
	t.visibility, t.status, COALESCE(t.owner_id::text, ''), COALESCE(p.display_name, ''),
	t.created_at, t.updated_at
	FROM workflow_templates t
	LEFT JOIN principals p ON p.id = t.owner_id`

// builtinTemplates returns the official template catalog (sorted by ID).
func builtinTemplates() []templateView {
	return []templateView{
		{
			ID: "builtin:code-review", Kind: templateKindBuiltin, Name: "代码评审", Category: "engineering",
			Icon: "🔍", Tags: []string{"研发", "评审"}, Visibility: "official", Status: "active",
			Description: "按正确性、安全、测试三个维度评审代码改动，输出可执行的修改项。",
			Definition: templateDefinition{
				SystemPrompt: "你是一名严谨的高级工程师，负责评审 {{repo}} 的代码改动。只报告有证据的问题，按严重级别排序。",
				Steps: []templateStep{
					{Title: "正确性与边界", Prompt: "通读改动范围（{{scope}}），列出逻辑错误、并发问题、边界条件与回归风险。"},
					{Title: "安全与合规", Prompt: "检查是否存在注入、鉴权缺失、敏感信息泄露与不安全的默认值。"},
					{Title: "测试与验收", Prompt: "指出缺失的测试用例，并给出最小可执行的验证命令。"},
				},
				StarterMessages: []string{"请评审 {{repo}} 中 {{scope}} 的改动"},
				Variables:       []string{"repo", "scope"},
			},
		},
		{
			ID: "builtin:release-checklist", Kind: templateKindBuiltin, Name: "发布核对清单", Category: "engineering",
			Icon: "🚀", Tags: []string{"发布", "运维"}, Visibility: "official", Status: "active",
			Description: "上线前逐项核对变更、回滚、监控与通知，生成发布检查表。",
			Definition: templateDefinition{
				SystemPrompt: "你是发布负责人，为 {{service}} 的 {{version}} 发布生成可勾选的核对清单。",
				Steps: []templateStep{
					{Title: "变更范围", Prompt: "汇总本次发布包含的变更与影响面，标注需要通知的相关方。"},
					{Title: "回滚预案", Prompt: "给出回滚触发条件、回滚步骤与预计耗时。"},
					{Title: "上线验证", Prompt: "列出上线后 15 分钟内必须验证的健康检查与关键指标。"},
				},
				StarterMessages: []string{"为 {{service}} {{version}} 生成发布核对清单"},
				Variables:       []string{"service", "version"},
			},
		},
		{
			ID: "builtin:incident-review", Kind: templateKindBuiltin, Name: "故障复盘", Category: "ops",
			Icon: "🛠", Tags: []string{"运维", "复盘"}, Visibility: "official", Status: "active",
			Description: "基于故障现象梳理时间线、根因与改进项，输出无指责复盘报告。",
			Definition: templateDefinition{
				SystemPrompt: "你是 SRE，复盘 {{service}} 发生的「{{incident}}」故障，表述客观、避免指责个人。",
				Steps: []templateStep{
					{Title: "时间线", Prompt: "按时间顺序整理发现、定位、恢复与复盘节点。"},
					{Title: "根因分析", Prompt: "区分直接原因与系统性原因，列出支撑证据。"},
					{Title: "改进项", Prompt: "给出带负责人与截止时间的改进项，并说明如何验证有效。"},
				},
				StarterMessages: []string{"复盘 {{service}} 的「{{incident}}」故障"},
				Variables:       []string{"service", "incident"},
			},
		},
		{
			ID: "builtin:meeting-notes", Kind: templateKindBuiltin, Name: "会议纪要", Category: "productivity",
			Icon: "📝", Tags: []string{"协作", "纪要"}, Visibility: "official", Status: "active",
			Description: "把会议记录整理成结论、待办与责任人三部分，便于后续跟进。",
			Definition: templateDefinition{
				SystemPrompt: "你是会议记录员，把关于「{{topic}}」的讨论整理为结构化纪要。",
				Steps: []templateStep{
					{Title: "结论", Prompt: "提炼已达成共识的结论与关键数据。"},
					{Title: "待办", Prompt: "列出待办事项、责任人与截止时间，缺失信息要标注待确认。"},
				},
				StarterMessages: []string{"整理「{{topic}}」的会议纪要"},
				Variables:       []string{"topic"},
			},
		},
		{
			ID: "builtin:content-outline", Kind: templateKindBuiltin, Name: "内容大纲", Category: "writing",
			Icon: "✍️", Tags: []string{"写作", "内容"}, Visibility: "official", Status: "active",
			Description: "围绕主题与目标读者生成文章大纲、要点与开头示例。",
			Definition: templateDefinition{
				SystemPrompt: "你是内容策划，面向「{{audience}}」写一篇关于「{{topic}}」的文章。",
				Steps: []templateStep{
					{Title: "大纲", Prompt: "给出三级大纲，每节用一句话说明核心观点。"},
					{Title: "开头", Prompt: "写一个 100 字以内的开头，直接点出读者痛点。"},
				},
				StarterMessages: []string{"为「{{audience}}」生成「{{topic}}」的文章大纲"},
				Variables:       []string{"topic", "audience"},
			},
		},
	}
}

func builtinTemplateByID(id string) *templateView {
	for _, t := range builtinTemplates() {
		if t.ID == id {
			copy := t
			return &copy
		}
	}
	return nil
}

func templateClampInt(raw string, def, min, max int) int {
	n := def
	if v, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
		n = v
	}
	if n < min {
		n = min
	}
	if n > max {
		n = max
	}
	return n
}

// listTemplates lists official built-ins plus tenant custom templates visible to the caller.
func (r *Router) listTemplates(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	q := req.URL.Query()
	scope, ok := templateScopeFilter(q.Get("scope"))
	if !ok {
		domain.WriteError(w, pc.RequestID, templateValidationErr("scope must be all, mine, org, or official"))
		return
	}
	limit := templateClampInt(q.Get("limit"), 50, 1, 100)
	offset := templateClampInt(q.Get("offset"), 0, 0, 1<<20)
	me := pc.EffectiveUserID()
	isAdmin := templateIsAdmin(pc)

	items := make([]templateView, 0, 16)
	uses := map[string]int64{}
	var custom []templateView
	if scope != "official" && r.svc.AppPool != nil {
		err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			rows, err := tx.Query(req.Context(), `
				SELECT `+templateSelectColumns+`
				WHERE t.tenant_id = $1 AND t.status = 'active'
				  AND (t.visibility = 'org' OR t.owner_id = $2 OR $3::boolean)
				ORDER BY t.updated_at DESC
				LIMIT 500
			`, pc.TenantID, me, isAdmin)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				v, err := scanTemplateRow(rows, me.String())
				if err != nil {
					return err
				}
				custom = append(custom, v)
			}
			if err := rows.Err(); err != nil {
				return err
			}
			ids := make([]string, 0, len(custom)+8)
			for _, t := range builtinTemplates() {
				ids = append(ids, t.ID)
			}
			for _, t := range custom {
				ids = append(ids, t.ID)
			}
			urows, err := tx.Query(req.Context(), `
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
			domain.WriteError(w, pc.RequestID, err)
			return
		}
	}
	builtins := builtinTemplates()
	for i := range builtins {
		builtins[i].Uses = uses[builtins[i].ID]
	}
	if scope == "all" || scope == "official" {
		items = append(items, builtins...)
	} else if scope == "org" {
		// official templates are not part of org listings.
	}
	for i := range custom {
		custom[i].Uses = uses[custom[i].ID]
		items = append(items, custom[i])
	}
	filtered := filterTemplates(items, scope, q.Get("q"), q.Get("category"))
	total := len(filtered)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	page := filtered[offset:end]
	domain.WriteJSON(w, http.StatusOK, map[string]any{
		"data": page, "total": total, "limit": limit, "offset": offset,
	})
}

// getTemplate returns one built-in or custom template visible to the caller.
func (r *Router) getTemplate(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	id := strings.TrimSpace(req.PathValue("id"))
	if b := builtinTemplateByID(id); b != nil {
		if r.svc.AppPool != nil {
			_ = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
				n, err := templateUsesCount(req.Context(), tx, pc.TenantID, id)
				if err != nil {
					return err
				}
				b.Uses = n
				return nil
			})
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"data": b})
		return
	}
	tid, err := uuid.Parse(id)
	if err != nil {
		domain.WriteError(w, pc.RequestID, templateValidationErr("template id must be a builtin key or uuid"))
		return
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "template not found", nil))
		return
	}
	me := pc.EffectiveUserID()
	isAdmin := templateIsAdmin(pc)
	var out templateView
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		row, err := scanTemplateRow(tx.QueryRow(req.Context(), `
			SELECT `+templateSelectColumns+`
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
		n, err := templateUsesCount(req.Context(), tx, pc.TenantID, row.ID)
		if err != nil {
			return err
		}
		row.Uses = n
		out = row
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": out})
}

type templateCreateInput struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Category    string          `json:"category"`
	Icon        string          `json:"icon"`
	Tags        []string        `json:"tags"`
	Definition  json.RawMessage `json:"definition"`
	Visibility  string          `json:"visibility"`
}

func (r *Router) createTemplate(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !r.tenantReadOK(w, pc, "knowledge:write") {
		return
	}
	var in templateCreateInput
	if err := json.NewDecoder(io.LimitReader(req.Body, 64*1024)).Decode(&in); err != nil {
		domain.WriteError(w, pc.RequestID, templateValidationErr("invalid JSON"))
		return
	}
	name, description, category, icon, tags, err := normalizeTemplateMeta(in.Name, in.Description, in.Category, in.Icon, in.Tags)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	vis, ok := normalizeTemplateVisibility(in.Visibility)
	if !ok {
		domain.WriteError(w, pc.RequestID, templateValidationErr("visibility must be org or private"))
		return
	}
	_, defJSON, err := normalizeTemplateDefinition(in.Definition)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	me := pc.EffectiveUserID()
	var out templateView
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		var id uuid.UUID
		var createdAt, updatedAt time.Time
		if err := tx.QueryRow(req.Context(), `
			INSERT INTO workflow_templates (tenant_id, owner_id, name, description, category, icon, tags, definition, visibility)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9)
			RETURNING id, created_at, updated_at
		`, pc.TenantID, me, name, description, category, icon, tags, defJSON, vis).Scan(&id, &createdAt, &updatedAt); err != nil {
			return err
		}
		out = templateViewFromDefinitionRow(id, name, description, category, icon, tags, defJSON, vis, "active",
			me.String(), "", createdAt, updatedAt, me.String())
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusCreated, map[string]any{"data": out})
}

type templatePatchInput struct {
	Name        *string         `json:"name"`
	Description *string         `json:"description"`
	Category    *string         `json:"category"`
	Icon        *string         `json:"icon"`
	Tags        *[]string       `json:"tags"`
	Definition  json.RawMessage `json:"definition"`
	Visibility  *string         `json:"visibility"`
	Status      *string         `json:"status"`
}

func (r *Router) updateTemplate(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !r.tenantReadOK(w, pc, "knowledge:write") {
		return
	}
	id := strings.TrimSpace(req.PathValue("id"))
	if builtinTemplateByID(id) != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "built-in templates are read-only", nil))
		return
	}
	tid, err := uuid.Parse(id)
	if err != nil {
		domain.WriteError(w, pc.RequestID, templateValidationErr("template id must be a uuid"))
		return
	}
	var in templatePatchInput
	if err := json.NewDecoder(io.LimitReader(req.Body, 64*1024)).Decode(&in); err != nil {
		domain.WriteError(w, pc.RequestID, templateValidationErr("invalid JSON"))
		return
	}
	if in.Definition != nil && len(bytes.TrimSpace(in.Definition)) == 0 {
		in.Definition = nil
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	me := pc.EffectiveUserID()
	isAdmin := templateIsAdmin(pc)
	var out templateView
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		row, err := scanTemplateRow(tx.QueryRow(req.Context(), `
			SELECT `+templateSelectColumns+`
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
		name, description, category, icon, tags, err = normalizeTemplateMeta(name, description, category, icon, tags)
		if err != nil {
			return err
		}
		vis, status := row.Visibility, row.Status
		if in.Visibility != nil {
			v, ok := normalizeTemplateVisibility(*in.Visibility)
			if !ok {
				return templateValidationErr("visibility must be org or private")
			}
			vis = v
		}
		if in.Status != nil {
			s := strings.ToLower(strings.TrimSpace(*in.Status))
			if s != "active" && s != "disabled" {
				return templateValidationErr("status must be active or disabled")
			}
			status = s
		}
		def := row.Definition
		defJSON, err := json.Marshal(def)
		if err != nil {
			return err
		}
		if in.Definition != nil {
			normDef, normJSON, err := normalizeTemplateDefinition(in.Definition)
			if err != nil {
				return err
			}
			def, defJSON = normDef, normJSON
		}
		var updatedAt time.Time
		if err := tx.QueryRow(req.Context(), `
			UPDATE workflow_templates
			SET name = $3, description = $4, category = $5, icon = $6, tags = $7, definition = $8::jsonb,
			    visibility = $9, status = $10, updated_at = NOW()
			WHERE tenant_id = $1 AND id = $2
			RETURNING updated_at
		`, pc.TenantID, tid, name, description, category, icon, tags, defJSON, vis, status).Scan(&updatedAt); err != nil {
			return err
		}
		n, err := templateUsesCount(req.Context(), tx, pc.TenantID, tid.String())
		if err != nil {
			return err
		}
		createdAt := updatedAt
		if row.CreatedAt != nil {
			createdAt = *row.CreatedAt
		}
		out = templateViewFromDefinitionRow(tid, name, description, category, icon, tags, defJSON, vis, status,
			row.OwnerID, row.OwnerName, createdAt, updatedAt, me.String())
		out.Uses = n
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": out})
}

// deleteTemplate soft-disables a custom template (owner or admin only).
func (r *Router) deleteTemplate(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !r.tenantReadOK(w, pc, "knowledge:write") {
		return
	}
	id := strings.TrimSpace(req.PathValue("id"))
	if builtinTemplateByID(id) != nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "built-in templates are read-only", nil))
		return
	}
	tid, err := uuid.Parse(id)
	if err != nil {
		domain.WriteError(w, pc.RequestID, templateValidationErr("template id must be a uuid"))
		return
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	me := pc.EffectiveUserID()
	isAdmin := templateIsAdmin(pc)
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		var ownerID, visibility string
		err := tx.QueryRow(req.Context(), `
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
		_, err = tx.Exec(req.Context(), `
			UPDATE workflow_templates SET status = 'disabled', updated_at = NOW() WHERE tenant_id = $1 AND id = $2
		`, pc.TenantID, tid)
		return err
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "id": tid.String(), "status": "disabled"})
}

type templateApplyInput struct {
	Variables      map[string]string `json:"variables"`
	ConversationID string            `json:"conversation_id"`
}

// applyTemplate renders a template with caller-supplied variables and records a usage row.
func (r *Router) applyTemplate(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	if !r.tenantReadOK(w, pc, "knowledge:read") {
		return
	}
	id := strings.TrimSpace(req.PathValue("id"))
	var in templateApplyInput
	if req.Body != nil {
		if err := json.NewDecoder(io.LimitReader(req.Body, 32*1024)).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
			domain.WriteError(w, pc.RequestID, templateValidationErr("invalid JSON"))
			return
		}
	}
	vars, err := normalizeTemplateVars(in.Variables)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	builtin := builtinTemplateByID(id)
	var tid uuid.UUID
	if builtin != nil {
		if missing := missingTemplateVariables(builtin.Definition, vars); len(missing) > 0 {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "missing template variables", map[string]any{"missing_variables": missing}))
			return
		}
	} else {
		parsed, err := uuid.Parse(id)
		if err != nil {
			domain.WriteError(w, pc.RequestID, templateValidationErr("template id must be a builtin key or uuid"))
			return
		}
		tid = parsed
	}
	if r.svc.AppPool == nil {
		domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "db unavailable", nil))
		return
	}
	me := pc.EffectiveUserID()
	isAdmin := templateIsAdmin(pc)

	var (
		view      templateView
		rendered  templateRendered
		convID    *uuid.UUID
		useID     uuid.UUID
		usedAt    time.Time
		usesTotal int64
		varsJSON  []byte
	)
	err = r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
		if builtin != nil {
			view = *builtin
		} else {
			row, err := scanTemplateRow(tx.QueryRow(req.Context(), `
				SELECT `+templateSelectColumns+`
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
		missing := missingTemplateVariables(view.Definition, vars)
		if len(missing) > 0 {
			return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "missing template variables", map[string]any{"missing_variables": missing})
		}
		rendered = renderTemplateDefinition(view.Definition, vars)
		cid, err := templateValidateConversation(req.Context(), tx, pc, in.ConversationID)
		if err != nil {
			return err
		}
		convID = cid
		varsJSON, err = json.Marshal(vars)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(req.Context(), `
			INSERT INTO workflow_template_uses (tenant_id, template_id, used_by, conversation_id, variables)
			VALUES ($1, $2, $3, $4, $5::jsonb)
			RETURNING id, created_at
		`, pc.TenantID, view.ID, me, convID, varsJSON).Scan(&useID, &usedAt); err != nil {
			return err
		}
		n, err := templateUsesCount(req.Context(), tx, pc.TenantID, view.ID)
		if err != nil {
			return err
		}
		usesTotal = n
		return nil
	})
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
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
	}
	if convID != nil {
		payload["conversation_id"] = convID.String()
	}
	domain.WriteJSON(w, http.StatusOK, map[string]any{"data": payload})
}

// Package workflowtpl holds the shared workflow-template catalog, validation,
// rendering and storage helpers used by both the REST API (internal/httpapi)
// and MCP tools (internal/mcp).
//
// Built-in "official" templates are defined in code and visible to every tenant.
// Tenant members can publish custom templates (visibility org|private), edit or
// disable their own (admins may manage any), and apply a template with variables,
// which renders the prompts and records a usage row (workflow_template_uses).
package workflowtpl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

const (
	KindBuiltin = "builtin"
	KindCustom  = "custom"

	MaxDefinitionBytes = 32 * 1024
	MaxSteps           = 20
	MaxVariables       = 20
	MaxTextRunes       = 4000
)

var (
	placeholderRe = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_]{1,32})\s*\}\}`)
	varNameRe     = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
	categoryRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
)

type Step struct {
	Title  string `json:"title"`
	Prompt string `json:"prompt"`
	Agent  string `json:"agent,omitempty"`
	// DependsOn lists zero-based earlier step indexes this step waits for.
	// Nil means the default linear chain (waits for the previous step); an empty
	// slice explicitly starts in parallel with no dependency.
	DependsOn *[]int `json:"depends_on,omitempty"`
	// GateQuestion, when set, parks the step behind a decision gate until a
	// coordinator resolves it (GateOptions are optional suggested answers).
	GateQuestion string   `json:"gate_question,omitempty"`
	GateOptions  []string `json:"gate_options,omitempty"`
}

type Definition struct {
	SystemPrompt    string   `json:"system_prompt,omitempty"`
	Model           string   `json:"model,omitempty"`
	Steps           []Step   `json:"steps,omitempty"`
	StarterMessages []string `json:"starter_messages,omitempty"`
	Variables       []string `json:"variables,omitempty"`
}

// View is the REST representation of a built-in or custom template.
type View struct {
	ID          string     `json:"id"`
	Kind        string     `json:"kind"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Category    string     `json:"category"`
	Icon        string     `json:"icon"`
	Tags        []string   `json:"tags"`
	Definition  Definition `json:"definition"`
	Visibility  string     `json:"visibility"`
	Status      string     `json:"status"`
	OwnerID     string     `json:"owner_id,omitempty"`
	OwnerName   string     `json:"owner_name,omitempty"`
	IsOwner     bool       `json:"is_owner"`
	Uses        int64      `json:"uses"`
	CreatedAt   *time.Time `json:"created_at,omitempty"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
}

type Rendered struct {
	SystemPrompt   string `json:"system_prompt,omitempty"`
	Model          string `json:"model,omitempty"`
	StarterMessage string `json:"starter_message,omitempty"`
	Steps          []Step `json:"steps,omitempty"`
}

func ValidationErr(msg string) error {
	return domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, msg, nil)
}

func IsAdmin(pc *domain.PrincipalContext) bool {
	return pc != nil && (pc.HasScope("admin") || pc.HasScope("admin:manage"))
}

// NormalizeDefinition validates and canonicalizes a definition payload,
// returning the normalized definition plus its JSON encoding for storage.
// Declared variables are merged with {{placeholder}} names inferred from texts.
func NormalizeDefinition(raw json.RawMessage) (Definition, []byte, error) {
	var def Definition
	if len(bytes.TrimSpace(raw)) == 0 {
		return def, nil, ValidationErr("definition is required")
	}
	if len(raw) > MaxDefinitionBytes {
		return def, nil, ValidationErr("definition must be under 32KB")
	}
	if err := json.Unmarshal(raw, &def); err != nil {
		return def, nil, ValidationErr("definition must be a JSON object")
	}
	def.SystemPrompt = strings.TrimSpace(def.SystemPrompt)
	if utf8.RuneCountInString(def.SystemPrompt) > MaxTextRunes {
		return def, nil, ValidationErr("system_prompt is too long (max 4000 chars)")
	}
	def.Model = strings.TrimSpace(def.Model)
	if utf8.RuneCountInString(def.Model) > 120 {
		return def, nil, ValidationErr("model is too long (max 120 chars)")
	}
	if len(def.Steps) > MaxSteps {
		return def, nil, ValidationErr(fmt.Sprintf("steps cannot exceed %d items", MaxSteps))
	}
	steps := make([]Step, 0, len(def.Steps))
	for i, s := range def.Steps {
		title := strings.TrimSpace(s.Title)
		if title == "" {
			title = fmt.Sprintf("步骤 %d", i+1)
		}
		if utf8.RuneCountInString(title) > 80 {
			return def, nil, ValidationErr("step title is too long (max 80 chars)")
		}
		prompt := strings.TrimSpace(s.Prompt)
		if prompt == "" {
			return def, nil, ValidationErr(fmt.Sprintf("step %d prompt is required", i+1))
		}
		if utf8.RuneCountInString(prompt) > MaxTextRunes {
			return def, nil, ValidationErr(fmt.Sprintf("step %d prompt is too long (max 4000 chars)", i+1))
		}
		agent := strings.TrimSpace(s.Agent)
		if utf8.RuneCountInString(agent) > 64 {
			return def, nil, ValidationErr("step agent is too long (max 64 chars)")
		}
		var depsOut *[]int
		if s.DependsOn != nil {
			seenDep := map[int]bool{}
			deps := make([]int, 0, len(*s.DependsOn))
			for _, d := range *s.DependsOn {
				if d < 0 || d >= i {
					return def, nil, ValidationErr(fmt.Sprintf("step %d depends_on index %d must reference an earlier step (0..%d)", i+1, d, i-1))
				}
				if seenDep[d] {
					continue
				}
				seenDep[d] = true
				deps = append(deps, d)
			}
			sort.Ints(deps)
			depsOut = &deps
		}
		gateQ := strings.TrimSpace(s.GateQuestion)
		if utf8.RuneCountInString(gateQ) > 500 {
			return def, nil, ValidationErr(fmt.Sprintf("step %d gate_question is too long (max 500 chars)", i+1))
		}
		if len(s.GateOptions) > 8 {
			return def, nil, ValidationErr(fmt.Sprintf("step %d gate_options accepts at most 8 items", i+1))
		}
		var gateOpts []string
		if len(s.GateOptions) > 0 {
			seenOpt := map[string]bool{}
			for _, rawOpt := range s.GateOptions {
				opt := strings.TrimSpace(rawOpt)
				if opt == "" || utf8.RuneCountInString(opt) > 120 {
					return def, nil, ValidationErr(fmt.Sprintf("each option of step %d gate_options must be 1..120 characters", i+1))
				}
				if seenOpt[opt] {
					continue
				}
				seenOpt[opt] = true
				gateOpts = append(gateOpts, opt)
			}
			if gateQ == "" {
				return def, nil, ValidationErr(fmt.Sprintf("step %d gate_question is required when gate_options is set", i+1))
			}
		}
		steps = append(steps, Step{Title: title, Prompt: prompt, Agent: agent, DependsOn: depsOut, GateQuestion: gateQ, GateOptions: gateOpts})
	}
	def.Steps = steps
	if len(def.StarterMessages) > 10 {
		return def, nil, ValidationErr("starter_messages cannot exceed 10 items")
	}
	starters := make([]string, 0, len(def.StarterMessages))
	for i, m := range def.StarterMessages {
		msg := strings.TrimSpace(m)
		if msg == "" {
			return def, nil, ValidationErr(fmt.Sprintf("starter_messages[%d] cannot be empty", i))
		}
		if utf8.RuneCountInString(msg) > 1000 {
			return def, nil, ValidationErr(fmt.Sprintf("starter_messages[%d] is too long (max 1000 chars)", i))
		}
		starters = append(starters, msg)
	}
	def.StarterMessages = starters
	if def.SystemPrompt == "" && len(def.Steps) == 0 {
		return def, nil, ValidationErr("definition requires system_prompt or at least one step")
	}

	seen := map[string]bool{}
	vars := make([]string, 0, len(def.Variables))
	addVar := func(v string) error {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" {
			return nil
		}
		if !varNameRe.MatchString(v) {
			return ValidationErr("variable names must match [a-z0-9_]{1,32}: " + v)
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
		if s.GateQuestion != "" {
			texts = append(texts, s.GateQuestion)
		}
		texts = append(texts, s.GateOptions...)
	}
	texts = append(texts, def.StarterMessages...)
	for _, text := range texts {
		for _, m := range placeholderRe.FindAllStringSubmatch(text, -1) {
			if err := addVar(m[1]); err != nil {
				return def, nil, err
			}
		}
	}
	if len(vars) > MaxVariables {
		return def, nil, ValidationErr(fmt.Sprintf("variables cannot exceed %d", MaxVariables))
	}
	sort.Strings(vars)
	def.Variables = vars
	out, err := json.Marshal(def)
	if err != nil {
		return def, nil, ValidationErr("definition cannot be encoded")
	}
	return def, out, nil
}

func RenderText(text string, vars map[string]string) string {
	if !strings.Contains(text, "{{") {
		return text
	}
	return placeholderRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := placeholderRe.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		if v, ok := vars[strings.ToLower(sub[1])]; ok {
			return v
		}
		return m
	})
}

func NormalizeVars(in map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(in))
	if len(in) > 30 {
		return nil, ValidationErr("variables cannot exceed 30 entries")
	}
	for k, v := range in {
		name := strings.ToLower(strings.TrimSpace(k))
		if !varNameRe.MatchString(name) {
			return nil, ValidationErr("variable names must match [a-z0-9_]{1,32}: " + k)
		}
		if utf8.RuneCountInString(v) > MaxTextRunes {
			return nil, ValidationErr("variable value is too long (max 4000 chars): " + name)
		}
		out[name] = v
	}
	return out, nil
}

// MissingVariables lists declared variables that were not supplied (or blank).
func MissingVariables(def Definition, vars map[string]string) []string {
	missing := make([]string, 0)
	for _, name := range def.Variables {
		if strings.TrimSpace(vars[name]) == "" {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	return missing
}

func RenderDefinition(def Definition, vars map[string]string) Rendered {
	out := Rendered{
		SystemPrompt: RenderText(def.SystemPrompt, vars),
		Model:        def.Model,
	}
	if len(def.StarterMessages) > 0 {
		out.StarterMessage = RenderText(def.StarterMessages[0], vars)
	}
	for _, s := range def.Steps {
		var depsPtr *[]int
		if s.DependsOn != nil {
			deps := append([]int(nil), (*s.DependsOn)...)
			depsPtr = &deps
		}
		var gateOpts []string
		for _, opt := range s.GateOptions {
			gateOpts = append(gateOpts, RenderText(opt, vars))
		}
		out.Steps = append(out.Steps, Step{
			Title:        RenderText(s.Title, vars),
			Prompt:       RenderText(s.Prompt, vars),
			Agent:        s.Agent,
			DependsOn:    depsPtr,
			GateQuestion: RenderText(s.GateQuestion, vars),
			GateOptions:  gateOpts,
		})
	}
	return out
}

func NormalizeVisibility(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "org", "workspace", "tenant":
		return "org", true
	case "private", "me", "personal":
		return "private", true
	}
	return "", false
}

func ScopeFilter(scope string) (string, bool) {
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

// NormalizeCategoryFilter canonicalizes the optional category filter accepted by template
// listings (REST GET /api/v1/workflow-templates and MCP template_list). Blank means no filter;
// any non-blank value must match the same [a-z0-9][a-z0-9_-]{0,31} rule enforced on template
// create/update, otherwise ValidationErr is returned before any DB access.
func NormalizeCategoryFilter(category string) (string, error) {
	c := strings.ToLower(strings.TrimSpace(category))
	if c == "" {
		return "", nil
	}
	if !categoryRe.MatchString(c) {
		return "", ValidationErr("category must match [a-z0-9][a-z0-9_-]{0,31}")
	}
	return c, nil
}

func NormalizeMeta(name, description, category, icon string, tags []string) (string, string, string, string, []string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", "", "", "", nil, ValidationErr("name is required")
	}
	if utf8.RuneCountInString(name) > 80 {
		return "", "", "", "", nil, ValidationErr("name is too long (max 80 chars)")
	}
	description = strings.TrimSpace(description)
	if utf8.RuneCountInString(description) > 500 {
		return "", "", "", "", nil, ValidationErr("description is too long (max 500 chars)")
	}
	category = strings.ToLower(strings.TrimSpace(category))
	if category == "" {
		category = "general"
	}
	if !categoryRe.MatchString(category) {
		return "", "", "", "", nil, ValidationErr("category must match [a-z0-9][a-z0-9_-]{0,31}")
	}
	icon = strings.TrimSpace(icon)
	if utf8.RuneCountInString(icon) > 8 {
		return "", "", "", "", nil, ValidationErr("icon is too long (max 8 chars)")
	}
	if len(tags) > 10 {
		return "", "", "", "", nil, ValidationErr("tags cannot exceed 10 items")
	}
	cleanTags := make([]string, 0, len(tags))
	seen := map[string]bool{}
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if utf8.RuneCountInString(t) > 24 {
			return "", "", "", "", nil, ValidationErr("tag is too long (max 24 chars): " + t)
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

func MatchesQuery(t View, q string) bool {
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

func timeOrZero(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// Filter applies scope/query/category filters and deterministic ordering.
func Filter(items []View, scope, query, category string) []View {
	q := strings.ToLower(strings.TrimSpace(query))
	cat := strings.ToLower(strings.TrimSpace(category))
	out := make([]View, 0, len(items))
	for _, it := range items {
		switch scope {
		case "mine":
			if it.Kind != KindCustom || !it.IsOwner {
				continue
			}
		case "org":
			if it.Kind != KindCustom || it.Visibility != "org" {
				continue
			}
		case "official":
			if it.Kind != KindBuiltin {
				continue
			}
		}
		if cat != "" && it.Category != cat {
			continue
		}
		if q != "" && !MatchesQuery(it, q) {
			continue
		}
		out = append(out, it)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if scope == "mine" {
			ta, tb := timeOrZero(a.UpdatedAt), timeOrZero(b.UpdatedAt)
			if !ta.Equal(tb) {
				return ta.After(tb)
			}
		} else {
			aBuiltin, bBuiltin := a.Kind == KindBuiltin, b.Kind == KindBuiltin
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

func UsesCount(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, templateID string) (int64, error) {
	var n int64
	err := tx.QueryRow(ctx, `
		SELECT COUNT(*) FROM workflow_template_uses WHERE tenant_id = $1 AND template_id = $2
	`, tenantID, templateID).Scan(&n)
	return n, err
}

func ValidateConversation(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, userID, raw string) (*uuid.UUID, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	cid, err := uuid.Parse(raw)
	if err != nil {
		return nil, ValidationErr("conversation_id must be a uuid")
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
	`, tenantID, cid, userID).Scan(&ok)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "conversation not found", nil)
	}
	return &cid, nil
}

func ViewFromDefinitionRow(id uuid.UUID, name, description, category, icon string, tags []string, defJSON []byte,
	visibility, status, ownerID, ownerName string, createdAt, updatedAt time.Time, me string) View {
	var def Definition
	_ = json.Unmarshal(defJSON, &def)
	if tags == nil {
		tags = []string{}
	}
	if def.Variables == nil {
		def.Variables = []string{}
	}
	ca, ua := createdAt, updatedAt
	return View{
		ID:          id.String(),
		Kind:        KindCustom,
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

// ScanTemplateRow reads the canonical workflow_templates projection.
func ScanTemplateRow(row pgx.Row, me string) (View, error) {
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
		return View{}, err
	}
	return ViewFromDefinitionRow(id, name, description, category, icon, tags, defJSON,
		visibility, status, ownerID, ownerName, createdAt, updatedAt, me), nil
}

const SelectColumns = `
	t.id, t.name, t.description, t.category, t.icon, t.tags, t.definition,
	t.visibility, t.status, COALESCE(t.owner_id::text, ''), COALESCE(p.display_name, ''),
	t.created_at, t.updated_at
	FROM workflow_templates t
	LEFT JOIN principals p ON p.id = t.owner_id`

// BuiltinTemplates returns the official template catalog (sorted by ID).
func BuiltinTemplates() []View {
	return []View{
		{
			ID: "builtin:code-review", Kind: KindBuiltin, Name: "代码评审", Category: "engineering",
			Icon: "🔍", Tags: []string{"研发", "评审"}, Visibility: "official", Status: "active",
			Description: "按正确性、安全、测试三个维度评审代码改动，输出可执行的修改项。",
			Definition: Definition{
				SystemPrompt: "你是一名严谨的高级工程师，负责评审 {{repo}} 的代码改动。只报告有证据的问题，按严重级别排序。",
				Steps: []Step{
					{Title: "正确性与边界", Prompt: "通读改动范围（{{scope}}），列出逻辑错误、并发问题、边界条件与回归风险。"},
					{Title: "安全与合规", Prompt: "检查是否存在注入、鉴权缺失、敏感信息泄露与不安全的默认值。"},
					{Title: "测试与验收", Prompt: "指出缺失的测试用例，并给出最小可执行的验证命令。"},
				},
				StarterMessages: []string{"请评审 {{repo}} 中 {{scope}} 的改动"},
				Variables:       []string{"repo", "scope"},
			},
		},
		{
			ID: "builtin:release-checklist", Kind: KindBuiltin, Name: "发布核对清单", Category: "engineering",
			Icon: "🚀", Tags: []string{"发布", "运维"}, Visibility: "official", Status: "active",
			Description: "上线前逐项核对变更、回滚、监控与通知，生成发布检查表。",
			Definition: Definition{
				SystemPrompt: "你是发布负责人，为 {{service}} 的 {{version}} 发布生成可勾选的核对清单。",
				Steps: []Step{
					{Title: "变更范围", Prompt: "汇总本次发布包含的变更与影响面，标注需要通知的相关方。"},
					{Title: "回滚预案", Prompt: "给出回滚触发条件、回滚步骤与预计耗时。"},
					{Title: "上线验证", Prompt: "列出上线后 15 分钟内必须验证的健康检查与关键指标。"},
				},
				StarterMessages: []string{"为 {{service}} {{version}} 生成发布核对清单"},
				Variables:       []string{"service", "version"},
			},
		},
		{
			ID: "builtin:incident-review", Kind: KindBuiltin, Name: "故障复盘", Category: "ops",
			Icon: "🛠", Tags: []string{"运维", "复盘"}, Visibility: "official", Status: "active",
			Description: "基于故障现象梳理时间线、根因与改进项，输出无指责复盘报告。",
			Definition: Definition{
				SystemPrompt: "你是 SRE，复盘 {{service}} 发生的「{{incident}}」故障，表述客观、避免指责个人。",
				Steps: []Step{
					{Title: "时间线", Prompt: "按时间顺序整理发现、定位、恢复与复盘节点。"},
					{Title: "根因分析", Prompt: "区分直接原因与系统性原因，列出支撑证据。"},
					{Title: "改进项", Prompt: "给出带负责人与截止时间的改进项，并说明如何验证有效。"},
				},
				StarterMessages: []string{"复盘 {{service}} 的「{{incident}}」故障"},
				Variables:       []string{"service", "incident"},
			},
		},
		{
			ID: "builtin:meeting-notes", Kind: KindBuiltin, Name: "会议纪要", Category: "productivity",
			Icon: "📝", Tags: []string{"协作", "纪要"}, Visibility: "official", Status: "active",
			Description: "把会议记录整理成结论、待办与责任人三部分，便于后续跟进。",
			Definition: Definition{
				SystemPrompt: "你是会议记录员，把关于「{{topic}}」的讨论整理为结构化纪要。",
				Steps: []Step{
					{Title: "结论", Prompt: "提炼已达成共识的结论与关键数据。"},
					{Title: "待办", Prompt: "列出待办事项、责任人与截止时间，缺失信息要标注待确认。"},
				},
				StarterMessages: []string{"整理「{{topic}}」的会议纪要"},
				Variables:       []string{"topic"},
			},
		},
		{
			ID: "builtin:content-outline", Kind: KindBuiltin, Name: "内容大纲", Category: "writing",
			Icon: "✍️", Tags: []string{"写作", "内容"}, Visibility: "official", Status: "active",
			Description: "围绕主题与目标读者生成文章大纲、要点与开头示例。",
			Definition: Definition{
				SystemPrompt: "你是内容策划，面向「{{audience}}」写一篇关于「{{topic}}」的文章。",
				Steps: []Step{
					{Title: "大纲", Prompt: "给出三级大纲，每节用一句话说明核心观点。"},
					{Title: "开头", Prompt: "写一个 100 字以内的开头，直接点出读者痛点。"},
				},
				StarterMessages: []string{"为「{{audience}}」生成「{{topic}}」的文章大纲"},
				Variables:       []string{"topic", "audience"},
			},
		},
	}
}

func BuiltinByID(id string) *View {
	for _, t := range BuiltinTemplates() {
		if t.ID == id {
			copy := t
			return &copy
		}
	}
	return nil
}

func ClampInt(raw string, def, min, max int) int {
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

package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/space"
)

// Cloud bootstrap document slugs. The layer precedence is fixed:
// personal > project > organization internal > XINGYU global.
const (
	bootstrapXingyuGlobalSlug = "xingyu-bootstrap-global"
	bootstrapOrgSlug          = "xingyu-bootstrap-org"
	bootstrapPersonalSlug     = "xingyu-bootstrap-personal"
	bootstrapAgentPrefix      = "xingyu-bootstrap-agent-"
	bootstrapProjectSlug      = "xingyu-bootstrap-project"
)

var (
	bootstrapLayerOrder = []string{"xingyu", "org", "project", "personal"}
	bootstrapKinds      = []string{"mcp", "rules", "skills"}
	bootstrapSlugRe     = regexp.MustCompile(`[^\p{L}\p{N}_-]+`)
	bootstrapFenceRe    = regexp.MustCompile("(?is)```(?:json)?\\s*(\\{.*?\\})\\s*```")
)

type bootstrapEntry struct {
	Kind        string         `json:"kind"`
	Key         string         `json:"key"`
	Source      string         `json:"source"`
	Enabled     bool           `json:"enabled"`
	Version     string         `json:"version,omitempty"`
	Description string         `json:"description,omitempty"`
	Content     string         `json:"content,omitempty"`
	Config      map[string]any `json:"config,omitempty"`
	Hash        string         `json:"hash,omitempty"`
}

func bootstrapSlugPart(text, fallback string) string {
	s := strings.ToLower(strings.TrimSpace(text))
	s = bootstrapSlugRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if runes := []rune(s); len(runes) > 64 {
		s = string(runes[:64])
	}
	if s == "" {
		return fallback
	}
	return s
}

func extractJSONBundle(text string) (map[string]any, error) {
	raw := strings.TrimSpace(text)
	if raw == "" {
		return map[string]any{}, nil
	}
	if m := bootstrapFenceRe.FindStringSubmatch(raw); len(m) == 2 {
		raw = m[1]
	} else if start, end := strings.Index(raw, "{"), strings.LastIndex(raw, "}"); start >= 0 && end > start {
		raw = raw[start : end+1]
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

func bootstrapString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		return fmt.Sprintf("%v", t)
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func bootstrapEnabled(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "false", "0", "no", "off":
			return false
		}
	}
	return true
}

func normalizeBootstrapSpec(kind string, key string, spec any) (bootstrapEntry, bool) {
	entry := bootstrapEntry{Kind: kind, Key: bootstrapSlugPart(key, ""), Enabled: true, Version: "0"}
	if entry.Key == "" {
		return entry, false
	}
	var m map[string]any
	switch t := spec.(type) {
	case map[string]any:
		m = t
	case string:
		m = map[string]any{"content": t}
	default:
		m = map[string]any{}
	}
	if v, ok := m["enabled"]; ok {
		entry.Enabled = bootstrapEnabled(v)
	}
	if v := strings.TrimSpace(bootstrapString(m["version"])); v != "" {
		entry.Version = v
	}
	entry.Description = strings.TrimSpace(bootstrapString(m["description"]))
	if !entry.Enabled {
		return entry, true
	}
	if kind == "mcp" {
		cfg, _ := m["config"].(map[string]any)
		if cfg == nil {
			cfg = map[string]any{}
			for k, v := range m {
				switch k {
				case "key", "id", "version", "enabled", "description":
					continue
				}
				cfg[k] = v
			}
		}
		if len(cfg) == 0 {
			return entry, false
		}
		entry.Config = cfg
		raw, _ := json.Marshal(cfg)
		sum := sha256.Sum256(raw)
		entry.Hash = hex.EncodeToString(sum[:])
		return entry, true
	}
	content, _ := m["content"].(string)
	if strings.TrimSpace(content) == "" {
		return entry, false
	}
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	content = strings.TrimRight(content, " \t\n") + "\n"
	entry.Content = content
	sum := sha256.Sum256([]byte(content))
	entry.Hash = hex.EncodeToString(sum[:])
	return entry, true
}

func normalizeBootstrapBundle(bundle map[string]any, source string) []bootstrapEntry {
	if len(bundle) == 0 {
		return nil
	}
	out := make([]bootstrapEntry, 0, 8)
	for _, kind := range bootstrapKinds {
		raw, ok := bundle[kind]
		if !ok {
			continue
		}
		switch items := raw.(type) {
		case map[string]any:
			keys := make([]string, 0, len(items))
			for k := range items {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, key := range keys {
				if strings.TrimSpace(key) == "" {
					continue
				}
				if e, ok := normalizeBootstrapSpec(kind, key, items[key]); ok {
					e.Source = source
					out = append(out, e)
				}
			}
		case []any:
			for _, item := range items {
				m, _ := item.(map[string]any)
				if m == nil {
					continue
				}
				key := strings.TrimSpace(bootstrapString(m["key"]))
				if key == "" {
					key = strings.TrimSpace(bootstrapString(m["id"]))
				}
				if key == "" {
					continue
				}
				if e, ok := normalizeBootstrapSpec(kind, key, m); ok {
					e.Source = source
					out = append(out, e)
				}
			}
		}
	}
	return out
}

// mergeBootstrapLayers applies the four layers in fixed precedence order and returns
// both the deduped entries and a ready-to-install effective bundle in the same shape
// as cloud bootstrap documents ({mcp, rules, skills}).
func mergeBootstrapLayers(layers map[string]map[string]any) ([]bootstrapEntry, map[string]any) {
	effective := map[string]bootstrapEntry{}
	for _, source := range bootstrapLayerOrder {
		bundle := layers[source]
		if len(bundle) == 0 {
			continue
		}
		for _, entry := range normalizeBootstrapBundle(bundle, source) {
			pair := entry.Kind + "\x00" + entry.Key
			if !entry.Enabled {
				delete(effective, pair) // higher layer mask
				continue
			}
			effective[pair] = entry // higher layer full override
		}
	}

	priority := map[string]int{"personal": 0, "project": 1, "org": 2, "xingyu": 3}
	ordered := make([]bootstrapEntry, 0, len(effective))
	for _, e := range effective {
		ordered = append(ordered, e)
	}
	sort.Slice(ordered, func(i, j int) bool {
		pi, pj := priority[ordered[i].Source], priority[ordered[j].Source]
		if pi != pj {
			return pi < pj
		}
		if ordered[i].Kind != ordered[j].Kind {
			return ordered[i].Kind < ordered[j].Kind
		}
		return ordered[i].Key < ordered[j].Key
	})

	seen := map[string]bool{}
	entries := make([]bootstrapEntry, 0, len(ordered))
	bundle := map[string]any{}
	for _, k := range bootstrapKinds {
		bundle[k] = map[string]any{}
	}
	for _, e := range ordered {
		hkey := e.Kind + "\x00" + e.Hash
		if e.Hash != "" && seen[hkey] {
			continue
		}
		if e.Hash != "" {
			seen[hkey] = true
		}
		entries = append(entries, e)
		item := map[string]any{
			"key": e.Key, "version": e.Version, "description": e.Description, "source": e.Source,
		}
		if e.Kind == "mcp" {
			item["config"] = e.Config
		} else {
			item["content"] = e.Content
		}
		bundle[e.Kind].(map[string]any)[e.Key] = item
	}
	return entries, bundle
}

func (s *Server) bootstrapReadableSpaces(ctx context.Context, pc *domain.PrincipalContext) ([]space.Space, error) {
	if s.spaceSvc == nil || s.docSvc == nil {
		return nil, fmt.Errorf("bootstrap config service unavailable")
	}
	return s.spaceSvc.ListReadableSpaces(ctx, pc, nil, 300)
}

func bootstrapSourceLabel(d *doc.Document) string {
	if d == nil {
		return ""
	}
	return fmt.Sprintf("space:%s/doc:%s/%s", d.SpaceID, d.ID, d.Slug)
}

func bootstrapDocMeta(d *doc.Document) map[string]any {
	if d == nil {
		return nil
	}
	return map[string]any{
		"id": d.ID.String(), "space_id": d.SpaceID.String(), "slug": d.Slug, "title": d.Title,
		"version": d.HeadVersion, "updated_at": d.UpdatedAt.Format(time.RFC3339),
	}
}

func (s *Server) loadBootstrapDoc(ctx context.Context, pc *domain.PrincipalContext, d *doc.Document, layer string, warnings *[]string) map[string]any {
	if d == nil {
		return map[string]any{}
	}
	if d.E2EEEnabled {
		*warnings = append(*warnings, fmt.Sprintf("%s bootstrap document is E2EE-enabled and cannot be imported as plaintext config", layer))
		return map[string]any{}
	}
	b, err := extractJSONBundle(d.ContentMarkdown)
	if err != nil {
		*warnings = append(*warnings, fmt.Sprintf("%s bootstrap document %s invalid JSON: %v", layer, d.Slug, err))
		return map[string]any{}
	}
	return b
}

func (s *Server) findBootstrapBySlug(ctx context.Context, pc *domain.PrincipalContext, slug string, warnings *[]string, layer string) *doc.Document {
	d, err := s.docSvc.GetBySlug(ctx, pc, slug)
	if err == nil {
		return d
	}
	if !isNotFoundErr(err) {
		*warnings = append(*warnings, fmt.Sprintf("resolve %s (%s) failed: %v", layer, slug, err))
	}
	return nil
}

func isNotFoundErr(err error) bool {
	if err == nil {
		return false
	}
	var de *domain.AppError
	if errors.As(err, &de) {
		return de.HTTPStatus == http.StatusNotFound || de.HTTPStatus == http.StatusForbidden
	}
	return false
}

func findBootstrapProjectSpace(spaces []space.Space, room, projectSpaceID string) *space.Space {
	pid := strings.TrimSpace(projectSpaceID)
	if pid != "" {
		if id, err := uuid.Parse(pid); err == nil {
			for i := range spaces {
				if spaces[i].ID == id {
					return &spaces[i]
				}
			}
		}
		return nil
	}
	room = strings.TrimSpace(room)
	if room == "" {
		return nil
	}
	roomSlug := bootstrapSlugPart(room, "")
	for i := range spaces {
		if roomSlug != "" && strings.EqualFold(strings.TrimSpace(spaces[i].Slug), roomSlug) {
			return &spaces[i]
		}
	}
	for i := range spaces {
		if strings.EqualFold(strings.TrimSpace(spaces[i].Name), room) {
			return &spaces[i]
		}
	}
	return nil
}

// loadBootstrapLayers reads the four cloud bootstrap layers through ACL-checked doc lookups.
func (s *Server) loadBootstrapLayers(ctx context.Context, pc *domain.PrincipalContext, room, agent, projectSpaceID string) (map[string]map[string]any, map[string]any, map[string]map[string]any, []string, error) {
	spaces, err := s.bootstrapReadableSpaces(ctx, pc)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	warnings := make([]string, 0)
	layers := map[string]map[string]any{
		"xingyu": {}, "org": {}, "project": {}, "personal": {},
	}
	sources := map[string]any{"xingyu": "", "org": "", "project": "", "personal": ""}
	documents := map[string]map[string]any{}

	setDoc := func(layer string, d *doc.Document) {
		if d == nil {
			return
		}
		sources[layer] = bootstrapSourceLabel(d)
		documents[layer] = bootstrapDocMeta(d)
		layers[layer] = s.loadBootstrapDoc(ctx, pc, d, layer, &warnings)
	}

	// 1) XINGYU global baseline.
	setDoc("xingyu", s.findBootstrapBySlug(ctx, pc, bootstrapXingyuGlobalSlug, &warnings, "xingyu global"))

	// 2) Organization internal.
	setDoc("org", s.findBootstrapBySlug(ctx, pc, bootstrapOrgSlug, &warnings, "org"))

	// 3) Personal: per-agent doc wins over generic personal doc.
	if strings.TrimSpace(agent) != "" {
		setDoc("personal", s.findBootstrapBySlug(ctx, pc, bootstrapAgentPrefix+bootstrapSlugPart(agent, "agent"), &warnings, "personal"))
	}
	if sources["personal"] == "" {
		setDoc("personal", s.findBootstrapBySlug(ctx, pc, bootstrapPersonalSlug, &warnings, "personal"))
	}

	// 4) Project: resolve matching project space first, then per-room fallback.
	room = strings.TrimSpace(room)
	projectSpace := findBootstrapProjectSpace(spaces, room, projectSpaceID)
	if projectSpace != nil {
		if d, derr := s.docSvc.GetBySpaceAndSlug(ctx, pc, projectSpace.ID, bootstrapProjectSlug); derr == nil {
			setDoc("project", d)
		} else if !isNotFoundErr(derr) {
			warnings = append(warnings, fmt.Sprintf("resolve project bootstrap in space %s failed: %v", projectSpace.ID, derr))
		}
		if sources["project"] == "" && room != "" {
			perRoom := bootstrapProjectSlug + "-" + bootstrapSlugPart(room, "project")
			if d, derr := s.docSvc.GetBySpaceAndSlug(ctx, pc, projectSpace.ID, perRoom); derr == nil {
				setDoc("project", d)
			}
		}
	}
	if sources["project"] == "" && room != "" {
		perRoom := bootstrapProjectSlug + "-" + bootstrapSlugPart(room, "project")
		if d := s.findBootstrapBySlug(ctx, pc, perRoom, &warnings, "project"); d != nil {
			setDoc("project", d)
		}
	}
	if projectSpaceID != "" && projectSpace == nil {
		warnings = append(warnings, fmt.Sprintf("project_space_id %s is not readable; project layer skipped", projectSpaceID))
	}
	return layers, sources, documents, warnings, nil
}

func (s *Server) bootstrapBundle(ctx context.Context, pc *domain.PrincipalContext, room, agent, projectSpaceID string, includeLayers bool) (map[string]any, error) {
	started := time.Now()
	layers, sources, documents, warnings, err := s.loadBootstrapLayers(ctx, pc, room, agent, projectSpaceID)
	if err != nil {
		return nil, err
	}
	_, effective := mergeBootstrapLayers(layers)
	counts := map[string]int{}
	for _, k := range bootstrapKinds {
		if m, ok := effective[k].(map[string]any); ok {
			counts[k] = len(m)
		}
	}
	res := map[string]any{
		"ok":         true,
		"precedence": []string{"personal", "project", "org", "xingyu"},
		"room":       strings.TrimSpace(room),
		"agent":      strings.TrimSpace(agent),
		"effective":  effective,
		"counts":     counts,
		"sources":    sources,
		"warnings":   warnings,
		"elapsed_ms": time.Since(started).Milliseconds(),
		"hint":       "Install `effective` into the project agent directory. Precedence is personal > project > org > XINGYU global; higher layers override by kind+key and enabled:false masks lower layers. Per-skill resources: xingyu://skill/<key>/SKILL.md?room=<room>&agent=<agent>.",
	}
	if len(documents) > 0 {
		res["documents"] = documents
	}
	if includeLayers {
		res["layers"] = layers
	}
	return res, nil
}

func (s *Server) bootstrapCatalog(ctx context.Context, pc *domain.PrincipalContext, room, agent, projectSpaceID string) (map[string]any, error) {
	res, err := s.bootstrapBundle(ctx, pc, room, agent, projectSpaceID, false)
	if err != nil {
		return nil, err
	}
	eff, _ := res["effective"].(map[string]any)
	q := url.Values{}
	if strings.TrimSpace(room) != "" {
		q.Set("room", strings.TrimSpace(room))
	}
	if strings.TrimSpace(agent) != "" {
		q.Set("agent", strings.TrimSpace(agent))
	}
	suffix := ""
	if enc := q.Encode(); enc != "" {
		suffix = "?" + enc
	}
	items := func(kind string) []map[string]any {
		out := make([]map[string]any, 0)
		m, _ := eff[kind].(map[string]any)
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			spec, _ := m[k].(map[string]any)
			it := map[string]any{"key": k, "source": spec["source"], "version": spec["version"], "description": spec["description"]}
			if kind == "skills" {
				it["uri"] = "xingyu://skill/" + url.PathEscape(k) + "/SKILL.md" + suffix
			}
			out = append(out, it)
		}
		return out
	}
	skills := items("skills")
	hasBuiltinSkill := false
	for _, it := range skills {
		if it["key"] == "xingyu-knowledge" {
			hasBuiltinSkill = true
			break
		}
	}
	if !hasBuiltinSkill {
		skills = append(skills, map[string]any{
			"key": "xingyu-knowledge", "source": "builtin", "version": "1.0.0",
			"description": "Built-in search-first routing skill for XINGYU MCP",
			"uri":         "xingyu://skill/xingyu-knowledge/SKILL.md" + suffix,
		})
	}
	return map[string]any{
		"ok":         true,
		"room":       res["room"],
		"agent":      res["agent"],
		"precedence": res["precedence"],
		"skills":     skills,
		"rules":      items("rules"),
		"mcp":        items("mcp"),
		"counts":     res["counts"],
		"warnings":   res["warnings"],
		"elapsed_ms": res["elapsed_ms"],
	}, nil
}

func (s *Server) bootstrapSkillResource(ctx context.Context, pc *domain.PrincipalContext, key, room, agent string) (string, map[string]any, bool, error) {
	if key == "xingyu-knowledge" {
		return xingyuSkillMarkdown, map[string]any{"key": key, "source": "builtin"}, true, nil
	}
	res, err := s.bootstrapBundle(ctx, pc, room, agent, "", false)
	if err != nil {
		return "", nil, false, err
	}
	eff, _ := res["effective"].(map[string]any)
	skills, _ := eff["skills"].(map[string]any)
	spec, ok := skills[key].(map[string]any)
	if !ok {
		return "", nil, false, nil
	}
	content, _ := spec["content"].(string)
	if strings.TrimSpace(content) == "" {
		return "", nil, false, nil
	}
	meta := map[string]any{"key": key, "source": spec["source"], "version": spec["version"], "description": spec["description"]}
	return content, meta, true, nil
}

func parseBootstrapResourceQuery(uri string) (string, url.Values) {
	u, err := url.Parse(uri)
	if err != nil {
		return "", url.Values{}
	}
	path := u.Path
	if u.Host != "" {
		path = "/" + u.Host + u.Path
	}
	return path, u.Query()
}

func bootstrapSkillKeyFromPath(uri string) string {
	path, _ := parseBootstrapResourceQuery(uri)
	const prefix = "/skill/"
	const suffix = "/SKILL.md"
	if !strings.HasPrefix(path, prefix) || !strings.HasSuffix(path, suffix) {
		return ""
	}
	raw := strings.TrimSuffix(strings.TrimPrefix(path, prefix), suffix)
	if raw == "" || strings.Contains(raw, "/") {
		return ""
	}
	key, err := url.PathUnescape(raw)
	if err != nil {
		return ""
	}
	return key
}

func (s *Server) readBootstrapResource(ctx context.Context, pc *domain.PrincipalContext, id json.RawMessage, uri string) (RPCResponse, bool) {
	path, q := parseBootstrapResourceQuery(uri)
	room, agent, projectSpaceID := q.Get("room"), q.Get("agent"), q.Get("project_space_id")

	switch {
	case path == "/bootstrap/current":
		res, err := s.bootstrapBundle(ctx, pc, room, agent, projectSpaceID, true)
		if err != nil {
			return RPCResponse{JSONRPC: "2.0", ID: id, Error: &RPCError{Code: -32000, Message: err.Error()}}, true
		}
		b, _ := json.Marshal(res)
		return RPCResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{
			"contents": []map[string]any{{"uri": uri, "mimeType": "application/json", "text": string(b)}},
		}}, true

	case path == "/skills/catalog":
		res, err := s.bootstrapCatalog(ctx, pc, room, agent, projectSpaceID)
		if err != nil {
			return RPCResponse{JSONRPC: "2.0", ID: id, Error: &RPCError{Code: -32000, Message: err.Error()}}, true
		}
		b, _ := json.Marshal(res)
		return RPCResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{
			"contents": []map[string]any{{"uri": uri, "mimeType": "application/json", "text": string(b)}},
		}}, true

	case strings.HasPrefix(path, "/skill/") && strings.HasSuffix(path, "/SKILL.md"):
		key := bootstrapSkillKeyFromPath(uri)
		if key == "" {
			return RPCResponse{}, false
		}
		content, meta, found, err := s.bootstrapSkillResource(ctx, pc, key, room, agent)
		if err != nil {
			return RPCResponse{JSONRPC: "2.0", ID: id, Error: &RPCError{Code: -32000, Message: err.Error()}}, true
		}
		if !found {
			return RPCResponse{JSONRPC: "2.0", ID: id, Error: &RPCError{Code: -32002, Message: "skill not found: " + key}}, true
		}
		return RPCResponse{JSONRPC: "2.0", ID: id, Result: map[string]any{
			"contents": []map[string]any{{"uri": uri, "mimeType": "text/markdown", "text": content, "_meta": meta}},
		}}, true
	}
	return RPCResponse{}, false
}

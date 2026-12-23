package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/memory"
	"github.com/xingyu/engine/internal/rag"
)

// SanitizeFinding describes a detected secret or sensitive pattern prior to public publishing.
type SanitizeFinding struct {
	Kind        string `json:"kind"`
	Sample      string `json:"sample_masked"`
	Count       int    `json:"count"`
	Replacement string `json:"replacement"`
}

type sanitizeRule struct {
	kind        string
	re          *regexp.Regexp
	replacement string
}

var sanitizeRules = []sanitizeRule{
	{
		kind:        "private_key_block",
		re:          regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`),
		replacement: "[REDACTED_PRIVATE_KEY]",
	},
	{
		kind:        "api_secret_token",
		re:          regexp.MustCompile(`\b(sk-proj-[A-Za-z0-9_-]{20,}|sk-[A-Za-z0-9_-]{20,}|xy_pat_[A-Za-z0-9]{16,}|ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|AKIA[0-9A-Z]{16})\b`),
		replacement: "[REDACTED_API_KEY]",
	},
	{
		kind:        "database_dsn_with_password",
		re:          regexp.MustCompile(`(postgres(?:ql)?|mysql|redis|mongodb(?:\+srv)?):\/\/[^:\s/]+:[^@\s/]+@[^\s)"']+`),
		replacement: "$1://[REDACTED_CREDENTIALS]@[REDACTED_HOST]",
	},
	{
		kind:        "bearer_token",
		re:          regexp.MustCompile(`(?i)Bearer\s+[A-Za-z0-9._-]{24,}`),
		replacement: "Bearer [REDACTED_TOKEN]",
	},
	{
		kind:        "private_ipv4",
		re:          regexp.MustCompile(`\b(10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|172\.(?:1[6-9]|2\d|3[0-1])\.\d{1,3}\.\d{1,3})\b`),
		replacement: "[REDACTED_INTERNAL_IP]",
	},
}

func maskSample(s string) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= 10 {
		return "***"
	}
	return string(r[:4]) + "…" + string(r[len(r)-4:])
}

// SanitizeMarkdown scans markdown for secrets/private IPs and returns both the redacted text and an audit receipt.
func SanitizeMarkdown(markdown string) (string, []SanitizeFinding) {
	redacted := markdown
	findings := make([]SanitizeFinding, 0)
	for _, rule := range sanitizeRules {
		matches := rule.re.FindAllString(redacted, -1)
		if len(matches) == 0 {
			continue
		}
		findings = append(findings, SanitizeFinding{
			Kind:        rule.kind,
			Sample:      maskSample(matches[0]),
			Count:       len(matches),
			Replacement: rule.replacement,
		})
		redacted = rule.re.ReplaceAllString(redacted, rule.replacement)
	}
	return redacted, findings
}

func (s *Server) handleCheckContradictions(ctx context.Context, pc *domain.PrincipalContext, raw json.RawMessage) (any, error) {
	var in struct {
		Statement string `json:"statement"`
		SpaceID   string `json:"space_id"`
		TopK      *int   `json:"top_k"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	stmt := strings.TrimSpace(in.Statement)
	if stmt == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "statement is required", nil)
	}
	topK, topKErr := parseMCPBound("top_k", in.TopK, 5, 8)
	if topKErr != nil {
		return nil, topKErr
	}
	var spaceIDs []uuid.UUID
	if strings.TrimSpace(in.SpaceID) != "" {
		sp, err := s.resolveSpaceByAnyID(ctx, pc, in.SpaceID)
		if err != nil {
			return nil, err
		}
		spaceIDs = []uuid.UUID{sp.ID}
	}

	evidence := make([]map[string]any, 0)
	if s.ragSvc != nil {
		if res, err := s.ragSvc.Search(ctx, pc, rag.SearchRequest{Query: stmt, SpaceIDs: spaceIDs, TopK: topK}); err == nil {
			for _, h := range res.Hits {
				evidence = append(evidence, map[string]any{
					"type":        "document",
					"document_id": h.DocumentID,
					"title":       h.Title,
					"lines":       fmt.Sprintf("%d-%d", h.StartLine, h.EndLine),
					"excerpt":     truncateRunes(h.Snippet, 320),
					"score":       h.Score,
				})
			}
		}
	}
	if s.memSvc != nil {
		if mems, err := s.memSvc.Recall(ctx, pc, memory.RecallInput{Query: stmt, Limit: 4}); err == nil {
			for _, m := range mems {
				b, _ := json.Marshal(m.Content)
				evidence = append(evidence, map[string]any{
					"type":    "memory",
					"key":     m.CanonicalKey,
					"excerpt": truncateRunes(string(b), 220),
				})
			}
		}
	}
	if len(evidence) == 0 {
		return map[string]any{
			"consistent":     true,
			"checked_items":  0,
			"contradictions": []any{},
			"note":           "No overlapping existing knowledge found.",
		}, nil
	}

	// If LLM is configured, perform semantic contradiction judgment
	if s.llmBaseURL != "" && s.llmAPIKey != "" {
		verdict, err := s.judgeContradictionsWithLLM(ctx, stmt, evidence)
		if err == nil {
			verdict["checked_items"] = len(evidence)
			return verdict, nil
		}
	}

	return map[string]any{
		"consistent":     true,
		"checked_items":  len(evidence),
		"contradictions": []any{},
		"related_items":  evidence,
		"note":           "LLM judge unavailable; returned top semantically overlapping items for manual review.",
	}, nil
}

func (s *Server) judgeContradictionsWithLLM(ctx context.Context, statement string, evidence []map[string]any) (map[string]any, error) {
	evJSON, _ := json.Marshal(evidence)
	model := s.llmModel
	if model == "" {
		model = "gpt-4o-mini"
	}
	reqBody := map[string]any{
		"model":       model,
		"temperature": 0,
		"response_format": map[string]any{
			"type": "json_object",
		},
		"messages": []map[string]string{
			{
				"role": "system",
				"content": `You are a strict Knowledge Base Contradiction Arbiter. Compare the NEW STATEMENT against the EXISTING KNOWLEDGE items.
Only flag REAL factual, architectural, policy, or decision contradictions (ignore minor wording differences or unrelated topics).
Respond ONLY with valid JSON:
{"consistent": boolean, "contradictions": [{"existing_title": string, "document_id": string, "existing_excerpt": string, "conflict_reason": string, "suggested_resolution": string}]}`,
			},
			{
				"role":    "user",
				"content": fmt.Sprintf("NEW STATEMENT:\n%s\n\nEXISTING KNOWLEDGE:\n%s", statement, string(evJSON)),
			},
		},
	}
	b, _ := json.Marshal(reqBody)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.llmBaseURL, "/")+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+s.llmAPIKey)
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := mcpLLMHTTPClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("llm status %d: %s", resp.StatusCode, string(raw))
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Choices) == 0 {
		return nil, fmt.Errorf("invalid llm response")
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(parsed.Choices[0].Message.Content), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// HandlePublicHTTP serves the unauthenticated, strictly read-only Public MCP endpoint (/mcp/public).
// Any reader or external AI can mount https://zhangwansen.click/mcp/public with zero login to query ONLY published public posts.
func (s *Server) HandlePublicHTTP(w http.ResponseWriter, r *http.Request, defaultSiteHandle string) {
	if r.Method == http.MethodDelete {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST, DELETE, OPTIONS")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 1*1024*1024))
	if err != nil {
		domain.WriteJSON(w, http.StatusBadRequest, RPCResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &RPCError{Code: -32700, Message: "parse error"}})
		return
	}
	var req RPCRequest
	if err := json.Unmarshal(rawBody, &req); err != nil {
		domain.WriteJSON(w, http.StatusBadRequest, RPCResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &RPCError{Code: -32700, Message: "parse error"}})
		return
	}
	if isNotificationID(req.ID) {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	respPV := strings.TrimSpace(r.Header.Get("MCP-Protocol-Version"))
	if respPV == "" {
		respPV = "2025-03-26"
	}
	siteHandle := strings.TrimSpace(r.URL.Query().Get("site"))
	if siteHandle == "" {
		siteHandle = defaultSiteHandle
	}
	if siteHandle == "" {
		siteHandle = "xingyu"
	}

	resp := s.dispatchPublic(r.Context(), siteHandle, req)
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

func (s *Server) dispatchPublic(ctx context.Context, siteHandle string, req RPCRequest) RPCResponse {
	str := map[string]any{"type": "string"}
	num := map[string]any{"type": "integer"}
	publicTools := []ToolDef{
		{
			Name:        "public_list",
			Description: "List published public articles on this XINGYU site (read-only, no login required; limit is 1..50, default 20)",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"limit": num}},
		},
		{
			Name:        "public_search",
			Description: "Search published public articles by keyword across titles, summaries, and content (limit is 1..20, default 10)",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"query": str, "limit": num}, "required": []string{"query"}},
		},
		{
			Name:        "public_get",
			Description: "Read a published public article by slug (slug required; defaults to outline; mode is outline|section|full, anything else is rejected with 400; mode='section' accepts optional start_line/end_line, both 1..100000, default start_line 1 and end_line end of article, end_line must be >= start_line; line arguments are only accepted with mode='section')",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"slug": str, "mode": str, "start_line": num, "end_line": num}, "required": []string{"slug"}},
		},
	}

	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		pv := strings.TrimSpace(p.ProtocolVersion)
		if pv == "" {
			pv = "2025-03-26"
		}
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": pv,
				"serverInfo":      map[string]any{"name": "xingyu-public-mcp", "version": "2.0.0"},
				"instructions":    "Read-only public XINGYU knowledge feed. Use public_list or public_search to find published articles, then public_get (outline/section/full) to read.",
				"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			},
		}
	case "ping":
		return RPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return RPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": publicTools}}
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return RPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &RPCError{Code: -32602, Message: "invalid params"}}
		}
		res, err := s.callPublicTool(ctx, siteHandle, p.Name, p.Arguments)
		if err != nil {
			return RPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &RPCError{Code: -32000, Message: err.Error()}}
		}
		b, _ := json.Marshal(res)
		return RPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"content": []map[string]any{{"type": "text", "text": string(b)}}},
		}
	default:
		return RPCResponse{JSONRPC: "2.0", ID: req.ID, Error: &RPCError{Code: -32601, Message: "method not found: " + req.Method}}
	}
}

// maxPublicGetLine bounds start_line/end_line for public_get(mode='section'); values above
// the article length are still clamped to the last line when slicing.
const maxPublicGetLine = 100000

func (s *Server) callPublicTool(ctx context.Context, siteHandle, name string, raw json.RawMessage) (any, error) {
	unavailable := func() error {
		return domain.NewError(http.StatusServiceUnavailable, domain.ErrInternal, "public service unavailable", nil)
	}
	switch name {
	case "public_list":
		var in struct {
			Limit *int `json:"limit"`
		}
		_ = json.Unmarshal(raw, &in)
		limit, err := parseMCPLimit(in.Limit, 20, 50)
		if err != nil {
			return nil, err
		}
		if s.pubSvc == nil {
			return nil, unavailable()
		}
		_, posts, err := s.pubSvc.ListPublicPosts(ctx, siteHandle, limit)
		if err != nil {
			return nil, err
		}
		out := make([]map[string]any, 0, len(posts))
		for _, p := range posts {
			out = append(out, map[string]any{
				"slug":         p.Slug,
				"title":        p.Title,
				"summary":      truncateRunes(p.Summary, 160),
				"tags":         p.Tags,
				"published_at": p.PublishedAt.Format("2006-01-02"),
			})
		}
		return map[string]any{"site": siteHandle, "total": len(out), "posts": out}, nil

	case "public_search":
		var in struct {
			Query string `json:"query"`
			Limit *int   `json:"limit"`
		}
		_ = json.Unmarshal(raw, &in)
		q := strings.ToLower(strings.TrimSpace(in.Query))
		if q == "" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "query is required", nil)
		}
		limit, err := parseMCPLimit(in.Limit, 10, 20)
		if err != nil {
			return nil, err
		}
		if s.pubSvc == nil {
			return nil, unavailable()
		}
		_, posts, err := s.pubSvc.ListPublicPosts(ctx, siteHandle, 100)
		if err != nil {
			return nil, err
		}
		hits := make([]map[string]any, 0)
		for _, p := range posts {
			hay := strings.ToLower(p.Title + " " + p.Summary + " " + p.SnapshotMarkdown)
			if strings.Contains(hay, q) {
				hits = append(hits, map[string]any{
					"slug":         p.Slug,
					"title":        p.Title,
					"summary":      truncateRunes(p.Summary, 160),
					"published_at": p.PublishedAt.Format("2006-01-02"),
				})
				if len(hits) >= limit {
					break
				}
			}
		}
		return map[string]any{"site": siteHandle, "query": in.Query, "total": len(hits), "hits": hits}, nil

	case "public_get":
		var in struct {
			Slug      string `json:"slug"`
			Mode      string `json:"mode"`
			StartLine *int   `json:"start_line"`
			EndLine   *int   `json:"end_line"`
		}
		_ = json.Unmarshal(raw, &in)
		slug := strings.TrimSpace(in.Slug)
		if slug == "" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "slug is required", nil)
		}
		mode := strings.ToLower(strings.TrimSpace(in.Mode))
		if mode == "" {
			mode = "outline"
		}
		if mode != "outline" && mode != "section" && mode != "full" {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "mode must be one of outline, section, full", nil)
		}
		startLine, endLine := 1, 0
		if mode == "section" {
			var err error
			startLine, err = parseMCPRange("start_line", in.StartLine, 1, 1, maxPublicGetLine)
			if err != nil {
				return nil, err
			}
			if in.EndLine != nil {
				endLine, err = parseMCPRange("end_line", in.EndLine, maxPublicGetLine, 1, maxPublicGetLine)
				if err != nil {
					return nil, err
				}
				if endLine < startLine {
					return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "end_line must be greater than or equal to start_line", nil)
				}
			}
		} else if in.StartLine != nil || in.EndLine != nil {
			return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "start_line and end_line are only valid with mode=section", nil)
		}
		if s.pubSvc == nil {
			return nil, unavailable()
		}
		_, pubPost, err := s.pubSvc.GetPublicPost(ctx, siteHandle, slug)
		if err != nil {
			return nil, err
		}
		md := pubPost.SnapshotMarkdown
		lines := strings.Split(md, "\n")
		switch mode {
		case "outline":
			return map[string]any{
				"slug":        pubPost.Slug,
				"title":       pubPost.Title,
				"summary":     pubPost.Summary,
				"total_lines": len(lines),
				"total_chars": len([]rune(md)),
				"headings":    doc.ExtractOutline(md),
				"preview":     truncateRunes(md, 240),
				"hint":        "Public outline mode. Call public_get with mode='section' or mode='full' to read body.",
			}, nil
		case "section":
			return map[string]any{
				"slug":        pubPost.Slug,
				"title":       pubPost.Title,
				"total_lines": len(lines),
				"content":     doc.SliceLines(md, startLine, endLine),
			}, nil
		default:
			return map[string]any{
				"slug":         pubPost.Slug,
				"title":        pubPost.Title,
				"summary":      pubPost.Summary,
				"published_at": pubPost.PublishedAt.Format("2006-01-02"),
				"content":      md,
			}, nil
		}
	default:
		if s.pubSvc == nil {
			return nil, unavailable()
		}
		return nil, fmt.Errorf("unknown public tool: %s", name)
	}
}

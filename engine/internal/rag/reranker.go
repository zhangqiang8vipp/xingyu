package rag

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/security"
)

// Reranker re-scores candidate SearchHits using a cross-encoder (e.g. BAAI/bge-reranker-v2-m3).
type Reranker interface {
	Enabled() bool
	Rerank(ctx context.Context, query string, hits []SearchHit, topN int) ([]SearchHit, error)
}

type OpenAICompatReranker struct {
	baseURL string
	apiKey  string
	model   string
	client  *http.Client
}

func NewOpenAICompatReranker(baseURL, apiKey, model string) *OpenAICompatReranker {
	if model == "" {
		model = "BAAI/bge-reranker-v2-m3"
	}
	return &OpenAICompatReranker{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		model:   model,
		client:  security.NewSSRFSafeClient(12 * time.Second),
	}
}

func (r *OpenAICompatReranker) Enabled() bool {
	return r != nil && r.baseURL != "" && r.apiKey != ""
}

func (r *OpenAICompatReranker) Rerank(ctx context.Context, query string, hits []SearchHit, topN int) ([]SearchHit, error) {
	if !r.Enabled() || len(hits) <= 1 {
		return hits, nil
	}
	const (
		rerankMaxCandidates = 20
		rerankDocMaxRunes   = 1000
	)
	candidates := hits
	if len(candidates) > rerankMaxCandidates {
		candidates = candidates[:rerankMaxCandidates]
	}
	if topN <= 0 || topN > len(candidates) {
		topN = len(candidates)
	}
	docs := make([]string, len(candidates))
	for i, h := range candidates {
		docs[i] = truncateRerankDoc(h.Title+"\n"+h.Snippet, rerankDocMaxRunes)
	}
	body, _ := json.Marshal(map[string]any{
		"model":     r.model,
		"query":     query,
		"documents": docs,
		"top_n":     topN,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.baseURL+"/rerank", bytes.NewReader(body))
	if err != nil {
		return hits, err
	}
	req.Header.Set("Authorization", "Bearer "+r.apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return hits, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return hits, fmt.Errorf("rerank status %d", resp.StatusCode)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	var parsed struct {
		Results []struct {
			Index          int     `json:"index"`
			RelevanceScore float64 `json:"relevance_score"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Results) == 0 {
		return hits, nil
	}
	out := make([]SearchHit, 0, len(parsed.Results))
	for _, res := range parsed.Results {
		if res.Index >= 0 && res.Index < len(candidates) {
			h := candidates[res.Index]
			h.Score = res.RelevanceScore
			out = append(out, h)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out, nil
}

// truncateRerankDoc caps each document sent to the cross-encoder. Rerankers only need the
// opening signal window; sending multi-KB chunks inflates latency and token cost linearly.
func truncateRerankDoc(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes])
}

// ListSessions lists chat sessions owned by the authenticated principal.
func (c *ChatService) ListSessions(ctx context.Context, pc *domain.PrincipalContext) ([]ChatSession, error) {
	var out []ChatSession
	err := c.ragSvc.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, owner_principal_id, scope_mode, scope_id, title, created_at, updated_at
			FROM chat_sessions
			WHERE owner_principal_id = $1
			ORDER BY updated_at DESC LIMIT 50
		`, pc.ActorID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s ChatSession
			if rows.Scan(&s.ID, &s.OwnerPrincipalID, &s.ScopeMode, &s.ScopeID, &s.Title, &s.CreatedAt, &s.UpdatedAt) == nil {
				out = append(out, s)
			}
		}
		return rows.Err()
	})
	return out, err
}

// ListMessages returns chronological chat history for a session owned by the caller.
func (c *ChatService) ListMessages(ctx context.Context, pc *domain.PrincipalContext, sessionID uuid.UUID) ([]ChatMessage, error) {
	var ownerID uuid.UUID
	var out []ChatMessage
	err := c.ragSvc.appPool.WithTenantTx(ctx, pc.TenantID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT owner_principal_id FROM chat_sessions WHERE id = $1`, sessionID).Scan(&ownerID); err != nil {
			return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "chat session not found", nil)
		}
		if ownerID != pc.ActorID {
			return domain.NewError(http.StatusForbidden, domain.ErrForbiddenACL, "cannot access another principal's chat session", nil)
		}
		rows, err := tx.Query(ctx, `
			SELECT id, session_id, role, content, citations, created_at
			FROM chat_messages WHERE session_id = $1 ORDER BY created_at ASC LIMIT 200
		`, sessionID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m ChatMessage
			var citRaw []byte
			if rows.Scan(&m.ID, &m.SessionID, &m.Role, &m.Content, &citRaw, &m.CreatedAt) == nil {
				_ = json.Unmarshal(citRaw, &m.Citations)
				out = append(out, m)
			}
		}
		return rows.Err()
	})
	return out, err
}

// AskStream streams grounded citations and answer tokens via SSE callbacks (supports real OpenAI SSE streaming or extractive chunks).
func (c *ChatService) AskStream(ctx context.Context, pc *domain.PrincipalContext, sessionID uuid.UUID, question string, onCitations func([]ChatCitation), onDelta func(string)) (*ChatMessage, error) {
	return c.AskStreamWithContext(ctx, pc, sessionID, question, nil, onCitations, onDelta)
}

func (c *ChatService) streamLLM(ctx context.Context, question, contextBlock string, onDelta func(string)) error {
	return c.streamLLMWithSystem(ctx, "你是 XINGYU 知识库问答助手。严格仅基于提供的带编号证据回答问题，使用 [1]、[2] 格式标注来源，不得编造未提供的信息。", question, contextBlock, onDelta)
}

func (c *ChatService) streamLLMWithSystem(ctx context.Context, systemPrompt, question, contextBlock string, onDelta func(string)) error {
	payload := map[string]any{
		"model":  c.llmModel,
		"stream": true,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": fmt.Sprintf("参考证据：\n%s\n\n问题：%s", contextBlock, question)},
		},
		"temperature": 0.2,
	}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.llmBaseURL+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.llmAPIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("llm stream status %d", resp.StatusCode)
	}
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(data), &chunk) == nil && len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" {
			onDelta(chunk.Choices[0].Delta.Content)
		}
	}
	return scanner.Err()
}

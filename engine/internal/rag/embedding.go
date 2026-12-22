package rag

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// EmbeddingAdapter abstracts OpenAI / SiliconFlow / OpenRouter / Ollama embedding endpoints.
type EmbeddingAdapter interface {
	Enabled() bool
	ModelID() string
	SpaceID() string
	Dimension() int
	Embed(ctx context.Context, inputs []string) ([][]float32, error)
}

// QueryEmbedder is an optional adapter capability for asymmetric retrieval models (e.g. BGE
// v1.5) whose queries need an instruction prefix while passages stay raw. Embedders that do not
// implement it (and OpenAI-compatible APIs that ignore the role header) keep using Embed.
type QueryEmbedder interface {
	EmbedQuery(ctx context.Context, inputs []string) ([][]float32, error)
}

// OpenAICompatEmbedder calls any OpenAI-compatible /embeddings endpoint using a pooled HTTP transport.
type OpenAICompatEmbedder struct {
	baseURL string
	apiKey  string
	model   string
	space   string
	dim     int
	client  *http.Client
}

func NewOpenAICompatEmbedder(baseURL, apiKey, model, space string, dim int) *OpenAICompatEmbedder {
	tr := &http.Transport{
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     90 * time.Second,
	}
	return &OpenAICompatEmbedder{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		model:   model,
		space:   space,
		dim:     dim,
		client:  &http.Client{Timeout: 30 * time.Second, Transport: tr},
	}
}

func (e *OpenAICompatEmbedder) Enabled() bool   { return e.baseURL != "" }
func (e *OpenAICompatEmbedder) ModelID() string { return e.model }
func (e *OpenAICompatEmbedder) SpaceID() string { return e.space }
func (e *OpenAICompatEmbedder) Dimension() int  { return e.dim }

func (e *OpenAICompatEmbedder) Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	return e.embed(ctx, inputs, "")
}

// EmbedQuery marks the request as a retrieval query so asymmetric local embedders can apply
// their query instruction prefix. Generic OpenAI-compatible providers ignore the extra header.
func (e *OpenAICompatEmbedder) EmbedQuery(ctx context.Context, inputs []string) ([][]float32, error) {
	return e.embed(ctx, inputs, "query")
}

func (e *OpenAICompatEmbedder) embed(ctx context.Context, inputs []string, role string) ([][]float32, error) {
	if !e.Enabled() || len(inputs) == 0 {
		return nil, nil
	}
	payload := map[string]any{
		"model": e.model,
		"input": inputs,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.baseURL+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if role != "" {
		req.Header.Set("X-Xingyu-Embedding-Role", role)
	}
	if e.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+e.apiKey)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("embedding api %d: %s", resp.StatusCode, string(raw))
	}
	var parsed struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([][]float32, len(inputs))
	for _, item := range parsed.Data {
		if item.Index >= 0 && item.Index < len(out) {
			out[item.Index] = item.Embedding
		}
	}
	return out, nil
}

// FormatVector formats a float32 slice into pgvector text literal "[0.1,0.2,...]".
func FormatVector(vec []float32) string {
	var b strings.Builder
	b.Grow(len(vec) * 10)
	b.WriteByte('[')
	for i, v := range vec {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(v), 'f', 6, 32))
	}
	b.WriteByte(']')
	return b.String()
}

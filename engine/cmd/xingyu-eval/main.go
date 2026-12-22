// Command xingyu-eval replays a JSON retrieval evaluation set against a live XINGYU MCP
// endpoint and checks Top1 document id + ast_path anchor for every case.
package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type evalCase struct {
	ID                  string   `json:"id"`
	Query               string   `json:"query"`
	Category            string   `json:"category"`
	AcceptedDocIDs      []string `json:"accepted_doc_ids"`
	ExpectedASTContains string   `json:"expected_ast_contains"`
	Note                string   `json:"note,omitempty"`
}

type evalFile struct {
	Version     int        `json:"version"`
	Description string     `json:"description"`
	Cases       []evalCase `json:"cases"`
}

type rpcRequest struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      int            `json:"id"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params"`
}

type rpcResponse struct {
	Result *struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"result"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type hit struct {
	DocumentID string  `json:"document_id"`
	ChunkID    string  `json:"chunk_id"`
	Title      string  `json:"title"`
	ASTPath    string  `json:"ast_path"`
	Score      float64 `json:"score"`
}

type searchPayload struct {
	Hits []hit `json:"hits"`
}

type caseReport struct {
	ID           string  `json:"id"`
	Query        string  `json:"query"`
	Category     string  `json:"category"`
	Pass         bool    `json:"pass"`
	Top1DocID    string  `json:"top1_doc_id"`
	Top1Title    string  `json:"top1_title"`
	Top1ASTPath  string  `json:"top1_ast_path"`
	Top1Score    float64 `json:"top1_score"`
	LatencyMs    int64   `json:"latency_ms"`
	ResponseChar int     `json:"response_chars"`
	Error        string  `json:"error,omitempty"`
}

type report struct {
	StartedAt string       `json:"started_at"`
	Endpoint  string       `json:"endpoint"`
	Passed    int          `json:"passed"`
	Failed    int          `json:"failed"`
	Cases     []caseReport `json:"cases"`
}

func main() {
	casesPath := flag.String("cases", filepath.Join("docs", "eval", "retrieval-eval.json"), "path to eval cases JSON")
	endpoint := flag.String("url", "https://mcp.zhangwansen.click/mcp", "MCP HTTP endpoint")
	token := flag.String("token", os.Getenv("XINGYU_TOKEN"), "bearer token (or set XINGYU_TOKEN)")
	headerFile := flag.String("header-file", "", "optional curl-style header file containing Authorization")
	resolve := flag.String("resolve", "", "optional host:port:ip override, like curl --connect-to")
	jsonOut := flag.String("json-out", "", "optional path to write JSON report")
	timeout := flag.Duration("timeout", 30*time.Second, "per-request timeout")
	flag.Parse()

	cases, err := loadCases(*casesPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load cases: %v\n", err)
		os.Exit(2)
	}
	authHeader, err := resolveAuth(*token, *headerFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "auth: %v\n", err)
		os.Exit(2)
	}
	client, err := buildClient(clientOptions{endpoint: *endpoint, resolve: *resolve, timeout: *timeout})
	if err != nil {
		fmt.Fprintf(os.Stderr, "client: %v\n", err)
		os.Exit(2)
	}

	rep := report{StartedAt: time.Now().Format(time.RFC3339), Endpoint: *endpoint}
	for i, tc := range cases.Cases {
		cr := runCase(client, *endpoint, authHeader, 100+i, tc)
		if cr.Pass {
			rep.Passed++
		} else {
			rep.Failed++
		}
		rep.Cases = append(rep.Cases, cr)
		status := "PASS"
		if !cr.Pass {
			status = "FAIL"
		}
		if cr.Error != "" {
			fmt.Printf("%-4s %-30s %-32s err=%s\n", status, tc.ID, tc.Query, cr.Error)
			continue
		}
		fmt.Printf("%-4s %-30s %-32s %5dms %5dch top1=%s :: %s\n", status, tc.ID, tc.Query, cr.LatencyMs, cr.ResponseChar, cr.Top1Title, cr.Top1ASTPath)
	}
	fmt.Printf("\nSummary: %d passed, %d failed, total %d\n", rep.Passed, rep.Failed, len(rep.Cases))
	if *jsonOut != "" {
		b, _ := json.MarshalIndent(rep, "", "  ")
		if err := os.WriteFile(*jsonOut, b, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write report: %v\n", err)
		}
	}
	if rep.Failed > 0 {
		os.Exit(1)
	}
}

func loadCases(path string) (*evalFile, error) {
	candidates := []string{path}
	if path == filepath.Join("docs", "eval", "retrieval-eval.json") {
		candidates = append(candidates, filepath.Join("..", "docs", "eval", "retrieval-eval.json"))
	}
	var raw []byte
	var err error
	for _, p := range candidates {
		raw, err = os.ReadFile(p)
		if err == nil {
			break
		}
	}
	if err != nil {
		return nil, err
	}
	var ef evalFile
	if err := json.Unmarshal(raw, &ef); err != nil {
		return nil, err
	}
	if len(ef.Cases) == 0 {
		return nil, fmt.Errorf("no cases in %s", path)
	}
	return &ef, nil
}

func resolveAuth(token, headerFile string) (string, error) {
	if strings.TrimSpace(token) != "" {
		return "Bearer " + strings.TrimSpace(token), nil
	}
	if headerFile == "" {
		return "", fmt.Errorf("pass -token, XINGYU_TOKEN, or -header-file")
	}
	raw, err := os.ReadFile(headerFile)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		i := strings.IndexByte(line, ':')
		if i <= 0 {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(line[:i]), "Authorization") {
			return strings.TrimSpace(line[i+1:]), nil
		}
	}
	return "", fmt.Errorf("no Authorization header in %s", headerFile)
}

type clientOptions struct {
	endpoint string
	resolve  string
	timeout  time.Duration
}

func buildClient(o clientOptions) (*http.Client, error) {
	u, err := url.Parse(o.endpoint)
	if err != nil {
		return nil, err
	}
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: o.timeout,
	}
	tr.TLSClientConfig.ServerName = u.Hostname()
	if strings.TrimSpace(o.resolve) != "" {
		parts := strings.Split(o.resolve, ":")
		if len(parts) == 3 {
			host, port, ip := parts[0], parts[1], parts[2]
			dialer := &net.Dialer{Timeout: 10 * time.Second}
			tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				if h, p, err := net.SplitHostPort(addr); err == nil && strings.EqualFold(h, host) {
					addr = net.JoinHostPort(ip, p)
				}
				return dialer.DialContext(ctx, network, addr)
			}
			_ = port
		}
	}
	return &http.Client{Transport: tr, Timeout: o.timeout}, nil
}

func runCase(client *http.Client, endpoint, authHeader string, id int, tc evalCase) caseReport {
	cr := caseReport{ID: tc.ID, Query: tc.Query, Category: tc.Category}
	reqBody := rpcRequest{
		JSONRPC: "2.0",
		ID:      id,
		Method:  "tools/call",
		Params: map[string]any{
			"name": "knowledge_search",
			"arguments": map[string]any{
				"query":  tc.Query,
				"top_k":  5,
				"detail": "auto",
			},
		},
	}
	b, _ := json.Marshal(reqBody)
	httpReq, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		cr.Error = err.Error()
		return cr
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", authHeader)
	start := time.Now()
	resp, err := client.Do(httpReq)
	cr.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		cr.Error = err.Error()
		return cr
	}
	defer resp.Body.Close()
	var rpc rpcResponse
	if err := json.NewDecoder(resp.Body).Decode(&rpc); err != nil {
		cr.Error = fmt.Sprintf("HTTP %d decode: %v", resp.StatusCode, err)
		return cr
	}
	if resp.StatusCode != http.StatusOK {
		cr.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return cr
	}
	if rpc.Error != nil {
		cr.Error = fmt.Sprintf("rpc error %d: %s", rpc.Error.Code, rpc.Error.Message)
		return cr
	}
	if rpc.Result == nil || len(rpc.Result.Content) == 0 {
		cr.Error = "empty MCP result"
		return cr
	}
	text := rpc.Result.Content[0].Text
	cr.ResponseChar = len([]rune(text))
	var payload searchPayload
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		cr.Error = "decode search payload: " + err.Error()
		return cr
	}
	if len(payload.Hits) == 0 {
		cr.Error = "no hits"
		return cr
	}
	top := payload.Hits[0]
	cr.Top1DocID = top.DocumentID
	cr.Top1Title = top.Title
	cr.Top1ASTPath = top.ASTPath
	cr.Top1Score = top.Score
	if len(tc.AcceptedDocIDs) > 0 && !contains(tc.AcceptedDocIDs, top.DocumentID) {
		cr.Error = fmt.Sprintf("top1 doc %s not in accepted %v", top.DocumentID, tc.AcceptedDocIDs)
		return cr
	}
	if tc.ExpectedASTContains != "" && !strings.Contains(top.ASTPath, tc.ExpectedASTContains) {
		cr.Error = fmt.Sprintf("ast_path %q missing %q", top.ASTPath, tc.ExpectedASTContains)
		return cr
	}
	cr.Pass = true
	return cr
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

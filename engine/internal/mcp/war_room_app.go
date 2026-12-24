package mcp

import (
	_ "embed"
	"encoding/json"
	"net/url"
	"os"
	"strings"
)

const (
	warRoomWatchAppURI  = "ui://xingyu/war-room-watch.html"
	warRoomWatchAppMIME = "text/html;profile=mcp-app"
)

//go:embed war_room_app.html
var warRoomWatchAppHTML string

func normalizeOrigin(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return ""
	}
	u, err := url.Parse(v)
	if err != nil || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && !(scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost")) {
		return ""
	}
	return scheme + "://" + u.Host
}

// warRoomWatchConnectDomains 从服务端 publicBaseURL 与环境变量动态生成 MCP App CSP connectDomains。
// 支持 XINGYU_MCP_APP_CONNECT_DOMAINS（逗号分隔）与 XINGYU_PUBLIC_BASE_URL / PUBLIC_BASE_URL；未配置时回退默认线上域名。
func (s *Server) warRoomWatchConnectDomains() []string {
	seen := map[string]bool{}
	out := make([]string, 0, 4)
	add := func(raw string) {
		origin := normalizeOrigin(raw)
		if origin == "" || seen[origin] {
			return
		}
		seen[origin] = true
		out = append(out, origin)
	}
	if s != nil {
		add(s.publicBaseURL)
	}
	for _, envName := range []string{"XINGYU_PUBLIC_BASE_URL", "PUBLIC_BASE_URL"} {
		add(os.Getenv(envName))
	}
	if extra := strings.TrimSpace(os.Getenv("XINGYU_MCP_APP_CONNECT_DOMAINS")); extra != "" {
		for _, part := range strings.Split(extra, ",") {
			add(part)
		}
	}
	if len(out) == 0 {
		out = append(out, "https://zhangwansen.click", "https://mcp.zhangwansen.click")
	}
	return out
}

func (s *Server) warRoomWatchAppResourceEntry() map[string]any {
	return map[string]any{
		"uri":         warRoomWatchAppURI,
		"name":        "XINGYU War Room Watch (MCP App)",
		"description": "Self-contained doorbell workbench listening to XINGYU SSE (?room=&for_agent=) and waking the host conversation via ui/message with 2s coalescing and auto-stop on room close.",
		"mimeType":    warRoomWatchAppMIME,
		"_meta": map[string]any{
			"ui": map[string]any{
				"prefersBorder": true,
				"csp": map[string]any{
					"connectDomains": s.warRoomWatchConnectDomains(),
				},
			},
		},
	}
}

func (s *Server) readWarRoomWatchAppResource(id json.RawMessage) RPCResponse {
	return RPCResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result: map[string]any{
			"contents": []map[string]any{{
				"uri":      warRoomWatchAppURI,
				"mimeType": warRoomWatchAppMIME,
				"text":     warRoomWatchAppHTML,
				"_meta": map[string]any{
					"ui": map[string]any{
						"prefersBorder": true,
						"csp": map[string]any{
							"connectDomains": s.warRoomWatchConnectDomains(),
						},
					},
				},
			}},
		},
	}
}

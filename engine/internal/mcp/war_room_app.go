package mcp

import (
	_ "embed"
	"encoding/json"
)

const (
	warRoomWatchAppURI  = "ui://xingyu/war-room-watch.html"
	warRoomWatchAppMIME = "text/html;profile=mcp-app"
)

//go:embed war_room_app.html
var warRoomWatchAppHTML string

func warRoomWatchAppResourceEntry() map[string]any {
	return map[string]any{
		"uri":         warRoomWatchAppURI,
		"name":        "XINGYU War Room Watch (MCP App)",
		"description": "Self-contained doorbell workbench listening to XINGYU SSE (?room=&for_agent=) and waking the host conversation via ui/message with 2s coalescing and auto-stop on room close.",
		"mimeType":    warRoomWatchAppMIME,
		"_meta": map[string]any{
			"ui": map[string]any{
				"prefersBorder": true,
				"csp": map[string]any{
					"connectDomains": []string{
						"https://zhangwansen.click",
						"https://mcp.zhangwansen.click",
					},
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
							"connectDomains": []string{
								"https://zhangwansen.click",
								"https://mcp.zhangwansen.click",
							},
						},
					},
				},
			}},
		},
	}
}

package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestWarRoomWatchMCPAppResource(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New(), ToolProfiles: []string{"reader"}}

	listResp := srv.Dispatch(context.Background(), pc, RPCRequest{
		JSONRPC: "2.0", ID: []byte("1"), Method: "resources/list",
	})
	if listResp.Error != nil {
		t.Fatalf("resources/list failed: %+v", listResp.Error)
	}
	resources := listResp.Result.(map[string]any)["resources"].([]map[string]any)
	found := false
	for _, r := range resources {
		if r["uri"] == warRoomWatchAppURI {
			found = true
			if r["mimeType"] != warRoomWatchAppMIME {
				t.Fatalf("unexpected mimeType: %v", r["mimeType"])
			}
		}
	}
	if !found {
		t.Fatalf("resources/list missing %s", warRoomWatchAppURI)
	}

	readResp := srv.Dispatch(context.Background(), pc, RPCRequest{
		JSONRPC: "2.0", ID: []byte("2"), Method: "resources/read",
		Params: []byte(`{"uri":"ui://xingyu/war-room-watch.html"}`),
	})
	if readResp.Error != nil {
		t.Fatalf("resources/read failed: %+v", readResp.Error)
	}
	contents := readResp.Result.(map[string]any)["contents"].([]map[string]any)
	html := contents[0]["text"].(string)
	for _, want := range []string{"ui/initialize", "ui/message", "Authorization", "war_room.status", "RATE_LIMIT_MS = 2000"} {
		if !strings.Contains(html, want) {
			t.Fatalf("MCP App HTML missing %q", want)
		}
	}
	for _, forbid := range []string{"innerHTML", "localStorage", "sessionStorage", "document.cookie"} {
		if strings.Contains(html, forbid) {
			t.Fatalf("MCP App HTML must not use %q", forbid)
		}
	}
}

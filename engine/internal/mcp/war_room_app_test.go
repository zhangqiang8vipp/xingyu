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
	for _, want := range []string{"ui/initialize", "ui/message", "Authorization", "Last-Event-ID", "lastEventId", "war_room.status", "RATE_LIMIT_MS = 2000", "parseRoomList", "isAddressedDirectly", "isSingleRoomMode", "deriveRoomsURL", "discoverActiveRooms", "conversation.member", "discoveredRooms", "switchboardMode", "isSwitchboardActive", "formatRecipients", "请勿在本窗口拉取全文", "https://mcp.zhangwansen.click/api/v1/events/stream"} {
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

func TestWarRoomWatchConnectDomainsConfig(t *testing.T) {
	t.Setenv("XINGYU_PUBLIC_BASE_URL", "")
	t.Setenv("PUBLIC_BASE_URL", "")
	t.Setenv("XINGYU_MCP_APP_CONNECT_DOMAINS", "")

	defSrv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	def := defSrv.warRoomWatchConnectDomains()
	if len(def) != 2 || def[0] != "https://zhangwansen.click" {
		t.Fatalf("unexpected default domains: %#v", def)
	}

	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil)
	srv.SetPublicBaseURL("https://kb.corp.example/api/engine")
	t.Setenv("XINGYU_MCP_APP_CONNECT_DOMAINS", "https://sse.corp.example/stream, http://evil.example, http://127.0.0.1:8080/x, https://kb.corp.example")
	got := srv.warRoomWatchConnectDomains()
	want := []string{"https://kb.corp.example", "https://sse.corp.example", "http://127.0.0.1:8080"}
	if len(got) != len(want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got[%d] = %q, want %q (%#v)", i, got[i], want[i], got)
		}
	}
}

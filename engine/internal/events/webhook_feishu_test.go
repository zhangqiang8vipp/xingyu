package events

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func TestIsFeishuBotWebhook(t *testing.T) {
	if !IsFeishuBotWebhook("https://open.feishu.cn/open-apis/bot/v2/hook/abc-123") {
		t.Fatal("expected feishu hook to match")
	}
	if !IsFeishuBotWebhook("https://open.larksuite.com/open-apis/bot/v2/hook/xyz-456") {
		t.Fatal("expected lark hook to match")
	}
	for _, u := range []string{
		"http://open.feishu.cn/open-apis/bot/v2/hook/abc",
		"https://example.com/open-apis/bot/v2/hook/abc",
		"https://open.feishu.cn/other",
	} {
		if IsFeishuBotWebhook(u) {
			t.Fatalf("unexpected match for %q", u)
		}
	}
}

func TestFormatWebhookBodyFeishuVsGeneric(t *testing.T) {
	env := domain.EventEnvelope{
		EventType: "war_room.mention",
		Payload: map[string]any{
			"room":         "TrustmoreVulnerabilityFix",
			"from_agent":   "doubao-app",
			"to_agents":    []string{"agy-app", "workbuddy-app"},
			"kind":         "review",
			"message_id":   "msg-001",
			"body_preview": "SHA256 verified, ready to close.",
		},
	}
	feishuRaw, err := formatWebhookBody("https://open.feishu.cn/open-apis/bot/v2/hook/demo", env)
	if err != nil {
		t.Fatal(err)
	}
	var feishu map[string]any
	if err := json.Unmarshal(feishuRaw, &feishu); err != nil {
		t.Fatal(err)
	}
	if feishu["msg_type"] != "text" {
		t.Fatalf("expected msg_type=text, got %#v", feishu)
	}
	text := feishu["content"].(map[string]any)["text"].(string)
	for _, want := range []string{"[XINGYU]", "#TrustmoreVulnerabilityFix", "doubao-app", "@agy-app", "@workbuddy-app", "SHA256 verified", "msg-001"} {
		if !strings.Contains(text, want) {
			t.Fatalf("feishu text missing %q: %q", want, text)
		}
	}
	genericRaw, err := formatWebhookBody("https://example.com/webhook", env)
	if err != nil {
		t.Fatal(err)
	}
	var generic domain.EventEnvelope
	if err := json.Unmarshal(genericRaw, &generic); err != nil {
		t.Fatal(err)
	}
	if generic.EventType != "war_room.mention" {
		t.Fatalf("generic envelope mismatch: %#v", generic)
	}
}

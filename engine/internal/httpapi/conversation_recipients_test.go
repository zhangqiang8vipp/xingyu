package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestParseConversationRecipients(t *testing.T) {
	one, many, err := parseConversationRecipients(" @Claude ", []string{"Codex", "@claude", "", "  "})
	if err != nil {
		t.Fatalf("valid recipients rejected: %v", err)
	}
	if one != "claude" {
		t.Fatalf("to_agent = %q, want claude", one)
	}
	if len(many) != 2 || many[0] != "codex" || many[1] != "claude" {
		t.Fatalf("to_agents = %#v, want [codex claude] (dedupe happens in resolveRoomRecipients)", many)
	}
	if _, _, err := parseConversationRecipients("a b", nil); err == nil {
		t.Fatal("to_agent with whitespace must be rejected")
	} else if ae, ok := err.(*domain.AppError); !ok || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "to_agent must be an agent handle" {
		t.Fatalf("to_agent error = %v, want 400 to_agent must be an agent handle", err)
	}
	if _, _, err := parseConversationRecipients("", []string{"ok", "a b"}); err == nil {
		t.Fatal("to_agents with whitespace must be rejected")
	} else if ae, ok := err.(*domain.AppError); !ok || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "to_agents must be an agent handle" {
		t.Fatalf("to_agents error = %v, want 400 to_agents must be an agent handle", err)
	}
}

func TestPostConversationMessageRejectsBadRecipients(t *testing.T) {
	r := &Router{}
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		Scopes:       map[string]bool{"knowledge:read": true},
		ToolProfiles: []string{"writer"},
		RequestID:    "req-test",
	}
	over := strings.Repeat("a", conversationAgentHandleMaxBytes+1)
	cases := []struct {
		name    string
		raw     string
		wantMsg string
	}{
		{"to_agent whitespace", `{"body":"hi","to_agent":"a b"}`, "to_agent must be an agent handle"},
		{"to_agent bare at", `{"body":"hi","to_agent":"@"}`, "to_agent must be an agent handle"},
		{"to_agent overlong", `{"body":"hi","to_agent":"` + over + `"}`, "to_agent must be an agent handle"},
		{"to_agents whitespace", `{"body":"hi","to_agents":["ok","a b"]}`, "to_agents must be an agent handle"},
		{"to_agents bare at", `{"body":"hi","to_agents":["@"]}`, "to_agents must be an agent handle"},
		{"to_agents overlong", `{"body":"hi","to_agents":["` + over + `"]}`, "to_agents must be an agent handle"},
		{"to_agent before to_agents", `{"body":"hi","to_agent":"a b","to_agents":["@"]}`, "to_agent must be an agent handle"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/"+uuid.NewString()+"/messages", strings.NewReader(tc.raw))
		req.SetPathValue("id", uuid.NewString())
		rec := httptest.NewRecorder()
		r.postConversationMessage(rec, req, pc)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400 (%s)", tc.name, rec.Code, rec.Body.String())
		}
		var out struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: decode body: %v", tc.name, err)
		}
		if out.Error.Message != tc.wantMsg {
			t.Fatalf("%s: message = %q, want %q", tc.name, out.Error.Message, tc.wantMsg)
		}
	}
}

package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func conversationMemberTestPC() *domain.PrincipalContext {
	return &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		Scopes:       map[string]bool{"knowledge:read": true, "knowledge:write": true},
		ToolProfiles: []string{"writer"},
		RequestID:    "req-test",
	}
}

func TestCreateConversationRejectsInvalidMembers(t *testing.T) {
	over := strings.Repeat("a", conversationAgentHandleMaxBytes+1)
	pc := conversationMemberTestPC()
	cases := []struct {
		name string
		body string
	}{
		{"overlong agent handle", `{"kind":"group","members":[{"type":"agent","id":"` + over + `"}]}`},
		{"agent handle with space", `{"kind":"group","members":[{"type":"agent","id":"a b"}]}`},
		{"agent handle bare at", `{"kind":"group","members":[{"type":"agent","id":"@"}]}`},
		{"unknown member type", `{"kind":"group","members":[{"type":"bot","id":"claude"}]}`},
		{"empty member id", `{"kind":"group","members":[{"type":"agent","id":"  "}]}`},
		{"member_ids overlong agent", `{"kind":"group","member_ids":["agent:` + over + `"]}`},
		{"member_ids control agent", `{"kind":"group","member_ids":["agent:cl\u0001aude"]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &Router{}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			r.createConversation(rec, req, pc)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid member") {
				t.Fatalf("createConversation(%s) = %d %s, want 400 invalid member", tc.body, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestAddConversationMembersRejectsInvalidEntries(t *testing.T) {
	over := strings.Repeat("a", conversationAgentHandleMaxBytes+1)
	pc := conversationMemberTestPC()
	cases := []struct {
		name string
		body string
		want string
	}{
		{"overlong", `{"members":[{"type":"agent","id":"` + over + `"}]}`, "invalid member"},
		{"space in handle", `{"members":[{"type":"agent","id":"a b"}]}`, "invalid member"},
		{"unknown type", `{"members":[{"type":"bot","id":"claude"}]}`, "invalid member"},
		{"bad member_type shorthand", `{"member_type":"bot","member_id":"claude"}`, "member_type must be human or agent"},
		{"shorthand overlong", `{"member_id":"` + over + `"}`, "invalid member"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/x/members", strings.NewReader(tc.body))
			req.SetPathValue("id", uuid.NewString())
			(&Router{}).addConversationMembers(rec, req, pc)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("addConversationMembers(%s) = %d %s, want 400 containing %q", tc.body, rec.Code, rec.Body.String(), tc.want)
			}
		})
	}
}

func TestRemoveConversationMemberRejectsInvalidAgentHandle(t *testing.T) {
	pc := conversationMemberTestPC()
	for _, memberID := range []string{strings.Repeat("a", conversationAgentHandleMaxBytes+1), "a b", "\u0001"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/conversations/x/members/y", nil)
		req.SetPathValue("id", uuid.NewString())
		req.SetPathValue("memberID", memberID)
		(&Router{}).removeConversationMember(rec, req, pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid member id") {
			t.Fatalf("removeConversationMember(%q) = %d %s, want 400 invalid member id", memberID, rec.Code, rec.Body.String())
		}
	}
}

package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const validHumanUUID = "11111111-1111-4111-8111-111111111111"

func TestCreateConversationRejectsInvalidHumanMembers(t *testing.T) {
	pc := conversationMemberTestPC()
	cases := []struct {
		name string
		body string
	}{
		{"member human not uuid", `{"kind":"group","members":[{"type":"human","id":"not-a-uuid"}]}`},
		{"member human nil uuid", `{"kind":"group","members":[{"type":"human","id":"00000000-0000-0000-0000-000000000000"}]}`},
		{"member_ids bare not uuid", `{"kind":"group","member_ids":["not-a-uuid"]}`},
		{"member_ids human not uuid", `{"kind":"group","member_ids":["human:1234"]}`},
		{"dm human not uuid", `{"kind":"dm","members":[{"type":"human","id":"bob"}]}`},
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
	// A canonical human uuid passes validation and only then reaches the (nil) service layer.
	for _, body := range []string{
		`{"kind":"group","members":[{"type":"human","id":"` + validHumanUUID + `"}]}`,
		`{"kind":"group","member_ids":["human:` + validHumanUUID + `"]}`,
		`{"kind":"group","member_ids":["` + validHumanUUID + `"]}`,
	} {
		func() {
			defer func() { _ = recover() }()
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations", strings.NewReader(body))
			(&Router{}).createConversation(rec, req, pc)
			if rec.Code == http.StatusBadRequest && strings.Contains(rec.Body.String(), "invalid member") {
				t.Fatalf("createConversation(%s) wrongly rejected a valid human uuid: %s", body, rec.Body.String())
			}
		}()
	}
}

func TestAddConversationMembersRejectsInvalidHumanMembers(t *testing.T) {
	pc := conversationMemberTestPC()
	cases := []struct {
		name string
		body string
	}{
		{"member human not uuid", `{"members":[{"type":"human","id":"not-a-uuid"}]}`},
		{"member human nil uuid", `{"members":[{"type":"human","id":"00000000-0000-0000-0000-000000000000"}]}`},
		{"shorthand human not uuid", `{"member_type":"human","member_id":"bob"}`},
		{"members mixed one invalid", `{"members":[{"type":"agent","id":"claude"},{"type":"human","id":"1234"}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/x/members", strings.NewReader(tc.body))
			req.SetPathValue("id", uuid.NewString())
			(&Router{}).addConversationMembers(rec, req, pc)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid member") {
				t.Fatalf("addConversationMembers(%s) = %d %s, want 400 invalid member", tc.body, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestMemberPathHandlersRejectInvalidHumanIDs(t *testing.T) {
	pc := conversationMemberTestPC()
	invalidIDs := []string{"1234", "bob", "00000000-0000-0000-0000-000000000000"}
	for _, id := range invalidIDs {
		t.Run("remove human "+id, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodDelete, "/api/v1/conversations/x/members/"+id+"?type=human", nil)
			req.SetPathValue("id", uuid.NewString())
			req.SetPathValue("memberID", id)
			(&Router{}).removeConversationMember(rec, req, pc)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid member id") {
				t.Fatalf("removeConversationMember(%q) = %d %s, want 400 invalid member id", id, rec.Code, rec.Body.String())
			}
		})
		t.Run("change role human "+id, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPatch, "/api/v1/conversations/x/members/"+id+"?type=human", strings.NewReader(`{"role":"admin"}`))
			req.SetPathValue("id", uuid.NewString())
			req.SetPathValue("memberID", id)
			(&Router{}).changeConversationMemberRole(rec, req, pc)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid member id") {
				t.Fatalf("changeConversationMemberRole(%q) = %d %s, want 400 invalid member id", id, rec.Code, rec.Body.String())
			}
		})
		t.Run("transfer owner "+id, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/x/transfer-owner", strings.NewReader(`{"member_id":"`+id+`"}`))
			req.SetPathValue("id", uuid.NewString())
			(&Router{}).transferConversationOwner(rec, req, pc)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid member id") {
				t.Fatalf("transferConversationOwner(%q) = %d %s, want 400 invalid member id", id, rec.Code, rec.Body.String())
			}
		})
	}
	t.Run("transfer owner empty", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/x/transfer-owner", strings.NewReader(`{"member_id":"  "}`))
		req.SetPathValue("id", uuid.NewString())
		(&Router{}).transferConversationOwner(rec, req, pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "member_id is required") {
			t.Fatalf("transferConversationOwner(empty) = %d %s, want 400 member_id is required", rec.Code, rec.Body.String())
		}
	})
	// A valid human uuid gets past validation and only then reaches the (nil) service layer.
	t.Run("valid human uuid reaches service layer", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			call func(rec *httptest.ResponseRecorder, req *http.Request)
		}{
			{"remove", func(rec *httptest.ResponseRecorder, req *http.Request) {
				(&Router{}).removeConversationMember(rec, req, pc)
			}},
			{"change role", func(rec *httptest.ResponseRecorder, req *http.Request) {
				(&Router{}).changeConversationMemberRole(rec, req, pc)
			}},
			{"transfer owner", func(rec *httptest.ResponseRecorder, req *http.Request) {
				(&Router{}).transferConversationOwner(rec, req, pc)
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				defer func() { _ = recover() }()
				rec := httptest.NewRecorder()
				var req *http.Request
				switch tc.name {
				case "remove":
					req = httptest.NewRequest(http.MethodDelete, "/api/v1/conversations/x/members/"+validHumanUUID+"?type=human", nil)
				case "change role":
					req = httptest.NewRequest(http.MethodPatch, "/api/v1/conversations/x/members/"+validHumanUUID+"?type=human", strings.NewReader(`{"role":"admin"}`))
				default:
					req = httptest.NewRequest(http.MethodPost, "/api/v1/conversations/x/transfer-owner", strings.NewReader(`{"member_id":"`+validHumanUUID+`"}`))
				}
				req.SetPathValue("id", uuid.NewString())
				req.SetPathValue("memberID", validHumanUUID)
				tc.call(rec, req)
				if rec.Code == http.StatusBadRequest && strings.Contains(rec.Body.String(), "invalid member id") {
					t.Fatalf("%s wrongly rejected a valid human uuid: %s", tc.name, rec.Body.String())
				}
			})
		}
	})
}

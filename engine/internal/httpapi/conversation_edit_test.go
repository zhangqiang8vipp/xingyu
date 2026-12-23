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

func TestNormalizeEditedMessageBody(t *testing.T) {
	body, err := normalizeEditedMessageBody("  hello edited  \n")
	if err != nil || body != "hello edited" {
		t.Fatalf("trim edit body = (%q, %v), want %q", body, err, "hello edited")
	}
	if _, err := normalizeEditedMessageBody("   \n\t "); err == nil {
		t.Fatal("blank body must be rejected")
	} else if ae, ok := err.(*domain.AppError); !ok || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "body is required" {
		t.Fatalf("blank body error = %v, want 400 body is required", err)
	}
	exact := strings.Repeat("a", 64000)
	if got, err := normalizeEditedMessageBody(exact); err != nil || got != exact {
		t.Fatalf("64000-byte body rejected: len=%d err=%v", len(got), err)
	}
	if _, err := normalizeEditedMessageBody(exact + "a"); err == nil {
		t.Fatal("64001-byte body must be rejected")
	} else if ae, ok := err.(*domain.AppError); !ok || ae.HTTPStatus != http.StatusBadRequest || ae.Message != "body too long" {
		t.Fatalf("too long error = %v, want 400 body too long", err)
	}
}

func TestEditConversationMessageRequiresWriter(t *testing.T) {
	r := &Router{}
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/conversations/"+uuid.NewString()+"/messages/"+uuid.NewString(), strings.NewReader(`{"body":"x"}`))
	req.SetPathValue("id", uuid.NewString())
	req.SetPathValue("messageID", uuid.NewString())
	rec := httptest.NewRecorder()
	pc := &domain.PrincipalContext{
		TenantID:  uuid.New(),
		ActorID:   uuid.New(),
		Scopes:    map[string]bool{"knowledge:read": true},
		RequestID: "req-test",
	}
	r.editConversationMessage(rec, req, pc)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reader profile status = %d, want 403", rec.Code)
	}
	var out struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if out.Error.Code != domain.ErrScopeInsufficient || out.Error.Message != "writer profile required" {
		t.Fatalf("error body = %+v", out.Error)
	}
}

func TestEditConversationMessageRejectsBadInput(t *testing.T) {
	r := &Router{}
	pc := &domain.PrincipalContext{
		TenantID:     uuid.New(),
		ActorID:      uuid.New(),
		Scopes:       map[string]bool{"knowledge:read": true},
		ToolProfiles: []string{"writer"},
		RequestID:    "req-test",
	}
	cases := []struct {
		name      string
		messageID string
		raw       string
		wantMsg   string
	}{
		{"invalid message id", "not-a-uuid", `{"body":"x"}`, "invalid message id"},
		{"invalid json", uuid.NewString(), `{`, "invalid JSON"},
		{"empty body", uuid.NewString(), `{}`, "body is required"},
		{"blank body", uuid.NewString(), `{"body":"   "}`, "body is required"},
		{"too long", uuid.NewString(), `{"body":"` + strings.Repeat("a", 64001) + `"}`, "body too long"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/conversations/"+uuid.NewString()+"/messages/"+tc.messageID, strings.NewReader(tc.raw))
		req.SetPathValue("id", uuid.NewString())
		req.SetPathValue("messageID", tc.messageID)
		rec := httptest.NewRecorder()
		r.editConversationMessage(rec, req, pc)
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

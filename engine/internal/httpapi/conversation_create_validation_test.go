package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestCreateConversationRejectsMalformedProjectAndTitle(t *testing.T) {
	pc := conversationMemberTestPC()
	cases := []struct {
		name string
		body string
		want string
	}{
		{"non-uuid project_id", `{"kind":"group","project_id":"not-a-uuid"}`, "project_id must be a uuid"},
		{"nil project_id", `{"kind":"group","project_id":"00000000-0000-0000-0000-000000000000"}`, "project_id must be a uuid"},
		{"overlong title", `{"kind":"group","title":"` + strings.Repeat("长", 81) + `"}`, "title too long"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations", strings.NewReader(tc.body))
			(&Router{}).createConversation(rec, req, pc)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("createConversation(%s) = %d %s, want 400 containing %q", tc.body, rec.Code, rec.Body.String(), tc.want)
			}
		})
	}
	// Valid project_id and a title at the 80-rune boundary must reach the DB layer (nil pool -> panic-free failure), not a 400.
	valid := []string{
		`{"kind":"group","project_id":"` + uuid.NewString() + `"}`,
		`{"kind":"group","title":"` + strings.Repeat("长", 80) + `"}`,
	}
	for _, body := range valid {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations", strings.NewReader(body))
		func() {
			defer func() {
				// A nil Router has no service layer, so reaching the DB stage panics; recover and only assert the request was not rejected at validation.
				_ = recover()
				if rec.Code == http.StatusBadRequest && strings.Contains(rec.Body.String(), "project_id must be a uuid") {
					t.Fatalf("createConversation(%s) unexpectedly rejected project_id", body)
				}
				if rec.Code == http.StatusBadRequest && strings.Contains(rec.Body.String(), "title too long") {
					t.Fatalf("createConversation(%s) unexpectedly rejected title", body)
				}
			}()
			(&Router{}).createConversation(rec, req, pc)
		}()
	}
}

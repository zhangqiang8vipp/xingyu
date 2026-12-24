package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

type optionalBodyProbe struct {
	MessageID string `json:"message_id"`
}

func TestDecodeOptionalJSONBody(t *testing.T) {
	long := `{"message_id":"` + strings.Repeat("x", optionalJSONBodyDefaultBytes) + `"}`

	cases := []struct {
		name    string
		body    string
		nilBody bool
		wantID  string
		wantMsg string // AppError message; empty means success
	}{
		{"nil reader", "", true, "", ""},
		{"empty body", "", false, "", ""},
		{"whitespace body", " \n\t ", false, "", ""},
		{"empty object", `{}`, false, "", ""},
		{"json null", `null`, false, "", ""},
		{"valid payload", `{"message_id":"m-1"}`, false, "m-1", ""},
		{"malformed json", `{"message_id":`, false, "", "invalid JSON"},
		{"array json", `["x"]`, false, "", "invalid JSON"},
		{"string json", `"x"`, false, "", "invalid JSON"},
		{"number json", `42`, false, "", "invalid JSON"},
		{"wrong field type", `{"message_id":123}`, false, "", "invalid JSON"},
		{"trailing garbage", `{"message_id":"m"} x`, false, "", "invalid JSON"},
		{"oversized body", long, false, "", "request body too large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var dst optionalBodyProbe
			var err error
			if tc.nilBody {
				err = decodeOptionalJSONBody(nil, optionalJSONBodyDefaultBytes, &dst)
			} else {
				err = decodeOptionalJSONBody(strings.NewReader(tc.body), optionalJSONBodyDefaultBytes, &dst)
			}
			if tc.wantMsg == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if dst.MessageID != tc.wantID {
					t.Fatalf("MessageID = %q, want %q", dst.MessageID, tc.wantID)
				}
				return
			}
			var appErr *domain.AppError
			if !errors.As(err, &appErr) {
				t.Fatalf("err = %v, want *domain.AppError", err)
			}
			wantStatus := http.StatusBadRequest
			if tc.wantMsg == "request body too large" {
				wantStatus = http.StatusRequestEntityTooLarge
			}
			if appErr.HTTPStatus != wantStatus || appErr.Message != tc.wantMsg {
				t.Fatalf("got status=%d message=%q, want %d %q", appErr.HTTPStatus, appErr.Message, wantStatus, tc.wantMsg)
			}
		})
	}
}

func newOptionalBodyTestPC() *domain.PrincipalContext {
	return &domain.PrincipalContext{
		RequestID: uuid.NewString(),
		TenantID:  uuid.New(),
		ActorID:   uuid.New(),
		Scopes:    map[string]bool{"knowledge:read": true, "knowledge:write": true},
	}
}

func TestMarkReadRejectsMalformedBodyBeforeDB(t *testing.T) {
	r := &Router{}
	cases := []struct {
		name     string
		body     string
		wantMsg  string
		wantCode int
	}{
		{"malformed json", `{"message_id":`, "invalid JSON", http.StatusBadRequest},
		{"array json", `["x"]`, "invalid JSON", http.StatusBadRequest},
		{"wrong type", `{"message_id":123}`, "invalid JSON", http.StatusBadRequest},
		{"oversized", strings.Repeat("x", optionalJSONBodyDefaultBytes+1), "request body too large", http.StatusRequestEntityTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/"+uuid.NewString()+"/read", strings.NewReader(tc.body))
			req.SetPathValue("id", uuid.NewString())
			rec := httptest.NewRecorder()
			r.conversationMarkRead(rec, req, newOptionalBodyTestPC())
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.wantCode, rec.Body.String())
			}
			var env struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || env.Error.Message != tc.wantMsg {
				t.Fatalf("error message = %q (raw %s), want %q", env.Error.Message, rec.Body.String(), tc.wantMsg)
			}
		})
	}
}

func TestDigestRejectsMalformedBodyAndLongTitleBeforeDB(t *testing.T) {
	r := &Router{}
	cases := []struct {
		name    string
		body    string
		status  int
		wantMsg string
	}{
		{"malformed json", `{"space_id":`, http.StatusBadRequest, "invalid JSON"},
		{"array json", `["x"]`, http.StatusBadRequest, "invalid JSON"},
		{"wrong type", `{"title":123}`, http.StatusBadRequest, "invalid JSON"},
		{"title too long", `{"title":"` + strings.Repeat("标", digestTitleMaxRunes+1) + `"}`, http.StatusBadRequest, "title must be at most 200 characters"},
		{"oversized", `{"title":"` + strings.Repeat("x", digestBodyMaxBytes) + `"}`, http.StatusRequestEntityTooLarge, "request body too large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/"+uuid.NewString()+"/digest", strings.NewReader(tc.body))
			req.SetPathValue("id", uuid.NewString())
			rec := httptest.NewRecorder()
			r.digestConversation(rec, req, newOptionalBodyTestPC())
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.status, rec.Body.String())
			}
			var env struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || env.Error.Message != tc.wantMsg {
				t.Fatalf("error message = %q (raw %s), want %q", env.Error.Message, rec.Body.String(), tc.wantMsg)
			}
		})
	}
}

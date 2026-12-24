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

func decodeBodyConsistencyError(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var env struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope: %v (raw %s)", err, rec.Body.String())
	}
	return env.Error.Message
}

func TestResetPasswordSeparatesParseErrorsFromLengthValidation(t *testing.T) {
	r := &Router{}
	cases := []struct {
		name    string
		body    string
		status  int
		wantMsg string
	}{
		{"malformed json", `{"new_password":`, http.StatusBadRequest, "invalid JSON"},
		{"array json", `["x"]`, http.StatusBadRequest, "invalid JSON"},
		{"wrong type", `{"new_password":12345678}`, http.StatusBadRequest, "invalid JSON"},
		{"oversized", strings.Repeat("x", resetPasswordBodyMaxBytes+1), http.StatusRequestEntityTooLarge, "request body too large"},
		{"empty body keeps length message", ``, http.StatusBadRequest, "新密码不少于 8 位"},
		{"empty object keeps length message", `{}`, http.StatusBadRequest, "新密码不少于 8 位"},
		{"short password", `{"token":"t","new_password":"short"}`, http.StatusBadRequest, "新密码不少于 8 位"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/reset-password", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			r.authResetPassword(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.status, rec.Body.String())
			}
			if got := decodeBodyConsistencyError(t, rec); got != tc.wantMsg {
				t.Fatalf("message = %q, want %q", got, tc.wantMsg)
			}
		})
	}
}

func TestPutFeatureOverrideSeparatesParseErrorsBeforeDB(t *testing.T) {
	r := &Router{}
	admin := &domain.PrincipalContext{RequestID: "req-body-test", Scopes: map[string]bool{"admin": true}}
	cases := []struct {
		name    string
		body    string
		status  int
		wantMsg string
	}{
		{"malformed json", `{"enabled":`, http.StatusBadRequest, "invalid JSON"},
		{"array json", `["x"]`, http.StatusBadRequest, "invalid JSON"},
		{"wrong type", `{"enabled":"yes"}`, http.StatusBadRequest, "invalid JSON"},
		{"oversized", strings.Repeat("x", featureOverrideBodyMaxBytes+1), http.StatusRequestEntityTooLarge, "request body too large"},
		{"empty body keeps required message", ``, http.StatusBadRequest, "enabled (bool) is required"},
		{"empty object keeps required message", `{}`, http.StatusBadRequest, "enabled (bool) is required"},
		{"bad subject type", `{"enabled":true,"subject_type":"org"}`, http.StatusBadRequest, "subject_type must be tenant or user"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, "/api/v1/features/"+FeatureConvTasks, strings.NewReader(tc.body))
			req.SetPathValue("name", FeatureConvTasks)
			rec := httptest.NewRecorder()
			r.putFeatureOverride(rec, req, admin)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.status, rec.Body.String())
			}
			if got := decodeBodyConsistencyError(t, rec); got != tc.wantMsg {
				t.Fatalf("message = %q, want %q", got, tc.wantMsg)
			}
		})
	}
}

func TestApplyTemplateSeparatesParseErrorsBeforeDB(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	cases := []struct {
		name    string
		body    string
		status  int
		wantMsg string
	}{
		{"malformed json", `{"variables":`, http.StatusBadRequest, "invalid JSON"},
		{"array json", `["x"]`, http.StatusBadRequest, "invalid JSON"},
		{"wrong type", `{"variables":"nope"}`, http.StatusBadRequest, "invalid JSON"},
		{"oversized", `{"variables":{"x":"` + strings.Repeat("x", templateApplyBodyMaxBytes) + `"}}`, http.StatusRequestEntityTooLarge, "request body too large"},
		{"empty body keeps omitted semantics", ``, http.StatusBadRequest, "template id must be a builtin key or uuid"},
		{"empty object keeps omitted semantics", `{}`, http.StatusBadRequest, "template id must be a builtin key or uuid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/workflow-templates/what/apply", strings.NewReader(tc.body))
			req.SetPathValue("id", "what")
			rec := httptest.NewRecorder()
			r.applyTemplate(rec, req, pc)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.status, rec.Body.String())
			}
			if got := decodeBodyConsistencyError(t, rec); got != tc.wantMsg {
				t.Fatalf("message = %q, want %q", got, tc.wantMsg)
			}
		})
	}
}

func TestRetractMessageSeparatesParseErrorsBeforeDB(t *testing.T) {
	r := &Router{}
	pc := newOptionalBodyTestPC()
	pc.ToolProfiles = []string{"writer"}
	cases := []struct {
		name    string
		body    string
		status  int
		wantMsg string
	}{
		{"malformed json", `{"reason":`, http.StatusBadRequest, "invalid JSON"},
		{"array json", `["x"]`, http.StatusBadRequest, "invalid JSON"},
		{"wrong type", `{"reason":123}`, http.StatusBadRequest, "invalid JSON"},
		{"oversized", `{"reason":"` + strings.Repeat("x", messageRetractBodyMaxBytes) + `"}`, http.StatusRequestEntityTooLarge, "request body too large"},
		{"valid json but reason too long", `{"reason":"` + strings.Repeat("长", 201) + `"}`, http.StatusBadRequest, "reason too long"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/"+uuid.NewString()+"/messages/"+uuid.NewString()+"/retract", strings.NewReader(tc.body))
			req.SetPathValue("id", uuid.NewString())
			req.SetPathValue("messageID", uuid.NewString())
			rec := httptest.NewRecorder()
			r.retractConversationMessage(rec, req, pc)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.status, rec.Body.String())
			}
			if got := decodeBodyConsistencyError(t, rec); got != tc.wantMsg {
				t.Fatalf("message = %q, want %q", got, tc.wantMsg)
			}
		})
	}
}

func TestParseDocumentRollbackBody(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		wantVer int
		wantMsg string
	}{
		{"valid", `{"target_version":3}`, 3, ""},
		{"empty body", ``, 0, "positive target_version required"},
		{"empty object", `{}`, 0, "positive target_version required"},
		{"zero version", `{"target_version":0}`, 0, "positive target_version required"},
		{"negative version", `{"target_version":-2}`, 0, "positive target_version required"},
		{"malformed json", `{"target_version":`, 0, "invalid JSON"},
		{"array json", `["x"]`, 0, "invalid JSON"},
		{"wrong type", `{"target_version":"3"}`, 0, "invalid JSON"},
		{"oversized", `{"target_version":3,"pad":"` + strings.Repeat("x", documentRollbackBodyMaxBytes) + `"}`, 0, "request body too large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ver, err := parseDocumentRollbackBody(strings.NewReader(tc.body))
			if tc.wantMsg == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if ver != tc.wantVer {
					t.Fatalf("version = %d, want %d", ver, tc.wantVer)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error %q, got version %d", tc.wantMsg, ver)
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

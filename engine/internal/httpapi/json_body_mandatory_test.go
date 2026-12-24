package httpapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestDecodeRequiredJSONBody(t *testing.T) {
	long := `{"message_id":"` + strings.Repeat("x", templateMutationBodyMaxBytes) + `"}`
	cases := []struct {
		name    string
		body    string
		nilBody bool
		wantMsg string
	}{
		{"nil reader", "", true, "invalid JSON"},
		{"empty body", "", false, "invalid JSON"},
		{"whitespace body", " \n\t ", false, "invalid JSON"},
		{"empty object", `{}`, false, ""},
		{"json null", `null`, false, ""},
		{"valid payload", `{"message_id":"m-1"}`, false, ""},
		{"malformed json", `{"name":`, false, "invalid JSON"},
		{"array json", `["x"]`, false, "invalid JSON"},
		{"number json", `42`, false, "invalid JSON"},
		{"wrong field type", `{"message_id":123}`, false, "invalid JSON"},
		{"trailing garbage", `{"message_id":"m"} x`, false, "invalid JSON"},
		{"oversized body", long, false, "request body too large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var dst optionalBodyProbe
			var err error
			if tc.nilBody {
				err = decodeRequiredJSONBody(nil, templateMutationBodyMaxBytes, &dst)
			} else {
				err = decodeRequiredJSONBody(strings.NewReader(tc.body), templateMutationBodyMaxBytes, &dst)
			}
			if tc.wantMsg == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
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

func TestDeleteWarRoomRoomSeparatesParseErrorsBeforeService(t *testing.T) {
	r := &Router{}
	pc := newOptionalBodyTestPC()
	longRoom := strings.Repeat("a", roomKeyMaxBytes+1)
	cases := []struct {
		name     string
		room     string
		body     string
		wantCode int
		wantMsg  string
	}{
		{"malformed json", "ops", `{"delete_knowledge":`, http.StatusBadRequest, "invalid JSON"},
		{"array json", "ops", `["x"]`, http.StatusBadRequest, "invalid JSON"},
		{"wrong field type", "ops", `{"delete_knowledge":"yes"}`, http.StatusBadRequest, "invalid JSON"},
		{"oversized", "ops", strings.Repeat("x", warRoomDeleteBodyMaxBytes+1), http.StatusRequestEntityTooLarge, "request body too large"},
		{"empty body reaches room validation", longRoom, ``, http.StatusBadRequest, "room must be at most 128 bytes"},
		{"whitespace body reaches room validation", longRoom, "  \n", http.StatusBadRequest, "room must be at most 128 bytes"},
		{"empty object reaches room validation", longRoom, `{}`, http.StatusBadRequest, "room must be at most 128 bytes"},
		{"json null reaches room validation", longRoom, `null`, http.StatusBadRequest, "room must be at most 128 bytes"},
		{"valid payload reaches room validation", longRoom, `{"delete_knowledge":true,"confirm_name":"ops"}`, http.StatusBadRequest, "room must be at most 128 bytes"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodDelete, "/api/v1/war-room/rooms/"+tc.room, strings.NewReader(tc.body))
			req.SetPathValue("room", tc.room)
			rec := httptest.NewRecorder()
			r.deleteWarRoomRoom(rec, req, pc)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.wantCode, rec.Body.String())
			}
			if got := decodeBodyConsistencyError(t, rec); got != tc.wantMsg {
				t.Fatalf("message = %q, want %q", got, tc.wantMsg)
			}
		})
	}
}

func TestCreateTemplateSeparatesParseErrorsBeforeDB(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read", "knowledge:write")
	cases := []struct {
		name     string
		body     string
		wantCode int
		wantMsg  string
	}{
		{"malformed json", `{"name":`, http.StatusBadRequest, "invalid JSON"},
		{"array json", `["x"]`, http.StatusBadRequest, "invalid JSON"},
		{"wrong field type", `{"name":123}`, http.StatusBadRequest, "invalid JSON"},
		{"oversized", strings.Repeat("x", templateMutationBodyMaxBytes+1), http.StatusRequestEntityTooLarge, "request body too large"},
		{"empty body stays invalid JSON", ``, http.StatusBadRequest, "invalid JSON"},
		{"whitespace body stays invalid JSON", " \n\t", http.StatusBadRequest, "invalid JSON"},
		{"empty object reaches name validation", `{}`, http.StatusBadRequest, "name is required"},
		{"json null reaches name validation", `null`, http.StatusBadRequest, "name is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/workflow-templates", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			r.createTemplate(rec, req, pc)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.wantCode, rec.Body.String())
			}
			if got := decodeBodyConsistencyError(t, rec); got != tc.wantMsg {
				t.Fatalf("message = %q, want %q", got, tc.wantMsg)
			}
		})
	}
}

func TestUpdateTemplateSeparatesParseErrorsBeforeDB(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read", "knowledge:write")
	id := uuid.NewString()
	cases := []struct {
		name     string
		body     string
		wantCode int
		wantMsg  string
	}{
		{"malformed json", `{"name":`, http.StatusBadRequest, "invalid JSON"},
		{"array json", `["x"]`, http.StatusBadRequest, "invalid JSON"},
		{"wrong field type", `{"name":123}`, http.StatusBadRequest, "invalid JSON"},
		{"oversized", strings.Repeat("x", templateMutationBodyMaxBytes+1), http.StatusRequestEntityTooLarge, "request body too large"},
		{"empty body stays invalid JSON", ``, http.StatusBadRequest, "invalid JSON"},
		{"whitespace body stays invalid JSON", " \n\t", http.StatusBadRequest, "invalid JSON"},
		{"empty object reaches db guard", `{}`, http.StatusServiceUnavailable, "db unavailable"},
		{"json null reaches db guard", `null`, http.StatusServiceUnavailable, "db unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPatch, "/api/v1/workflow-templates/"+id, strings.NewReader(tc.body))
			req.SetPathValue("id", id)
			rec := httptest.NewRecorder()
			r.updateTemplate(rec, req, pc)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.wantCode, rec.Body.String())
			}
			if got := decodeBodyConsistencyError(t, rec); got != tc.wantMsg {
				t.Fatalf("message = %q, want %q", got, tc.wantMsg)
			}
		})
	}
}

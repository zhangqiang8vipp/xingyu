package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// validateRoomJSONBody applies the 128-byte room cap to raw JSON bodies (rewind / stream).
func TestValidateRoomJSONBody(t *testing.T) {
	exact := strings.Repeat("a", roomKeyMaxBytes)
	okCases := []string{
		`{}`, `{"room":null}`, `{"room":""}`, `{"room":"  "}`, `{"room":123}`, `{"room":["x"]}`,
		`{"room":"demo"}`, `{"room":"` + exact + `"}`, `{"room":"  ` + exact + `  "}`,
	}
	for _, body := range okCases {
		if err := validateRoomJSONBody(json.RawMessage(body)); err != nil {
			t.Errorf("validateRoomJSONBody(%s): unexpected err=%v", body, err)
		}
	}
	overCases := []string{
		`{"room":"` + strings.Repeat("a", roomKeyMaxBytes+1) + `"}`,
		`{"room":"  ` + strings.Repeat("a", roomKeyMaxBytes+1) + `  "}`,
		`{"room":"` + strings.Repeat("房", 43) + `"}`,
	}
	for _, body := range overCases {
		err := validateRoomJSONBody(json.RawMessage(body))
		if err == nil || !strings.Contains(err.Error(), "room must be at most 128 bytes") {
			t.Errorf("validateRoomJSONBody(%s): err=%v, want room must be at most 128 bytes", body, err)
		}
	}
}

// roomMarkRead rejects an overlong body room with 400 before touching the database (zero Router)
// while still reporting the missing-room error unchanged.
func TestRoomMarkReadRejectsOverlongRoom(t *testing.T) {
	r := &Router{}
	pc := templateTestPC("knowledge:read")
	over := strings.Repeat("a", roomKeyMaxBytes+1)
	cases := []struct {
		name string
		body string
		want string
	}{
		{"overlong room", `{"room":"` + over + `"}`, "room must be at most 128 bytes"},
		{"missing room", `{}`, "room is required"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/war-room/read", strings.NewReader(tc.body))
		r.roomMarkRead(rec, req, pc)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s: code=%d body=%s, want 400 containing %q", tc.name, rec.Code, rec.Body.String(), tc.want)
		}
	}
}

// POST /conversations with kind=room bounds the room key at 128 bytes; overlong values are 400
// before the DB layer and a 128-byte key still passes validation.
func TestCreateConversationRoomKindRejectsOverlongRoom(t *testing.T) {
	pc := conversationMemberTestPC()
	over := strings.Repeat("a", roomKeyMaxBytes+1)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/conversations", strings.NewReader(`{"kind":"room","room":"`+over+`"}`))
	(&Router{}).createConversation(rec, req, pc)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "room must be at most 128 bytes") {
		t.Fatalf("createConversation overlong room = %d %s, want 400 room must be at most 128 bytes", rec.Code, rec.Body.String())
	}
	exact := strings.Repeat("a", roomKeyMaxBytes)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/conversations", strings.NewReader(`{"kind":"room","room":"`+exact+`"}`))
	func() {
		defer func() {
			_ = recover() // nil Router has no service layer once validation passes
			if rec.Code == http.StatusBadRequest && strings.Contains(rec.Body.String(), "room must be at most 128 bytes") {
				t.Fatal("createConversation 128-byte room unexpectedly rejected")
			}
		}()
		(&Router{}).createConversation(rec, req, pc)
	}()
}

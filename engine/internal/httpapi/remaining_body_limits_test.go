package httpapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

// TestRemainingHandlersUseBoundedDecoders guards the §120 cleanup: the
// handlers that still fed req.Body straight to json.NewDecoder must decode
// through decodeRequiredJSONBody / decodeOptionalJSONBody instead, so an
// oversized body is rejected with 413 even on routes that bypass the
// router-level mutation limit (pages PUT, documents writes, e2ee payloads).
func TestRemainingHandlersUseBoundedDecoders(t *testing.T) {
	cases := []struct {
		file      string
		required  int
		forbidden []string
	}{
		{"router.go", 13, []string{"json.NewDecoder(req.Body)", "json.NewDecoder("}},
		{"router_e2ee.go", 7, []string{"json.NewDecoder("}},
		{"router_parity.go", 6, []string{"json.NewDecoder("}},
		{"webhooks.go", 2, []string{"json.NewDecoder("}},
		{"studio.go", 1, []string{"json.NewDecoder("}},
		{"conversation_invites.go", 0, []string{"json.NewDecoder(", "io.ReadAll(io.LimitReader(req.Body, 8*1024))"}},
	}
	for _, tc := range cases {
		src, err := os.ReadFile(tc.file)
		if err != nil {
			t.Fatalf("read %s: %v", tc.file, err)
		}
		text := string(src)
		for _, needle := range tc.forbidden {
			if strings.Contains(text, needle) {
				t.Errorf("%s still contains %q", tc.file, needle)
			}
		}
		if got := strings.Count(text, "decodeRequiredJSONBody("); got != tc.required {
			t.Errorf("%s decodeRequiredJSONBody count = %d, want %d", tc.file, got, tc.required)
		}
	}
	src, err := os.ReadFile("conversation_invites.go")
	if err != nil {
		t.Fatalf("read conversation_invites.go: %v", err)
	}
	if !strings.Contains(string(src), "decodeOptionalJSONBody(req.Body, conversationInviteBodyMaxBytes, &in)") {
		t.Error("conversation_invites.go must decode its optional invite options through decodeOptionalJSONBody")
	}
}

func TestRemainingBodyLimitsRejectOversizedPayloads(t *testing.T) {
	limits := map[string]int64{
		"spacePatch":         spacePatchBodyMaxBytes,
		"pagePut":            pagePutBodyMaxBytes,
		"askConfig":          askConfigBodyMaxBytes,
		"roomHeartbeat":      roomHeartbeatBodyMaxBytes,
		"warRoomRewind":      warRoomRewindBodyMaxBytes,
		"roomPresence":       roomPresenceBodyMaxBytes,
		"spaceCreate":        spaceCreateBodyMaxBytes,
		"documentCreate":     documentCreateBodyMaxBytes,
		"documentUpdate":     documentUpdateBodyMaxBytes,
		"documentPatch":      documentPatchBodyMaxBytes,
		"search":             searchBodyMaxBytes,
		"publish":            publicationPublishBodyMaxBytes,
		"e2eeKey":            e2eeKeyBodyMaxBytes,
		"e2eeKeyStatus":      e2eeKeyStatusBodyMaxBytes,
		"e2eeRotateBatch":    e2eeRotateBatchBodyMaxBytes,
		"e2eeEmbed":          e2eeEmbedBodyMaxBytes,
		"e2eeChunks":         e2eeChunksBodyMaxBytes,
		"e2eeSearch":         e2eeSearchBodyMaxBytes,
		"e2eeMCPUnlock":      e2eeMCPUnlockBodyMaxBytes,
		"webhookCreate":      webhookCreateBodyMaxBytes,
		"webhookUpdate":      webhookUpdateBodyMaxBytes,
		"proposalReview":     proposalReviewBodyMaxBytes,
		"conversationInvite": conversationInviteBodyMaxBytes,
	}
	want := map[string]int64{
		"spacePatch":         compactMutationBodyBytes,
		"pagePut":            1 << 20,
		"askConfig":          compactMutationBodyBytes,
		"roomHeartbeat":      compactMutationBodyBytes,
		"warRoomRewind":      256 << 10,
		"roomPresence":       compactMutationBodyBytes,
		"spaceCreate":        compactMutationBodyBytes,
		"documentCreate":     1 << 20,
		"documentUpdate":     1 << 20,
		"documentPatch":      1 << 20,
		"search":             compactMutationBodyBytes,
		"publish":            1 << 20,
		"e2eeKey":            compactMutationBodyBytes,
		"e2eeKeyStatus":      compactMutationBodyBytes,
		"e2eeRotateBatch":    1 << 20,
		"e2eeEmbed":          1 << 20,
		"e2eeChunks":         8 << 20,
		"e2eeSearch":         1 << 20,
		"e2eeMCPUnlock":      compactMutationBodyBytes,
		"webhookCreate":      compactMutationBodyBytes,
		"webhookUpdate":      compactMutationBodyBytes,
		"proposalReview":     compactMutationBodyBytes,
		"conversationInvite": 8 << 10,
	}
	for name, limit := range limits {
		if limit != want[name] {
			t.Errorf("%s limit = %d, want %d", name, limit, want[name])
		}
		prefix, suffix := `{"name":"`, `"}`
		pad := int(limit) - len(prefix) - len(suffix)
		exact := prefix + strings.Repeat("a", pad) + suffix
		var probe struct {
			Name string `json:"name"`
		}
		if err := decodeRequiredJSONBody(strings.NewReader(exact), limit, &probe); err != nil {
			t.Errorf("%s: body at exact limit %d bytes rejected: %v", name, limit, err)
		}
		var over struct {
			Name string `json:"name"`
		}
		err := decodeRequiredJSONBody(strings.NewReader(exact+" "), limit, &over)
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusRequestEntityTooLarge || appErr.Message != "request body too large" {
			t.Errorf("%s: body over limit %d bytes err = %v, want 413 request body too large", name, limit, err)
		}
	}
}

func TestConversationInviteOptionalBody(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		wantCode int
		wantMsg  string
	}{
		{"empty body keeps defaults", ``, 0, ""},
		{"whitespace keeps defaults", "  \n\t ", 0, ""},
		{"empty object", `{}`, 0, ""},
		{"malformed json", `{"max_uses":`, http.StatusBadRequest, "invalid JSON"},
		{"non-object json", `[1]`, http.StatusBadRequest, "invalid JSON"},
		{"oversized", `{"requires_approval":true,"pad":"` + strings.Repeat("a", 8*1024) + `"}`, http.StatusRequestEntityTooLarge, "request body too large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var in struct {
				RequiresApproval bool `json:"requires_approval"`
				ExpiresInSeconds int  `json:"expires_in_seconds"`
				MaxUses          int  `json:"max_uses"`
			}
			err := decodeOptionalJSONBody(strings.NewReader(tc.body), conversationInviteBodyMaxBytes, &in)
			if tc.wantCode == 0 {
				if err != nil {
					t.Fatalf("unexpected err: %v", err)
				}
				return
			}
			var appErr *domain.AppError
			if !errors.As(err, &appErr) {
				t.Fatalf("err = %v, want *domain.AppError", err)
			}
			if appErr.HTTPStatus != tc.wantCode || appErr.Message != tc.wantMsg {
				t.Fatalf("got %d %q, want %d %q", appErr.HTTPStatus, appErr.Message, tc.wantCode, tc.wantMsg)
			}
		})
	}
}

func TestWebhookBodyDecodingBounds(t *testing.T) {
	admin := &domain.PrincipalContext{TenantRole: "owner", Scopes: map[string]bool{"admin": true}}
	r := &Router{}
	cases := []struct {
		name     string
		body     string
		wantCode int
		wantMsg  string
	}{
		{"create malformed", `{"name":`, http.StatusBadRequest, "invalid JSON"},
		{"create empty", ``, http.StatusBadRequest, "invalid JSON"},
		{"create oversized", `{"name":"` + strings.Repeat("a", int(webhookCreateBodyMaxBytes)) + `"}`, http.StatusRequestEntityTooLarge, "request body too large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks", strings.NewReader(tc.body))
			r.createWebhook(rec, req, admin)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tc.wantCode, rec.Body.String())
			}
			if got := decodeBodyConsistencyError(t, rec); got != tc.wantMsg {
				t.Fatalf("message = %q, want %q", got, tc.wantMsg)
			}
		})
	}
	t.Run("update malformed", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/webhooks/01a2a2c2-472e-7936-84c6-ec2b90b7c75e", strings.NewReader(`{"name":`))
		req.SetPathValue("id", "01a2a2c2-472e-7936-84c6-ec2b90b7c75e")
		r.updateWebhook(rec, req, admin)
		if rec.Code != http.StatusBadRequest || decodeBodyConsistencyError(t, rec) != "invalid JSON" {
			t.Fatalf("status = %d body = %s, want 400 invalid JSON", rec.Code, rec.Body.String())
		}
	})
	t.Run("update oversized", func(t *testing.T) {
		if _, err := decodeUpdateWebhookRequest(strings.NewReader(`{"name":"` + strings.Repeat("a", int(webhookUpdateBodyMaxBytes)) + `"}`)); err == nil {
			t.Fatal("oversized webhook PATCH body must be rejected")
		} else {
			var appErr *domain.AppError
			if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusRequestEntityTooLarge {
				t.Fatalf("err = %v, want 413", err)
			}
		}
	})
}

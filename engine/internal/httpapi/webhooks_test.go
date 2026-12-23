package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func TestDecodeUpdateWebhookRequest(t *testing.T) {
	in, err := decodeUpdateWebhookRequest(strings.NewReader(`{"name":"alerts","enabled":false}`))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if in.Name == nil || *in.Name != "alerts" || in.TargetURL != nil || in.SubscribedEvents != nil || in.Enabled == nil || *in.Enabled {
		t.Fatalf("decoded = %+v", in)
	}
	in, err = decodeUpdateWebhookRequest(strings.NewReader(`{"subscribed_events":["conversation.updated"]}`))
	if err != nil || in.SubscribedEvents == nil || len(*in.SubscribedEvents) != 1 || (*in.SubscribedEvents)[0] != "conversation.updated" {
		t.Fatalf("decoded events = %+v err=%v", in, err)
	}
	if _, err := decodeUpdateWebhookRequest(strings.NewReader(`{"name":`)); err == nil {
		t.Fatal("malformed JSON must be rejected")
	}
	if _, err := decodeUpdateWebhookRequest(strings.NewReader(`[]`)); err == nil {
		t.Fatal("non-object JSON must be rejected")
	}
}

func TestWebhookManagementRequiresAdmin(t *testing.T) {
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/webhooks/01a2a2c2-472e-7936-84c6-ec2b90b7c75e", nil)
	req.SetPathValue("id", "01a2a2c2-472e-7936-84c6-ec2b90b7c75e")
	r := &Router{}
	for name, h := range map[string]func(http.ResponseWriter, *http.Request, *domain.PrincipalContext){
		"list":   r.listWebhooks,
		"get":    r.getWebhook,
		"update": r.updateWebhook,
		"delete": r.deleteWebhook,
	} {
		rec := httptest.NewRecorder()
		h(rec, req, &domain.PrincipalContext{Scopes: map[string]bool{"knowledge.read": true}, TenantRole: "readonly"})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s without admin scope = %d, want 403", name, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "SCOPE_INSUFFICIENT") {
			t.Fatalf("%s body = %s, want SCOPE_INSUFFICIENT", name, rec.Body.String())
		}
	}
}

func TestWebhookHandlersRejectInvalidID(t *testing.T) {
	admin := &domain.PrincipalContext{TenantRole: "owner", Scopes: map[string]bool{"admin": true}}
	r := &Router{}
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/webhooks/not-a-uuid", strings.NewReader(`{"name":"x"}`))
	req.SetPathValue("id", "not-a-uuid")
	for name, h := range map[string]func(http.ResponseWriter, *http.Request, *domain.PrincipalContext){
		"get":    r.getWebhook,
		"update": r.updateWebhook,
		"delete": r.deleteWebhook,
	} {
		rec := httptest.NewRecorder()
		h(rec, req, admin)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s invalid id = %d, want 400 (body %s)", name, rec.Code, rec.Body.String())
		}
	}
}

func TestWebhookAdminOK(t *testing.T) {
	cases := []struct {
		pc   *domain.PrincipalContext
		want bool
	}{
		{nil, false},
		{&domain.PrincipalContext{TenantRole: "owner"}, false},
		{&domain.PrincipalContext{Scopes: map[string]bool{"admin": true}}, true},
		{&domain.PrincipalContext{Scopes: map[string]bool{"admin:manage": true}}, true},
	}
	for _, c := range cases {
		if got := tenantAdminOK(c.pc); got != c.want {
			t.Fatalf("tenantAdminOK(%+v) = %v, want %v", c.pc, got, c.want)
		}
	}
}

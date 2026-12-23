package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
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
	if in.ConversationIDs != nil {
		t.Fatalf("omitted conversation_ids must stay nil: %+v", in)
	}
	in, err = decodeUpdateWebhookRequest(strings.NewReader(`{"conversation_ids":["01a2a2c2-472e-7936-84c6-ec2b90b7c75e"]}`))
	if err != nil || in.ConversationIDs == nil || len(*in.ConversationIDs) != 1 || (*in.ConversationIDs)[0] != "01a2a2c2-472e-7936-84c6-ec2b90b7c75e" {
		t.Fatalf("decoded conversation_ids = %+v err=%v", in, err)
	}
	in, err = decodeUpdateWebhookRequest(strings.NewReader(`{"conversation_ids":[]}`))
	if err != nil || in.ConversationIDs == nil || len(*in.ConversationIDs) != 0 {
		t.Fatalf("explicit empty conversation_ids must decode to a non-nil empty slice: %+v err=%v", in, err)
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
		"create":     r.createWebhook,
		"list":       r.listWebhooks,
		"get":        r.getWebhook,
		"update":     r.updateWebhook,
		"delete":     r.deleteWebhook,
		"deliveries": r.listWebhookDeliveries,
		"retry":      r.retryWebhookDelivery,
		"test":       r.testWebhook,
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

func TestCreateWebhookRejectsInvalidJSONAndDisablesCaching(t *testing.T) {
	admin := &domain.PrincipalContext{TenantRole: "owner", Scopes: map[string]bool{"admin": true}}
	r := &Router{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks", strings.NewReader(`{"name":`))
	r.createWebhook(rec, req, admin)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed JSON = %d, want 400 (body %s)", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}

	// A caller without admin scope must be rejected before the body is even parsed.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/webhooks", strings.NewReader(`{"name":`))
	r.createWebhook(rec, req, &domain.PrincipalContext{Scopes: map[string]bool{"knowledge.read": true}, TenantRole: "member"})
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "SCOPE_INSUFFICIENT") {
		t.Fatalf("non-admin create = %d body %s, want 403 SCOPE_INSUFFICIENT", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("non-admin Cache-Control = %q, want no-store", got)
	}
}

func TestWebhookHandlersRejectInvalidID(t *testing.T) {
	admin := &domain.PrincipalContext{TenantRole: "owner", Scopes: map[string]bool{"admin": true}}
	r := &Router{}
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/webhooks/not-a-uuid", strings.NewReader(`{"name":"x"}`))
	req.SetPathValue("id", "not-a-uuid")
	for name, h := range map[string]func(http.ResponseWriter, *http.Request, *domain.PrincipalContext){
		"get":        r.getWebhook,
		"update":     r.updateWebhook,
		"delete":     r.deleteWebhook,
		"deliveries": r.listWebhookDeliveries,
		"retry":      r.retryWebhookDelivery,
		"test":       r.testWebhook,
	} {
		rec := httptest.NewRecorder()
		h(rec, req, admin)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s invalid id = %d, want 400 (body %s)", name, rec.Code, rec.Body.String())
		}
	}
}

func TestTestWebhookHandlerWithoutDB(t *testing.T) {
	admin := &domain.PrincipalContext{TenantRole: "owner", Scopes: map[string]bool{"admin": true}}
	id := "01a2a2c2-472e-7936-84c6-ec2b90b7c75e"
	r := &Router{svc: Services{Webhooks: events.NewWebhookService(nil, nil)}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/"+id+"/test", nil)
	req.SetPathValue("id", id)
	r.testWebhook(rec, req, admin)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (body %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "db unavailable") {
		t.Fatalf("body = %s, want db unavailable", rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}

	// Nil *events.WebhookService must degrade to 503 instead of panicking.
	r = &Router{}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/"+id+"/test", nil)
	req.SetPathValue("id", id)
	r.testWebhook(rec, req, admin)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "db unavailable") {
		t.Fatalf("nil service = %d body %s, want 503 db unavailable", rec.Code, rec.Body.String())
	}
}

func TestRetryWebhookDeliveryRejectsInvalidDeliveryID(t *testing.T) {
	admin := &domain.PrincipalContext{TenantRole: "owner", Scopes: map[string]bool{"admin": true}}
	r := &Router{}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/01a2a2c2-472e-7936-84c6-ec2b90b7c75e/deliveries/not-a-uuid/retry", nil)
	req.SetPathValue("id", "01a2a2c2-472e-7936-84c6-ec2b90b7c75e")
	req.SetPathValue("deliveryID", "not-a-uuid")
	rec := httptest.NewRecorder()
	r.retryWebhookDelivery(rec, req, admin)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid delivery id = %d, want 400 (body %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "invalid delivery id") {
		t.Fatalf("body = %s, want invalid delivery id", rec.Body.String())
	}
}

func TestParseWebhookDeliveryListQuery(t *testing.T) {
	q, err := parseWebhookDeliveryListQuery(url.Values{})
	if err != nil {
		t.Fatalf("empty query: %v", err)
	}
	if q.Status != "" || q.Limit != events.WebhookDeliveryListDefaultLimit || q.BeforeAt != nil || q.BeforeID != nil {
		t.Fatalf("empty query parsed = %+v", q)
	}
	q, err = parseWebhookDeliveryListQuery(url.Values{"status": {" FAILED "}, "limit": {"100"}})
	if err != nil {
		t.Fatalf("status+limit: %v", err)
	}
	if q.Status != "failed" || q.Limit != events.WebhookDeliveryListMaxLimit {
		t.Fatalf("status+limit parsed = %+v", q)
	}
	for _, raw := range []string{"101", "500", "0", "-1", "abc", "12abc", "1.5"} {
		_, err = parseWebhookDeliveryListQuery(url.Values{"limit": {raw}})
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "limit must be between 1 and 100" {
			t.Fatalf("limit=%q err = %#v, want 400 limit must be between 1 and 100", raw, err)
		}
	}
	if _, err := parseWebhookDeliveryListQuery(url.Values{"status": {"pending"}}); err == nil {
		t.Fatal("invalid status must be rejected")
	} else if appErr, ok := err.(*domain.AppError); !ok || appErr.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("invalid status err = %v, want 400 AppError", err)
	}
	if _, err := parseWebhookDeliveryListQuery(url.Values{"cursor": {"not-a-cursor"}}); err == nil {
		t.Fatal("invalid cursor must be rejected")
	} else if appErr, ok := err.(*domain.AppError); !ok || appErr.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("invalid cursor err = %v, want 400 AppError", err)
	}
	at := time.Date(2026, 12, 23, 10, 0, 0, 123456789, time.UTC)
	id := uuid.New()
	q, err = parseWebhookDeliveryListQuery(url.Values{"cursor": {encodeNotificationCursor(at, id)}})
	if err != nil || q.BeforeAt == nil || q.BeforeID == nil || !q.BeforeAt.Equal(at) || *q.BeforeID != id {
		t.Fatalf("cursor parsed = %+v err=%v", q, err)
	}
}

func TestWebhookDeliveryListResponsePaging(t *testing.T) {
	webhookID := uuid.New()
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	code := 200
	d1 := events.WebhookDelivery{ID: uuid.New(), WebhookID: webhookID, EventType: "conversation.message", HTTPStatus: &code, AttemptCount: 1, Status: "succeeded", DeliveredAt: at}
	d2 := events.WebhookDelivery{ID: uuid.New(), WebhookID: webhookID, EventType: "conversation.updated", HTTPStatus: nil, AttemptCount: 1, Status: "failed", DeliveredAt: at.Add(-time.Minute)}

	body := webhookDeliveryListResponse(webhookID, &events.WebhookDeliveryPage{Deliveries: []events.WebhookDelivery{d1, d2}, HasMore: true, Total: 5})
	if body["webhook_id"] != webhookID.String() || body["total"] != int64(5) || body["has_more"] != true {
		t.Fatalf("body = %+v", body)
	}
	if got, want := body["next_cursor"], encodeNotificationCursor(d2.DeliveredAt, d2.ID); got != want {
		t.Fatalf("next_cursor = %v, want %v", got, want)
	}
	last := body["deliveries"].([]events.WebhookDelivery)
	if len(last) != 2 {
		t.Fatalf("deliveries len = %d", len(last))
	}

	body = webhookDeliveryListResponse(webhookID, &events.WebhookDeliveryPage{})
	if body["next_cursor"] != "" || body["has_more"] != false {
		t.Fatalf("empty page body = %+v", body)
	}
	if list, ok := body["deliveries"].([]events.WebhookDelivery); !ok || len(list) != 0 {
		t.Fatalf("empty page deliveries must be an empty array, got %#v", body["deliveries"])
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

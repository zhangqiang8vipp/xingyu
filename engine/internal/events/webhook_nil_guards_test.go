package events

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestWebhookMethodsGuardNilReceiverCallerAndPool(t *testing.T) {
	ctx := context.Background()
	pc := &domain.PrincipalContext{TenantID: uuid.New()}
	str := func(s string) *string { return &s }
	id := uuid.New()

	var nilSvc *WebhookService
	requireAppError(t, nilSvc.DeliverEvent(ctx, domain.EventEnvelope{EventType: "document.updated"}), http.StatusServiceUnavailable, "db unavailable")
	requireAppError(t, nilSvc.Notify(ctx, uuid.New(), uuid.New(), "mention", "t", "b", "document", nil), http.StatusServiceUnavailable, "db unavailable")
	if _, err := nilSvc.UpdateWebhook(ctx, pc, id, UpdateWebhookInput{Name: str("alerts")}); err == nil {
		t.Fatal("nil receiver UpdateWebhook must fail")
	} else {
		requireAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
	}
	requireAppError(t, nilSvc.DeleteWebhook(ctx, pc, id), http.StatusServiceUnavailable, "db unavailable")
	if _, err := nilSvc.GetWebhook(ctx, pc, id); err == nil {
		t.Fatal("nil receiver GetWebhook must fail")
	} else {
		requireAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
	}
	if _, err := nilSvc.ListWebhookDeliveries(ctx, pc, id, WebhookDeliveryListOptions{}); err == nil {
		t.Fatal("nil receiver ListWebhookDeliveries must fail")
	} else {
		requireAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
	}
	if _, err := nilSvc.RetryWebhookDelivery(ctx, pc, id, uuid.New()); err == nil {
		t.Fatal("nil receiver RetryWebhookDelivery must fail")
	} else {
		requireAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
	}
	if _, err := nilSvc.PingWebhook(ctx, pc, id); err == nil {
		t.Fatal("nil receiver PingWebhook must fail")
	} else {
		requireAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
	}

	for name, svc := range map[string]*WebhookService{"zero": {}, "ctor": NewWebhookService(nil, nil)} {
		// Nil caller -> 401 before the pool check, for every caller-scoped method.
		for method, call := range map[string]func() error{
			"UpdateWebhook": func() error {
				_, err := svc.UpdateWebhook(ctx, nil, id, UpdateWebhookInput{Name: str("alerts")})
				return err
			},
			"DeleteWebhook": func() error { return svc.DeleteWebhook(ctx, nil, id) },
			"GetWebhook":    func() error { _, err := svc.GetWebhook(ctx, nil, id); return err },
			"ListWebhookDeliveries": func() error {
				_, err := svc.ListWebhookDeliveries(ctx, nil, id, WebhookDeliveryListOptions{})
				return err
			},
			"RetryWebhookDelivery": func() error { _, err := svc.RetryWebhookDelivery(ctx, nil, id, uuid.New()); return err },
			"PingWebhook":          func() error { _, err := svc.PingWebhook(ctx, nil, id); return err },
		} {
			if err := call(); err == nil {
				t.Fatalf("%s/%s nil caller must fail", name, method)
			} else {
				requireAppError(t, err, http.StatusUnauthorized, "unauthenticated")
			}
		}
		// Valid caller + valid parameters -> 503 instead of a nil pool panic.
		if _, err := svc.UpdateWebhook(ctx, pc, id, UpdateWebhookInput{Name: str("alerts")}); err == nil {
			t.Fatalf("%s UpdateWebhook nil pool must fail", name)
		} else {
			requireAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
		}
		requireAppError(t, svc.DeleteWebhook(ctx, pc, id), http.StatusServiceUnavailable, "db unavailable")
		if _, err := svc.GetWebhook(ctx, pc, id); err == nil {
			t.Fatalf("%s GetWebhook nil pool must fail", name)
		} else {
			requireAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
		}
		if _, err := svc.ListWebhookDeliveries(ctx, pc, id, WebhookDeliveryListOptions{}); err == nil {
			t.Fatalf("%s ListWebhookDeliveries nil pool must fail", name)
		} else {
			requireAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
		}
		if _, err := svc.RetryWebhookDelivery(ctx, pc, id, uuid.New()); err == nil {
			t.Fatalf("%s RetryWebhookDelivery nil pool must fail", name)
		} else {
			requireAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
		}
		if _, err := svc.PingWebhook(ctx, pc, id); err == nil {
			t.Fatalf("%s PingWebhook nil pool must fail", name)
		} else {
			requireAppError(t, err, http.StatusServiceUnavailable, "db unavailable")
		}
		requireAppError(t, svc.DeliverEvent(ctx, domain.EventEnvelope{EventType: "document.updated"}), http.StatusServiceUnavailable, "db unavailable")
		requireAppError(t, svc.Notify(ctx, uuid.New(), uuid.New(), "mention", "t", "b", "document", nil), http.StatusServiceUnavailable, "db unavailable")
	}

	// Pure parameter checks still run before the nil-caller/pool guards (400 wins over 401/503).
	svc := &WebhookService{}
	if _, err := svc.UpdateWebhook(ctx, nil, uuid.Nil, UpdateWebhookInput{}); err == nil {
		t.Fatal("zero id UpdateWebhook must fail")
	} else {
		requireAppError(t, err, http.StatusBadRequest, "invalid webhook id")
	}
	if _, err := svc.UpdateWebhook(ctx, nil, id, UpdateWebhookInput{}); err == nil {
		t.Fatal("empty update must fail")
	} else {
		requireAppError(t, err, http.StatusBadRequest, "")
	}
	if err := svc.DeleteWebhook(ctx, nil, uuid.Nil); err == nil {
		t.Fatal("zero id DeleteWebhook must fail")
	} else {
		requireAppError(t, err, http.StatusBadRequest, "invalid webhook id")
	}
	if _, err := svc.GetWebhook(ctx, nil, uuid.Nil); err == nil {
		t.Fatal("zero id GetWebhook must fail")
	} else {
		requireAppError(t, err, http.StatusBadRequest, "invalid webhook id")
	}
	if _, err := svc.ListWebhookDeliveries(ctx, nil, uuid.Nil, WebhookDeliveryListOptions{}); err == nil {
		t.Fatal("zero id ListWebhookDeliveries must fail")
	} else {
		requireAppError(t, err, http.StatusBadRequest, "invalid webhook id")
	}
	if _, err := svc.ListWebhookDeliveries(ctx, nil, id, WebhookDeliveryListOptions{Status: "bogus"}); err == nil {
		t.Fatal("invalid status ListWebhookDeliveries must fail")
	} else {
		requireAppError(t, err, http.StatusBadRequest, "")
	}
	if _, err := svc.RetryWebhookDelivery(ctx, nil, uuid.Nil, uuid.New()); err == nil {
		t.Fatal("zero webhook id RetryWebhookDelivery must fail")
	} else {
		requireAppError(t, err, http.StatusBadRequest, "invalid webhook id")
	}
	if _, err := svc.RetryWebhookDelivery(ctx, nil, id, uuid.Nil); err == nil {
		t.Fatal("zero delivery id RetryWebhookDelivery must fail")
	} else {
		requireAppError(t, err, http.StatusBadRequest, "invalid delivery id")
	}
	if _, err := svc.PingWebhook(ctx, nil, uuid.Nil); err == nil {
		t.Fatal("zero id PingWebhook must fail")
	} else {
		requireAppError(t, err, http.StatusBadRequest, "invalid webhook id")
	}
}

func TestWebhookNilGuardWiring(t *testing.T) {
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	funcBody := func(src, signature string) string {
		t.Helper()
		start := strings.Index(src, signature)
		if start < 0 {
			t.Fatalf("function %q not found", signature)
		}
		rest := src[start:]
		end := strings.Index(rest, "\n}\n")
		if end < 0 {
			t.Fatalf("function %q end not found", signature)
		}
		return rest[:end]
	}
	orderOK := func(body string, tokens ...string) {
		t.Helper()
		last := -1
		for _, tok := range tokens {
			idx := strings.Index(body, tok)
			if idx < 0 {
				t.Fatalf("missing %q in body:\n%s", tok, body[:min(len(body), 400)])
			}
			if idx <= last {
				t.Fatalf("token %q out of order", tok)
			}
			last = idx
		}
	}

	hookSrc := read("webhook.go")
	helper := funcBody(hookSrc, "func requireWebhookAppPool(w *WebhookService, pc *domain.PrincipalContext) error {")
	orderOK(helper, "if w == nil", "if pc == nil", "unauthenticated", "if w.appPool == nil")
	if strings.Count(helper, "db unavailable") != 2 {
		t.Fatal("requireWebhookAppPool must return db unavailable for both nil receiver and nil pool")
	}
	deliver := funcBody(hookSrc, "func (w *WebhookService) DeliverEvent(ctx context.Context, env domain.EventEnvelope) error {")
	orderOK(deliver, "if w == nil || w.workerPool == nil", "db unavailable", "w.workerPool.WithTenantTx")
	notify := funcBody(hookSrc, "func (w *WebhookService) Notify(ctx context.Context, tenantID, recipientID uuid.UUID, eventType, title, body, resType string, resID *uuid.UUID) error {")
	orderOK(notify, "if w == nil || w.workerPool == nil", "db unavailable", "w.workerPool.WithTenantTx")

	manageSrc := read("webhook_manage.go")
	orderOK(funcBody(manageSrc, "func (w *WebhookService) UpdateWebhook("), "invalid webhook id", "validateWebhookUpdate(in)", "requireWebhookAppPool(w, pc)", "w.appPool.WithTenantTx")
	orderOK(funcBody(manageSrc, "func (w *WebhookService) DeleteWebhook("), "invalid webhook id", "requireWebhookAppPool(w, pc)", "w.appPool.WithTenantTx")
	orderOK(funcBody(manageSrc, "func (w *WebhookService) GetWebhook("), "invalid webhook id", "requireWebhookAppPool(w, pc)", "w.appPool.WithTenantTx")

	deliveriesSrc := read("webhook_deliveries.go")
	orderOK(funcBody(deliveriesSrc, "func (w *WebhookService) ListWebhookDeliveries("), "invalid webhook id", "NormalizeWebhookDeliveryStatus(opts.Status)", "requireWebhookAppPool(w, pc)", "w.appPool.WithTenantTx")
	orderOK(funcBody(deliveriesSrc, "func (w *WebhookService) RetryWebhookDelivery("), "invalid webhook id", "invalid delivery id", "requireWebhookAppPool(w, pc)", "w.appPool.WithTenantTx")

	pingSrc := read("webhook_ping.go")
	pingBody := funcBody(pingSrc, "func (w *WebhookService) PingWebhook(")
	orderOK(pingBody, "invalid webhook id", "requireWebhookAppPool(w, pc)", "w.appPool.WithTenantTx")
	if strings.Contains(pingBody, "w == nil || w.appPool == nil") {
		t.Fatal("PingWebhook must use the shared requireWebhookAppPool helper")
	}
}

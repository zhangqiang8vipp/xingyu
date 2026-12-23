package events

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestNormalizeWebhookDeliveryStatus(t *testing.T) {
	ok := map[string]string{
		"":            "",
		"   ":         "",
		"succeeded":   "succeeded",
		" SUCCEEDED ": "succeeded",
		"failed":      "failed",
		"retrying":    "retrying",
		"Retrying\t":  "retrying",
	}
	for in, want := range ok {
		got, err := NormalizeWebhookDeliveryStatus(in)
		if err != nil {
			t.Fatalf("NormalizeWebhookDeliveryStatus(%q) unexpected error: %v", in, err)
		}
		if got != want {
			t.Fatalf("NormalizeWebhookDeliveryStatus(%q) = %q, want %q", in, got, want)
		}
	}
	for _, bad := range []string{"pending", "dead", "ok", "failed,succeeded"} {
		_, err := NormalizeWebhookDeliveryStatus(bad)
		if err == nil {
			t.Fatalf("NormalizeWebhookDeliveryStatus(%q) must be rejected", bad)
		}
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusBadRequest {
			t.Fatalf("NormalizeWebhookDeliveryStatus(%q) = %v, want 400 AppError", bad, err)
		}
	}
}

func TestWebhookDeliveryRetryable(t *testing.T) {
	retryable := []string{"failed", "retrying"}
	for _, s := range retryable {
		if !webhookDeliveryRetryable(s) {
			t.Fatalf("webhookDeliveryRetryable(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"", "succeeded", "pending", "FAILED", "dead_letter"} {
		if webhookDeliveryRetryable(s) {
			t.Fatalf("webhookDeliveryRetryable(%q) = true, want false", s)
		}
	}
}

func TestNormalizeWebhookDeliveryLimit(t *testing.T) {
	cases := []struct {
		in   int
		want int
	}{
		{-5, WebhookDeliveryListDefaultLimit},
		{0, WebhookDeliveryListDefaultLimit},
		{1, 1},
		{50, 50},
		{WebhookDeliveryListMaxLimit, WebhookDeliveryListMaxLimit},
		{WebhookDeliveryListMaxLimit + 1, WebhookDeliveryListMaxLimit},
	}
	for _, c := range cases {
		if got := normalizeWebhookDeliveryLimit(c.in); got != c.want {
			t.Fatalf("normalizeWebhookDeliveryLimit(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestListWebhookDeliveriesRejectsBadInputBeforeDB(t *testing.T) {
	svc := &WebhookService{}
	pc := &domain.PrincipalContext{TenantID: uuid.New()}
	if _, err := svc.ListWebhookDeliveries(context.Background(), pc, uuid.Nil, WebhookDeliveryListOptions{}); err == nil {
		t.Fatal("nil webhook id must be rejected")
	} else {
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusBadRequest {
			t.Fatalf("nil webhook id = %v, want 400 AppError", err)
		}
	}
	if _, err := svc.ListWebhookDeliveries(context.Background(), pc, uuid.New(), WebhookDeliveryListOptions{Status: "bogus"}); err == nil {
		t.Fatal("invalid status must be rejected")
	} else {
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusBadRequest {
			t.Fatalf("invalid status = %v, want 400 AppError", err)
		}
	}
}

func TestRetryWebhookDeliveryRejectsBadInputBeforeDB(t *testing.T) {
	svc := &WebhookService{}
	pc := &domain.PrincipalContext{TenantID: uuid.New()}
	if _, err := svc.RetryWebhookDelivery(context.Background(), pc, uuid.Nil, uuid.New()); err == nil {
		t.Fatal("nil webhook id must be rejected")
	} else {
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusBadRequest {
			t.Fatalf("nil webhook id = %v, want 400 AppError", err)
		}
	}
	if _, err := svc.RetryWebhookDelivery(context.Background(), pc, uuid.New(), uuid.Nil); err == nil {
		t.Fatal("nil delivery id must be rejected")
	} else {
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusBadRequest {
			t.Fatalf("nil delivery id = %v, want 400 AppError", err)
		}
	}
}

func TestWebhookSubscribedTo(t *testing.T) {
	cases := []struct {
		subscribed []string
		eventType  string
		want       bool
	}{
		{[]string{"conversation.message"}, "conversation.message", true},
		{[]string{"conversation.message", "conversation.updated"}, "conversation.updated", true},
		{[]string{"*"}, "conversation.deleted", true},
		{[]string{"conversation.message"}, "conversation.updated", false},
		{nil, "conversation.message", false},
		{[]string{""}, "", true},
		{[]string{"conversation.message"}, "", false},
	}
	for _, c := range cases {
		if got := webhookSubscribedTo(c.subscribed, c.eventType); got != c.want {
			t.Fatalf("webhookSubscribedTo(%v, %q) = %v, want %v", c.subscribed, c.eventType, got, c.want)
		}
	}
}

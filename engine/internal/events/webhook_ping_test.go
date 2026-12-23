package events

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xingyu/engine/internal/domain"
)

func TestSendWebhookPingSignsAndReadsExcerpt(t *testing.T) {
	const secret = "whsec_test_secret"
	const ts = "1790000000"
	tenantID := uuid.New()
	webhookID := uuid.New()
	env := domain.EventEnvelope{
		EventID: uuid.New(), TenantID: tenantID, AggregateType: "webhook", AggregateID: webhookID,
		EventType: WebhookPingEvent, SchemaVersion: 1,
		Payload: map[string]any{"webhook_id": webhookID.String(), "test": true},
		TraceID: "webhook-ping", OccurredAt: time.Now().UTC(),
	}
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type = %q", ct)
		}
		if ev := r.Header.Get("X-XingYu-Event"); ev != WebhookPingEvent {
			t.Errorf("X-XingYu-Event = %q, want %q", ev, WebhookPingEvent)
		}
		if gotTs := r.Header.Get("X-XingYu-Timestamp"); gotTs != ts {
			t.Errorf("X-XingYu-Timestamp = %q, want %q", gotTs, ts)
		}
		wantSig := ComputeHMACSignature(secret, ts, gotBody)
		if got := r.Header.Get("X-XingYu-Signature"); got != wantSig {
			t.Errorf("X-XingYu-Signature = %q, want %q", got, wantSig)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong"))
	}))
	defer srv.Close()

	status, excerpt, err := sendWebhookPing(context.Background(), srv.Client(), srv.URL, secret, ts, env)
	if err != nil {
		t.Fatalf("sendWebhookPing: %v", err)
	}
	if status == nil || *status != http.StatusOK {
		t.Fatalf("status = %v, want 200", status)
	}
	if excerpt != "pong" {
		t.Fatalf("excerpt = %q, want pong", excerpt)
	}
	var decoded map[string]any
	if err := json.Unmarshal(gotBody, &decoded); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if decoded["event_type"] != WebhookPingEvent {
		t.Fatalf("body event_type = %v, want %s", decoded["event_type"], WebhookPingEvent)
	}
}

func TestSendWebhookPingTruncatesExcerptAndReportsErrors(t *testing.T) {
	big := strings.Repeat("x", 2048)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(big))
	}))
	status, excerpt, err := sendWebhookPing(context.Background(), srv.Client(), srv.URL, "s", "1", domain.EventEnvelope{EventType: WebhookPingEvent})
	if err != nil {
		t.Fatalf("500 response must not be a transport error: %v", err)
	}
	if status == nil || *status != http.StatusInternalServerError {
		t.Fatalf("status = %v, want 500", status)
	}
	if len(excerpt) != 512 {
		t.Fatalf("excerpt length = %d, want 512", len(excerpt))
	}
	srv.Close()

	status, _, err = sendWebhookPing(context.Background(), srv.Client(), srv.URL, "s", "1", domain.EventEnvelope{EventType: WebhookPingEvent})
	if err == nil {
		t.Fatalf("closed server must return a transport error, status = %v", status)
	}
	if status != nil {
		t.Fatalf("transport error must not report an HTTP status, got %d", *status)
	}
}

func TestPingWebhookWithoutDB(t *testing.T) {
	pc := &domain.PrincipalContext{TenantID: uuid.New(), ActorID: uuid.New()}
	svc := NewWebhookService(nil, nil)
	if _, err := svc.PingWebhook(context.Background(), pc, uuid.New()); err == nil || !strings.Contains(err.Error(), "db unavailable") {
		t.Fatalf("nil pool PingWebhook = %v, want db unavailable", err)
	}
	var nilSvc *WebhookService
	if _, err := nilSvc.PingWebhook(context.Background(), pc, uuid.New()); err == nil {
		t.Fatal("nil receiver PingWebhook must fail, not panic")
	} else if appErr, ok := err.(*domain.AppError); !ok || appErr.HTTPStatus != http.StatusServiceUnavailable {
		t.Fatalf("nil receiver err = %v, want 503 AppError", err)
	}
	if _, err := svc.PingWebhook(context.Background(), pc, uuid.Nil); err == nil || !strings.Contains(err.Error(), "invalid webhook id") {
		t.Fatalf("zero id PingWebhook = %v, want invalid webhook id", err)
	}
}

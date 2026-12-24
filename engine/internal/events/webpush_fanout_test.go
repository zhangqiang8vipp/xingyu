package events

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

func newLocalPushService(t *testing.T) *WebPushService {
	t.Helper()
	pubB64, privB64, err := GenerateVAPIDKeypair()
	if err != nil {
		t.Fatal(err)
	}
	svc := NewWebPushService(nil, pubB64, privB64, "mailto:test@example.com")
	svc.allowLocal = true
	return svc
}

func testPushSubscription(t *testing.T, endpoint string) WebPushSubscription {
	t.Helper()
	uaPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, auth); err != nil {
		t.Fatal(err)
	}
	return WebPushSubscription{
		ID:       uuid.New(),
		Endpoint: endpoint + "/push",
		P256dh:   base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes()),
		Auth:     base64.RawURLEncoding.EncodeToString(auth),
	}
}

func TestCheckPushSubscriptionQuota(t *testing.T) {
	if err := checkPushSubscriptionQuota(maxPushSubscriptionsPerPrincipal, 0); !errors.Is(err, ErrWebPushSubscriptionLimit) {
		t.Fatalf("at cap new endpoint err = %v, want limit", err)
	}
	if err := checkPushSubscriptionQuota(maxPushSubscriptionsPerPrincipal-1, 0); err != nil {
		t.Fatalf("below cap rejected: %v", err)
	}
	// Updating an endpoint already owned by the same principal must work even at the cap.
	if err := checkPushSubscriptionQuota(maxPushSubscriptionsPerPrincipal, 1); err != nil {
		t.Fatalf("own endpoint update rejected: %v", err)
	}
	if err := checkPushSubscriptionQuota(0, 1); err != nil {
		t.Fatalf("own endpoint update with zero others rejected: %v", err)
	}
}

func TestDeliverPushBatchBoundedConcurrency(t *testing.T) {
	svc := newLocalPushService(t)
	var active, maxActive int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := atomic.AddInt32(&active, 1)
		for {
			prev := atomic.LoadInt32(&maxActive)
			if cur <= prev || atomic.CompareAndSwapInt32(&maxActive, prev, cur) {
				break
			}
		}
		time.Sleep(120 * time.Millisecond)
		atomic.AddInt32(&active, -1)
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	subs := make([]WebPushSubscription, 0, 6)
	for i := 0; i < 6; i++ {
		subs = append(subs, testPushSubscription(t, srv.URL+"/"+string(rune('a'+i))))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	results := svc.deliverPushBatch(ctx, subs, []byte(`{"ok":true}`))
	if len(results) != len(subs) {
		t.Fatalf("results = %d, want %d", len(results), len(subs))
	}
	for i, res := range results {
		if res.err != nil || res.status != http.StatusCreated || res.sub.ID != subs[i].ID {
			t.Fatalf("result[%d] = (%d, %v) id=%v want (%d, nil) id=%v", i, res.status, res.err, res.sub.ID, http.StatusCreated, subs[i].ID)
		}
	}
	if got := atomic.LoadInt32(&maxActive); got < 2 || got > pushSendConcurrency {
		t.Fatalf("max concurrent deliveries = %d, want 2..%d", got, pushSendConcurrency)
	}
}

func TestDeliverPushBatchSlowEndpointDoesNotStarvePeers(t *testing.T) {
	svc := newLocalPushService(t)
	release := make(chan struct{})
	slowDone := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(slowDone)
		select {
		case <-release:
		case <-r.Context().Done():
			return
		case <-time.After(2 * time.Second):
		}
		w.WriteHeader(http.StatusGone)
	}))
	defer slow.Close()
	fastHit := make(chan struct{}, 1)
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case fastHit <- struct{}{}:
		default:
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer fast.Close()

	subs := []WebPushSubscription{
		testPushSubscription(t, slow.URL),
		testPushSubscription(t, fast.URL),
	}
	done := make(chan []pushDeliveryResult, 1)
	go func() {
		done <- svc.deliverPushBatch(context.Background(), subs, []byte(`{"ok":true}`))
	}()
	select {
	case <-fastHit:
	case <-time.After(900 * time.Millisecond):
		close(release)
		t.Fatal("fast endpoint was blocked behind slow endpoint (fanout is still serial)")
	}
	close(release)
	select {
	case results := <-done:
		if len(results) != 2 {
			t.Fatalf("results = %d, want 2", len(results))
		}
		if results[0].err != nil || results[0].status != http.StatusGone {
			t.Fatalf("slow result = (%d, %v), want (410, nil)", results[0].status, results[0].err)
		}
		if results[1].err != nil || results[1].status != http.StatusCreated {
			t.Fatalf("fast result = (%d, %v), want (201, nil)", results[1].status, results[1].err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("deliverPushBatch did not return")
	}
}

func TestDeliverPushBatchEmptyAndCanceled(t *testing.T) {
	svc := newLocalPushService(t)
	if got := svc.deliverPushBatch(context.Background(), nil, []byte(`{}`)); len(got) != 0 {
		t.Fatalf("empty batch results = %d", len(got))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()
	subs := []WebPushSubscription{testPushSubscription(t, srv.URL)}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	results := svc.deliverPushBatch(ctx, subs, []byte(`{}`))
	if len(results) != 1 || results[0].err == nil {
		t.Fatalf("canceled batch = %+v, want error", results)
	}
}

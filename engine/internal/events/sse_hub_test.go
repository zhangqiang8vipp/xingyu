package events

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

func recvEvent(t *testing.T, ch chan []byte) map[string]any {
	t.Helper()
	select {
	case raw := <-ch:
		var env map[string]any
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatalf("unmarshal event: %v", err)
		}
		return env
	case <-time.After(200 * time.Millisecond):
		t.Fatalf("expected an event within 200ms")
		return nil
	}
}

func expectNoEvent(t *testing.T, ch chan []byte) {
	t.Helper()
	select {
	case raw := <-ch:
		t.Fatalf("unexpected event delivered: %s", string(raw))
	case <-time.After(60 * time.Millisecond):
	}
}

func TestSSEHubBroadcastScopedFiltersByPrincipal(t *testing.T) {
	hub := NewSSEHub()
	tenant := uuid.New()
	member := uuid.New()
	other := uuid.New()

	memberCh, unsubMember := hub.SubscribeScoped(tenant, member)
	defer unsubMember()
	otherCh, unsubOther := hub.SubscribeScoped(tenant, other)
	defer unsubOther()
	otherTenantCh, unsubOtherTenant := hub.SubscribeScoped(uuid.New(), member)
	defer unsubOtherTenant()

	hub.BroadcastScoped(tenant, "conversation.message", map[string]any{"conversation_id": "c1"}, map[uuid.UUID]struct{}{member: {}})

	env := recvEvent(t, memberCh)
	if env["event"] != "conversation.message" {
		t.Fatalf("event type = %v", env["event"])
	}
	expectNoEvent(t, otherCh)
	expectNoEvent(t, otherTenantCh)
}

func TestSSEHubBroadcastScopedEmptyRecipientsDeliversToNobody(t *testing.T) {
	hub := NewSSEHub()
	tenant := uuid.New()
	subCh, unsub := hub.SubscribeScoped(tenant, uuid.New())
	defer unsub()

	hub.BroadcastScoped(tenant, "conversation.message", map[string]any{"conversation_id": "c1"}, map[uuid.UUID]struct{}{})
	expectNoEvent(t, subCh)
}

func TestSSEHubBroadcastUnfilteredReachesScopedSubscribers(t *testing.T) {
	hub := NewSSEHub()
	tenant := uuid.New()
	subCh, unsub := hub.SubscribeScoped(tenant, uuid.New())
	defer unsub()

	hub.Broadcast(tenant, "presence.updated", map[string]any{"doc": "d1"})
	env := recvEvent(t, subCh)
	if env["event"] != "presence.updated" {
		t.Fatalf("event type = %v", env["event"])
	}
}

func TestSSEHubUnscopedSubscriberReceivesScopedEvents(t *testing.T) {
	hub := NewSSEHub()
	tenant := uuid.New()
	internalCh, unsub := hub.Subscribe(tenant)
	defer unsub()

	hub.BroadcastScoped(tenant, "conversation.message", map[string]any{"conversation_id": "c1"}, map[uuid.UUID]struct{}{uuid.New(): {}})
	env := recvEvent(t, internalCh)
	if env["event"] != "conversation.message" {
		t.Fatalf("event type = %v", env["event"])
	}
}

func TestSSEHubUnsubscribeStopsDelivery(t *testing.T) {
	hub := NewSSEHub()
	tenant := uuid.New()
	ch, unsub := hub.SubscribeScoped(tenant, uuid.New())
	unsub()

	hub.Broadcast(tenant, "conversation.updated", map[string]any{"conversation_id": "c1"})
	select {
	case _, open := <-ch:
		if open {
			t.Fatalf("expected closed channel after unsubscribe")
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatalf("expected channel to be closed")
	}
}

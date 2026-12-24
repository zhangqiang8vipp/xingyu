package events

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
)

func TestBuildApprovalPushPayloadValid(t *testing.T) {
	uid := uuid.New()
	ids, raw, ok := BuildApprovalPushPayload("conversation.task", map[string]any{
		"action":          "gate_create",
		"conversation_id": "conv-1",
		"room":            "room-1",
		"gate_id":         "gate-1",
		"message_id":      "msg-1",
		"question":        "Deploy to production?",
		"options":         []any{"yes", "no"},
	}, map[uuid.UUID]struct{}{uid: {}, uuid.Nil: {}})
	if !ok {
		t.Fatal("expected approval payload")
	}
	if len(ids) != 1 || ids[0] != uid {
		t.Fatalf("ids = %v, want [%v]", ids, uid)
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatalf("payload json: %v", err)
	}
	for k, want := range map[string]string{
		"type": "approval_gate", "title": "XINGYU 审批请求", "body": "Deploy to production?",
		"conversation_id": "conv-1", "room": "room-1", "gate_id": "gate-1", "task_id": "msg-1",
	} {
		if data[k] != want {
			t.Fatalf("payload[%s] = %v, want %q", k, data[k], want)
		}
	}
	if opts, ok := data["options"].([]any); !ok || len(opts) != 2 {
		t.Fatalf("options = %v", data["options"])
	}
}

func TestBuildApprovalPushPayloadFailsClosed(t *testing.T) {
	uid := uuid.New()
	good := map[string]any{
		"action": "gate_create", "conversation_id": "conv-1", "gate_id": "gate-1", "question": "q",
	}
	cases := []struct {
		name       string
		eventType  string
		payload    any
		recipients map[uuid.UUID]struct{}
	}{
		{"wrong event", "conversation.message", good, map[uuid.UUID]struct{}{uid: {}}},
		{"wrong action", "conversation.task", map[string]any{"action": "claim", "conversation_id": "c", "gate_id": "g"}, map[uuid.UUID]struct{}{uid: {}}},
		{"nil payload", "conversation.task", nil, map[uuid.UUID]struct{}{uid: {}}},
		{"non-map payload", "conversation.task", "gate_create", map[uuid.UUID]struct{}{uid: {}}},
		{"gate_create missing gate_id", "conversation.task", map[string]any{"action": "gate_create", "conversation_id": "c", "question": "q"}, map[uuid.UUID]struct{}{uid: {}}},
		{"gate_create missing conversation_id", "conversation.task", map[string]any{"action": "gate_create", "gate_id": "g", "question": "q"}, map[uuid.UUID]struct{}{uid: {}}},
		{"gate_create missing question and gate", "conversation.task", map[string]any{"action": "gate_create", "conversation_id": "c", "message_id": "m"}, map[uuid.UUID]struct{}{uid: {}}},
		{"nil recipients", "conversation.task", good, nil},
		{"empty recipients", "conversation.task", good, map[uuid.UUID]struct{}{}},
		{"only nil recipient", "conversation.task", good, map[uuid.UUID]struct{}{uuid.Nil: {}}},
	}
	for _, tc := range cases {
		if ids, raw, ok := BuildApprovalPushPayload(tc.eventType, tc.payload, tc.recipients); ok || ids != nil || raw != nil {
			t.Fatalf("%s: expected fail-closed, got ok=%v ids=%v raw=%s", tc.name, ok, ids, raw)
		}
	}
}

func TestBuildApprovalPushPayloadNoNilBodyAndTruncates(t *testing.T) {
	uid := uuid.New()
	long := strings.Repeat("审", 400)
	_, raw, ok := BuildApprovalPushPayload("conversation.task", map[string]any{
		"action": "gate_create", "conversation_id": "c", "gate_id": "g", "question": long,
	}, map[uuid.UUID]struct{}{uid: {}})
	if !ok {
		t.Fatal("expected ok")
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "<nil>") {
		t.Fatalf("payload leaked formatted nil: %s", raw)
	}
	body, _ := data["body"].(string)
	if len([]rune(body)) != 200 {
		t.Fatalf("body runes = %d, want 200", len([]rune(body)))
	}
	if _, hasRoom := data["room"]; hasRoom {
		t.Fatalf("empty room should be omitted: %s", raw)
	}
	if _, hasOptions := data["options"]; hasOptions {
		t.Fatalf("missing options should be omitted: %s", raw)
	}

	_, raw2, ok := BuildApprovalPushPayload("conversation.task", map[string]any{
		"action": "gate_create", "conversation_id": "c", "gate_id": "g",
	}, map[uuid.UUID]struct{}{uid: {}})
	if !ok {
		t.Fatal("missing question should still push with fallback body")
	}
	if err := json.Unmarshal(raw2, &data); err != nil {
		t.Fatal(err)
	}
	if data["body"] != "有新的审批请求待处理" || strings.Contains(string(raw2), "<nil>") {
		t.Fatalf("fallback body = %v, raw=%s", data["body"], raw2)
	}
}

func TestSendOneDoesNotFollowRedirects(t *testing.T) {
	pubB64, privB64, err := GenerateVAPIDKeypair()
	if err != nil {
		t.Fatal(err)
	}
	var targetHits int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&targetHits, 1)
		w.WriteHeader(http.StatusCreated)
	}))
	defer target.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/stolen", http.StatusTemporaryRedirect)
	}))
	defer redirector.Close()
	svc := NewWebPushService(nil, pubB64, privB64, "mailto:test@example.com")
	svc.allowLocal = true
	uaPriv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, auth); err != nil {
		t.Fatal(err)
	}
	status, err := svc.SendOne(t.Context(), WebPushSubscription{
		Endpoint: redirector.URL + "/push",
		P256dh:   base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes()),
		Auth:     base64.RawURLEncoding.EncodeToString(auth),
	}, []byte(`{"ok":true}`))
	if err != nil {
		t.Fatalf("redirect status should be returned without error, got %v", err)
	}
	if status != http.StatusTemporaryRedirect {
		t.Fatalf("status = %d, want 307 (redirect not followed)", status)
	}
	if atomic.LoadInt32(&targetHits) != 0 {
		t.Fatalf("redirect target was contacted %d times, want 0", targetHits)
	}
}

func TestResolveAllowedPushIPs(t *testing.T) {
	public := net.IPAddr{IP: net.ParseIP("93.184.216.34")}
	private := net.IPAddr{IP: net.ParseIP("10.1.2.3")}
	loop := net.IPAddr{IP: net.ParseIP("127.0.0.1")}
	lookupWith := func(addrs ...net.IPAddr) func(context.Context, string) ([]net.IPAddr, error) {
		return func(context.Context, string) ([]net.IPAddr, error) { return addrs, nil }
	}
	for _, host := range []string{"", "localhost", "foo.local", "svc.internal"} {
		if _, err := resolveAllowedPushIPs(context.Background(), host, lookupWith(public)); err == nil {
			t.Fatalf("host %q accepted, want rejected", host)
		}
	}
	if _, err := resolveAllowedPushIPs(context.Background(), "127.0.0.1", lookupWith(public)); err == nil {
		t.Fatal("literal loopback IP accepted")
	}
	if got, err := resolveAllowedPushIPs(context.Background(), "fcm.googleapis.com", lookupWith(public)); err != nil || len(got) != 1 || !got[0].IP.Equal(public.IP) {
		t.Fatalf("public resolution = (%v, %v)", got, err)
	}
	if _, err := resolveAllowedPushIPs(context.Background(), "rebind.example", lookupWith(loop)); err == nil {
		t.Fatal("DNS answer resolving to loopback accepted")
	}
	if _, err := resolveAllowedPushIPs(context.Background(), "rebind.example", lookupWith(private, loop)); err == nil {
		t.Fatal("DNS answers resolving only to private/loopback accepted")
	}
	if got, err := resolveAllowedPushIPs(context.Background(), "mixed.example", lookupWith(private, public)); err != nil || len(got) != 1 || !got[0].IP.Equal(public.IP) {
		t.Fatalf("mixed resolution should keep only public IP, got (%v, %v)", got, err)
	}
	failLookup := func(context.Context, string) ([]net.IPAddr, error) { return nil, errors.New("nxdomain") }
	if _, err := resolveAllowedPushIPs(context.Background(), "missing.example", failLookup); err == nil {
		t.Fatal("lookup failure accepted")
	}
}

func TestValidatePushEndpointMoreSSRF(t *testing.T) {
	for _, bad := range []string{
		"https://100.64.0.1/push",
		"https://0.0.0.0/push",
		"https://[::1]/push",
		"https://[fc00::1]/push",
		"https://240.0.0.1/push",
		"https://198.18.0.1/push",
		"https://foo.local/push",
		"https://svc.internal/push",
	} {
		if _, err := ValidatePushEndpoint(bad, false); err == nil {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
}

func TestValidatePushSubscriptionInput(t *testing.T) {
	if err := validatePushSubscriptionInput("", false); err == nil {
		t.Fatal("empty endpoint accepted")
	}
	if err := validatePushSubscriptionInput("https://fcm.googleapis.com/fcm/send/"+strings.Repeat("a", 5000), false); err == nil {
		t.Fatal("oversized endpoint accepted")
	}
	for _, bad := range []string{
		"https://fcm.googleapis.com/fcm/send/a b",
		"https://fcm.googleapis.com/fcm/send/a\tb",
		"https://fcm.googleapis.com/fcm/send/a\x7fb",
		"http://fcm.googleapis.com/fcm/send/abc",
		"https://localhost/push",
	} {
		if err := validatePushSubscriptionInput(bad, false); err == nil {
			t.Fatalf("bad endpoint %q accepted", bad)
		}
	}
	if err := validatePushSubscriptionInput("https://fcm.googleapis.com/fcm/send/abc", false); err != nil {
		t.Fatalf("valid endpoint rejected: %v", err)
	}
}

func TestIsDisallowedPushIP(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "100.127.255.254", "0.0.0.0", "0.1.2.3", "192.0.0.8", "198.18.0.1", "240.0.0.1", "255.255.255.255", "::1", "::", "fc00::1", "fe80::1", "ff02::1"} {
		if !isDisallowedPushIP(net.ParseIP(raw)) {
			t.Fatalf("%s should be disallowed", raw)
		}
	}
	for _, raw := range []string{"8.8.8.8", "93.184.216.34", "100.63.255.255", "100.128.0.1", "2606:4700:4700::1111"} {
		if isDisallowedPushIP(net.ParseIP(raw)) {
			t.Fatalf("%s should be allowed", raw)
		}
	}
	if !isDisallowedPushIP(nil) {
		t.Fatal("nil IP should be disallowed")
	}
}

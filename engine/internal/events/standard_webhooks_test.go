package events

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http/httptest"
	"testing"
)

func TestSetWebhookSignatureHeadersStandardAndLegacy(t *testing.T) {
	req := httptest.NewRequest("POST", "https://example.test/hook", nil)
	body := []byte(`{"hello":"world"}`)
	secret := "whsec_test_secret"
	eventID := "evt_123"
	ts := "1798120000"

	setWebhookSignatureHeaders(req, eventID, "war_room.message", secret, ts, body)

	if got := req.Header.Get("X-XingYu-Signature"); got != ComputeHMACSignature(secret, ts, body) {
		t.Fatalf("legacy signature mismatch: %q", got)
	}
	if got := req.Header.Get("webhook-id"); got != eventID {
		t.Fatalf("webhook-id = %q, want %q", got, eventID)
	}
	if got := req.Header.Get("webhook-timestamp"); got != ts {
		t.Fatalf("webhook-timestamp = %q, want %q", got, ts)
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(eventID + "." + ts + "."))
	mac.Write(body)
	wantStd := "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if got := req.Header.Get("webhook-signature"); got != wantStd {
		t.Fatalf("webhook-signature = %q, want %q", got, wantStd)
	}
}

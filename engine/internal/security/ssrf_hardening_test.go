package security

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestIsBlockedIPSpecialPurposeRanges(t *testing.T) {
	blocked := []string{
		"0.0.0.0", "0.1.2.3",
		"100.64.0.1", "100.127.255.254",
		"192.0.0.8", "192.88.99.1",
		"198.18.0.1", "198.19.255.254",
		"240.0.0.1", "255.255.255.255",
		"::", "::1", "fe80::1", "fd00::1", "fc00::1",
		"::ffff:100.64.0.1", "::ffff:127.0.0.1",
		"64:ff9b::7f00:1", "64:ff9b:1::1", "64:ff9b::a9fe:a9fe",
		"2001::1", "2002:7f00:1::1", "2001:db8::1", "100::1",
	}
	for _, s := range blocked {
		if !IsBlockedIP(net.ParseIP(s)) {
			t.Fatalf("expected %s to be blocked", s)
		}
	}
	if !IsBlockedIP(nil) {
		t.Fatal("expected nil IP to be blocked")
	}
	allowed := []string{
		"8.8.8.8", "1.1.1.1", "93.184.216.34", "100.63.255.255", "100.128.0.1",
		"198.17.255.255", "198.20.0.1", "2606:4700:4700::1111",
	}
	for _, s := range allowed {
		if IsBlockedIP(net.ParseIP(s)) {
			t.Fatalf("expected public IP %s to be allowed", s)
		}
	}
}

func TestValidateExternalURLHardening(t *testing.T) {
	blocked := []string{
		"http://100.64.0.1/",
		"http://198.18.0.1/",
		"http://0.1.2.3/",
		"http://240.0.0.1/",
		"http://[fd00::1]/",
		"http://[64:ff9b::127.0.0.1]/",
		"http://[fe80::1%25eth0]/",
		"http://localhost./admin",
		"http://api.localhost/admin",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://foo.internal/",
	}
	for _, u := range blocked {
		if _, err := ValidateExternalURL(u); err == nil {
			t.Fatalf("expected SSRF guard to block %s", u)
		}
	}
	for _, u := range []string{"https://example.com./hook", "https://93.184.216.34/hook", "https://[2606:4700:4700::1111]/"} {
		if _, err := ValidateExternalURL(u); err != nil {
			t.Fatalf("expected %s to pass, got %v", u, err)
		}
	}
}

func TestSSRFSafeClientBlocksLoopbackAndRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := NewSSRFSafeClient(2 * time.Second)
	_, err := client.Get(srv.URL)
	if err == nil || !strings.Contains(err.Error(), "blocked SSRF target IP") {
		t.Fatalf("expected dialer to block loopback httptest server, got %v", err)
	}

	if client.CheckRedirect == nil {
		t.Fatal("expected redirect guard to be configured")
	}
	req, _ := http.NewRequest(http.MethodGet, "http://100.64.0.1/next", nil)
	if err := client.CheckRedirect(req, []*http.Request{req}); err == nil {
		t.Fatal("expected redirect to CGNAT address to be rejected")
	}
	req2, _ := http.NewRequest(http.MethodGet, "https://example.com/next", nil)
	if err := client.CheckRedirect(req2, []*http.Request{req2}); err != nil {
		t.Fatalf("expected public redirect to pass, got %v", err)
	}
}

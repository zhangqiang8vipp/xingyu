package security

import "testing"

func TestArgon2idAndSSRFGuard(t *testing.T) {
	hash, err := HashPassword("StrongPass!2026")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	if !VerifyPassword("StrongPass!2026", hash) {
		t.Fatalf("expected valid password to verify")
	}
	if VerifyPassword("WrongPass", hash) {
		t.Fatalf("expected wrong password to fail")
	}

	blocked := []string{
		"http://127.0.0.1:8080/secret",
		"http://localhost/admin",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.5/internal",
		"http://192.168.1.1/router",
		"http://[::1]/loopback",
		"file:///etc/passwd",
		"http://2130706433/",
		"http://0x7f000001/",
		"http://0177.0.0.1/",
		"http://127.1/",
		"http://0x7f.0.0.1/",
	}
	for _, u := range blocked {
		if _, err := ValidateExternalURL(u); err == nil {
			t.Fatalf("expected SSRF guard to block %s", u)
		}
	}
	if _, err := ValidateExternalURL("https://example.com/client-metadata.json"); err != nil {
		t.Fatalf("expected public https URL to pass, got %v", err)
	}
}

func TestRateLimiter(t *testing.T) {
	rl := NewRateLimiter(3)
	for i := 0; i < 3; i++ {
		if !rl.Allow("k1") {
			t.Fatalf("expected call %d to be allowed", i)
		}
	}
	if rl.Allow("k1") {
		t.Fatalf("expected 4th call to be rate limited")
	}
}

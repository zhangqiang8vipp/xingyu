package events

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWebPushRFC8291EncryptDecryptRoundtrip(t *testing.T) {
	curve := ecdh.P256()
	uaPriv, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	uaPubBytes := uaPriv.PublicKey().Bytes()
	auth := make([]byte, 16)
	_, _ = io.ReadFull(rand.Reader, auth)

	plaintext := []byte(`{"type":"approval_gate","gate_id":"g1","body":"Allow rm -rf dist?"}`)
	encrypted, err := EncryptWebPushPayload(
		plaintext,
		base64.RawURLEncoding.EncodeToString(uaPubBytes),
		base64.RawURLEncoding.EncodeToString(auth),
	)
	if err != nil {
		t.Fatalf("EncryptWebPushPayload: %v", err)
	}

	// Independently decrypt per RFC 8291 / RFC 8188
	salt := encrypted[:16]
	rs := binary.BigEndian.Uint32(encrypted[16:20])
	if rs != 4096 {
		t.Fatalf("rs = %d, want 4096", rs)
	}
	idLen := int(encrypted[20])
	if idLen != 65 {
		t.Fatalf("idLen = %d, want 65", idLen)
	}
	asPubBytes := encrypted[21 : 21+idLen]
	ciphertext := encrypted[21+idLen:]

	asPub, err := curve.NewPublicKey(asPubBytes)
	if err != nil {
		t.Fatal(err)
	}
	ecdhSecret, err := uaPriv.ECDH(asPub)
	if err != nil {
		t.Fatal(err)
	}
	prkKey := hkdfExtract(auth, ecdhSecret)
	keyInfo := append(append([]byte("WebPush: info\x00"), uaPubBytes...), asPubBytes...)
	ikm := hkdfExpand(prkKey, keyInfo, 32)
	prk := hkdfExtract(salt, ikm)
	cek := hkdfExpand(prk, []byte("Content-Encoding: aes128gcm\x00"), 16)
	nonce := hkdfExpand(prk, []byte("Content-Encoding: nonce\x00"), 12)

	block, err := aes.NewCipher(cek)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	decrypted, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		t.Fatalf("gcm.Open failed: %v", err)
	}
	if decrypted[len(decrypted)-1] != 0x02 {
		t.Fatalf("delimiter = %x, want 0x02", decrypted[len(decrypted)-1])
	}
	if string(decrypted[:len(decrypted)-1]) != string(plaintext) {
		t.Fatalf("decrypted = %q, want %q", decrypted[:len(decrypted)-1], plaintext)
	}
}

func TestWebPushVAPIDSignatureAndSend(t *testing.T) {
	pubB64, privB64, err := GenerateVAPIDKeypair()
	if err != nil {
		t.Fatal(err)
	}
	svc := NewWebPushService(nil, pubB64, privB64, "mailto:test@example.com")
	if !svc.Enabled() || svc.PublicKey() != pubB64 {
		t.Fatalf("expected enabled service with pub key")
	}
	svc.allowLocal = true

	var gotAuth, gotCE string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotCE = r.Header.Get("Content-Encoding")
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	uaPriv, _ := ecdh.P256().GenerateKey(rand.Reader)
	auth := make([]byte, 16)
	_, _ = io.ReadFull(rand.Reader, auth)
	status, err := svc.SendOne(t.Context(), WebPushSubscription{
		Endpoint: srv.URL + "/push",
		P256dh:   base64.RawURLEncoding.EncodeToString(uaPriv.PublicKey().Bytes()),
		Auth:     base64.RawURLEncoding.EncodeToString(auth),
	}, []byte(`{"ok":true}`))
	if err != nil || status != http.StatusCreated {
		t.Fatalf("SendOne = (%d, %v), want (201, nil)", status, err)
	}
	if gotCE != "aes128gcm" {
		t.Fatalf("Content-Encoding = %q, want aes128gcm", gotCE)
	}
	if !strings.HasPrefix(gotAuth, "vapid t=") || !strings.Contains(gotAuth, ", k="+pubB64) {
		t.Fatalf("unexpected VAPID Authorization header: %q", gotAuth)
	}

	// Verify JWT ES256 signature independently
	jwt := strings.TrimPrefix(strings.Split(gotAuth, ", ")[0], "vapid t=")
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		t.Fatalf("bad jwt parts: %d", len(parts))
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	rInt := new(big.Int).SetBytes(sig[:32])
	sInt := new(big.Int).SetBytes(sig[32:])
	pubRaw, _ := base64.RawURLEncoding.DecodeString(pubB64)
	x, y := elliptic.Unmarshal(elliptic.P256(), pubRaw)
	if !ecdsa.Verify(&ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, sum[:], rInt, sInt) {
		t.Fatalf("VAPID ES256 signature failed verification")
	}

	_ = time.Now()
}

func TestValidatePushEndpointRejectsSSRF(t *testing.T) {
	for _, bad := range []string{
		"http://fcm.googleapis.com/fcm/send/abc",
		"https://localhost/push",
		"https://127.0.0.1/push",
		"https://169.254.169.254/latest/meta-data",
		"https://10.0.0.5/push",
		"https://user:pass@fcm.googleapis.com/push",
	} {
		if _, err := ValidatePushEndpoint(bad, false); err == nil {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
	if _, err := ValidatePushEndpoint("https://fcm.googleapis.com/fcm/send/abc", false); err != nil {
		t.Fatalf("expected valid HTTPS push endpoint to pass: %v", err)
	}
}

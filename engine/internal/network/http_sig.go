package network

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/domain"
)

// SignHTTPRequest attaches Mastodon/ActivityPub-compatible Digest & RSA-SHA256 Signature headers.
func SignHTTPRequest(req *http.Request, keyID, privateKeyPEM string, body []byte) error {
	block, _ := pem.Decode([]byte(privateKeyPEM))
	if block == nil {
		return errors.New("invalid private key PEM")
	}
	priv, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	digest := "SHA-256=" + base64.StdEncoding.EncodeToString(sum[:])
	dateStr := time.Now().UTC().Format(http.TimeFormat)
	req.Header.Set("Date", dateStr)
	req.Header.Set("Digest", digest)
	if req.Header.Get("Host") == "" {
		req.Header.Set("Host", req.URL.Host)
	}

	signingStr := fmt.Sprintf("(request-target): %s %s\nhost: %s\ndate: %s\ndigest: %s",
		strings.ToLower(req.Method), req.URL.RequestURI(), req.URL.Host, dateStr, digest)
	h := sha256.Sum256([]byte(signingStr))
	sigBytes, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, h[:])
	if err != nil {
		return err
	}
	sigHeader := fmt.Sprintf(`keyId="%s",algorithm="rsa-sha256",headers="(request-target) host date digest",signature="%s"`,
		keyID, base64.StdEncoding.EncodeToString(sigBytes))
	req.Header.Set("Signature", sigHeader)
	return nil
}

// VerifyHTTPRequestSignature verifies an inbound ActivityPub RSA-SHA256 Signature + Digest against a public key PEM.
func VerifyHTTPRequestSignature(req *http.Request, publicKeyPEM string, body []byte) error {
	sigHdr := req.Header.Get("Signature")
	if sigHdr == "" {
		return errors.New("missing Signature header")
	}
	params := parseSignatureHeader(sigHdr)
	sigB64 := params["signature"]
	headersList := params["headers"]
	if sigB64 == "" || headersList == "" {
		return errors.New("malformed Signature header")
	}
	// Verify SHA-256 Digest if present
	if gotDigest := req.Header.Get("Digest"); gotDigest != "" {
		sum := sha256.Sum256(body)
		expected := "SHA-256=" + base64.StdEncoding.EncodeToString(sum[:])
		if gotDigest != expected {
			return errors.New("digest mismatch")
		}
	}

	block, _ := pem.Decode([]byte(publicKeyPEM))
	if block == nil {
		return errors.New("invalid public key PEM")
	}
	pubAny, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return err
	}
	pub, ok := pubAny.(*rsa.PublicKey)
	if !ok {
		return errors.New("not an RSA public key")
	}

	var lines []string
	for _, hName := range strings.Fields(headersList) {
		switch strings.ToLower(hName) {
		case "(request-target)":
			lines = append(lines, fmt.Sprintf("(request-target): %s %s", strings.ToLower(req.Method), req.URL.RequestURI()))
		case "host":
			host := req.Header.Get("Host")
			if host == "" {
				host = req.Host
			}
			lines = append(lines, "host: "+host)
		default:
			lines = append(lines, strings.ToLower(hName)+": "+req.Header.Get(hName))
		}
	}
	signingStr := strings.Join(lines, "\n")
	digest := sha256.Sum256([]byte(signingStr))
	sigBytes, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		return err
	}
	return rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], sigBytes)
}

func parseSignatureHeader(hdr string) map[string]string {
	out := make(map[string]string)
	for _, part := range strings.Split(hdr, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) == 2 {
			out[strings.TrimSpace(kv[0])] = strings.Trim(strings.TrimSpace(kv[1]), `"`)
		}
	}
	return out
}

// GetPublicOutbox returns an ActivityStreams OrderedCollection for an actor's outbox.
func (s *Service) GetPublicOutbox(ctx context.Context, handle string) (map[string]any, error) {
	handle, hErr := normalizePublicHandle(handle)
	if hErr != nil {
		return nil, hErr
	}
	var actorURI string
	err := s.appPool.WithPublicReadTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT actor_uri FROM activitypub_actors WHERE preferred_username = $1 AND enabled = TRUE`, handle).Scan(&actorURI)
	})
	if err != nil {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "activitypub actor not found", nil)
	}
	return map[string]any{
		"@context":     "https://www.w3.org/ns/activitystreams",
		"id":           actorURI + "/outbox",
		"type":         "OrderedCollection",
		"totalItems":   0,
		"orderedItems": []any{},
	}, nil
}

// ReceiveInboxActivity parses and records an inbound ActivityPub Follow/Like/Create activity.
func (s *Service) ReceiveInboxActivity(ctx context.Context, handle string, rawBody []byte) (map[string]any, error) {
	handle, hErr := normalizePublicHandle(handle)
	if hErr != nil {
		return nil, hErr
	}
	var act struct {
		ID     string `json:"id"`
		Type   string `json:"type"`
		Actor  string `json:"actor"`
		Object any    `json:"object"`
	}
	if err := json.Unmarshal(rawBody, &act); err != nil || act.Type == "" {
		return nil, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid ActivityPub payload", nil)
	}
	var actorID, tenantID uuid.UUID
	err := s.appPool.WithPublicReadTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id, tenant_id FROM activitypub_actors WHERE preferred_username = $1 AND enabled = TRUE`, handle).Scan(&actorID, &tenantID)
	})
	if err != nil {
		return nil, domain.NewError(http.StatusNotFound, domain.ErrNotFound, "actor not found", nil)
	}
	if act.ID == "" {
		act.ID = "urn:uuid:" + domain.NewID().String()
	}
	var payloadMap map[string]any
	_ = json.Unmarshal(rawBody, &payloadMap)
	recID, err := s.RecordActivity(ctx, tenantID, actorID, "inbound", act.Type, act.ID, payloadMap)
	if err != nil {
		return nil, err
	}
	return map[string]any{"status": "accepted", "activity_record_id": recID, "type": act.Type}, nil
}

package events

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/db"
)

// ErrWebPushInvalidInput marks caller-supplied subscription values that failed validation (HTTP 400).
var ErrWebPushInvalidInput = errors.New("invalid web push subscription")

// ErrWebPushEndpointTaken is returned when another principal already owns the same push endpoint.
var ErrWebPushEndpointTaken = errors.New("push endpoint is already registered to another user")

// ErrWebPushSubscriptionLimit is returned when a principal already holds the maximum number of
// push subscriptions and tries to register yet another endpoint.
var ErrWebPushSubscriptionLimit = errors.New("too many push subscriptions for this user")

const (
	// maxPushSubscriptionsPerPrincipal bounds stored subscriptions (and therefore per-event fanout
	// amplification) that a single principal can register.
	maxPushSubscriptionsPerPrincipal = 20
	// maxPushDeliveriesPerEvent bounds the total number of outbound POSTs triggered by one SSE event.
	maxPushDeliveriesPerEvent = 200
	// pushSendConcurrency bounds how many deliveries run in parallel for one event.
	pushSendConcurrency = 4
	// pushPerDeliveryTimeout bounds one endpoint POST so a hung push service cannot starve peers.
	pushPerDeliveryTimeout = 5 * time.Second
	// pushBookkeepingTimeout bounds post-send DB updates/deletes after the send budget is spent.
	pushBookkeepingTimeout = 5 * time.Second
)

// checkPushSubscriptionQuota enforces the per-principal subscription cap. Re-subscribing or
// updating an endpoint the principal already owns stays allowed.
func checkPushSubscriptionQuota(existingOwn, sameEndpoint int) error {
	if sameEndpoint > 0 {
		return nil
	}
	if existingOwn >= maxPushSubscriptionsPerPrincipal {
		return ErrWebPushSubscriptionLimit
	}
	return nil
}

// WebPushService implements standard Web Push (RFC 8291 aes128gcm + RFC 8292 VAPID ES256)
// using Go's standard library only. Used to alert phones/desktops when an approval gate opens
// (zero Feishu dependency).
type WebPushService struct {
	pool       *db.Pool
	pubKeyB64  string
	privKey    *ecdsa.PrivateKey
	subject    string
	httpClient *http.Client
	allowLocal bool // tests only
}

// WebPushSubscription represents a stored browser PushSubscription.
type WebPushSubscription struct {
	ID          uuid.UUID  `json:"id"`
	PrincipalID uuid.UUID  `json:"principal_id"`
	Endpoint    string     `json:"endpoint"`
	P256dh      string     `json:"-"`
	Auth        string     `json:"-"`
	UserAgent   string     `json:"user_agent"`
	CreatedAt   time.Time  `json:"created_at"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
}

// GenerateVAPIDKeypair returns base64url-encoded (raw 65-byte uncompressed pub, 32-byte priv scalar).
func GenerateVAPIDKeypair() (pubB64, privB64 string, err error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	pub := elliptic.Marshal(elliptic.P256(), priv.PublicKey.X, priv.PublicKey.Y)
	d := make([]byte, 32)
	priv.D.FillBytes(d)
	return base64.RawURLEncoding.EncodeToString(pub), base64.RawURLEncoding.EncodeToString(d), nil
}

// NewWebPushService constructs a WebPushService. If keys are empty, push sending is disabled
// while subscription validation helpers remain safe.
func NewWebPushService(pool *db.Pool, pubB64, privB64, subject string) *WebPushService {
	s := &WebPushService{
		pool:       pool,
		subject:    strings.TrimSpace(subject),
		httpClient: newPushHTTPClient(false),
	}
	if s.subject == "" {
		s.subject = "mailto:ops@zhangwansen.click"
	}
	pubB64 = strings.TrimSpace(pubB64)
	privB64 = strings.TrimSpace(privB64)
	if pubB64 == "" || privB64 == "" {
		return s
	}
	pubRaw, err := decodeB64URL(pubB64)
	if err != nil || len(pubRaw) != 65 || pubRaw[0] != 0x04 {
		slog.Warn("webpush disabled: invalid VAPID public key")
		return s
	}
	privRaw, err := decodeB64URL(privB64)
	if err != nil || len(privRaw) != 32 {
		slog.Warn("webpush disabled: invalid VAPID private key")
		return s
	}
	x, y := elliptic.Unmarshal(elliptic.P256(), pubRaw)
	if x == nil || y == nil {
		slog.Warn("webpush disabled: VAPID public key not on P-256")
		return s
	}
	s.privKey = &ecdsa.PrivateKey{
		PublicKey: ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y},
		D:         new(big.Int).SetBytes(privRaw),
	}
	s.pubKeyB64 = base64.RawURLEncoding.EncodeToString(pubRaw)
	return s
}

func (s *WebPushService) Enabled() bool {
	return s != nil && s.privKey != nil && s.pubKeyB64 != ""
}

func (s *WebPushService) PublicKey() string {
	if !s.Enabled() {
		return ""
	}
	return s.pubKeyB64
}

func validatePushSubscriptionInput(endpoint string, allowLocal bool) error {
	if len(endpoint) == 0 || len(endpoint) > 4096 {
		return errors.New("push endpoint must be 1..4096 bytes")
	}
	for i := 0; i < len(endpoint); i++ {
		if c := endpoint[i]; c <= 0x20 || c == 0x7f {
			return errors.New("push endpoint must not contain whitespace or control characters")
		}
	}
	_, err := ValidatePushEndpoint(endpoint, allowLocal)
	return err
}

func decodeB64URL(raw string) ([]byte, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "=")
	return base64.RawURLEncoding.DecodeString(trimmed)
}

// ValidatePushEndpoint verifies HTTPS scheme and rejects loopback/private/link-local targets.
func ValidatePushEndpoint(raw string, allowLocal bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return nil, errors.New("invalid push endpoint URL")
	}
	if !allowLocal && u.Scheme != "https" {
		return nil, errors.New("push endpoint must use https")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, errors.New("push endpoint scheme unsupported")
	}
	if u.User != nil {
		return nil, errors.New("push endpoint must not contain credentials")
	}
	if allowLocal {
		return u, nil
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, errors.New("push endpoint host disallowed")
	}
	if ip := net.ParseIP(host); ip != nil && isDisallowedPushIP(ip) {
		return nil, errors.New("push endpoint IP disallowed")
	}
	return u, nil
}

func isDisallowedPushIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() || !ip.IsGlobalUnicast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		// Reject "this network", CGNAT (100.64/10), IETF protocol assignments (192.0.0/24),
		// benchmarking (198.18/15) and reserved/broadcast space even if not flagged above.
		if v4[0] == 0 || (v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127) ||
			(v4[0] == 192 && v4[1] == 0 && v4[2] == 0) ||
			(v4[0] == 198 && (v4[1] == 18 || v4[1] == 19)) || v4[0] >= 240 {
			return true
		}
	}
	return false
}

func hkdfExtract(salt, ikm []byte) []byte {
	mac := hmac.New(sha256.New, salt)
	mac.Write(ikm)
	return mac.Sum(nil)
}

func hkdfExpand(prk, info []byte, length int) []byte {
	mac := hmac.New(sha256.New, prk)
	mac.Write(info)
	mac.Write([]byte{0x01})
	return mac.Sum(nil)[:length]
}

// EncryptWebPushPayload encrypts payload bytes per RFC 8291 (aes128gcm content coding).
func EncryptWebPushPayload(plaintext []byte, uaPubB64, authB64 string) ([]byte, error) {
	uaPubBytes, err := decodeB64URL(uaPubB64)
	if err != nil || len(uaPubBytes) != 65 || uaPubBytes[0] != 0x04 {
		return nil, errors.New("invalid p256dh key")
	}
	authSecret, err := decodeB64URL(authB64)
	if err != nil || len(authSecret) < 16 {
		return nil, errors.New("invalid auth secret")
	}
	curve := ecdh.P256()
	uaPub, err := curve.NewPublicKey(uaPubBytes)
	if err != nil {
		return nil, errors.New("invalid p256dh curve point")
	}
	asPriv, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	asPubBytes := asPriv.PublicKey().Bytes()
	ecdhSecret, err := asPriv.ECDH(uaPub)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}

	// RFC 8291 Section 3.3 key derivation
	prkKey := hkdfExtract(authSecret, ecdhSecret)
	keyInfo := make([]byte, 0, len("WebPush: info\x00")+len(uaPubBytes)+len(asPubBytes))
	keyInfo = append(keyInfo, "WebPush: info\x00"...)
	keyInfo = append(keyInfo, uaPubBytes...)
	keyInfo = append(keyInfo, asPubBytes...)
	ikm := hkdfExpand(prkKey, keyInfo, 32)

	// RFC 8188 Section 2.2/2.3 content encryption key & nonce
	prk := hkdfExtract(salt, ikm)
	cek := hkdfExpand(prk, []byte("Content-Encoding: aes128gcm\x00"), 16)
	nonce := hkdfExpand(prk, []byte("Content-Encoding: nonce\x00"), 12)

	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	// Single-record payload with RFC 8188 last-record delimiter 0x02
	padded := make([]byte, len(plaintext)+1)
	copy(padded, plaintext)
	padded[len(plaintext)] = 0x02
	ciphertext := gcm.Seal(nil, nonce, padded, nil)

	// Header: salt(16) || rs(4 BE) || idlen(1) || keyid(65) || ciphertext
	var out bytes.Buffer
	out.Grow(16 + 4 + 1 + len(asPubBytes) + len(ciphertext))
	out.Write(salt)
	var rs [4]byte
	binary.BigEndian.PutUint32(rs[:], 4096)
	out.Write(rs[:])
	out.WriteByte(byte(len(asPubBytes)))
	out.Write(asPubBytes)
	out.Write(ciphertext)
	return out.Bytes(), nil
}

// SignVAPIDHeader generates RFC 8292 Authorization header ("vapid t=<jwt>, k=<pub>").
func SignVAPIDHeader(priv *ecdsa.PrivateKey, pubB64, audience, subject string, now time.Time) (string, error) {
	if priv == nil {
		return "", errors.New("VAPID private key missing")
	}
	hdrJSON, _ := json.Marshal(map[string]string{"typ": "JWT", "alg": "ES256"})
	claimsJSON, _ := json.Marshal(map[string]any{
		"aud": audience,
		"exp": now.Add(12 * time.Hour).Unix(),
		"sub": subject,
	})
	signingInput := base64.RawURLEncoding.EncodeToString(hdrJSON) + "." + base64.RawURLEncoding.EncodeToString(claimsJSON)
	sum := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, priv, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	jwt := signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
	return fmt.Sprintf("vapid t=%s, k=%s", jwt, pubB64), nil
}

func (s *WebPushService) UpsertSubscription(ctx context.Context, tenantID, principalID uuid.UUID, endpoint, p256dh, auth, ua string) (WebPushSubscription, error) {
	if s == nil {
		return WebPushSubscription{}, errors.New("db unavailable")
	}
	if principalID == uuid.Nil {
		return WebPushSubscription{}, fmt.Errorf("%w: principal is required", ErrWebPushInvalidInput)
	}
	endpoint = strings.TrimSpace(endpoint)
	if err := validatePushSubscriptionInput(endpoint, s.allowLocal); err != nil {
		return WebPushSubscription{}, fmt.Errorf("%w: %v", ErrWebPushInvalidInput, err)
	}
	p256dh = strings.TrimSpace(p256dh)
	auth = strings.TrimSpace(auth)
	if _, err := EncryptWebPushPayload([]byte("{}"), p256dh, auth); err != nil {
		return WebPushSubscription{}, fmt.Errorf("%w: %v", ErrWebPushInvalidInput, err)
	}
	if s.pool == nil {
		return WebPushSubscription{}, errors.New("db unavailable")
	}
	ua = truncatePushText(ua, 256)
	var out WebPushSubscription
	err := s.pool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		var ownEndpoints, sameEndpoint int
		if cerr := tx.QueryRow(ctx, `
			SELECT count(*) FILTER (WHERE endpoint <> $3), count(*) FILTER (WHERE endpoint = $3)
			FROM web_push_subscriptions
			WHERE tenant_id = $1 AND principal_id = $2
		`, tenantID, principalID, endpoint).Scan(&ownEndpoints, &sameEndpoint); cerr != nil {
			return cerr
		}
		if qerr := checkPushSubscriptionQuota(ownEndpoints, sameEndpoint); qerr != nil {
			return qerr
		}
		// An endpoint is a browser capability URL: never let another principal take over an
		// existing row by re-subscribing the same endpoint. The WHERE guard makes the upsert a
		// no-op (no RETURNING row) when the owner differs, which is surfaced as ErrWebPushEndpointTaken.
		qerr := tx.QueryRow(ctx, `
			INSERT INTO web_push_subscriptions (tenant_id, principal_id, endpoint, p256dh, auth, user_agent)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (tenant_id, endpoint)
			DO UPDATE SET p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth, user_agent = EXCLUDED.user_agent
			WHERE web_push_subscriptions.principal_id = EXCLUDED.principal_id
			RETURNING id, principal_id, endpoint, user_agent, created_at, last_used_at
		`, tenantID, principalID, endpoint, p256dh, auth, ua).
			Scan(&out.ID, &out.PrincipalID, &out.Endpoint, &out.UserAgent, &out.CreatedAt, &out.LastUsedAt)
		if errors.Is(qerr, pgx.ErrNoRows) {
			return ErrWebPushEndpointTaken
		}
		return qerr
	})
	if err != nil {
		return WebPushSubscription{}, err
	}
	return out, nil
}

func (s *WebPushService) ListSubscriptions(ctx context.Context, tenantID, principalID uuid.UUID) ([]WebPushSubscription, error) {
	if s == nil || s.pool == nil {
		return nil, errors.New("db unavailable")
	}
	out := make([]WebPushSubscription, 0)
	err := s.pool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, principal_id, endpoint, user_agent, created_at, last_used_at
			FROM web_push_subscriptions
			WHERE tenant_id = $1 AND principal_id = $2
			ORDER BY created_at DESC
		`, tenantID, principalID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var sub WebPushSubscription
			if err := rows.Scan(&sub.ID, &sub.PrincipalID, &sub.Endpoint, &sub.UserAgent, &sub.CreatedAt, &sub.LastUsedAt); err != nil {
				return err
			}
			out = append(out, sub)
		}
		return rows.Err()
	})
	return out, err
}

func (s *WebPushService) DeleteSubscription(ctx context.Context, tenantID, principalID uuid.UUID, id uuid.UUID, endpoint string) error {
	if s == nil || s.pool == nil {
		return errors.New("db unavailable")
	}
	return s.pool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		if id != uuid.Nil {
			_, err := tx.Exec(ctx, `DELETE FROM web_push_subscriptions WHERE tenant_id = $1 AND principal_id = $2 AND id = $3`, tenantID, principalID, id)
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM web_push_subscriptions WHERE tenant_id = $1 AND principal_id = $2 AND endpoint = $3`, tenantID, principalID, strings.TrimSpace(endpoint))
		return err
	})
}

func pushString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func truncatePushText(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if maxRunes <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes])
}

// BuildApprovalPushPayload converts a conversation.task gate_create SSE payload into a Web Push
// notification. It fails closed: non-gate events, gate events missing conversation_id/gate_id,
// and events without an explicit non-empty human recipient set produce no push at all (never a
// tenant-wide blast, which would leak approval questions to unrelated members).
func BuildApprovalPushPayload(eventType string, payload any, recipients map[uuid.UUID]struct{}) ([]uuid.UUID, []byte, bool) {
	if eventType != "conversation.task" {
		return nil, nil, false
	}
	m, ok := payload.(map[string]any)
	if !ok {
		return nil, nil, false
	}
	if strings.ToLower(pushString(m["action"])) != "gate_create" {
		return nil, nil, false
	}
	convID := pushString(m["conversation_id"])
	gateID := pushString(m["gate_id"])
	if convID == "" || gateID == "" {
		return nil, nil, false
	}
	ids := make([]uuid.UUID, 0, len(recipients))
	for pid := range recipients {
		if pid != uuid.Nil {
			ids = append(ids, pid)
		}
	}
	if len(ids) == 0 {
		return nil, nil, false
	}
	body := truncatePushText(pushString(m["question"]), 200)
	if body == "" {
		body = "有新的审批请求待处理"
	}
	data := map[string]any{
		"type":            "approval_gate",
		"title":           "XINGYU 审批请求",
		"body":            body,
		"conversation_id": convID,
		"gate_id":         gateID,
	}
	if room := pushString(m["room"]); room != "" {
		data["room"] = room
	}
	if taskID := pushString(m["message_id"]); taskID != "" {
		data["task_id"] = taskID
	}
	if opts, ok := m["options"]; ok && opts != nil {
		data["options"] = opts
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, nil, false
	}
	return ids, raw, true
}

// HandleSSEEvent can be passed to SSEHub.SetBroadcastHook to push new approval cards asynchronously.
func (s *WebPushService) HandleSSEEvent(tenantID uuid.UUID, eventType string, payload any, recipients map[uuid.UUID]struct{}) {
	if !s.Enabled() || s.pool == nil {
		return
	}
	ids, raw, ok := BuildApprovalPushPayload(eventType, payload, recipients)
	if !ok || len(ids) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = s.sendToTenant(ctx, tenantID, ids, raw)
	}()
}

func (s *WebPushService) sendToTenant(ctx context.Context, tenantID uuid.UUID, principalIDs []uuid.UUID, payload []byte) error {
	if len(principalIDs) == 0 {
		return nil
	}
	var subs []WebPushSubscription
	err := s.pool.WithTenantTx(ctx, tenantID, func(tx pgx.Tx) error {
		rows, qerr := tx.Query(ctx, `
			SELECT id, principal_id, endpoint, p256dh, auth
			FROM web_push_subscriptions
			WHERE tenant_id = $1 AND principal_id = ANY($2)
			ORDER BY created_at ASC, id ASC
			LIMIT $3
		`, tenantID, principalIDs, maxPushDeliveriesPerEvent)
		if qerr != nil {
			return qerr
		}
		defer rows.Close()
		for rows.Next() {
			var sub WebPushSubscription
			if err := rows.Scan(&sub.ID, &sub.PrincipalID, &sub.Endpoint, &sub.P256dh, &sub.Auth); err != nil {
				return err
			}
			subs = append(subs, sub)
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	if len(subs) >= maxPushDeliveriesPerEvent {
		slog.Warn("webpush fanout truncated", "tenant_id", tenantID, "limit", maxPushDeliveriesPerEvent)
	}
	if len(subs) == 0 {
		return nil
	}
	results := s.deliverPushBatch(ctx, subs, payload)
	// Bookkeeping must still run after the shared send budget is spent (so stale 404/410
	// endpoints are removed), therefore it is detached from ctx cancellation with its own deadline.
	bookCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pushBookkeepingTimeout)
	defer cancel()
	for _, res := range results {
		sub := res.sub
		if res.err != nil {
			slog.Warn("webpush send failed", "sub_id", sub.ID, "status", res.status, "err", res.err)
			continue
		}
		if res.status == http.StatusNotFound || res.status == http.StatusGone {
			_ = s.pool.WithTenantTx(bookCtx, tenantID, func(tx pgx.Tx) error {
				_, derr := tx.Exec(bookCtx, `DELETE FROM web_push_subscriptions WHERE tenant_id = $1 AND id = $2`, tenantID, sub.ID)
				return derr
			})
			continue
		}
		if res.status >= 200 && res.status < 300 {
			_ = s.pool.WithTenantTx(bookCtx, tenantID, func(tx pgx.Tx) error {
				_, uerr := tx.Exec(bookCtx, `UPDATE web_push_subscriptions SET last_used_at = NOW() WHERE tenant_id = $1 AND id = $2`, tenantID, sub.ID)
				return uerr
			})
		}
	}
	return nil
}

// pushDeliveryResult carries the outcome of one push attempt so DB bookkeeping can run after
// all concurrent sends have finished.
type pushDeliveryResult struct {
	sub    WebPushSubscription
	status int
	err    error
}

// deliverPushBatch sends payload to subs with bounded concurrency and a per-delivery timeout.
// A single slow or hung push service must not starve the rest of the fanout within the shared
// event budget.
func (s *WebPushService) deliverPushBatch(ctx context.Context, subs []WebPushSubscription, payload []byte) []pushDeliveryResult {
	results := make([]pushDeliveryResult, len(subs))
	if len(subs) == 0 {
		return results
	}
	sem := make(chan struct{}, pushSendConcurrency)
	var wg sync.WaitGroup
	for i := range subs {
		wg.Add(1)
		go func(idx int, sub WebPushSubscription) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				results[idx] = pushDeliveryResult{sub: sub, err: ctx.Err()}
				return
			}
			defer func() { <-sem }()
			sctx, cancel := context.WithTimeout(ctx, pushPerDeliveryTimeout)
			defer cancel()
			status, err := s.SendOne(sctx, sub, payload)
			results[idx] = pushDeliveryResult{sub: sub, status: status, err: err}
		}(i, subs[i])
	}
	wg.Wait()
	return results
}

// SendOne encrypts and POSTs one RFC 8291/8292 Web Push message.
func (s *WebPushService) SendOne(ctx context.Context, sub WebPushSubscription, payload []byte) (int, error) {
	if !s.Enabled() {
		return 0, errors.New("webpush disabled")
	}
	u, err := ValidatePushEndpoint(sub.Endpoint, s.allowLocal)
	if err != nil {
		return 0, err
	}
	body, err := EncryptWebPushPayload(payload, sub.P256dh, sub.Auth)
	if err != nil {
		return 0, err
	}
	audience := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
	authHdr, err := SignVAPIDHeader(s.privKey, s.pubKeyB64, audience, s.subject, time.Now().UTC())
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", authHdr)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", "300")
	req.Header.Set("Urgency", "high")
	client := s.httpClient
	switch {
	case s.allowLocal:
		client = newPushHTTPClient(true)
	case client == nil:
		client = newPushHTTPClient(false)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	return resp.StatusCode, nil
}

// refusePushRedirect blocks redirect following: a push service redirect must never receive the
// VAPID Authorization header or encrypted payload on a different origin, and 3xx replies to a
// push POST are treated as delivery failures.
func refusePushRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

// newPushHTTPClient returns a client for outbound Web Push POSTs. Proxy is disabled (push
// services must be reached directly) and the dialer re-validates the resolved IP against the
// SSRF blocklist at connect time to defeat DNS rebinding.
func newPushHTTPClient(allowLocal bool) *http.Client {
	return &http.Client{
		Timeout:       8 * time.Second,
		Transport:     newPushTransport(allowLocal),
		CheckRedirect: refusePushRedirect,
	}
}

func newPushTransport(allowLocal bool) *http.Transport {
	return &http.Transport{
		Proxy:                 nil,
		DialContext:           safePushDialContext(allowLocal),
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 6 * time.Second,
		MaxIdleConns:          16,
		IdleConnTimeout:       30 * time.Second,
	}
}

func safePushDialContext(allowLocal bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if allowLocal {
			return dialer.DialContext(ctx, network, addr)
		}
		ips, rerr := resolveAllowedPushIPs(ctx, host, func(ctx context.Context, h string) ([]net.IPAddr, error) {
			return net.DefaultResolver.LookupIPAddr(ctx, h)
		})
		if rerr != nil {
			return nil, rerr
		}
		var lastErr error
		for _, ip := range ips {
			conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
			if derr == nil {
				return conn, nil
			}
			lastErr = derr
		}
		if lastErr == nil {
			lastErr = errors.New("no allowed push endpoint addresses")
		}
		return nil, lastErr
	}
}

func resolveAllowedPushIPs(ctx context.Context, host string, lookup func(context.Context, string) ([]net.IPAddr, error)) ([]net.IPAddr, error) {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return nil, errors.New("empty push endpoint host")
	}
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, errors.New("push endpoint host disallowed")
	}
	if ip := net.ParseIP(host); ip != nil {
		if isDisallowedPushIP(ip) {
			return nil, errors.New("push endpoint IP disallowed")
		}
		return []net.IPAddr{{IP: ip}}, nil
	}
	addrs, err := lookup(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve push endpoint: %w", err)
	}
	out := make([]net.IPAddr, 0, len(addrs))
	for _, a := range addrs {
		if a.IP == nil || isDisallowedPushIP(a.IP) {
			continue
		}
		out = append(out, a)
	}
	if len(out) == 0 {
		return nil, errors.New("push endpoint resolves to disallowed address")
	}
	return out, nil
}

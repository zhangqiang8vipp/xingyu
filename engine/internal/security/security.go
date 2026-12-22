package security

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xingyu/engine/internal/domain"
	"golang.org/x/crypto/argon2"
)

// HashPassword hashes a plaintext password with Argon2id (OWASP recommended parameters).
func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	const (
		timeCost  = 3
		memoryKiB = 64 * 1024
		threads   = 2
		keyLen    = 32
	)
	hash := argon2.IDKey([]byte(password), salt, timeCost, memoryKiB, threads, keyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, memoryKiB, timeCost, threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

// VerifyPassword verifies a plaintext password against an Argon2id encoded hash.
func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var mem uint32
	var t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &t, &p); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, t, mem, p, uint32(len(expected)))
	return subtle.ConstantTimeCompare(got, expected) == 1
}

// SHA256Hex returns the lowercase SHA-256 hex digest of input.
func SHA256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// SHA256Bytes returns the lowercase SHA-256 hex digest of bytes.
func SHA256Bytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// IsBlockedIP returns true for loopback, private, link-local, multicast, or unspecified IPs.
func IsBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	return addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		addr.IsInterfaceLocalMulticast()
}

// ValidateExternalURL checks scheme and host before making outbound requests.
func ValidateExternalURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, domain.NewError(http.StatusUnprocessableEntity, domain.ErrSSRFBlocked, "invalid URL", nil)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, domain.NewError(http.StatusUnprocessableEntity, domain.ErrSSRFBlocked, "only http/https URLs are allowed", nil)
	}
	host := u.Hostname()
	if host == "" || strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".local") {
		return nil, domain.NewError(http.StatusUnprocessableEntity, domain.ErrSSRFBlocked, "local hostnames are blocked", nil)
	}
	if ip := net.ParseIP(host); ip != nil {
		if IsBlockedIP(ip) {
			return nil, domain.NewError(http.StatusUnprocessableEntity, domain.ErrSSRFBlocked, "private or loopback IP is blocked", nil)
		}
	} else if ip, ok := parseLegacyIPv4(host); ok && IsBlockedIP(ip) {
		// Reject inet_aton-style shorthands such as 2130706433, 0x7f000001, 0177.0.0.1, 127.1
		// before any DNS/HTTP work so they consistently return 422 SSRF_BLOCKED, not 500.
		return nil, domain.NewError(http.StatusUnprocessableEntity, domain.ErrSSRFBlocked, "private or loopback IP is blocked", nil)
	}
	return u, nil
}

// parseLegacyIPv4 parses inet_aton numeric IPv4 forms (decimal dword, hex, octal, and 1-4
// dot-separated parts) that browsers/curl may interpret as loopback or private addresses.
func parseLegacyIPv4(host string) (net.IP, bool) {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "" {
		return nil, false
	}
	parts := strings.Split(h, ".")
	if len(parts) < 1 || len(parts) > 4 {
		return nil, false
	}
	vals := make([]uint64, 0, 4)
	for _, p := range parts {
		if p == "" {
			return nil, false
		}
		var v uint64
		var err error
		switch {
		case strings.HasPrefix(p, "0x"):
			if len(p) == 2 {
				return nil, false
			}
			v, err = strconv.ParseUint(p[2:], 16, 32)
		case len(p) > 1 && strings.HasPrefix(p, "0"):
			v, err = strconv.ParseUint(p[1:], 8, 32)
		default:
			v, err = strconv.ParseUint(p, 10, 32)
		}
		if err != nil {
			return nil, false
		}
		vals = append(vals, v)
	}
	var b [4]byte
	switch len(vals) {
	case 1:
		if vals[0] > 0xffffffff {
			return nil, false
		}
		b = [4]byte{byte(vals[0] >> 24), byte(vals[0] >> 16), byte(vals[0] >> 8), byte(vals[0])}
	case 2:
		if vals[0] > 0xff || vals[1] > 0xffffff {
			return nil, false
		}
		b = [4]byte{byte(vals[0]), byte(vals[1] >> 16), byte(vals[1] >> 8), byte(vals[1])}
	case 3:
		if vals[0] > 0xff || vals[1] > 0xff || vals[2] > 0xffff {
			return nil, false
		}
		b = [4]byte{byte(vals[0]), byte(vals[1]), byte(vals[2] >> 8), byte(vals[2])}
	case 4:
		for i := 0; i < 4; i++ {
			if vals[i] > 0xff {
				return nil, false
			}
			b[i] = byte(vals[i])
		}
	}
	return net.IPv4(b[0], b[1], b[2], b[3]), true
}

// NewSSRFSafeClient builds an HTTP client that resolves DNS and blocks private/loopback/metadata IPs on every hop.
func NewSSRFSafeClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     60 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, domain.NewError(http.StatusUnprocessableEntity, domain.ErrSSRFBlocked, "host resolved to no IPs", nil)
			}
			for _, ipAddr := range ips {
				if IsBlockedIP(ipAddr.IP) {
					return nil, domain.NewError(http.StatusUnprocessableEntity, domain.ErrSSRFBlocked, "blocked SSRF target IP", nil)
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return domain.NewError(http.StatusUnprocessableEntity, domain.ErrSSRFBlocked, "too many redirects", nil)
			}
			_, err := ValidateExternalURL(req.URL.String())
			return err
		},
	}
}

// RateLimiter implements a lightweight per-key token bucket rate limiter.
type RateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	rpm     int
}

type bucket struct {
	tokens float64
	last   time.Time
}

func NewRateLimiter(rpm int) *RateLimiter {
	if rpm <= 0 {
		rpm = 120
	}
	return &RateLimiter{
		buckets: make(map[string]*bucket),
		rpm:     rpm,
	}
}

func (rl *RateLimiter) Allow(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	b, ok := rl.buckets[key]
	if !ok {
		rl.buckets[key] = &bucket{tokens: float64(rl.rpm - 1), last: now}
		return true
	}
	elapsed := now.Sub(b.last).Minutes()
	b.tokens += elapsed * float64(rl.rpm)
	if b.tokens > float64(rl.rpm) {
		b.tokens = float64(rl.rpm)
	}
	b.last = now
	if b.tokens < 1.0 {
		return false
	}
	b.tokens -= 1.0
	return true
}

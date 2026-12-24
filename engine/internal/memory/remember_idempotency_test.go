package memory

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xingyu/engine/internal/domain"
)

func TestValidateRememberInputIdempotencyKey(t *testing.T) {
	v := RememberInput{IdempotencyKey: "  retry-key-001  "}
	if err := ValidateRememberInput(&v); err != nil {
		t.Fatalf("valid idempotency_key rejected: %v", err)
	}
	if v.IdempotencyKey != "retry-key-001" {
		t.Fatalf("idempotency_key not trimmed: %q", v.IdempotencyKey)
	}
	empty := RememberInput{IdempotencyKey: "   "}
	if err := ValidateRememberInput(&empty); err != nil || empty.IdempotencyKey != "" {
		t.Fatalf("blank idempotency_key should normalize to empty: key=%q err=%v", empty.IdempotencyKey, err)
	}
	maxKey := strings.Repeat("k", maxIdempotencyKeyBytes)
	if err := ValidateRememberInput(&RememberInput{IdempotencyKey: maxKey}); err != nil {
		t.Fatalf("128-byte idempotency_key rejected: %v", err)
	}
	for _, key := range []string{
		strings.Repeat("k", maxIdempotencyKeyBytes+1),
		"has space",
		"tab\tkey",
		"line\nbreak",
		"ctrl\x01key",
	} {
		v := RememberInput{IdempotencyKey: key}
		err := ValidateRememberInput(&v)
		appErr, ok := err.(*domain.AppError)
		if !ok || appErr.HTTPStatus != http.StatusBadRequest || appErr.Message != "idempotency_key must be at most 128 bytes without whitespace or control characters" {
			t.Errorf("idempotency_key=%q: err=%#v", key, err)
		}
	}
	// Invalid enum still reports before the idempotency key check.
	v = RememberInput{MemoryType: "bogus", IdempotencyKey: "has space"}
	if err := ValidateRememberInput(&v); err == nil || !strings.Contains(err.Error(), "memory_type must be one of") {
		t.Errorf("enum error should win, got %v", err)
	}
}

func TestIdempotencySourceHash(t *testing.T) {
	h1 := idempotencySourceHash("retry-key-001")
	h2 := idempotencySourceHash("retry-key-001")
	h3 := idempotencySourceHash("retry-key-002")
	if h1 != h2 {
		t.Fatal("idempotency hash is not deterministic")
	}
	if h1 == h3 {
		t.Fatal("different keys produced the same hash")
	}
	if !strings.HasPrefix(h1, "idem:") || len(h1) != len("idem:")+64 {
		t.Fatalf("unexpected hash format: %q", h1)
	}
	if strings.Contains(h1, "retry-key-001") {
		t.Fatal("raw idempotency key leaked into hash tag")
	}
}

func TestRememberIdempotencySQLGuard(t *testing.T) {
	read := func(parts ...string) string {
		raw, err := os.ReadFile(filepath.Join(parts...))
		if err != nil {
			t.Fatalf("read %v: %v", parts, err)
		}
		return strings.ReplaceAll(string(raw), "\r\n", "\n")
	}
	svc := read("service.go")
	for _, want := range []string{
		"IdempotencyKey string         `json:\"idempotency_key,omitempty\"`",
		"const maxIdempotencyKeyBytes = 128",
		"func idempotencySourceHash(key string) string {",
		"return \"idem:\" + security.SHA256Bytes([]byte(key))",
		"idemHash := \"\"",
		"if in.IdempotencyKey != \"\" {",
		"idemHash = idempotencySourceHash(in.IdempotencyKey)",
		"WHERE owner_principal_id = $1 AND source_hash = $2",
		"ORDER BY created_at ASC\n\t\t\t\tLIMIT 1",
		"if !errors.Is(err, pgx.ErrNoRows) {",
		"content, content_hash, confidence, source_type, source_ref, source_hash, valid_until",
		"$10, $11, $12, $13, NULLIF($14, ''), NULLIF($16, ''), $15",
		"contentBytes, contentHash, in.Confidence, in.SourceType, in.SourceRef, in.ValidUntil, idemHash)",
	} {
		if !strings.Contains(svc, want) {
			t.Errorf("memory idempotency guard missing %q", want)
		}
	}
	idemPos := strings.Index(svc, "// 0. Idempotency replay")
	dedupPos := strings.Index(svc, "// 1. Exact dedup")
	if idemPos < 0 || dedupPos < 0 || idemPos > dedupPos {
		t.Errorf("idempotency replay must run before exact dedup: idem=%d dedup=%d", idemPos, dedupPos)
	}
	for _, banned := range []string{
		"IdempotencyKey,", // the raw key must never be stored or passed as a query parameter
		"source_hash = $1",
		"OFFSET ",
	} {
		if strings.Contains(svc, banned) {
			t.Errorf("memory idempotency guard still contains %q", banned)
		}
	}
	tools := read("..", "mcp", "tools_registry.go")
	if !strings.Contains(tools, "optional idempotency_key (at most 128 bytes, no whitespace or control characters) makes retries safe") {
		t.Error("memory_remember tool description is missing idempotency_key semantics")
	}
	manual := read("..", "mcp", "prompts_resources.go")
	if !strings.Contains(manual, "replay by the same owner returns the original memory with `deduplicated=true`") {
		t.Error("product manual is missing memory idempotency contract")
	}
	openapi := read("..", "httpapi", "openapi.go")
	if !strings.Contains(openapi, "optional idempotency_key (<=128 bytes, no whitespace/control) replays the original memory") {
		t.Error("openapi summary for POST /api/v1/memories is missing idempotency_key")
	}
}

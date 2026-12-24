package doc

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The document list cursor is an opaque raw-url-safe base64 token of (updated_at, id) that
// round-trips exactly and normalizes non-UTC timestamps.
func TestDocumentListCursorRoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 24, 3, 4, 5, 123456789, time.UTC)
	id := uuid.New()
	token := EncodeDocumentListCursor(at, id)
	if strings.ContainsAny(token, "+/=") {
		t.Fatalf("cursor must be raw url-safe base64 without padding, got %q", token)
	}
	got, ok := DecodeDocumentListCursor(token)
	if !ok || !got.UpdatedAt.Equal(at) || got.ID != id {
		t.Fatalf("roundtrip = %+v ok=%v, want at=%v id=%v", got, ok, at, id)
	}
	loc := time.FixedZone("CST", 8*3600)
	got, ok = DecodeDocumentListCursor(EncodeDocumentListCursor(at.In(loc), id))
	if !ok || !got.UpdatedAt.Equal(at) || got.ID != id {
		t.Fatalf("non-UTC roundtrip = %+v ok=%v", got, ok)
	}
	if _, ok := DecodeDocumentListCursor("  " + token + "  "); !ok {
		t.Error("cursor with surrounding whitespace should decode")
	}
}

func TestDecodeDocumentListCursorRejectsMalformed(t *testing.T) {
	validID := uuid.New()
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	at := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	bad := []string{
		"",
		"   ",
		"not-base64!!",
		base64.StdEncoding.EncodeToString([]byte("x")),
		enc("v2|" + at + "|" + validID.String()),
		enc(at + "|" + validID.String()),
		enc("v1|not-a-time|" + validID.String()),
		enc("v1|" + at + "|not-a-uuid"),
		enc("v1|" + at + "|" + uuid.Nil.String()),
		enc("v1|" + at + "|" + validID.String() + "|extra"),
		strings.Repeat("a", documentListCursorMaxBytes+1),
	}
	for _, raw := range bad {
		if _, ok := DecodeDocumentListCursor(raw); ok {
			t.Errorf("DecodeDocumentListCursor(%q) accepted malformed cursor", raw)
		}
	}
}

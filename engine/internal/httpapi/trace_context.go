package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
)

// W3C Trace Context (https://www.w3.org/TR/trace-context/) lightweight propagation.
// Parses an inbound traceparent header ("00-<32hex>-<16hex>-<2hex>") or mints a fresh
// trace/span ID pair using crypto/rand, echoing the child span header back to callers.

type traceContext struct {
	TraceID string
	SpanID  string
	Flags   string
	Header  string
}

func isLowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func isAllZero(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != '0' {
			return false
		}
	}
	return true
}

func randomHex(byteLen int) string {
	b := make([]byte, byteLen)
	_, _ = rand.Read(b)
	// Avoid all-zero IDs prohibited by W3C Trace Context.
	allZero := true
	for _, v := range b {
		if v != 0 {
			allZero = false
			break
		}
	}
	if allZero {
		b[byteLen-1] = 1
	}
	return hex.EncodeToString(b)
}

func parseOrStartTrace(incoming string) traceContext {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(incoming)), "-")
	flags := "01"
	traceID := ""
	if len(parts) == 4 &&
		len(parts[0]) == 2 && isLowerHex(parts[0]) && parts[0] != "ff" &&
		len(parts[1]) == 32 && isLowerHex(parts[1]) && !isAllZero(parts[1]) &&
		len(parts[2]) == 16 && isLowerHex(parts[2]) && !isAllZero(parts[2]) &&
		len(parts[3]) == 2 && isLowerHex(parts[3]) {
		traceID = parts[1]
		flags = parts[3]
	} else {
		traceID = randomHex(16)
	}
	spanID := randomHex(8)
	return traceContext{
		TraceID: traceID,
		SpanID:  spanID,
		Flags:   flags,
		Header:  "00-" + traceID + "-" + spanID + "-" + flags,
	}
}

func applyTraceContext(w http.ResponseWriter, req *http.Request) traceContext {
	tc := parseOrStartTrace(req.Header.Get("traceparent"))
	req.Header.Set("traceparent", tc.Header)
	w.Header().Set("traceparent", tc.Header)
	return tc
}

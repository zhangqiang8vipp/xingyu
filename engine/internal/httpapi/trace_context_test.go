package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseOrStartTrace(t *testing.T) {
	inbound := "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	tc := parseOrStartTrace(inbound)
	if tc.TraceID != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Fatalf("did not preserve trace id: %+v", tc)
	}
	if tc.SpanID == "00f067aa0ba902b7" || len(tc.SpanID) != 16 {
		t.Fatalf("expected fresh 16-hex span id: %+v", tc)
	}
	if !strings.HasPrefix(tc.Header, "00-"+tc.TraceID+"-"+tc.SpanID+"-01") {
		t.Fatalf("unexpected header: %q", tc.Header)
	}

	// All-zero or malformed traceparent must mint a fresh valid trace.
	for _, bad := range []string{"", "not-a-trace", "00-00000000000000000000000000000000-00f067aa0ba902b7-01", "ff-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"} {
		fresh := parseOrStartTrace(bad)
		if len(fresh.TraceID) != 32 || isAllZero(fresh.TraceID) || len(fresh.SpanID) != 16 || isAllZero(fresh.SpanID) {
			t.Fatalf("bad fresh trace for %q: %+v", bad, fresh)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("traceparent", inbound)
	rec := httptest.NewRecorder()
	applied := applyTraceContext(rec, req)
	if rec.Header().Get("traceparent") != applied.Header {
		t.Fatalf("response traceparent mismatch")
	}
}

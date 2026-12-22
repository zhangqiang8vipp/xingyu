package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMetricsObserveRoutePrometheus(t *testing.T) {
	m := NewMetrics()
	m.ObserveRoute("GET", "/api/v1/conversations/{id}/messages", http.StatusOK, 5*time.Millisecond)
	m.ObserveRoute("GET", "/api/v1/conversations/{id}/messages", http.StatusOK, 300*time.Millisecond)
	m.ObserveRoute("GET", "/api/v1/conversations/{id}/messages", http.StatusInternalServerError, 2000*time.Millisecond)
	m.ObserveRoute("POST", "/api/v1/conversations", http.StatusNotFound, 20*time.Millisecond)
	m.ObserveRoute("GET", "", http.StatusNotFound, 1*time.Millisecond)

	out := m.RenderPrometheus(nil)
	checks := []string{
		`xingyu_http_route_requests_total{method="GET",route="/api/v1/conversations/{id}/messages",class="2xx"} 2`,
		`xingyu_http_route_requests_total{method="GET",route="/api/v1/conversations/{id}/messages",class="5xx"} 1`,
		`xingyu_http_route_duration_ms_bucket{method="GET",route="/api/v1/conversations/{id}/messages",le="10"} 1`,
		`xingyu_http_route_duration_ms_bucket{method="GET",route="/api/v1/conversations/{id}/messages",le="50"} 1`,
		`xingyu_http_route_duration_ms_bucket{method="GET",route="/api/v1/conversations/{id}/messages",le="250"} 1`,
		`xingyu_http_route_duration_ms_bucket{method="GET",route="/api/v1/conversations/{id}/messages",le="1000"} 2`,
		`xingyu_http_route_duration_ms_bucket{method="GET",route="/api/v1/conversations/{id}/messages",le="+Inf"} 3`,
		`xingyu_http_route_duration_ms_sum{method="GET",route="/api/v1/conversations/{id}/messages"} 2305`,
		`xingyu_http_route_duration_ms_count{method="GET",route="/api/v1/conversations/{id}/messages"} 3`,
		`xingyu_http_route_requests_total{method="POST",route="/api/v1/conversations",class="4xx"} 1`,
		`xingyu_http_route_requests_total{method="GET",route="unmatched",class="4xx"} 1`,
	}
	for _, want := range checks {
		if !strings.Contains(out, want) {
			t.Fatalf("prometheus output missing %q\n%s", want, out)
		}
	}
}

func TestMetricsRoutePatternFromServeMux(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/conversations/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	m := NewMetrics()
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		mux.ServeHTTP(sw, r)
		m.ObserveRoute(r.Method, r.Pattern, sw.status, time.Since(start))
	})}

	req := httptest.NewRequest("GET", "/api/v1/conversations/abc/messages?limit=1", nil)
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)

	out := m.RenderPrometheus(nil)
	want := `xingyu_http_route_duration_ms_count{method="GET",route="/api/v1/conversations/{id}/messages"} 1`
	if !strings.Contains(out, want) {
		t.Fatalf("expected normalized route metric %q, got:\n%s", want, out)
	}
	if strings.Contains(out, "/conversations/abc/") {
		t.Fatalf("raw path leaked into route label:\n%s", out)
	}
}

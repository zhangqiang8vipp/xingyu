package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/xingyu/engine/internal/domain"
)

func TestMetricsSnapshotQuantiles(t *testing.T) {
	m := NewMetrics()
	// 5ms + 200ms + 2000ms => buckets [1,0,1,0,1], sum 2205ms.
	m.ObserveRoute("GET", "/api/v1/conversations/{id}/messages", http.StatusOK, 5*time.Millisecond)
	m.ObserveRoute("GET", "/api/v1/conversations/{id}/messages", http.StatusOK, 200*time.Millisecond)
	m.ObserveRoute("GET", "/api/v1/conversations/{id}/messages", http.StatusInternalServerError, 2000*time.Millisecond)
	m.ObserveRoute("POST", "/api/v1/conversations", http.StatusNotFound, 20*time.Millisecond)
	m.ObserveRoute("GET", "", http.StatusNotFound, 1*time.Millisecond)
	m.ObserveHTTP(http.StatusOK, 12*time.Millisecond)
	m.ObserveHTTP(http.StatusServiceUnavailable, 800*time.Millisecond)

	snap := m.Snapshot(nil)
	if len(snap.Routes) != 3 {
		t.Fatalf("routes = %d, want 3: %+v", len(snap.Routes), snap.Routes)
	}
	top := snap.Routes[0]
	if top.Method != "GET" || top.Route != "/api/v1/conversations/{id}/messages" {
		t.Fatalf("expected slowest route first, got %+v", top)
	}
	if top.Count != 3 || top.C2xx != 2 || top.C5xx != 1 || top.C4xx != 0 {
		t.Fatalf("status counts mismatch: %+v", top)
	}
	if top.ErrorRate != 0.3333 {
		t.Fatalf("error_rate = %v, want 0.3333", top.ErrorRate)
	}
	if top.AvgMs != 735 {
		t.Fatalf("avg_ms = %v, want 735", top.AvgMs)
	}
	// Bucket-interpolated estimates: P50 falls halfway inside the 50..250ms bucket => 150ms;
	// P95 falls into the >1000ms overflow bucket => max(1000, mean) => 1000ms.
	if top.P50Ms != 150 || top.P95Ms != 1000 {
		t.Fatalf("quantile estimates = (p50=%v,p95=%v), want (150,1000)", top.P50Ms, top.P95Ms)
	}
	if top.Le10 != 1 || top.Le50 != 0 || top.Le250 != 1 || top.Le1000 != 0 || top.Gt1000 != 1 {
		t.Fatalf("bucket counts mismatch: %+v", top)
	}
	// Second route: 20ms single sample sits in the 10..50ms bucket => midpoint estimate 30ms.
	second := snap.Routes[1]
	if second.Route != "/api/v1/conversations" || second.Count != 1 || second.ErrorRate != 1 || second.AvgMs != 20 || second.P50Ms != 30 {
		t.Fatalf("second route mismatch: %+v", second)
	}
	// Unmatched bucket merged under route="unmatched".
	last := snap.Routes[2]
	if last.Route != "unmatched" || last.C4xx != 1 {
		t.Fatalf("unmatched route mismatch: %+v", last)
	}
	if snap.HTTP.Total != 2 || snap.HTTP.C2xx != 1 || snap.HTTP.C5xx != 1 || snap.HTTP.ErrorRate != 0.5 {
		t.Fatalf("http aggregate mismatch: %+v", snap.HTTP)
	}
	if snap.HTTP.AvgMs != 406 || snap.HTTP.P50Ms != 50 || snap.HTTP.P95Ms != 925 {
		t.Fatalf("http latency aggregate mismatch: %+v", snap.HTTP)
	}
	if snap.UptimeSeconds <= 0 || snap.Goroutines <= 0 {
		t.Fatalf("process gauges missing: %+v", snap)
	}

	empty := NewMetrics().Snapshot(nil)
	if empty.HTTP.Total != 0 || empty.HTTP.AvgMs != 0 || empty.HTTP.P50Ms != 0 || len(empty.Routes) != 0 {
		t.Fatalf("empty snapshot mismatch: %+v", empty)
	}
	var nilMetrics *Metrics
	if s := nilMetrics.Snapshot(nil); len(s.Routes) != 0 {
		t.Fatalf("nil metrics snapshot should be empty: %+v", s)
	}
}

func TestOpsMetricsHandlerRequiresAdminScope(t *testing.T) {
	m := NewMetrics()
	m.ObserveRoute("GET", "/api/v1/ops/metrics", http.StatusOK, 4*time.Millisecond)
	r := &Router{metrics: m, svc: Services{}}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/ops/metrics", nil)
	rec := httptest.NewRecorder()
	r.getOpsMetrics(rec, req, &domain.PrincipalContext{RequestID: "req-test", Scopes: map[string]bool{"read": true}})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want 403", rec.Code)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", rec.Header().Get("Cache-Control"))
	}

	admin := &domain.PrincipalContext{RequestID: "req-test", Scopes: map[string]bool{"admin": true}}
	rec = httptest.NewRecorder()
	r.getOpsMetrics(rec, httptest.NewRequest(http.MethodGet, "/api/v1/ops/metrics", nil), admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Data MetricsSnapshot `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Data.Routes) != 1 || out.Data.Routes[0].Route != "/api/v1/ops/metrics" || out.Data.Routes[0].Count != 1 {
		t.Fatalf("route snapshot mismatch: %+v", out.Data.Routes)
	}
	if out.Data.HTTP.Total != 0 {
		t.Fatalf("unexpected http total: %+v", out.Data.HTTP)
	}

	// Router without metrics still answers with an empty snapshot.
	bare := &Router{svc: Services{}}
	rec = httptest.NewRecorder()
	bare.getOpsMetrics(rec, httptest.NewRequest(http.MethodGet, "/api/v1/ops/metrics", nil), admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("bare router status = %d, want 200", rec.Code)
	}
}

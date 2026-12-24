package httpapi

import (
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/domain"
)

type routeMetrics struct {
	method, route                   string
	count, sumMs                    int64
	le10, le50, le250, le1000, gt1s int64
	c2xx, c4xx, c5xx                int64
}

// Metrics provides lock-free Prometheus exposition metrics without external bloat.
type Metrics struct {
	HTTPRequestsTotal   atomic.Int64
	HTTPRequests2xx     atomic.Int64
	HTTPRequests4xx     atomic.Int64
	HTTPRequests5xx     atomic.Int64
	HTTPDurationMsSum   atomic.Int64
	HTTPDurationLe10ms  atomic.Int64
	HTTPDurationLe50ms  atomic.Int64
	HTTPDurationLe250ms atomic.Int64
	HTTPDurationLe1000  atomic.Int64
	HTTPDurationGt1000  atomic.Int64
	MCPRequestsTotal    atomic.Int64
	RAGSearchesTotal    atomic.Int64
	ActiveSSEStreams    atomic.Int64
	ActiveWSSessions    atomic.Int64
	PanicsRecovered     atomic.Int64
	startedAt           time.Time

	routeMu sync.Mutex
	routes  map[string]*routeMetrics
}

func NewMetrics() *Metrics {
	return &Metrics{startedAt: time.Now(), routes: map[string]*routeMetrics{}}
}

// ObserveRoute records latency and status for a matched ServeMux route template.
// Route templates are bounded (pattern from net/http ServeMux), keeping label cardinality low.
func (m *Metrics) ObserveRoute(method, pattern string, status int, d time.Duration) {
	if method == "" {
		method = "OTHER"
	}
	if pattern == "" {
		pattern = "unmatched"
	} else if sp := strings.IndexByte(pattern, ' '); sp >= 0 {
		// Go 1.22 ServeMux exposes patterns as "METHOD /path/{id}"; keep only the path template.
		pattern = strings.TrimSpace(pattern[sp+1:])
	}
	ms := d.Milliseconds()
	key := method + "\x00" + pattern
	m.routeMu.Lock()
	defer m.routeMu.Unlock()
	if m.routes == nil {
		m.routes = map[string]*routeMetrics{}
	}
	rm := m.routes[key]
	if rm == nil {
		if len(m.routes) >= 300 {
			return
		}
		rm = &routeMetrics{method: method, route: pattern}
		m.routes[key] = rm
	}
	rm.count++
	rm.sumMs += ms
	switch {
	case ms <= 10:
		rm.le10++
	case ms <= 50:
		rm.le50++
	case ms <= 250:
		rm.le250++
	case ms <= 1000:
		rm.le1000++
	default:
		rm.gt1s++
	}
	switch {
	case status >= 200 && status < 400:
		rm.c2xx++
	case status >= 400 && status < 500:
		rm.c4xx++
	default:
		rm.c5xx++
	}
}

// RouteMetricsSnapshot is the JSON view of one matched route template's latency counters.
// Latency quantiles are bucket-interpolated estimates over the 10/50/250/1000ms buckets
// (the >1000ms overflow bucket reports max(1000, mean)); they are not exact sample quantiles.
type RouteMetricsSnapshot struct {
	Method    string  `json:"method"`
	Route     string  `json:"route"`
	Count     int64   `json:"count"`
	C2xx      int64   `json:"c2xx"`
	C4xx      int64   `json:"c4xx"`
	C5xx      int64   `json:"c5xx"`
	SumMs     int64   `json:"sum_ms"`
	ErrorRate float64 `json:"error_rate"`
	AvgMs     float64 `json:"avg_ms"`
	P50Ms     float64 `json:"p50_ms"`
	P95Ms     float64 `json:"p95_ms"`
	Le10      int64   `json:"le_10ms"`
	Le50      int64   `json:"le_50ms"`
	Le250     int64   `json:"le_250ms"`
	Le1000    int64   `json:"le_1000ms"`
	Gt1000    int64   `json:"gt_1000ms"`
}

// HTTPMetricsSnapshot is the process-wide HTTP aggregate in JSON form.
type HTTPMetricsSnapshot struct {
	Total     int64   `json:"total"`
	C2xx      int64   `json:"c2xx"`
	C4xx      int64   `json:"c4xx"`
	C5xx      int64   `json:"c5xx"`
	SumMs     int64   `json:"sum_ms"`
	ErrorRate float64 `json:"error_rate"`
	AvgMs     float64 `json:"avg_ms"`
	P50Ms     float64 `json:"p50_ms"`
	P95Ms     float64 `json:"p95_ms"`
	Le10      int64   `json:"le_10ms"`
	Le50      int64   `json:"le_50ms"`
	Le250     int64   `json:"le_250ms"`
	Le1000    int64   `json:"le_1000ms"`
	Gt1000    int64   `json:"gt_1000ms"`
}

// MetricsSnapshot is the JSON body of GET /api/v1/ops/metrics.
type MetricsSnapshot struct {
	UptimeSeconds    float64                `json:"uptime_seconds"`
	Goroutines       int                    `json:"goroutines"`
	HTTP             HTTPMetricsSnapshot    `json:"http"`
	Routes           []RouteMetricsSnapshot `json:"routes"`
	MCPRequestsTotal int64                  `json:"mcp_requests_total"`
	RAGSearchesTotal int64                  `json:"rag_searches_total"`
	ActiveSSEStreams int64                  `json:"active_sse_streams"`
	ActiveWSSessions int64                  `json:"active_ws_sessions"`
	PanicsRecovered  int64                  `json:"panics_recovered"`
	DBPool           map[string]int32       `json:"db_pool,omitempty"`
}

var routeHistBounds = [4]float64{10, 50, 250, 1000}

// histQuantileMs estimates a latency quantile from exclusive histogram buckets
// [<=10, <=50, <=250, <=1000, >1000]. Returns 0 when count is 0.
func histQuantileMs(q float64, count, sumMs int64, buckets [5]int64) float64 {
	if count <= 0 {
		return 0
	}
	target := q * float64(count)
	cum := 0.0
	lower := 0.0
	for i := 0; i < 4; i++ {
		c := float64(buckets[i])
		if c > 0 && cum+c >= target {
			pos := (target - cum) / c
			if pos < 0 {
				pos = 0
			}
			if pos > 1 {
				pos = 1
			}
			return round1ms(lower + (routeHistBounds[i]-lower)*pos)
		}
		cum += c
		lower = routeHistBounds[i]
	}
	avg := float64(sumMs) / float64(count)
	if avg < lower {
		avg = lower
	}
	return round1ms(avg)
}

func round1ms(v float64) float64 {
	return math.Round(v*10) / 10
}

func ratioOrZero(n, d int64) float64 {
	if d <= 0 {
		return 0
	}
	return math.Round(float64(n)/float64(d)*10000) / 10000
}

// Snapshot returns a structured view of the current in-process metrics for dashboards and
// load-test aggregation. Routes are ordered by estimated P95 desc, then request count desc.
func (m *Metrics) Snapshot(appPool *db.Pool) MetricsSnapshot {
	if m == nil {
		m = NewMetrics()
	}
	le10 := m.HTTPDurationLe10ms.Load()
	le50 := m.HTTPDurationLe50ms.Load()
	le250 := m.HTTPDurationLe250ms.Load()
	le1000 := m.HTTPDurationLe1000.Load()
	gt1s := m.HTTPDurationGt1000.Load()
	total := m.HTTPRequestsTotal.Load()
	sumMs := m.HTTPDurationMsSum.Load()
	c4 := m.HTTPRequests4xx.Load()
	c5 := m.HTTPRequests5xx.Load()
	uptime := math.Round(time.Since(m.startedAt).Seconds()*1000) / 1000
	if uptime <= 0 {
		uptime = 0.001
	}
	snap := MetricsSnapshot{
		UptimeSeconds:    uptime,
		Goroutines:       runtime.NumGoroutine(),
		MCPRequestsTotal: m.MCPRequestsTotal.Load(),
		RAGSearchesTotal: m.RAGSearchesTotal.Load(),
		ActiveSSEStreams: m.ActiveSSEStreams.Load(),
		ActiveWSSessions: m.ActiveWSSessions.Load(),
		PanicsRecovered:  m.PanicsRecovered.Load(),
		Routes:           []RouteMetricsSnapshot{},
	}
	var avgAll float64
	if total > 0 {
		avgAll = round1ms(float64(sumMs) / float64(total))
	}
	snap.HTTP = HTTPMetricsSnapshot{
		Total: total, C2xx: m.HTTPRequests2xx.Load(), C4xx: c4, C5xx: c5, SumMs: sumMs,
		ErrorRate: ratioOrZero(c4+c5, total), AvgMs: avgAll,
		P50Ms: histQuantileMs(0.50, total, sumMs, [5]int64{le10, le50, le250, le1000, gt1s}),
		P95Ms: histQuantileMs(0.95, total, sumMs, [5]int64{le10, le50, le250, le1000, gt1s}),
		Le10:  le10, Le50: le50, Le250: le250, Le1000: le1000, Gt1000: gt1s,
	}

	m.routeMu.Lock()
	routes := make([]RouteMetricsSnapshot, 0, len(m.routes))
	for _, rm := range m.routes {
		buckets := [5]int64{rm.le10, rm.le50, rm.le250, rm.le1000, rm.gt1s}
		avg := 0.0
		if rm.count > 0 {
			avg = round1ms(float64(rm.sumMs) / float64(rm.count))
		}
		routes = append(routes, RouteMetricsSnapshot{
			Method: rm.method, Route: rm.route, Count: rm.count,
			C2xx: rm.c2xx, C4xx: rm.c4xx, C5xx: rm.c5xx, SumMs: rm.sumMs,
			ErrorRate: ratioOrZero(rm.c4xx+rm.c5xx, rm.count), AvgMs: avg,
			P50Ms: histQuantileMs(0.50, rm.count, rm.sumMs, buckets),
			P95Ms: histQuantileMs(0.95, rm.count, rm.sumMs, buckets),
			Le10:  rm.le10, Le50: rm.le50, Le250: rm.le250, Le1000: rm.le1000, Gt1000: rm.gt1s,
		})
	}
	m.routeMu.Unlock()
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].P95Ms != routes[j].P95Ms {
			return routes[i].P95Ms > routes[j].P95Ms
		}
		if routes[i].Count != routes[j].Count {
			return routes[i].Count > routes[j].Count
		}
		if routes[i].Method != routes[j].Method {
			return routes[i].Method < routes[j].Method
		}
		return routes[i].Route < routes[j].Route
	})
	snap.Routes = routes

	if appPool != nil {
		st := appPool.Stat()
		snap.DBPool = map[string]int32{
			"acquired_conns": st.AcquiredConns(),
			"idle_conns":     st.IdleConns(),
			"total_conns":    st.TotalConns(),
			"max_conns":      st.MaxConns(),
		}
	}
	return snap
}

func promLabelValue(v string) string {
	if !strings.ContainsAny(v, "\\\"\n") {
		return v
	}
	return strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n").Replace(v)
}

func (m *Metrics) ObserveHTTP(status int, d time.Duration) {
	m.HTTPRequestsTotal.Add(1)
	switch {
	case status >= 200 && status < 400:
		m.HTTPRequests2xx.Add(1)
	case status >= 400 && status < 500:
		m.HTTPRequests4xx.Add(1)
	default:
		m.HTTPRequests5xx.Add(1)
	}
	ms := d.Milliseconds()
	m.HTTPDurationMsSum.Add(ms)
	switch {
	case ms <= 10:
		m.HTTPDurationLe10ms.Add(1)
	case ms <= 50:
		m.HTTPDurationLe50ms.Add(1)
	case ms <= 250:
		m.HTTPDurationLe250ms.Add(1)
	case ms <= 1000:
		m.HTTPDurationLe1000.Add(1)
	default:
		m.HTTPDurationGt1000.Add(1)
	}
}

func (m *Metrics) RenderPrometheus(appPool *db.Pool) string {
	var b strings.Builder
	b.WriteString("# HELP xingyu_up Engine liveness indicator\n# TYPE xingyu_up gauge\nxingyu_up 1\n")
	fmt.Fprintf(&b, "# HELP xingyu_uptime_seconds Process uptime in seconds\n# TYPE xingyu_uptime_seconds gauge\nxingyu_uptime_seconds %.2f\n", time.Since(m.startedAt).Seconds())
	fmt.Fprintf(&b, "# HELP xingyu_goroutines Number of active goroutines\n# TYPE xingyu_goroutines gauge\nxingyu_goroutines %d\n", runtime.NumGoroutine())

	b.WriteString("# HELP xingyu_http_requests_total Total HTTP requests by status class\n# TYPE xingyu_http_requests_total counter\n")
	fmt.Fprintf(&b, "xingyu_http_requests_total{class=\"2xx\"} %d\n", m.HTTPRequests2xx.Load())
	fmt.Fprintf(&b, "xingyu_http_requests_total{class=\"4xx\"} %d\n", m.HTTPRequests4xx.Load())
	fmt.Fprintf(&b, "xingyu_http_requests_total{class=\"5xx\"} %d\n", m.HTTPRequests5xx.Load())

	le10 := m.HTTPDurationLe10ms.Load()
	le50 := le10 + m.HTTPDurationLe50ms.Load()
	le250 := le50 + m.HTTPDurationLe250ms.Load()
	le1000 := le250 + m.HTTPDurationLe1000.Load()
	inf := le1000 + m.HTTPDurationGt1000.Load()
	b.WriteString("# HELP xingyu_http_request_duration_ms HTTP request latency histogram in ms\n# TYPE xingyu_http_request_duration_ms histogram\n")
	fmt.Fprintf(&b, "xingyu_http_request_duration_ms_bucket{le=\"10\"} %d\n", le10)
	fmt.Fprintf(&b, "xingyu_http_request_duration_ms_bucket{le=\"50\"} %d\n", le50)
	fmt.Fprintf(&b, "xingyu_http_request_duration_ms_bucket{le=\"250\"} %d\n", le250)
	fmt.Fprintf(&b, "xingyu_http_request_duration_ms_bucket{le=\"1000\"} %d\n", le1000)
	fmt.Fprintf(&b, "xingyu_http_request_duration_ms_bucket{le=\"+Inf\"} %d\n", inf)
	fmt.Fprintf(&b, "xingyu_http_request_duration_ms_sum %d\n", m.HTTPDurationMsSum.Load())
	fmt.Fprintf(&b, "xingyu_http_request_duration_ms_count %d\n", inf)

	m.routeMu.Lock()
	routeList := make([]routeMetrics, 0, len(m.routes))
	for _, rm := range m.routes {
		routeList = append(routeList, *rm)
	}
	m.routeMu.Unlock()
	sort.Slice(routeList, func(i, j int) bool {
		if routeList[i].method != routeList[j].method {
			return routeList[i].method < routeList[j].method
		}
		return routeList[i].route < routeList[j].route
	})
	if len(routeList) > 0 {
		b.WriteString("# HELP xingyu_http_route_requests_total HTTP requests by matched route template and status class\n# TYPE xingyu_http_route_requests_total counter\n")
		for _, rm := range routeList {
			labels := fmt.Sprintf("method=\"%s\",route=\"%s\"", promLabelValue(rm.method), promLabelValue(rm.route))
			fmt.Fprintf(&b, "xingyu_http_route_requests_total{%s,class=\"2xx\"} %d\n", labels, rm.c2xx)
			fmt.Fprintf(&b, "xingyu_http_route_requests_total{%s,class=\"4xx\"} %d\n", labels, rm.c4xx)
			fmt.Fprintf(&b, "xingyu_http_route_requests_total{%s,class=\"5xx\"} %d\n", labels, rm.c5xx)
		}
		b.WriteString("# HELP xingyu_http_route_duration_ms HTTP request latency by matched route template in ms\n# TYPE xingyu_http_route_duration_ms histogram\n")
		for _, rm := range routeList {
			labels := fmt.Sprintf("method=\"%s\",route=\"%s\"", promLabelValue(rm.method), promLabelValue(rm.route))
			le10 := rm.le10
			le50 := le10 + rm.le50
			le250 := le50 + rm.le250
			le1000 := le250 + rm.le1000
			inf := le1000 + rm.gt1s
			fmt.Fprintf(&b, "xingyu_http_route_duration_ms_bucket{%s,le=\"10\"} %d\n", labels, le10)
			fmt.Fprintf(&b, "xingyu_http_route_duration_ms_bucket{%s,le=\"50\"} %d\n", labels, le50)
			fmt.Fprintf(&b, "xingyu_http_route_duration_ms_bucket{%s,le=\"250\"} %d\n", labels, le250)
			fmt.Fprintf(&b, "xingyu_http_route_duration_ms_bucket{%s,le=\"1000\"} %d\n", labels, le1000)
			fmt.Fprintf(&b, "xingyu_http_route_duration_ms_bucket{%s,le=\"+Inf\"} %d\n", labels, inf)
			fmt.Fprintf(&b, "xingyu_http_route_duration_ms_sum{%s} %d\n", labels, rm.sumMs)
			fmt.Fprintf(&b, "xingyu_http_route_duration_ms_count{%s} %d\n", labels, rm.count)
		}
	}

	fmt.Fprintf(&b, "# HELP xingyu_mcp_requests_total Total MCP JSON-RPC requests\n# TYPE xingyu_mcp_requests_total counter\nxingyu_mcp_requests_total %d\n", m.MCPRequestsTotal.Load())
	fmt.Fprintf(&b, "# HELP xingyu_rag_searches_total Total RAG hybrid/BM25 searches\n# TYPE xingyu_rag_searches_total counter\nxingyu_rag_searches_total %d\n", m.RAGSearchesTotal.Load())
	fmt.Fprintf(&b, "# HELP xingyu_active_sse_streams Active SSE event streams\n# TYPE xingyu_active_sse_streams gauge\nxingyu_active_sse_streams %d\n", m.ActiveSSEStreams.Load())
	fmt.Fprintf(&b, "# HELP xingyu_active_ws_sessions Active WebSocket CRDT connections\n# TYPE xingyu_active_ws_sessions gauge\nxingyu_active_ws_sessions %d\n", m.ActiveWSSessions.Load())
	fmt.Fprintf(&b, "# HELP xingyu_panics_recovered_total Recovered HTTP handler panics\n# TYPE xingyu_panics_recovered_total counter\nxingyu_panics_recovered_total %d\n", m.PanicsRecovered.Load())

	if appPool != nil {
		st := appPool.Stat()
		fmt.Fprintf(&b, "# HELP xingyu_db_pool_acquired_conns Acquired connections in app pool\n# TYPE xingyu_db_pool_acquired_conns gauge\nxingyu_db_pool_acquired_conns %d\n", st.AcquiredConns())
		fmt.Fprintf(&b, "# HELP xingyu_db_pool_idle_conns Idle connections in app pool\n# TYPE xingyu_db_pool_idle_conns gauge\nxingyu_db_pool_idle_conns %d\n", st.IdleConns())
		fmt.Fprintf(&b, "# HELP xingyu_db_pool_total_conns Total connections in app pool\n# TYPE xingyu_db_pool_total_conns gauge\nxingyu_db_pool_total_conns %d\n", st.TotalConns())
	}
	return b.String()
}

// statusWriter captures HTTP status code while preserving http.Flusher and http.Hijacker for SSE & WebSocket.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (sw *statusWriter) WriteHeader(code int) {
	sw.status = code
	sw.ResponseWriter.WriteHeader(code)
}

func (sw *statusWriter) Flush() {
	if f, ok := sw.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (sw *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := sw.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, fmt.Errorf("hijacker not supported")
}

// applyCORS sets strict, frontend-ready CORS headers and handles OPTIONS preflight.
func (r *Router) applyCORS(w http.ResponseWriter, req *http.Request) bool {
	origin := req.Header.Get("Origin")
	if origin != "" && r.isOriginAllowed(origin) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Accept, Authorization, Cache-Control, Content-Type, Last-Event-ID, traceparent, X-Request-ID, Mcp-Method, MCP-Protocol-Version, Idempotency-Key")
		w.Header().Set("Access-Control-Expose-Headers", "X-Request-ID, Retry-After, MCP-Protocol-Version, traceparent")
		w.Header().Set("Access-Control-Max-Age", "600")
	} else if (req.URL.Path == "/api/v1/events/stream" || req.URL.Path == "/api/v1/war-room/rooms") &&
		(req.Method == http.MethodGet || req.Method == http.MethodOptions) &&
		strings.EqualFold(strings.TrimSpace(origin), "null") {
		// 沙箱 MCP App iframe（如豆包工作台）发送 Origin: null 并以 Bearer PAT 鉴权；
		// 仅对只读 SSE 流与房间自动发现接口放行，绝不设置 Access-Control-Allow-Credentials，避免携带 Cookie。
		w.Header().Set("Access-Control-Allow-Origin", "null")
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Accept, Authorization, Cache-Control, Last-Event-ID, traceparent")
		w.Header().Set("Access-Control-Expose-Headers", "traceparent")
		w.Header().Set("Access-Control-Max-Age", "600")
	}
	if req.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	return false
}

func (r *Router) isOriginAllowed(origin string) bool {
	for _, allowed := range r.svc.CORSAllowedOrigins {
		if allowed == "*" || strings.EqualFold(strings.TrimRight(allowed, "/"), strings.TrimRight(origin, "/")) {
			return true
		}
	}
	return false
}

func applySecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	w.Header().Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
}

// defaultMaxMutationBodyBytes is the generic ceiling applied to request bodies of
// mutating REST routes that do not carry large content payloads. Handlers remain
// free to enforce tighter per-field or per-route limits (e.g. 64 KiB for small JSON
// writes); this ceiling guarantees no unauthenticated or authenticated mutation can
// stream an unbounded body into JSON decoding or database writes.
const defaultMaxMutationBodyBytes = 1 << 20

func isMutationMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// mutationBodyExempt reports whether a mutating request targets an endpoint whose
// payload legitimately exceeds defaultMaxMutationBodyBytes (document/page/blob
// content, bulk ingest, batch E2EE payloads, MCP JSON-RPC which enforces its own
// 4 MiB cap). Those routes keep their handler-level limits.
func mutationBodyExempt(method, rawPath string) bool {
	p := strings.TrimRight(rawPath, "/")
	if p == "/mcp" || p == "/mcp/public" {
		return true
	}
	segs := strings.Split(strings.TrimPrefix(p, "/"), "/")
	switch method {
	case http.MethodPut:
		if len(segs) == 5 && segs[0] == "api" && segs[1] == "v1" && segs[2] == "blobs" && segs[4] == "content" {
			return true
		}
		if len(segs) == 4 && segs[0] == "api" && segs[1] == "v1" && segs[2] == "pages" {
			return true
		}
	case http.MethodPost:
		if len(segs) == 3 && segs[0] == "api" && segs[1] == "v1" &&
			(segs[2] == "documents" || segs[2] == "artifacts" || segs[2] == "templates") {
			return true
		}
		if len(segs) == 4 && segs[0] == "api" && segs[1] == "v1" {
			switch segs[2] {
			case "ingest":
				return segs[3] == "obsidian"
			case "registry":
				return segs[3] == "components"
			case "e2ee":
				return segs[3] == "chunks" || segs[3] == "embed" || segs[3] == "rotate-batch"
			}
		}
		if len(segs) == 5 && segs[0] == "api" && segs[1] == "v1" && segs[2] == "documents" && segs[4] == "patch" {
			return true
		}
		if len(segs) == 4 && segs[0] == "public" && segs[1] == "v1" && segs[2] == "views" {
			return true
		}
	case http.MethodPatch:
		if len(segs) == 4 && segs[0] == "api" && segs[1] == "v1" && segs[2] == "documents" {
			return true
		}
	}
	return false
}

// compactMutationBodyBytes is the tighter ceiling for mutating routes whose JSON
// request is plain metadata (labels, handles, member lists, settings, webhook
// definitions, ...). None of these payloads need more than a few kilobytes; the
// 64 KiB cap keeps oversized junk away from json.Decoder and the database.
const compactMutationBodyBytes = 64 << 10

// compactMutationRoute reports whether a mutating request targets a metadata-only
// endpoint that should be held to compactMutationBodyBytes instead of the generic
// 1 MiB ceiling. Content-bearing writes (conversation/chat messages, memories,
// document proposals, annotations, verifications, public comments/questions,
// activitypub inbox, exports, war-room stream/rewind posts, template instantiation
// payloads) stay at defaultMaxMutationBodyBytes or their own handler limits.
func compactMutationRoute(method, rawPath string) bool {
	p := strings.TrimRight(rawPath, "/")
	segs := strings.Split(strings.TrimPrefix(p, "/"), "/")
	if len(segs) < 3 || segs[0] != "api" || segs[1] != "v1" {
		return false
	}
	switch segs[2] {
	case "pats", "agents", "search", "invitations", "webhooks", "categories", "contacts":
		return method == http.MethodPost || method == http.MethodPatch || method == http.MethodDelete
	case "features":
		return len(segs) == 4 && (method == http.MethodPut || method == http.MethodDelete)
	case "rooms":
		return len(segs) == 4 && (segs[3] == "heartbeat" || segs[3] == "relay_poll") && method == http.MethodPost
	case "war-room":
		if len(segs) == 4 && method == http.MethodPost {
			switch segs[3] {
			case "read", "presence", "invite", "claim":
				return true
			}
		}
		if len(segs) == 5 && segs[3] == "rooms" && method == http.MethodDelete {
			return true
		}
		return false
	case "workflow-templates":
		return method == http.MethodPost || method == http.MethodPatch || method == http.MethodDelete
	case "workflow-runs":
		return method == http.MethodPost && len(segs) == 5 && segs[4] == "cancel"
	case "conversations":
		if len(segs) == 3 {
			return method == http.MethodPost
		}
		if len(segs) == 4 {
			return method == http.MethodPatch || method == http.MethodDelete
		}
		if len(segs) == 5 {
			switch segs[4] {
			case "messages":
				return false
			case "read", "preferences", "members", "transfer-owner", "leave", "dissolve", "invites", "digest":
			default:
				return false
			}
			if method == http.MethodPatch && segs[4] != "preferences" {
				return false
			}
			return true
		}
		if len(segs) == 6 {
			switch segs[4] {
			case "read", "members", "invites":
				return method == http.MethodDelete || method == http.MethodPatch
			}
			return false
		}
		if len(segs) == 7 {
			if segs[4] == "join-requests" && method == http.MethodPost {
				return segs[6] == "approve" || segs[6] == "reject"
			}
			if segs[4] == "messages" {
				if segs[6] == "pin" && method == http.MethodDelete {
					return true
				}
				if method == http.MethodPost {
					switch segs[6] {
					case "retract", "pin", "claim", "retry", "update", "cancel":
						return true
					}
				}
			}
		}
		return false
	case "conversation-invites":
		return len(segs) == 5 && segs[4] == "join" && method == http.MethodPost
	case "blobs":
		return len(segs) == 4 && segs[3] == "upload-sessions" && method == http.MethodPost
	case "spaces":
		if len(segs) == 3 {
			return method == http.MethodPost
		}
		if len(segs) == 4 {
			return method == http.MethodPatch || method == http.MethodDelete
		}
		if len(segs) == 5 {
			return segs[4] == "acl" && method == http.MethodPost
		}
		return false
	case "tenant":
		return len(segs) == 5 && segs[3] == "members" && (method == http.MethodPut || method == http.MethodDelete)
	case "notifications":
		return method == http.MethodPost && (len(segs) == 4 || len(segs) == 5)
	case "organizations":
		return method == http.MethodPost || method == http.MethodPatch || method == http.MethodDelete
	case "documents":
		if len(segs) == 5 && method == http.MethodPost {
			switch segs[4] {
			case "rollback", "relations", "reanchor", "preview-links":
				return true
			}
		}
		return false
	case "conflicts":
		return len(segs) == 5 && segs[4] == "resolve" && method == http.MethodPost
	case "comments":
		return len(segs) == 5 && segs[4] == "moderate" && method == http.MethodPatch
	case "ops":
		return len(segs) == 7 && segs[3] == "outbox" && segs[4] == "dead-letters" && segs[6] == "requeue" && method == http.MethodPost
	}
	return false
}

// mutationBodyLimitFor returns the request body ceiling for a mutating route.
func mutationBodyLimitFor(method, rawPath string) int64 {
	if compactMutationRoute(method, rawPath) {
		return compactMutationBodyBytes
	}
	return defaultMaxMutationBodyBytes
}

// applyMutationBodyLimit caps mutating request bodies at mutationBodyLimitFor
// (64 KiB for metadata-only writes, 1 MiB for the rest). Declared Content-Length
// over the cap is rejected immediately with 413; unknown or chunked lengths are
// bounded by http.MaxBytesReader so decoders fail closed.
func (r *Router) applyMutationBodyLimit(out http.ResponseWriter, req *http.Request, reqID string) bool {
	if !isMutationMethod(req.Method) || mutationBodyExempt(req.Method, req.URL.Path) {
		return true
	}
	limit := mutationBodyLimitFor(req.Method, req.URL.Path)
	if req.ContentLength > limit {
		domain.WriteError(out, reqID, domain.NewError(http.StatusRequestEntityTooLarge, domain.ErrBadRequest,
			fmt.Sprintf("request body must be at most %d bytes", limit), nil))
		return false
	}
	if req.Body != nil {
		req.Body = http.MaxBytesReader(out, req.Body, limit)
	}
	return true
}

func recoverPanic(w http.ResponseWriter, reqID string, metrics *Metrics) {
	if rec := recover(); rec != nil {
		metrics.PanicsRecovered.Add(1)
		slog.Error("http handler panic recovered", "panic", rec, "req_id", reqID)
		domain.WriteError(w, reqID, domain.NewError(http.StatusInternalServerError, domain.ErrInternal, "internal server error", nil))
	}
}

var gzipWriterPool = sync.Pool{
	New: func() any {
		gz, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return gz
	},
}

// gzipResponseWriter lazily compresses eligible JSON/HTML/text responses using a pooled gzip.Writer,
// automatically bypassing SSE streams, already-encoded responses, and 204/304 empty bodies.
type gzipResponseWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	wroteHeader bool
	bypass      bool
}

func (g *gzipResponseWriter) decide(status int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	h := g.ResponseWriter.Header()
	ct := strings.ToLower(h.Get("Content-Type"))
	if status == http.StatusNoContent || status == http.StatusNotModified ||
		h.Get("Content-Encoding") != "" ||
		strings.Contains(ct, "text/event-stream") ||
		strings.HasPrefix(ct, "image/") ||
		strings.HasPrefix(ct, "video/") ||
		strings.HasPrefix(ct, "audio/") {
		g.bypass = true
		g.ResponseWriter.WriteHeader(status)
		return
	}
	h.Del("Content-Length")
	h.Set("Content-Encoding", "gzip")
	h.Add("Vary", "Accept-Encoding")
	g.ResponseWriter.WriteHeader(status)
	gz := gzipWriterPool.Get().(*gzip.Writer)
	gz.Reset(g.ResponseWriter)
	g.gz = gz
}

func (g *gzipResponseWriter) WriteHeader(code int) {
	g.decide(code)
}

func (g *gzipResponseWriter) Write(b []byte) (int, error) {
	if !g.wroteHeader {
		if g.ResponseWriter.Header().Get("Content-Type") == "" {
			g.ResponseWriter.Header().Set("Content-Type", http.DetectContentType(b))
		}
		g.decide(http.StatusOK)
	}
	if g.bypass || g.gz == nil {
		return g.ResponseWriter.Write(b)
	}
	return g.gz.Write(b)
}

func (g *gzipResponseWriter) Flush() {
	if g.gz != nil {
		_ = g.gz.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (g *gzipResponseWriter) Close() {
	if g.gz != nil {
		_ = g.gz.Close()
		g.gz.Reset(io.Discard)
		gzipWriterPool.Put(g.gz)
		g.gz = nil
	}
}

func shouldGzipRequest(req *http.Request) bool {
	if req.Method == http.MethodHead || req.Header.Get("Upgrade") != "" {
		return false
	}
	if !strings.Contains(req.Header.Get("Accept-Encoding"), "gzip") {
		return false
	}
	if strings.Contains(strings.ToLower(req.Header.Get("Accept")), "text/event-stream") ||
		strings.HasSuffix(req.URL.Path, "/events") {
		return false
	}
	return true
}

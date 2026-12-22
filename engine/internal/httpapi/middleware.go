package httpapi

import (
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"log/slog"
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
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Request-ID, Mcp-Method, MCP-Protocol-Version, Idempotency-Key")
		w.Header().Set("Access-Control-Expose-Headers", "X-Request-ID, Retry-After, MCP-Protocol-Version")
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

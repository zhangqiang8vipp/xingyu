package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xingyu/engine/internal/agent"
	"github.com/xingyu/engine/internal/artifacts"
	"github.com/xingyu/engine/internal/auth"
	"github.com/xingyu/engine/internal/collab"
	"github.com/xingyu/engine/internal/commerce"
	"github.com/xingyu/engine/internal/components"
	"github.com/xingyu/engine/internal/db"
	"github.com/xingyu/engine/internal/doc"
	"github.com/xingyu/engine/internal/domain"
	"github.com/xingyu/engine/internal/events"
	"github.com/xingyu/engine/internal/ingest"
	"github.com/xingyu/engine/internal/mcp"
	"github.com/xingyu/engine/internal/memory"
	"github.com/xingyu/engine/internal/network"
	"github.com/xingyu/engine/internal/pub"
	"github.com/xingyu/engine/internal/rag"
	"github.com/xingyu/engine/internal/registry"
	"github.com/xingyu/engine/internal/security"
	"github.com/xingyu/engine/internal/space"
	"github.com/xingyu/engine/internal/storage"
)

// Services bundles all M1, M2, and M3 backend services for the HTTP router.
type Services struct {
	AppPool            *db.Pool
	AdminPool          *db.Pool
	Auth               *auth.Service
	OAuth              *auth.OAuthService
	Space              *space.Service
	Doc                *doc.Service
	RAG                *rag.Service
	Chat               *rag.ChatService
	Memory             *memory.Service
	Pub                *pub.Service
	Stats              *pub.StatsCollector
	Blob               *storage.Service
	Tasks              *agent.TaskRuntime
	MCP                *mcp.Server
	SSE                *events.SSEHub
	WSHub              *collab.WSHub
	Webhooks           *events.WebhookService
	WebPush            *events.WebPushService
	Collab             *collab.Service
	Ingest             *ingest.Service
	Artifacts          *artifacts.Service
	Network            *network.Service
	Registry           *registry.Service
	Commerce           *commerce.Service
	Catalog            *components.Catalog
	PublicBaseURL      string
	CORSAllowedOrigins []string
	PublicRPM          int
	MCPRPM             int
	// Features is the enabled feature-flag snapshot. Nil keeps every feature on
	// for backward compatibility (tests and legacy callers).
	Features map[string]bool
}

type Router struct {
	svc             Services
	metrics         *Metrics
	pubLimiter      *security.RateLimiter
	mcpLimiter      *security.RateLimiter
	authLimiter     *security.RateLimiter
	resetLimiter    *security.RateLimiter
	askLimiter      *security.RateLimiter
	oauthLimiter    *security.RateLimiter
	convPostLimiter *security.RateLimiter
	mux             *http.ServeMux
}

func NewRouter(svc Services) *Router {
	if svc.PublicRPM <= 0 {
		svc.PublicRPM = 300
	}
	if svc.MCPRPM <= 0 {
		svc.MCPRPM = 240
	}
	if svc.PublicBaseURL == "" {
		svc.PublicBaseURL = "http://127.0.0.1:8080"
	}
	if len(svc.CORSAllowedOrigins) == 0 {
		svc.CORSAllowedOrigins = []string{"http://localhost:3000", "http://127.0.0.1:3000", "http://localhost:5173"}
	}
	if svc.WSHub == nil {
		svc.WSHub = collab.NewWSHub()
	}
	r := &Router{
		svc:             svc,
		metrics:         NewMetrics(),
		pubLimiter:      security.NewRateLimiter(svc.PublicRPM),
		mcpLimiter:      security.NewRateLimiter(svc.MCPRPM),
		authLimiter:     security.NewRateLimiter(10),
		resetLimiter:    security.NewRateLimiter(10),
		askLimiter:      security.NewRateLimiter(10),
		oauthLimiter:    security.NewRateLimiter(60),
		convPostLimiter: security.NewRateLimiter(120),
		mux:             http.NewServeMux(),
	}
	r.registerRoutes()
	r.registerExtendedRoutes()
	r.registerParityRoutes()
	r.registerE2EERoutes()
	return r
}

func isInternalMetricsRequest(req *http.Request) bool {
	if req.Header.Get("X-Forwarded-For") != "" || req.Header.Get("CF-Connecting-IP") != "" || req.Header.Get("X-Real-IP") != "" {
		return false
	}
	host := req.RemoteAddr
	if h, _, err := net.SplitHostPort(req.RemoteAddr); err == nil {
		host = h
	}
	// Only allow loopback scrapes. Requests proxied by Caddy/cloudflared/Next arrive from
	// private bridge IPs; trusting those would re-expose /metrics behind a proxy that does
	// not forward client IP headers.
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	reqID := domain.NewID().String()
	tc := applyTraceContext(w, req)
	w.Header().Set("X-Request-ID", reqID)
	applySecurityHeaders(w)
	if r.applyCORS(w, req) {
		return
	}
	defer recoverPanic(w, reqID, r.metrics)

	sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
	var out http.ResponseWriter = sw
	var gzw *gzipResponseWriter
	if shouldGzipRequest(req) {
		gzw = &gzipResponseWriter{ResponseWriter: sw}
		out = gzw
		defer gzw.Close()
	}
	if req.Method == http.MethodGet && strings.HasPrefix(req.URL.Path, "/public/v1/") {
		out.Header().Set("Cache-Control", "public, max-age=30, stale-while-revalidate=300")
	}
	start := time.Now()
	if r.applyMutationBodyLimit(out, req, reqID) {
		r.mux.ServeHTTP(out, req)
	}
	dur := time.Since(start)
	r.metrics.ObserveHTTP(sw.status, dur)
	r.metrics.ObserveRoute(req.Method, req.Pattern, sw.status, dur)
	slog.Info("http", "method", req.Method, "path", req.URL.Path, "status", sw.status, "ms", dur.Milliseconds(), "req_id", reqID, "trace_id", tc.TraceID)
}

func (r *Router) authenticate(req *http.Request) (*domain.PrincipalContext, error) {
	var token string
	hdr := strings.TrimSpace(req.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(hdr), "bearer ") {
		token = strings.TrimSpace(hdr[7:])
	} else if c, err := req.Cookie("xingyu_session"); err == nil && c.Value != "" {
		token = strings.TrimSpace(c.Value)
	} else if q := strings.TrimSpace(req.URL.Query().Get("access_token")); q != "" {
		// Allows browser EventSource / WebSocket clients that cannot set custom Authorization headers
		token = q
	}
	if token == "" {
		return nil, domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "missing Bearer token or session cookie", nil)
	}
	var (
		pc  *domain.PrincipalContext
		err error
	)
	if strings.HasPrefix(token, "xy_sess_") {
		pc, err = r.svc.Auth.AuthenticateSession(req.Context(), token)
	} else {
		pc, err = r.svc.Auth.AuthenticateBearer(req.Context(), token)
	}
	if err != nil {
		return nil, err
	}
	pc.RequestID = domain.NewID().String()
	pc.TraceID = pc.RequestID
	pc.IPAddress = req.RemoteAddr
	return pc, nil
}

func (r *Router) withAuth(fn func(http.ResponseWriter, *http.Request, *domain.PrincipalContext)) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		pc, err := r.authenticate(req)
		if err != nil {
			domain.WriteError(w, "", err)
			return
		}
		fn(w, req, pc)
	}
}

func (r *Router) registerRoutes() {
	// ============================================================
	// Health, Readiness, Prometheus Metrics & OpenAPI 3.1
	// ============================================================
	r.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, req *http.Request) {
		domain.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "engine": "xingyu-v2"})
	})
	r.mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, req *http.Request) {
		rep, err := r.svc.AppPool.Doctor(req.Context())
		if err != nil || !rep.Healthy {
			domain.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "not_ready", "report": rep, "error": err})
			return
		}
		domain.WriteJSON(w, http.StatusOK, rep)
	})
	r.mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, req *http.Request) {
		// Metrics are for internal scraping only. Any request that arrived through a reverse
		// proxy/CDN (X-Forwarded-For / CF-Connecting-IP / X-Real-IP) or from a non-private peer
		// is hidden as 404 so anonymous internet callers cannot enumerate runtime internals.
		if !isInternalMetricsRequest(req) {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = w.Write([]byte(r.metrics.RenderPrometheus(r.svc.AppPool)))
	})
	r.mux.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, req *http.Request) {
		domain.WriteJSON(w, http.StatusOK, OpenAPISpec(r.svc.PublicBaseURL))
	})

	// ============================================================
	// OAuth 2.1 Discovery (RFC 9728 & RFC 8414 — MCP 2026-07-28 CIMD)
	// ============================================================
	r.mux.HandleFunc("GET /.well-known/oauth-protected-resource", func(w http.ResponseWriter, req *http.Request) {
		domain.WriteJSON(w, http.StatusOK, r.svc.OAuth.ProtectedResourceMetadata())
	})
	r.mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, req *http.Request) {
		domain.WriteJSON(w, http.StatusOK, r.svc.OAuth.ProtectedResourceMetadata())
	})
	r.mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, req *http.Request) {
		domain.WriteJSON(w, http.StatusOK, r.svc.OAuth.AuthorizationServerMetadata())
	})
	r.mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, req *http.Request) {
		domain.WriteJSON(w, http.StatusOK, r.svc.OAuth.AuthorizationServerMetadata())
	})
	// A2A (Agent2Agent Protocol) discovery Agent Card & JSON-RPC 2.0 adapter
	r.mux.HandleFunc("GET /.well-known/agent-card.json", func(w http.ResponseWriter, req *http.Request) {
		domain.WriteJSON(w, http.StatusOK, r.a2aAgentCard())
	})
	r.mux.HandleFunc("GET /.well-known/agent.json", func(w http.ResponseWriter, req *http.Request) {
		domain.WriteJSON(w, http.StatusOK, r.a2aAgentCard())
	})
	r.mux.HandleFunc("POST /a2a", r.withAuth(r.handleA2A))
	r.mux.HandleFunc("POST /oauth/token", func(w http.ResponseWriter, req *http.Request) {
		if !r.oauthLimiter.Allow("token:" + req.RemoteAddr) {
			w.Header().Set("Retry-After", "60")
			writeOAuthError(w, &auth.OAuthError{Status: http.StatusTooManyRequests, Code: "slow_down", Description: "rate limit exceeded"})
			return
		}
		var in struct {
			GrantType    string `json:"grant_type"`
			Code         string `json:"code"`
			CodeVerifier string `json:"code_verifier"`
			RedirectURI  string `json:"redirect_uri"`
			ClientID     string `json:"client_id"`
			RefreshToken string `json:"refresh_token"`
			Resource     string `json:"resource"`
		}
		ct := strings.ToLower(strings.TrimSpace(req.Header.Get("Content-Type")))
		if strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
			req.Body = http.MaxBytesReader(w, req.Body, 64*1024)
			if err := req.ParseForm(); err != nil {
				writeOAuthError(w, &auth.OAuthError{Status: http.StatusBadRequest, Code: "invalid_request", Description: "invalid form body"})
				return
			}
			in.GrantType = req.FormValue("grant_type")
			in.Code = req.FormValue("code")
			in.CodeVerifier = req.FormValue("code_verifier")
			in.RedirectURI = req.FormValue("redirect_uri")
			in.ClientID = req.FormValue("client_id")
			in.RefreshToken = req.FormValue("refresh_token")
			in.Resource = req.FormValue("resource")
		} else {
			if err := decodeRequiredJSONBody(req.Body, 64<<10, &in); err != nil {
				writeOAuthError(w, oauthJSONBodyError("invalid_request", err))
				return
			}
		}
		if in.ClientID == "" {
			if u, _, ok := req.BasicAuth(); ok && u != "" {
				if decoded, err := url.QueryUnescape(u); err == nil {
					u = decoded
				}
				in.ClientID = u
			}
		}
		var (
			tok *auth.TokenResponse
			err error
		)
		switch in.GrantType {
		case "authorization_code":
			tok, err = r.svc.OAuth.ExchangeAuthCode(req.Context(), in.Code, in.CodeVerifier, in.RedirectURI, in.ClientID, in.Resource)
		case "refresh_token":
			tok, err = r.svc.OAuth.RotateRefreshToken(req.Context(), in.RefreshToken, in.ClientID, in.Resource)
		default:
			err = &auth.OAuthError{Status: http.StatusBadRequest, Code: "unsupported_grant_type", Description: "unsupported grant_type"}
		}
		if err != nil {
			code, desc := "server_error", err.Error()
			status := http.StatusInternalServerError
			if oe, ok := err.(*auth.OAuthError); ok {
				code, desc, status = oe.Code, oe.Description, oe.Status
			}
			slog.Warn("oauth token error", "status", status, "code", code, "description", desc,
				"grant_type", in.GrantType, "client_id", in.ClientID, "redirect_uri", in.RedirectURI,
				"resource", in.Resource, "code_len", len(in.Code), "verifier_len", len(in.CodeVerifier),
				"refresh_len", len(in.RefreshToken), "content_type", ct)
			writeOAuthError(w, err)
			return
		}
		writeOAuthJSON(w, http.StatusOK, tok)
	})

	// ============================================================
	// MCP 2026-07-28 Stateless Streamable HTTP endpoint
	// ============================================================
	r.mux.HandleFunc("/mcp/public", func(w http.ResponseWriter, req *http.Request) {
		r.metrics.MCPRequestsTotal.Add(1)
		if !r.pubLimiter.Allow(req.RemoteAddr) {
			w.Header().Set("Retry-After", "60")
			domain.WriteError(w, "", domain.NewError(http.StatusTooManyRequests, domain.ErrRateLimited, "rate limit exceeded", nil))
			return
		}
		r.svc.MCP.HandlePublicHTTP(w, req, "xingyu")
	})

	r.mux.HandleFunc("/mcp", func(w http.ResponseWriter, req *http.Request) {
		r.metrics.MCPRequestsTotal.Add(1)
		unauthorized := func(desc string, invalidToken bool) {
			challenge := fmt.Sprintf(`Bearer resource_metadata="%s"`, r.svc.OAuth.ProtectedResourceMetadataURL())
			if invalidToken {
				challenge = fmt.Sprintf(`Bearer error="invalid_token", resource_metadata="%s"`, r.svc.OAuth.ProtectedResourceMetadataURL())
			}
			w.Header().Set("WWW-Authenticate", challenge)
			writeOAuthError(w, &auth.OAuthError{Status: http.StatusUnauthorized, Code: "invalid_token", Description: desc})
		}
		pc, err := r.authenticate(req)
		if err != nil {
			unauthorized("missing or invalid Bearer token", false)
			return
		}
		if pc.AuthMethod == "oauth" && pc.Audience != r.svc.OAuth.Resource() {
			unauthorized("access token audience does not match this MCP resource", true)
			return
		}
		if !r.mcpLimiter.Allow(pc.TenantID.String() + ":" + pc.ActorID.String()) {
			w.Header().Set("Retry-After", "60")
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusTooManyRequests, domain.ErrRateLimited, "rate limit exceeded", nil))
			return
		}
		if r.svc.Commerce != nil {
			_ = r.svc.Commerce.RecordUsage(req.Context(), pc.TenantID, &pc.ActorID, "mcp_calls", "mcp.request", 1, "call", nil)
		}
		r.svc.MCP.HandleHTTP(w, req, pc)
	})

	// ============================================================
	// Core Authenticated REST API (/api/v1/*)
	// ============================================================
	r.mux.HandleFunc("GET /api/v1/me", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		if pc.ActorType != "user" {
			domain.WriteJSON(w, http.StatusOK, pc)
			return
		}
		var profile struct {
			*domain.PrincipalContext
			Name   string `json:"display_name"`
			Email  string `json:"email"`
			Handle string `json:"handle"`
			Role   string `json:"role"`
		}
		profile.PrincipalContext = pc
		profile.Role = "member"
		if pc.TenantRole != "" {
			profile.Role = pc.TenantRole
		} else if pc.HasScope("admin:manage") {
			profile.Role = "admin"
		}
		if err := r.svc.AdminPool.QueryRow(req.Context(), "SELECT display_name,COALESCE(email,''),COALESCE(handle,'') FROM principals WHERE id=$1", pc.ActorID).Scan(&profile.Name, &profile.Email, &profile.Handle); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, profile)
	}))
	r.mux.HandleFunc("POST /api/v1/rooms/heartbeat", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var in struct {
			NodeID       string         `json:"node_id"`
			Rooms        []string       `json:"rooms"`
			RoomsMeta    map[string]any `json:"rooms_meta"`
			Agents       []string       `json:"agents"`
			WorktreeMode bool           `json:"worktree_mode"`
			SafeMode     bool           `json:"safe_mode"`
			Status       string         `json:"status"`
		}
		if err := decodeRequiredJSONBody(req.Body, roomHeartbeatBodyMaxBytes, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		res, err := r.svc.MCP.RelayHeartbeat(req.Context(), pc, in.NodeID, in.Rooms, in.Agents, in.RoomsMeta, in.WorktreeMode, in.SafeMode, in.Status)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, res)
	}))
	r.mux.HandleFunc("POST /api/v1/rooms/relay_poll", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var in struct {
			NodeID string   `json:"node_id"`
			Rooms  []string `json:"rooms"`
			Agents []string `json:"agents"`
			Limit  *int     `json:"limit"`
		}
		if err := decodeRequiredJSONBody(req.Body, roomHeartbeatBodyMaxBytes, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		res, err := r.svc.MCP.RelayPoll(req.Context(), pc, in.NodeID, in.Rooms, in.Agents, in.Limit)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, res)
	}))
	r.mux.HandleFunc("GET /api/v1/war-room/activity", r.withAuth(r.roomActivity))
	r.mux.HandleFunc("GET /api/v1/war-room/rooms", r.withAuth(r.roomList))
	r.mux.HandleFunc("POST /api/v1/war-room/read", r.withAuth(r.roomMarkRead))
	r.mux.HandleFunc("GET /api/v1/agents", r.withAuth(r.listAgents))
	r.mux.HandleFunc("GET /api/v1/directory/humans", r.withAuth(r.listHumanDirectory))
	r.mux.HandleFunc("GET /api/v1/directory/overview", r.withAuth(r.directoryOverview))
	r.mux.HandleFunc("GET /api/v1/contacts", r.withAuth(r.listContacts))
	r.mux.HandleFunc("POST /api/v1/contacts/requests", r.withAuth(r.createContactRequest))
	r.mux.HandleFunc("POST /api/v1/contacts/{id}/accept", r.withAuth(r.acceptContactRequest))
	r.mux.HandleFunc("POST /api/v1/contacts/{id}/reject", r.withAuth(r.rejectContactRequest))
	r.mux.HandleFunc("PATCH /api/v1/contacts/{id}", r.withAuth(r.updateContact))
	r.mux.HandleFunc("DELETE /api/v1/contacts/{id}", r.withAuth(r.deleteContact))
	r.mux.HandleFunc("POST /api/v1/agents", r.withAuth(r.createAgentProfile))
	r.mux.HandleFunc("PATCH /api/v1/agents/{handle}", r.withAuth(r.updateAgentProfile))
	r.mux.HandleFunc("DELETE /api/v1/agents/{handle}", r.withAuth(r.disableAgentProfile))
	r.mux.HandleFunc("GET /api/v1/features", r.withAuth(r.listFeatures))
	r.mux.HandleFunc("GET /api/v1/ops/metrics", r.withAuth(r.getOpsMetrics))
	r.mux.HandleFunc("GET /api/v1/ops/outbox/dead-letters", r.withAuth(r.listOutboxDeadLetters))
	r.mux.HandleFunc("POST /api/v1/ops/outbox/dead-letters/{id}/requeue", r.withAuth(r.requeueOutboxDeadLetter))
	r.mux.HandleFunc("GET /api/v1/workflow-templates", r.withAuth(r.listTemplates))
	r.mux.HandleFunc("POST /api/v1/workflow-templates", r.withAuth(r.createTemplate))
	r.mux.HandleFunc("GET /api/v1/workflow-templates/{id}", r.withAuth(r.getTemplate))
	r.mux.HandleFunc("PATCH /api/v1/workflow-templates/{id}", r.withAuth(r.updateTemplate))
	r.mux.HandleFunc("DELETE /api/v1/workflow-templates/{id}", r.withAuth(r.deleteTemplate))
	r.mux.HandleFunc("POST /api/v1/workflow-templates/{id}/apply", r.withAuth(r.applyTemplate))
	r.mux.HandleFunc("POST /api/v1/workflow-templates/{id}/runs", r.withAuth(r.startWorkflowRunFromTemplate))
	r.mux.HandleFunc("GET /api/v1/workflow-runs/{runID}", r.withAuth(r.getWorkflowRun))
	r.mux.HandleFunc("POST /api/v1/workflow-runs/{runID}/cancel", r.withAuth(r.cancelWorkflowRun))
	r.mux.HandleFunc("GET /api/v1/conversations/{id}/workflow-runs", r.withAuth(r.listConversationWorkflowRuns))
	r.mux.HandleFunc("PUT /api/v1/features/{name}", r.withAuth(r.putFeatureOverride))
	r.mux.HandleFunc("DELETE /api/v1/features/{name}", r.withAuth(r.deleteFeatureOverride))
	r.mux.HandleFunc("GET /api/v1/conversations", r.withAuth(r.listConversations))
	r.mux.HandleFunc("POST /api/v1/conversations", r.withAuth(r.createConversation))
	r.mux.HandleFunc("GET /api/v1/conversations/{id}", r.withAuth(r.getConversation))
	r.mux.HandleFunc("PATCH /api/v1/conversations/{id}", r.withAuth(r.renameConversation))
	r.mux.HandleFunc("DELETE /api/v1/conversations/{id}", r.withAuth(r.deleteConversation))
	r.mux.HandleFunc("GET /api/v1/conversations/{id}/messages", r.withAuth(r.listConversationMessages))
	r.mux.HandleFunc("GET /api/v1/conversations/{id}/messages/search", r.withAuth(r.searchConversationMessages))
	r.mux.HandleFunc("GET /api/v1/conversations/messages/search", r.withAuth(r.searchAllConversationMessages))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/messages", r.withAuth(r.postConversationMessage))
	r.mux.HandleFunc("PATCH /api/v1/conversations/{id}/messages/{messageID}", r.withAuth(r.editConversationMessage))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/messages/{messageID}/retract", r.withAuth(r.retractConversationMessage))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/messages/{messageID}/pin", r.withAuth(r.pinConversationMessage))
	r.mux.HandleFunc("DELETE /api/v1/conversations/{id}/messages/{messageID}/pin", r.withAuth(r.unpinConversationMessage))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/messages/{messageID}/claim", r.withAuth(r.claimConversationTask))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/messages/{messageID}/complete", r.withAuth(r.completeConversationTask))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/messages/{messageID}/fail", r.withAuth(r.failConversationTask))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/messages/{messageID}/retry", r.withAuth(r.retryConversationTask))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/messages/{messageID}/update", r.withAuth(r.updateConversationTask))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/messages/{messageID}/cancel", r.withAuth(r.cancelConversationTask))
	r.mux.HandleFunc("GET /api/v1/conversations/{id}/tasks", r.withAuth(r.listConversationTasks))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/tasks/claim", r.withAuth(r.batchClaimConversationTasks))
	r.mux.HandleFunc("GET /api/v1/conversations/{id}/tasks/stats", r.withAuth(r.conversationTaskStats))
	r.mux.HandleFunc("GET /api/v1/conversations/{id}/tasks/{messageID}/dispatches", r.withAuth(r.conversationTaskDispatches))
	r.mux.HandleFunc("GET /api/v1/conversations/{id}/gates", r.withAuth(r.listConversationGates))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/gates/{gateID}/resolve", r.withAuth(r.resolveConversationGate))
	r.mux.HandleFunc("GET /api/v1/webpush/public-key", r.withAuth(r.webPushPublicKey))
	r.mux.HandleFunc("GET /api/v1/webpush/subscriptions", r.withAuth(r.listWebPushSubscriptions))
	r.mux.HandleFunc("POST /api/v1/webpush/subscriptions", r.withAuth(r.upsertWebPushSubscription))
	r.mux.HandleFunc("DELETE /api/v1/webpush/subscriptions", r.withAuth(r.deleteWebPushSubscription))
	r.mux.HandleFunc("POST /api/v1/acp", r.withAuth(r.handleACP))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/read", r.withAuth(r.conversationMarkRead))
	r.mux.HandleFunc("DELETE /api/v1/conversations/{id}/read", r.withAuth(r.conversationMarkUnread))
	r.mux.HandleFunc("PATCH /api/v1/conversations/{id}/preferences", r.withAuth(r.updateConversationPreferences))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/digest", r.withAuth(r.digestConversation))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/members", r.withAuth(r.addConversationMembers))
	r.mux.HandleFunc("DELETE /api/v1/conversations/{id}/members/{memberID}", r.withAuth(r.removeConversationMember))
	r.mux.HandleFunc("PATCH /api/v1/conversations/{id}/members/{memberID}", r.withAuth(r.changeConversationMemberRole))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/transfer-owner", r.withAuth(r.transferConversationOwner))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/leave", r.withAuth(r.leaveConversation))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/dissolve", r.withAuth(r.dissolveConversation))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/invites", r.withAuth(r.createConversationInvite))
	r.mux.HandleFunc("GET /api/v1/conversations/{id}/invites", r.withAuth(r.listConversationInvites))
	r.mux.HandleFunc("DELETE /api/v1/conversations/{id}/invites/{inviteID}", r.withAuth(r.revokeConversationInvite))
	r.mux.HandleFunc("GET /api/v1/conversations/{id}/join-requests", r.withAuth(r.listConversationJoinRequests))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/join-requests/{requestID}/approve", r.withAuth(r.decideConversationJoinRequest(true)))
	r.mux.HandleFunc("POST /api/v1/conversations/{id}/join-requests/{requestID}/reject", r.withAuth(r.decideConversationJoinRequest(false)))
	r.mux.HandleFunc("GET /api/v1/conversation-invites/{token}", r.withAuth(r.previewConversationInvite))
	r.mux.HandleFunc("POST /api/v1/conversation-invites/{token}/join", r.withAuth(r.joinConversationByInvite))
	r.mux.HandleFunc("GET /api/v1/conversations/{id}/events", r.withAuth(r.listConversationEvents))
	r.mux.HandleFunc("GET /api/v1/war-room/overview", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		room, roomErr := parseRoomQueryParam(req.URL.Query().Get("room"))
		if roomErr != nil {
			domain.WriteError(w, pc.RequestID, roomErr)
			return
		}
		res, err := r.svc.MCP.WarRoomOverview(req.Context(), pc, room)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, res)
	}))
	r.mux.HandleFunc("POST /api/v1/war-room/rewind", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var raw json.RawMessage
		if err := decodeRequiredJSONBody(req.Body, warRoomRewindBodyMaxBytes, &raw); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		if err := validateRoomJSONBody(raw); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		res, err := r.svc.MCP.HandleRoomRewind(req.Context(), pc, raw)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, res)
	}))
	r.mux.HandleFunc("DELETE /api/v1/war-room/rooms/{room}", r.withAuth(r.deleteWarRoomRoom))
	r.mux.HandleFunc("GET /api/v1/war-room/stream", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		w.Header().Set("Cache-Control", "no-store")
		room, roomErr := parseRoomQueryParam(req.URL.Query().Get("room"))
		if roomErr != nil {
			domain.WriteError(w, pc.RequestID, roomErr)
			return
		}
		live, err := r.svc.MCP.VisibleWarRoomStreams(req.Context(), pc, room)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{
			"live_streams": live,
		})
	}))
	r.mux.HandleFunc("POST /api/v1/war-room/stream", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var raw json.RawMessage
		if err := decodeRequiredJSONBody(req.Body, 256*1024, &raw); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		if err := validateRoomJSONBody(raw); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		res, err := r.svc.MCP.HandleWarRoomStreamPost(req.Context(), pc, raw)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, res)
	}))
	r.mux.HandleFunc("POST /api/v1/war-room/presence", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var in struct {
			Room   string `json:"room"`
			Status string `json:"status"`
		}
		if err := decodeRequiredJSONBody(req.Body, roomPresenceBodyMaxBytes, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		room, roomErr := parseRoomQueryParam(in.Room)
		if roomErr != nil {
			domain.WriteError(w, pc.RequestID, roomErr)
			return
		}
		res, err := r.svc.MCP.RecordRoomPresence(req.Context(), pc, room, in.Status)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, res)
	}))
	r.mux.HandleFunc("GET /api/v1/war-room/people", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		room, roomErr := parseRoomQueryParam(req.URL.Query().Get("room"))
		if roomErr != nil {
			domain.WriteError(w, pc.RequestID, roomErr)
			return
		}
		res, err := r.svc.MCP.RoomPeople(req.Context(), pc, room)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, res)
	}))
	r.mux.HandleFunc("POST /api/v1/war-room/invite", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var in struct {
			Room  string `json:"room"`
			Email string `json:"email"`
			Role  string `json:"role"`
		}
		if err := decodeRequiredJSONBody(req.Body, 32*1024, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		room, roomErr := parseRoomQueryParam(in.Room)
		if roomErr != nil {
			domain.WriteError(w, pc.RequestID, roomErr)
			return
		}
		res, err := r.svc.MCP.InviteRoomMember(req.Context(), pc, room, in.Email, in.Role)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, res)
	}))
	r.mux.HandleFunc("POST /api/v1/war-room/claim", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var in struct {
			MessageID string `json:"message_id"`
		}
		if err := decodeRequiredJSONBody(req.Body, 16*1024, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		res, err := r.svc.MCP.ClaimRoomMessage(req.Context(), pc, in.MessageID)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, res)
	}))
	for _, act := range []string{"claim", "complete", "retry"} {
		action := act
		r.mux.HandleFunc("POST /api/v1/war-room/messages/{messageID}/"+action, r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
			res, err := r.svc.MCP.TransitionRoomTask(req.Context(), pc, req.PathValue("messageID"), action)
			if err != nil {
				domain.WriteError(w, pc.RequestID, err)
				return
			}
			domain.WriteJSON(w, http.StatusOK, res)
		}))
	}
	r.mux.HandleFunc("GET /api/v1/spaces", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		spaces, err := r.svc.Space.ListReadableSpaces(req.Context(), pc, nil, 50)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"spaces": spaces})
	}))
	r.mux.HandleFunc("POST /api/v1/spaces", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var in space.CreateSpaceInput
		if err := decodeRequiredJSONBody(req.Body, spaceCreateBodyMaxBytes, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		sp, err := r.svc.Space.CreateSpace(req.Context(), pc, in)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusCreated, sp)
	}))
	r.mux.HandleFunc("POST /api/v1/documents", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var in doc.CreateInput
		if err := decodeRequiredJSONBody(req.Body, documentCreateBodyMaxBytes, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		d, err := r.svc.Doc.Create(req.Context(), pc, in)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusCreated, d)
	}))
	r.mux.HandleFunc("GET /api/v1/documents/{id}", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
			return
		}
		d, err := r.svc.Doc.Get(req.Context(), pc, id)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, d)
	}))
	r.mux.HandleFunc("PATCH /api/v1/documents/{id}", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
			return
		}
		var in doc.UpdateInput
		if err := decodeRequiredJSONBody(req.Body, documentUpdateBodyMaxBytes, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		in.DocumentID = id
		res, err := r.svc.Doc.Update(req.Context(), pc, in)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		status := http.StatusOK
		if res.Status == "conflict" {
			status = http.StatusConflict
		}
		domain.WriteJSON(w, status, res)
	}))
	r.mux.HandleFunc("POST /api/v1/documents/{id}/patch", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid document id", nil))
			return
		}
		var in doc.PatchInput
		if err := decodeRequiredJSONBody(req.Body, documentPatchBodyMaxBytes, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		in.DocumentID = id
		res, err := r.svc.Doc.Patch(req.Context(), pc, in)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		status := http.StatusOK
		if res.Status == "conflict" {
			status = http.StatusConflict
		}
		domain.WriteJSON(w, status, res)
	}))
	r.mux.HandleFunc("POST /api/v1/search", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		r.metrics.RAGSearchesTotal.Add(1)
		var in rag.SearchRequest
		if err := decodeRequiredJSONBody(req.Body, searchBodyMaxBytes, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		t0 := time.Now()
		res, err := r.svc.RAG.Search(req.Context(), pc, in)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		topScore := float32(0)
		if len(res.Hits) > 0 {
			topScore = float32(res.Hits[0].Score)
		}
		_ = r.svc.RAG.LogQuery(req.Context(), pc, in.Query, string(res.StrategyUsed), len(res.Hits), topScore, int(time.Since(t0).Milliseconds()), len(res.Hits) == 0)
		domain.WriteJSON(w, http.StatusOK, res)
	}))
	r.mux.HandleFunc("POST /api/v1/blobs/upload-sessions", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		filename, err := parseBlobUploadFilename(req.Body)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		rec, err := r.svc.Blob.CreateUploadSession(req.Context(), pc, filename)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusCreated, rec)
	}))
	r.mux.HandleFunc("PUT /api/v1/blobs/{id}/content", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, pc.RequestID, domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid blob id", nil))
			return
		}
		rec, err := r.svc.Blob.WriteAndFinalize(req.Context(), pc, id, req.Body, false)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusOK, rec)
	}))
	r.mux.HandleFunc("GET /api/v1/blobs/{id}", func(w http.ResponseWriter, req *http.Request) {
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid blob id", nil))
			return
		}
		pc, authErr := r.authenticate(req)
		var authOpenErr error
		if authErr == nil {
			if err := r.authorizeBlobRead(req.Context(), pc, id); err == nil {
				rec, rc, openErr := r.svc.Blob.OpenBlob(req.Context(), pc.TenantID, id)
				if openErr == nil {
					defer rc.Close()
					r.writeBlobResponse(w, rec, rc, false)
					return
				}
				authOpenErr = openErr
			} else {
				authOpenErr = err
			}
		}
		if r.svc.Pub != nil {
			if !r.pubLimiter.Allow(req.RemoteAddr) {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			if tenantID, ok := r.svc.Pub.ResolvePublicBlobTenant(req.Context(), id); ok {
				rec, rc, openErr := r.svc.Blob.OpenBlob(req.Context(), tenantID, id)
				if openErr != nil {
					domain.WriteError(w, "", openErr)
					return
				}
				defer rc.Close()
				if _, safe := storage.AllowedMIMEType(rec.MIMEType, rec.OriginalFilename); safe {
					r.writeBlobResponse(w, rec, rc, authErr != nil)
					return
				}
			}
		}
		if authErr == nil && authOpenErr != nil {
			domain.WriteError(w, pc.RequestID, authOpenErr)
			return
		}
		domain.WriteError(w, "", authErr)
	})
	r.mux.HandleFunc("POST /api/v1/publications/publish", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var in pub.PublishInput
		if err := decodeRequiredJSONBody(req.Body, publicationPublishBodyMaxBytes, &in); err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		p, err := r.svc.Pub.Publish(req.Context(), pc, in)
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		domain.WriteJSON(w, http.StatusCreated, p)
	}))
	r.mux.HandleFunc("POST /api/v1/export", r.withAuth(func(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		err := r.svc.AppPool.WithTenantTx(req.Context(), pc.TenantID, func(tx pgx.Tx) error {
			rows, err := tx.Query(req.Context(), `
				SELECT slug, title, content_markdown FROM documents WHERE deleted_at IS NULL AND lifecycle_status = 'active'
			`)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var slug, title, md string
				if rows.Scan(&slug, &title, &md) == nil {
					f, _ := zw.Create("documents/" + slug + ".md")
					_, _ = f.Write([]byte("---\ntitle: " + title + "\n---\n\n" + md))
				}
			}
			return rows.Err()
		})
		_ = zw.Close()
		if err != nil {
			domain.WriteError(w, pc.RequestID, err)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="xingyu-portable-export.zip"`)
		_, _ = w.Write(buf.Bytes())
	}))

	// ============================================================
	// Public Read-Only SaaS Publication Endpoints (/public/v1/*)
	// ============================================================
	r.mux.HandleFunc("GET /public/v1/blobs/{id}", func(w http.ResponseWriter, req *http.Request) {
		if !r.pubLimiter.Allow(req.RemoteAddr) {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		id, err := uuid.Parse(req.PathValue("id"))
		if err != nil {
			domain.WriteError(w, "", domain.NewError(http.StatusBadRequest, domain.ErrBadRequest, "invalid blob id", nil))
			return
		}
		if r.svc.Pub == nil {
			domain.WriteError(w, "", domain.NewError(http.StatusNotFound, domain.ErrNotFound, "blob not found", nil))
			return
		}
		tenantID, ok := r.svc.Pub.ResolvePublicBlobTenant(req.Context(), id)
		if !ok {
			domain.WriteError(w, "", domain.NewError(http.StatusNotFound, domain.ErrNotFound, "public blob not found", nil))
			return
		}
		rec, rc, openErr := r.svc.Blob.OpenBlob(req.Context(), tenantID, id)
		if openErr != nil {
			domain.WriteError(w, "", openErr)
			return
		}
		defer rc.Close()
		if _, safe := storage.AllowedMIMEType(rec.MIMEType, rec.OriginalFilename); !safe {
			domain.WriteError(w, "", domain.NewError(http.StatusNotFound, domain.ErrNotFound, "public blob not found", nil))
			return
		}
		r.writeBlobResponse(w, rec, rc, true)
	})
	r.mux.HandleFunc("GET /public/v1/sites/{handle}/posts", func(w http.ResponseWriter, req *http.Request) {
		if !r.pubLimiter.Allow(req.RemoteAddr) {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		site, posts, err := r.svc.Pub.ListPublicPosts(req.Context(), req.PathValue("handle"), 20)
		if err != nil {
			domain.WriteError(w, "", err)
			return
		}
		if req.URL.Query().Get("summary_only") == "1" {
			posts = pub.StripMarkdownForList(posts)
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"site": site, "posts": posts})
	})
	r.mux.HandleFunc("GET /public/v1/sites/{handle}/posts/{slug}", func(w http.ResponseWriter, req *http.Request) {
		if !r.pubLimiter.Allow(req.RemoteAddr) {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		handle := req.PathValue("handle")
		slug := req.PathValue("slug")
		site, post, err := r.svc.Pub.GetPublicPost(req.Context(), handle, slug)
		if err != nil {
			if targetSlug, code, ok := r.svc.Pub.ResolveRedirect(req.Context(), handle, slug); ok {
				http.Redirect(w, req, "/public/v1/sites/"+handle+"/posts/"+targetSlug, code)
				return
			}
			domain.WriteError(w, "", err)
			return
		}
		if r.svc.Stats != nil {
			r.svc.Stats.RecordView(site.TenantID, site.ID, post.LogicalPublicationID, req.RemoteAddr, req.UserAgent(), req.Referer())
		}
		domain.WriteJSON(w, http.StatusOK, map[string]any{"site": site, "post": post})
	})
	r.mux.HandleFunc("GET /public/v1/sites/{handle}/rss.xml", func(w http.ResponseWriter, req *http.Request) {
		site, posts, err := r.svc.Pub.ListPublicPosts(req.Context(), req.PathValue("handle"), 30)
		if err != nil {
			domain.WriteError(w, "", err)
			return
		}
		xmlBytes, err := r.svc.Pub.RenderRSS(site, posts)
		if err != nil {
			domain.WriteError(w, "", err)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		_, _ = w.Write(xmlBytes)
	})
	r.mux.HandleFunc("GET /public/v1/sites/{handle}/feed.json", func(w http.ResponseWriter, req *http.Request) {
		site, posts, err := r.svc.Pub.ListPublicPosts(req.Context(), req.PathValue("handle"), 30)
		if err != nil {
			domain.WriteError(w, "", err)
			return
		}
		w.Header().Set("Content-Type", "application/feed+json; charset=utf-8")
		domain.WriteJSON(w, http.StatusOK, r.svc.Pub.RenderJSONFeed(site, posts))
	})
	r.mux.HandleFunc("GET /public/v1/sites/{handle}/sitemap.xml", func(w http.ResponseWriter, req *http.Request) {
		site, posts, err := r.svc.Pub.ListPublicPosts(req.Context(), req.PathValue("handle"), 100)
		if err != nil {
			domain.WriteError(w, "", err)
			return
		}
		xmlBytes, err := r.svc.Pub.RenderSitemapXML(site, posts)
		if err != nil {
			domain.WriteError(w, "", err)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		_, _ = w.Write(xmlBytes)
	})
	r.mux.HandleFunc("GET /public/v1/sites/{handle}/llms.txt", func(w http.ResponseWriter, req *http.Request) {
		site, posts, err := r.svc.Pub.ListPublicPosts(req.Context(), req.PathValue("handle"), 50)
		if err != nil {
			domain.WriteError(w, "", err)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(r.svc.Pub.RenderLLMsTxt(site, posts)))
	})
}

// authorizeBlobRead allows access to a blob's uploader, tenant admins, or members who can view a referencing document.
func (r *Router) authorizeBlobRead(ctx context.Context, pc *domain.PrincipalContext, id uuid.UUID) error {
	if pc == nil {
		return domain.NewError(http.StatusUnauthorized, domain.ErrUnauthorized, "unauthenticated", nil)
	}
	info, err := r.svc.Blob.BlobAccess(ctx, pc.TenantID, id)
	if err != nil {
		return err
	}
	if info.UploadedBy == pc.ActorID || pc.HasScope("admin") {
		return nil
	}
	for _, spaceID := range info.DocSpaces {
		if _, err := r.svc.Auth.AuthorizeSpace(ctx, pc, spaceID, "viewer"); err == nil {
			return nil
		}
	}
	return domain.NewError(http.StatusNotFound, domain.ErrNotFound, "blob not found", nil)
}

func (r *Router) writeBlobResponse(w http.ResponseWriter, rec *storage.BlobRecord, rc io.ReadCloser, publicCache bool) {
	w.Header().Set("Content-Type", rec.MIMEType)
	if publicCache {
		w.Header().Set("Cache-Control", "public, max-age=60, stale-while-revalidate=300")
	} else {
		w.Header().Set("Cache-Control", "private, no-cache")
	}
	if rec.MIMEType == "image/svg+xml" {
		w.Header().Set("Content-Disposition", `attachment; filename="`+rec.OriginalFilename+`"`)
	}
	_, _ = io.Copy(w, rc)
}

// deleteWarRoomRoom handles DELETE /api/v1/war-room/rooms/{room}. The JSON body
// is optional (empty or {} keeps zero values); malformed JSON is rejected with
// 400 and a body over warRoomDeleteBodyMaxBytes with 413.
func (r *Router) deleteWarRoomRoom(w http.ResponseWriter, req *http.Request, pc *domain.PrincipalContext) {
	var in struct {
		DeleteKnowledge bool   `json:"delete_knowledge"`
		ConfirmName     string `json:"confirm_name"`
	}
	if err := decodeOptionalJSONBody(req.Body, warRoomDeleteBodyMaxBytes, &in); err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	room, roomErr := parseRoomQueryParam(req.PathValue("room"))
	if roomErr != nil {
		domain.WriteError(w, pc.RequestID, roomErr)
		return
	}
	res, err := r.svc.MCP.DeleteRoom(req.Context(), pc, room, in.DeleteKnowledge, in.ConfirmName)
	if err != nil {
		domain.WriteError(w, pc.RequestID, err)
		return
	}
	domain.WriteJSON(w, http.StatusOK, res)
}

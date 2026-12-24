package config

import (
	"os"
	"strconv"
	"strings"
)

// Config holds all 12-factor configuration for xingyu-engine.
type Config struct {
	HTTPAddr            string
	PublicBaseURL       string
	MCPPublicURL        string
	CORSAllowedOrigins  []string
	DatabaseMigratorURL string
	DatabaseAppURL      string
	DatabaseWorkerURL   string
	BlobStorageDir      string
	MaxSpaceDepth       int
	MaxUploadBytes      int64
	EnableDCRCompat     bool

	// Embedding / Rerank / LLM (optional; BM25 works with zero AI config)
	EmbeddingBaseURL string
	EmbeddingAPIKey  string
	EmbeddingModel   string
	EmbeddingDim     int
	EmbeddingSpace   string

	RerankBaseURL string
	RerankAPIKey  string
	RerankModel   string

	LLMBaseURL string
	LLMAPIKey  string
	LLMModel   string

	DoclingURL string

	// Standard Web Push (RFC 8291 / RFC 8292 VAPID) for approval card notifications.
	WebPushVAPIDPublicKey  string
	WebPushVAPIDPrivateKey string
	WebPushVAPIDSubject    string

	// FeatureFlags lists enabled feature flags (XINGYU_FEATURES, CSV).
	// Defaults to all conversation workbench features; set "none" to disable all.
	FeatureFlags []string

	// Rate limits (requests per minute)
	RateLimitPublicRPM   int
	RateLimitMCPReadRPM  int
	RateLimitMCPWriteRPM int
}

func Load() Config {
	migratorURL := envOr("DATABASE_MIGRATOR_URL", "postgres://xingyu_migrator:xingyu_dev_pass@127.0.0.1:5432/xingyu?sslmode=disable")
	appURL := envOr("DATABASE_APP_URL", "postgres://xingyu_app:xingyu_app_dev@127.0.0.1:5432/xingyu?sslmode=disable")
	workerURL := envOr("DATABASE_WORKER_URL", "postgres://xingyu_worker:xingyu_worker_dev@127.0.0.1:5432/xingyu?sslmode=disable")
	embModel := envOr("EMBEDDING_MODEL", "BAAI/bge-m3")
	embDim := envInt("EMBEDDING_DIM", 1024)
	embSpace := envOr("EMBEDDING_SPACE", "default:"+embModel+":v1:"+strconv.Itoa(embDim)+":cosine")

	publicBase := strings.TrimRight(envOr("PUBLIC_BASE_URL", "http://127.0.0.1:8080"), "/")
	mcpPublicURL := strings.TrimRight(envOr("MCP_PUBLIC_URL", publicBase+"/mcp"), "/")

	return Config{
		HTTPAddr:            envOr("HTTP_ADDR", ":8080"),
		PublicBaseURL:       publicBase,
		MCPPublicURL:        mcpPublicURL,
		CORSAllowedOrigins:  splitCSV(envOr("CORS_ALLOWED_ORIGINS", "http://localhost:3000,http://127.0.0.1:3000,http://localhost:5173")),
		DatabaseMigratorURL: migratorURL,
		DatabaseAppURL:      appURL,
		DatabaseWorkerURL:   workerURL,
		BlobStorageDir:      envOr("BLOB_STORAGE_DIR", "./data/blobs"),
		MaxSpaceDepth:       envInt("MAX_SPACE_DEPTH", 12),
		MaxUploadBytes:      int64(envInt("MAX_UPLOAD_MB", 25)) * 1024 * 1024,
		EnableDCRCompat:     envBool("ENABLE_DCR_COMPAT", true),

		EmbeddingBaseURL: strings.TrimRight(os.Getenv("EMBEDDING_BASE_URL"), "/"),
		EmbeddingAPIKey:  os.Getenv("EMBEDDING_API_KEY"),
		EmbeddingModel:   embModel,
		EmbeddingDim:     embDim,
		EmbeddingSpace:   embSpace,

		RerankBaseURL: strings.TrimRight(os.Getenv("RERANK_BASE_URL"), "/"),
		RerankAPIKey:  os.Getenv("RERANK_API_KEY"),
		RerankModel:   envOr("RERANK_MODEL", "BAAI/bge-reranker-v2-m3"),

		LLMBaseURL: strings.TrimRight(os.Getenv("LLM_BASE_URL"), "/"),
		LLMAPIKey:  os.Getenv("LLM_API_KEY"),
		LLMModel:   os.Getenv("LLM_MODEL"),

		DoclingURL: strings.TrimRight(os.Getenv("DOCLING_URL"), "/"),

		WebPushVAPIDPublicKey:  strings.TrimSpace(os.Getenv("WEB_PUSH_VAPID_PUBLIC_KEY")),
		WebPushVAPIDPrivateKey: strings.TrimSpace(os.Getenv("WEB_PUSH_VAPID_PRIVATE_KEY")),
		WebPushVAPIDSubject:    envOr("WEB_PUSH_VAPID_SUBJECT", "mailto:ops@zhangwansen.click"),

		FeatureFlags: splitCSV(envOr("XINGYU_FEATURES", "conv_tasks,conv_search,conv_sse,conv_rename,conv_delete,conv_mention_guard")),

		RateLimitPublicRPM:   envInt("RATE_LIMIT_PUBLIC_RPM", 300),
		RateLimitMCPReadRPM:  envInt("RATE_LIMIT_MCP_READ_RPM", 240),
		RateLimitMCPWriteRPM: envInt("RATE_LIMIT_MCP_WRITE_RPM", 60),
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	if v := strings.TrimSpace(strings.ToLower(os.Getenv(key))); v != "" {
		return v == "1" || v == "true" || v == "yes"
	}
	return fallback
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if t := strings.TrimSpace(part); t != "" {
			out = append(out, t)
		}
	}
	return out
}

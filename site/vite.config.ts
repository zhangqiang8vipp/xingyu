import fs from "node:fs";
import type { IncomingMessage, ServerResponse } from "node:http";
import os from "node:os";
import path from "node:path";
import vinext from "vinext";
import { defineConfig, type ViteDevServer } from "vite";
import hostingConfig from "./.openai/hosting.json" with { type: "json" };
import { sites } from "./plugins/sites-vite-plugin.ts";

const DEVELOPMENT_DATABASE_ID = "4e2a8280-5a0f-4534-bee6-4329ff16231a";
const PRODUCTION_PREVIEW_DATABASE_ID = "6c4a3215-cbe7-426e-bfef-17acc33db39a";

const { d1, r2 } = hostingConfig;

// macOS Seatbelt blocks FSEvents, so Codex previews need polling for HMR.
const isCodexSeatbeltSandbox = process.env.CODEX_SANDBOX === "seatbelt";

export default defineConfig(async ({ command, mode }) => {
  const appEnvironment = command === "build" || mode === "production" ? "production" : "development";
  const localBindingConfig = {
    main: "./worker/index.ts",
    compatibility_flags: ["nodejs_compat"],
    vars: {
      APP_ENV: appEnvironment,
      DB_SCHEMA_MODE: "migration-only",
      INSTANCE_ID: appEnvironment === "development" ? "development:local" : "production:local-preview",
      XINGYU_BACKEND: process.env.XINGYU_BACKEND || "go",
      GO_ENGINE_URL: process.env.GO_ENGINE_URL || "http://127.0.0.1:8080",
      GO_ENGINE_HANDLE: process.env.GO_ENGINE_HANDLE || "xingyu",
    },
    d1_databases: d1
      ? [
          {
            binding: d1,
            database_name: appEnvironment === "development" ? "xingyu-development-v2" : "xingyu-production-preview-v2",
            database_id: appEnvironment === "development"
              ? DEVELOPMENT_DATABASE_ID
              : PRODUCTION_PREVIEW_DATABASE_ID,
          },
        ]
      : [],
    r2_buckets: r2
      ? [
          {
            binding: r2,
            bucket_name: appEnvironment === "development" ? "xingyu-development-media" : "xingyu-production-preview-media",
          },
        ]
      : [],
  };

  // Keep Wrangler and Miniflare state project-local. These are non-secret tool
  // settings; application environment belongs in ignored `.env*` files.
  process.env.WRANGLER_WRITE_LOGS ??= "false";
  process.env.WRANGLER_LOG_PATH ??= ".wrangler/logs";
  process.env.MINIFLARE_REGISTRY_PATH ??= ".wrangler/registry";

  // Wrangler snapshots its log path while the Cloudflare plugin is imported.
  const { cloudflare } = await import("@cloudflare/vite-plugin");
  const xingyuBuildId = (process.env.XINGYU_BUILD_ID || Date.now().toString(36)).trim();

  return {
    define: {
      __XINGYU_BUILD_ID__: JSON.stringify(xingyuBuildId),
    },
    server: {
      host: "127.0.0.1",
      ...(isCodexSeatbeltSandbox
        ? { watch: { useFsEvents: false, usePolling: true } }
        : {}),
    },
    plugins: [
      {
        name: "xingyu-katex-font-display",
        enforce: "pre",
        transform(code: string, id: string) {
          if (!id.includes("katex/dist/katex.min.css")) return null;
          return code.replaceAll("font-display:block", "font-display:swap");
        },
      },
      {
        // Mermaid diagrams only render in the browser (useEffect); stubbing it in
        // non-client environments drops ~5 MB of unused diagram/cytoscape chunks from the Worker bundle.
        name: "xingyu-ssr-no-mermaid",
        enforce: "pre",
        resolveId(id: string) {
          if (id === "mermaid" && this.environment?.name && this.environment.name !== "client") {
            return "\0virtual:xingyu-mermaid-ssr-stub";
          }
          return null;
        },
        load(id: string) {
          if (id === "\0virtual:xingyu-mermaid-ssr-stub") {
            return "export default { initialize() {}, render: async () => ({ svg: '' }) };";
          }
          return null;
        },
      },
      {
        // Local dev convenience: auto-attach ~/.xingyu/config.json PAT into HttpOnly cookie
        // on loopback requests so /studio opens directly into the real account.
        name: "xingyu-local-node-session",
        apply: "serve",
        configureServer(server: ViteDevServer) {
          if (appEnvironment !== "development") return;
          const isLoopback = (addr: string | undefined) =>
            addr === "127.0.0.1" || addr === "::1" || addr === "::ffff:127.0.0.1";
          const readLocalPat = () => {
            try {
              const cfgPath = path.join(os.homedir(), ".xingyu", "config.json");
              if (!fs.existsSync(cfgPath)) return "";
              const cfg = JSON.parse(fs.readFileSync(cfgPath, "utf8")) as { pat?: unknown };
              return typeof cfg?.pat === "string" ? cfg.pat.trim() : "";
            } catch {
              return "";
            }
          };
          server.middlewares.use((req: IncomingMessage, res: ServerResponse, next: () => void) => {
            if (!isLoopback(req.socket?.remoteAddress) || !req.url || req.method !== "GET") {
              next();
              return;
            }
            const parsed = new URL(req.url, "http://127.0.0.1");
            const isLoginHook = parsed.pathname === "/__local_node_login";
            const cookie = String(req.headers.cookie || "");
            const hasSession = /(?:^|;\s*)xingyu_session=/.test(cookie);
            const isRsc = Boolean(req.headers.rsc) || parsed.searchParams.has("_rsc");
            const isAutoStudio =
              parsed.pathname === "/studio" &&
              !isRsc &&
              parsed.searchParams.get("demo") !== "1" &&
              !parsed.searchParams.has("mode") &&
              !hasSession;
            if (!isLoginHook && !isAutoStudio) {
              next();
              return;
            }
            const pat = readLocalPat();
            if (!pat) {
              next();
              return;
            }
            const target = isLoginHook
              ? "/studio?view=rooms"
              : parsed.search
                ? `${parsed.pathname}${parsed.search}`
                : "/studio?view=rooms";
            res.statusCode = 302;
            res.setHeader(
              "Set-Cookie",
              `xingyu_session=${encodeURIComponent(pat)}; Path=/; HttpOnly; SameSite=Lax`,
            );
            res.setHeader("Cache-Control", "no-store");
            res.setHeader("Location", target);
            res.end();
          });
        },
      },
      vinext(),
      sites(),
      cloudflare({
        viteEnvironment: { name: "rsc", childEnvironments: ["ssr"] },
        config: localBindingConfig,
      }),
    ],
  };
});

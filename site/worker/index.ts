/** Cloudflare Worker entry point for the vinext-starter template. */
import { handleImageOptimization, DEFAULT_DEVICE_SIZES, DEFAULT_IMAGE_SIZES } from "vinext/server/image-optimization";
import handler from "vinext/server/app-router-entry";
import { handleAttachmentUpload } from "@/server/attachment-upload";
import { identityFromRequest } from "@/server/auth/identity-session";
import { adminRuntimeEnv, requestHasAdminSession, validSessionSecret } from "@/db/admin-session";
import { enqueueExpiredUnboundAttachments, UNBOUND_ATTACHMENT_RETENTION_DAYS } from "@/db/attachment-cleanup";
import { cleanupExpiredPostViews, POST_VIEWS_RETENTION_DAYS } from "@/db/view-tracking";
import { compactDocumentRevisions } from "@/db/revision-compaction";
import { ensureDatabase } from "@/db/bootstrap";
import { schemaVersion } from "@/db/bootstrap";
import { collectSiteHealth } from "@/db/health";
import { cspHeaderFor, cspModeLabel, summarizeCspReport, CSP_REPORT_PATH } from "@/domain/security/csp";
import { hasRequestIdentity, isHtmlDocumentRequest, isPublicDocumentRequest, publicDocumentCacheControl, publicDocumentCacheKey, publicDocumentCategory, publicDocumentStorageCacheControl, readPublicContentRevision, responseAllowsPublicStorage } from "./public-document-cache";
import { normalizeImageOutputFormat } from "@/domain/media/image-transform";
import { workerErrorResponse, type WorkerErrorCode } from "./error-page";

function isUpstreamGatewayError(error: unknown): boolean {
  if (!(error instanceof Error)) return false;
  const text = `${error.name} ${error.message}`.toLowerCase();
  return (
    text.includes("fetch failed") ||
    text.includes("network") ||
    text.includes("econnrefused") ||
    text.includes("timed out") ||
    text.includes("timeout") ||
    text.includes("bad gateway") ||
    text.includes("upstream")
  );
}

declare const __XINGYU_BUILD_ID__: string | undefined;
const WORKER_BUILD_ID =
  typeof __XINGYU_BUILD_ID__ === "string" && __XINGYU_BUILD_ID__.length > 0
    ? __XINGYU_BUILD_ID__
    : "dev";

function isOAuthPath(pathname: string): boolean {
  return pathname === "/.well-known/oauth-authorization-server"
    || pathname === "/.well-known/openid-configuration"
    || pathname === "/.well-known/oauth-protected-resource"
    || pathname === "/.well-known/oauth-protected-resource/mcp"
    || pathname === "/oauth/authorize"
    || pathname === "/oauth/token"
    || pathname === "/oauth/revoke"
    || pathname === "/oauth/register";
}

function isMcpPath(pathname: string): boolean {
  return pathname === "/mcp" || pathname === "/mcp/" || pathname === "/mcp/public" || pathname === "/mcp/public/";
}

function isA2APath(pathname: string): boolean {
  return pathname === "/a2a"
    || pathname === "/a2a/"
    || pathname === "/.well-known/agent-card.json"
    || pathname === "/.well-known/agent.json";
}

function isGoEngineBackend(env: Env): boolean {
  return ((env as unknown as { XINGYU_BACKEND?: string }).XINGYU_BACKEND || "").toLowerCase() === "go";
}

function goEngineOrigin(env: Env): string {
  return ((env as unknown as { GO_ENGINE_URL?: string }).GO_ENGINE_URL || "").replace(/\/+$/, "");
}

function isGoPublicHtmlPath(pathname: string): boolean {
  return pathname === "/" || pathname === "/saas" || pathname === "/blog" || pathname.startsWith("/blog/");
}

function hasSessionCookie(request: Request): boolean {
  const cookie = request.headers.get("cookie") || "";
  return cookie.includes("xingyu_session=") || cookie.includes("xingyu_admin=");
}

function readLangCookie(request: Request): "zh" | "en" {
  const cookie = request.headers.get("cookie") || "";
  return /(?:^|;\s*)xingyu-language=en(?:;|$)/.test(cookie) ? "en" : "zh";
}

async function handleDirectEngineProxy(request: Request, url: URL, env: Env, ctx: ExecutionContext): Promise<Response> {
  const origin = goEngineOrigin(env);
  if (!origin) {
    return Response.json({ error: "engine_unconfigured" }, { status: 503, headers: { "Cache-Control": "no-store" } });
  }
  const targetPath = url.pathname.slice("/api/engine".length) || "/";
  if (targetPath === "/metrics" || targetPath === "/metrics/") {
    return new Response("404 page not found\n", { status: 404, headers: { "Content-Type": "text/plain; charset=utf-8", "Cache-Control": "no-store" } });
  }
  const targetUrl = `${origin}${targetPath}${url.search}`;
  const method = request.method.toUpperCase();
  const isCacheablePublicGet =
    env.APP_ENV !== "development" &&
    method === "GET" &&
    !targetPath.startsWith("/public/v1/preview/") &&
    (targetPath.startsWith("/public/v1/") || /^\/api\/v1\/blobs\/[0-9a-f-]{36}$/i.test(targetPath)) &&
    !request.headers.has("authorization") &&
    !hasSessionCookie(request) &&
    !url.searchParams.has("access_token");

  const apiCacheKey = isCacheablePublicGet
    ? new Request(
        new URL(
          `/__xy_api_cache${targetPath}${url.search}${
            /^\/api\/v1\/blobs\/[0-9a-f-]{36}$/i.test(targetPath) &&
            (request.headers.get("accept") || "").includes("image/webp")
              ? (url.search ? "&" : "?") + "__fmt=webp"
              : ""
          }`,
          url.origin,
        ),
        { method: "GET" },
      )
    : null;

  if (apiCacheKey) {
    const hit = await edgeCache.match(apiCacheKey);
    if (hit) {
      const h = new Headers(hit.headers);
      h.set("X-Xingyu-Cache", "HIT");
      return new Response(hit.body, { status: hit.status, headers: h });
    }
  }

  const isSSEEventsEndpoint = targetPath === "/api/v1/events/stream";
  const fwdHeaders = new Headers();
  for (const h of ["content-type", "accept", "accept-encoding", "cookie", "authorization", "mcp-session-id", "mcp-protocol-version", "mcp-method", "last-event-id", "traceparent"]) {
    const val = request.headers.get(h);
    if (val) fwdHeaders.set(h, val);
  }
  if (isSSEEventsEndpoint) {
    // 仅对 SSE 流端点透传 CORS 请求头，由 Go 后端严格执行白名单与沙箱 Origin: null 无凭证放行策略。
    for (const h of ["origin", "access-control-request-method", "access-control-request-headers"]) {
      const val = request.headers.get(h);
      if (val) fwdHeaders.set(h, val);
    }
  }
  const hasBody = method !== "GET" && method !== "HEAD";
  // 保持下载文件字节不变，避免本地 Worker 解压后沿用压缩前的长度。
  if (targetPath === "/api/v1/export" || targetPath.startsWith("/api/v1/blobs/")) {
    fwdHeaders.set("Accept-Encoding", "identity");
  }
  const acceptHeader = (request.headers.get("accept") || "").toLowerCase();
  const isStreamRequest =
    acceptHeader.includes("text/event-stream") ||
    targetPath.endsWith("/events") ||
    targetPath.endsWith("/stream");
  const started = performance.now();
  try {
    const upstream = await fetch(targetUrl, {
      method,
      headers: fwdHeaders,
      body: hasBody ? request.body : undefined,
      signal: isStreamRequest ? undefined : AbortSignal.timeout(20_000),
    });
    const outHeaders = new Headers();
    for (const h of ["content-type", "content-disposition", "content-encoding", "vary", "etag", "last-modified", "traceparent"]) {
      const val = upstream.headers.get(h);
      if (val) outHeaders.set(h, val);
    }
    if (isSSEEventsEndpoint) {
      for (const h of [
        "access-control-allow-origin",
        "access-control-allow-methods",
        "access-control-allow-headers",
        "access-control-allow-credentials",
        "access-control-expose-headers",
        "access-control-max-age",
      ]) {
        const val = upstream.headers.get(h);
        if (val) outHeaders.set(h, val);
      }
    }
    const setCookies = typeof upstream.headers.getSetCookie === "function"
      ? upstream.headers.getSetCookie()
      : (upstream.headers.get("set-cookie") ? [upstream.headers.get("set-cookie")!] : []);
    for (const sc of setCookies) outHeaders.append("Set-Cookie", sc);

    const outCt = upstream.headers.get("content-type") || "";
    if (outCt.includes("text/event-stream")) {
      outHeaders.set("Cache-Control", "no-cache, no-transform");
      outHeaders.set("X-Accel-Buffering", "no");
      return new Response(upstream.body, { status: upstream.status, headers: outHeaders });
    }

    outHeaders.set("Server-Timing", `engine;dur=${(performance.now() - started).toFixed(1)}`);
    if (apiCacheKey && upstream.ok && setCookies.length === 0) {
      const isPublicBlob = /^\/api\/v1\/blobs\/[0-9a-f-]{36}$/i.test(targetPath);
      const wantsWebp = isPublicBlob && (request.headers.get("accept") || "").includes("image/webp");
      const isTransformableRaster =
        wantsWebp &&
        /^image\/(png|jpeg|jpg)$/i.test(outCt.split(";", 1)[0].trim()) &&
        env.IMAGES &&
        upstream.body;

      if (isTransformableRaster) {
        try {
          const [toTransform, fallbackStream] = upstream.body!.tee();
          const reqW = Number(url.searchParams.get("width") || url.searchParams.get("w") || 0);
          const targetW = reqW >= 160 && reqW <= 1600 ? Math.round(reqW) : 1200;
          const transformed = await env.IMAGES
            .input(toTransform)
            .transform({ width: targetW, fit: "scale-down" })
            .output({ format: "image/webp", quality: 78 });
          const imgResp = transformed.response();
          if (imgResp.ok) {
            void fallbackStream.cancel();
            const imgHeaders = new Headers(imgResp.headers);
            imgHeaders.set("Cache-Control", "public, max-age=600, s-maxage=1800, stale-while-revalidate=86400");
            imgHeaders.set("Vary", "Accept");
            imgHeaders.set("X-Xingyu-Cache", "MISS");
            imgHeaders.set("X-Xingyu-Img", `webp-${targetW}`);
            const out = new Response(imgResp.body, { status: 200, headers: imgHeaders });
            const toCache = out.clone();
            toCache.headers.set("Cache-Control", "public, max-age=1800");
            ctx.waitUntil(edgeCache.put(apiCacheKey, toCache));
            return out;
          }
          // Fall back to original bytes if Images returned non-OK
          outHeaders.set("Cache-Control", "public, max-age=120, s-maxage=300, stale-while-revalidate=3600");
          outHeaders.set("X-Xingyu-Cache", "MISS");
          const resp = new Response(fallbackStream, { status: upstream.status, headers: outHeaders });
          const toCache = resp.clone();
          toCache.headers.set("Cache-Control", "public, max-age=300");
          ctx.waitUntil(edgeCache.put(apiCacheKey, toCache));
          return resp;
        } catch {
          // Fall through to raw proxy if env.IMAGES is unavailable in local dev
        }
      }

      outHeaders.set(
        "Cache-Control",
        isPublicBlob
          ? "public, max-age=120, s-maxage=300, stale-while-revalidate=3600"
          : "public, max-age=15, s-maxage=30, stale-while-revalidate=300",
      );
      outHeaders.set("X-Xingyu-Cache", "MISS");
      const resp = new Response(upstream.body, { status: upstream.status, headers: outHeaders });
      const toCache = resp.clone();
      toCache.headers.set("Cache-Control", isPublicBlob ? "public, max-age=300" : "public, max-age=30");
      ctx.waitUntil(edgeCache.put(apiCacheKey, toCache));
      return resp;
    }

    outHeaders.set("Cache-Control", "no-store");
    return new Response(upstream.body, { status: upstream.status, headers: outHeaders });
  } catch {
    return Response.json(
      { error: "无法连接到 Go 引擎服务" },
      { status: 503, headers: { "Cache-Control": "no-store" } },
    );
  }
}

const edgeCache = (caches as CacheStorage & { default: Cache }).default;

function addSecurityHeaders(response: Response, url: URL, publicDocument: boolean, revision: string | null, identityBearing: boolean, htmlDocument: boolean): Response {
  const headers = new Headers(response.headers);
  headers.set("X-Content-Type-Options", "nosniff");
  headers.set("Referrer-Policy", "strict-origin-when-cross-origin");
  headers.set("Permissions-Policy", "camera=(), microphone=(), geolocation=()");
  headers.set("X-Frame-Options", "SAMEORIGIN");
  if (url.protocol === "https:") headers.set("Strict-Transport-Security", "max-age=31536000; includeSubDomains");

  if (identityBearing || url.pathname.startsWith("/admin") || url.pathname.startsWith("/api/admin") || url.pathname.startsWith("/preview")) {
    headers.set("Cache-Control", "no-store");
    headers.set("X-Robots-Tag", "noindex, nofollow");
  } else if (htmlDocument) {
    headers.set("Cache-Control",publicDocument&&response.ok?publicDocumentCacheControl(revision):"no-store");
  }
  if(htmlDocument)headers.set("CDN-Cache-Control","no-store");

  return new Response(response.body, {
    status: response.status,
    statusText: response.statusText,
    headers,
  });
}

// Image security config. SVG sources with .svg extension auto-skip the
// optimization endpoint on the client side (served directly, no proxy).
// To route SVGs through the optimizer (with security headers), set
// dangerouslyAllowSVG: true in next.config.js and uncomment below:
// const imageConfig: ImageConfig = { dangerouslyAllowSVG: true };

function applyCsp(headers: Headers, env: Env, htmlDocument: boolean) {
  if (!htmlDocument) return;
  const header = cspHeaderFor(cspModeLabel(env.CSP_MODE));
  if (header) headers.set(header.name, header.value);
}

async function readCspReport(request: Request, limit = 8192): Promise<unknown> {
  const contentType = request.headers.get("content-type")?.split(";", 1)[0].trim().toLowerCase();
  if (contentType !== "application/csp-report" || !request.body) return null;
  const reader = request.body.getReader();
  const chunks: Uint8Array[] = [];
  let size = 0;
  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      size += value.byteLength;
      if (size > limit) {
        await reader.cancel();
        return null;
      }
      chunks.push(value);
    }
  } finally {
    reader.releaseLock();
  }
  const bytes = new Uint8Array(size);
  let offset = 0;
  for (const chunk of chunks) { bytes.set(chunk, offset); offset += chunk.byteLength; }
  try { return JSON.parse(new TextDecoder().decode(bytes)); } catch { return null; }
}

async function handleWorkerFetch(request: Request, env: Env, ctx: ExecutionContext): Promise<Response> {
    const requestStartedAt = performance.now();
    const url = new URL(request.url);
    const goMode = isGoEngineBackend(env);

    // Fast-path 0: Handle CSP reports immediately without touching D1
    if (url.pathname === CSP_REPORT_PATH && request.method === "POST") {
      if (cspModeLabel(env.CSP_MODE) !== "off") {
        const summary = summarizeCspReport(await readCspReport(request).catch(() => null));
        if (summary) console.error(JSON.stringify({ event: "csp_violation", at: new Date().toISOString(), ...summary }));
      }
      return new Response(null, { status: 204, headers: { "Cache-Control": "no-store" } });
    }

    // Fast-path 1: Zero-copy streaming proxy for /api/engine/*, /mcp*, /oauth/* (skips D1 ensureDatabase & Vinext router)
    if (url.pathname === "/api/engine" || url.pathname.startsWith("/api/engine/")) {
      return handleDirectEngineProxy(request, url, env, ctx);
    }

    if (isOAuthPath(url.pathname)) {
      const origin = goEngineOrigin(env);
      if (url.pathname !== "/oauth/authorize" || request.method.toUpperCase() !== "GET") {
        if (!origin) {
          return Response.json({ error: "engine_unconfigured" }, { status: 503, headers: { "Cache-Control": "no-store" } });
        }
        const target = `${origin}${url.pathname}${url.search}`;
        const fwdHeaders = new Headers();
        for (const h of ["authorization", "content-type", "accept", "accept-encoding", "cookie", "origin", "access-control-request-method", "access-control-request-headers"]) {
          const val = request.headers.get(h);
          if (val) fwdHeaders.set(h, val);
        }
        const method = request.method.toUpperCase();
        const hasBody = method !== "GET" && method !== "HEAD";
        try {
          const upstream = await fetch(target, {
            method,
            headers: fwdHeaders,
            body: hasBody ? request.body : undefined,
            signal: AbortSignal.timeout(15_000),
          });
          const outHeaders = new Headers(upstream.headers);
          outHeaders.set("Cache-Control", "no-store");
          return new Response(upstream.body, {
            status: upstream.status,
            statusText: upstream.statusText,
            headers: outHeaders,
          });
        } catch {
          return Response.json(
            { error: "upstream_gateway_timeout" },
            { status: 502, headers: { "Cache-Control": "no-store" } },
          );
        }
      }
    }

    if (isMcpPath(url.pathname)) {
      const origin = goEngineOrigin(env);
      if (!origin) {
        return Response.json({ error: "engine_unconfigured" }, { status: 503, headers: { "Cache-Control": "no-store" } });
      }
      const target = `${origin}${url.pathname}${url.search}`;
      const fwdHeaders = new Headers();
      for (const h of ["authorization", "content-type", "accept", "accept-encoding", "mcp-session-id", "mcp-protocol-version", "mcp-method", "last-event-id", "traceparent", "cookie", "origin", "access-control-request-method", "access-control-request-headers"]) {
        const val = request.headers.get(h);
        if (val) fwdHeaders.set(h, val);
      }
      const method = request.method.toUpperCase();
      const hasBody = method !== "GET" && method !== "HEAD";
      const isMcpStream = method === "GET" && (request.headers.get("accept") || "").toLowerCase().includes("text/event-stream");
      try {
        const upstream = await fetch(target, {
          method,
          headers: fwdHeaders,
          body: hasBody ? request.body : undefined,
          signal: isMcpStream ? undefined : AbortSignal.timeout(25_000),
        });
        const outHeaders = new Headers(upstream.headers);
        outHeaders.set("Cache-Control", "no-store");
        return new Response(upstream.body, {
          status: upstream.status,
          statusText: upstream.statusText,
          headers: outHeaders,
        });
      } catch {
        return Response.json(
          { error: "mcp_upstream_unreachable" },
          { status: 502, headers: { "Cache-Control": "no-store" } },
        );
      }
    }

    if (isA2APath(url.pathname)) {
      const origin = goEngineOrigin(env);
      if (!origin) {
        return Response.json({ error: "engine_unconfigured" }, { status: 503, headers: { "Cache-Control": "no-store" } });
      }
      const target = `${origin}${url.pathname}${url.search}`;
      const fwdHeaders = new Headers();
      for (const h of ["authorization", "content-type", "accept", "accept-encoding", "traceparent", "origin", "access-control-request-method", "access-control-request-headers"]) {
        const val = request.headers.get(h);
        if (val) fwdHeaders.set(h, val);
      }
      const method = request.method.toUpperCase();
      const hasBody = method !== "GET" && method !== "HEAD";
      try {
        const upstream = await fetch(target, {
          method,
          headers: fwdHeaders,
          body: hasBody ? request.body : undefined,
          signal: AbortSignal.timeout(20_000),
        });
        const outHeaders = new Headers(upstream.headers);
        outHeaders.set("Cache-Control", url.pathname.startsWith("/.well-known/") ? "public, max-age=300" : "no-store");
        return new Response(upstream.body, {
          status: upstream.status,
          statusText: upstream.statusText,
          headers: outHeaders,
        });
      } catch {
        return Response.json(
          { error: "a2a_upstream_unreachable" },
          { status: 502, headers: { "Cache-Control": "no-store" } },
        );
      }
    }

    if (url.pathname === "/_vinext/image") {
      const allowedWidths = [...DEFAULT_DEVICE_SIZES, ...DEFAULT_IMAGE_SIZES];
      return handleImageOptimization(request, {
        fetchAsset: (path) => env.ASSETS.fetch(new Request(new URL(path, request.url))),
        transformImage: async (body, { width, format, quality }) => {
          const result = await env.IMAGES.input(body).transform(width > 0 ? { width } : {}).output({ format:normalizeImageOutputFormat(format), quality });
          return result.response();
        },
      }, allowedWidths);
    }

    if (url.pathname === "/login" && (request.method === "GET" || request.method === "HEAD")) {
      const next = new URLSearchParams();
      const rawMode = url.searchParams.get("mode") ?? "";
      const mode = ["login", "register", "forgot-password", "reset-password"].includes(rawMode) ? rawMode : "login";
      next.set("mode", mode);
      const returnTo = url.searchParams.get("return_to") ?? "";
      if (returnTo.startsWith("/") && !returnTo.startsWith("//") && !returnTo.includes("\\") && !/[\u0000-\u001f]/.test(returnTo) && !returnTo.startsWith("/login")) {
        next.set("return_to", returnTo);
      }
      const token = url.searchParams.get("token");
      if (token) next.set("token", token);
      return addSecurityHeaders(
        new Response(null, {
          status: 307,
          headers: {
            Location: `${url.origin}/studio?${next.toString()}`,
            "Cache-Control": "no-store",
          },
        }),
        url,
        false,
        null,
        false,
        false,
      );
    }

    // Fast-path 2: Go-mode public HTML edge cache for /, /saas, /blog/* (skips D1 ensureDatabase & revision query!)
    const htmlDocument = isHtmlDocumentRequest(request);
    const goPublicHtmlCacheable =
      goMode &&
      env.APP_ENV !== "development" &&
      htmlDocument &&
      request.method === "GET" &&
      isGoPublicHtmlPath(url.pathname) &&
      !request.headers.has("authorization") &&
      !hasSessionCookie(request) &&
      !request.headers.has("RSC") &&
      !request.headers.has("Next-Router-State-Tree") &&
      !url.searchParams.has("_rsc");

    if (goPublicHtmlCacheable) {
      const lang = readLangCookie(request);
      const goHtmlKeyUrl = new URL(url);
      goHtmlKeyUrl.searchParams.set("__xy_go_v", `${WORKER_BUILD_ID}.${lang}`);
      const goHtmlKey = new Request(goHtmlKeyUrl, { method: "GET" });
      const cached = await edgeCache.match(goHtmlKey);
      if (cached) {
        const headers = new Headers(cached.headers);
        applyCsp(headers, env, true);
        headers.set("X-Xingyu-Cache", "HIT");
        headers.set("X-Xingyu-Build", WORKER_BUILD_ID);
        headers.set("Cache-Control", "public, max-age=0, must-revalidate");
        headers.set("CDN-Cache-Control", "no-store");
        headers.set("Server-Timing", `edge-cache;dur=${(performance.now() - requestStartedAt).toFixed(1)}`);
        return new Response(cached.body, { status: cached.status, statusText: cached.statusText, headers });
      }
      const appResponse = await handler.fetch(request, env, ctx);
      const response = addSecurityHeaders(appResponse, url, true, "go", false, true);
      applyCsp(response.headers, env, true);
      response.headers.set("X-Xingyu-Build", WORKER_BUILD_ID);
      response.headers.set("Server-Timing", `app;dur=${(performance.now() - requestStartedAt).toFixed(1)}`);
      if (response.ok && !response.headers.has("Set-Cookie")) {
        const toCache = response.clone();
        toCache.headers.delete("CDN-Cache-Control");
        toCache.headers.set("Cache-Control", "public, max-age=300");
        toCache.headers.set("X-Xingyu-Cache", "HIT");
        ctx.waitUntil(edgeCache.put(goHtmlKey, toCache));
        response.headers.set("Cache-Control", "public, max-age=0, must-revalidate");
        response.headers.set("CDN-Cache-Control", "no-store");
        response.headers.set("X-Xingyu-Cache", "MISS");
      }
      return response;
    }

    // Fast-path 3: Go-mode /studio* HTML doesn't use D1 at all — skip ensureDatabase()!
    if (goMode && (url.pathname === "/studio" || url.pathname.startsWith("/studio/"))) {
      const appResponse = await handler.fetch(request, env, ctx);
      const response = addSecurityHeaders(appResponse, url, false, null, hasRequestIdentity(request), htmlDocument);
      applyCsp(response.headers, env, htmlDocument);
      response.headers.set("Server-Timing", `app;dur=${(performance.now() - requestStartedAt).toFixed(1)}`);
      return response;
    }

    await ensureDatabase();
    const identityBearing=hasRequestIdentity(request);
    if (url.pathname === "/" && request.method === "POST") {
      return addSecurityHeaders(new Response(null, {
        status: 405,
        headers: { "Allow": "GET, HEAD", "Cache-Control": "no-store" },
      }), url, false, null, identityBearing, false);
    }
    const cacheable = env.APP_ENV !== "development" && isPublicDocumentRequest(request, url);
    const revisionStartedAt=performance.now();
    const category=cacheable?publicDocumentCategory(url):undefined;
    const revision=cacheable?await readPublicContentRevision(env.DB,category??undefined):null;
    const revisionDuration=performance.now()-revisionStartedAt;
    const cacheKey=cacheable&&revision!==null?publicDocumentCacheKey(url,revision):null;

    // Multipart uploads to the original admin editor must bypass Vinext's Server Action classifier too.
    const attachmentUploadRoute = request.method === "POST" && url.pathname === "/api/attachments"
      && (request.headers.get("content-type")?.toLowerCase().startsWith("multipart/form-data;") ?? false);
    if (attachmentUploadRoute) {
      let passwordAdmin = false;
      if (await requestHasAdminSession(request)) {
        const runtime = adminRuntimeEnv();
        const configured = Boolean(validSessionSecret()
          && (runtime.ADMIN_PASSWORD_HASH || (runtime.APP_ENV !== "production" && runtime.ADMIN_PASSWORD)));
        if (configured) {
          const credential = await env.DB.prepare("SELECT legacy_admin FROM user_credentials WHERE user_id=1")
            .first<{ legacy_admin: number }>();
          passwordAdmin = credential?.legacy_admin === 1;
        }
      }
      const user = await identityFromRequest(request);
      if (passwordAdmin || user?.userId === 1) {
        const uploaded = await handleAttachmentUpload(request, { isAdmin: true });
        return addSecurityHeaders(uploaded,url,false,null,identityBearing,false);
      }
      if (user && user.userId !== 1) {
        const uploaded = await handleAttachmentUpload(request, { isAdmin: false, userId: user.userId });
        return addSecurityHeaders(uploaded,url,false,null,identityBearing,false);
      }
    }

    if (cacheKey) {
      const cached = await edgeCache.match(cacheKey);
      if (cached) {
        const headers = new Headers(cached.headers);
        applyCsp(headers, env, htmlDocument);
        headers.set("X-Xingyu-Cache", "HIT");
        headers.set("Cache-Control",publicDocumentCacheControl(revision));
        headers.set("CDN-Cache-Control","no-store");
        headers.set("Server-Timing", `cache-revision;dur=${revisionDuration.toFixed(1)}, edge-cache;dur=${(performance.now() - requestStartedAt).toFixed(1)}`);
        return new Response(cached.body, {
          status: cached.status,
          statusText: cached.statusText,
          headers,
        });
      }
    }

    const appResponse=await handler.fetch(request, env, ctx);
    const publicStorageAllowed=cacheable&&responseAllowsPublicStorage(appResponse);
    const response = addSecurityHeaders(appResponse, url, publicStorageAllowed,revision,identityBearing,htmlDocument);
    applyCsp(response.headers, env, htmlDocument);
    const appTiming = `${cacheable?`cache-revision;dur=${revisionDuration.toFixed(1)}, `:""}app;dur=${(performance.now() - requestStartedAt).toFixed(1)}`;
    // Preserve route-specific timings (notably the private login breakdown)
    // rather than clobbering them with the outer Worker total.
    const routeTiming = response.headers.get("Server-Timing");
    response.headers.set("Server-Timing", routeTiming ? appTiming + ", " + routeTiming : appTiming);
    if (cacheKey && publicStorageAllowed) {
      const cachedResponse = response.clone();
      cachedResponse.headers.set("Cache-Control",publicDocumentStorageCacheControl());
      cachedResponse.headers.delete("CDN-Cache-Control");
      cachedResponse.headers.set("X-Xingyu-Cache", "HIT");
      ctx.waitUntil(edgeCache.put(cacheKey, cachedResponse));
      response.headers.set("X-Xingyu-Cache", "MISS");
    }
    return response;
}

const worker = {
  async fetch(request: Request, env: Env, ctx: ExecutionContext): Promise<Response> {
    const url = new URL(request.url);
    const htmlDoc = isHtmlDocumentRequest(request) && !request.headers.has("RSC") && !url.searchParams.has("_rsc");
    try {
      const res = await handleWorkerFetch(request, env, ctx);
      if (htmlDoc && (res.status === 502 || res.status === 503) && !res.headers.has("X-Xingyu-Error-Page")) {
        return addSecurityHeaders(
          workerErrorResponse(res.status as WorkerErrorCode, readLangCookie(request), url.pathname),
          url,
          false,
          null,
          false,
          true,
        );
      }
      return res;
    } catch (error) {
      if (!htmlDoc) throw error;
      const code: WorkerErrorCode = isUpstreamGatewayError(error) ? 502 : 500;
      console.error(JSON.stringify({
        event: "worker_html_error",
        code,
        path: url.pathname,
        errorType: error instanceof Error ? error.name : typeof error,
      }));
      return addSecurityHeaders(
        workerErrorResponse(code, readLangCookie(request), url.pathname),
        url,
        false,
        null,
        false,
        true,
      );
    }
  },

  async scheduled(_event: ScheduledController, env: Env, ctx: ExecutionContext) {
    ctx.waitUntil((async () => {
      try {
        await ensureDatabase();
      } catch (error) {
        console.error(JSON.stringify({
          event: "scheduled_instance_guard_failed",
          errorType: error instanceof Error ? error.name : typeof error,
        }));
        return;
      }
      try {
        const enqueued = await enqueueExpiredUnboundAttachments(env.DB, UNBOUND_ATTACHMENT_RETENTION_DAYS);
        const pruned = await cleanupExpiredPostViews(env.DB, POST_VIEWS_RETENTION_DAYS);
        console.log(JSON.stringify({ event: "attachment_expiry_scan", enqueued, prunedViews: pruned }));
      } catch (error) {
        console.error(JSON.stringify({
          event: "attachment_expiry_scan_failed",
          errorType: error instanceof Error ? error.name : typeof error,
        }));
      }
      try {
        const quotaCleanup = await env.DB.prepare(
          "DELETE FROM oauth_rate_limits WHERE identifier LIKE 'qa:v1:%' AND window_started < ?"
        ).bind(Math.floor(Date.now()/1000)-30*86400).run();
        console.log(JSON.stringify({
          event: "qa_quota_retention_cleanup",
          pruned: quotaCleanup.meta.changes ?? 0,
        }));
      } catch (error) {
        console.error(JSON.stringify({
          event: "qa_quota_retention_cleanup_failed",
          errorType: error instanceof Error ? error.name : typeof error,
        }));
      }
      try {
        // Disabled until a protected production release records a D1 Time
        // Travel bookmark and explicitly opts in to bounded compaction.
        const enabled=await env.DB.prepare(
          "SELECT value FROM app_meta WHERE key='revision_delta_compaction_enabled'"
        ).first<{value:string}>();
        if(enabled?.value==="1"){
          const report=await compactDocumentRevisions(env.DB,25);
          console.log(JSON.stringify({event:"revision_delta_compaction",...report}));
        }
      }catch(error){
        console.error(JSON.stringify({
          event:"revision_delta_compaction_failed",
          errorType:error instanceof Error?error.name:typeof error,
        }));
      }
      try {
        const health = await collectSiteHealth(env.DB, schemaVersion);
        const anomalies = Object.entries(health.audit)
          .filter(([, count]) => count !== 0)
          .map(([name, count]) => ({ name, count }));
        if (!health.ownerPresent) anomalies.push({ name: "owner_missing", count: 1 });
        if (anomalies.length > 0) {
          console.error(JSON.stringify({
            event: "site_health_anomaly",
            anomalyCount: anomalies.length,
            anomalies,
            generatedAt: health.generatedAt,
          }));
        }
      } catch (error) {
        console.error(JSON.stringify({
          event: "site_health_check_failed",
          errorType: error instanceof Error ? error.name : typeof error,
        }));
      }
    })());
  },
} satisfies ExportedHandler<Env>;

export default worker;

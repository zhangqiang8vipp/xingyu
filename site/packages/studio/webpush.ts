/**
 * Browser helper for standard Web Push (RFC 8291 / VAPID) approval card alerts.
 * Zero Feishu dependency; pairs with /sw.js and /api/v1/webpush/*.
 */

export function isWebPushSupported(): boolean {
  return (
    typeof window !== "undefined" &&
    "serviceWorker" in navigator &&
    "PushManager" in window &&
    "Notification" in window
  );
}

function urlBase64ToUint8Array(base64Url: string): Uint8Array {
  const padded = base64Url.replace(/-/g, "+").replace(/_/g, "/");
  const padLen = (4 - (padded.length % 4)) % 4;
  const raw = atob(padded + "=".repeat(padLen));
  const out = new Uint8Array(raw.length);
  for (let i = 0; i < raw.length; i += 1) {
    out[i] = raw.charCodeAt(i);
  }
  return out;
}

export interface WebPushOptions {
  /** Engine REST base URL, e.g. "/api/engine/api/v1" or "https://mcp.zhangwansen.click/api/v1" */
  apiBase?: string;
  /** Optional extra headers such as Authorization: Bearer <PAT> */
  headers?: Record<string, string>;
  /** Service Worker path (defaults to "/sw.js") */
  swPath?: string;
}

export async function enableApprovalPush(opts: WebPushOptions = {}): Promise<{ ok: boolean; endpoint?: string; reason?: string }> {
  if (!isWebPushSupported()) {
    return { ok: false, reason: "unsupported" };
  }
  const perm = await Notification.requestPermission();
  if (perm !== "granted") {
    return { ok: false, reason: "permission_" + perm };
  }
  const base = (opts.apiBase || "/api/engine/api/v1").replace(/\/+$/, "");
  const commonHeaders: Record<string, string> = { Accept: "application/json", ...(opts.headers || {}) };

  const pkRes = await fetch(`${base}/webpush/public-key`, { headers: commonHeaders, credentials: "include" });
  if (!pkRes.ok) {
    return { ok: false, reason: `public_key_http_${pkRes.status}` };
  }
  const pkData = (await pkRes.json()) as { enabled?: boolean; public_key?: string };
  if (!pkData.enabled || !pkData.public_key) {
    return { ok: false, reason: "server_disabled" };
  }

  const reg = await navigator.serviceWorker.register(opts.swPath || "/sw.js", { scope: "/" });
  await navigator.serviceWorker.ready;

  let sub = await reg.pushManager.getSubscription();
  if (!sub) {
    const appKey = urlBase64ToUint8Array(pkData.public_key);
    sub = await reg.pushManager.subscribe({
      userVisibleOnly: true,
      applicationServerKey: appKey.buffer.slice(appKey.byteOffset, appKey.byteOffset + appKey.byteLength) as ArrayBuffer,
    });
  }

  const subJson = sub.toJSON();
  const saveRes = await fetch(`${base}/webpush/subscriptions`, {
    method: "POST",
    credentials: "include",
    headers: { ...commonHeaders, "Content-Type": "application/json" },
    body: JSON.stringify({
      endpoint: sub.endpoint,
      keys: subJson.keys || {},
      user_agent: navigator.userAgent || "",
    }),
  });
  if (!saveRes.ok) {
    return { ok: false, reason: `subscribe_http_${saveRes.status}` };
  }
  return { ok: true, endpoint: sub.endpoint };
}

export async function disableApprovalPush(opts: WebPushOptions = {}): Promise<{ ok: boolean; reason?: string }> {
  if (!isWebPushSupported()) {
    return { ok: false, reason: "unsupported" };
  }
  const reg = await navigator.serviceWorker.getRegistration(opts.swPath || "/sw.js");
  if (!reg) {
    return { ok: true };
  }
  const sub = await reg.pushManager.getSubscription();
  if (!sub) {
    return { ok: true };
  }
  const base = (opts.apiBase || "/api/engine/api/v1").replace(/\/+$/, "");
  await fetch(`${base}/webpush/subscriptions?endpoint=${encodeURIComponent(sub.endpoint)}`, {
    method: "DELETE",
    credentials: "include",
    headers: { Accept: "application/json", ...(opts.headers || {}) },
  }).catch(() => {});
  await sub.unsubscribe().catch(() => {});
  return { ok: true };
}

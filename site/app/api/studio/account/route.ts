import { goEngineBaseUrl, isGoEngineEnabled } from "@/db/go-engine";

const headers = { "Cache-Control": "no-store" };

/** 将 Go 的注册和重置结果收敛为页面状态，不把上游的会话或重置令牌返回前端。 */
export async function POST(request: Request) {
  const origin = new URL(request.url);
  if (!isGoEngineEnabled() || request.headers.get("origin") !== origin.origin) {
    return Response.json({ ok: false }, { status: 403, headers });
  }
  const data = await request.json().catch(() => null) as Record<string, unknown> | null;
  const action = data?.action;
  if (action !== "register" && action !== "forgot-password" && action !== "reset-password") {
    return Response.json({ ok: false }, { status: 400, headers });
  }
  const email = typeof data?.email === "string" ? data.email.trim() : "";
  const password = typeof data?.password === "string" ? data.password : "";
  const token = typeof data?.token === "string" ? data.token.trim() : "";
  if ((action !== "reset-password" && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) ||
    (action === "reset-password" && !token) || (action !== "forgot-password" && password.length < 8)) {
    return Response.json({ ok: false }, { status: 400, headers });
  }
  const payload = action === "register"
    ? { email, password, display_name: typeof data?.name === "string" ? data.name.trim() : "" }
    : action === "reset-password" ? { token, new_password: password } : { email };
  try {
    const upstream = await fetch(goEngineBaseUrl() + "/api/v1/auth/" + action, {
      method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload),
      cache: "no-store", redirect: "manual",
    });
    if (!upstream.ok) return Response.json({ ok: false }, { status: upstream.status < 400 ? 502 : upstream.status, headers });
    if (action !== "register") return Response.json({ ok: true }, { headers });
    const { session_token: session } = await upstream.json() as { session_token?: string };
    if (!session) return Response.json({ ok: false }, { status: 502, headers });
    const cookie = "xingyu_session=" + encodeURIComponent(session) + "; Path=/; HttpOnly; SameSite=Lax; Max-Age=604800" +
      (origin.protocol === "https:" ? "; Secure" : "");
    return Response.json({ ok: true }, { status: 201, headers: { ...headers, "Set-Cookie": cookie } });
  } catch {
    return Response.json({ ok: false }, { status: 503, headers });
  }
}

"use client";

import "@/features/islands/islands.css";
import { Suspense, useEffect, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { Wordmark } from "@/features/islands/icons";

function AuthorizeContent() {
  const router = useRouter();
  const params = useSearchParams();

  const clientId = params.get("client_id") || "";
  const redirectUri = params.get("redirect_uri") || "";
  const scope = params.get("scope") || "knowledge:read knowledge:write";
  const state = params.get("state") || "";
  const codeChallenge = params.get("code_challenge") || "";
  const codeChallengeMethod = params.get("code_challenge_method") || "S256";
  const resource = params.get("resource") || "";

  const [checking, setChecking] = useState(true);
  const [userEmail, setUserEmail] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    fetch("/api/identity/me", { credentials: "same-origin", cache: "no-store" })
      .then(async (r) => (r.ok ? await r.json() as { user?: { email?: string; displayName?: string } | null } : { user: null }))
      .then((d) => {
        if (!d.user) {
          const ret = encodeURIComponent(window.location.pathname + window.location.search);
          router.replace(`/studio?mode=login&return_to=${ret}`);
          return;
        }
        setUserEmail(d.user.email || d.user.displayName || "星屿创作者");
        setChecking(false);
      })
      .catch(() => {
        const ret = encodeURIComponent(window.location.pathname + window.location.search);
        router.replace(`/studio?mode=login&return_to=${ret}`);
      });
  }, [router]);

  const handleDecision = async (approved: boolean) => {
    setError("");
    setSubmitting(true);
    try {
      const res = await fetch("/api/engine/oauth/authorize/decision", {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          decision: approved ? "approve" : "deny",
          client_id: clientId,
          redirect_uri: redirectUri,
          scopes: scope.split(/\s+/).filter(Boolean),
          state,
          resource,
          code_challenge: codeChallenge,
          code_challenge_method: codeChallengeMethod,
        }),
      });
      const data = (await res.json().catch(() => ({}))) as {
        redirect_to?: string;
        redirect_url?: string;
        code?: string;
        error?: { message?: string } | string;
      };
      if (!res.ok) {
        const msg =
          typeof data.error === "string"
            ? data.error
            : data.error?.message || `授权失败 (${res.status})`;
        setError(msg);
        setSubmitting(false);
        return;
      }
      const nextUrl = data.redirect_to || data.redirect_url;
      if (nextUrl) {
        window.location.href = nextUrl;
        return;
      }
      if (redirectUri && data.code) {
        const u = new URL(redirectUri);
        u.searchParams.set("code", data.code);
        if (state) u.searchParams.set("state", state);
        window.location.href = u.toString();
        return;
      }
      setError("授权已通过，但未返回回调地址。");
    } catch {
      setError("网络请求失败，请重试。");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div
      className="is-shell"
      style={{
        display: "flex",
        flexDirection: "column",
        minHeight: "100svh",
        background:
          "radial-gradient(880px 440px at 14% -4%, rgba(17,104,220,.085), transparent 62%), var(--paper)",
      }}
    >
      <header className="is-header is-wrap">
        <Wordmark />
      </header>
      <main
        style={{
          flex: 1,
          display: "grid",
          placeItems: "center",
          padding: "24px 20px 64px",
        }}
      >
        <section
          style={{
            width: "min(460px, 100%)",
            padding: "32px 28px",
            borderRadius: 26,
            border: "1px solid var(--rule)",
            background: "var(--paper)",
            boxShadow: "var(--panel-shadow)",
          }}
        >
          {checking ? (
            <div style={{ display: "grid", gap: 10, padding: "12px 0" }}>
              <span style={{ fontSize: 12.5, fontWeight: 600, color: "var(--sea)", letterSpacing: "0.05em" }}>
                OAUTH 2.1 · MCP
              </span>
              <h1 style={{ fontSize: 22, margin: 0, color: "var(--tone)" }}>正在验证登录状态…</h1>
              <p style={{ margin: 0, fontSize: 14, color: "var(--faint)" }}>
                如未登录，将自动前往星屿登录页并在登录后返回授权。
              </p>
            </div>
          ) : (
            <>
              <span style={{ display: "inline-block", fontSize: 12, fontWeight: 650, color: "var(--sea)", letterSpacing: "0.05em", marginBottom: 8 }}>
                OAUTH 2.1 · MCP AUTHORIZATION
              </span>
              <h1 style={{ fontSize: 23, lineHeight: 1.3, margin: "0 0 8px", color: "var(--tone)" }}>
                允许客户端访问你的知识库？
              </h1>
              <p style={{ margin: "0 0 20px", fontSize: 14, lineHeight: 1.6, color: "var(--body)" }}>
                当前已登录账号：<strong style={{ color: "var(--tone)" }}>{userEmail}</strong>
              </p>

              <div
                style={{
                  padding: 14,
                  borderRadius: 14,
                  background: "var(--wash)",
                  border: "1px solid var(--rule)",
                  fontSize: 12.5,
                  display: "grid",
                  gap: 8,
                  marginBottom: 22,
                  color: "var(--body)",
                }}
              >
                <div>
                  <span style={{ color: "var(--faint)" }}>客户端 ID：</span>
                  <code style={{ wordBreak: "break-all" }}>{clientId || "(未指定)"}</code>
                </div>
                <div>
                  <span style={{ color: "var(--faint)" }}>申请权限：</span>
                  <code>{scope}</code>
                </div>
                {redirectUri && (
                  <div>
                    <span style={{ color: "var(--faint)" }}>回调地址：</span>
                    <code style={{ wordBreak: "break-all" }}>{redirectUri}</code>
                  </div>
                )}
              </div>

              {error && (
                <p
                  role="alert"
                  style={{
                    margin: "0 0 14px",
                    padding: "10px 12px",
                    borderRadius: 12,
                    fontSize: 13,
                    color: "#c62828",
                    background: "rgba(213, 50, 50, 0.08)",
                    border: "1px solid rgba(213, 50, 50, 0.18)",
                  }}
                >
                  {error}
                </p>
              )}

              <div style={{ display: "flex", gap: 10 }}>
                <button
                  type="button"
                  disabled={submitting}
                  onClick={() => handleDecision(true)}
                  className="is-btn is-primary"
                  style={{
                    flex: 1,
                    background: "var(--tone)",
                    color: "var(--paper)",
                    borderColor: "transparent",
                  }}
                >
                  {submitting ? "授权中…" : "允许访问"}
                </button>
                <button
                  type="button"
                  disabled={submitting}
                  onClick={() => handleDecision(false)}
                  className="is-btn"
                >
                  拒绝
                </button>
              </div>
            </>
          )}
        </section>
      </main>
    </div>
  );
}

export default function OAuthAuthorizePage() {
  return (
    <Suspense
      fallback={
        <div className="is-shell" style={{ minHeight: "100svh", display: "grid", placeItems: "center" }}>
          <p style={{ color: "var(--faint)", fontSize: 14 }}>加载授权页…</p>
        </div>
      }
    >
      <AuthorizeContent />
    </Suspense>
  );
}

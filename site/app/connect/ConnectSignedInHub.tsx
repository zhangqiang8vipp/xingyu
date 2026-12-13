"use client";

import dynamic from "next/dynamic";
import { useEffect, useState } from "react";
import PersonalTokensPanel from "@/features/admin/PersonalTokensPanel";
import ConnectionsPanel from "@/app/workspace/ConnectionsPanel";
import type { AdminMcpConnection } from "@/features/admin/admin-types";
import type { BetaActivationSignal } from "@/domain/admin/activation";

const AdminIntegrationsPanel = dynamic(
  () => import("@/features/admin/AdminIntegrationsPanel"),
  { ssr: false, loading: () => <div style={{ padding: "24px 0", color: "var(--muted)", fontSize: 13 }}>正在加载站点 AI 连接与模型配置…</div> },
);

export default function ConnectSignedInHub({
  hasIdentity,
  isAdmin,
  displayName,
  endpoint,
}: {
  hasIdentity: boolean;
  isAdmin: boolean;
  displayName: string;
  endpoint: string;
}) {
  const [copied, setCopied] = useState(false);
  const [adminData, setAdminData] = useState<{
    connections: AdminMcpConnection[];
    activation: BetaActivationSignal;
  } | null>(null);
  const [adminError, setAdminError] = useState("");

  useEffect(() => {
    if (!isAdmin) return;
    let active = true;
    const controller = new AbortController();
    void fetch("/api/integrations", {
      credentials: "same-origin",
      cache: "no-store",
      signal: controller.signal,
    })
      .then(async (res) => {
        if (!res.ok) throw new Error("无法加载 AI 连接状态");
        return res.json() as Promise<{
          connections?: AdminMcpConnection[];
          activation?: BetaActivationSignal;
        }>;
      })
      .then((data) => {
        if (!active) return;
        setAdminData({
          connections: data.connections ?? [],
          activation: data.activation ?? {
            stage: "needs-knowledge",
            activated: false,
            knowledgeCount: 0,
            connected: false,
            connectionNames: [],
            privateWrite: null,
          },
        });
      })
      .catch((err) => {
        if (active && !(err instanceof DOMException && err.name === "AbortError")) {
          setAdminError(err instanceof Error ? err.message : "加载 AI 连接失败");
        }
      });
    return () => {
      active = false;
      controller.abort();
    };
  }, [isAdmin]);

  async function copyEndpoint() {
    try {
      await navigator.clipboard.writeText(endpoint);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1800);
    } catch {
      // Clipboard may be unavailable in restricted contexts.
    }
  }

  return (
    <section id="my-connections" className="xy-market-section xy-connect-signed-in">
      <link rel="stylesheet" href="/account-admin.css" />
      <div className="xy-market-section-head">
        <div>
          <p>MY CONNECTIONS / {displayName.toUpperCase()}</p>
          <h2>{isAdmin ? "AI 连接、OAuth 授权与模型配置" : "我的 AI 连接与访问令牌"}</h2>
        </div>
        <div className="xy-connect-signed-actions">
          <button type="button" className="xy-connect-copy-btn" onClick={() => void copyEndpoint()}>
            {copied ? "已复制 MCP 地址 ✓" : "复制 MCP 地址"}
          </button>
        </div>
      </div>

      {isAdmin ? (
        adminError ? (
          <p role="alert" style={{ color: "#e5484d", fontSize: 13 }}>{adminError}</p>
        ) : adminData ? (
          <div className="xy-connect-panels">
            <AdminIntegrationsPanel
              initial={adminData.connections}
              initialActivation={adminData.activation}
            />
          </div>
        ) : (
          <div style={{ padding: "24px 0", color: "var(--muted)", fontSize: 13 }}>
            正在加载 AI 连接与授权状态…
          </div>
        )
      ) : hasIdentity ? (
        <div className="xy-connect-panels">
          <PersonalTokensPanel />
          <ConnectionsPanel />
        </div>
      ) : null}
    </section>
  );
}

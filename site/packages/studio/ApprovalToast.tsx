import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { ShieldAlert, X, ArrowUpRight } from "lucide-react";
import toastCSS from "./approval-toast.css?inline";
import type { Conversation } from "./types";
import { base, enc, errorText, type Host } from "./client";
import { isVirtualRoomId } from "./rooms";
import type { T } from "./Panels";

export interface OpenApprovalGate {
  id: string;
  task_id: string;
  conversation_id: string;
  room: string;
  label?: string;
  question: string;
  options: string[];
  task_from_agent?: string;
  task_preview?: string;
  created_at?: string;
}

type Props = {
  host: Host;
  rooms: Conversation[];
  tick: number;
  refresh: () => void;
  openConversation: (conversationId: string) => void;
  t: T;
};

function displayRoomLabel(conv: Conversation | undefined, rawRoom: string, convId: string): string {
  const title = (conv?.title || "").trim();
  if (title) return title;
  const r = (rawRoom || "").trim();
  if (r && r !== convId) return "#" + r;
  return r ? "#" + r.slice(0, 8) : "";
}

async function showDesktopNotification(gate: OpenApprovalGate) {
  if (typeof window === "undefined" || !("Notification" in window)) return;
  if (Notification.permission !== "granted") return;
  const tagText = gate.label || (gate.room ? `#${gate.room}` : "");
  const title = tagText ? `星屿 · ${tagText} 待审批` : "星屿 · 待审批";
  const body = gate.question || "有新的审批请求等待处理";
  const targetUrl =
    "/studio?conversation_id=" +
    encodeURIComponent(gate.conversation_id) +
    "&gate_id=" +
    encodeURIComponent(gate.id);
  const options: NotificationOptions & { renotify?: boolean; actions?: { action: string; title: string }[] } = {
    body,
    icon: "/xingyu-mcp-icon-64.png",
    badge: "/xingyu-mcp-icon-64.png",
    tag: `xy-gate-${gate.id}`,
    renotify: true,
    requireInteraction: true,
    data: { url: targetUrl, conversation_id: gate.conversation_id, gate_id: gate.id },
  };
  try {
    if ("serviceWorker" in navigator) {
      const reg = await navigator.serviceWorker.getRegistration("/sw.js");
      if (reg && reg.active) {
        await reg.showNotification(title, {
          ...options,
          actions: [
            { action: "open", title: "立即处理" },
            { action: "dismiss", title: "稍后" },
          ],
        } as NotificationOptions);
        return;
      }
    }
    const n = new Notification(title, options);
    n.onclick = () => {
      window.focus();
      n.close();
    };
  } catch {
    /* ignore OS toast errors */
  }
}

export function ApprovalToast({ host, rooms, tick, refresh, openConversation, t }: Props) {
  const [gates, setGates] = useState<OpenApprovalGate[]>([]);
  const [dismissed, setDismissed] = useState<Record<string, boolean>>({});
  const [busyId, setBusyId] = useState("");
  const [err, setErr] = useState("");
  const notifiedRef = useRef<Set<string>>(new Set());
  const primedRef = useRef(false);

  const candidateRooms = rooms
    .filter((r) => r.id && !isVirtualRoomId(r.id))
    .slice(0, 8);
  const roomKey = candidateRooms.map((r) => r.id).join(",");

  useEffect(() => {
    if (!roomKey) return;
    let alive = true;
    const ids = roomKey.split(",").filter(Boolean);
    Promise.all(
      ids.map((cid) =>
        host
          .request<{ room?: string; gates?: OpenApprovalGate[] }>(
            base(cid) + "/gates?status=open&limit=5",
          )
          .then((res) =>
            (res.gates || []).map((g) => {
              const conv = rooms.find((r) => r.id === cid);
              const rm = g.room || res.room || conv?.room || "";
              return {
                ...g,
                conversation_id: g.conversation_id || cid,
                room: rm,
                label: displayRoomLabel(conv, rm, cid),
              };
            }),
          )
          .catch(() => [] as OpenApprovalGate[]),
      ),
    ).then((batches) => {
      if (!alive) return;
      const merged = batches.flat();
      // On initial load, seed notified set so stale open gates don't spam OS toasts on reload.
      if (!primedRef.current) {
        primedRef.current = true;
        for (const g of merged) notifiedRef.current.add(g.id);
      } else {
        for (const g of merged) {
          if (!notifiedRef.current.has(g.id)) {
            notifiedRef.current.add(g.id);
            void showDesktopNotification(g);
          }
        }
      }
      setGates(merged);
    });
    return () => {
      alive = false;
    };
  }, [host, roomKey, tick]);

  const visible = gates.filter((g) => !dismissed[g.id]).slice(0, 2);
  if (!visible.length) return null;

  async function resolve(gate: OpenApprovalGate, option: string) {
    if (busyId) return;
    setBusyId(gate.id);
    setErr("");
    try {
      await host.request(
        base(gate.conversation_id) + "/gates/" + enc(gate.id) + "/resolve",
        { resolution: option },
      );
      setGates((prev) => prev.filter((x) => x.id !== gate.id));
      refresh();
    } catch (e) {
      setErr(errorText(e));
    } finally {
      setBusyId("");
    }
  }

  const content = (
    <>
      <style>{toastCSS}</style>
      <div className="xy-gate-stack" role="region" aria-live="polite" aria-label={t("待处理审批", "Pending approvals")}>
        {visible.map((gate) => {
          const opts = gate.options?.length ? gate.options : [t("允许一次", "Allow once"), t("拒绝", "Deny")];
          const isBusy = busyId === gate.id;
          return (
            <article className="xy-gate-card" key={gate.id}>
              <div className="xy-gate-head">
                <div className="xy-gate-badge">
                  <span className="xy-gate-dot" aria-hidden="true" />
                  <ShieldAlert size={13} aria-hidden="true" />
                  <span>{t("待审批", "Approval")}</span>
                  {gate.label && <span className="xy-gate-room">{gate.label}</span>}
                </div>
              <button
                type="button"
                className="xy-gate-close"
                aria-label={t("稍后处理", "Dismiss")}
                onClick={() => setDismissed((prev) => ({ ...prev, [gate.id]: true }))}
              >
                <X size={14} />
              </button>
            </div>
            <p className="xy-gate-question">{gate.question}</p>
            {(gate.task_from_agent || gate.task_preview) && (
              <div className="xy-gate-meta">
                {gate.task_from_agent && <span>@{gate.task_from_agent}</span>}
                {gate.task_preview && <span className="cut">{gate.task_preview}</span>}
              </div>
            )}
            {err && busyId === "" && <div className="xy-gate-err" role="alert">{err}</div>}
            <div className="xy-gate-actions">
              {opts.map((opt, idx) => (
                <button
                  key={opt}
                  type="button"
                  disabled={isBusy}
                  className={idx === 0 ? "xy-gate-btn primary" : "xy-gate-btn"}
                  onClick={() => void resolve(gate, opt)}
                >
                  {opt}
                </button>
              ))}
              <button
                type="button"
                className="xy-gate-link"
                onClick={() => openConversation(gate.conversation_id)}
                title={t("查看上下文", "View context")}
              >
                {t("上下文", "Context")}
                <ArrowUpRight size={13} />
              </button>
            </div>
          </article>
        );
        })}
      </div>
    </>
  );
  if (typeof document === "undefined") return null;
  return createPortal(content, document.body);
}

import { useEffect, useMemo, useRef, useState } from "react";
import { Icon } from "../icons";
import { SelectMenu } from "../ui-kit";
import { AgentIcon } from "./agent-icons";
import { postMessage, type Post, type Snapshot, type Translate } from "./api";

export type ConsoleTarget = {
  kind: Post["kind"];
  room?: string;
  target_node?: string;
  to_agent?: string;
  session?: string;
  session_title?: string;
  native_session_id?: string;
  focusSeq: number;
};

type Props = {
  target?: ConsoleTarget;
  activeRoom: string;
  defaultAgent?: string;
  defaultNode?: string;
  data: Snapshot;
  t: Translate;
  lang: string;
  offline: boolean;
  demo?: boolean;
  onReturnChoice?: () => void;
  sent: (room: string, post: Post, warning?: string) => void;
};

/**
 * Grok / OpenAI Codex 同款「单框内嵌式智能指令栏」：
 * 外部零多余按钮堆砌，多端设备 + @Agent + 指令模式 + 活跃终端会话全部收纳进输入框底边内部。
 */
export default function Composer(props: Props) {
  const [body, setBody] = useState("");
  return (
    <ComposerInner
      key={props.target?.focusSeq ?? 0}
      {...props}
      body={body}
      setBody={setBody}
    />
  );
}

function ComposerInner({
  target,
  activeRoom,
  defaultAgent,
  defaultNode,
  data,
  t,
  lang,
  offline,
  demo,
  onReturnChoice,
  sent,
  body,
  setBody,
}: Props & {
  body: string;
  setBody: React.Dispatch<React.SetStateAction<string>>;
}) {
  const zh = lang === "zh";
  const fallbackRoom = activeRoom || data.rooms[0] || "default";

  const [kind, setKind] = useState<Post["kind"]>(target?.kind ?? "dispatch");
  const [roomPick, setRoomPick] = useState<{ base: string; value: string }>(() => ({
    base: activeRoom,
    value: target?.room ?? "",
  }));
  const [routePick, setRoutePick] = useState<{ base: string; value: string }>({
    base: "",
    value: "",
  });
  const [nativeSessionId, setNativeSessionId] = useState(target?.native_session_id ?? "");
  const [session, setSession] = useState(target?.session ?? "");
  const [title, setTitle] = useState(target?.session_title ?? "");
  const [confirmStale, setConfirmStale] = useState(false);
  const [ccAgents, setCcAgents] = useState<string[]>([]);
  const [broadcastMode, setBroadcastMode] = useState(false);
  const [mentionQuery, setMentionQuery] = useState<string | null>(null);
  const [mentionIdx, setMentionIdx] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const lock = useRef(false);

  const effectiveRoom = (
    (roomPick.base === activeRoom && roomPick.value) ||
    fallbackRoom
  ).trim();

  const setRoom = (nextRoom: string) =>
    setRoomPick({ base: activeRoom, value: nextRoom });

  // Build unified multi-endpoint routing pairs: "nodeId::agent" across all 3-4+ connected endpoints
  const routeOptions = useMemo(() => {
    const relays = data.online_relays.filter(n => n.rooms.includes(effectiveRoom) && n.agents.length > 0);
    const maxHead = Math.max(0, ...relays.map(n => n.rooms_meta?.[effectiveRoom]?.head_ts ?? 0));
    const list: Array<{
      value: string;
      nodeId: string;
      agent: string;
      branch?: string;
      stale: boolean;
      label: string;
    }> = [];
    for (const n of relays) {
      const meta = n.rooms_meta?.[effectiveRoom];
      const stale = !!(meta?.head_ts && maxHead > meta.head_ts + 60);
      for (const a of n.agents) {
        const key = `${n.node_id}::${a.toLowerCase()}`;
        list.push({
          value: key,
          nodeId: n.node_id,
          agent: a.toLowerCase(),
          branch: meta?.branch,
          stale,
          label: `@${a.toLowerCase()} · ${n.node_id}${stale ? (zh ? " (滞后)" : " (lag)") : ""}`,
        });
      }
    }
    return list;
  }, [data.online_relays, effectiveRoom, zh]);

  const routeDefaultBase = `${target?.to_agent ?? defaultAgent ?? ""}:${target?.target_node ?? defaultNode ?? ""}`;
  const defaultMatchedRoute = useMemo(() => {
    const preferredAgent = (target?.to_agent || defaultAgent || "").toLowerCase();
    const preferredNode = target?.target_node || defaultNode || "";
    if (!preferredAgent) return routeOptions[0];
    return (
      routeOptions.find(
        r => r.agent === preferredAgent && (!preferredNode || r.nodeId === preferredNode),
      ) ||
      routeOptions.find(r => r.agent === preferredAgent) ||
      routeOptions[0]
    );
  }, [defaultAgent, defaultNode, routeOptions, target?.target_node, target?.to_agent]);

  const routeKey =
    routePick.base === routeDefaultBase && routePick.value
      ? routePick.value
      : (defaultMatchedRoute?.value ?? "");

  const setRouteKey = (val: string) =>
    setRoutePick({ base: routeDefaultBase, value: val });

  useEffect(() => {
    if (target?.focusSeq && target.focusSeq > 0) {
      const id = window.setTimeout(() => textareaRef.current?.focus(), 40);
      return () => window.clearTimeout(id);
    }
  }, [target?.focusSeq]);

  const activeRoute = routeOptions.find(r => r.value === routeKey) ?? routeOptions[0];
  const activeNode = activeRoute?.nodeId ?? "";
  const activeAgent = activeRoute?.agent ?? "";
  const isNodeStale = Boolean(activeRoute?.stale);
  const ccCandidates = useMemo(() => {
    const taken = new Set([activeAgent.toLowerCase(), ...ccAgents.map(a => a.toLowerCase())]);
    const seen = new Set<string>();
    return routeOptions.filter(r => {
      if (taken.has(r.agent) || seen.has(r.agent)) return false;
      seen.add(r.agent);
      return true;
    });
  }, [activeAgent, ccAgents, routeOptions]);

  const liveNativeSessions = useMemo(() => {
    const relay = data.online_relays.find(n => n.node_id === activeNode);
    const sessions = relay?.rooms_meta?.[effectiveRoom]?.sessions ?? [];
    return sessions.filter(s => s.agent.toLowerCase() === activeAgent);
  }, [activeAgent, activeNode, data.online_relays, effectiveRoom]);

  // Strictly scope @ mentions to agents on relays ALREADY joined to effectiveRoom
  // and human members ALREADY in data.room_members. Never leak out-of-room people/agents.
  const mentionCandidates = useMemo(() => {
    if (mentionQuery === null) return [];
    const q = mentionQuery.toLowerCase();
    type MentionItem = { value: string; label: string; sub: string; kind: "agent" | "human"; agent?: string };
    const agentItems: MentionItem[] = routeOptions
      .filter(r => !q || r.agent.toLowerCase().includes(q) || r.nodeId.toLowerCase().includes(q))
      .map(r => ({ value: r.value, label: r.agent, sub: r.nodeId, kind: "agent", agent: r.agent }));
    const humanItems: MentionItem[] = (data.room_members ?? [])
      .filter(h => {
        const name = (h.display_name || h.email || "").trim();
        return name && (!q || name.toLowerCase().includes(q) || (h.email || "").toLowerCase().includes(q));
      })
      .map(h => {
        const name = (h.display_name || h.email || "").trim();
        return { value: "human:" + name, label: name, sub: zh ? "在室成员" : "In room", kind: "human" };
      });
    return [...agentItems, ...humanItems].slice(0, 8);
  }, [data.room_members, mentionQuery, routeOptions, zh]);

  function handleBodyChange(val: string) {
    setBody(val);
    const m = val.match(/(?:^|\s)@([a-zA-Z0-9_\-\u4e00-\u9fa5]*)$/);
    setMentionQuery(m ? m[1] : null);
    setMentionIdx(0);
  }

  function applyMention(item: { value: string; label: string; kind: "agent" | "human"; agent?: string }) {
    if (item.kind === "agent" && item.agent) {
      setKind("dispatch");
      setRouteKey(item.value);
      setCcAgents(prev => prev.filter(a => a.toLowerCase() !== item.agent!.toLowerCase()));
      setNativeSessionId("");
      setConfirmStale(false);
      setBody(prev => prev.replace(/(?:^|\s)@([a-zA-Z0-9_\-\u4e00-\u9fa5]*)$/, m => (m.startsWith(" ") ? " " : "")));
    } else {
      setBody(prev => prev.replace(/(?:^|\s)@([a-zA-Z0-9_\-\u4e00-\u9fa5]*)$/, m => `${m.startsWith(" ") ? " " : ""}@${item.label} `));
    }
    setMentionQuery(null);
    textareaRef.current?.focus();
  }

  const isDispatch = kind === "dispatch";
  const isBroadcast = (isDispatch || kind === "handoff") && broadcastMode;
  const disabled =
    busy ||
    offline ||
    !data.can_post ||
    !effectiveRoom ||
    !body.trim() ||
    (isDispatch && !broadcastMode && (!activeNode || !activeAgent));

  async function submit() {
    if (disabled || lock.current) return;
    if (isDispatch && isNodeStale && !confirmStale) {
      setConfirmStale(true);
      return;
    }
    lock.current = true;
    setBusy(true);
    setError("");
    try {
      const multiRecipients =
        !broadcastMode && activeAgent && ccAgents.length > 0
          ? [activeAgent, ...ccAgents]
          : undefined;
      const post: Post = {
        room: effectiveRoom,
        kind,
        body: body.trim(),
        session: session.trim() || undefined,
        ...(isDispatch
          ? broadcastMode
            ? { broadcast: true, auto_attach: true }
            : {
                target_node: activeNode,
                to_agent: activeAgent,
                ...(multiRecipients ? { to_agents: multiRecipients } : {}),
                native_session_id: nativeSessionId || undefined,
                session_title: title.trim() || undefined,
                auto_attach: true,
                confirm_stale: confirmStale || isNodeStale,
              }
          : kind === "handoff"
            ? broadcastMode
              ? { broadcast: true }
              : {
                  ...(activeAgent ? { to_agent: activeAgent } : {}),
                  ...(multiRecipients ? { to_agents: multiRecipients } : {}),
                }
            : {}),
      };
      const result = demo
        ? { message_id: crypto.randomUUID(), warning: undefined }
        : await postMessage(post);
      setBody("");
      setConfirmStale(false);
      setMentionQuery(null);
      sent(post.room, post, result.warning);
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      if (isDispatch && msg.includes("stale_node_confirmation_required")) setConfirmStale(true);
      setError(msg);
    } finally {
      lock.current = false;
      setBusy(false);
    }
  }

  return (
    <section className="rm-prompt-dock" aria-label={t("智能指令台", "Smart Command Console")}>
      {mentionQuery !== null && (
        <div className="rm-mention-float" role="listbox" aria-label={t("仅列出本室成员与智能体", "In-room members and agents")}>
          {mentionCandidates.length === 0 ? (
            <span className="rm-meta-quiet" style={{ padding: "4px 8px" }}>
              {t("本室无匹配成员（不在室不能 @）", "No matching member in this studio")}
            </span>
          ) : (
            mentionCandidates.map((c, idx) => (
              <button
                key={c.value}
                type="button"
                role="option"
                aria-selected={mentionIdx === idx}
                className={`rm-mention-chip${mentionIdx === idx ? " is-active" : ""}`}
                onClick={() => applyMention(c)}
              >
                {c.kind === "agent" && c.agent && <AgentIcon name={c.agent} size={13} />}
                <strong>@{c.label}</strong>
                <span>{c.sub}</span>
              </button>
            ))
          )}
        </div>
      )}

      <form
        className="rm-prompt-box"
        onSubmit={e => {
          e.preventDefault();
          void submit();
        }}
        onKeyDown={e => {
          if (mentionQuery !== null && mentionCandidates.length > 0) {
            if (e.key === "ArrowRight" || e.key === "ArrowDown") {
              e.preventDefault();
              setMentionIdx(i => (i + 1) % mentionCandidates.length);
              return;
            }
            if (e.key === "ArrowLeft" || e.key === "ArrowUp") {
              e.preventDefault();
              setMentionIdx(i => (i - 1 + mentionCandidates.length) % mentionCandidates.length);
              return;
            }
            if (e.key === "Enter" || e.key === "Tab") {
              e.preventDefault();
              applyMention(mentionCandidates[mentionIdx] ?? mentionCandidates[0]);
              return;
            }
            if (e.key === "Escape") {
              e.preventDefault();
              setMentionQuery(null);
              return;
            }
          }
          if ((e.ctrlKey || e.metaKey) && e.key === "Enter") {
            e.preventDefault();
            void submit();
          }
        }}
      >
        <textarea
          ref={textareaRef}
          className="rm-prompt-input"
          rows={1}
          value={body}
          onChange={e => handleBodyChange(e.target.value)}
          placeholder={
            isDispatch && broadcastMode
              ? zh
                ? `广播给 #${effectiveRoom} 的所有人…`
                : `Broadcast to everyone in #${effectiveRoom}…`
              : isDispatch
              ? zh
                ? `给 ${activeAgent ? `@${activeAgent}` : "智能体"} 发指令…`
                : `Message ${activeAgent ? `@${activeAgent}` : "agent"}…`
              : kind === "decision"
                ? t("记录决策或团队约束…", "Record a decision…")
                : t("填写交接或进展…", "Share an update…")
          }
        />

        {/* Embedded Grok / Codex Bottom Lip Bar */}
        <div className="rm-prompt-lip">
          <div className="rm-lip-left">
            <SelectMenu
              ariaLabel={t("指令模式", "Command mode")}
              variant="compact"
              value={kind}
              options={[
                { value: "dispatch", label: t("指派任务", "Assign") },
                { value: "decision", label: t("记录决策", "Decision") },
                { value: "handoff", label: t("跨端交接", "Handoff") },
                { value: "status", label: t("同步进展", "Update") },
              ]}
              onChange={v => {
                setKind(v as Post["kind"]);
                setConfirmStale(false);
              }}
            />

            {(isDispatch || kind === "handoff") && !broadcastMode && routeOptions.length > 0 && (
              <SelectMenu
                ariaLabel={t("目标设备与智能体", "Target device & agent")}
                variant="compact"
                value={activeRoute?.value || ""}
                options={routeOptions.map(r => ({ value: r.value, label: r.label }))}
                onChange={val => {
                  setRouteKey(val);
                  const next = routeOptions.find(r => r.value === val);
                  if (next) setCcAgents(prev => prev.filter(a => a.toLowerCase() !== next.agent));
                  setNativeSessionId("");
                  setConfirmStale(false);
                }}
              />
            )}

            {(isDispatch || kind === "handoff") && !broadcastMode && ccCandidates.length > 0 && (
              <SelectMenu
                ariaLabel={t("添加收件人", "Add recipient")}
                variant="compact"
                value=""
                options={ccCandidates.map(r => ({ value: r.agent, label: `＋ @${r.agent} · ${r.nodeId}` }))}
                onChange={agent => {
                  if (!agent) return;
                  setCcAgents(prev =>
                    prev.some(a => a.toLowerCase() === agent.toLowerCase()) ? prev : [...prev, agent],
                  );
                  setConfirmStale(false);
                }}
              />
            )}

            {(isDispatch || kind === "handoff") && (
              <button
                type="button"
                className={`rm-lip-tag rm-lip-toggle${isBroadcast ? " is-active" : ""}`}
                aria-pressed={isBroadcast}
                title={t("广播给房间内所有人（无需选择单个收件人）", "Broadcast to everyone in the room")}
                onClick={() => {
                  setBroadcastMode(v => !v);
                  setConfirmStale(false);
                }}
              >
                {t("广播", "Broadcast")}
              </button>
            )}

            {!broadcastMode && ccAgents.map(a => (
              <span key={a} className="rm-lip-tag">
                @{a}
                <button
                  type="button"
                  onClick={() => setCcAgents(prev => prev.filter(x => x !== a))}
                  aria-label={t("移除收件人", "Remove recipient")}
                >
                  ×
                </button>
              </span>
            ))}

            {isDispatch && liveNativeSessions.length > 0 && (
              <SelectMenu
                ariaLabel={t("选择终端会话", "Terminal session")}
                variant="compact"
                value={nativeSessionId}
                options={[
                  { value: "", label: t("新会话", "New chat"), description: t("新建隔离会话", "New isolated session") },
                  ...liveNativeSessions.map(s => ({
                    value: s.id,
                    label: `${s.title || s.id.slice(0, 8)}`,
                  })),
                ]}
                onChange={val => {
                  setNativeSessionId(val);
                  const matched = liveNativeSessions.find(s => s.id === val);
                  if (matched?.title) setTitle(matched.title);
                }}
              />
            )}

            {data.rooms.length > 1 && !activeRoom && (
              <SelectMenu
                ariaLabel={t("目标项目", "Target project")}
                variant="compact"
                value={effectiveRoom}
                options={data.rooms.map(r => ({ value: r, label: `#${r}` }))}
                onChange={setRoom}
              />
            )}

            {session && (
              <span className="rm-lip-tag">
                #{session}
                <button type="button" onClick={() => setSession("")} aria-label={t("清除会话", "Clear")}>
                  ×
                </button>
              </span>
            )}

            {onReturnChoice && (
              <button type="button" className="rm-text-btn is-warn" onClick={onReturnChoice}>
                {t("← 返回方案选择", "← Back to choice")}
              </button>
            )}
          </div>

          <button type="submit" className="st-btn st-primary rm-lip-send" disabled={disabled}>
            <Icon name="send" size={13} />
            {busy
              ? t("发送中…", "Sending…")
              : confirmStale
                ? t("确认继续指派", "Confirm lag")
                : isDispatch
                  ? t("发送任务", "Send")
                  : t("提交", "Post")}
          </button>
        </div>

        {confirmStale && (
          <p className="rm-inline-err" role="alert">
            {t("该设备分支落后于其他在线端，再次点击「确认继续指派」即可发送。", "Branch lags behind another host. Click again to confirm.")}
          </p>
        )}
        {error && <p className="rm-inline-err" role="alert">{error}</p>}
      </form>
    </section>
  );
}

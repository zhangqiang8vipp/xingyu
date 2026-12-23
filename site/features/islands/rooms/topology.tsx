import { useMemo, useState } from "react";
import { Icon } from "../icons";
import type { Relay, RelayAgentState, Snapshot, Translate } from "./api";
import { AgentIcon, brandOf } from "./agent-icons";
import type { AgentProfile, AgentRunState } from "./protocol";

type StageMode = "desk" | "timeline" | "lanes" | "decisions";

type Props = {
  data: Snapshot;
  fleet: AgentProfile[];
  room: string;
  selectedAgent: string;
  selectedNode: string;
  stage: StageMode;
  collapsed: boolean;
  maxHeadByRoom: Record<string, number>;
  t: Translate;
  onSelectAgent: (agent: string, nodeId?: string) => void;
  onSelectSession?: (agent: string, sessionId: string, nodeId?: string) => void;
  selectedSession?: string;
  onSelectStage: (next: StageMode) => void;
  onToggleCollapse: () => void;
};

export default function Topology({
  data,
  fleet,
  room,
  selectedAgent,
  selectedNode,
  selectedSession,
  stage,
  collapsed,
  maxHeadByRoom,
  t,
  onSelectAgent,
  onSelectSession,
  onSelectStage,
  onToggleCollapse,
}: Props) {
  const [groupMode, setGroupMode] = useState<"device" | "agent">("device");
  const [expandedAgentSessions, setExpandedAgentSessions] = useState<Record<string, boolean>>({});

  const relays = useMemo(
    () => data.online_relays.filter(n => !room || n.rooms.includes(room)),
    [data.online_relays, room],
  );

  const profileByName = useMemo(() => {
    const map = new Map<string, AgentProfile>();
    for (const p of fleet) map.set(p.agent, p);
    return map;
  }, [fleet]);

  // Aggregate per-agent sessions & titles from relay metadata and room messages
  const sessionsByAgent = useMemo(() => {
    const map = new Map<string, Array<{ id: string; title: string; nodeId?: string }>>();
    const add = (agRaw: string, idRaw: string, titleRaw: string, nodeId?: string) => {
      const ag = agRaw.toLowerCase();
      const id = (idRaw || "").trim();
      const title = (titleRaw || id || "default").trim();
      if (!ag || !id) return;
      if (!map.has(ag)) map.set(ag, []);
      const list = map.get(ag)!;
      if (!list.some(s => s.id === id)) list.push({ id, title, nodeId });
    };
    for (const n of relays) {
      for (const [rName, meta] of Object.entries(n.rooms_meta ?? {})) {
        if (room && rName !== room) continue;
        for (const s of meta.sessions ?? []) {
          add(s.agent, s.id, s.title || s.id, n.node_id);
        }
      }
    }
    for (const m of data.messages) {
      if (m.retracted || m.rewind_event || !m.session) continue;
      if (room && m.room !== room) continue;
      const from = (m.from_agent || "").toLowerCase();
      if (from && from !== "human" && from !== "orchestrator") {
        add(from, m.session, m.session_title || m.body.slice(0, 28) || m.session, m.claimed_by_node || m.target_node);
      }
    }
    return map;
  }, [data.messages, relays, room]);

  // Default: fold pure-idle endpoints (like cloud-devbox) so 4+ endpoints always fit cleanly on 1 screen
  const [foldedOverrides, setFoldedOverrides] = useState<Record<string, boolean>>({});

  function isHostFolded(nodeId: string, hostAgents: string[]): boolean {
    if (nodeId in foldedOverrides) return foldedOverrides[nodeId];
    if (relays.length <= 2) return false;
    const hasActiveWork = hostAgents.some(a => {
      const p = profileByName.get(a.toLowerCase());
      if (!p) return false;
      const isPrimaryHere = p.primaryNode === nodeId;
      return isPrimaryHere && (p.state === "awaiting_input" || p.state === "working" || p.state === "degraded" || p.stats.messages > 0);
    });
    return !hasActiveWork;
  }

  function toggleHostFold(nodeId: string, currentlyFolded: boolean) {
    setFoldedOverrides(prev => ({ ...prev, [nodeId]: !currentlyFolded }));
  }

  function dotClass(s: AgentRunState): string {
    if (s === "awaiting_input") return "rm-dot is-warn";
    if (s === "working") return "rm-dot is-work";
    if (s === "degraded") return "rm-dot is-err";
    if (s === "standby") return "rm-dot is-ok";
    return "rm-dot";
  }

  function resolveNodeAgentState(node: Relay, agent: string, p?: AgentProfile): AgentRunState {
    const rt = node.agent_states?.[agent];
    if (p && p.primaryNode === node.node_id) {
      return p.state;
    }
    if (rt?.busy) return "working";
    if (rt?.health === "degraded") return "degraded";
    return p?.isOnline === false ? "offline" : "standby";
  }

  function renderStatusBadge(p: AgentProfile, isPrimaryOnNode: boolean, runtime?: RelayAgentState) {
    if (runtime?.health === "degraded" || (isPrimaryOnNode && p.state === "degraded")) {
      return (
        <span
          className="rm-side-badge is-err"
          title={runtime?.reason || p.degradedReason || t("本地 CLI 或桥接探活失败", "Local CLI or bridge unavailable")}
        >
          {t("接入异常", "Degraded")}
        </span>
      );
    }
    if (isPrimaryOnNode && p.state === "awaiting_input") {
      return <span className="rm-side-badge is-warn">{t("待确认", "Choice")}</span>;
    }
    if ((isPrimaryOnNode && p.state === "working") || runtime?.busy) {
      return <span className="rm-side-badge is-work">{t("执行中", "Active")}</span>;
    }
    if (!p.isOnline) {
      return <span className="rm-side-muted">{t("离线", "Off")}</span>;
    }
    if (runtime?.mode === "qa_only" || p.qaOnly) {
      return (
        <span
          className="rm-side-badge is-qa"
          title={t("低 Token 保护期：仅支持问答与思路咨询", "Low-token protection: Q&A only")}
        >
          {t("仅问答", "Q&A")}
        </span>
      );
    }
    if (isPrimaryOnNode && p.recentDiff) {
      return (
        <span className="rm-side-diff">
          <b className="is-add">+{p.recentDiff.insertions}</b>
          <b className="is-del">-{p.recentDiff.deletions}</b>
        </span>
      );
    }
    return <span className="rm-side-muted">{t("待命", "Ready")}</span>;
  }

  // Folded 54px Mini Avatar Rail (VS Code / Cursor / Linear style)
  if (collapsed) {
    return (
      <section className="rm-side is-mini" aria-label={t("在线工作站", "Online Workstations")}>
        <div className="rm-mini-list">
          {fleet.map(p => {
            const active = stage === "desk" && selectedAgent === p.agent;
            return (
              <button
                key={p.agent}
                type="button"
                className={active ? "rm-mini-avatar is-active" : "rm-mini-avatar"}
                onClick={() => onSelectAgent(p.agent, p.primaryNode)}
                title={`@${p.agent} · ${p.currentHeadline}`}
              >
                <AgentIcon name={p.agent} size={17} />
                <span className={dotClass(p.state)} />
              </button>
            );
          })}
        </div>
        <div className="rm-mini-foot">
          <button
            type="button"
            className="rm-mini-avatar"
            onClick={onToggleCollapse}
            title={t("展开左侧编队栏 ([)", "Expand fleet sidebar ([)")}
            aria-label={t("展开侧栏", "Expand sidebar")}
          >
            <Icon name="arrow" size={14} />
          </button>
        </div>
      </section>
    );
  }

  return (
    <section className="rm-side" aria-label={t("在线工作站", "Online Workstations")}>
      {/* Top Compact Grouping Header */}
      <div className="rm-side-head">
        <div className="rm-group-switch" role="group" aria-label={t("编队分组方式", "Grouping mode")}>
          <button
            type="button"
            aria-pressed={groupMode === "device"}
            onClick={() => setGroupMode("device")}
          >
            {t("按端折叠", "Endpoints")} ({relays.length})
          </button>
          <button
            type="button"
            aria-pressed={groupMode === "agent"}
            onClick={() => setGroupMode("agent")}
          >
            {t("智能体", "Agents")} ({fleet.length})
          </button>
        </div>
        <span className="rm-kbd-hint" title={t("按 J / K 键上下切换智能体", "Press J / K to cycle agents")}>
          J/K
        </span>
      </div>

      {/* Scroll-free Compact Multi-Endpoint Accordion Tree */}
      <div className="rm-side-scroll">
        {groupMode === "device" ? (
          !relays.length ? (
            <div className="rm-host-empty">
              {t("暂无接入设备，终端运行 ", "No host online — run ")}
              <code>xingyu up</code>
            </div>
          ) : (
            relays.map(node => {
              const entries = Object.entries(node.rooms_meta ?? {}).filter(([k]) => !k.startsWith("_"));
              const metaRoom = (room && node.rooms_meta?.[room] ? room : entries[0]?.[0]) || node.rooms[0] || "";
              const meta = (metaRoom ? node.rooms_meta?.[metaRoom] : undefined) || entries[0]?.[1];
              const isFresh = !meta?.head_ts || meta.head_ts >= (maxHeadByRoom[metaRoom] ?? 0) - 60;
              const folded = isHostFolded(node.node_id, node.agents);

              return (
                <div className={folded ? "rm-host-group is-folded" : "rm-host-group"} key={node.node_id}>
                  <button
                    type="button"
                    className="rm-host-header"
                    aria-expanded={!folded}
                    onClick={() => toggleHostFold(node.node_id, folded)}
                  >
                    <span className="rm-chevron">{folded ? "▸" : "▾"}</span>
                    <strong className="rm-host-title">{node.node_id}</strong>
                    <span className="rm-host-git">
                      {(meta?.branch || "main").replace("feat/", "")}
                      {!isFresh ? ` · ${t("滞后", "lag")}` : ""}
                    </span>
                    <span className="rm-host-dots" aria-hidden="true">
                      {node.agents.map(a => {
                        const ag = a.toLowerCase();
                        const p = profileByName.get(ag);
                        return (
                          <i
                            key={a}
                            className={dotClass(resolveNodeAgentState(node, ag, p))}
                          />
                        );
                      })}
                    </span>
                  </button>

                  {!folded && (
                    <div className="rm-side-list">
                      {node.agents.map(rawAg => {
                        const a = rawAg.toLowerCase();
                        const p = profileByName.get(a);
                        if (!p) return null;
                        const isPrimaryHere = p.primaryNode === node.node_id;
                        const rt = node.agent_states?.[a];
                        const nodeState = resolveNodeAgentState(node, a, p);
                        const active =
                          stage === "desk" &&
                          selectedAgent === p.agent &&
                          (!selectedNode || selectedNode === node.node_id);
                        return (
                          <button
                            key={`${node.node_id}:${p.agent}`}
                            type="button"
                            className={active ? "rm-side-item is-active" : "rm-side-item"}
                            style={{ ["--agent-accent" as string]: brandOf(p.agent).color }}
                            onClick={() => onSelectAgent(p.agent, node.node_id)}
                          >
                            <div className="rm-side-row1">
                              <span className={dotClass(nodeState)} />
                              <AgentIcon name={p.agent} size={13} />
                              <strong>@{p.agent}</strong>
                              {renderStatusBadge(p, isPrimaryHere, rt)}
                            </div>
                            <div className="rm-side-row2">
                              {isPrimaryHere
                                ? p.currentHeadline
                                : rt?.health === "degraded" && rt.reason
                                  ? `${t("接入异常：", "Degraded: ")}${rt.reason}`
                                  : t(`在此设备待命（${meta?.branch || "main"}）`, `Standby on ${node.node_id}`)}
                            </div>
                          </button>
                        );
                      })}
                    </div>
                  )}
                </div>
              );
            })
          )
        ) : (
          <div className="rm-side-list">
            {fleet.map(p => {
              const active = stage === "desk" && selectedAgent === p.agent;
              const primaryRuntime = p.devices.find(d => d.nodeId === p.primaryNode)?.runtime ?? p.devices[0]?.runtime;
              const agSessions = sessionsByAgent.get(p.agent) ?? [];
              return (
                <div className="rm-side-ag-block" key={p.agent}>
                  <button
                    type="button"
                    className={active ? "rm-side-item is-active" : "rm-side-item"}
                    style={{ ["--agent-accent" as string]: brandOf(p.agent).color }}
                    onClick={() => onSelectAgent(p.agent, p.primaryNode)}
                  >
                    <div className="rm-side-row1">
                      <span className={dotClass(p.state)} />
                      <AgentIcon name={p.agent} size={14} />
                      <strong>@{p.agent}</strong>
                      {renderStatusBadge(p, true, primaryRuntime)}
                    </div>
                    <div className="rm-side-row2">
                      {p.primaryNode ? `${p.primaryNode} · ` : ""}
                      {agSessions.length ? t(`${agSessions.length} 个会话 · `, `${agSessions.length} sessions · `) : ""}
                      {p.currentHeadline}
                    </div>
                  </button>
                  {agSessions.length > 0 && (
                    <div className="rm-side-sessions">
                      {(expandedAgentSessions[p.agent] ? agSessions : agSessions.slice(0, 4)).map(s => (
                        <button
                          key={s.id}
                          type="button"
                          className={selectedSession === s.id ? "rm-side-sess-btn is-active" : "rm-side-sess-btn"}
                          title={s.title}
                          onClick={() => (onSelectSession ? onSelectSession(p.agent, s.id, s.nodeId) : onSelectAgent(p.agent, s.nodeId))}
                        >
                          <span>{s.title}</span>
                        </button>
                      ))}
                      {agSessions.length > 4 && (
                        <button
                          type="button"
                          className="rm-side-sess-more"
                          onClick={() => setExpandedAgentSessions(prev => ({ ...prev, [p.agent]: !prev[p.agent] }))}
                        >
                          {expandedAgentSessions[p.agent]
                            ? t("收起会话", "Show less")
                            : t(`+${agSessions.length - 4} 更多会话`, `+${agSessions.length - 4} more`)}
                        </button>
                      )}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Bottom Compact View Switcher (keeps top of center desk completely clean) */}
      <div className="rm-side-views" role="group" aria-label={t("协作视图", "Collaboration views")}>
        <button
          type="button"
          className={stage === "desk" ? "rm-view-btn is-active" : "rm-view-btn"}
          aria-pressed={stage === "desk"}
          onClick={() => onSelectStage("desk")}
        >
          <span>{t("当前对话", "Conversation")}</span>
        </button>
        <button
          type="button"
          className={stage === "timeline" ? "rm-view-btn is-active" : "rm-view-btn"}
          aria-pressed={stage === "timeline"}
          onClick={() => onSelectStage("timeline")}
        >
          <span>{t("全员对话", "All Turns")}</span>
          <small>{data.messages.length}</small>
        </button>
        <button
          type="button"
          className={stage === "lanes" ? "rm-view-btn is-active" : "rm-view-btn"}
          aria-pressed={stage === "lanes"}
          onClick={() => onSelectStage("lanes")}
        >
          <span>{t("调度看板", "Dispatch")}</span>
        </button>
        <button
          type="button"
          className={stage === "decisions" ? "rm-view-btn is-active" : "rm-view-btn"}
          aria-pressed={stage === "decisions"}
          onClick={() => onSelectStage("decisions")}
        >
          <span>{t("关键决策", "Decisions")}</span>
          <small>{data.pending_decisions.length + data.recent_decisions.length}</small>
        </button>
      </div>
    </section>
  );
}

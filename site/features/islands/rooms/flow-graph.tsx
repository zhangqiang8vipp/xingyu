import { Icon } from "../icons";
import { SelectMenu } from "../ui-kit";
import type { Snapshot, TenantSummary, Translate } from "./api";
import { brandOf } from "./agent-icons";
import type { AgentProfile } from "./protocol";

type StageMode = "desk" | "timeline" | "lanes" | "decisions";

type Props = {
  data: Snapshot;
  fleet: AgentProfile[];
  room: string;
  rooms: string[];
  tenants?: TenantSummary[];
  selectedAgent: string;
  stage?: StageMode;
  decisionCount?: number;
  expanded: boolean;
  leftCollapsed: boolean;
  rightCollapsed: boolean;
  fullscreen: boolean;
  peopleOpen: boolean;
  live: boolean;
  maxHeadByRoom: Record<string, number>;
  t: Translate;
  onChangeRoom: (next: string) => void;
  onSwitchTenant?: (tenantId: string) => void;
  onSelectStage?: (next: StageMode) => void;
  onToggleExpand: () => void;
  onToggleLeft: () => void;
  onToggleRight: () => void;
  onToggleFullscreen: () => void;
  onTogglePeople: () => void;
  onSelectAgent: (agent: string) => void;
  onRefresh: () => void;
};

/**
 * 顶部单行可折叠「四端实时流光编排拓扑条」（Sim Studio / LangGraph 风格）：
 * - 折叠态（42px）：一行展示项目选择、四端在线脉冲链路、编排图开关与左右侧栏折叠按钮
 * - 展开态（188px）：自适应 SVG 贝塞尔流光曲线，连接「多端主机 → 并发智能体 → 锁定的文件/产出」，点击节点直达工位
 */
export default function FlowGraph({
  data,
  fleet,
  room,
  rooms,
  tenants = [],
  selectedAgent,
  stage = "timeline",
  decisionCount = 0,
  expanded,
  leftCollapsed,
  rightCollapsed,
  fullscreen,
  peopleOpen,
  live,
  maxHeadByRoom,
  t,
  onChangeRoom,
  onSwitchTenant,
  onSelectStage,
  onToggleExpand,
  onToggleLeft,
  onToggleRight,
  onToggleFullscreen,
  onTogglePeople,
  onSelectAgent,
  onRefresh,
}: Props) {
  const relays = data.online_relays.filter(n => !room || n.rooms.includes(room));
  const roomOptions = [
    { value: "", label: t("全部项目", "All projects") },
    ...rooms.map(r => ({ value: r, label: `#${r}` })),
  ];
  const tenantOptions = tenants.map(item => ({ value: item.id, label: item.name }));
  const currentTenant = tenants.find(item => item.current)?.id ?? tenants[0]?.id ?? "";

  // Build SVG coordinates cleanly for up to 6 hosts -> up to 7 agents -> up to 5 outputs/locks
  const hosts = relays.slice(0, 6);
  const agents = fleet.slice(0, 6);
  const artifacts: Array<{ key: string; label: string; sub: string; holder: string; kind: "lock" | "commit" }> = [
    ...data.active_leases.slice(0, 3).map(l => ({
      key: `lock:${l.resource_key}`,
      label: l.resource_key.split("/").slice(-2).join("/"),
      sub: `@${l.holder_agent}`,
      holder: l.holder_agent.toLowerCase(),
      kind: "lock" as const,
    })),
    ...fleet
      .filter(a => a.latestCommit)
      .slice(0, 2)
      .map(a => ({
        key: `git:${a.agent}:${a.latestCommit}`,
        label: `git:${a.latestCommit!.slice(0, 7)}`,
        sub: a.recentDiff ? `+${a.recentDiff.insertions}/-${a.recentDiff.deletions}` : `@${a.agent}`,
        holder: a.agent,
        kind: "commit" as const,
      })),
  ].slice(0, 5);

  const svgH = 176;
  const bandY = (i: number, total: number) => 24 + ((i + 0.5) * (svgH - 28)) / Math.max(1, total);
  const hostY = (i: number) => bandY(i, hosts.length);
  const agentY = (i: number) => bandY(i, agents.length);
  const artY = (i: number) => bandY(i, artifacts.length);

  return (
    <header className={expanded ? "rm-flowbar is-expanded" : "rm-flowbar"}>
      {/* Slim 42px Top Control & Multi-Endpoint Strip */}
      <div className="rm-flowbar-row">
        <div className="rm-flowbar-left">
          <button
            type="button"
            className="rm-pane-btn"
            onClick={onToggleLeft}
            aria-pressed={!leftCollapsed}
            title={leftCollapsed ? t("展开左侧编队栏 ([)", "Expand fleet rail ([)") : t("折叠为迷你头像轨 ([)", "Collapse to mini rail ([)")}
          >
            <Icon name="menu" size={14} />
          </button>

          {tenants.length > 1 && onSwitchTenant && (
            <SelectMenu
              ariaLabel={t("组织切换", "Organization switcher")}
              variant="compact"
              value={currentTenant}
              options={tenantOptions}
              onChange={onSwitchTenant}
            />
          )}

          <SelectMenu
            ariaLabel={t("项目切换", "Project switcher")}
            variant="compact"
            value={room}
            options={roomOptions}
            onChange={onChangeRoom}
          />

          {onSelectStage && (
            <div className="rm-stage-pills" role="group" aria-label={t("视图切换", "View switcher")}>
              <button
                type="button"
                className={stage === "timeline" || stage === "desk" ? "is-active" : undefined}
                aria-pressed={stage === "timeline" || stage === "desk"}
                onClick={() => onSelectStage("timeline")}
              >
                {t("协作流", "Stream")}
              </button>
              <button
                type="button"
                className={stage === "lanes" ? "is-active" : undefined}
                aria-pressed={stage === "lanes"}
                onClick={() => onSelectStage("lanes")}
              >
                {t("泳道", "Lanes")}
              </button>
              <button
                type="button"
                className={stage === "decisions" ? "is-active" : undefined}
                aria-pressed={stage === "decisions"}
                onClick={() => onSelectStage("decisions")}
              >
                {t("决策", "Decisions")}
                {decisionCount > 0 ? <small>{decisionCount}</small> : null}
              </button>
            </div>
          )}

          <div className="rm-endpoint-chain" aria-label={t("多端连接链路", "Connected endpoints")}>
            {hosts.map((h, idx) => {
              const entries = Object.entries(h.rooms_meta ?? {});
              const metaRoom = (room && h.rooms_meta?.[room] ? room : entries[0]?.[0]) || h.rooms[0] || "";
              const meta = (metaRoom ? h.rooms_meta?.[metaRoom] : undefined) || entries[0]?.[1];
              const isFresh = !meta?.head_ts || meta.head_ts >= (maxHeadByRoom[metaRoom] ?? 0) - 60;
              const hostHasPending = data.pending_decisions.some(q =>
                h.agents.some(a => a.toLowerCase() === q.from_agent.toLowerCase()),
              );
              return (
                <span className="rm-endpoint-item" key={h.node_id}>
                  {idx > 0 && <i className="rm-endpoint-link" aria-hidden="true" />}
                  <button
                    type="button"
                    className={`rm-endpoint-chip${hostHasPending ? " is-warn" : ""}`}
                    onClick={onToggleExpand}
                    title={`${h.node_id} · ${meta?.branch || "main"} (${h.agents.join(", ")})`}
                  >
                    <span className="rm-sonar" data-live={isFresh && live} />
                    <strong>{h.node_id}</strong>
                    <small>{h.agents.length}</small>
                  </button>
                </span>
              );
            })}
          </div>
        </div>

        <div className="rm-flowbar-right">
          <button
            type="button"
            className={expanded ? "rm-graph-toggle is-open" : "rm-graph-toggle"}
            aria-expanded={expanded}
            onClick={onToggleExpand}
          >
            <Icon name="stars" size={13} />
            <span>{expanded ? t("收起编排图", "Fold Graph") : t("展开编排图", "Flow Graph")}</span>
            <kbd>G</kbd>
          </button>

          <button
            type="button"
            className={fullscreen ? "rm-pane-btn is-text is-fullscreen is-on" : "rm-pane-btn is-text is-fullscreen"}
            onClick={onToggleFullscreen}
            aria-pressed={fullscreen}
            aria-label={fullscreen ? t("退出全屏", "Exit fullscreen") : t("进入全屏", "Enter fullscreen")}
            title={fullscreen ? t("退出全屏 (F / Esc)", "Exit fullscreen (F / Esc)") : t("全屏指挥台 (F)", "Fullscreen cockpit (F)")}
          >
            <Icon name={fullscreen ? "restore" : "expand"} size={13} />
            <span>{fullscreen ? t("退出全屏", "Exit") : t("全屏", "Full")}</span>
          </button>

          <button
            type="button"
            className={peopleOpen ? "rm-pane-btn is-text is-people is-on" : "rm-pane-btn is-text is-people"}
            onClick={onTogglePeople}
            aria-pressed={peopleOpen}
            aria-label={t("项目成员与邀请", "Project members")}
            title={t("项目成员 · 邀请同事 · 给人派单", "Members · invite · assign to a teammate")}
          >
            <Icon name="users" size={13} />
            <span>{t("成员", "People")}</span>
          </button>

          <button
            type="button"
            className="rm-pane-btn"
            onClick={onRefresh}
            aria-label={t("刷新", "Refresh")}
            title={t("立即同步状态", "Sync now")}
          >
            <Icon name="clock" size={14} />
          </button>

          <button
            type="button"
            className="rm-pane-btn is-text is-rail-toggle"
            onClick={onToggleRight}
            aria-pressed={!rightCollapsed}
          >
            <span>{rightCollapsed ? t("护栏", "Rail") : t("隐藏护栏", "Hide rail")}</span>
          </button>
        </div>
      </div>

      {/* Collapsible Live Animated Multi-Endpoint SVG Orchestration Graph */}
      {expanded && (
        <div className="rm-graph-stage" role="region" aria-label={t("多端智能体实时编排图", "Live multi-endpoint orchestration graph")}>
          <svg viewBox={`0 0 960 ${svgH}`} preserveAspectRatio="xMidYMid meet" className="rm-graph-svg">
            <defs>
              <linearGradient id="rm-edge-active" x1="0%" y1="0%" x2="100%" y2="0%">
                <stop offset="0%" stopColor="#1268db" stopOpacity="0.35" />
                <stop offset="100%" stopColor="#14a87e" stopOpacity="0.85" />
              </linearGradient>
              <linearGradient id="rm-edge-warn" x1="0%" y1="0%" x2="100%" y2="0%">
                <stop offset="0%" stopColor="#1268db" stopOpacity="0.35" />
                <stop offset="100%" stopColor="#ea9318" stopOpacity="0.95" />
              </linearGradient>
            </defs>

            {/* Column Headers */}
            <text x="26" y="14" className="rm-svg-col">{t("接入终端 (Endpoints)", "Endpoints")}</text>
            <text x="392" y="14" className="rm-svg-col">{t("并行智能体 (Agents)", "Parallel Agents")}</text>
            <text x="752" y="14" className="rm-svg-col">{t("文件锁与产出 (Locks & Commits)", "Locks & Outputs")}</text>

            {/* Edges: Endpoint -> Agent */}
            {hosts.map((h, hi) =>
              agents.map((ag, ai) => {
                const hosted = ag.devices.some(d => d.nodeId === h.node_id);
                if (!hosted) return null;
                const y1 = hostY(hi);
                const y2 = agentY(ai);
                const isPrimary = ag.primaryNode === h.node_id;
                const isLive = isPrimary && (ag.state === "working" || ag.state === "awaiting_input");
                const stroke =
                  ag.state === "awaiting_input" && isPrimary
                    ? "url(#rm-edge-warn)"
                    : isPrimary
                      ? "url(#rm-edge-active)"
                      : "var(--rule)";
                return (
                  <path
                    key={`e-ha-${h.node_id}-${ag.agent}`}
                    d={`M 210 ${y1} C 295 ${y1}, 305 ${y2}, 386 ${y2}`}
                    fill="none"
                    stroke={stroke}
                    strokeWidth={isPrimary ? 1.8 : 1.1}
                    className={isLive ? "rm-svg-flow" : undefined}
                  />
                );
              }),
            )}

            {/* Edges: Agent -> File Lock / Commit Artifact */}
            {agents.map((ag, ai) =>
              artifacts.map((art, ki) => {
                if (art.holder !== ag.agent) return null;
                const y1 = agentY(ai);
                const y2 = artY(ki);
                const active = ag.state === "working" || ag.state === "awaiting_input";
                return (
                  <path
                    key={`e-ak-${ag.agent}-${art.key}`}
                    d={`M 564 ${y1} C 650 ${y1}, 660 ${y2}, 744 ${y2}`}
                    fill="none"
                    stroke={art.kind === "lock" ? "url(#rm-edge-warn)" : "url(#rm-edge-active)"}
                    strokeWidth={1.6}
                    className={active ? "rm-svg-flow" : undefined}
                  />
                );
              }),
            )}

            {/* Nodes Column 1: Endpoints */}
            {hosts.map((h, hi) => {
              const y = hostY(hi);
              const entries = Object.entries(h.rooms_meta ?? {});
              const meta = (room && h.rooms_meta?.[room]) || entries[0]?.[1];
              return (
                <g key={h.node_id} transform={`translate(22, ${y - 14})`}>
                  <rect width="188" height="28" rx="8" className="rm-svg-box" />
                  <circle cx="13" cy="14" r="3.8" fill="#14a87e" />
                  <text x="24" y="17.5" className="rm-svg-title">{h.node_id}</text>
                  <text x="180" y="17.5" textAnchor="end" className="rm-svg-sub">
                    {(meta?.branch || "main").replace("feat/", "")}
                  </text>
                </g>
              );
            })}

            {/* Nodes Column 2: Interactive Agents */}
            {agents.map((ag, ai) => {
              const y = agentY(ai);
              const color = brandOf(ag.agent).color;
              const selected = selectedAgent === ag.agent;
              const dotColor =
                ag.state === "awaiting_input"
                  ? "#ea9318"
                  : ag.state === "working"
                    ? "#1268db"
                    : ag.state === "degraded"
                      ? "#dc2626"
                      : ag.state === "standby"
                        ? "#14a87e"
                        : "#8a99ad";
              return (
                <g
                  key={ag.agent}
                  transform={`translate(386, ${y - 14})`}
                  className="rm-svg-node"
                  onClick={() => onSelectAgent(ag.agent)}
                >
                  <rect
                    width="178"
                    height="28"
                    rx="8"
                    className={selected ? "rm-svg-box is-selected" : "rm-svg-box"}
                    style={{ stroke: selected ? color : undefined }}
                  />
                  {ag.state === "awaiting_input" && (
                    <circle cx="14" cy="14" r="7" fill="#ea9318" opacity="0.22" className="rm-svg-pulse" />
                  )}
                  <circle cx="14" cy="14" r="4" fill={dotColor} />
                  <text x="25" y="17.5" className="rm-svg-title">@{ag.agent}</text>
                  <text x="170" y="17.5" textAnchor="end" className="rm-svg-sub">
                    {ag.state === "awaiting_input"
                      ? t("待确认", "Choice")
                      : ag.state === "working"
                        ? t("执行中", "Active")
                        : ag.recentDiff
                          ? `+${ag.recentDiff.insertions}`
                          : t("待命", "Idle")}
                  </text>
                </g>
              );
            })}

            {/* Nodes Column 3: Locks & Outputs */}
            {artifacts.map((art, ki) => {
              const y = artY(ki);
              return (
                <g key={art.key} transform={`translate(744, ${y - 13})`}>
                  <rect width="194" height="26" rx="7" className="rm-svg-box is-art" />
                  <text x="10" y="16.5" className="rm-svg-mono">{art.label}</text>
                  <text x="186" y="16.5" textAnchor="end" className="rm-svg-sub">{art.sub}</text>
                </g>
              );
            })}
          </svg>
        </div>
      )}
    </header>
  );
}

import { Icon } from "../icons";
import { SelectMenu } from "../ui-kit";
import type { Snapshot, TenantSummary, Translate } from "./api";
import { AgentIcon } from "./agent-icons";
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
  onDeleteRoom?: (room: string) => void;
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
 * 顶部单行可折叠「四端实时流光编排条」：
 * - 折叠态（44px）：一行展示项目选择、视图切换、编排条开关与左右侧栏折叠按钮
 * - 展开态：紧凑的三段流水线（接入终端 → 并行智能体 → 文件锁与产出），
 *   细线分组、状态点着色，点击智能体直达工位；不再占用整屏空间。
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
  onDeleteRoom,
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
    ...rooms.map(r => ({ value: r, label: `#${r}${(data.unread?.[r] ?? 0) > 0 ? ` · ${data.unread?.[r]} 未读` : ""}` })),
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

          {room && onDeleteRoom && (
            <button
              type="button"
              className="rm-project-delete"
              title={t(`删除项目 #${room}`, `Delete project #${room}`)}
              aria-label={t(`删除项目 #${room}`, `Delete project #${room}`)}
              onClick={() => onDeleteRoom(room)}
            >
              <Icon name="trash" size={13} />
              <span>{t("删除", "Delete")}</span>
            </button>
          )}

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
                {t("调度", "Board")}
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

      {/* Collapsible compact orchestration strip: endpoints → agents → locks/outputs */}
      {expanded && (
        <div
          className="rm-graph-stage"
          role="region"
          aria-label={t("多端智能体实时编排图", "Live multi-endpoint orchestration graph")}
        >
          <div className="rm-org-col">
            <span className="rm-org-label">
              {t("接入终端", "Endpoints")}
              <em>{hosts.length}</em>
            </span>
            <div className="rm-org-items">
              {hosts.map(h => {
                const entries = Object.entries(h.rooms_meta ?? {});
                const meta = (room && h.rooms_meta?.[room]) || entries[0]?.[1];
                const branch = (meta?.branch || "main").replace("feat/", "");
                return (
                  <span
                    key={h.node_id}
                    className="rm-org-node"
                    title={`${h.node_id} · ${meta?.branch || "main"} (${h.agents.join(", ")})`}
                  >
                    <i className="rm-org-dot is-ok" aria-hidden="true" />
                    <strong>{h.node_id}</strong>
                    <small>{branch}</small>
                  </span>
                );
              })}
            </div>
          </div>

          <span className="rm-org-arrow" aria-hidden="true">→</span>

          <div className="rm-org-col">
            <span className="rm-org-label">
              {t("并行智能体", "Parallel agents")}
              <em>{agents.length}</em>
            </span>
            <div className="rm-org-items">
              {agents.map(ag => {
                const selected = selectedAgent === ag.agent;
                const dotCls =
                  ag.state === "awaiting_input"
                    ? "is-warn"
                    : ag.state === "working"
                      ? "is-work"
                      : ag.state === "degraded"
                        ? "is-err"
                        : ag.state === "standby"
                          ? "is-ok"
                          : "is-idle";
                const stateText =
                  ag.state === "awaiting_input"
                    ? t("待确认", "Choice")
                    : ag.state === "working"
                      ? t("执行中", "Active")
                      : ag.recentDiff
                        ? `+${ag.recentDiff.insertions}`
                        : t("待命", "Idle");
                return (
                  <button
                    key={ag.agent}
                    type="button"
                    className={selected ? "rm-org-node is-agent is-selected" : "rm-org-node is-agent"}
                    aria-pressed={selected}
                    onClick={() => onSelectAgent(ag.agent)}
                  >
                    <i className={`rm-org-dot ${dotCls}`} aria-hidden="true" />
                    <AgentIcon name={ag.agent} size={13} />
                    <strong>@{ag.agent}</strong>
                    <small>{stateText}</small>
                  </button>
                );
              })}
            </div>
          </div>

          <span className="rm-org-arrow" aria-hidden="true">→</span>

          <div className="rm-org-col">
            <span className="rm-org-label">
              {t("文件锁与产出", "Locks & outputs")}
              <em>{artifacts.length}</em>
            </span>
            <div className="rm-org-items">
              {artifacts.length === 0 ? (
                <span className="rm-org-empty">{t("当前没有锁定或提交产出", "No locks or commits yet")}</span>
              ) : (
                artifacts.map(art => (
                  <span key={art.key} className={`rm-org-node is-art is-${art.kind}`}>
                    <code>{art.label}</code>
                    <small>{art.sub}</small>
                  </span>
                ))
              )}
            </div>
          </div>
        </div>
      )}
    </header>
  );
}

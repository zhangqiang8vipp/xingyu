import { AgentIcon } from "./agent-icons";
import type { Relay, Snapshot, Translate } from "./api";
import { parseRelayTelemetry, type AgentProfile } from "./protocol";

type StageMode = "desk" | "timeline" | "lanes" | "decisions";

type Props = {
  data: Snapshot;
  fleet: AgentProfile[];
  room: string;
  stage: StageMode;
  live: boolean;
  t: Translate;
  onFocusAgent: (agent: string, nodeId?: string) => void;
  onSelectStage: (stage: StageMode) => void;
  onReviewQuestion: () => void;
  onExpandFleet: () => void;
};

function agoLabel(iso: string | undefined, zh: boolean): string {
  const ts = Date.parse(iso || "");
  if (Number.isNaN(ts)) return zh ? "未知" : "unknown";
  const sec = Math.max(0, Math.round((Date.now() - ts) / 1000));
  if (sec < 60) return zh ? "刚刚" : "just now";
  const mins = Math.round(sec / 60);
  if (mins < 60) return zh ? `${mins} 分钟前` : `${mins}m ago`;
  const hours = Math.round(mins / 60);
  if (hours < 24) return zh ? `${hours} 小时前` : `${hours}h ago`;
  return zh ? `${Math.round(hours / 24)} 天前` : `${Math.round(hours / 24)}d ago`;
}

function truncate(text: string, max: number): string {
  const clean = (text || "").replace(/\s+/g, " ").trim();
  return clean.length > max ? clean.slice(0, max - 1) + "…" : clean;
}

/**
 * 指挥台顶栏：一屏回答三个问题 —— 谁在线 → 谁在干什么 → 哪里需要你确认。
 * 全部数据来自现有 Snapshot（online_relays / fleet / live_streams / pending_decisions / active_leases），
 * 不新增任何后端契约。
 */
export default function CommandDeck({
  data,
  fleet,
  room,
  stage,
  live,
  t,
  onFocusAgent,
  onSelectStage,
  onReviewQuestion,
  onExpandFleet,
}: Props) {
  const roomKey = room.toLowerCase();
  const relays = data.online_relays.filter(n => !room || n.rooms.some(r => r.toLowerCase() === roomKey));
  const humans = (data.online_humans ?? []).filter(h => !room || !h.room || h.room.toLowerCase() === roomKey);
  const streams = (data.live_streams ?? []).filter(st => !room || st.room.toLowerCase() === roomKey);
  const working = fleet.filter(p => p.state === "working");
  const awaiting = data.pending_decisions;
  const firstAsk = awaiting[0];
  const askHeadline = firstAsk
    ? parseRelayTelemetry(firstAsk.body).headline || truncate(firstAsk.body.replace(/^[#>*\-\s]+/, ""), 46)
    : "";

  const askAgents = new Set(awaiting.map(q => (q.from_agent || "").toLowerCase()));
  const nodeHasAsk = (node: Relay) => node.agents.some(a => askAgents.has(a.toLowerCase()));

  const primaryStream = streams[0];
  const primaryWorking = working[0];
  const activityAgent = primaryStream ? primaryStream.agent.toLowerCase() : primaryWorking?.agent;
  const activityText = primaryStream
    ? primaryStream.current_action || primaryStream.phase
    : primaryWorking?.currentHeadline || "";
  const activityNode = primaryStream?.node_id || primaryWorking?.primaryNode || "";
  const hasActivity = Boolean(activityAgent);

  function handleActivityClick() {
    if (primaryStream) {
      onFocusAgent(primaryStream.agent.toLowerCase(), primaryStream.node_id || "");
      return;
    }
    if (primaryWorking) {
      onFocusAgent(primaryWorking.agent, primaryWorking.primaryNode || "");
      return;
    }
    onSelectStage("timeline");
  }

  const activitySub = primaryStream
    ? [activityNode, primaryStream.model].filter(Boolean).join(" · ") || t("实时流进行中", "Live stream running")
    : primaryWorking
      ? [primaryWorking.primaryNode, primaryWorking.activeSession ? `#${primaryWorking.activeSession}` : ""]
          .filter(Boolean)
          .join(" · ") || t("点击进入施工位", "Open workstation")
      : data.active_leases.length > 0
        ? t(`${data.active_leases.length} 个文件锁生效中`, `${data.active_leases.length} file lock(s) held`)
        : t("没有正在执行的任务", "Nothing running right now");

  const otherWorking = working.filter(p => p.agent !== activityAgent).slice(0, 2);

  return (
    <section className="rm-deck" aria-label={t("指挥台总览", "Command overview")} data-live={live ? "true" : "false"}>
      {/* 1. 谁在线 */}
      <button
        type="button"
        className="rm-deck-cell is-online"
        onClick={onExpandFleet}
        title={t("展开左侧编队栏查看每台电脑与智能体", "Expand the fleet rail to inspect workstations and agents")}
      >
        <span className="rm-deck-head">
          <span className="rm-deck-kicker">
            <i className={relays.length > 0 ? "rm-deck-dot is-ok" : "rm-deck-dot"} aria-hidden="true" />
            {t("谁在线", "Who's online")}
          </span>
          <span className="rm-deck-nodes">
            {humans.slice(0, 2).map(h => (
              <span key={String(h.id)} className="rm-deck-node is-human" title={`${h.display_name}${h.email ? " · " + h.email : ""}`}>
                <i className="rm-deck-avatar" aria-hidden="true">{(h.display_name || "?").slice(0, 1)}</i>
                {h.display_name}
              </span>
            ))}
            {humans.length > 2 && <span className="rm-deck-node is-more">+{humans.length - 2}</span>}
            {relays.slice(0, humans.length > 0 ? 2 : 3).map(n => (
              <span
                key={n.node_id}
                className={nodeHasAsk(n) ? "rm-deck-node is-ask" : "rm-deck-node"}
                title={`${n.node_id} · ${agoLabel(n.last_seen_at, true)}`}
              >
                <i className={nodeHasAsk(n) ? "rm-deck-dot is-ask" : "rm-deck-dot is-ok"} aria-hidden="true" />
                {n.node_id}
              </span>
            ))}
            {relays.length > (humans.length > 0 ? 2 : 3) && (
              <span className="rm-deck-node is-more">+{relays.length - (humans.length > 0 ? 2 : 3)}</span>
            )}
          </span>
        </span>
        <span className="rm-deck-main">
          {humans.length > 0 && (
            <>
              <b>{humans.length}</b>
              <span className="rm-deck-main-text">{t("位同事", "teammates")}</span>
              <em>
                {relays.length} {t("台电脑", "PCs")} · {fleet.length} {t("个智能体", "agents")}
              </em>
            </>
          )}
          {humans.length === 0 && (
            <>
              <b>{relays.length}</b>
              <span className="rm-deck-main-text">{t("台电脑在线", "workstations online")}</span>
              <em>
                {fleet.length} {t("个智能体", "agents")}
              </em>
            </>
          )}
        </span>
        <span className="rm-deck-sub">
          {relays.length === 0 && humans.length === 0
            ? t("没有电脑接入，终端运行 xingyu up 后自动出现", "No workstation connected — run xingyu up")
            : t(
                `${humans.length > 0 ? `${humans.map(h => h.display_name).slice(0, 2).join("、")} 在线 · ` : ""}最新心跳 ${agoLabel(relays[0]?.last_seen_at, true)}${relays.some(nodeHasAsk) ? " · 有待确认的电脑已标橙" : ""}`,
                `${humans.length > 0 ? `${humans.map(h => h.display_name).slice(0, 2).join(", ")} online · ` : ""}Latest heartbeat ${agoLabel(relays[0]?.last_seen_at, false)}${relays.some(nodeHasAsk) ? " · orange = has a pending question" : ""}`,
              )}
        </span>
      </button>

      {/* 2. 谁在干什么 */}
      <button
        type="button"
        className={hasActivity ? "rm-deck-cell is-activity is-busy" : "rm-deck-cell is-activity"}
        onClick={handleActivityClick}
        title={t("进入当前执行智能体的施工位", "Open the working agent's desk")}
      >
        <span className="rm-deck-head">
          <span className="rm-deck-kicker">
            <i className={hasActivity ? "rm-deck-dot is-work" : "rm-deck-dot"} aria-hidden="true" />
            {t("谁在干什么", "Who's doing what")}
          </span>
          <span className="rm-deck-badge">
            {streams.length > 0
              ? t(`${streams.length} 路实时流`, `${streams.length} live`)
              : working.length > 0
                ? t(`${working.length} 个执行中`, `${working.length} running`)
                : t("全员待命", "All idle")}
          </span>
        </span>
        <span className="rm-deck-main">
          {activityAgent ? (
            <>
              <AgentIcon name={activityAgent} size={15} />
              <strong>@{activityAgent}</strong>
              <span className="rm-deck-main-text">{truncate(activityText, 52)}</span>
            </>
          ) : (
            <span className="rm-deck-main-text">{t("当前没有正在执行的任务", "Nothing is running right now")}</span>
          )}
        </span>
        <span className="rm-deck-sub">
          {otherWorking.length > 0
            ? t(
                `另有 ${otherWorking.map(p => `@${p.agent}`).join("、")} 同时执行 · ${activityNode || "本地"}`,
                `Also running: ${otherWorking.map(p => `@${p.agent}`).join(", ")} · ${activityNode || "local"}`,
              )
            : activitySub}
        </span>
      </button>

      {/* 3. 哪里需要你确认 */}
      <button
        type="button"
        className={firstAsk ? "rm-deck-cell is-ask is-busy" : "rm-deck-cell is-clear"}
        onClick={firstAsk ? onReviewQuestion : () => onSelectStage("decisions")}
        title={
          firstAsk
            ? t("前往底部选择栏确认方案", "Jump to the decision dock below")
            : t("查看关键决策档案", "Open the decisions archive")
        }
      >
        <span className="rm-deck-head">
          <span className="rm-deck-kicker">
            <i className={firstAsk ? "rm-deck-dot is-ask" : "rm-deck-dot"} aria-hidden="true" />
            {t("需要你确认", "Needs your call")}
          </span>
          {awaiting.length > 0 ? (
            <span className="rm-deck-badge is-ask">
              {awaiting.length} {t("项待确认", "open")}
            </span>
          ) : (
            <span className="rm-deck-badge">{t("无待确认", "clear")}</span>
          )}
        </span>
        <span className="rm-deck-main">
          {firstAsk ? (
            <>
              <strong>@{firstAsk.from_agent}</strong>
              <span className="rm-deck-main-text">{truncate(askHeadline, 46)}</span>
            </>
          ) : (
            <span className="rm-deck-main-text">{t("没有待确认的问题", "No open questions")}</span>
          )}
        </span>
        <span className="rm-deck-sub">
          {firstAsk ? (
            <>
              {stage === "decisions" ? t("已在决策档案中", "Viewing decisions") : t("在底部直接选方案，或点此定位", "Answer in the dock below, or click to locate")}
              <b className="rm-deck-cta">{t("前往确认 →", "Review →")}</b>
            </>
          ) : (
            t(`已归档 ${data.recent_decisions.length} 条关键决策`, `${data.recent_decisions.length} decision(s) archived`)
          )}
        </span>
      </button>
    </section>
  );
}
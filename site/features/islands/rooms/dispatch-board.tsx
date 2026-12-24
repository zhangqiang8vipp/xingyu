import { useMemo, useState } from "react";
import { AgentIcon } from "./agent-icons";
import { Icon } from "../icons";
import { recipientNames, type Snapshot, type Translate } from "./api";
import { parseRelayTelemetry, type AgentProfile } from "./protocol";

type Bucket = "attention" | "working" | "done" | "idle";

type BoardCard = {
  key: string;
  kind: "agent" | "human";
  agent?: string;
  assignee?: string;
  title: string;
  host: string;
  offline?: boolean;
  session?: string;
  model?: string;
  ago: string;
  insertions?: number;
  deletions?: number;
  lastUser?: string;
  lastAgent?: string;
  commit?: string;
};

type Props = {
  data: Snapshot;
  fleet: AgentProfile[];
  zh: boolean;
  t: Translate;
  onOpenAgent: (agent: string) => void;
};

const BUCKETS: Bucket[] = ["attention", "working", "done", "idle"];

function agoLabel(iso: string | undefined, zh: boolean): string {
  const ts = Date.parse(iso || "");
  if (Number.isNaN(ts)) return "";
  const diff = Math.max(0, Date.now() - ts);
  const min = Math.floor(diff / 60000);
  if (min < 1) return zh ? "刚刚" : "just now";
  if (min < 60) return zh ? `${min} 分钟前` : `${min}m ago`;
  const hr = Math.floor(min / 60);
  if (hr < 24) return zh ? `${hr} 小时前` : `${hr}h ago`;
  return zh ? `${Math.floor(hr / 24)} 天前` : `${Math.floor(hr / 24)}d ago`;
}

function elapsedLabel(seconds: number | undefined, zh: boolean): string {
  if (seconds == null || Number.isNaN(seconds)) return "";
  const s = Math.max(0, Math.round(seconds));
  if (s < 60) return zh ? `已运行 ${s}s` : `${s}s running`;
  const min = Math.floor(s / 60);
  if (min < 60) return zh ? `已运行 ${min}m` : `${min}m running`;
  return zh ? `已运行 ${Math.floor(min / 60)}h` : `${Math.floor(min / 60)}h running`;
}

function preview(body: string | undefined, max = 150): string {
  const raw = (body || "").trim();
  if (!raw) return "";
  const tele = parseRelayTelemetry(raw);
  const text = (tele.headline || tele.plainPreview || tele.cleanMarkdown || raw)
    .replace(/[#>*`_]+/g, " ")
    .replace(/\s+/g, " ")
    .trim();
  return text.length > max ? `${text.slice(0, max)}…` : text;
}

/**
 * 调度看板（借鉴 ORCA 的任务看板：按状态分泳道、卡片一眼可读、筛选筹码）
 * 四列：待你确认 / 执行中 / 已完成 / 待命
 * 卡片：智能体图标 + 主机徽标 + 任务标题 + 你/智能体最后一句 + 变更行数 + 时间
 */
export default function DispatchBoard({ data, fleet, zh, t, onOpenAgent }: Props) {
  const [query, setQuery] = useState("");
  const [only, setOnly] = useState<Bucket | "all">("all");

  const buckets = useMemo(() => {
    const messages = (data.messages ?? []).filter(m => !m.retracted && !m.rewind_event);
    const lastOf = (agent: string) => {
      const lower = agent.toLowerCase();
      let lastUser = "";
      let lastAgent = "";
      for (const m of messages) {
        const from = (m.from_agent || "").toLowerCase();
        const addressed = recipientNames(m).some(name => name.toLowerCase() === lower);
        if (from !== lower && !addressed) continue;
        if (from === lower) {
          const text = preview(m.body);
          if (text) lastAgent = text;
        } else {
          const text = preview(m.body);
          if (text) lastUser = text;
        }
      }
      return { lastUser, lastAgent };
    };

    const out: Record<Bucket, BoardCard[]> = { attention: [], working: [], done: [], idle: [] };

    for (const ag of fleet) {
      const { lastUser, lastAgent } = lastOf(ag.agent);
      const offline = ag.state === "offline";
      const taskTitle = ag.openQuestion?.body
        ? preview(ag.openQuestion.body, 90)
        : lastUser || lastAgent || ag.activeTitle || "";
      // 离线只是设备状态，不应盖住真正的任务标题/最后进展。
      const title =
        !offline && ag.currentHeadline
          ? ag.currentHeadline
          : taskTitle || t("等待新的派单", "Waiting for a task");
      const card: BoardCard = {
        key: `agent:${ag.agent}`,
        kind: "agent",
        agent: ag.agent,
        title,
        host: ag.primaryNode || ag.devices[0]?.nodeId || "",
        offline,
        session: ag.activeSession,
        model: ag.latestModel,
        ago: ag.liveStream
          ? elapsedLabel(ag.liveStream.elapsed_s, zh)
          : agoLabel(ag.latestAt, zh),
        insertions: ag.recentDiff?.insertions,
        deletions: ag.recentDiff?.deletions,
        lastUser,
        lastAgent,
        commit: ag.latestCommit,
      };
      const bucket: Bucket =
        ag.state === "awaiting_input" || ag.openQuestion
          ? "attention"
          : ag.state === "working" || ag.liveStream
            ? "working"
            : ag.latestCommit || ag.recentDiff || (ag.stats?.completed ?? 0) > 0
              ? "done"
              : "idle";
      out[bucket].push(card);
    }

    for (const d of data.pending_human_dispatches ?? []) {
      if (d.status && !/pending|open|assign/i.test(d.status)) continue;
      out.attention.push({
        key: `human:${d.id}`,
        kind: "human",
        agent: d.from_agent,
        assignee: d.assignee_name || d.to_agent,
        title: preview(d.body, 100) || t("需要有人接手", "Waiting for a teammate"),
        host: d.assignee_name || t("同事", "Teammate"),
        ago: agoLabel(d.at, zh),
      });
    }

    return out;
  }, [data.messages, data.pending_human_dispatches, fleet, t, zh]);

  const counts: Record<Bucket, number> = {
    attention: buckets.attention.length,
    working: buckets.working.length,
    done: buckets.done.length,
    idle: buckets.idle.length,
  };

  const labels: Record<Bucket, string> = {
    attention: t("待你确认", "Needs you"),
    working: t("执行中", "Working"),
    done: t("已完成", "Done"),
    idle: t("待命", "Idle"),
  };

  const q = query.trim().toLowerCase();
  const match = (c: BoardCard) =>
    !q ||
    [c.agent, c.assignee, c.title, c.host, c.session, c.lastUser, c.lastAgent]
      .filter(Boolean)
      .some(v => String(v).toLowerCase().includes(q));

  const visibleBuckets = only === "all" ? BUCKETS : [only];
  const total = BUCKETS.reduce((sum, b) => sum + counts[b], 0);

  return (
    <div className="rm-board-wrap">
      <div className="rm-board-bar">
        <div className="rm-board-chips" role="group" aria-label={t("按状态筛选", "Filter by status")}>
          <button
            type="button"
            className={only === "all" ? "rm-board-chip is-active" : "rm-board-chip"}
            aria-pressed={only === "all"}
            onClick={() => setOnly("all")}
          >
            {t("全部", "All")}
            <em>{total}</em>
          </button>
          {BUCKETS.map(b => (
            <button
              key={b}
              type="button"
              className={only === b ? `rm-board-chip is-active is-${b}` : `rm-board-chip is-${b}`}
              aria-pressed={only === b}
              onClick={() => setOnly(only === b ? "all" : b)}
            >
              <i className={`rm-board-dot is-${b}`} aria-hidden="true" />
              {labels[b]}
              <em>{counts[b]}</em>
            </button>
          ))}
        </div>
        <label className="rm-board-search">
          <Icon name="search" size={13} />
          <input
            type="search"
            value={query}
            onChange={e => setQuery(e.target.value)}
            placeholder={t("搜索智能体、主机或任务…", "Search agent, host or task…")}
            aria-label={t("搜索调度看板", "Search dispatch board")}
          />
        </label>
      </div>

      <div className={visibleBuckets.length === 1 ? "rm-board is-single" : "rm-board"}>
        {visibleBuckets.map(b => {
          const cards = buckets[b].filter(match);
          return (
            <section className={`rm-lane is-${b}`} key={b} aria-label={labels[b]}>
              <header className="rm-lane-top">
                <span className="rm-lane-name">
                  <i className={`rm-board-dot is-${b}`} aria-hidden="true" />
                  {labels[b]}
                </span>
                <em>{cards.length}</em>
              </header>
              <div className="rm-lane-list">
                {cards.length === 0 ? (
                  <p className="rm-lane-empty">{t("暂无", "None")}</p>
                ) : (
                  cards.map(card => (
                    <button
                      key={card.key}
                      type="button"
                      className={`rm-dispatch-card is-${b}${card.kind === "human" ? " is-human" : ""}`}
                      onClick={() => {
                        if (card.kind === "agent" && card.agent) onOpenAgent(card.agent);
                      }}
                      title={
                        card.kind === "agent"
                          ? t(`打开 @${card.agent} 的施工位`, `Open @${card.agent}'s workstation`)
                          : card.title
                      }
                    >
                      <span className="rm-dispatch-top">
                        {card.kind === "agent" ? (
                          <AgentIcon name={card.agent || ""} size={15} />
                        ) : (
                          <span className="rm-dispatch-person" aria-hidden="true">
                            {(card.assignee || "人").slice(0, 1)}
                          </span>
                        )}
                        <strong>
                          {card.kind === "agent" ? `@${card.agent}` : card.assignee}
                        </strong>
                        {card.kind === "human" && card.agent && (
                          <small className="rm-dispatch-from">@{card.agent}</small>
                        )}
                        {card.kind === "agent" && card.offline && (
                          <span className="rm-dispatch-offline" title={t("当前设备离线", "Device offline")}>
                            {t("离线", "Offline")}
                          </span>
                        )}
                        {card.kind === "agent" && card.host && (
                          <span className="rm-dispatch-host">{card.host}</span>
                        )}
                      </span>
                      <span className="rm-dispatch-title">{card.title}</span>
                      {(card.lastUser || card.lastAgent) && (
                        <span className="rm-dispatch-msgs">
                          {card.lastUser && (
                            <span className="rm-dispatch-msg is-you">
                              <em>{t("你", "You")}</em>
                              {card.lastUser}
                            </span>
                          )}
                          {card.lastAgent && (
                            <span className="rm-dispatch-msg is-reply">
                              <em>{card.kind === "agent" ? `@${card.agent}` : t("智能体", "Agent")}</em>
                              {card.lastAgent}
                            </span>
                          )}
                        </span>
                      )}
                      <span className="rm-dispatch-foot">
                        {card.insertions != null && (
                          <span className="rm-dispatch-diff">
                            <i>+{card.insertions}</i>
                            <b>−{card.deletions ?? 0}</b>
                          </span>
                        )}
                        {card.commit && <code>git:{card.commit.slice(0, 7)}</code>}
                        {card.session && <span className="rm-dispatch-sess">#{card.session}</span>}
                        {card.model && <span className="rm-dispatch-model">{card.model}</span>}
                        {card.ago && <span className="rm-dispatch-ago">{card.ago}</span>}
                      </span>
                    </button>
                  ))
                )}
              </div>
            </section>
          );
        })}
      </div>
    </div>
  );
}
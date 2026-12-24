import { isVirtualRoomId } from "./rooms";
import { Body } from "./Markdown";
import { useState, useEffect } from "react";
import {
  Bot,
  ArrowLeft,
  ArrowUpRight,
  Check,
  BookOpen,
  ChevronRight,
  Search,
  X,
} from "lucide-react";
import {
  type Host,
  type Diff,
  type Page,
  base,
  enc,
  key,
  label,
  name,
  useData,
  recipients,
  errorText,
  sender,
} from "./client";
import type {
  ChatMember,
  ChatMessage,
  Conversation,
  AgentProfile,
  ConversationPage,
} from "./types";
export type T = (cn: string, en: string) => string;

export function Face({ m, size = 32 }: { m?: ChatMember; size?: number }) {
  return (
    <span className="avatar" style={{ width: size, height: size }}>
      <span className="letters">
        {m?.member_type === "agent" ? (
          <Bot />
        ) : m ? (
          Array.from(label(m))[0]
        ) : (
          "?"
        )}
      </span>
    </span>
  );
}

type ApprovalGate = {
  id: string;
  task_id: string;
  question: string;
  options: string[];
  status: string;
  task_from_agent?: string;
  task_preview?: string;
  created_at?: string;
};

export function Tasks({
  tasks,
  host,
  id,
  tick = 0,
  refresh,
  locate,
  t,
}: {
  tasks: Page;
  host: Host;
  id: string;
  tick?: number;
  refresh: () => void;
  locate: (m: ChatMessage) => void;
  t: T;
}) {
  const [filter, set] = useState(""),
    [busy, wait] = useState(false),
    [error, fail] = useState("");
  const gates = useData<{ gates: ApprovalGate[] }>(
    host,
    id && !isVirtualRoomId(id) ? base(id) + "/gates?status=open&limit=20" : "",
    tick,
  );
  const openGates = gates.data?.gates || [];
  const list = tasks.data || [],
    done = list.filter((m) => m.status === "done").length;
  async function resolveGate(gate: ApprovalGate, resolution: string) {
    wait(true);
    fail("");
    try {
      await host.request(
        base(id) + "/gates/" + enc(gate.id) + "/resolve",
        { resolution },
      );
      refresh();
    } catch (e) {
      fail(errorText(e));
    } finally {
      wait(false);
    }
  }
  async function act(m: ChatMessage, action: string) {
    if (
      action === "retry" &&
      !confirm(t("重新开放任务，允许节点再次执行？", "Reopen for execution?"))
    )
      return;
    wait(true);
    fail("");
    try {
      await host.request(
        (id.startsWith("room:") ? "/war-room" : base(id)) +
          "/messages/" +
          enc(m.id) +
          "/" +
          action,
        {},
      );
      refresh();
    } catch (e) {
      fail(errorText(e));
    } finally {
      wait(false);
    }
  }
  return (
    <>
      <h3>
        {t("本会话任务", "Conversation tasks")} · {done}/{list.length}{" "}
        {t("已完成", "done")}
      </h3>
      {tasks.has_more && (
        <small>{t("仅显示最近一页", "Latest page only")}</small>
      )}
      <progress value={done} max={list.length || 1} />
      <div className="field">
        <Search />
        <input
          className="grow"
          placeholder={t("搜索任务或设备", "Search tasks or nodes")}
          value={filter}
          onChange={(e) => set(e.target.value)}
        />
      </div>
      {error && <p role="alert">{error}</p>}
      {openGates.length > 0 && (
        <>
          <h3>
            {t("待你审批", "Pending approvals")} · {openGates.length}
          </h3>
          {openGates.map((g) => {
            const opts = g.options?.length ? g.options : [t("允许一次", "Allow once"), t("拒绝", "Deny")];
            return (
              <article className="item9" key={g.id}>
                <div className="row">
                  <b className="grow cut">{g.task_from_agent || t("审批请求", "Approval")}</b>
                  <small>{t("待确认", "Open")}</small>
                </div>
                <p>{g.question}</p>
                {g.task_preview && <small>{g.task_preview}</small>}
                <div className="row">
                  {opts.map((opt) => (
                    <button key={opt} disabled={busy} onClick={() => resolveGate(g, opt)}>
                      {opt}
                    </button>
                  ))}
                </div>
              </article>
            );
          })}
        </>
      )}
      {!list.length && <small>{t("暂无任务", "No tasks yet")}</small>}
      {list
        .filter((m) =>
          [m.body, ...recipients(m), m.claimed_by_node, m.target_node]
            .join(" ")
            .toLowerCase()
            .includes(filter.toLowerCase()),
        )
        .map((m) => (
          <article className="item9" key={m.id}>
            <div className="row">
              <b className="grow cut">{recipients(m).join(", ") || m.kind}</b>
              <small>
                {m.status === "done"
                  ? t("已完成", "Done")
                  : m.status === "claimed"
                    ? t("已认领", "Claimed")
                    : m.kind === "question"
                      ? t("待回答", "Question")
                      : t("待认领", "Open")}
              </small>
            </div>
            <p>{m.retracted ? t("已撤回", "Retracted") : m.body}</p>
            <small>
              {m.claimed_by_node || m.target_node} {m.model}
            </small>
            <div className="row">
              <button onClick={() => locate(m)}>
                {t("原消息", "Source")}
                <ArrowUpRight />
              </button>
              <span className="grow" />
              {!m.retracted &&
                (m.status === "done" ? (
                  <button disabled={busy} onClick={() => act(m, "retry")}>
                    {t("重试", "Retry")}
                  </button>
                ) : (
                  <>
                    {m.status === "open" && (
                      <button disabled={busy} onClick={() => act(m, "claim")}>
                        {t("认领", "Claim")}
                      </button>
                    )}
                    <button disabled={busy} onClick={() => act(m, "complete")}>
                      <Check />
                      {t("完成", "Done")}
                    </button>
                  </>
                ))}
            </div>
          </article>
        ))}
    </>
  );
}

type Doc = { id: string; title: string; content_markdown?: string };
export function Library({
  host,
  cite,
  t,
}: {
  host: Host;
  cite: (ref: string) => void;
  t: T;
}) {
  const [space, S] = useState(""),
    [doc, D] = useState(""),
    [q, Q] = useState("");
  const spaces = useData<{ spaces: { id: string; name: string }[] }>(
    host,
    "/spaces",
  );
  const docs = useData<{ documents: Doc[] }>(
    host,
    space ? "/spaces/" + enc(space) + "/documents" : "",
  );
  const read = useData<Doc>(host, doc ? "/documents/" + enc(doc) : "");
  const error = spaces.error || docs.error || read.error;
  return (
    <>
      {space && (
        <button
          onClick={() => {
            if (doc) D("");
            else S("");
            Q("");
          }}
        >
          <ArrowLeft />
          {t("返回", "Back")}
        </button>
      )}
      {error && <p role="alert">{error}</p>}
      {!space &&
        spaces.data?.spaces?.map((s) => (
          <button className="line" key={s.id} onClick={() => S(s.id)}>
            <BookOpen />
            {s.name}
            <ChevronRight />
          </button>
        ))}
      {!space && spaces.data && !spaces.data.spaces?.length && (
        <small>{t("暂无可见空间", "No spaces")}</small>
      )}
      {space && !doc && (
        <>
          <div className="field">
            <Search />
            <input
              value={q}
              onChange={(e) => Q(e.target.value)}
              placeholder={t("查找文档", "Find document")}
            />
          </div>
          {docs.data?.documents
            ?.filter((d) => d.title.toLowerCase().includes(q.toLowerCase()))
            .map((d) => (
              <button className="line" key={d.id} onClick={() => D(d.id)}>
                {d.title}
              </button>
            ))}
        </>
      )}
      {read.data && (
        <>
          <h3>{read.data.title}</h3>
          <button onClick={() => cite(read.data!.title + " · " + doc)}>
            {t("引用到会话", "Cite")}
          </button>
          <Reader key={doc} text={read.data.content_markdown || ""} t={t} />
        </>
      )}
    </>
  );
}
function Reader({ text, t }: { text: string; t: T }) {
  const [page, P] = useState(0);
  const pages: string[] = [];
  let block = "",
    fence = "";
  for (const line of text.split("\n")) {
    const marker = line.match(/^\s*(```|~~~)/)?.[1];
    if (marker) fence = fence === marker ? "" : fence || marker;
    block += line + "\n";
    if (!fence && block.length > 1100 && !line.trim()) {
      pages.push(block);
      block = "";
    }
  }
  if (block || !pages.length) pages.push(block);
  const i = Math.min(page, pages.length - 1);
  return (
    <>
      <div className="row">
        <button disabled={!i} onClick={() => P(i - 1)}>
          {t("上一页", "Previous")}
        </button>
        {i + 1} / {pages.length}
        <button disabled={i === pages.length - 1} onClick={() => P(i + 1)}>
          {t("下一页", "Next")}
        </button>
      </div>
      <Body text={pages[i]} />
    </>
  );
}
export function Changes({ host, room, t }: { host: Host; room: string; t: T }) {
  const [result, set] = useState<Diff>(),
    [err, fail] = useState("");
  useEffect(() => {
    let live = true;
    host.diff?.(room).then(
      (v) => {
        if (live) set(v);
      },
      (e) => {
        if (live) fail(errorText(e));
      },
    );
    return () => {
      live = false;
    };
  }, [host, room]);
  return (
    <>
      {err || result?.branch}
      {result?.truncated && <p>{t("内容已截断", "Truncated")}</p>}
      {result?.files.map((f) => (
        <details className="item9" key={f.path}>
          <summary>
            {f.path} +{f.add} −{f.del}
          </summary>
          {f.rows.map((r, i) => (
            <pre
              key={i}
              className={r.t === "add" ? "green" : r.t === "del" ? "red" : ""}
            >
              {r.c}
            </pre>
          ))}
        </details>
      ))}
    </>
  );
}

export function Picker({
  host,
  room,
  mode,
  choose,
  open,
  create,
  t,
  me,
}: {
  host: Host;
  room?: Conversation;
  mode: string;
  choose: (m: ChatMember) => void;
  open: (id: string) => void;
  create: (title: string, people: ChatMember[]) => void;
  t: T;
  me: string;
}) {
  const [q, Q] = useState(""),
    [term, search] = useState(""),
    [title, set] = useState(""),
    [picked, pick] = useState<ChatMember[]>([]);
  useEffect(() => {
    const timer = setTimeout(() => search(q.trim()), 220);
    return () => clearTimeout(timer);
  }, [q]);
  const query = enc(term);
  const local = mode === "mention" || mode === "members";
  const find = mode === "search";
  const humans = useData<{
    data: { id: string; display_name: string; handle: string }[];
  }>(host, local || find ? "" : "/directory/humans?limit=50&q=" + query);
  const agents = useData<{ data: AgentProfile[] }>(
    host,
    local || find ? "" : "/agents?scope=all",
  );
  const rooms = useData<ConversationPage>(
    host,
    find ? "/conversations?limit=50&q=" + query : "",
  );
  const hits = useData<{
    data: { message: ChatMessage; conversation_title: string }[];
  }>(host, find && term ? "/conversations/messages/search?q=" + query : "");
  const people: ChatMember[] = local
    ? room?.members || []
    : [
        ...(humans.data?.data || []).map((h) => ({
          member_id: h.id,
          member_type: "human" as const,
          role: "",
          display_name: h.display_name,
          handle: h.handle,
        })),
        ...(agents.data?.data || []).map((a) => ({
          member_id: a.handle,
          member_type: "agent" as const,
          role: "",
          display_name: a.display_name,
          handle: a.handle,
        })),
      ];
  return (
    <>
      {mode === "group" && (
        <input
          className="field"
          placeholder={t("工作室名称", "Studio name")}
          value={title}
          onChange={(e) => set(e.target.value)}
        />
      )}
      <div className="field">
        <Search />
        <input
          autoFocus
          className="grow"
          value={q}
          placeholder={
            find
              ? t("会话或消息内容", "Conversation or message")
              : t("搜索成员、Agent", "Find members or agents")
          }
          onChange={(e) => Q(e.target.value)}
        />
      </div>
      <p role="alert">
        {rooms.error || hits.error || humans.error || agents.error}
      </p>
      {mode === "group" && (
        <button
          className="primary"
          disabled={!title.trim()}
          onClick={() => create(title, picked)}
        >
          {t("创建", "Create")} · {picked.length}
        </button>
      )}
      {rooms.data?.data?.map((c) => (
        <button key={c.id} className="line" onClick={() => open(c.id)}>
          {name(c)}
        </button>
      ))}
      {hits.data?.data?.map((h) => (
        <button
          key={h.message.id}
          className="line"
          onClick={() => open(h.message.conversation_id)}
        >
          <b>{h.conversation_title}</b>
          <span className="cut">{h.message.body}</span>
        </button>
      ))}
      {people
        .filter(
          (m) =>
            m.member_id !== me &&
            ((!local && m.member_type === "human") ||
              [label(m), m.handle, m.member_id]
                .join(" ")
                .toLowerCase()
                .includes(term.toLowerCase())),
        )
        .map((m) => {
          const on = picked.some((p) => key(p) === key(m));
          return (
            <button
              key={key(m)}
              className="line"
              onClick={() =>
                mode === "group"
                  ? pick(
                      on
                        ? picked.filter((p) => key(p) !== key(m))
                        : [...picked, m],
                    )
                  : choose(m)
              }
            >
              <Face m={m} />
              {label(m)}
              <small>{m.handle}</small>
              {on && <Check />}
            </button>
          );
        })}
    </>
  );
}

export function Atlas({
  jobs,
  tasks,
  room,
  trace,
  choose,
  close,
  t,
}: {
  room: Conversation;
  jobs: ChatMessage[];
  tasks: () => void;
  trace?: ChatMessage;
  choose: (m: ChatMember) => void;
  close: () => void;
  t: T;
}) {
  const [page, P] = useState(0);
  const path = trace
    ? [sender(trace), ...recipients(trace).map((s) => "agent:" + s)]
    : [];
  const all = [...room.members].sort(
    (a, b) => Number(path.includes(key(b))) - Number(path.includes(key(a))),
  );
  const nodes = all.slice(page * 12, page * 12 + 12);
  const points = nodes.map((m, i) => {
    const angle = (2 * Math.PI * i) / nodes.length - Math.PI / 2;
    return { m, x: 50 + 37 * Math.cos(angle), y: 50 + 36 * Math.sin(angle) };
  });
  const from = points.find((p) => key(p.m) === path[0]);
  return (
    <section className="map9">
      <div className="row mapTitle">
        <b className="grow">
          {t("协作星图", "Star map")} · {all.length}
        </b>
        {all.length > 12 && (
          <button onClick={() => P((page + 1) % Math.ceil(all.length / 12))}>
            {page + 1}/{Math.ceil(all.length / 12)}
            <ChevronRight />
          </button>
        )}
        <button onClick={close}>
          <X />
        </button>
      </div>
      <div className="sky9">
        <svg viewBox="0 0 100 100" preserveAspectRatio="none">
          <ellipse
            cx="50"
            cy="50"
            rx="37"
            ry="36"
            fill="none"
            stroke="#90ebdb44"
            strokeWidth=".2"
          />
          {points.map(({ m, x, y }) => (
            <line
              key={key(m)}
              x1={from?.x ?? 50}
              y1={from?.y ?? 50}
              x2={x}
              y2={y}
              stroke={
                path.includes(key(m))
                  ? "#7fffd4"
                  : from
                    ? "transparent"
                    : "#aaddff33"
              }
              strokeWidth=".32"
            />
          ))}
        </svg>
        <button className="core9" onClick={tasks} aria-label="Task progress">
          <strong>
            {jobs.filter((m) => m.status === "done").length} / {jobs.length}
          </strong>
          <span className="cut">{name(room)}</span>
        </button>
        {points.map(({ m, x, y }) => (
          <button
            className="star9"
            key={key(m)}
            style={{ left: x + "%", top: y + "%" }}
            onClick={() => choose(m)}
          >
            <Face m={m} />
            <span className="cut">{label(m)}</span>
            {m.member_type === "agent" &&
              jobs.some(
                (job) =>
                  job.status === "claimed" &&
                  recipients(job).includes(m.member_id),
              ) && <span className="signal9">{t("已认领", "Claimed")}</span>}
          </button>
        ))}
      </div>
      {trace ? (
        <p className="cut mapTitle">{trace.body}</p>
      ) : (
        jobs.length > 0 && (
          <button className="mapEvent9" onClick={tasks}>
            <span className="cut">{jobs[0].body}</span>
            <ChevronRight />
          </button>
        )
      )}
    </section>
  );
}

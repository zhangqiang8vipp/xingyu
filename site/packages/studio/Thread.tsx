import { isVirtualRoomId } from "./rooms";
import {
  useState,
  useRef,
  useEffect,
  useLayoutEffect,
  useCallback,
} from "react";
import {
  ArrowUp,
  AtSign,
  BookOpen,
  Reply,
  Orbit,
  X,
  UserRoundPlus,
} from "lucide-react";
import {
  base,
  enc,
  key,
  label,
  type Host,
  type Draft,
  type Page,
  useData,
  errorText,
  sender,
  recipients,
  payload,
} from "./client";
import { MessageActions } from "./MessageActions";
import { Body } from "./Markdown";
import { Face, type T } from "./Panels";
import type {
  ChatMember,
  Conversation,
  ChatMessage,
  AgentProfile,
} from "./types";

export function Thread({
  room,
  host,
  tick,
  refresh,
  t,
  draft,
  edit,
  contact,
  panel,
  trace,
  timeline,
  focus,
  me,
  promoted,
  mini = false,
}: {
  room: Conversation;
  host: Host;
  tick: number;
  refresh: () => void;
  t: T;
  draft: Draft;
  edit: (delta: Partial<Draft>) => void;
  contact: (m: ChatMember) => void;
  panel: (s: string) => void;
  trace: (m: ChatMessage) => void;
  timeline: boolean;
  focus?: ChatMessage;
  me: string;
  promoted: (id: string) => void;
  mini?: boolean;
}) {
  const id = room.id,
    url = base(id) + "/messages";
  const [limit, more] = useState(1),
    [messages, set] = useState<ChatMessage[]>([]),
    [hasMore, has] = useState(false);
  const [error, fail] = useState(""),
    [sendError, warn] = useState(""),
    [busy, wait] = useState(false);
  const feed = useRef<HTMLElement>(null),
    bottom = useRef(true),
    read = useRef(""),
    last = useRef<{ body: string; id: string } | undefined>(undefined);
  const agents = useData<{ data: AgentProfile[] }>(
    host,
    draft.target?.member_type === "agent" ? "/agents?scope=all" : "",
  );
  const agent = agents.data?.data?.find(
    (a) => a.handle === draft.target?.member_id,
  );
  const [loading, load] = useState(true);
  useEffect(() => {
    let live = true;
    async function fetchPages() {
      const found = new Map<string, ChatMessage>();
      let before = "";
      for (let i = 0; i < limit && live; i++) {
        const older = before ? "&before=" + enc(before) : "";
        const page: Page = isVirtualRoomId(id)
          ? await host
              .request<Page & { messages: ChatMessage[] }>(
                "/war-room/activity?room=" +
                  enc(id.slice(5)) +
                  "&limit=60" +
                  older,
              )
              .then((res) => ({ ...res, data: res.messages }))
          : await host.request(url + "?limit=60" + older);
        for (const m of page.data || []) found.set(m.id, m);
        before = page.has_more ? page.next_cursor : "";
        if (!before) break;
      }
      if (live) {
        const list = [...found.values()].reverse();
        set(list);
        has(!!before);
        fail("");
        load(false);
      }
    }
    fetchPages().catch((e) => {
      if (live) {
        fail(errorText(e));
        set([]);
        load(false);
      }
    });
    return () => {
      live = false;
    };
  }, [host, url, id, tick, limit]);
  const latest = messages.at(-1)?.id;
  const mark = useCallback(() => {
    if (
      !latest ||
      !bottom.current ||
      document.hidden ||
      read.current === latest ||
      !document.hasFocus() ||
      !room.unread
    )
      return;
    read.current = latest;
    host
      .request(base(id) + "/read", { message_id: latest })
      .then(refresh, () => {
        read.current = "";
      });
  }, [host, id, latest, refresh, room.unread]);
  const anchor = useRef<{ id: string; top: number } | null>(null);
  useLayoutEffect(() => {
    const el = feed.current;
    if (!el) return;
    if (anchor.current) {
      const item = el.querySelector<HTMLElement>(
        '[data-msg="' + CSS.escape(anchor.current.id) + '"]',
      );
      if (item)
        el.scrollTop += item.getBoundingClientRect().top - anchor.current.top;
      anchor.current = null;
    } else if (bottom.current) el.scrollTop = el.scrollHeight;
    mark();
  }, [messages, timeline, mark]);
  useEffect(() => {
    if (!focus) return;
    const item = feed.current?.querySelector<HTMLElement>(
      '[data-msg="' + CSS.escape(focus.id) + '"]',
    );
    if (item) {
      item.scrollIntoView({ block: "center" });
      item.animate(
        [{ background: "var(--wash)" }, { background: "transparent" }],
        1300,
      );
    }
  }, [focus, loading]);
  async function send() {
    if (!draft.body.trim() || busy) return;
    const body = JSON.stringify(payload(draft, ""));
    if (last.current?.body !== body)
      last.current = { body, id: crypto.randomUUID() };
    wait(true);
    warn("");
    try {
      const destination = isVirtualRoomId(id)
        ? (
            await host.request<{ id: string }>("/conversations", {
              kind: "room",
              room: room.room,
              title: room.title,
              members: room.members.map((m) => ({
                type: m.member_type,
                id: m.member_id,
              })),
            })
          ).id
        : id;
      await host.request(
        base(destination) + "/messages",
        payload(draft, last.current.id),
      );
      if (destination !== id) promoted(destination);
      last.current = undefined;
      edit({
        body: "",
        reply: undefined,
        ref: undefined,
        target: undefined,
        dispatch: false,
        node: "",
        model: "",
      });
      bottom.current = true;
      refresh();
    } catch (err) {
      warn(errorText(err));
    } finally {
      wait(false);
    }
  }
  return (
    <>
      <section
        className="feed"
        ref={feed}
        onScroll={(e) => {
          const el = e.currentTarget;
          bottom.current =
            el.scrollHeight - el.scrollTop - el.clientHeight < 20;
          mark();
        }}
      >
        <div className="thread">
          {room.pinned_body && (
            <div className="item9 cut">
              {t("置顶", "Pinned")} · {room.pinned_body}
            </div>
          )}
          {focus && !loading && !messages.some((m) => m.id === focus.id) && (
            <small>{t("请加载更早的消息", "Load earlier messages")}</small>
          )}
          {hasMore && (
            <button
              onClick={() => {
                const first =
                  feed.current?.querySelector<HTMLElement>("[data-msg]");
                if (first)
                  anchor.current = {
                    id: first.dataset.msg!,
                    top: first.getBoundingClientRect().top,
                  };
                more((n) => n + 1);
              }}
            >
              {t("加载更多", "Load earlier")}
            </button>
          )}
          {error ? (
            <p role="alert">{error}</p>
          ) : (
            !messages.length && (
              <p className="empty9">
                {loading
                  ? t("正在加载…", "Loading…")
                  : t("暂时没有消息", "No messages yet")}
              </p>
            )
          )}
          {messages.map((m) => {
            const author = room.members.find((p) => key(p) === sender(m));
            const who = author
              ? label(author)
              : m.from_agent === "human"
                ? t("未知成员", "Unknown member")
                : m.from_agent;
            const to = recipients(m);
            const task = ["dispatch", "handoff", "question"].includes(m.kind);
            const origin = messages.find((o) => o.id === m.reply_to_id);
            return (
              <div
                key={m.id}
                data-msg={m.id}
                className={"message " + (task ? "receipt" : "")}
              >
                <div className="row post">
                  <button
                    className="plain"
                    disabled={!author || author.member_id === me || mini}
                    onClick={() => author && contact(author)}
                  >
                    <Face m={author} />
                  </button>
                  <div className="grow">
                    <div className="meta row">
                      <b className="cut">{who}</b>
                      <small>
                        {new Date(m.at).toLocaleString([], {
                          month: "numeric",
                          day: "numeric",
                          hour: "2-digit",
                          minute: "2-digit",
                        })}
                      </small>
                      <span className="grow" />
                      {!m.retracted && !mini && !isVirtualRoomId(id) && (
                        <MessageActions
                          {...{ host, room, me, t, refresh }}
                          message={m}
                        />
                      )}
                      {!m.retracted && (
                        <button
                          aria-label="Reply"
                          onClick={() => edit({ reply: m })}
                        >
                          <Reply />
                        </button>
                      )}
                    </div>
                    {!m.retracted && origin && !origin.retracted && (
                      <small className="cut">{origin.body}</small>
                    )}
                    {m.retracted ? (
                      <small>{t("已撤回", "Retracted")}</small>
                    ) : (
                      <>
                        {to.length > 0 && (
                          <small>
                            → {to.join(", ")} {m.target_node} {m.model}
                          </small>
                        )}
                        {timeline ? (
                          <p className="cut">{m.body}</p>
                        ) : (
                          <Body text={m.body} />
                        )}
                        {m.references?.map((r, i) => (
                          <small key={i}>{r}</small>
                        ))}
                        {(task || to.length > 0) && (
                          <div className="row">
                            <small>
                              {m.kind === "dispatch"
                                ? t("派发", "Dispatch")
                                : m.kind === "question"
                                  ? t("提问", "Question")
                                  : m.kind === "handoff"
                                    ? t("交接", "Handoff")
                                    : m.kind}{" "}
                              {task &&
                                (m.status === "done"
                                  ? t("已完成", "Done")
                                  : m.status === "claimed"
                                    ? t("已认领", "Claimed")
                                    : t("待处理", "Open"))}{" "}
                              {m.claimed_by_node}
                            </small>
                            {!mini &&
                              author &&
                              to.length > 0 &&
                              to.length <= 6 &&
                              to.every((a) =>
                                room.members.some(
                                  (p) => key(p) === "agent:" + a,
                                ),
                              ) && (
                                <button onClick={() => trace(m)}>
                                  <Orbit />
                                  {t("星图追踪", "Trace")}
                                </button>
                              )}
                          </div>
                        )}
                      </>
                    )}
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      </section>
      <footer>
        <div className="composer">
          {sendError && (
            <p role="alert">
              {sendError}
              <button onClick={() => warn("")}>
                <X />
              </button>
            </p>
          )}
          <div className="chips">
            {draft.reply && (
              <button onClick={() => edit({ reply: undefined })}>
                <Reply />
                <span className="cut">{draft.reply.body}</span>
                <X />
              </button>
            )}
            {draft.ref && (
              <button onClick={() => edit({ ref: undefined })}>
                <span className="cut">{draft.ref}</span>
                <X />
              </button>
            )}
            {draft.target && (
              <button
                onClick={() =>
                  edit({
                    target: undefined,
                    node: "",
                    model: "",
                    dispatch: false,
                  })
                }
              >
                @{label(draft.target)}
                <X />
              </button>
            )}
            {draft.target?.member_type === "agent" && (
              <>
                <select
                  aria-label="Device"
                  value={draft.node || ""}
                  onChange={(e) => edit({ node: e.target.value })}
                >
                  <option value="">{t("自动选择设备", "Auto node")}</option>
                  {agent?.nodes?.map((n) => (
                    <option key={n}>{n}</option>
                  ))}
                </select>
                <input
                  style={{ width: 112 }}
                  placeholder={t("默认模型", "Default model")}
                  value={draft.model || ""}
                  onChange={(e) => edit({ model: e.target.value })}
                />
                <label>
                  <input
                    type="checkbox"
                    checked={!!draft.dispatch}
                    onChange={(e) => edit({ dispatch: e.target.checked })}
                  />
                  {t("派发任务", "Dispatch")}
                </label>
              </>
            )}
          </div>
          <textarea
            rows={mini ? 1 : 2}
            disabled={busy}
            value={draft.body}
            placeholder={
              mini
                ? t("私聊…", "Direct message…")
                : t(
                    "发送消息，输入 @ 邀请成员或 Agent…",
                    "Message the studio, @ to invite people or agents…",
                  )
            }
            onChange={(e) => {
              const body = e.target.value;
              if (!mini && /[@＠]$/.test(body)) {
                edit({ body: body.slice(0, -1) });
                panel("mention");
              } else edit({ body });
            }}
            onKeyDown={(e) => {
              if (
                e.key === "Enter" &&
                !e.shiftKey &&
                !e.nativeEvent.isComposing
              ) {
                e.preventDefault();
                void send();
              }
            }}
          />
          <div className="row tools">
            {!mini && (
              <>
                <button aria-label="Mention" onClick={() => panel("mention")}>
                  <AtSign />
                </button>
                <button aria-label="Library" onClick={() => panel("docs")}>
                  <BookOpen />
                </button>
              </>
            )}
            <span className="grow" />
            {!mini && (
              <button className="invite" onClick={() => panel("mention")}>
                <UserRoundPlus />
                {t("邀请协作", "Invite")}
              </button>
            )}
            <button
              className="primary send"
              aria-label="Send"
              disabled={busy || !draft.body.trim()}
              onClick={send}
            >
              <ArrowUp />
            </button>
          </div>
        </div>
      </footer>
    </>
  );
}

import type { EditDraft } from "./PublishingDesk";
import { ToolWorkspace } from "./ToolWorkspace";
import { ApprovalToast } from "./ApprovalToast";
import { Settings } from "./Settings";
import { LayoutGrid, Settings2 } from "lucide-react";
import { isVirtualRoomId } from "./rooms";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import {
  Search,
  SquarePen,
  Layers,
  MessageSquare,
  CheckCheck,
  BookOpen,
  Users,
  Plus,
  PanelLeft,
  Sun,
  Moon,
  ChevronDown,
  History,
  Palette,
  PanelRight,
  ChevronRight,
  Maximize2,
  Minimize2,
  X,
  ArrowUpRight,
} from "lucide-react";
import {
  type Host,
  type Draft,
  type Page,
  type Account,
  base,
  key,
  name,
  useData,
  useRooms,
  useSync,
  errorText,
} from "./client";
import type { ChatMember, ChatMessage, Conversation } from "./types";
import { Tasks, Library, Changes, Picker, Atlas, Face } from "./Panels";
import { Thread } from "./Thread";
import baseCss from "./style.css?inline";
import theme from "./v9.css?inline";
import live from "./live.css?inline";
import jade from "./jade.webp";
import iris from "./iris.webp";
import sun from "./sun.webp";
import rose from "./rose.webp";

// Vinext can return static image metadata, whereas Vite returns a URL.
function imageUrl(asset: string | { src: string }) {
  return typeof asset === "string" ? asset : asset.src;
}
const skins = {
  jade: imageUrl(jade),
  iris: imageUrl(iris),
  sun: imageUrl(sun),
  rose: imageUrl(rose),
};
type Props = {
  host: Host;
  english?: boolean;
  route?: string;
  navigate?: (tool: string) => void;
};
export default function Studio(props: Props) {
  const container = useRef<HTMLDivElement>(null);
  const [root, set] = useState<ShadowRoot>();
  useEffect(() => {
    const el = container.current!;
    set(el.shadowRoot || el.attachShadow({ mode: "open" }));
  }, []);
  return (
    <div
      ref={container}
      data-xingyu-v9=""
      style={{ position: "fixed", inset: 0, zIndex: 1000 }}
    >
      {root &&
        createPortal(
          <>
            <style>{baseCss + theme + live}</style>
            <Session {...props} />
          </>,
          root,
        )}
    </div>
  );
}
function Session(props: Props) {
  const { host } = props;
  const [attempt, retry] = useState(0);
  const { data, error } = useData<Account>(host, "/me", attempt);
  if (!data)
    return (
      <div className="app empty9">
        {error || "XINGYU"}
        <button onClick={() => retry((n) => n + 1)}>重试</button>
        <button onClick={host.legacy}>返回原版</button>
      </div>
    );
  return (
    <Workspace {...props} account={data} key={data.TenantID + data.ActorID} />
  );
}

function Workspace({
  host,
  account,
  english,
  route,
  navigate,
}: Props & { account: Account }) {
  const me = account.OnBehalfOfID || account.ActorID;
  const { tick, refresh } = useSync(host);
  const { rooms, initial, error, more, hasMore } = useRooms(host, tick);
  const [edits, setEdits] = useState<Record<string, EditDraft>>({});
  const [localTool, setLocalTool] = useState("");
  const tool = route ?? localTool;
  const openTool = navigate ?? setLocalTool;
  const [selected, select] = useState(""),
    [small, S] = useState(innerWidth < 1130),
    [left, L] = useState(false);
  const [modal, M] = useState(""),
    [side, B] = useState(innerWidth < 1130 ? "" : "tasks"),
    [big, G] = useState(false),
    [timeline, V] = useState(false);
  const [map, A] = useState(false),
    [trace, R] = useState<ChatMessage>(),
    [focus, F] = useState<ChatMessage>();
  const [quick, Q] = useState(""),
    [failure, fail] = useState(""),
    [drafts, D] = useState<Record<string, Draft>>({});
  const [dark, darkMode] = useState(localStorage.getItem("xy9.dark") === "1"),
    [en, E] = useState(
      localStorage.getItem("xy9.lang")
        ? localStorage.getItem("xy9.lang") === "en"
        : !!english,
    );
  const [still, reduce] = useState(
    localStorage.getItem("xy9.still") === "1" ||
      matchMedia("(prefers-reduced-motion: reduce)").matches,
  );
  const [hue, H] = useState<keyof typeof skins>(() => {
    const v = localStorage.getItem("xy9.palette");
    return v === "iris" || v === "sun" || v === "rose" ? v : "jade";
  });
  const current = useRef("");
  const id = selected || initial;
  useEffect(() => {
    current.current = id;
  }, [id]);
  const extra = useData<{ data: Conversation }>(
    host,
    id && !rooms.some((c) => c.id === id) ? base(id) : "",
    tick,
  );
  const room = rooms.find((c) => c.id === id) || extra.data?.data;
  const dm = useData<{ data: Conversation }>(
    host,
    quick ? base(quick) : "",
    tick,
  );
  const tasks = useData<Page>(
    host,
    room && !isVirtualRoomId(id) ? base(id) + "/tasks" : "",
    tick,
  );
  const activity = useData<Page & { messages: ChatMessage[] }>(
    host,
    room && isVirtualRoomId(id)
      ? "/war-room/activity?room=" +
          encodeURIComponent(room.room) +
          "&limit=100"
      : "",
    tick,
  );
  const taskPage = activity.data
    ? {
        ...activity.data,
        data: (activity.data.messages || []).filter(
          (m) =>
            !m.retracted &&
            ["dispatch", "handoff", "question"].includes(m.kind),
        ),
      }
    : tasks.data;
  const jobs = taskPage?.data || [];
  const t = (cn: string, eng: string) => (en ? eng : cn);
  const tabs: Record<string, string> = {
    tasks: t("任务", "Tasks"),
    ...(host.diff ? { diff: t("变更", "Diff") } : {}),
    docs: t("知识", "Docs"),
  };
  const titles: Record<string, string> = {
    group: t("新建工作室", "New studio"),
    directory: t("通讯录 · 发起私聊", "Directory · Direct message"),
    mention: t("选择协作者", "Choose collaborator"),
    members: t("会话成员", "Members"),
    search: t("搜索", "Search"),
    theme: t("外观", "Appearance"),
    tools: t("全部功能", "All tools"),
    settings: t("会话设置", "Conversation settings"),
  };
  function inspect(tab: string) {
    G(false);
    B(tab);
    A(false);
    M("");
    L(false);
  }
  function jump(next: string) {
    select(next);
    Q("");
    M("");
    L(false);
    A(false);
    G(false);
    V(false);
    F(undefined);
    fail("");
    if (small) B("");
  }
  function panel(v: string) {
    if (v === "docs") inspect(v);
    else {
      Q("");
      M(v);
      L(false);
      fail("");
    }
  }
  function atlas(m?: ChatMessage) {
    R(m);
    A(true);
    L(false);
    G(false);
  }
  function edit(cid: string, delta: Partial<Draft>) {
    D((prev) => ({
      ...prev,
      [cid]: { ...(prev[cid] || { body: "" }), ...delta },
    }));
  }
  const creating = useRef(false);
  async function create(title: string, people: ChatMember[], peek = false) {
    if (creating.current) return;
    creating.current = true;
    fail("");
    try {
      const member = people[0];
      const existing =
        !title &&
        rooms.find(
          (c) =>
            c.kind === "dm" && c.members.some((p) => key(p) === key(member)),
        );
      const result =
        existing ||
        (await host.request<{ id: string }>("/conversations", {
          kind: title ? "group" : "dm",
          title,
          members: people.map((p) => ({
            type: p.member_type,
            id: p.member_id,
          })),
        }));
      M("");
      refresh();
      if (peek && result.id !== id) Q(result.id);
      else jump(result.id);
    } catch (e) {
      fail(errorText(e));
    } finally {
      creating.current = false;
    }
  }
  function contact(m: ChatMember) {
    if (m.member_id !== me) void create("", [m], true);
  }
  useEffect(() => {
    const resize = () => S(innerWidth < 1130);
    function keys(e: KeyboardEvent) {
      if (tool) return;
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        e.stopPropagation();
        Q("");
        M("search");
        L(false);
        fail("");
      }
      if (e.key === "Escape") {
        if (modal) M("");
        else if (quick) Q("");
        else if (map) A(false);
        else if (left) L(false);
        else inspect("");
      }
    }
    window.addEventListener("resize", resize);
    window.addEventListener("keydown", keys, true);
    return () => {
      window.removeEventListener("resize", resize);
      window.removeEventListener("keydown", keys, true);
    };
  }, [modal, quick, map, left, tool]);
  useEffect(() => {
    localStorage.setItem("xy9.dark", dark ? "1" : "0");
    localStorage.setItem("xy9.lang", en ? "en" : "zh");
    localStorage.setItem("xy9.palette", hue);
    localStorage.setItem("xy9.still", still ? "1" : "0");
  }, [dark, en, hue, still]);
  function list(studio: boolean) {
    return rooms
      .filter((c) => (c.kind !== "dm") === studio)
      .map((c) => (
        <button
          key={c.id}
          className={"line " + (c.id === id ? "current" : "")}
          onClick={() => jump(c.id)}
        >
          {studio ? <Layers /> : <MessageSquare />}
          <span className="cut grow">{name(c)}</span>
          {c.unread > 0 && <em>{c.unread}</em>}
        </button>
      ));
  }
  function thread(c: Conversation, mini = false) {
    return (
      <Thread
        key={c.id}
        {...{ host, tick, refresh, t, panel, me, mini }}
        contact={contact}
        room={c}
        timeline={!mini && timeline}
        focus={mini ? undefined : focus}
        trace={atlas}
        promoted={(next) => {
          if (current.current === c.id) select(next);
        }}
        draft={drafts[c.id] || { body: "" }}
        edit={(d) => edit(c.id, d)}
      />
    );
  }
  const toggleLang = () => E(!en);
  const show = !!side && !map;
  return (
    <div
      className={[
        "app chat",
        dark && "dark",
        still && "still",
        map && "atlasOn",
        left && "toggle",
        show && "withBench",
        show && small && "floating",
        big && "enlarged",
      ]
        .filter(Boolean)
        .join(" ")}
      data-theme={hue}
    >
      {left && small && <button className="scrim" onClick={() => L(false)} />}
      <aside className="side">
        <div className="brand row">
          <svg className="mark" viewBox="0 0 40 40" fill="currentColor">
            <path d="M2 6h10l10 14-10 14H2l10-14zM20 14l6-8h11L25 21zM20 26l5-7 12 15H26z" />
            <circle cx="34" cy="20" r="3.3" />
          </svg>
          <strong className="grow">XINGYU</strong>
          <button aria-label="Toggle sidebar" onClick={() => L(!left)}>
            <PanelLeft />
          </button>
        </div>
        <div className="row">
          <button className="field grow" onClick={() => panel("search")}>
            <Search />
            <span className="grow">{t("搜索", "Search")}</span>
            <kbd>Ctrl K</kbd>
          </button>
          <button aria-label="New chat" onClick={() => panel("directory")}>
            <SquarePen />
          </button>
        </div>
        <div className="sideScroll">
          <div className="links">
            <button className="line" onClick={() => inspect("tasks")}>
              <CheckCheck />
              <span className="grow">{t("任务中心", "Tasks")}</span>
              <em>{jobs.length}</em>
            </button>
            <button className="line" onClick={() => inspect("docs")}>
              <BookOpen />
              {t("知识空间", "Library")}
            </button>
            <button className="line" onClick={() => panel("directory")}>
              <Users />
              {t("通讯录", "Directory")}
            </button>
          </div>
          <div className="section row">
            <span className="grow">{t("工作室", "Studios")}</span>
            <button aria-label="New studio" onClick={() => panel("group")}>
              <Plus />
            </button>
          </div>
          {list(true)}
          <div className="section row">
            <span className="grow">{t("最近会话", "Recent")}</span>
            <button onClick={() => panel("search")}>
              <Search />
            </button>
          </div>
          {list(false)}
          {hasMore && <button onClick={more}>{t("加载更多", "More")}</button>}
        </div>
        <button
          className="line"
          aria-label="All tools"
          onClick={() => panel("tools")}
        >
          <LayoutGrid />
          {t("全部功能", "All tools")}
        </button>
        <div className="user row">
          <Face />
          <span className="grow cut">
            <b>{account.display_name || account.handle || t("我", "Me")}</b>
            <small>XINGYU · V9</small>
          </span>
          <button onClick={toggleLang}>{en ? "中" : "EN"}</button>
          <button aria-label="Dark" onClick={() => darkMode(!dark)}>
            {dark ? <Sun /> : <Moon />}
          </button>
        </div>
      </aside>
      <main>
        <header className="row">
          <button
            className="openSide"
            aria-label="Open sidebar"
            onClick={() => L(!left)}
          >
            <PanelLeft />
          </button>
          <button className="title" onClick={() => panel("search")}>
            <h3 className="cut">{room ? name(room) : "XINGYU"}</h3>
            <ChevronDown />
          </button>
          <span className="grow" />
          <nav>
            <button
              className={!timeline ? "active" : ""}
              onClick={() => V(false)}
            >
              <MessageSquare />
              {t("会话", "Chat")}
            </button>
            <button
              className={timeline ? "active" : ""}
              onClick={() => V(true)}
            >
              <History />
              {t("时间线", "Timeline")}
            </button>
          </nav>
          <div className="headActions row">
            {room && (
              <button
                aria-label="Conversation settings"
                title={titles.settings}
                onClick={() => panel("settings")}
              >
                <Settings2 />
              </button>
            )}
            <button
              aria-label="Appearance"
              className="look"
              onClick={() => panel("theme")}
            >
              <Palette />
            </button>
            {!show && !map && (
              <button aria-label="Inspector" onClick={() => inspect("tasks")}>
                <PanelRight />
              </button>
            )}
          </div>
        </header>
        {(error || extra.error || failure) && !modal && (
          <p role="alert">
            {error || extra.error || failure}
            <button onClick={refresh}>{t("重试", "Retry")}</button>
          </p>
        )}
        {room ? (
          <>
            <div className="metrics row">
              <button
                className="launch9"
                aria-label="Switch map"
                onClick={() => (map ? A(false) : atlas())}
              >
                <img alt="" src={skins[hue]} />
                <b>
                  {map ? t("收起星图", "Hide map") : t("协作星图", "Star map")}
                </b>
                <ChevronRight />
              </button>
              <button className="running9" onClick={() => inspect("tasks")}>
                <b>
                  {jobs.filter((m) => m.status !== "done").length}{" "}
                  {t("项待办", "open tasks")}
                </b>
              </button>
              <span className="grow" />
              <button className="people" onClick={() => panel("members")}>
                {room.members.slice(0, 3).map((m) => (
                  <Face key={key(m)} m={m} size={24} />
                ))}
                <span>{room.members.length}</span>
              </button>
            </div>
            {thread(room)}
          </>
        ) : (
          <div className="empty9">
            <button onClick={() => panel("group")}>
              <Plus />
              {t("新建工作室", "New studio")}
            </button>
            <button onClick={host.legacy}>{t("返回原版", "Classic")}</button>
          </div>
        )}
      </main>
      {map && room && (
        <Atlas
          key={trace?.id || id}
          room={room}
          trace={trace}
          jobs={jobs}
          tasks={() => inspect("tasks")}
          choose={contact}
          close={() => A(false)}
          t={t}
        />
      )}
      {show && (
        <div className="rack">
          <aside className="bench">
            <div className="row tabs">
              {Object.entries(tabs).map(([k, v]) => (
                <button
                  key={k}
                  className={side === k ? "sel" : ""}
                  onClick={() => B(k)}
                >
                  {v}
                </button>
              ))}
              <span className="grow" />
              <button aria-label="Expand" onClick={() => G(!big)}>
                {big ? <Minimize2 /> : <Maximize2 />}
              </button>
              <button aria-label="Close inspector" onClick={() => inspect("")}>
                <X />
              </button>
            </div>
            <div className="benchScroll">
              {side === "tasks" && activity.error && (
                <small>{activity.error}</small>
              )}
              {side === "tasks" &&
                (tasks.error ||
                  (taskPage && (
                    <Tasks
                      key={id}
                      tasks={taskPage}
                      {...{ host, id, tick, refresh, t }}
                      locate={(m) => {
                        V(false);
                        F({ ...m });
                        if (big || small) inspect("");
                      }}
                    />
                  )))}
              {side === "docs" && (
                <Library
                  host={host}
                  t={t}
                  cite={(ref) => {
                    if (room) edit(id, { ref });
                    if (big || small) inspect("");
                  }}
                />
              )}
              {side === "diff" && room && (
                <Changes key={id} host={host} room={room.room} t={t} />
              )}
            </div>
          </aside>
        </div>
      )}
      {tool &&
        createPortal(
          <ToolWorkspace
            drafts={edits}
            updateDraft={(key, value) =>
              setEdits((prev) => {
                const next = { ...prev };
                if (value) next[key] = value;
                else delete next[key];
                return next;
              })
            }
            {...{ host, tool, id, dark, en, still }}
            image={skins[hue]}
            change={(next) => {
              openTool(next);
              if (!next) refresh();
            }}
          />,
          document.body,
        )}
      {(modal || quick) && (
        <div
          className="shade9"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget) {
              M("");
              Q("");
            }
          }}
        >
          <div
            className={"dialog9 " + (quick ? "mini9" : "")}
            role="dialog"
            aria-modal="true"
          >
            <div className="row">
              <h3 className="grow cut">
                {quick
                  ? dm.data
                    ? name(dm.data.data)
                    : t("私聊", "Direct message")
                  : titles[modal]}
              </h3>
              {quick && (
                <button aria-label="Open chat" onClick={() => jump(quick)}>
                  <ArrowUpRight />
                </button>
              )}
              <button
                aria-label="Close"
                onClick={() => {
                  M("");
                  Q("");
                }}
              >
                <X />
              </button>
            </div>
            {failure && <p role="alert">{failure}</p>}
            {quick ? (
              dm.error || (dm.data && thread(dm.data.data, true))
            ) : modal === "tools" ? (
              <>
                <div className="tools9">
                  {host.tools?.map(([k, cn, eng]) => (
                    <button
                      key={k}
                      data-tool={k}
                      onClick={() => {
                        openTool(k);
                        M("");
                      }}
                    >
                      {t(cn, eng)}
                    </button>
                  ))}
                </div>
                <button onClick={host.legacy}>
                  <ArrowUpRight />
                  {t("原版工作台", "Classic workspace")}
                </button>
              </>
            ) : modal === "settings" && room ? (
              <Settings
                {...{ room, host, refresh, t, me }}
                advanced={() => {
                  openTool("chat");
                  M("");
                }}
                close={() => M("")}
                removed={() => {
                  jump(rooms.find((c) => c.id !== id)?.id || "");
                  refresh();
                }}
              />
            ) : modal === "theme" ? (
              <>
                <div className="row">
                  {Object.entries(skins).map(([k, src]) => (
                    <button
                      key={k}
                      aria-label={k}
                      onClick={() => H(k as keyof typeof skins)}
                    >
                      <img alt="" width="50" src={src} />
                    </button>
                  ))}
                </div>
                <button onClick={() => darkMode(!dark)}>
                  {dark ? t("浅色", "Light") : t("深色", "Dark")}
                </button>
                <button onClick={() => reduce(!still)}>
                  {still
                    ? t("开启动效", "Enable motion")
                    : t("减少动效", "Reduce motion")}
                </button>
                <button onClick={toggleLang}>{en ? "中文" : "English"}</button>
              </>
            ) : (
              <Picker
                key={modal}
                {...{ host, room, t, me, create }}
                mode={modal}
                open={jump}
                choose={(m) => {
                  if (modal === "mention") {
                    edit(id, {
                      target: m,
                      node: "",
                      model: "",
                      dispatch: false,
                    });
                    M("");
                  } else if (modal === "directory") void create("", [m]);
                  else contact(m);
                }}
              />
            )}
          </div>
        </div>
      )}
      <ApprovalToast
        host={host}
        rooms={rooms}
        tick={tick}
        refresh={refresh}
        openConversation={(cid) => {
          select(cid);
          inspect("tasks");
        }}
        t={t}
      />
    </div>
  );
}

import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { useRegisterAskContext } from "../global-ask/context-bus";
import { studioUrl, type StudioProps } from "../studio-kit";
import { AgentIcon } from "./agent-icons";
import {
  claimRoomMessage,
  distillDecisionToMemory,
  fetchMyTenants,
  fetchOlderActivity,
  inviteRoomMember,
  isAddressedTo,
  leaseResource,
  markRoomRead,
  postMessage,
  recipientNames,
  rewindRoom,
  switchTenant,
  time,
  useRoom,
  type HumanDispatch,
  type HumanPresence,
  type Lease,
  type LiveAgentStream,
  type Message,
  type Post,
  type RewindMode,
  type Snapshot,
  type TenantSummary,
} from "./api";
import ChoiceCard from "./choice-card";
import CommandDeck from "./command-deck";
import Composer, { type ConsoleTarget } from "./composer";
import DiffViewer, { parseUnifiedDiff, type ParsedDiffFile } from "../diff-viewer";
import { demoRoomSnapshot } from "./demo";
import DeleteRoomDialog from "./delete-room-dialog";
import DispatchBoard from "./dispatch-board";
import ExecutionCard, { LiveStreamPanel } from "./execution-card";
import FlowGraph from "./flow-graph";
import {
  buildAgentFleet,
  buildXingyuOpenCommand,
  parseRelayTelemetry,
  type DiffFileStat,
} from "./protocol";
import RewindDialog, { type RewindDialogTarget } from "./rewind-dialog";
import RoomPeoplePanel from "./room-people";
import Topology from "./topology";
import "./rooms.css";
import "./command-deck.css";
import "./room-people.css";

function findLiveStreamForMsg(msg: Message, streams?: LiveAgentStream[]): LiveAgentStream | undefined {
  if (!streams?.length || msg.retracted) return undefined;
  if (msg.kind !== "handoff" && msg.kind !== "dispatch" && msg.kind !== "status") return undefined;
  if (msg.status === "done") return undefined;
  const msgRoom = msg.room.toLowerCase();
  const msgFrom = (msg.from_agent || "").toLowerCase();
  const msgSess = (msg.session || "").toLowerCase();
  return streams.find(st => {
    if (st.room.toLowerCase() !== msgRoom) return false;
    if (st.reply_to_id && st.reply_to_id === msg.id) return true;
    const ag = st.agent.toLowerCase();
    if (!isAddressedTo(msg, ag) && msgFrom !== ag) return false;
    return !msgSess || msgSess === (st.session || "default").toLowerCase();
  });
}

// 同一次确认和唤醒在对话里合并为一条，保留派单入口和被排除的方案，决策档案不变。
function conversationTurns(messages: Message[]) {
  const pairKey = (m: Message) => JSON.stringify([m.reply_to_id,m.room,m.session,m.from_agent,m.to_agent,m.to_agents?.join(","),m.body]);
  const decisions = new Map<string, Message>();
  for (const m of messages) {
    if (m.kind === "decision" && m.reply_to_id && !m.retracted) decisions.set(pairKey(m),m);
  }
  if (!decisions.size) return messages;
  const merged = new Set<string>();
  const turns = messages.map(m => {
    if (m.kind !== "dispatch" || !m.reply_to_id || m.retracted) return m;
    const decision = decisions.get(pairKey(m));
    if (!decision || merged.has(decision.id)) return m;
    merged.add(decision.id);
    return { ...m, rejected_alternatives: decision.rejected_alternatives ?? m.rejected_alternatives };
  });
  return turns.filter(m => !merged.has(m.id));
}

function isRedundantHandoff(msg: Message, all: Message[], streams?: LiveAgentStream[]): boolean {
  if (msg.kind !== "handoff" || msg.retracted) return false;
  if (findLiveStreamForMsg(msg, streams)) return false;
  if (msg.status === "done") return true;
  const target = (msg.to_agent || "").toLowerCase();
  if (!target) return false;
  const mRoom = msg.room.toLowerCase();
  const mSess = (msg.session || "").toLowerCase();
  const mTs = Date.parse(msg.at);
  return all.some(
    other =>
      !other.retracted &&
      other.id !== msg.id &&
      other.room.toLowerCase() === mRoom &&
      (other.session || "").toLowerCase() === mSess &&
      (other.from_agent || "").toLowerCase() === target &&
      (other.kind === "result" || other.kind === "question" || other.kind === "decision") &&
      Date.parse(other.at) >= mTs,
  );
}

function LiveRooms({
  room,
  onData,
}: {
  room: string;
  onData: (s: { data?: Snapshot; rooms: string[]; failure: string; live: boolean; refresh: () => void }) => void;
}) {
  const { data, failure, live, rooms, refresh } = useRoom(room);
  useEffect(() => {
    onData({ data, failure, live, rooms, refresh });
  }, [data, failure, live, rooms, refresh, onData]);
  return null;
}

function ttlMins(expiresAt: string) {
  return Math.max(0, Math.round((Date.parse(expiresAt) - Date.now()) / 60000));
}

function ttlLeft(expiresAt: string, zh: boolean) {
  const mins = ttlMins(expiresAt);
  return zh ? `${mins}m` : `${mins}m`;
}

export default function Rooms(props: StudioProps) {
  const {
    demo,
    locale: { lang, t },
  } = props;
  const zh = lang === "zh";

  const [room, setRoom] = useState("");
  const [stage, setStage] = useState<"desk" | "timeline" | "lanes" | "decisions">("timeline");
  const [selectedAgent, setSelectedAgent] = useState("");
  const [selectedNode, setSelectedNode] = useState("");
  const [selectedSession, setSelectedSession] = useState("");
  const [roomSearchOpen, setRoomSearchOpen] = useState(false);
  const [roomSearchQuery, setRoomSearchQuery] = useState("");
  const [cliFilter, setCliFilter] = useState("");
  const [stepCursorState, setStepCursorState] = useState<{ agent: string; value: number }>({ agent: "", value: -1 });
  const [freePromptState, setFreePromptState] = useState<{ agent: string; value: boolean }>({ agent: "", value: false });

  // Four-layer folding state: Top Graph, Left Mini-Rail, Right Inspector, Timeline/Lane Folding
  const [graphExpanded, setGraphExpanded] = useState(false);
  const [leftCollapsed, setLeftCollapsed] = useState(false);
  const [showRail, setShowRail] = useState(false);
  // Command cockpit fullscreen (CSS fixed overlay — keeps portals/menus inside the same DOM tree)
  const [fullscreen, setFullscreen] = useState(false);
  const [peopleOpen, setPeopleOpen] = useState(false);
  const toggleFullscreen = useCallback(() => setFullscreen(v => !v), []);

  // 一个账号可加入多个组织：顶部切换器只在账号属于多个组织/项目时出现。
  const demoTenants = useMemo<TenantSummary[]>(
    () => [
      { id: "ten-xingyu-studio", slug: "xingyu", name: zh ? "星屿工作室" : "Xingyu Studio", tenant_type: "organization", role: "owner", current: true },
      { id: "ten-xingyu-oss", slug: "xingyu-oss", name: zh ? "星屿 · 开源社区" : "Xingyu OSS", tenant_type: "organization", role: "member", current: false },
    ],
    [zh],
  );
  const [liveTenants, setLiveTenants] = useState<TenantSummary[]>([]);
  const [demoTenantId, setDemoTenantId] = useState("ten-xingyu-studio");
  const tenants = useMemo<TenantSummary[]>(() => {
    if (!demo) return liveTenants;
    return demoTenants.map(item => ({ ...item, current: item.id === demoTenantId }));
  }, [demo, demoTenants, liveTenants, demoTenantId]);
  useEffect(() => {
    try {
      window.sessionStorage.removeItem("xingyu-tenant-notice");
    } catch {
      /* ignore */
    }
  }, []);
  useEffect(() => {
    if (demo) return;
    let alive = true;
    void fetchMyTenants()
      .then(res => {
        if (alive) setLiveTenants(res.tenants ?? []);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [demo]);
  const [inspectorTab, setInspectorTab] = useState<"diff" | "locks" | "env">("diff");
  const [diffOverlayOpen, setDiffOverlayOpen] = useState(false);
  const canvasRef = useRef<HTMLDivElement>(null);
  const [feedAllFolded, setFeedAllFolded] = useState(false);

  useEffect(() => {
    document.body.dataset.xingyuRooms = "true";
    return () => {
      delete document.body.dataset.xingyuRooms;
    };
  }, []);

  const [consoleTarget, setConsoleTarget] = useState<ConsoleTarget>();
  const [copiedCmd, setCopiedCmd] = useState("");
  const [notice, setNotice] = useState(() => {
    try {
      return window.sessionStorage.getItem("xingyu-tenant-notice") || "";
    } catch {
      return "";
    }
  });
  const [offline, setOffline] = useState(false);

  const [addingLease, setAddingLease] = useState(false);
  const [leasePath, setLeasePath] = useState("");
  const [leaseAgent, setLeaseAgent] = useState("human");
  const [leaseNote, setLeaseNote] = useState("");
  const [leaseBusy, setLeaseBusy] = useState(false);
  const [rewindTarget, setRewindTarget] = useState<RewindDialogTarget>();
  const [rewindBusy, setRewindBusy] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);

  const demoScope = `${lang}:${room}`;
  const [demoBundle, setDemoBundle] = useState<{ scope: string; snap: Snapshot }>(() => ({
    scope: demoScope,
    snap: demoRoomSnapshot(lang, room),
  }));
  const [liveState, setLiveState] = useState<{
    data?: Snapshot;
    rooms: string[];
    failure: string;
    live: boolean;
    refresh: () => void;
  }>({
    rooms: [],
    failure: "",
    live: false,
    refresh: () => {},
  });

  const demoState = demoBundle.scope === demoScope ? demoBundle.snap : demoRoomSnapshot(lang, room);
  const setDemoState = useCallback(
    (updater: Snapshot | ((prev: Snapshot) => Snapshot)) => {
      setDemoBundle(prev => {
        const base = prev.scope === demoScope ? prev.snap : demoRoomSnapshot(lang, room);
        return {
          scope: demoScope,
          snap: typeof updater === "function" ? updater(base) : updater,
        };
      });
    },
    [demoScope, lang, room],
  );

  useEffect(() => {
    const sync = () => setOffline(!navigator.onLine);
    sync();
    window.addEventListener("online", sync);
    window.addEventListener("offline", sync);
    return () => {
      window.removeEventListener("online", sync);
      window.removeEventListener("offline", sync);
    };
  }, []);

  const snapshot = demo ? demoState : liveState.data;
  const [olderMessages, setOlderMessages] = useState<Record<string, Message[]>>({});
  const [olderCursors, setOlderCursors] = useState<Record<string, string>>({});
  const [olderHasMore, setOlderHasMore] = useState<Record<string, boolean>>({});
  const [olderBusy, setOlderBusy] = useState(false);
  const markedReadRef = useRef<Record<string, string>>({});
  const data = useMemo(() => {
    if (!snapshot) return snapshot;
    const extra = room ? olderMessages[room] : undefined;
    let merged = snapshot.messages;
    if (extra && extra.length) {
      const byId = new Map<string, Message>();
      for (const msg of [...snapshot.messages, ...extra]) byId.set(msg.id, msg);
      merged = [...byId.values()].sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
    }
    const hasMore = room && olderHasMore[room] !== undefined ? olderHasMore[room] : snapshot.has_more;
    return { ...snapshot, messages: conversationTurns(merged), has_more: hasMore };
  }, [snapshot, room, olderMessages, olderHasMore]);
  const latestMessageId = snapshot?.messages?.[0]?.id;
  useEffect(() => {
    if (demo || !room || !latestMessageId) return;
    if (markedReadRef.current[room] === latestMessageId) return;
    markedReadRef.current[room] = latestMessageId;
    void markRoomRead(room, latestMessageId)
      .then(() => {
        setLiveState(prev =>
          prev.data && prev.data.room === room
            ? {
                ...prev,
                data: {
                  ...prev.data,
                  unread: { ...(prev.data.unread ?? {}), [room]: 0 },
                  unread_directed: { ...(prev.data.unread_directed ?? {}), [room]: 0 },
                },
              }
            : prev,
        );
      })
      .catch(() => {});
  }, [demo, room, latestMessageId]);
  const loadOlderMessages = useCallback(async () => {
    if (!room || !data || olderBusy) return;
    const sorted = [...data.messages].sort((a, b) => Date.parse(a.at) - Date.parse(b.at));
    const before = olderCursors[room] || data.next_cursor || sorted[0]?.id || "";
    if (!before) return;
    setOlderBusy(true);
    try {
      const res = await fetchOlderActivity(room, before);
      setOlderMessages(prev => ({ ...prev, [room]: [...(prev[room] ?? []), ...(res.messages ?? [])] }));
      setOlderCursors(prev => ({ ...prev, [room]: res.next_cursor || "" }));
      setOlderHasMore(prev => ({ ...prev, [room]: Boolean(res.has_more) }));
    } catch {
      /* keep current page on transient failure */
    } finally {
      setOlderBusy(false);
    }
  }, [room, data, olderBusy, olderCursors]);
  const rooms = demo ? demoState.rooms : liveState.rooms;
  const deleteProject = useMemo(() => {
    const map = data?.room_projects;
    if (!room || !map) return undefined;
    if (map[room]) return map[room];
    const key = Object.keys(map).find(k => k.toLowerCase() === room.toLowerCase());
    return key ? map[key] : undefined;
  }, [data?.room_projects, room]);
  const failure = demo ? "" : liveState.failure;
  const liveConnected = demo ? true : liveState.live;
  const refresh = demo ? () => setDemoState(demoRoomSnapshot(lang, room)) : liveState.refresh;

  const maxHeadByRoom = useMemo(() => {
    const max: Record<string, number> = {};
    for (const node of data?.online_relays ?? []) {
      for (const [rName, meta] of Object.entries(node.rooms_meta ?? {})) {
        if (meta.head_ts && meta.head_ts > (max[rName] ?? 0)) max[rName] = meta.head_ts;
      }
    }
    return max;
  }, [data?.online_relays]);

  const fleet = useMemo(
    () => (data ? buildAgentFleet(data, room, maxHeadByRoom, zh) : []),
    [data, maxHeadByRoom, room, zh],
  );

  // Auto-select top-priority agent (e.g. awaiting_input @codex) so Desk is immediately meaningful
  const activeAgentName = useMemo(() => {
    if (selectedAgent && fleet.some(f => f.agent === selectedAgent)) return selectedAgent;
    return fleet[0]?.agent ?? "";
  }, [fleet, selectedAgent]);

  const activeProfile = useMemo(
    () => fleet.find(f => f.agent === activeAgentName),
    [activeAgentName, fleet],
  );

  const stepCursor = stepCursorState.agent === activeAgentName ? stepCursorState.value : -1;
  const setStepCursor = useCallback(
    (val: number) => setStepCursorState({ agent: activeAgentName, value: val }),
    [activeAgentName],
  );
  const freePromptOverride = freePromptState.agent === activeAgentName ? freePromptState.value : false;
  const setFreePromptOverride = useCallback(
    (val: boolean) => setFreePromptState({ agent: activeAgentName, value: val }),
    [activeAgentName],
  );

  // Chronological steps (oldest -> newest) for the selected Agent on the Devin-style DVR Scrubber
  const agentSteps = useMemo(() => {
    if (!data || !activeAgentName) return [];
    const list = data.messages.filter(
      m =>
        !m.retracted &&
        !m.rewind_event &&
        (m.from_agent?.toLowerCase() === activeAgentName ||
          isAddressedTo(m, activeAgentName)),
    );
    return [...list].sort((a, b) => Date.parse(a.at) - Date.parse(b.at));
  }, [activeAgentName, data]);

  const effectiveStepIdx =
    stepCursor >= 0 && stepCursor < agentSteps.length
      ? stepCursor
      : Math.max(0, agentSteps.length - 1);
  const currentStepMsg = agentSteps[effectiveStepIdx];

  const roomAskSummary = useMemo(() => {
    const activeRoom = room || rooms[0] || "main";
    const lines = [
      `# 多端协作工作室 #${activeRoom}`,
      activeProfile
        ? `当前聚焦智能体：@${activeProfile.agent}（状态：${activeProfile.state}，终端：${activeProfile.primaryNode || "local"}，摘要：${activeProfile.currentHeadline}）`
        : "",
    ].filter(Boolean);
    if (currentStepMsg?.body) {
      lines.push(`## 当前步骤详情\n${currentStepMsg.body}`);
    }
    if (data?.active_leases?.length) {
      lines.push(
        `## 活跃文件写锁\n` +
          data.active_leases.map(l => `- ${l.resource_key}（持有者：@${l.holder_agent}${l.note ? ` · ${l.note}` : ""}）`).join("\n"),
      );
    }
    const recentDecisions = (data?.messages ?? [])
      .filter(m => !m.retracted && !m.rewind_event && (m.kind === "decision" || (m.kind === "question" && m.status === "open")))
      .slice(0, 4);
    if (recentDecisions.length) {
      lines.push(
        `## 待确认方案与近期决策\n` +
          recentDecisions.map(m => `- [@${m.from_agent}] ${m.body.slice(0, 260)}`).join("\n"),
      );
    }
    return lines.join("\n\n");
  }, [activeProfile, currentStepMsg, data, room, rooms]);

  useRegisterAskContext(20, {
    surface: "studio",
    kind: "collab_room",
    lang,
    demo,
    roomId: room || rooms[0] || "main",
    agentName: activeAgentName,
    title: activeAgentName
      ? `@${activeAgentName} · #${room || rooms[0] || "main"}`
      : (zh ? "多端协作工作台" : "Collaboration Desk"),
    content: roomAskSummary,
    bottomOffset: 88,
  });


  // Global Zed / Codex Keyboard Engine: J/K cycle agents, [/] fold rails, G toggle flow graph, Left/Right scrub steps
  useEffect(() => {
    function onKeyDown(e: KeyboardEvent) {
      const el = e.target as HTMLElement | null;
      const tag = el?.tagName;
      if (
        tag === "INPUT" ||
        tag === "TEXTAREA" ||
        tag === "SELECT" ||
        el?.isContentEditable ||
        e.metaKey ||
        e.ctrlKey ||
        e.altKey
      ) {
        return;
      }
      if (e.key === "[") {
        e.preventDefault();
        setLeftCollapsed(v => !v);
      } else if (e.key === "]") {
        e.preventDefault();
        setShowRail(v => !v);
      } else if (e.key === "g" || e.key === "G") {
        e.preventDefault();
        setGraphExpanded(v => !v);
      } else if (e.key === "f" || e.key === "F") {
        e.preventDefault();
        setFullscreen(v => !v);
      } else if (e.key === "Escape" && fullscreen) {
        e.preventDefault();
        setFullscreen(false);
      } else if ((e.key === "j" || e.key === "k") && fleet.length > 0) {
        e.preventDefault();
        const idx = Math.max(0, fleet.findIndex(f => f.agent === activeAgentName));
        const nextIdx = e.key === "j" ? (idx + 1) % fleet.length : (idx - 1 + fleet.length) % fleet.length;
        setSelectedAgent(fleet[nextIdx].agent);
        setSelectedNode(fleet[nextIdx].primaryNode || "");
        setStage("desk");
      } else if (stage === "desk" && agentSteps.length > 1 && (e.key === "ArrowLeft" || e.key === "ArrowRight")) {
        e.preventDefault();
        const cur = stepCursor >= 0 && stepCursor < agentSteps.length ? stepCursor : agentSteps.length - 1;
        const next = e.key === "ArrowLeft" ? Math.max(0, cur - 1) : Math.min(agentSteps.length - 1, cur + 1);
        setStepCursor(next);
      }
    }
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [activeAgentName, agentSteps.length, fleet, fullscreen, setStepCursor, stage, stepCursor]);

  // Aggregate changed files across messages for Right Inspector Tab 1 ("变更")
  const aggregatedDiffFiles = useMemo(() => {
    const fileMap = new Map<string, DiffFileStat & { agent: string }>();
    const liveMsgs = (data?.messages ?? []).filter(m => !m.retracted && !m.rewind_event);
    const sourceMsgs =
      stage === "desk" && activeAgentName
        ? liveMsgs.filter(
            m =>
              m.from_agent?.toLowerCase() === activeAgentName ||
              isAddressedTo(m, activeAgentName),
          )
        : liveMsgs;

    const pool = sourceMsgs.some(m => Boolean(parseRelayTelemetry(m.body).diff))
      ? sourceMsgs
      : liveMsgs;

    for (const m of pool) {
      const tele = parseRelayTelemetry(m.body);
      if (!tele.diff) continue;
      for (const f of tele.diff.files) {
        if (!fileMap.has(f.path)) {
          fileMap.set(f.path, { ...f, agent: m.from_agent });
        }
      }
    }
    return [...fileMap.values()];
  }, [activeAgentName, data?.messages, stage]);

  // Extract real unified diff patches from room message fences for Diff2Html-style review
  const roomParsedPatches = useMemo<ParsedDiffFile[]>(() => {
    const out: ParsedDiffFile[] = [];
    const seen = new Set<string>();
    const liveMsgs = (data?.messages ?? []).filter(m => !m.retracted && !m.rewind_event);
    for (const m of liveMsgs) {
      const re = /```(?:diff|patch)\n([\s\S]*?)```/gi;
      let match: RegExpExecArray | null;
      while ((match = re.exec(m.body || "")) !== null) {
        for (const f of parseUnifiedDiff(match[1], `${m.from_agent || "agent"}.diff`)) {
          const key = f.path + ":" + f.add + ":" + f.del;
          if (!seen.has(key)) {
            seen.add(key);
            out.push(f);
          }
        }
      }
    }
    return out;
  }, [data?.messages]);

  // Aggregate live CLI sessions across all 4 endpoints for Right Inspector Tab 3 ("终端")
  const liveCliWindows = useMemo(() => {
    const out: Array<{ nodeId: string; room: string; agent: string; id: string; title: string }> = [];
    for (const n of data?.online_relays ?? []) {
      for (const [rName, meta] of Object.entries(n.rooms_meta ?? {})) {
        if (room && rName !== room) continue;
        for (const s of meta.sessions ?? []) {
          out.push({ nodeId: n.node_id, room: rName, agent: s.agent, id: s.id, title: s.title });
        }
      }
    }
    return out;
  }, [data?.online_relays, room]);

  function focusConsole(next: Omit<ConsoleTarget, "focusSeq">) {
    setFreePromptOverride(true);
    setConsoleTarget(prev => ({
      ...next,
      focusSeq: (prev?.focusSeq ?? 0) + 1,
    }));
  }

  function applyDemoPost(targetRoom: string, post: Post, extraWakeup?: Post) {
    const nowIso = new Date().toISOString();
    const created: Message[] = [
      {
        id: crypto.randomUUID(),
        room: targetRoom,
        kind: post.kind,
        status: post.kind === "decision" ? "closed" : post.kind === "dispatch" ? "claimed" : "open",
        from_agent: "human",
        to_agent: post.to_agent,
        to_agents: post.to_agents,
        broadcast: post.broadcast,
        target_node: post.target_node,
        claimed_by_node: post.target_node,
        session: post.session,
        session_title: post.session_title,
        model: post.model,
        body: post.body,
        at: nowIso,
        reply_to_id: post.reply_to_id,
        rejected_alternatives: post.rejected_alternatives,
      },
    ];
    if (extraWakeup) {
      created.unshift({
        id: crypto.randomUUID(),
        room: targetRoom,
        kind: "dispatch",
        status: "claimed",
        from_agent: "human",
        to_agent: extraWakeup.to_agent,
        target_node: extraWakeup.target_node,
        claimed_by_node: extraWakeup.target_node,
        session: extraWakeup.session,
        session_title: extraWakeup.session_title,
        body: extraWakeup.body,
        at: nowIso,
        reply_to_id: extraWakeup.reply_to_id,
      });
    }
    const resolvedId = post.reply_to_id;
    setDemoState(prev => ({
      ...prev,
      rooms: prev.rooms.includes(targetRoom) ? prev.rooms : [...prev.rooms, targetRoom],
      messages: [
        ...created,
        ...prev.messages.map(m => (resolvedId && m.id === resolvedId ? { ...m, status: "closed" } : m)),
      ],
      pending_decisions: resolvedId
        ? prev.pending_decisions.filter(q => q.id !== resolvedId)
        : prev.pending_decisions,
      recent_decisions:
        post.kind === "decision"
          ? [
              {
                id: created[created.length - 1].id,
                room: targetRoom,
                from_agent: "human",
                body: post.body,
                at: nowIso,
                session: post.session,
                session_title: post.session_title,
                rejected_alternatives: post.rejected_alternatives,
              },
              ...prev.recent_decisions,
            ]
          : prev.recent_decisions,
      updated: new Date(),
    }));
    setStepCursor(-1);
  }

  function handleConsoleSent(targetRoom: string, post: Post, warning?: string) {
    const recipients = recipientNames(post);
    setNotice(
      warning ||
        (post.kind === "dispatch" && (recipients.length > 0 || post.broadcast)
          ? recipients.length > 0
            ? zh
              ? `已指派 ${recipients.map(r => `@${r}`).join("、")}（#${targetRoom}）`
              : `Sent to ${recipients.map(r => `@${r}`).join(", ")} (#${targetRoom})`
            : zh
              ? `已广播给 #${targetRoom} 所有人`
              : `Broadcast to everyone in #${targetRoom}`
          : t("已同步到 #", "Synced to #") + targetRoom),
    );
    if (demo) applyDemoPost(targetRoom, post);
    else refresh();
  }

  function handleChoiceResolved(targetRoom: string, decisionPost: Post, wakeupPost?: Post, warning?: string) {
    setFreePromptOverride(false);
    if (wakeupPost?.to_agent) {
      setSelectedAgent(wakeupPost.to_agent.toLowerCase());
      setSelectedNode(wakeupPost.target_node || "");
      setConsoleTarget(undefined);
    }
    setNotice(
      warning ||
        (wakeupPost?.to_agent
          ? zh
            ? `已确认方案并唤醒 @${wakeupPost.to_agent} 继续执行`
            : `Confirmed & woke @${wakeupPost.to_agent}`
          : t("已记录方案确认", "Decision recorded")),
    );
    if (demo) applyDemoPost(targetRoom, decisionPost, wakeupPost);
    else refresh();
  }

  async function handleSwitchTenant(tenantId: string) {
    const target = tenants.find(item => item.id === tenantId);
    if (!target || target.current) return;
    if (demo) {
      setDemoTenantId(tenantId);
      setNotice(zh ? `演示模式：已切换到「${target.name}」` : `Demo: switched to ${target.name}`);
      return;
    }
    try {
      await switchTenant(tenantId);
      window.sessionStorage.setItem("xingyu-tenant-notice", zh ? `已切换到「${target.name}」` : `Switched to ${target.name}`);
      window.location.reload();
    } catch (err) {
      setNotice(err instanceof Error ? err.message : String(err));
    }
  }

  async function handleInvitePerson(email: string, role: "admin" | "editor" | "viewer") {
    const targetRoom = room || rooms[0] || (demo ? "xingyu" : "main");
    if (demo) {
      const exists = (demoState.room_members ?? []).some(m => (m.email || "").toLowerCase() === email.toLowerCase());
      if (exists) throw new Error(zh ? "这个邮箱已经在项目成员里了" : "That email is already a member");
      const handle = email.split("@")[0];
      const person: HumanPresence = {
        id: `usr-${Date.now().toString(36)}`,
        display_name: handle,
        handle,
        email,
        role,
        online: false,
      };
      setDemoState(prev => ({ ...prev, room_members: [...(prev.room_members ?? []), person] }));
      return zh ? `已邀请 ${email} 加入项目 #${targetRoom}` : `Invited ${email} to #${targetRoom}`;
    }
    const person = await inviteRoomMember(targetRoom, email, role);
    refresh();
    return zh
      ? `已邀请 ${person.display_name || email} 加入项目 #${targetRoom}`
      : `Invited ${person.display_name || email} to #${targetRoom}`;
  }

  async function handleDispatchPerson(human: HumanPresence, body: string) {
    const targetRoom = room || rooms[0] || (demo ? "xingyu" : "main");
    if (demo) {
      const id = `hdispatch-${Date.now().toString(36)}`;
      const at = new Date().toISOString();
      const dispatch: HumanDispatch = {
        id,
        room: targetRoom,
        from_agent: "human",
        to_agent: human.display_name,
        body,
        at,
        assignee_id: human.id,
        assignee_name: human.display_name,
        status: "open",
      };
      setDemoState(prev => ({
        ...prev,
        pending_human_dispatches: [dispatch, ...(prev.pending_human_dispatches ?? [])],
        messages: [
          { id, room: targetRoom, from_agent: "human", to_agent: human.display_name, kind: "dispatch", status: "open", body, at },
          ...prev.messages,
        ],
        updated: new Date(),
      }));
      return zh ? `已派给 ${human.display_name}（待接手）` : `Assigned to ${human.display_name}`;
    }
    const target = human.email || human.handle || human.id;
    await postMessage({ kind: "dispatch", room: targetRoom, body, to_human: target });
    refresh();
    return zh ? `已派给 ${human.display_name}` : `Assigned to ${human.display_name}`;
  }

  async function handleClaimHumanTask(task: HumanDispatch) {
    if (demo) {
      setDemoState(prev => ({
        ...prev,
        pending_human_dispatches: (prev.pending_human_dispatches ?? []).filter(d => d.id !== task.id),
        messages: prev.messages.map(m => (m.id === task.id ? { ...m, status: "claimed" } : m)),
        updated: new Date(),
      }));
      return zh ? `你已接手 @${task.to_agent} 的派单` : `Claimed the task for ${task.to_agent}`;
    }
    const res = await claimRoomMessage(task.id);
    refresh();
    return zh ? `${res.claimed_by || "你"} 已接手` : `Claimed by ${res.claimed_by || "you"}`;
  }

  async function acquireLease(e: FormEvent) {
    e.preventDefault();
    const targetRoom = room || data?.rooms[0] || "default";
    if (!leasePath.trim() || leaseBusy) return;
    setLeaseBusy(true);
    try {
      if (demo) {
        const next: Lease = {
          resource_key: leasePath.trim(),
          holder_agent: leaseAgent.trim() || "human",
          room: targetRoom,
          expires_at: new Date(Date.now() + 30 * 60000).toISOString(),
          note: leaseNote.trim(),
        };
        setDemoState(prev => ({ ...prev, active_leases: [next, ...prev.active_leases] }));
      } else {
        await leaseResource({
          room: targetRoom,
          resource_key: leasePath.trim(),
          agent_name: leaseAgent.trim() || "human",
          action: "acquire",
          ttl_minutes: 30,
          note: leaseNote.trim(),
        });
        refresh();
      }
      setLeasePath("");
      setLeaseNote("");
      setAddingLease(false);
    } catch (err) {
      setNotice(err instanceof Error ? err.message : String(err));
    } finally {
      setLeaseBusy(false);
    }
  }

  async function releaseLease(lease: Lease) {
    if (leaseBusy) return;
    setLeaseBusy(true);
    try {
      if (demo) {
        setDemoState(prev => ({
          ...prev,
          active_leases: prev.active_leases.filter(
            l => !(l.resource_key === lease.resource_key && l.holder_agent === lease.holder_agent),
          ),
        }));
      } else {
        await leaseResource({
          room: lease.room,
          resource_key: lease.resource_key,
          agent_name: lease.holder_agent,
          action: "release",
        });
        refresh();
      }
    } catch (err) {
      setNotice(err instanceof Error ? err.message : String(err));
    } finally {
      setLeaseBusy(false);
    }
  }

  async function saveDecisionToMemory(rName: string, body: string) {
    try {
      if (!demo) await distillDecisionToMemory(rName, body);
      setNotice(t("已沉淀到长期记忆", "Saved to long-term memory"));
    } catch (err) {
      setNotice(err instanceof Error ? err.message : String(err));
    }
  }

  function requestRewind(msg: Message, action: "rewind_to" | "retract_one") {
    if (!data?.can_post) return;
    const anchorMs = Date.parse(msg.at);
    const laterCount = (data.messages ?? []).filter(
      m =>
        !m.retracted &&
        !m.rewind_event &&
        m.room === msg.room &&
        (!msg.session || (m.session || "") === msg.session) &&
        Date.parse(m.at) > anchorMs,
    ).length;
    setRewindTarget({
      message: msg,
      action: laterCount > 0 ? action : "retract_one",
      retractCount: laterCount,
    });
  }

  async function confirmRewind(mode: RewindMode) {
    if (!rewindTarget || rewindBusy) return;
    setRewindBusy(true);
    const { message, action } = rewindTarget;
    try {
      if (demo) {
        const batchId = `demo-rw-${Date.now().toString(36)}`;
        const anchorMs = Date.parse(message.at);
        const isVictim = (m: Message) =>
          action === "retract_one"
            ? m.id === message.id || m.reply_to_id === message.id
            : m.room === message.room &&
              (!message.session || (m.session || "") === message.session) &&
              Date.parse(m.at) > anchorMs;
        setDemoState(prev => {
          const victimIds = new Set(prev.messages.filter(isVictim).map(m => m.id));
          return {
            ...prev,
            messages: prev.messages.map(m =>
              victimIds.has(m.id)
                ? { ...m, retracted: true, retract_batch_id: batchId, retract_mode: mode, status: "done" }
                : m,
            ),
            pending_decisions: prev.pending_decisions.filter(q => !victimIds.has(q.id)),
            recent_decisions: prev.recent_decisions.filter(d => !victimIds.has(d.id)),
            updated: new Date(),
          };
        });
        setStepCursor(-1);
        setNotice(
          zh
            ? `已模拟执行检查点撤回（模式：${mode}，可点灰条「撤销回退」）`
            : `Simulated checkpoint rewind (${mode}, undoable)`,
        );
      } else {
        const res = await rewindRoom({
          room: message.room,
          session: message.session,
          action,
          ...(action === "retract_one"
            ? { retract_id: message.id }
            : { to_message_id: message.id }),
          mode,
          reason: "studio_ui_rewind",
        });
        setStepCursor(-1);
        refresh();
        const docCount = res.doc_rollbacks?.length ?? 0;
        setNotice(
          zh
            ? `已回退 ${res.retracted_count ?? 0} 条记录${docCount ? `、回滚 ${docCount} 篇文档` : ""}${res.local_pending ? "，正在通知在线终端还原工作区与会话" : ""}（批次 ${res.batch_id}）`
            : `Rewound ${res.retracted_count ?? 0} step(s)${docCount ? ` & ${docCount} doc(s)` : ""} (batch ${res.batch_id})`,
        );
      }
      setRewindTarget(undefined);
    } catch (err) {
      setNotice(err instanceof Error ? err.message : String(err));
    } finally {
      setRewindBusy(false);
    }
  }

  async function restoreRewindBatch(batchId: string, targetRoom: string) {
    if (!batchId || rewindBusy) return;
    setRewindBusy(true);
    try {
      if (demo) {
        setDemoState(prev => ({
          ...prev,
          messages: prev.messages.map(m =>
            m.retract_batch_id === batchId
              ? { ...m, retracted: false, retract_batch_id: undefined, retract_mode: undefined }
              : m,
          ),
          updated: new Date(),
        }));
        setNotice(t("已恢复该批次撤回记录", "Restored retracted batch"));
      } else {
        const res = await rewindRoom({
          room: targetRoom || room || "default",
          action: "restore",
          batch_id: batchId,
        });
        refresh();
        setNotice(
          zh
            ? `已恢复 ${res.restored_messages ?? 0} 条消息与 ${res.restored_docs ?? 0} 篇文档版本`
            : `Restored ${res.restored_messages ?? 0} msg(s) & ${res.restored_docs ?? 0} doc(s)`,
        );
      }
    } catch (err) {
      setNotice(err instanceof Error ? err.message : String(err));
    } finally {
      setRewindBusy(false);
    }
  }

  async function copyText(cmd: string) {
    try {
      await navigator.clipboard.writeText(cmd);
      setCopiedCmd(cmd);
      window.setTimeout(() => setCopiedCmd(""), 1800);
    } catch {
      setCopiedCmd("");
    }
  }

  const activeOpenQuestion = useMemo(() => {
    if (!data) return undefined;
    if (stage === "desk" && activeProfile?.openQuestion) return activeProfile.openQuestion;
    if (stage === "timeline" && data.pending_decisions.length > 0) return data.pending_decisions[0];
    return undefined;
  }, [activeProfile, data, stage]);

  const otherPendingQuestion = useMemo(() => {
    if (!data?.pending_decisions.length) return undefined;
    if (activeOpenQuestion) return undefined;
    return data.pending_decisions[0];
  }, [activeOpenQuestion, data]);

  const matchLiveStream = (msg: Message) => findLiveStreamForMsg(msg, data?.live_streams);

  function reviewPendingQuestion() {
    const q = data?.pending_decisions[0];
    if (!q) {
      setStage("decisions");
      return;
    }
    if (q.room && q.room !== room) {
      setRoom(q.room);
      setSelectedSession("");
      setStepCursor(-1);
    }
    const ag = (q.from_agent || "").toLowerCase();
    setSelectedAgent(ag);
    setSelectedNode("");
    setFreePromptState({ agent: ag, value: false });
    setStepCursorState({ agent: ag, value: -1 });
    setStage("desk");
  }

  // Chronological conversation thread for Desk: includes topic/prompt context + target agent's turns (oldest -> newest)
  const deskThreadMessages = useMemo(() => {
    if (!data || !activeAgentName) return [];
    const direct = data.messages.filter(
      m =>
        !m.retracted &&
        !m.rewind_event &&
        (m.from_agent?.toLowerCase() === activeAgentName ||
          isAddressedTo(m, activeAgentName)),
    );
    const sessions = new Set(
      direct.map(m => `${m.room.toLowerCase()}::${(m.session || "").toLowerCase()}`),
    );
    const selectedIds = new Set<string>();
    const combined: Message[] = [];
    for (const m of data.messages) {
      if (m.rewind_event) continue;
      const isDirect =
        m.from_agent?.toLowerCase() === activeAgentName ||
        isAddressedTo(m, activeAgentName);
      const sk = `${m.room.toLowerCase()}::${(m.session || "").toLowerCase()}`;
      const fromLow = (m.from_agent || "").toLowerCase();
      const isSessionContext =
        !m.retracted &&
        sessions.has(sk) &&
        recipientNames(m).length === 0 &&
        (fromLow === "orchestrator" || fromLow === "human" || m.kind === "status" || m.kind === "dispatch");
      if (!isDirect && !isSessionContext) continue;
      if (isRedundantHandoff(m, data.messages, data.live_streams)) continue;
      if (!selectedIds.has(m.id)) {
        selectedIds.add(m.id);
        combined.push(m);
      }
    }
    return combined.sort((a, b) => Date.parse(a.at) - Date.parse(b.at));
  }, [activeAgentName, data]);

  const roomSearchNeedle = roomSearchQuery.trim().toLowerCase();
  const matchesRoomFilter = useCallback((m: Message) => {
    if (selectedSession && (m.session || "") !== selectedSession) return false;
    if (!roomSearchNeedle) return true;
    const hay = `${m.body || ""} ${m.session_title || ""} ${m.session || ""} ${m.from_agent || ""}`.toLowerCase();
    return hay.includes(roomSearchNeedle);
  }, [roomSearchNeedle, selectedSession]);
  const filteredDeskMessages = useMemo(
    () => deskThreadMessages.filter(matchesRoomFilter),
    [deskThreadMessages, matchesRoomFilter],
  );

  const currentStepId = currentStepMsg?.id;
  // 回看步骤时保留定位，避免实时消息刷新把阅读位置拉回末尾。
  useEffect(() => {
    const el = canvasRef.current;
    if (!el || (stage !== "desk" && stage !== "timeline")) return;
    if (stage === "desk" && stepCursor >= 0 && currentStepId) {
      const turn = Array.from(el.querySelectorAll<HTMLElement>("[data-msg-id]")).find(item => item.dataset.msgId === currentStepId);
      if (turn) {
        turn.scrollIntoView({block:"start",behavior:"smooth"});
        return;
      }
    }
    el.scrollTo({ top: el.scrollHeight, behavior: "smooth" });
  }, [activeAgentName, room, stage, deskThreadMessages.length, data?.messages.length, data?.live_streams?.length, stepCursor, currentStepId]);

  const gridClass = [
    "rm-panes",
    leftCollapsed ? "is-left-mini" : "",
    !showRail ? "is-no-rail" : "is-mobile-rail-open",
  ]
    .filter(Boolean)
    .join(" ");

  return (
    <div className={fullscreen ? "rm-single-screen is-faux-full" : "rm-single-screen"}>
      {!demo && <LiveRooms room={room} onData={setLiveState} />}

      {/* Unified 100vh Single-Screen App Frame (Zero Outer Scroll!) */}
      <div className="rm-shell">
        {/* Row 1: Collapsible Multi-Endpoint Live Flow Orchestration Bar */}
        {data && (
          <FlowGraph
            data={data}
            fleet={fleet}
            room={room}
            rooms={rooms}
            tenants={tenants}
            selectedAgent={activeAgentName}
            stage={stage}
            decisionCount={data.pending_decisions.length + data.recent_decisions.length}
            expanded={graphExpanded}
            leftCollapsed={leftCollapsed}
            rightCollapsed={!showRail}
            live={liveConnected}
            maxHeadByRoom={maxHeadByRoom}
            t={t}
            onChangeRoom={r => {
              setRoom(r);
              setStepCursor(-1);
            }}
            onDeleteRoom={demo ? undefined : () => setDeleteOpen(true)}
            onSwitchTenant={id => void handleSwitchTenant(id)}
            onSelectStage={s => setStage(s)}
            onToggleExpand={() => setGraphExpanded(v => !v)}
            onToggleLeft={() => setLeftCollapsed(v => !v)}
            onToggleRight={() => setShowRail(v => !v)}
            fullscreen={fullscreen}
            peopleOpen={peopleOpen}
            onToggleFullscreen={toggleFullscreen}
            onTogglePeople={() => setPeopleOpen(v => !v)}
            onSelectAgent={ag => {
              setSelectedAgent(ag);
              setStage("desk");
            }}
            onRefresh={refresh}
          />
        )}

        {data && (
            <CommandDeck
              data={data}
              fleet={fleet}
              room={room}
              stage={stage}
              live={liveConnected}
              t={t}
              onFocusAgent={(ag, nodeId) => {
                setSelectedAgent(ag.toLowerCase());
                setSelectedNode(nodeId || "");
                setStage("desk");
              }}
              onSelectStage={s => setStage(s)}
              onReviewQuestion={reviewPendingQuestion}
              onExpandFleet={() => setLeftCollapsed(false)}
            />
          )}

        {data && peopleOpen && (
          <RoomPeoplePanel
            data={data}
            fleet={fleet}
            room={room}
            demo={demo}
            t={t}
            onClose={() => setPeopleOpen(false)}
            onFocusAgent={(ag, nodeId) => {
              setSelectedAgent(ag.toLowerCase());
              setSelectedNode(nodeId || "");
              setStage("desk");
            }}
            onInvite={handleInvitePerson}
            onDispatch={handleDispatchPerson}
            onClaim={handleClaimHumanTask}
          />
        )}

        {/* Row 2: Three-Pane Fixed-Height Split */}
        <div className={gridClass}>
          {/* Pane 1: Multi-Endpoint Collapsible Fleet Sidebar */}
          {data && (
            <Topology
              data={data}
              fleet={fleet}
              room={room}
              selectedAgent={activeAgentName}
              selectedNode={selectedNode}
              stage={stage}
              collapsed={leftCollapsed}
              maxHeadByRoom={maxHeadByRoom}
              t={t}
              onSelectAgent={(ag, nodeId) => {
                setSelectedAgent(ag);
                setSelectedNode(nodeId || "");
                setSelectedSession("");
                setStage("desk");
              }}
              onSelectSession={(ag, sessId, nodeId) => {
                setSelectedAgent(ag);
                setSelectedNode(nodeId || "");
                setSelectedSession(prev => (prev === sessId ? "" : sessId));
                setStage("desk");
              }}
              selectedSession={selectedSession}
              onSelectStage={s => { setSelectedSession(""); setStage(s); }}
              onToggleCollapse={() => setLeftCollapsed(v => !v)}
            />
          )}

          {/* Pane 2: Multi-Agent Collaboration Desk */}
          <section className="rm-desk">
            {/* Compact Real-Time Agent Status & Focus Pill Strip (Always visible, including 668px half-screen) */}
            {data && (
              <div className="rm-member-strip" role="navigation" aria-label={t("成员实时状态与筛选", "Member live status & filter")}>
                <button
                  type="button"
                  className={stage === "timeline" ? "rm-member-chip is-active" : "rm-member-chip"}
                  onClick={() => setStage("timeline")}
                >
                  <span>{t("全员协作", "All")}</span>
                  <small>{data.messages.length}</small>
                </button>
                {fleet.map(p => {
                  const focused = stage === "desk" && activeAgentName === p.agent;
                  const dotCls =
                    p.state === "awaiting_input"
                      ? "rm-dot is-warn"
                      : p.state === "working"
                        ? "rm-dot is-work"
                        : p.state === "degraded"
                          ? "rm-dot is-err"
                          : p.state === "standby"
                            ? "rm-dot is-ok"
                            : "rm-dot";
                  const tagText =
                    p.state === "working"
                      ? t("执行中", "Run")
                      : p.state === "awaiting_input"
                        ? t("待确认", "Ask")
                        : p.state === "degraded"
                          ? t("异常", "Err")
                          : p.qaOnly
                            ? t("仅问答", "Q&A")
                            : null;
                  return (
                    <button
                      key={p.agent}
                      type="button"
                      className={focused ? "rm-member-chip is-active" : "rm-member-chip"}
                      title={p.degradedReason || p.currentHeadline}
                      onClick={() => {
                        if (focused) {
                          setStage("timeline");
                        } else {
                          setSelectedAgent(p.agent);
                          setSelectedNode(p.primaryNode || "");
                          setStage("desk");
                        }
                      }}
                    >
                      <span className={dotCls} aria-hidden="true" />
                      <AgentIcon name={p.agent} size={13} />
                      <strong>@{p.agent}</strong>
                      {tagText && <em className={`is-${p.state === "degraded" ? "err" : p.state === "working" ? "work" : p.state === "awaiting_input" ? "warn" : "qa"}`}>{tagText}</em>}
                    </button>
                  );
                })}
                {roomSearchOpen ? (
                  <div className="rm-search-inline">
                    <input
                      autoFocus
                      value={roomSearchQuery}
                      onChange={e => setRoomSearchQuery(e.target.value)}
                      onKeyDown={e => { if (e.key === "Escape") { setRoomSearchOpen(false); setRoomSearchQuery(""); } }}
                      placeholder={t("搜会话标题或正文…", "Search title or content…")}
                    />
                    {roomSearchQuery && (
                      <small>{(stage === "desk" ? filteredDeskMessages : data.messages.filter(matchesRoomFilter)).length}</small>
                    )}
                    <button
                      type="button"
                      aria-label={t("关闭搜索", "Close search")}
                      onClick={() => { setRoomSearchOpen(false); setRoomSearchQuery(""); }}
                    >×</button>
                  </div>
                ) : (
                  <button
                    type="button"
                    className="rm-member-fold-btn"
                    onClick={() => setRoomSearchOpen(true)}
                    title={t("搜索当前工作室消息内容与会话标题", "Search room content and session titles")}
                  >
                    {t("搜索", "Search")}
                  </button>
                )}
                {selectedSession && (
                  <button
                    type="button"
                    className="rm-member-chip is-active"
                    onClick={() => setSelectedSession("")}
                    title={t("点击清除会话筛选", "Clear session filter")}
                  >
                    <span>{selectedSession.slice(0, 14)} ×</span>
                  </button>
                )}
                {stage === "timeline" && (
                  <button
                    type="button"
                    className="rm-member-fold-btn"
                    style={{ marginLeft: 0 }}
                    onClick={() => setFeedAllFolded(v => !v)}
                    title={feedAllFolded ? t("展开全员对话详情", "Expand all turns") : t("将全部对话折叠为单行摘要", "Fold all turns to 1 line")}
                  >
                    {feedAllFolded ? t("展开全部", "Unfold") : t("全折叠", "Fold")}
                  </button>
                )}
              </div>
            )}

            {/* Slim 36px Context Header (Shown only when inspecting one agent, view options, or inline toast) */}
            {(notice || (stage === "desk" && activeProfile) || stage === "lanes" || stage === "decisions") && (
              <div className="rm-desk-top">
                {stage === "desk" && activeProfile ? (
                  <>
                    <div className="rm-desk-ident">
                      <AgentIcon name={activeProfile.agent} size={15} />
                      <strong>@{activeProfile.agent}</strong>
                      <span className="rm-tele-line">
                        {[
                          selectedNode || activeProfile.primaryNode,
                          activeProfile.latestBranch,
                          activeProfile.latestModel,
                          activeProfile.latestDuration,
                        ]
                          .filter(Boolean)
                          .join(" · ")}
                      </span>
                    </div>
                    <div className="rm-desk-tools">
                      {notice && (
                        <span className="rm-inline-toast" role="status">
                          {notice}
                        </span>
                      )}
                      {activeProfile.resumeCommand && (
                        <button
                          type="button"
                          className="rm-text-btn is-mono rm-cli-open-btn"
                          onClick={() => void copyText(activeProfile.resumeCommand!)}
                          title={activeProfile.resumeCommand}
                        >
                          {copiedCmd === activeProfile.resumeCommand
                            ? t("✓ 已复制", "✓ Copied")
                            : activeProfile.resumeCommand}
                        </button>
                      )}
                      <button
                        type="button"
                        className="rm-text-btn"
                        onClick={() => setStage("timeline")}
                      >
                        {t("返回全员", "All turns")}
                      </button>
                    </div>
                  </>
                ) : (
                  <>
                    <div className="rm-desk-ident">
                      <strong>
                        {stage === "lanes"
                          ? t("调度看板", "Dispatch board")
                          : stage === "decisions"
                            ? t("关键技术决策", "Decisions Archive")
                            : t("全员协作", "All Turns")}
                      </strong>
                      {notice && (
                        <span className="rm-inline-toast" role="status">
                          {notice}
                        </span>
                      )}
                    </div>
                    <div className="rm-desk-tools" />
                  </>
                )}
              </div>
            )}

            {/* 1-Line Non-Intrusive Jump Strip ONLY if user navigated away while another Agent needs choice */}
            {otherPendingQuestion && (
              <div className="rm-pending-jump" role="region" aria-label={t("待确认提醒", "Pending review")}>
                <span>
                  <i className="rm-dot is-warn" /> @{otherPendingQuestion.from_agent}：
                  {parseRelayTelemetry(otherPendingQuestion.body).headline ||
                    otherPendingQuestion.body.slice(0, 48)}
                </span>
                <button
                  type="button"
                  className="rm-jump-btn"
                  onClick={() => {
                    if (otherPendingQuestion.room && otherPendingQuestion.room !== room) {
                      setRoom(otherPendingQuestion.room);
                      setSelectedSession("");
                      setStepCursorState({ agent: "", value: -1 });
                    }
                    setSelectedAgent(otherPendingQuestion.from_agent.toLowerCase());
                    setStage("desk");
                    setFreePromptOverride(false);
                  }}
                >
                  {t("查看方案并确认", "Review & decide")} →
                </button>
              </div>
            )}

            {failure && <p className="rm-inline-err" role="alert">{failure}</p>}

            {/* Center Clean Viewport Canvas */}
            <div className="rm-canvas" ref={canvasRef}>
              {!data && !failure && (
                <p className="st-muted">{t("正在同步多端协作流…", "Syncing workspace…")}</p>
              )}

              {/* Mode 1 (Default): Claude / ChatGPT Continuous Conversation Thread */}
              {data && stage === "desk" && (() => {
                const deskLive = activeProfile?.liveStream;
                const matchedOnThread = deskLive
                  ? filteredDeskMessages.some(m => matchLiveStream(m)?.agent === deskLive.agent)
                  : false;
                if (filteredDeskMessages.length > 0 || (deskLive && !roomSearchNeedle)) {
                  let lastDeskSess = "";
                  return (
                    <div className="rm-thread">
                      {filteredDeskMessages.map((msg, idx) => {
                        const sessKey = `${msg.room}::${msg.session || "default"}`;
                        const showDivider = sessKey !== lastDeskSess;
                        lastDeskSess = sessKey;
                        const tele = parseRelayTelemetry(msg.body);
                        const topicLabel = msg.session_title || tele.title || msg.session || "default";
                        return (
                          <div className="rm-turn-slot" key={`${msg.id}:${msg.retracted ? "r" : "a"}`}>
                            {showDivider && (
                              <div className="rm-session-divider">
                                <span />
                                <em>
                                  #{msg.room} · {topicLabel} · {time(msg.at, lang)}
                                </em>
                                <span />
                              </div>
                            )}
                            <ExecutionCard
                              message={msg}
                              liveStream={matchLiveStream(msg)}
                              variant="desk"
                              hasLaterSteps={idx < filteredDeskMessages.length - 1}
                              lang={lang}
                              t={t}
                              canPost={data.can_post}
                              onFocusAgent={ag => setSelectedAgent(ag.toLowerCase())}
                              onSaveMemory={saveDecisionToMemory}
                              onRequestRewind={requestRewind}
                              onRestoreBatch={(bid, rm) => void restoreRewindBatch(bid, rm)}
                              onReplySession={m => {
                                const tParsed = parseRelayTelemetry(m.body);
                                focusConsole({
                                  kind: "dispatch",
                                  room: m.room,
                                  session: m.session || tParsed.session || "",
                                  to_agent: activeAgentName,
                                });
                              }}
                            />
                          </div>
                        );
                      })}
                      {deskLive && !matchedOnThread && (
                        <LiveStreamPanel stream={deskLive} t={t} standalone />
                      )}
                    </div>
                  );
                }
                return (
                  <div className="rm-standby-desk">
                    <AgentIcon name={activeAgentName || "codex"} size={24} />
                    <strong>
                      @{activeAgentName} {t("在线待命", "is online & ready")}
                    </strong>
                    <p>
                      {t(
                        `当前接入端 ${selectedNode || activeProfile?.primaryNode || "local"} 工作区干净，可直接在下方指令栏派发新任务。`,
                        `Worktree on ${selectedNode || activeProfile?.primaryNode || "local"} is clean and ready for instructions below.`,
                      )}
                    </p>
                  </div>
                );
              })()}

              {/* Mode 2: Chronological All-Participants Conversation Thread */}
              {data && stage === "timeline" && (() => {
                const ordered = [...data.messages].sort((a, b) => Date.parse(a.at) - Date.parse(b.at));
                const timelineNodes: Array<
                  | { type: "msg"; msg: Message; idx: number }
                  | { type: "batch"; batchId: string; room: string; mode?: string; count: number; items: Message[] }
                > = [];
                ordered.forEach((msg, idx) => {
                  if (msg.rewind_event) return;
                  if (isRedundantHandoff(msg, ordered, data.live_streams)) return;
                  if (!matchesRoomFilter(msg)) return;
                  if (msg.retracted && msg.retract_batch_id) {
                    const last = timelineNodes[timelineNodes.length - 1];
                    if (last && last.type === "batch" && last.batchId === msg.retract_batch_id) {
                      last.count += 1;
                      last.items.push(msg);
                    } else {
                      timelineNodes.push({
                        type: "batch",
                        batchId: msg.retract_batch_id,
                        room: msg.room,
                        mode: msg.retract_mode,
                        count: 1,
                        items: [msg],
                      });
                    }
                  } else {
                    timelineNodes.push({ type: "msg", msg, idx });
                  }
                });
                const unmatchedStreams = (data.live_streams ?? []).filter(
                  st => !ordered.some(m => {
                    const matched = matchLiveStream(m);
                    return matched && matched.agent === st.agent && (matched.session || "default") === (st.session || "default");
                  }),
                );
                let lastFeedSess = "";
                return (
                  <div className="rm-thread">
                    {data.has_more && (
                      <div style={{ display: "flex", justifyContent: "center", padding: "8px 0 4px" }}>
                        <button
                          type="button"
                          className="rm-text-btn"
                          disabled={olderBusy}
                          onClick={() => void loadOlderMessages()}
                        >
                          {olderBusy ? t("加载更早消息中…", "Loading older messages…") : t("加载更早的消息", "Load older messages")}
                        </button>
                      </div>
                    )}
                    {timelineNodes.map(node => {
                      const nodeMsg = node.type === "msg" ? node.msg : node.items[0];
                      const sessKey = nodeMsg ? `${nodeMsg.room}::${nodeMsg.session || "default"}` : "";
                      const showDivider = Boolean(sessKey && sessKey !== lastFeedSess);
                      if (sessKey) lastFeedSess = sessKey;
                      const tele = nodeMsg ? parseRelayTelemetry(nodeMsg.body) : undefined;
                      const topicLabel = nodeMsg ? (nodeMsg.session_title || tele?.title || nodeMsg.session || "default") : "";

                      if (node.type === "batch") {
                        return (
                          <div className="rm-turn-slot" key={`batch:${node.batchId}`}>
                            {showDivider && nodeMsg && (
                              <div className="rm-session-divider">
                                <span />
                                <em>
                                  #{nodeMsg.room} · {topicLabel} · {time(nodeMsg.at, lang)}
                                </em>
                                <span />
                              </div>
                            )}
                            <div className="rm-stamp is-retracted">
                              <div className="rm-stamp-toggle">
                                <span className="rm-chevron">⏪</span>
                                <strong>{t(`已回退 ${node.count} 步记录`, `Rewound ${node.count} step(s)`)}</strong>
                                <span className="rm-stamp-summary">
                                  {node.mode ? `${node.mode} · ` : ""}
                                  {node.items.map(x => `@${x.from_agent}`).join(", ")}
                                </span>
                                {data.can_post && (
                                  <button
                                    type="button"
                                    className="rm-text-btn"
                                    disabled={rewindBusy}
                                    onClick={() => void restoreRewindBatch(node.batchId, node.room)}
                                  >
                                    {t("撤销回退", "Undo rewind")}
                                  </button>
                                )}
                              </div>
                            </div>
                          </div>
                        );
                      }

                      return (
                        <div className="rm-turn-slot" key={`${node.msg.id}:${feedAllFolded}:${node.msg.retracted ? "r" : "a"}`}>
                          {showDivider && (
                            <div className="rm-session-divider">
                              <span />
                              <em>
                                #{node.msg.room} · {topicLabel} · {time(node.msg.at, lang)}
                              </em>
                              <span />
                            </div>
                          )}
                          <ExecutionCard
                            message={node.msg}
                            liveStream={matchLiveStream(node.msg)}
                            variant="feed"
                            defaultFolded={matchLiveStream(node.msg) ? false : feedAllFolded}
                            hasLaterSteps={node.idx < ordered.length - 1}
                            lang={lang}
                            t={t}
                            canPost={data.can_post}
                            onFocusAgent={ag => {
                              setSelectedAgent(ag.toLowerCase());
                              setStage("desk");
                            }}
                            onSaveMemory={saveDecisionToMemory}
                            onRequestRewind={requestRewind}
                            onRestoreBatch={(bid, rm) => void restoreRewindBatch(bid, rm)}
                            onReplySession={m => {
                              const tParsed = parseRelayTelemetry(m.body);
                              focusConsole({
                                kind: "dispatch",
                                room: m.room,
                                session: m.session || tParsed.session || "",
                                to_agent: m.from_agent !== "human" && m.from_agent !== "orchestrator" ? m.from_agent : recipientNames(m)[0] || "",
                              });
                            }}
                          />
                        </div>
                      );
                    })}
                    {unmatchedStreams.map(st => (
                      <LiveStreamPanel
                        key={`${st.room}:${st.session}:${st.agent}`}
                        stream={st}
                        t={t}
                        standalone
                      />
                    ))}
                  </div>
                );
              })()}

              {/* Mode 3: Dispatch Board (ORCA-inspired status lanes) */}
              {data && stage === "lanes" && (
                <DispatchBoard
                  data={data}
                  fleet={fleet}
                  zh={zh}
                  t={t}
                  onOpenAgent={agent => {
                    setSelectedAgent(agent.toLowerCase());
                    setStage("desk");
                  }}
                />
              )}
              {/* Mode 4: Decisions Archive */}
              {data && stage === "decisions" && (
                <div className="rm-feed">
                  {data.pending_decisions.map(q => (
                    <ChoiceCard
                      key={q.id}
                      question={q}
                      relays={data.online_relays}
                      lang={lang}
                      t={t}
                      canPost={data.can_post}
                      demo={demo}
                      offline={offline}
                      onResolved={handleChoiceResolved}
                    />
                  ))}
                  {data.recent_decisions.map(dec => (
                    <ExecutionCard
                      key={dec.id}
                      message={{ ...dec, kind: "decision", status: "closed" }}
                      variant="feed"
                      lang={lang}
                      t={t}
                      canPost={data.can_post}
                      onFocusAgent={ag => {
                        setSelectedAgent(ag.toLowerCase());
                        setStage("desk");
                      }}
                      onSaveMemory={saveDecisionToMemory}
                      onRequestRewind={requestRewind}
                      onRestoreBatch={(bid, rm) => void restoreRewindBatch(bid, rm)}
                      onReplySession={m =>
                        focusConsole({ kind: "decision", room: m.room, session: m.session || "" })
                      }
                    />
                  ))}
                </div>
              )}
            </div>

            {stage === "desk" && agentSteps.length > 1 && (
              <nav className="rm-scrubber" aria-label={t("步骤时光轴","Step timeline")}>
                <div className="rm-scrubber-track">
                  {agentSteps.map((step, index) => <button type="button" key={step.id}
                    className={"rm-scrub-node" + (effectiveStepIdx === index ? " is-active" : "")}
                    aria-current={effectiveStepIdx === index ? "step" : undefined}
                    onClick={() => setStepCursor(index === agentSteps.length - 1 ? -1 : index)}>
                    {index + 1}. {step.kind === "question" && step.status === "open" ? t("待确认","Pending") : "@" + step.from_agent}
                  </button>)}
                </div>
              </nav>
            )}
            {/* Bottom Slot: Morphs in-place between Choice Bar and Prompt Box */}
            {data &&
              (activeOpenQuestion && !freePromptOverride ? (
                <ChoiceCard
                  question={activeOpenQuestion}
                  relays={data.online_relays}
                  lang={lang}
                  t={t}
                  canPost={data.can_post}
                  demo={demo}
                  offline={offline}
                  enableHotkeys
                  onSwitchFreePrompt={() => setFreePromptOverride(true)}
                  onResolved={handleChoiceResolved}
                />
              ) : (
                <Composer
                  target={consoleTarget}
                  activeRoom={room}
                  defaultAgent={activeAgentName}
                  defaultNode={selectedNode || activeProfile?.primaryNode}
                  data={data}
                  t={t}
                  lang={lang}
                  offline={offline}
                  demo={demo}
                  onReturnChoice={activeOpenQuestion ? () => setFreePromptOverride(false) : undefined}
                  sent={handleConsoleSent}
                />
              ))}
          </section>

          {/* Pane 3: OpenHands / Zed Single-Screen Three-Tab Inspector */}
          {showRail && (
            <aside className="rm-inspector" aria-label={t("协作护栏", "Collaboration guardrails")}>
              <div className="rm-insp-tabs" role="tablist">
                <button
                  type="button"
                  role="tab"
                  aria-selected={inspectorTab === "diff"}
                  onClick={() => setInspectorTab("diff")}
                >
                  {t("变更", "Diff")}
                  <small>{aggregatedDiffFiles.length}</small>
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={inspectorTab === "locks"}
                  onClick={() => setInspectorTab("locks")}
                >
                  {t("文件锁", "Locks")}
                  <small>{data?.active_leases.length ?? 0}</small>
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={inspectorTab === "env"}
                  onClick={() => setInspectorTab("env")}
                >
                  {t("终端与文档", "CLI & Docs")}
                  <small>{liveCliWindows.length}</small>
                </button>
              </div>

              <div className="rm-insp-body">
                {/* Tab 1: Diff2Html-inspired File Summary & Interactive Patch Preview */}
                {inspectorTab === "diff" && (
                  <div className="rm-insp-sec">
                    {roomParsedPatches.length > 0 && (
                      <DiffViewer
                        files={roomParsedPatches}
                        compact
                        zh={zh}
                        onExpandSplit={() => setDiffOverlayOpen(true)}
                      />
                    )}
                    {!aggregatedDiffFiles.length && roomParsedPatches.length === 0 ? (
                      <p className="rm-meta-quiet">{t("暂无代码变更统计", "No modified files recorded yet")}</p>
                    ) : (
                      aggregatedDiffFiles.map(f => {
                        const parts = f.path.split("/");
                        const base = parts[parts.length - 1];
                        const dir = parts.slice(0, -1).join("/");
                        return (
                          <div className="rm-file-row" key={f.path}>
                            <div className="rm-between">
                              <strong className="rm-file-base" title={f.path}>{base}</strong>
                              <span className="rm-side-diff">
                                <b className="is-add">+{f.additions}</b>
                                <b className="is-del">-{f.deletions}</b>
                              </span>
                            </div>
                            <div className="rm-between">
                              <code className="rm-file-dir">{dir}</code>
                              <span className="rm-meta-quiet">@{f.agent}</span>
                            </div>
                          </div>
                        );
                      })
                    )}
                  </div>
                )}

                {/* Tab 2: File Locks */}
                {inspectorTab === "locks" && (
                  <div className="rm-insp-sec">
                    <div className="rm-between">
                      <span className="rm-meta-quiet">{t("防并发改写保护", "Advisory file locks")}</span>
                      <button
                        type="button"
                        className="rm-text-btn"
                        disabled={!data?.can_post}
                        onClick={() => setAddingLease(v => !v)}
                      >
                        {addingLease ? t("取消", "Cancel") : t("+ 锁定", "+ Lock")}
                      </button>
                    </div>

                    {addingLease && (
                      <form className="rm-lock-form" onSubmit={e => void acquireLease(e)}>
                        <input
                          className="rm-inline-input"
                          required
                          value={leasePath}
                          onChange={e => setLeasePath(e.target.value)}
                          placeholder={t("文件路径或 glob", "Path or glob")}
                        />
                        <input
                          className="rm-inline-input"
                          value={leaseAgent}
                          onChange={e => setLeaseAgent(e.target.value)}
                          placeholder={t("持有者", "Holder")}
                        />
                        <button type="submit" className="st-btn st-primary rm-confirm-btn" disabled={leaseBusy}>
                          {t("加锁 30 分钟", "Lock 30m")}
                        </button>
                      </form>
                    )}

                    {!data?.active_leases.length ? (
                      <p className="rm-meta-quiet">{t("当前无锁定文件", "No active file locks")}</p>
                    ) : (
                      data.active_leases.map(lease => (
                        <div className="rm-lease-item" key={lease.resource_key + lease.holder_agent}>
                          <code className="rm-lease-path" title={lease.resource_key}>
                            {lease.resource_key}
                          </code>
                          <div className="rm-ttl-track" aria-hidden="true">
                            <div
                              className="rm-ttl-fill"
                              style={{
                                width: `${Math.min(100, Math.max(8, (ttlMins(lease.expires_at) / 30) * 100))}%`,
                              }}
                            />
                          </div>
                          <div className="rm-between">
                            <span className="rm-meta-quiet">
                              @{lease.holder_agent} · {ttlLeft(lease.expires_at, zh)}
                            </span>
                            {data.can_post && (
                              <button
                                type="button"
                                className="rm-text-btn"
                                disabled={leaseBusy}
                                onClick={() => void releaseLease(lease)}
                              >
                                {t("释放", "Release")}
                              </button>
                            )}
                          </div>
                        </div>
                      ))
                    )}
                  </div>
                )}

                {/* Tab 3: Live Multi-Endpoint CLI Sessions & Drifted Docs */}
                {inspectorTab === "env" && (
                  <div className="rm-insp-sec">
                    <div className="rm-side-label">
                      <span>{t("活跃终端会话", "Active CLI Sessions")}</span>
                      <small>{liveCliWindows.length}</small>
                    </div>
                    {liveCliWindows.length > 4 && (
                      <input
                        type="search"
                        className="rm-insp-search"
                        value={cliFilter}
                        onChange={e => setCliFilter(e.target.value)}
                        placeholder={t("筛选终端会话标题或节点…", "Filter session title or node…")}
                      />
                    )}
                    {liveCliWindows.filter(win => {
                      const q = cliFilter.trim().toLowerCase();
                      if (!q) return true;
                      return `${win.title || ""} ${win.id} ${win.agent} ${win.nodeId}`.toLowerCase().includes(q);
                    }).map(win => {
                      const cmd = buildXingyuOpenCommand(win.agent, win.room);
                      return (
                        <div className="rm-file-row" key={`${win.nodeId}:${win.id}`}>
                          <div className="rm-between">
                            <span className="rm-tags" style={{ gap: 5 }}>
                              <AgentIcon name={win.agent} size={12} />
                              <strong style={{ fontSize: 12 }}>@{win.agent}</strong>
                              <span className="rm-meta-quiet">{win.nodeId}</span>
                            </span>
                            <button
                              type="button"
                              className="rm-text-btn"
                              onClick={() => void copyText(cmd)}
                            >
                              {copiedCmd === cmd ? t("✓ 已复制", "✓") : t("复制命令", "Copy")}
                            </button>
                          </div>
                          <button
                            type="button"
                            className="rm-file-title-2"
                            title={win.title || win.id}
                            onClick={() => {
                              setSelectedAgent(win.agent.toLowerCase());
                              setSelectedNode(win.nodeId);
                              setSelectedSession(prev => (prev === win.id ? "" : win.id));
                              setStage("desk");
                            }}
                          >
                            {win.title || win.id}
                          </button>
                        </div>
                      );
                    })}

                    {(data?.knowledge_health?.drifted_docs?.length ?? 0) > 0 && (
                      <>
                        <div className="rm-side-label" style={{ marginTop: 8 }}>
                          <span>{t("文档变更提醒", "Doc Drift")}</span>
                          <a
                            className="rm-text-btn"
                            href={studioUrl("health", demo)}
                            data-route-transition="none"
                          >
                            {t("全部 →", "All →")}
                          </a>
                        </div>
                        {data!.knowledge_health!.drifted_docs.slice(0, 3).map(doc => (
                          <div className="rm-file-row" key={doc.document_id}>
                            <div className="rm-between">
                              <button
                                type="button"
                                className="rm-doc-btn"
                                onClick={() =>
                                  window.dispatchEvent(
                                    new CustomEvent("xingyu:read-doc", { detail: doc.document_id }),
                                  )
                                }
                              >
                                {doc.title}
                              </button>
                              <a
                                className="rm-text-btn"
                                href={studioUrl("editor", demo, { doc: doc.document_id })}
                                data-route-transition="none"
                              >
                                {t("更新", "Edit")}
                              </a>
                            </div>
                            <code className="rm-file-dir">{doc.changed_files[0]}</code>
                          </div>
                        ))}
                      </>
                    )}
                  </div>
                )}
              </div>
            </aside>
          )}
        </div>
      </div>

      {rewindTarget && (
        <RewindDialog
          target={rewindTarget}
          busy={rewindBusy}
          t={t}
          onCancel={() => !rewindBusy && setRewindTarget(undefined)}
          onConfirm={mode => void confirmRewind(mode)}
        />
      )}

      {deleteOpen && room && !demo && (
        <DeleteRoomDialog
          key={room}
          room={room}
          project={deleteProject ?? null}
          t={t}
          onCancel={() => setDeleteOpen(false)}
          onDeleted={({ deleteKnowledge, deletedSpaces, deletedDocuments }) => {
            const removed = room;
            setDeleteOpen(false);
            setRoom("");
            setStepCursor(-1);
            setNotice(
              deleteKnowledge
                ? t(
                    `已删除项目 #${removed} 及 ${deletedSpaces} 个知识空间（${deletedDocuments} 篇文档）`,
                    `Deleted project #${removed} with ${deletedSpaces} knowledge spaces (${deletedDocuments} docs)`,
                  )
                : t(`已删除项目 #${removed}`, `Deleted project #${removed}`),
            );
          }}
        />
      )}

      {diffOverlayOpen && roomParsedPatches.length > 0 && (
        <div
          className="rm-modal-backdrop"
          role="dialog"
          aria-modal="true"
          aria-label={t("代码变更对比", "Code diff review")}
          onClick={() => setDiffOverlayOpen(false)}
        >
          <div
            style={{ width: "min(1120px, 94vw)", maxHeight: "86vh", background: "var(--paper)", borderRadius: 14, border: "1px solid var(--rule)", padding: 14, display: "flex", flexDirection: "column", gap: 10 }}
            onClick={e => e.stopPropagation()}
          >
            <div className="rm-between">
              <strong style={{ fontSize: 14 }}>{t("代码变更对比（Diff2Html 视图）", "Code Diff Review")}</strong>
              <button type="button" className="rm-text-btn" onClick={() => setDiffOverlayOpen(false)}>
                {t("关闭", "Close")}
              </button>
            </div>
            <DiffViewer files={roomParsedPatches} defaultMode="split" zh={zh} />
          </div>
        </div>
      )}
    </div>
  );
}

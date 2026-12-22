import { useCallback, useEffect, useMemo, useState } from "react";
import { request, type StudioProps } from "../studio-kit";

export type Translate = StudioProps["locale"]["t"];

export type LocalSession = {
  agent: string;
  id: string;
  title: string;
  xy_tagged?: boolean;
  updated_at?: string;
};

export type LiveAgentStream = {
  task_id?: string;
  reply_to_id?: string;
  room: string;
  session: string;
  agent: string;
  model?: string;
  effort?: string;
  node_id?: string;
  phase: string;
  current_action: string;
  thought_tail?: string;
  output_tail?: string;
  recent_steps?: string[];
  files_touched?: string[];
  commands_run?: number;
  elapsed_s: number;
  updated_at: string;
};

export type RoomGitMeta = {
  branch?: string;
  head_sha?: string;
  dirty_files?: number;
  head_ts?: number;
  sessions?: LocalSession[];
  live_streams?: LiveAgentStream[];
};

export type RelayAgentState = {
  health: "ready" | "degraded" | "offline";
  busy?: boolean;
  active_tasks?: number;
  active_rooms?: string[];
  mode?: "full" | "qa_only";
  reason?: string;
  checked_at?: string;
};

export type Relay = {
  node_id: string;
  agents: string[];
  rooms: string[];
  last_seen_at: string;
  safe_mode: boolean;
  worktree_mode: boolean;
  rooms_meta?: Record<string, RoomGitMeta>;
  agent_states?: Record<string, RelayAgentState>;
};

export type Question = {
  id: string;
  room: string;
  from_agent: string;
  to_agent?: string;
  to_agents?: string[];
  broadcast?: boolean;
  body: string;
  at: string;
  session?: string;
  session_title?: string;
};

export type DecisionSummary = Question & {
  git_commit?: string;
  rejected_alternatives?: string[];
};

export type Message = Question & {
  kind: string;
  status: string;
  model?: string;
  effort?: string;
  target_node?: string;
  claimed_by_node?: string;
  reply_to_id?: string;
  git_commit?: string;
  snapshot_sha?: string;
  native_session_id?: string;
  rejected_alternatives?: string[];
  retracted?: boolean;
  retract_batch_id?: string;
  retract_mode?: string;
  rewind_event?: boolean;
};

export type Lease = {
  resource_key: string;
  holder_agent: string;
  room: string;
  expires_at: string;
  note: string;
};

/** 当前账号可进入的组织 / 租户列表（个人空间 + 被授权的组织项目）。 */
export type TenantSummary = {
  id: string;
  slug: string;
  name: string;
  tenant_type?: string;
  role?: string;
  current?: boolean;
};

export async function fetchMyTenants() {
  return request<{ tenants: TenantSummary[] }>("/api/v1/auth/tenants");
}

/** 把当前登录会话切到另一个所属组织；切换后当前账号的可见项目、成员与作战室随之变化。 */
export async function switchTenant(tenantId: string) {
  return request<{ ok: boolean; tenant: TenantSummary }>("/api/v1/auth/switch-tenant", {
    method: "POST",
    body: JSON.stringify({ tenant_id: tenantId }),
  });
}

export type HumanPresence = {
  id: string;
  display_name: string;
  handle?: string;
  email?: string;
  role?: string;
  room?: string;
  status?: string;
  online?: boolean;
  last_seen_at?: string;
};

export type RoomProject = {
  id: string;
  name: string;
  slug: string;
  owner_id?: string;
  owner_name?: string;
};

export type RoomProjectSpace = {
  id: string;
  name: string;
  slug: string;
  document_count: number;
  is_log?: boolean;
};

/** 房间对应的项目知识空间概况（作战实验室下的项目空间 + 自动记录子空间，用于删除时提示）。 */
export type RoomProjectSummary = {
  workspace_id: string;
  workspace_name: string;
  space_count: number;
  document_count?: number;
  spaces?: RoomProjectSpace[];
};

export type HumanDispatch = {
  id: string;
  room: string;
  from_agent: string;
  to_agent: string;
  body: string;
  at: string;
  assignee_id?: string;
  assignee_name?: string;
  status?: string;
};

export type Overview = {
  active_rooms?: string[];
  room_projects?: Record<string, RoomProjectSummary>;
  online_relays: Relay[];
  online_humans?: HumanPresence[];
  pending_decisions: Question[];
  recent_decisions: DecisionSummary[];
  active_leases: Lease[];
  live_streams?: LiveAgentStream[];
  knowledge_health?: {
    summary: {
      drifted_docs: number;
      stale_documents: number;
      open_proposals: number;
      open_conflicts: number;
    };
    drifted_docs: {
      document_id: string;
      title: string;
      changed_files: string[];
    }[];
  };
};

type Activity = {
  rooms: string[];
  messages: Message[];
  can_post: boolean;
  has_more?: boolean;
  next_cursor?: string;
  read_state?: Record<string, { last_read_at?: string; last_read_id?: string }>;
  unread?: Record<string, number>;
  unread_directed?: Record<string, number>;
};
export type Snapshot = Activity &
  Overview & {
    room: string;
    updated: Date;
    room_project?: RoomProject | null;
    room_members?: HumanPresence[];
    pending_human_dispatches?: HumanDispatch[];
  };

let activityEndpointSupported: boolean | null = null;
const ROOM_SNAPSHOT_CACHE = new Map<string, Snapshot>();

function normalizeStringArray(raw: unknown): string[] | undefined {
  if (!Array.isArray(raw)) return undefined;
  const items = raw.map(v => String(v ?? "").trim()).filter(Boolean);
  return items.length ? items : undefined;
}

const STREAM_CARRIER_PREFIX = "~stream:";
const LIVE_STREAM_STALE_MS = 45000;

function streamKey(s: Pick<LiveAgentStream, "room" | "session" | "agent">): string {
  return `${s.room.toLowerCase()}:${(s.session || "default").toLowerCase()}:${s.agent.toLowerCase()}`;
}

function normalizeRelay(relay: Relay): Relay {
  const rawMeta = (relay.rooms_meta ?? {}) as Record<string, unknown>;
  const embeddedStates = rawMeta._agent_states;
  const rawStates =
    relay.agent_states && Object.keys(relay.agent_states).length > 0
      ? relay.agent_states
      : embeddedStates && typeof embeddedStates === "object"
        ? (embeddedStates as Record<string, RelayAgentState>)
        : undefined;

  let agent_states: Record<string, RelayAgentState> | undefined;
  if (rawStates) {
    agent_states = {};
    for (const [k, v] of Object.entries(rawStates)) {
      if (v && typeof v === "object") {
        agent_states[k.toLowerCase()] = v;
      }
    }
  }

  let rooms_meta = relay.rooms_meta;
  if (Object.keys(rawMeta).some(k => k.startsWith("_"))) {
    const cleanMeta: Record<string, RoomGitMeta> = {};
    for (const [k, v] of Object.entries(rawMeta)) {
      if (!k.startsWith("_") && v && typeof v === "object") {
        cleanMeta[k] = v as RoomGitMeta;
      }
    }
    rooms_meta = cleanMeta;
  }

  return {
    ...relay,
    rooms_meta,
    ...(agent_states ? { agent_states } : {}),
  };
}

function mergeActiveStreams(relays: Relay[], extra: LiveAgentStream[] = [], roomFilter = ""): LiveAgentStream[] {
  const now = Date.now();
  const byKey = new Map<string, LiveAgentStream>();
  const targetRoom = roomFilter.trim().toLowerCase();
  const ingest = (item?: LiveAgentStream) => {
    if (!item || !item.agent || !item.room) return;
    if (targetRoom && item.room.toLowerCase() !== targetRoom) return;
    if (item.phase === "done" || item.phase === "aborted") return;
    const ts = Date.parse(item.updated_at || "");
    if (!Number.isNaN(ts) && now - ts > LIVE_STREAM_STALE_MS) return;
    const k = streamKey(item);
    const prev = byKey.get(k);
    const prevTs = prev ? Date.parse(prev.updated_at || "") : NaN;
    if (!prev || (!Number.isNaN(ts) && (Number.isNaN(prevTs) || ts >= prevTs))) {
      byKey.set(k, item);
    }
  };
  for (const r of relays) {
    for (const meta of Object.values(r.rooms_meta ?? {})) {
      for (const st of meta.live_streams ?? []) ingest(st);
    }
  }
  for (const st of extra) ingest(st);
  return [...byKey.values()];
}

/** 用全量活动流补齐 Overview 中被截断的待确认正文、会话标识与已排除备选方案。 */
function enrichSnapshot(room: string, overview: Overview, activity: Activity, discoveredRooms: Set<string>): Snapshot {
  const byId = new Map<string, Message>();
  const recentById = new Map<string, DecisionSummary>();
  for (const d of overview.recent_decisions ?? []) recentById.set(d.id, d);

  const messages = (activity.messages ?? []).map((msg): Message => {
    const rec = recentById.get(msg.id);
    const merged: Message = {
      ...msg,
      git_commit: msg.git_commit || rec?.git_commit,
      rejected_alternatives: msg.rejected_alternatives ?? normalizeStringArray(rec?.rejected_alternatives),
    };
    byId.set(merged.id, merged);
    return merged;
  });

  const pending_decisions = (overview.pending_decisions ?? []).map((q): Question => {
    const full = byId.get(q.id);
    return full
      ? {
          ...q,
          body: full.body.length >= q.body.length ? full.body : q.body,
          session: q.session || full.session,
          session_title: q.session_title || full.session_title,
          to_agent: q.to_agent || full.to_agent,
        }
      : q;
  });

  const recent_decisions = (overview.recent_decisions ?? []).map((d): DecisionSummary => {
    const full = byId.get(d.id);
    return full
      ? {
          ...d,
          body: full.body.length >= d.body.length ? full.body : d.body,
          session: d.session || full.session,
          session_title: d.session_title || full.session_title,
          git_commit: d.git_commit || full.git_commit,
          rejected_alternatives: normalizeStringArray(d.rejected_alternatives) ?? full.rejected_alternatives,
        }
      : {
          ...d,
          rejected_alternatives: normalizeStringArray(d.rejected_alternatives),
        };
  });

  const rawRelays = (overview.online_relays ?? []).map(normalizeRelay);
  const live_streams = mergeActiveStreams(rawRelays, overview.live_streams ?? [], room);
  const online_relays = rawRelays.filter(r => !r.node_id.startsWith(STREAM_CARRIER_PREFIX));

  const rooms = new Set([...(activity.rooms ?? []), ...discoveredRooms]);
  return {
    ...overview,
    ...activity,
    online_relays,
    live_streams,
    messages,
    pending_decisions,
    recent_decisions,
    room,
    rooms: [...rooms],
    updated: new Date(),
  };
}

export function seedRoomOverview(raw: unknown) {
  if (!raw || typeof raw !== "object" || ROOM_SNAPSHOT_CACHE.has("")) return;
  const ov = raw as Partial<Overview>;
  const relays = (Array.isArray(ov.online_relays) ? ov.online_relays : []).map(normalizeRelay);
  const pending = Array.isArray(ov.pending_decisions) ? ov.pending_decisions : [];
  const recent = Array.isArray(ov.recent_decisions) ? ov.recent_decisions : [];
  const leases = Array.isArray(ov.active_leases) ? ov.active_leases : [];
  const onlineHumans = Array.isArray(ov.online_humans) ? (ov.online_humans as HumanPresence[]) : [];
  const activeRooms = Array.isArray(ov.active_rooms) ? ov.active_rooms : [];
  const rooms = [...new Set([
    ...activeRooms,
    ...relays.flatMap(n => n.rooms ?? []),
    ...leases.map(l => l.room),
    ...pending.map(p => p.room),
    ...recent.map(r => r.room),
  ].filter(Boolean))];
  const messages: Message[] = [
    ...pending.map(q => ({ ...q, kind: "question", status: "open" })),
    ...recent.map(d => ({
      ...d,
      kind: "decision",
      status: "closed",
      rejected_alternatives: normalizeStringArray(d.rejected_alternatives),
    })),
  ].sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
  ROOM_SNAPSHOT_CACHE.set("", {
    active_rooms: activeRooms,
    online_relays: relays,
    online_humans: onlineHumans,
    pending_decisions: pending,
    recent_decisions: recent,
    active_leases: leases,
    knowledge_health: ov.knowledge_health,
    rooms,
    messages,
    can_post: true,
    room: "",
    updated: new Date(),
  });
}

async function readRoom(room: string, signal: AbortSignal): Promise<Snapshot> {
  const query = room ? "?room=" + encodeURIComponent(room) : "";
  const overviewPromise = request<Overview>("/api/v1/war-room/overview" + query, { signal });
  const activityPromise = activityEndpointSupported === false
    ? Promise.resolve<Activity | null>(null)
    : request<Activity>("/api/v1/war-room/activity" + query, { signal })
        .then(res => { activityEndpointSupported = true; return res; })
        .catch(() => { activityEndpointSupported = false; return null; });

  const peoplePromise = request<{
    room_project?: RoomProject | null;
    room_members?: HumanPresence[];
    pending_human_dispatches?: HumanDispatch[];
  }>("/api/v1/war-room/people" + query, { signal }).catch(() => null);

  const [overview, directActivity, people] = await Promise.all([overviewPromise, activityPromise, peoplePromise]);
  const discoveredRooms = new Set([
    ...(overview.active_rooms ?? []),
    ...overview.online_relays.flatMap(node => node.rooms ?? []),
    ...overview.active_leases.map(item => item.room),
    ...overview.pending_decisions.map(item => item.room),
    ...overview.recent_decisions.map(item => item.room),
  ].filter(Boolean));

  let activity: Activity;
  if (directActivity) {
    activity = directActivity;
  } else {
    const targetRooms = room ? [room] : [...discoveredRooms].slice(0, 3);
    const settled = await Promise.all(targetRooms.map(async (rName) => {
      try {
        const res = await callMcpTool<{ messages?: Array<Record<string, unknown>> }>("room_read", { room: rName, limit: 30, full: true });
        return (res.messages ?? []).map((m): Message => {
          const meta = (m.metadata && typeof m.metadata === "object" ? m.metadata : {}) as Record<string, unknown>;
          return {
            id: String(m.id ?? crypto.randomUUID()),
            room: String(m.room ?? rName),
            kind: String(m.kind ?? "status"),
            status: String(m.status ?? "open"),
            from_agent: String(m.from_agent ?? "agent"),
            to_agent: m.to_agent ? String(m.to_agent) : undefined,
            body: String(m.body ?? ""),
            target_node: m.target_node ? String(m.target_node) : undefined,
            claimed_by_node: m.claimed_by_node ? String(m.claimed_by_node) : undefined,
            at: String(m.created_at ?? m.at ?? new Date().toISOString()),
            session: meta.session ? String(meta.session) : undefined,
            session_title: meta.session_title ? String(meta.session_title) : undefined,
            model: meta.model ? String(meta.model) : (m.model ? String(m.model) : undefined),
            effort: meta.effort ? String(meta.effort) : (m.effort ? String(m.effort) : undefined),
            reply_to_id: meta.reply_to_id ? String(meta.reply_to_id) : undefined,
            git_commit: meta.git_commit ? String(meta.git_commit) : undefined,
            snapshot_sha: meta.snapshot_sha ? String(meta.snapshot_sha) : undefined,
            native_session_id: meta.native_session_id ? String(meta.native_session_id) : undefined,
            rejected_alternatives: normalizeStringArray(meta.rejected_alternatives),
            retracted: Boolean(meta.retracted || m.retracted),
            retract_batch_id: meta.retract_batch_id ? String(meta.retract_batch_id) : undefined,
            retract_mode: meta.retract_mode ? String(meta.retract_mode) : undefined,
            rewind_event: Boolean(meta.rewind_event || m.rewind_event),
          };
        });
      } catch {
        return [] as Message[];
      }
    }));
    const fetched = settled.flat();
    if (!fetched.length) {
      for (const q of overview.pending_decisions ?? []) {
        fetched.push({ ...q, kind: "question", status: "open" });
      }
      for (const d of overview.recent_decisions ?? []) {
        fetched.push({
          ...d,
          kind: "decision",
          status: "closed",
          rejected_alternatives: normalizeStringArray(d.rejected_alternatives),
        });
      }
    }
    fetched.sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
    activity = { rooms: [...discoveredRooms], messages: fetched, can_post: true };
  }

  const snap: Snapshot = {
    ...enrichSnapshot(room, overview, activity, discoveredRooms),
    ...(people ?? {}),
  };
  ROOM_SNAPSHOT_CACHE.set(room, snap);
  return snap;
}

/** 游标加载更早的作战室消息（before=当前最旧消息 id）。 */
export async function fetchOlderActivity(room: string, before: string, limit = 50): Promise<Activity> {
  const params = new URLSearchParams();
  if (room) params.set("room", room);
  if (before) params.set("before", before);
  params.set("limit", String(limit));
  return request<Activity>("/api/v1/war-room/activity?" + params.toString());
}

/** 推进当前用户在该房间的阅读游标（缺省推进到最新一条）。 */
export async function markRoomRead(room: string, messageId?: string) {
  return request<{ ok: boolean; room: string; last_read_at?: string; last_read_id?: string }>("/api/v1/war-room/read", {
    method: "POST",
    body: JSON.stringify({ room, message_id: messageId || "" }),
  });
}

/** 前台可见时定时刷新并接入 SSE 实时事件流；切换房间或离开后丢弃旧读请求。 */
const EMPTY_ROOMS: string[] = [];
export function useRoom(room: string) {
  const [data, setData] = useState<Snapshot | undefined>(() => ROOM_SNAPSHOT_CACHE.get(room));
  const [failure, setFailure] = useState<{ room: string; reason: string }>();
  const [tick, setTick] = useState(0);
  const [live, setLive] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    let timer = 0;
    let loading = false;
    const sseStreams = new Map<string, LiveAgentStream>();

    function syncLiveStreams(base: LiveAgentStream[]): LiveAgentStream[] {
      const merged = mergeActiveStreams([], [...base, ...sseStreams.values()], room);
      sseStreams.clear();
      for (const st of merged) sseStreams.set(streamKey(st), st);
      return merged;
    }

    async function load(force = false) {
      if ((!force && document.hidden) || loading) return;
      loading = true;
      window.clearTimeout(timer);
      try {
        const fresh = await readRoom(room, controller.signal);
        if (!controller.signal.aborted) {
          setFailure(undefined);
          setData({ ...fresh, live_streams: syncLiveStreams(fresh.live_streams ?? []) });
        }
      } catch (err) {
        if (!controller.signal.aborted) setFailure({ room, reason: err instanceof Error ? err.message : String(err) });
      } finally {
        loading = false;
        if (!controller.signal.aborted) timer = window.setTimeout(() => void load(false), 20000);
      }
    }
    void load(true);
    const beat = () => {
      if (!document.hidden) void heartbeatPresence(room, "online").catch(() => {});
    };
    beat();
    const presenceTimer = window.setInterval(beat, 20000);
    const onVisible = () => { if (!document.hidden) { beat(); void load(false); } };
    document.addEventListener("visibilitychange", onVisible);

    const pruneTimer = window.setInterval(() => {
      if (controller.signal.aborted || sseStreams.size === 0) return;
      const fresh = syncLiveStreams([]);
      setData(prev => {
        if (!prev || prev.room !== room) return prev;
        if ((prev.live_streams?.length ?? 0) === fresh.length) return prev;
        return { ...prev, live_streams: fresh };
      });
    }, 5000);

    const es = new EventSource("/api/engine/api/v1/events/stream", { withCredentials: true });
    es.onopen = () => setLive(true);
    es.onmessage = (ev) => {
      try {
        const parsed = JSON.parse(String(ev.data || "")) as {
          event?: string;
          data?: { done?: boolean; stream?: LiveAgentStream };
        };
        if (parsed?.event === "war_room.stream" && parsed.data?.stream) {
          const st = parsed.data.stream;
          if (!room || st.room.toLowerCase() === room.toLowerCase()) {
            const k = streamKey(st);
            const isDone = Boolean(parsed.data.done || st.phase === "done" || st.phase === "aborted");
            if (isDone) {
              sseStreams.delete(k);
              setData(prev =>
                prev && prev.room === room
                  ? { ...prev, live_streams: (prev.live_streams ?? []).filter(x => streamKey(x) !== k) }
                  : prev,
              );
              void load(false);
            } else {
              sseStreams.set(k, st);
              const nextList = syncLiveStreams([]);
              setData(prev =>
                prev && prev.room === room
                  ? { ...prev, live_streams: nextList, updated: new Date() }
                  : prev,
              );
            }
          }
          return;
        }
      } catch {
        // Non-JSON or generic event falls through to refresh
      }
      void load(false);
    };
    es.onerror = () => setLive(false);

    return () => {
      controller.abort();
      window.clearTimeout(timer);
      window.clearInterval(pruneTimer);
      window.clearInterval(presenceTimer);
      document.removeEventListener("visibilitychange", onVisible);
      es.close();
    };
  }, [room, tick]);

  // 切换房间或手动刷新时才重建 effect；必须保持引用稳定，否则 LiveRooms 的 onData effect 会陷入无限重渲染。
  const refresh = useCallback(() => setTick(n => n + 1), []);
  const snapshot = useMemo(() => ({
    data: data?.room === room ? data : undefined,
    rooms: data?.rooms ?? EMPTY_ROOMS,
    failure: failure?.room === room ? failure.reason : "",
    live,
    refresh,
  }), [data, room, failure, live, refresh]);
  return snapshot;
}

/** 收件人列表：优先规范数组 to_agents，兼容旧的逗号分隔 to_agent；空数组表示广播。 */
export function recipientNames(m: { to_agent?: string; to_agents?: string[] }): string[] {
  if (m.to_agents && m.to_agents.length > 0) return m.to_agents.filter(Boolean);
  if (m.to_agent) {
    return m.to_agent
      .split(",")
      .map(s => s.trim().replace(/^@/, ""))
      .filter(Boolean);
  }
  return [];
}

/** 判断一条消息是否发给指定 agent（忽略大小写）。 */
export function isAddressedTo(m: { to_agent?: string; to_agents?: string[] }, agent: string): boolean {
  const target = agent.trim().toLowerCase();
  if (!target) return false;
  if ((m.to_agent || "").trim().toLowerCase() === target) return true;
  return recipientNames(m).some(name => name.toLowerCase() === target);
}

export type Post = {
  kind: "dispatch" | "status" | "question" | "decision" | "handoff" | "review";
  room: string;
  body: string;
  session?: string;
  session_title?: string;
  target_node?: string;
  to_agent?: string;
  to_agents?: string[];
  broadcast?: boolean;
  to_human?: string;
  reply_to_id?: string;
  confirm_stale?: boolean;
  native_session_id?: string;
  model?: string;
  effort?: string;
  auto_attach?: boolean;
  git_commit?: string;
  rejected_alternatives?: string[];
};

type Receipt = { message_id: string; warning?: string };
type McpResponse = { error?: { message: string }; result?: { content: { text: string }[] } };

async function callMcpTool<T>(name: string, args: Record<string, unknown>): Promise<T> {
  const reply = await request<McpResponse>("/mcp", {
    method: "POST",
    body: JSON.stringify({ jsonrpc: "2.0", id: crypto.randomUUID(), method: "tools/call", params: { name, arguments: args } }),
  });
  if (reply.error) throw new Error(reply.error.message);
  return JSON.parse(reply.result?.content?.[0]?.text || "{}") as T;
}

/** 人类成员在作战室内的在线心跳（页面可见时由 useRoom 定时调用）。 */
export async function heartbeatPresence(room: string, status: "online" | "away" = "online") {
  return request<{ ok: boolean }>("/api/v1/war-room/presence", {
    method: "POST",
    body: JSON.stringify({ room, status }),
  });
}

/** 读取项目成员、在线同事与待同事接手的派单。 */
export async function fetchRoomPeople(room: string) {
  const query = room ? "?room=" + encodeURIComponent(room) : "";
  return request<{
    room_project?: RoomProject | null;
    room_members?: HumanPresence[];
    online_humans?: HumanPresence[];
    pending_human_dispatches?: HumanDispatch[];
  }>("/api/v1/war-room/people" + query);
}

/** 邀请已有星屿账号的同事加入当前房间绑定的组织项目。 */
export async function inviteRoomMember(room: string, email: string, role: "admin" | "editor" | "viewer" = "editor") {
  return request<HumanPresence>("/api/v1/war-room/invite", {
    method: "POST",
    body: JSON.stringify({ room, email, role }),
  });
}

/** 同事接手一条指派给自己的派单。 */
export async function claimRoomMessage(messageId: string) {
  return request<{ ok: boolean; status: string; claimed_by?: string }>("/api/v1/war-room/claim", {
    method: "POST",
    body: JSON.stringify({ message_id: messageId }),
  });
}

/** 复用 MCP 协作总线的 writer 鉴权、派单路由及多机防冲突校验。 */
export async function postMessage(post: Post): Promise<Receipt> {
  const item = await callMcpTool<Receipt>("room_post", { ...post, from_agent: "human" });
  if (!item.message_id) throw new Error("Missing message receipt");
  return item;
}

/** 通过 MCP room_lease 申请、续期或释放文件锁。 */
export async function leaseResource(input: {
  room: string;
  resource_key: string;
  agent_name: string;
  action: "acquire" | "renew" | "release";
  ttl_minutes?: number;
  note?: string;
}) {
  return callMcpTool<Record<string, unknown>>("room_lease", input);
}

/** 将协作中确认的关键决策一键沉淀到长期记忆。 */
export async function distillDecisionToMemory(room: string, body: string) {
  return request("/api/v1/memories", {
    method: "POST",
    body: JSON.stringify({
      memory_type: "decision",
      title: `[#${room}] Decision`,
      content: body,
      confidence: 0.95,
    }),
  });
}

export type RewindMode = "full" | "messages_and_docs" | "messages";

export type RewindInput = {
  room: string;
  session?: string;
  action?: "rewind_to" | "retract_one" | "restore";
  to_message_id?: string;
  retract_id?: string;
  batch_id?: string;
  mode?: RewindMode;
  reason?: string;
};

export type RewindResponse = {
  ok: boolean;
  batch_id: string;
  room: string;
  session?: string;
  retracted_count?: number;
  restored_messages?: number;
  restored_docs?: number;
  doc_rollbacks?: Array<{ document_id: string; title?: string; action: string }>;
  local_pending?: boolean;
};

/** 触发四层检查点撤回 / 回退或按 batch_id 一键撤销回退。 */
export async function rewindRoom(input: RewindInput): Promise<RewindResponse> {
  return request<RewindResponse>("/api/v1/war-room/rewind", {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export type DeleteRoomResponse = {
  ok: boolean;
  room: string;
  delete_knowledge: boolean;
  deleted_messages: number;
  deleted_spaces: number;
  deleted_documents: number;
  deleted_bindings: number;
  workspace_id?: string;
  workspace_name?: string;
  workspace_archived?: boolean;
};

/** 删除项目（房间）；勾选后同时删除该项目绑定的知识空间时必须提供完整项目名作为确认。 */
export async function deleteRoom(room: string, opts: { deleteKnowledge: boolean; confirmName?: string }): Promise<DeleteRoomResponse> {
  return request<DeleteRoomResponse>("/api/v1/war-room/rooms/" + encodeURIComponent(room), {
    method: "DELETE",
    body: JSON.stringify({
      delete_knowledge: opts.deleteKnowledge,
      confirm_name: opts.deleteKnowledge ? opts.confirmName ?? "" : "",
    }),
  });
}

export function time(value: string, lang: string) {
  return new Date(value).toLocaleString(lang === "zh" ? "zh-CN" : "en-US", {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  });
}

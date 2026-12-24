import { request } from "../studio-kit";

export type ChatMember = {
  member_type: "human" | "agent";
  member_id: string;
  role: string;
  display_name?: string;
  handle?: string;
  muted?: boolean;
  muted_until?: string;
};

export type Conversation = {
  id: string;
  kind: "dm" | "group" | "room";
  room: string;
  project_id?: string;
  title: string;
  created_at: string;
  updated_at: string;
  members: ChatMember[];
  last_message?: string;
  last_from?: string;
  last_at?: string;
  unread: number;
  auto_digest?: boolean;
  announcement?: string;
  description?: string;
  avatar_url?: string;
  model?: string;
  muted_all?: boolean;
  muted_all_until?: string;
  slow_mode_seconds?: number;
  pinned_message_id?: string;
  pinned_by?: string;
  pinned_at?: string;
  pinned_body?: string;
  pinned_from?: string;
  archived?: boolean;
  my_role?: string;
  my_member_id?: string;
};

export type AgentProfile = {
  id?: string;
  handle: string;
  display_name: string;
  avatar_url?: string;
  runtime_kind: string;
  capabilities?: Record<string, unknown>;
  visibility: string;
  status: string;
  owner_principal_id?: string;
  owner_name?: string;
  scope?: "mine" | "org" | string;
  online: boolean;
  nodes?: string[];
  rooms?: string[];
  last_seen_at?: string;
  source?: string;
};

export type ChatMessage = {
  id: string;
  conversation_id: string;
  room: string;
  kind: string;
  status: string;
  from_agent: string;
  to_agent?: string;
  to_agents?: string[];
  broadcast?: boolean;
  mentions?: string[];
  body: string;
  at: string;
  reply_to_id?: string;
  references?: string[];
  sources?: string[];
  model?: string;
  retracted?: boolean;
};

export type ConversationPage = { data: Conversation[]; has_more: boolean; next_cursor: string };

export type FeatureFlags = {
  conv_tasks: boolean;
  conv_search: boolean;
  conv_sse: boolean;
  conv_rename: boolean;
  conv_delete: boolean;
  conv_mention_guard: boolean;
};

export async function getFeatures(): Promise<Partial<FeatureFlags>> {
  const res = await request<{ data: Partial<FeatureFlags> }>("/api/v1/features");
  return res.data ?? {};
}
export type MessagePage = { data: ChatMessage[]; has_more: boolean; next_cursor: string; unread: number };

export function recipientList(m: { to_agent?: string; to_agents?: string[] }): string[] {
  if (m.to_agents && m.to_agents.length > 0) return m.to_agents;
  return (m.to_agent || "").split(",").map(s => s.trim().replace(/^@/, "")).filter(Boolean);
}

export function isBroadcast(m: { to_agent?: string; to_agents?: string[]; broadcast?: boolean }): boolean {
  return Boolean(m.broadcast) || recipientList(m).length === 0;
}

export async function listAgents(): Promise<AgentProfile[]> {
  const res = await request<{ data: AgentProfile[] }>("/api/v1/agents");
  return res.data ?? [];
}

export type AgentProfileInput = {
  handle?: string;
  display_name?: string;
  avatar_url?: string;
  runtime_kind?: string;
  capabilities?: Record<string, unknown>;
  visibility?: string;
};

export async function createAgentProfile(input: AgentProfileInput): Promise<AgentProfile> {
  const res = await request<{ data: AgentProfile }>("/api/v1/agents", { method: "POST", body: JSON.stringify(input) });
  return res.data;
}

export async function updateAgentProfile(handle: string, patch: AgentProfileInput): Promise<AgentProfile> {
  const res = await request<{ data: AgentProfile }>("/api/v1/agents/" + encodeURIComponent(handle), {
    method: "PATCH",
    body: JSON.stringify(patch),
  });
  return res.data;
}

export async function disableAgentProfile(handle: string): Promise<void> {
  await request("/api/v1/agents/" + encodeURIComponent(handle), { method: "DELETE" });
}

type WarRoomListItem = {
  room: string;
  last_at?: string;
  messages?: number;
  last_message?: string;
  last_from?: string;
  participants?: string[];
};

type WarRoomActivityItem = {
  id: string;
  room: string;
  kind?: string;
  status?: string;
  from_agent?: string;
  to_agent?: string;
  to_agents?: string[];
  broadcast?: boolean;
  body?: string;
  at?: string;
  reply_to_id?: string;
  model?: string;
  retracted?: boolean;
};

const PSEUDO_SENDERS = new Set(["human", "system", "orchestrator", "xingyu-compactor", "xingyu-engine", "agent", ""]);

export function parseTimeMs(raw?: string): number {
  if (!raw) return 0;
  let s = String(raw).trim();
  if (!s) return 0;
  if (/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}/.test(s)) s = s.replace(" ", "T");
  s = s.replace(/([+-]\d{2})$/, "$1:00");
  if (/\+00:00$/.test(s)) s = s.replace(/\+00:00$/, "Z");
  const ms = Date.parse(s);
  return Number.isNaN(ms) ? 0 : ms;
}

function isVirtualRoomId(id: string): boolean {
  return id.startsWith("room:");
}

type RoomActualStat = { participants: Set<string>; lastMsg: string; lastFrom: string; lastAt: string; lastMs: number };

function buildRoomActualStats(items: WarRoomActivityItem[]): Map<string, RoomActualStat> {
  const map = new Map<string, RoomActualStat>();
  for (const m of items) {
    const rk = String(m.room || "").trim();
    if (!rk || m.retracted) continue;
    const lk = rk.toLowerCase();
    let st = map.get(lk);
    if (!st) {
      st = { participants: new Set(), lastMsg: "", lastFrom: "", lastAt: "", lastMs: 0 };
      map.set(lk, st);
    }
    const fromA = String(m.from_agent || "").trim().replace(/^@/, "");
    if (fromA && !PSEUDO_SENDERS.has(fromA.toLowerCase())) st.participants.add(fromA);
    const tos = Array.isArray(m.to_agents) ? m.to_agents : (m.to_agent ? m.to_agent.split(",") : []);
    for (const raw of tos) {
      const t = String(raw || "").trim().replace(/^@/, "");
      if (t && !PSEUDO_SENDERS.has(t.toLowerCase())) st.participants.add(t);
    }
    const ms = parseTimeMs(m.at);
    if (ms >= st.lastMs) {
      st.lastMs = ms;
      st.lastAt = m.at || "";
      st.lastFrom = fromA;
      st.lastMsg = String(m.body || "").replace(/\s+/g, " ").trim().slice(0, 120);
    }
  }
  return map;
}

function synthesizeRoomConversation(r: WarRoomListItem, agents: AgentProfile[], stat?: RoomActualStat): Conversation {
  const rk = r.room;
  const byAg = new Map(agents.map(a => [a.handle.toLowerCase(), a]));
  const participants = new Set<string>(stat ? [...stat.participants] : []);
  if (Array.isArray(r.participants)) {
    for (const p of r.participants) {
      const clean = String(p || "").trim().replace(/^@/, "");
      if (clean && !PSEUDO_SENDERS.has(clean.toLowerCase())) participants.add(clean);
    }
  }
  const ts = r.last_at || stat?.lastAt || new Date().toISOString();
  const lastMessage = String(r.last_message || stat?.lastMsg || "").replace(/\s+/g, " ").trim().slice(0, 120);
  const lastFrom = r.last_from || stat?.lastFrom || "";
  return {
    id: "room:" + rk,
    kind: "room",
    room: rk,
    title: rk,
    created_at: ts,
    updated_at: ts,
    last_at: ts,
    last_from: lastFrom,
    last_message: lastMessage || `${r.messages ?? 0} 条工作室协作消息`,
    unread: 0,
    my_role: "owner",
    members: [...participants].map(h => {
      const a = byAg.get(h.toLowerCase());
      return {
        member_type: "agent" as const,
        member_id: h,
        role: "member",
        display_name: a?.display_name || h,
        handle: h,
      };
    }),
  };
}

export async function listConversations(cursor?: string, limit = 30): Promise<ConversationPage> {
  const q = new URLSearchParams({ limit: String(limit) });
  if (cursor) q.set("cursor", cursor);
  if (cursor) {
    return request<ConversationPage>("/api/v1/conversations?" + q.toString());
  }
  const [page, roomsRes, actRes, agentsRes] = await Promise.all([
    request<ConversationPage>("/api/v1/conversations?" + q.toString()),
    request<{ rooms?: WarRoomListItem[] }>("/api/v1/war-room/rooms").catch(() => ({ rooms: [] as WarRoomListItem[] })),
    request<{ messages?: WarRoomActivityItem[] }>("/api/v1/war-room/activity?limit=100").catch(() => ({ messages: [] as WarRoomActivityItem[] })),
    listAgents().catch(() => [] as AgentProfile[]),
  ]);
  const stats = buildRoomActualStats(actRes.messages ?? []);
  const existingRooms = new Set((page.data ?? []).map(c => (c.room || "").toLowerCase()).filter(Boolean));
  const extra = (roomsRes.rooms ?? [])
    .filter(r => r.room && !existingRooms.has(r.room.toLowerCase()))
    .map(r => synthesizeRoomConversation(r, agentsRes, stats.get(r.room.toLowerCase())));
  if (!extra.length) return page;
  const merged = [...(page.data ?? []), ...extra].sort((a, b) =>
    parseTimeMs(b.last_at || b.updated_at) - parseTimeMs(a.last_at || a.updated_at),
  );
  return { ...page, data: merged };
}

export async function createConversation(input: {
  kind: "dm" | "group";
  title?: string;
  members: { type: "agent" | "human"; id: string }[];
}): Promise<{ id: string; created: boolean; conversation: Conversation }> {
  return request("/api/v1/conversations", { method: "POST", body: JSON.stringify(input) });
}

export async function getConversation(id: string): Promise<Conversation> {
  if (isVirtualRoomId(id)) {
    const rk = id.slice(5);
    const [roomsRes, actRes, agents] = await Promise.all([
      request<{ rooms?: WarRoomListItem[] }>("/api/v1/war-room/rooms").catch(() => ({ rooms: [] as WarRoomListItem[] })),
      request<{ messages?: WarRoomActivityItem[] }>("/api/v1/war-room/activity?room=" + encodeURIComponent(rk) + "&limit=100").catch(() => ({ messages: [] as WarRoomActivityItem[] })),
      listAgents().catch(() => [] as AgentProfile[]),
    ]);
    const stats = buildRoomActualStats(actRes.messages ?? []);
    const hit = (roomsRes.rooms ?? []).find(r => r.room === rk) ?? { room: rk };
    return synthesizeRoomConversation(hit, agents, stats.get(rk.toLowerCase()));
  }
  const res = await request<{ data: Conversation }>("/api/v1/conversations/" + encodeURIComponent(id));
  return res.data;
}

export async function renameConversation(id: string, title: string): Promise<{ id: string; title: string }> {
  const res = await request<{ data: { id: string; title: string } }>(
    "/api/v1/conversations/" + encodeURIComponent(id),
    { method: "PATCH", body: JSON.stringify({ title }) },
  );
  return res.data;
}

export async function setConversationAutoDigest(id: string, enabled: boolean): Promise<{ id: string; auto_digest: boolean }> {
  const res = await request<{ data: { id: string; auto_digest: boolean } }>(
    "/api/v1/conversations/" + encodeURIComponent(id),
    { method: "PATCH", body: JSON.stringify({ auto_digest: enabled }) },
  );
  return res.data;
}

export async function setConversationAnnouncement(id: string, announcement: string): Promise<{ id: string; announcement: string }> {
  const res = await request<{ data: { id: string; announcement: string } }>(
    "/api/v1/conversations/" + encodeURIComponent(id),
    { method: "PATCH", body: JSON.stringify({ announcement }) },
  );
  return res.data;
}

export async function setConversationModel(id: string, model: string): Promise<{ id: string; model: string }> {
  const res = await request<{ data: { id: string; model: string } }>(
    "/api/v1/conversations/" + encodeURIComponent(id),
    { method: "PATCH", body: JSON.stringify({ model }) },
  );
  return res.data;
}

export async function setConversationProfile(
  id: string,
  patch: { title?: string; description?: string; avatar_url?: string },
): Promise<{ id: string; title?: string; description?: string; avatar_url?: string }> {
  const res = await request<{ data: { id: string; title?: string; description?: string; avatar_url?: string } }>(
    "/api/v1/conversations/" + encodeURIComponent(id),
    { method: "PATCH", body: JSON.stringify(patch) },
  );
  return res.data;
}

export async function setGroupMutedAll(id: string, muted: boolean, until = ""): Promise<{ id: string; muted_all: boolean; muted_all_until?: string }> {
  const res = await request<{ data: { id: string; muted_all: boolean; muted_all_until?: string } }>(
    "/api/v1/conversations/" + encodeURIComponent(id),
    { method: "PATCH", body: JSON.stringify({ muted_all: muted, muted_all_until: until }) },
  );
  return res.data;
}

export async function setConversationSlowMode(id: string, seconds: number): Promise<{ id: string; slow_mode_seconds: number }> {
  const res = await request<{ data: { id: string; slow_mode_seconds: number } }>(
    "/api/v1/conversations/" + encodeURIComponent(id),
    { method: "PATCH", body: JSON.stringify({ slow_mode_seconds: seconds }) },
  );
  return res.data;
}

export async function setConversationArchived(id: string, archived: boolean): Promise<{ id: string; archived: boolean }> {
  const res = await request<{ data: { id: string; archived: boolean } }>(
    "/api/v1/conversations/" + encodeURIComponent(id),
    { method: "PATCH", body: JSON.stringify({ archived }) },
  );
  return res.data;
}

export async function transferConversationOwner(id: string, memberId: string): Promise<{ owner_id: string; previous_owner_id: string }> {
  return request(
    "/api/v1/conversations/" + encodeURIComponent(id) + "/transfer-owner",
    { method: "POST", body: JSON.stringify({ member_id: memberId }) },
  );
}

export async function leaveConversation(id: string): Promise<{ left: boolean }> {
  return request(
    "/api/v1/conversations/" + encodeURIComponent(id) + "/leave",
    { method: "POST", body: JSON.stringify({}) },
  );
}

export async function dissolveConversation(id: string): Promise<{ dissolved: boolean; conversation_id: string }> {
  return request(
    "/api/v1/conversations/" + encodeURIComponent(id) + "/dissolve",
    { method: "POST", body: JSON.stringify({}) },
  );
}

export type GroupInvite = {
  id: string;
  conversation_id: string;
  token: string;
  requires_approval: boolean;
  expires_at?: string;
  max_uses: number;
  uses: number;
  revoked_at?: string;
  created_at: string;
  join_path: string;
};

export type JoinRequest = {
  id: string;
  user_id: string;
  display_name: string;
  status: string;
  invite_id?: string;
  created_at: string;
  decided_at?: string;
  decided_by?: string;
};

export type InvitePreview = {
  token: string;
  conversation_id: string;
  title: string;
  requires_approval: boolean;
  max_uses: number;
  uses: number;
  expires_at?: string;
  valid: boolean;
  reason?: string;
  already_member: boolean;
};

export async function createInvite(id: string, input: { requires_approval?: boolean; max_uses?: number; expires_in_seconds?: number }): Promise<GroupInvite> {
  const res = await request<{ ok: boolean; invite: GroupInvite }>(
    "/api/v1/conversations/" + encodeURIComponent(id) + "/invites",
    { method: "POST", body: JSON.stringify(input) },
  );
  return res.invite;
}

export async function listInvites(id: string): Promise<GroupInvite[]> {
  if (isVirtualRoomId(id)) return [];
  const res = await request<{ data?: GroupInvite[] }>("/api/v1/conversations/" + encodeURIComponent(id) + "/invites");
  return res.data ?? [];
}

export async function revokeInvite(id: string, inviteId: string): Promise<void> {
  await request(
    "/api/v1/conversations/" + encodeURIComponent(id) + "/invites/" + encodeURIComponent(inviteId),
    { method: "DELETE" },
  );
}

export async function previewInvite(token: string): Promise<InvitePreview> {
  const res = await request<{ data: InvitePreview }>("/api/v1/conversation-invites/" + encodeURIComponent(token));
  return res.data;
}

export async function joinInvite(token: string): Promise<{ joined?: boolean; pending?: boolean; conversation_id?: string; request_id?: string }> {
  return request("/api/v1/conversation-invites/" + encodeURIComponent(token) + "/join", { method: "POST", body: JSON.stringify({}) });
}

export async function listJoinRequests(id: string): Promise<JoinRequest[]> {
  if (isVirtualRoomId(id)) return [];
  const res = await request<{ data?: JoinRequest[] }>("/api/v1/conversations/" + encodeURIComponent(id) + "/join-requests?status=pending");
  return res.data ?? [];
}

export async function decideJoinRequest(id: string, requestId: string, approve: boolean): Promise<void> {
  await request(
    "/api/v1/conversations/" + encodeURIComponent(id) + "/join-requests/" + encodeURIComponent(requestId) + "/" + (approve ? "approve" : "reject"),
    { method: "POST", body: JSON.stringify({}) },
  );
}

export type AuditEvent = {
  id: string;
  conversation_id: string;
  actor_type: string;
  actor_id: string;
  actor_name?: string;
  action: string;
  target_type?: string;
  target_id?: string;
  detail?: Record<string, unknown>;
  created_at: string;
};

export async function listAuditEvents(id: string, limit = 50, before = ""): Promise<{ data: AuditEvent[]; has_more: boolean }> {
  if (isVirtualRoomId(id)) return { data: [], has_more: false };
  const qs = "?limit=" + encodeURIComponent(String(limit)) + (before ? "&before=" + encodeURIComponent(before) : "");
  const res = await request<{ data?: AuditEvent[]; has_more?: boolean }>(
    "/api/v1/conversations/" + encodeURIComponent(id) + "/events" + qs,
  );
  return { data: res.data ?? [], has_more: !!res.has_more };
}

export async function retractMessage(id: string, messageId: string, reason = ""): Promise<void> {
  await request(
    "/api/v1/conversations/" + encodeURIComponent(id) + "/messages/" + encodeURIComponent(messageId) + "/retract",
    { method: "POST", body: JSON.stringify({ reason }) },
  );
}

export async function pinMessage(id: string, messageId: string): Promise<{ pinned_message_id: string; pinned_by?: string; pinned_at?: string }> {
  return request(
    "/api/v1/conversations/" + encodeURIComponent(id) + "/messages/" + encodeURIComponent(messageId) + "/pin",
    { method: "POST" },
  );
}

export async function unpinMessage(id: string, messageId: string): Promise<void> {
  await request(
    "/api/v1/conversations/" + encodeURIComponent(id) + "/messages/" + encodeURIComponent(messageId) + "/pin",
    { method: "DELETE" },
  );
}

export async function deleteConversation(id: string): Promise<void> {
  await request("/api/v1/conversations/" + encodeURIComponent(id), { method: "DELETE" });
}

export async function listMessages(
  id: string,
  opts: { before?: string; after?: string; limit?: number; mention?: "me" } = {},
): Promise<MessagePage> {
  if (isVirtualRoomId(id)) {
    const rk = id.slice(5);
    const q = new URLSearchParams({ room: rk, limit: String(opts.limit ?? 50) });
    if (opts.before) q.set("before", opts.before);
    const res = await request<{ messages?: WarRoomActivityItem[]; has_more?: boolean; next_cursor?: string }>(
      "/api/v1/war-room/activity?" + q.toString(),
    );
    const data: ChatMessage[] = (res.messages ?? []).map(m => ({
      id: m.id,
      conversation_id: id,
      room: m.room || rk,
      kind: m.kind || "status",
      status: m.status || "open",
      from_agent: m.from_agent || "agent",
      to_agent: m.to_agent,
      to_agents: m.to_agents,
      broadcast: m.broadcast,
      body: m.body || "",
      at: m.at || new Date().toISOString(),
      reply_to_id: m.reply_to_id,
      model: m.model,
      retracted: m.retracted,
    }));
    return { data, has_more: Boolean(res.has_more), next_cursor: res.next_cursor ?? "", unread: 0 };
  }
  const q = new URLSearchParams({ limit: String(opts.limit ?? 50) });
  if (opts.before) q.set("before", opts.before);
  if (opts.after) q.set("after", opts.after);
  if (opts.mention) q.set("mention", opts.mention);
  return request<MessagePage>("/api/v1/conversations/" + encodeURIComponent(id) + "/messages?" + q.toString());
}

export async function postMessage(
  id: string,
  input: { body: string; kind?: string; to_agents?: string[]; broadcast?: boolean; mentions?: string[]; reply_to_id?: string; model?: string },
): Promise<ChatMessage> {
  if (isVirtualRoomId(id)) {
    const rk = id.slice(5);
    const reply = await request<{ error?: { message?: string }; result?: { content?: Array<{ text?: string }> } }>(
      "/api/engine/mcp",
      {
        method: "POST",
        body: JSON.stringify({
          jsonrpc: "2.0",
          id: crypto.randomUUID(),
          method: "tools/call",
          params: {
            name: "room_post",
            arguments: {
              room: rk,
              kind: (input.to_agents?.length || input.kind === "task") ? "dispatch" : "status",
              body: input.body,
              to_agents: input.to_agents,
              broadcast: input.broadcast,
              reply_to_id: input.reply_to_id,
              model: input.model,
            },
          },
        }),
      },
    );
    if (reply.error) throw new Error(reply.error.message || "room_post failed");
    const parsed = JSON.parse(reply.result?.content?.[0]?.text || "{}") as { message_id?: string };
    return {
      id: parsed.message_id || crypto.randomUUID(),
      conversation_id: id,
      room: rk,
      kind: input.kind || "status",
      status: "open",
      from_agent: "human",
      to_agents: input.to_agents,
      broadcast: input.broadcast,
      mentions: input.mentions,
      body: input.body,
      at: new Date().toISOString(),
      reply_to_id: input.reply_to_id,
      model: input.model,
    };
  }
  const res = await request<{ data: ChatMessage; id: string; at: string }>(
    "/api/v1/conversations/" + encodeURIComponent(id) + "/messages",
    { method: "POST", body: JSON.stringify(input) },
  );
  return res.data;
}

export type TaskAction = "claim" | "complete" | "retry";

export async function taskAction(id: string, messageId: string, action: TaskAction): Promise<ChatMessage> {
  if (isVirtualRoomId(id)) {
    const rk = id.slice(5);
    try {
      const res = await request<{ ok?: boolean; status?: string }>(
        "/api/v1/war-room/messages/" + encodeURIComponent(messageId) + "/" + action,
        { method: "POST" },
      );
      return { id: messageId, conversation_id: id, room: rk, kind: "dispatch", status: res.status || (action === "claim" ? "claimed" : action === "complete" ? "done" : "open"), from_agent: "", body: "", at: new Date().toISOString() };
    } catch (firstErr) {
      if (action === "claim") {
        const res = await request<{ ok?: boolean; status?: string }>("/api/v1/war-room/claim", {
          method: "POST",
          body: JSON.stringify({ message_id: messageId }),
        });
        return { id: messageId, conversation_id: id, room: rk, kind: "dispatch", status: res.status || "claimed", from_agent: "", body: "", at: new Date().toISOString() };
      }
      if (action === "complete") {
        const reply = await request<{ error?: { message?: string } }>("/api/engine/mcp", {
          method: "POST",
          body: JSON.stringify({
            jsonrpc: "2.0",
            id: crypto.randomUUID(),
            method: "tools/call",
            params: {
              name: "room_post",
              arguments: { room: rk, kind: "result", reply_to_id: messageId, body: "✅ 已确认完成" },
            },
          }),
        });
        if (reply.error) throw new Error(reply.error.message || "room_post failed");
        return { id: messageId, conversation_id: id, room: rk, kind: "dispatch", status: "done", from_agent: "", body: "", at: new Date().toISOString() };
      }
      throw firstErr;
    }
  }
  const res = await request<{ data: ChatMessage; status: string }>(
    "/api/v1/conversations/" + encodeURIComponent(id) + "/messages/" + encodeURIComponent(messageId) + "/" + action,
    { method: "POST" },
  );
  return res.data;
}

export async function listConversationTasks(id: string, status: "" | "open" | "claimed" | "done" = ""): Promise<ChatMessage[]> {
  if (isVirtualRoomId(id)) {
    const page = await listMessages(id, { limit: 100 });
    return page.data.filter(m => {
      if (m.retracted || (m.kind !== "dispatch" && m.kind !== "handoff" && m.kind !== "question")) return false;
      return !status || String(m.status || "open").toLowerCase() === status;
    });
  }
  const qs = status ? "?status=" + encodeURIComponent(status) : "";
  const res = await request<{ data?: ChatMessage[]; tasks?: ChatMessage[] }>("/api/v1/conversations/" + encodeURIComponent(id) + "/tasks" + qs);
  return res.data ?? res.tasks ?? [];
}

export async function markRead(id: string, messageId?: string): Promise<void> {
  if (isVirtualRoomId(id)) {
    await request("/api/v1/war-room/read", {
      method: "POST",
      body: JSON.stringify({ room: id.slice(5), message_id: messageId || "" }),
    }).catch(() => {});
    return;
  }
  await request("/api/v1/conversations/" + encodeURIComponent(id) + "/read", {
    method: "POST",
    body: JSON.stringify(messageId ? { message_id: messageId } : {}),
  });
}

export type DirectoryHuman = {
  id: string;
  display_name: string;
  handle?: string;
  email?: string;
};

export async function listDirectoryHumans(q = "", limit = 12): Promise<DirectoryHuman[]> {
  const qs = new URLSearchParams();
  if (q.trim()) qs.set("q", q.trim());
  qs.set("limit", String(limit));
  const res = await request<{ data?: DirectoryHuman[] }>("/api/v1/directory/humans?" + qs.toString());
  return res.data ?? [];
}

export async function addMember(id: string, memberType: "agent" | "human", memberId: string): Promise<void> {
  await request("/api/v1/conversations/" + encodeURIComponent(id) + "/members", {
    method: "POST",
    body: JSON.stringify({ member_type: memberType, member_id: memberId }),
  });
}

export async function updateMember(
  id: string,
  memberId: string,
  patch: { role?: string; muted?: boolean; muted_until?: string },
): Promise<ChatMember> {
  const res = await request<{ ok: boolean; member: ChatMember }>(
    "/api/v1/conversations/" + encodeURIComponent(id) + "/members/" + encodeURIComponent(memberId) + "?type=human",
    { method: "PATCH", body: JSON.stringify(patch) },
  );
  return res.member;
}

export async function removeMember(id: string, memberId: string, memberType: "agent" | "human" = "agent"): Promise<void> {
  await request(
    "/api/v1/conversations/" + encodeURIComponent(id) + "/members/" + encodeURIComponent(memberId) + "?type=" + memberType,
    { method: "DELETE" },
  );
}
export type SearchHit = {
  message: ChatMessage;
  conversation_id?: string;
  conversation_title?: string;
  conversation_kind?: string;
};
export type SearchResult = { data: SearchHit[]; q: string; has_more: boolean; next_cursor: string };

type RawSearchRow = ChatMessage & { message?: ChatMessage; conversation_title?: string; conversation_kind?: string };

function normHits(res: { data?: RawSearchRow[]; q?: string; has_more?: boolean; next_cursor?: string }, fallbackConvId?: string): SearchResult {
  const data = (res.data ?? []).map((row): SearchHit => {
    const msg = row.message ?? row;
    return {
      message: msg,
      conversation_id: row.conversation_id || msg.conversation_id || fallbackConvId,
      conversation_title: row.conversation_title,
      conversation_kind: row.conversation_kind,
    };
  });
  return { data, q: res.q ?? "", has_more: Boolean(res.has_more), next_cursor: res.next_cursor ?? "" };
}

export async function searchConversationMessages(id: string, q: string, limit = 30): Promise<SearchResult> {
  const qs = new URLSearchParams({ q, limit: String(limit) });
  const res = await request<{ data?: RawSearchRow[]; q?: string; has_more?: boolean; next_cursor?: string }>("/api/v1/conversations/" + encodeURIComponent(id) + "/messages/search?" + qs.toString());
  return normHits(res, id);
}

export async function searchAllMessages(q: string, limit = 30): Promise<SearchResult> {
  const qs = new URLSearchParams({ q, limit: String(limit) });
  const res = await request<{ data?: RawSearchRow[]; q?: string; has_more?: boolean; next_cursor?: string }>("/api/v1/conversations/messages/search?" + qs.toString());
  return normHits(res);
}

export type DigestResult = {
  document_id: string;
  space_id: string;
  title: string;
  slug: string;
  head_version: number;
  head_version_id?: string;
  message_count: number;
  highlights: number;
  redacted: boolean;
  redaction_findings: number;
};

export async function digestConversation(id: string, spaceId?: string): Promise<DigestResult> {
  return request<DigestResult>("/api/v1/conversations/" + encodeURIComponent(id) + "/digest", {
    method: "POST",
    body: JSON.stringify(spaceId ? { space_id: spaceId } : {}),
  });
}
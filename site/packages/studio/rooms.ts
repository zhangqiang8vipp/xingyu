import type { AgentProfile, Conversation } from "./types";
export type WarRoomListItem = {
  room: string;
  last_at?: string;
  messages?: number;
  last_message?: string;
  last_from?: string;
  participants?: string[];
};

export type WarRoomActivityItem = {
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

const PSEUDO_SENDERS = new Set([
  "human",
  "system",
  "orchestrator",
  "xingyu-compactor",
  "xingyu-engine",
  "agent",
  "",
]);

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

export function isVirtualRoomId(id: string): boolean {
  return id.startsWith("room:");
}

type RoomActualStat = {
  participants: Set<string>;
  lastMsg: string;
  lastFrom: string;
  lastAt: string;
  lastMs: number;
};

export function buildRoomActualStats(
  items: WarRoomActivityItem[],
): Map<string, RoomActualStat> {
  const map = new Map<string, RoomActualStat>();
  for (const m of items) {
    const rk = String(m.room || "").trim();
    if (!rk || m.retracted) continue;
    const lk = rk.toLowerCase();
    let st = map.get(lk);
    if (!st) {
      st = {
        participants: new Set(),
        lastMsg: "",
        lastFrom: "",
        lastAt: "",
        lastMs: 0,
      };
      map.set(lk, st);
    }
    const fromA = String(m.from_agent || "")
      .trim()
      .replace(/^@/, "");
    if (fromA && !PSEUDO_SENDERS.has(fromA.toLowerCase()))
      st.participants.add(fromA);
    const tos = Array.isArray(m.to_agents)
      ? m.to_agents
      : m.to_agent
        ? m.to_agent.split(",")
        : [];
    for (const raw of tos) {
      const t = String(raw || "")
        .trim()
        .replace(/^@/, "");
      if (t && !PSEUDO_SENDERS.has(t.toLowerCase())) st.participants.add(t);
    }
    const ms = parseTimeMs(m.at);
    if (ms >= st.lastMs) {
      st.lastMs = ms;
      st.lastAt = m.at || "";
      st.lastFrom = fromA;
      st.lastMsg = String(m.body || "")
        .replace(/\s+/g, " ")
        .trim()
        .slice(0, 120);
    }
  }
  return map;
}

export function synthesizeRoomConversation(
  r: WarRoomListItem,
  agents: AgentProfile[],
  stat?: RoomActualStat,
): Conversation {
  const rk = r.room;
  const byAg = new Map(agents.map((a) => [a.handle.toLowerCase(), a]));
  const participants = new Set<string>(stat ? [...stat.participants] : []);
  if (Array.isArray(r.participants)) {
    for (const p of r.participants) {
      const clean = String(p || "")
        .trim()
        .replace(/^@/, "");
      if (clean && !PSEUDO_SENDERS.has(clean.toLowerCase()))
        participants.add(clean);
    }
  }
  const ts = r.last_at || stat?.lastAt || new Date().toISOString();
  const lastMessage = String(r.last_message || stat?.lastMsg || "")
    .replace(/\s+/g, " ")
    .trim()
    .slice(0, 120);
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
    members: [...participants].map((h) => {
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

import {
  type WarRoomListItem,
  type WarRoomActivityItem,
  buildRoomActualStats,
  synthesizeRoomConversation,
} from "./rooms";
import { useEffect, useState } from "react";
import type {
  ChatMessage,
  Conversation,
  ConversationPage,
  ChatMember,
} from "./types";

export type Account = {
  ActorID: string;
  TenantID: string;
  OnBehalfOfID?: string;
  display_name?: string;
  handle?: string;
};
export type Diff = {
  branch: string;
  truncated?: boolean;
  files: {
    path: string;
    add: number;
    del: number;
    rows: { t: string; c: string }[];
  }[];
};
export type Tool=[id:string,cn:string,en:string]
export interface Host {
  profile?:import("react").ReactNode
  tools?:Tool[]
  renderTool?:(tool:string,conversation:string,dark:boolean,close:()=>void)=>import("react").ReactNode
  request<T>(
    path: string,
    body?: unknown,
    method?: "PATCH" | "DELETE",
  ): Promise<T>;
  subscribe(refresh: () => void): Promise<() => void>;
  legacy(): void;
  diff?(room: string): Promise<Diff>;
}
export const enc = encodeURIComponent;
export const base = (id: string) => "/conversations/" + enc(id);
export const key = (m: ChatMember) => m.member_type + ":" + m.member_id;
export const label = (m: ChatMember) =>
  m.display_name || m.handle || m.member_id;
export const name = (c: Conversation) => c.title || c.room;
export const errorText = (err: unknown) =>
  err instanceof Error ? err.message : String(err);
export const sender = (m: ChatMessage) =>
  m.from_agent === "human"
    ? "human:" + (m.sender_id || "")
    : "agent:" + m.from_agent;
export const recipients = (m: ChatMessage) => [
  ...new Set(
    [m.to_agent, ...(m.to_agents || [])].filter((s): s is string => !!s),
  ),
];
export type Page = {
  data: ChatMessage[];
  has_more: boolean;
  next_cursor: string;
};

// Discard responses from a previous route or refresh. Keep data during a background refresh.
export function useData<T>(host: Host, path: string, tick = 0) {
  const [state, set] = useState<{ path: string; data?: T; error?: string }>({
    path: "",
  });
  useEffect(() => {
    if (!path) return;
    let live = true;
    host.request<T>(path).then(
      (data) => {
        if (live) set({ path, data });
      },
      (err) => {
        if (live) set({ path, error: errorText(err) });
      },
    );
    return () => {
      live = false;
    };
  }, [host, path, tick]);
  return state.path === path ? state : { path };
}

export function useSync(host: Host) {
  const [tick, set] = useState(0);
  const refresh = () => set((n) => n + 1);
  useEffect(() => {
    let closed = false,
      stop: (() => void) | undefined,
      timer: number | undefined;
    const schedule = (force = false) => {
      if (!closed && !timer && (force || !document.hidden))
        timer = window.setTimeout(() => {
          timer = undefined;
          refresh();
        }, 250);
    };
    host
      .subscribe(() => schedule(true))
      .then((fn) => {
        if (closed) fn();
        else stop = fn;
      })
      .catch(() => {
        /* polling remains available */
      });
    const poll = window.setInterval(() => schedule(false), 20000);
    const onShow = () => schedule(false);
    document.addEventListener("visibilitychange", onShow);
    window.addEventListener("focus", onShow);
    return () => {
      closed = true;
      stop?.();
      clearInterval(poll);
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", onShow);
      window.removeEventListener("focus", onShow);
    };
  }, [host]);
  return { tick, refresh };
}

// Refresh all requested pages together, including older edits and retractions.
export function useRooms(host: Host, tick: number) {
  const [pages, more] = useState(1);
  const [initial, choose] = useState("");
  const [rooms, set] = useState<Conversation[]>([]);
  const [error, fail] = useState("");
  const [hasMore, has] = useState(false);
  useEffect(() => {
    let live = true;
    async function load() {
      const found = new Map<string, Conversation>();
      let cursor = "";
      for (let i = 0; i < pages && live; i++) {
        const result: ConversationPage = await host.request(
          "/conversations?limit=80" + (cursor ? "&cursor=" + enc(cursor) : ""),
        );
        for (const c of result.data || [])
          found.set(c.id, { ...c, members: c.members || [] });
        cursor = result.has_more ? result.next_cursor : "";
        if (!cursor) break;
      }
      const legacy = await host
        .request<{ rooms: WarRoomListItem[] }>("/war-room/rooms")
        .catch(() => null);
      const known = new Set(
        [...found.values()].map((c) => c.room?.toLowerCase()),
      );
      const extra = (legacy?.rooms || []).filter(
        (r) => r.room && !known.has(r.room.toLowerCase()),
      );
      if (extra.length) {
        const activity = await host
          .request<{ messages: WarRoomActivityItem[] }>(
            "/war-room/activity?limit=100",
          )
          .catch(() => null);
        const stats = buildRoomActualStats(activity?.messages || []);
        for (const r of extra) {
          const entry = synthesizeRoomConversation(
            r,
            [],
            stats.get(r.room.toLowerCase()),
          );
          found.set(entry.id, entry);
        }
      }
      if (live) {
        set([...found.values()]);
        choose((old) => old || found.keys().next().value || "");
        has(!!cursor);
        fail("");
      }
    }
    load().catch((e) => {
      if (live) {
        fail(errorText(e));
        set([]);
      }
    });
    return () => {
      live = false;
    };
  }, [host, tick, pages]);
  return { rooms, initial, error, hasMore, more: () => more((n) => n + 1) };
}

export type Draft = {
  body: string;
  target?: ChatMember;
  node?: string;
  model?: string;
  reply?: ChatMessage;
  ref?: string;
  dispatch?: boolean;
};
export function payload(d: Draft, id: string) {
  const agent =
    d.target?.member_type === "agent" ? d.target.member_id : undefined;
  const human =
    d.target?.member_type === "human" ? d.target.member_id : undefined;
  return {
    body: d.body.trim(),
    kind: agent && d.dispatch ? "dispatch" : "chat",
    client_msg_id: id,
    to_agent: agent,
    broadcast: human ? true : undefined,
    mentions: human ? [human] : undefined,
    target_node: agent ? d.node || undefined : undefined,
    model: agent ? d.model?.trim() || undefined : undefined,
    reply_to_id: d.reply?.id,
    references: d.ref ? [d.ref] : undefined,
  };
}

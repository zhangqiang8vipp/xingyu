import { request } from "../studio-kit";

export type ChatMember = { member_type: "human" | "agent"; member_id: string; role: string };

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
};

export type AgentProfile = {
  id?: string;
  handle: string;
  display_name: string;
  avatar_url?: string;
  runtime_kind: string;
  visibility: string;
  status: string;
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
};

export type ConversationPage = { data: Conversation[]; has_more: boolean; next_cursor: string };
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

export async function listConversations(cursor?: string, limit = 30): Promise<ConversationPage> {
  const q = new URLSearchParams({ limit: String(limit) });
  if (cursor) q.set("cursor", cursor);
  return request<ConversationPage>("/api/v1/conversations?" + q.toString());
}

export async function createConversation(input: {
  kind: "dm" | "group";
  title?: string;
  members: { type: "agent" | "human"; id: string }[];
}): Promise<{ id: string; created: boolean; conversation: Conversation }> {
  return request("/api/v1/conversations", { method: "POST", body: JSON.stringify(input) });
}

export async function getConversation(id: string): Promise<Conversation> {
  const res = await request<{ data: Conversation }>("/api/v1/conversations/" + encodeURIComponent(id));
  return res.data;
}

export async function listMessages(
  id: string,
  opts: { before?: string; after?: string; limit?: number } = {},
): Promise<MessagePage> {
  const q = new URLSearchParams({ limit: String(opts.limit ?? 50) });
  if (opts.before) q.set("before", opts.before);
  if (opts.after) q.set("after", opts.after);
  return request<MessagePage>("/api/v1/conversations/" + encodeURIComponent(id) + "/messages?" + q.toString());
}

export async function postMessage(
  id: string,
  input: { body: string; kind?: string; to_agents?: string[]; broadcast?: boolean; mentions?: string[] },
): Promise<ChatMessage> {
  const res = await request<{ data: ChatMessage; id: string; at: string }>(
    "/api/v1/conversations/" + encodeURIComponent(id) + "/messages",
    { method: "POST", body: JSON.stringify(input) },
  );
  return res.data;
}

export async function markRead(id: string, messageId?: string): Promise<void> {
  await request("/api/v1/conversations/" + encodeURIComponent(id) + "/read", {
    method: "POST",
    body: JSON.stringify(messageId ? { message_id: messageId } : {}),
  });
}

export async function addMember(id: string, memberType: "agent" | "human", memberId: string): Promise<void> {
  await request("/api/v1/conversations/" + encodeURIComponent(id) + "/members", {
    method: "POST",
    body: JSON.stringify({ member_type: memberType, member_id: memberId }),
  });
}

export async function removeMember(id: string, memberId: string, memberType: "agent" | "human" = "agent"): Promise<void> {
  await request(
    "/api/v1/conversations/" + encodeURIComponent(id) + "/members/" + encodeURIComponent(memberId) + "?type=" + memberType,
    { method: "DELETE" },
  );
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
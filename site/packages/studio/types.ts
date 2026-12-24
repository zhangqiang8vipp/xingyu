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
  pinned?:boolean;
  notify_muted?:boolean;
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
  sender_id?: string;
  target_node?: string;
  claimed_by_node?: string;
  client_msg_id?: string;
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

export type ConversationPage = {
  data: Conversation[];
  has_more: boolean;
  next_cursor: string;
};

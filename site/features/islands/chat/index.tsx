"use client";

import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { Icon } from "../icons";
import type { StudioProps } from "../studio-kit";
import DiffViewer from "../diff-viewer";
import { qrSvg } from "./qr";
import {
  addMember,
  createConversation,
  createInvite,
  listInvites,
  revokeInvite,
  previewInvite,
  joinInvite,
  listJoinRequests,
  decideJoinRequest,
  listAuditEvents,
  listDirectoryHumans,
  deleteConversation,
  digestConversation,
  getConversation,
  getFeatures,
  isBroadcast,
  listAgents,
  createAgentProfile,
  updateAgentProfile,
  disableAgentProfile,
  listConversations,
  listConversationTasks,
  listMessages,
  markRead,
  postMessage,
  recipientList,
  removeMember,
  renameConversation,
  pinMessage as pinMessageApi,
  unpinMessage as unpinMessageApi,
  retractMessage as retractMessageApi,
  searchAllMessages,
  searchConversationMessages,
  setConversationAnnouncement,
  setConversationModel,
  setConversationProfile,
  setGroupMutedAll,
  setConversationSlowMode,
  setConversationArchived,
  transferConversationOwner,
  leaveConversation,
  dissolveConversation,
  setConversationAutoDigest,
  taskAction,
  updateMember,
  type AgentProfile,
  type AuditEvent,
  type ChatMessage,
  type Conversation,
  type DirectoryHuman,
  type FeatureFlags,
  type GroupInvite,
  type InvitePreview,
  type JoinRequest,
  type SearchHit,
  type TaskAction,
} from "./api";
import "./chat.css";

const DEMO_AGENTS: AgentProfile[] = [
  { handle: "agy", display_name: "agy", runtime_kind: "relay", visibility: "workspace", status: "active", scope: "mine", online: true, nodes: ["家里台式机"] },
  { handle: "codex", display_name: "codex", runtime_kind: "relay", visibility: "workspace", status: "active", scope: "org", owner_name: "林晓", online: true, nodes: ["公司电脑"] },
  { handle: "grok", display_name: "grok", runtime_kind: "relay", visibility: "workspace", status: "active", scope: "org", online: false, source: "history" },
];

// Message-list virtualization: below this many loaded messages everything is rendered as before;
// above it only the rows around the viewport are mounted (10k-message conversations stay smooth).
const MODEL_PRESETS = [
  "claude-opus-4.5",
  "claude-sonnet-4.5",
  "gpt-5.2-codex",
  "gpt-5.2",
  "gemini-3-pro",
  "grok-4",
  "deepseek-v3.2",
  "qwen3-max",
];

const MSG_VIRT_THRESHOLD = 120;
const MSG_ROW_ESTIMATE = 86;
const MSG_OLDER_ESTIMATE = 46;

function InviteQr({ text, caption, size = 168 }: { text: string; caption: string; size?: number }) {
  const svg = useMemo(() => {
    try {
      return qrSvg(text, 4);
    } catch {
      return null;
    }
  }, [text]);
  if (!svg) return null;
  return <div className="xm-qr">
    <svg viewBox={svg.viewBox} width={size} height={size} role="img" aria-label={caption}>
      <path d={svg.path} fill="#111827" />
    </svg>
    <span className="xm-chip-hint">{caption}</span>
  </div>;
}

function errText(e: unknown): string {
  if (e instanceof Error) return e.message;
  return String(e);
}

function pad(n: number): string {
  return n < 10 ? "0" + n : String(n);
}

function clock(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const now = new Date();
  const sameDay = d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth() && d.getDate() === now.getDate();
  if (sameDay) return pad(d.getHours()) + ":" + pad(d.getMinutes());
  return pad(d.getMonth() + 1) + "-" + pad(d.getDate()) + " " + pad(d.getHours()) + ":" + pad(d.getMinutes());
}

function hueOf(name: string): number {
  let h = 0;
  for (let i = 0; i < name.length; i++) h = (h * 31 + name.charCodeAt(i)) % 997;
  return h % 6;
}

function Avatar({ name, size = 32, online }: { name: string; size?: number; online?: boolean }) {
  return (
    <span className={"xm-av xm-h" + hueOf(name) + (size >= 36 ? " is-lg" : "")} style={{ width: size, height: size, fontSize: Math.max(12, Math.round(size * 0.42)) }} aria-hidden="true">
      {(name || "?").replace(/^@/, "").slice(0, 1).toUpperCase()}
      {online !== undefined && <i className={"xm-presence" + (online ? " is-on" : "")} />}
    </span>
  );
}

function renderRichMessageBody(body: string, mentionRegex: RegExp, zh: boolean) {
  const raw = String(body || "");
  const fenceRe = /```([a-zA-Z0-9_-]*)\n([\s\S]*?)```/g;
  const out: import("react").ReactNode[] = [];
  let last = 0;
  let match: RegExpExecArray | null;
  let k = 0;
  while ((match = fenceRe.exec(raw)) !== null) {
    if (match.index > last) {
      const text = raw.slice(last, match.index);
      if (text.trim()) out.push(<div key={"p" + k++} className="xm-prose">{renderBody(text.trim(), mentionRegex)}</div>);
    }
    const lang = (match[1] || "").toLowerCase();
    const code = match[2].replace(/\n$/, "");
    if (lang === "diff" || lang === "patch") {
      out.push(<DiffViewer key={"d" + k++} raw={code} zh={zh} />);
    } else if (["bash", "sh", "shell", "pwsh", "powershell", "console"].includes(lang)) {
      const lineCnt = code.split("\n").length;
      const failed = /FAIL|exit status [1-9]|Error:/i.test(code);
      out.push(
        <details key={"s" + k++} className="xm-cmd-fold">
          <summary>
            <span>{zh ? `已运行命令（${lineCnt} 行输出）` : `Ran command (${lineCnt} lines)`}</span>
            <em className={failed ? "is-err" : "is-ok"}>{failed ? (zh ? "异常退出" : "Non-zero") : (zh ? "退出码 0" : "Exit 0")}</em>
          </summary>
          <pre className="xm-cmd-pre"><code>{code}</code></pre>
        </details>,
      );
    } else {
      out.push(<pre key={"c" + k++} className="xm-code-pre"><code>{code}</code></pre>);
    }
    last = match.index + match[0].length;
  }
  if (last < raw.length) {
    const tail = raw.slice(last);
    if (tail.trim()) out.push(<div key={"p" + k++} className="xm-prose">{renderBody(tail.trim(), mentionRegex)}</div>);
  }
  return out.length ? out : renderBody(raw, mentionRegex);
}

function extractInlineOptions(body: string): string[] {
  const opts: string[] = [];
  for (const line of String(body || "").split("\n")) {
    const m = line.trim().match(/^(?:\d+[.)、]|[-*]\s*\[[ ]?\])\s+(.+)$/);
    if (m && m[1].trim()) opts.push(m[1].trim());
  }
  return opts.length >= 2 ? opts.slice(0, 6) : [];
}

function escapeMentionPattern(value: string) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function buildBodyMentionRegex(humanNames: string[] = []) {
  const names = [...new Set(humanNames.map(n => n.trim()).filter(Boolean))]
    .sort((a, b) => b.length - a.length)
    .map(escapeMentionPattern);
  const nameAlternatives = names.length ? "|" + names.join("|") : "";
  return new RegExp(
    "(?<![\\p{L}\\p{N}])@(?:[A-Za-z0-9_.-]+|全体成员|所有人|all" + nameAlternatives + ")(?![\\p{L}\\p{N}])",
    "giu",
  );
}

function renderBody(body: string, mentionRegex: RegExp = buildBodyMentionRegex()) {
  const parts = body.split(mentionRegex);
  const mentions = body.match(mentionRegex) ?? [];
  return parts.flatMap((part, i) => {
    const nodes = [<span key={"t" + i}>{part}</span>];
    if (i < mentions.length) {
      nodes.push(<span key={"m" + i} className="xm-mention">{mentions[i]}</span>);
    }
    return nodes;
  });
}

/** Demo-only synthetic history for the large-conversation scroll benchmark: /studio?view=chat&demo=1&perf=10000 */
function buildPerfDemoMessages(n: number): ChatMessage[] {
  const now = Date.now();
  const authors = ["human", "agy", "codex"];
  const samples = [
    "@agy 检查一下前端构建，确认 Chat 岛的类型检查通过。",
    "已完成本轮会话接口回归，分页游标与未读游标一致，可以进入下一步。",
    "收到，我把变更整理成提交说明，稍后推送到 beta-fork/main。",
    "构建已经通过，我看下类型检查结果，预计 2 分钟后回报。",
    "群里同步一下：生产端到端冒烟已完成，测试数据已清理，feature flag 恢复正常。",
    "这条消息稍长一些，用来模拟真实群聊中较长的说明文本：本轮主要核对消息列表在万级数据量下的滚动表现，包括首次渲染、连续滚动和加载更早消息三个场景，结果会记录到性能文档中。",
  ];
  const out: ChatMessage[] = [];
  for (let i = 0; i < n; i++) {
    const author = authors[i % authors.length];
    out.push({
      id: "perf-" + i,
      conversation_id: "demo-group",
      room: "demo-group",
      kind: i % 7 === 0 ? "result" : "chat",
      status: "open",
      from_agent: author,
      ...(author === "human" ? { to_agents: ["agy"], mentions: ["agy"] } : {}),
      ...(i >= 5 && i % 13 === 0 ? { reply_to_id: "perf-" + (i - 5) } : {}),
      body: samples[i % samples.length] + " #" + (i + 1),
      at: new Date(now - (n - i) * 60000).toISOString(),
    });
  }
  return out;
}

function Snippet({ text, q }: { text: string; q: string }) {
  const flat = text.replace(/\s+/g, " ");
  const needle = q.toLowerCase();
  const firstAt = needle ? flat.toLowerCase().indexOf(needle) : -1;
  const start = firstAt > 100 ? Math.max(0, firstAt - 50) : 0;
  const end = Math.min(flat.length, start + 220);
  const raw = (start > 0 ? "…" : "") + flat.slice(start, end) + (end < flat.length ? "…" : "");
  if (!q) return <>{raw}</>;
  const lower = raw.toLowerCase();
  const parts: import("react").ReactNode[] = [];
  let from = 0, at = lower.indexOf(needle, from), k = 0;
  while (at >= 0 && needle.length > 0) {
    if (at > from) parts.push(<span key={k++}>{raw.slice(from, at)}</span>);
    parts.push(<mark key={k++}>{raw.slice(at, at + needle.length)}</mark>);
    from = at + needle.length;
    at = lower.indexOf(needle, from);
  }
  if (from < raw.length) parts.push(<span key={k++}>{raw.slice(from)}</span>);
  return <>{parts}</>;
}

function agentMembers(c: Conversation | undefined) {
  return (c?.members ?? []).filter(m => m.member_type === "agent").map(m => m.member_id);
}

function roleLabel(role: string, t: (zh: string, en: string) => string): string {
  if (role === "owner") return t("群主", "Owner");
  if (role === "admin") return t("管理员", "Admin");
  if (role === "readonly") return t("只读", "Read-only");
  return t("成员", "Member");
}

function auditLabel(action: string, t: (zh: string, en: string) => string): string {
  switch (action) {
    case "conversation.created": return t("创建群聊", "Group created");
    case "conversation.updated": return t("修改群设置", "Group settings updated");
    case "conversation.dissolved": return t("解散群聊", "Group dissolved");
    case "member.added": return t("添加成员", "Member added");
    case "member.joined": return t("通过邀请加入", "Joined via invite");
    case "member.removed": return t("移出成员", "Member removed");
    case "member.left": return t("退出群聊", "Member left");
    case "member.role_changed": return t("调整成员角色", "Member role changed");
    case "member.muted": return t("禁言成员", "Member muted");
    case "member.unmuted": return t("解除禁言", "Member unmuted");
    case "message.retracted": return t("撤回消息", "Message retracted");
    case "message.pinned": return t("置顶消息", "Message pinned");
    case "message.unpinned": return t("取消置顶", "Message unpinned");
    case "owner.transferred": return t("转让群主", "Ownership transferred");
    case "invite.created": return t("创建邀请链接", "Invite created");
    case "invite.revoked": return t("撤销邀请链接", "Invite revoked");
    case "join_request.created": return t("提交入群申请", "Join request created");
    case "join_request.approved": return t("同意入群申请", "Join request approved");
    case "join_request.rejected": return t("拒绝入群申请", "Join request rejected");
    default: return action;
  }
}

function kindLabel(kind: string, t: (zh: string, en: string) => string): string {
  if (kind === "dm") return t("单聊", "Direct");
  if (kind === "room") return t("频道", "Channel");
  return t("群聊", "Group");
}

function msgKindLabel(kind: string, t: (zh: string, en: string) => string): string {
  switch (kind) {
    case "dispatch": return t("派单", "Dispatch");
    case "handoff": return t("交接", "Handoff");
    case "result": return t("结果", "Result");
    case "question": return t("待确认", "Question");
    case "decision": return t("决策", "Decision");
    case "review": return t("审阅", "Review");
    case "status": return t("状态", "Status");
    default: return "";
  }
}

const DEFAULT_FEATURES: FeatureFlags = {
  conv_tasks: true,
  conv_search: true,
  conv_sse: true,
  conv_rename: true,
  conv_delete: true,
  conv_mention_guard: true,
};

export default function AgentChat({ demo, locale }: StudioProps) {
  const { t } = locale;
  const scopeLabel = (a: AgentProfile) => a.scope === "mine"
    ? t("我的", "Mine")
    : a.owner_name ? t("组织 · ", "Org · ") + a.owner_name : t("组织共享", "Shared");
  const [agents, setAgents] = useState<AgentProfile[]>(demo ? DEMO_AGENTS : []);
  const [conversations, setConversations] = useState<Conversation[]>([]);
  const [convCursor, setConvCursor] = useState("");
  const [convHasMore, setConvHasMore] = useState(false);
  const [convLoading, setConvLoading] = useState(!demo);
  const [convMoreLoading, setConvMoreLoading] = useState(false);
  const [query, setQuery] = useState("");
  const [sideMode, setSideMode] = useState<"recent" | "agents">("recent");
  const [collapsedSideAgents, setCollapsedSideAgents] = useState<Record<string, boolean>>({});
  const [activeId, setActiveId] = useState("");
  const [mobileThread, setMobileThread] = useState(false);
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [msgCursor, setMsgCursor] = useState("");
  const [msgHasMore, setMsgHasMore] = useState(false);
  const [msgLoading, setMsgLoading] = useState(false);
  const [msgOlderLoading, setMsgOlderLoading] = useState(false);
  const [input, setInput] = useState("");
  const [sending, setSending] = useState(false);
  const [taskBusy, setTaskBusy] = useState("");
  const [renamingId, setRenamingId] = useState("");
  const [renameDraft, setRenameDraft] = useState("");
  const [digesting, setDigesting] = useState(false);
  const [autoDigestBusy, setAutoDigestBusy] = useState(false);
  const [announceOpen, setAnnounceOpen] = useState(false);
  const [announceDraft, setAnnounceDraft] = useState("");
  const [announceBusy, setAnnounceBusy] = useState(false);
  const [modelOpen, setModelOpen] = useState(false);
  const [mentionIdx, setMentionIdx] = useState(0);
  const [slashOpen, setSlashOpen] = useState(false);
  const [slashQuery, setSlashQuery] = useState("");
  const [slashIdx, setSlashIdx] = useState(0);
  const [collabPop, setCollabPop] = useState<{ kind: "agent" | "human"; handle: string; name: string; online?: boolean; role?: string } | null>(null);
  const [qaDrafts, setQaDrafts] = useState<Record<string, string>>({});
  const [modelDraft, setModelDraft] = useState("");
  const [modelBusy, setModelBusy] = useState(false);
  const [profileOpen, setProfileOpen] = useState(false);
  const [profileTitle, setProfileTitle] = useState("");
  const [profileDesc, setProfileDesc] = useState("");
  const [profileAvatar, setProfileAvatar] = useState("");
  const [profileBusy, setProfileBusy] = useState(false);
  const [profileErr, setProfileErr] = useState("");
  const [digestNote, setDigestNote] = useState("");
  const [error, setError] = useState("");
  const [mentionOpen, setMentionOpen] = useState(false);
  const [mentionQuery, setMentionQuery] = useState("");
  const [memberPick, setMemberPick] = useState("");
  const [humanQuery, setHumanQuery] = useState("");
  const [humanResults, setHumanResults] = useState<DirectoryHuman[]>([]);
  const [humanBusy, setHumanBusy] = useState(false);
  const [humanErr, setHumanErr] = useState("");
  const [newOpen, setNewOpen] = useState(false);
  const [newKind, setNewKind] = useState<"dm" | "group">("dm");
  const [newScope, setNewScope] = useState<"all" | "mine" | "org">("all");
  const [newTitle, setNewTitle] = useState("");
  const [newPicked, setNewPicked] = useState<string[]>([]);
  const [newBusy, setNewBusy] = useState(false);
  const [agentFormOpen, setAgentFormOpen] = useState(false);
  const [agentEditHandle, setAgentEditHandle] = useState("");
  const [agentHandle, setAgentHandle] = useState("");
  const [agentDisplay, setAgentDisplay] = useState("");
  const [agentRuntime, setAgentRuntime] = useState("cli");
  const [agentVisibility, setAgentVisibility] = useState("workspace");
  const [agentAvatar, setAgentAvatar] = useState("");
  const [agentCaps, setAgentCaps] = useState("{}");
  const [agentBusy, setAgentBusy] = useState(false);
  const [agentErr, setAgentErr] = useState("");
  const [mentionOnly, setMentionOnly] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const [searchQuery, setSearchQuery] = useState("");
  const [searchScope, setSearchScope] = useState<"conv" | "all">("conv");
  const [searchHits, setSearchHits] = useState<SearchHit[]>([]);
  const [searchLoading, setSearchLoading] = useState(false);
  const [searchErr, setSearchErr] = useState("");
  const [tasksOpen, setTasksOpen] = useState(false);
  const [taskFilter, setTaskFilter] = useState<"" | "open" | "claimed" | "done">("");
  const [tasks, setTasks] = useState<ChatMessage[]>([]);
  const [tasksLoading, setTasksLoading] = useState(false);
  const [tasksErr, setTasksErr] = useState("");
  const [features, setFeatures] = useState<FeatureFlags>(DEFAULT_FEATURES);
  const [invitesOpen, setInvitesOpen] = useState(false);
  const [membersOpen, setMembersOpen] = useState(false);
  const [qrInviteId, setQrInviteId] = useState("");
  const [invites, setInvites] = useState<GroupInvite[]>([]);
  const [joinRequests, setJoinRequests] = useState<JoinRequest[]>([]);
  const [inviteApproval, setInviteApproval] = useState(false);
  const [inviteMaxUses, setInviteMaxUses] = useState("");
  const [inviteBusy, setInviteBusy] = useState(false);
  const [inviteNote, setInviteNote] = useState("");
  const [inviteErr, setInviteErr] = useState("");
  const [invitePreview, setInvitePreview] = useState<InvitePreview | null>(null);
  const [inviteToken, setInviteToken] = useState("");
  const [inviteJoinBusy, setInviteJoinBusy] = useState(false);
  const [auditOpen, setAuditOpen] = useState(false);
  const [auditEvents, setAuditEvents] = useState<AuditEvent[]>([]);
  const [auditHasMore, setAuditHasMore] = useState(false);
  const [auditBusy, setAuditBusy] = useState(false);
  const [auditErr, setAuditErr] = useState("");
  const [replyTarget, setReplyTarget] = useState<{ id: string; author: string; body: string } | null>(null);
  const demoMore = useRef<Record<string, ChatMessage[]>>({});
  const demoOlderPagesRef = useRef(0);
  const listRef = useRef<HTMLDivElement | null>(null);
  const bottomRef = useRef<HTMLDivElement | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const latestIdRef = useRef("");
  const activeIdRef = useRef("");
  const refreshRef = useRef<() => void>(() => {});
  const stickBottomRef = useRef(true);
  const msgCacheRef = useRef(new Map<string, { messages: ChatMessage[]; cursor: string; hasMore: boolean }>());
  const msgOwnerRef = useRef("");

  // Virtualized message rows for long conversations. The "load earlier" button becomes row 0
  // while more history exists so the list still starts at the top of the scroll container.
  const useVirtualMsgs = messages.length >= MSG_VIRT_THRESHOLD;
  const hasOlderRow = useVirtualMsgs && msgHasMore;
  const msgVirtualizer = useVirtualizer({
    count: useVirtualMsgs ? messages.length + (msgHasMore ? 1 : 0) : 0,
    getScrollElement: () => listRef.current,
    estimateSize: i => (hasOlderRow && i === 0 ? MSG_OLDER_ESTIMATE : MSG_ROW_ESTIMATE),
    overscan: 8,
    anchorTo: "end",
    followOnAppend: "instant",
    getItemKey: i => (msgHasMore ? (i === 0 ? "__older__" : messages[i - 1]?.id ?? i) : messages[i]?.id ?? i),
  });
  const virtualActiveRef = useRef(false);
  virtualActiveRef.current = useVirtualMsgs;
  const virtualizerRef = useRef(msgVirtualizer);
  virtualizerRef.current = msgVirtualizer;
  const pendingHitRef = useRef("");
  const pendingCrossJumpRef = useRef("");
  const olderAnchorRef = useRef<{ id: string; top: number } | null>(null);

  const putMsgCache = useCallback((id: string, msgs: ChatMessage[], cursor: string, hasMore: boolean) => {
    if (!id) return;
    msgCacheRef.current.delete(id);
    msgCacheRef.current.set(id, { messages: msgs.slice(), cursor, hasMore });
    while (msgCacheRef.current.size > 8) {
      const oldest = msgCacheRef.current.keys().next().value;
      if (!oldest) break;
      msgCacheRef.current.delete(oldest);
    }
  }, []);

  latestIdRef.current = messages.length > 0 ? messages[messages.length - 1].id : "";
  activeIdRef.current = activeId;

  // Keep the per-conversation message cache in sync with loaded history and paging cursors.
  useEffect(() => {
    if (!activeId || mentionOnly || msgOwnerRef.current !== activeId) return;
    putMsgCache(activeId, messages, msgCursor, msgHasMore);
  }, [activeId, mentionOnly, messages, msgCursor, msgHasMore, putMsgCache]);

  const active = useMemo(() => conversations.find(c => c.id === activeId), [conversations, activeId]);
  useEffect(() => { setAnnounceOpen(false); setAnnounceDraft(""); setProfileOpen(false); setProfileErr(""); setInvitesOpen(false); setInviteNote(""); setInviteErr(""); setHumanQuery(""); setHumanResults([]); setHumanErr(""); setMembersOpen(false); setQrInviteId(""); setReplyTarget(null); }, [activeId]);
  useEffect(() => {
    if (demo || typeof window === "undefined") return;
    const tok = new URLSearchParams(window.location.search).get("invite") || "";
    if (!tok) return;
    setInviteToken(tok);
    void previewInvite(tok).then(setInvitePreview).catch(e => { setInviteToken(""); setError(errText(e)); });
  }, [demo]);
  const activeAgents = useMemo(() => agentMembers(active), [active]);
  const activeMembers = active?.members ?? [];
  const activeHumans = activeMembers.filter(m => m.member_type === "human");
  const bodyMentionRegex = useMemo(
    () => buildBodyMentionRegex(activeHumans.map(m => m.display_name || "")),
    [activeHumans],
  );
  const isGroupOwner = active?.kind === "group" && active?.my_role === "owner";
  const canManageGroup = active?.kind === "group" && (active?.my_role === "owner" || active?.my_role === "admin");
  const canEditMembers = active?.kind === "dm" || canManageGroup;
  const agentByHandle = useMemo(() => {
    const map = new Map<string, AgentProfile>();
    for (const a of agents) map.set(a.handle.toLowerCase(), a);
    return map;
  }, [agents]);
  const humanMemberKey = useMemo(
    () => (active?.members ?? []).filter(m => m.member_type === "human").map(m => m.member_id.toLowerCase()).sort().join(","),
    [active],
  );
  useEffect(() => {
    if (demo || active?.kind !== "group" || !canEditMembers) { setHumanResults([]); setHumanErr(""); setHumanBusy(false); return; }
    const q = humanQuery.trim();
    if (!q) { setHumanResults([]); setHumanErr(""); setHumanBusy(false); return; }
    let cancelled = false;
    setHumanBusy(true);
    const timer = window.setTimeout(() => {
      void listDirectoryHumans(q, 12).then(list => {
        if (cancelled) return;
        const existing = new Set(humanMemberKey ? humanMemberKey.split(",") : []);
        setHumanResults(list.filter(h => !existing.has(h.id.toLowerCase())));
        setHumanErr("");
      }).catch(e => {
        if (cancelled) return;
        setHumanErr(errText(e));
        setHumanResults([]);
      }).finally(() => { if (!cancelled) setHumanBusy(false); });
    }, 220);
    return () => { cancelled = true; window.clearTimeout(timer); };
  }, [humanQuery, active?.kind, canEditMembers, humanMemberKey, demo]);

  const refreshConversations = useCallback(async () => {
    if (demo) return;
    try {
      const fresh = await listConversations(undefined, 30);
      setConversations(prev => {
        const ids = new Set(fresh.data.map(c => c.id));
        const tail = prev.filter(c => !ids.has(c.id));
        return [...fresh.data, ...tail];
      });
      setConvHasMore(fresh.has_more);
      setConvCursor(fresh.next_cursor);
    } catch {
      /* keep previous list on transient polling errors */
    }
  }, [demo]);
  refreshRef.current = () => { void refreshConversations(); };

  const commitRename = async (id: string, raw: string) => {
    if (!features.conv_rename) { setRenamingId(""); return; }
    const next = raw.trim();
    setRenamingId("");
    const conv = conversations.find(c => c.id === id);
    if (!next || next === (conv?.title || "")) return;
    if (demo) {
      setConversations(prev => prev.map(c => (c.id === id ? { ...c, title: next } : c)));
      return;
    }
    try {
      const res = await renameConversation(id, next);
      setConversations(prev => prev.map(c => (c.id === id ? { ...c, title: res.title || next } : c)));
    } catch (e) {
      window.alert(errText(e));
    }
  };

  const removeConversation = async (c: Conversation) => {
    if (!features.conv_delete) return;
    const title = c.title || kindLabel(c.kind, t);
    if (!window.confirm(t(`删除会话「${title}」？删除后不再显示在列表中。`, `Delete conversation "${title}"? It will be hidden from the list.`))) return;
    if (demo) {
      msgCacheRef.current.delete(c.id);
      setConversations(prev => prev.filter(x => x.id !== c.id));
      if (activeId === c.id) { setActiveId(""); msgOwnerRef.current = ""; setMessages([]); }
      return;
    }
    try {
      await deleteConversation(c.id);
      msgCacheRef.current.delete(c.id);
      setConversations(prev => prev.filter(x => x.id !== c.id));
      if (activeId === c.id) { setActiveId(""); msgOwnerRef.current = ""; setMessages([]); }
    } catch (e) {
      window.alert(errText(e));
    }
  };

  useEffect(() => {
    if (demo) {
      const demoConvs: Conversation[] = [
        {
          id: "demo-group", kind: "group", room: "demo-group", title: "构建修复小组",
          description: "前端构建与发布协作群，发版前在此同步进度",
          created_at: new Date().toISOString(), updated_at: new Date().toISOString(), unread: 1,
          members: [
            { member_type: "human", member_id: "me", role: "owner" },
            { member_type: "agent", member_id: "agy", role: "member" },
            { member_type: "agent", member_id: "codex", role: "member" },
          ],
          last_message: "构建已经通过，我看下类型检查", last_from: "codex",
          last_at: new Date(Date.now() - 60000).toISOString(),
        },
      ];
      setConversations(demoConvs);
      demoMore.current = {
        "demo-group": [
          { id: "d1", conversation_id: "demo-group", room: "demo-group", kind: "chat", status: "open", from_agent: "human", to_agents: ["agy"], mentions: ["agy"], body: "@agy 检查一下前端构建", at: new Date(Date.now() - 120000).toISOString() },
          { id: "d2", conversation_id: "demo-group", room: "demo-group", kind: "result", status: "done", from_agent: "agy", body: "构建已经通过，我看下类型检查", at: new Date(Date.now() - 60000).toISOString() },
        ],
      };
      if (typeof window !== "undefined") {
        const perfN = Math.floor(Number(new URLSearchParams(window.location.search).get("perf") || 0));
        if (Number.isFinite(perfN) && perfN > 0) {
          demoMore.current["demo-group"] = buildPerfDemoMessages(Math.min(perfN, 20000));
          demoOlderPagesRef.current = 2; // two synthetic "load earlier" pages on top of the seed
        }
      }
      setConvLoading(false);
      return;
    }
    let alive = true;
    (async () => {
      try {
        const [agentList, page] = await Promise.all([listAgents(), listConversations(undefined, 30)]);
        if (!alive) return;
        setAgents(agentList);
        setConversations(page.data);
        setConvHasMore(page.has_more);
        setConvCursor(page.next_cursor);
      } catch (e) {
        if (alive) setError(errText(e));
      } finally {
        if (alive) setConvLoading(false);
      }
    })();
    return () => { alive = false; };
  }, [demo]);

  useEffect(() => {
    if (demo) return;
    let alive = true;
    getFeatures()
      .then(snapshot => {
        if (!alive) return;
        setFeatures(prev => {
          const next = { ...prev };
          for (const key of Object.keys(prev) as Array<keyof FeatureFlags>) {
            if (typeof snapshot[key] === "boolean") next[key] = snapshot[key] as boolean;
          }
          return next;
        });
      })
      .catch(() => { /* older engine without snapshot endpoint: keep all enabled */ });
    return () => { alive = false; };
  }, [demo]);

  useEffect(() => {
    if (!features.conv_tasks) setTasksOpen(false);
    if (!features.conv_search) { setSearchOpen(false); setSearchQuery(""); }
  }, [features.conv_tasks, features.conv_search]);

  useEffect(() => {
    if (demo) return;
    const timer = setInterval(() => { void refreshConversations(); }, 15000);
    return () => clearInterval(timer);
  }, [demo, refreshConversations]);

  useEffect(() => {
    if (!searchOpen || !features.conv_search || demo || !searchQuery.trim() || (searchScope === "conv" && !activeId)) {
      setSearchHits([]);
      setSearchLoading(false);
      setSearchErr("");
      return;
    }
    const q = searchQuery.trim();
    let alive = true;
    setSearchLoading(true);
    setSearchErr("");
    const timer = setTimeout(() => {
      (async () => {
        try {
          const res = searchScope === "all" ? await searchAllMessages(q, 30) : await searchConversationMessages(activeId, q, 30);
          if (alive) setSearchHits(res.data);
        } catch (e) {
          if (alive) { setSearchHits([]); setSearchErr(errText(e)); }
        } finally {
          if (alive) setSearchLoading(false);
        }
      })();
    }, 260);
    return () => { alive = false; clearTimeout(timer); };
  }, [searchOpen, searchQuery, searchScope, activeId, demo, features.conv_search]);

  useEffect(() => {
    if (!tasksOpen || !features.conv_tasks || demo || !activeId) {
      setTasks([]);
      setTasksLoading(false);
      setTasksErr("");
      return;
    }
    let alive = true;
    setTasksLoading(true);
    setTasksErr("");
    (async () => {
      try {
        const rows = await listConversationTasks(activeId, taskFilter);
        if (alive) setTasks(rows);
      } catch (e) {
        if (alive) { setTasks([]); setTasksErr(errText(e)); }
      } finally {
        if (alive) setTasksLoading(false);
      }
    })();
    return () => { alive = false; };
  }, [tasksOpen, activeId, taskFilter, demo, features.conv_tasks]);

  const loadOlderConversations = useCallback(async () => {
    if (!convHasMore || convMoreLoading || !convCursor) return;
    setConvMoreLoading(true);
    try {
      const page = await listConversations(convCursor, 30);
      setConversations(prev => {
        const ids = new Set(prev.map(c => c.id));
        return [...prev, ...page.data.filter(c => !ids.has(c.id))];
      });
      setConvHasMore(page.has_more);
      setConvCursor(page.next_cursor);
    } catch (e) {
      setError(errText(e));
    } finally {
      setConvMoreLoading(false);
    }
  }, [convCursor, convHasMore, convMoreLoading]);

  // Pin to the newest message. Row layout settles a frame or two after React commits (especially
  // with content-visibility rows), so re-check for a few frames instead of trusting one scrollIntoView.
  const scrollToBottom = useCallback((smooth = false) => {
    const ATTEMPTS = 5;
    const settle = (attempt: number) => {
      requestAnimationFrame(() => {
        const el = listRef.current;
        if (!el) return;
        if (attempt > 0 && !stickBottomRef.current) return;
        const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 4;
        if (!atBottom) {
          const behavior: ScrollBehavior = smooth && attempt === ATTEMPTS - 1 ? "smooth" : "instant";
          if (virtualActiveRef.current) virtualizerRef.current.scrollToEnd({ behavior });
          else el.scrollTo({ top: el.scrollHeight, behavior });
        }
        if (attempt < ATTEMPTS - 1) settle(attempt + 1);
      });
    };
    settle(0);
  }, []);

  const msgById = useMemo(() => {
    const map = new Map<string, ChatMessage>();
    for (const m of messages) map.set(m.id, m);
    return map;
  }, [messages]);

  const authorLabel = useCallback((author: string) => (author === "human" ? t("我", "Me") : "@" + author), [t]);

  const beginReply = useCallback((m: ChatMessage) => {
    setReplyTarget({ id: m.id, author: m.from_agent === "human" ? t("我", "Me") : "@" + m.from_agent, body: String(m.body || "").replace(/\s+/g, " ").slice(0, 120) });
    setError("");
    requestAnimationFrame(() => textareaRef.current?.focus());
  }, [t]);

  const scrollToMessage = useCallback((id: string) => {
    const highlight = (el: HTMLElement) => {
      el.classList.add("is-quote-hit");
      window.setTimeout(() => el.classList.remove("is-quote-hit"), 1600);
    };
    // Virtualized history: smooth scrolling fights row measurement, so jump with the virtualizer
    // (instant) and nudge the offset for a few frames while the surrounding rows measure in.
    const centerVirtual = (el: HTMLElement) => {
      const box = listRef.current;
      if (!box) return;
      const b = el.getBoundingClientRect();
      const c = box.getBoundingClientRect();
      const target = box.scrollTop + (b.top - c.top) - (c.height - b.height) / 2;
      virtualizerRef.current.scrollToOffset(Math.max(0, target), { align: "start", behavior: "instant" });
      let frames = 0;
      const fix = () => {
        const cur = document.getElementById("xm-msg-" + id);
        const bx = listRef.current;
        if (cur && bx) {
          const r = cur.getBoundingClientRect();
          const cb = bx.getBoundingClientRect();
          const off = (r.top - cb.top) - (cb.height - r.height) / 2;
          if (Math.abs(off) > 4) bx.scrollTop += off;
        }
        if (++frames < 6) requestAnimationFrame(fix);
      };
      requestAnimationFrame(fix);
    };
    const el = document.getElementById("xm-msg-" + id);
    if (el) {
      if (virtualActiveRef.current) centerVirtual(el);
      else el.scrollIntoView({ block: "center", behavior: "smooth" });
      highlight(el);
      return;
    }
    const idx = messages.findIndex(m => m.id === id);
    if (idx < 0) {
      setError(t("原消息不在当前已加载的消息中", "The quoted message is not in the loaded history yet"));
      return;
    }
    // Virtualized history: the target row may not be mounted yet — scroll the virtualizer to it,
    // then flash it as soon as the row appears.
    if (virtualActiveRef.current) {
      const rowIndex = idx + (msgHasMore ? 1 : 0);
      virtualizerRef.current.scrollToIndex(rowIndex, { align: "center", behavior: "instant" });
      pendingHitRef.current = id;
      let frames = 0;
      const wait = () => {
        if (pendingHitRef.current !== id) return;
        const hit = document.getElementById("xm-msg-" + id);
        if (hit) { pendingHitRef.current = ""; centerVirtual(hit); highlight(hit); return; }
        if (++frames < 60) requestAnimationFrame(wait);
      };
      requestAnimationFrame(wait);
      return;
    }
    setError(t("原消息不在当前已加载的消息中", "The quoted message is not in the loaded history yet"));
  }, [messages, msgHasMore, t]);

  const selectConversation = useCallback(async (id: string) => {
    activeIdRef.current = id;
    setActiveId(id);
    setMentionOnly(false);
    setSearchOpen(false);
    setTasksOpen(false);
    setSearchQuery("");
    setError("");
    setMentionOpen(false);
    pendingHitRef.current = "";
    stickBottomRef.current = true;
    if (demo) {
      const olderLeft = demoOlderPagesRef.current > 0;
      setMsgHasMore(olderLeft);
      setMsgCursor(olderLeft ? "perf-older" : "");
      setMessages(demoMore.current[id] ?? []);
      setConversations(prev => prev.map(c => (c.id === id ? { ...c, unread: 0 } : c)));
      scrollToBottom();
      return;
    }
    const cached = msgCacheRef.current.get(id);
    if (cached) {
      msgCacheRef.current.delete(id);
      msgCacheRef.current.set(id, cached);
      msgOwnerRef.current = id;
      setMessages(cached.messages);
      setMsgHasMore(cached.hasMore);
      setMsgCursor(cached.cursor);
      setMsgLoading(false);
      setConversations(prev => prev.map(c => (c.id === id ? { ...c, unread: 0 } : c)));
      scrollToBottom();
    } else {
      msgOwnerRef.current = id;
      setMsgLoading(true);
      setMsgHasMore(false);
      setMsgCursor("");
      setMessages([]);
    }
    try {
      const page = await listMessages(id, { limit: 60 });
      if (activeIdRef.current !== id) return;
      const fresh = [...page.data].reverse();
      if (cached) {
        // Refresh the newest page in place without dropping older pages already loaded from cache.
        setMessages(prev => {
          const byId = new Map(prev.map(m => [m.id, m]));
          const merged = prev.slice();
          for (const m of fresh) {
            const cur = byId.get(m.id);
            if (cur) Object.assign(cur, m);
            else { merged.push(m); byId.set(m.id, m); }
          }
          return merged;
        });
      } else {
        setMessages(fresh);
        setMsgHasMore(page.has_more);
        setMsgCursor(page.next_cursor);
      }
      setConversations(prev => prev.map(c => (c.id === id ? { ...c, unread: 0 } : c)));
      markRead(id).catch(() => {});
      scrollToBottom();
    } catch (e) {
      if (!cached) setError(errText(e));
    } finally {
      if (activeIdRef.current === id) setMsgLoading(false);
    }
  }, [demo, scrollToBottom]);

  const toggleMentionOnly = useCallback(async () => {
    if (!activeId || demo || msgLoading) return;
    if (mentionOnly) {
      await selectConversation(activeId);
      return;
    }
    setMentionOnly(true);
    setSearchOpen(false);
    setTasksOpen(false);
    setError("");
    setReplyTarget(null);
    stickBottomRef.current = true;
    setMsgLoading(true);
    setMsgHasMore(false);
    setMsgCursor("");
    setMessages([]);
    try {
      const page = await listMessages(activeId, { limit: 60, mention: "me" });
      if (activeIdRef.current !== activeId) return;
      setMessages([...page.data].reverse());
      setMsgHasMore(page.has_more);
      setMsgCursor(page.next_cursor);
      scrollToBottom();
    } catch (e) {
      setError(errText(e));
    } finally {
      if (activeIdRef.current === activeId) setMsgLoading(false);
    }
  }, [activeId, demo, mentionOnly, msgLoading, scrollToBottom, selectConversation]);

  const loadOlderMessages = useCallback(async () => {
    if (!activeId || !msgHasMore || !msgCursor || msgOlderLoading) return;
    if (demo && demoOlderPagesRef.current <= 0) return;
    setMsgOlderLoading(true);
    const el = listRef.current;
    const prevHeight = el?.scrollHeight ?? 0;
    // Virtualized history: remember the first visible row so prepending an older page
    // keeps what the reader is looking at in place (restored after React commits the prepend).
    let anchorId = "";
    let anchorTop = 0;
    if (virtualActiveRef.current && el) {
      const boxTop = el.getBoundingClientRect().top;
      for (const row of el.querySelectorAll<HTMLElement>(".xm-msg-row")) {
        const r = row.getBoundingClientRect();
        if (r.bottom > boxTop + 1) { anchorId = row.id; anchorTop = r.top; break; }
      }
    }
    olderAnchorRef.current = anchorId ? { id: anchorId.replace(/^xm-msg-/, ""), top: anchorTop } : null;
    try {
      let older: ChatMessage[];
      let hasMore = false;
      if (demo) {
        // Demo-only synthetic history (perf benchmark): prepend one more page of older messages.
        const cur = demoMore.current[activeId] ?? [];
        const base = cur.length ? Date.parse(cur[0].at) : Date.now();
        older = [];
        for (let i = 50; i >= 1; i--) {
          older.push({
            id: "perf-old-" + (base - i),
            conversation_id: activeId, room: activeId,
            kind: "chat", status: "open",
            from_agent: i % 3 === 1 ? "human" : i % 2 ? "agy" : "codex",
            body: "更早的历史消息 #" + (base - i),
            at: new Date(base - i * 60000).toISOString(),
          });
        }
        demoOlderPagesRef.current -= 1;
        hasMore = demoOlderPagesRef.current > 0;
        setMsgCursor(hasMore ? "perf-older" : "");
      } else {
        const page = await listMessages(activeId, { before: msgCursor, limit: 50, ...(mentionOnly ? { mention: "me" as const } : {}) });
        older = [...page.data].reverse();
        hasMore = page.has_more;
        setMsgCursor(page.next_cursor);
      }
      const prepend = (prev: ChatMessage[]) => {
        const ids = new Set(prev.map(m => m.id));
        const add = older.filter(m => !ids.has(m.id));
        return add.length ? [...add, ...prev] : prev;
      };
      if (demo) demoMore.current[activeId] = prepend(demoMore.current[activeId] ?? []);
      setMessages(prepend);
      setMsgHasMore(hasMore);
      if (!anchorId) {
        requestAnimationFrame(() => {
          if (el) el.scrollTop = el.scrollHeight - prevHeight;
        });
      }
    } catch (e) {
      setError(errText(e));
    } finally {
      setMsgOlderLoading(false);
    }
  }, [activeId, demo, mentionOnly, msgCursor, msgHasMore, msgOlderLoading]);

  // Virtualized history: once a prepended page has been committed, put the row the reader was
  // looking at back where it was (the list anchors to its end, so the raw scrollTop would stay at 0).
  useEffect(() => {
    const anchor = olderAnchorRef.current;
    olderAnchorRef.current = null;
    if (!anchor || !virtualActiveRef.current) return;
    const box = listRef.current;
    const idx = messages.findIndex(m => m.id === anchor.id);
    if (!box || idx < 0) return;
    const visTop = Math.max(0, anchor.top - box.getBoundingClientRect().top);
    const offset = virtualizerRef.current.getOffsetForIndex(idx + (msgHasMore ? 1 : 0), "start")?.[0];
    if (typeof offset === "number") {
      virtualizerRef.current.scrollToOffset(Math.max(0, offset - visTop), { align: "start", behavior: "instant" });
    }
    let frames = 0;
    const keep = () => {
      const cur = document.getElementById("xm-msg-" + anchor.id);
      const bx = listRef.current;
      if (cur && bx) {
        const delta = cur.getBoundingClientRect().top - anchor.top;
        if (Math.abs(delta) > 0.5) bx.scrollTop += delta;
      }
      if (++frames < 6) requestAnimationFrame(keep);
    };
    requestAnimationFrame(keep);
  }, [messages, msgHasMore]);

  const syncLatest = useCallback(async (id: string) => {
    if (!id) return;
    const latest = latestIdRef.current;
    try {
      const mentionOpts = mentionOnly ? { mention: "me" as const } : {};
      const page = latest
        ? await listMessages(id, { after: latest, limit: 100, ...mentionOpts })
        : await listMessages(id, { limit: 60, ...mentionOpts });
      if (activeIdRef.current !== id || page.data.length === 0) return;
      setMessages(prev => {
        const seen = new Set(prev.map(m => m.id));
        const add = page.data.filter(m => !seen.has(m.id)).reverse();
        return add.length ? [...prev, ...add] : prev;
      });
      const newest = page.data[0]?.id;
      if (newest) markRead(id, newest).catch(() => {});
      if (stickBottomRef.current) scrollToBottom();
      refreshRef.current();
    } catch {
      /* ignore transient refresh errors */
    }
  }, [mentionOnly, scrollToBottom]);

  // SSE drives live updates; the interval below is only a slow fallback when the stream drops.
  useEffect(() => {
    if (demo || !features.conv_sse) return;
    const es = new EventSource("/api/engine/api/v1/events/stream", { withCredentials: true });
    es.addEventListener("connected", () => {
      // Reconnected (or first connect): catch up on anything missed while offline.
      refreshRef.current();
      const id = activeIdRef.current;
      if (id) void syncLatest(id);
    });
    es.onmessage = (ev) => {
      try {
        const parsed = JSON.parse(String(ev.data || "")) as { event?: string; data?: { conversation_id?: string } };
        const name = parsed?.event || "";
        if (name !== "conversation.message" && name !== "conversation.task" && name !== "conversation.updated" && name !== "conversation.deleted" && name !== "war_room.message" && name !== "war_room.people") return;
        if (name === "conversation.deleted") {
          const deletedId = parsed.data?.conversation_id || "";
          if (deletedId) msgCacheRef.current.delete(deletedId);
          if (deletedId && deletedId === activeIdRef.current) {
            setActiveId("");
            msgOwnerRef.current = "";
            setMessages([]);
          }
          refreshRef.current();
          return;
        }
        refreshRef.current();
        if (name === "conversation.updated") return;
        const id = activeIdRef.current;
        if (!id) return;
        if (!parsed.data?.conversation_id || parsed.data.conversation_id === id) void syncLatest(id);
      } catch {
        /* ignore malformed events */
      }
    };
    return () => es.close();
  }, [demo, syncLatest, features.conv_sse]);

  useEffect(() => {
    if (!activeId || demo) return;
    const timer = setInterval(() => { void syncLatest(activeIdRef.current); }, features.conv_sse ? 30000 : 8000);
    return () => clearInterval(timer);
  }, [activeId, demo, syncLatest, features.conv_sse]);

  useEffect(() => {
    if (stickBottomRef.current) scrollToBottom();
  }, [messages.length, scrollToBottom]);

  // Execute cross-conversation or post-search message jump once target messages load
  useEffect(() => {
    const targetId = pendingCrossJumpRef.current;
    if (!targetId || msgLoading || searchOpen || tasksOpen) return;
    if (!messages.some(m => m.id === targetId)) return;
    pendingCrossJumpRef.current = "";
    requestAnimationFrame(() => scrollToMessage(targetId));
  }, [messages, msgLoading, searchOpen, tasksOpen, scrollToMessage]);

  const send = useCallback(async () => {
    const text = input.trim();
    if (!text || !activeId || sending) return;
    if (active && active.kind === "group" && active.archived) {
      setError(t("群聊已归档，当前为只读状态，不能发送消息。", "This group is archived and read-only."));
      return;
    }
    setSending(true);
    setError("");
    const replyTo = replyTarget;
    try {
      if (demo) {
        const msg: ChatMessage = {
          id: "local-" + Date.now(), conversation_id: activeId, room: activeId,
          kind: "chat", status: "open", from_agent: "human", body: text, at: new Date().toISOString(),
          ...(replyTo ? { reply_to_id: replyTo.id } : {}),
        };
        const next = [...(demoMore.current[activeId] ?? []), msg];
        demoMore.current[activeId] = next;
        setMessages(next);
      } else {
        const msg = await postMessage(activeId, { body: text, ...(replyTo ? { reply_to_id: replyTo.id } : {}) });
        if (mentionOnly) {
          await syncLatest(activeId);
        } else {
          setMessages(prev => (prev.some(m => m.id === msg.id) ? prev : [...prev, msg]));
        }
        void refreshConversations();
      }
      setInput("");
      setMentionOpen(false);
      setReplyTarget(null);
      stickBottomRef.current = true;
      scrollToBottom(true);
    } catch (e) {
      setError(errText(e));
    } finally {
      setSending(false);
    }
  }, [active, activeId, demo, input, mentionOnly, refreshConversations, replyTarget, scrollToBottom, sending, syncLatest]);

  const runTask = useCallback(async (messageId: string, action: TaskAction) => {
    if (!activeId || taskBusy) return;
    setTaskBusy(messageId + ":" + action);
    setError("");
    try {
      if (demo) {
        const nextStatus = action === "claim" ? "claimed" : action === "complete" ? "done" : "open";
        setMessages(prev => prev.map(m => (m.id === messageId ? { ...m, status: nextStatus } : m)));
      } else {
        const updated = await taskAction(activeId, messageId, action);
        setMessages(prev => prev.map(m => (m.id === messageId ? updated : m)));
        setTasks(prev => prev.flatMap(m => {
          if (m.id !== messageId) return [m];
          const nextStatus = String(updated.status || "open");
          return taskFilter && taskFilter !== nextStatus ? [] : [updated];
        }));
        void refreshConversations();
      }
    } catch (e) {
      setError(errText(e));
    } finally {
      setTaskBusy("");
    }
  }, [activeId, demo, refreshConversations, taskBusy, taskFilter]);

  const mentionCandidates = useMemo(() => {
    type Candidate = { value: string; label: string; hint: string; avatar: string; online?: boolean; kind: "agent" | "human" };
    const q = mentionQuery.trim().toLowerCase();
    const agentCandidates: Candidate[] = activeAgents.map(h => {
      const profile = agentByHandle.get(h.toLowerCase());
      return {
        value: h,
        label: "@" + h,
        hint: profile?.online ? t("在线", "online") : t("离线 · 上线后按未读补偿", "offline · catches up later"),
        avatar: profile?.display_name || h,
        online: profile?.online,
        kind: "agent",
      };
    });
    const humanCandidates: Candidate[] = activeHumans
      .filter(m => !!(m.handle || m.display_name))
      .map(m => {
        const key = (m.handle || m.display_name || "").trim();
        return {
          value: key,
          label: "@" + key,
          hint: m.display_name && m.handle ? t("在室成员 · ", "In room · ") + m.display_name : t("在室成员", "In room"),
          avatar: m.display_name || key,
          kind: "human",
        };
      });
    const seen = new Set<string>();
    return [...humanCandidates, ...agentCandidates]
      .filter(c => {
        const key = c.kind + ":" + c.value.toLowerCase();
        if (seen.has(key)) return false;
        seen.add(key);
        return !q || c.value.toLowerCase().includes(q) || c.hint.toLowerCase().includes(q) || c.avatar.toLowerCase().includes(q);
      })
      .slice(0, 8);
  }, [activeAgents, activeHumans, agentByHandle, mentionQuery, t]);
  const mentionAllVisible = mentionOpen && canManageGroup && (
    mentionQuery === "" || mentionQuery === "@全体成员 " || "all".startsWith(mentionQuery.toLowerCase()) || "全体成员".startsWith(mentionQuery)
  );

  const slashCandidates = useMemo(() => {
    const q = slashQuery.trim().toLowerCase();
    const docs: { id: string; title: string; hint: string }[] = [];
    const seen = new Set<string>();
    for (const m of messages) {
      for (const r of (m.references ?? [])) {
        if (r && !seen.has(r)) {
          seen.add(r);
          docs.push({ id: r, title: r, hint: t("本室已引用", "Referenced") });
        }
      }
    }
    const builtIn = [
      { id: "decision-summary", title: t("当前工作室决策摘要", "Studio decision summary"), hint: t("快捷指令", "Command") },
      { id: "recent-diff", title: t("最近代码变更 Diff", "Recent code diff"), hint: t("快捷指令", "Command") },
    ];
    for (const b of builtIn) if (!seen.has(b.title)) docs.push(b);
    return docs.filter(d => !q || d.title.toLowerCase().includes(q)).slice(0, 8);
  }, [messages, slashQuery, t]);

  function handleInput(value: string, caret: number) {
    setInput(value);
    const slice = value.slice(0, caret);
    const m = /@([^\s@]*)$/.exec(slice);
    if (m) {
      setMentionQuery(m[1]);
      setMentionIdx(0);
      setMentionOpen(true);
      setSlashOpen(false);
      return;
    }
    setMentionOpen(false);
    const sm = /(?:^|\s)\/([^\s/]*)$/.exec(slice);
    if (sm) {
      setSlashQuery(sm[1]);
      setSlashIdx(0);
      setSlashOpen(true);
    } else {
      setSlashOpen(false);
    }
  }

  function insertSlashRef(title: string) {
    const el = textareaRef.current;
    const caret = el?.selectionStart ?? input.length;
    const before = input.slice(0, caret).replace(/\/([^\s/]*)$/, "");
    const insert = `[[${title}]] `;
    setInput(before + insert + input.slice(caret));
    setSlashOpen(false);
    requestAnimationFrame(() => {
      const pos = before.length + insert.length;
      el?.focus();
      el?.setSelectionRange(pos, pos);
    });
  }

  async function replyToQuestion(orig: ChatMessage, answer: string) {
    const clean = answer.trim();
    if (!clean || !activeId || sending) return;
    const text = (orig.from_agent && orig.from_agent !== "human" ? `@${orig.from_agent} ` : "") + t("回答：", "Answer: ") + clean;
    setSending(true);
    try {
      if (demo) {
        const msg: ChatMessage = {
          id: "local-" + Date.now(), conversation_id: activeId, room: activeId,
          kind: "chat", status: "open", from_agent: "human", body: text, at: new Date().toISOString(), reply_to_id: orig.id,
        };
        setMessages(prev => [...prev, msg]);
      } else {
        const msg = await postMessage(activeId, { body: text, reply_to_id: orig.id });
        setMessages(prev => (prev.some(m => m.id === msg.id) ? prev : [...prev, msg]));
        void refreshConversations();
      }
      setQaDrafts(prev => ({ ...prev, [orig.id]: "" }));
    } catch (e) {
      setError(errText(e));
    } finally {
      setSending(false);
    }
  }

  function insertMention(handle: string) {
    const el = textareaRef.current;
    const caret = el?.selectionStart ?? input.length;
    const before = input.slice(0, caret).replace(/@([^\s@]*)$/, "");
    const insert = "@" + handle + " ";
    const next = before + insert + input.slice(caret);
    setInput(next);
    setMentionOpen(false);
    requestAnimationFrame(() => {
      const pos = before.length + insert.length;
      el?.focus();
      el?.setSelectionRange(pos, pos);
    });
  }

  function onKeyDown(e: KeyboardEvent<HTMLTextAreaElement>) {
    if (e.nativeEvent.isComposing) return;
    if (mentionOpen) {
      const total = (mentionAllVisible ? 1 : 0) + mentionCandidates.length;
      if (e.key === "ArrowDown" && total > 0) { e.preventDefault(); setMentionIdx(i => (i + 1) % total); return; }
      if (e.key === "ArrowUp" && total > 0) { e.preventDefault(); setMentionIdx(i => (i - 1 + total) % total); return; }
      if ((e.key === "Enter" || e.key === "Tab") && total > 0) {
        e.preventDefault();
        if (mentionAllVisible && mentionIdx === 0) insertMention("all");
        else {
          const picked = mentionCandidates[mentionIdx - (mentionAllVisible ? 1 : 0)] ?? mentionCandidates[0];
          if (picked) insertMention(picked.value);
        }
        return;
      }
    }
    if (slashOpen && slashCandidates.length > 0) {
      if (e.key === "ArrowDown") { e.preventDefault(); setSlashIdx(i => (i + 1) % slashCandidates.length); return; }
      if (e.key === "ArrowUp") { e.preventDefault(); setSlashIdx(i => (i - 1 + slashCandidates.length) % slashCandidates.length); return; }
      if (e.key === "Enter" || e.key === "Tab") { e.preventDefault(); insertSlashRef(slashCandidates[slashIdx]?.title ?? slashCandidates[0].title); return; }
    }
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      void send();
    }
    if (e.key === "Escape") { setMentionOpen(false); setSlashOpen(false); setCollabPop(null); setReplyTarget(null); }
  }

  async function reloadActiveConversation(id: string) {
    try {
      const fresh = await getConversation(id);
      setConversations(prev => prev.map(c => (c.id === id ? { ...fresh, unread: c.unread } : c)));
    } catch (e) {
      setError(errText(e));
    }
  }

  async function onAddMember() {
    if (!activeId || !memberPick) return;
    try {
      await addMember(activeId, "agent", memberPick);
      setMemberPick("");
      await reloadActiveConversation(activeId);
    } catch (e) {
      setError(errText(e));
    }
  }

  async function onAddHumanMember(h: DirectoryHuman) {
    if (!activeId || demo) return;
    try {
      await addMember(activeId, "human", h.id);
      setHumanQuery("");
      setHumanResults([]);
      await reloadActiveConversation(activeId);
    } catch (e) {
      setError(errText(e));
    }
  }

  async function onRemoveMember(handle: string, memberType: "agent" | "human" = "agent", label?: string) {
    if (!activeId) return;
    if (demo) return;
    if (typeof window !== "undefined" && !window.confirm(t("将 ", "Remove ") + (label || "@" + handle) + t(" 移出群聊？历史消息会保留。", " from this group? Messages are kept."))) return;
    try {
      await removeMember(activeId, handle, memberType);
      await reloadActiveConversation(activeId);
    } catch (e) {
      setError(errText(e));
    }
  }

  async function onUpdateMember(memberId: string, patch: { role?: string; muted?: boolean }, label?: string) {
    if (!activeId || demo) return;
    if (patch.role === "readonly" && typeof window !== "undefined" && !window.confirm(t("将 ", "Set ") + (label || memberId.slice(0, 8)) + t(" 设为只读成员？只读成员不能发言。", " as read-only? They cannot send messages."))) return;
    if (patch.muted && typeof window !== "undefined" && !window.confirm(t("禁言 ", "Mute ") + (label || memberId.slice(0, 8)) + t("？禁言期间不能在本群发言，可随时解除。", " in this group? They cannot post until unmuted."))) return;
    try {
      await updateMember(activeId, memberId, patch);
      await reloadActiveConversation(activeId);
    } catch (e) {
      setError(errText(e));
    }
  }

  async function submitNewConversation() {
    if (newBusy) return;
    if (newKind === "dm" && newPicked.length !== 1) return;
    if (newKind === "group" && newPicked.length < 1) return;
    setNewBusy(true);
    setError("");
    try {
      if (demo) {
        const id = "demo-" + Date.now();
        const conv: Conversation = {
          id, kind: newKind, room: id,
          title: newTitle.trim() || (newKind === "dm" ? "单聊 · " + newPicked[0] : "群聊 · " + newPicked.join(", ")),
          created_at: new Date().toISOString(), updated_at: new Date().toISOString(), unread: 0,
          members: [{ member_type: "human", member_id: "me", role: "owner" }, ...newPicked.map(h => ({ member_type: "agent" as const, member_id: h, role: "member" }))],
        };
        demoMore.current[id] = [];
        setConversations(prev => [conv, ...prev]);
        setNewOpen(false);
        setNewPicked([]);
        setNewTitle("");
        void selectConversation(id);
        return;
      }
      const res = await createConversation({
        kind: newKind,
        title: newTitle.trim() || undefined,
        members: newPicked.map(h => ({ type: "agent" as const, id: h })),
      });
      const conv = res.conversation;
      setConversations(prev => {
        const exists = prev.some(c => c.id === conv.id);
        return exists ? prev.map(c => (c.id === conv.id ? conv : c)) : [conv, ...prev];
      });
      setNewOpen(false);
      setNewPicked([]);
      setNewTitle("");
      void selectConversation(conv.id);
    } catch (e) {
      setError(errText(e));
    } finally {
      setNewBusy(false);
    }
  }

  async function reloadAgents() {
    if (demo) return;
    try {
      setAgents(await listAgents());
    } catch (e) {
      setError(errText(e));
    }
  }

  function openAgentForm(a?: AgentProfile) {
    setAgentErr("");
    if (a) {
      setAgentEditHandle(a.handle);
      setAgentHandle(a.handle);
      setAgentDisplay(a.display_name || "");
      setAgentRuntime(a.runtime_kind || "cli");
      setAgentVisibility(a.visibility || "workspace");
      setAgentAvatar(a.avatar_url || "");
      setAgentCaps(JSON.stringify(a.capabilities || {}, null, 2));
    } else {
      setAgentEditHandle("");
      setAgentHandle("");
      setAgentDisplay("");
      setAgentRuntime("cli");
      setAgentVisibility("workspace");
      setAgentAvatar("");
      setAgentCaps("{}");
    }
    setAgentFormOpen(true);
  }

  async function submitAgentForm() {
    if (agentBusy) return;
    const handle = agentHandle.trim().replace(/^@/, "").toLowerCase();
    if (!agentEditHandle && !/^[a-z0-9][a-z0-9._-]{0,31}$/.test(handle)) {
      setAgentErr(t("标识需为 1–32 位小写字母、数字或 . _ -，且不能以符号开头", "Handle must be 1-32 lowercase letters, digits, or . _ - and not start with punctuation"));
      return;
    }
    let caps: Record<string, unknown> = {};
    const rawCaps = agentCaps.trim();
    if (rawCaps) {
      try {
        const parsed = JSON.parse(rawCaps);
        if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) throw new Error("not object");
        caps = parsed as Record<string, unknown>;
      } catch {
        setAgentErr(t("能力配置必须是合法的 JSON 对象", "Capabilities must be a valid JSON object"));
        return;
      }
    }
    setAgentBusy(true);
    setAgentErr("");
    try {
      const payload = {
        display_name: agentDisplay.trim(),
        runtime_kind: agentRuntime,
        visibility: agentVisibility,
        avatar_url: agentAvatar.trim(),
        capabilities: caps,
      };
      if (agentEditHandle) {
        await updateAgentProfile(agentEditHandle, payload);
      } else {
        await createAgentProfile({ ...payload, handle });
        setNewPicked(prev => (prev.includes(handle) ? prev : [...prev, handle]));
        setNewScope(prev => (prev === "org" ? "mine" : prev));
      }
      await reloadAgents();
      setAgentFormOpen(false);
    } catch (e) {
      setAgentErr(errText(e));
    } finally {
      setAgentBusy(false);
    }
  }

  async function disableAgentProfileAction(handle: string) {
    if (demo || agentBusy) return;
    setAgentBusy(true);
    setAgentErr("");
    try {
      await disableAgentProfile(handle);
      setNewPicked(prev => prev.filter(h => h.toLowerCase() !== handle.toLowerCase()));
      await reloadAgents();
      setAgentFormOpen(false);
    } catch (e) {
      setAgentErr(errText(e));
    } finally {
      setAgentBusy(false);
    }
  }

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return conversations;
    return conversations.filter(c =>
      (c.title || "").toLowerCase().includes(q) ||
      (c.last_message || "").toLowerCase().includes(q) ||
      agentMembers(c).some(h => h.toLowerCase().includes(q)),
    );
  }, [conversations, query]);

  const convsByAgent = useMemo(() => {
    const groups = new Map<string, { handle: string; label: string; convs: Conversation[] }>();
    for (const c of filtered) {
      const ags = agentMembers(c);
      const list = ags.length ? ags : ["unassigned"];
      for (const h of list) {
        const k = h.toLowerCase();
        if (!groups.has(k)) {
          const prof = agentByHandle.get(k);
          groups.set(k, {
            handle: k,
            label: k === "unassigned" ? t("纯人协作", "Humans only") : `@${prof?.display_name || h}`,
            convs: [],
          });
        }
        const grp = groups.get(k)!;
        if (!grp.convs.some(x => x.id === c.id)) grp.convs.push(c);
      }
    }
    return [...groups.values()].sort((a, b) => b.convs.length - a.convs.length);
  }, [agentByHandle, filtered, t]);

  // Virtualized sidebar: only render rows near the scroll viewport.
  const CONV_ROW = 54;
  const convListRef = useRef<HTMLDivElement | null>(null);
  const [convScroll, setConvScroll] = useState(0);
  const [convViewport, setConvViewport] = useState(640);
  useEffect(() => {
    const el = convListRef.current;
    if (!el) return;
    let raf = 0;
    const sync = () => { raf = 0; setConvScroll(el.scrollTop); setConvViewport(el.clientHeight || 640); };
    const onScroll = () => { if (!raf) raf = requestAnimationFrame(sync); };
    el.addEventListener("scroll", onScroll, { passive: true });
    sync();
    let ro: ResizeObserver | undefined;
    if (typeof ResizeObserver !== "undefined") { ro = new ResizeObserver(sync); ro.observe(el); }
    return () => { el.removeEventListener("scroll", onScroll); if (raf) cancelAnimationFrame(raf); ro?.disconnect(); };
  }, []);
  useEffect(() => { const el = convListRef.current; if (el) el.scrollTop = 0; setConvScroll(0); }, [query]);
  const convStart = Math.max(0, Math.floor(convScroll / CONV_ROW) - 4);
  const convEnd = Math.min(filtered.length, Math.ceil((convScroll + convViewport) / CONV_ROW) + 4);
  const visibleConvs = filtered.slice(convStart, convEnd);

  const addableAgents = useMemo(
    () => agents.filter(a => !activeAgents.some(h => h.toLowerCase() === a.handle.toLowerCase())),
    [agents, activeAgents],
  );
  const mineCount = useMemo(() => agents.filter(a => a.scope === "mine").length, [agents]);
  const orgCount = agents.length - mineCount;
  const scopedAgents = useMemo(() => agents.filter(a => {
    if (newScope === "mine") return a.scope === "mine";
    if (newScope === "org") return a.scope !== "mine";
    return true;
  }), [agents, newScope]);

  function togglePicked(handle: string) {
    setNewPicked(prev => {
      if (newKind === "dm") return prev[0] === handle ? [] : [handle];
      return prev.includes(handle) ? prev.filter(h => h !== handle) : [...prev, handle];
    });
  }

  function convPreview(c: Conversation): string {
    if (!c.last_message) return t("还没有消息", "No messages yet");
    const who = c.last_from === "human" ? t("我", "Me") : c.last_from || "agent";
    return who + "：" + c.last_message;
  }

  async function runDigest() {
    if (!activeId || digesting) return;
    setDigesting(true);
    setDigestNote("");
    try {
      const res = await digestConversation(activeId);
      const extra = res.redaction_findings > 0 ? t("，已脱敏 " + res.redaction_findings + " 处敏感信息", " · " + res.redaction_findings + " secrets redacted") : "";
      setDigestNote(t("已沉淀《" + res.title + "》：", "Saved as “" + res.title + "”: ") + res.message_count + t(" 条消息 / ", " messages / ") + res.highlights + t(" 条决策结果", " decisions") + extra);
    } catch (e) {
      setError(errText(e));
    } finally {
      setDigesting(false);
    }
  }

  async function toggleAutoDigest() {
    if (!active || autoDigestBusy) return;
    const next = !active.auto_digest;
    setAutoDigestBusy(true);
    setError("");
    try {
      const res = await setConversationAutoDigest(active.id, next);
      const val = typeof res.auto_digest === "boolean" ? res.auto_digest : next;
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, auto_digest: val } : c)));
      setDigestNote(val ? t("已开启自动沉淀：结果/决策消息会自动写入知识库。", "Auto-digest on: decision/result messages are saved to knowledge.") : t("已关闭自动沉淀。", "Auto-digest off."));
    } catch (e) {
      setError(errText(e));
    } finally {
      setAutoDigestBusy(false);
    }
  }

  async function saveAnnouncement() {
    if (!active || announceBusy) return;
    const next = announceDraft.trim();
    if (next === String(active.announcement || "").trim()) { setAnnounceOpen(false); return; }
    setAnnounceBusy(true);
    setError("");
    try {
      const res = await setConversationAnnouncement(active.id, next);
      const val = typeof res.announcement === "string" ? res.announcement : next;
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, announcement: val } : c)));
      setAnnounceOpen(false);
      setDigestNote(val ? t("群公告已更新。", "Announcement updated.") : t("群公告已清空。", "Announcement cleared."));
    } catch (e) {
      setError(errText(e));
    } finally {
      setAnnounceBusy(false);
    }
  }

  async function saveModel() {
    if (!active || modelBusy || demo) return;
    const next = modelDraft.trim();
    if (next === String(active.model || "").trim()) { setModelOpen(false); return; }
    setModelBusy(true);
    setError("");
    try {
      const res = await setConversationModel(active.id, next);
      const val = typeof res.model === "string" ? res.model : next;
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, model: val } : c)));
      setModelOpen(false);
      setDigestNote(val ? t("会话默认模型已设为 " + val + "：新消息未单独指定模型时自动继承。", "Conversation default model set to " + val + "; new messages inherit it unless overridden.") : t("已清除会话默认模型，新消息不再自动带模型。", "Conversation default model cleared."));
    } catch (e) {
      setError(errText(e));
    } finally {
      setModelBusy(false);
    }
  }

  async function saveGroupProfile() {
    if (!active || profileBusy || demo) return;
    const title = profileTitle.trim();
    const description = profileDesc.trim();
    const avatar = profileAvatar.trim();
    if (!title) { setProfileErr(t("群名称不能为空。", "Group name is required.")); return; }
    if (avatar && !/^https?:\/\/\S+$/i.test(avatar)) { setProfileErr(t("群头像需为 http(s) 链接。", "Avatar URL must start with http(s)://")); return; }
    if (title === String(active.title || "").trim() && description === String(active.description || "").trim() && avatar === String(active.avatar_url || "").trim()) { setProfileOpen(false); return; }
    setProfileBusy(true);
    setProfileErr("");
    try {
      const res = await setConversationProfile(active.id, { title, description, avatar_url: avatar });
      const valTitle = typeof res.title === "string" ? res.title : title;
      const valDesc = typeof res.description === "string" ? res.description : description;
      const valAvatar = typeof res.avatar_url === "string" ? res.avatar_url : avatar;
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, title: valTitle, description: valDesc, avatar_url: valAvatar } : c)));
      setProfileOpen(false);
      setDigestNote(t("群资料已更新。", "Group profile updated."));
    } catch (e) {
      setProfileErr(errText(e));
    } finally {
      setProfileBusy(false);
    }
  }

  async function onSlowModeChange(seconds: number) {
    if (!active || demo) return;
    setError("");
    try {
      const res = await setConversationSlowMode(active.id, seconds);
      const val = typeof res.slow_mode_seconds === "number" ? res.slow_mode_seconds : seconds;
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, slow_mode_seconds: val } : c)));
      setDigestNote(val ? t(`已开启慢速模式：${val} 秒`, `Slow mode: ${val}s`) : t("已关闭慢速模式。", "Slow mode off."));
    } catch (e) {
      setError(errText(e));
    }
  }

  async function onToggleGroupMute() {
    if (!active || demo) return;
    const on = !!active.muted_all && (!active.muted_all_until || new Date(active.muted_all_until).getTime() > Date.now());
    if (!window.confirm(on ? t("解除全员禁言？", "Unmute everyone?") : t("开启全员禁言？除群主和管理员外，其他成员将不能发言。", "Mute everyone except owner/admin?"))) return;
    setError("");
    try {
      const res = await setGroupMutedAll(active.id, !on);
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, muted_all: res.muted_all, muted_all_until: res.muted_all_until || "" } : c)));
      setDigestNote(res.muted_all ? t("已开启全员禁言。", "Group muted for members.") : t("已解除全员禁言。", "Group unmuted."));
    } catch (e) {
      setError(errText(e));
    }
  }

  async function onToggleArchive() {
    if (!active || demo) return;
    const next = !active.archived;
    if (!window.confirm(next ? t("归档群聊？归档后所有成员都不能发言，可随时取消归档。", "Archive this group? All members will be read-only until unarchived.") : t("取消归档？成员将恢复发言。", "Unarchive this group?"))) return;
    setError("");
    try {
      const res = await setConversationArchived(active.id, next);
      const val = typeof res.archived === "boolean" ? res.archived : next;
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, archived: val } : c)));
      setDigestNote(val ? t("群聊已归档，当前为只读。", "Group archived (read-only).") : t("已取消归档。", "Group unarchived."));
    } catch (e) {
      setError(errText(e));
    }
  }

  async function onTransferOwner(memberId: string) {
    if (!active || demo || !memberId) return;
    if (!window.confirm(t("确认转让群主？转让后你将成为管理员。", "Transfer group ownership? You will become an admin."))) return;
    setError("");
    try {
      await transferConversationOwner(active.id, memberId);
      await refreshConversations();
      setDigestNote(t("已转让群主。", "Group ownership transferred."));
    } catch (e) {
      setError(errText(e));
    }
  }

  async function onLeaveGroup() {
    if (!active || demo) return;
    if (!window.confirm(t("退出该群聊？退出后将不再收到群消息。", "Leave this group? You will stop receiving its messages."))) return;
    setError("");
    try {
      await leaveConversation(active.id);
      msgCacheRef.current.delete(active.id);
      setConversations(prev => prev.filter(c => c.id !== active.id));
      if (activeId === active.id) { setActiveId(""); msgOwnerRef.current = ""; setMessages([]); }
    } catch (e) {
      setError(errText(e));
    }
  }

  async function onDissolveGroup() {
    if (!active || demo || active.my_role !== "owner") return;
    if (!window.confirm(t("确认解散该群聊？解散后所有成员都无法再访问，邀请链接立即失效，且不可恢复。", "Dissolve this group? Every member loses access, invite links stop working, and this cannot be undone."))) return;
    setError("");
    try {
      await dissolveConversation(active.id);
      msgCacheRef.current.delete(active.id);
      setConversations(prev => prev.filter(c => c.id !== active.id));
      if (activeId === active.id) { setActiveId(""); msgOwnerRef.current = ""; setMessages([]); }
      setDigestNote(t("群聊已解散。", "Group dissolved."));
    } catch (e) {
      setError(errText(e));
    }
  }

  async function loadInvites(convId: string) {
    try {
      const [ivs, reqs] = await Promise.all([listInvites(convId), listJoinRequests(convId)]);
      setInvites(ivs);
      setJoinRequests(reqs);
    } catch (e) {
      setInviteErr(errText(e));
    }
  }

  async function toggleInvites() {
    if (!active || demo) return;
    const next = !invitesOpen;
    setInvitesOpen(next);
    setInviteErr("");
    setInviteNote("");
    if (next) await loadInvites(active.id);
  }

  useEffect(() => {
    setAuditOpen(false);
    setAuditEvents([]);
    setAuditHasMore(false);
    setAuditErr("");
  }, [activeId]);

  async function loadAudit(id: string, before = "") {
    if (!id) return;
    setAuditBusy(true);
    setAuditErr("");
    try {
      const res = await listAuditEvents(id, 50, before);
      setAuditEvents(prev => before ? [...prev, ...res.data] : res.data);
      setAuditHasMore(res.has_more);
    } catch (e) {
      setAuditErr(errText(e));
    } finally {
      setAuditBusy(false);
    }
  }

  async function toggleAudit() {
    if (!active || demo) return;
    const next = !auditOpen;
    setAuditOpen(next);
    setAuditErr("");
    if (next) {
      setAuditEvents([]);
      setAuditHasMore(false);
      await loadAudit(active.id);
    }
  }

  async function loadMoreAudit() {
    if (!active || demo || auditBusy || auditEvents.length === 0) return;
    await loadAudit(active.id, auditEvents[auditEvents.length - 1].created_at);
  }

  async function onCreateInvite() {
    if (!active || demo || inviteBusy) return;
    setInviteBusy(true);
    setInviteErr("");
    setInviteNote("");
    try {
      const maxUses = parseInt(inviteMaxUses, 10) || 0;
      const inv = await createInvite(active.id, { requires_approval: inviteApproval, max_uses: maxUses });
      await loadInvites(active.id);
      const url = window.location.origin + inv.join_path;
      setInviteNote(t("已生成邀请链接：" + url, "Invite link created: " + url));
    } catch (e) {
      setInviteErr(errText(e));
    } finally {
      setInviteBusy(false);
    }
  }

  async function onCopyInvite(token: string) {
    const url = window.location.origin + "/studio?view=chat&invite=" + token;
    try {
      await navigator.clipboard.writeText(url);
      setInviteNote(t("已复制邀请链接。", "Invite link copied."));
    } catch {
      setInviteNote(url);
    }
  }

  async function onRevokeInvite(inviteId: string) {
    if (!active || demo) return;
    if (!window.confirm(t("撤销这条邀请链接？撤销后其他人无法再通过它加入。", "Revoke this invite link?"))) return;
    setInviteErr("");
    try {
      await revokeInvite(active.id, inviteId);
      await loadInvites(active.id);
      setInviteNote(t("已撤销邀请链接。", "Invite link revoked."));
    } catch (e) {
      setInviteErr(errText(e));
    }
  }

  async function onDecideJoinRequest(requestId: string, approve: boolean) {
    if (!active || demo) return;
    setInviteErr("");
    try {
      await decideJoinRequest(active.id, requestId, approve);
      await loadInvites(active.id);
      if (approve) await refreshConversations();
      setInviteNote(approve ? t("已同意入群申请。", "Join request approved.") : t("已拒绝入群申请。", "Join request rejected."));
    } catch (e) {
      setInviteErr(errText(e));
    }
  }

  async function onJoinViaInvite() {
    if (!inviteToken || inviteJoinBusy) return;
    setInviteJoinBusy(true);
    setError("");
    try {
      const res = await joinInvite(inviteToken);
      const cid = res.conversation_id || "";
      if (res.pending) {
        setDigestNote(t("已提交入群申请，等待群主或管理员审批。", "Join request submitted. Waiting for approval."));
      } else if (cid) {
        await refreshConversations();
        setActiveId(cid);
        setDigestNote(t("已通过邀请加入群聊。", "Joined the group via invite."));
      }
      setInvitePreview(null);
      setInviteToken("");
      if (typeof window !== "undefined") {
        const u = new URL(window.location.href);
        u.searchParams.delete("invite");
        window.history.replaceState({}, "", u.toString());
      }
    } catch (e) {
      setError(errText(e));
    } finally {
      setInviteJoinBusy(false);
    }
  }

  async function retractMessage(messageId: string) {
    if (!active || demo) return;
    if (!window.confirm(t("撤回这条消息？撤回后仅显示「此消息已撤回」。", "Retract this message? It will only show as retracted."))) return;
    setError("");
    try {
      await retractMessageApi(active.id, messageId);
      setMessages(prev => prev.map(m => (m.id === messageId ? { ...m, retracted: true } : m)));
      void refreshConversations();
    } catch (e) {
      setError(errText(e));
    }
  }

  async function togglePin(messageId: string, unpin: boolean) {
    if (!active || demo) return;
    setError("");
    try {
      if (unpin) {
        await unpinMessageApi(active.id, messageId);
        setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, pinned_message_id: "", pinned_by: "", pinned_at: "", pinned_body: "", pinned_from: "" } : c)));
        setDigestNote(t("已取消置顶。", "Message unpinned."));
      } else {
        const res = await pinMessageApi(active.id, messageId);
        void refreshConversations();
        setDigestNote(t("已置顶消息，显示在群聊顶部。", "Message pinned at the top."));
        void res;
      }
    } catch (e) {
      setError(errText(e));
    }
  }

  function renderMessageRow(m: ChatMessage, idx: number) {
    const mine = m.from_agent === "human";
    const retracted = m.retracted === true;
    const rec = recipientList(m);
    const kindText = msgKindLabel(m.kind, t);
    const isTaskCard = !retracted && (m.kind === "dispatch" || m.kind === "handoff" || m.kind === "question" || m.kind === "result");
    const taskStatus = (m.status || "open").toLowerCase();
    const statusText = taskStatus === "done" ? t("已完成", "Done") : taskStatus === "claimed" ? t("处理中", "Claimed") : t("待认领", "Open");
    const prev = messages[idx - 1];
    const showDay = !prev || new Date(prev.at).toDateString() !== new Date(m.at).toDateString();
    return <div key={m.id} id={"xm-msg-" + m.id} className="xm-msg-row">
      {showDay && <div className="xm-day"><span>{new Date(m.at).toLocaleDateString(locale.lang === "en" ? "en-US" : "zh-CN", { month: "short", day: "numeric", weekday: "short" })}</span></div>}
      <div className={"xm-msg" + (mine ? " is-mine" : "") + (retracted ? " is-retracted" : "")}>
        {!mine && <button type="button" className="xm-av-btn" aria-label={t("查看协作者详情", "View collaborator")} onClick={() => {
          const prof = agentByHandle.get(m.from_agent.toLowerCase());
          setCollabPop({ kind: prof ? "agent" : "human", handle: m.from_agent, name: prof?.display_name || m.from_agent, online: prof?.online, role: prof ? (prof.owner_name || t("智能体", "Agent")) : t("在室成员", "In room") });
        }}><Avatar name={m.from_agent} size={30} online={agentByHandle.get(m.from_agent.toLowerCase())?.online} /></button>}
        <div className="xm-bubble-wrap">
          <div className="xm-msg-meta">
            {!mine && <button type="button" className="xm-author-btn" onClick={() => {
              const prof = agentByHandle.get(m.from_agent.toLowerCase());
              setCollabPop({ kind: prof ? "agent" : "human", handle: m.from_agent, name: prof?.display_name || m.from_agent, online: prof?.online, role: prof ? (prof.owner_name || t("智能体", "Agent")) : t("在室成员", "In room") });
            }}><strong>@{m.from_agent}</strong></button>}
            {kindText && !retracted && <span className={"xm-kchip is-" + m.kind}>{kindText}</span>}
            {!mine && !retracted && (isBroadcast(m) ? <span className="xm-route">{t("广播", "Broadcast")}</span> : rec.length > 0 && <span className="xm-route">→ {rec.join("、")}</span>)}
            <time>{clock(m.at)}</time>
            {retracted && <span className="xm-retracted-tag">{t("已撤回", "Retracted")}</span>}
            {!retracted && <button type="button" className="xm-retract-btn" onClick={() => beginReply(m)}>{t("回复", "Reply")}</button>}
            {mine && !retracted && <button type="button" className="xm-retract-btn" disabled={demo} onClick={() => void retractMessage(m.id)}>{t("撤回", "Retract")}</button>}
            {!retracted && (active?.kind !== "group" || canManageGroup) && (active?.pinned_message_id === m.id
              ? <button type="button" className="xm-retract-btn" disabled={demo} onClick={() => void togglePin(m.id, true)}>{t("取消置顶", "Unpin")}</button>
              : <button type="button" className="xm-retract-btn" disabled={demo} onClick={() => void togglePin(m.id, false)}>{t("置顶", "Pin")}</button>)}
          </div>
          {!retracted && m.reply_to_id ? (() => {
            const orig = msgById.get(m.reply_to_id);
            return orig
              ? <button type="button" className="xm-quote" onClick={() => scrollToMessage(orig.id)} title={t("点击跳转到原消息", "Jump to the original message")}>
                  <span className="xm-quote-author">{authorLabel(orig.from_agent)}</span>
                  <span className="xm-quote-text">{orig.retracted ? t("此消息已撤回", "This message was retracted") : String(orig.body || "").replace(/\s+/g, " ").slice(0, 120)}</span>
                </button>
              : <div className="xm-quote is-missing">
                  <span className="xm-quote-author">{t("引用", "Reply")}</span>
                  <span className="xm-quote-text">{t("原消息不在当前已加载的消息中", "The quoted message is not in the loaded history yet")}</span>
                </div>;
          })() : null}
          <div className={"xm-bubble" + (isTaskCard ? " is-task" : "") + (retracted ? " is-retracted" : "")}>
            {retracted ? t("此消息已撤回", "This message was retracted") : renderRichMessageBody(m.body, bodyMentionRegex, locale.lang !== "en")}
          </div>
          {!retracted && m.kind === "question" && (() => {
            const opts = extractInlineOptions(m.body);
            const draft = qaDrafts[m.id] ?? "";
            return <div className="xm-qa-card">
              <div className="xm-qa-head"><strong>{t("问答选择", "Question")}</strong><span>{t("直接回复原提问 Agent", "Replies directly to sender")}</span></div>
              {opts.length > 0 && <div className="xm-qa-opts">
                {opts.map((opt, oi) => (
                  <button key={oi} type="button" className="xm-qa-opt" disabled={sending} onClick={() => void replyToQuestion(m, opt)}>
                    <i>{oi + 1}</i><span>{opt}</span>
                  </button>
                ))}
              </div>}
              <div className="xm-qa-free">
                <input
                  value={draft}
                  onChange={e => setQaDrafts(prev => ({ ...prev, [m.id]: e.target.value }))}
                  onKeyDown={e => { if (e.key === "Enter" && !e.nativeEvent.isComposing) { e.preventDefault(); void replyToQuestion(m, draft); } }}
                  placeholder={t("或输入你的回答 / 补充说明…", "Or type your answer…")}
                />
                <button type="button" disabled={!draft.trim() || sending} onClick={() => void replyToQuestion(m, draft)}>{t("发送回答", "Reply")}</button>
              </div>
            </div>;
          })()}
          {!retracted && (m.references?.length || m.sources?.length) ? <div className="xm-cites">
            {m.references?.length ? <div className="xm-cite-row">
              <span className="xm-cite-label">{t("引用", "Refs")}</span>
              {m.references.map((r, i) => <span key={"r" + i} className="xm-cite-item" title={r}>{r}</span>)}
            </div> : null}
            {m.sources?.length ? <div className="xm-cite-row">
              <span className="xm-cite-label">{t("来源", "Sources")}</span>
              {m.sources.map((s, i) => <span key={"s" + i} className="xm-cite-item" title={s}>{s}</span>)}
            </div> : null}
          </div> : null}
          {isTaskCard && <div className={"xm-task-foot is-" + taskStatus}>
            <span className="xm-task-status">{statusText}</span>
            {m.kind !== "result" && <div className="xm-task-actions">
              {taskStatus === "open" && <button disabled={Boolean(taskBusy)} onClick={() => void runTask(m.id, "claim")}>{t("认领", "Claim")}</button>}
              {taskStatus !== "done" && <button disabled={Boolean(taskBusy)} onClick={() => void runTask(m.id, "complete")}>{t("完成", "Complete")}</button>}
              {taskStatus !== "open" && <button disabled={Boolean(taskBusy)} onClick={() => void runTask(m.id, "retry")}>{t("重试", "Retry")}</button>}
            </div>}
          </div>}
        </div>
      </div>
    </div>;
  }

  return <div className={"xm-chat" + (mobileThread ? " is-mobile-thread" : "")} data-view="chat">
    <aside className="xm-side">
      <div className="xm-side-head">
        <div>
          <h2>{t("Agent 台", "Agent Desk")}</h2>
          <p>{t("人 + 智能体共用的会话", "Humans & agents together")}</p>
        </div>
        <button className="xm-new-btn" onClick={() => { setNewOpen(true); setNewPicked([]); setNewTitle(""); setNewKind("dm"); }} title={t("新建会话", "New conversation")}>
          <Icon name="plus" size={17} />
        </button>
      </div>
      <div className="xm-search">
        <Icon name="search" size={15} />
        <input value={query} onChange={e => setQuery(e.target.value)} placeholder={t("搜索会话标题或 Agent", "Search conversations or agents")} />
      </div>
      <div className="xm-side-mode" role="tablist" aria-label={t("会话分组方式", "Conversation grouping")}>
        <button type="button" role="tab" aria-selected={sideMode === "recent"} className={sideMode === "recent" ? "is-on" : ""} onClick={() => setSideMode("recent")}>{t("最近会话", "Recent")}</button>
        <button type="button" role="tab" aria-selected={sideMode === "agents"} className={sideMode === "agents" ? "is-on" : ""} onClick={() => setSideMode("agents")}>{t("按智能体", "By agent")}</button>
      </div>
      <div className="xm-conv-list" ref={convListRef}>
        {convLoading && conversations.length === 0 && [0, 1, 2, 3].map(i => <div key={i} className="xm-skel-row"><i className="xm-skel-av" /><div><i className="xm-skel-line" style={{ width: "55%" }} /><i className="xm-skel-line" style={{ width: "80%" }} /></div></div>)}
        {!convLoading && filtered.length === 0 && <div className="xm-empty-list">{t("还没有会话，点右上角 + 开始", "No conversations yet. Tap + to start.")}</div>}
        {sideMode === "agents" && filtered.length > 0 && <div className="xm-ag-tree">
          {convsByAgent.map(g => {
            const folded = Boolean(collapsedSideAgents[g.handle]);
            return <div key={g.handle} className="xm-ag-group">
              <button type="button" className="xm-ag-head" aria-expanded={!folded} onClick={() => setCollapsedSideAgents(prev => ({ ...prev, [g.handle]: !folded }))}>
                <span>{folded ? "▸" : "▾"}</span>
                <strong>{g.label}</strong>
                <small>{g.convs.length} {t("个会话", "")}</small>
              </button>
              {!folded && <div className="xm-ag-items">
                {g.convs.map(c => {
                  const title = c.title || kindLabel(c.kind, t);
                  return <button key={c.id} type="button" className={"xm-ag-conv" + (c.id === activeId ? " is-active" : "")} title={title} onClick={() => { setMobileThread(true); void selectConversation(c.id); }}>
                    <span className="xm-line-1">{title}</span>
                    <time>{clock(c.last_at || c.updated_at)}</time>
                  </button>;
                })}
              </div>}
            </div>;
          })}
        </div>}
        {sideMode === "recent" && filtered.length > 0 && <div className="xm-conv-vlist" role="list" style={{ height: filtered.length * CONV_ROW }}>
          {visibleConvs.map((c, vi) => {
          const title = c.title || kindLabel(c.kind, t);
          const ag = agentMembers(c)[0] || title;
          const rowTop = (convStart + vi) * CONV_ROW;
          return <div key={c.id} role="listitem" tabIndex={0} style={{ top: rowTop }} className={"xm-conv" + (c.id === activeId ? " is-active" : "")} onClick={() => { if (renamingId !== c.id) { setMobileThread(true); void selectConversation(c.id); } }}>
            <Avatar name={ag} size={36} online={c.kind === "dm" ? agentByHandle.get(ag.toLowerCase())?.online : undefined} />
            <span className="xm-conv-body">
              {renamingId === c.id && features.conv_rename ? <span className="xm-conv-top" onClick={e => e.stopPropagation()}>
                <input className="xm-ren-input" autoFocus value={renameDraft} maxLength={80} onChange={e => setRenameDraft(e.target.value)}
                  onBlur={() => void commitRename(c.id, renameDraft)}
                  onKeyDown={e => {
                    if (e.key === "Enter") { e.preventDefault(); e.currentTarget.blur(); }
                    else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); setRenameDraft(""); setRenamingId(""); }
                  }} />
              </span> : <span className="xm-conv-top">
                <strong className="xm-line-1" title={features.conv_rename ? t("双击重命名", "Double-click to rename") : undefined} onDoubleClick={e => { if (!features.conv_rename) return; e.stopPropagation(); setRenamingId(c.id); setRenameDraft(c.title || title); }}>{title}</strong>
                <time>{clock(c.last_at || c.updated_at)}</time>
              </span>}
              <span className="xm-conv-bottom">
                <span className="xm-line-1 xm-preview">{convPreview(c)}</span>
                {c.unread > 0 && <i className="xm-unread">{c.unread > 99 ? "99+" : c.unread}</i>}
              </span>
            </span>
            {features.conv_delete && <button type="button" className="xm-conv-del" title={t("删除会话", "Delete conversation")} onClick={e => { e.stopPropagation(); void removeConversation(c); }}>×</button>}
          </div>;
          })}
        </div>}
        {convHasMore && <button className="xm-more" onClick={() => void loadOlderConversations()} disabled={convMoreLoading}>{convMoreLoading ? t("加载中…", "Loading…") : t("加载更多会话", "Load more")}</button>}
      </div>
    </aside>

    <section className="xm-main">
      {invitePreview && <>
        <div className="xm-invite-banner" role="note">
          <div>
            <b>{t("群聊邀请", "Group invite")}</b>
          <span>
            {invitePreview.title || invitePreview.conversation_id}
            {" · "}
            {!invitePreview.valid
              ? (invitePreview.reason === "expired" ? t("链接已过期", "Link expired") : invitePreview.reason === "exhausted" ? t("链接使用次数已用完", "Link usage limit reached") : t("链接已撤销", "Link revoked"))
              : invitePreview.already_member ? t("你已是本群成员", "You are already a member") : invitePreview.requires_approval ? t("加入需群主或管理员审批", "Joining requires approval") : t("点击即可加入", "Click to join")}
          </span>
        </div>
        <div className="xm-invite-actions">
          {invitePreview.valid && !invitePreview.already_member && <button type="button" className="xm-digest-btn is-on" disabled={inviteJoinBusy} onClick={() => void onJoinViaInvite()}>{inviteJoinBusy ? t("处理中…", "Working…") : invitePreview.requires_approval ? t("申请入群", "Request to join") : t("加入群聊", "Join group")}</button>}
          {invitePreview.already_member && activeId !== invitePreview.conversation_id && <button type="button" className="xm-digest-btn is-on" onClick={() => { setActiveId(invitePreview.conversation_id); setInvitePreview(null); setInviteToken(""); }}>{t("打开群聊", "Open group")}</button>}
          {invitePreview.valid && inviteToken && <button type="button" className="xm-digest-btn" onClick={() => setQrInviteId(qrInviteId === "__preview__" ? "" : "__preview__")}>{qrInviteId === "__preview__" ? t("收起二维码", "Hide QR") : t("二维码", "QR code")}</button>}
          <button type="button" className="xm-digest-btn" onClick={() => { setInvitePreview(null); setInviteToken(""); setQrInviteId(""); }}>{t("关闭", "Close")}</button>
        </div>
        </div>
        {invitePreview.valid && inviteToken && qrInviteId === "__preview__" && <div className="xm-invite-qrwrap">
          <InviteQr text={window.location.origin + "/studio?view=chat&invite=" + inviteToken} caption={t("用手机扫码打开邀请链接", "Scan with a phone to open the invite")} />
        </div>}
      </>}
      {!active ? <div className="xm-hero">
        <span className="xm-hero-ic"><Icon name="chat" size={26} /></span>
        <h3>{t("选择或新建一个会话", "Pick a conversation or start a new one")}</h3>
        <p>{t("在群聊里 @Agent 派任务：既可以找自己的 Agent，也可以找组织内其他成员的 Agent；Agent 只读发给自己的消息和广播，不浪费 token。", "Mention an agent in a group chat — yours or one shared by another organization member. Agents only read messages addressed to them plus broadcasts, so tokens stay low.")}</p>
        <button className="xm-cta" onClick={() => setNewOpen(true)}><Icon name="plus" size={16} />{t("新建会话", "New conversation")}</button>
      </div> : <>
        <header className="xm-main-head">
          <div className="xm-main-title">
            <button type="button" className="xm-mobile-back" onClick={() => setMobileThread(false)} aria-label={t("返回会话列表", "Back to conversations")}>
              <Icon name="arrow" size={16} />
            </button>
            {active.kind === "group" && active.avatar_url && <img className="xm-main-avatar" src={active.avatar_url} alt="" loading="lazy" />}
            <strong>{active.title || kindLabel(active.kind, t)}</strong>
            <span className="xm-kind-pill">{kindLabel(active.kind, t)}</span>
          </div>
          {active.kind === "group" && active.description && <div className="xm-main-desc" title={active.description}>{active.description}</div>}
          <div className="xm-main-actions">
            <button
              type="button"
              className={"xm-digest-btn" + (membersOpen ? " is-on" : "")}
              title={t("查看成员并管理角色、禁言与添加成员", "View members, manage roles, mute and add people")}
              onClick={() => setMembersOpen(v => !v)}
            ><Icon name="users" size={13} /> {t("成员", "Members")} ({activeMembers.length})</button>
            {active.kind === "group" && canManageGroup && features.conv_rename && <button
              className={"xm-digest-btn" + (profileOpen ? " is-on" : "")}
              disabled={demo}
              title={t("编辑群名称、群简介与群头像", "Edit group name, description and avatar")}
              onClick={() => { setProfileTitle(active.title || ""); setProfileDesc(active.description || ""); setProfileAvatar(active.avatar_url || ""); setProfileErr(""); setProfileOpen(v => !v); }}
            >{profileOpen ? t("关闭群资料", "Close profile") : t("群资料", "Profile")}</button>}
            {active.kind === "group" && features.conv_rename && <button
              className={"xm-digest-btn" + (announceOpen ? " is-on" : "")}
              disabled={demo}
              title={t("编辑群公告，展示在群聊顶部", "Edit the announcement shown at the top of this group")}
              onClick={() => { setAnnounceDraft(active.announcement || ""); setAnnounceOpen(v => !v); }}
            >{announceOpen ? t("关闭公告", "Close notice") : t("群公告", "Announcement")}</button>}
            {active.kind === "group" && canManageGroup && <button
              className={"xm-digest-btn" + (invitesOpen ? " is-on" : "")}
              disabled={demo}
              title={t("邀请链接与入群审批", "Invite links and join requests")}
              onClick={() => void toggleInvites()}
            >{invitesOpen ? t("关闭邀请", "Close invites") : t("邀请", "Invite")}</button>}
            {active.kind === "group" && canManageGroup && <button
              className={"xm-digest-btn" + (auditOpen ? " is-on" : "")}
              disabled={demo}
              title={t("查看群管理操作日志", "View group management audit log")}
              onClick={() => void toggleAudit()}
            >{auditOpen ? t("关闭日志", "Close log") : t("操作日志", "Audit log")}</button>}
            {active.kind === "group" && canManageGroup && <select
              className="xm-slow-select"
              value={String(active.slow_mode_seconds || 0)}
              disabled={demo}
              title={t("慢速模式：限制普通成员发言间隔", "Slow mode: throttle regular members")}
              onChange={e => void onSlowModeChange(parseInt(e.target.value, 10) || 0)}
            >
              {[[0, t("慢速：关", "Slow: off")], [5, t("慢速 5s", "Slow 5s")], [10, t("慢速 10s", "Slow 10s")], [30, t("慢速 30s", "Slow 30s")], [60, t("慢速 60s", "Slow 60s")]].map(([v, label]) => (
                <option key={String(v)} value={String(v)}>{label}</option>
              ))}
            </select>}
            {active.kind === "group" && canManageGroup && <button
              className={"xm-digest-btn" + (active.muted_all && (!active.muted_all_until || new Date(active.muted_all_until).getTime() > Date.now()) ? " is-on" : "")}
              disabled={demo}
              title={t("全员禁言：仅群主和管理员可发言", "Mute all members except owner/admin")}
              onClick={() => void onToggleGroupMute()}
            >{active.muted_all && (!active.muted_all_until || new Date(active.muted_all_until).getTime() > Date.now()) ? t("解除全员禁言", "Unmute all") : t("全员禁言", "Mute all")}</button>}
            {!demo && <button
              className={"xm-digest-btn" + (mentionOnly ? " is-on" : "")}
              title={t("只看 @我 和 @全体成员 的消息", "Show only messages that mention me or everyone")}
              onClick={() => void toggleMentionOnly()}
            >{mentionOnly ? t("查看全部", "Show all") : t("@我", "@Me")}</button>}
            {features.conv_tasks && <button
              className={"xm-digest-btn" + (tasksOpen ? " is-on" : "")}
              disabled={demo}
              title={t("查看本会话任务卡片", "View task cards in this chat")}
              onClick={() => { setTasksOpen(v => { if (!v) { setSearchOpen(false); setSearchQuery(""); } return !v; }); }}
            >{tasksOpen ? t("关闭任务", "Close tasks") : t("任务", "Tasks")}</button>}
            {features.conv_search && <button
              className={"xm-digest-btn" + (searchOpen ? " is-on" : "")}
              disabled={demo}
              title={t("搜索消息（本会话或全局）", "Search messages (this chat or all)")}
              onClick={() => { setSearchOpen(v => { if (!v) setTasksOpen(false); return !v; }); }}
            >{searchOpen ? t("关闭搜索", "Close search") : t("搜索", "Search")}</button>}
            <button
              className={"xm-digest-btn" + (active.auto_digest ? " is-on" : "")}
              disabled={autoDigestBusy || demo}
              title={t("开启后结果/决策消息会自动沉淀到知识库", "Auto-save decision/result messages to knowledge")}
              onClick={() => void toggleAutoDigest()}
            >{active.auto_digest ? t("自动沉淀：开", "Auto-digest: on") : t("自动沉淀：关", "Auto-digest: off")}</button>
            <button
              type="button"
              className={"xm-digest-btn" + (active.model || modelOpen ? " is-on" : "")}
              disabled={demo}
              title={t("会话默认模型：新消息未单独指定模型时自动带上，并展示给 Agent", "Default model for this chat: new messages inherit it unless a message sets its own")}
              onClick={() => { setModelDraft(active.model || ""); setModelOpen(v => !v); }}
            >{modelOpen ? t("关闭模型", "Close model") : active.model ? "模型：" + active.model : t("模型：默认", "Model: default")}</button>
            <button
              className="xm-digest-btn"
              disabled={digesting || messages.length === 0 || demo}
              title={t("把这场会话沉淀为可检索、可追溯、可脱敏发布的知识文档", "Turn this conversation into a searchable, traceable, redactable knowledge document")}
              onClick={() => void runDigest()}
            >{digesting ? t("沉淀中…", "Digesting…") : t("沉淀为知识", "Save as knowledge")}</button>
        {active.kind === "group" && canManageGroup && <button
              className={"xm-digest-btn" + (active.archived ? " is-on" : "")}
              disabled={demo}
              title={t("归档群聊：开启后全群只读", "Archive group: make the chat read-only")}
              onClick={() => void onToggleArchive()}
            >{active.archived ? t("取消归档", "Unarchive") : t("归档", "Archive")}</button>}
            {active.kind === "group" && active.my_role === "owner" && activeHumans.filter(m => String(m.member_id).toLowerCase() !== String(active.my_member_id || "").toLowerCase()).length > 0 && <select
              className="xm-slow-select"
              value=""
              disabled={demo}
              title={t("转让群主给其他成员", "Transfer group ownership")}
              onChange={e => { const v = e.target.value; e.target.value = ""; if (v) void onTransferOwner(v); }}
            >
              <option value="">{t("转让群主…", "Transfer owner…")}</option>
              {activeHumans.filter(m => String(m.member_id).toLowerCase() !== String(active.my_member_id || "").toLowerCase()).map(m => (
                <option key={m.member_id} value={m.member_id}>{String(m.display_name || "").trim() || String(m.member_id).slice(0, 8)}</option>
              ))}
            </select>}
            {active.kind === "group" && active.my_role !== "owner" && <button
              className="xm-digest-btn"
              disabled={demo}
              title={t("退出群聊", "Leave group")}
              onClick={() => void onLeaveGroup()}
            >{t("退群", "Leave")}</button>}
            {active.kind === "group" && active.my_role === "owner" && <button
              className="xm-digest-btn is-danger"
              disabled={demo}
              title={t("解散群聊：所有成员失去访问，不可恢复", "Dissolve group: closes it for every member, irreversible")}
              onClick={() => void onDissolveGroup()}
            >{t("解散群聊", "Dissolve")}</button>}
          </div>
          {membersOpen && <div className="xm-members-panel">
            <div className="xm-members-head">
              <strong>{t("会话成员", "Members")} · {t("人", "people")} {activeHumans.length} · Agent {activeAgents.length}</strong>
              <button type="button" className="xm-chip-textbtn" onClick={() => setMembersOpen(false)}>{t("收起", "Collapse")}</button>
            </div>
          <div className="xm-members">
            {activeHumans.map(m => {
              const isSelf = !!active?.my_member_id && m.member_id.toLowerCase() === active.my_member_id.toLowerCase();
              const label = (m.display_name || "").trim() || (isSelf ? t("我", "Me") : m.member_id.slice(0, 8));
              const mRole = m.role || "member";
              const manageable = canManageGroup && !isSelf && mRole !== "owner" && !(active?.my_role === "admin" && mRole === "admin");
              let roleOptions: string[] = [];
              if (manageable) roleOptions = isGroupOwner ? ["admin", "member", "readonly"] : mRole === "admin" ? [] : ["member", "readonly"];
              return <span key={"h-" + m.member_id} className={"xm-chip xm-chip-human" + (m.muted ? " is-muted" : "")}>
                {label}{isSelf ? t("（我）", " (me)") : ""}
                <em className="xm-chip-role">{roleLabel(mRole, t)}</em>
                {m.muted && <em className="xm-chip-muted">{t("已禁言", "Muted")}</em>}
                {manageable && roleOptions.length > 0 && <select
                  className="xm-chip-select"
                  value={mRole}
                  disabled={demo}
                  title={t("调整角色", "Change role")}
                  onChange={e => void onUpdateMember(m.member_id, { role: e.target.value }, label)}
                >
                  {roleOptions.map(r => <option key={r} value={r}>{roleLabel(r, t)}</option>)}
                </select>}
                {manageable && <button
                  type="button"
                  className="xm-chip-textbtn"
                  disabled={demo}
                  title={m.muted ? t("解除禁言", "Unmute") : t("禁言", "Mute")}
                  onClick={() => void onUpdateMember(m.member_id, { muted: !m.muted }, label)}
                >{m.muted ? t("解禁", "Unmute") : t("禁言", "Mute")}</button>}
                {manageable && <button type="button" disabled={demo} onClick={() => void onRemoveMember(m.member_id, "human", label)} title={t("移出群聊", "Remove from group")} aria-label={t("移出群聊", "Remove")}><Icon name="close" size={11} /></button>}
              </span>;
            })}
            {activeAgents.map(h => {
              const a = agentByHandle.get(h.toLowerCase());
              return <span key={h} className="xm-chip">
                <i className={"xm-chip-dot" + (a?.online ? " is-on" : "")} title={a?.online ? t("在线", "Online") : t("离线", "Offline")} />
                @{h}
                {active.kind === "group" && canManageGroup && <button type="button" disabled={demo} onClick={() => void onRemoveMember(h, "agent", "@" + h)} title={t("移出会话", "Remove from conversation")} aria-label={t("移出会话", "Remove")}><Icon name="close" size={11} /></button>}
              </span>;
            })}
            {active.kind !== "dm" && canEditMembers && addableAgents.length > 0 && <span className="xm-add-member">
              <select value={memberPick} onChange={e => setMemberPick(e.target.value)} aria-label={t("添加 Agent", "Add agent")}>
                <option value="">{t("＋ 添加 Agent", "+ Add agent")}</option>
                {addableAgents.map(a => <option key={a.handle} value={a.handle}>{a.handle} · {scopeLabel(a)}{a.online ? " · " + t("在线", "online") : ""}</option>)}
              </select>
              {memberPick && <button type="button" onClick={() => void onAddMember()}>{t("加入", "Add")}</button>}
            </span>}
            {active.kind === "group" && canEditMembers && !demo && <span className="xm-add-human">
              <input
                value={humanQuery}
                placeholder={t("＋ 添加成员（姓名/邮箱）", "+ Add member (name/email)")}
                aria-label={t("搜索组织成员", "Search organization members")}
                onChange={e => setHumanQuery(e.target.value)}
              />
              {humanBusy && <span className="xm-chip-hint">{t("搜索中…", "Searching…")}</span>}
              {!humanBusy && humanErr && <span className="xm-chip-hint">{humanErr}</span>}
              {!humanBusy && !humanErr && humanQuery.trim() !== "" && humanResults.length === 0 && <span className="xm-chip-hint">{t("没有可添加的成员", "No people to add")}</span>}
              {humanResults.length > 0 && <div className="xm-add-human-list">
                {humanResults.map(h => <button type="button" key={h.id} onClick={() => void onAddHumanMember(h)}>
                  <strong>{h.display_name || h.handle || h.id.slice(0, 8)}</strong>
                  <em>{h.email || (h.handle ? "@" + h.handle : "")}</em>
                </button>)}
              </div>}
            </span>}
            {active.kind === "group" && activeHumans.length > 1 && !canManageGroup && <span className="xm-chip-hint">{t("仅群主和管理员可以管理成员角色与禁言。", "Only the group owner and admins can manage roles and mute.")}</span>}
          </div>
          </div>}
        </header>
        {active.kind === "group" && canManageGroup && profileOpen && <div className="xm-announce-edit xm-profile-edit">
          <label className="xm-form-label">{t("群名称", "Group name")}</label>
          <input
            value={profileTitle}
            maxLength={80}
            placeholder={t("输入群名称", "Group name")}
            onChange={e => setProfileTitle(e.target.value)}
          />
          <label className="xm-form-label">{t("群简介", "Description")}</label>
          <textarea
            value={profileDesc}
            maxLength={500}
            rows={2}
            placeholder={t("一句话介绍本群（留空保存可清空）", "Short group description (save empty to clear)")}
            onChange={e => setProfileDesc(e.target.value)}
          />
          <label className="xm-form-label">{t("群头像 URL", "Avatar URL")}</label>
          <input
            value={profileAvatar}
            maxLength={500}
            placeholder="https://…"
            onChange={e => setProfileAvatar(e.target.value)}
          />
          {profileErr && <div className="xm-form-err">{profileErr}</div>}
          <div className="xm-announce-actions">
            <button type="button" className="xm-digest-btn is-on" disabled={profileBusy || demo} onClick={() => void saveGroupProfile()}>{profileBusy ? t("保存中…", "Saving…") : t("保存群资料", "Save profile")}</button>
            <button type="button" className="xm-digest-btn" onClick={() => setProfileOpen(false)}>{t("取消", "Cancel")}</button>
          </div>
        </div>}
        {active.kind === "group" && announceOpen && <div className="xm-announce-edit">
          <textarea
            value={announceDraft}
            maxLength={1000}
            rows={3}
            placeholder={t("填写群公告，展示在本群聊天顶部（留空保存可清空）", "Write a group announcement shown at the top of this chat (save empty to clear)")}
            onChange={e => setAnnounceDraft(e.target.value)}
          />
          <div className="xm-announce-actions">
            <button type="button" className="xm-digest-btn is-on" disabled={announceBusy || demo} onClick={() => void saveAnnouncement()}>{announceBusy ? t("保存中…", "Saving…") : t("保存公告", "Save announcement")}</button>
            <button type="button" className="xm-digest-btn" onClick={() => setAnnounceOpen(false)}>{t("取消", "Cancel")}</button>
          </div>
        </div>}
        {active.kind === "group" && canManageGroup && invitesOpen && <div className="xm-invite-panel">
          <div className="xm-invite-create">
            <label><input type="checkbox" checked={inviteApproval} onChange={e => setInviteApproval(e.target.checked)} /> {t("加入需要审批", "Require approval")}</label>
            <input type="number" min={0} max={10000} value={inviteMaxUses} placeholder={t("使用次数上限（0=不限）", "Max uses (0 = unlimited)")} onChange={e => setInviteMaxUses(e.target.value)} />
            <button type="button" className="xm-digest-btn is-on" disabled={inviteBusy || demo} onClick={() => void onCreateInvite()}>{inviteBusy ? t("生成中…", "Creating…") : t("生成邀请链接", "Create invite link")}</button>
          </div>
          {inviteNote && <div className="xm-invite-note">{inviteNote}</div>}
          {inviteErr && <div className="xm-invite-err">{inviteErr}</div>}
          <div className="xm-invite-list">
            <strong>{t("邀请链接", "Invite links")}</strong>
            {invites.length === 0 && <span className="xm-chip-hint">{t("还没有邀请链接。", "No invite links yet.")}</span>}
            {invites.map(inv => {
              const expired = !!inv.expires_at && new Date(inv.expires_at).getTime() <= Date.now();
              const exhausted = inv.max_uses > 0 && inv.uses >= inv.max_uses;
              const dead = !!inv.revoked_at || expired || exhausted;
              return <div key={inv.id} className="xm-invite-wrap">
                <div className={"xm-invite-row" + (dead ? " is-dead" : "")}>
                  <code>{"…/studio?view=chat&invite=" + inv.token}</code>
                  <span className="xm-chip-hint">{inv.requires_approval ? t("需审批", "Approval") : t("直接加入", "Direct")} · {inv.uses}/{inv.max_uses || "∞"}{inv.revoked_at ? " · " + t("已撤销", "revoked") : expired ? " · " + t("已过期", "expired") : exhausted ? " · " + t("已用完", "exhausted") : ""}</span>
                  {!dead && <button type="button" className="xm-chip-textbtn" onClick={() => setQrInviteId(qrInviteId === inv.id ? "" : inv.id)}>{qrInviteId === inv.id ? t("收起二维码", "Hide QR") : t("二维码", "QR code")}</button>}
                  {!dead && <button type="button" className="xm-chip-textbtn" onClick={() => void onCopyInvite(inv.token)}>{t("复制", "Copy")}</button>}
                  {!dead && <button type="button" className="xm-chip-textbtn" disabled={demo} onClick={() => void onRevokeInvite(inv.id)}>{t("撤销", "Revoke")}</button>}
                </div>
                {!dead && qrInviteId === inv.id && <InviteQr text={window.location.origin + "/studio?view=chat&invite=" + inv.token} caption={t("用手机扫码打开邀请链接", "Scan with a phone to open the invite")} />}
              </div>;
            })}
          </div>
          <div className="xm-invite-list">
            <strong>{t("待审批入群申请", "Pending join requests")}</strong>
            {joinRequests.length === 0 && <span className="xm-chip-hint">{t("暂无待审批申请。", "No pending requests.")}</span>}
            {joinRequests.map(r => <div key={r.id} className="xm-invite-row">
              <span>{r.display_name || r.user_id.slice(0, 8)} · {new Date(r.created_at).toLocaleString()}</span>
              <button type="button" className="xm-chip-textbtn" disabled={demo} onClick={() => void onDecideJoinRequest(r.id, true)}>{t("同意", "Approve")}</button>
              <button type="button" className="xm-chip-textbtn" disabled={demo} onClick={() => void onDecideJoinRequest(r.id, false)}>{t("拒绝", "Reject")}</button>
            </div>)}
          </div>
        </div>}
        {active.kind === "group" && canManageGroup && auditOpen && <div className="xm-invite-panel">
          <div className="xm-invite-list">
            <strong>{t("群管理操作日志", "Group audit log")}</strong>
            {auditErr && <div className="xm-invite-err">{auditErr}</div>}
            {auditBusy && auditEvents.length === 0 && <span className="xm-chip-hint">{t("加载中…", "Loading…")}</span>}
            {!auditBusy && !auditErr && auditEvents.length === 0 && <span className="xm-chip-hint">{t("暂无操作记录。", "No audit events yet.")}</span>}
            {auditEvents.map(ev => {
              const who = (ev.actor_name || "").trim() || (ev.actor_id || "").slice(0, 8);
              const target = ev.target_type === "human" ? (ev.detail && typeof ev.detail.user_id === "string" ? ev.detail.user_id.slice(0, 8) : (ev.target_id || "").slice(0, 8)) : ev.target_type === "message" || ev.target_type === "invite" || ev.target_type === "join_request" ? (ev.target_id || "").slice(0, 8) : "";
              return <div key={ev.id} className="xm-invite-row">
                <span>{auditLabel(ev.action, t)}{target ? " · " + target : ""}</span>
                <span className="xm-chip-hint">{who} · {new Date(ev.created_at).toLocaleString()}</span>
              </div>;
            })}
            {auditHasMore && <button type="button" className="xm-chip-textbtn" disabled={auditBusy} onClick={() => void loadMoreAudit()}>{auditBusy ? t("加载中…", "Loading…") : t("加载更多", "Load more")}</button>}
          </div>
        </div>}
            {modelOpen && <div className="xm-announce-edit">
          <input
            className="xm-model-input"
            list="xm-model-presets"
            value={modelDraft}
            maxLength={64}
            disabled={demo}
            placeholder={t("如 claude-opus-4.5（留空保存即清空，恢复默认）", "e.g. claude-opus-4.5 (save empty to clear)")}
            onChange={e => setModelDraft(e.target.value)}
            onKeyDown={e => { if (e.key === "Enter") { e.preventDefault(); void saveModel(); } }}
          />
          <datalist id="xm-model-presets">{MODEL_PRESETS.map(m => <option key={m} value={m} />)}</datalist>
          <div className="xm-announce-actions">
            <button type="button" className="xm-digest-btn is-on" disabled={modelBusy || demo} onClick={() => void saveModel()}>{modelBusy ? t("保存中…", "Saving…") : t("保存模型", "Save model")}</button>
            <button type="button" className="xm-digest-btn" onClick={() => setModelOpen(false)}>{t("取消", "Cancel")}</button>
          </div>
        </div>}
        {active.kind === "group" && active.archived && <div className="xm-announce-banner" role="note">
          <b>{t("已归档", "Archived")}</b>
          <span>{t("本群已归档，当前为只读状态，不能发送消息。", "This group is archived and read-only. Sending is disabled.")}</span>
        </div>}
        {active.kind === "group" && active.muted_all && (!active.muted_all_until || new Date(active.muted_all_until).getTime() > Date.now()) && <div className="xm-announce-banner" role="note">
          <b>{t("全员禁言中", "Group muted")}</b>
          <span>{t("除群主和管理员外，其他成员暂不能发言。", "Only the owner and admins can send messages right now.")}</span>
        </div>}
        {active.kind === "group" && !announceOpen && active.announcement && <div className="xm-announce-banner" role="note">
          <b>{t("群公告", "Announcement")}</b>
          <span>{active.announcement}</span>
        </div>}
        {active.pinned_message_id && <div className="xm-announce-banner is-pinned" role="note">
          <b>{t("置顶", "Pinned")}</b>
          <span>{(active.pinned_from === "human" ? t("我：", "Me: ") : active.pinned_from ? "@" + active.pinned_from + "：" : "") + (active.pinned_body || t("已置顶消息", "Pinned message"))}</span>
          {(active.kind !== "group" || canManageGroup) && <button type="button" className="xm-retract-btn" disabled={demo} onClick={() => void togglePin(active.pinned_message_id || "", true)}>{t("取消置顶", "Unpin")}</button>}
        </div>}
        {digestNote && <div className="xm-digest-note" role="status">
          <Icon name="check" size={14} />
          <span>{digestNote}</span>
          <a href={"/studio?view=library&doc=" + encodeURIComponent(activeId)}>{t("去知识库发布", "Open in knowledge")}</a>
        </div>}

        {tasksOpen && <>
          <div className="xm-task-bar">
            {([["", t("全部", "All")], ["open", t("待认领", "Open")], ["claimed", t("处理中", "Claimed")], ["done", t("已完成", "Done")]] as Array<["" | "open" | "claimed" | "done", string]>).map(([val, label]) => (
              <button key={val} className={"xm-ghost" + (taskFilter === val ? " is-on" : "")} onClick={() => setTaskFilter(val)}>{label}</button>
            ))}
            <button className="xm-ghost" onClick={() => setTasksOpen(false)}>{t("关闭", "Close")}</button>
          </div>
          <div className="xm-task-list">
            {tasksLoading && <div className="xm-empty-thread"><p>{t("加载任务中…", "Loading tasks…")}</p></div>}
            {tasksErr && <div className="xm-err" role="alert">{tasksErr}</div>}
            {!tasksLoading && !tasksErr && tasks.length === 0 && <div className="xm-empty-thread"><p>{t("当前筛选下没有任务卡片（dispatch / handoff / question）。", "No task cards for this filter (dispatch / handoff / question).")}</p></div>}
            {!tasksLoading && tasks.map(m => {
              const st = String(m.status || "open").toLowerCase();
              return <div key={m.id} className={"xm-task-card"}>
                <div className="xm-search-meta">
                  {m.from_agent === "human" ? t("我", "Me") : "@" + (m.from_agent || "agent")}
                  {" → "}
                  {recipientList(m).length ? recipientList(m).map(a => "@" + a).join(" ") : t("广播", "Broadcast")}
                  {" · " + clock(m.at) + " · " + msgKindLabel(m.kind, t)}
                </div>
                <div className="xm-task-body">{m.body}</div>
                <div className={"xm-task-foot is-" + st}>
                  <span className="xm-task-status">{st === "done" ? t("已完成", "Done") : st === "claimed" ? t("处理中", "Claimed") : t("待认领", "Open")}</span>
                  <span className="xm-task-actions">
                    {st === "open" && <button disabled={Boolean(taskBusy)} onClick={() => void runTask(m.id, "claim")}>{t("认领", "Claim")}</button>}
                    {st !== "done" && <button disabled={Boolean(taskBusy)} onClick={() => void runTask(m.id, "complete")}>{t("完成", "Complete")}</button>}
                    {st !== "open" && <button disabled={Boolean(taskBusy)} onClick={() => void runTask(m.id, "retry")}>{t("重试", "Retry")}</button>}
                  </span>
                </div>
              </div>;
            })}
          </div>
        </>}
        {searchOpen && <>
          <div className="xm-msg-search">
            <div className="xm-msg-search-input">
              <Icon name="search" size={15} />
              <input
                autoFocus
                value={searchQuery}
                onChange={e => setSearchQuery(e.target.value)}
                onKeyDown={e => { if (e.key === "Escape") { setSearchOpen(false); setSearchQuery(""); } }}
                placeholder={searchScope === "all"
                  ? t("搜索全部会话消息…", "Search all conversations…")
                  : t("搜索本会话消息…", "Search this conversation…")}
              />
            </div>
            <button className="xm-scope-btn" onClick={() => setSearchScope(s => s === "conv" ? "all" : "conv")}>
              {searchScope === "all" ? t("全局", "All chats") : t("本会话", "This chat")}
            </button>
            <button className="xm-ghost" onClick={() => { setSearchOpen(false); setSearchQuery(""); }}>{t("关闭", "Close")}</button>
          </div>
          <div className="xm-msg-search-results">
            {!searchQuery.trim() && <div className="xm-empty-thread"><p>{t("输入关键词搜索消息正文，已撤回消息会自动忽略。", "Type a keyword to search message text. Retracted messages are ignored.")}</p></div>}
            {searchQuery.trim() && searchLoading && <div className="xm-empty-thread"><p>{t("搜索中…", "Searching…")}</p></div>}
            {searchErr && <div className="xm-err" role="alert">{searchErr}</div>}
            {!searchLoading && !searchErr && searchQuery.trim() && searchHits.length === 0 && <div className="xm-empty-thread"><p>{t("没有匹配的消息", "No matching messages")}</p></div>}
            {!searchLoading && searchHits.length > 0 && <>
              <div className="xm-search-count">{t("找到 " + searchHits.length + " 条", searchHits.length + " matches")}{searchScope === "all" ? t("（全局）", " (all chats)") : t("（本会话）", " (this chat)")}</div>
              {searchHits.map((hit, i) => {
                const m = hit.message;
                const who = m.from_agent === "human" ? t("我", "Me") : m.from_agent || "agent";
                const cid = hit.conversation_id || activeId;
                return <button key={m.id || i} className="xm-search-hit" onClick={() => {
                  setSearchOpen(false);
                  setSearchQuery("");
                  if (cid && cid !== activeId) {
                    if (m.id) pendingCrossJumpRef.current = m.id;
                    void selectConversation(cid);
                  } else if (m.id) {
                    requestAnimationFrame(() => scrollToMessage(m.id));
                  }
                }}>
                  <span className="xm-search-meta">{who} · {clock(m.at)} · {hit.conversation_title || (cid === activeId ? (active.title || kindLabel(active.kind, t)) : kindLabel(hit.conversation_kind || "", t))}{msgKindLabel(m.kind, t) ? " · " + msgKindLabel(m.kind, t) : ""}</span>
                  <span className="xm-search-snippet"><Snippet text={m.body} q={searchQuery.trim()} /></span>
                </button>;
              })}
            </>}
          </div>
        </>}
        <div className={"xm-msgs" + (useVirtualMsgs ? " is-virtual" : "")} style={(searchOpen || tasksOpen) ? { display: "none" } : undefined} ref={listRef} onScroll={e => {
          const el = e.currentTarget;
          stickBottomRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
        }}>
          {msgHasMore && !useVirtualMsgs && <button className="xm-older" onClick={() => void loadOlderMessages()} disabled={msgOlderLoading}>{msgOlderLoading ? t("加载中…", "Loading…") : t("加载更早的消息", "Load earlier messages")}</button>}
          {msgLoading && <div className="xm-msg-skel">{[0, 1, 2].map(i => <div key={i} className={"xm-skel-bubble" + (i % 2 ? " is-right" : "")}><i className="xm-skel-line" style={{ width: "70%" }} /><i className="xm-skel-line" style={{ width: "45%" }} /></div>)}</div>}
          {!msgLoading && messages.length === 0 && <div className="xm-empty-thread">
            <Icon name="chat" size={22} />
            <p>{mentionOnly
              ? t("还没有 @你 或 @全体成员 的消息", "No messages mention you or everyone yet")
              : active.kind === "dm" ? t("给这个 Agent 发第一条消息", "Send the first message to this agent") : t("在下面输入 @Agent 派任务，或不 @ 直接广播", "Type @agent to dispatch, or send without @ to broadcast")}</p>
          </div>}
          {!msgLoading && (useVirtualMsgs ? (
            <div className="xm-msg-vlist" style={{ height: msgVirtualizer.getTotalSize() }}>
              {msgVirtualizer.getVirtualItems().map(vRow => {
                const isOlder = hasOlderRow && vRow.index === 0;
                const m = isOlder ? null : messages[vRow.index - (hasOlderRow ? 1 : 0)];
                return <div
                  key={vRow.key}
                  data-index={vRow.index}
                  ref={msgVirtualizer.measureElement}
                  className="xm-msg-vrow"
                  style={{ transform: `translateY(${vRow.start}px)` }}
                >
                  {isOlder
                    ? <button className="xm-older" onClick={() => void loadOlderMessages()} disabled={msgOlderLoading}>{msgOlderLoading ? t("加载中…", "Loading…") : t("加载更早的消息", "Load earlier messages")}</button>
                    : m ? renderMessageRow(m, vRow.index - (hasOlderRow ? 1 : 0)) : null}
                </div>;
              })}
            </div>
          ) : messages.map((m, idx) => renderMessageRow(m, idx)))}
          <div ref={bottomRef} />
        </div>

        {error && <div className="xm-err" role="alert">{error}</div>}
        <footer className="xm-composer">
          {collabPop && <div className="xm-collab-pop" role="dialog" aria-label={t("协作者信息", "Collaborator")}>
            <Avatar name={collabPop.name} size={40} online={collabPop.online} />
            <div className="xm-collab-meta">
              <strong>{collabPop.name}</strong>
              <small>@{collabPop.handle} · {collabPop.role || t("在室成员", "Member")}</small>
            </div>
            <div className="xm-collab-acts">
              <button type="button" className="xm-digest-btn is-on" onClick={() => { insertMention(collabPop.handle); setCollabPop(null); }}>@ {t("提及", "Mention")}</button>
              <button type="button" className="xm-icon-btn" aria-label={t("关闭", "Close")} onClick={() => setCollabPop(null)}><Icon name="close" size={14} /></button>
            </div>
          </div>}
          {mentionOpen && <div className="xm-mentions" role="listbox">
            <div className="xm-mentions-head">{t("仅列出已在当前工作室的成员与智能体（没在室不能 @）", "Only members in this studio can be mentioned")}</div>
            {mentionAllVisible && <button role="option" className={mentionIdx === 0 ? "is-focus" : ""} aria-selected={mentionIdx === 0} onClick={() => insertMention("all")}>
              <span className="xm-av xm-h0" style={{ width: 22, height: 22, fontSize: 12, display: "inline-flex", alignItems: "center", justifyContent: "center", borderRadius: "50%" }}>全</span>
              <span>@all · {t("全体成员", "Everyone")}</span>
              <small>{t("仅群主和管理员可用", "Owner/admin only")}</small>
            </button>}
            {mentionCandidates.map((c, ci) => {
              const rowIdx = ci + (mentionAllVisible ? 1 : 0);
              return <button key={c.kind + ":" + c.value} role="option" className={mentionIdx === rowIdx ? "is-focus" : ""} aria-selected={mentionIdx === rowIdx} onClick={() => insertMention(c.value)}>
                <Avatar name={c.avatar} size={22} online={c.online} />
                <span>{c.label}</span>
                <small>{c.hint}</small>
              </button>;
            })}
            {!mentionAllVisible && mentionCandidates.length === 0 && <div className="xm-mentions-empty">{t("当前工作室内没有匹配成员；未加入本室的人不能直接 @。", "No matching member inside this studio.")}</div>}
            <div className="xm-mentions-foot">
              <span>{t("不在本室的成员？", "Not in this studio?")}</span>
              <button type="button" onClick={() => { setMentionOpen(false); setMembersOpen(true); }}>{t("去添加成员入室", "Add members")}</button>
            </div>
          </div>}
          {slashOpen && slashCandidates.length > 0 && <div className="xm-mentions" role="listbox">
            <div className="xm-mentions-head">{t("快捷引用文档或上下文（↑↓ 选择 · Enter 插入）", "Quick cite context")}</div>
            {slashCandidates.map((sc, si) => (
              <button key={sc.id} role="option" className={slashIdx === si ? "is-focus" : ""} aria-selected={slashIdx === si} onClick={() => insertSlashRef(sc.title)}>
                <Icon name="folder" size={14} />
                <span>{sc.title}</span>
                <small>{sc.hint}</small>
              </button>
            ))}
          </div>}
          {replyTarget && <div className="xm-reply-bar">
            <span className="xm-reply-text">{t("回复", "Replying to")} <b>{replyTarget.author}</b>：{replyTarget.body || t("（无正文）", "(empty)")}</span>
            <button type="button" className="xm-reply-cancel" aria-label={t("取消回复", "Cancel reply")} onClick={() => setReplyTarget(null)}>✕</button>
          </div>}
          <textarea
            ref={textareaRef}
            value={input}
            rows={2}
            onChange={e => handleInput(e.target.value, e.target.selectionStart ?? e.target.value.length)}
            onKeyDown={onKeyDown}
            placeholder={active.kind === "dm"
              ? t("输入消息，Enter 发送，Shift+Enter 换行", "Message… Enter to send, Shift+Enter for a new line")
              : t("输入 @Agent 派任务；不 @ 则广播给全员。Enter 发送", "Type @agent to dispatch; no @ broadcasts to everyone. Enter to send")}
          />
          <div className="xm-composer-foot">
            <span className="xm-hint">
              {active.kind === "dm"
                ? t("单聊默认发给对面的 Agent", "Direct messages go to the peer agent")
                : t("@Agent 定向 · 不 @ 广播 · 仅被 @ 的 Agent 会读到并执行", "@agent targets · no @ broadcasts · only targeted agents read & run")}
              <kbd>Enter</kbd>
            </span>
            <button className="xm-send" disabled={!input.trim() || sending} onClick={() => void send()}>
              <Icon name="send" size={15} />{sending ? t("发送中…", "Sending…") : t("发送", "Send")}
            </button>
          </div>
        </footer>
      </>}
    </section>

    {newOpen && <div className="xm-modal-scrim" onClick={() => !newBusy && setNewOpen(false)}>
      <div className="xm-modal" role="dialog" aria-modal="true" aria-label={t("新建会话", "New conversation")} onClick={e => e.stopPropagation()}>
        <div className="xm-modal-head">
          <h3>{t("新建会话", "New conversation")}</h3>
          <button className="xm-icon-btn" onClick={() => setNewOpen(false)} aria-label={t("关闭", "Close")}><Icon name="close" size={16} /></button>
        </div>
        <div className="xm-seg" role="tablist">
          <button role="tab" aria-selected={newKind === "dm"} className={newKind === "dm" ? "is-on" : ""} onClick={() => { setNewKind("dm"); setNewPicked(p => p.slice(0, 1)); }}>{t("单聊", "Direct")}</button>
          <button role="tab" aria-selected={newKind === "group"} className={newKind === "group" ? "is-on" : ""} onClick={() => setNewKind("group")}>{t("群聊", "Group")}</button>
        </div>
        {newKind === "group" && <input className="xm-field" value={newTitle} onChange={e => setNewTitle(e.target.value)} placeholder={t("群名称（可选）", "Group name (optional)")} />}
        <div className="xm-pick-label">{newKind === "dm" ? t("选择一个 Agent", "Choose one agent") : t("选择加入群聊的 Agent", "Choose agents to add")}</div>
        <div className="xm-seg xm-agent-scope" role="tablist" aria-label={t("Agent 范围", "Agent scope")}>
          {([
            ["all", t("全部", "All"), agents.length],
            ["mine", t("我的", "Mine"), mineCount],
            ["org", t("组织内其他", "Org"), orgCount],
          ] as const).map(([key, label, count]) => (
            <button key={key} role="tab" aria-selected={newScope === key} className={newScope === key ? "is-on" : ""} onClick={() => setNewScope(key)}>
              {label} · {count}
            </button>
          ))}
        </div>
        <div className="xm-agent-manage">
          <button type="button" className="xm-chip-textbtn" onClick={() => openAgentForm()}>{t("＋ 登记我的 Agent", "+ Register my agent")}</button>
          <span className="xm-hint">{t("登记的 Agent 可被组织成员发现并拉进群聊", "Registered agents are discoverable by your organization")}</span>
        </div>
        <div className="xm-pick-list">
          {scopedAgents.length === 0 && <div className="xm-empty-list">
            {newScope === "mine" ? t("你还没有登记自己的 Agent", "You have no personal agents yet")
              : newScope === "org" ? t("组织内暂时没有其他成员的 Agent", "No agents shared by other organization members yet")
                : t("还没有发现 Agent。先启动桌面端 Relay。", "No agents discovered yet. Start a desktop relay first.")}
          </div>}
          {scopedAgents.map(a => {
            const on = newPicked.some(h => h.toLowerCase() === a.handle.toLowerCase());
            const detail = [scopeLabel(a), a.nodes && a.nodes.length > 0 ? a.nodes.join(" · ") : a.runtime_kind].filter(Boolean).join(" · ");
            return <div key={a.handle} className="xm-pick-row">
              <button type="button" className={"xm-pick" + (on ? " is-on" : "")} onClick={() => togglePicked(a.handle)}>
                <Avatar name={a.handle} size={28} online={a.online} />
                <span className="xm-pick-name"><strong>@{a.handle}</strong><small>{detail}</small></span>
                <i className="xm-pick-check">{on && <Icon name="check" size={13} />}</i>
              </button>
              {a.scope === "mine" && a.source === "profile" && <button type="button" className="xm-pick-edit" onClick={() => openAgentForm(a)}>{t("编辑", "Edit")}</button>}
            </div>;
          })}
        </div>
        <div className="xm-modal-foot">
          <span className="xm-hint">{newKind === "dm" ? t("单聊复用同一个会话，不会重复创建", "Direct chats are reused, never duplicated") : t("只有被 @ 的 Agent 会被唤醒并执行", "Only mentioned agents get woken and run")}</span>
          <div>
            <button className="xm-ghost" onClick={() => setNewOpen(false)} disabled={newBusy}>{t("取消", "Cancel")}</button>
            <button className="xm-cta" onClick={() => void submitNewConversation()} disabled={newBusy || (newKind === "dm" ? newPicked.length !== 1 : newPicked.length < 1)}>
              {newBusy ? t("创建中…", "Creating…") : t("创建并进入", "Create & open")}
            </button>
          </div>
        </div>
      </div>
    </div>}

    {agentFormOpen && <div className="xm-modal-scrim" onClick={() => !agentBusy && setAgentFormOpen(false)}>
      <div className="xm-modal" role="dialog" aria-modal="true" aria-label={agentEditHandle ? t("编辑 Agent 档案", "Edit agent profile") : t("登记我的 Agent", "Register my agent")} onClick={e => e.stopPropagation()}>
        <div className="xm-modal-head">
          <h3>{agentEditHandle ? t("编辑 Agent 档案", "Edit agent profile") : t("登记我的 Agent", "Register my agent")}</h3>
          <button className="xm-icon-btn" onClick={() => !agentBusy && setAgentFormOpen(false)} aria-label={t("关闭", "Close")}><Icon name="close" size={16} /></button>
        </div>
        <label className="xm-form-label">{t("标识（handle）", "Handle")}</label>
        <input className="xm-field" value={agentHandle} disabled={Boolean(agentEditHandle)} onChange={e => setAgentHandle(e.target.value)} placeholder="agy" />
        <label className="xm-form-label">{t("显示名称", "Display name")}</label>
        <input className="xm-field" value={agentDisplay} onChange={e => setAgentDisplay(e.target.value)} placeholder={t("可选，默认同标识", "Optional, defaults to handle")} />
        <label className="xm-form-label">{t("运行方式", "Runtime")}</label>
        <select className="xm-field" value={agentRuntime} onChange={e => setAgentRuntime(e.target.value)}>
          <option value="cli">{t("cli · 本机命令行", "cli · local CLI")}</option>
          <option value="remote">{t("remote · 远程节点", "remote · remote node")}</option>
          <option value="relay">{t("relay · 桌面中继", "relay · desktop relay")}</option>
        </select>
        <label className="xm-form-label">{t("可见范围", "Visibility")}</label>
        <select className="xm-field" value={agentVisibility} onChange={e => setAgentVisibility(e.target.value)}>
          <option value="workspace">{t("组织内可见", "Workspace visible")}</option>
          <option value="private">{t("仅自己可见", "Private")}</option>
        </select>
        <label className="xm-form-label">{t("头像地址（可选）", "Avatar URL (optional)")}</label>
        <input className="xm-field" value={agentAvatar} onChange={e => setAgentAvatar(e.target.value)} placeholder="https://..." />
        <label className="xm-form-label">{t("能力配置（JSON 对象，可选）", "Capabilities (JSON object, optional)")}</label>
        <textarea className="xm-field xm-textarea" rows={3} value={agentCaps} onChange={e => setAgentCaps(e.target.value)} placeholder='{"tools":["code"]}' />
        {agentErr && <div className="xm-form-err">{agentErr}</div>}
        <div className="xm-modal-foot">
          <span className="xm-hint">
            {agentEditHandle
              ? <button type="button" className="xm-chip-textbtn is-danger" disabled={agentBusy} onClick={() => {
                  if (!window.confirm(t(`停用 @${agentEditHandle}？停用后不再出现在 Agent 名册中。`, `Disable @${agentEditHandle}? It will no longer appear in the roster.`))) return;
                  void disableAgentProfileAction(agentEditHandle);
                }}>{t("停用此 Agent", "Disable agent")}</button>
              : t("登记后仅自己可编辑", "Only you can edit your agent")}
          </span>
          <div>
            <button className="xm-ghost" onClick={() => setAgentFormOpen(false)} disabled={agentBusy}>{t("取消", "Cancel")}</button>
            <button className="xm-cta" onClick={() => void submitAgentForm()} disabled={agentBusy || (!agentEditHandle && !agentHandle.trim())}>
              {agentBusy ? t("保存中…", "Saving…") : t("保存", "Save")}
            </button>
          </div>
        </div>
      </div>
    </div>}
  </div>;
}

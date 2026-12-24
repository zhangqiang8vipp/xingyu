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
  parseTimeMs,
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

const AGENT_MODELS_BY_BRAND: Record<string, string[]> = {
  claude: ["claude-opus-4-6", "claude-sonnet-4-6", "claude-sonnet-4-5", "claude-haiku-4-5"],
  codex: ["gpt-5.3-codex", "gpt-5.3-codex-high", "gpt-5.2", "gpt-5.2-mini", "o3-pro"],
  agy: ["gemini-3-pro-high", "gemini-3-pro-medium", "gemini-3-flash", "orchestrator-neon", "orchestrator-carbon"],
  gemini: ["gemini-2.5-pro", "gemini-2.5-flash", "gemini-2.5-flash-lite"],
  grok: ["grok-4.1-reasoning", "grok-4.1", "grok-4.1-fast"],
  qwen: ["qwen3-coder-480b", "qwen3-max", "qwen3-32b"],
  kimi: ["kimi-k2-thinking", "kimi-k2-turbo"],
  dsh: ["deepseek-r1-0528", "deepseek-v3.2-exp", "deepseek-chat"],
};

function resolveAgentBrand(handle: string): string {
  const k = handle.toLowerCase();
  if (k.includes("claude")) return "claude";
  if (k.includes("codex") || k.includes("gpt")) return "codex";
  if (k.includes("agy") || k.includes("antigravity")) return "agy";
  if (k.includes("gemini")) return "gemini";
  if (k.includes("grok")) return "grok";
  if (k.includes("qwen")) return "qwen";
  if (k.includes("kimi")) return "kimi";
  if (k.includes("dsh") || k.includes("deepseek")) return "dsh";
  return "codex";
}

function resolveAgentModels(handle: string, agent?: AgentProfile): string[] {
  const capModels = Array.isArray(agent?.capabilities?.models)
    ? (agent!.capabilities!.models as unknown[]).map(x => String(x || "").trim()).filter(Boolean)
    : [];
  const base = AGENT_MODELS_BY_BRAND[resolveAgentBrand(handle)] ?? AGENT_MODELS_BY_BRAND.codex;
  const seen = new Set<string>();
  const out: string[] = [];
  for (const m of [...capModels, ...base]) {
    const k = m.toLowerCase();
    if (k && !seen.has(k)) { seen.add(k); out.push(m); }
  }
  return out;
}

const DEMO_AGENTS: AgentProfile[] = [
  { handle: "agy", display_name: "Antigravity", runtime_kind: "relay", visibility: "workspace", status: "active", scope: "mine", owner_name: "张望", online: true, nodes: ["家里台式机"], capabilities: { models: ["gemini-3-pro-high", "orchestrator-neon", "orchestrator-carbon"] } },
  { handle: "codex", display_name: "Codex", runtime_kind: "relay", visibility: "workspace", status: "active", scope: "org", owner_name: "林晓", online: true, nodes: ["公司电脑"], capabilities: { models: ["gpt-5.3-codex", "gpt-5.3-codex-high", "gpt-5.2-mini"] } },
  { handle: "claude", display_name: "Claude", runtime_kind: "relay", visibility: "workspace", status: "active", scope: "mine", owner_name: "张望", online: true, nodes: ["公司电脑"], capabilities: { models: ["claude-opus-4-6", "claude-sonnet-4-6", "claude-haiku-4-5"] } },
  { handle: "gemini", display_name: "Gemini", runtime_kind: "relay", visibility: "workspace", status: "active", scope: "org", owner_name: "林晓", online: true, nodes: ["MacBook-Pro"], capabilities: { models: ["gemini-2.5-pro", "gemini-2.5-flash"] } },
  { handle: "qwen", display_name: "Qwen", runtime_kind: "relay", visibility: "workspace", status: "active", scope: "org", owner_name: "苏明", online: false, nodes: ["linux-gpu"], capabilities: { models: ["qwen3-coder-480b", "qwen3-max"] } },
];

const DEMO_DIRECTORY_HUMANS: DirectoryHuman[] = [
  { id: "usr-zhao", display_name: "赵婷", handle: "zhaoting", email: "zhaoting@xingyu.space" },
  { id: "usr-zhou", display_name: "周涛", handle: "zhoutao", email: "zhoutao@xingyu.space" },
  { id: "usr-he", display_name: "何敏", handle: "hemin", email: "hemin@xingyu.space" },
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

function sortMessagesChronologically(list: ChatMessage[]): ChatMessage[] {
  const byId = new Map<string, ChatMessage>();
  for (const m of list) byId.set(m.id, m);
  return [...byId.values()].sort((a, b) => {
    const ta = parseTimeMs(a.at);
    const tb = parseTimeMs(b.at);
    if (ta !== tb) return ta - tb;
    return String(a.id || "").localeCompare(String(b.id || ""));
  });
}

function buildBodyMentionRegex(humanNames: string[] = []) {
  const names = [...new Set(humanNames.map(n => n.trim()).filter(Boolean))]
    .sort((a, b) => b.length - a.length)
    .map(escapeMentionPattern);
  const nameAlternatives = names.length ? "|" + names.join("|") : "";
  return new RegExp(
    "(?<![A-Za-z0-9._\\-@])@(?:[A-Za-z0-9][A-Za-z0-9_.-]*|全体成员|所有人|all" + nameAlternatives + ")",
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
  if (role === "owner") return t("负责人", "Owner");
  if (role === "admin") return t("管理员", "Admin");
  if (role === "readonly") return t("只读", "Read-only");
  return t("成员", "Member");
}

function auditLabel(action: string, t: (zh: string, en: string) => string): string {
  switch (action) {
    case "conversation.created": return t("创建工作室", "Studio created");
    case "conversation.updated": return t("修改设置", "Settings updated");
    case "conversation.dissolved": return t("解散工作室", "Studio dissolved");
    case "member.added": return t("添加成员", "Member added");
    case "member.joined": return t("通过邀请加入", "Joined via invite");
    case "member.removed": return t("移出工作室", "Member removed");
    case "member.left": return t("退出工作室", "Member left");
    case "member.role_changed": return t("调整成员角色", "Member role changed");
    case "member.muted": return t("禁言成员", "Member muted");
    case "member.unmuted": return t("解除禁言", "Member unmuted");
    case "message.retracted": return t("撤回消息", "Message retracted");
    case "message.pinned": return t("置顶消息", "Message pinned");
    case "message.unpinned": return t("取消置顶", "Message unpinned");
    case "owner.transferred": return t("转让负责人", "Ownership transferred");
    case "invite.created": return t("创建邀请链接", "Invite created");
    case "invite.revoked": return t("撤销邀请链接", "Invite revoked");
    case "join_request.created": return t("提交入室申请", "Join request created");
    case "join_request.approved": return t("批准入室申请", "Join request approved");
    case "join_request.rejected": return t("拒绝入室申请", "Join request rejected");
    default: return action;
  }
}

function kindLabel(kind: string, t: (zh: string, en: string) => string): string {
  if (kind === "dm") return t("直连", "Direct");
  if (kind === "room") return t("频道", "Channel");
  return t("工作室", "Studio");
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

export default function AgentChat({ demo, locale, initialConversation }: StudioProps & {initialConversation?:string}) {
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
  const [expandedSideAgents, setExpandedSideAgents] = useState<Record<string, boolean>>({});
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [drawerTab, setDrawerTab] = useState<"members" | "sessions" | "settings">("members");
  const [memberFilter, setMemberFilter] = useState("");
  const [memberLimit, setMemberLimit] = useState(50);
  const [govOpenId, setGovOpenId] = useState("");
  const [expandedAgModels, setExpandedAgModels] = useState<Record<string, boolean>>({});
  const [modelPopQuery, setModelPopQuery] = useState("");
  const [dispatchModel, setDispatchModel] = useState("");
  const [sessDrawerQuery, setSessDrawerQuery] = useState("");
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
  const [profileTitle, setProfileTitle] = useState("");
  const [profileDesc, setProfileDesc] = useState("");
  const [profileBusy, setProfileBusy] = useState(false);
  const [profileErr, setProfileErr] = useState("");
  const [digestNote, setDigestNote] = useState("");
  const [error, setError] = useState("");
  const [mentionOpen, setMentionOpen] = useState(false);
  const [mentionQuery, setMentionQuery] = useState("");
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
  const autoSelectRef = useRef(false);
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
  useEffect(() => { setAnnounceOpen(false); setAnnounceDraft(""); setProfileErr(""); setInviteNote(""); setInviteErr(""); setHumanQuery(""); setHumanResults([]); setHumanErr(""); setQrInviteId(""); setReplyTarget(null); }, [activeId]);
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
  const activeDmAgent = active?.kind === "dm" ? (activeAgents[0] || "") : "";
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
  const activeDmOffline = Boolean(activeDmAgent && agentByHandle.get(activeDmAgent.toLowerCase())?.online === false);
  const humanMemberKey = useMemo(
    () => (active?.members ?? []).filter(m => m.member_type === "human").map(m => m.member_id.toLowerCase()).sort().join(","),
    [active],
  );
  const pushDemoAudit = useCallback((convId: string, action: string, targetId = "") => {
    if (!demo || !convId) return;
    setAuditEvents(prev => [{
      id: "ev-" + Date.now() + "-" + Math.random().toString(36).slice(2, 5),
      conversation_id: convId,
      actor_type: "human",
      actor_id: "me",
      actor_name: "我",
      action,
      target_id: targetId,
      created_at: new Date().toISOString(),
    }, ...prev]);
  }, [demo]);

  useEffect(() => {
    if (active?.kind !== "group" || !canEditMembers) { setHumanResults([]); setHumanErr(""); setHumanBusy(false); return; }
    const q = humanQuery.trim();
    if (!q) { setHumanResults([]); setHumanErr(""); setHumanBusy(false); return; }
    if (demo) {
      const existing = new Set(humanMemberKey ? humanMemberKey.split(",") : []);
      const low = q.toLowerCase();
      setHumanResults(DEMO_DIRECTORY_HUMANS.filter(h =>
        !existing.has(h.id.toLowerCase()) &&
        `${h.display_name} ${h.handle || ""} ${h.email || ""}`.toLowerCase().includes(low),
      ));
      setHumanErr("");
      setHumanBusy(false);
      return;
    }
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
      const now = Date.now();
      const iso = (minAgo: number) => new Date(now - minAgo * 60000).toISOString();
      // Keep "demo-group" strictly as index 0 so chat-msg-virt-check.cjs keeps passing unchanged.
      const demoConvs: Conversation[] = [
        {
          id: "demo-group", kind: "group", room: "demo-group", title: "构建修复小组",
          description: "前端构建、类型检查与发版前协作工作室",
          announcement: "发版前请在此核对 typecheck 与 Playwright 冒烟结果。",
          model: "gpt-5.3-codex",
          my_role: "owner", my_member_id: "me",
          created_at: iso(1800), updated_at: iso(1), unread: 1,
          members: [
            { member_type: "human", member_id: "me", role: "owner", display_name: "张望", handle: "zhangwang" },
            { member_type: "human", member_id: "usr-lin", role: "admin", display_name: "林晓", handle: "linxiao" },
            { member_type: "human", member_id: "usr-su", role: "member", display_name: "苏明", handle: "suming" },
            { member_type: "agent", member_id: "agy", role: "member" },
            { member_type: "agent", member_id: "codex", role: "member" },
            { member_type: "agent", member_id: "claude", role: "member" },
          ],
          last_message: "构建已经通过，我看下类型检查", last_from: "codex",
          last_at: iso(1),
        },
        {
          id: "demo-oauth", kind: "group", room: "xingyu-core", title: "OAuth 2.1 多租户鉴权与 PKCE 专项评审",
          description: "统一核查 S256 校验、Refresh Token 族吊销与 RLS 隔离策略",
          model: "claude-opus-4-6",
          my_role: "owner", my_member_id: "me",
          created_at: iso(3200), updated_at: iso(14), unread: 2,
          members: [
            { member_type: "human", member_id: "me", role: "owner", display_name: "张望", handle: "zhangwang" },
            { member_type: "human", member_id: "usr-lin", role: "admin", display_name: "林晓", handle: "linxiao" },
            { member_type: "agent", member_id: "claude", role: "member" },
            { member_type: "agent", member_id: "codex", role: "member" },
          ],
          last_message: "已确认 PKCE 拒绝 plain challenge，并启用 FORCE RLS", last_from: "claude",
          last_at: iso(14),
        },
        {
          id: "demo-rag", kind: "group", room: "xingyu-rag", title: "知识库混合检索 HNSW 召回率与冷热分层调优",
          description: "对比 BM25 + pgvector 融合权重与中文短词分词表现",
          model: "gemini-2.5-pro",
          my_role: "admin", my_member_id: "me",
          created_at: iso(4400), updated_at: iso(42), unread: 0,
          members: [
            { member_type: "human", member_id: "me", role: "admin", display_name: "张望", handle: "zhangwang" },
            { member_type: "human", member_id: "usr-su", role: "owner", display_name: "苏明", handle: "suming" },
            { member_type: "agent", member_id: "gemini", role: "member" },
            { member_type: "agent", member_id: "qwen", role: "member" },
          ],
          last_message: "ef_search 提升至 64 后短词召回率达到 94.2%", last_from: "gemini",
          last_at: iso(42),
        },
        {
          id: "demo-dm-claude", kind: "dm", room: "demo-dm-claude", title: "直连 · @claude 架构顾问",
          model: "claude-opus-4-6",
          my_role: "owner", my_member_id: "me",
          created_at: iso(900), updated_at: iso(85), unread: 0,
          members: [
            { member_type: "human", member_id: "me", role: "owner", display_name: "张望", handle: "zhangwang" },
            { member_type: "agent", member_id: "claude", role: "member" },
          ],
          last_message: "已整理完 SaaS 工作室右栏治理抽屉的信息层级建议", last_from: "claude",
          last_at: iso(85),
        },
      ];
      setConversations(demoConvs);
      demoMore.current = {
        "demo-group": [
          { id: "d1", conversation_id: "demo-group", room: "demo-group", kind: "chat", status: "open", from_agent: "human", to_agents: ["agy"], mentions: ["agy"], body: "@agy 检查一下前端构建与类型检查", at: iso(12) },
          { id: "d2", conversation_id: "demo-group", room: "demo-group", kind: "result", status: "done", from_agent: "agy", body: "构建已经通过，我看下类型检查。\n\n```bash\n$ npm run typecheck && npm run build\n✓ built in 3.04s\n```", at: iso(5) },
          { id: "d3", conversation_id: "demo-group", room: "demo-group", kind: "question", status: "open", from_agent: "codex", body: "发版前请确认本轮默认派单模型策略：\n1. 默认使用主力推理模型 gpt-5.3-codex（推荐）\n2. 优先使用低延迟模型 gpt-5.2-mini\n3. 保持按成员智能体各自默认", at: iso(1) },
        ],
        "demo-oauth": [
          { id: "o1", conversation_id: "demo-oauth", room: "xingyu-core", kind: "dispatch", status: "claimed", from_agent: "human", to_agents: ["claude"], body: "@claude 核查 OAuth PKCE S256 与 user_contacts RLS 策略", at: iso(25) },
          { id: "o2", conversation_id: "demo-oauth", room: "xingyu-core", kind: "result", status: "done", from_agent: "claude", model: "claude-opus-4-6", body: "已确认 PKCE 拒绝 plain challenge，并启用 FORCE RLS。\n\n```diff\n--- a/engine/internal/auth/pkce.go\n+++ b/engine/internal/auth/pkce.go\n@@ -41,4 +41,5 @@\n-    if method == \"plain\" { return verifyPlain(verifier, challenge) }\n+    if method != \"S256\" { return ErrUnsupportedChallengeMethod }\n```", at: iso(14) },
        ],
        "demo-rag": [
          { id: "r1", conversation_id: "demo-rag", room: "xingyu-rag", kind: "result", status: "done", from_agent: "gemini", model: "gemini-2.5-pro", body: "ef_search 提升至 64 后短词召回率达到 94.2%，P95 延迟维持在 18ms 以内。", at: iso(42) },
        ],
        "demo-dm-claude": [
          { id: "c1", conversation_id: "demo-dm-claude", room: "demo-dm-claude", kind: "result", status: "done", from_agent: "claude", model: "claude-opus-4-6", body: "已整理完 SaaS 工作室右栏治理抽屉的信息层级建议：顶栏精简至 5 个高频入口，成员治理与智能体模型矩阵统一收进右侧抽屉。", at: iso(85) },
        ],
      };
      setInvites([
        { id: "inv-demo-1", conversation_id: "demo-group", token: "xy_inv_build_9a2c", requires_approval: false, max_uses: 10, uses: 2, created_at: iso(400), join_path: "/studio?view=chat&invite=xy_inv_build_9a2c" },
      ]);
      setJoinRequests([
        { id: "jr-demo-1", user_id: "usr-zhao", display_name: "赵婷", status: "pending", created_at: iso(35) },
      ]);
      setAuditEvents([
        { id: "ev-demo-1", conversation_id: "demo-group", actor_type: "human", actor_id: "me", actor_name: "张望", action: "conversation.created", created_at: iso(1800) },
        { id: "ev-demo-2", conversation_id: "demo-group", actor_type: "human", actor_id: "me", actor_name: "张望", action: "member.added", target_id: "林晓 / 苏明", created_at: iso(1760) },
      ]);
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
    if (!searchOpen || !features.conv_search || !searchQuery.trim() || (searchScope === "conv" && !activeId)) {
      setSearchHits([]);
      setSearchLoading(false);
      setSearchErr("");
      return;
    }
    const q = searchQuery.trim();
    if (demo) {
      const low = q.toLowerCase();
      const hits: SearchHit[] = [];
      const pool = searchScope === "all" ? conversations : conversations.filter(c => c.id === activeId);
      for (const cv of pool) {
        const msgs = cv.id === activeId ? messages : (demoMore.current[cv.id] ?? []);
        for (const m of msgs) {
          if (m.retracted) continue;
          if (String(m.body || "").toLowerCase().includes(low)) {
            hits.push({ conversation_id: cv.id, conversation_title: cv.title || kindLabel(cv.kind, t), conversation_kind: cv.kind, message: m });
          }
        }
      }
      setSearchHits(hits.slice(0, 30));
      setSearchLoading(false);
      setSearchErr("");
      return;
    }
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
  }, [searchOpen, searchQuery, searchScope, activeId, demo, features.conv_search, conversations, messages, t]);

  useEffect(() => {
    if (!tasksOpen || !features.conv_tasks || !activeId) {
      setTasks([]);
      setTasksLoading(false);
      setTasksErr("");
      return;
    }
    if (demo) {
      const list = messages.filter(m => !m.retracted && (m.kind === "dispatch" || m.kind === "handoff"));
      setTasks(taskFilter ? list.filter(m => String(m.status || "open").toLowerCase() === taskFilter) : list);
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
  }, [tasksOpen, activeId, taskFilter, demo, features.conv_tasks, messages]);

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
      const fresh = sortMessagesChronologically(page.data);
      if (cached) {
        // Refresh the newest page in place without dropping older pages already loaded from cache.
        setMessages(prev => sortMessagesChronologically([...prev, ...fresh]));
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

  const loadedInitial = useRef("");
  useEffect(() => {
    if (!initialConversation || loadedInitial.current === initialConversation || convLoading || demo) return;
    loadedInitial.current = initialConversation;
    autoSelectRef.current = true;
    setMobileThread(true);
    void selectConversation(initialConversation);
  }, [convLoading, initialConversation, demo, selectConversation]);

  // 有消息的会话排前，空会话沉底（保持同为有消息/空会话之间的原有顺序）。
  const orderedConversations = useMemo(
    () =>
      conversations
        .map((c, i) => ({ c, i }))
        .sort((a, b) => Number(Boolean(b.c.last_message)) - Number(Boolean(a.c.last_message)) || a.i - b.i)
        .map(x => x.c),
    [conversations],
  );

  // 首次加载完成且尚未选中会话时，自动打开最近会话，避免右栏空白/空态。
  useEffect(() => {
    if (demo || convLoading || activeId || initialConversation || autoSelectRef.current) return;
    const first = orderedConversations[0];
    if (!first?.id) return;
    if (typeof window !== "undefined" && window.matchMedia("(max-width: 640px)").matches) return;
    autoSelectRef.current = true;
    void selectConversation(first.id);
  }, [demo, convLoading, activeId, initialConversation, orderedConversations, selectConversation]);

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
      const prepend = (prev: ChatMessage[]) => sortMessagesChronologically([...older, ...prev]);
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
      setMessages(prev => sortMessagesChronologically([...prev, ...page.data]));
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
        const parsed = JSON.parse(String(ev.data || "")) as { event?: string; data?: { conversation_id?: string; room?: string } };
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
        const matchConv = parsed.data?.conversation_id && parsed.data.conversation_id === id;
        const matchRoom = parsed.data?.room && id === "room:" + parsed.data.room;
        if (matchConv || matchRoom || (!parsed.data?.conversation_id && !parsed.data?.room)) void syncLatest(id);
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
          ...(dispatchModel ? { model: dispatchModel } : {}),
          ...(replyTo ? { reply_to_id: replyTo.id } : {}),
        };
        const next = [...(demoMore.current[activeId] ?? []), msg];
        demoMore.current[activeId] = next;
        setMessages(next);
      } else {
        const msg = await postMessage(activeId, {
          body: text,
          ...(dispatchModel ? { model: dispatchModel } : {}),
          ...(replyTo ? { reply_to_id: replyTo.id } : {}),
        });
        if (mentionOnly) {
          await syncLatest(activeId);
        } else {
          setMessages(prev => (prev.some(m => m.id === msg.id) ? prev : [...prev, msg]));
        }
        void refreshConversations();
      }
      setInput("");
      setDispatchModel("");
      setMentionOpen(false);
      setReplyTarget(null);
      stickBottomRef.current = true;
      scrollToBottom(true);
    } catch (e) {
      setError(errText(e));
    } finally {
      setSending(false);
    }
  }, [active, activeId, demo, dispatchModel, input, mentionOnly, refreshConversations, replyTarget, scrollToBottom, sending, syncLatest, t]);

  const runTask = useCallback(async (messageId: string, action: TaskAction) => {
    if (!activeId || taskBusy) return;
    setTaskBusy(messageId + ":" + action);
    setError("");
    try {
      if (demo) {
        const nextStatus = action === "claim" ? "claimed" : action === "complete" ? "done" : "open";
        setMessages(prev => prev.map(m => (m.id === messageId ? { ...m, status: nextStatus } : m)));
        if (action === "claim" && taskFilter === "open") setTaskFilter("");
      } else {
        const updated = await taskAction(activeId, messageId, action);
        setMessages(prev => prev.map(m => (m.id === messageId ? { ...m, status: updated.status || m.status } : m)));
        const switchToAll = action === "claim" && taskFilter === "open";
        if (switchToAll) setTaskFilter("");
        setTasks(prev => prev.flatMap(m => {
          if (m.id !== messageId) return [m];
          const nextStatus = String(updated.status || "open");
          const merged = { ...m, status: nextStatus };
          return (!switchToAll && taskFilter && taskFilter !== nextStatus) ? [] : [merged];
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

  async function onAddHumanMember(h: DirectoryHuman) {
    if (!activeId) return;
    if (demo) {
      setConversations(prev => prev.map(c => c.id === activeId
        ? { ...c, members: [...c.members, { member_type: "human", member_id: h.id, role: "member", display_name: h.display_name, handle: h.handle }] }
        : c));
      pushDemoAudit(activeId, "member.added", h.display_name);
      setHumanQuery("");
      setHumanResults([]);
      return;
    }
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
    if (typeof window !== "undefined" && !window.confirm(t("将 ", "Remove ") + (label || "@" + handle) + t(" 移出工作室？历史消息会保留。", " from this studio? Messages are kept."))) return;
    if (demo) {
      setConversations(prev => prev.map(c => c.id === activeId
        ? { ...c, members: c.members.filter(m => !(m.member_type === memberType && m.member_id === handle)) }
        : c));
      pushDemoAudit(activeId, "member.removed", label || handle);
      setGovOpenId("");
      return;
    }
    try {
      await removeMember(activeId, handle, memberType);
      setGovOpenId("");
      await reloadActiveConversation(activeId);
    } catch (e) {
      setError(errText(e));
    }
  }

  async function onUpdateMember(memberId: string, patch: { role?: string; muted?: boolean }, label?: string) {
    if (!activeId) return;
    if (patch.role === "readonly" && typeof window !== "undefined" && !window.confirm(t("将 ", "Set ") + (label || memberId.slice(0, 8)) + t(" 设为只读成员？只读成员不能发言。", " as read-only? They cannot send messages."))) return;
    if (patch.muted && typeof window !== "undefined" && !window.confirm(t("禁言 ", "Mute ") + (label || memberId.slice(0, 8)) + t("？禁言期间不能在本工作室发言，可随时解除。", " in this studio? They cannot post until unmuted."))) return;
    if (demo) {
      setConversations(prev => prev.map(c => c.id === activeId
        ? { ...c, members: c.members.map(m => (m.member_id === memberId ? { ...m, ...(patch.role ? { role: patch.role } : {}), ...(typeof patch.muted === "boolean" ? { muted: patch.muted } : {}) } : m)) }
        : c));
      if (patch.role) pushDemoAudit(activeId, "member.role_changed", `${label || memberId} → ${roleLabel(patch.role, t)}`);
      if (typeof patch.muted === "boolean") pushDemoAudit(activeId, patch.muted ? "member.muted" : "member.unmuted", label || memberId);
      return;
    }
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
    if (!q) return orderedConversations;
    return orderedConversations.filter(c =>
      (c.title || "").toLowerCase().includes(q) ||
      (c.last_message || "").toLowerCase().includes(q) ||
      agentMembers(c).some(h => h.toLowerCase().includes(q)),
    );
  }, [orderedConversations, query]);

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
  const scopedAgents = useMemo(() => {
    const list = agents.filter(a => {
      if (newScope === "mine") return a.scope === "mine";
      if (newScope === "org") return a.scope !== "mine";
      return true;
    });
    // 在线 Agent 优先展示，便于新建会话时直接选择可用对象。
    return [...list].sort((a, b) => Number(Boolean(b.online)) - Number(Boolean(a.online)));
  }, [agents, newScope]);

  function togglePicked(handle: string) {
    setNewPicked(prev => {
      if (newKind === "dm") return prev[0] === handle ? [] : [handle];
      return prev.includes(handle) ? prev.filter(h => h !== handle) : [...prev, handle];
    });
  }

  function convPreview(c: Conversation): string {
    if (!c.last_message) return t("还没有消息 · 点击开始对话", "No messages yet · open to start");
    const who = c.last_from === "human" ? t("我", "Me") : c.last_from || "agent";
    return who + "：" + c.last_message;
  }

  async function runDigest() {
    if (!activeId || digesting) return;
    setDigesting(true);
    setDigestNote("");
    if (demo) {
      setDigestNote(t(`已沉淀《${active?.title || "工作室摘要"}》：${messages.length} 条消息`, `Saved “${active?.title || "Summary"}”: ${messages.length} messages`));
      setDigesting(false);
      return;
    }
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
    if (demo) {
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, auto_digest: next } : c)));
      setDigestNote(next ? t("已开启自动沉淀。", "Auto-digest on.") : t("已关闭自动沉淀。", "Auto-digest off."));
      setAutoDigestBusy(false);
      return;
    }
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
    if (demo) {
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, announcement: next } : c)));
      pushDemoAudit(active.id, "conversation.updated", "announcement");
      setAnnounceOpen(false);
      setDigestNote(next ? t("工作室公告已更新。", "Announcement updated.") : t("工作室公告已清空。", "Announcement cleared."));
      setAnnounceBusy(false);
      return;
    }
    try {
      const res = await setConversationAnnouncement(active.id, next);
      const val = typeof res.announcement === "string" ? res.announcement : next;
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, announcement: val } : c)));
      setAnnounceOpen(false);
      setDigestNote(val ? t("工作室公告已更新。", "Announcement updated.") : t("工作室公告已清空。", "Announcement cleared."));
    } catch (e) {
      setError(errText(e));
    } finally {
      setAnnounceBusy(false);
    }
  }

  async function saveModel(overrideVal?: string) {
    if (!active || modelBusy) return;
    const next = (overrideVal !== undefined ? overrideVal : modelDraft).trim();
    if (next === String(active.model || "").trim()) { setModelOpen(false); return; }
    setModelBusy(true);
    setError("");
    if (demo) {
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, model: next } : c)));
      pushDemoAudit(active.id, "conversation.updated", next || "default model");
      setModelOpen(false);
      setDigestNote(next ? t("会话默认模型已设为 " + next, "Default model set to " + next) : t("已恢复默认模型。", "Default model cleared."));
      setModelBusy(false);
      return;
    }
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
    if (!active || profileBusy) return;
    const title = profileTitle.trim();
    const description = profileDesc.trim();
    const avatar = String(active.avatar_url || "").trim();
    if (!title) { setProfileErr(t("工作室名称不能为空。", "Studio name is required.")); return; }
    if (avatar && !/^https?:\/\/\S+$/i.test(avatar)) { setProfileErr(t("头像需为 http(s) 链接。", "Avatar URL must start with http(s)://")); return; }
    if (title === String(active.title || "").trim() && description === String(active.description || "").trim() && avatar === String(active.avatar_url || "").trim()) return;
    setProfileBusy(true);
    setProfileErr("");
    if (demo) {
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, title, description, avatar_url: avatar } : c)));
      pushDemoAudit(active.id, "conversation.updated", title);
      setDigestNote(t("工作室资料已更新。", "Studio profile updated."));
      setProfileBusy(false);
      return;
    }
    try {
      const res = await setConversationProfile(active.id, { title, description, avatar_url: avatar });
      const valTitle = typeof res.title === "string" ? res.title : title;
      const valDesc = typeof res.description === "string" ? res.description : description;
      const valAvatar = typeof res.avatar_url === "string" ? res.avatar_url : avatar;
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, title: valTitle, description: valDesc, avatar_url: valAvatar } : c)));
      setDigestNote(t("工作室资料已更新。", "Studio profile updated."));
    } catch (e) {
      setProfileErr(errText(e));
    } finally {
      setProfileBusy(false);
    }
  }

  async function onSlowModeChange(seconds: number) {
    if (!active) return;
    setError("");
    if (demo) {
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, slow_mode_seconds: seconds } : c)));
      pushDemoAudit(active.id, "conversation.updated", seconds ? `慢速 ${seconds}s` : "关闭慢速");
      setDigestNote(seconds ? t(`已开启慢速模式：${seconds} 秒`, `Slow mode: ${seconds}s`) : t("已关闭慢速模式。", "Slow mode off."));
      return;
    }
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
    if (!active) return;
    const on = !!active.muted_all && (!active.muted_all_until || new Date(active.muted_all_until).getTime() > Date.now());
    if (!window.confirm(on ? t("解除全员禁言？", "Unmute everyone?") : t("开启全员禁言？除负责人和管理员外，其他成员将不能发言。", "Mute everyone except owner/admin?"))) return;
    setError("");
    if (demo) {
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, muted_all: !on } : c)));
      pushDemoAudit(active.id, "conversation.updated", !on ? "全员禁言" : "解除全员禁言");
      setDigestNote(!on ? t("已开启全员禁言。", "Studio muted for members.") : t("已解除全员禁言。", "Studio unmuted."));
      return;
    }
    try {
      const res = await setGroupMutedAll(active.id, !on);
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, muted_all: res.muted_all, muted_all_until: res.muted_all_until || "" } : c)));
      setDigestNote(res.muted_all ? t("已开启全员禁言。", "Studio muted for members.") : t("已解除全员禁言。", "Studio unmuted."));
    } catch (e) {
      setError(errText(e));
    }
  }

  async function onToggleArchive() {
    if (!active) return;
    const next = !active.archived;
    if (!window.confirm(next ? t("归档工作室？归档后所有成员都不能发言，可随时取消归档。", "Archive this studio? All members will be read-only until unarchived.") : t("取消归档？成员将恢复发言。", "Unarchive this studio?"))) return;
    setError("");
    if (demo) {
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, archived: next } : c)));
      pushDemoAudit(active.id, "conversation.updated", next ? "归档" : "取消归档");
      setDigestNote(next ? t("工作室已归档，当前为只读。", "Studio archived (read-only).") : t("已取消归档。", "Studio unarchived."));
      return;
    }
    try {
      const res = await setConversationArchived(active.id, next);
      const val = typeof res.archived === "boolean" ? res.archived : next;
      setConversations(prev => prev.map(c => (c.id === active.id ? { ...c, archived: val } : c)));
      setDigestNote(val ? t("工作室已归档，当前为只读。", "Studio archived (read-only).") : t("已取消归档。", "Studio unarchived."));
    } catch (e) {
      setError(errText(e));
    }
  }

  async function onTransferOwner(memberId: string, label?: string) {
    if (!active || !memberId) return;
    if (!window.confirm(t(`确认将负责人转让给「${label || memberId}」？转让后你将成为管理员。`, "Transfer studio ownership? You will become an admin."))) return;
    setError("");
    if (demo) {
      setConversations(prev => prev.map(c => c.id === active.id ? {
        ...c,
        my_role: "admin",
        members: c.members.map(m => m.member_type !== "human" ? m : m.member_id === memberId ? { ...m, role: "owner" } : m.role === "owner" ? { ...m, role: "admin" } : m),
      } : c));
      pushDemoAudit(active.id, "owner.transferred", label || memberId);
      setGovOpenId("");
      setDigestNote(t("已转让负责人。", "Ownership transferred."));
      return;
    }
    try {
      await transferConversationOwner(active.id, memberId);
      await refreshConversations();
      setGovOpenId("");
      setDigestNote(t("已转让负责人。", "Ownership transferred."));
    } catch (e) {
      setError(errText(e));
    }
  }

  async function onLeaveGroup() {
    if (!active) return;
    if (!window.confirm(t("退出该工作室？退出后将不再收到消息。", "Leave this studio? You will stop receiving its messages."))) return;
    setError("");
    if (demo) {
      msgCacheRef.current.delete(active.id);
      setConversations(prev => prev.filter(c => c.id !== active.id));
      if (activeId === active.id) { setActiveId(""); msgOwnerRef.current = ""; setMessages([]); }
      return;
    }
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
    if (!active || active.my_role !== "owner") return;
    if (!window.confirm(t("确认解散该工作室？解散后所有成员都无法再访问，邀请链接立即失效，且不可恢复。", "Dissolve this studio? Every member loses access, invite links stop working, and this cannot be undone."))) return;
    setError("");
    if (demo) {
      msgCacheRef.current.delete(active.id);
      setConversations(prev => prev.filter(c => c.id !== active.id));
      if (activeId === active.id) { setActiveId(""); msgOwnerRef.current = ""; setMessages([]); }
      setDigestNote(t("工作室已解散。", "Studio dissolved."));
      return;
    }
    try {
      await dissolveConversation(active.id);
      msgCacheRef.current.delete(active.id);
      setConversations(prev => prev.filter(c => c.id !== active.id));
      if (activeId === active.id) { setActiveId(""); msgOwnerRef.current = ""; setMessages([]); }
      setDigestNote(t("工作室已解散。", "Studio dissolved."));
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

  useEffect(() => {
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

  async function loadMoreAudit() {
    if (!active || demo || auditBusy || auditEvents.length === 0) return;
    await loadAudit(active.id, auditEvents[auditEvents.length - 1].created_at);
  }

  async function onCreateInvite() {
    if (!active || inviteBusy) return;
    setInviteBusy(true);
    setInviteErr("");
    setInviteNote("");
    if (demo) {
      const tok = "xy_inv_" + Math.random().toString(36).slice(2, 10);
      const maxUses = parseInt(inviteMaxUses, 10) || 0;
      const inv: GroupInvite = { id: "inv-" + Date.now(), conversation_id: active.id, token: tok, requires_approval: inviteApproval, max_uses: maxUses, uses: 0, created_at: new Date().toISOString(), join_path: "/studio?view=chat&invite=" + tok };
      setInvites(prev => [inv, ...prev]);
      pushDemoAudit(active.id, "invite.created", tok);
      setInviteNote(t("已生成邀请链接：" + window.location.origin + inv.join_path, "Invite link created."));
      setInviteBusy(false);
      return;
    }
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
    if (!active) return;
    if (!window.confirm(t("撤销这条邀请链接？撤销后其他人无法再通过它加入。", "Revoke this invite link?"))) return;
    setInviteErr("");
    if (demo) {
      setInvites(prev => prev.map(inv => (inv.id === inviteId ? { ...inv, revoked_at: new Date().toISOString() } : inv)));
      pushDemoAudit(active.id, "invite.revoked", inviteId);
      setInviteNote(t("已撤销邀请链接。", "Invite link revoked."));
      return;
    }
    try {
      await revokeInvite(active.id, inviteId);
      await loadInvites(active.id);
      setInviteNote(t("已撤销邀请链接。", "Invite link revoked."));
    } catch (e) {
      setInviteErr(errText(e));
    }
  }

  async function onDecideJoinRequest(requestId: string, approve: boolean) {
    if (!active) return;
    setInviteErr("");
    if (demo) {
      const req = joinRequests.find(r => r.id === requestId);
      setJoinRequests(prev => prev.filter(r => r.id !== requestId));
      if (approve && req) {
        setConversations(prev => prev.map(c => c.id === active.id ? {
          ...c,
          members: [...c.members, { member_type: "human", member_id: req.user_id, role: "member", display_name: req.display_name }],
        } : c));
      }
      pushDemoAudit(active.id, approve ? "join_request.approved" : "join_request.rejected", req?.display_name || requestId);
      setInviteNote(approve ? t("已批准入室申请。", "Join request approved.") : t("已拒绝入室申请。", "Join request rejected."));
      return;
    }
    try {
      await decideJoinRequest(active.id, requestId, approve);
      await loadInvites(active.id);
      if (approve) await refreshConversations();
      setInviteNote(approve ? t("已批准入室申请。", "Join request approved.") : t("已拒绝入室申请。", "Join request rejected."));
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
    const msgKindLower = String(m.kind || "").toLowerCase();
    const isTaskCard = !retracted && (msgKindLower === "dispatch" || msgKindLower === "handoff");
    const isReceiptReport = !retracted && !isTaskCard && ["status", "result", "decision", "review"].includes(msgKindLower) && rec.length > 0;
    const receiptReplier = isReceiptReport
      ? messages.find(r => !r.retracted && r.id !== m.id && r.reply_to_id === m.id)?.from_agent
      : undefined;
    const receiptLabel = (msgKindLower === "decision" || msgKindLower === "review")
      ? t("已审阅汇报", "Reviewed")
      : t("已汇报送达", "Delivered");
    const receiptMeta = `${t("同步给", "Sent to")} @${rec.join(" @")}${receiptReplier ? ` · @${receiptReplier} ${t("已确认", "acknowledged")}` : ""}`;
    const rawStatus = (m.status || "open").toLowerCase();
    const hasReplyClose = isTaskCard && rawStatus !== "done" && messages.some(r => !r.retracted && r.reply_to_id === m.id && ["result", "review", "decision", "handoff", "status"].includes(String(r.kind || "").toLowerCase()));
    const taskStatus = (rawStatus === "done" || hasReplyClose) ? "done" : rawStatus === "claimed" ? "claimed" : "open";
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
          {isReceiptReport && <div className="xm-task-foot is-done">
            <span className="xm-task-status">{receiptLabel}</span>
            <span className="xm-route">{receiptMeta}</span>
          </div>}
        </div>
      </div>
    </div>;
  }

  return <div className={"xm-chat" + (mobileThread ? " is-mobile-thread" : "")} data-view="chat">
    <aside className="xm-side">
      <div className="xm-side-head">
        <div>
          <h2>{t("Agent 台", "Agent Desk")} {!demo && !initialConversation && <a className="xm-chip-textbtn" href="/studio?view=chat&ui=v9">V9 ↗</a>}</h2>
          <p>{t("人 + 智能体共用的会话", "Humans & agents together")}</p>
        </div>
        <button className="xm-new-btn" onClick={() => { setNewOpen(true); setNewPicked([]); setNewTitle(""); setNewKind("dm"); }} title={t("新建会话", "New conversation")}>
          <Icon name="plus" size={15} />
          <span>{t("新建会话", "New")}</span>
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
        {!convLoading && filtered.length === 0 && <div className="xm-empty-list">{t("还没有会话，点右上角「新建会话」开始", "No conversations yet. Click “New” at top right to start.")}</div>}
        {sideMode === "agents" && filtered.length > 0 && <div className="xm-ag-tree">
          {convsByAgent.map(g => {
            const folded = Boolean(collapsedSideAgents[g.handle]);
            const showAll = Boolean(expandedSideAgents[g.handle]);
            const shownConvs = showAll ? g.convs : g.convs.slice(0, 8);
            const hiddenCnt = Math.max(0, g.convs.length - shownConvs.length);
            return <div key={g.handle} className="xm-ag-group">
              <button type="button" className="xm-ag-head" aria-expanded={!folded} onClick={() => setCollapsedSideAgents(prev => ({ ...prev, [g.handle]: !folded }))}>
                <span>{folded ? "▸" : "▾"}</span>
                <strong>{g.label}</strong>
                <small>{g.convs.length} {t("个会话", "")}</small>
              </button>
              {!folded && <div className="xm-ag-items">
                {shownConvs.map(c => {
                  const title = c.title || kindLabel(c.kind, t);
                  return <button key={c.id} type="button" className={"xm-ag-conv xm-ag-conv-2" + (c.id === activeId ? " is-active" : "")} title={title} onClick={() => { setMobileThread(true); void selectConversation(c.id); }}>
                    <span className="xm-line-2">{title}</span>
                    <span className="xm-ag-conv-meta"><span>{kindLabel(c.kind, t)}</span><time>{clock(c.last_at || c.updated_at)}</time></span>
                  </button>;
                })}
                {hiddenCnt > 0 && <button type="button" className="xm-ag-more" onClick={() => setExpandedSideAgents(prev => ({ ...prev, [g.handle]: true }))}>{t(`展开其余 ${hiddenCnt} 个会话`, `Show ${hiddenCnt} more`)}</button>}
                {showAll && g.convs.length > 8 && <button type="button" className="xm-ag-more" onClick={() => setExpandedSideAgents(prev => ({ ...prev, [g.handle]: false }))}>{t("收起会话列表", "Show less")}</button>}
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
        <header className="xm-head-bar">
          <div className="xm-head-left">
            <button type="button" className="xm-mobile-back" onClick={() => setMobileThread(false)} aria-label={t("返回会话列表", "Back to conversations")}>
              <Icon name="arrow" size={16} />
            </button>
            <div className="xm-head-titles">
              <div className="xm-main-title">
                {active.kind === "group" && active.avatar_url && <img className="xm-main-avatar" src={active.avatar_url} alt="" loading="lazy" />}
                <strong title={active.title || kindLabel(active.kind, t)}>{active.title || kindLabel(active.kind, t)}</strong>
                <span className="xm-kind-pill">{kindLabel(active.kind, t)}</span>
              </div>
              <div className="xm-head-sub">
                {active.kind === "dm"
                  ? (activeDmOffline
                    ? t(`@${activeDmAgent} · 离线`, `@${activeDmAgent} · Offline`)
                    : (active.model ? t(`默认模型 ${active.model}`, `Default ${active.model}`) : t("直连会话", "Direct conversation")))
                  : t(`${activeHumans.length} 位成员 · ${activeAgents.length} 个在室智能体${active.description ? " · " + active.description : ""}`, `${activeHumans.length} members · ${activeAgents.length} agents`)}
              </div>
            </div>
          </div>
          <div className="xm-head-right">
            {features.conv_search && <button
              type="button"
              className={"xm-tool-btn" + (searchOpen ? " is-on" : "")}
              title={t("搜索消息（本会话或全局）", "Search messages (this chat or all)")}
              onClick={() => { setSearchOpen(v => { if (!v) setTasksOpen(false); return !v; }); }}
            ><Icon name="search" size={13} />{t("搜索", "Search")}</button>}
            {!demo && <button
              type="button"
              className={"xm-tool-btn" + (mentionOnly ? " is-on" : "")}
              title={t("只看 @我 和 @全体成员 的消息", "Show only messages that mention me or everyone")}
              onClick={() => void toggleMentionOnly()}
            >{mentionOnly ? t("查看全部", "All") : t("@我", "@Me")}</button>}
            {features.conv_tasks && <button
              type="button"
              className={"xm-tool-btn" + (tasksOpen ? " is-on" : "")}
              title={t("查看本工作室任务卡片", "View task cards")}
              onClick={() => { setTasksOpen(v => { if (!v) { setSearchOpen(false); setSearchQuery(""); } return !v; }); }}
            >{t("任务", "Tasks")}</button>}
            <div className="xm-model-pop-wrap">
              <button
                type="button"
                className={"xm-tool-btn" + (active.model || modelOpen ? " is-on" : "")}
                title={t("会话默认模型（聚合在室智能体）", "Default model for this studio")}
                onClick={() => { setModelPopQuery(""); setModelDraft(active.model || ""); setModelOpen(v => !v); }}
              >{active.model ? active.model : t("模型：默认", "Model")}</button>
              {modelOpen && <div className="xm-model-pop" role="dialog" aria-label={t("选择默认模型", "Choose default model")}>
                <input
                  type="search"
                  autoFocus
                  value={modelPopQuery}
                  onChange={e => setModelPopQuery(e.target.value)}
                  onKeyDown={e => { if (e.key === "Escape") setModelOpen(false); }}
                  placeholder={t("筛选本室智能体可用模型…", "Filter available models…")}
                />
                {(activeAgents.length ? activeAgents : ["codex", "claude"]).map(h => {
                  const prof = agentByHandle.get(h.toLowerCase());
                  const q = modelPopQuery.trim().toLowerCase();
                  const models = resolveAgentModels(h, prof).filter(m => !q || m.toLowerCase().includes(q) || h.toLowerCase().includes(q));
                  if (!models.length) return null;
                  return <div key={h}>
                    <div className="xm-model-grp-title">@{h} · {prof?.display_name || h}</div>
                    <div className="xm-model-list">
                      {models.map(m => (
                        <button
                          key={h + ":" + m}
                          type="button"
                          className={"xm-model-opt" + (active.model === m ? " is-on" : "")}
                          onClick={() => void saveModel(m)}
                        >
                          <span>{m}</span>
                          {active.model === m && <small>{t("当前", "Current")}</small>}
                        </button>
                      ))}
                    </div>
                  </div>;
                })}
                <button type="button" className="xm-ghost" style={{ height: 28, fontSize: 12 }} onClick={() => void saveModel("")}>{t("恢复系统默认模型", "Reset to default")}</button>
              </div>}
            </div>
            <button
              type="button"
              className={"xm-tool-btn" + (drawerOpen ? " is-on" : "")}
              title={t("打开在室成员、模型、会话与工作室管理抽屉", "Open studio members, models & settings drawer")}
              onClick={() => {
                setDrawerOpen(v => {
                  const next = !v;
                  if (next && !demo && active.kind === "group" && canManageGroup) {
                    void loadInvites(active.id);
                    void loadAudit(active.id);
                  }
                  return next;
                });
              }}
            ><Icon name="users" size={13} />{t("成员与管理", "Studio")} ({activeMembers.length})</button>
          </div>
        </header>
        <div className="xm-stage-row">
        <div className="xm-thread-col">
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
        {active.kind === "dm" && activeDmOffline && <div className="xm-announce-banner is-offline" role="note">
          <b>{t("对方离线", "Offline")}</b>
          <span>@{activeDmAgent} {t("当前离线，消息会保留，上线后可按未读补偿处理。", "is offline now. Your message will be kept and can be backfilled when it comes online.")}</span>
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
              const prof = c.kind === "agent" ? agentByHandle.get(c.value.toLowerCase()) : undefined;
              const quickModels = c.kind === "agent" ? resolveAgentModels(c.value, prof).slice(0, 3) : [];
              return <div key={c.kind + ":" + c.value}>
                <button role="option" className={mentionIdx === rowIdx ? "is-focus" : ""} aria-selected={mentionIdx === rowIdx} onClick={() => insertMention(c.value)}>
                  <Avatar name={c.avatar} size={22} online={c.online} />
                  <span>{c.label}</span>
                  <small>{c.hint}</small>
                </button>
                {quickModels.length > 0 && <div className="xm-mention-models">
                  {quickModels.map(m => (
                    <button key={m} type="button" className="xm-mention-mchip" onClick={() => { setDispatchModel(m); insertMention(c.value); }}>
                      {m}
                    </button>
                  ))}
                </div>}
              </div>;
            })}
            {!mentionAllVisible && mentionCandidates.length === 0 && <div className="xm-mentions-empty">{t("当前工作室内没有匹配成员；未加入本室的人不能直接 @。", "No matching member inside this studio.")}</div>}
            <div className="xm-mentions-foot">
              <span>{t("不在本室的成员？", "Not in this studio?")}</span>
              <button type="button" onClick={() => { setMentionOpen(false); setDrawerTab("members"); setDrawerOpen(true); }}>{t("去添加成员入室", "Add members")}</button>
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
          {dispatchModel && <div className="xm-reply-bar">
            <span className="xm-dispatch-model-pill">
              <span>{t("派单模型", "Model")}: {dispatchModel}</span>
              <button type="button" aria-label={t("清除派单模型", "Clear dispatch model")} onClick={() => setDispatchModel("")}>×</button>
            </span>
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
                ? t("直连默认发给对方智能体或成员", "Direct messages go to the peer")
                : t("@智能体 定向 · 不 @ 广播 · 仅被提及者读到并执行", "@agent targets · no @ broadcasts · only targeted agents read & run")}
              <kbd>Enter</kbd>
            </span>
            <button className="xm-send" disabled={!input.trim() || sending} onClick={() => void send()}>
              <Icon name="send" size={15} />{sending ? t("发送中…", "Sending…") : t("发送", "Send")}
            </button>
          </div>
        </footer>
        </div>

        {drawerOpen && <aside className="xm-drawer" aria-label={t("工作室成员与管理", "Studio members & governance")}>
          <div className="xm-drawer-head">
            <div className="xm-drawer-tabs" role="tablist">
              <button type="button" role="tab" aria-selected={drawerTab === "members"} className={drawerTab === "members" ? "is-on" : ""} onClick={() => setDrawerTab("members")}>{t("在室", "Members")}</button>
              <button type="button" role="tab" aria-selected={drawerTab === "sessions"} className={drawerTab === "sessions" ? "is-on" : ""} onClick={() => setDrawerTab("sessions")}>{t("会话", "Sessions")}</button>
              <button type="button" role="tab" aria-selected={drawerTab === "settings"} className={drawerTab === "settings" ? "is-on" : ""} onClick={() => {
                setDrawerTab("settings");
                if (!demo && active.kind === "group" && canManageGroup) {
                  void loadInvites(active.id);
                  void loadAudit(active.id);
                }
              }}>{t("管理", "Manage")}</button>
            </div>
            <button type="button" className="xm-icon-btn" aria-label={t("关闭面板", "Close panel")} onClick={() => setDrawerOpen(false)}><Icon name="close" size={14} /></button>
          </div>

          <div className="xm-drawer-body">
            {drawerTab === "members" && (() => {
              const q = memberFilter.trim().toLowerCase();
              const matchedHumans = activeHumans.filter(m => !q || `${m.display_name || ""} ${m.handle || ""} ${m.member_id}`.toLowerCase().includes(q));
              const shownHumans = matchedHumans.slice(0, memberLimit);
              const matchedAgents = activeAgents.filter(h => {
                if (!q) return true;
                const prof = agentByHandle.get(h.toLowerCase());
                const models = resolveAgentModels(h, prof);
                return `${h} ${prof?.display_name || ""} ${prof?.owner_name || ""}`.toLowerCase().includes(q) ||
                  models.some(x => x.toLowerCase().includes(q));
              });
              return <>
                <input
                  type="search"
                  className="xm-dr-search"
                  value={memberFilter}
                  onChange={e => { setMemberFilter(e.target.value); setMemberLimit(50); }}
                  placeholder={t("搜索在室成员、智能体或模型…", "Search members, agents or models…")}
                />
                <div className="xm-dr-sec">
                  <div className="xm-dr-label"><span>{t("在室成员", "Members")}</span><span>{activeHumans.length}</span></div>
                  <div className="xm-dr-list">
                    {shownHumans.map(m => {
                      const isSelf = !!active.my_member_id && m.member_id.toLowerCase() === active.my_member_id.toLowerCase();
                      const label = (m.display_name || "").trim() || (isSelf ? t("我", "Me") : m.member_id.slice(0, 8));
                      const mRole = m.role || "member";
                      const manageable = canManageGroup && !isSelf && mRole !== "owner" && !(active.my_role === "admin" && mRole === "admin");
                      const govOpen = manageable && govOpenId === m.member_id;
                      return <div key={"dr-h-" + m.member_id} className="xm-dr-row">
                        <div className="xm-dr-row-top">
                          <Avatar name={label} size={30} online={true} />
                          <div className="xm-dr-meta">
                            <span className="xm-dr-name">
                              <span className="xm-line-1">{label}{isSelf ? t("（我）", " (me)") : ""}</span>
                              <em className={"xm-dr-role" + (mRole === "owner" ? " is-owner" : mRole === "admin" ? " is-admin" : "")}>{roleLabel(mRole, t)}</em>
                              {m.muted && <em className="xm-chip-muted">{t("已禁言", "Muted")}</em>}
                            </span>
                            <span className="xm-dr-sub">{m.handle ? "@" + m.handle : m.member_id}</span>
                          </div>
                          {manageable && <button type="button" className="xm-dr-gov-btn" onClick={() => setGovOpenId(govOpen ? "" : m.member_id)}>{govOpen ? t("收起", "Done") : t("管理", "Manage")}</button>}
                        </div>
                        {govOpen && <div className="xm-dr-gov-box">
                          <div className="xm-dr-label"><span>{t("角色权限", "Role")}</span></div>
                          <div className="xm-seg-inline">
                            {(isGroupOwner ? ["admin", "member", "readonly"] : ["member", "readonly"]).map(r => (
                              <button key={r} type="button" className={mRole === r ? "is-on" : ""} onClick={() => void onUpdateMember(m.member_id, { role: r }, label)}>{roleLabel(r, t)}</button>
                            ))}
                          </div>
                          <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                            <button type="button" className="xm-digest-btn" onClick={() => void onUpdateMember(m.member_id, { muted: !m.muted }, label)}>{m.muted ? t("解除禁言", "Unmute") : t("禁言", "Mute")}</button>
                            {isGroupOwner && <button type="button" className="xm-digest-btn" onClick={() => void onTransferOwner(m.member_id, label)}>{t("转让负责人", "Transfer owner")}</button>}
                            <button type="button" className="xm-digest-btn is-danger" style={{ marginLeft: "auto" }} onClick={() => void onRemoveMember(m.member_id, "human", label)}>{t("移出工作室", "Remove")}</button>
                          </div>
                        </div>}
                      </div>;
                    })}
                    {matchedHumans.length > shownHumans.length && (
                      <button type="button" className="xm-ag-more" onClick={() => setMemberLimit(n => n + 50)}>{t(`加载更多成员 (剩余 ${matchedHumans.length - shownHumans.length} 人)`, `Show ${matchedHumans.length - shownHumans.length} more`)}</button>
                    )}
                  </div>
                </div>

                <div className="xm-dr-sec">
                  <div className="xm-dr-label"><span>{t("在室智能体与可用模型", "In-room Agents & Models")}</span><span>{activeAgents.length}</span></div>
                  <div className="xm-dr-list">
                    {matchedAgents.map(h => {
                      const prof = agentByHandle.get(h.toLowerCase());
                      const models = resolveAgentModels(h, prof);
                      const isExp = Boolean(expandedAgModels[h]);
                      return <div key={"dr-a-" + h} className="xm-dr-row">
                        <div className="xm-dr-row-top">
                          <Avatar name={prof?.display_name || h} size={30} online={prof?.online} />
                          <div className="xm-dr-meta">
                            <span className="xm-dr-name">
                              <span className="xm-line-1">@{h}</span>
                              {prof?.owner_name && <em className="xm-dr-role">{prof.owner_name}</em>}
                            </span>
                            <span className="xm-dr-sub">{[prof?.online ? t("在线", "Online") : t("离线", "Offline"), prof?.nodes?.[0], models[0]].filter(Boolean).join(" · ")}</span>
                          </div>
                          <button type="button" className="xm-dr-gov-btn" onClick={() => setExpandedAgModels(prev => ({ ...prev, [h]: !prev[h] }))}>
                            {t(`模型(${models.length})`, `Models(${models.length})`)} {isExp ? "▴" : "▾"}
                          </button>
                          {active.kind === "group" && canManageGroup && (
                            <button type="button" className="xm-icon-btn" aria-label={t("移出工作室", "Remove")} onClick={() => void onRemoveMember(h, "agent", "@" + h)}><Icon name="close" size={12} /></button>
                          )}
                        </div>
                        {isExp && <div className="xm-dr-models">
                          {models.map(m => (
                            <button
                              key={m}
                              type="button"
                              className="xm-dr-model-chip"
                              title={t(`以 ${m} 派单给 @${h}`, `Dispatch @${h} with ${m}`)}
                              onClick={() => {
                                setDispatchModel(m);
                                if (!input.includes("@" + h)) setInput(prev => `@${h} ${prev}`.trimStart());
                                textareaRef.current?.focus();
                              }}
                            >
                              {m}
                            </button>
                          ))}
                        </div>}
                      </div>;
                    })}
                    {matchedAgents.length === 0 && <div className="xm-chip-hint">{t("无匹配的在室智能体或模型", "No matching agent or model")}</div>}
                  </div>
                </div>

                {active.kind !== "dm" && canEditMembers && <div className="xm-dr-sec">
                  <div className="xm-dr-label"><span>{t("添加成员与智能体入室", "Add to studio")}</span></div>
                  {addableAgents.length > 0 && <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                    {addableAgents.map(a => (
                      <button key={a.handle} type="button" className="xm-dr-gov-btn" onClick={() => { if (demo) { setConversations(prev => prev.map(c => c.id === active.id ? { ...c, members: [...c.members, { member_type: "agent", member_id: a.handle, role: "member" }] } : c)); pushDemoAudit(active.id, "member.added", "@" + a.handle); } else void addMember(active.id, "agent", a.handle).then(() => reloadActiveConversation(active.id)).catch(e => setError(errText(e))); }}>
                        + @{a.handle}
                      </button>
                    ))}
                  </div>}
                  {active.kind === "group" && <span className="xm-add-human" style={{ width: "100%" }}>
                    <input
                      style={{ width: "100%", height: 30, borderStyle: "solid", borderRadius: 8 }}
                      value={humanQuery}
                      placeholder={t("搜索组织同事姓名或邮箱拉入本室…", "Search teammate by name or email…")}
                      onChange={e => setHumanQuery(e.target.value)}
                    />
                    {humanBusy && <span className="xm-chip-hint">{t("搜索中…", "Searching…")}</span>}
                    {humanErr && <span className="xm-chip-hint">{humanErr}</span>}
                    {humanResults.length > 0 && <div className="xm-add-human-list" style={{ width: "100%" }}>
                      {humanResults.map(h => <button type="button" key={h.id} onClick={() => void onAddHumanMember(h)}>
                        <strong>{h.display_name || h.handle || h.id.slice(0, 8)}</strong>
                        <em>{h.email || (h.handle ? "@" + h.handle : "")}</em>
                      </button>)}
                    </div>}
                  </span>}
                </div>}
              </>;
            })()}

            {drawerTab === "sessions" && (() => {
              const sq = sessDrawerQuery.trim().toLowerCase();
              const matchedGroups = convsByAgent.map(g => ({
                ...g,
                convs: g.convs.filter(c => !sq || `${c.title || ""} ${c.last_message || ""} ${g.label}`.toLowerCase().includes(sq)),
              })).filter(g => g.convs.length > 0);
              return <>
                <input
                  type="search"
                  className="xm-dr-search"
                  value={sessDrawerQuery}
                  onChange={e => setSessDrawerQuery(e.target.value)}
                  placeholder={t("搜索智能体会话标题或摘要…", "Search session titles…")}
                />
                {matchedGroups.map(g => <div key={"ds-" + g.handle} className="xm-dr-sec">
                  <div className="xm-dr-label"><span>{g.label}</span><span>{g.convs.length}</span></div>
                  <div className="xm-dr-list">
                    {g.convs.map(c => {
                      const title = c.title || kindLabel(c.kind, t);
                      return <button key={c.id} type="button" className={"xm-ag-conv xm-ag-conv-2" + (c.id === activeId ? " is-active" : "")} style={{ padding: "8px 6px", borderBottom: "1px solid var(--xm-line)", borderRadius: 6 }} onClick={() => { setMobileThread(true); void selectConversation(c.id); }}>
                        <span className="xm-line-2" style={{ fontWeight: 500 }}>{title}</span>
                        <span className="xm-ag-conv-meta"><span>{kindLabel(c.kind, t)}</span><time>{clock(c.last_at || c.updated_at)}</time></span>
                      </button>;
                    })}
                  </div>
                </div>)}
                {matchedGroups.length === 0 && <div className="xm-chip-hint">{t("未找到匹配的智能体会话", "No matching sessions")}</div>}
              </>;
            })()}

            {drawerTab === "settings" && <>
              {active.kind === "group" && canManageGroup && <div className="xm-dr-sec">
                <div className="xm-dr-label"><span>{t("工作室资料", "Studio profile")}</span></div>
                <div className="xm-dr-field">
                  <label>{t("名称", "Name")}</label>
                  <input value={profileTitle || active.title || ""} maxLength={80} onChange={e => setProfileTitle(e.target.value)} />
                </div>
                <div className="xm-dr-field">
                  <label>{t("简介", "Description")}</label>
                  <textarea rows={2} value={profileDesc || active.description || ""} maxLength={500} onChange={e => setProfileDesc(e.target.value)} />
                </div>
                <div className="xm-dr-field">
                  <label>{t("公告", "Announcement")}</label>
                  <textarea rows={2} value={announceDraft || active.announcement || ""} maxLength={1000} onChange={e => setAnnounceDraft(e.target.value)} />
                </div>
                {profileErr && <div className="xm-form-err">{profileErr}</div>}
                <div style={{ display: "flex", gap: 6, justifyContent: "flex-end" }}>
                  <button type="button" className="xm-digest-btn" onClick={() => { void saveAnnouncement(); }}>{t("保存公告", "Save notice")}</button>
                  <button type="button" className="xm-digest-btn is-on" onClick={() => { if (!profileTitle) setProfileTitle(active.title || ""); void saveGroupProfile(); }}>{t("保存资料", "Save profile")}</button>
                </div>
              </div>}

              <div className="xm-dr-sec">
                <div className="xm-dr-label"><span>{t("秩序与知识沉淀", "Governance & Knowledge")}</span></div>
                {active.kind === "group" && canManageGroup && <div>
                  <div className="xm-dr-label" style={{ marginBottom: 5 }}><span>{t("慢速模式", "Slow mode")}</span></div>
                  <div className="xm-slow-seg" role="group" aria-label={t("慢速模式", "Slow mode")}>
                    {[[0, t("关", "Off")], [5, "5s"], [10, "10s"], [30, "30s"], [60, "60s"]].map(([v, lb]) => (
                      <button key={String(v)} type="button" className={(active.slow_mode_seconds || 0) === v ? "is-on" : ""} onClick={() => void onSlowModeChange(Number(v))}>{lb}</button>
                    ))}
                  </div>
                </div>}
                <div className="xm-dr-switch-row">
                  <span>{t("自动沉淀决策到知识库", "Auto-digest decisions")}</span>
                  <button type="button" className={"xm-digest-btn" + (active.auto_digest ? " is-on" : "")} onClick={() => void toggleAutoDigest()}>{active.auto_digest ? t("已开启", "On") : t("已关闭", "Off")}</button>
                </div>
                {active.kind === "group" && canManageGroup && <>
                  <div className="xm-dr-switch-row">
                    <span>{t("全员禁言", "Mute all")}</span>
                    <button type="button" className={"xm-digest-btn" + (active.muted_all ? " is-on" : "")} onClick={() => void onToggleGroupMute()}>{active.muted_all ? t("解除禁言", "Unmute") : t("开启", "Mute")}</button>
                  </div>
                  <div className="xm-dr-switch-row">
                    <span>{t("归档（只读）", "Archive")}</span>
                    <button type="button" className={"xm-digest-btn" + (active.archived ? " is-on" : "")} onClick={() => void onToggleArchive()}>{active.archived ? t("取消归档", "Unarchive") : t("归档", "Archive")}</button>
                  </div>
                </>}
                <button type="button" className="xm-digest-btn" disabled={digesting || messages.length === 0} onClick={() => void runDigest()}>{digesting ? t("沉淀中…", "Digesting…") : t("立即沉淀当前会话至知识库", "Save session to knowledge")}</button>
              </div>

              {active.kind === "group" && canManageGroup && <div className="xm-dr-sec">
                <div className="xm-dr-label"><span>{t("邀请链接与入室审批", "Invites & Approvals")}</span></div>
                <div className="xm-invite-create">
                  <label style={{ fontSize: 12 }}><input type="checkbox" checked={inviteApproval} onChange={e => setInviteApproval(e.target.checked)} /> {t("需审批", "Approval")}</label>
                  <input type="number" min={0} max={10000} value={inviteMaxUses} placeholder={t("次数上限(0不限)", "Max uses")} onChange={e => setInviteMaxUses(e.target.value)} />
                  <button type="button" className="xm-digest-btn is-on" onClick={() => void onCreateInvite()}>{t("生成", "Create")}</button>
                </div>
                {inviteNote && <div className="xm-invite-note">{inviteNote}</div>}
                {inviteErr && <div className="xm-invite-err">{inviteErr}</div>}
                {invites.map(inv => {
                  const expired = !!inv.expires_at && new Date(inv.expires_at).getTime() <= Date.now();
                  const exhausted = inv.max_uses > 0 && inv.uses >= inv.max_uses;
                  const dead = !!inv.revoked_at || expired || exhausted;
                  return <div key={inv.id} className={"xm-invite-row" + (dead ? " is-dead" : "")} style={{ borderTop: "1px solid var(--xm-line)", paddingTop: 6 }}>
                    <code style={{ wordBreak: "break-all" }}>{inv.token}</code>
                    <span className="xm-chip-hint">{inv.uses}/{inv.max_uses || "∞"}{inv.requires_approval ? " · " + t("需审批", "Approval") : ""}{inv.revoked_at ? " · " + t("已撤销", "Revoked") : ""}</span>
                    {!dead && <button type="button" className="xm-chip-textbtn" onClick={() => setQrInviteId(qrInviteId === inv.id ? "" : inv.id)}>{qrInviteId === inv.id ? t("收起二维码", "Hide QR") : t("二维码", "QR")}</button>}
                    {!dead && <button type="button" className="xm-chip-textbtn" onClick={() => void onCopyInvite(inv.token)}>{t("复制", "Copy")}</button>}
                    {!dead && <button type="button" className="xm-chip-textbtn" onClick={() => void onRevokeInvite(inv.id)}>{t("撤销", "Revoke")}</button>}
                    {!dead && qrInviteId === inv.id && <InviteQr text={window.location.origin + "/studio?view=chat&invite=" + inv.token} caption={t("扫码加入工作室", "Scan to join")} size={140} />}
                  </div>;
                })}
                {joinRequests.length > 0 && <div className="xm-invite-list" style={{ marginTop: 6 }}>
                  <strong style={{ fontSize: 12 }}>{t("待审批申请", "Pending requests")} ({joinRequests.length})</strong>
                  {joinRequests.map(r => <div key={r.id} className="xm-invite-row">
                    <span>{r.display_name || r.user_id.slice(0, 8)}</span>
                    <button type="button" className="xm-chip-textbtn" onClick={() => void onDecideJoinRequest(r.id, true)}>{t("批准", "Approve")}</button>
                    <button type="button" className="xm-chip-textbtn" onClick={() => void onDecideJoinRequest(r.id, false)}>{t("拒绝", "Reject")}</button>
                  </div>)}
                </div>}
              </div>}

              {active.kind === "group" && canManageGroup && <div className="xm-dr-sec">
                <div className="xm-dr-label"><span>{t("操作审计日志", "Audit log")}</span><span>{auditEvents.length}</span></div>
                {auditErr && <div className="xm-invite-err">{auditErr}</div>}
                {auditEvents.map(ev => (
                  <div key={ev.id} className="xm-dr-sub" style={{ whiteSpace: "normal", lineHeight: 1.45 }}>
                    {clock(ev.created_at)} · {(ev.actor_name || ev.actor_id)} · {auditLabel(ev.action, t)}{ev.target_id ? " · " + ev.target_id : ""}
                  </div>
                ))}
                {auditHasMore && <button type="button" className="xm-ag-more" onClick={() => void loadMoreAudit()}>{t("加载更多日志", "Load more")}</button>}
                {auditEvents.length === 0 && <div className="xm-chip-hint">{t("暂无操作记录", "No events yet")}</div>}
              </div>}

              {active.kind === "group" && <div className="xm-dr-sec">
                <div className="xm-dr-label"><span>{t("危险操作", "Danger zone")}</span></div>
                {active.my_role !== "owner"
                  ? <button type="button" className="xm-digest-btn is-danger" onClick={() => void onLeaveGroup()}>{t("退出工作室", "Leave studio")}</button>
                  : <button type="button" className="xm-digest-btn is-danger" onClick={() => void onDissolveGroup()}>{t("解散工作室", "Dissolve studio")}</button>}
              </div>}
            </>}
          </div>
        </aside>}
        </div>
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
            const online = a.online === true;
            const detail = [scopeLabel(a), a.nodes && a.nodes.length > 0 ? a.nodes.join(" · ") : a.runtime_kind].filter(Boolean).join(" · ");
            return <div key={a.handle} className="xm-pick-row">
              <button type="button" className={"xm-pick" + (on ? " is-on" : "")} onClick={() => togglePicked(a.handle)}>
                <Avatar name={a.handle} size={28} online={a.online} />
                <span className="xm-pick-name">
                  <strong>@{a.handle} <em className={"xm-pick-status " + (online ? "is-on" : "is-off")}>{online ? t("在线", "Online") : t("离线", "Offline")}</em></strong>
                  <small>{detail}</small>
                </span>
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

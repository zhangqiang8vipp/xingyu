import { lazy, Suspense, useMemo, useState, type ReactNode } from "react";
import { Icon } from "../icons";
import { AgentIcon, brandOf } from "./agent-icons";
import { recipientNames, time, type LiveAgentStream, type Message, type Translate } from "./api";
import { buildXingyuOpenCommand, parseRelayTelemetry } from "./protocol";

const Markdown = lazy(() => import("@/features/markdown/MarkdownRenderer"));

/** Fast zero-dependency renderer for inline `code` and **bold** in short war-room cards. */
function renderLightInline(text: string): ReactNode[] {
  const parts: ReactNode[] = [];
  const re = /(`[^`\n]+`|\*\*[^*\n]+\*\*)/g;
  let last = 0;
  let m: RegExpExecArray | null;
  let key = 0;
  while ((m = re.exec(text)) !== null) {
    if (m.index > last) parts.push(text.slice(last, m.index));
    const token = m[0];
    if (token.startsWith("`")) {
      parts.push(<code key={key++}>{token.slice(1, -1)}</code>);
    } else {
      parts.push(<strong key={key++}>{token.slice(2, -2)}</strong>);
    }
    last = m.index + token.length;
  }
  if (last < text.length) parts.push(text.slice(last));
  return parts;
}

const PHASE_LABELS: Record<string, [string, string]> = {
  starting: ["准备中", "Preparing"],
  thinking: ["思考中", "Thinking"],
  command: ["执行命令", "Running"],
  editing: ["编辑文件", "Editing"],
  tool: ["检索上下文", "Tools"],
  responding: ["正在回答", "Writing"],
  error: ["执行异常", "Error"],
};

function friendlyActor(name: string | undefined, t: Translate): string {
  const raw = (name || "").trim();
  if (!raw) return "";
  const low = raw.toLowerCase();
  if (low === "human") return t("我", "You");
  if (low === "orchestrator") return t("主持人", "Host");
  if (low === "claude-us") return "Claude (US)";
  const b = brandOf(raw);
  return b.label || `@${raw}`;
}

type ParsedRoundStart = {
  isRoundStart: boolean;
  roundLabel?: string;
  title?: string;
  seats: string[];
  body: string;
};

function parseRoundStartPrompt(raw: string): ParsedRoundStart {
  const text = (raw || "").trim();
  const lines = text.split(/\r?\n/);
  const first = lines[0]?.trim() || "";
  const m = first.match(/^#{1,6}\s*\[ROUND_START\s*\|\s*[^|\]]+\|\s*([^\]]+)\]\s*(.*)$/i);
  if (!m) return { isRoundStart: false, body: text, seats: [] };

  const roundLabel = m[1]?.trim();
  const title = m[2]?.trim();
  const seats: string[] = [];
  const rest: string[] = [];
  let inHeader = true;
  for (let i = 1; i < lines.length; i += 1) {
    const ln = lines[i];
    const seatMatch = ln.match(/^-\s*\*\*(?:参与席位|Panelists|Seats)[^*]*\*\*[:：]\s*(.+)$/i);
    if (inHeader && seatMatch) {
      for (const s of seatMatch[1].split(",")) {
        const clean = s.trim();
        if (clean) seats.push(clean);
      }
      continue;
    }
    if (inHeader && !ln.trim()) continue;
    inHeader = false;
    rest.push(ln);
  }
  return {
    isRoundStart: true,
    roundLabel,
    title,
    seats,
    body: rest.join("\n").trim(),
  };
}

function normalizeLatexDelimiters(markdown: string): string {
  if (!markdown || (!markdown.includes("\\[") && !markdown.includes("\\("))) {
    return markdown;
  }
  const parts = markdown.split(/(```[\s\S]*?```|`[^`\n]+`)/g);
  return parts
    .map((part, idx) => {
      if (idx % 2 === 1) return part;
      return part
        .replace(/\\\[([\s\S]*?)\\\]/g, (_m, inner: string) => `\n$$\n${inner.trim()}\n$$\n`)
        .replace(/\\\(([^\n]+?)\\\)/g, (_m, inner: string) => `$${inner.trim()}$`);
    })
    .join("");
}

function stripTruncatedMarker(markdown: string): { text: string; truncated: boolean } {
  const truncated = /\.\.\.\[truncated\]\s*$/i.test(markdown);
  if (!truncated) return { text: markdown, truncated: false };
  return {
    text: markdown.replace(/\s*\.\.\.\[truncated\]\s*$/i, "").trimEnd(),
    truncated: true,
  };
}

function formatCharCount(len: number, zh: boolean): string {
  if (len >= 1000) {
    return zh ? `${(len / 1000).toFixed(1)}k 字` : `${(len / 1000).toFixed(1)}k chars`;
  }
  return zh ? `${len} 字` : `${len} chars`;
}

function explainErrorText(raw: string, t: Translate): string {
  const low = (raw || "").toLowerCase();
  if (low.includes("qa_only_low_token")) {
    return t(
      "当前 Agent 处于低 Token 仅限问答保护状态，只接思路问答、已拦截写文件任务。",
      "Restricted to read-only Q&A under low-token protection; write tasks are blocked.",
    );
  }
  if (low.includes("english_only_violation")) {
    return t(
      "当前 Agent 启用了纯英文防火墙，拦截了含中文的提问或代码/日志内容。",
      "Blocked by strict English-only outbound policy.",
    );
  }
  if (low.includes("cancelled") || low.includes("is_error=true") || low.includes("permission")) {
    return t(
      "CLI 在执行受限工具或权限校验时被取消退出，可点击「续派重试」或在详情查看完整回执。",
      "CLI stopped on permission/tool cancellation; retry or expand Details.",
    );
  }
  if (low.includes("timeout")) {
    return t(
      "运行超时中断，已保留截止目前的执行进度与现场输出，可直接「续派重试」。",
      "Execution timed out; partial progress is preserved so you can retry cleanly.",
    );
  }
  return t(
    "本次执行未正常完成，可检查下方错误详情或直接点击「续派重试」。",
    "Execution did not finish cleanly; check the details below or retry.",
  );
}

/**
 * Claude "Thought for Xs" 风格实时思考/执行折叠条（零数据库内存态 SSE 驱动）
 */
export function LiveStreamPanel({
  stream,
  t,
  standalone = false,
}: {
  stream: LiveAgentStream;
  t: Translate;
  standalone?: boolean;
}) {
  const [expanded, setExpanded] = useState(true);
  const pair = PHASE_LABELS[stream.phase] ?? ["思考执行中", "Working"];
  const phaseLabel = t(pair[0], pair[1]);
  const hasDetail = Boolean(
    stream.thought_tail || stream.output_tail || stream.recent_steps?.length || stream.files_touched?.length,
  );
  const actor = friendlyActor(stream.agent, t);

  return (
    <section
      className={standalone ? "rm-live-pill is-standalone" : "rm-live-pill"}
      aria-label={t("实时执行流", "Live execution stream")}
    >
      <button
        type="button"
        className="rm-live-pill-head"
        onClick={() => hasDetail && setExpanded(v => !v)}
        aria-expanded={hasDetail ? expanded : undefined}
      >
        <span className="rm-dot is-work" aria-hidden="true" />
        <strong className="rm-live-phase">
          {standalone ? `${actor} · ` : ""}
          {phaseLabel} · {stream.elapsed_s.toFixed(1)}s
        </strong>
        <code className="rm-live-action" title={stream.current_action}>
          {stream.current_action}
        </code>
        <span className="rm-live-stats">
          {stream.files_touched?.length ? `${stream.files_touched.length}${t(" 文件", " files")}` : ""}
          {stream.commands_run ? `${stream.files_touched?.length ? " · " : ""}${stream.commands_run}${t(" 命令", " cmds")}` : ""}
        </span>
        {hasDetail && <span className="rm-chevron">{expanded ? "▾" : "▸"}</span>}
      </button>

      {expanded && hasDetail && (
        <div className="rm-live-rail">
          {stream.recent_steps && stream.recent_steps.length > 0 && (
            <div className="rm-live-steps">
              {stream.recent_steps.slice(-5).map((step, i) => (
                <code key={`${i}:${step}`} className="rm-live-step">
                  {step}
                </code>
              ))}
            </div>
          )}

          {stream.files_touched && stream.files_touched.length > 0 && (
            <div className="rm-live-files">
              <span>{t("涉及文件：", "Files:")}</span>
              {stream.files_touched.slice(-6).map(fp => (
                <code key={fp}>{fp}</code>
              ))}
            </div>
          )}

          {stream.thought_tail && (
            <p className="rm-live-thought">{stream.thought_tail}</p>
          )}

          {stream.output_tail && (
            <pre className="rm-live-output">{stream.output_tail}</pre>
          )}
        </div>
      )}
    </section>
  );
}

type Props = {
  message: Message;
  liveStream?: LiveAgentStream;
  variant?: "desk" | "feed";
  defaultFolded?: boolean;
  hasLaterSteps?: boolean;
  lang: string;
  t: Translate;
  canPost: boolean;
  onReplySession: (msg: Message) => void;
  onFocusAgent: (agent: string) => void;
  onSaveMemory: (room: string, body: string) => void;
  onRequestRewind?: (msg: Message, action: "rewind_to" | "retract_one") => void;
  onRestoreBatch?: (batchId: string, room: string) => void;
};

/**
 * Claude.ai / ChatGPT 对话流内容渲染器：
 * 4 种清晰视觉角色——（1）用户/开题圆角气泡（长议题自动 5 行折叠）、（2）无框 AI 编辑级正文 + 底部轻操作栏、
 * （3）异常诊断卡片、（4）检查点静音分割线。所有机器遥测收纳进可展开的「详情」，彻底告别干扰。
 */
export default function ExecutionCard({
  message,
  liveStream,
  variant = "desk",
  defaultFolded = false,
  hasLaterSteps = false,
  lang,
  t,
  canPost,
  onReplySession,
  onFocusAgent,
  onSaveMemory,
  onRequestRewind,
  onRestoreBatch,
}: Props) {
  const telemetry = useMemo(() => parseRelayTelemetry(message.body), [message.body]);
  const roundStart = useMemo(() => parseRoundStartPrompt(telemetry.cleanMarkdown), [telemetry.cleanMarkdown]);

  const [folded, setFolded] = useState(defaultFolded);
  const [promptExpanded, setPromptExpanded] = useState(false);
  const [bodyExpanded, setBodyExpanded] = useState(false);
  const [showTechDetails, setShowTechDetails] = useState(false);
  const [checkpointOpen, setCheckpointOpen] = useState(false);
  const [copiedBody, setCopiedBody] = useState(false);
  const [copiedCmd, setCopiedCmd] = useState(false);

  const fromLow = (message.from_agent || "").toLowerCase();
  const isPromptTurn =
    message.kind === "dispatch" ||
    fromLow === "human" ||
    roundStart.isRoundStart ||
    (fromLow === "orchestrator" && message.kind === "status");
  const isCheckpoint = message.kind === "checkpoint";
  const isErrorTurn = !isPromptTurn && !isCheckpoint && telemetry.ok === false;

  const sessionSlug = message.session || telemetry.session;
  const deviceNode = message.claimed_by_node || message.target_node;
  const modelName = message.model || telemetry.model;
  const recipients = recipientNames(message);
  const isBroadcastTurn =
    recipients.length === 0 &&
    (message.broadcast || message.kind === "dispatch" || message.kind === "handoff");
  const recipientLabel = recipients.length > 0
    ? recipients.map(r => friendlyActor(r, t)).join("、")
    : isBroadcastTurn
      ? t("所有人", "Everyone")
      : "";
  const targetCliAgent =
    message.from_agent && fromLow !== "human" && fromLow !== "orchestrator"
      ? message.from_agent
      : recipients[0] && recipients[0].toLowerCase() !== "human"
        ? recipients[0]
        : undefined;
  const openCmd = targetCliAgent
    ? buildXingyuOpenCommand(targetCliAgent, message.room, sessionSlug)
    : undefined;

  const brand = brandOf(message.from_agent || "agent");
  const displayName = friendlyActor(message.from_agent, t);

  const techTokens = [
    `#${message.room}${sessionSlug ? "/" + sessionSlug : ""}`,
    deviceNode,
    telemetry.branch,
    modelName,
    telemetry.duration,
    message.git_commit ? `git:${message.git_commit.slice(0, 7)}` : undefined,
    message.snapshot_sha ? `snap:${message.snapshot_sha.slice(0, 7)}` : undefined,
    telemetry.sid ? `sid:${telemetry.sid.slice(0, 8)}` : undefined,
  ].filter((x): x is string => Boolean(x));

  async function copyFullBody() {
    const content = roundStart.isRoundStart ? roundStart.body : telemetry.cleanMarkdown;
    try {
      await navigator.clipboard.writeText(content);
      setCopiedBody(true);
      window.setTimeout(() => setCopiedBody(false), 1800);
    } catch {
      setCopiedBody(false);
    }
  }

  async function copyOpenCmd() {
    if (!openCmd) return;
    try {
      await navigator.clipboard.writeText(openCmd);
      setCopiedCmd(true);
      window.setTimeout(() => setCopiedCmd(false), 1800);
    } catch {
      setCopiedCmd(false);
    }
  }

  // 0. Retracted / Rolled-back compact stamp
  if (message.retracted) {
    return (
      <div className="rm-stamp is-retracted" data-msg-id={message.id}>
        <div className="rm-stamp-toggle">
          <span className="rm-chevron">↶</span>
          <AgentIcon name={message.from_agent} size={13} />
          <strong>{displayName}</strong>
          <span className="rm-stamp-summary">
            [{t("已撤回", "Retracted")}] {telemetry.headline || telemetry.plainPreview.slice(0, 56)}
          </span>
          {canPost && message.retract_batch_id && onRestoreBatch && (
            <button
              type="button"
              className="rm-text-btn"
              onClick={() => onRestoreBatch(message.retract_batch_id!, message.room)}
            >
              {t("撤销回退", "Undo rewind")}
            </button>
          )}
          <time className="rm-meta-quiet">{time(message.at, lang)}</time>
        </div>
      </div>
    );
  }

  // Role D: Quiet horizontal checkpoint divider (never clutters reading)
  if (isCheckpoint) {
    return (
      <div className="rm-checkpoint-wrap" data-msg-id={message.id}>
        <button
          type="button"
          className="rm-checkpoint-rule"
          onClick={() => setCheckpointOpen(v => !v)}
          aria-expanded={checkpointOpen}
        >
          <span />
          <em>
            {t("上下文检查点压缩", "Context checkpoint")} · {time(message.at, lang)}{" "}
            {checkpointOpen ? "▴" : "▾"}
          </em>
          <span />
        </button>
        {checkpointOpen && (
          <div className="rm-checkpoint-box markdown-body rm-clean-prose">
            <Suspense fallback={<p className="st-muted">{telemetry.plainPreview}</p>}>
              <Markdown>{telemetry.cleanMarkdown}</Markdown>
            </Suspense>
          </div>
        )}
      </div>
    );
  }

  // Folded 1-Line Stamp View (when user folds timeline turns)
  if (folded) {
    return (
      <div className={`rm-stamp is-${message.kind}`} data-msg-id={message.id}>
        <button type="button" className="rm-stamp-toggle" onClick={() => setFolded(false)}>
          <span className="rm-chevron">▸</span>
          <AgentIcon name={message.from_agent} size={13} />
          <strong>
            {displayName}
            {recipientLabel ? ` → ${recipientLabel}` : ""}
          </strong>
          <span className="rm-stamp-summary">
            {roundStart.title || telemetry.headline || telemetry.plainPreview.slice(0, 72)}
          </span>
          {telemetry.diff && (
            <span className="rm-side-diff">
              <b className="is-add">+{telemetry.diff.insertions}</b>
              <b className="is-del">-{telemetry.diff.deletions}</b>
            </span>
          )}
          <time className="rm-meta-quiet">{time(message.at, lang)}</time>
        </button>
      </div>
    );
  }

  const rejected = message.rejected_alternatives?.length ? (
    <div className="rm-rejected-line">
      <span>{t("已排除方案：", "Rejected: ")}</span>
      {message.rejected_alternatives.join(" / ")}
    </div>
  ) : null;

  // Role A: User Prompt / Dispatch / Roundtable Topic Bubble (ChatGPT / Claude style)
  if (isPromptTurn) {
    const rawPromptBody = roundStart.isRoundStart ? roundStart.body : telemetry.cleanMarkdown;
    const { text: strippedPrompt, truncated: promptTruncated } = stripTruncatedMarker(rawPromptBody);
    const promptBody = normalizeLatexDelimiters(strippedPrompt);
    const isLongPrompt = promptBody.length > 360 || promptBody.split(/\r?\n/).length > 7;
    const headerTitle = roundStart.isRoundStart
      ? `${t("圆桌议题", "Topic")}${roundStart.roundLabel ? ` · ${roundStart.roundLabel}` : ""}${roundStart.title ? `：${roundStart.title}` : ""}`
      : `${displayName}${recipientLabel ? ` → ${recipientLabel}` : ""}`;

    return (
      <section className="rm-turn-user" data-msg-id={message.id}>
        <div className="rm-turn-user-bubble">
          <div className="rm-turn-user-top">
            <strong className="rm-turn-user-label">{headerTitle}</strong>
            {roundStart.seats.length > 0 && (
              <span className="rm-turn-seats">{roundStart.seats.join(" · ")}</span>
            )}
            <time className="rm-meta-quiet">{time(message.at, lang)}</time>
          </div>

          <div
            className={
              isLongPrompt && !promptExpanded
                ? "rm-turn-user-body is-clamped markdown-body rm-clean-prose"
                : "rm-turn-user-body markdown-body rm-clean-prose"
            }
          >
            <Suspense fallback={<p className="st-muted">{telemetry.plainPreview}</p>}>
              <Markdown>{promptBody || roundStart.title || telemetry.cleanMarkdown}</Markdown>
            </Suspense>
          </div>
          {rejected}
          {promptTruncated && (
            <div className="rm-truncated-note">
              {t("议题摘要已由后端截断，完整记录可在「详情」查看 CLI 命令。", "Summary truncated by server; check Details for CLI log.")}
            </div>
          )}

          {liveStream && <LiveStreamPanel stream={liveStream} t={t} />}

          <div className="rm-turn-user-foot">
            {isLongPrompt && (
              <button
                type="button"
                className="rm-text-btn"
                onClick={() => setPromptExpanded(v => !v)}
              >
                {promptExpanded ? t("收起 ▴", "Collapse ▴") : t("展开完整议题 ▾", "Show full prompt ▾")}
              </button>
            )}
            {canPost && (
              <button type="button" className="rm-text-btn" onClick={() => onReplySession(message)}>
                {t("基于此轮追问", "Follow up")}
              </button>
            )}
            {canPost && onRequestRewind && !message.rewind_event && (
              <button
                type="button"
                className="rm-text-btn is-rewind"
                onClick={() => onRequestRewind(message, hasLaterSteps ? "rewind_to" : "retract_one")}
              >
                {hasLaterSteps ? t("回退到此步", "Rewind here") : t("撤回", "Retract")}
              </button>
            )}
          </div>
        </div>
      </section>
    );
  }

  // Role C: Error Diagnostic Card (clearly separated from clean prose answers)
  if (isErrorTurn) {
    const errExplain = explainErrorText(telemetry.cleanMarkdown, t);
    return (
      <article className="rm-turn-error" data-msg-id={message.id}>
        <header className="rm-ai-head">
          <button
            type="button"
            className="rm-who-btn"
            onClick={() => fromLow !== "human" && onFocusAgent(message.from_agent)}
          >
            <span className="rm-ai-avatar is-err">
              <AgentIcon name={message.from_agent} size={16} />
            </span>
            <strong>{displayName}</strong>
            <span className="rm-side-badge is-err">
              {t("执行异常", "Failed")}
              {telemetry.duration ? ` · ${telemetry.duration}` : ""}
            </span>
          </button>
          <span className="rm-tele-line">
            {[modelName, time(message.at, lang)].filter(Boolean).join(" · ")}
          </span>
        </header>

        <p className="rm-err-reason">{errExplain}</p>
        <pre className="rm-err-raw">{telemetry.cleanMarkdown}</pre>

        <div className="rm-ai-actions">
          {canPost && (
            <button type="button" className="rm-act-btn is-primary" onClick={() => onReplySession(message)}>
              {t("续派重试", "Retry")}
            </button>
          )}
          <button
            type="button"
            className="rm-act-btn"
            onClick={() => setShowTechDetails(v => !v)}
          >
            {showTechDetails ? t("收起详情 ▴", "Hide details ▴") : t("详情 ▾", "Details ▾")}
          </button>
          {canPost && onRequestRewind && !message.rewind_event && (
            <button
              type="button"
              className="rm-act-btn"
              onClick={() => onRequestRewind(message, hasLaterSteps ? "rewind_to" : "retract_one")}
            >
              {hasLaterSteps ? t("回退到此步", "Rewind here") : t("撤回此条", "Retract")}
            </button>
          )}
        </div>

        {showTechDetails && (
          <div className="rm-details-drawer">
            <span className="rm-tele-line">{techTokens.join(" · ")}</span>
            {openCmd && (
              <button type="button" className="rm-text-btn is-mono" onClick={() => void copyOpenCmd()}>
                {copiedCmd ? t("✓ 已复制命令行", "✓ Copied") : openCmd}
              </button>
            )}
          </div>
        )}
      </article>
    );
  }

  // Role B: Borderless Editorial AI Answer (Claude.ai / ChatGPT Clean Reading Flow)
  const { text: strippedBody, truncated: isTruncatedByBackend } = stripTruncatedMarker(telemetry.cleanMarkdown);
  const displayMarkdown = normalizeLatexDelimiters(strippedBody);
  const isLongBody =
    !liveStream &&
    (displayMarkdown.length > 520 || displayMarkdown.split(/\r?\n/).length > 10);
  const zh = lang === "zh";

  return (
    <article className="rm-turn-ai" data-msg-id={message.id}>
      <header className="rm-ai-head">
        <button
          type="button"
          className="rm-who-btn"
          onClick={() => fromLow !== "human" && onFocusAgent(message.from_agent)}
        >
          <span
            className="rm-ai-avatar"
            style={{ background: brand.bg, borderColor: `${brand.color}36` }}
          >
            <AgentIcon name={message.from_agent} size={16} />
          </span>
          <strong>{displayName}</strong>
          {message.kind === "question" && message.status === "open" && (
            <span className="rm-side-badge is-warn">{t("待确认", "Pending")}</span>
          )}
          {message.kind === "question" && message.status !== "open" && (
            <span className="rm-side-badge is-qa">{t("开题/议题", "Proposal")}</span>
          )}
          {message.kind === "decision" && (
            <span className="rm-side-badge is-ok">{t("已决策", "Decided")}</span>
          )}
          {telemetry.diff && (
            <span className="rm-side-diff">
              <b className="is-add">+{telemetry.diff.insertions}</b>
              <b className="is-del">-{telemetry.diff.deletions}</b>
            </span>
          )}
        </button>

        <span className="rm-tele-line">
          {[modelName, telemetry.duration, time(message.at, lang)].filter(Boolean).join(" · ")}
        </span>

        {variant === "feed" && (
          <button
            type="button"
            className="rm-fold-icon"
            onClick={() => setFolded(true)}
            aria-label={t("折叠此条", "Fold item")}
            title={t("折叠为单行摘要", "Fold into 1-line summary")}
          >
            ▾
          </button>
        )}
      </header>

      <div
        className={
          isLongBody && !bodyExpanded
            ? "markdown-body rm-clean-prose rm-prose-clamped"
            : "markdown-body rm-clean-prose"
        }
      >
        {/```|^#{1,6}\s|^\s*[-*+]\s|^\s*\d+\.\s|\[[^\]]+\]\([^)]+\)|\|.+\||\$\$|^\s*>/m.test(displayMarkdown) ? (
          <Suspense fallback={<p className="st-muted">{telemetry.plainPreview}</p>}>
            <Markdown>{displayMarkdown}</Markdown>
          </Suspense>
        ) : (
          displayMarkdown.split(/\n{2,}/).filter(Boolean).map((para, idx) => (
            <p key={idx}>{renderLightInline(para)}</p>
          ))
        )}
      </div>

      {isLongBody && (
        <button
          type="button"
          className="rm-expand-body-btn"
          onClick={() => setBodyExpanded(v => !v)}
          aria-expanded={bodyExpanded}
        >
          {bodyExpanded
            ? t("收起正文 ▴", "Collapse ▴")
            : t(`展开全文（${formatCharCount(displayMarkdown.length, zh)}）▾`, `Show full (${formatCharCount(displayMarkdown.length, zh)}) ▾`)}
        </button>
      )}

      {isTruncatedByBackend && (
        <div className="rm-truncated-note">
          {t("后端列表已截断超长正文，完整输出可在「详情」复制本地 CLI 会话命令查看。", "Long output truncated by API; open Details for the local CLI session command.")}
        </div>
      )}

      {liveStream && <LiveStreamPanel stream={liveStream} t={t} />}

      {telemetry.diff && (
        <div className="rm-diff-strip" aria-label={t("工作区文件变更统计", "Worktree file diff summary")}>
          <div className="rm-diff-summary">
            <span>{telemetry.diff.filesChanged} {t("个文件变更", "files changed")}</span>
            <span className="rm-side-diff">
              <b className="is-add">+{telemetry.diff.insertions}</b>
              <b className="is-del">-{telemetry.diff.deletions}</b>
            </span>
          </div>
          {telemetry.diff.files.map(f => {
            const max = Math.max(1, f.additions + f.deletions);
            const addPct = Math.round((f.additions / max) * 100);
            return (
              <div className="rm-diff-line" key={f.path}>
                <code>{f.path}</code>
                <div className="rm-diff-bar" aria-hidden="true">
                  <span className="is-add" style={{ width: `${addPct}%` }} />
                  <span className="is-del" style={{ width: `${100 - addPct}%` }} />
                </div>
                <small>
                  <b className="is-add">+{f.additions}</b> <b className="is-del">-{f.deletions}</b>
                </small>
              </div>
            );
          })}
        </div>
      )}

      {rejected}

      {/* Claude / ChatGPT Quiet Bottom Action Strip */}
      <footer className="rm-ai-actions">
        <button type="button" className="rm-act-btn" onClick={() => void copyFullBody()}>
          <Icon name={copiedBody ? "check" : "page"} size={12} />
          {copiedBody ? t("已复制", "Copied") : t("复制全文", "Copy")}
        </button>

        {canPost && (
          <button type="button" className="rm-act-btn" onClick={() => onReplySession(message)}>
            {t("续问", "Follow up")}
          </button>
        )}

        {message.kind === "decision" && (
          <button
            type="button"
            className="rm-act-btn"
            onClick={() => onSaveMemory(message.room, telemetry.cleanMarkdown)}
          >
            {t("沉淀记忆", "Remember")}
          </button>
        )}

        <button
          type="button"
          className="rm-act-btn"
          onClick={() => setShowTechDetails(v => !v)}
        >
          {showTechDetails ? t("收起详情 ▴", "Hide details ▴") : t("详情 ▾", "Details ▾")}
        </button>

        {canPost && onRequestRewind && !message.rewind_event && (
          <button
            type="button"
            className="rm-act-btn is-rewind"
            onClick={() => onRequestRewind(message, hasLaterSteps ? "rewind_to" : "retract_one")}
            title={
              hasLaterSteps
                ? t("回退至此检查点并作废后续偏离步骤", "Rewind to this checkpoint and retract later steps")
                : t("撤回这一步操作与决策", "Retract this step")
            }
          >
            {hasLaterSteps ? t("⏪ 回退到此步", "⏪ Rewind here") : t("↶ 撤回", "↶ Retract")}
          </button>
        )}
      </footer>

      {showTechDetails && (
        <div className="rm-details-drawer">
          <span className="rm-tele-line">{techTokens.join(" · ")}</span>
          {openCmd && (
            <button
              type="button"
              className="rm-text-btn is-mono"
              onClick={() => void copyOpenCmd()}
              title={openCmd}
            >
              {copiedCmd ? t("✓ 已复制命令", "✓ Copied") : openCmd}
            </button>
          )}
        </div>
      )}
    </article>
  );
}

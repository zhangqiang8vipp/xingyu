import { recipientNames, type Lease, type LiveAgentStream, type LocalSession, type Question, type RelayAgentState, type Snapshot } from "./api";

export type DiffFileStat = {
  path: string;
  changes: number;
  additions: number;
  deletions: number;
};

export type WorktreeDiff = {
  files: DiffFileStat[];
  filesChanged: number;
  insertions: number;
  deletions: number;
  rawSummary?: string;
};

export type RelayTelemetry = {
  ok?: boolean;
  agent?: string;
  model?: string;
  session?: string;
  title?: string;
  mode?: string;
  branch?: string;
  sid?: string;
  duration?: string;
  diff?: WorktreeDiff;
  cleanMarkdown: string;
  headline?: string;
  plainPreview: string;
};

export type ChoiceOption = {
  id: string;
  shortKey: string;
  title: string;
  summary: string;
  recommended: boolean;
};

export type DecisionQuestionItem = {
  id: string;
  prompt: string;
  multiSelect?: boolean;
  recommendationNote?: string;
  options: ChoiceOption[];
};

export type DecisionSpec = {
  title: string;
  impactFiles: string[];
  recommendationNote?: string;
  options: ChoiceOption[];
  questions: DecisionQuestionItem[];
  cleanContextMarkdown: string;
};

export type AgentRunState =
  | "awaiting_input"
  | "working"
  | "degraded"
  | "standby"
  | "offline";

export type AgentDevicePresence = {
  nodeId: string;
  rooms: string[];
  branch?: string;
  headSha?: string;
  dirtyFiles: number;
  isFresh: boolean;
  safeMode: boolean;
  worktreeMode: boolean;
  lastSeenAt: string;
  sessions: LocalSession[];
  runtime?: RelayAgentState;
};

export type AgentProfile = {
  agent: string;
  state: AgentRunState;
  isOnline: boolean;
  qaOnly?: boolean;
  degradedReason?: string;
  activeTasks: number;
  devices: AgentDevicePresence[];
  primaryNode?: string;
  activeRoom?: string;
  activeSession?: string;
  activeTitle?: string;
  currentHeadline: string;
  latestModel?: string;
  latestDuration?: string;
  latestBranch?: string;
  latestCommit?: string;
  latestSid?: string;
  latestMode?: string;
  latestAt?: string;
  heldLeases: Lease[];
  openQuestion?: Question;
  liveStream?: LiveAgentStream;
  recentDiff?: WorktreeDiff;
  resumeCommand?: string;
  stats: {
    messages: number;
    completed: number;
    filesTouched: number;
  };
};

function parseWorktreeDiff(rawDiff: string): WorktreeDiff | undefined {
  const lines = rawDiff.split(/\r?\n/).map(l => l.trim()).filter(Boolean);
  if (!lines.length) return undefined;
  const files: DiffFileStat[] = [];
  let filesChanged = 0;
  let insertions = 0;
  let deletions = 0;
  let rawSummary: string | undefined;

  for (const line of lines) {
    const sumMatch = line.match(/(\d+)\s+files?\s+changed(?:,\s*(\d+)\s+insertions?\(\+\))?(?:,\s*(\d+)\s+deletions?\(-\))?/i);
    if (sumMatch) {
      filesChanged = Number(sumMatch[1] || 0);
      insertions = Number(sumMatch[2] || 0);
      deletions = Number(sumMatch[3] || 0);
      rawSummary = line;
      continue;
    }
    const pipeIdx = line.lastIndexOf("|");
    if (pipeIdx > 0) {
      const path = line.slice(0, pipeIdx).trim();
      const rhs = line.slice(pipeIdx + 1).trim();
      const numMatch = rhs.match(/^(\d+)\s*([+-]*)/);
      if (path && numMatch) {
        const total = Number(numMatch[1] || 0);
        const marks = numMatch[2] || "";
        const plusCount = (marks.match(/\+/g) || []).length;
        const minusCount = (marks.match(/-/g) || []).length;
        const markTotal = plusCount + minusCount;
        const add = markTotal > 0 ? Math.round((plusCount / markTotal) * total) : total;
        const del = Math.max(0, total - add);
        files.push({ path, changes: total, additions: add, deletions: del });
      }
    }
  }

  if (!filesChanged && files.length) {
    filesChanged = files.length;
    insertions = files.reduce((s, f) => s + f.additions, 0);
    deletions = files.reduce((s, f) => s + f.deletions, 0);
  }
  if (!files.length && !filesChanged) return undefined;
  return { files, filesChanged, insertions, deletions, rawSummary };
}

function summarizePlain(markdown: string): { headline?: string; plainPreview: string } {
  const lines = markdown.split(/\r?\n/).map(l => l.trim()).filter(Boolean);
  let headline: string | undefined;
  const bodyLines: string[] = [];
  for (const line of lines) {
    if (!headline && /^#{1,3}\s+/.test(line)) {
      headline = line.replace(/^#{1,3}\s+/, "").replace(/\*\*|`/g, "").trim();
      continue;
    }
    if (/^\|[\s:-]+\|$/.test(line) || /^---+$/.test(line) || /^```/.test(line)) continue;
    const cleaned = line
      .replace(/^#{1,6}\s+/, "")
      .replace(/^[-*]\s+/, "• ")
      .replace(/^\|(.*)\|$/, (_, inner: string) => inner.split("|").map(s => s.trim()).filter(Boolean).join(" · "))
      .replace(/\*\*|__/g, "")
      .replace(/`([^`]+)`/g, "$1")
      .trim();
    if (cleaned) bodyLines.push(cleaned);
  }
  const plainPreview = bodyLines.join("  ") || headline || markdown.trim();
  return { headline, plainPreview };
}

/** 解析 xingyu_relay.py 回传的遥测头与 [worktree diff] 变更统计，并保留完整结构化 Markdown 正文。 */
export function parseRelayTelemetry(raw: string): RelayTelemetry {
  let working = raw.trimStart();
  const out: Omit<RelayTelemetry, "cleanMarkdown" | "plainPreview"> = {};

  if (working.startsWith("[")) {
    const nl = working.indexOf("\n");
    const firstLine = (nl >= 0 ? working.slice(0, nl) : working).trim();
    if (firstLine.endsWith("]") && firstLine.includes(" | ")) {
      const parts = firstLine.slice(1, -1).split(" | ").map(p => p.trim());
      for (const part of parts) {
        if (part.startsWith("ok=")) out.ok = part.slice(3).toLowerCase() === "true";
        else if (part.startsWith("agent=")) {
          const v = part.slice(6).trim();
          if (v && v !== "-") out.agent = v;
        } else if (part.startsWith("session=")) {
          const v = part.slice(8).trim();
          if (v && v !== "-") out.session = v;
        } else if (part.startsWith("title=")) {
          const v = part.slice(6).replace(/^\[XY:[^\]]+\]\s*/, "").trim();
          if (v && v !== "-") out.title = v;
        } else if (part.startsWith("model=")) {
          const v = part.slice(6).trim();
          if (v && v !== "-" && v !== "(default)") out.model = v;
        } else if (part.startsWith("branch=")) {
          const v = part.slice(7).trim();
          if (v && v !== "-") out.branch = v;
        } else if (part.startsWith("mode=")) {
          const v = part.slice(5).trim();
          if (v && v !== "-") out.mode = v;
        } else if (part.startsWith("sid=")) {
          const v = part.slice(4).trim();
          if (v && v !== "-") out.sid = v;
        } else if (/^\d+(\.\d+)?s$/.test(part)) {
          out.duration = part;
        }
      }
      working = (nl >= 0 ? working.slice(nl + 1) : "").trim();
    }
  }

  let diff: WorktreeDiff | undefined;
  const diffMarker = working.indexOf("\n[worktree diff]\n");
  if (diffMarker >= 0) {
    diff = parseWorktreeDiff(working.slice(diffMarker + "\n[worktree diff]\n".length));
    working = working.slice(0, diffMarker).trim();
  } else if (working.startsWith("[worktree diff]\n")) {
    diff = parseWorktreeDiff(working.slice("[worktree diff]\n".length));
    working = "";
  }

  const cleanMarkdown = working.replace(/^\[NEED_DECISION\]\s*/i, "").trim() || raw.trim();
  const { headline, plainPreview } = summarizePlain(cleanMarkdown);

  return {
    ...out,
    diff,
    cleanMarkdown,
    headline: out.title || headline,
    plainPreview,
  };
}

function stripInlineFormatting(s: string): string {
  return s.replace(/\*\*|__/g, "").replace(/`([^`]+)`/g, "$1").trim();
}

function stripRecommendTag(s: string): { text: string; flagged: boolean } {
  const flagged = /（推荐）|\(推荐\)|\(Recommended\)|【推荐】/i.test(s);
  const text = s
    .replace(/\s*(?:（推荐）|\(推荐\)|\(Recommended\)|【推荐】)\s*/gi, "")
    .trim();
  return { text, flagged };
}

function detectShortKey(title: string, idx: number, zh: boolean): string {
  const m = title.match(/(?:方案\s*[A-Z0-9一二三四]|Option\s*[A-Z0-9])/i);
  if (m) return m[0].replace(/\s+/g, " ");
  const letter = String.fromCharCode(65 + idx);
  return zh ? `方案 ${letter}` : `Option ${letter}`;
}

function extractRecommendationNote(lines: string[]): string | undefined {
  for (const line of lines) {
    const recMatch = line.match(/^(?:[-*]\s*)?\*\*(?:建议|推荐|Recommendation)\*\*\s*[:：]\s*(.+)$/i);
    if (recMatch) {
      return stripInlineFormatting(recMatch[1]);
    }
  }
  return undefined;
}

function extractTableOptions(lines: string[], recommendationNote: string | undefined, zh: boolean, prefix = "opt"): ChoiceOption[] {
  const options: ChoiceOption[] = [];
  for (let i = 0; i < lines.length - 1; i++) {
    const headerLine = lines[i].trim();
    const sepLine = lines[i + 1].trim();
    if (!headerLine.startsWith("|") || !/^\|[\s:|-]+\|$/.test(sepLine)) continue;
    const headers = headerLine.slice(1, -1).split("|").map(c => c.trim());
    if (headers.length >= 3 && headers.slice(1).some(h => /方案|Option|策略|路径|Approach/i.test(h))) {
      const colSummaries: string[][] = headers.slice(1).map(() => []);
      for (let r = i + 2; r < lines.length; r++) {
        const rowLine = lines[r].trim();
        if (!rowLine.startsWith("|")) break;
        const cells = rowLine.slice(1, -1).split("|").map(c => stripInlineFormatting(c));
        const dim = cells[0] || "";
        for (let c = 1; c < headers.length; c++) {
          const val = cells[c];
          if (val) colSummaries[c - 1].push(dim ? `${dim}：${val}` : val);
        }
      }
      headers.slice(1).forEach((rawCol, idx) => {
        const cleaned = stripInlineFormatting(rawCol);
        const { text, flagged } = stripRecommendTag(cleaned);
        const shortKey = detectShortKey(text, idx, zh);
        const recByNote = !!(recommendationNote && recommendationNote.toLowerCase().includes(shortKey.toLowerCase()));
        options.push({
          id: `${prefix}-${idx}`,
          shortKey,
          title: text,
          summary: colSummaries[idx].slice(0, 3).join(" · "),
          recommended: flagged || recByNote,
        });
      });
      break;
    }
  }
  return options;
}

function extractSubOptionList(lines: string[], recommendationNote: string | undefined, zh: boolean, prefix: string): ChoiceOption[] {
  const options: ChoiceOption[] = [];
  const namedOptRegex = /^(?:[-*]|\d+\.|#{2,4})\s*\*{0,2}((?:方案\s*[A-Z0-9一二三四]|Option\s*[A-Z0-9])[^:：\n]*)\*{0,2}\s*[:：]?\s*(.*)$/i;
  const letteredOptRegex = /^(?:[-*]\s*)?\(?([A-Z])\)?[.)：:]\s+(.+)$/i;
  const bulletOptRegex = /^[-*]\s+(.+)$/;

  for (const rawLine of lines) {
    const trimmed = rawLine.trim();
    if (!trimmed) continue;

    const nm = trimmed.match(namedOptRegex);
    if (nm) {
      const rawHead = stripInlineFormatting(nm[1]);
      const { text, flagged } = stripRecommendTag(rawHead);
      const idx = options.length;
      const shortKey = detectShortKey(text, idx, zh);
      const summary = stripInlineFormatting(nm[2] || "");
      const recByNote = !!(recommendationNote && recommendationNote.toLowerCase().includes(shortKey.toLowerCase()));
      options.push({
        id: `${prefix}-${idx}`,
        shortKey,
        title: text,
        summary,
        recommended: flagged || recByNote,
      });
      continue;
    }

    const lm = trimmed.match(letteredOptRegex);
    const bm = lm ? null : trimmed.match(bulletOptRegex);
    if (lm || (bm && (/^\s{2,}[-*]\s+/.test(rawLine) || /^[-*]\s+/.test(trimmed)))) {
      const content = lm ? lm[2].trim() : bm![1].trim();
      if (!content || /^\*\*(?:建议|推荐|Recommendation)\*\*/i.test(content)) continue;
      const splitIdx = content.search(/\s+[—–-]{1,2}\s+|[:：]\s*/);
      let rawTitle = content;
      let summary = "";
      if (splitIdx > 0) {
        const sepMatch = content.slice(splitIdx).match(/^(?:\s+[—–-]{1,2}\s+|[:：]\s*)/);
        if (sepMatch) {
          rawTitle = content.slice(0, splitIdx);
          summary = content.slice(splitIdx + sepMatch[0].length);
        }
      }
      const { text, flagged } = stripRecommendTag(stripInlineFormatting(rawTitle));
      if (!text) continue;
      const idx = options.length;
      options.push({
        id: `${prefix}-${idx}`,
        shortKey: lm?.[1] ? lm[1].toUpperCase() : String.fromCharCode(65 + idx),
        title: text,
        summary: stripInlineFormatting(summary),
        recommended: flagged,
      });
    }
  }
  return options;
}

function normalizeParsedOption(raw: unknown, qIdx: number, oIdx: number, zh: boolean): ChoiceOption | null {
  if (typeof raw === "string") {
    const { text, flagged } = stripRecommendTag(stripInlineFormatting(raw));
    if (!text) return null;
    return {
      id: `q${qIdx}-opt-${oIdx}`,
      shortKey: detectShortKey(text, oIdx, zh),
      title: text,
      summary: "",
      recommended: flagged,
    };
  }
  if (!raw || typeof raw !== "object") return null;
  const obj = raw as Record<string, unknown>;
  const rawLabel = String(obj.title ?? obj.label ?? obj.name ?? "").trim();
  const { text, flagged } = stripRecommendTag(stripInlineFormatting(rawLabel));
  if (!text) return null;
  const summary = stripInlineFormatting(String(obj.summary ?? obj.description ?? "").trim());
  return {
    id: `q${qIdx}-opt-${oIdx}`,
    shortKey: detectShortKey(text, oIdx, zh),
    title: text,
    summary,
    recommended: Boolean(obj.recommended) || flagged,
  };
}

function extractStructuredJsonQuestions(md: string, zh: boolean): DecisionQuestionItem[] | null {
  for (const m of md.matchAll(/```(?:json|questions)?\s*\r?\n([\s\S]*?)```/gi)) {
    const rawJson = (m[1] || "").trim();
    if (!rawJson.startsWith("{") && !rawJson.startsWith("[")) continue;
    try {
      const parsed = JSON.parse(rawJson) as unknown;
      const arr = Array.isArray(parsed)
        ? parsed
        : parsed && typeof parsed === "object" && Array.isArray((parsed as Record<string, unknown>).questions)
          ? ((parsed as Record<string, unknown>).questions as unknown[])
          : null;
      if (!arr || arr.length === 0) continue;

      const items: DecisionQuestionItem[] = [];
      for (let qi = 0; qi < arr.length; qi++) {
        const entry = arr[qi];
        if (!entry || typeof entry !== "object") continue;
        const qObj = entry as Record<string, unknown>;
        const prompt = stripInlineFormatting(String(qObj.question ?? qObj.prompt ?? qObj.title ?? ""));
        const rawOpts = Array.isArray(qObj.options) ? qObj.options : [];
        if (!prompt || rawOpts.length === 0) continue;
        const options = rawOpts
          .map((o, oi) => normalizeParsedOption(o, qi, oi, zh))
          .filter((x): x is ChoiceOption => Boolean(x));
        if (!options.length) continue;
        if (!options.some(o => o.recommended)) options[0].recommended = true;
        items.push({
          id: `q-${qi}`,
          prompt,
          multiSelect: Boolean(
            qObj.multiSelect ?? qObj.multi_select ?? /多选|multi[- ]?select|select all/i.test(prompt),
          ),
          options,
        });
      }
      if (items.length > 0) return items;
    } catch {
      // ignore malformed JSON fences
    }
  }
  return null;
}

function isOptionLikeHeading(text: string): boolean {
  return /^(?:方案\s*[A-Z0-9一二三四]|Option\s*[A-Z0-9]|策略|Approach|Choice)\b/i.test(text.trim());
}

function extractMarkdownMultiQuestions(lines: string[], zh: boolean): DecisionQuestionItem[] | null {
  const explicitHeaderRe = /^(?:#{2,4}\s*|\*{2})(?:问题|Question|Q)\s*([0-9一二三四五六七八九十]+)\s*[:：.)）]?\s*(.+?)\*{0,2}$/i;
  const numberedLineRe = /^(\d+)[.)、]\s+(.+)$/;

  type Section = { prompt: string; startLine: number; bodyLines: string[] };
  const explicitStarts: Array<{ lineIdx: number; prompt: string }> = [];
  let inFence = false;
  for (let i = 0; i < lines.length; i++) {
    const trimmed = lines[i].trim();
    if (trimmed.startsWith("```")) {
      inFence = !inFence;
      continue;
    }
    if (inFence) continue;
    const em = trimmed.match(explicitHeaderRe);
    if (em) {
      const prompt = stripInlineFormatting(em[2]);
      if (prompt) explicitStarts.push({ lineIdx: i, prompt });
    }
  }

  let sections: Section[] = [];
  if (explicitStarts.length >= 2) {
    sections = explicitStarts.map((s, idx) => ({
      prompt: s.prompt,
      startLine: s.lineIdx,
      bodyLines: lines.slice(s.lineIdx + 1, idx + 1 < explicitStarts.length ? explicitStarts[idx + 1].lineIdx : lines.length),
    }));
  } else {
    const numberedStarts: Array<{ lineIdx: number; prompt: string }> = [];
    inFence = false;
    for (let i = 0; i < lines.length; i++) {
      const raw = lines[i];
      if (/^\s+/.test(raw)) continue;
      const trimmed = raw.trim();
      if (trimmed.startsWith("```")) {
        inFence = !inFence;
        continue;
      }
      if (inFence) continue;
      const nm = trimmed.match(numberedLineRe);
      if (nm && !isOptionLikeHeading(nm[2])) {
        const prompt = stripInlineFormatting(nm[2]);
        if (prompt) numberedStarts.push({ lineIdx: i, prompt });
      }
    }
    if (numberedStarts.length >= 2) {
      const candidateSections: Section[] = numberedStarts.map((s, idx) => ({
        prompt: s.prompt,
        startLine: s.lineIdx,
        bodyLines: lines.slice(s.lineIdx + 1, idx + 1 < numberedStarts.length ? numberedStarts[idx + 1].lineIdx : lines.length),
      }));
      const looksLikeMultiQ =
        candidateSections.every(sec => /[?？]\s*$/.test(sec.prompt)) ||
        candidateSections.filter(sec => sec.bodyLines.some(l => /^\s*(?:[-*]|#{2,4}\s*|\|)/.test(l))).length >= 2;
      if (looksLikeMultiQ) {
        sections = candidateSections;
      }
    }
  }

  if (sections.length < 2) return null;

  return sections.map((sec, qi) => {
    const recNote = extractRecommendationNote(sec.bodyLines);
    let options = extractTableOptions(sec.bodyLines, recNote, zh, `q${qi}-opt`);
    if (!options.length) {
      options = extractSubOptionList(sec.bodyLines, recNote, zh, `q${qi}-opt`);
    }
    if (!options.length) {
      options = [
        {
          id: `q${qi}-opt-0`,
          shortKey: zh ? "方案 A" : "Option A",
          title: zh ? "是 / 按推荐方案执行" : "Yes / Follow proposed approach",
          summary: recNote || (zh ? "确认并按该建议路径推进" : "Confirm and proceed as proposed"),
          recommended: true,
        },
        {
          id: `q${qi}-opt-1`,
          shortKey: zh ? "方案 B" : "Option B",
          title: zh ? "否 / 暂不调整" : "No / Skip for now",
          summary: zh ? "保留现状或延后处理" : "Keep current behavior or defer",
          recommended: false,
        },
      ];
    }
    if (!options.some(o => o.recommended) && options.length > 0) {
      options[0].recommended = true;
    }
    return {
      id: `q-${qi}`,
      prompt: sec.prompt,
      multiSelect: /多选|multi[- ]?select|select all/i.test(sec.prompt),
      recommendationNote: recNote,
      options,
    };
  });
}

/**
 * 从 Agent 提问的 Markdown（支持多问题 JSON/分段提问、对比表格、分点列表或开放提问）中提取结构化方案选择卡数据，
 * 实现「自动结构化输出 + 逐题向导式选择卡」的产品体验。
 */
export function extractDecisionSpec(rawBody: string, lang: string): DecisionSpec {
  const zh = lang === "zh";
  const parsed = parseRelayTelemetry(rawBody);
  const md = parsed.cleanMarkdown;
  const lines = md.split(/\r?\n/);

  const title = parsed.headline || (zh ? "待确认技术方案" : "Pending Architecture Choice");
  const recommendationNote = extractRecommendationNote(lines);

  // Extract backtick file paths under impact/file bullets
  const impactFiles: string[] = [];
  for (const m of md.matchAll(/`((?:[\w.-]+\/)+[\w.*-]+)`/g)) {
    const p = m[1].trim();
    if (p && !impactFiles.includes(p)) impactFiles.push(p);
  }

  // 1. Structured JSON or explicit Multi-Question Markdown sections
  const jsonQuestions = extractStructuredJsonQuestions(md, zh);
  const multiQuestions = jsonQuestions ?? extractMarkdownMultiQuestions(lines, zh);
  if (multiQuestions && multiQuestions.length >= 1) {
    return {
      title,
      impactFiles: impactFiles.slice(0, 5),
      recommendationNote,
      options: multiQuestions[0].options,
      questions: multiQuestions,
      cleanContextMarkdown: md,
    };
  }

  // 2. Single-question Markdown comparison table -> bulleted options -> fallback presets
  let options = extractTableOptions(lines, recommendationNote, zh, "opt");
  if (!options.length) {
    options = extractSubOptionList(lines, recommendationNote, zh, "opt");
  }
  if (!options.length) {
    options.push(
      {
        id: "opt-0",
        shortKey: zh ? "方案 A" : "Option A",
        title: zh ? "批准建议方案并继续执行" : "Approve proposed approach & continue",
        summary: recommendationNote || (zh ? "按 Agent 当前分析的推荐路径落盘实现并补齐验证测试" : "Proceed with the agent's proposed implementation and verification"),
        recommended: true,
      },
      {
        id: "opt-1",
        shortKey: zh ? "方案 B" : "Option B",
        title: zh ? "仅生成最小改动或先补测试验证" : "Minimal conservative patch first",
        summary: zh ? "先控制影响半径，验证无回归后再扩大重构范围" : "Limit blast radius and verify tests before broader changes",
        recommended: false,
      },
    );
  }

  // Ensure at most one primary recommended flag if none was explicitly marked
  if (!options.some(o => o.recommended) && options.length > 0) {
    options[0].recommended = true;
  }

  const singleQuestion: DecisionQuestionItem = {
    id: "q-0",
    prompt: title,
    multiSelect: /多选|multi[- ]?select|select all/i.test(title),
    recommendationNote,
    options,
  };

  return {
    title,
    impactFiles: impactFiles.slice(0, 5),
    recommendationNote,
    options,
    questions: [singleQuestion],
    cleanContextMarkdown: md,
  };
}

export function buildXingyuOpenCommand(agent: string, room?: string, session?: string): string {
  const parts = ["xingyu open", agent.toLowerCase()];
  if (room) parts.push(`-r ${room}`);
  if (session && session !== "default") parts.push(`-s ${session}`);
  return parts.join(" ");
}

/** 聚合所有在线工作站、消息流、文件锁与待确认项，生成每个智能体的实时全景档案。 */
export function buildAgentFleet(
  data: Snapshot,
  activeRoom: string,
  maxHeadByRoom: Record<string, number>,
  zh: boolean,
): AgentProfile[] {
  const agentNames = new Set<string>();
  const presenceMap = new Map<string, AgentDevicePresence[]>();
  const activeMessages = data.messages.filter(m => !m.retracted && !m.rewind_event);

  for (const relay of data.online_relays) {
    if (activeRoom && !relay.rooms.includes(activeRoom)) continue;
    const entries = Object.entries(relay.rooms_meta ?? {}).filter(([k]) => !k.startsWith("_"));
    const metaRoom = (activeRoom && relay.rooms_meta?.[activeRoom] ? activeRoom : entries[0]?.[0]) || relay.rooms[0] || "";
    const meta = (metaRoom ? relay.rooms_meta?.[metaRoom] : undefined) || entries[0]?.[1];
    const isFresh = !meta?.head_ts || meta.head_ts >= (maxHeadByRoom[metaRoom] ?? 0) - 60;

    for (const rawAgent of relay.agents) {
      const a = rawAgent.toLowerCase();
      agentNames.add(a);
      const list = presenceMap.get(a) ?? [];
      list.push({
        nodeId: relay.node_id,
        rooms: relay.rooms,
        branch: meta?.branch,
        headSha: meta?.head_sha,
        dirtyFiles: meta?.dirty_files ?? 0,
        isFresh,
        safeMode: relay.safe_mode,
        worktreeMode: relay.worktree_mode,
        lastSeenAt: relay.last_seen_at,
        sessions: (meta?.sessions ?? []).filter(s => s.agent.toLowerCase() === a),
        runtime: relay.agent_states?.[a],
      });
      presenceMap.set(a, list);
    }
  }

  for (const msg of activeMessages) {
    if (msg.from_agent && msg.from_agent !== "human") agentNames.add(msg.from_agent.toLowerCase());
    for (const name of recipientNames(msg)) {
      if (name !== "human") agentNames.add(name.toLowerCase());
    }
  }
  for (const q of data.pending_decisions) {
    if (q.from_agent && q.from_agent !== "human") agentNames.add(q.from_agent.toLowerCase());
    for (const name of recipientNames(q)) {
      if (name !== "human") agentNames.add(name.toLowerCase());
    }
  }
  for (const lease of data.active_leases) {
    if (lease.holder_agent && lease.holder_agent !== "human") agentNames.add(lease.holder_agent.toLowerCase());
  }
  const liveByAgent = new Map<string, LiveAgentStream>();
  for (const st of data.live_streams ?? []) {
    if (!st.agent || st.phase === "done" || st.phase === "aborted") continue;
    if (activeRoom && st.room.toLowerCase() !== activeRoom.toLowerCase()) continue;
    const ag = st.agent.toLowerCase();
    agentNames.add(ag);
    const prev = liveByAgent.get(ag);
    if (!prev || Date.parse(st.updated_at || "") >= Date.parse(prev.updated_at || "")) {
      liveByAgent.set(ag, st);
    }
  }

  const profiles: AgentProfile[] = [];

  for (const agent of agentNames) {
    const devices = presenceMap.get(agent) ?? [];
    const isOnline = devices.length > 0;
    const heldLeases = data.active_leases.filter(l => l.holder_agent.toLowerCase() === agent);
    const openQuestion = data.pending_decisions.find(q => q.from_agent.toLowerCase() === agent);
    const liveStream = liveByAgent.get(agent);

    const relatedMsgs = activeMessages.filter(
      m => m.from_agent?.toLowerCase() === agent || recipientNames(m).some(name => name.toLowerCase() === agent),
    );
    const authoredMsgs = activeMessages.filter(m => m.from_agent?.toLowerCase() === agent);
    const latestMsg = relatedMsgs[0];
    const latestAuthored = authoredMsgs[0];
    const latestParsed = latestAuthored ? parseRelayTelemetry(latestAuthored.body) : undefined;
    const latestAnyParsed = latestMsg ? parseRelayTelemetry(latestMsg.body) : undefined;

    // Determine real-time operational state (strictly decoupled from historical message outcomes & stale test dispatches)
    const nowMs = Date.now();
    const hasRuntimeTelemetry = devices.some(d => d.runtime !== undefined);
    const mountedRooms = new Set(devices.flatMap(d => d.rooms.map(r => r.toLowerCase())));
    const anyBusy = devices.some(d => d.runtime?.busy === true);
    const allDegraded = isOnline && !devices.some(d => (d.runtime?.health ?? "ready") === "ready");
    const degradedDevice = devices.find(d => d.runtime?.health === "degraded");
    const qaOnly = isOnline && devices.some(d => d.runtime?.mode === "qa_only");
    const activeTasks = Math.max(
      devices.reduce((acc, d) => acc + (d.runtime?.active_tasks ?? 0), 0),
      liveStream ? 1 : 0,
    );

    const activeAssignment = relatedMsgs.find(m => {
      if (!recipientNames(m).some(name => name.toLowerCase() === agent)) return false;
      const msgRoom = m.room.toLowerCase();
      if (mountedRooms.size > 0 && !mountedRooms.has(msgRoom)) return false;

      const msgTs = Date.parse(m.at);
      if (Number.isNaN(msgTs)) return false;
      const ageMs = nowMs - msgTs;
      if (ageMs < -30_000) return false;

      if (hasRuntimeTelemetry && !anyBusy) {
        // Relay heartbeats live busy state directly; only allow a brief 90s startup grace for brand-new open/queued dispatches.
        if (ageMs > 90_000) return false;
        const isPendingStatus =
          (m.kind === "dispatch" && (m.status === "open" || m.status === "queued")) ||
          (m.kind === "handoff" && m.status === "open");
        if (!isPendingStatus) return false;
      } else {
        if (ageMs > 10 * 60_000) return false;
        const isPendingStatus =
          (m.kind === "dispatch" && (m.status === "open" || m.status === "claimed" || m.status === "queued")) ||
          (m.kind === "handoff" && m.status === "open");
        if (!isPendingStatus) return false;
      }

      const msgSess = (m.session || "default").toLowerCase();
      const alreadyReplied = authoredMsgs.some(a => {
        if (a.room.toLowerCase() !== msgRoom) return false;
        if ((a.session || "default").toLowerCase() !== msgSess) return false;
        const replyTs = Date.parse(a.at);
        return !Number.isNaN(replyTs) && replyTs >= msgTs;
      });
      return !alreadyReplied;
    });
    const hasActiveDispatch = Boolean(activeAssignment);

    let state: AgentRunState = "offline";
    if (openQuestion) {
      state = "awaiting_input";
    } else if (liveStream || anyBusy || (isOnline && (hasActiveDispatch || heldLeases.length > 0))) {
      state = "working";
    } else if (!isOnline) {
      state = "offline";
    } else if (allDegraded) {
      state = "degraded";
    } else {
      state = "standby";
    }

    const activeRoomForAgent =
      liveStream?.room ||
      openQuestion?.room ||
      latestMsg?.room ||
      heldLeases[0]?.room ||
      activeRoom ||
      devices[0]?.rooms[0];

    const liveSessionFromNode = devices.flatMap(d => d.sessions)[0];
    const activeSession =
      liveStream?.session ||
      openQuestion?.session ||
      latestMsg?.session ||
      latestAnyParsed?.session ||
      undefined;

    const activeTitle =
      openQuestion?.session_title ||
      latestMsg?.session_title ||
      latestAnyParsed?.title ||
      liveSessionFromNode?.title ||
      latestAnyParsed?.headline;

    const latestHealthyMsg = authoredMsgs.find(m => parseRelayTelemetry(m.body).ok !== false);
    const latestHealthyParsed = latestHealthyMsg ? parseRelayTelemetry(latestHealthyMsg.body) : undefined;

    let currentHeadline: string;
    if (openQuestion) {
      const qParsed = parseRelayTelemetry(openQuestion.body);
      currentHeadline = (zh ? "等待确认：" : "Awaiting choice: ") + (qParsed.headline || qParsed.plainPreview.slice(0, 48));
    } else if (liveStream) {
      currentHeadline = `${liveStream.current_action} (${liveStream.elapsed_s.toFixed(0)}s)`;
    } else if (anyBusy) {
      currentHeadline = activeTitle || (zh ? "本地进程执行中" : "Running locally");
    } else if (hasActiveDispatch && isOnline) {
      const dParsed = activeAssignment ? parseRelayTelemetry(activeAssignment.body) : undefined;
      currentHeadline = activeTitle || dParsed?.headline || dParsed?.plainPreview.slice(0, 56) || (zh ? "正在隔离工作区执行任务" : "Executing task in worktree");
    } else if (heldLeases.length > 0 && isOnline) {
      currentHeadline = heldLeases[0].note || `${zh ? "正在编辑 " : "Editing "}${heldLeases[0].resource_key}`;
    } else if (!isOnline) {
      currentHeadline = zh ? "当前设备离线" : "Device offline";
    } else if (allDegraded) {
      currentHeadline = `${zh ? "接入异常：" : "Degraded: "}${degradedDevice?.runtime?.reason || (zh ? "本地探活失败" : "probe failed")}`;
    } else if (qaOnly && (!latestHealthyParsed || latestParsed?.ok === false)) {
      currentHeadline = zh ? "在线待命 · 仅问答模式" : "Online · Q&A only";
    } else if (latestHealthyParsed && latestHealthyMsg) {
      const actionPrefix =
        latestHealthyMsg.kind === "decision"
          ? zh ? "决策：" : "Decided: "
          : latestHealthyMsg.kind === "question"
            ? zh ? "开题：" : "Proposed: "
            : zh ? "回复：" : "Reply: ";
      const snippet = latestHealthyParsed.headline || latestHealthyParsed.plainPreview.slice(0, 50);
      currentHeadline = snippet ? `${actionPrefix}${snippet}` : actionPrefix;
    } else if (liveSessionFromNode?.title) {
      currentHeadline = liveSessionFromNode.title;
    } else {
      currentHeadline = qaOnly
        ? (zh ? "在线待命 · 仅问答模式" : "Online · Q&A only")
        : (zh ? "终端在线待命，随时可指派任务" : "Online & ready for dispatch");
    }

    let filesTouched = heldLeases.length;
    let completed = 0;
    let recentDiff: WorktreeDiff | undefined;
    for (const m of authoredMsgs) {
      const p = parseRelayTelemetry(m.body);
      if (p.ok !== false && (m.kind === "result" || m.status === "done")) completed += 1;
      if (p.diff) {
        if (!recentDiff) recentDiff = p.diff;
        filesTouched += p.diff.filesChanged;
      }
    }

    const latestSid = latestParsed?.sid || liveSessionFromNode?.id;
    const latestBranch = latestParsed?.branch || devices[0]?.branch;
    const latestModel = liveStream?.model || latestAuthored?.model || latestParsed?.model || activeAssignment?.model;
    const latestCommit = relatedMsgs.find(m => m.git_commit)?.git_commit || devices[0]?.headSha;

    profiles.push({
      agent,
      state,
      isOnline,
      qaOnly,
      degradedReason: allDegraded ? degradedDevice?.runtime?.reason : undefined,
      activeTasks,
      devices,
      primaryNode: liveStream?.node_id || devices.find(d => d.runtime?.busy)?.nodeId || devices[0]?.nodeId,
      activeRoom: activeRoomForAgent,
      activeSession,
      activeTitle,
      currentHeadline,
      latestModel,
      latestDuration: liveStream ? `${liveStream.elapsed_s.toFixed(1)}s` : latestParsed?.duration,
      latestBranch,
      latestCommit,
      latestSid,
      latestMode: latestParsed?.mode,
      latestAt: liveStream?.updated_at || latestMsg?.at || devices[0]?.lastSeenAt,
      heldLeases,
      openQuestion,
      liveStream,
      recentDiff,
      resumeCommand: buildXingyuOpenCommand(agent, activeRoomForAgent, activeSession),
      stats: {
        messages: relatedMsgs.length,
        completed,
        filesTouched,
      },
    });
  }

  const stateRank: Record<AgentRunState, number> = {
    awaiting_input: 0,
    working: 1,
    degraded: 2,
    standby: 3,
    offline: 4,
  };

  return profiles.sort((a, b) => stateRank[a.state] - stateRank[b.state] || a.agent.localeCompare(b.agent));
}

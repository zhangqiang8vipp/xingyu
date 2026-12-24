import { useCallback, useEffect, useMemo, useState } from "react";
import { Icon } from "../icons";
import { SelectMenu } from "../ui-kit";
import { postMessage, type Post, type Question, type Relay, type Translate } from "./api";
import {
  extractDecisionSpec,
  parseRelayTelemetry,
  type DecisionQuestionItem,
  type DecisionSpec,
} from "./protocol";

type Props = {
  question: Question;
  relays: Relay[];
  lang: string;
  t: Translate;
  canPost: boolean;
  demo?: boolean;
  offline?: boolean;
  enableHotkeys?: boolean;
  onSwitchFreePrompt?: () => void;
  onResolved: (room: string, decisionPost: Post, wakeupPost?: Post, warning?: string) => void;
};

type QuestionAnswer = {
  selectedIds: string[];
  note: string;
};

function buildInitialAnswers(spec: DecisionSpec): Record<string, QuestionAnswer> {
  if (spec.questions.length <= 1) {
    const q = spec.questions[0];
    const def = q?.options.find(o => o.recommended)?.id ?? q?.options[0]?.id ?? "custom";
    return q ? { [q.id]: { selectedIds: [def], note: "" } } : {};
  }
  const map: Record<string, QuestionAnswer> = {};
  for (const q of spec.questions) {
    map[q.id] = { selectedIds: [], note: "" };
  }
  return map;
}

function isQuestionAnswered(q: DecisionQuestionItem, ans?: QuestionAnswer): boolean {
  if (!ans || ans.selectedIds.length === 0) return false;
  if (ans.selectedIds.includes("custom") && !ans.note.trim()) return false;
  return Boolean(q.id);
}

function describeQuestionAnswer(q: DecisionQuestionItem, ans: QuestionAnswer | undefined, zh: boolean): string {
  if (!ans) return "";
  const picked = ans.selectedIds
    .filter(id => id !== "custom")
    .map(id => q.options.find(o => o.id === id)?.title)
    .filter((x): x is string => Boolean(x));
  if (ans.selectedIds.includes("custom") && ans.note.trim()) {
    picked.push(`${zh ? "自定义" : "Custom"}：${ans.note.trim()}`);
  }
  return picked.join(" + ");
}

/**
 * Claude Code AskUserQuestion / Zed 风格原位多题向导选择栏：
 * - 单题支持 1-3 秒选、Enter 一键确认；
 * - Agent 一次提出多个问题时，展示逐题进度条，选中后点「下一题」，全部选完才解锁「确认全部并继续」。
 */
export default function ChoiceCard({
  question,
  relays,
  lang,
  t,
  canPost,
  demo,
  offline,
  enableHotkeys = false,
  onSwitchFreePrompt,
  onResolved,
}: Props) {
  const zh = lang === "zh";
  const spec = useMemo(() => extractDecisionSpec(question.body, lang), [question.body, lang]);
  const telemetry = useMemo(() => parseRelayTelemetry(question.body), [question.body]);

  const syncKey = `${question.id}:${spec.questions.map(q => q.id).join(",")}`;
  const [prevSyncKey, setPrevSyncKey] = useState(syncKey);
  const [stepIdx, setStepIdx] = useState(0);
  const [answers, setAnswers] = useState<Record<string, QuestionAnswer>>(() => buildInitialAnswers(spec));
  const [autoWake, setAutoWake] = useState(true);
  const [chosenNode, setChosenNode] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  if (prevSyncKey !== syncKey) {
    setPrevSyncKey(syncKey);
    setStepIdx(0);
    setAnswers(buildInitialAnswers(spec));
    setError("");
  }

  const totalQuestions = spec.questions.length;
  const isMultiQuestion = totalQuestions > 1;
  const safeStepIdx = Math.min(stepIdx, Math.max(0, totalQuestions - 1));
  const currentQuestion = spec.questions[safeStepIdx] ?? spec.questions[0];
  const currentAnswer = answers[currentQuestion.id] ?? { selectedIds: [], note: "" };
  const isLastStep = safeStepIdx >= totalQuestions - 1;

  const answeredCount = spec.questions.filter(q => isQuestionAnswered(q, answers[q.id])).length;
  const currentAnswered = isQuestionAnswered(currentQuestion, currentAnswer);
  const allAnswered = answeredCount === totalQuestions;
  const firstUnansweredIdx = spec.questions.findIndex(q => !isQuestionAnswered(q, answers[q.id]));

  const toggleOption = useCallback(
    (q: DecisionQuestionItem, optionId: string) => {
      setAnswers(prev => {
        const cur = prev[q.id] ?? { selectedIds: [], note: "" };
        let nextIds: string[];
        if (q.multiSelect) {
          nextIds = cur.selectedIds.includes(optionId)
            ? cur.selectedIds.filter(id => id !== optionId)
            : [...cur.selectedIds, optionId];
        } else {
          nextIds = [optionId];
        }
        return { ...prev, [q.id]: { ...cur, selectedIds: nextIds } };
      });
    },
    [],
  );

  const setQuestionNote = useCallback((qId: string, nextNote: string) => {
    setAnswers(prev => {
      const cur = prev[qId] ?? { selectedIds: [], note: "" };
      return { ...prev, [qId]: { ...cur, note: nextNote } };
    });
  }, []);

  const candidateNodes = useMemo(
    () =>
      relays.filter(
        n =>
          n.rooms.includes(question.room) &&
          n.agents.some(a => a.toLowerCase() === question.from_agent.toLowerCase()),
      ),
    [relays, question.room, question.from_agent],
  );

  const effectiveNode = chosenNode || candidateNodes[0]?.node_id || "";
  const isCustomSelected = currentAnswer.selectedIds.includes("custom");
  const isCustomOnly = isCustomSelected && currentAnswer.selectedIds.length === 1;

  const rejectedList = useMemo(() => {
    const rejected: string[] = [];
    for (const q of spec.questions) {
      const ans = answers[q.id];
      const selected = new Set(ans?.selectedIds ?? []);
      const prefix = isMultiQuestion ? `${q.prompt}: ` : "";
      for (const opt of q.options) {
        if (!selected.has(opt.id)) {
          rejected.push(`${prefix}${opt.title}`);
        }
      }
    }
    return rejected;
  }, [answers, isMultiQuestion, spec.questions]);

  const composedReply = useMemo(() => {
    if (!allAnswered) return "";
    if (!isMultiQuestion) {
      const q = spec.questions[0];
      const ans = answers[q.id] ?? { selectedIds: [], note: "" };
      const customOnly = ans.selectedIds.includes("custom") && ans.selectedIds.length === 1;
      if (customOnly) return ans.note.trim();
      const label = describeQuestionAnswer(q, ans, zh);
      if (!label) return ans.note.trim();
      const base = zh
        ? `确认采用 **${label}**。请按此方案继续推进实现并补齐验证测试。`
        : `Confirmed **${label}**. Proceed with implementation and verification tests.`;
      const noteText = !ans.selectedIds.includes("custom") ? ans.note.trim() : "";
      return noteText ? `${base}\n\n${zh ? "补充要求：" : "Additional notes: "}${noteText}` : base;
    }

    const lines = spec.questions.map((q, qi) => {
      const ans = answers[q.id];
      const pickedText = describeQuestionAnswer(q, ans, zh);
      const extraNote =
        ans?.note.trim() && !ans.selectedIds.includes("custom")
          ? `（${zh ? "备注：" : "Note: "}${ans.note.trim()}）`
          : "";
      return `${qi + 1}. **${q.prompt}** → **${pickedText}**${extraNote}`;
    });
    return (zh ? "已确认全部问题选择：\n\n" : "Confirmed answers for all questions:\n\n") + lines.join("\n");
  }, [allAnswered, answers, isMultiQuestion, spec.questions, zh]);

  const submitDisabled = busy || Boolean(offline) || !canPost || !allAnswered || !composedReply.trim();

  async function submitChoice() {
    if (submitDisabled) return;
    setBusy(true);
    setError("");
    try {
      const sessionSlug = question.session || telemetry.session;
      const decisionPost: Post = {
        room: question.room,
        kind: "decision",
        body: composedReply,
        session: sessionSlug,
        session_title: question.session_title || telemetry.title,
        reply_to_id: question.id,
        to_agent: question.from_agent,
        ...(rejectedList.length ? { rejected_alternatives: rejectedList } : {}),
      };

      let wakeupPost: Post | undefined;
      if (autoWake && effectiveNode) {
        wakeupPost = {
          room: question.room,
          kind: "dispatch",
          body: composedReply,
          session: sessionSlug,
          session_title: question.session_title || telemetry.title,
          target_node: effectiveNode,
          to_agent: question.from_agent,
          reply_to_id: question.id,
          auto_attach: true,
          confirm_stale: true,
          ...(telemetry.sid ? { native_session_id: telemetry.sid } : {}),
        };
      }

      let warning: string | undefined;
      if (!demo) {
        const res = await postMessage(decisionPost);
        warning = res.warning;
        if (wakeupPost) {
          const wakeRes = await postMessage(wakeupPost);
          warning = wakeRes.warning || warning;
        }
      }
      onResolved(question.room, decisionPost, wakeupPost, warning);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }

  // Zed / Claude Code style numeric hotkeys (1, 2, 3...) for the active question
  useEffect(() => {
    if (!enableHotkeys) return;
    function onKey(e: KeyboardEvent) {
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag === "INPUT" || tag === "TEXTAREA" || e.metaKey || e.ctrlKey || e.altKey) return;
      const idx = Number(e.key) - 1;
      if (idx >= 0 && idx < currentQuestion.options.length) {
        e.preventDefault();
        toggleOption(currentQuestion, currentQuestion.options[idx].id);
      } else if (idx === currentQuestion.options.length) {
        e.preventDefault();
        toggleOption(currentQuestion, "custom");
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [currentQuestion, enableHotkeys, toggleOption]);

  return (
    <section
      className="rm-choice-bar"
      role="region"
      aria-label={t("待确认提醒", "Pending review")}
    >
      <form
        className="rm-choice-form"
        onSubmit={e => {
          e.preventDefault();
          if (isMultiQuestion && !isLastStep) {
            if (currentAnswered) setStepIdx(i => Math.min(totalQuestions - 1, i + 1));
            return;
          }
          void submitChoice();
        }}
        onKeyDown={e => {
          if ((e.ctrlKey || e.metaKey) && e.key === "Enter") {
            e.preventDefault();
            if (isMultiQuestion && !isLastStep) {
              if (currentAnswered) setStepIdx(i => Math.min(totalQuestions - 1, i + 1));
              return;
            }
            void submitChoice();
          }
        }}
      >
        {/* Slim Header */}
        <div className="rm-choice-top">
          <div className="rm-tags" style={{ gap: 7 }}>
            <span className="rm-dot is-warn" />
            <strong className="rm-choice-prompt">
              @{question.from_agent}
              {question.to_agent ? ` → @${question.to_agent}` : ""}{" "}
              {isMultiQuestion
                ? t(`提出 ${totalQuestions} 个问题待确认`, `asks ${totalQuestions} questions`)
                : t("等待方案选择", "awaiting choice")}
            </strong>
            <span className="rm-kbd-hint">1-{currentQuestion.options.length + 1}</span>
          </div>

          <div className="rm-tags" style={{ gap: 8 }}>
            {candidateNodes.length > 0 && (
              <label className="rm-wake-toggle">
                <input
                  type="checkbox"
                  checked={autoWake}
                  onChange={e => setAutoWake(e.target.checked)}
                />
                <span>{t("确认后唤醒", "Wake")}</span>
              </label>
            )}
            {autoWake && candidateNodes.length > 1 ? (
              <SelectMenu
                ariaLabel={t("唤醒目标设备", "Target device")}
                variant="compact"
                value={effectiveNode}
                options={candidateNodes.map(n => ({ value: n.node_id, label: n.node_id }))}
                onChange={setChosenNode}
              />
            ) : autoWake && effectiveNode ? (
              <span className="rm-quiet-mono">{effectiveNode}</span>
            ) : null}
            {onSwitchFreePrompt && (
              <button type="button" className="rm-text-btn" onClick={onSwitchFreePrompt}>
                {t("自由指令", "Free prompt")}
              </button>
            )}
          </div>
        </div>

        {/* Multi-Question Stepper Navigation Bar */}
        {isMultiQuestion && (
          <div className="rm-choice-stepper">
            <div className="rm-choice-step-pills" role="tablist" aria-label={t("问题进度", "Question progress")}>
              {spec.questions.map((q, qi) => {
                const done = isQuestionAnswered(q, answers[q.id]);
                const active = qi === safeStepIdx;
                const pickedSummary = done ? describeQuestionAnswer(q, answers[q.id], zh) : "";
                return (
                  <button
                    key={q.id}
                    type="button"
                    role="tab"
                    aria-selected={active}
                    className={`rm-step-pill${active ? " is-current" : ""}${done ? " is-answered" : ""}`}
                    onClick={() => setStepIdx(qi)}
                    title={`${qi + 1}. ${q.prompt}${pickedSummary ? ` → ${pickedSummary}` : ""}`}
                  >
                    <span>{qi + 1}</span>
                    {done && <b>✓</b>}
                  </button>
                );
              })}
            </div>
            <span className="rm-choice-progress">
              {t(`第 ${safeStepIdx + 1}/${totalQuestions} 题 · 已选 ${answeredCount}/${totalQuestions}`, `Q${safeStepIdx + 1}/${totalQuestions} · ${answeredCount}/${totalQuestions} answered`)}
            </span>
          </div>
        )}

        {/* Active Question Prompt Title */}
        {(isMultiQuestion || currentQuestion.multiSelect) && (
          <div className="rm-choice-q-title">
            <strong>
              {isMultiQuestion ? `${safeStepIdx + 1}. ` : ""}
              {currentQuestion.prompt}
            </strong>
            {currentQuestion.multiSelect && (
              <span className="rm-rec-tag">{t("可多选", "Multi-select")}</span>
            )}
          </div>
        )}

        {/* Compact Numbered Option Rows */}
        <div
          className="rm-choice-rows"
          role={currentQuestion.multiSelect ? "group" : "radiogroup"}
          aria-label={currentQuestion.prompt}
        >
          {currentQuestion.options.map((opt, idx) => {
            const active = currentAnswer.selectedIds.includes(opt.id);
            return (
              <button
                key={opt.id}
                type="button"
                role={currentQuestion.multiSelect ? "checkbox" : "radio"}
                aria-checked={active}
                className={active ? "rm-choice-row is-selected" : "rm-choice-row"}
                onClick={() => toggleOption(currentQuestion, opt.id)}
              >
                <kbd className="rm-choice-key">{idx + 1}</kbd>
                <div className="rm-choice-main">
                  <strong>{opt.title}</strong>
                  {opt.recommended && <span className="rm-rec-tag">{t("推荐", "Recommended")}</span>}
                  {opt.summary && <span className="rm-choice-desc">— {opt.summary}</span>}
                </div>
                <span
                  className={currentQuestion.multiSelect ? "rm-check-box" : "rm-radio-dot"}
                  aria-hidden="true"
                />
              </button>
            );
          })}

          <button
            type="button"
            role={currentQuestion.multiSelect ? "checkbox" : "radio"}
            aria-checked={isCustomSelected}
            className={isCustomSelected ? "rm-choice-row is-selected" : "rm-choice-row"}
            onClick={() => toggleOption(currentQuestion, "custom")}
          >
            <kbd className="rm-choice-key">{currentQuestion.options.length + 1}</kbd>
            <div className="rm-choice-main">
              <strong>{t("自定义方案", "Custom instruction")}</strong>
              <span className="rm-choice-desc">
                — {t("不采用预设项，按下方输入的具体要求执行", "Override presets with custom instructions below")}
              </span>
            </div>
            <span
              className={currentQuestion.multiSelect ? "rm-check-box" : "rm-radio-dot"}
              aria-hidden="true"
            />
          </button>
        </div>

        {/* All-Questions Answer Summary Preview before final confirm */}
        {isMultiQuestion && isLastStep && allAnswered && (
          <div className="rm-choice-summary" aria-label={t("已选答案总览", "Selected answers summary")}>
            {spec.questions.map((q, qi) => (
              <button
                key={q.id}
                type="button"
                className="rm-choice-summary-item"
                onClick={() => setStepIdx(qi)}
                title={`${q.prompt}: ${describeQuestionAnswer(q, answers[q.id], zh)}`}
              >
                <b>Q{qi + 1}</b>
                <span>{describeQuestionAnswer(q, answers[q.id], zh)}</span>
              </button>
            ))}
          </div>
        )}

        {/* Per-Question Supplement Input + Stepped Next / Submit Controls */}
        <div className="rm-choice-input-row">
          <input
            className="rm-inline-input"
            value={currentAnswer.note}
            required={isCustomOnly}
            onChange={e => setQuestionNote(currentQuestion.id, e.target.value)}
            placeholder={
              isCustomSelected
                ? t("输入本题的自定义回答与约束…", "Type custom answer for this question…")
                : t("补充本题额外说明（可选）…", "Optional note for this question…")
            }
            aria-label={t("补充决策说明", "Additional decision notes")}
          />

          <div className="rm-choice-nav-actions">
            {isMultiQuestion && safeStepIdx > 0 && (
              <button
                type="button"
                className="rm-act-btn"
                onClick={() => setStepIdx(i => Math.max(0, i - 1))}
              >
                ← {t("上一题", "Back")}
              </button>
            )}

            {isMultiQuestion && !isLastStep ? (
              <button
                type="button"
                className="st-btn st-primary rm-confirm-btn"
                disabled={!currentAnswered}
                onClick={() => setStepIdx(i => Math.min(totalQuestions - 1, i + 1))}
              >
                {t("下一题 →", "Next →")}
              </button>
            ) : isMultiQuestion && !allAnswered ? (
              <button
                type="button"
                className="rm-act-btn is-primary"
                onClick={() => firstUnansweredIdx >= 0 && setStepIdx(firstUnansweredIdx)}
              >
                {t(`还有 ${totalQuestions - answeredCount} 题未选 →`, `${totalQuestions - answeredCount} left →`)}
              </button>
            ) : (
              <button type="submit" className="st-btn st-primary rm-confirm-btn" disabled={submitDisabled}>
                <Icon name="check" size={14} />
                {busy
                  ? t("提交中…", "Sending…")
                  : isMultiQuestion
                    ? t(`确认全部并继续 (${answeredCount}/${totalQuestions})`, `Confirm all (${answeredCount}/${totalQuestions})`)
                    : t("确认并继续", "Confirm & continue")}
              </button>
            )}
          </div>
        </div>

        {error && <p className="rm-inline-err" role="alert">{error}</p>}
      </form>
    </section>
  );
}

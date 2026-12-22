import { useEffect, useRef, useState } from "react";
import { deleteRoom, type RoomProjectSummary, type Translate } from "./api";

type Props = {
  room: string;
  project?: RoomProjectSummary | null;
  t: Translate;
  onCancel: () => void;
  onDeleted: (summary: { deleteKnowledge: boolean; deletedSpaces: number; deletedDocuments: number }) => void;
};

/**
 * 删除项目（房间）的三段式确认：
 * 1. 首次确认 → 2. 二次确认（可勾选「同时删除知识空间」）→
 * 3. 勾选知识空间后，必须输入完整项目名才允许永久删除。
 */
export default function DeleteRoomDialog({ room, project, t, onCancel, onDeleted }: Props) {
  const [step, setStep] = useState<1 | 2 | 3>(1);
  const [alsoKnowledge, setAlsoKnowledge] = useState(false);
  const [confirmText, setConfirmText] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);

  const spaceCount = project?.space_count ?? 0;
  const docCount = project?.document_count ?? 0;
  const canDeleteKnowledge = Boolean(project && spaceCount > 0);
  const projectNames = (project?.spaces ?? []).filter(item => !item.is_log && item.name).map(item => item.name);
  const knowledgeLabel = projectNames.length > 0 ? projectNames.join("、") : (project?.workspace_name || room);
  const confirmOk = confirmText.trim() === room;

  useEffect(() => {
    if (step === 3) requestAnimationFrame(() => inputRef.current?.focus());
  }, [step]);

  useEffect(() => {
    function onKeyDown(e: KeyboardEvent) {
      if (e.key === "Escape" && !busy) {
        e.preventDefault();
        onCancel();
      }
    }
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [busy, onCancel]);

  async function runDelete(withKnowledge: boolean) {
    setBusy(true);
    setError("");
    try {
      const res = await deleteRoom(room, { deleteKnowledge: withKnowledge, confirmName: withKnowledge ? confirmText.trim() : "" });
      onDeleted({ deleteKnowledge: withKnowledge, deletedSpaces: res.deleted_spaces ?? 0, deletedDocuments: res.deleted_documents ?? 0 });
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setBusy(false);
    }
  }

  return (
    <div className="rm-modal-backdrop" role="dialog" aria-modal="true" aria-labelledby="rm-delete-title" onClick={() => !busy && onCancel()}>
      <div className="rm-delete-dialog" onClick={e => e.stopPropagation()}>
        <header className="rm-delete-head">
          <div>
            <span className="rm-delete-step">{t(`第 ${step} / 3 步`, `Step ${step} of 3`)}</span>
            <h3 id="rm-delete-title">
              {step === 1 && t(`删除项目 #${room}？`, `Delete project #${room}?`)}
              {step === 2 && t("再次确认删除", "Confirm deletion again")}
              {step === 3 && t("输入项目名称以确认", "Type the project name to confirm")}
            </h3>
          </div>
          <button type="button" className="rm-text-btn" disabled={busy} onClick={onCancel} aria-label={t("关闭", "Close")}>
            ✕
          </button>
        </header>

        {step === 1 && (
          <div className="rm-delete-body">
            <p>
              {t(
                "将永久删除该项目的作战室消息、文件锁、成员绑定与本地项目映射，删除后无法恢复。",
                "This permanently removes the project's war-room messages, leases, member bindings and local mapping. This cannot be undone.",
              )}
            </p>
            <div className="rm-delete-actions">
              <button type="button" className="rm-text-btn" disabled={busy} onClick={onCancel}>
                {t("取消", "Cancel")}
              </button>
              <button type="button" className="rm-danger-btn" onClick={() => setStep(2)}>
                {t("继续删除", "Continue")}
              </button>
            </div>
          </div>
        )}

        {step === 2 && (
          <div className="rm-delete-body">
            <p>
              {t(
                `即将删除项目 #${room}，请再次确认。`,
                `Project #${room} is about to be deleted. Please confirm again.`,
              )}
            </p>
            <label className={canDeleteKnowledge ? "rm-delete-check" : "rm-delete-check is-disabled"}>
              <input
                type="checkbox"
                checked={alsoKnowledge && canDeleteKnowledge}
                disabled={!canDeleteKnowledge || busy}
                onChange={e => setAlsoKnowledge(e.target.checked)}
              />
              <span>
                {canDeleteKnowledge
                  ? t(
                      `同时删除知识空间「${knowledgeLabel}」（${spaceCount} 个空间 · ${docCount} 篇文档，含自动记录子空间）`,
                      `Also delete knowledge spaces "${knowledgeLabel}" (${spaceCount} spaces · ${docCount} docs, incl. auto-log subspaces)`,
                    )
                  : t("同时删除知识空间（未找到该项目的知识空间）", "Also delete knowledge spaces (none found for this project)")}
                {canDeleteKnowledge && (
                  <small>{t("勾选后需在下一步输入完整项目名才允许删除。", "You will need to type the full project name in the next step.")}</small>
                )}
              </span>
            </label>
            {error && <div className="rm-delete-error" role="alert">{error}</div>}
            <div className="rm-delete-actions">
              <button type="button" className="rm-text-btn" disabled={busy} onClick={() => setStep(1)}>
                {t("返回", "Back")}
              </button>
              {alsoKnowledge && canDeleteKnowledge ? (
                <button type="button" className="rm-danger-btn" disabled={busy} onClick={() => setStep(3)}>
                  {t("下一步：输入项目名确认", "Next: type project name")}
                </button>
              ) : (
                <button type="button" className="rm-danger-btn" disabled={busy} onClick={() => void runDelete(false)}>
                  {busy ? t("正在删除…", "Deleting…") : t("确认删除", "Delete project")}
                </button>
              )}
            </div>
          </div>
        )}

        {step === 3 && (
          <div className="rm-delete-body">
            <p>
              {t(
                `此操作将永久删除项目 #${room} 及知识空间「${knowledgeLabel}」（${spaceCount} 个空间 · ${docCount} 篇文档），并清空检索索引，不可恢复。请输入完整项目名以确认：`,
                `This permanently deletes project #${room} and its knowledge spaces "${knowledgeLabel}" (${spaceCount} spaces · ${docCount} docs), and clears search indexes. Type the full project name to confirm:`,
              )}
            </p>
            <code className="rm-delete-target">{room}</code>
            <input
              ref={inputRef}
              className="rm-delete-input"
              type="text"
              value={confirmText}
              disabled={busy}
              placeholder={t(`输入 ${room}`, `Type ${room}`)}
              onChange={e => setConfirmText(e.target.value)}
              onKeyDown={e => {
                if (e.key === "Enter" && confirmOk && !busy) void runDelete(true);
              }}
            />
            {error && <div className="rm-delete-error" role="alert">{error}</div>}
            <div className="rm-delete-actions">
              <button type="button" className="rm-text-btn" disabled={busy} onClick={() => setStep(2)}>
                {t("返回", "Back")}
              </button>
              <button
                type="button"
                className="rm-danger-btn"
                disabled={!confirmOk || busy}
                onClick={() => void runDelete(true)}
              >
                {busy ? t("正在删除…", "Deleting…") : t("永久删除项目与知识空间", "Permanently delete")}
              </button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
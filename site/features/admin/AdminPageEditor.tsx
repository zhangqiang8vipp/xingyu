"use client";

import { FormEvent, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Group, Panel, Separator } from "react-resizable-panels";
import MarkdownEditor, { type EditorDisplayMode, type MarkdownEditorHandle } from "./editor/MarkdownEditor";
import type { SiteSettingsForm } from "./AdminSettingsPanel";
import FrontstagePreviewPane, { type FrontstagePreviewHandle } from "./FrontstagePreviewPane";
import { readApiJson } from "@/app/api-response";
import { useUnsavedAdminForm } from "./useUnsavedAdminForm";
import SaveState, { type SavePhase } from "../ui/SaveState";

export type EditablePage = {
  slug: string;
  eyebrow: string;
  title: string;
  excerpt: string;
  content: string;
};

function splitTitle(title: string) {
  const index = Math.max(title.indexOf("，"), title.indexOf(","));
  return index >= 0 ? [title.slice(0, index + 1), title.slice(index + 1)] : [title, ""];
}

export default function AdminPageEditor({
  initial,
  settings,
  kind,
  label,
  readOnly = false,
  onSaved,
}: {
  initial: EditablePage;
  settings: SiteSettingsForm;
  kind: "about" | "connect";
  label: string;
  readOnly?: boolean;
  onSaved: (page: EditablePage) => void;
}) {
  const [form, setForm] = useState(initial);
  const [saved, setSaved] = useState(initial);
  const [saving, setSaving] = useState(false);
  const [saveFailed, setSaveFailed] = useState(false);
  const [message, setMessage] = useState("");
  const [savedAt, setSavedAt] = useState<Date | null>(null);
  const [editorMode, setEditorMode] = useState<EditorDisplayMode>("live");
  const [syncScroll, setSyncScroll] = useState(true);
  const [mobileTab, setMobileTab] = useState<"edit" | "preview">("edit");

  const formRef = useRef<HTMLFormElement>(null);
  const editorRef = useRef<MarkdownEditorHandle | null>(null);
  const previewRef = useRef<FrontstagePreviewHandle | null>(null);

  const dirty = JSON.stringify(form) !== JSON.stringify(saved);
  const savePhase: SavePhase = saving ? "saving" : dirty && saveFailed ? "error" : dirty ? "dirty" : "saved";
  useUnsavedAdminForm(dirty);

  useEffect(() => {
    const onSaveShortcut = (event: KeyboardEvent) => {
      if (!(event.metaKey || event.ctrlKey) || event.key.toLowerCase() !== "s" || event.altKey || event.shiftKey) return;
      event.preventDefault();
      if (!readOnly && !saving && dirty) formRef.current?.requestSubmit();
    };
    window.addEventListener("keydown", onSaveShortcut);
    return () => window.removeEventListener("keydown", onSaveShortcut);
  }, [readOnly, saving, dirty]);

  const focusFieldFromPreview = useCallback((previewField: string) => {
    const map: Record<string, string> = {
      eyebrow: "eyebrow",
      title: "title",
      titleLead: "title",
      titleTail: "title",
      excerpt: "excerpt",
    };
    const key = map[previewField];
    if (!key) return;
    const input = formRef.current?.querySelector<HTMLElement>(`[data-field-key="${key}"]`);
    if (!input) return;
    flushSync(() => setMobileTab("edit"));
    input.focus({ preventScroll: true });
    input.scrollIntoView({ block: "nearest" });
  }, []);

  const focusSourceLineFromPreview = useCallback((line: number) => {
    flushSync(() => setMobileTab("edit"));
    editorRef.current?.focusLine(line);
  }, []);

  async function save(event: FormEvent) {
    event.preventDefault();
    if (readOnly || saving || !dirty) return;
    setSaving(true);
    setSaveFailed(false);
    setMessage("");
    try {
      const response = await fetch(`/api/pages/${form.slug}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(form),
      });
      const data = await readApiJson<{ page: EditablePage }>(response);
      if (!response.ok || !data.page) {
        setSaveFailed(true);
        setMessage(data.error ?? "保存失败，修改仍保留在页面中");
        return;
      }
      setSaved(data.page);
      setForm((current) => current === form ? data.page : current);
      onSaved(data.page);
      setSavedAt(new Date());
      setMessage("前台刷新后生效");
    } catch {
      setSaveFailed(true);
      setSavedAt(null);
      setMessage("网络异常，编辑内容仍保留，请重试保存");
    } finally {
      setSaving(false);
    }
  }

  const previewPayload = useMemo(() => {
    const [titleLead, titleTail] = splitTitle(form.title);
    return {
      ...settings,
      ...form,
      titleLead,
      titleTail,
      authorIdentity: `${settings.authorName} · ${settings.brandLatin}`,
      footerCopyright: `© ${new Date().getFullYear()} ${settings.brandName} · ${settings.footerText}`,
    };
  }, [form, settings]);

  return (
    <section className="admin-main admin-config-main">
      <header className="admin-header">
        <div>
          <h1>{label}设置</h1>
          <span>{readOnly ? "查看页面封面和正文。" : "编辑页面封面与正文，预览会随修改更新。"}</span>
        </div>
        <div className="config-header-actions">
          <SaveState phase={savePhase} compact savedAt={savedAt} readOnly={readOnly} />
          {dirty && !readOnly && (
            <button
              className="axis-config-quick-save"
              type="button"
              onClick={() => formRef.current?.requestSubmit()}
              disabled={saving}
            >
              {saving ? "保存中…" : "保存更改"}
            </button>
          )}
        </div>
      </header>

      <div className="xy-live-canvas-shell" data-mobile-tab={mobileTab}>
        <div className="xy-live-canvas-mobile-tabs" role="group" aria-label="设置视图">
          <button type="button" aria-pressed={mobileTab === "edit"} aria-controls={`${kind}-settings-edit`} className={mobileTab === "edit" ? "active" : undefined} onClick={() => setMobileTab("edit")}>
            页面编辑
          </button>
          <button type="button" aria-pressed={mobileTab === "preview"} aria-controls={`${kind}-settings-preview`} className={mobileTab === "preview" ? "active" : undefined} onClick={() => setMobileTab("preview")}>
            前台预览
          </button>
        </div>

        <Group orientation="horizontal" className="xy-resizable-group">
          <Panel id={`${kind}-settings-edit`} defaultSize="48%" minSize="30%" className="xy-resizable-panel xy-live-canvas-edit">
            <div className="xy-live-canvas-form-pane">
              <form ref={formRef} className="config-form page-config-form" onSubmit={save}>
                <fieldset disabled={readOnly} style={{ border: 0, padding: 0, margin: 0, minWidth: 0 }}>
                  <section className="editor-section">
                    <div className="editor-section-title">
                      <div>
                        <b>页面封面</b>
                      </div>
                    </div>
                    <label>
                      眉题
                      <input
                        data-field-key="eyebrow"
                        value={form.eyebrow}
                        onChange={(e) => setForm({ ...form, eyebrow: e.target.value })}
                      />
                    </label>
                    <label className="title-field">
                      页面标题
                      <input
                        data-field-key="title"
                        value={form.title}
                        onChange={(e) => setForm({ ...form, title: e.target.value })}
                      />
                    </label>
                    <label>
                      开场简介
                      <textarea
                        data-field-key="excerpt"
                        rows={3}
                        value={form.excerpt}
                        onChange={(e) => setForm({ ...form, excerpt: e.target.value })}
                      />
                    </label>
                  </section>

                  <section className="editor-section writing-section">
                    <div className="editor-section-title">
                      <div>
                        <b>页面正文</b>
                      </div>
                      {!readOnly && (
                        <div className="xy-segmented-mini" role="group" aria-label="编辑器形态">
                          <button
                            type="button"
                            className={editorMode === "live" ? "active" : undefined}
                            aria-pressed={editorMode === "live"}
                            onClick={() => setEditorMode("live")}
                          >
                            即时渲染
                          </button>
                          <button
                            type="button"
                            className={editorMode === "source" ? "active" : undefined}
                            aria-pressed={editorMode === "source"}
                            onClick={() => setEditorMode("source")}
                          >
                            源码
                          </button>
                        </div>
                      )}
                    </div>
                    {readOnly ? (
                      <pre
                        className="page-readonly-markdown"
                        style={{
                          whiteSpace: "pre-wrap",
                          overflowWrap: "anywhere",
                          minHeight: 420,
                          maxHeight: 720,
                          overflow: "auto",
                          padding: 16,
                          borderRadius: 12,
                          border: "1px solid rgba(127,127,127,.25)",
                        }}
                      >
                        {form.content}
                      </pre>
                    ) : (
                      <MarkdownEditor
                        editorRef={editorRef}
                        value={form.content}
                        onChange={(content) => setForm((current) => ({ ...current, content }))}
                        mode={editorMode}
                        compact
                        onTopLineChange={(line) => {
                          if (syncScroll) previewRef.current?.scrollToSourceLine(line);
                        }}
                        onToggleMode={() => setEditorMode((mode) => (mode === "live" ? "source" : "live"))}
                      />
                    )}
                  </section>
                </fieldset>
                {readOnly && <p className="form-message">站点页面仅管理员可以修改；当前账号可查看原版页面内容。</p>}
                <footer className="config-footer" data-axis-save-state={savePhase}>
                  <SaveState
                    phase={savePhase}
                    savedAt={savedAt}
                    readOnly={readOnly}
                    detail={readOnly ? "页面内容由管理员维护" : message || undefined}
                  />
                  <button disabled={saving || readOnly || !dirty} aria-busy={saving} className="save-button">
                    {saving ? "正在保存…" : `保存${label}页面`}
                    <i>→</i>
                  </button>
                </footer>
              </form>
            </div>
          </Panel>
          <Separator className="xy-resize-handle" />
          <Panel id={`${kind}-settings-preview`} defaultSize="52%" minSize="30%" className="xy-resizable-panel xy-live-canvas-preview">
            <FrontstagePreviewPane
              kind={kind}
              src={`/${kind}?adminPreview=${kind}`}
              title={`${label}页实时前台预览`}
              label={`${label}页预览`}
              payload={previewPayload}
              inspectable={!readOnly}
              showSyncScrollToggle={!readOnly}
              syncScroll={syncScroll}
              onSyncScrollChange={setSyncScroll}
              onFocusField={focusFieldFromPreview}
              onFocusSourceLine={focusSourceLineFromPreview}
              onPreviewScrollLine={(line) => {
                if (syncScroll) editorRef.current?.scrollToLine(line);
              }}
              previewRef={previewRef}
            />
          </Panel>
        </Group>
      </div>
    </section>
  );
}

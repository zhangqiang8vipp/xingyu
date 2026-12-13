"use client";

import { FormEvent, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Group, Panel, Separator } from "react-resizable-panels";
import { readApiJson } from "@/app/api-response";
import { useUnsavedAdminForm } from "./useUnsavedAdminForm";
import SaveState, { type SavePhase } from "../ui/SaveState";
import FrontstagePreviewPane from "./FrontstagePreviewPane";

export type SiteSettingsForm = {
  brandName: string;
  brandLatin: string;
  authorName: string;
  avatarUrl: string;
  tagline: string;
  description: string;
  heroLead: string;
  heroTail: string;
  homeSectionTitle: string;
  homeAboutTitle: string;
  homeAboutCopy: string;
  footerText: string;
  seoTitle: string;
  seoDescription: string;
  homePostLimit: number;
};

const PREVIEW_FIELD_TO_INPUT: Record<string, keyof SiteSettingsForm> = {
  brandName: "brandName",
  brandLatin: "brandLatin",
  authorName: "authorName",
  avatarUrl: "avatarUrl",
  tagline: "tagline",
  description: "description",
  heroLead: "heroLead",
  heroTail: "heroTail",
  homeSectionTitle: "homeSectionTitle",
  homeAboutTitle: "homeAboutTitle",
  homeAboutCopy: "homeAboutCopy",
  footerText: "footerText",
  footerCopyright: "footerText",
};

export default function AdminSettingsPanel({
  initial,
  readOnly = false,
  onSaved,
}: {
  initial: SiteSettingsForm;
  readOnly?: boolean;
  onSaved: (settings: SiteSettingsForm) => void;
}) {
  const [form, setForm] = useState(initial);
  const [saved, setSaved] = useState(initial);
  const [message, setMessage] = useState("");
  const [saveFailed, setSaveFailed] = useState(false);
  const [savedAt, setSavedAt] = useState<Date | null>(null);
  const [saving, setSaving] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [mobileTab, setMobileTab] = useState<"edit" | "preview">("edit");
  const formRef = useRef<HTMLFormElement>(null);

  const dirty = JSON.stringify(form) !== JSON.stringify(saved);
  const savePhase: SavePhase = saving ? "saving" : dirty && saveFailed ? "error" : dirty ? "dirty" : "saved";
  useUnsavedAdminForm(dirty);

  useEffect(() => {
    const onSaveShortcut = (event: KeyboardEvent) => {
      if (!(event.metaKey || event.ctrlKey) || event.key.toLowerCase() !== "s" || event.altKey || event.shiftKey) return;
      event.preventDefault();
      if (!readOnly && !saving && !uploading && dirty) formRef.current?.requestSubmit();
    };
    window.addEventListener("keydown", onSaveShortcut);
    return () => window.removeEventListener("keydown", onSaveShortcut);
  }, [readOnly, saving, uploading, dirty]);

  const field = (key: keyof SiteSettingsForm, value: string | number) =>
    setForm((current) => ({ ...current, [key]: value }));

  const focusFieldFromPreview = useCallback((previewField: string) => {
    if (!Object.hasOwn(PREVIEW_FIELD_TO_INPUT, previewField)) return;
    const key = PREVIEW_FIELD_TO_INPUT[previewField];
    const input = formRef.current?.querySelector<HTMLElement>(`[data-field-key="${key}"]`);
    if (!input) return;
    flushSync(() => setMobileTab("edit"));
    input.focus({ preventScroll: true });
    input.scrollIntoView({ block: "nearest" });
  }, []);

  async function save(event: FormEvent) {
    event.preventDefault();
    if (readOnly || saving || uploading || !dirty) return;
    setSaving(true);
    setSaveFailed(false);
    setMessage("");
    try {
      const response = await fetch("/api/settings", {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(form),
      });
      const data = await readApiJson<{ settings: SiteSettingsForm }>(response);
      if (!response.ok || !data.settings) {
        setSaveFailed(true);
        setMessage(data.error ?? "保存失败，修改仍保留在页面中");
        return;
      }
      setSaved(data.settings);
      setForm((current) => current === form ? data.settings : current);
      onSaved(data.settings);
      setSavedAt(new Date());
      setMessage("前台刷新后生效");
    } catch {
      setSaveFailed(true);
      setSavedAt(null);
      setMessage("网络异常，未保存的修改仍在页面中，请重试");
    } finally {
      setSaving(false);
    }
  }

  async function uploadAvatar(file: File) {
    if (readOnly || uploading || saving) return;
    setUploading(true);
    setMessage("");
    try {
      const body = new FormData();
      body.set("file", file);
      const response = await fetch("/api/media", { method: "POST", body });
      const data = await readApiJson<{ url: string }>(response);
      if (!response.ok || !data.url) {
        setMessage(data.error ?? "头像上传失败，请重试");
        return;
      }
      field("avatarUrl", data.url);
      setMessage("头像上传成功 · 请保存站点设置");
    } catch {
      setMessage("上传中断，请检查网络后重试");
    } finally {
      setUploading(false);
    }
  }

  const previewPayload = useMemo(
    () => ({
      ...form,
      footerCopyright: `© ${new Date().getFullYear()} ${form.brandName} · ${form.footerText}`,
    }),
    [form]
  );

  const formElement = (
    <div className="xy-live-canvas-form-pane">
      <form ref={formRef} className="config-form" onSubmit={save}>
        <fieldset disabled={readOnly} style={{ border: 0, padding: 0, margin: 0, minWidth: 0 }}>
          <section className="editor-section">
            <div className="editor-section-title">
              <div>
                <b>品牌身份</b>
                <small>这些信息会在站点各页共用</small>
              </div>
            </div>
            <div className="form-row">
              <label>
                中文名称
                <input data-field-key="brandName" value={form.brandName} onChange={(e) => field("brandName", e.target.value)} />
              </label>
              <label>
                英文名称
                <input data-field-key="brandLatin" value={form.brandLatin} onChange={(e) => field("brandLatin", e.target.value)} />
              </label>
            </div>
            <div className="form-row">
              <label>
                作者名称
                <input data-field-key="authorName" value={form.authorName} onChange={(e) => field("authorName", e.target.value)} />
              </label>
              <label>
                头像地址
                <input data-field-key="avatarUrl" value={form.avatarUrl} onChange={(e) => field("avatarUrl", e.target.value)} />
              </label>
            </div>
            <label className="avatar-upload">
              上传新头像
              <input
                type="file"
                accept="image/jpeg,image/png,image/webp,image/gif,image/avif"
                disabled={uploading || saving}
                onChange={(e) => {
                  const file = e.target.files?.[0];
                  e.target.value = "";
                  if (file) void uploadAvatar(file);
                }}
              />
              <span>{uploading ? "正在上传…" : "选择图片 · 最大 10MB"}</span>
            </label>
            <label>
              站点标语
              <input data-field-key="tagline" value={form.tagline} onChange={(e) => field("tagline", e.target.value)} />
            </label>
            <label>
              站点简介
              <textarea data-field-key="description" rows={3} value={form.description} onChange={(e) => field("description", e.target.value)} />
            </label>
          </section>

          <section className="editor-section">
            <div className="editor-section-title">
              <div>
                <b>首页内容</b>
              </div>
            </div>
            <div className="form-row">
              <label>
                主标题前半句
                <input data-field-key="heroLead" value={form.heroLead} onChange={(e) => field("heroLead", e.target.value)} />
              </label>
              <label>
                主标题后半句
                <input data-field-key="heroTail" value={form.heroTail} onChange={(e) => field("heroTail", e.target.value)} />
              </label>
            </div>
            <label>
              文章区标题
              <input data-field-key="homeSectionTitle" value={form.homeSectionTitle} onChange={(e) => field("homeSectionTitle", e.target.value)} />
            </label>
            <div className="form-row">
              <label>
                作者卡标题
                <input data-field-key="homeAboutTitle" value={form.homeAboutTitle} onChange={(e) => field("homeAboutTitle", e.target.value)} />
              </label>
              <label>
                首页文章数量
                <input
                  data-field-key="homePostLimit"
                  type="number"
                  min="1"
                  max="24"
                  required
                  value={form.homePostLimit || ""}
                  onChange={(e) => field("homePostLimit", Number(e.target.value))}
                />
              </label>
            </div>
            <label>
              作者卡简介
              <textarea data-field-key="homeAboutCopy" rows={3} value={form.homeAboutCopy} onChange={(e) => field("homeAboutCopy", e.target.value)} />
            </label>
            <label>
              页脚短句
              <input data-field-key="footerText" value={form.footerText} onChange={(e) => field("footerText", e.target.value)} />
            </label>
          </section>

          <section className="editor-section">
            <div className="editor-section-title">
              <div>
                <b>搜索与分享</b>
                <small>浏览器标题及搜索结果摘要</small>
              </div>
            </div>
            <label>
              SEO 标题
              <input data-field-key="seoTitle" value={form.seoTitle} onChange={(e) => field("seoTitle", e.target.value)} />
            </label>
            <label>
              SEO 描述
              <textarea data-field-key="seoDescription" rows={3} value={form.seoDescription} onChange={(e) => field("seoDescription", e.target.value)} />
            </label>
          </section>
        </fieldset>
        {readOnly && <p className="form-message">站点设置仅管理员可以修改；当前账号可查看原版页面与配置。</p>}
        <footer className="config-footer" data-axis-save-state={savePhase}>
          <SaveState phase={savePhase} savedAt={savedAt} readOnly={readOnly} detail={readOnly ? "站点设置由管理员维护" : message || undefined} />
          <button disabled={saving || uploading || readOnly || !dirty} aria-busy={saving} className="save-button">
            {saving ? "正在保存…" : "保存站点设置"}
            <i>→</i>
          </button>
        </footer>
      </form>
    </div>
  );

  return (
    <section className="admin-main admin-config-main">
      <header className="admin-header">
        <div>
          <h1>首页设置</h1>
          <span>{readOnly ? "查看站点品牌和首页内容。" : "编辑品牌与首页内容，预览会随修改更新。"}</span>
        </div>
        <div className="config-header-actions">
          <SaveState phase={savePhase} compact savedAt={savedAt} readOnly={readOnly} />
          {dirty && !readOnly && (
            <button
              className="axis-config-quick-save"
              type="button"
              onClick={() => {
                const formNode = formRef.current;
                if (!formNode) return;
                if (!formNode.checkValidity()) flushSync(() => setMobileTab("edit"));
                formNode.requestSubmit();
              }}
              disabled={saving || uploading}
            >
              {saving ? "保存中…" : "保存更改"}
            </button>
          )}
        </div>
      </header>

      <div className="xy-live-canvas-shell" data-mobile-tab={mobileTab}>
        <div className="xy-live-canvas-mobile-tabs" role="group" aria-label="设置视图">
          <button type="button" aria-pressed={mobileTab === "edit"} aria-controls="home-settings-edit" className={mobileTab === "edit" ? "active" : undefined} onClick={() => setMobileTab("edit")}>
            配置表单
          </button>
          <button type="button" aria-pressed={mobileTab === "preview"} aria-controls="home-settings-preview" className={mobileTab === "preview" ? "active" : undefined} onClick={() => setMobileTab("preview")}>
            前台预览
          </button>
        </div>

        <Group orientation="horizontal" className="xy-resizable-group">
          <Panel id="home-settings-edit" defaultSize="46%" minSize="30%" className="xy-resizable-panel xy-live-canvas-edit">
            {formElement}
          </Panel>
          <Separator className="xy-resize-handle" />
          <Panel id="home-settings-preview" defaultSize="54%" minSize="30%" className="xy-resizable-panel xy-live-canvas-preview">
            <FrontstagePreviewPane
              kind="home"
              src="/?adminPreview=home"
              title="首页实时前台预览"
              label="首页预览"
              payload={previewPayload}
              inspectable={!readOnly}
              onFocusField={focusFieldFromPreview}
            />
          </Panel>
        </Group>
      </div>
    </section>
  );
}

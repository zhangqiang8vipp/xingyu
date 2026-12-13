"use client";

import {
  type Dispatch,
  type FormEvent,
  type SetStateAction,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import { Group, Panel, Separator } from "react-resizable-panels";
import { postPath } from "@/app/post-path";
import type { SiteSettingsForm } from "./AdminSettingsPanel";
import AdminSpacePicker from "./AdminSpacePicker";
import { ArticleFrontstage } from "./ArticleWritingStudio";
import MarkdownEditor, { type EditorDisplayMode, type MarkdownEditorHandle } from "./editor/MarkdownEditor";
import type { FrontstagePreviewHandle } from "./FrontstagePreviewPane";
import type { AdminCategory, ArticleForm } from "./admin-types";
import SaveState, { type SavePhase } from "../ui/SaveState";
import { useModalFocus } from "../ui/useModalFocus";
import ThemeToggle from "../navigation/ThemeToggle";
import { avatarSource, formatLongDate } from "@/app/content-utils";

type SpaceChoice = { id: number; name: string; path?: Array<{ id: number; name: string }> };
type StudioViewMode = "live" | "source" | "split" | "reading";

type LocalDraftSnapshot = {
  title: string;
  excerpt: string;
  content: string;
  savedAt: number;
};

function slugPreview(value: string) {
  return (
    value
      .trim()
      .toLowerCase()
      .replace(/\s+/g, "-")
      .replace(/[^\p{L}\p{N}-]+/gu, "")
      .replace(/-+/g, "-") || "your-article"
  );
}

function toLocalDateTime(value?: string | null) {
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "";
  const local = new Date(date.getTime() - date.getTimezoneOffset() * 60000);
  return local.toISOString().slice(0, 16);
}

function draftStorageKey(form: ArticleForm) {
  return `xingyu:studio-draft:${form.id ?? "new"}:v${form.version ?? 0}`;
}

export default function AdminArticleEditor({
  form,
  category,
  categories,
  settings,
  message,
  saving = false,
  dirty = false,
  onChange,
  onChangeSpace,
  onClose,
  onSharePreview,
  onSave,
  onRetry,
  isPersonalAccount = false,
}: {
  form: ArticleForm;
  category?: AdminCategory;
  categories: AdminCategory[];
  settings: SiteSettingsForm;
  message: string;
  saving?: boolean;
  dirty?: boolean;
  onChange: Dispatch<SetStateAction<ArticleForm | null>>;
  onChangeSpace: (choice: SpaceChoice | null) => void;
  onClose: () => void;
  onSharePreview?: () => void;
  onSave: () => Promise<void>;
  onRetry?: () => void;
  isPersonalAccount?: boolean;
}) {
  const [viewMode, setViewMode] = useState<StudioViewMode>("live");
  const [splitEditorMode, setSplitEditorMode] = useState<EditorDisplayMode>("source");
  const [inspectorOpen, setInspectorOpen] = useState(false);
  const [syncScroll, setSyncScroll] = useState(true);
  const [slugCopied, setSlugCopied] = useState(false);
  const [recoverableDraft, setRecoverableDraft] = useState<LocalDraftSnapshot | null>(null);

  const studioRef = useRef<HTMLFormElement>(null);
  const titleTextareaRef = useRef<HTMLTextAreaElement>(null);
  const titleInputRef = useRef<HTMLInputElement>(null);
  const excerptInputRef = useRef<HTMLTextAreaElement>(null);
  const categorySelectRef = useRef<HTMLSelectElement>(null);
  const editorRef = useRef<MarkdownEditorHandle | null>(null);
  const previewRef = useRef<FrontstagePreviewHandle | null>(null);

  useModalFocus(studioRef, true, onClose);

  const failed = !saving && /失败|异常/.test(message);
  const savePhase: SavePhase = saving ? "saving" : failed ? "error" : dirty ? "dirty" : "saved";
  const editorMode: EditorDisplayMode =
    viewMode === "source" ? "source" : viewMode === "live" ? "live" : splitEditorMode;

  const toggleLiveSource = useCallback(() => {
    setViewMode((current) => {
      if (current === "split") {
        setSplitEditorMode((mode) => (mode === "live" ? "source" : "live"));
        return current;
      }
      return current === "live" ? "source" : "live";
    });
  }, []);

  // Lock body scroll and hide global floating AI launcher while fullscreen studio is open
  useEffect(() => {
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    document.body.classList.add("xy-studio-open");
    return () => {
      document.body.style.overflow = previousOverflow;
      document.body.classList.remove("xy-studio-open");
    };
  }, []);

  // Studio keyboard shortcuts: Cmd/Ctrl+S, Cmd/Ctrl+Enter, Cmd/Ctrl+/, Cmd/Ctrl+\
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (!(event.metaKey || event.ctrlKey) || event.altKey) return;
      const key = event.key.toLowerCase();
      if (key === "s" || key === "enter") {
        event.preventDefault();
        if (!saving) studioRef.current?.requestSubmit();
        return;
      }
      if (key === "/") {
        event.preventDefault();
        toggleLiveSource();
        return;
      }
      if (key === "\\") {
        event.preventDefault();
        setViewMode((current) => (current === "split" ? "live" : "split"));
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [saving, toggleLiveSource]);

  // Check for local crash-recovery draft once per article identity
  const storageKey = draftStorageKey(form);
  useEffect(() => {
    const frame = window.requestAnimationFrame(() => {
      try {
        const raw = window.localStorage.getItem(storageKey);
        if (!raw) {
          setRecoverableDraft(null);
          return;
        }
        const parsed = JSON.parse(raw) as LocalDraftSnapshot;
        if (
          parsed &&
          typeof parsed.content === "string" &&
          (parsed.content !== form.content ||
            parsed.title !== form.title ||
            parsed.excerpt !== form.excerpt)
        ) {
          setRecoverableDraft(parsed);
        } else {
          setRecoverableDraft(null);
        }
      } catch {
        setRecoverableDraft(null);
      }
    });
    return () => window.cancelAnimationFrame(frame);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [storageKey]);

  // Persist local crash-recovery draft while dirty; clear once saved
  useEffect(() => {
    if (!dirty) {
      try {
        window.localStorage.removeItem(storageKey);
      } catch {
        // Ignore storage quota / privacy errors
      }
      return;
    }
    const timer = window.setTimeout(() => {
      try {
        const snapshot: LocalDraftSnapshot = {
          title: form.title,
          excerpt: form.excerpt,
          content: form.content,
          savedAt: Date.now(),
        };
        window.localStorage.setItem(storageKey, JSON.stringify(snapshot));
      } catch {
        // Ignore storage errors
      }
    }, 800);
    return () => window.clearTimeout(timer);
  }, [dirty, form.title, form.excerpt, form.content, storageKey]);

  function restoreLocalDraft() {
    if (!recoverableDraft) return;
    onChange((current) =>
      current
        ? {
            ...current,
            title: recoverableDraft.title,
            excerpt: recoverableDraft.excerpt,
            content: recoverableDraft.content,
          }
        : current
    );
    setRecoverableDraft(null);
  }

  function dismissLocalDraft() {
    try {
      window.localStorage.removeItem(storageKey);
    } catch {
      // Ignore storage errors
    }
    setRecoverableDraft(null);
  }

  const handleFocusPreviewField = useCallback((field: string) => {
    if (field === "title") {
      const target = titleTextareaRef.current ?? titleInputRef.current;
      target?.focus();
      target?.select();
      return;
    }
    if (field === "excerpt") {
      excerptInputRef.current?.focus();
      return;
    }
    if (field === "categoryName") {
      setInspectorOpen(true);
      window.requestAnimationFrame(() => categorySelectRef.current?.focus());
    }
  }, []);

  const handleFocusSourceLine = useCallback((line: number) => {
    setViewMode((current) => (current === "reading" ? "split" : current));
    window.requestAnimationFrame(() => {
      editorRef.current?.focusLine(line);
    });
  }, []);

  const handleEditorTopLine = useCallback(
    (line: number) => {
      if (syncScroll && viewMode === "split") {
        previewRef.current?.scrollToSourceLine(line);
      }
    },
    [syncScroll, viewMode]
  );

  const handlePreviewScrollLine = useCallback(
    (line: number) => {
      if (syncScroll && viewMode === "split") {
        editorRef.current?.scrollToLine(line);
      }
    },
    [syncScroll, viewMode]
  );

  function submit(event: FormEvent) {
    event.preventDefault();
    void onSave();
  }

  const statusLabel = isPersonalAccount
    ? "仅自己可见"
    : form.status === "published"
      ? form.spaceId
        ? "内容完成"
        : "已发布"
      : "草稿";

  const saveButtonLabel = saving
    ? "保存中…"
    : isPersonalAccount
      ? "保存"
      : form.spaceId
        ? form.status === "published"
          ? "保存完成内容"
          : "保存空间草稿"
        : form.status === "published"
          ? "保存并发布"
          : "保存草稿";

  // Auto-resize inline title & excerpt textareas only when rendered in frontstage hero
  useEffect(() => {
    const resize = (el: HTMLTextAreaElement | null) => {
      if (!el) return;
      el.style.height = "0px";
      el.style.height = `${Math.max(el.scrollHeight, 28)}px`;
    };
    resize(titleTextareaRef.current);
    resize(excerptInputRef.current);
  }, [form.title, form.excerpt, viewMode]);

  const isFrontstageCanvas = viewMode === "live";

  const docHeaderSlot = isFrontstageCanvas ? (
    <header className="xy-frontstage-hero">
      <button
        type="button"
        className="xy-frontstage-category"
        style={{ color: category?.color ?? "var(--blue)" }}
        onClick={() => {
          setInspectorOpen(true);
          window.requestAnimationFrame(() => categorySelectRef.current?.focus());
        }}
        title="点击修改文章分类"
      >
        {form.spaceId ? form.spacePath || "知识空间" : category?.name ?? "随笔"}
      </button>
      <textarea
        ref={titleTextareaRef}
        required
        rows={1}
        className="xy-frontstage-title"
        value={form.title}
        onChange={(event) =>
          onChange((current) => (current ? { ...current, title: event.target.value } : current))
        }
        onKeyDown={(event) => {
          if (event.key === "Enter") {
            event.preventDefault();
            excerptInputRef.current?.focus();
          }
        }}
        placeholder="无标题文章"
        aria-label="文章标题"
      />
      <textarea
        ref={excerptInputRef}
        rows={1}
        className="xy-frontstage-excerpt"
        value={form.excerpt}
        onChange={(event) =>
          onChange((current) => (current ? { ...current, excerpt: event.target.value } : current))
        }
        onKeyDown={(event) => {
          if (event.key === "Enter" && !event.shiftKey) {
            event.preventDefault();
            editorRef.current?.focus();
          }
        }}
        placeholder="在这里写一句摘要，会直接显示在首页与文章顶部…"
        aria-label="文章摘要"
      />
      <div className="xy-frontstage-byline">
        <img
          className="mini-avatar"
          src={avatarSource(settings.avatarUrl, "small")}
          width={26}
          height={26}
          alt={settings.authorName}
        />
        <b>{settings.authorName}</b>
        <i aria-hidden="true" />
        <time>{formatLongDate(form.publishedAt, "草稿日期")}</time>
      </div>
    </header>
  ) : (
    <div className="xy-doc-header">
      <input
        ref={titleInputRef}
        type="text"
        required
        className="xy-doc-title-input"
        value={form.title}
        onChange={(event) =>
          onChange((current) => (current ? { ...current, title: event.target.value } : current))
        }
        onKeyDown={(event) => {
          if (event.key === "Enter") {
            event.preventDefault();
            editorRef.current?.focus();
          }
        }}
        placeholder="无标题文章"
        aria-label="文章标题"
      />
      <input
        type="text"
        className="xy-doc-excerpt-input"
        value={form.excerpt}
        onChange={(event) =>
          onChange((current) => (current ? { ...current, excerpt: event.target.value } : current))
        }
        placeholder="写一句摘要（可选）…"
        aria-label="文章摘要"
      />
    </div>
  );

  const editorElement = (
    <section
      className={`xy-studio-editor-pane${isFrontstageCanvas ? " frontstage-direct" : ""}`}
      aria-label="正文编辑区"
    >
      <MarkdownEditor
        editorRef={editorRef}
        value={form.content}
        onChange={(content) => onChange((current) => (current ? { ...current, content } : current))}
        mode={editorMode}
        autoFocus={viewMode !== "reading" && Boolean(form.title)}
        attachments
        postId={form.id}
        postVersion={form.version}
        onPostVersionChange={(version) =>
          onChange((current) => (current ? { ...current, version } : current))
        }
        onTopLineChange={handleEditorTopLine}
        onToggleMode={toggleLiveSource}
        headerSlot={docHeaderSlot}
        frontstageStyle={isFrontstageCanvas}
        toolbarRight={
          viewMode === "split" ? (
            <div className="xy-segmented-mini" role="group" aria-label="分屏编辑器形态">
              <button
                type="button"
                className={splitEditorMode === "live" ? "active" : undefined}
                aria-pressed={splitEditorMode === "live"}
                onClick={() => setSplitEditorMode("live")}
              >
                即时渲染
              </button>
              <button
                type="button"
                className={splitEditorMode === "source" ? "active" : undefined}
                aria-pressed={splitEditorMode === "source"}
                onClick={() => setSplitEditorMode("source")}
              >
                源码
              </button>
            </div>
          ) : undefined
        }
      />
    </section>
  );

  const previewElement = (
    <ArticleFrontstage
      draft={form}
      categoryName={category?.name ?? "随笔"}
      categoryColor={category?.color ?? "#8E8E93"}
      authorName={settings.authorName}
      avatarUrl={settings.avatarUrl}
      inspectable
      showSyncScrollToggle={viewMode === "split"}
      syncScroll={syncScroll}
      onSyncScrollChange={setSyncScroll}
      onFocusField={handleFocusPreviewField}
      onFocusSourceLine={handleFocusSourceLine}
      onPreviewScrollLine={handlePreviewScrollLine}
      previewRef={previewRef}
    />
  );

  return (
    <form
      ref={studioRef}
      className={`xy-writing-studio view-${viewMode}${inspectorOpen ? " inspector-open" : ""}`}
      role="dialog"
      aria-modal="true"
      aria-label={form.id ? "编辑文章工作台" : "新建文章工作台"}
      onSubmit={submit}
    >
      <header className="xy-studio-topbar">
        <div className="xy-studio-topbar-left">
          <button
            type="button"
            className="xy-studio-back"
            onClick={onClose}
            disabled={saving}
            aria-label="返回文章列表"
          >
            ← 返回
          </button>
          <span className={`editor-state ${form.status}`}>{statusLabel}</span>
          <SaveState
            phase={savePhase}
            compact
            className="axis-editor-save-state"
            label={savePhase === "dirty" ? "未保存 · ⌘S" : undefined}
            onRetry={onRetry}
          />
        </div>

        <div className="xy-studio-mode-switch" role="group" aria-label="写作视图模式">
          <button
            type="button"
            className={viewMode === "live" ? "active" : undefined}
            aria-pressed={viewMode === "live"}
            onClick={() => setViewMode("live")}
            title="Typora 风格单栏即时渲染 (⌘/)"
          >
            即时渲染
          </button>
          <button
            type="button"
            className={viewMode === "source" ? "active" : undefined}
            aria-pressed={viewMode === "source"}
            onClick={() => setViewMode("source")}
            title="纯 Markdown 源码模式 (⌘/)"
          >
            源码
          </button>
          <button
            type="button"
            className={viewMode === "split" ? "active" : undefined}
            aria-pressed={viewMode === "split"}
            onClick={() => setViewMode("split")}
            title="左编辑 + 右真实前台分屏 (⌘\)"
          >
            分屏预览
          </button>
          <button
            type="button"
            className={viewMode === "reading" ? "active" : undefined}
            aria-pressed={viewMode === "reading"}
            onClick={() => setViewMode("reading")}
            title="全屏真实前台阅读验收"
          >
            阅读验收
          </button>
        </div>

        <div className="xy-studio-topbar-right">
          <ThemeToggle />
          {form.id && onSharePreview && (
            <button
              type="button"
              className="xy-studio-ghost-btn"
              onClick={onSharePreview}
              title="生成受邀预览链接"
            >
              邀请预览
            </button>
          )}
          <button
            type="button"
            className={`xy-studio-ghost-btn${inspectorOpen ? " active" : ""}`}
            aria-expanded={inspectorOpen}
            onClick={() => setInspectorOpen((open) => !open)}
          >
            属性
          </button>
          <button type="submit" className="save-button xy-studio-save-btn" disabled={saving} aria-busy={saving}>
            {saveButtonLabel}
          </button>
        </div>
      </header>

      {recoverableDraft && (
        <div className="xy-studio-recovery-banner" role="status">
          <span>
            检测到上次未提交的本地草稿（{new Date(recoverableDraft.savedAt).toLocaleTimeString("zh-CN")}）。
          </span>
          <div>
            <button type="button" onClick={restoreLocalDraft}>
              恢复草稿
            </button>
            <button type="button" onClick={dismissLocalDraft}>
              忽略
            </button>
          </div>
        </div>
      )}

      {message && (
        <div className="xy-studio-message-banner" role="status">
          {message}
        </div>
      )}

      <div className="xy-studio-workspace">
        <div className="xy-studio-canvas">
          {viewMode === "split" ? (
            <Group orientation="horizontal" className="xy-resizable-group">
              <Panel defaultSize={50} minSize={28} className="xy-resizable-panel">
                {editorElement}
              </Panel>
              <Separator className="xy-resize-handle" />
              <Panel defaultSize={50} minSize={28} className="xy-resizable-panel">
                {previewElement}
              </Panel>
            </Group>
          ) : viewMode === "reading" ? (
            <div className="xy-studio-single xy-studio-reading-only">{previewElement}</div>
          ) : (
            <div className={`xy-studio-single${isFrontstageCanvas ? " xy-studio-frontstage-direct" : " xy-studio-editor-centered"}`}>
              {editorElement}
            </div>
          )}
        </div>

        {inspectorOpen && (
          <aside className="xy-studio-inspector" aria-label="文章属性与发布设置">
            <header>
              <div>
                <small>{form.id ? `ARTICLE ${form.id}` : "NEW ARTICLE"}</small>
                <h3>文章属性</h3>
              </div>
              <button type="button" onClick={() => setInspectorOpen(false)} aria-label="收起属性面板">
                ×
              </button>
            </header>

            <div className="xy-studio-inspector-body">
              <label>
                <span>Slug</span>
                <input
                  value={form.slug}
                  onChange={(event) => {
                    onChange({ ...form, slug: event.target.value });
                    setSlugCopied(false);
                  }}
                  placeholder="留空将根据标题自动生成"
                />
              </label>

              <label>
                <span>分类</span>
                <select
                  ref={categorySelectRef}
                  value={form.categoryId}
                  onChange={(event) => onChange({ ...form, categoryId: Number(event.target.value) })}
                >
                  {categories.map((item) => (
                    <option key={item.id} value={item.id}>
                      {item.name}
                    </option>
                  ))}
                </select>
              </label>

              {!isPersonalAccount && (
                <label className="space-field">
                  <span>归属位置</span>
                  <AdminSpacePicker value={form.spaceId} path={form.spacePath} onChange={onChangeSpace} />
                </label>
              )}

              <div className="slug-preview">
                <div className="slug-copy">
                  <small>
                    {isPersonalAccount
                      ? "个人知识空间 · 仅自己可见"
                      : form.spaceId
                        ? "私有知识文章 · 仅管理员与 MCP 可检索"
                        : "文章访问地址 · 永久 ID"}
                  </small>
                  <p>
                    {isPersonalAccount ? (
                      <>
                        <span>个人知识空间</span>
                        <i>/</i>
                        <b>{form.publicId ? `${form.publicId.slice(0, 8)}…` : "新文章"}</b>
                      </>
                    ) : form.spaceId ? (
                      <>
                        <span>知识空间</span>
                        <i>/</i>
                        <b>{form.spacePath || "已选空间"}</b>
                      </>
                    ) : (
                      <>
                        <span>{settings.brandName}</span>
                        <i>/</i>
                        <span>posts</span>
                        <i>/</i>
                        {form.publicId && (
                          <>
                            <span>{form.publicId.slice(0, 8)}…</span>
                            <i>/</i>
                          </>
                        )}
                        <b>{slugPreview(form.slug || form.title)}</b>
                      </>
                    )}
                  </p>
                </div>
                {!isPersonalAccount && !form.spaceId && (
                  <button
                    type="button"
                    onClick={async () => {
                      const slug = slugPreview(form.slug || form.title);
                      const path = form.publicId ? postPath({ publicId: form.publicId, slug }) : `/posts/${slug}`;
                      await navigator.clipboard.writeText(`${window.location.origin}${path}`);
                      setSlugCopied(true);
                    }}
                  >
                    {slugCopied ? "已复制" : "复制链接"}
                  </button>
                )}
              </div>

              {isPersonalAccount ? (
                <p className="xy-inspector-note">保存后只有你可以编辑；个人内容不会进入公开站点。</p>
              ) : (
                <>
                  <label>
                    <span>{form.spaceId ? "内容状态" : "发布状态"}</span>
                    <select
                      value={form.status}
                      onChange={(event) =>
                        onChange({ ...form, status: event.target.value as ArticleForm["status"] })
                      }
                    >
                      <option value="draft">保存为草稿</option>
                      <option value="published">{form.spaceId ? "标记为内容完成" : "立即发布"}</option>
                    </select>
                  </label>

                  <label>
                    <span>发布时间</span>
                    <input
                      type="datetime-local"
                      value={toLocalDateTime(form.publishedAt)}
                      onChange={(event) =>
                        onChange({
                          ...form,
                          publishedAt: event.target.value ? new Date(event.target.value).toISOString() : null,
                        })
                      }
                    />
                  </label>

                  {form.spaceId && (
                    <label>
                      <span>浏览顺序（数字越小越靠前）</span>
                      <input
                        type="number"
                        step="1"
                        value={form.sortOrder ?? 0}
                        onChange={(event) => onChange({ ...form, sortOrder: Number(event.target.value) })}
                      />
                    </label>
                  )}

                  {!form.spaceId && (
                    <label className="check">
                      <input
                        type="checkbox"
                        checked={form.featured}
                        onChange={(event) => onChange({ ...form, featured: event.target.checked })}
                      />
                      <span>
                        <b>设为精选文章</b>
                        <small>优先展示在首页首张大卡片</small>
                      </span>
                    </label>
                  )}
                </>
              )}
            </div>
          </aside>
        )}
      </div>
    </form>
  );
}

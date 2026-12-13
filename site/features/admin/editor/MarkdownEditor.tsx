"use client";

import {
  useCallback,
  useEffect,
  useImperativeHandle,
  useRef,
  useState,
  type ReactNode,
  type RefObject,
} from "react";
import type { Compartment } from "@codemirror/state";
import type { EditorView } from "@codemirror/view";
import { removeAttachmentReference } from "@/domain/attachments/markdown-reference";
import { useToast } from "../../ui/ToastProvider";
import EditorAttachmentDrawer, {
  type AttachmentItem,
  friendlyClientError,
  MAX_ATTACHMENT_BYTES,
  mergeAttachments,
  readAttachmentResponse,
  uploadErrorDetail,
} from "./EditorAttachmentDrawer";

export type EditorDisplayMode = "live" | "source";

export type MarkdownEditorHandle = {
  focus: () => void;
  focusLine: (lineNumber: number) => void;
  scrollToLine: (lineNumber: number) => void;
  insertText: (text: string) => void;
  openAttachments: () => void;
};

function wrapSelection(view: EditorView, before: string, after = before, placeholder = "文本") {
  const { from, to } = view.state.selection.main;
  const selected = view.state.sliceDoc(from, to) || placeholder;
  view.dispatch({
    changes: { from, to, insert: `${before}${selected}${after}` },
    selection: { anchor: from + before.length, head: from + before.length + selected.length },
  });
  view.focus();
  return true;
}

function prefixLine(view: EditorView, prefix: string) {
  const { from } = view.state.selection.main;
  const line = view.state.doc.lineAt(from);
  if (line.text.startsWith(prefix)) {
    view.dispatch({
      changes: { from: line.from, to: line.from + prefix.length, insert: "" },
    });
  } else {
    view.dispatch({
      changes: { from: line.from, to: line.from, insert: prefix },
    });
  }
  view.focus();
}

export default function MarkdownEditor({
  value,
  onChange,
  mode = "live",
  autoFocus = false,
  attachments = false,
  postId,
  postVersion,
  onPostVersionChange,
  onTopLineChange,
  onToggleMode,
  placeholder = "开始写作… 输入 / 插入标题、引用、提示框或交互块；Ctrl+V 直接粘贴图片。",
  editorRef,
  compact = false,
  frontstageStyle = false,
  toolbarRight,
  headerSlot,
}: {
  value: string;
  onChange: (value: string) => void;
  mode?: EditorDisplayMode;
  autoFocus?: boolean;
  attachments?: boolean;
  postId?: number;
  postVersion?: number;
  onPostVersionChange?: (version: number) => void;
  onTopLineChange?: (line: number) => void;
  onToggleMode?: () => void;
  placeholder?: string;
  editorRef?: RefObject<MarkdownEditorHandle | null>;
  compact?: boolean;
  frontstageStyle?: boolean;
  toolbarRight?: ReactNode;
  headerSlot?: ReactNode;
}) {
  const hostRef = useRef<HTMLDivElement>(null);
  const viewRef = useRef<EditorView | null>(null);
  const modeCompartmentRef = useRef<Compartment | null>(null);
  const liveExtRef = useRef<(() => import("@codemirror/state").Extension) | null>(null);
  const onChangeRef = useRef(onChange);
  const onTopLineChangeRef = useRef(onTopLineChange);
  const onToggleModeRef = useRef(onToggleMode);
  const initialValueRef = useRef(value);
  const lastEmittedRef = useRef<string | null>(null);
  const suppressScrollReportUntilRef = useRef(0);
  const [ready, setReady] = useState(false);

  const [uploadState, setUploadState] = useState<"idle" | "uploading" | "done" | "error">("idle");
  const [attachmentItems, setAttachmentItems] = useState<AttachmentItem[]>([]);
  const [managerOpen, setManagerOpen] = useState(false);
  const [managerLoading, setManagerLoading] = useState(false);
  const [managerMessage, setManagerMessage] = useState("");
  const toast = useToast();

  useEffect(() => {
    onChangeRef.current = onChange;
  }, [onChange]);
  useEffect(() => {
    onTopLineChangeRef.current = onTopLineChange;
  }, [onTopLineChange]);
  useEffect(() => {
    onToggleModeRef.current = onToggleMode;
  }, [onToggleMode]);

  const insertBlockOnNewLine = useCallback((block: string) => {
    const view = viewRef.current;
    if (!view) return;
    const { from } = view.state.selection.main;
    const line = view.state.doc.lineAt(from);
    const isEmptyOrListMarker = /^\s*(?:[-*+]|\d+\.|>)?\s*$/.test(line.text);
    if (isEmptyOrListMarker) {
      const prefix = line.number > 1 ? "\n" : "";
      const text = `${prefix}${block}\n\n`;
      view.dispatch({
        changes: { from: line.from, to: line.to, insert: text },
        selection: { anchor: line.from + text.length },
      });
    } else {
      const insertPos = line.to;
      const text = `\n\n${block}\n\n`;
      view.dispatch({
        changes: { from: insertPos, to: insertPos, insert: text },
        selection: { anchor: insertPos + text.length },
      });
    }
    view.focus();
  }, []);

  const insertAtCursor = useCallback((text: string) => {
    const view = viewRef.current;
    if (!view) return;
    const { from, to } = view.state.selection.main;
    view.dispatch({
      changes: { from, to, insert: text },
      selection: { anchor: from + text.length },
    });
    view.focus();
  }, []);

  const uploadFiles = useCallback(
    async (files: File[]) => {
      if (!files.length) return null;
      setUploadState("uploading");
      if (!attachments) {
        const uploadedUrls: string[] = [];
        const failures: string[] = [];
        for (const file of files) {
          if (file.size > 10 * 1024 * 1024) {
            failures.push(`${file.name}：超过 10 MB 限制`);
            continue;
          }
          try {
            const body = new FormData();
            body.set("file", file);
            const response = await fetch("/api/media", { method: "POST", body });
            const payload = (await response.json()) as { url?: string; error?: string };
            if (!response.ok || !payload.url) throw new Error(payload.error ?? "图片上传失败");
            uploadedUrls.push(`![${file.name}](${payload.url})`);
          } catch (error) {
            failures.push(`${file.name}：${friendlyClientError(error, "图片上传失败")}`);
          }
        }
        if (uploadedUrls.length) insertAtCursor(`\n${uploadedUrls.join("\n")}\n`);
        if (failures.length) {
          setUploadState("error");
          toast.error("图片上传失败", failures.join("；"));
          return failures.join("；");
        }
        setUploadState("done");
        toast.success("图片已插入正文", `已上传 ${uploadedUrls.length} 张图片`);
        window.setTimeout(() => setUploadState("idle"), 1600);
        return null;
      }

      const uploaded: AttachmentItem[] = [];
      const failures: string[] = [];
      for (const file of files) {
        if (file.size > MAX_ATTACHMENT_BYTES) {
          failures.push(`${file.name}：超过 25 MB 限制`);
          continue;
        }
        try {
          const body = new FormData();
          body.set("file", file);
          if (postId) body.set("postId", String(postId));
          const response = await fetch("/api/attachments", { method: "POST", body });
          const payload = await readAttachmentResponse(response);
          const item =
            payload.attachment ?? (payload.markdown && payload.id ? (payload as AttachmentItem) : undefined);
          if (!response.ok || !item?.markdown) {
            throw new Error(uploadErrorDetail(response.status, payload.error));
          }
          uploaded.push(item);
        } catch (error) {
          failures.push(`${file.name}：${friendlyClientError(error, "网络连接异常，请检查网络后重试")}`);
        }
      }
      if (uploaded.length) {
        insertAtCursor(`\n${uploaded.map((item) => item.markdown).join("\n")}\n`);
        setAttachmentItems((current) => mergeAttachments(current, uploaded));
      }
      if (failures.length) {
        setUploadState("error");
        toast.error(uploaded.length ? "部分附件未能上传" : "附件上传失败", failures.join("；"));
        return failures.join("；");
      }
      if (uploaded.length) {
        setUploadState("done");
        toast.success(
          uploaded.length === 1 ? "附件已插入正文" : `${uploaded.length} 个附件已插入正文`,
          "可在“附件管理”中重新插入、复制链接或删除。"
        );
        window.setTimeout(() => setUploadState("idle"), 1800);
      }
      return null;
    },
    [attachments, insertAtCursor, postId, toast]
  );

  const uploadFilesRef = useRef(uploadFiles);
  useEffect(() => {
    uploadFilesRef.current = uploadFiles;
  }, [uploadFiles]);

  const openAttachmentManager = useCallback(() => {
    setManagerOpen(true);
    if (!postId) return;
    setManagerLoading(true);
    setManagerMessage("");
    void fetch(`/api/attachments?postId=${postId}`)
      .then(async (response) => {
        const payload = await readAttachmentResponse(response);
        if (!response.ok) throw new Error(uploadErrorDetail(response.status, payload.error));
        setAttachmentItems((current) => mergeAttachments(payload.attachments ?? [], current));
      })
      .catch((error) => {
        setManagerMessage(friendlyClientError(error, "附件列表读取失败，请稍后重试"));
      })
      .finally(() => setManagerLoading(false));
  }, [postId]);

  const insertAttachment = useCallback(
    (item: AttachmentItem) => {
      insertAtCursor(`\n${item.markdown}\n`);
      toast.success("已插入正文", item.name);
    },
    [insertAtCursor, toast]
  );

  const copyAttachmentLink = useCallback(
    async (item: AttachmentItem) => {
      try {
        await navigator.clipboard.writeText(`${window.location.origin}${item.url}`);
        toast.success("链接已复制", item.name);
      } catch {
        toast.error("无法复制链接", "浏览器拒绝了剪贴板权限，请点击“打开”后从地址栏复制。");
      }
    },
    [toast]
  );

  const deleteManagedAttachment = useCallback(
    async (item: AttachmentItem) => {
      setManagerMessage("");
      try {
        const response = await fetch(`/api/attachments/${item.id}`, {
          method: "DELETE",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ version: postVersion }),
        });
        const payload = await readAttachmentResponse(response);
        if (!response.ok) throw new Error(uploadErrorDetail(response.status, payload.error));
        if (typeof payload.version === "number") onPostVersionChange?.(payload.version);
        setAttachmentItems((current) => current.filter((entry) => entry.id !== item.id));
        const view = viewRef.current;
        if (view) {
          const currentDoc = view.state.doc.toString();
          const next = removeAttachmentReference(currentDoc, item);
          if (next !== currentDoc) {
            lastEmittedRef.current = next;
            view.dispatch({ changes: { from: 0, to: currentDoc.length, insert: next } });
            onChangeRef.current(next);
          }
        }
        toast.success("附件已删除", `${item.name} 已从附件库和当前正文中移除。`);
      } catch (error) {
        const detail = friendlyClientError(error, "附件删除失败，请稍后重试");
        setManagerMessage(detail);
        toast.error("附件删除失败", detail);
      }
    },
    [postVersion, onPostVersionChange, toast]
  );

  useImperativeHandle(
    editorRef,
    () => ({
      focus: () => viewRef.current?.focus(),
      focusLine: (lineNumber: number) => {
        const view = viewRef.current;
        if (!view) return;
        const clamped = Math.max(1, Math.min(view.state.doc.lines, lineNumber));
        const line = view.state.doc.line(clamped);
        suppressScrollReportUntilRef.current = Date.now() + 260;
        view.dispatch({
          selection: { anchor: line.from },
          scrollIntoView: true,
        });
        view.focus();
      },
      scrollToLine: (lineNumber: number) => {
        const view = viewRef.current;
        if (!view) return;
        const clamped = Math.max(1, Math.min(view.state.doc.lines, lineNumber));
        const line = view.state.doc.line(clamped);
        suppressScrollReportUntilRef.current = Date.now() + 260;
        const block = view.lineBlockAt(line.from);
        view.scrollDOM.scrollTop = Math.max(0, block.top - 28);
      },
      insertText: insertAtCursor,
      openAttachments: openAttachmentManager,
    }),
    [insertAtCursor, openAttachmentManager]
  );

  // Mount CodeMirror 6 lazily on client
  useEffect(() => {
    let disposed = false;
    const host = hostRef.current;
    if (!host) return;

    let view: EditorView | null = null;
    let raf = 0;
    let detachScroll = () => {};

    void (async () => {
      const [
        { Compartment, EditorState },
        { EditorView: CMView, keymap, placeholder: cmPlaceholder, drawSelection, lineNumbers },
        { defaultKeymap, history, historyKeymap, indentWithTab },
        { markdown, markdownLanguage },
        { languages },
        { HighlightStyle, syntaxHighlighting, bracketMatching },
        { tags },
        { autocompletion },
        { livePreviewExtension },
        { markdownSlashCompletions },
      ] = await Promise.all([
        import("@codemirror/state"),
        import("@codemirror/view"),
        import("@codemirror/commands"),
        import("@codemirror/lang-markdown"),
        import("@codemirror/language-data"),
        import("@codemirror/language"),
        import("@lezer/highlight"),
        import("@codemirror/autocomplete"),
        import("./live-preview-plugin"),
        import("./slash-commands"),
      ]);

      if (disposed || !hostRef.current) return;

      const axisHighlightStyle = HighlightStyle.define([
        { tag: tags.heading, color: "var(--xy-syn-heading)", fontWeight: "700", textDecoration: "none" },
        { tag: [tags.keyword, tags.operatorKeyword, tags.controlKeyword], color: "var(--xy-syn-keyword)" },
        { tag: [tags.string, tags.special(tags.string)], color: "var(--xy-syn-string)" },
        { tag: [tags.number, tags.bool, tags.atom], color: "var(--xy-syn-number)" },
        { tag: [tags.comment, tags.quote], color: "var(--xy-syn-comment)" },
        { tag: [tags.meta, tags.processingInstruction, tags.url, tags.link], color: "var(--xy-syn-meta)" },
        { tag: [tags.variableName, tags.propertyName, tags.function(tags.variableName)], color: "var(--xy-syn-var)" },
      ]);

      const modeCompartment = new Compartment();
      modeCompartmentRef.current = modeCompartment;
      liveExtRef.current = livePreviewExtension;

      const modeExtensions = (nextMode: EditorDisplayMode) =>
        nextMode === "live" ? [livePreviewExtension()] : [lineNumbers()];

      const state = EditorState.create({
        doc: initialValueRef.current,
        extensions: [
          history(),
          drawSelection(),
          bracketMatching(),
          CMView.lineWrapping,
          cmPlaceholder(placeholder),
          markdown({ base: markdownLanguage, codeLanguages: languages }),
          syntaxHighlighting(axisHighlightStyle, { fallback: true }),
          autocompletion({
            override: [markdownSlashCompletions],
            activateOnTyping: true,
            icons: false,
          }),
          keymap.of([
            { key: "Mod-b", run: (v) => wrapSelection(v, "**") },
            { key: "Mod-i", run: (v) => wrapSelection(v, "*") },
            { key: "Mod-e", run: (v) => wrapSelection(v, "`") },
            {
              key: "Mod-k",
              run: (v) => wrapSelection(v, "[", "](https://)", "链接文字"),
            },
            {
              key: "Mod-/",
              run: () => {
                if (onToggleModeRef.current) {
                  onToggleModeRef.current();
                  return true;
                }
                return false;
              },
            },
            indentWithTab,
            ...defaultKeymap,
            ...historyKeymap,
          ]),
          modeCompartment.of(modeExtensions(mode)),
          CMView.updateListener.of((update) => {
            if (update.docChanged) {
              const next = update.state.doc.toString();
              lastEmittedRef.current = next;
              onChangeRef.current(next);
            }
          }),
          CMView.domEventHandlers({
            paste(event) {
              const files = Array.from(event.clipboardData?.files ?? []);
              if (!files.length) return false;
              event.preventDefault();
              void uploadFilesRef.current(files);
              return true;
            },
            drop(event) {
              const files = Array.from(event.dataTransfer?.files ?? []);
              if (!files.length) return false;
              event.preventDefault();
              void uploadFilesRef.current(files);
              return true;
            },
          }),
        ],
      });

      view = new CMView({ state, parent: hostRef.current });
      viewRef.current = view;
      setReady(true);

      const scrollDom = view.scrollDOM;
      const onScroll = () => {
        if (Date.now() < suppressScrollReportUntilRef.current) return;
        if (!onTopLineChangeRef.current || !view) return;
        if (raf) return;
        raf = window.requestAnimationFrame(() => {
          raf = 0;
          if (!view || !onTopLineChangeRef.current) return;
          const topBlock = view.lineBlockAtHeight(scrollDom.scrollTop + 24);
          const lineNo = view.state.doc.lineAt(topBlock.from).number;
          onTopLineChangeRef.current(lineNo);
        });
      };
      scrollDom.addEventListener("scroll", onScroll, { passive: true });
      detachScroll = () => scrollDom.removeEventListener("scroll", onScroll);

      if (autoFocus) {
        window.requestAnimationFrame(() => view?.focus());
      }
    })();

    return () => {
      disposed = true;
      detachScroll();
      if (raf) window.cancelAnimationFrame(raf);
      if (view) {
        view.destroy();
        if (viewRef.current === view) viewRef.current = null;
      }
      setReady(false);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [placeholder]);

  // Reconfigure Live Preview <-> Source mode instantaneously without remounting
  useEffect(() => {
    const view = viewRef.current;
    const compartment = modeCompartmentRef.current;
    const liveExt = liveExtRef.current;
    if (!view || !compartment || !liveExt) return;
    void import("@codemirror/view").then(({ lineNumbers }) => {
      if (viewRef.current !== view) return;
      view.dispatch({
        effects: compartment.reconfigure(mode === "live" ? [liveExt()] : [lineNumbers()]),
      });
    });
  }, [mode, ready]);

  // Sync external value changes only (never overwrite active local typing / IME)
  useEffect(() => {
    if (lastEmittedRef.current === value) return;
    const view = viewRef.current;
    if (!view) {
      initialValueRef.current = value;
      return;
    }
    const current = view.state.doc.toString();
    if (value !== current) {
      view.dispatch({
        changes: { from: 0, to: current.length, insert: value },
      });
    }
  }, [value]);

  const charCount = value.replace(/\s+/g, "").length;
  const lineCount = value ? value.split("\n").length : 1;

  const runFormat = (action: () => void) => {
    if (!viewRef.current) return;
    action();
  };

  return (
    <div className={`xy-editor-shell mode-${mode}${compact ? " compact" : ""}${frontstageStyle ? " frontstage-canvas" : ""}`}>
      <div className="xy-editor-toolbar" role="toolbar" aria-label="Markdown 格式工具栏">
        <div className="xy-editor-toolbar-group">
          <button type="button" title="二级标题" onMouseDown={(e) => e.preventDefault()} onClick={() => runFormat(() => prefixLine(viewRef.current!, "## "))}>
            H2
          </button>
          <button type="button" title="三级标题" onMouseDown={(e) => e.preventDefault()} onClick={() => runFormat(() => prefixLine(viewRef.current!, "### "))}>
            H3
          </button>
          <span className="xy-toolbar-sep" aria-hidden="true" />
          <button type="button" title="粗体 (⌘B)" onMouseDown={(e) => e.preventDefault()} onClick={() => runFormat(() => wrapSelection(viewRef.current!, "**"))}>
            <b>B</b>
          </button>
          <button type="button" title="斜体 (⌘I)" onMouseDown={(e) => e.preventDefault()} onClick={() => runFormat(() => wrapSelection(viewRef.current!, "*"))}>
            <i>I</i>
          </button>
          <button type="button" title="行内代码 (⌘E)" onMouseDown={(e) => e.preventDefault()} onClick={() => runFormat(() => wrapSelection(viewRef.current!, "`"))}>
            {"</>"}
          </button>
          <button type="button" title="链接 (⌘K)" onMouseDown={(e) => e.preventDefault()} onClick={() => runFormat(() => wrapSelection(viewRef.current!, "[", "](https://)", "链接文字"))}>
            链接
          </button>
          <span className="xy-toolbar-sep" aria-hidden="true" />
          <button type="button" title="引用" onMouseDown={(e) => e.preventDefault()} onClick={() => runFormat(() => prefixLine(viewRef.current!, "> "))}>
            引用
          </button>
          <button type="button" title="无序列表" onMouseDown={(e) => e.preventDefault()} onClick={() => runFormat(() => prefixLine(viewRef.current!, "- "))}>
            列表
          </button>
          <button type="button" title="任务列表" onMouseDown={(e) => e.preventDefault()} onClick={() => runFormat(() => prefixLine(viewRef.current!, "- [ ] "))}>
            待办
          </button>
          <button type="button" title="代码块" onMouseDown={(e) => e.preventDefault()} onClick={() => insertBlockOnNewLine("```ts\n// 在这里输入代码\n```")}>
            代码块
          </button>
          <button type="button" title="星屿提示框" onMouseDown={(e) => e.preventDefault()} onClick={() => insertBlockOnNewLine(":::tip\n在这里写重点说明。\n:::")}>
            提示框
          </button>
          <button type="button" title="表格" onMouseDown={(e) => e.preventDefault()} onClick={() => insertBlockOnNewLine("| 项目 | 说明 |\n| --- | --- |\n| 示例 | 内容 |")}>
            表格
          </button>
        </div>
        {toolbarRight ? <div className="xy-editor-toolbar-right">{toolbarRight}</div> : null}
      </div>

      <div className="xy-editor-body-scroll">
        {headerSlot}
        <div className="xy-editor-host" ref={hostRef} />
      </div>

      <div className="xy-editor-statusbar">
        <div className="xy-editor-statusbar-left">
          <span>{mode === "live" ? "即时渲染" : "Markdown 源码"}</span>
          <i>·</i>
          <span>{charCount} 字</span>
          <i>·</i>
          <span>{lineCount} 行</span>
        </div>
        <div className="xy-editor-statusbar-right">
          <span className="xy-editor-hint">输入 / 插入块 · ⌘/ 切源码 · Ctrl+V 粘贴图片</span>
          {attachments && (
            <button
              type="button"
              className={`xy-editor-attach-btn ${uploadState}`}
              onClick={openAttachmentManager}
              aria-haspopup="dialog"
            >
              {uploadState === "uploading" ? "上传中…" : `附件 (${attachmentItems.length})`}
            </button>
          )}
        </div>
      </div>

      {attachments && (
        <EditorAttachmentDrawer
          open={managerOpen}
          postId={postId}
          uploadState={uploadState}
          loading={managerLoading}
          message={managerMessage}
          items={attachmentItems}
          onClose={() => setManagerOpen(false)}
          onUploadFiles={uploadFiles}
          onInsert={insertAttachment}
          onCopyLink={copyAttachmentLink}
          onDelete={deleteManagedAttachment}
        />
      )}
    </div>
  );
}

import "vditor/dist/index.css";
import { useEffect, useImperativeHandle, useRef, type Ref } from "react";
import type Vditor from "vditor";
import { mermaidAppearance } from "@/features/markdown/mermaid-theme";
import {
  parseInlineVaultToken,
  parseVaultBlock,
  subscribeKeySession,
  tryOpenVaultEnvelopeWithLeases,
} from "@/features/crypto/vault";
import { request } from "../studio-kit";
import { EDITOR_BLOCKS } from "./blocks-catalog";

export type VditorSurfaceHandle = {
  currentMarkdown: () => string;
  insertBlock: (snippet: string) => void;
  replaceSelection: (snippet: string, inline?: boolean) => boolean;
  setMarkdown: (next: string) => void;
  getSelection: () => string;
  focus: () => void;
  scrollToHeading: (headingText: string, orderIndex: number) => void;
};

type UploadBlobRecord = {
  id: string;
  original_filename: string;
  lifecycle_state: string;
};

async function uploadBlobFile(file: File, demo: boolean): Promise<{ name: string; url: string }> {
  if (demo) {
    return { name: file.name, url: URL.createObjectURL(file) };
  }
  const session = await request<{ id: string }>("/api/v1/blobs/upload-sessions", {
    method: "POST",
    body: JSON.stringify({ filename: file.name }),
  });
  const record = await request<UploadBlobRecord>("/api/v1/blobs/" + encodeURIComponent(session.id) + "/content", {
    method: "PUT",
    body: file,
    headers: { "Content-Type": "application/octet-stream" },
  });
  if (record.lifecycle_state !== "finalized") {
    throw new Error("Upload incomplete");
  }
  return {
    name: record.original_filename || file.name,
    url: "/api/engine/api/v1/blobs/" + encodeURIComponent(record.id),
  };
}

function escapeHtml(text: string): string {
  return text
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll("\"", "&quot;");
}

/**
 * 基于自托管 Vditor 引擎的富交互 Markdown 创作画布。
 * - `ir` 模式提供类 Typora 的即时渲染体验；
 * - `sv` 模式提供纯语法高亮源码编辑（配合右侧星屿原生预览分屏）；
 * - 内置 `/` 斜杠块命令检索、图片粘贴上传与深浅色主题联动。
 */
export default function VditorSurface({
  ref,
  initialValue,
  editorMode,
  lang,
  demo,
  disabled,
  placeholder,
  onChange,
  onUploadError,
  onEditVaultSource,
}: {
  ref?: Ref<VditorSurfaceHandle>;
  initialValue: string;
  editorMode: "ir" | "sv";
  lang: "zh" | "en";
  demo: boolean;
  disabled?: boolean;
  placeholder: string;
  onChange: (next: string) => void;
  onUploadError?: (msg: string) => void;
  onEditVaultSource?: (target: { rawSource: string; isInline: boolean; anchor: { left: number; top: number; bottom: number } }) => void;
}) {
  const hostRef = useRef<HTMLDivElement>(null);
  const editorRef = useRef<Vditor | null>(null);
  const readyRef = useRef(false);
  const latestValueRef = useRef(initialValue);
  const onChangeRef = useRef(onChange);
  const onUploadErrorRef = useRef(onUploadError);
  const onEditVaultSourceRef = useRef(onEditVaultSource);

  useEffect(() => {
    onChangeRef.current = onChange;
    onUploadErrorRef.current = onUploadError;
    onEditVaultSourceRef.current = onEditVaultSource;
  }, [onChange, onUploadError, onEditVaultSource]);

  useImperativeHandle(ref, () => ({
    currentMarkdown() {
      return readyRef.current && editorRef.current ? editorRef.current.getValue() : latestValueRef.current;
    },
    insertBlock(snippet: string) {
      const editor = editorRef.current;
      const clean = snippet.startsWith("\n") ? snippet : "\n" + snippet + "\n";
      if (editor && readyRef.current) {
        editor.focus();
        editor.insertValue(clean, true);
        const updated = editor.getValue();
        latestValueRef.current = updated;
        onChangeRef.current(updated);
      } else {
        const base = latestValueRef.current;
        const sep = base && !base.endsWith("\n") ? "\n\n" : "";
        const updated = base + sep + snippet.trim() + "\n";
        latestValueRef.current = updated;
        onChangeRef.current(updated);
      }
    },
    replaceSelection(snippet: string, inline = false) {
      const editor = editorRef.current;
      if (!editor || !readyRef.current) return false;
      const sel = editor.getSelection() ?? "";
      if (!sel.trim()) return false;
      editor.focus();
      editor.deleteValue();
      const clean = inline ? snippet : (snippet.startsWith("\n") ? snippet : "\n" + snippet + "\n");
      editor.insertValue(clean, true);
      const updated = editor.getValue();
      latestValueRef.current = updated;
      onChangeRef.current(updated);
      return true;
    },
    setMarkdown(next: string) {
      latestValueRef.current = next;
      if (editorRef.current && readyRef.current) {
        editorRef.current.setValue(next);
      }
    },
    getSelection() {
      if (editorRef.current && readyRef.current) {
        return editorRef.current.getSelection() ?? "";
      }
      return "";
    },
    focus() {
      if (editorRef.current && readyRef.current) {
        editorRef.current.focus();
      }
    },
    scrollToHeading(headingText: string, orderIndex: number) {
      const host = hostRef.current;
      if (!host) return;
      const headings = Array.from(host.querySelectorAll<HTMLElement>(".vditor-ir h1, .vditor-ir h2, .vditor-ir h3"));
      const target = headings[orderIndex] ?? headings.find(h => h.textContent?.replace(/^#+\s*/, "").trim() === headingText);
      if (target) {
        target.scrollIntoView({ behavior: "smooth", block: "center" });
        return;
      }
      const svPre = host.querySelector<HTMLElement>(".vditor-sv");
      if (svPre) {
        svPre.focus();
      }
    },
  }), []);

  useEffect(() => {
    const editor = editorRef.current;
    if (!editor || !readyRef.current) return;
    if (disabled) editor.disabled();
    else editor.enable();
  }, [disabled]);

  useEffect(() => {
    let disposed = false;
    let instance: Vditor | null = null;
    readyRef.current = false;
    const host = hostRef.current;
    if (!host) return;

    const applyTheme = (target?: Vditor | null) => {
      const isDark = document.documentElement.dataset.theme === "dark";
      host.classList.toggle("vditor--dark", isDark);
      if (target && readyRef.current) {
        target.setTheme(
          isDark ? "dark" : "classic",
          isDark ? "dark" : "light",
          isDark ? "dracula" : "github",
          "/vditor/dist/css/content-theme",
        );
      }
    };

    const configureVditorMermaid = (event: Event) => {
      const script = event.target;
      if (!(script instanceof HTMLScriptElement) || script.id !== "vditorMermaidScript") return;
      const runtime = (window as Window & {
        mermaid?: { initialize?: (config: Record<string, unknown>) => void; __xingyuConfigured?: boolean };
      }).mermaid;
      if (!runtime?.initialize || runtime.__xingyuConfigured) return;
      const initialize = runtime.initialize.bind(runtime);
      runtime.initialize = config => {
        const appearance = mermaidAppearance(document.documentElement.dataset.theme === "dark");
        return initialize({
          ...config,
          ...appearance,
          flowchart: { ...((config.flowchart as Record<string, unknown>) ?? {}), ...appearance.flowchart },
        });
      };
      runtime.__xingyuConfigured = true;
    };

    const keepHintVisible = (event: KeyboardEvent) => {
      if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
      window.requestAnimationFrame(() => {
        host.querySelector<HTMLElement>(".vditor-hint--current")?.scrollIntoView({ block: "nearest" });
      });
    };

    const vaultHitFromEvent = (target: EventTarget | null) => {
      const el = target instanceof Element ? target : null;
      if (!el) return null;
      const inlineNode = el.closest<HTMLElement>("[data-xingyu-inline-vault='1']");
      if (inlineNode) {
        const btn = inlineNode.querySelector<HTMLElement>(":scope > .wr-ir-ivault") || inlineNode;
        const codeText = (inlineNode.querySelector<HTMLElement>("code")?.textContent ?? "").trim();
        const rawSource = codeText.startsWith("xyv1:") ? `\`${codeText}\`` : (btn.getAttribute("data-raw") || "");
        return rawSource ? { isInline: true, rawSource, anchorEl: btn } : null;
      }
      const pill = el.closest<HTMLElement>("[data-xingyu-vault-node='1'] .wr-ir-vault-pill");
      if (pill) {
        const node = pill.closest<HTMLElement>("[data-xingyu-vault-node='1']");
        const codeText = (node?.querySelector<HTMLElement>(".vditor-ir__preview code")?.textContent ?? "").trim();
        const rawSource = codeText.startsWith("{") ? codeText : (pill.getAttribute("data-raw") || "");
        const anchorEl = pill.querySelector<HTMLElement>(".wr-ir-ivault") || pill;
        return rawSource ? { isInline: false, rawSource, anchorEl } : null;
      }
      return null;
    };

    const handleVaultMouseDownCapture = (event: MouseEvent) => {
      if (!vaultHitFromEvent(event.target)) return;
      event.preventDefault();
      event.stopPropagation();
    };

    const handleVaultClickCapture = (event: MouseEvent) => {
      const hit = vaultHitFromEvent(event.target);
      if (!hit) return;
      event.preventDefault();
      event.stopPropagation();
      const r = hit.anchorEl.getBoundingClientRect();
      onEditVaultSourceRef.current?.({
        rawSource: hit.rawSource,
        isInline: hit.isInline,
        anchor: { left: r.left, top: r.top, bottom: r.bottom },
      });
    };

    document.addEventListener("load", configureVditorMermaid, true);
    host.addEventListener("keydown", keepHintVisible, true);
    host.addEventListener("mousedown", handleVaultMouseDownCapture, true);
    host.addEventListener("click", handleVaultClickCapture, true);
    const themeObserver = new MutationObserver(() => applyTheme(editorRef.current));
    themeObserver.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
    applyTheme(null);

    let vaultRaf = 0;
    const syncVaultPills = () => {
      if (disposed || !hostRef.current) return;
      // 1. Inline seamless tokens (`xyv1:...`) inside paragraphs/lists
      const inlineNodes = hostRef.current.querySelectorAll<HTMLElement>('.vditor-ir__node[data-type="code"]');
      inlineNodes.forEach(node => {
        const codeEl = node.querySelector<HTMLElement>(":scope > code") || node.querySelector<HTMLElement>("code");
        if (!codeEl) return;
        const rawCode = (codeEl.textContent ?? "").trim();
        if (!rawCode.startsWith("xyv1:")) return;
        const markdownToken = "`" + rawCode + "`";
        node.setAttribute("data-xingyu-inline-vault", "1");
        let dotsBtn = node.querySelector<HTMLButtonElement>(":scope > .wr-ir-ivault");
        if (!dotsBtn) {
          dotsBtn = document.createElement("button");
          dotsBtn.type = "button";
          dotsBtn.className = "wr-ir-ivault";
          dotsBtn.setAttribute("contenteditable", "false");
          dotsBtn.setAttribute("aria-label", lang === "zh" ? "加密字段，点击查看" : "Encrypted secret");
          dotsBtn.title = lang === "zh" ? "点击输入口令 / 变回明文" : "Click to unlock or reveal";
          dotsBtn.addEventListener("mousedown", e => {
            e.preventDefault();
            e.stopPropagation();
          });
          dotsBtn.addEventListener("click", e => {
            e.preventDefault();
            e.stopPropagation();
            const r = dotsBtn!.getBoundingClientRect();
            const latestRaw = dotsBtn!.getAttribute("data-raw") || markdownToken;
            onEditVaultSourceRef.current?.({
              rawSource: latestRaw,
              isInline: true,
              anchor: { left: r.left, top: r.top, bottom: r.bottom },
            });
          });
          node.appendChild(dotsBtn);
        }
        const parsedInline = parseInlineVaultToken(rawCode);
        const inlineRes = parsedInline ? tryOpenVaultEnvelopeWithLeases(parsedInline) : { state: "locked-sm2" as const };
        if (inlineRes.state === "unlocked") {
          const val = inlineRes.secret.notes?.trim() || inlineRes.secret.password || inlineRes.secret.username || inlineRes.secret.title || "";
          if (dotsBtn.getAttribute("data-display") !== val) dotsBtn.setAttribute("data-display", val);
          if (dotsBtn.getAttribute("data-unlocked") !== "1") dotsBtn.setAttribute("data-unlocked", "1");
        } else {
          if (dotsBtn.getAttribute("data-display") !== "••••••••••••") dotsBtn.setAttribute("data-display", "••••••••••••");
          if (dotsBtn.getAttribute("data-unlocked") !== "0") dotsBtn.setAttribute("data-unlocked", "0");
        }
        if (dotsBtn.getAttribute("data-raw") !== markdownToken) {
          dotsBtn.setAttribute("data-raw", markdownToken);
        }
      });

      // 2. Fenced xingyu-vault code blocks -> quiet single-line `🔑 标题：••••••••••••`
      const nodes = hostRef.current.querySelectorAll<HTMLElement>('.vditor-ir__node[data-type="code-block"]');
      nodes.forEach(node => {
        const previewEl = node.querySelector<HTMLElement>(".vditor-ir__preview");
        const codeEl = previewEl?.querySelector<HTMLElement>("code");
        if (!previewEl || !codeEl) return;
        const rawText = (codeEl.textContent ?? "").trim();
        const isVault = codeEl.classList.contains("language-xingyu-vault") ||
          (rawText.startsWith("{") && (rawText.includes('"type": "xingyu-vault"') || rawText.includes('"type":"xingyu-vault"')));
        if (!isVault) return;
        let cardTitle = lang === "zh" ? "加密字段" : "Encrypted item";
        try {
          const parsed = JSON.parse(rawText) as { title?: string };
          if (parsed?.title?.trim()) cardTitle = parsed.title.trim();
        } catch {
          // keep fallback title
        }
        node.setAttribute("data-xingyu-vault-node", "1");
        let pill = previewEl.querySelector<HTMLElement>(".wr-ir-vault-pill");
        if (!pill) {
          pill = document.createElement("div");
          pill.className = "wr-ir-vault-pill";
          const titleSpan = document.createElement("span");
          titleSpan.className = "wr-ir-vault-title";
          const dotsBtn = document.createElement("button");
          dotsBtn.type = "button";
          dotsBtn.className = "wr-ir-ivault";
          dotsBtn.setAttribute("aria-label", lang === "zh" ? "加密字段，点击查看" : "Encrypted secret");
          dotsBtn.title = lang === "zh" ? "点击输入口令 / 变回明文" : "Click to unlock or reveal";
          dotsBtn.addEventListener("mousedown", e => {
            e.preventDefault();
            e.stopPropagation();
          });
          dotsBtn.addEventListener("click", e => {
            e.preventDefault();
            e.stopPropagation();
            const r = dotsBtn.getBoundingClientRect();
            const latestRaw = pill?.getAttribute("data-raw") || rawText;
            onEditVaultSourceRef.current?.({
              rawSource: latestRaw,
              isInline: false,
              anchor: { left: r.left, top: r.top, bottom: r.bottom },
            });
          });
          pill.appendChild(titleSpan);
          pill.appendChild(dotsBtn);
          previewEl.appendChild(pill);
        }
        const titleEl = pill.querySelector<HTMLElement>(".wr-ir-vault-title");
        const nextLabel = `🔑 ${cardTitle}：`;
        if (titleEl && titleEl.textContent !== nextLabel) titleEl.textContent = nextLabel;
        const btnEl = pill.querySelector<HTMLElement>(".wr-ir-ivault");
        if (btnEl) {
          const parsedBlock = parseVaultBlock(rawText);
          const blockRes = parsedBlock ? tryOpenVaultEnvelopeWithLeases(parsedBlock) : { state: "locked-sm2" as const };
          if (blockRes.state === "unlocked") {
            const val = blockRes.secret.password || blockRes.secret.notes?.trim() || blockRes.secret.username || blockRes.secret.title || "";
            if (btnEl.getAttribute("data-display") !== val) btnEl.setAttribute("data-display", val);
            if (btnEl.getAttribute("data-unlocked") !== "1") btnEl.setAttribute("data-unlocked", "1");
          } else {
            if (btnEl.getAttribute("data-display") !== "••••••••••••") btnEl.setAttribute("data-display", "••••••••••••");
            if (btnEl.getAttribute("data-unlocked") !== "0") btnEl.setAttribute("data-unlocked", "0");
          }
        }
        if (pill.getAttribute("data-raw") !== rawText) pill.setAttribute("data-raw", rawText);
      });
    };

    const scheduleVaultSync = () => {
      if (vaultRaf) window.cancelAnimationFrame(vaultRaf);
      vaultRaf = window.requestAnimationFrame(() => {
        vaultRaf = 0;
        syncVaultPills();
      });
    };

    const domObserver = new MutationObserver(scheduleVaultSync);
    domObserver.observe(host, { childList: true, subtree: true });
    const unsubLeases = subscribeKeySession(scheduleVaultSync);

    const slashItems = EDITOR_BLOCKS.map(item => {
      const title = lang === "zh" ? item.zhTitle : item.enTitle;
      const desc = lang === "zh" ? item.zhDesc : item.enDesc;
      const searchText = [item.id, ...item.aliases, title, desc].join(" ").toLowerCase();
      return {
        searchText,
        entry: {
          html: `<b>${escapeHtml(item.glyph)}</b><span class="wr-slash-copy"><strong>${escapeHtml(title)}</strong><small>${escapeHtml(desc)}</small></span>`,
          value: item.snippet,
        },
      };
    });

    host.inert = true;
    void (async () => {
      const { default: VditorRuntime } = await import("vditor");
      if (disposed || !hostRef.current) return;
      const isDark = document.documentElement.dataset.theme === "dark";
      instance = new VditorRuntime(hostRef.current, {
        cdn: "/vditor",
        value: latestValueRef.current,
        mode: editorMode,
        lang: lang === "zh" ? "zh_CN" : "en_US",
        theme: isDark ? "dark" : "classic",
        minHeight: 460,
        placeholder,
        tab: "  ",
        cache: { enable: false },
        toolbarConfig: { pin: false, hide: false },
        toolbar: [
          "undo",
          "redo",
          "|",
          "headings",
          "bold",
          "italic",
          "strike",
          "|",
          "check",
          "list",
          "ordered-list",
          "quote",
          "|",
          "code",
          "inline-code",
          "link",
          "table",
          "upload",
          "line",
        ],
        counter: { enable: false },
        preview: {
          mode: "editor",
          delay: 60,
          theme: {
            current: isDark ? "dark" : "light",
            path: "/vditor/dist/css/content-theme",
          },
          hljs: {
            enable: true,
            style: isDark ? "dracula" : "github",
          },
          markdown: {
            sanitize: true,
            toc: true,
            mark: true,
          },
        },
        hint: {
          delay: 0,
          extend: [
            {
              key: "/",
              hint: keyword => {
                const needle = keyword.trim().toLowerCase();
                return slashItems
                  .filter(item => !needle || item.searchText.includes(needle))
                  .map(item => item.entry);
              },
            },
          ],
        },
        upload: {
          multiple: true,
          accept: "image/jpeg,image/png,image/webp,image/gif,image/avif",
          max: 15 * 1024 * 1024,
          handler: async files => {
            const target = editorRef.current;
            if (!target || !files.length) return null;
            const lines: string[] = [];
            for (const file of files) {
              try {
                const uploaded = await uploadBlobFile(file, demo);
                const safeAlt = uploaded.name.replace(/[[\]]/g, "");
                lines.push(`![${safeAlt}](${uploaded.url})`);
              } catch (err) {
                onUploadErrorRef.current?.(
                  err instanceof Error ? err.message : (lang === "zh" ? "图片上传失败，请稍后重试。" : "Image upload failed."),
                );
              }
            }
            if (lines.length) {
              target.insertValue("\n" + lines.join("\n") + "\n", true);
              const updated = target.getValue();
              latestValueRef.current = updated;
              onChangeRef.current(updated);
            }
            return null;
          },
        },
        input: nextValue => {
          latestValueRef.current = nextValue;
          onChangeRef.current(nextValue);
          scheduleVaultSync();
        },
        after: () => {
          if (disposed || !instance) return;
          readyRef.current = true;
          editorRef.current = instance;
          applyTheme(instance);
          if (latestValueRef.current !== instance.getValue()) {
            instance.setValue(latestValueRef.current);
          }
          if (disabled) instance.disabled();
          host.inert = false;
          scheduleVaultSync();
        },
      });
    })();

    return () => {
      disposed = true;
      if (vaultRaf) window.cancelAnimationFrame(vaultRaf);
      unsubLeases();
      domObserver.disconnect();
      themeObserver.disconnect();
      document.removeEventListener("load", configureVditorMermaid, true);
      host.removeEventListener("keydown", keepHintVisible, true);
      host.removeEventListener("mousedown", handleVaultMouseDownCapture, true);
      host.removeEventListener("click", handleVaultClickCapture, true);
      if (instance && readyRef.current && (instance as Vditor & { vditor?: { element?: HTMLElement } }).vditor?.element) {
        instance.destroy();
      }
      if (editorRef.current === instance) editorRef.current = null;
      readyRef.current = false;
    };
    // We intentionally remount Vditor only when switching editorMode ("ir" <-> "sv") or locale/demo.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [editorMode, lang, demo]);

  return <div className="wr-vditor-shell" data-editor-mode={editorMode}>
    <div ref={hostRef} className="wr-vditor-host" aria-label={lang === "zh" ? "Markdown 正文编辑器" : "Markdown editor"} />
  </div>;
}

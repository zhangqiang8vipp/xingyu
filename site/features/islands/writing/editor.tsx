import { lazy, Suspense, useCallback, useDeferredValue, useEffect, useEffectEvent, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { estimateReadingMinutes } from "@/app/content-utils";
import { syncBlindedSearchIndex } from "@/features/crypto/client-sync";
import {
  E2EE_SUITE,
  getUnlockedKeySession,
  markdownContainsVault,
  openE2eeDocument,
  parseE2eeDocument,
  parseInlineVaultToken,
  sealE2eeDocument,
  sealInlineVaultToken,
  sealVaultBlock,
  setUnlockedKeySession,
  subscribeKeySession,
  type DocumentSecretPayload,
  type UnlockedKeyIdentity,
} from "@/features/crypto/vault";
import { Icon } from "../icons";
import { MinimapOutline } from "../overflow-kit";
import { request, studioUrl } from "../studio-kit";
import { Kbd, SelectMenu, TagPillsInput } from "../ui-kit";
import { useRegisterAskContext } from "../global-ask/context-bus";
import { useRegisterEditorBridge } from "../global-ask/editor-bridge";
import type { Writer } from "./api";
import { EDITOR_BLOCKS, extractOutline, type EditorBlockCategory, type EditorBlockItem } from "./blocks-catalog";
import { Modal, Pending, useRead, useTask } from "./common";
import type { Draft, Space } from "./demo";
import { PublishDialog } from "./publish";
import { HistoryDialog, ReviewDialog } from "./review";
import { KeyUnlockBox, loadKnownRecipients, VaultSealDialog, InlineVaultPopover, CipherPreviewPanel, ModeSwitchDialog, type CipherSnapshot, type InlineVaultTarget } from "./vault-dialog";
import { LegacyEncryptDialog } from "./legacy-encrypt-dialog";
import type { VditorSurfaceHandle } from "./vditor-surface";

const Markdown = lazy(() => import("@/features/markdown/MarkdownRenderer"));
const VditorSurface = lazy(() => import("./vditor-surface"));

export function Editor({ api, docId, spaceId }: { api: Writer; docId: string; spaceId: string }) {
  const { t, get, spaces: getSpaces } = api;
  const state = useRead(useCallback(async () => {
    const [spaces, draft] = await Promise.all([getSpaces(), docId ? get(docId) : undefined]);
    return { spaces, draft };
  }, [getSpaces, get, docId]));
  if (!state.data) return <Pending state={state} t={t} />;
  if (!state.data.spaces.length && !state.data.draft) {
    return <p className="wr-empty">{t("请联系管理员分配空间后开始写作。", "Ask your administrator for a space before writing.")}</p>;
  }
  return <Workspace api={api} spaceId={spaceId} {...state.data} />;
}

function BlockPalettePopover({
  anchor,
  host,
  t,
  lang,
  onPick,
  onClose,
}: {
  anchor: { top: number; left: number };
  host: HTMLElement;
  t: Writer["t"];
  lang: "zh" | "en";
  onPick: (block: EditorBlockItem) => void;
  onClose: () => void;
}) {
  const boxRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const [query, setQuery] = useState("");
  const [cat, setCat] = useState<"all" | EditorBlockCategory>("all");
  const [activeIdx, setActiveIdx] = useState(0);

  const filtered = useMemo(() => {
    const needle = query.trim().toLowerCase();
    return EDITOR_BLOCKS.filter(item => {
      if (cat !== "all" && item.category !== cat) return false;
      if (!needle) return true;
      return [item.id, ...item.aliases, item.zhTitle, item.enTitle, item.zhDesc, item.enDesc]
        .some(field => field.toLowerCase().includes(needle));
    });
  }, [query, cat]);

  useEffect(() => {
    requestAnimationFrame(() => inputRef.current?.focus());
    function onPointer(event: PointerEvent) {
      if (boxRef.current && !boxRef.current.contains(event.target as Node)) onClose();
    }
    document.addEventListener("pointerdown", onPointer);
    return () => document.removeEventListener("pointerdown", onPointer);
  }, [onClose]);

  const categories: readonly [typeof cat, string][] = [
    ["all", t("全部", "All")],
    ["typography", t("基础排版", "Basic")],
    ["advanced", t("专业内容", "Rich")],
    ["xingyu", t("星屿组件", "Interactive")],
  ];

  const safeIdx = filtered.length ? Math.min(activeIdx, filtered.length - 1) : 0;

  return createPortal(
    <div
      ref={boxRef}
      role="dialog"
      aria-label={t("插入内容块", "Insert content block")}
      className="wr-block-popover"
      style={{
        top: Math.max(12, Math.min(anchor.top, window.innerHeight - 430)),
        left: Math.max(12, Math.min(anchor.left, window.innerWidth - 356)),
      }}
      onKeyDown={e => {
        if (e.key === "Escape") {
          e.preventDefault();
          onClose();
        } else if (e.key === "ArrowDown" && filtered.length) {
          e.preventDefault();
          const next = (safeIdx + 1) % filtered.length;
          setActiveIdx(next);
          requestAnimationFrame(() => {
            boxRef.current?.querySelector<HTMLElement>(`[data-blk-idx="${next}"]`)?.scrollIntoView({ block: "nearest" });
          });
        } else if (e.key === "ArrowUp" && filtered.length) {
          e.preventDefault();
          const next = (safeIdx - 1 + filtered.length) % filtered.length;
          setActiveIdx(next);
          requestAnimationFrame(() => {
            boxRef.current?.querySelector<HTMLElement>(`[data-blk-idx="${next}"]`)?.scrollIntoView({ block: "nearest" });
          });
        } else if (e.key === "Enter" && filtered[safeIdx]) {
          e.preventDefault();
          onPick(filtered[safeIdx]!);
        }
      }}
    >
      <div className="wr-block-search">
        <Icon name="search" size={15} />
        <input
          ref={inputRef}
          type="search"
          value={query}
          placeholder={t("搜索标题、表格、流程图、指标卡…", "Filter blocks (table, diagram, callout…)")}
          aria-label={t("搜索内容块", "Filter blocks")}
          onChange={e => {
            setQuery(e.target.value);
            setActiveIdx(0);
          }}
        />
        <Kbd>Esc</Kbd>
      </div>
      <div className="wr-block-cats" role="tablist">
        {categories.map(([id, label]) => (
          <button
            key={id}
            type="button"
            role="tab"
            aria-selected={cat === id}
            onClick={() => {
              setCat(id);
              setActiveIdx(0);
            }}
          >
            {label}
          </button>
        ))}
      </div>
      <div className="wr-block-list" role="listbox">
        {filtered.length === 0 && (
          <p className="wr-block-empty">{t("没有匹配的区块模板", "No matching blocks")}</p>
        )}
        {filtered.map((item, idx) => (
          <button
            key={item.id}
            type="button"
            role="option"
            data-blk-idx={idx}
            aria-selected={idx === safeIdx}
            className="wr-block-item"
            onMouseEnter={() => setActiveIdx(idx)}
            onClick={() => onPick(item)}
          >
            <span className="wr-block-glyph" data-cat={item.category}>{item.glyph}</span>
            <span className="wr-block-copy">
              <strong>{lang === "zh" ? item.zhTitle : item.enTitle}</strong>
              <small>{lang === "zh" ? item.zhDesc : item.enDesc}</small>
            </span>
            <code className="wr-block-slash">/{item.aliases[0]}</code>
          </button>
        ))}
      </div>
    </div>,
    host,
  );
}

type PlainBaseline = {
  title: string;
  summary: string;
  tags: string[];
  text: string;
  isE2EE: boolean;
  maskTitle: string;
};

function resolveInitialDraft(draft?: Draft): {
  unlocked: boolean;
  unlockError: string;
  baseline: PlainBaseline;
} {
  if (!draft) {
    return {
      unlocked: true,
      unlockError: "",
      baseline: { title: "", summary: "", tags: [], text: "", isE2EE: false, maskTitle: "" },
    };
  }
  if (!draft.e2ee_enabled) {
    return {
      unlocked: true,
      unlockError: "",
      baseline: {
        title: draft.title,
        summary: draft.summary ?? "",
        tags: draft.tags ?? [],
        text: draft.content_markdown ?? "",
        isE2EE: false,
        maskTitle: "",
      },
    };
  }
  const env = parseE2eeDocument(draft.content_markdown);
  if (!env) {
    return {
      unlocked: true,
      unlockError: "",
      baseline: {
        title: draft.title,
        summary: draft.summary ?? "",
        tags: draft.tags ?? [],
        text: draft.content_markdown ?? "",
        isE2EE: true,
        maskTitle: draft.title,
      },
    };
  }
  const ks = getUnlockedKeySession();
  if (!ks) {
    return {
      unlocked: false,
      unlockError: "",
      baseline: { title: draft.title, summary: "", tags: [], text: "", isE2EE: true, maskTitle: env.mask_title },
    };
  }
  try {
    const opened = openE2eeDocument(env, ks.privateHex);
    return {
      unlocked: true,
      unlockError: "",
      baseline: {
        title: opened.title,
        summary: opened.summary ?? "",
        tags: opened.tags ?? [],
        text: opened.content_markdown ?? "",
        isE2EE: true,
        maskTitle: env.mask_title,
      },
    };
  } catch (err) {
    return {
      unlocked: false,
      unlockError: err instanceof Error ? err.message : String(err),
      baseline: { title: draft.title, summary: "", tags: [], text: "", isE2EE: true, maskTitle: env.mask_title },
    };
  }
}

function Workspace({ api, spaces, draft, spaceId }: { api: Writer; spaces: Space[]; draft?: Draft; spaceId: string }) {
  const { t, demo } = api;
  const initialState = useMemo(() => resolveInitialDraft(draft), [draft]);
  const [saved, setSaved] = useState(draft);
  const [baseline, setBaseline] = useState<PlainBaseline>(initialState.baseline);
  const [sealedUnlocked, setSealedUnlocked] = useState(initialState.unlocked);
  const [unlockErr, setUnlockErr] = useState(initialState.unlockError);
  const [isE2EE, setIsE2EE] = useState(initialState.baseline.isE2EE);
  const [maskTitle, setMaskTitle] = useState(initialState.baseline.maskTitle);
  const [title, setTitle] = useState(initialState.baseline.title);
  const [text, setText] = useState(initialState.baseline.text);
  const [summary, setSummary] = useState(initialState.baseline.summary);
  const [tagList, setTagList] = useState<string[]>(() => initialState.baseline.tags);
  const [keySession, setKeySession] = useState<UnlockedKeyIdentity | null>(() => getUnlockedKeySession());
  const [vaultModalOpen, setVaultModalOpen] = useState(false);
  const [editingVaultTarget, setEditingVaultTarget] = useState<InlineVaultTarget | null>(null);
  const [scanLegacyOpen, setScanLegacyOpen] = useState(false);
  const [selectionToSeal, setSelectionToSeal] = useState<string | null>(null);
  const [cipherPreview, setCipherPreview] = useState<CipherSnapshot | null>(null);
  const [modeSwitchTarget, setModeSwitchTarget] = useState<"private" | "public" | null>(null);
  const [autoPurgeOnSave, setAutoPurgeOnSave] = useState(false);
  const [unlockModalMode, setUnlockModalMode] = useState<"enable-e2ee" | "save-e2ee" | "seal-selection" | null>(null);
  const [selected, setSelected] = useState(draft?.space_id ?? (spaces.some(s => s.id === spaceId) ? spaceId : spaces[0]?.id ?? ""));
  const [mode, setMode] = useState<"write" | "split" | "preview">("write");
  const [outlineOpen, setOutlineOpen] = useState(true);
  const [paletteState, setPaletteState] = useState<{ anchor: { top: number; left: number }; host: HTMLElement } | null>(null);
  const [dialog, setDialog] = useState<"history" | "review" | "publish">();
  const [rtSession, setRtSession] = useState("");
  const [notice, setNotice] = useState("");

  const task = useTask(t);
  const surfaceRef = useRef<VditorSurfaceHandle>(null);
  const previewPaneRef = useRef<HTMLElement>(null);
  const insertBtnRef = useRef<HTMLButtonElement>(null);
  const headingRef = useRef<HTMLInputElement>(null);

  const metaEditable = sealedUnlocked;
  const dirty = sealedUnlocked && (
    isE2EE !== baseline.isE2EE ||
    (isE2EE && maskTitle !== baseline.maskTitle) ||
    title !== baseline.title ||
    text !== baseline.text ||
    (metaEditable && (summary !== baseline.summary || tagList.join("\u0000") !== baseline.tags.join("\u0000")))
  );

  const preview = useDeferredValue(text);
  const headings = useMemo(() => extractOutline(preview), [preview]);
  const charCount = useMemo(() => Array.from(text.replace(/\s/g, "")).length, [text]);
  const paraCount = useMemo(
    () => (text.trim() ? text.trim().split(/\n\s*\n/).filter(Boolean).length : 0),
    [text],
  );
  const activeSpaceName = useMemo(
    () => spaces.find(s => s.id === selected)?.name ?? "",
    [selected, spaces],
  );

  function applyUnlockedIdentity(id: UnlockedKeyIdentity | null) {
    setKeySession(id);
    if (!id || sealedUnlocked || !saved?.e2ee_enabled) return;
    const env = parseE2eeDocument(saved.content_markdown);
    if (!env) return;
    try {
      const opened = openE2eeDocument(env, id.privateHex);
      const nextBase: PlainBaseline = {
        title: opened.title,
        summary: opened.summary ?? "",
        tags: opened.tags ?? [],
        text: opened.content_markdown ?? "",
        isE2EE: true,
        maskTitle: env.mask_title,
      };
      setBaseline(nextBase);
      setTitle(nextBase.title);
      setSummary(nextBase.summary);
      setTagList(nextBase.tags);
      setText(nextBase.text);
      setMaskTitle(nextBase.maskTitle);
      setSealedUnlocked(true);
      setUnlockErr("");
      surfaceRef.current?.setMarkdown(nextBase.text);
    } catch (err) {
      setUnlockErr(err instanceof Error ? err.message : String(err));
    }
  }

  const onSessionChange = useEffectEvent(() => applyUnlockedIdentity(getUnlockedKeySession()));

  useEffect(() => {
    return subscribeKeySession(() => onSessionChange());
  }, []);

  useRegisterAskContext(20, {
    surface: "studio",
    kind: "editor_draft",
    lang: api.lang,
    demo,
    documentId: saved?.id,
    spaceId: selected,
    spaceName: activeSpaceName,
    title: sealedUnlocked ? (title.trim() || t("未命名草稿", "Untitled draft")) : t("🔒 待解锁私密文章", "🔒 Locked private doc"),
    content: sealedUnlocked ? (summary.trim() ? `${summary.trim()}\n\n${text}` : text) : "",
    bottomOffset: 52,
  });

  const liveEditorStateRef = useRef({ saved, selected, title, summary, tagList, text, dirty });
  useEffect(() => {
    liveEditorStateRef.current = { saved, selected, title, summary, tagList, text, dirty };
  }, [saved, selected, title, summary, tagList, text, dirty]);

  const editorBridgeCtrl = useMemo(
    () => ({
      getSnapshot: () => {
        const cur = liveEditorStateRef.current;
        return {
          documentId: cur.saved?.id,
          spaceId: cur.selected,
          title: cur.title,
          summary: cur.summary,
          tags: [...cur.tagList],
          markdown: cur.text,
          dirty: cur.dirty,
        };
      },
      setDocumentFields: (patch: { title?: string; summary?: string; tags?: string[]; markdown?: string }) => {
        if (patch.title !== undefined) setTitle(patch.title);
        if (patch.summary !== undefined) setSummary(patch.summary);
        if (patch.tags !== undefined) setTagList(patch.tags);
        if (patch.markdown !== undefined) {
          setText(patch.markdown);
          surfaceRef.current?.setMarkdown(patch.markdown);
        }
        setNotice(t("已应用 AI 编辑", "Applied AI edit"));
      },
      insertBlockAtCursor: (snippet: string) => {
        surfaceRef.current?.insertBlock(snippet);
      },
      saveNow: () => save(),
    }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [t],
  );
  useRegisterEditorBridge(editorBridgeCtrl);

  async function toggleRealtime() {
    if (!saved) return;
    await task.run(async () => {
      if (!rtSession) {
        if (demo) {
          setRtSession("rt-" + saved.id.slice(0, 6));
          setNotice(t("实时协同会话已开启", "Realtime collaboration active"));
        } else {
          const res = await request<{ id: string }>("/api/v1/realtime/sessions", {
            method: "POST",
            body: JSON.stringify({ document_id: saved.id }),
          });
          setRtSession(res.id);
          setNotice(t("实时协同会话已开启", "Realtime collaboration active"));
        }
      } else {
        if (!demo) {
          await request("/api/v1/realtime/sessions/" + encodeURIComponent(rtSession) + "/flush", {
            method: "POST",
            body: JSON.stringify({ content_markdown: text }),
          });
        }
        setRtSession("");
        setNotice(t("协同会话已落盘为新版本", "Realtime session flushed to version"));
      }
    });
  }

  function accept(doc: Draft, explicitBaseline?: PlainBaseline) {
    setSaved(doc);
    if (explicitBaseline) {
      setBaseline(explicitBaseline);
      setTitle(explicitBaseline.title);
      setText(explicitBaseline.text);
      setSummary(explicitBaseline.summary);
      setTagList(explicitBaseline.tags);
      setIsE2EE(explicitBaseline.isE2EE);
      setMaskTitle(explicitBaseline.maskTitle);
      setSealedUnlocked(true);
    } else {
      const next = resolveInitialDraft(doc);
      setBaseline(next.baseline);
      setSealedUnlocked(next.unlocked);
      setUnlockErr(next.unlockError);
      setIsE2EE(next.baseline.isE2EE);
      setMaskTitle(next.baseline.maskTitle);
      setTitle(next.baseline.title);
      setText(next.baseline.text);
      setSummary(next.baseline.summary);
      setTagList(next.baseline.tags);
      surfaceRef.current?.setMarkdown(next.baseline.text);
    }
    setDialog(undefined);
    task.clear();
    setNotice((doc.e2ee_enabled ? "🔐 " : "") + t("已保存", "Saved") + " · v" + doc.head_version);
    if (!saved) history.replaceState(history.state, "", studioUrl("editor", demo, { doc: doc.id, space: doc.space_id }));
  }

  function performSaveWithKey(activeKey: UnlockedKeyIdentity | null, after?: "publish") {
    if (!sealedUnlocked) return;
    if (!title.trim()) {
      setNotice(t("请先填写文章标题。", "Add a title first."));
      headingRef.current?.focus();
      return;
    }
    if (after === "publish" && isE2EE) {
      setNotice(t("私密加密文章禁止公开发布。如需公开文章并只加密其中几段凭据，请切换为公开文档并嵌入“国密密码组件”。", "Encrypted documents cannot be published publicly. Switch to normal mode and embed Vault cards instead."));
      return;
    }
    // 保存快捷键可能早于编辑器的延迟输入回调，直接取当前 Markdown。
    const markdown = surfaceRef.current?.currentMarkdown() ?? text;
    if (saved && !dirty && markdown === text) {
      if (after) setDialog(after);
      return;
    }
    if (isE2EE && !activeKey) {
      setUnlockModalMode("save-e2ee");
      return;
    }
    setNotice("");
    void task.run(async () => {
      if (isE2EE && activeKey) {
        const recipients = loadKnownRecipients(activeKey);
        const payload: DocumentSecretPayload = {
          title: title.trim(),
          summary: summary.trim(),
          tags: tagList,
          content_markdown: markdown,
        };
        const env = sealE2eeDocument(payload, recipients, maskTitle.trim() || undefined);
        const next = await api.save({
          title: env.mask_title,
          space_id: selected,
          content_markdown: JSON.stringify(env),
          summary: "",
          tags: [],
          e2ee_enabled: true,
          e2ee_kid: env.kid,
          e2ee_alg: E2EE_SUITE,
        }, saved);
        accept(next, {
          title: payload.title,
          summary: payload.summary,
          tags: payload.tags,
          text: payload.content_markdown,
          isE2EE: true,
          maskTitle: env.mask_title,
        });
        if (!demo) {
          const syncedCount = await syncBlindedSearchIndex(next.id, payload, activeKey, recipients).catch(() => -1);
          const purgeNote = autoPurgeOnSave
            ? await api.purgePlaintext(next.id).then(n => ` · 已清理 ${n} 条历史明文`).catch(() => "")
            : "";
          setAutoPurgeOnSave(false);
          if (syncedCount >= 0) {
            setNotice(t(`🔐 密文与 ${syncedCount} 个盲化检索向量分片已同步${purgeNote}`, `🔐 Encrypted & synced ${syncedCount} blinded search chunks`));
          } else {
            setNotice(t(`🔐 密文已保存（盲化向量索引同步稍后重试）${purgeNote}`, "🔐 Saved ciphertext (blind search sync skipped)"));
          }
        } else if (autoPurgeOnSave) {
          await api.purgePlaintext(next.id).catch(() => 0);
          setAutoPurgeOnSave(false);
        }
        setCipherPreview(null);
        return;
      }

      const next = await api.save({
        title: title.trim(),
        space_id: selected,
        content_markdown: markdown,
        summary: summary.trim(),
        tags: tagList,
        ...(saved?.e2ee_enabled ? { e2ee_enabled: false, e2ee_kid: "", e2ee_alg: "" } : {}),
      }, saved);
      accept(next, {
        title: next.title,
        summary: next.summary ?? "",
        tags: next.tags ?? [],
        text: next.content_markdown,
        isE2EE: false,
        maskTitle: "",
      });
      if (after) setDialog(after);
    });
  }

  function save(after?: "publish") {
    performSaveWithKey(getUnlockedKeySession(), after);
  }

  function buildCipherSnapshot(): CipherSnapshot {
    let vaultCount = 0;
    const strippedLines = text
      .replace(/```xingyu-vault\s*\n([\s\S]*?)```/g, (_m, body: string) => {
        vaultCount++;
        try {
          const p = JSON.parse(body.trim()) as { title?: string };
          return `\n__VAULT_CARD__:${p.title || "加密凭据"}\n`;
        } catch {
          return "\n__VAULT_CARD__:加密凭据\n";
        }
      })
      .replace(/`xyv1:([A-Za-z0-9_-]+)`/g, full => {
        vaultCount++;
        const parsed = parseInlineVaultToken(full);
        return ` 🔐[${parsed?.title || "••••••••"}] `;
      })
      .split(/\r?\n/);

    const redactedLines: string[] = [];
    for (const raw of strippedLines) {
      const s = raw.trim();
      if (!s) continue;
      if (s.startsWith("__VAULT_CARD__:")) {
        redactedLines.push(`🔐 [国密密码组件 · ${s.slice("__VAULT_CARD__:".length)}]（对外始终锁定）`);
      } else {
        const prefix = /^(#{1,3})\s+/.exec(s);
        const barLen = Math.min(36, Math.max(8, Math.ceil(s.length * 0.6)));
        redactedLines.push((prefix ? `${prefix[1]} ` : "") + "█".repeat(barLen) + ` (${s.length} chars)`);
      }
      if (redactedLines.length >= 28) {
        redactedLines.push("…");
        break;
      }
    }

    const activeKs = getUnlockedKeySession();
    let computedMask = maskTitle.trim() || (isE2EE ? `🔒 私密文档 · ${(activeKs?.fingerprint || "e2ee").slice(0, 8)}` : title.trim() || t("未命名文档", "Untitled"));
    let envelopeJson: string | undefined;
    if (isE2EE && activeKs) {
      const env = sealE2eeDocument(
        { title: title.trim() || "未命名", summary: summary.trim(), tags: tagList, content_markdown: text },
        loadKnownRecipients(activeKs),
        maskTitle.trim() || undefined,
      );
      computedMask = env.mask_title;
      envelopeJson = JSON.stringify(env, null, 2);
    }
    return {
      isE2EE,
      maskTitle: computedMask,
      vaultCount,
      envelopeJson,
      redactedLines,
    };
  }

  function toggleCipherPreview() {
    if (!sealedUnlocked) return;
    setCipherPreview(prev => (prev ? null : buildCipherSnapshot()));
  }

  function applySelectionEncryption(pickedRaw: string, activeKey: UnlockedKeyIdentity) {
    const picked = pickedRaw.trim();
    if (!picked) return;
    const isSingleLine = !/[\r\n]/.test(picked) && picked.length <= 512;
    const recipients = loadKnownRecipients(activeKey);
    let snippet: string;
    if (isSingleLine) {
      snippet = sealInlineVaultToken(picked, recipients, t("私密字段", "Secret")).markdown;
    } else {
      const genericTitle = t("私密选区", "Sealed Text");
      const envelope = sealVaultBlock(
        { title: genericTitle, notes: picked },
        recipients,
        { publicTitle: genericTitle, mode: "text" },
      );
      snippet = "```xingyu-vault\n" + JSON.stringify(envelope, null, 2) + "\n```";
    }
    if (mode !== "preview" && surfaceRef.current?.replaceSelection(snippet, isSingleLine)) {
      setNotice(t(`🔐 已原地隐藏为密文（${picked.length} 字），点击 ••••• 可直接输入口令还原`, `🔐 Sealed selection (${picked.length} chars)`));
      return;
    }
    const idx = text.indexOf(pickedRaw);
    const matchIdx = idx >= 0 ? idx : text.indexOf(picked);
    const matchLen = idx >= 0 ? pickedRaw.length : picked.length;
    if (matchIdx >= 0) {
      const wrapped = isSingleLine ? snippet : "\n" + snippet + "\n";
      const nextText = text.slice(0, matchIdx) + wrapped + text.slice(matchIdx + matchLen);
      setText(nextText);
      surfaceRef.current?.setMarkdown(nextText);
      setNotice(t(`🔐 已原地隐藏为密文（${picked.length} 字）`, `🔐 Encrypted selection (${picked.length} chars)`));
      return;
    }
    insertRawSnippet(snippet);
    setNotice(t("🔐 已将选区内容加密并插入文稿", "🔐 Selection sealed and inserted"));
  }

  function handleEncryptSelection() {
    if (!sealedUnlocked) return;
    const editorSel = surfaceRef.current?.getSelection() ?? "";
    const domSel = typeof window !== "undefined" ? (window.getSelection()?.toString() ?? "") : "";
    const picked = (editorSel || domSel).trim();
    if (!picked) {
      setNotice(t("请先用鼠标拖选一段正文，再点「加密选中」（要填写账号密码表格请用「+ 插入组件 → 国密密码组件」）。", "Highlight text first to encrypt it in-place, or pick Vault Card from + Insert block."));
      return;
    }
    const activeKey = getUnlockedKeySession();
    if (!activeKey) {
      setSelectionToSeal(picked);
      setUnlockModalMode("seal-selection");
      return;
    }
    applySelectionEncryption(picked, activeKey);
  }

  function chooseDocumentMode(wantPrivate: boolean) {
    if (!sealedUnlocked || wantPrivate === isE2EE) return;
    if (wantPrivate) {
      if (!keySession) {
        setUnlockModalMode("enable-e2ee");
        return;
      }
      if (saved) {
        setModeSwitchTarget("private");
        return;
      }
      setIsE2EE(true);
      setCipherPreview(prev => (prev ? buildCipherSnapshot() : null));
      setNotice(t("已切换为私密文档（端到端加密保存 · 禁止公开发布）", "Switched to Private E2EE mode (cannot publish publicly)"));
    } else {
      if (saved?.e2ee_enabled) {
        setModeSwitchTarget("public");
        return;
      }
      setIsE2EE(false);
      setAutoPurgeOnSave(false);
      setNotice(t("已切换为普通文档（明文保存 · 可公开发布）", "Switched to Standard mode (publishable)"));
    }
  }

  function replaceVaultSnippetInDraft(rawSource: string, replacementMarkdown: string): boolean {
    const targetTrimmed = rawSource.trim();
    if (targetTrimmed.startsWith("`xyv1:") || targetTrimmed.startsWith("xyv1:")) {
      const tokenWithTicks = targetTrimmed.startsWith("`") ? targetTrimmed : `\`${targetTrimmed}\``;
      const idx = text.indexOf(tokenWithTicks);
      if (idx >= 0) {
        const nextText = text.slice(0, idx) + replacementMarkdown + text.slice(idx + tokenWithTicks.length);
        setText(nextText);
        surfaceRef.current?.setMarkdown(nextText);
        return true;
      }
    }
    let replaced = false;
    const nextText = text.replace(/```xingyu-vault\s*\n([\s\S]*?)```/g, (full, inner: string) => {
      if (!replaced && inner.trim() === targetTrimmed) {
        replaced = true;
        return replacementMarkdown;
      }
      return full;
    });
    if (!replaced) return false;
    setText(nextText);
    surfaceRef.current?.setMarkdown(nextText);
    return true;
  }

  function handleUpdateVaultBlock(rawSource: string, nextFenceMarkdown: string) {
    if (!sealedUnlocked) return;
    if (!replaceVaultSnippetInDraft(rawSource, nextFenceMarkdown)) {
      setNotice(t("未能定位该密文位置，请尝试分屏模式编辑。", "Could not locate vault block."));
      return;
    }
    setNotice(t("🔐 已更新密文（保存后落库）", "🔐 Secret updated"));
  }

  function handleUnwrapVaultBlock(rawSource: string, plaintextMarkdown: string) {
    if (!sealedUnlocked) return;
    if (!replaceVaultSnippetInDraft(rawSource, plaintextMarkdown)) {
      setNotice(t("未能定位该密文位置，请尝试源码分屏模式手动编辑。", "Could not locate vault block span."));
      return;
    }
    setNotice(t("🔓 已原地变回普通明文（保存后生效）", "🔓 Converted back to plaintext"));
  }

  function handlePurgeHistory() {
    const canPurge = Boolean(saved && (saved.e2ee_enabled || markdownContainsVault(saved.content_markdown || "")));
    if (!canPurge || !saved) return;
    if (!window.confirm(t("确定清空此文档的所有旧版本历史记录与遗留明文分片吗？此操作不可撤销。", "Purge all historical document_versions for this doc?"))) {
      return;
    }
    void task.run(async () => {
      const removed = await api.purgePlaintext(saved.id);
      setNotice(t(`已销毁 ${removed} 条历史版本快照`, `Purged ${removed} historical snapshots`));
    });
  }

  function openBlockPalette() {
    if (paletteState) {
      setPaletteState(null);
      return;
    }
    const rect = insertBtnRef.current?.getBoundingClientRect();
    const host = insertBtnRef.current?.closest<HTMLElement>(".is-shell") ?? document.body;
    setPaletteState({
      anchor: rect ? { top: rect.bottom + 8, left: rect.left } : { top: 160, left: 280 },
      host,
    });
  }

  function insertRawSnippet(snippet: string) {
    if (mode === "preview") {
      setMode("write");
      const sep = text && !text.endsWith("\n") ? "\n\n" : "";
      setText(text + sep + snippet.trim() + "\n");
      return;
    }
    surfaceRef.current?.insertBlock(snippet);
  }

  function insertChosenBlock(block: EditorBlockItem) {
    setPaletteState(null);
    if (block.id === "vault") {
      setVaultModalOpen(true);
      return;
    }
    if (block.id === "scan-secrets") {
      setScanLegacyOpen(true);
      return;
    }
    insertRawSnippet(block.snippet);
  }

  function jumpToOutline(headingText: string, index: number) {
    if (mode !== "write" && previewPaneRef.current) {
      const nodes = Array.from(previewPaneRef.current.querySelectorAll<HTMLElement>("h1, h2, h3"));
      const target = nodes[index] ?? nodes.find(n => n.textContent?.trim() === headingText);
      if (target) {
        target.scrollIntoView({ behavior: "smooth", block: "center" });
        return;
      }
    }
    surfaceRef.current?.scrollToHeading(headingText, index);
  }

  const onShortcut = useEffectEvent((event: KeyboardEvent) => {
    if (!(event.metaKey || event.ctrlKey)) return;
    const modalOpen = Boolean(dialog || vaultModalOpen || editingVaultTarget || scanLegacyOpen || modeSwitchTarget || unlockModalMode);
    const lower = event.key.toLowerCase();
    if (lower === "s") {
      event.preventDefault();
      if (!modalOpen && !task.busy) save();
    } else if (event.shiftKey && lower === "p") {
      event.preventDefault();
      if (!modalOpen && !task.busy) toggleCipherPreview();
    } else if (event.shiftKey && lower === "e") {
      event.preventDefault();
      if (!modalOpen && !task.busy && !cipherPreview) handleEncryptSelection();
    } else if (event.key === "/") {
      event.preventDefault();
      if (!modalOpen && !cipherPreview) openBlockPalette();
    }
  });

  useEffect(() => {
    document.addEventListener("keydown", onShortcut);
    return () => document.removeEventListener("keydown", onShortcut);
  }, []);

  useEffect(() => {
    if (!dirty) return;
    const protect = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = true;
    };
    window.addEventListener("beforeunload", protect);
    return () => window.removeEventListener("beforeunload", protect);
  }, [dirty]);

  const spaceOptions = useMemo(() => {
    const items = spaces.map(s => ({
      value: s.id,
      label: s.name,
      description: s.description || undefined,
      icon: "layers" as const,
    }));
    if (saved && !spaces.some(s => s.id === selected)) {
      items.push({ value: selected, label: t("当前空间", "Current space"), description: undefined, icon: "layers" as const });
    }
    return items;
  }, [spaces, saved, selected, t]);

  const modes = {
    write: t("即时创作", "Instant"),
    split: t("源码分屏", "Split"),
    preview: t("成稿预览", "Preview"),
  };

  return <div className="wr-work">
    <div className="wr-between wr-wrap wr-top">
      <div className="wr-actions">
        <a
          className="is-icon wr-back"
          href={studioUrl("library", demo, { space: selected })}
          data-route-transition="none"
          aria-label={t("返回文档列表", "Back to library")}
        >
          <Icon name="arrow" />
        </a>
        <SelectMenu
          ariaLabel={t("所属空间", "Space")}
          disabled={!!saved || task.busy}
          value={selected}
          options={spaceOptions}
          onChange={setSelected}
        />
        <span
          className={
            "wr-status-pill" +
            (rtSession ? " is-live" : dirty ? " is-dirty" : saved ? " is-saved" : "")
          }
          role="status"
        >
          <i aria-hidden="true" />
          {rtSession
            ? t("实时协同中", "Live sync")
            : dirty
              ? t("未保存更改", "Unsaved edits")
              : saved
                ? `${t("已同步", "Synced")} · v${saved.head_version}`
                : t("新文档草稿", "New draft")}
        </span>
      </div>
      <div className="wr-actions">
        <div
          className="wr-modes"
          role="group"
          aria-label={t("文档保密方式", "Document protection mode")}
          title={t("选择本文以明文存储（支持发布博客与多人协同）还是端到端加密存储（仅本机私钥可读，禁止公开）", "Choose Standard (publishable plaintext) vs Private E2EE (client-encrypted, private only)")}
        >
          <button
            type="button"
            aria-pressed={!isE2EE}
            disabled={task.busy || !sealedUnlocked}
            onClick={() => chooseDocumentMode(false)}
          >
            {t("普通文档", "Standard")}
          </button>
          <button
            type="button"
            aria-pressed={isE2EE}
            disabled={task.busy || !sealedUnlocked}
            onClick={() => chooseDocumentMode(true)}
          >
            {t("私密文档", "Private")}
          </button>
        </div>
        {(saved?.e2ee_enabled || markdownContainsVault(saved?.content_markdown || "")) && sealedUnlocked && (
          <button
            type="button"
            className="st-btn"
            disabled={task.busy}
            onClick={handlePurgeHistory}
            title={t("清理曾以明文保存的历史版本快照（防拖库）", "Purge old plaintext snapshots")}
          >
            {t("清理历史明文", "Purge History")}
          </button>
        )}
        <button
          type="button"
          className="st-btn wr-outline-toggle"
          aria-pressed={outlineOpen}
          onClick={() => setOutlineOpen(v => !v)}
          title={t("显示或收起章节大纲", "Toggle document outline")}
        >
          <Icon name="list" size={15} />
          {t("大纲", "Outline")}
          {headings.length > 0 && <span className="wr-count-pill">{headings.length}</span>}
        </button>
        {saved && !isE2EE && (
          <button
            className="st-btn"
            type="button"
            disabled={task.busy}
            onClick={() => void toggleRealtime()}
            title={t("开启或落盘实时协作会话", "Start or flush realtime collaboration session")}
          >
            <Icon name="users" size={16} />
            {rtSession ? t("落盘协同", "Flush live") : t("实时协同", "Co-edit")}
          </button>
        )}
        {saved && (
          <button
            className="is-icon"
            title={t("版本历史", "Version history")}
            aria-label={t("版本历史", "Version history")}
            disabled={dirty || task.busy}
            onClick={() => setDialog("history")}
          >
            <Icon name="clock" />
          </button>
        )}
        {saved && (
          <button
            className="is-icon"
            title={t("审阅链接", "Review links")}
            aria-label={t("审阅链接", "Review links")}
            disabled={dirty || task.busy}
            onClick={() => setDialog("review")}
          >
            <Icon name="link" />
          </button>
        )}
        <button className="st-btn" disabled={task.busy || !sealedUnlocked || (!!saved && !dirty)} onClick={() => save()}>
          {task.busy ? t("保存中…", "Saving…") : isE2EE ? t("加密保存", "Save E2EE") : t("保存", "Save")}
        </button>
        {!isE2EE ? (
          <button className="st-btn st-primary" disabled={task.busy || !sealedUnlocked} onClick={() => save("publish")}>
            {t("发布", "Publish")}
            <Icon name="arrow" size={16} />
          </button>
        ) : (
          <span
            className="wr-ver-pill"
            style={{ padding: "5px 10px", fontSize: 12 }}
            title={t("端到端加密文档禁止公开发布；如需发布公开文章并只锁局部敏感内容，请切回「明文 · 可发布」并加密选中文本", "E2EE documents cannot be published; switch to Standard and seal selected text for hybrid sharing.")}
          >
            🔒 {t("不可公开", "Private only")}
          </span>
        )}
      </div>
    </div>

    {task.error && <p className="wr-alert" role="alert">{task.error}</p>}

    {!sealedUnlocked && saved ? (
      <div className="wr-paper" style={{ padding: 28, maxWidth: 560, margin: "24px auto" }}>
        <div style={{ display: "grid", gap: 14 }}>
          <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
            <span className="wr-ver-pill">🔐 SM2 + SM4-CTR-SM3</span>
            <strong>{saved.title}</strong>
          </div>
          {unlockErr && <p className="wr-alert" role="alert">{unlockErr}</p>}
          <KeyUnlockBox
            demo={demo}
            t={t}
            title={t("此文章受端到端加密保护", "End-to-End Encrypted Document")}
            subtitle={t("请输入保护口令解开本机 SM2 私钥，或导入对应的密钥备份后查看和编辑原文。", "Unlock your local SM2 private key or import your backup to decrypt this article.")}
            onUnlocked={id => applyUnlockedIdentity(id)}
          />
        </div>
      </div>
    ) : (
    <div className="wr-paper">
      <div className="wr-between wr-wrap wr-toolbar">
        <div className="wr-ribbon-left">
          <button
            ref={insertBtnRef}
            type="button"
            className="wr-insert-btn"
            aria-expanded={paletteState !== null}
            aria-haspopup="dialog"
            disabled={task.busy || Boolean(cipherPreview)}
            onClick={openBlockPalette}
          >
            <Icon name="plus" size={15} />
            <span>{t("插入内容块", "Insert block")}</span>
            <Kbd>/</Kbd>
          </button>
          <button
            type="button"
            className="st-btn"
            style={{ minHeight: 30, padding: "4px 10px", fontSize: 12.5 }}
            disabled={task.busy || Boolean(cipherPreview)}
            onMouseDown={e => e.preventDefault()}
            onClick={handleEncryptSelection}
            title={t("拖选正文后点击，不弹窗直接就地加密选中文本 (Ctrl+Shift+E)", "Highlight text and click to encrypt in-place with zero modal (Ctrl+Shift+E)")}
          >
            {t("加密选区", "Encrypt selection")}
          </button>
          <span className="wr-slash-tip" style={{ fontSize: 12 }}>
            {isE2EE
              ? t("加密保存 · 不可发布", "Encrypted · publishing off")
              : t("明文保存", "Plaintext")}
          </span>
        </div>
        <div className="wr-modes" role="group" aria-label={t("视图模式", "Editor view mode")}>
          {(["write", "split", "preview"] as const).map(key => (
            <button type="button" key={key} aria-pressed={!cipherPreview && mode === key} onClick={() => { setCipherPreview(null); setMode(key); }}>
              {modes[key]}
            </button>
          ))}
          <button
            type="button"
            aria-pressed={Boolean(cipherPreview)}
            disabled={task.busy}
            onClick={() => setCipherPreview(prev => (prev ? null : buildCipherSnapshot()))}
            title={t("纯本地实时查看脱敏/密文态（防肩窥，Ctrl+Shift+P）", "Live local cipher & redacted view (Ctrl+Shift+P)")}
          >
            🕶️ {t("密文", "Cipher")}
          </button>
        </div>
      </div>

      {cipherPreview ? (
        <CipherPreviewPanel
          snapshot={cipherPreview}
          t={t}
          onExit={() => setCipherPreview(null)}
        />
      ) : (
      <div className="wr-stage" data-mode={mode} data-outline={outlineOpen ? "open" : "closed"}>
        <div className="wr-main-col">
          <div className="wr-doc-head">
            <input
              ref={headingRef}
              className="wr-doctitle"
              value={title}
              disabled={task.busy}
              placeholder={t("输入文章标题…", "Untitled document…")}
              aria-label={t("文章标题", "Document title")}
              onChange={e => setTitle(e.target.value)}
            />
            <div className="wr-meta-bar">
              {(metaEditable || summary) && (
                <div className="wr-summary-line">
                  <span className="wr-meta-label">{t("导语", "Lead")}</span>
                  {metaEditable ? (
                    <input
                      type="text"
                      className="wr-summary-input"
                      value={summary}
                      disabled={task.busy}
                      aria-label={t("文章摘要", "Document summary")}
                      placeholder={t("补充一句话摘要，用于列表与站点卡片展示（选填）…", "Add a one-line summary for cards and feeds (optional)…")}
                      onChange={e => setSummary(e.target.value)}
                    />
                  ) : (
                    <p className="wr-summary-static">{summary}</p>
                  )}
                </div>
              )}
              {(metaEditable || tagList.length > 0) && (
                <div className="wr-tags-line">
                  <span className="wr-meta-label">{t("标签", "Tags")}</span>
                  <TagPillsInput
                    tags={tagList}
                    onChange={setTagList}
                    disabled={!metaEditable || task.busy}
                    ariaLabel={t("文章标签", "Document tags")}
                    placeholder={t("输入标签后按回车确认…", "Type a tag and press Enter…")}
                  />
                </div>
              )}
              {isE2EE && (
                <div className="wr-summary-line">
                  <span className="wr-meta-label" style={{ whiteSpace: "nowrap" }}>{t("脱敏标题", "Server mask")}</span>
                  <input
                    type="text"
                    className="wr-summary-input"
                    value={maskTitle}
                    disabled={task.busy}
                    aria-label={t("服务器对外占位标题", "Server masked title")}
                    placeholder={t("可选：数据库仅见此伪装名，留空自动生成 🔒 私密文档 · 指纹…", "Optional placeholder stored in DB (auto-masked if blank)…")}
                    onChange={e => setMaskTitle(e.target.value)}
                  />
                </div>
              )}
            </div>
          </div>

          <div className="wr-pages" data-mode={mode}>
            {mode !== "preview" && (
              <Suspense fallback={<div className="wr-editor-loading">{t("正在初始化创作画布…", "Initializing writing studio…")}</div>}>
                <VditorSurface
                  ref={surfaceRef}
                  initialValue={text}
                  editorMode={mode === "split" ? "sv" : "ir"}
                  lang={api.lang}
                  demo={demo}
                  disabled={task.busy}
                  placeholder={t(
                    "从第一句话开始创作…\n键入 / 插入标题、待办清单、数据表格、Mermaid 流程图或星屿交互组件",
                    "Begin writing…\nType / to insert headings, checklists, tables, Mermaid diagrams, or interactive blocks",
                  )}
                  onChange={setText}
                  onUploadError={msg => setNotice(msg)}
                  onEditVaultSource={target => setEditingVaultTarget(target)}
                />
              </Suspense>
            )}
            {mode !== "write" && (
              <article ref={previewPaneRef} className="wr-preview-pane markdown-body">
                {preview ? (
                  <Suspense fallback="…">
                    <Markdown
                      demo={demo}
                      onUnwrapVaultBlock={handleUnwrapVaultBlock}
                      onUpdateVaultBlock={handleUpdateVaultBlock}
                    >
                      {preview}
                    </Markdown>
                  </Suspense>
                ) : (
                  <p className="wr-preview-empty">
                    {t("在编辑器中撰写内容或插入区块后，这里会实时呈现最终发布排版。", "Start writing or insert a block to preview the published layout.")}
                  </p>
                )}
              </article>
            )}
          </div>
        </div>

        {outlineOpen && (
          headings.length === 0 ? (
            <aside className="wr-outline" aria-label={t("章节大纲", "Document outline")}>
              <div className="wr-outline-head">
                <strong>{t("章节大纲", "Outline")}</strong>
                <span>H1–H3</span>
              </div>
              <div className="wr-outline-empty">
                <p>{t("使用 # 标题语法或插入块菜单建立文章结构，大纲将在此实时同步。", "Add # headings or use /h2 to structure your article and navigate sections.")}</p>
                {mode !== "preview" && (
                  <button
                    type="button"
                    className="st-btn"
                    onClick={() => insertChosenBlock(EDITOR_BLOCKS[1]!)}
                  >
                    <Icon name="plus" size={14} />{t("插入二级标题", "Add H2 heading")}
                  </button>
                )}
              </div>
            </aside>
          ) : (
            <MinimapOutline
              headings={headings}
              articleRef={previewPaneRef}
              onJump={jumpToOutline}
              defaultPinned={headings.length <= 24}
              lang={api.lang}
              ariaLabel={t("章节大纲", "Document outline")}
            />
          )
        )}
      </div>
      )}

      <div className="wr-between wr-foot wr-wrap">
        <div className="wr-foot-stats">
          <span><strong>{charCount.toLocaleString()}</strong> {t("字", "chars")}</span>
          <i>·</i>
          <span><strong>{paraCount}</strong> {t("段", "paragraphs")}</span>
          <i>·</i>
          <span>{t("预计", "Est.")} <strong>{estimateReadingMinutes(text)}</strong> {t("分钟阅读", "min read")}</span>
          <i>·</i>
          <a
            href={studioUrl("settings", demo, { tab: "keys" })}
            data-route-transition="none"
            style={{ color: "inherit", textDecoration: "none", fontWeight: 500 }}
            title={t("点击前往「设置 → 安全密钥 (E2EE)」生成、查看或复制 64 位 SM2 私钥", "Open Settings -> E2EE Keys to view/copy SM2 private key")}
          >
            {keySession
              ? `🔑 SM2: ${keySession.fingerprint.slice(0, 8)} · ${t("管理/更换密钥", "Rotate")}`
              : `🔒 ${t("管理 / 更换 SM2 私钥", "SM2 Key Setup")}`}
          </a>
          {keySession && (
            <button
              type="button"
              className="st-btn"
              style={{ padding: "1px 8px", fontSize: 11.5, marginLeft: 4 }}
              onClick={() => {
                setUnlockedKeySession(null);
                setNotice(t("🔒 已锁定本页主私钥，再点密文需输入口令", "🔒 SM2 session key locked"));
              }}
              title={t("立即锁定内存中的主私钥，防止他人查看页面密文", "Lock active SM2 session key in memory")}
            >
              {t("🔒 锁定", "Lock")}
            </button>
          )}
          {notice && <><i>·</i><span className="wr-foot-notice" role="status">{notice}</span></>}
        </div>
        <div className="wr-foot-hints" aria-hidden="true">
          <span><Kbd>/</Kbd> {t("斜杠块", "Slash menu")}</span>
          <span><Kbd>Ctrl</Kbd><Kbd>Shift</Kbd><Kbd>P</Kbd> {t("密文透视", "Cipher view")}</span>
          <span><Kbd>Ctrl</Kbd><Kbd>Shift</Kbd><Kbd>E</Kbd> {t("选区加密", "Seal selection")}</span>
          <span><Kbd>Ctrl</Kbd><Kbd>S</Kbd> {t("保存", "Save")}</span>
        </div>
      </div>
    </div>
    )}

    {editingVaultTarget && (
      <InlineVaultPopover
        target={editingVaultTarget}
        demo={demo}
        t={t}
        onSaveMarkdown={nextMd => {
          const orig = editingVaultTarget.rawSource;
          setEditingVaultTarget(null);
          handleUpdateVaultBlock(orig, nextMd);
        }}
        onUnwrapPlain={plainMd => {
          const orig = editingVaultTarget.rawSource;
          setEditingVaultTarget(null);
          handleUnwrapVaultBlock(orig, plainMd);
        }}
        onClose={() => setEditingVaultTarget(null)}
      />
    )}
    {scanLegacyOpen && (
      <LegacyEncryptDialog
        api={api}
        editorMarkdown={text}
        onApplyEditorMarkdown={(nextMd, sealedCount) => {
          setScanLegacyOpen(false);
          setText(nextMd);
          surfaceRef.current?.setMarkdown(nextMd);
          setNotice(t(`🔐 已将 ${sealedCount} 处敏感片段升级为国密密码卡（保存后生效，建议一并清理历史明文）`, `🔐 Upgraded ${sealedCount} secret lines into Vault cards`));
        }}
        onClose={() => setScanLegacyOpen(false)}
      />
    )}
    {vaultModalOpen && (
      <VaultSealDialog
        demo={demo}
        t={t}
        initialNotes={selectionToSeal ?? undefined}
        onInsert={snippet => {
          const picked = selectionToSeal;
          setVaultModalOpen(false);
          setSelectionToSeal(null);
          if (picked && picked.trim()) {
            const idx = text.indexOf(picked);
            const fallbackIdx = idx >= 0 ? idx : text.indexOf(picked.trim());
            const matchedLen = idx >= 0 ? picked.length : picked.trim().length;
            if (fallbackIdx >= 0) {
              const nextText = text.slice(0, fallbackIdx) + "\n" + snippet + "\n" + text.slice(fallbackIdx + matchedLen);
              setText(nextText);
              surfaceRef.current?.setMarkdown(nextText);
              setNotice(t("🔐 已将该选区原地加密为国密密码卡", "🔐 Selection sealed into SM2 vault card"));
              return;
            }
          }
          insertRawSnippet(snippet);
        }}
        onClose={() => {
          setVaultModalOpen(false);
          setSelectionToSeal(null);
        }}
      />
    )}
    {modeSwitchTarget && (
      <ModeSwitchDialog
        targetMode={modeSwitchTarget}
        hasSavedDoc={Boolean(saved)}
        hasSavedPlaintextHistory={Boolean(saved && !saved.e2ee_enabled)}
        t={t}
        onConfirm={purge => {
          const target = modeSwitchTarget;
          setModeSwitchTarget(null);
          if (target === "private") {
            setIsE2EE(true);
            setAutoPurgeOnSave(purge);
            setNotice(t(
              purge ? "已切为私密加密模式（保存时将加密并自动销毁历史明文）" : "已切为私密加密模式（点击加密保存生效）",
              "Switched to E2EE mode (save to apply)",
            ));
          } else {
            setIsE2EE(false);
            setAutoPurgeOnSave(false);
            setNotice(t("已切为公开明文可编模式（点击保存生效）", "Switched to Standard mode (save to apply)"));
          }
        }}
        onClose={() => setModeSwitchTarget(null)}
      />
    )}
    {unlockModalMode && (
      <Modal
        title={t("需要 SM2 私钥保护此私密文章", "SM2 Private Key Required")}
        t={t}
        busy={task.busy}
        close={() => setUnlockModalMode(null)}
      >
        <KeyUnlockBox
          demo={demo}
          t={t}
          onUnlocked={id => {
            setKeySession(id);
            const nextMode = unlockModalMode;
            const pendingSel = selectionToSeal;
            setUnlockModalMode(null);
            setSelectionToSeal(null);
            if (nextMode === "seal-selection" && pendingSel) {
              applySelectionEncryption(pendingSel, id);
              return;
            }
            if (nextMode === "save-e2ee") {
              setIsE2EE(true);
              performSaveWithKey(id);
              return;
            }
            if (saved && !isE2EE) {
              setModeSwitchTarget("private");
            } else {
              setIsE2EE(true);
            }
          }}
          onCancel={() => {
            setUnlockModalMode(null);
            setSelectionToSeal(null);
          }}
        />
      </Modal>
    )}
    {paletteState && (
      <BlockPalettePopover
        anchor={paletteState.anchor}
        host={paletteState.host}
        t={t}
        lang={api.lang}
        onPick={insertChosenBlock}
        onClose={() => setPaletteState(null)}
      />
    )}
    {saved && dialog === "publish" && <PublishDialog api={api} doc={saved} close={() => setDialog(undefined)} />}
    {saved && dialog === "review" && <ReviewDialog api={api} doc={saved} close={() => setDialog(undefined)} />}
    {saved && dialog === "history" && <HistoryDialog api={api} doc={saved} close={() => setDialog(undefined)} accept={accept} />}
  </div>;
}

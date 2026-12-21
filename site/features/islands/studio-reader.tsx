import { lazy, Suspense, useEffect, useMemo, useRef, useState } from "react";
import { estimateReadingMinutes } from "@/app/content-utils";
import { getUnlockedKeySession, openE2eeDocument, parseE2eeDocument, subscribeKeySession, type UnlockedKeyIdentity } from "@/features/crypto/vault";
import { Icon } from "./icons";
import { MinimapOutline, OverflowTags, WarmTooltip } from "./overflow-kit";
import { studioUrl, type StudioProps } from "./studio-kit";
import { openGlobalAsk, useRegisterAskContext } from "./global-ask/context-bus";
import { writingApi } from "./writing/api";
import { extractOutline } from "./writing/blocks-catalog";
import type { Draft } from "./writing/demo";
import { KeyUnlockBox } from "./writing/vault-dialog";
import "./blog.css";

const Markdown = lazy(() => import("@/features/markdown/MarkdownRenderer"));

export function StudioReader({ docId, demo, locale, close, standalone }: {
  standalone: boolean;
  docId: string;
  demo: boolean;
  locale: StudioProps["locale"];
  close: () => void;
}) {
  const { lang, t } = locale;
  const dialog = useRef<HTMLDialogElement>(null);
  const scrollerRef = useRef<HTMLDivElement>(null);
  const articleRef = useRef<HTMLElement>(null);
  const [state, setState] = useState<{ id: string; doc?: Draft; error?: string }>({ id: "" });
  const [expanded, setExpanded] = useState(standalone);
  const [showToc, setShowToc] = useState(() => !standalone && !window.matchMedia("(max-width: 900px)").matches);
  const expandLabel = expanded ? t("退出全屏", "Exit full screen") : t("全屏阅读", "Full screen");
  const tabLabel = t("在新标签页打开", "Open in new tab");
  const [progress, setProgress] = useState(0);
  const [keySession, setKeySession] = useState<UnlockedKeyIdentity | null>(() => getUnlockedKeySession());

  useEffect(() => {
    return subscribeKeySession(() => setKeySession(getUnlockedKeySession()));
  }, []);

  useEffect(() => {
    const el = dialog.current!;
    el.showModal();
    return () => el.close();
  }, []);

  useEffect(() => {
    let active = true;
    writingApi(demo, lang).get(docId).then(
      res => { if (active) setState({ id: docId, doc: res }); },
      err => { if (active) setState({ id: docId, error: err instanceof Error ? err.message : String(err) }); },
    );
    return () => { active = false; };
  }, [docId, demo, lang]);

  const loading = state.id !== docId;
  const rawDoc = state.id === docId ? state.doc : undefined;
  const error = state.id === docId ? state.error : undefined;

  const doc = useMemo(() => {
    if (!rawDoc) return undefined;
    if (!rawDoc.e2ee_enabled) {
      return { ...rawDoc, locked: false, unlockError: "" };
    }
    const env = parseE2eeDocument(rawDoc.content_markdown);
    if (!env) {
      return { ...rawDoc, locked: false, unlockError: "" };
    }
    if (!keySession) {
      return { ...rawDoc, locked: true, unlockError: "", summary: "", tags: [], content_markdown: "" };
    }
    try {
      const opened = openE2eeDocument(env, keySession.privateHex);
      return {
        ...rawDoc,
        locked: false,
        unlockError: "",
        title: opened.title,
        summary: opened.summary ?? "",
        tags: opened.tags ?? [],
        content_markdown: opened.content_markdown ?? "",
      };
    } catch (err) {
      return {
        ...rawDoc,
        locked: true,
        unlockError: err instanceof Error ? err.message : String(err),
        summary: "",
        tags: [],
        content_markdown: "",
      };
    }
  }, [rawDoc, keySession]);

  useRegisterAskContext(
    50,
    doc && !doc.locked
      ? {
          surface: "studio",
          kind: "studio_doc",
          lang,
          demo,
          documentId: doc.id,
          spaceId: doc.space_id,
          title: doc.title,
          content: doc.summary ? `${doc.summary}\n\n${doc.content_markdown}` : doc.content_markdown,
        }
      : null,
  );

  const headings = useMemo(() => extractOutline(doc?.content_markdown ?? ""), [doc?.content_markdown]);
  const charCount = useMemo(
    () => Array.from((doc?.content_markdown ?? "").replace(/\s/g, "")).length,
    [doc?.content_markdown],
  );

  function jumpToHeading(text: string, idx: number) {
    if (window.matchMedia("(max-width: 900px)").matches) setShowToc(false);
    if (!articleRef.current) return;
    const nodes = Array.from(articleRef.current.querySelectorAll<HTMLElement>("h1, h2, h3"));
    const target = nodes[idx] ?? nodes.find(n => n.textContent?.trim() === text);
    target?.scrollIntoView({ behavior: "smooth", block: "start" });
  }

  const hasToc = headings.length > 0 && showToc;

  return <dialog
    ref={dialog}
    className={"cmd-reader" + (hasToc ? " has-toc" : "") + (expanded ? " is-expanded" : "")}
    aria-label={doc?.title || t("阅读文档", "Read document")}
    onCancel={e => {
      e.preventDefault();
      if (expanded && !window.matchMedia("(max-width: 640px)").matches) setExpanded(false);
      else close();
    }}
    onClick={e => { if (e.target === e.currentTarget) close(); }}
  >
    <div className="cmd-reader-box">
      <header className="cmd-reader-head">
        <div className="cmd-reader-meta">
          <div className="st-row" style={{ gap: 8, minWidth: 0 }}>
            <WarmTooltip label={doc?.title || ""} onlyWhenTruncated>
              <strong className="ok-line-1" style={{ display: "block", maxWidth: "min(52vw, 560px)" }}>
                {doc?.title || t("正在打开文稿…", "Opening…")}
              </strong>
            </WarmTooltip>
            {doc && <span className="wr-ver-pill" style={{ marginLeft: 0, flexShrink: 0 }}>v{doc.head_version}</span>}
          </div>
          {doc && (
            <span>
              {charCount.toLocaleString()} {t("字", "chars")} · {estimateReadingMinutes(doc.content_markdown)}{t(" 分钟阅读", " min read")}
            </span>
          )}
        </div>
        <div className="st-row cmd-reader-actions" style={{ gap: 8 }}>
          <button className="is-icon cmd-expand" type="button" title={expandLabel} aria-label={expandLabel}
            onClick={() => setExpanded(v => !v)}>
            <Icon name={expanded ? "restore" : "expand"} size={19} />
          </button>
          {!standalone && <a className="is-icon" title={tabLabel} aria-label={tabLabel}
            href={studioUrl("library", demo, { reader: docId })} target="_blank" rel="noopener noreferrer">
            <Icon name="external" size={19} />
          </a>}
          <button className="st-inline-ask is-icon" type="button" onClick={() => openGlobalAsk()} aria-label={t("打开 AI 助手", "Ask AI")}><Icon name="stars" size={19}/></button>
          {headings.length > 0 && (
            <button
              type="button"
              className="st-btn"
              aria-pressed={showToc}
              onClick={() => setShowToc(v => !v)}
            >
              <Icon name="list" size={15} />{t("目录", "Contents")}
            </button>
          )}
          {doc && (
            <a
              className="st-btn st-primary"
              href={studioUrl("editor", demo, { doc: doc.id, space: doc.space_id })}
              data-route-transition="none"
              onClick={close}
            >
              <Icon name="pen" size={15} />{t("编辑", "Edit")}
            </a>
          )}
          <button type="button" className="is-icon" onClick={close} aria-label={t("关闭", "Close")}>
            <Icon name="close" size={20} />
          </button>
        </div>
        <div className="rd-modal-progress" aria-hidden="true"><span style={{ width: `${progress}%` }} /></div>
      </header>

      {hasToc && <nav className="cmd-mobile-toc" aria-label={t("章节目录", "Contents")}>
        {headings.map((h, i) => <button type="button" key={i} onClick={() => jumpToHeading(h.text,i)}
          style={{paddingInlineStart: 16 + (h.level - 1) * 12}}>{h.text}</button>)}
      </nav>}
      <div
        ref={scrollerRef}
        className="cmd-reader-stage"
        onScroll={e => {
          const el = e.currentTarget;
          const max = el.scrollHeight - el.clientHeight;
          setProgress(max > 20 ? Math.min(100, Math.max(0, (el.scrollTop / max) * 100)) : 0);
        }}
      >
        <div className="cmd-reader-body">
          {loading && <p className="st-muted" role="status">{t("正在加载正文…", "Loading document…")}</p>}
          {error && <p role="alert">{error}</p>}
          {doc && doc.locked && (
            <div style={{ maxWidth: 520, margin: "24px auto", padding: 20, borderRadius: 12, border: "1px solid var(--line, #e2ded6)", background: "var(--surface-soft, #faf8f4)" }}>
              <div style={{ display: "grid", gap: 12 }}>
                <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                  <span className="wr-ver-pill">🔐 SM2 + SM4-CTR-SM3</span>
                  <strong>{doc.title}</strong>
                </div>
                {doc.unlockError && <p className="wr-alert" role="alert">{doc.unlockError}</p>}
                <KeyUnlockBox
                  demo={demo}
                  t={t}
                  title={t("解开私密文章", "Unlock Private Document")}
                  subtitle={t("此文章正文已端到端加密，请输入保护口令解锁本机私钥后阅读。", "Unlock your local SM2 key to decrypt and read this document.")}
                  onUnlocked={id => setKeySession(id)}
                />
              </div>
            </div>
          )}
          {doc && !doc.locked && (
            <>
              <header className="rd-article-head">
                <div className="rd-eyebrow">
                  {doc.e2ee_enabled && <><span>🔐 E2EE</span><i>·</i></>}
                  <span>{new Date(doc.updated_at).toLocaleDateString(lang === "zh" ? "zh-CN" : "en-US", { year: "numeric", month: "long", day: "numeric" })}</span>
                  <i>·</i>
                  <span>{estimateReadingMinutes(doc.content_markdown)} {t("分钟阅读", "min read")}</span>
                  <i>·</i>
                  <span>{charCount.toLocaleString()} {t("字", "chars")}</span>
                </div>
                {!/^#\s/.test(doc.content_markdown.trimStart()) && <h1>{doc.title}</h1>}
                {doc.tags?.length > 0 && (
                  <div className="rd-tags">
                    <OverflowTags tags={doc.tags} maxVisible={5} lang={lang} tagClassName="rd-tag" />
                  </div>
                )}
                {doc.summary && <p className="rd-lead">{doc.summary}</p>}
              </header>
              <article ref={articleRef} className="rd-prose markdown-body">
                <Suspense fallback={<p className="st-muted">…</p>}>
                  <Markdown>{doc.content_markdown}</Markdown>
                </Suspense>
              </article>
            </>
          )}
        </div>

        {doc && hasToc && (
          <MinimapOutline
            headings={headings}
            articleRef={articleRef}
            scrollRootRef={scrollerRef}
            onJump={jumpToHeading}
            defaultPinned={headings.length <= 18}
            lang={lang}
            ariaLabel={t("章节目录", "Contents")}
          />
        )}
      </div>
    </div>
  </dialog>;
}

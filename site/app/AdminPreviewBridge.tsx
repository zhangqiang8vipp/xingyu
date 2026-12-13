"use client";

import { startTransition, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import MarkdownRenderer from "@/features/markdown/MarkdownRenderer";
import { CONTENT_LIMITS } from "@/domain/site/config";
import {
  isAdminToPreviewMessage,
  type PreviewKind,
  type PreviewPayload,
  type PreviewTheme,
} from "@/features/admin/preview-bridge-protocol";

function findBlockForLine(line: number): HTMLElement | null {
  const nodes = Array.from(document.querySelectorAll<HTMLElement>("[data-source-line]"));
  if (!nodes.length) return null;
  let best: HTMLElement | null = null;
  let bestLine = -1;
  for (const node of nodes) {
    const nodeLine = Number(node.dataset.sourceLine);
    if (!Number.isFinite(nodeLine)) continue;
    if (nodeLine <= line && nodeLine >= bestLine) {
      best = node;
      bestLine = nodeLine;
    }
  }
  return best ?? nodes[0];
}

function topVisibleSourceLine(): number | null {
  const nodes = Array.from(document.querySelectorAll<HTMLElement>("[data-source-line]"));
  if (!nodes.length) return null;
  const threshold = 96;
  let candidate: number | null = null;
  for (const node of nodes) {
    const line = Number(node.dataset.sourceLine);
    if (!Number.isFinite(line)) continue;
    const rect = node.getBoundingClientRect();
    if (rect.top <= threshold) {
      candidate = line;
    } else if (candidate === null) {
      candidate = line;
      break;
    } else {
      break;
    }
  }
  return candidate;
}

/**
 * Keeps an admin preview on the real public route. The iframe renders the
 * production page and this bridge overlays unsaved field values, syncs theme
 * and line-based scroll, and reports click-to-focus events back to the studio.
 */
export default function AdminPreviewBridge({ kind }: { kind: PreviewKind }) {
  const [payload, setPayload] = useState<PreviewPayload | null>(null);
  const [themeOverride, setThemeOverride] = useState<PreviewTheme>("inherit");
  const [inspectable, setInspectable] = useState(true);
  const [markdownTarget, setMarkdownTarget] = useState<Element | null>(null);
  const suppressScrollReportUntilRef = useRef(0);
  const originalThemeRef = useRef<string | null>(null);

  useEffect(() => {
    originalThemeRef.current = document.documentElement.dataset.theme ?? null;
    return () => {
      if (originalThemeRef.current === null) {
        delete document.documentElement.dataset.theme;
      } else {
        document.documentElement.dataset.theme = originalThemeRef.current;
      }
    };
  }, []);

  useEffect(() => {
    if (themeOverride === "inherit") {
      if (originalThemeRef.current === null) {
        delete document.documentElement.dataset.theme;
      } else {
        document.documentElement.dataset.theme = originalThemeRef.current;
      }
    } else {
      document.documentElement.dataset.theme = themeOverride;
    }
  }, [themeOverride]);

  useEffect(() => {
    const receive = (event: MessageEvent) => {
      if (event.origin !== window.location.origin || event.source !== window.parent) return;
      if (!isAdminToPreviewMessage(event.data) || event.data.kind !== kind) return;

      if (event.data.type === "xingyu:admin-preview-scroll") {
        const target = findBlockForLine(event.data.sourceLine);
        if (target) {
          suppressScrollReportUntilRef.current = Date.now() + 260;
          const top = Math.max(0, window.scrollY + target.getBoundingClientRect().top - 84);
          window.scrollTo({ top, behavior: "auto" });
        }
        return;
      }

      const nextPayload = event.data.payload ?? {};
      if (event.data.theme) setThemeOverride(event.data.theme);
      if (typeof event.data.inspectable === "boolean") setInspectable(event.data.inspectable);

      if ((kind === "about" || kind === "connect" || kind === "article") && typeof nextPayload.content === "string") {
        const target = document.querySelector("[data-preview-markdown='content']");
        if (target !== markdownTarget) {
          target?.replaceChildren();
          setMarkdownTarget(target);
        }
      }

      startTransition(() => {
        setPayload(nextPayload);
      });
    };

    window.addEventListener("message", receive);
    window.parent.postMessage({ type: "xingyu:admin-preview-ready", kind }, window.location.origin);
    return () => window.removeEventListener("message", receive);
  }, [kind, markdownTarget]);

  // Inject lightweight click-to-focus hover indicator styles only inside preview iframes.
  useEffect(() => {
    if (!inspectable) return;
    const style = document.createElement("style");
    style.id = "xingyu-preview-inspect-style";
    style.textContent = `
      ${kind === "article" ? ".site-nav { display: none !important; } .post-hero { padding-top: 42px !important; }" : ""}
      [data-preview-field], [data-source-line] {
        transition: outline-color 140ms ease, background-color 140ms ease;
        outline: 1.5px dashed transparent;
        outline-offset: 4px;
        border-radius: 6px;
        cursor: pointer;
      }
      [data-preview-field]:hover, [data-source-line]:hover {
        outline-color: rgba(0, 113, 227, 0.55);
      }
    `;
    document.head.appendChild(style);

    const onClick = (event: MouseEvent) => {
      const target = event.target instanceof HTMLElement ? event.target : null;
      if (!target) return;
      // Allow clicking interactive details/links inside preview without hijacking unless it's a field/line block
      if (target.closest("a, button, summary, input, textarea")) return;
      const lineNode = target.closest<HTMLElement>("[data-source-line]");
      if (lineNode) {
        const sourceLine = Number(lineNode.dataset.sourceLine);
        if (Number.isFinite(sourceLine)) {
          window.parent.postMessage(
            { type: "xingyu:admin-preview-focus", kind, sourceLine },
            window.location.origin
          );
          return;
        }
      }
      const fieldNode = target.closest<HTMLElement>("[data-preview-field], [data-preview-src]");
      const field = fieldNode?.dataset.previewField ?? (kind === "home" ? fieldNode?.dataset.previewSrc : undefined);
      if (field) {
        window.parent.postMessage(
          { type: "xingyu:admin-preview-focus", kind, field },
          window.location.origin
        );
      }
    };

    document.addEventListener("click", onClick);
    return () => {
      document.removeEventListener("click", onClick);
      style.remove();
    };
  }, [inspectable, kind]);

  // Report top visible source line on user scroll for bidirectional sync.
  useEffect(() => {
    if (kind !== "article" && kind !== "about" && kind !== "connect") return;
    let raf = 0;
    const onScroll = () => {
      if (Date.now() < suppressScrollReportUntilRef.current) return;
      if (raf) return;
      raf = window.requestAnimationFrame(() => {
        raf = 0;
        const sourceLine = topVisibleSourceLine();
        if (sourceLine !== null) {
          window.parent.postMessage(
            { type: "xingyu:admin-preview-scroll-report", kind, sourceLine },
            window.location.origin
          );
        }
      });
    };
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => {
      window.removeEventListener("scroll", onScroll);
      if (raf) window.cancelAnimationFrame(raf);
    };
  }, [kind]);

  useLayoutEffect(() => {
    if (!payload) return;
    Object.entries(payload).forEach(([field, value]) => {
      if (field === "content") return;
      document.querySelectorAll<HTMLElement>(`[data-preview-field="${field}"]`).forEach((node) => {
        node.textContent = String(value ?? "");
      });
      document.querySelectorAll<HTMLImageElement>(`[data-preview-src="${field}"]`).forEach((node) => {
        node.src = String(value ?? "");
      });
    });

    if (kind === "home") {
      const title = document.getElementById("home-hero-title");
      const longest = Math.max(String(payload.heroLead ?? "").length, String(payload.heroTail ?? "").length);
      title?.classList.toggle("dense", longest > 15);
      title?.classList.toggle("compact", longest > 10 && longest <= 15);
      const limit = payload.homePostLimit;
      if (typeof limit === "number" && Number.isInteger(limit) && limit >= 1 && limit <= CONTENT_LIMITS.homeMaximum) {
        document.querySelectorAll<HTMLElement>("[data-preview-home-post]").forEach((card) => {
          card.style.display = Number(card.dataset.previewHomePost) < limit ? "" : "none";
        });
      }
    }

    if (kind === "article") {
      document.querySelectorAll<HTMLElement>("[data-preview-color='categoryColor']").forEach((node) => {
        node.style.color = String(payload.categoryColor ?? "#0071e3");
      });
    }
  }, [kind, payload]);

  if (!payload || typeof payload.content !== "string" || !markdownTarget) return null;
  return createPortal(
    <MarkdownRenderer sourceLineAnchors>{payload.content}</MarkdownRenderer>,
    markdownTarget
  );
}

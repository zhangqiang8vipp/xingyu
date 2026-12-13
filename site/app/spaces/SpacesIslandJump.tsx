"use client";

import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";

type SpaceHit = {
  id: number;
  name: string;
  articleCount?: number;
  totalArticleCount?: number;
  path?: Array<{ id: number; name: string }>;
};

export default function SpacesIslandJump() {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [spaces, setSpaces] = useState<SpaceHit[]>([]);
  const [loading, setLoading] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        setOpen((prev) => !prev);
      } else if (event.key === "Escape" && open) {
        setOpen(false);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open]);

  useEffect(() => {
    if (!open) return;
    window.requestAnimationFrame(() => inputRef.current?.focus());
    const controller = new AbortController();
    const timer = window.setTimeout(() => {
      setLoading(true);
      const url = query.trim()
        ? `/api/spaces?q=${encodeURIComponent(query.trim())}`
        : "/api/spaces";
      void fetch(url, { credentials: "same-origin", signal: controller.signal })
        .then(async (res): Promise<{ spaces?: SpaceHit[]; roots?: SpaceHit[] }> => (res.ok ? res.json() : {}))
        .then((data) => {
          setSpaces(data.spaces ?? data.roots ?? []);
          setLoading(false);
        })
        .catch(() => {
          if (!controller.signal.aborted) setLoading(false);
        });
    }, 100);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [open, query]);

  function jumpToSpace(spaceId: number | null) {
    setOpen(false);
    setQuery("");
    window.dispatchEvent(new CustomEvent("xingyu:spaces-select", { detail: { spaceId } }));
  }

  return (
    <>
      <div className="xy-spaces-island-jump">
        <button
          type="button"
          className="xy-spaces-jump-trigger"
          aria-label="快速跳转知识空间，快捷键 Command K"
          onClick={() => setOpen(true)}
        >
          <span>跳转空间</span>
          <kbd>⌘K</kbd>
        </button>
      </div>

      {open && typeof document !== "undefined"
        ? createPortal(
            <div
              className="xy-space-modal-backdrop"
              onMouseDown={(event) => {
                if (event.target === event.currentTarget) setOpen(false);
              }}
            >
              <div className="xy-spaces-jump-panel" role="dialog" aria-modal="true" aria-label="知识空间快速跳转">
                <input
                  ref={inputRef}
                  type="text"
                  className="xy-spaces-jump-input"
                  value={query}
                  placeholder="搜索空间名或路径（如 产品 / 规范）…"
                  aria-label="搜索空间名或路径"
                  onChange={(event) => setQuery(event.target.value)}
                />
                <div className="xy-spaces-jump-results">
                  <button type="button" className="xy-spaces-jump-row" onClick={() => jumpToSpace(null)}>
                    <strong>◇ 全部知识空间（根目录）</strong>
                    <small>返回顶层</small>
                  </button>
                  {loading ? (
                    <div style={{ padding: "14px 12px", fontSize: 12.5, color: "var(--muted)" }}>
                      正在检索空间…
                    </div>
                  ) : spaces.length ? (
                    spaces.map((item) => {
                      const pathText = item.path?.length
                        ? item.path.map((p) => p.name).join(" / ")
                        : item.name;
                      return (
                        <button
                          key={item.id}
                          type="button"
                          className="xy-spaces-jump-row"
                          onClick={() => jumpToSpace(item.id)}
                        >
                          <strong>◇ {pathText}</strong>
                          <small>{item.totalArticleCount ?? item.articleCount ?? 0} 篇</small>
                        </button>
                      );
                    })
                  ) : (
                    <div style={{ padding: "14px 12px", fontSize: 12.5, color: "var(--muted)" }}>
                      没有找到匹配的空间
                    </div>
                  )}
                </div>
              </div>
            </div>,
            document.body,
          )
        : null}
    </>
  );
}

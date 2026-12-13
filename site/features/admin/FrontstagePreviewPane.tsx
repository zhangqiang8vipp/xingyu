"use client";

import { useCallback, useEffect, useImperativeHandle, useRef, useState, type RefObject } from "react";
import {
  isPreviewToAdminMessage,
  type PreviewKind,
  type PreviewPayload,
  type PreviewTheme,
  type PreviewViewport,
} from "./preview-bridge-protocol";

export type FrontstagePreviewHandle = {
  scrollToSourceLine: (line: number) => void;
};

const DESKTOP_PREVIEW_WIDTH = 1100;

export default function FrontstagePreviewPane({
  kind,
  src,
  title,
  payload,
  label = "真实前台预览",
  inspectable = true,
  showSyncScrollToggle = false,
  syncScroll = true,
  onSyncScrollChange,
  onFocusField,
  onFocusSourceLine,
  onPreviewScrollLine,
  previewRef,
}: {
  kind: PreviewKind;
  src: string;
  title: string;
  payload: PreviewPayload;
  label?: string;
  inspectable?: boolean;
  showSyncScrollToggle?: boolean;
  syncScroll?: boolean;
  onSyncScrollChange?: (next: boolean) => void;
  onFocusField?: (field: string) => void;
  onFocusSourceLine?: (line: number) => void;
  onPreviewScrollLine?: (line: number) => void;
  previewRef?: RefObject<FrontstagePreviewHandle | null>;
}) {
  const frameRef = useRef<HTMLIFrameElement>(null);
  const stageRef = useRef<HTMLDivElement>(null);
  const [stageWidth, setStageWidth] = useState(0);
  const [viewportOverride, setViewport] = useState<PreviewViewport | null>(null);
  const [theme, setTheme] = useState<PreviewTheme>("inherit");
  const [ready, setReady] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const [compactWindow, setCompactWindow] = useState(false);
  const viewport = viewportOverride ?? (compactWindow ? "mobile" : "desktop");
  const desktopScale = stageWidth ? Math.min(1, stageWidth / DESKTOP_PREVIEW_WIDTH) : 1;

  useEffect(() => {
    const stage = stageRef.current;
    if (!stage) return;
    const observer = new ResizeObserver(([entry]) => {
      setStageWidth(entry.contentRect.width);
      setCompactWindow(window.matchMedia("(max-width: 980px)").matches);
    });
    observer.observe(stage);
    return () => observer.disconnect();
  }, []);

  const postState = useCallback(() => {
    frameRef.current?.contentWindow?.postMessage(
      {
        type: "xingyu:admin-preview",
        kind,
        payload,
        theme,
        inspectable,
      },
      window.location.origin
    );
  }, [kind, payload, theme, inspectable]);

  useImperativeHandle(
    previewRef,
    () => ({
      scrollToSourceLine: (sourceLine: number) => {
        frameRef.current?.contentWindow?.postMessage(
          { type: "xingyu:admin-preview-scroll", kind, sourceLine },
          window.location.origin
        );
      },
    }),
    [kind]
  );

  // Debounce frequent payload updates (e.g., typing) while keeping instant sync on handshake/theme change.
  useEffect(() => {
    const timer = window.setTimeout(postState, 90);
    return () => window.clearTimeout(timer);
  }, [postState]);

  useEffect(() => {
    const onMessage = (event: MessageEvent) => {
      if (event.origin !== window.location.origin) return;
      if (!isPreviewToAdminMessage(event.data) || event.data.kind !== kind) return;
      // Only respond to messages coming from our own iframe
      if (event.source !== frameRef.current?.contentWindow) return;

      if (event.data.type === "xingyu:admin-preview-ready") {
        setReady(true);
        postState();
        return;
      }
      if (event.data.type === "xingyu:admin-preview-focus") {
        if (typeof event.data.sourceLine === "number") {
          onFocusSourceLine?.(event.data.sourceLine);
        } else if (event.data.field) {
          onFocusField?.(event.data.field);
        }
        return;
      }
      if (event.data.type === "xingyu:admin-preview-scroll-report") {
        if (syncScroll) onPreviewScrollLine?.(event.data.sourceLine);
      }
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [kind, postState, onFocusField, onFocusSourceLine, onPreviewScrollLine, syncScroll]);

  return (
    <section className="xy-frontstage-pane" aria-label={title}>
      <div className="xy-frontstage-toolbar">
        <div className="xy-frontstage-status">
          <i className={ready ? "ready" : undefined} aria-hidden="true" />
          <span>{label}</span>
          {inspectable && <small>点击内容可定位编辑</small>}
        </div>
        <div className="xy-frontstage-controls">
          {showSyncScrollToggle && onSyncScrollChange && (
            <button
              type="button"
              className={syncScroll ? "active" : undefined}
              aria-pressed={syncScroll}
              onClick={() => onSyncScrollChange(!syncScroll)}
              title="按行号同步滚动"
            >
              同步滚动
            </button>
          )}
          <div className="xy-segmented-mini" role="group" aria-label="预览视口">
            <button
              type="button"
              className={viewport === "desktop" ? "active" : undefined}
              aria-pressed={viewport === "desktop"}
              onClick={() => setViewport("desktop")}
              title={`桌面视口，最小宽度 ${DESKTOP_PREVIEW_WIDTH}px`}
            >
              桌面
            </button>
            <button
              type="button"
              className={viewport === "mobile" ? "active" : undefined}
              aria-pressed={viewport === "mobile"}
              onClick={() => setViewport("mobile")}
              title="手机 390px 视口"
            >
              手机
            </button>
          </div>
          <div className="xy-segmented-mini" role="group" aria-label="预览主题">
            <button
              type="button"
              className={theme === "inherit" ? "active" : undefined}
              aria-pressed={theme === "inherit"}
              onClick={() => setTheme("inherit")}
              title="跟随系统/当前主题"
            >
              自动
            </button>
            <button
              type="button"
              className={theme === "light" ? "active" : undefined}
              aria-pressed={theme === "light"}
              onClick={() => setTheme("light")}
              title="浅色预览"
            >
              浅色
            </button>
            <button
              type="button"
              className={theme === "dark" ? "active" : undefined}
              aria-pressed={theme === "dark"}
              onClick={() => setTheme("dark")}
              title="深色预览"
            >
              深色
            </button>
          </div>
        </div>
      </div>
      <div className={`xy-frontstage-stage viewport-${viewport}`} ref={stageRef} aria-busy={!loaded && !ready}>
        {!loaded && !ready && <span className="xy-frontstage-loading" role="status">正在载入前台…</span>}
        <iframe
          ref={frameRef}
          className="writing-frontstage-frame xy-frontstage-frame"
          src={src}
          title={title}
          style={viewport === "desktop" && stageWidth ? { width: stageWidth / desktopScale, zoom: desktopScale } : undefined}
          onLoad={() => {
            setLoaded(true);
            if (kind === "article") setReady(true);
            postState();
          }}
        />
      </div>
    </section>
  );
}

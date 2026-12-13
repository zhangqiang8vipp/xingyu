"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useId, useRef, useState } from "react";
import IslandAvatarIcon from "./IslandAvatarIcon";

type Props = {
  displayName: string;
  roleLabel: string;
  isAdmin: boolean;
  isLegacyAdminOnly: boolean;
};

export default function IslandAccountMenu({
  displayName,
  roleLabel,
  isAdmin,
  isLegacyAdminOnly,
}: Props) {
  const pathname = usePathname();
  const [open, setOpen] = useState(false);
  const [signingOut, setSigningOut] = useState(false);
  const wrapRef = useRef<HTMLDivElement>(null);
  const menuId = useId();
  const canInlineEditPage = isAdmin && (pathname === "/" || pathname === "/about" || pathname === "/connect");
  const inlineEditLabel = pathname === "/" ? "编辑首页（无缝模式）" : pathname === "/about" ? "编辑关于页（无缝模式）" : "编辑接入页（无缝模式）";

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (event: PointerEvent) => {
      if (!wrapRef.current?.contains(event.target as Node)) setOpen(false);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false);
    };
    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [open]);

  async function handleSignOut() {
    if (signingOut) return;
    setSigningOut(true);
    try {
      const endpoint = isLegacyAdminOnly ? "/api/admin/logout" : "/api/identity/logout";
      await fetch(endpoint, { method: "POST", credentials: "same-origin" });
      if (isAdmin && !isLegacyAdminOnly) {
        await fetch("/api/admin/logout", { method: "POST", credentials: "same-origin" }).catch(() => {});
      }
      window.location.reload();
    } catch {
      setSigningOut(false);
    }
  }

  return (
    <div className={`xy-island-account${open ? " open" : ""}`} ref={wrapRef}>
      <button
        type="button"
        className="xy-island-avatar-btn"
        aria-label={`${displayName} 账号与工作区`}
        aria-expanded={open}
        aria-controls={open ? menuId : undefined}
        aria-haspopup="menu"
        onClick={() => setOpen((prev) => !prev)}
      >
        <span className="xy-island-avatar-glyph" aria-hidden="true">
          <IslandAvatarIcon size={15} isAdmin={isAdmin} />
        </span>
        {isAdmin ? <i className="xy-island-role-dot" aria-hidden="true" /> : null}
      </button>

      {open ? (
        <div className="xy-island-hub-popover" id={menuId} role="menu" aria-label="账号与工作区菜单">
          <div className="xy-island-hub-head">
            <span className="xy-island-hub-avatar" aria-hidden="true">
              <IslandAvatarIcon size={17} isAdmin={isAdmin} />
            </span>
            <div className="xy-island-hub-meta">
              <b>{displayName}</b>
              <small>{roleLabel}</small>
            </div>
          </div>

          {canInlineEditPage ? (
            <div className="xy-island-hub-group">
              <span className="xy-island-hub-label">当前页面</span>
              <button
                type="button"
                role="menuitem"
                className="xy-island-hub-action"
                onClick={() => {
                  setOpen(false);
                  window.dispatchEvent(new CustomEvent("xingyu:inline-edit-toggle"));
                }}
              >
                <span>{inlineEditLabel}</span>
                <i>✎</i>
              </button>
            </div>
          ) : null}

          <div className="xy-island-hub-group">
            <span className="xy-island-hub-label">工作区</span>
            <Link href="/spaces" prefetch={false} role="menuitem" onClick={() => setOpen(false)}>
              <span>知识空间</span>
              <i>◇</i>
            </Link>
            <Link href={isAdmin ? "/archive?write=1" : "/spaces"} prefetch={false} role="menuitem" onClick={() => setOpen(false)}>
              <span>{isAdmin ? "写文章" : "写私有文档"}</span>
              <i>+</i>
            </Link>
            <Link href="/connect#my-connections" prefetch={false} role="menuitem" onClick={() => setOpen(false)}>
              <span>AI 连接与令牌</span>
              <i>↗</i>
            </Link>
          </div>

          {isAdmin ? (
            <div className="xy-island-hub-group">
              <span className="xy-island-hub-label">站点管理</span>
              <Link href="/admin?section=browse" prefetch={false} role="menuitem" onClick={() => setOpen(false)}>
                <span>站点总览</span>
                <i>◉</i>
              </Link>
              <Link href="/admin?section=files" prefetch={false} role="menuitem" onClick={() => setOpen(false)}>
                <span>文件与附件</span>
                <i>▧</i>
              </Link>
              <Link href="/admin?section=categories" prefetch={false} role="menuitem" onClick={() => setOpen(false)}>
                <span>分类管理</span>
                <i>#</i>
              </Link>
            </div>
          ) : null}

          <div className="xy-island-hub-foot">
            <button type="button" role="menuitem" disabled={signingOut} onClick={() => void handleSignOut()}>
              <span>{signingOut ? "正在退出…" : "安全退出"}</span>
              <i>⏻</i>
            </button>
          </div>
        </div>
      ) : null}
    </div>
  );
}

"use client";

import Link from "next/link";
import { useEffect, useId, useRef, useState } from "react";
import ThemeToggle from "../navigation/ThemeToggle";
import AxisMark from "../navigation/AxisMark";
import IslandAvatarIcon from "../navigation/IslandAvatarIcon";
import type { AdminSection, AdminStats } from "./admin-types";

type NavItem = {
  section: AdminSection;
  icon: string;
  label: string;
  short?: string;
  count?: (stats: AdminStats, categoryCount: number) => number;
  dock?: boolean;
};

const NAV_GROUPS: Array<{ id: string; label: string; items: NavItem[] }> = [
  {
    id: "content",
    label: "内容",
    items: [
      { section: "browse", icon: "◉", label: "浏览", count: (stats) => stats.total + stats.privateArticles, dock: true },
      { section: "articles", icon: "▤", label: "文章", count: (stats) => stats.total, dock: true },
      { section: "spaces", icon: "◇", label: "知识空间", short: "空间", count: (stats) => stats.privateArticles, dock: true },
      { section: "files", icon: "▧", label: "文件", short: "文件" },
    ],
  },
  {
    id: "site",
    label: "站点",
    items: [
      { section: "home", icon: "⌂", label: "首页" },
      { section: "about", icon: "○", label: "关于" },
      { section: "categories", icon: "#", label: "分类", count: (_, categoryCount) => categoryCount },
    ],
  },
  {
    id: "connect",
    label: "连接",
    items: [
      { section: "connect", icon: "↗", label: "接入" },
      { section: "integrations", icon: "◎", label: "AI 连接" },
    ],
  },
];

const MORE_SECTIONS = new Set<AdminSection>(["files", "home", "about", "categories", "connect", "integrations"]);

// The same sidebar serves personal/organization areas; no second console navigation theme.
const ACCOUNT_LINKS = [
  { href:"/admin?section=spaces", icon:"◇", label:"知识空间", area:"workspace" },
  { href:"/ai-connections", icon:"↗", label:"AI 连接", area:"ai-connections" },
] as const;
const EMPTY_STATS:AdminStats={total:0,published:0,drafts:0,views:0,privateArticles:0};

function NavButton({
  item,
  selected,
  stats,
  categoryCount,
  compact,
  onSelect,
}: {
  item: NavItem;
  selected: boolean;
  stats: AdminStats;
  categoryCount: number;
  compact?: boolean;
  onSelect: (section: AdminSection) => void;
}) {
  const count = item.count?.(stats, categoryCount);
  return <button
    type="button"
    data-icon={item.icon}
    title={item.label}
    aria-current={selected?"page":undefined}
    className={selected ? "selected" : undefined}
    onClick={() => onSelect(item.section)}
  >
    <span>{compact && item.short ? item.short : item.label}</span>
    {count !== undefined ? <b>{count}</b> : null}
  </button>;
}

export default function AdminSidebar({
  brandName,
  userName,
  section,
  stats,
  categoryCount,
  collapsed,
  onSectionChange,
  onToggle,
  onSignOut,
  accountArea,
  isLegacyAdmin=false,
  isPersonalAccount=false,
}: {
  brandName: string;
  avatarUrl?: string;
  authorName?: string;
  userName: string;
  section?: AdminSection;
  stats?: AdminStats;
  categoryCount?: number;
  accountArea?: "workspace"|"organizations"|"ai-connections";
  isLegacyAdmin?: boolean;
  isPersonalAccount?: boolean;
  collapsed: boolean;
  onSectionChange?: (section: AdminSection) => void;
  onToggle: () => void;
  onSignOut: () => void;
}) {
  const [moreOpen, setMoreOpen] = useState(false);
  const [hubOpen, setHubOpen] = useState(false);
  const moreRef = useRef<HTMLDivElement>(null);
  const hubRef = useRef<HTMLDivElement>(null);
  const moreSheetId = useId();
  const hubMenuId = useId();
  const moreActive = !accountArea && MORE_SECTIONS.has(section??"browse");
  const visibleGroups = isPersonalAccount ? NAV_GROUPS.filter((group) => group.id !== "site") : NAV_GROUPS;
  const dockItems = visibleGroups.flatMap((group) => group.items).filter((item) => item.dock);
  const moreItems = visibleGroups.flatMap((group) => group.items).filter((item) => !item.dock);
  const activeMoreItem = moreItems.find((item) => item.section === section);

  useEffect(() => {
    if (!moreOpen) return;
    const close = (event: PointerEvent) => {
      if (!moreRef.current?.contains(event.target as Node)) setMoreOpen(false);
    };
    const closeWithEscape = (event: KeyboardEvent) => {
      if (event.key === "Escape") setMoreOpen(false);
    };
    document.addEventListener("pointerdown", close);
    document.addEventListener("keydown", closeWithEscape);
    return () => {
      document.removeEventListener("pointerdown", close);
      document.removeEventListener("keydown", closeWithEscape);
    };
  }, [moreOpen]);

  useEffect(() => {
    if (!hubOpen) return;
    const close = (event: PointerEvent) => {
      if (!hubRef.current?.contains(event.target as Node)) setHubOpen(false);
    };
    const closeWithEscape = (event: KeyboardEvent) => {
      if (event.key === "Escape") setHubOpen(false);
    };
    document.addEventListener("pointerdown", close);
    document.addEventListener("keydown", closeWithEscape);
    return () => {
      document.removeEventListener("pointerdown", close);
      document.removeEventListener("keydown", closeWithEscape);
    };
  }, [hubOpen]);

  const select = (next: AdminSection) => {
    setMoreOpen(false);
    setHubOpen(false);
    onSectionChange?.(next);
  };

  return <><aside className="admin-sidebar">
    <div className="admin-sidebar-top">
      <Link className="brand admin-brand" href="/" aria-label={brandName + "首页"}>
        <AxisMark className="brand-axis admin-brand-axis" />
        <span className="admin-brand-full">{brandName}</span>
      </Link>
      <div className="admin-mobile-actions">
        <Link href="/" target="_blank" aria-label="查看前台">↗</Link>
        <button type="button" onClick={onSignOut} aria-label="安全退出">⏻</button>
      </div>
      <ThemeToggle />
    </div>
    <nav className="admin-nav-desktop">
      {accountArea ? <div className="admin-nav-block admin-nav-primary-inline">
        <div className="admin-nav-group">协作</div>
        {ACCOUNT_LINKS.map(item=><Link key={item.area} href={item.href}
          data-icon={item.icon} title={item.label} aria-current={accountArea===item.area?"page":undefined}
          className={accountArea===item.area?"selected":undefined}><span>{item.label}</span></Link>)}
        {isLegacyAdmin?<Link data-icon="⌂" href="/admin" title="原写作后台">
          <span>原写作后台</span></Link>:null}
      </div> : visibleGroups.map((group) => <div className={`admin-nav-block${group.id === "content" ? " admin-nav-primary-inline" : " admin-nav-secondary-group"}`} key={group.id}>
        <div className="admin-nav-group">{group.label}</div>
        {group.items.map((item) => <NavButton
          key={item.section}
          item={item}
          selected={section === item.section}
          stats={stats??EMPTY_STATS}
          categoryCount={categoryCount??0}
          onSelect={select}
        />)}
      </div>)}
      <Link data-icon="✧" title="问问知识库" className="admin-desktop-utility" href="/ask?scope=mine">问问知识库</Link>
      <Link data-icon="↗" title="查看前台" className="admin-desktop-utility" href="/" target="_blank">查看前台</Link>
      <button data-icon="⏻" title="安全退出" className="admin-desktop-utility" type="button" onClick={onSignOut}>安全退出</button>
    </nav>
    <div className="xy-admin-island-right" ref={hubRef}>
      <ThemeToggle />
      <button
        type="button"
        className={`admin-user xy-admin-hub-trigger${hubOpen ? " open" : ""}${moreActive ? " has-active" : ""}`}
        aria-expanded={hubOpen}
        aria-controls={hubOpen ? hubMenuId : undefined}
        aria-haspopup="menu"
        aria-label={`${userName} 工作区与管理菜单`}
        onClick={() => setHubOpen((prev) => !prev)}
      >
        <span aria-hidden="true"><IslandAvatarIcon size={15} isAdmin={!accountArea && !isPersonalAccount} /></span>
        <div>
          <b>{activeMoreItem ? activeMoreItem.label : userName}</b>
          <small>{activeMoreItem ? "更多管理" : accountArea?"星屿账号":isPersonalAccount?"个人账号":"管理员"}</small>
        </div>
        <i className="xy-admin-hub-caret" aria-hidden="true">▾</i>
      </button>

      {hubOpen ? (
        <div className="xy-admin-hub-popover" id={hubMenuId} role="menu" aria-label="工作区与管理功能">
          <div className="xy-admin-hub-head">
            <span className="xy-admin-hub-avatar" aria-hidden="true"><IslandAvatarIcon size={17} isAdmin={!accountArea && !isPersonalAccount} /></span>
            <div className="xy-admin-hub-meta">
              <b>{userName}</b>
              <small>{accountArea ? "星屿账号" : isPersonalAccount ? "个人账号" : "站点管理员"}</small>
            </div>
          </div>

          {!accountArea ? (
            <>
              <div className="xy-admin-hub-group">
                <span className="xy-admin-hub-label">内容与分类</span>
                {moreItems.filter((item) => item.section === "files" || item.section === "categories").map((item) => (
                  <NavButton
                    key={item.section}
                    item={item}
                    selected={section === item.section}
                    stats={stats ?? EMPTY_STATS}
                    categoryCount={categoryCount ?? 0}
                    onSelect={select}
                  />
                ))}
              </div>

              {!isPersonalAccount ? (
                <div className="xy-admin-hub-group">
                  <span className="xy-admin-hub-label">站点页面（实时画布）</span>
                  {moreItems.filter((item) => item.section === "home" || item.section === "about").map((item) => (
                    <NavButton
                      key={item.section}
                      item={item}
                      selected={section === item.section}
                      stats={stats ?? EMPTY_STATS}
                      categoryCount={categoryCount ?? 0}
                      onSelect={select}
                    />
                  ))}
                </div>
              ) : null}

              <div className="xy-admin-hub-group">
                <span className="xy-admin-hub-label">连接与 AI</span>
                {moreItems.filter((item) => item.section === "connect" || item.section === "integrations").map((item) => (
                  <NavButton
                    key={item.section}
                    item={item}
                    selected={section === item.section}
                    stats={stats ?? EMPTY_STATS}
                    categoryCount={categoryCount ?? 0}
                    onSelect={select}
                  />
                ))}
              </div>
            </>
          ) : null}

          <div className="xy-admin-hub-group">
            <span className="xy-admin-hub-label">快捷入口</span>
            <Link href="/ask?scope=mine" role="menuitem" onClick={() => setHubOpen(false)}>
              <span>问问知识库</span>
              <i>✧</i>
            </Link>
            <Link href="/" target="_blank" role="menuitem" onClick={() => setHubOpen(false)}>
              <span>查看前台</span>
              <i>↗</i>
            </Link>
          </div>

          <div className="xy-admin-hub-foot">
            <button type="button" role="menuitem" onClick={() => { setHubOpen(false); onSignOut(); }}>
              <span>安全退出</span>
              <i>⏻</i>
            </button>
          </div>
        </div>
      ) : null}
    </div>
    <button className="admin-sidebar-collapse" type="button" onClick={onToggle} aria-expanded={!collapsed} aria-label={collapsed ? "展开管理栏" : "收起管理栏"} title={collapsed ? "展开管理栏" : "收起管理栏"}><span aria-hidden="true">{collapsed ? "›" : "‹"}</span></button>
  </aside>
    <div className="admin-more" ref={moreRef}>
      {accountArea ? <nav className="admin-dock" aria-label="手机快捷导航">
        {ACCOUNT_LINKS.map(item=><Link key={item.area} href={item.href} data-icon={item.icon}
          aria-current={accountArea===item.area?"page":undefined}
          className={accountArea===item.area?"selected":undefined}>{item.label}</Link>)}
        <Link data-icon="✧" href="/ask?scope=mine">知识问答</Link>
        <Link data-icon="⌂" href="/">返回博客</Link>
      </nav> : <>
      {moreOpen ? <div className="admin-more-sheet" id={moreSheetId} aria-label="更多导航入口">
        {moreItems.map((item) => <NavButton
          key={item.section}
          item={item}
          selected={section === item.section}
          stats={stats??EMPTY_STATS}
          categoryCount={categoryCount??0}
          onSelect={select}
        />)}
      </div> : null}
      <nav className="admin-dock" aria-label="手机快捷导航">
        {dockItems.map((item) => <NavButton
          key={item.section}
          item={item}
          selected={section === item.section}
          stats={stats??EMPTY_STATS}
          categoryCount={categoryCount??0}
          compact
          onSelect={select}
        />)}
        <button
          type="button"
          data-icon="⋯"
          aria-label="更多导航"
          className={moreActive || moreOpen ? "selected" : undefined}
          aria-expanded={moreOpen}
          aria-controls={moreOpen ? moreSheetId : undefined}
          onClick={() => setMoreOpen((open) => !open)}
        ><span>更多</span></button>
      </nav>
      </>}
    </div>
  </>;
}

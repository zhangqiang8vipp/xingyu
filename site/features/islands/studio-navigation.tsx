import Link from "next/link";
import { useEffect, useState } from "react";
import { Preferences, type Locale } from "./chrome";
import { IslandAvatar, useUserAvatarSeed } from "./avatar";
import { Icon, Wordmark, type SymbolName } from "./icons";
import { request, studioUrl, type StudioProps } from "./studio-kit";
import { setE2eeAccountScope } from "@/features/crypto/vault";
import { readSample } from "./community/shared";
import { openGlobalAsk } from "./global-ask/context-bus";

function prefetchView(view: string) {
  if (view === "library" || view === "editor" || view === "publish") void import("./writing");
  else if (view === "settings" || view === "notifications" || view === "team") void import("./community");
  else if (view === "assets" || view === "ask" || view === "connections") void import("./tools");
  else if (view === "rooms") void import("./rooms");
  else if (view === "chat") void import("./chat");
  else if (view === "health") void import("./studio-health");
  else if (view === "templates") void import("./studio-templates");
  else if (view === "search") void import("./studio-search");
  else if (view === "reviews") void import("./studio-reviews");
}

const items = [
  ["home", "home", "工作台", "Overview"],
  ["library", "folder", "知识空间", "Library"],
  ["templates", "grid", "模板库", "Templates"],
  ["assets", "image", "素材与导入", "Media & import"],
  ["publish", "send", "博客发布", "Publishing"],
  ["reviews", "chat", "评论与审阅", "Reviews"],
  ["rooms", "compass", "多端协作", "Collaboration"],
  ["chat", "system", "Agent 台", "Agent Desk"],
  ["team", "users", "团队协作", "Team"],
  ["ask", "stars", "AI 问答", "Ask AI"],
  ["health", "layers", "知识健康", "Health & Graph"],
  ["connections", "link", "AI 与 MCP", "AI & MCP"],
  ["settings", "tune", "设置", "Settings"],
] as const;

export function viewTitle(view: string, { t }: Locale) {
  if (view === "editor") return t("文档编辑", "Editor");
  if (view === "notifications") return t("通知中心", "Notifications");
  if (view === "search") return t("搜索", "Search");
  const item = items.find(i => i[0] === view) ?? items[0];
  return t(item[2],item[3]);
}

export function ProfileMenu({ demo, user, locale: { t } }: StudioProps) {
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const avatarSeed = useUserAvatarSeed(user.id || user.email || user.name);
  async function leave() {
    if (busy) return;
    if (!demo) {
      if (!window.confirm(t("确认退出当前账号？", "Sign out of this account?"))) return;
      setBusy(true);
      try {
        const response = await fetch("/api/identity/logout", { method: "POST" });
        if (!response.ok) throw new Error();
      } catch { setBusy(false); setFailed(true); return; }
    }
    // Sign-out / account switch: drop all in-memory SM2 & PIN leases (5-min unlock state)
    // immediately. Each account's encrypted keyring in IndexedDB is intentionally preserved.
    setE2eeAccountScope(null);
    location.replace("/studio");
  }
  return <details data-dismiss-outside="" className="is-pop st-profile">
    <summary>
      <IslandAvatar seed={avatarSeed} size={36} />
      <div style={{ minWidth: 0 }}>
        <strong className="ok-line-1" style={{ display: "block" }} title={user.name}>{user.name}</strong>
        <small className="ok-line-1" style={{ display: "block" }}>{user.email || (demo ? "linyu@xingyu.space" : user.id.slice(0,8))}</small>
      </div>
      <Icon name="down" size={16} />
    </summary>
    <div className="is-menu">
      <a href={studioUrl("settings", demo)} data-route-transition="none"><Icon name="tune"/>{t("账号设置", "Account")}</a>
      <Link href="/" data-route-transition="none"><Icon name="compass"/>{t("返回星屿", "Back to Xingyu")}</Link>
      <button onClick={leave} disabled={busy}><Icon name="logout"/>{demo ? t("切换云端账号", "Sign in to cloud") : t("退出登录", "Sign out")}</button>
      {failed && <p role="alert">{t("退出失败，请重试。", "Sign out failed. Retry.")}</p>}
    </div>
  </details>;
}

export function Sidebar(props: StudioProps & { close: () => void }) {
  const { demo, view, locale: { t } } = props;
  function link([key, icon, zh, en]: [string, SymbolName, string, string] | (typeof items)[number]) {
    return <a key={key} href={studioUrl(key, demo)} aria-current={view === key ? "page" : undefined}
      onMouseEnter={() => prefetchView(key)} onFocus={() => prefetchView(key)}
      data-route-transition="none"><Icon name={icon} size={19} />{t(zh,en)}</a>;
  }
  return <aside className="st-sidebar">
    <div className="st-brand"><Wordmark /><button className="is-icon st-mobile" onClick={props.close} aria-label={t("关闭菜单","Close menu")}><Icon name="close" /></button></div>
    <a className="st-btn st-primary st-create" data-route-transition="none" href={studioUrl("editor", demo)}>
      <Icon name="plus" size={19} />{t("新建文档", "New document")}
    </a>
    <nav aria-label={t("创作导航","Studio navigation")}>
      {items.slice(0,4).map(link)}
      <div>{t("发布与协作", "Publish & collaborate")}</div>
      {items.slice(4,8).map(link)}
      <div>{t("工具与管理", "Tools & settings")}</div>
      {items.slice(8).map(link)}
    </nav>
    <ProfileMenu {...props} />
  </aside>;
}

function Notifications({ demo, view, locale: { t } }: StudioProps) {
  const [unread, setUnread] = useState(false);
  useEffect(() => {
    if (view === "notifications") return;
    const controller = new AbortController();
    type Notices = { notifications: { id: string; is_read: boolean }[] | null };
    const path = "/api/v1/notifications";
    const load = async () => {
      if (demo) return readSample<Notices>(path)?.notifications?.some(item => !item.is_read) ?? true;
      return Boolean((await request<Notices>(path + "?unread_only=true", { signal: controller.signal })).notifications?.length);
    };
    load().then(flag => { if (!controller.signal.aborted) setUnread(flag); }).catch(() => {});
    return () => controller.abort();
  }, [demo,view]);
  return <a href={studioUrl("notifications",demo)} className="is-icon st-bell" aria-label={t("通知中心", "Notifications")} data-route-transition="none">
    <Icon name="bell" size={20}/>{unread && <i/>}
  </a>;
}

export function Topbar(props: StudioProps & { open: () => void; openCommand: () => void }) {
  const { locale, demo, view } = props;
  const { t } = locale;
  return <header className="st-top">
    <button type="button" className="is-icon st-mobile" onClick={props.open} aria-label={t("打开导航", "Navigation")}><Icon name="menu" size={22} /></button>
    <div className="st-crumb">{viewTitle(view,locale)}</div>
    {demo && <a className="st-badge" style={{ background: "var(--wash)", color: "var(--body)", border: "1px solid var(--rule)" }}
      title={t("当前为本地工作区，点击登录云端账号", "Local workspace active. Click to sign in.")} href="/studio" data-route-transition="none">
      <i style={{ background: "var(--sea)" }}/>{t("示例 · 登录", "Demo · Sign in")}</a>}
    <div className="st-controls">
      <button type="button" className="st-search-open" onClick={props.openCommand} aria-label={t("搜索与命令面板", "Search & command palette")}>
        <Icon name="search"/><span>{t("搜索命令…", "Search…")}</span><kbd>Ctrl K</kbd>
      </button>
      <Preferences locale={locale} />
      <Notifications {...props} />
      <button className="st-inline-ask is-icon" type="button" onClick={() => openGlobalAsk()} aria-label={t("打开 AI 助手", "Ask AI")}><Icon name="stars" size={19}/></button>
    </div>
  </header>;
}

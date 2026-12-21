import { lazy, Suspense, useEffect, useRef, useState, type FormEvent } from "react";
import { request, studioUrl } from "../studio-kit";
import { IslandAvatar, regenerateAvatarSeed, setStoredAvatarSeed, useUserAvatarSeed } from "../avatar";
import { Icon } from "../icons";
import { Label, Line, roleNames, Tabs, useAction, useResource, type SectionProps } from "./shared";
import { Usage } from "./usage";
import { Enterprise } from "./enterprise";
import { SecurityKeys } from "./key-vault";

const Markdown = lazy(() => import("@/features/markdown/MarkdownRenderer"));
type Site = { id: string; title: string; subtitle: string; handle: string; status: string; custom_domain?: string };
type Category = { id: string; name: string; slug: string; description: string };
type PublicPage = { title: string; subtitle: string; content_markdown: string };

export function Settings(props: SectionProps) {
  const { t } = props.locale;
  const [section, select] = useState<"account" | "pages" | "categories" | "keys" | "enterprise" | "usage">(() => {
    if (typeof window === "undefined") return "account";
    const tab = new URLSearchParams(window.location.search).get("tab");
    return tab === "keys" || tab === "pages" || tab === "categories" || tab === "enterprise" || tab === "usage" ? tab : "account";
  });
  const dirtyRef = useRef(false);
  const abandonChanges = () => !dirtyRef.current || window.confirm(t("离开会丢失未保存的页面修改，继续吗？", "Leave and discard unsaved changes?"));
  function choose(next: typeof section) {
    if (next !== section && abandonChanges()) select(next);
  }
  return <>
    <Tabs value={section} choose={choose} items={{
      account: t("账户与博客", "Account"), pages: t("公共页面", "Pages"),
      categories: t("分类", "Categories"), keys: t("安全密钥 (E2EE)", "E2EE Keys"),
      enterprise: t("企业身份与协议", "SSO & Protocols"), usage: t("用量与诊断", "Usage"),
    }} />
    {section === "account" && <Account {...props} />}
    {section === "pages" && <Pages {...props} dirtyRef={dirtyRef} abandonChanges={abandonChanges} />}
    {section === "categories" && <Categories {...props} />}
    {section === "keys" && <SecurityKeys {...props} />}
    {section === "enterprise" && <Enterprise {...props} />}
    {section === "usage" && <Usage {...props} />}
  </>;
}

function Account(props: SectionProps) {
  const { locale, user, demo } = props;
  const { t } = locale;
  const avatarKey = user.id || user.email || user.name;
  const avatarSeed = useUserAvatarSeed(avatarKey);
  const [rollBatch, setRollBatch] = useState(0);
  const candidateSeeds = Array.from({ length: 6 }, (_, i) => `${avatarKey}:pick-${rollBatch}-${i}`);
  const sites = useResource<{ sites: Site[] | null }>(props, "/api/v1/sites", {
    sites: [{ id: "linyu", title: t("海边手记", "Coastal diary"), handle: "linyu", subtitle: t("风、潮汐与日常生活", "Wind, tides and everyday life"), status: "active" }],
  });
  return <div className="cm-bento">
    <section className="st-panel cm-profile">
      <div className="cm-person">
        <IslandAvatar seed={avatarSeed} size={76} />
        <div className="cm-main"><h2 className="st-title">{user.name}</h2><p>{user.email || "linyu@xingyu.space"}</p></div>
        <button type="button" className="st-btn" onClick={() => regenerateAvatarSeed(avatarKey)}>{t("随机新头像", "Randomize")}</button>
        <span className="cm-badge">{roleNames(locale)[user.role] ?? user.role}</span>
      </div>
      <Line title={t("手绘头像挑选", "Gouache avatars")}>
        <div style={{ display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
          {candidateSeeds.map(s => (
            <button
              key={s}
              type="button"
              onClick={() => setStoredAvatarSeed(avatarKey, s)}
              title={t("点击设为头像", "Use this avatar")}
              style={{
                padding: 2,
                borderRadius: "50%",
                border: avatarSeed === s ? "2px solid var(--sky-accent, #2c7be5)" : "2px solid transparent",
                background: "transparent",
                cursor: "pointer",
              }}
            >
              <IslandAvatar seed={s} size={36} />
            </button>
          ))}
          <button type="button" className="cm-action" onClick={() => setRollBatch(n => n + 1)}>
            {t("换一批", "More")}
          </button>
        </div>
      </Line>
      <Line title={t("用户 ID", "User ID")}><code>{user.id}</code></Line>
      <Line title={t("界面语言", "Language")}>
        <button className="cm-action" type="button" onClick={locale.changeLanguage}>
          <Icon name="globe" size={16} />{t("切换到 English", "切换到中文")}
        </button>
      </Line>
    </section>
    <section className="st-panel">
      <h2 className="st-title">{t("发布站点", "Publishing sites")}</h2>
      {sites.status}
      {sites.data?.sites?.map(site => <div key={site.id} className="cm-person">
        <span className="cm-icon"><Icon name="globe" /></span>
        <div className="cm-main"><h3>{site.title} <small>@{site.handle}</small></h3><p>{site.custom_domain || site.subtitle}</p></div>
        {site.status === "active" ? <div className="cm-actions">
          <a href={studioUrl("publish", demo, { site: site.id })} data-route-transition="none" className="st-btn">{t("管理文章", "Manage posts")}</a>
          <a href={demo ? "/studio/blog?demo=1" : "/blog/" + encodeURIComponent(site.handle)} data-route-transition="none" className="cm-action">{t("访问", "Open")}<Icon name="external" size={15} /></a>
        </div> : <span className="cm-badge">{site.status}</span>}
      </div>)}
      {sites.data && !sites.data.sites?.length && <p className="cm-empty">{t("还没有绑定的博客。", "No blogs are connected yet.")}</p>}
    </section>
  </div>;
}

function Categories(props: SectionProps) {
  const { locale, demo, user } = props;
  const { t } = locale;
  const path = "/api/v1/categories";
  const categories = useResource<{ categories: Category[] | null }>(props, path, {
    categories: [
      { id: "notes", name: t("随笔", "Notes"), slug: "notes", description: t("日常与观察", "Notes from everyday life") },
      { id: "design", name: t("设计", "Design"), slug: "design", description: t("排版、界面与阅读体验", "Type, interfaces and reading") },
    ],
  });
  const rows = categories.data?.categories ?? [];
  const action = useAction(locale);
  const [adding, setAdding] = useState(false);
  const admin = user.role === "admin" || user.role === "owner";
  function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    const item = { name: String(fields.get("name")).trim(), slug: String(fields.get("slug")).trim(), description: String(fields.get("description")).trim() };
    action.run(async () => {
      if (!item.name) throw new Error(t("请填写分类名称。", "A name is required."));
      if (demo) {
        if (item.slug && rows.some(row => row.slug === item.slug)) throw new Error(t("标识已使用。", "This slug is in use."));
        const id = crypto.randomUUID();
        categories.updatePreview({ categories: [...rows, { ...item, id, slug: item.slug || "cat-" + id.slice(0, 6) }] });
      } else {
        await request(path, { method: "POST", body: JSON.stringify(item) });
        categories.refresh();
      }
      setAdding(false);
    }, t("分类已创建。", "Category created."));
  }
  function remove(item: Category) {
    if (!window.confirm(t("确认删除分类", "Delete category") + " “" + item.name + "”?")) return;
    action.run(async () => {
      if (demo) categories.updatePreview({ categories: rows.filter(row => row.id !== item.id) });
      else {
        await request(path + "/" + encodeURIComponent(item.id), { method: "DELETE" });
        categories.refresh();
      }
    }, t("分类已删除。", "Category removed."));
  }
  return <section className="st-panel st-stack">
    <div className="cm-between">
      <h2 className="st-title">{t("文章分类", "Post categories")}</h2>
      {admin && <button type="button" className="st-btn st-primary" disabled={action.busy || !categories.data} onClick={() => setAdding(!adding)}>
        <Icon name={adding ? "close" : "plus"} size={16} />{adding ? t("取消", "Cancel") : t("新建分类", "New category")}
      </button>}
    </div>
    {categories.status}{action.feedback}
    {admin && adding && <form className="cm-form" onSubmit={create}>
      <Label title={t("分类名称", "Name")}><input name="name" className="st-field" required /></Label>
      <Label title={t("标识（可选）", "Slug (optional)")}><input name="slug" className="st-field" /></Label>
      <Label title={t("描述", "Description")}><input name="description" className="st-field" /></Label>
      <button className="st-btn st-primary" type="submit" disabled={action.busy}>{t("保存分类", "Save category")}</button>
    </form>}
    <div>
      {rows.map(item => <div key={item.id} className="cm-person">
        <span className="cm-icon"><Icon name="layers" /></span><div className="cm-main"><h3>{item.name} <small>/{item.slug}</small></h3><p>{item.description}</p></div>
        {admin && <button type="button" className="cm-action cm-danger" disabled={action.busy} onClick={() => remove(item)}>{t("删除", "Delete")}</button>}
      </div>)}
      {categories.data && !rows.length && <p className="cm-empty">{t("还没有分类。", "No categories yet.")}</p>}
    </div>
  </section>;
}

function Pages(props: SectionProps & { dirtyRef: { current: boolean }; abandonChanges: () => boolean }) {
  const [slug, setSlug] = useState<"about" | "connect">("about");
  const { t } = props.locale;
  const sample = slug === "about" ? {
    title: t("关于海边手记", "About Coastal diary"), subtitle: t("风、潮汐与日常生活", "Wind, tides and everyday life"),
    content_markdown: t("从家走到海边只要十分钟。\n\n我在这里写下沿途看见的人、书和天气。", "The sea is a ten-minute walk from home.\n\nI write here about people, books and the weather along the way."),
  } : {
    title: t("接入星屿", "Connect to Xingyu"), subtitle: t("和常用的 AI 助手一起写作", "Write with your AI assistant"),
    content_markdown: t("在工作台中打开 **AI 连接**，选择适合的授权方式。", "Open **AI connections** in your studio to choose how to grant access."),
  };
  const page = useResource<PublicPage>(props, "/api/v1/pages/" + slug, sample, true);
  return <section className="st-panel st-stack">
    <Tabs value={slug} choose={next => { if (next !== slug && props.abandonChanges()) setSlug(next); }}
      items={{ about: t("关于", "About"), connect: t("接入指南", "Connection guide") }} />
    <p className="cm-hint">{t("这些页面面向所有访客。当前展示的是全站公开版本，保存会更新当前工作区对应的公共页面。", "These pages are public. You are viewing the public version. Saving publishes this workspace’s copy.")}</p>
    {page.status || <PageEditor {...props} slug={slug} key={slug} original={page.data ?? { title: "", subtitle: "", content_markdown: "" }} saveDemo={page.updatePreview} />}
  </section>;
}

function PageEditor({ slug, original, saveDemo, locale, demo, user, dirtyRef }: SectionProps & {
  slug: string; original: PublicPage; saveDemo: (next: PublicPage) => void; dirtyRef: { current: boolean };
}) {
  const { t } = locale;
  const [changes, setChanges] = useState<PublicPage | null>(null);
  const [preview, setPreview] = useState(false);
  const [saved, setSaved] = useState<PublicPage | null>(null);
  const action = useAction(locale);
  const editable = user.role === "admin" || user.role === "owner";
  const draft = changes ?? saved ?? original;
  useEffect(() => {
    if (!changes) return;
    dirtyRef.current = true;
    function stop(event: BeforeUnloadEvent) { event.preventDefault(); }
    window.addEventListener("beforeunload", stop);
    return () => { dirtyRef.current = false; window.removeEventListener("beforeunload", stop); };
  }, [changes, dirtyRef]);

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!editable || !changes || !window.confirm(t("现在更新公共页面？", "Publish the page now?"))) return;
    action.run(async () => {
      if (demo) saveDemo(draft);
      else await request("/api/v1/pages/" + slug, { method: "PUT", body: JSON.stringify(draft) });
      setSaved(draft);
      setChanges(null);
    }, t("页面已保存并更新。", "Page saved and updated."));
  }

  return <form onSubmit={save} className="st-stack">
    {!editable || preview ? <div className="cm-preview">
      <h2 className="st-title">{draft.title}</h2><p className="cm-hint">{draft.subtitle}</p>
      <div className="markdown-body"><Suspense fallback={<p>{t("读取中…", "Loading…")}</p>}><Markdown>{draft.content_markdown}</Markdown></Suspense></div>
    </div> : <fieldset className="st-stack" disabled={action.busy}>
      <Label title={t("页面标题", "Page title")}><input className="st-field" required value={draft.title} onChange={event => setChanges({ ...draft, title: event.target.value })} /></Label>
      <Label title={t("副标题", "Subtitle")}><input className="st-field" value={draft.subtitle} onChange={event => setChanges({ ...draft, subtitle: event.target.value })} /></Label>
      <Label title={t("正文 · Markdown", "Body · Markdown")}><textarea className="st-field" rows={6} value={draft.content_markdown} onChange={event => setChanges({ ...draft, content_markdown: event.target.value })} /></Label>
    </fieldset>}
    {editable && <div className="cm-actions">
      <button type="button" className="st-btn" onClick={() => setPreview(!preview)}>{preview ? t("继续编辑", "Edit") : t("预览", "Preview")}</button>
      <button type="submit" className="st-btn st-primary" disabled={action.busy || !changes || !draft.title.trim()}>{t("保存并发布", "Publish changes")}</button>
    </div>}
    {action.feedback}
  </form>;
}

import Link from "next/link";
import { getCategories, getSiteSettings, listAdminPosts, listArchivePosts } from "@/db/queries";
import { listSpacePosts } from "@/db/spaces";
import { listKnowledgePage } from "@/db/knowledge-list";
import { ensurePersonalWorkspace } from "@/db/workspace-access";
import { currentIdentity } from "@/server/auth/identity";
import { getAdminIdentity } from "@/server/auth/admin-auth";
import type { PageSearchParams } from "../content-utils";
import { CONTENT_LIMITS, copyrightText } from "@/domain/site/config";
import StableLink from "../StableLink";
import ArchiveExplorer from "./ArchiveExplorer";
import ArchivePersonalList, { type PersonalArchiveItem } from "./ArchivePersonalList";
import ArchiveWriteButton from "./ArchiveWriteButton";
import ArchiveCategoryManager from "./ArchiveCategoryManager";
import SiteNavigation from "@/features/navigation/SiteNavigation";
import ArchiveNavCenter from "./ArchiveNavCenter";
import Button from "@/features/ui/Button";
import Field from "@/features/ui/Field";

export const dynamic = "force-dynamic";

type ArchiveScope = "public" | "drafts" | "mine";

export default async function ArchivePage({ searchParams }: { searchParams: PageSearchParams }) {
  const search = await searchParams;
  const category = typeof search.category === "string" ? search.category : "all";
  const query = typeof search.q === "string" ? search.q.trim() : "";

  let user: Awaited<ReturnType<typeof currentIdentity>> = null;
  let admin: Awaited<ReturnType<typeof getAdminIdentity>> = null;
  try {
    user = await currentIdentity();
    admin = await getAdminIdentity(user);
  } catch {
    // Public cacheable render or test environment without cookies/DB.
  }

  const isSignedIn = Boolean(user || admin);
  const isAdmin = Boolean(admin);
  const rawScope = typeof search.scope === "string" ? search.scope : "public";
  const scope: ArchiveScope =
    !isSignedIn ? "public"
      : rawScope === "drafts" && isAdmin ? "drafts"
        : rawScope === "mine" ? "mine"
          : "public";

  const [categories, settings] = await Promise.all([
    getCategories(),
    getSiteSettings(),
  ]);

  const publicResult = scope === "public"
    ? await listArchivePosts({ category, query, limit: CONTENT_LIMITS.archiveBatch })
    : { rows: [], nextCursor: null };

  let personalRows: PersonalArchiveItem[] = [];
  if (scope === "drafts" && isAdmin) {
    const drafts = await listAdminPosts({ status: "draft", category, query, limit: CONTENT_LIMITS.archiveBatch });
    personalRows = drafts.rows.map((post) => ({
      id: post.id,
      publicId: post.publicId,
      version: post.version,
      title: post.title || "未命名草稿",
      excerpt: post.excerpt || "尚未填写摘要，点击继续编辑。",
      categoryName: post.categoryName || "草稿",
      categoryColor: null,
      badge: "草稿",
      date: post.updatedAt || post.publishedAt,
      canEdit: true,
    }));
  } else if (scope === "mine" && isAdmin) {
    const spaceResult = await listSpacePosts({
      spaceId: 0,
      allSpaces: true,
      query,
      category,
      limit: CONTENT_LIMITS.archiveBatch,
    });
    personalRows = spaceResult.rows.map((post) => ({
      id: post.id,
      publicId: post.publicId,
      version: "version" in post && typeof post.version === "number" ? post.version : 1,
      title: post.title || "未命名文章",
      excerpt: post.excerpt || "知识空间私有文档，点击进入编辑。",
      categoryName: post.spacePath || post.categoryName || "知识空间",
      categoryColor: null,
      badge: post.status === "published" ? "知识空间" : "空间草稿",
      date: post.updatedAt || post.publishedAt,
      canEdit: true,
    }));
  } else if (scope === "mine" && user) {
    const workspaceId = await ensurePersonalWorkspace(user.userId);
    const mine = await listKnowledgePage({
      userId: user.userId,
      workspaceId,
      type: "mine",
      status: "all",
      query,
      category,
      cursor: null,
      limit: CONTENT_LIMITS.archiveBatch,
      origin: "",
    });
    personalRows = mine.posts.map((post) => ({
      id: post.id,
      publicId: post.publicId,
      version: post.version,
      title: post.title || "未命名文章",
      excerpt: post.excerpt || "个人知识库文档，点击进入编辑。",
      categoryName: post.categoryName || "个人知识",
      categoryColor: post.categoryColor || null,
      badge: "个人知识",
      date: post.updatedAt || post.publishedAt,
      canEdit: Boolean(post.canEdit),
    }));
  }

  const selectedCategory = categories.find((item) => item.slug === category);

  const href = (next: { category?: string; scope?: ArchiveScope }) => {
    const params = new URLSearchParams();
    const nextScope = next.scope ?? scope;
    const nextCategory = next.category ?? (next.scope && next.scope !== scope ? "all" : category);
    if (nextScope !== "public") params.set("scope", nextScope);
    if (nextCategory !== "all") params.set("category", nextCategory);
    if (query) params.set("q", query);
    return `/archive${params.size ? `?${params}` : ""}`;
  };

  return <main className="archive-page">
    <SiteNavigation brandName={settings.brandName} current="archive"><ArchiveNavCenter categories={categories} category={category} query={query} /></SiteNavigation>
    <section className="archive-hero">
      <h1>文章</h1>
      <span>
        {scope === "drafts"
          ? "未发布的草稿内容，仅你自己可见，点击任意一篇即可无缝继续写作。"
          : scope === "mine"
            ? "属于你的个人知识与私有空间文章，与公开文章同处一岛，随时查阅或编辑。"
            : `把时间交还给文章。按分类浏览，或搜索${settings.brandName}的全部内容。`}
      </span>
      <form className="archive-search" action="/archive" method="get">
        {scope !== "public" && <input type="hidden" name="scope" value={scope} />}
        {category !== "all" && <input type="hidden" name="category" value={category} />}
        <Field label="搜索全部文章" hiddenLabel bare>{(control) => <input name="q" defaultValue={query} placeholder="搜索标题、摘要与正文" {...control} />}</Field>
        <Button variant="secondary" size="sm" type="submit">搜索</Button>
      </form>
    </section>
    <section className="archive-shell" id="archive-list">
      <div className="category-tabs archive-tabs" id="archive-filter-source">
        <StableLink className={scope === "public" && category === "all" ? "active" : ""} href={href({ scope: "public", category: "all" })}>
          {isSignedIn ? "公开" : "全部"}
        </StableLink>
        {isSignedIn && isAdmin ? (
          <StableLink className={scope === "drafts" ? "active" : ""} href={href({ scope: "drafts", category: "all" })}>
            草稿
          </StableLink>
        ) : null}
        {isSignedIn ? (
          <Link href="/spaces" prefetch={false}>
            知识空间 ↗
          </Link>
        ) : null}
        {scope === "public" && selectedCategory && (
          <StableLink className="active archive-selected-category" href={href({ category: selectedCategory.slug })}>
            <i style={{ background: selectedCategory.color }} />{selectedCategory.name}
          </StableLink>
        )}
        {scope === "public" ? (
          <details className="archive-category-menu" data-dismiss-outside>
            <summary><span>分类</span><b>{categories.length}</b><i aria-hidden="true"><svg viewBox="0 0 12 12" width="11" height="11" fill="none"><path d="M4.25 2.5L7.75 6l-3.5 3.5" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" /></svg></i></summary>
            <div>
              <header><span>浏览分类</span><b>{categories.length} 个</b></header>
              <nav>{categories.map((item) => <StableLink key={item.id} className={category === item.slug ? "active" : ""} href={href({ category: item.slug })}><i style={{ background: item.color }} /><span>{item.name}</span>{category === item.slug && <b>✓</b>}</StableLink>)}</nav>
              {isAdmin ? <ArchiveCategoryManager initialCategories={categories} /> : null}
            </div>
          </details>
        ) : null}
        {isSignedIn ? (
          <ArchiveWriteButton isPersonalAccount={!isAdmin} />
        ) : null}
      </div>

      {query && (
        <div className="archive-query">
          <span>搜索</span>
          <b>“{query}”</b>
          <StableLink href={scope === "public" ? (category === "all" ? "/archive" : `/archive?category=${category}`) : `/archive?scope=${scope}`}>清除</StableLink>
        </div>
      )}

      {scope === "public" ? (
        <ArchiveExplorer
          key={`${category}:${query}`}
          initialRows={publicResult.rows}
          initialNextCursor={publicResult.nextCursor}
          category={category}
          query={query}
          canEditPublic={isAdmin}
        />
      ) : (
        <ArchivePersonalList
          initialRows={personalRows}
          scope={scope}
          isAdmin={isAdmin}
        />
      )}
    </section>
    <footer><b>{settings.brandName}。</b><span>{copyrightText(settings.brandName, settings.footerText)}</span><Link href="/">返回首页</Link></footer>
  </main>;
}

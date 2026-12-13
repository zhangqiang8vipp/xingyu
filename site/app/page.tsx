import { getCategories, getSiteSettings, listHomePosts } from "@/db/queries";
import { type PageSearchParams } from "./content-utils";
import NavTitleChrome from "@/features/navigation/NavTitleChrome";
import IslandSearch from "@/features/navigation/IslandSearch";
import AdminPreviewBridge from "./AdminPreviewBridge";
import SiteNavigation from "@/features/navigation/SiteNavigation";
import BlogHomeExperience from "@/features/home/BlogHomeExperience";
import InlineSiteEditorSlot from "@/features/navigation/InlineSiteEditorSlot";
import { CONTENT_LIMITS } from "@/domain/site/config";

export const dynamic = "force-dynamic";

export default async function Home({ searchParams }: { searchParams: PageSearchParams }) {
  const search = await searchParams;
  const category = typeof search.category === "string" ? search.category : "all";
  const adminPreview = search.adminPreview === "home";
  const settings = await getSiteSettings();
  const [categories, rows] = await Promise.all([
    getCategories(),
    listHomePosts(category, adminPreview ? CONTENT_LIMITS.homeMaximum : settings.homePostLimit),
  ]);

  return (
    <main>
      <SiteNavigation brandName={settings.brandName} current="home">
        <NavTitleChrome targetId="home-hero-title" lead={settings.heroLead} tail={settings.heroTail} returnLabel="返回首页顶部" />
        <IslandSearch initialText={`${settings.heroLead}${settings.heroTail}`} />
      </SiteNavigation>

      <BlogHomeExperience settings={settings} categories={categories} posts={rows} selectedCategory={category} previewPostLimit={adminPreview ? settings.homePostLimit : undefined}/>
      {adminPreview ? <AdminPreviewBridge kind="home" /> : <InlineSiteEditorSlot kind="home" settings={settings} />}
    </main>
  );
}

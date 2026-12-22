import Landing from "@/features/islands/landing";
import { featuredPublication, preferredLanguage } from "@/features/islands/server";

export const dynamic = "force-dynamic";
export const metadata = {
  title: { absolute: "星屿 Xingyu · AI 原生知识库与多端协作空间" },
  description: "星屿 Xingyu 是多端 AI 协作指挥台与知识空间：把多台电脑上的 Claude、Codex、Gemini、Cursor 与团队成员账号收进同一块屏幕，沉淀项目知识、共享记忆与标准 MCP，并一键发布独立博客。",
};

export default async function HomePage() {
  const [publication, language] = await Promise.all([featuredPublication(), preferredLanguage()]);
  return (
    <>
      <link rel="preload" as="image" href="/images/islands/island.webp" fetchPriority="high" />
      <Landing publication={publication} initialLanguage={language} />
    </>
  );
}

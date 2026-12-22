import type { Language } from "../publication";

export type Space = {
  id: string; name: string; workspace_id: string; description: string; parent_space_id?: string | null;
  depth?: number; child_count?: number; document_count?: number;
  descendant_count?: number; total_document_count?: number;
};
export type Summary = {
  id: string; space_id: string; title: string; slug: string; summary: string; head_version: number; updated_at: string;
  e2ee_enabled?: boolean; e2ee_kid?: string; e2ee_alg?: string;
};
export type Draft = Summary & { head_version_id: string; content_markdown: string; tags: string[] };
export type Revision = { version: number; title: string; created_at: string; content?: string };
export type Site = { id: string; handle: string; title: string; status: string };
export type Post = {
  logical_publication_id: string; source_document_id: string; document_version_id: string; title: string;
  slug: string; published_at: string; snapshot_markdown: string; summary: string;
};
export type Preview = { token: string; label: string; expires_at: string };
export type DemoData = {
  spaces: Space[]; documents: Draft[]; posts: Post[];
  revisions: Record<string, Revision[]>; links: (Preview & { document_id: string })[];
};

const key = "xingyu-studio-writing-v1";

export function revision(doc: Draft): Revision {
  return { version: doc.head_version, created_at: doc.updated_at, title: doc.title, content: doc.content_markdown };
}

export function freezePost(doc: Draft, slug: string, time: string): Post {
  return {
    logical_publication_id: "published-" + doc.id, source_document_id: doc.id, document_version_id: doc.head_version_id,
    title: doc.title, summary: doc.summary, slug, published_at: time, snapshot_markdown: doc.content_markdown,
  };
}

function initialLibrary(lang: Language): DemoData {
  const t = (zh: string, en: string) => lang === "zh" ? zh : en;
  const spaces = [
    { id: "journal", workspace_id: "demo", name: t("海边手记", "Coastal diary"), description: t("风、潮汐与日常生活", "Wind, tides and everyday life") },
    { id: "studio", workspace_id: "demo", name: t("设计笔记", "Design notes"), description: t("关于阅读和设计的观察", "Observations on reading and design") },
    { id: "ideas", workspace_id: "demo", name: t("灵感收集", "Inspiration"), description: t("还没长成文章的句子", "Fragments for later") },
  ];
  const documents = [
    {
      id: "sea", space_id: "journal", slug: "morning-tide", head_version: 1, head_version_id: "sea-1", updated_at: "2026-12-15T10:30:00+08:00",
      title: t("退潮以后，去捡一片海", "A piece of the sea at low tide"),
      summary: t("清晨六点，沿着新露出的海岸线散步。", "At six in the morning, the tide made room for a walk."),
      tags: [t("散步", "Walking"), t("海边", "Coast")],
      content_markdown: t(
        "六点钟，海水把昨晚借走的小路还了回来。\n\n我沿着防波堤往北走。早餐店刚开门，老板把第一笼包子端到窗边，白汽跟雾混在了一起。\n\n## 今天的发现\n\n石头缝里有一枚蓝玻璃，边缘已经磨圆，举起来，远处那座白灯塔就变成了蓝色。\n\n> 口袋里有一小片海，走起路来，偶尔碰响钥匙。",
        "At six the sea returned the path it had borrowed last night.\n\nI walked north along the breakwater. At the breakfast shop the first basket of buns came to the window, and the steam joined the fog.\n\n## A small discovery\n\nI found a little piece of blue glass, its edges worn smooth. I held it up and the white lighthouse turned blue.\n\n> A piece of the sea in my pocket, nudging my keys as I walk.",
      ),
    },
    {
      id: "light", space_id: "journal", slug: "the-last-boat", head_version: 1, head_version_id: "light-1", updated_at: "2026-12-11T18:15:00+08:00",
      title: t("等最后一班渡船", "Waiting for the last ferry"),
      summary: t("傍晚的码头，卖橘子的阿姨比时刻表更准。", "An orange seller who keeps better time than the timetable."),
      tags: [t("日记", "Diary")],
      content_markdown: t(
        "这座码头的钟慢了七分钟。常坐船的人都不看它，看卖橘子的阿姨。\n\n她一开始收摊，大家就起身，提好行李。最后一颗橘子回到箱子里，船刚好靠岸。",
        "The harbour clock runs seven minutes slow. Regulars watch the woman selling oranges instead.\n\nAs she packs up, everyone stands and gathers their luggage. The last orange goes in its box just as the ferry docks.",
      ),
    },
    {
      id: "margin", space_id: "studio", slug: "margin", head_version: 1, head_version_id: "margin-1", updated_at: "2026-12-09T14:00:00+08:00",
      title: t("页边的空白留给谁", "Who owns the margin?"),
      summary: t("从一本二手书里的铅笔字说起。", "It started with a pencil note in a secondhand book."),
      tags: [t("排版", "Typography")],
      content_markdown: t(
        "在旧书摊买到一本诗集。书页的外侧，前一位读者画了一条弯弯曲曲的小路。\n\n翻过三页，小路通到一句诗下面。那儿停着一辆自行车。",
        "I bought a book of poems at a market. The previous reader had drawn a winding road along the edge of a page.\n\nThree pages later, it ended beneath a line of verse. Someone had parked a bicycle there.",
      ),
    },
  ];
  return {
    spaces, documents, links: [], posts: [freezePost(documents[1], "the-last-boat", documents[1].updated_at)],
    revisions: Object.fromEntries(documents.map(doc => [doc.id, [revision(doc)]])),
  };
}

/** 示例内容只在访客本机修改，读取不会写入或覆盖任何已有记录。 */
export function readDemo(lang: Language): DemoData {
  const raw = typeof window === "undefined" ? null : localStorage.getItem(key);
  return raw ? JSON.parse(raw) as DemoData : initialLibrary(lang);
}

export function storeDemo(state: DemoData) {
  localStorage.setItem(key, JSON.stringify(state));
}

/** 将示例模板放入指定空间，返回可直接用于编辑器地址的文档 ID。 */
export function createDemoDocument(lang: Language, input: {
  spaceId: string; title: string; content: string; tags?: string[]; summary?: string;
  e2ee_enabled?: boolean; e2ee_kid?: string; e2ee_alg?: string;
}): string {
  const state = readDemo(lang);
  if (!state.spaces.some(s => s.id === input.spaceId)) throw new Error(lang === "zh" ? "空间不存在" : "Space not found");
  const id = crypto.randomUUID();
  const doc: Draft = {
    id, title: input.title, space_id: input.spaceId, slug: "draft-" + id.slice(0, 8),
    content_markdown: input.content, tags: input.tags ?? [], summary: input.summary ?? "",
    e2ee_enabled: input.e2ee_enabled ?? false,
    e2ee_kid: input.e2ee_kid ?? "",
    e2ee_alg: input.e2ee_alg ?? "",
    updated_at: new Date().toISOString(), head_version: 1, head_version_id: crypto.randomUUID(),
  };
  state.documents.unshift(doc);
  state.revisions[id] = [revision(doc)];
  storeDemo(state);
  return id;
}

/** 仅在签发链接的浏览器中读取未过期的本地审阅内容。 */
export function readDemoPreview(lang: Language, token: string) {
  const state = readDemo(lang);
  const link = state.links.find(l => l.token === token && Date.parse(l.expires_at) > Date.now());
  const doc = link && state.documents.find(d => d.id === link.document_id);
  return doc && link ? {
    title: doc.title, summary: doc.summary, content_markdown: doc.content_markdown, head_version: doc.head_version,
    label: link.label, expires_at: link.expires_at, document_id: doc.id,
  } : null;
}

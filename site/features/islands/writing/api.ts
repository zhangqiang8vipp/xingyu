import { request } from "../studio-kit";
import type { Language } from "../publication";
import {
  createDemoDocument, freezePost, readDemo, revision, storeDemo,
  type Draft, type Post, type Preview, type Revision, type Site, type Space, type Summary,
} from "./demo";

const send = (data: object, method = "POST") => ({ method, body: JSON.stringify(data) });
const docPath = (id: string) => "/api/v1/documents/" + encodeURIComponent(id);

type Update = { status: string; head_version: number; head_version_id?: string; merged?: boolean };
export type Change = {
  title: string; content_markdown: string; tags: string[]; summary: string; space_id: string;
  e2ee_enabled?: boolean; e2ee_kid?: string; e2ee_alg?: string;
};

/** 工作台与示例模式共用的读写入口。示例模式不发网络请求。 */
export function writingApi(demo: boolean, lang: Language) {
  const local = () => readDemo(lang);
  const t = (zh: string, en: string) => lang === "zh" ? zh : en;
  const stale = () => new Error(t("版本已变化，请备份当前文字并刷新。", "The version has changed. Back up your edits and reload."));
  const missing = () => new Error(t("未找到这篇文档。", "Document not found."));
  async function get(id: string) {
    const doc = demo ? local().documents.find(d => d.id === id) : await request<Draft>(docPath(id));
    if (!doc || doc.id !== id) throw missing();
    return { ...doc, tags: doc.tags ?? [], content_markdown: doc.content_markdown ?? "" };
  }
  function commit(doc: Draft, change: Change) {
    const state = local();
    const current = state.documents.find(d => d.id === doc.id);
    if (current?.head_version_id !== doc.head_version_id) throw stale();
    const updated: Draft = {
      ...doc,
      title: change.title,
      content_markdown: change.content_markdown,
      summary: change.summary,
      tags: change.tags,
      e2ee_enabled: change.e2ee_enabled ?? doc.e2ee_enabled,
      e2ee_kid: change.e2ee_kid ?? doc.e2ee_kid,
      e2ee_alg: change.e2ee_alg ?? doc.e2ee_alg,
      head_version: doc.head_version + 1,
      updated_at: new Date().toISOString(),
      head_version_id: crypto.randomUUID(),
    };
    state.documents = [updated, ...state.documents.filter(d => d.id !== doc.id)];
    state.revisions[doc.id].unshift(revision(updated));
    storeDemo(state);
    return updated;
  }
  async function finish(id: string, result: Update) {
    if (result.status === "proposal_created") {
      throw new Error(t("此空间要求审核。修改已提交为提案，当前正文未变。", "Changes submitted for review. The current revision is unchanged."));
    }
    if (result.status !== "updated") throw stale();
    const updated = await get(id);
    if (updated.head_version !== result.head_version) throw stale();
    return updated;
  }
  return {
    demo, lang, t, get,
    async spaces(): Promise<Space[]> {
      if (!demo) return (await request<{ spaces: Space[] }>("/api/v1/spaces")).spaces ?? [];
      const { spaces, documents } = local();
      const counts = new Map<string, number>();
      for (const doc of documents) counts.set(doc.space_id, (counts.get(doc.space_id) ?? 0) + 1);
      return spaces.map(s => ({ ...s, document_count: counts.get(s.id) ?? 0 }));
    },
    async space(name: string, description: string, workspace: string, edit?: Space, parentSpaceId?: string | null) {
      const parentVal = parentSpaceId ? parentSpaceId : null;
      if (!demo) {
        if (edit) {
          const payload: Record<string, unknown> = { name, description };
          if (parentSpaceId !== undefined) payload.parent_space_id = parentVal;
          await request("/api/v1/spaces/" + encodeURIComponent(edit.id), send(payload, "PATCH"));
          return { ...edit, name, description, parent_space_id: parentSpaceId !== undefined ? parentVal : edit.parent_space_id };
        }
        const payload: Record<string, unknown> = { name, description, workspace_id: workspace };
        if (parentVal) payload.parent_space_id = parentVal;
        return request<Space>("/api/v1/spaces", send(payload));
      }
      const state = local();
      const item: Space = {
        id: edit?.id ?? crypto.randomUUID(),
        workspace_id: workspace,
        name,
        description,
        parent_space_id: parentSpaceId !== undefined ? parentVal : edit?.parent_space_id ?? null,
      };
      if (edit) state.spaces = state.spaces.map(s => s.id === edit.id ? item : s);
      else state.spaces.push(item);
      storeDemo(state);
      return item;
    },
    async documents(space: string): Promise<Summary[]> {
      if (demo) return local().documents.filter(d => d.space_id === space);
      return (await request<{ documents: Summary[] }>("/api/v1/spaces/" + encodeURIComponent(space) + "/documents")).documents ?? [];
    },
    async save(change: Change, doc?: Draft) {
      if (!doc) {
        if (demo) {
          return get(createDemoDocument(lang, {
            spaceId: change.space_id, title: change.title, content: change.content_markdown,
            tags: change.tags, summary: change.summary,
            e2ee_enabled: change.e2ee_enabled, e2ee_kid: change.e2ee_kid, e2ee_alg: change.e2ee_alg,
          }));
        }
        const created = await request<Draft>("/api/v1/documents", send(change));
        return { ...created, content_markdown: created.content_markdown ?? "", tags: created.tags ?? [] };
      }
      if (demo) return commit(doc, change);
      const body: Record<string, unknown> = {
        title: change.title,
        content_markdown: change.content_markdown,
        base_version: doc.head_version,
        ...(change.summary !== doc.summary ? { summary: change.summary } : {}),
        ...(JSON.stringify(change.tags) !== JSON.stringify(doc.tags ?? []) ? { tags: change.tags } : {}),
      };
      if (change.e2ee_enabled !== undefined) {
        body.e2ee_enabled = change.e2ee_enabled;
        body.e2ee_kid = change.e2ee_kid ?? "";
        body.e2ee_alg = change.e2ee_alg ?? "";
      }
      const result = await request<Update>(docPath(doc.id), send(body, "PATCH"));
      return finish(doc.id, result);
    },
    async purgePlaintext(id: string): Promise<number> {
      if (demo) {
        const state = local();
        state.revisions[id] = (state.revisions[id] ?? []).slice(0, 1);
        storeDemo(state);
        return state.revisions[id].length;
      }
      const res = await request<{ deleted_versions: number }>(docPath(id) + "/purge-plaintext", send({}));
      return res.deleted_versions ?? 0;
    },
    async trash(id: string) {
      if (!demo) return request(docPath(id), { method: "DELETE" });
      const state = local();
      state.documents = state.documents.filter(d => d.id !== id);
      state.links = state.links.filter(link => link.document_id !== id);
      storeDemo(state);
    },
    async revisions(id: string): Promise<Revision[]> {
      if (demo) return local().revisions[id] ?? [];
      return (await request<{ versions: Revision[] }>(docPath(id) + "/versions")).versions ?? [];
    },
    async rollback(doc: Draft, version: Revision) {
      if (demo) {
        if (version.content === undefined) throw missing();
        return commit(doc, {
          title: doc.title,
          content_markdown: version.content,
          summary: doc.summary,
          tags: doc.tags,
          space_id: doc.space_id,
        });
      }
      if ((await get(doc.id)).head_version_id !== doc.head_version_id) throw stale();
      const result = await request<Update>(docPath(doc.id) + "/rollback", send({ target_version: version.version }));
      return finish(doc.id, result);
    },
    async previewLinks(id: string): Promise<Preview[]> {
      if (demo) return local().links.filter(l => l.document_id === id && Date.parse(l.expires_at) > Date.now());
      return (await request<{ links: Preview[] }>(docPath(id) + "/preview-links")).links ?? [];
    },
    async preview(id: string, hours: number) {
      const label = t("限时审阅", "Draft review");
      if (!demo) return request<Preview>(docPath(id) + "/preview-links", send({ ttl_hours: hours, label }));
      const state = local();
      const link = { document_id: id, token: crypto.randomUUID(), label, expires_at: new Date(Date.now() + hours * 3600000).toISOString() };
      state.links.unshift(link);
      storeDemo(state);
      return link;
    },
    async sites(): Promise<Site[]> {
      if (demo) return [{ id: "linyu", title: t("海边手记", "Coastal diary"), handle: "linyu", status: "active" }];
      return ((await request<{ sites: Site[] }>("/api/v1/sites")).sites ?? []).filter(s => s.status === "active");
    },
    async posts(site: Site) {
      if (demo) return local().posts;
      const data = await request<{ posts: Post[] }>("/api/v1/sites/" + encodeURIComponent(site.id) + "/publications");
      return data.posts ?? [];
    },
    async publish(doc: Draft, site: Site, slug: string) {
      if (!doc.head_version_id || (await get(doc.id)).head_version_id !== doc.head_version_id) throw stale();
      if (!demo) return request<Post>("/api/v1/publications/publish", send({
        document_id: doc.id, document_version_id: doc.head_version_id, site_id: site.id, visibility: "public", slug,
      }));
      const state = local();
      if (state.posts.some(p => p.slug === slug && p.source_document_id !== doc.id)) {
        throw new Error(t("这个地址已被使用。", "That address is already taken."));
      }
      const post = freezePost(doc, slug, new Date().toISOString());
      state.posts = [post, ...state.posts.filter(p => p.source_document_id !== doc.id)];
      storeDemo(state);
      return post;
    },
    async retract(id: string) {
      if (!demo) return request("/api/v1/publications/" + encodeURIComponent(id) + "/retract", send({}));
      const state = local();
      state.posts = state.posts.filter(p => p.logical_publication_id !== id);
      storeDemo(state);
    },
  };
}
export type Writer = ReturnType<typeof writingApi>;

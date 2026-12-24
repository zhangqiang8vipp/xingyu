import { BookOpen, Plus, ArrowUpRight } from "lucide-react";
import { useState } from "react";
import { Body } from "./Markdown";
import { enc, errorText, useData, type Host } from "./client";

export type EditDraft = { title: string; content: string; version: number };
type Doc = {
  head_version: number;
  id: string;
  title: string;
  head_version_id: string;
  content_markdown: string;
  encrypted?: boolean;
  e2ee_enabled?: boolean;
};
type Site = { id: string; title: string; handle: string; status: string };
type Post = {
  logical_publication_id: string;
  source_document_id: string;
  title: string;
  slug: string;
  snapshot_markdown: string;
};
type Hit = { document_id: string; title: string; snippet: string };

export function PublishingDesk({
  host,
  en,
  drafts,
  updateDraft,
}: {
  host: Host;
  en: boolean;
  drafts: Record<string, EditDraft>;
  updateDraft: (id: string, value?: EditDraft) => void;
}) {
  const t = (cn: string, eng: string) => (en ? eng : cn);
  const [history, showHistory] = useState(false),
    [preview, showPreview] = useState(false);
  const [confirm, C] = useState("");
  const [space, S] = useState(""),
    [siteID, A] = useState(""),
    [doc, D] = useState(""),
    [slug, L] = useState("");
  const [query, Q] = useState(""),
    [hits, H] = useState<Hit[]>(),
    [post, P] = useState<Post>();
  const [tick, T] = useState(0),
    [busy, B] = useState(false),
    [failure, F] = useState(""),
    [message, M] = useState("");
  const sites = useData<{ sites: Site[] }>(host, "/sites");
  const active = sites.data?.sites?.filter((s) => s.status === "active") ?? [];
  const site = active.find((s) => s.id === siteID) ?? active[0];
  const spaces = useData<{ spaces: { id: string; name: string }[] }>(
    host,
    "/spaces",
  );
  const docs = useData<{ documents: Doc[] }>(
    host,
    space ? "/spaces/" + enc(space) + "/documents" : "",
    tick,
  );
  const posts = useData<{ posts: Post[] }>(
    host,
    site ? "/sites/" + enc(site.id) + "/publications" : "",
    tick,
  );
  const creating = doc.startsWith("new:");
  const read = useData<Doc>(
    host,
    doc && !creating ? "/documents/" + enc(doc) : "",
    tick,
  );
  const article = read.data;
  const draft = drafts[doc];
  const versions = useData<{
    versions: { version: number; title: string; created_at: string }[];
  }>(host, history && doc ? "/documents/" + enc(doc) + "/versions" : "", tick);
  const editable =
    article?.head_version_id && !article.encrypted && !article.e2ee_enabled;
  async function save(version?: number) {
    if (creating && draft) {
      const created = await host.request<Doc>("/documents", {
        space_id: doc.slice(4),
        title: draft.title.trim(),
        content_markdown: draft.content,
        summary: "",
        tags: [],
      });
      updateDraft(doc);
      reset();
      D(created.id);
      T((n) => n + 1);
      M(t("已创建文档", "Document created"));
      return;
    }
    if (!article || !editable) return;
    const path = "/documents/" + enc(doc);
    if (
      version &&
      (await host.request<Doc>(path)).head_version_id !==
        article.head_version_id
    ) {
      T((n) => n + 1);
      throw Error(
        t("当前版本已变化，请重新检查。", "Document changed. Review again."),
      );
    }
    const result = await host.request<{ status: string; head_version: number }>(
      path + (version ? "/rollback" : ""),
      version
        ? { target_version: version }
        : {
            base_version: draft.version,
            title: draft.title,
            content_markdown: draft.content,
          },
      version ? undefined : "PATCH",
    );
    if (result.status === "proposal_created") {
      M(
        t(
          "已提交审核，当前版本未变。",
          "Submitted for review. Current revision is unchanged.",
        ),
      );
      return;
    }
    if (result.status !== "updated")
      throw Error(
        t("版本冲突，已保留草稿。", "Version conflict. Draft retained."),
      );
    updateDraft(doc);
    showPreview(false);
    T((n) => n + 1);
    M(t("已保存版本 ", "Saved revision ") + result.head_version);
  }
  const error =
    failure ||
    versions.error ||
    spaces.error ||
    sites.error ||
    posts.error ||
    docs.error ||
    read.error;
  function reset() {
    showHistory(false);
    showPreview(false);
    C("");
    F("");
    M("");
    D("");
    P(undefined);
    L("");
  }
  async function run(fn: () => Promise<void>) {
    if (busy) return;
    B(true);
    F("");
    M("");
    try {
      await fn();
    } catch (e) {
      F(errorText(e));
    } finally {
      B(false);
    }
  }
  function search() {
    reset();
    H(undefined);
    if (!query.trim()) return;
    void run(async () => {
      const r = await host.request<{ hits: Hit[]; strategy_used: string }>(
        "/search",
        { query: query.trim(), space_ids: space ? [space] : [], top_k: 20 },
      );
      H([...new Map((r.hits ?? []).map((h) => [h.document_id, h])).values()]);
      M(r.strategy_used || "");
    });
  }
  async function publish() {
    if (
      !site ||
      !article?.head_version_id ||
      article.encrypted ||
      article.e2ee_enabled ||
      !slug.trim()
    )
      return;
    const latest = await host.request<Doc>("/documents/" + enc(doc));
    if (latest.head_version_id !== article.head_version_id) {
      T((n) => n + 1);
      throw Error(
        t("文档已更新，请重新预览。", "Document changed. Review again."),
      );
    }
    await host.request("/publications/publish", {
      document_id: doc,
      document_version_id: article.head_version_id,
      site_id: site.id,
      visibility: "public",
      slug: slug.trim(),
    });
    reset();
    T((n) => n + 1);
    M(t("已发布", "Published"));
  }
  async function retract() {
    if (!post) return;
    await host.request(
      "/publications/" + enc(post.logical_publication_id) + "/retract",
      {},
    );
    reset();
    T((n) => n + 1);
    M(t("已撤下", "Retracted"));
  }
  const rows =
    hits ??
    (docs.data?.documents ?? []).map((d) => ({
      document_id: d.id,
      title: d.title,
      snippet: "",
    }));
  return (
    <div className="xy9-desk">
      <fieldset disabled={busy || !!confirm}>
        <select
          aria-label="Space"
          value={space}
          onChange={(e) => {
            S(e.target.value);
            reset();
            H(undefined);
            Q("");
          }}
        >
          <option value="">{t("全部空间", "All spaces")}</option>
          {spaces.data?.spaces?.map((s) => (
            <option key={s.id} value={s.id}>
              {s.name}
            </option>
          ))}
        </select>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            search();
          }}
        >
          <input
            type="search"
            value={query}
            onChange={(e) => {
              Q(e.target.value);
              H(undefined);
            }}
            placeholder={t("检索文档", "Find documents")}
          />
          <button>{t("检索", "Search")}</button>
        </form>
        {space && (
          <button
            className="xy9-new"
            data-create
            onClick={() => {
              reset();
              const key = "new:" + space;
              if (!drafts[key])
                updateDraft(key, { version: 0, title: "", content: "" });
              D(key);
            }}
          >
            <Plus size={15} />
            {drafts["new:" + space]
              ? t("继续写草稿", "Resume draft")
              : t("新建文档", "New document")}
          </button>
        )}
        {hits && !rows.length && <p>{t("无匹配文档", "No matches")}</p>}
        {rows.map((h) => (
          <button
            key={h.document_id}
            aria-pressed={h.document_id === doc}
            data-doc={h.document_id}
            onClick={() => {
              reset();
              D(h.document_id);
              L(
                posts.data?.posts?.find(
                  (p) => p.source_document_id === h.document_id,
                )?.slug ?? "",
              );
            }}
          >
            {h.title}
            <small>{h.snippet}</small>
          </button>
        ))}
        {Object.keys(drafts).length > 0 && (
          <h4>{t("本页草稿", "Page drafts")}</h4>
        )}
        {Object.entries(drafts).map(([id, v]) => (
          <button
            key={id}
            onClick={() => {
              reset();
              if (id.startsWith("new:")) S(id.slice(4));
              D(id);
            }}
          >
            {v.title || t("未命名", "Untitled")} · v{v.version}
          </button>
        ))}
        <h4>{t("已发布", "Published")}</h4>
        {posts.data && !posts.data.posts?.length && (
          <small>{t("还没有发布文章", "No published posts yet")}</small>
        )}
        {posts.data?.posts?.map((p) => (
          <button
            key={p.logical_publication_id}
            aria-pressed={post === p}
            data-post={p.slug}
            onClick={() => {
              reset();
              P(p);
            }}
          >
            {p.title}
            <small>/{p.slug}</small>
          </button>
        ))}
      </fieldset>
      <article>
        <fieldset disabled={busy || !!confirm}>
          <select
            aria-label="Site"
            value={site?.id ?? ""}
            onChange={(e) => {
              reset();
              A(e.target.value);
            }}
          >
            {!site && <option>{t("暂无可发布站点", "No active site")}</option>}
            {active.map((s) => (
              <option key={s.id} value={s.id}>
                {s.title} · @{s.handle}
              </option>
            ))}
          </select>
          {site && editable && !draft && (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                C("publish");
              }}
            >
              <input
                required
                aria-label="Slug"
                placeholder="article-slug"
                value={slug}
                onChange={(e) => L(e.target.value)}
              />
              <button disabled={!slug.trim()}>
                {t("公开发布", "Publish")}
              </button>
            </form>
          )}
          {editable && !draft && (
            <>
              <button
                data-edit
                onClick={() => {
                  showHistory(false);
                  updateDraft(doc, {
                    version: article!.head_version,
                    title: article!.title,
                    content: article!.content_markdown ?? "",
                  });
                }}
              >
                {t("编辑", "Edit")}
              </button>
              <button data-history onClick={() => showHistory(!history)}>
                {t("版本", "Versions")} · {article!.head_version}
              </button>
            </>
          )}
          {draft && (editable || creating) && (
            <>
              <button onClick={() => showPreview(!preview)}>
                {preview ? t("编辑", "Edit") : t("预览", "Preview")}
              </button>
              <button onClick={() => C("discard")}>
                {t("放弃草稿", "Discard")}
              </button>
              <button
                data-save
                disabled={!draft.title.trim()}
                onClick={() => void run(() => save())}
              >
                {creating
                  ? t("创建文档", "Create document")
                  : t("保存新版本", "Save revision")}
              </button>
            </>
          )}
          {post && (
            <button onClick={() => C("retract")}>
              {t("撤下文章", "Retract")}
            </button>
          )}
        </fieldset>
        {history && !draft && (
          <fieldset disabled={busy || !!confirm} className="xy9-versions">
            {versions.data?.versions?.map((v) => (
              <button
                key={v.version}
                disabled={v.version === article?.head_version}
                onClick={() => C(String(v.version))}
              >
                v{v.version} · {v.title} ·{" "}
                {new Date(v.created_at).toLocaleString()}{" "}
                {v.version !== article?.head_version && t("恢复", "Restore")}
              </button>
            ))}
          </fieldset>
        )}
        {confirm && (
          <div
            role="alertdialog"
            aria-live="polite"
            aria-label={t("确认操作", "Confirm action")}
          >
            <p>
              {confirm === "discard"
                ? t("确定放弃本页草稿？", "Discard this draft?")
                : Number(confirm)
                  ? t("确定恢复到版本 ", "Restore revision ") + confirm + "?"
                  : confirm === "publish"
                    ? t(
                        "确认公开发布或更新文章？",
                        "Publish or update publicly?",
                      )
                    : t("确认撤下文章？", "Retract this article?")}
            </p>
            <strong>
              {post?.title ?? article?.title}
              {(confirm === "publish" || confirm === "retract") &&
                " → @" + site?.handle + "/" + (post?.slug ?? slug.trim())}
            </strong>
            <footer>
              <button onClick={() => C("")}>{t("取消", "Cancel")}</button>
              <button
                data-confirm={confirm}
                onClick={() => {
                  C("");
                  if (confirm === "discard") {
                    updateDraft(doc);
                    if (creating) reset();
                    showPreview(false);
                    return;
                  }
                  void run(
                    Number(confirm)
                      ? () => save(Number(confirm))
                      : confirm === "publish"
                        ? publish
                        : retract,
                  );
                }}
              >
                {t("确认", "Confirm")}
              </button>
            </footer>
          </div>
        )}
        {error && <p role="alert">{error}</p>}
        <p role="status">{busy ? t("处理中…", "Working…") : message}</p>
        {draft && (editable || creating) ? (
          preview ? (
            <>
              <h2>{draft.title}</h2>
              <Body text={draft.content} />
            </>
          ) : (
            <fieldset className="xy9-editor" disabled={busy || !!confirm}>
              <input
                value={draft.title}
                aria-label="Document title"
                onChange={(e) =>
                  updateDraft(doc, { ...draft, title: e.target.value })
                }
              />
              <textarea
                value={draft.content}
                aria-label="Markdown"
                onChange={(e) =>
                  updateDraft(doc, { ...draft, content: e.target.value })
                }
              />
              <small>
                {t(
                  "本页暂存，刷新或退出前请保存。",
                  "Save before refreshing or leaving this page.",
                )}
              </small>
            </fieldset>
          )
        ) : post || article ? (
          <>
            <h2>{post?.title ?? article?.title}</h2>
            <Body
              text={post?.snapshot_markdown ?? article?.content_markdown ?? ""}
            />
          </>
        ) : (
          <section className="xy9-welcome">
            <h2>{t("知识空间", "Knowledge spaces")}</h2>
            <p>
              {t(
                "选择空间浏览文档，或输入关键词跨空间检索。",
                "Browse a space or search across spaces.",
              )}
            </p>
            <div>
              {spaces.data?.spaces?.map((item) => (
                <button
                  key={item.id}
                  disabled={busy}
                  aria-pressed={space === item.id}
                  onClick={() => {
                    reset();
                    S(item.id);
                    Q("");
                    H(undefined);
                  }}
                >
                  <BookOpen size={18} />
                  {item.name}
                  <ArrowUpRight size={16} />
                </button>
              ))}
            </div>
          </section>
        )}
      </article>
    </div>
  );
}

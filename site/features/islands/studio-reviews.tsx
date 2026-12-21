import { useCallback, useMemo, useState } from "react";
import { request, type StudioProps } from "./studio-kit";
import { ClampedProse, WarmTooltip } from "./overflow-kit";
import { SelectMenu } from "./ui-kit";
import { demoMessages, storeMessages, type CommentRecord } from "./discussion";
import { writingApi, type Writer } from "./writing/api";
import { Pending, useRead, useTask } from "./writing/common";
import type { Site } from "./writing/demo";
import ReviewDesk from "./writing/review-desk";

function Thread({ api, publication, slug }: { api:Writer; publication:string; slug:string }) {
  const { t, demo } = api;
  const items = useRead(useCallback(async () => demo ? demoMessages(slug) :
    (await request<{ comments: CommentRecord[] | null }>("/api/v1/publications/"+encodeURIComponent(publication)+"/comments")).comments ?? [],
    [demo,publication,slug]));
  const task = useTask(t);
  const [note,setNote] = useState("");
  const labels = { approved:t("通过","Approve"),rejected:t("拒绝","Reject"),spam:t("标为垃圾","Mark spam") };
  function decide(comment:string, decision:keyof typeof labels) {
    if (!confirm(t("确认操作","Confirm") + " · " + labels[decision] + "？")) return;
    void task.run(async () => {
      if (demo) storeMessages(slug, demoMessages(slug).map(item=>item.id === comment ? {...item,status:decision} : item));
      else await request("/api/v1/comments/" + encodeURIComponent(comment) + "/moderate", {
        method:"PATCH",body:JSON.stringify({ decision }),
      });
      setNote(t("留言已处理。","Comment moderated."));
      items.retry();
    });
  }
  function actions(comment:string, state?:string) {
    return <div className="st-row">{(Object.keys(labels) as (keyof typeof labels)[]).map(key=>key !== state &&
      <button key={key} disabled={task.busy || !comment.trim()} className="st-btn" onClick={()=>decide(comment.trim(),key)}>{labels[key]}</button>)}</div>;
  }
  return <>
    {task.error && <p role="alert">{task.error}</p>}
    {note && <p role="status">{note}</p>}
    {!items.data && <Pending state={items} t={t}/>}
    {items.data?.length === 0 && <p className="st-muted">{t("这篇文章还没有可显示的留言。","No comments to display on this post.")}</p>}
    {items.data?.map(item => {
      const author = item.guest_name || t("匿名读者", "Anonymous");
      const statusTone = item.status === "approved" ? "ok" : item.status === "pending" ? "warn" : "muted";
      const statusText = item.status === "approved" ? t("已公开", "Published")
        : item.status === "pending" ? t("待审核", "Pending") : t("已隐藏", "Hidden");
      return <article key={item.id} className="st-comment-card">
        <div className="st-comment-avatar" aria-hidden="true">{author.slice(0, 1).toUpperCase()}</div>
        <div className="st-comment-body" style={{ minWidth: 0 }}>
          <div className="st-comment-head">
            <WarmTooltip label={author} onlyWhenTruncated>
              <strong className="ok-line-1" style={{ maxWidth: 240 }}>{author}</strong>
            </WarmTooltip>
            <span className="st-comment-pill" data-tone={statusTone}>{statusText}</span>
          </div>
          <ClampedProse text={item.body_text} lines={3} charThreshold={180} lang={api.lang} />
          {actions(item.id, item.status)}
        </div>
      </article>;
    })}
  </>;
}

function SiteThreads({
  api,
  site,
  sites,
  onSelectSite,
}: {
  api: Writer;
  site: Site;
  sites: Site[];
  onSelectSite: (handle: string) => void;
}) {
  const posts = useRead(useCallback(() => api.posts(site),[api,site]));
  const [slug,setSlug]=useState("");
  if (!posts.data) return <Pending state={posts} t={api.t}/>;
  const post = posts.data.find(p=>p.slug === slug) ?? posts.data[0];
  if (!post) return <p>{api.t("暂无公开文章。","No posts yet.")}</p>;
  return <>
    <div className="st-review-pickers">
      <label>{api.t("站点","Blog")}
        <SelectMenu
          ariaLabel={api.t("站点","Blog")}
          value={site.handle}
          options={sites.map(s => ({ value: s.handle, label: s.title, badge: "@" + s.handle, icon: "globe" as const }))}
          onChange={onSelectSite}
        />
      </label>
      <label>{api.t("文章","Post")}
        <SelectMenu
          ariaLabel={api.t("文章","Post")}
          value={post.slug}
          options={posts.data.map(p => ({ value: p.slug, label: p.title, description: "/" + p.slug, icon: "page" as const }))}
          onChange={setSlug}
        />
      </label>
      <a className="st-btn" style={{ minHeight: 40 }} href={api.demo ? "/studio/blog?demo=1#read/" + encodeURIComponent(post.slug) : "/blog/" + encodeURIComponent(site.handle) + "/" + encodeURIComponent(post.slug)}
        rel="noreferrer" target="_blank">{api.t("阅读文章","Read post")} ↗</a>
    </div>
    <Thread key={post.logical_publication_id} slug={post.slug} publication={post.logical_publication_id} api={api}/>
  </>;
}

function Comments(props:StudioProps) {
  const {demo,locale:{lang,t}}=props;
  const api=useMemo(()=>writingApi(demo,lang),[demo,lang]);
  const sites=useRead(api.sites);
  const [handle,setHandle]=useState("");
  const site=sites.data?.find(s=>s.handle===handle) ?? sites.data?.[0];
  return <div className="st-stack">
    <section className="st-panel st-stack">
      <h2 className="st-title">{t("按文章管理留言","Comments by post")}</h2>
      {!sites.data && <Pending state={sites} t={t}/>}
      {site ? <SiteThreads key={site.id} api={api} site={site} sites={sites.data ?? [site]} onSelectSite={setHandle}/>
        : sites.data && <p className="st-muted">{t("暂无可用站点。","No sites available.")}</p>}
    </section>
  </div>;
}

export default function Reviews(props:StudioProps) {
  const [comments,showComments] = useState(true);
  const { t } = props.locale;
  return <div className="st-stack">
    <div className="st-segmented" role="group" aria-label={t("审阅视图", "Review sections")}>
      <button type="button" aria-pressed={comments} onClick={() => showComments(true)}>{t("读者留言","Reader comments")}</button>
      <button type="button" aria-pressed={!comments} onClick={() => showComments(false)}>{t("文档审阅","Document review")}</button>
    </div>
    {comments ? <Comments {...props}/> : <ReviewDesk {...props}/>}
  </div>;
}

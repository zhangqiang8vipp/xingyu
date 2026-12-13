"use client";

import Link from "next/link";
import type { CSSProperties } from "react";
import { avatarSource, estimateReadingMinutesFromLength, formatLongDate } from "@/app/content-utils";
import ModalPostLink from "../reader/ModalPostLink";
import StableLink from "@/app/StableLink";
import { copyrightText } from "@/domain/site/config";
import Button, { buttonAttrs } from "../ui/Button";
import Card, { cardClassName } from "../ui/Card";
import Field from "../ui/Field";
import Segmented from "../ui/Segmented";

export type BlogCategory={id:number;name:string;slug:string;color:string};
export type BlogHomePost={
  id:number;
  publicId:string;
  title:string;
  slug:string;
  excerpt:string;
  contentLength?:number;
  status?:"draft"|"published";
  viewCount:number;
  publishedAt:string|null;
  updatedAt?:string;
  categoryName:string|null;
  categorySlug?:string|null;
  categoryColor:string|null;
  spaceId?:number|null;
  spacePath?:string|null;
  visibility?:"personal"|"public";
  canEdit?:boolean;
};
export type BlogHomeSettings={
  brandName:string;
  brandLatin:string;
  tagline:string;
  heroLead:string;
  heroTail:string;
  description:string;
  homeSectionTitle:string;
  homeAboutTitle:string;
  homeAboutCopy:string;
  avatarUrl:string;
  authorName:string;
  footerText:string;
};

export default function BlogHomeExperience({
  settings,
  categories,
  posts,
  selectedCategory="all",
  mode="public",
  visibility="all",
  onCategoryChange,
  onVisibilityChange,
  onEdit,
  onWrite,
  onOpenArticles,
  onOpenSpaces,
  personalAccount=false,
  previewPostLimit,
}:{
  settings:BlogHomeSettings;
  categories:BlogCategory[];
  posts:BlogHomePost[];
  selectedCategory?:string;
  mode?:"public"|"admin";
  visibility?:"all"|"public"|"private";
  onCategoryChange?:(category:string)=>void;
  onVisibilityChange?:(visibility:"all"|"public"|"private")=>void;
  onEdit?:(postId:number)=>void;
  onWrite?:()=>void;
  onOpenArticles?:()=>void;
  onOpenSpaces?:()=>void;
  personalAccount?:boolean;
  previewPostLimit?:number;
}){
  const admin=mode==="admin";
  const heroLength=Math.max(Array.from(settings.heroLead).length,Array.from(settings.heroTail).length);
  const heroDensity=heroLength>15?" dense":heroLength>10?" compact":"";
  const selected=categories.find((item)=>item.slug===selectedCategory);
  const adminReaderContext={range:visibility,category:selectedCategory,status:"all",source:"browse"} as const;

  const categoryControl=(item:BlogCategory|null)=>{
    const slug=item?.slug??"all";
    const active=selectedCategory===slug;
    const content=<>{item&&<i style={{background:item.color}}/>}{item?.name??"全部"}</>;
    return admin
      ?<button key={slug} type="button" className={active?"active":""} onClick={()=>onCategoryChange?.(slug)}>{content}</button>
      :<StableLink key={slug} className={active?"active":""} href={slug==="all"?"/":`/?category=${slug}`}>{content}</StableLink>;
  };

  const card=(post:BlogHomePost,index:number)=>{
    const featuredCard=index===0;
    const cardClass=cardClassName({featured:featuredCard,className:"post-card"});
    const cardContent=<>
      <div className="card-copy">
        <span className="post-category" style={{"--post-category-color":post.categoryColor??"#0071e3"} as CSSProperties}>{personalAccount ? (post.visibility==="public" ? post.categoryName : "个人文章") : admin?(post.spaceId?post.spacePath||"知识空间":post.status==="draft"?"公开草稿":post.categoryName):post.categoryName}</span>
        <h3>{post.title}</h3><p>{post.excerpt}</p>
        <div className="post-meta"><time>{formatLongDate(post.publishedAt,post.status==="draft"?"尚未发布":"未发布")}</time><span>·</span><span>{featuredCard&&post.contentLength?`${estimateReadingMinutesFromLength(post.contentLength)} 分钟阅读`:`${post.viewCount.toLocaleString("zh-CN")} 阅读`}</span></div>
      </div>
      {featuredCard?<div className="card-art warm"><span>01</span></div>:<span className="card-arrow">↗</span>}
    </>;
    const link = personalAccount
      ? post.visibility==="public"
        ? <Card as={Link} className={cardClass} href={`/posts/${post.publicId}/${post.slug}`}>{cardContent}</Card>
        : <Card as="button" type="button" className={cardClass} onClick={()=>onEdit?.(post.id)}>{cardContent}</Card>
      : <Card as={ModalPostLink} className={cardClass} readerScope={admin?"admin":"public"} adminReaderContext={admin?adminReaderContext:undefined} publicId={post.publicId} slug={post.slug} onEdit={onEdit}>{cardContent}</Card>;
    return <div className={`shared-post-card${featuredCard?" featured":""}${admin?" admin-card":""}`} key={post.id} data-preview-home-post={previewPostLimit===undefined ? undefined : index} style={previewPostLimit!==undefined&&index>=previewPostLimit ? {display:"none"} : undefined}>
      {link}
      {admin&&<div className="admin-card-actions"><span>{personalAccount ? (post.visibility==="public"?"公开文章":"个人文章") : post.spaceId?"私有知识":post.status==="draft"?"草稿":"已发布"}</span>{(!personalAccount||post.canEdit)&&<button type="button" onClick={()=>onEdit?.(post.id)}>编辑 ↗</button>}</div>}
    </div>;
  };

  return <>
    <section className={`hero${admin?" admin-shared-hero":""}`}>
      <div className="hero-glow" aria-hidden="true"/>
      <div className="hero-inner">
        {admin&&<div className="admin-browser-kicker"><span>{personalAccount?"PERSONAL CONTENT":"MANAGEMENT VIEW"}</span><b>{personalAccount?"浏览自己的文章与公开内容":`浏览真实的 ${settings.brandName}`}</b></div>}
        <p className="eyebrow" data-preview-field="tagline">{settings.tagline}</p>
        <h1 id={admin?"admin-home-hero-title":"home-hero-title"} className={`hero-pyramid-title${heroDensity}`}><span className="hero-title-line hero-title-lead" data-preview-field="heroLead">{settings.heroLead}</span><span className="hero-title-line hero-title-tail" data-preview-field="heroTail">{settings.heroTail}</span></h1>
        <p className="hero-copy" data-preview-field="description">{settings.description}</p>
        {admin?<div className="admin-browser-actions"><Button variant="primary" onClick={onWrite}>＋ 写文章</Button><Button variant="secondary" onClick={onOpenSpaces}>浏览知识空间</Button></div>:<a {...buttonAttrs({variant:"primary",size:"lg"})} href="#articles">开始阅读 <span>↓</span></a>}
      </div>
    </section>

    <section className={`article-section${admin?" admin-shared-articles":""}`} id={admin?"admin-articles":"articles"}>
      <div className="section-heading">
        <div><h2 data-preview-field="homeSectionTitle">{admin?"全部内容":settings.homeSectionTitle}</h2></div>
        {admin?<Segmented
          label="内容范围"
          value={visibility}
          onValueChange={(next)=>onVisibilityChange?.(next)}
          options={[
            {value:"all",label:"全部"},
            {value:"public",label:personalAccount?"公开文章":"公开博客"},
            {value:"private",label:personalAccount?"我的文章":"知识空间"},
          ]}
        />:<form className="search" action="/archive" method="get">
          {selectedCategory!=="all"&&<input type="hidden" name="category" value={selectedCategory}/>}
          <Field label="搜索全部文章" hiddenLabel bare>{(control)=><input name="q" placeholder="搜索全部文章" {...control}/>}</Field>
          <Button variant="secondary" size="sm" type="submit">搜索</Button>
        </form>}
      </div>

      <div className="category-tabs home-category-tabs" aria-label="文章分类">
        {categoryControl(null)}
        {selected&&selectedCategory!=="all"&&categoryControl(selected)}
        <details className="archive-category-menu home-category-menu" data-dismiss-outside>
          <summary><span>分类</span><b>{categories.length}</b><i>⌄</i></summary>
          <div><header><span>浏览分类</span><b>{categories.length} 个</b></header><nav>{categories.map((item)=>categoryControl(item))}</nav></div>
        </details>
      </div>

      {!posts.length?<Card className="empty-state"><b>没有找到文章</b><p>{admin?"当前范围还没有内容，可以切换分类或开始写作。":"换一个关键词或分类试试看。"}</p></Card>:<div className="post-grid">{posts.map(card)}</div>}
      {posts.length>0&&<div className="archive-cta"><span>{personalAccount?"同一套管理界面，内容按当前账号权限隔离":admin?"这里使用与公开博客完全相同的阅读体验":"首页只保留精选与最新文章"}</span>{admin?<Button variant="link" size="sm" onClick={onOpenArticles}>管理全部文章 <b>→</b></Button>:<Link {...buttonAttrs({variant:"link",size:"sm"})} href={selectedCategory==="all"?"/archive":`/archive?category=${selectedCategory}`}>浏览全部文章 <b>→</b></Link>}</div>}
    </section>

    {!admin&&<><section className="about-section" id="about"><div className="about-card"><div className="author-portrait"><img data-preview-src="avatarUrl" src={avatarSource(settings.avatarUrl,"portrait")} width="170" height="170" loading="lazy" decoding="async" alt={`${settings.authorName}头像`}/><span><b data-preview-field="authorName">{settings.authorName}</b> · <b data-preview-field="brandLatin">{settings.brandLatin}</b></span></div><div><p className="small-label">ABOUT <span data-preview-field="brandLatin">{settings.brandLatin}</span></p><h2 data-preview-field="homeAboutTitle">{settings.homeAboutTitle}</h2><p data-preview-field="homeAboutCopy">{settings.homeAboutCopy}</p><Link className="about-more" href="/about" prefetch={false}>更多关于<span data-preview-field="authorName">{settings.authorName}</span> <span>→</span></Link></div></div></section><footer><b><span data-preview-field="brandName">{settings.brandName}</span>。</b><span data-preview-field="footerCopyright">{copyrightText(settings.brandName,settings.footerText)}</span><span data-preview-field="tagline">{settings.tagline}</span></footer></>}
  </>;
}

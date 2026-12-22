"use client";

import { useEffect, useRef, useState, type CSSProperties } from "react";
import { Footer, Header, Portrait, useLanguage, type Locale } from "./chrome";
import { Icon } from "./icons";
import { blogUrl, postUrl, type Language, type Publication } from "./publication";
import { useRegisterAskContext } from "./global-ask/context-bus";
import "./landing.css";

function slugTone(slug: string): number {
  let h = 2166136261;
  for (let i = 0; i < slug.length; i++) {
    h ^= slug.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return (h >>> 0) % 4;
}

function Explore({ publication, locale }: { publication: Publication | null; locale: Locale }) {
  const { t, lang } = locale;
  const posts = publication?.posts.slice(0, 6) ?? [];
  return <section className="is-explore" id="blogs" data-chapter="blogs">
    <div className="is-wrap">
      <div className="is-heading" data-reveal="">
        <h2>{t("公开博客与最新文章", "Live blog & latest posts")}</h2>
        <details className="is-pop" data-dismiss-outside="">
          <summary>{t("查找博客", "Find a blog")} <Icon name="search" size={17} /></summary>
          <form className="is-menu" onSubmit={e => {
            e.preventDefault();
            const input = e.currentTarget.elements.namedItem("handle") as HTMLInputElement;
            const handle = input.value.trim().replace(/^@/, "");
            if (!handle || /^\.{1,2}$|[/\\]/.test(handle)) {
              input.setCustomValidity(t("请输入博客标识，例如 xingyu", "Enter a blog handle, e.g. xingyu"));
              input.reportValidity();
              return;
            }
            window.location.assign("/blog/" + encodeURIComponent(handle));
          }}>
            <label htmlFor="is-handle">{t("用博客标识或域名访问", "Open a handle or domain")}</label>
            <div><input id="is-handle" name="handle" placeholder="@xingyu" required onInput={e => e.currentTarget.setCustomValidity("")} />
              <button className="is-icon" type="submit" aria-label={t("打开博客", "Open blog")}><Icon name="arrow" /></button></div>
          </form>
        </details>
      </div>

      {publication ? <div className="is-profiles">
        <a className="is-profile is-site-card" data-reveal="" style={{ "--stagger": 0 } as CSSProperties} href={blogUrl(publication)} data-route-transition="none">
          <div className="is-scenery"><img loading="lazy" decoding="async" alt="" src={"/images/islands/" + publication.cover + ".webp"} /></div>
          <div className="is-caption">
            <Portrait profile={publication} />
            <div>
              <h3>{publication.title}</h3>
              <p>{publication.subtitle || ("@" + publication.handle)}</p>
            </div>
            <Icon name="external" size={19} />
          </div>
        </a>
        {posts.map((post, idx) => {
          const dateLabel = post.date
            ? new Date(post.date).toLocaleDateString(lang === "zh" ? "zh-CN" : "en-US", { month: "short", day: "numeric" })
            : "";
          const primaryTag = post.tags?.[0];
          const href = postUrl(publication, post.slug);
          const staggerStyle = { "--stagger": idx + 1 } as CSSProperties;

          if (post.image) {
            return (
              <a className="is-profile is-photo-card" data-reveal="" style={staggerStyle} key={post.slug} href={href} data-route-transition="none">
                <div className="is-scenery"><img loading="lazy" decoding="async" alt="" src={post.image} /></div>
                <div className="is-caption">
                  <div>
                    <h3>{post.title}</h3>
                    <p>{post.summary || dateLabel}</p>
                  </div>
                  <Icon name="external" size={19} />
                </div>
              </a>
            );
          }

          return (
            <a
              className="is-profile is-editorial"
              data-reveal=""
              style={staggerStyle}
              data-tone={slugTone(post.slug)}
              key={post.slug}
              href={href}
              data-route-transition="none"
            >
              <svg className="is-ed-motif" viewBox="0 0 180 120" fill="none" aria-hidden="true">
                <circle cx="148" cy="24" r="56" stroke="currentColor" strokeWidth="1" strokeDasharray="3 4" />
                <circle cx="148" cy="24" r="86" stroke="currentColor" strokeWidth="1" opacity="0.55" />
                <path d="M40 16H168M96 44H168" stroke="currentColor" strokeWidth="1" opacity="0.45" />
              </svg>
              <div className="is-ed-top">
                <div className="is-ed-badges">
                  <span className="is-ed-tag">
                    {primaryTag ? `#${primaryTag}` : t("文章", "Essay")}
                  </span>
                  {post.minutes > 0 && (
                    <span className="is-ed-time">
                      <Icon name="clock" size={12} />
                      {post.minutes}{t(" 分钟", " min")}
                    </span>
                  )}
                </div>
                <span className="is-ed-arrow" aria-hidden="true"><Icon name="external" size={17} /></span>
              </div>

              <div className="is-ed-body">
                <h3>{post.title}</h3>
                <p>
                  {post.summary || t("点击阅读完整文章与章节脉络。", "Read the full essay and structured notes.")}
                </p>
              </div>

              <div className="is-ed-foot">
                <span>@{publication.handle}{dateLabel ? ` · ${dateLabel}` : ""}</span>
                <em>{t("阅读全文", "Read post")} →</em>
              </div>
            </a>
          );
        })}
      </div> : <div className="is-empty" data-reveal="" style={{ padding: "32px 28px", borderRadius: 20, border: "1px solid var(--rule)", background: "var(--paper)", display: "flex", alignItems: "center", justifyContent: "space-between", gap: 16, flexWrap: "wrap" }}>
        <div>
          <strong style={{ display: "block", fontSize: 16, color: "var(--tone)", marginBottom: 4 }}>{t("暂未发布公开文章", "No public posts yet")}</strong>
          <span style={{ color: "var(--faint)", fontSize: 14 }}>{t("在工作台写下第一篇笔记并一键发布，公开博客会自动呈现到这里。", "Write your first note in Studio and publish it to appear here.")}</span>
        </div>
        <a className="is-btn" href="/studio" data-route-transition="none">{t("前往工作台", "Open Studio")}<Icon name="arrow" size={17} /></a>
      </div>}
    </div>
  </section>;
}

function Pillars({ t }: Locale) {
  const cards = [
    {
      icon: "layers",
      kicker: "02",
      title: t("项目知识空间", "Project knowledge space"),
      text: t(
        "文档按项目空间分层组织，随代码一起演进，而不是散落在聊天记录里。",
        "Docs live in layered project spaces and evolve with the code — not buried in chat logs.",
      ),
      points: [
        t("空间 / 子空间分层与细粒度权限", "Spaces & nested subspaces with fine-grained ACL"),
        t("版本历史、差异对比与一键回滚", "Version history, diffs and one-click rollback"),
        t("文档关系图谱与代码漂移提醒", "Doc graph relations and code-drift alerts"),
        t("搜索盲区分析：哪些问题还没被覆盖", "Search-gap analytics: see what knowledge is missing"),
      ],
    },
    {
      icon: "stars",
      kicker: "03",
      title: t("共享记忆与 MCP", "Shared memory & MCP"),
      text: t(
        "所有 AI 工具共用一套标准接口与长期记忆，换工具不用重新教它。",
        "Every AI tool shares one standard interface and one long-term memory.",
      ),
      points: [
        t("原生 Streamable HTTP MCP 接入", "Native Streamable HTTP MCP endpoint"),
        t("OAuth 2.1 与个人令牌（PAT）授权", "OAuth 2.1 and personal access tokens"),
        t("跨工具共享长期记忆与交互产出物", "Cross-tool memories & interactive artifacts"),
        t("签名事件 Webhook 回调", "Signed event webhooks"),
      ],
    },
    {
      icon: "users",
      kicker: "04",
      title: t("组织、成员与权限", "Organizations & members"),
      text: t(
        "不同账号按组织加入项目：同事看得到该看的，看不到不该看的。",
        "Accounts join organization projects: teammates see exactly what they should.",
      ),
      points: [
        t("组织 → 部门 / 团队 → 项目分层授权", "Organization → units / teams → project grants"),
        t("按邮箱邀请同事，角色分负责人 / 管理员 / 成员 / 只读", "Email invites with owner / admin / member / viewer roles"),
        t("一个账号可加入多个组织并随时切换", "One account, multiple organizations, instant switching"),
        t("给人或智能体派单、接手与移交", "Dispatch tasks to a teammate or an agent, claim and hand off"),
      ],
    },
    {
      icon: "globe",
      kicker: "05",
      title: t("独立博客与开放订阅", "Independent blog & open feeds"),
      text: t(
        "把沉淀好的内容一键发布成公开快照，同时保持草稿区绝对私密。",
        "Publish curated notes as sanitized public snapshots while drafts stay private.",
      ),
      points: [
        t("Markdown 图文、代码、公式与 Mermaid", "Markdown with code, math and Mermaid"),
        t("发布前自动扫描密钥与内网地址", "Automated secret & internal-IP scanning before publish"),
        t("RSS、JSON Feed、llms.txt 与 Fediverse", "RSS, JSON Feed, llms.txt and Fediverse"),
        t("独立博客标识与自定义域名", "Blog handle and custom domain"),
      ],
    },
  ] as const;

  return <section id="product" data-chapter="product" className="is-pillars is-wrap">
    <div className="is-pillars-head" data-reveal="">
      <div className="is-section-eyebrow">
        <span>{t("产品全貌", "Product map")}</span>
        <i>·</i>
        <span>{t("从接入到发布", "From connect to publish")}</span>
      </div>
      <h2>{t("一个空间，装下协作的每一步", "One space for the whole loop")}</h2>
      <p>
        {t(
          "星屿把「多端 AI 协作指挥台、项目知识空间、共享记忆与标准 MCP、组织成员权限、独立博客」做进同一套系统：人、电脑和智能体围绕同一个项目推进，产出的决策与文档自然沉淀下来。",
          "Xingyu brings the multi-agent collaboration cockpit, project knowledge spaces, shared memory with standard MCP, organization permissions and an independent blog into one system — people, machines and agents moving one project forward, with every decision and document staying behind.",
        )}
      </p>
    </div>

    <div className="is-pillar-grid">
      <article className="is-pillar is-cockpit" data-reveal="">
        <div className="is-cockpit-main">
          <div className="is-pillar-top">
            <span className="is-pillar-icon"><Icon name="compass" size={20} /></span>
            <span className="is-pillar-kicker">01 · {t("多端协作指挥台", "Collaboration cockpit")}</span>
          </div>
          <h3>{t("一群人、一群智能体，同一个指挥台", "People and agents, one command deck")}</h3>
          <p>
            {t(
              "多台电脑上的 Claude、Codex、Gemini、Cursor 与团队成员的账号收进同一块屏幕，打开就知道谁在线、谁在干什么、哪里需要你确认。",
              "Claude, Codex, Gemini and Cursor across your computers — plus your teammates' accounts — on one screen: who is online, what is running, and where you are needed.",
            )}
          </p>
          <ul className="is-pillar-points">
            <li>{t("同事、电脑、智能体在线状态一屏看清", "People, machines and agents online at a glance")}</li>
            <li>{t("待确认方案一键定夺并唤醒智能体", "Confirm a decision and wake the right agent")}</li>
            <li>{t("编辑前文件租约硬校验，避免互相覆盖", "Pre-edit file-lock leases prevent overwrites")}</li>
            <li>{t("步骤时间轴 DVR 回溯每一步产出", "DVR-style step timeline for every output")}</li>
            <li>{t("网页全屏专注指挥（F / Esc）", "Web-fullscreen cockpit (F / Esc)")}</li>
            <li>{t("把任务派给同事或智能体，可接手与移交", "Dispatch to a teammate or agent, claim or hand off")}</li>
          </ul>
          <a className="is-pillar-cta" href="/studio?view=rooms" data-route-transition="none">
            {t("打开多端协作指挥台", "Open the collaboration cockpit")}
            <Icon name="arrow" size={17} />
          </a>
        </div>
        <div className="is-cockpit-side">
          <div className="is-demo-deck" aria-hidden="true">
            <div className="is-demo-cell">
              <small>{t("谁在线", "Who's online")}</small>
              <span className="is-demo-people"><i>林</i><i>沈</i></span>
              <strong>{t("2 位同事 · 4 台电脑 · 6 个智能体", "2 teammates · 4 PCs · 6 agents")}</strong>
            </div>
            <div className="is-demo-cell">
              <small>{t("谁在干什么", "What's running")}</small>
              <strong>@claude {t("多端编排工作台重构", "Reworking the workspace shell")}</strong>
              <span>win-dev-01 · studio-3087</span>
            </div>
            <div className="is-demo-cell is-ask">
              <small>{t("需要你确认", "Needs you")}</small>
              <strong>@codex {t("幂等键作用域确认", "Idempotency key scope")}</strong>
              <span>{t("前往确认 →", "Review →")}</span>
            </div>
          </div>
          <p className="is-demo-caption">
            {t("↑ 同一块屏幕回答三个问题：谁在线 · 谁在干什么 · 哪里需要你确认", "↑ One screen answers three questions: who's online · what's running · what needs you")}
          </p>
        </div>
      </article>

      {cards.map((card, idx) => (
        <article className="is-pillar" data-reveal="" style={{ "--stagger": idx + 1 } as CSSProperties} key={card.kicker}>
          <div className="is-pillar-top">
            <span className="is-pillar-icon"><Icon name={card.icon} size={20} /></span>
            <span className="is-pillar-kicker">{card.kicker}</span>
          </div>
          <h3>{card.title}</h3>
          <p>{card.text}</p>
          <ul className="is-pillar-points">
            {card.points.map(point => <li key={point}>{point}</li>)}
          </ul>
        </article>
      ))}
    </div>

    <div className="is-flow" data-reveal="">
      {[
        [t("接入", "Connect"), t("每台电脑跑起同步服务，终端里的 AI 工具自动上线", "Run the sync service on each machine — local AI tools come online")],
        [t("调度", "Dispatch"), t("指挥台看清全局，待确认随手定夺，派单给人或智能体", "See the whole board, settle decisions, assign work to people or agents")],
        [t("沉淀", "Compound"), t("决策与文档进入项目空间，版本可回溯，可一键发布", "Decisions and docs land in project spaces — versioned, rollback-ready")],
      ].map(([step, title, desc], i) => (
        <div className="is-flow-step" key={step}>
          <span>0{i + 1}</span>
          <strong>{step} · {title}</strong>
          <p>{desc}</p>
        </div>
      ))}
    </div>
  </section>;
}

function Features({ t }: Locale) {
  const [selected, select] = useState(0);
  const choices = [
    { icon: "compass", image: "war-room", label: t("多端协作与文件防冲突", "Multi-device collaboration & file locks"),
      text: t("让多台电脑上的 Claude、Codex、Gemini、Cursor 与同事账号在同一个指挥台并行协作，实时同步代码版本、自动锁定编辑文件，重要决策随时由你确认。", "Coordinate Claude, Codex, Gemini, and Cursor across computers with live Git sync, automatic file locking, and clear decision checkpoints."),
      points: [
        t("三问指挥条：谁在线 / 谁在干什么 / 需要你确认", "Three-question deck: who's online, what's running, what needs you"),
        t("待确认方案一键选择，结果直接唤醒智能体", "Pick an option and wake the agent in one step"),
        t("文件租约（Lease）与漂移文档提醒，避免重复劳动", "File leases and drift alerts prevent duplicated work"),
      ] },
    { icon: "layers", image: "notebook", label: t("项目知识库与关系图谱", "Project spaces & knowledge graph"),
      text: t("按项目组织文档，内置历史版本回滚、文档关联、代码变更提醒与搜索盲区分析，让文档随代码一起演进。", "Organize project knowledge with version history, semantic relations, code-drift alerts, and search-miss analytics."),
      points: [
        t("空间与子空间分层，权限随层级继承", "Layered spaces with inherited permissions"),
        t("版本历史、差异对比与一键回滚", "History, diffs and instant rollback"),
        t("私密草稿与公开博客严格隔离", "Drafts strictly isolated from public snapshots"),
      ] },
    { icon: "stars", image: "window", label: t("AI 问答、共享记忆与 MCP 接入", "Ask AI, shared memory & MCP"),
      text: t("原生提供标准 MCP 协议、OAuth 2.1 与个人令牌授权，支持跨工具共享记忆、产出物管理与事件回调。", "Standard Streamable HTTP MCP with OAuth 2.1 / PAT auth, cross-tool memories, versioned artifacts, and signed webhooks."),
      points: [
        t("Streamable HTTP MCP，一处接入所有 AI 工具", "One Streamable HTTP MCP endpoint for every AI tool"),
        t("OAuth 2.1 与个人令牌，权限可控可撤销", "OAuth 2.1 and PATs, scoped and revocable"),
        t("跨工具长期记忆 + 交互产出物 + 签名 Webhook", "Shared memories, artifacts and signed webhooks"),
      ] },
    { icon: "globe", image: "town", label: t("独立博客与开放订阅", "Independent blogs & open feeds"),
      text: t("Markdown 排好图文、代码、公式与 Mermaid，一键安全脱敏发布公开快照，原生支持 RSS、JSON Feed、llms.txt 与 Fediverse。", "Publish sanitized Markdown snapshots with code, math, and Mermaid, backed by RSS, JSON Feed, llms.txt, and ActivityPub."),
      points: [
        t("图、代码、公式、Mermaid 一次排好", "Images, code, math and Mermaid in one editor"),
        t("发布前扫描密钥与内网地址", "Secret and internal-IP scanning before publish"),
        t("RSS / JSON Feed / llms.txt / Fediverse 全开", "RSS, JSON Feed, llms.txt and Fediverse built in"),
      ] },
  ] as const;
  return <section id="features" data-chapter="features" className="is-features is-wrap">
    <div data-reveal="">
      <div className="is-section-eyebrow">
        <span>0{selected + 1} / 0{choices.length}</span>
        <i>·</i>
        <span>{t("全链路创作与协作引擎", "End-to-end architecture")}</span>
      </div>
      <h2>{t("从协作到发布", "From collaboration to publication")}</h2>
      {choices.map(({ icon, label, text, points }, i) => <div key={icon} className={"is-choice" + (selected === i ? " is-open" : "")}>
        <button type="button" aria-expanded={selected === i} aria-controls={"idea-" + i} onClick={() => select(i)}>
          <Icon name={icon} size={21} />{label}<Icon name="down" size={16} />
        </button>
        <div className="is-choice-collapse" aria-hidden={selected !== i}>
          <div>
            <p id={"idea-" + i}>{text}</p>
            <ul className="is-choice-points">
              {points.map(point => <li key={point}>{point}</li>)}
            </ul>
          </div>
        </div>
      </div>)}
    </div>
    <div className="is-feature-stage" data-reveal="" style={{ "--stagger": 2 } as CSSProperties}>
      <img loading="lazy" decoding="async" key={selected} className="is-feature-art" src={"/images/islands/" + choices[selected].image + ".webp"} alt="" />
    </div>
  </section>;
}

function Questions({ t }: Locale) {
  const questions = [
    [t("笔记会自动出现在博客上吗？", "Are notes automatically published?"),
      t("不会。空间里的草稿和博客里的公开文章分开保存，发布前还会自动扫描敏感密钥与内网地址。", "No. Drafts and public snapshots are strictly isolated, with automated secret & internal-IP scanning before publishing.")],
    [t("多台电脑上的 AI 工具同时改代码会冲突吗？", "How do multiple computers avoid code conflicts?"),
      t("不会。本地同步服务会自动上报每台机器的代码版本与活跃会话，配合独立工作区和编辑前文件锁校验，避免互相覆盖。", "Local sync services report Git freshness and active sessions, combining isolated workspaces with automatic file-lock checks before edits.")],
    [t("怎么邀请同事一起协作？一个账号能加入多个团队吗？", "How do teammates join, and can one account join several teams?"),
      t("用邮箱邀请已有星屿账号的同事加入组织项目，并授予负责人 / 管理员 / 成员 / 只读角色即可。一个账号可以同时属于多个组织，在指挥台顶栏随时切换，看到的项目、成员与在线状态随之切换；个人令牌固定绑定在签发组织，不能跨组织使用。", "Invite an existing Xingyu account by email into an organization project with an owner / admin / member / viewer role. One account can belong to several organizations and switch from the cockpit top bar; PATs stay pinned to the organization they were issued in.")],
    [t("待确认的问题和派单，可以交给谁处理？", "Who can handle pending decisions and dispatched tasks?"),
      t("都可以。智能体遇到需要人类判断的方案会置顶在「需要你确认」，你选定后直接唤醒对应智能体继续执行；普通任务则可以派给某位同事或某个智能体，被指派的同事点一下就能接手，全过程都有记录。", "Either a person or an agent. Agent questions surface under Needs you and wake the agent once you choose; regular tasks can be assigned to a teammate or an agent, and the assignee can claim with one click — everything is recorded.")],
    [t("在哪里连接 AI 助手？", "How do I connect my AI assistant?"),
      t("登录工作台后打开「AI 与 MCP」，复制标准 MCP HTTP 端点并通过 OAuth 2.1 或个人令牌授权即可。", "Sign in to Studio, open AI & MCP, copy the MCP HTTP endpoint, and authorize via OAuth 2.1 or a personal token.")],
    [t("数据在哪里运行？可以自己托管吗？", "Where does my data run? Can I self-host?"),
      t("站点运行在 Cloudflare Workers，协作引擎是 Go 服务 + PostgreSQL 18，支持租户级行级安全隔离与 Docker Compose 自托管部署；密钥与数据都由部署者掌控。", "The site runs on Cloudflare Workers and the collaboration engine is a Go service on PostgreSQL 18 with tenant-level row isolation; a Docker Compose self-host bundle keeps keys and data under your control.")],
  ];
  return <section id="faq" data-chapter="faq" className="is-faq is-wrap">
    <h2 data-reveal="">{t("常见问题", "Common questions")}</h2>
    <div data-reveal="" style={{ "--stagger": 1 } as CSSProperties}>{questions.map(([question, answer], index) => <details key={index}>
      <summary>{question}<Icon name="plus" size={19} /></summary><p>{answer}</p>
    </details>)}</div>
  </section>;
}

export default function Landing({ publication, initialLanguage }: { publication: Publication | null; initialLanguage: Language }) {
  const locale = useLanguage(initialLanguage);
  const { lang, t } = locale;

  useRegisterAskContext(5, {
    surface: "landing",
    kind: "landing_page",
    lang,
    blogHandle: publication?.handle,
    blogPosts: publication?.posts,
    title: t("星屿 Xingyu · 产品概览", "Xingyu · Product Overview"),
    content: t(
      "# 星屿 Xingyu\nAI 原生知识空间与多端协作指挥台，连接本地 AI 工具、项目文档、组织成员与独立博客。\n\n## 产品全貌\n一个空间装下协作的每一步：接入（每台电脑跑同步服务，本地 AI 工具自动上线）→ 调度（指挥台看清全局、待确认随手定夺、派单给人或智能体）→ 沉淀与发布（决策与文档进入项目空间，版本可回溯，一键发布公开快照）。\n\n## 多端协作指挥台\n把多台电脑上的 Claude、Codex、Gemini、Cursor 与团队成员账号收进同一块屏幕；三问指挥条（谁在线 / 谁在干什么 / 需要你确认）、人员+电脑+智能体在线状态、待确认方案一键选择并唤醒智能体、文件租约（Lease）防冲突、步骤时间轴 DVR 回溯、网页全屏（F/Esc）、给人或智能体派单与接手。\n\n## 项目知识空间\n空间与子空间分层与权限继承、版本历史与一键回滚、文档关系图谱、代码漂移提醒、搜索盲区分析；草稿与公开博客严格隔离。\n\n## 共享记忆与 MCP\n原生 Streamable HTTP MCP、OAuth 2.1 与个人令牌（PAT）、跨工具共享长期记忆、交互产出物与签名 Webhook。\n\n## 组织、成员与权限\n组织 → 部门/团队 → 项目（工作区）分层授权；按邮箱邀请已有星屿账号的同事加入项目，角色分负责人/管理员/成员/只读；一个账号可加入多个组织并在顶栏切换；按项目成员鉴权并支持派单、接手与移交。\n\n## 独立博客与开放订阅\n发布前自动扫描敏感密钥与内网地址，安全发布公开快照，原生支持 RSS、JSON Feed、llms.txt 与 Fediverse，支持博客标识与自定义域名。\n\n## 部署\n站点运行在 Cloudflare Workers，协作引擎为 Go 服务 + PostgreSQL 18（租户级行级安全隔离），提供 Docker Compose 自托管方案。",
      "# Xingyu\nAn AI-native knowledge space & multi-agent collaboration cockpit uniting local AI tools, project docs, teammates, and your independent blog.\n\n## Product map\nOne space for the whole loop: Connect (run the sync service on each machine, local AI tools come online) → Dispatch (see the whole board, settle decisions, assign work to people or agents) → Compound & publish (decisions and docs land in versioned project spaces, ready to publish).\n\n## Collaboration cockpit\nClaude, Codex, Gemini, Cursor across computers plus teammates' accounts on one screen: three-question deck (who's online / what's running / what needs you), live people + machines + agents presence, one-click decision confirm that wakes the agent, file-lock leases, DVR-style step timeline, web fullscreen (F/Esc), dispatch to a teammate or an agent and claim.\n\n## Project spaces & knowledge graph\nLayered spaces with inherited permissions, version history and rollback, doc relations, code-drift alerts, search-gap analytics; drafts strictly isolated from public snapshots.\n\n## Shared memory & MCP\nStandard Streamable HTTP MCP with OAuth 2.1 and PAT auth, shared memories across tools, interactive artifacts, and signed webhooks.\n\n## Organizations, members & permissions\nOrganization → units / teams → project grants; invite existing Xingyu accounts by email with owner / admin / member / viewer roles; one account can join several organizations and switch from the top bar; project-member authorization with dispatch, claim and hand-off.\n\n## Independent blogs & open feeds\nAutomated secret and private-IP scanning before publishing sanitized snapshots with RSS, JSON Feed, llms.txt, ActivityPub, blog handle and custom domain.\n\n## Deployment\nSite on Cloudflare Workers; collaboration engine is Go + PostgreSQL 18 with tenant-level row isolation and a Docker Compose self-host bundle.",
    ),
  });
  const shellRef = useRef<HTMLDivElement>(null);
  const [activeChapter, setActiveChapter] = useState<"hero" | "product" | "features" | "blogs" | "faq">("hero");

  useEffect(() => {
    const root = shellRef.current;
    if (!root) return;
    const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (!reduced) root.classList.add("has-choreo");

    // 1. 连续滚动耦合视差进度 (--hero-p: 0 -> 1) + 任意高度章节精准追踪，纯 GPU transform 零重排
    const chapterNodes = Array.from(root.querySelectorAll<HTMLElement>("[data-chapter]"));
    let rafId = 0;
    const updateParallax = () => {
      rafId = 0;
      const vh = Math.max(520, window.innerHeight);
      if (!reduced) {
        const progress = Math.min(1, Math.max(0, window.scrollY / (vh * 0.85)));
        root.style.setProperty("--hero-p", progress.toFixed(4));
      }
      const anchor = Math.min(180, vh * 0.22);
      const atBottom = window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 24;
      let currentId: typeof activeChapter = "hero";
      if (atBottom && chapterNodes.length > 0) {
        const lastCid = chapterNodes[chapterNodes.length - 1]!.dataset.chapter as typeof activeChapter;
        if (lastCid) currentId = lastCid;
      } else {
        for (const node of chapterNodes) {
          if (node.getBoundingClientRect().top <= anchor) {
            const cid = node.dataset.chapter as typeof activeChapter;
            if (cid) currentId = cid;
          }
        }
      }
      setActiveChapter(prev => (prev === currentId ? prev : currentId));
    };
    const onScroll = () => {
      if (!rafId) {
        rafId = window.requestAnimationFrame(updateParallax);
      }
    };
    updateParallax();
    window.addEventListener("scroll", onScroll, { passive: true });

    // 2. 分屏级联入场显影 (Staggered Spring Reveal)
    const revealNodes = Array.from(root.querySelectorAll<HTMLElement>("[data-reveal]"));
    const revealObs = new IntersectionObserver(
      entries => {
        for (const entry of entries) {
          if (entry.isIntersecting) {
            (entry.target as HTMLElement).dataset.reveal = "in";
            revealObs.unobserve(entry.target);
          }
        }
      },
      { threshold: 0.08, rootMargin: "0px 0px -40px 0px" },
    );
    for (const node of revealNodes) {
      if (reduced) node.dataset.reveal = "in";
      else revealObs.observe(node);
    }

    return () => {
      window.removeEventListener("scroll", onScroll);
      if (rafId) window.cancelAnimationFrame(rafId);
      revealObs.disconnect();
    };
  }, []);

  function glideTo(targetId: string) {
    const el = document.getElementById(targetId);
    el?.scrollIntoView({ behavior: "smooth", block: "start" });
  }

  const chapters: readonly [typeof activeChapter, string, string][] = [
    ["hero", "top", t("首屏", "Intro")],
    ["product", "product", t("产品全貌", "Product")],
    ["features", "features", t("核心架构", "Engine")],
    ["blogs", "blogs", t("公开博客", "Blogs")],
    ["faq", "faq", t("常见解答", "FAQ")],
  ];

  return <div ref={shellRef} className="is-shell is-landing" lang={lang} id="top">
    <Header locale={locale} />

    <nav className="is-chapter-rail" aria-label={t("页面章节导航", "Section navigation")}>
      {chapters.map(([key, domId, label]) => (
        <button
          key={key}
          type="button"
          aria-current={activeChapter === key ? "location" : undefined}
          aria-label={label}
          onClick={() => glideTo(domId)}
        >
          <span className="is-chapter-label">{label}</span>
          <i className="is-chapter-dot" />
        </button>
      ))}
    </nav>

    <main>
      <div className="is-hero-stage" data-chapter="hero">
        <section className="is-hero is-wrap">
          <div className="is-pitch">
            <h1>{t("让想法，", "Give your ideas")}<br />{t("长成", "an ")}<em>{t("一座岛", "island")}
              <svg viewBox="0 0 220 17" preserveAspectRatio="none" aria-hidden="true">
                <path d="M1 14Q64-3 183 4Q204 5 219 11Q149 4 73 11Q18 14 1 16Z" fill="currentColor" />
              </svg>
            </em>{t("。", ".")}</h1>
            <p>{t("AI 原生知识空间与多端协作指挥台，", "An AI-native knowledge space & multi-agent collaboration cockpit,")}
              <br />{t("让同事、多台电脑与一群智能体，在同一项目里并肩推进。", "where teammates, their machines, and local AI agents move one project forward together.")}</p>
            <div className="is-actions">
              <a className="is-btn is-primary" href="/studio" data-route-transition="none">{t("进入工作台", "Open Studio")}<Icon name="arrow" size={19} /></a>
              <a className="is-btn" href="/studio?view=rooms" data-route-transition="none"><Icon name="compass" size={19} />{t("多端协作", "Collaboration")}</a>
              {publication && <a className="is-btn" href={blogUrl(publication)} data-route-transition="none"><Icon name="globe" size={19} />{t("公开博客", "Live Blog")}</a>}
            </div>
            <ul className="is-hero-marks">
              <li>{t("人 + 智能体同屏调度", "Humans + agents in one cockpit")}</li>
              <li>{t("三问指挥条", "3-question command deck")}</li>
              <li>{t("文件租约防冲突", "File-lock leases")}</li>
              <li>{t("MCP · OAuth 2.1", "MCP · OAuth 2.1")}</li>
            </ul>
          </div>
          <div className="is-painting" aria-hidden="true" />
        </section>

        <button
          type="button"
          className="is-scroll-cue"
          onClick={() => glideTo("product")}
          aria-label={t("向下滑动浏览产品全貌", "Scroll to the product overview")}
        >
          <span className="is-cue-mouse" aria-hidden="true"><i /></span>
          <span>{t("向下探索 · 产品全貌与核心引擎", "Scroll to explore the product")}</span>
        </button>
      </div>
      <Pillars {...locale} />
      <Features {...locale} />
      <Explore publication={publication} locale={locale} />
      <Questions {...locale} />
    </main>
    <Footer locale={locale} />
  </div>;
}

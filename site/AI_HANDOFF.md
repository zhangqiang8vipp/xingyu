# 星屿（XINGYU）：AI 开发与工程交接说明

> 最后整理：`2026-11-18`（对齐 `main` 基线 `c62edb0`）
> 仓库结构：仓库根目录包含 `.github/workflows/` 与 `docs/`，Web / Cloudflare Worker 应用位于 `site/`（当前本机工作区 `d:\ai\xingyu` 为指向 `D:\ai\xingyu-blog` 的目录联接）
> 线上正式地址：[https://zhangwansen.click](https://zhangwansen.click)
> Node.js 引擎要求：`^22.18.0 || >=24.11.0`（`site/package.json`，CI Runner 锁定 Node `22.x` 且 `>= 22.18`）
> 生产运行时契约：Worker `xingyu-blog`（`APP_ENV = "production"`、`INSTANCE_ID = "production:xingyu-blog"`、`DB_SCHEMA_MODE = "migration-only"`）
> 生产存储绑定：D1 `xingyu-production-v2`（`ef27f3c6-349a-44ea-ae09-0cc9dccca691`，**Schema `28`**，`site/drizzle/0000`–`0026` 共 27 条编号迁移；旧 `xingyu-production` 仅为早期历史快照，严禁切回）+ R2 `xingyu-production-media` + 每日 Cron `17 3 * * *`（03:17 UTC）

星屿（XINGYU）已从早期的单人博客演进为运行在 **Vinext + Cloudflare Workers + D1 + R2** 上的多工作区知识与博客系统：对外保持精致的公开博客阅读体验与基于真实原文的 `/ask` 知识问答；对内支持星屿邮箱账号、个人私有工作区、共享工作区、组织与多级部门树、团队与受限知识空间 ACL、空间邮件共创三方合并、历史版本可逆反向差异存储（Schema 28），以及绑定真实用户的 OAuth 2.0 / PAT Streamable HTTP `/mcp`（`v2.1.0`）。

---

## 1. 接手时必须遵守的核心不变量与安全红线

1. **先读现有代码再改视觉，深浅色同为一等公民。** 用户对间距、排版细节、动画触发时机及深/浅色一致性要求极高；任何新组件必须先补齐深/浅两套主题变量，不得复制简化页面或仅做反色处理。
2. **唯一 Markdown 渲染链路。** 所有公开文章、弹窗阅读、后台真实预览、草稿未保存实时预览（经 `AdminPreviewBridge.tsx` 注入当前草稿）必须统一复用 `site/features/markdown/MarkdownRenderer.tsx`，严禁另写简化预览渲染器。
3. **文章稳定身份是 `public_id`，不是 Slug。** 正式地址为 `/posts/:publicId/:canonicalSlug`；访问 `/posts/:slug` 或修改标题/Slug 后访问旧地址，统一由 `post_slug_history` 永久重定向至规范 URL，并由数据库触发器（`posts_history_slug_guard_*` / `history_current_slug_guard_*`）阻止跨文章历史 Slug 冲突。
4. **Mermaid 本地按需加载，严禁回退第三方 CDN。** `site/features/markdown/MarkdownMermaid.tsx` 通过动态 `import("mermaid")` 本地按需分包加载（`securityLevel: "strict"`、`htmlLabels: false`，监听 `xingyu:theme-change` 重绘）；无图表文章不下载 Mermaid 分包，严禁恢复 jsDelivr 等外链。
5. **Vditor 编辑器仅在后台加载。** `site/features/admin/VditorEditor.tsx` 及其静态资源 `site/public/vditor/` 仅供后台写作工作台按需加载，禁止引入前台全局样式或脚本。
6. **大数据量分页与检索边界。** 首页仅查询 `site_settings.home_post_limit` 篇；归档与管理列表统一使用 `updated_at/published_at + id` Cursor 游标分页（`site/db/queries.ts`），严禁深 `OFFSET`；搜索词达到 3 字及以上走 SQLite FTS5 `trigram`（`posts_fts`），短词回退 `LIKE`；归档左侧年份导航保持有界滚动高度。
7. **写入与发布严格分离 + 乐观并发 + 原子审计 + 存储安全。**
   - 创建草稿、更新正文、发布、撤回均为独立动作，后台与 MCP 均不得默认替用户公开发布；生产环境绝不自动写入示例文章。
   - 文章与关联附件修改强制校验 `version` / `expected_version`（冲突返回 `409`）；多人/多 AI 空间共创必须通过基于 `base_version` 的 `propose_document_change` 走三方合并，禁止用覆盖型接口绕过。
   - MCP 写入与 `mcp_activity` 审计记录在同一 D1 原子批处理中提交，审计失败则回滚。
   - R2 未绑定附件按 30 天保留期（`UNBOUND_ATTACHMENT_RETENTION_DAYS`）由每日 Cron 扫描入队 `attachment_cleanup_queue`，由管理员核对后精确回收，**任何自动流程都不直接盲删 R2 对象**。
   - `document_revisions` 承载三方合并基准、历史预览与回滚，**严禁执行 `DELETE FROM document_revisions` 或清空历史版本行**。
8. **`package-lock.json` 只能在 `site/` 目录内按默认 peer 策略生成。** `site/.npmrc` 固定 `legacy-peer-deps=false`；若在用户级开启 `legacy-peer-deps=true` 的环境下生成锁文件，会静默丢失 `react-server-dom-webpack` 的非可选 peer `webpack@^5` 子树，导致 CI `npm ci` 报 `EUSAGE` 失败。维护锁文件时应对齐 Node `22.18+` 默认行为。
9. **`types:worker:check` 必须排在 `build` 之后执行。** `wrangler types` 生成的 `cloudflare-env.d.ts` 依赖 `./dist/server/index` 构建产物计算模块类型签名；全新检出未执行 `npm run build` 前直接运行 `types:worker:check` 必然失败。
10. **生产发布受门禁保护，严禁裸发或泄露密钥。** 合并 `main` **绝不自动部署生产**；未经项目所有者明确批准，禁止执行生产发布、远端 `--remote` D1/R2 写入或密钥变更。严禁将真实密码、`OPENROUTER_API_KEY`、Session Secret、OAuth/PAT 令牌或用户私有正文写入仓库或公开日志。

---

## 2. 技术架构

```text
浏览器 / AI 客户端
  ├─ 公开前台：首页 `/` / 归档 `/archive` / 文章 `/posts/:publicId/:slug` / `/about` / `/connect` / 知识问答 `/ask`
  ├─ 账号与多工作区：`/register` `/login` `/workspace` `/organizations` `/collaboration` `/ai-connections`
  ├─ 站点管理后台：`/admin` / 实时真实预览 `/admin/article-preview` / 分享预览 `/preview`
  └─ MCP 客户端（ChatGPT / Claude / Codex 等）：OAuth 2.0 PKCE 或 PAT -> Streamable HTTP `/mcp`
          │
          ▼
Cloudflare Worker（`site/worker/index.ts`）
  ├─ 实例与 Schema 门禁：`ensureDatabase()`（校验 `schemaVersion = "28"`、`APP_ENV`、`INSTANCE_ID` 与完整数据库对象）
  ├─ OAuth 2.0 服务：`/.well-known/*`、`/oauth/*`（动态客户端注册、PKCE 授权码、Token 轮换与吊销）
  ├─ `/mcp`：`site/worker/blog-mcp.ts`（`xingyu-blog-writer` `v2.1.0`，按真实用户身份与 scope 分级挂载工具）
  ├─ 上传旁路路由：`POST /api/workspaces/:id/attachments`、`POST /api/attachments`（绕开 Server Action 分类器）
  ├─ 版本化边缘缓存：`public_cache_state.revision` 键控公开 HTML（Worker Cache 存储 3600s，浏览器 `max-age=0, must-revalidate`）
  ├─ Vinext App Router：SSR 页面与 REST API（含 `/api/ask` OpenRouter 检索增强问答）
  ├─ Cron（`17 3 * * *`）：未绑定附件过期入队、90 天浏览明细清理、30 天问答限流清理、受控版本差异压缩、16 项关系健康审计
  ├─ Cloudflare D1：文章、多工作区、组织/团队/空间 ACL、共创提案与版本差异、身份与 OAuth/PAT、审计与限流
  └─ Cloudflare R2 / Images / Assets：媒体对象存储、图片尺寸与格式优化、前端静态产物与后台 Vditor 资源
```

### 核心技术栈

| 范畴 | 当前实现 |
| --- | --- |
| 前端 / SSR | React `19.2.8`、Next `16.3.4`（Vinext `0.0.50` App Router）、Vite `8.2.2`、Tailwind CSS `4.2.1`、TypeScript `5.9.3` |
| 边缘运行时 | Cloudflare Workers（`compatibility_date: "2026-07-23"`，`nodejs_compat`），Wrangler `4.130.0` |
| 数据库 | Cloudflare D1 + Drizzle ORM `0.45.2`；全文检索使用 SQLite FTS5 `trigram`（`posts_fts`） |
| 媒体与静态资源 | Cloudflare R2（附件存储）、Cloudflare Images（`/_vinext/image`）、Worker Assets（`./dist/client`） |
| Markdown 与富组件 | `react-markdown`、GFM、数学公式（KaTeX）、指令块、`rehype-raw` + `rehype-sanitize`、`rehype-highlight`、按需 Mermaid、`xingyu-block` JSON 富组件 |
| 写作编辑器 | Vditor `3.11.2`（仅后台按需加载，静态资源位于 `site/public/vditor/`） |
| 知识问答（Q&A） | D1 权限感知原文检索 + OpenRouter API（`OPENROUTER_API_KEY` 加密 Secret，支持后台动态切换模型与原文降级） |
| MCP 与授权 | `agents` `0.18.0`、`@modelcontextprotocol/sdk` `^1.29.0`（Streamable HTTP `/mcp`），自建 OAuth 2.0 PKCE + 个人访问令牌（PAT） |
| 测试与交付 | Node `--test`（provisioning + 25 个源码契约测试 + 21 个集成测试 / CI 16 分片）、GitHub Actions 受保护手动发布流 |

---

## 3. 仓库与目录地图

```text
<repo-root>/
├─ .github/workflows/
│  ├─ ci.yml                                    全量必过门禁（lint / types / build+source / 16 分片 integration / verify）
│  ├─ deploy-production.yml                     日常同 Schema 手动生产发布（DEPLOY 确认 + CLOUDFLARE 环境门禁 + 冒烟）
│  ├─ release-revision-delta-schema-28.yml      Schema 28 专项迁移与发布工作流
│  ├─ revision-delta-compaction-optin.yml       历史版本反向差异压缩审计 / Time Travel 书签启用 / 停用 / 可选加密备份
│  └─ *-visual.yml / prune-reviewed-branches.yml 视觉验收与已审分支清理工作流
├─ docs/
│  ├─ runbooks/                                 多用户身份、工作区协作、组织 V1、团队空间 ACL、Schema 28 差异存储等上线手册
│  └─ plans/                                    架构演进、Schema 真理源切换与历史核查记录
└─ site/
   ├─ app/
   │  ├─ page.tsx / archive/ / posts/           公开首页、Cursor 归档、稳定 ID 文章详情与旧 Slug 重定向
   │  ├─ about/ / connect/                      可编辑独立页面与 AI/MCP 接入说明页
   │  ├─ ask/ / api/ask/                        知识问答页面与检索/OpenRouter 问答接口
   │  ├─ register/ / verify-email/ / login/     星屿邮箱注册、验证、登录
   │  ├─ forgot-password/ / reset-password/     邮箱密码找回与重置
   │  ├─ workspace/ / invite/                   个人/共享工作区工作台与工作区邮件邀请
   │  ├─ organizations/ / organization-invite/  组织管理、多级部门树、团队授权与组织邀请
   │  ├─ collaboration/ / space-invite/         知识空间邮件共创、三方合并提案审核与空间邀请
   │  ├─ ai-connections/                        用户 OAuth 已授权应用管理与个人访问令牌（PAT）签发/吊销
   │  ├─ preview/                               基于 `post_preview_tokens` 的受控预览
   │  ├─ admin/                                 站点所有者管理后台、Markdown 写作工作台与 `article-preview`
   │  ├─ api/                                   文章、分类、设置、附件、工作区、组织、共创、账号、健康诊断等 API
   │  └─ globals.css                            全站共享主题 Token、导航岛与排版样式
   ├─ features/
   │  ├─ navigation/                            顶部悬浮“岛”导航、搜索与阅读偏好控制
   │  ├─ home/ / reader/                        首页展示与文章跳转/弹窗阅读体验
   │  ├─ markdown/                              唯一 `MarkdownRenderer.tsx` 与本地按需 `MarkdownMermaid.tsx`
   │  ├─ document-blocks/                       `xingyu-block` 结构化富展示组件目录与渲染器
   │  ├─ ask/                                   全站悬浮问答入口（`GlobalAskAssistant.tsx`、`DraggableAxisLauncher.tsx`）
   │  └─ admin/                                 后台管理面板、`ArticleWritingStudio.tsx`、`VditorEditor.tsx`、`AdminPreviewBridge.tsx`
   ├─ domain/                                   纯领域逻辑：CSP 策略、三方合并（`three-way-merge.mjs`）、反向差异补丁（`revision-delta.mjs`）、问答请求校验、图片格式归一等
   ├─ db/
   │  ├─ schema.ts                              Drizzle 表结构定义
   │  ├─ bootstrap.ts                           `schemaVersion = "28"`、`migration-only` 启动强校验与实例身份护栏
   │  ├─ instance-identity.ts                   `<APP_ENV>:<instance>` 格式与 `app_meta` 一致性校验
   │  ├─ queries.ts / post-write.ts             公开/后台查询（Cursor 分页、FTS5）与文章原子写入/乐观并发
   │  ├─ workspace-*.ts / organization-*.ts     多工作区隔离、协作邀请、组织与多级部门树
   │  ├─ team-workspaces.ts / space-acl.ts      组织工作区绑定、团队授权与受限知识空间祖先链 ACL
   │  ├─ space-collaboration*.ts                空间邮件共创、历史修订写入与三方合并提案持久化
   │  ├─ revision-storage.ts / revision-compaction.ts  Schema 28 反向差异重建与有界压缩批处理
   │  ├─ oauth*.ts / personal-access-tokens.ts  OAuth 2.0 PKCE 持久化、连接标签与 PAT 存储校验
   │  ├─ attachment-cleanup.ts / view-tracking.ts / health.ts  附件清理队列、HMAC 浏览计数限流、16 项核心关系健康探测
   │  └─ categories.ts / site-content.ts / ...  分类、站点配置、激活、导入与辅助模块
   ├─ drizzle/                                  `0000`–`0026` 共 27 条编号 SQL 迁移 + 2 份独立种子 + `verify-core-relations.sql`
   ├─ server/
   │  ├─ auth/                                  星屿邮箱身份会话（`identity-session.ts`）、密码 KDF、开发/旧版管理员兼容鉴权（`admin-auth.ts`）
   │  ├─ qa-*.ts                                `/ask` 权限感知检索、OpenRouter 调用、动态模型配置与访客配额限流
   │  └─ *-http.ts / *-upload.ts / mail-delivery.ts  工作区/组织/共创 HTTP 处理、附件 multipart 上传与 Resend 邮件发送
   ├─ worker/
   │  ├─ index.ts                               Worker 主入口、安全头、CSP、版本化边缘缓存、上传旁路、OAuth/MCP 路由与每日 Cron
   │  ├─ public-document-cache.ts               基于 `public_cache_state.revision` 的公开 HTML 边缘缓存策略
   │  ├─ mcp-auth.ts / blog-mcp.ts              MCP 令牌鉴权（生产仅接受真实用户 OAuth/PAT）与分级工具注册
   │  ├─ mcp/                                   个人知识、公开知识、组织、空间共创、站点草稿/发布/空间等 MCP 工具实现
   │  └─ oauth/                                 OAuth 2.0 元数据发现、动态注册、PKCE 授权、令牌签发与撤销
   ├─ scripts/                                  CI 分片执行器、生产发布前后置校验脚本、Beta 开通脚本、本机浏览器验收脚本
   ├─ tests/                                    源码级回归与部署契约测试（`tests/*.test.mjs`）及真实 Worker/D1 集成测试（`tests/integration/*.test.mjs`）
   ├─ wrangler.production.jsonc                 生产 Worker / D1 / R2 / Cron / 域名绑定声明
   ├─ vite.config.ts                            本地开发与本地正式预览的隔离环境绑定
   ├─ package.json / .npmrc                     脚本入口、依赖与 `legacy-peer-deps=false` 锁文件策略
   └─ AI_HANDOFF.md                             本文档
```

---

## 4. 路由版图与前端体验边界

### 核心页面路由

| 路径 | 访问边界与职责 |
| --- | --- |
| `/` | 公开首页：品牌展示、文章筛选、搜索、精选与最新公开文章 |
| `/archive` | 公开文章归档：按年份与分类筛选、Cursor 游标加载、有界年份时间导航 |
| `/posts/:slug` | 旧链接兼容入口：查询当前或 `post_slug_history` 后永久重定向至规范地址 |
| `/posts/:publicId/:canonicalSlug` | 公开文章正式地址：非规范 Slug 自动纠正至 canonical URL，支持跳转与弹窗阅读 |
| `/about`、`/connect` | 公开独立页面（由 `content_pages` 管理，`/connect` 提供 AI / MCP 接入指引） |
| `/ask` | 知识问答页（同时挂载全站可拖拽悬浮助手 `GlobalAskAssistant`）：支持仅检索原文与 AI 归纳回答 |
| `/register`、`/verify-email`、`/login`、`/forgot-password`、`/reset-password` | 星屿多用户邮箱账号注册、邮箱验证、登录与密码找回流程 |
| `/ai-connections` | 登录用户的 AI 连接中心：查看/管理 OAuth 授权连接标签，创建与吊销个人访问令牌（PAT） |
| `/workspace`、`/invite` | 个人私有工作区与共享工作区管理、知识空间与文档编辑、工作区成员邮箱邀请接收 |
| `/organizations`、`/organization-invite` | 组织创建与成员管理、多级部门树维护、跨部门团队、组织工作区与空间受限 ACL 配置 |
| `/collaboration`、`/space-invite` | 空间级邮件共创中心、三方合并冲突提案对比与审核、空间独立邀请接收 |
| `/preview` | 凭有效 `post_preview_tokens` 查看受控分享预览（强制 `no-store` 与 `noindex`） |
| `/admin`、`/admin/article-preview` | 站点所有者管理后台、Markdown 写作工作台与未保存草稿真实前台预览入口 |

### 导航、阅读与交互要求

- 顶部悬浮“岛”导航统一由 `SiteNavigation.tsx` 驱动：Logo、当前页面态、搜索、深浅主题、阅读模式、动效偏好在各公开页保持一致；滚动“上岛”不可过早遮挡正文标题，且须保留回顶能力。
- 文章支持**跳转阅读**与**弹窗阅读**两种模式，弹窗阅读必须完整保留目录、阅读进度、上一篇/下一篇切换与搜索能力。
- 翻页等重动效支持关闭，弱性能设备或静态偏好下不触发重动画。

---

## 5. Markdown、富组件块与写作工作台

- **唯一渲染器 `MarkdownRenderer.tsx`**：统一支持 GFM（表格、任务列表、删除线）、KaTeX 行内/块级公式、受控 HTML（先 `rehypeRaw` 再 `rehypeSanitize`）、`:::tip` / `:::note` / `:::warning` / `:::quote` / `:::details` 指令块、代码块语法高亮与一键复制、按需 Mermaid 图表及受限媒体标签。
- **`xingyu-block` 富展示规范**：`site/features/document-blocks/catalog.ts` 定义了结构化 JSON 围栏代码块组件，后台写作与 MCP 写作均可按规范生成富展示卡片，但严禁编造无来源的数据、日期或状态。
- **后台写作工作台**：`ArticleWritingStudio.tsx` 提供源码、分屏、阅读模式；`VditorEditor.tsx` 仅在后台加载 `public/vditor/`；实时预览通过 `AdminPreviewBridge.tsx` 直接渲染未保存草稿，绝不退化为“先落库再简化读取”。

---

## 6. D1 Schema 28 数据契约、多租户权限与版本差异存储

### 6.1 `schemaVersion = "28"` 与 `migration-only` 启动强校验

- `site/db/bootstrap.ts:15` 定义 `export const schemaVersion = "28"`。
- `site/drizzle/` 包含 `0000_common_trish_tilby.sql` 至 `0026_revision_delta_storage.sql` 共 **27 条编号迁移**，以及不在自动迁移列表中的独立脚本 `seed-app-defaults.sql`、`seed-chatgpt-oauth.sql` 和 `verify-core-relations.sql`。
- 所有运行环境均采用 `DB_SCHEMA_MODE = "migration-only"`。Worker 首次处理请求或定时任务时，`ensureDatabase()` 强制校验：
  1. `app_meta` 中的 `schema_version === "28"`、`app_environment` 与运行时 `APP_ENV` 一致、`instance_id` 与运行时 `INSTANCE_ID` 完全匹配；
  2. `sqlite_master` 完整具备 `requiredMigrationObjects` 声明的 **50 张表**（含 `posts_fts` 虚拟表，且必须为 `content='posts'`、`content_rowid='id'`、`tokenize='trigram'` 的 FTS5 索引）、**53 个索引**（`requiredUniqueIndexes` 中的 30 个唯一索引 + 23 个二级索引）、**1 个视图**（`workspace_effective_grants`）和 **57 个触发器**；
  3. 关键列与唯一索引谓词契约（`bootstrap.ts:122-185`）：`document_revisions` 具备差异存储三列（`reverse_patch`、`original_content_length`、`compaction_state`），`posts.version`（`INTEGER NOT NULL DEFAULT 1`）与 `posts.sort_order`（`INTEGER NOT NULL DEFAULT 0`）列定义匹配，且 30 个唯一索引的唯一性、所属表名、列顺序以及部分唯一索引的 `WHERE` 谓词完全匹配（非部分索引禁止意外携带 `WHERE`）；
  4. `requiredData` 基线行与所有者归属门禁（`bootstrap.ts:186-198`）：`site_settings (id=1)` 单例行、至少 1 个分类（`category_count >= 1`；初始默认 `notes` / “随笔”由 `seed-app-defaults.sql` 写入而非运行期硬编码 slug）、`about` / `connect` 两张独立页、`public_cache_state (id=1)` 单例行，以及站点所有者身份与主工作区归属三项硬约束（`site_memberships` 存在 `role = 'owner'`、`user_identities` 存在 `user_id = 1` 绑定站点所有者邮箱身份、`workspace_memberships` 存在 `workspace_id = 1, user_id = 1, role = 'owner'`）。
  任一条件不满足立即 fail closed，**绝不在请求路径中自动建表、改列或补写实例身份**。

### 6.2 多工作区、组织部门树、团队授权与受限空间 ACL

- **公开与私有硬隔离**：普通用户的个人工作区永久私有，其文章与附件即使标记完成也绝不会出现在公开博客；全站仅有站点所有者主博客工作区且未归入私有空间的文章（`workspace_id = 1` 且 `space_id IS NULL`，见 `site/db/queries.ts:166`）可对外公开发布。
- **共享工作区**：在 `/workspace` 创建并通过 `workspace_invitations` 按邮箱邀请协作者，角色权限在 Web 与 MCP 间实时同步。
- **组织、部门与团队（迁移 `0021`–`0022`）**：支持多组织（Owner / Admin / Member）、多级部门树（`organization_units`，含数据库触发器防跨组织与防环保护）和跨部门团队（`teams`）。**加入组织绝不自动获得任何个人或共享工作区的内容访问权**；必须先将工作区绑定至组织（`organization_workspaces`），再为团队显式授予 Viewer / Editor（`workspace_team_grants`，汇总于视图 `workspace_effective_grants`）。
- **受限知识空间 ACL**：知识空间可启用受限访问策略（`space_access_policies` + `space_principal_grants`）。有效访问权限由工作区角色与**从根到当前空间的所有受限祖先空间 ACL** 共同裁剪决定，防止越权读取子空间或将私密文章落入公开区。

### 6.3 空间邮件共创、三方合并与 Schema 28 反向差异存储

- **空间独立邮件共创与三方合并（迁移 `0024`）**：知识空间支持独立于组织架构的邮箱邀请（`space_collaboration_invites`）。受邀者浏览空间树时，未获直接授权的上级目录以 `ancestorOnly = true` 仅暴露路径名称，不泄露上级文章内容。多人或多 AI 协作编辑同一文档时，基于读取时的 `base_version` 提交修订（Web 共创接口或 MCP `propose_document_change`），由 `site/domain/posts/three-way-merge.mjs` 执行三方合并：不重叠修改自动合并落库，同位置重叠修改生成 `document_merge_proposals` 待人工审核解决。
- **Schema 28 `document_revisions` 可逆反向差异存储（`0026_revision_delta_storage.sql`、`site/db/revision-storage.ts`、`site/db/revision-compaction.ts`）**：
  - 当前最新版本正文始终保存在 `posts.content`，保证常规阅读、搜索与编辑零额外开销。
  - `document_revisions` 完整保留每一历史版本的行记录、元信息与 `original_content_length`；历史正文在通过完整往返校验且体积明显更小时转换为**反向差异补丁**（`reverse_patch`，同时将该行 `content` 置空串），否则保留完整快照锚点。
  - 读取任意历史版本（用于三方合并基准、历史预览或回滚）时，从最近可用的全量快照锚点逐版本向旧应用反向补丁并强校验字符长度；一旦发现版本断链、快照异常或长度不符立即 fail closed，绝不静默返回损坏内容。
  - 每日 Cron 仅在 `app_meta.revision_delta_compaction_enabled = '1'` 时每次最多有界转换 25 条历史记录（须通过受保护工作流 `.github/workflows/revision-delta-compaction-optin.yml` 在确认 D1 Time Travel 书签后开启，详见 `docs/runbooks/2026-11-04-revision-delta-production-release.md`）。

### 6.4 浏览计数治理与站点健康门禁

- **隐私浏览计数**：`site/db/view-tracking.ts` 使用 `VIEWS_IDENTITY_SECRET` 对请求来源计算键控 HMAC（不落盘明文 IP 或客户端伪造标识），`post_views` 与 `view_count` 同批原子更新，配合 `view_request_limits` 与 Cloudflare Rate Limiter（`VIEW_RATE_LIMITER`，60 秒 240 次）限流；每日 Cron 清理超过 90 天的原始浏览记录。
- **16 项关系健康诊断**：`site/db/health.ts` 的 `collectSiteHealth(db, schemaVersion)` 执行与 `drizzle/verify-core-relations.sql` 一致的 16 项只读关系审计、队列计数与 owner 存在性检查，供管理员端点 `GET /api/admin/diagnostics` 与每日 Cron 健康门禁共用。

---

## 7. 运行环境、多用户身份鉴权、缓存与安全

### 7.1 三套隔离环境与 `INSTANCE_ID`

| 环境 | 启动 / 部署方式 | `APP_ENV` / `INSTANCE_ID` | D1 / R2 绑定 | 说明 |
| --- | --- | --- | --- | --- |
| 本地开发 | `npm run dev`（固定 `127.0.0.1:3000`） | `development` / `development:local` | 本地持久化 `xingyu-development-v2` / `xingyu-development-media` | `migration-only`，读取 `site/.env.local` |
| 本地正式预览 | `npm run dev:production`（及本地 `build` 配置） | `production` / `production:local-preview` | 独立本地持久化 `xingyu-production-preview-v2` / `xingyu-production-preview-media` | `migration-only`，模拟生产环境行为 |
| 线上正式生产 | GitHub Actions `deploy-production.yml` -> `npm run deploy:production` | `production` / `production:xingyu-blog` | 线上 D1 `xingyu-production-v2` / 线上 R2 `xingyu-production-media` | `migration-only`，绑定 `zhangwansen.click/*` |

`site/db/instance-identity.ts` 要求 `INSTANCE_ID` 必须符合 `<APP_ENV>:<instance>` 前缀约束且与目标 D1 `app_meta.instance_id` 一致；Private Beta 实例同样使用独立的 `beta:<instance>` 成对绑定 D1 与 R2（注：`R2Bucket` 运行时 API 不暴露可校验桶名，运维与验收必须将 D1 与 R2 成对核对）。

### 7.2 星屿邮箱身份会话与后台鉴权

- **主身份体系**：用户通过邮箱注册/登录，服务端签发会话并写入 Cookie `xingyu_identity_session`（`site/server/auth/identity-session.ts`，数据库存 SHA-256 哈希于 `user_sessions`，登录尝试受 `identity_login_limits` 保护）。
- **公开注册开关**：由 `REGISTRATION_ENABLED`、已验证发信域名、`PUBLIC_SITE_URL`、`EMAIL_FROM` 与加密 Secret `RESEND_API_KEY` 共同控制。
- **站点所有者与旧密码兼容边界**：站点所有者固定对应 `user_id = 1` 且拥有 `site_memberships.role = 'owner'`。旧纯密码后台登录与会话在**所有环境（含 `production` 与本地 `development`）**均以 `user_credentials.legacy_admin === 1` 且配置有效 `ADMIN_SESSION_SECRET` 为共同硬前提：一旦 `legacy_admin` 置为 `0`，无论生产还是本地开发，旧密码后台入口与会话一律停用（`/admin/login` 重定向至 `/login?return_to=%2Fadmin`，`POST /api/admin/login` 返回 `403`）。仅在满足 `legacy_admin === 1` 的未迁移前提下，环境间存在密码凭据格式差异：`production` 仅接受哈希凭据 `ADMIN_PASSWORD_HASH`，而本地 `development` 额外允许在 `.env.local` 配置明文 `ADMIN_PASSWORD`（`site/server/auth/admin-auth.ts:26-40,65-72`、`site/worker/index.ts:144-153`）。

### 7.3 安全响应头、CSP 与版本化边缘缓存

- **全站安全头**：`site/worker/index.ts` 统一附加 `X-Content-Type-Options: nosniff`、`Referrer-Policy: strict-origin-when-cross-origin`、`Permissions-Policy: camera=(), microphone=(), geolocation=()`、`X-Frame-Options: SAMEORIGIN`，HTTPS 下附加 `Strict-Transport-Security`；对无效 `POST /` 直接返回 `405`。
- **CSP 策略**：`site/domain/security/csp.ts` 支持三档模式，生产默认 `CSP_MODE = "report-only"`（`script-src 'self'`，上报端点 `POST /.well-known/csp-report` 仅记脱敏摘要日志并返回 `204 no-store`）。
- **版本化边缘缓存（`site/worker/public-document-cache.ts`）**：
  - 仅匿名（无 `Cookie`、无 `Authorization`）、非 RSC、公开路径的 `GET` HTML 请求可进入 Worker Edge Cache（`caches.default`），缓存键附加 `__xingyu_cache_revision=3.<public_cache_state.revision>`，边缘存储 TTL 为 `3600` 秒（`PUBLIC_DOCUMENT_TTL_SECONDS`）。
  - 对浏览器响应返回 `Cache-Control: public, max-age=0, must-revalidate` 与 `CDN-Cache-Control: no-store`；当公开文章、分类、设置或独立页变更时，D1 触发器自动递增 `public_cache_state.revision`，立即切换缓存键避免陈旧页面残留。
  - 任何携带身份凭据的请求，以及 `/admin`、`/api`、`/oauth`、`/.well-known`、`/preview`、`/mcp` 一律强制 `Cache-Control: no-store`（敏感路由同步附加 `X-Robots-Tag: noindex, nofollow`）。

---

## 8. OpenRouter `/ask` 知识问答与全局助手

- **入口与实现**：页面 `/ask`、全站可拖拽悬浮入口 `GlobalAskAssistant.tsx` + `DraggableAxisLauncher.tsx`、接口 `GET/POST /api/ask`（`site/app/api/ask/route.ts`），配合 `site/server/qa-retrieval.ts`、`qa-openrouter.ts`、`qa-runtime-config.ts`、`qa-quotas.ts`。
- **权限范围与外发确认**：
  - `scope` 支持 `public`（公开文章）、`mine`（本人有权限的私有/协作内容）、`all`（公开 + 本人可访问内容）；`mode` 支持 `answer`（检索 + 模型归纳）与 `sources`（仅返回真实原文引用，不调用外部模型）。
  - 查询非公开范围（`scope !== "public"`）必须已登录，且当 `mode === "answer"` 时请求体必须显式传入 `confirmedExternalProcessing === true`（确认允许将命中的私有文章片段发送至模型服务），否则直接拒绝（`400` / `401`）。
- **模型配置、优雅降级与零隐私日志**：
  - 生产 Worker 通过加密 Secret `OPENROUTER_API_KEY` 调用 OpenRouter，站点管理员可在后台动态调整问答模型配置（写入 D1，下一请求即刻生效）。
  - 当免费模型日配额耗尽（自动回退检查检索配额）或 OpenRouter 发生超时/限流/上游错误时，接口自动降级（`degraded: true`）返回已授权的真实文章引用列表（`sources`）。
  - 故障日志仅记录白名单字段（`incidentId`、错误分类码、HTTP 状态码、耗时、模型名），**严禁记录 API Key、用户提问原文、文章正文片段、请求头或客户端 IP**；每日 Cron 自动清理 `oauth_rate_limits` 中超过 30 天的 `qa:v1:%` 配额记录。

---

## 9. AI Agent / `/mcp`（Streamable HTTP `v2.1.0`）

线上标准 Streamable HTTP 入口：`https://zhangwansen.click/mcp`（服务标识 `xingyu-blog-writer` `v2.1.0`）。

### 9.1 用户绑定 OAuth 2.0 PKCE 与 PAT 鉴权（废弃生产共享 Token）

- **生产禁用共享密钥**：`site/worker/mcp-auth.ts` 在 `APP_ENV === "production"` 下**无条件拒绝旧全站共享 `MCP_WRITE_TOKEN` 及历史单人 `xingyu-owner` 主体**（`MCP_WRITE_TOKEN` 仅限本地非生产开发调试兼容）。未认证请求访问 `/mcp` 一律返回 `401` 与标准 OAuth 发现挑战头（元数据位于 `/.well-known/oauth-authorization-server`）。
- **两类合法生产凭据**：
  1. **OAuth 2.0 PKCE 访问令牌（`xy_at_...`）**：MCP 客户端通过动态注册与浏览器授权获取，绑定真实活跃星屿账号 `user:<id>` 及目标 `resource`（`mcpResourceFor(origin)`）。
  2. **个人访问令牌 PAT（`xy_pat_<64位hex>`）**：由登录用户在 `/ai-connections` 签发与管理（`personal_access_tokens` 表仅存哈希，支持过期时间、即时吊销与连接标签）。

### 9.2 按账号角色与 Scope 分级挂载工具

`site/worker/blog-mcp.ts` 根据当前令牌对应的真实用户 `userId` 与授权 scope（`xingyu.read`、`xingyu.draft`、`xingyu.publish` 等）动态注册工具集：

- **普通星屿用户（`userId !== 1`）**：
  - 挂载个人知识工具（`list_my_posts`、`get_my_post`、`create_my_draft`、`update_my_post`、`list_my_attachments`、`upload_my_attachment`、`download_my_attachment` 等）、公开只读检索工具（`search_public_posts`、`get_public_post`、`list_public_attachments`、`download_public_attachment`）、所属组织管理工具及空间共创工具。
  - **严格权限上限**：普通账号**不挂载任何全站公开博客发布、撤回、首页管理或独立页修改工具**（即便令牌带有 `xingyu.publish` scope 也不会赋予站点公开发布权）。
- **站点所有者（`userId === 1`）及本地开发兼容模式**：
  - 挂载博客草稿/阅读/发布/分类/独立页/空间工具，以及组织管理、公开知识与空间共创工具。
- **多人/多 AI 空间共创工作流**：
  - 获邀协作空间文档统一通过 `list_collaboration_spaces` / `list_collaboration_navigation` -> `get_collaboration_document`（读取 `version`）-> `propose_document_change`（提交 `base_version`、完整 Markdown 与变更摘要）执行服务端三方合并，严禁绕过共创流程直接覆盖他人修改。
- **确认与审计约束**：任何写入工具在调用前须向用户说明目标文档与变更摘要；真实写入均返回回执并原子记录至 `mcp_activity`。

---

## 10. 常用命令、CI 分片门禁与受保护生产发布

### 10.1 本地开发与验证命令（在 `site/` 目录执行，或带 `--prefix site`）

```powershell
# 静态检查（无副作用）
npm run lint
npm run typecheck

# 构建与 Worker 生成类型校验（types:worker:check 必须在 build 之后）
npm run build
npm run types:worker:check

# 分层测试（运行 test:integration 前须先执行 npm run build）
npm run test:provisioning
npm run test:source
npm run test:integration

# 本地一键完整 CI 链路
npm run ci

# 本地开发服务（固定监听 http://127.0.0.1:3000）
npm run dev

# 只校验生产 Worker 配置与构建产物，不触碰线上
npx wrangler deploy --dry-run --config wrangler.production.jsonc

# 本机真实浏览器验收（需已启动本地 dev 且配置 .env.local，不进 CI）
node scripts/browser-vitals.mjs "http://127.0.0.1:3000/"
node scripts/browser-e2e.mjs
```

如需在本地用 Wrangler 对**新建的临时隔离目录**演练编号迁移、两份种子与关系审计，请参见 `site/README.md` 中的 `--local --persist-to` 步骤（严禁指向日常开发库或加 `--remote`）。

### 10.2 GitHub Actions 全量 CI 门禁（`.github/workflows/ci.yml`）

每次 PR 更新与合并 `main` 均运行完整 CI，包含：
1. `lint`：`npm run lint`（ESLint）
2. `types`：`npm run typecheck`（TypeScript）
3. `build`：`npm run build` -> `npm run types:worker:check` -> `npm run test:provisioning` -> `npm run test:source`（25 个源码回归、路由/安全/部署契约与 CI 分片覆盖率不变量测试）
4. `integration`（`0`–`15` 共 **16 个并行隔离分片**）：每个分片先 `npm run build`，再通过 `node scripts/ci-case-shard.mjs <shard> 16` 在隔离 Worker/D1 环境运行所分配的集成测试用例（覆盖全部 21 个集成测试文件）
5. `verify`：fail-closed 汇总门禁，上述全部任务与 16 个分片必须全部 `success` 方可通过。

### 10.3 受保护的生产发布机制（`.github/workflows/deploy-production.yml`）

**合并到 `main` 绝不会自动发布生产。**

- **日常同 Schema（当前 Schema `28`）生产上线**：由项目所有者在 GitHub Actions 手动对 `main` 分支触发 `Deploy production (Cloudflare Workers)`，并输入确认口令 `DEPLOY`：
  1. **`verify` 作业**：校验分支确为 `refs/heads/main` 且输入为 `DEPLOY`，运行 `node scripts/verify-production-ci.mjs` 确认该精确 commit 的全量 CI（全部 20 个上游作业）已通过，并执行 `node scripts/verify-production-deploy.mjs config` 静态核对生产绑定配置。
  2. **`deploy` 作业（受 GitHub `CLOUDFLARE` Environment 审批与密钥保护）**：
     - 校验环境变量 `PRODUCTION_DEPLOY_ENABLED=true` 及 Cloudflare 凭据已配置；
     - 通过 `wrangler secret list` 确认生产 Worker 已配置加密 Secret `OPENROUTER_API_KEY`（只校验名称与类型，绝不读取或打印密钥值）；
     - **只读预检远端生产 D1 `app_meta`**：运行 `verify-production-deploy.mjs d1` 确认线上库满足 `schema_version = "28"`、`app_environment = "production"`、`instance_id = "production:xingyu-blog"`（本工作流**永不自动执行 D1 迁移**）；
     - 执行 `npm run deploy:production` 构建并部署 Worker；
     - **自动冒烟验收**：依次验证公开首页 `/`（HTTP `200`）、OAuth 元数据 `/.well-known/oauth-authorization-server` 合法、未认证 `/mcp` 返回 `401`、问答页 `/ask`（HTTP `200`）以及 `POST /api/ask`（`scope: "public", mode: "sources"` 返回 `200` 与合法 `sources` 数组）。
- **跨 Schema 升级发布**：严禁直接用日常 `deploy-production.yml` 将新 Schema 代码推向尚未迁移的生产 D1。必须先编写前向兼容迁移、种子/关系校验、配套测试与 `docs/runbooks/` 手册，再通过对应的受保护专项发布工作流（如 `.github/workflows/release-revision-delta-schema-28.yml`）在低峰窗口按步骤执行。

---

## 11. 接手与变更提交检查清单

- [ ] 修改前确认工作区状态干净；并行开发优先使用独立分支 / `git worktree`，不污染 `main` 未提交状态或历史 `stash`。
- [ ] 若变更依赖，确认仅在 `site/` 目录内且 `legacy-peer-deps=false`（Node `22.18+`）下更新 `package-lock.json`。
- [ ] 按顺序通过 `npm run lint`、`npm run typecheck`、`npm run build`、`npm run types:worker:check`、`npm run test:provisioning`、`npm run test:source` 及相关 `test:integration` 用例。
- [ ] 检查未把 `.env.local`、密码、API Key、Session Secret、OAuth/PAT 令牌或私有正文带入代码、测试快照或日志。
- [ ] 涉及公开/后台文章展示或编辑时，确认仍唯一复用 `MarkdownRenderer.tsx`，Mermaid 保持本地按需导入，Vditor 未泄漏到前台，深/浅色与跳转/弹窗阅读无漂移。
- [ ] 涉及数据层或权限变更时，确认工作区隔离、组织不自动授权、受限空间祖先链 ACL、乐观并发 `version` 与 `document_revisions` 无损重建契约未被破坏；若涉及 Schema 变更，同步升级 `schemaVersion`、`requiredMigrationObjects`、编号迁移与专项发布 Runbook。
- [ ] 生产发布仅在项目所有者明确批准后，通过 GitHub Actions 受保护发布工作流执行并核对部署后冒烟结果。

---

## 12. 双端「工作室」UI 与协作规范（2026-12-24 同步）

- **唯一视觉与交互基准**：[XINGYU-STUDIO-DESIGN-SYSTEM.md](file:///e:/ProjectMyNew/xingyu/docs/design/XINGYU-STUDIO-DESIGN-SYSTEM.md) 与 [2026-12-23-desktop-warroom-people-v15.html](file:///e:/ProjectMyNew/xingyu/docs/design/2026-12-23-desktop-warroom-people-v15.html)（排版源 [xingyu-people.html](file:///e:/ProjectMyNew/xingyu/docs/design/xingyu-people.html)），历史旧版视觉草稿不再作为参考。
- **外部规范基线（零新增运行时依赖）**：
  - [Web Awesome v3.16](https://webawesome.com/docs/ai/llms)：语义化 Surface / Ink / Border / Focus Token、极细 `1px` 分割线列表、键盘可达的轻量 Popover/Drawer。
  - [Diff2Html](https://diff2html.xyz/demo)：文件摘要导航（`M/A/D`、`+add/-del`）、Unified 逐行与 Side-by-Side 并排切换、行内词级差异高亮、双列粘性行号与窄窗 `white-space: pre` 横向滚动。
- **硬性产品规则**：
  1. 用户可见文案统一将「作战室」更名为「工作室」（保留 `/api/v1/war-room/*`、`war_room.*` SSE、`?toolset=war-room` 与历史空间 Slug/名称 100% 兼容）。
  2. **仅在室成员可 `@`**：桌面端与网页端 `@` 候选列表严格限定于当前会话/工作室内已加入的真人与 Agent，不在室成员不可被 `@` 出，并提供一键「找人 / 拉入本室」引导。
  3. **问答（Q&A）优先**：取消阻塞式确认批准门禁，决策场景统一使用内联问答卡片收集选项或自由回答并回传会话。
  4. **零原生 `<select>` 与单屏约束**：网页端 `/studio?demo=1&view=rooms` 保持单屏零外层滚动且零原生 `<select>`，满足 `site/tests/e2e/collaboration.spec.ts` 契约。

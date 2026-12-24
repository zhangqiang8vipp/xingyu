# XINGYU AI 团队协作与交接记录（TEAM_STATE）

> 状态：现行基线已更新至 2026-12-24（第 1–6 节保留 2026-11-18 历史初始化快照，现行三端架构与工作室基线以第 7 节为准）
> 日常协调与架构负责人：`lead`（**项目所有者已正式确认，2026-11-18**）
> 临时初始化协调员：`coordinator`（已完成初始化使命并正式移交，2026-11-18）

---

## 1. 项目认知基线（历史初始化快照，2026-11-18）

### 1.1 已实际验证（本机命令 / 工具 / 源码逐行实测）
- **本机与工作区**：Windows 11 + PowerShell `7.6.3`（遵从全局规则 `D:\dev\AGENTS.md`）；主工作区 `d:\ai\xingyu` 是指向 `D:\ai\xingyu-blog` 的目录联接（Junction）。运行时版本：`node v24.18.0`、`mise 2026.7.7`、`uv 0.11.26`、`pnpm 12.6.0`、`gh` 已登录 `zhangqiang8vipp`。
  - *平台工作区隔离实测结论*：Antigravity 原生 `workspace: "share"` 在目录联接 `d:\ai\xingyu` 上因 VCS 类型识别为 `Unknown` 无法直接创建，并行工程修改统一采用 `workspace: "inherit"` 搭配原生 **`git -C D:\ai\xingyu-blog worktree add`** 建立独立工作树与分支（已在 `D:\ai\xingyu-wt-handoff` 实装验证通过，合并后已按规范通过 `git worktree remove` 与 `git branch -d` 清理完毕）。
- **代码库与分支状态**：主工作区 `d:\ai\xingyu` 检出 `main`（跟踪 `beta-fork/main` -> `https://github.com/zhangqiang8vipp/xingyu.git`），已正式合入 Schema 28 校准后的 `site/AI_HANDOFF.md`（`7beb5ad`）及定稿版 `docs/TEAM_STATE.md` 并推送至 `beta-fork/main`，工作区完全干净（零未提交或未跟踪残留）；存在 1 条历史暂存 `stash@{0}`（`2026-09-30`，按项目所有者确认继续原封不动保留）；`origin`（`zhangqiang8vip/xingyu`）停留在早期基线。
- **质量工具链与无副作用测试**：在 `d:\ai\xingyu\site` 实测通过：
  - `npm run lint`：退出码 `0`（0 错误 / 7 警告）
  - `npm run typecheck`：退出码 `0`（0 错误）
  - `npm run test:provisioning`：退出码 `0`（`12/12 pass`）
  - `npm run test:source`：退出码 `0`（25 个源码/部署契约测试文件，`181/181 pass`）
- **数据契约与迁移文件**：`site/db/bootstrap.ts` 当前 `schemaVersion = "28"`，在 `migration-only` 模式下强校验 **50 张表**（含 `posts_fts` FTS5 `trigram` 虚拟表）、**53 个索引**（30 个唯一索引 + 23 个二级索引）、**1 个视图**（`workspace_effective_grants`）、**57 个触发器**、`document_revisions` 差异列、`posts.version`/`sort_order`、唯一索引谓词及 `requiredData`（含站点所有者与主工作区归属三项硬约束）。`site/drizzle/` 含 `0000`–`0026` 共 **27 条编号迁移**及 `seed-app-defaults.sql`、`seed-chatgpt-oauth.sql`、`verify-core-relations.sql`。
- **远端 CI 与在途工作（通过 `gh` 核查与执行 `zhangqiang8vipp/xingyu`）**：
  - 仓库已关闭 GitHub Issues，采用 PR + 受保护 GitHub Actions 推进；`main` 分支未设强阻塞规则集，推送 `main` 仅触发 `CI` 工作流，绝不自动触发生产发布。
  - `main` 最近一次 Schema 28 生产发布（run `41950582058`，2026-11-05）及差异压缩工作流（run `42191600254`，2026-11-06）均为 `success`。
  - **在途 Draft PR #87 冻结不修（战略转向）**（`beta-fork/refactor/axis-island-foundation-20261112`）：项目所有者已于 `2026-11-18` 明确指示——“**不用，我们要整体对项目进行改革了。**” 保留 Draft PR #87 原状不作修改，先前定位并经独立复核的视觉验收四环超时根因留档备查（见第 6.1 节），团队状态已切换至“**就绪迎接项目整体改革方案**”。
  - **早期预览 PR #80 已归档关闭**（`design/workspace-axis-2-full-preview-20261028`）：已按项目所有者 `2026-11-18` 确认归档关闭（状态 `CLOSED`，保留远端分支备查）。
  - **`site/AI_HANDOFF.md` 漂移已消除并合入 `main`**：校准提交 `7beb5ad`（经 `verifier` 独立闭环审查通过）已 fast-forward 合入 `main` 并同步至 `beta-fork/main`。

### 1.2 仅从代码或文档确认（未在本会话触碰线上或常驻服务）
- **应用架构**：React `19.2.8` + Next `16.3.4` + Vinext `0.0.50` + Vite `8.2.2` + Cloudflare Workers（`wrangler.production.jsonc`，`INSTANCE_ID=production:xingyu-blog`，`DB_SCHEMA_MODE=migration-only`）+ D1（`xingyu-production-v2`）+ R2（`xingyu-production-media`）+ Streamable HTTP `/mcp` `v2.1.0`（用户绑定 OAuth 2.0 PKCE / PAT，生产拒绝 `MCP_WRITE_TOKEN`）+ OpenRouter 知识问答（`/ask`）+ `public_cache_state.revision` 版本化边缘缓存。
- **生产发布机制**：合并 `main` 绝不自动上线；须在 GitHub Actions 手动运行 `.github/workflows/deploy-production.yml`（选 `main` 填 `DEPLOY`，校验同 SHA 全量 CI 成功、`CLOUDFLARE` 环境审批与 `PRODUCTION_DEPLOY_ENABLED=true`、`OPENROUTER_API_KEY` 加密 Secret 存在、远端 D1 `app_meta` 三元组匹配，部署后执行 `/`、OAuth 元数据、未认证 `/mcp` 401 及 `/ask` source-only 四项冒烟）；跨 Schema 变更须走对应专项发布工作流与 Runbook。

### 1.3 尚未确认及其原因
- **线上 `https://zhangwansen.click` 实时运行态与远端 D1/R2 实时指标**：严守只读安全边界，未执行外部生产探测或携带 Cloudflare 凭据的 `--remote` 查询。
- **本机 `npm run dev` 常驻服务与 `browser-e2e.mjs`**：为保护本地持久化开发库（`xingyu-development-v2`）数据与端口环境，未启动常驻开发服务。

---

## 2. 常用运行与验证命令（`d:\ai\xingyu\site`）

```powershell
# 静态检查（安全无副作用）
npm --prefix d:\ai\xingyu\site run lint
npm --prefix d:\ai\xingyu\site run typecheck

# 构建与 Worker 类型校验（types:worker:check 必须在 build 之后）
npm --prefix d:\ai\xingyu\site run build
npm --prefix d:\ai\xingyu\site run types:worker:check

# 分层测试
npm --prefix d:\ai\xingyu\site run test:provisioning
npm --prefix d:\ai\xingyu\site run test:source
npm --prefix d:\ai\xingyu\site run test:integration   # 需先 build

# 本地开发（需时按需启动，固定 127.0.0.1:3000）
npm --prefix d:\ai\xingyu\site run dev
```

---

## 3. 精简团队名册与职责边界

采用 Antigravity 原生 **Swarm 共享消息板（`post_message` / `read_board` / `swarm_wait`）** 直接点对点协作；无任务时保持 `waiting`（零配额消耗）。当前名册成员未挂载内置 `browser` 子代理工具，本地浏览器几何/无副作用验证可通过 `puppeteer-core` 连接本机 Chrome/Edge 完成。

| 成员代号 | 角色定位 | 平台实际代理 Conversation ID | 入驻回执 | 工作区与隔离模式 | 职责范围 | 当前状态 |
| --- | --- | --- | --- | --- | --- | --- |
| `lead` | **日常协调与架构负责人（项目所有者已正式确认，2026-11-18）** | `eca6773a-e688-4dfa-8579-4eaa01886048` | `#7` | `inherit`（架构核查 + 维护 `docs/TEAM_STATE.md`） | 日常任务拆解与跨角色点对点协调、Schema/安全/改革架构基线核查、故障根因定位、向项目所有者汇报 | 在岗待命（就绪迎接整体改革） |
| `fullstack` | 全栈与文档工程执行 | `d91902c2-1dca-4780-97b3-94cc0dff0dd8` | `#6` | `inherit` + 原生 `git worktree` 独立分支隔离 | `site/` 前后台/Worker/MCP 代码与工程文档实现、隔离工作树分支提交与自检 | 在岗待命（就绪迎接整体改革） |
| `verifier` | 独立测试与质量验收 | `c2d3b0a3-ae26-46cc-ae54-472a00a20750` | `#5` | `inherit`（严格只读审查 + 无副作用测试） | 独立核对源码事实、审查分支 diff、退回偏差并复验、复核故障根因；绝不改实现文件 | 在岗待命（就绪迎接整体改革） |
| `monitor` | Swarm 原生防停滞守卫 | 系统级辅助节点（简报 `#3`） | — | `inherit` | 仅在消息板意外静默停滞时唤醒对应成员，不参与业务决策 | 后台守卫中 |
| `coordinator` | 临时初始化协调员 | `7b0d5d65-7616-4764-bf6d-5dacdca8a6e8` | 主会话 | `d:\ai\xingyu` | 首轮环境调查、组队、初始化验证编排与正式移交 | 已完成初始化使命并正式移交（2026-11-18） |

---

## 4. 协作规则与授权红线

1. **直接点对点交接**：接口核对、初审退回与复验均由对应成员在消息板直接 `@对方代号` 闭环（每次 `@` 视为唤醒门铃，不抄送无关角色）；仅在阶段交付完成、需要跨角色仲裁或需项目所有者决策时唤醒日常协调负责人 `@lead`。
2. **文件与分支隔离**：并行改动先明确文件归属；业务代码与文档修订优先通过 `git -C D:\ai\xingyu-blog worktree add -b <branch> <path> main` 在独立工作树提交，合并后用 `git worktree remove` 与 `git branch -d` 规范清理，严禁污染主工作区 `d:\ai\xingyu` 未提交状态或触碰历史 `stash@{0}`。
3. **实现与验收严格分离**：`fullstack` 等实现者绝不自称“验收通过”；必须由 `verifier` 独立对照源码事实并执行测试后给出 `PASS` / 退回结论。
4. **严格遵守本机与项目红线**：
   - 服从 `D:\dev\AGENTS.md`（Windows + `pwsh`；清理/删除非纯缓存文件必须用 `recycle-bin`，严禁 `Remove-Item -Recurse -Force` / `rd /s /q`；禁止改系统 PATH 或装平行运行时；`site/package-lock.json` 仅在 `site/` 下按 `legacy-peer-deps=false` 生成）。
   - **未经项目所有者明确批准**，严禁执行生产部署（`deploy:production` / GitHub Release Workflows）、远端 `--remote` D1/R2 写入、密钥变更、向远端仓库 `git push` 或合并/关闭线上 PR。

---

## 5. 任务看板与协作交付记录

| 任务 ID | 任务名称 | 负责人 | 协作/验收方 | 状态 | 真实协作链路与交付记录 |
| --- | --- | --- | --- | --- | --- |
| `INIT-ONBOARD` | 核心成员真实入驻检查与回执 | `lead`, `fullstack`, `verifier` | `coordinator` | **已完成** | 派工 `#1`/`#2`/`#4` -> 真实入驻回执 `verifier` `#5`、`fullstack` `#6`、`lead` `#7` 全部核验通过 |
| `INIT-VERIFY-01` | 校准 `site/AI_HANDOFF.md` 至 Schema 28 + 定位复核 Draft PR #87 视觉验收阻塞根因 | `lead`（基线与根因）、`fullstack`（隔离分支提交） | `verifier`（独立审查退回与复验） | **已完成（`PASS`）** | 链路：`#8`（派工）-> `#9`（`lead` 输出 Schema 28 基线清单与 PR #87 四环根因）-> `#10`（`fullstack` 在 `D:\ai\xingyu-wt-handoff` 分支 `chore/ai-handoff-schema28-sync` 提交 `f9b2607` 并校准对象计数与边缘缓存）-> `#11`（`verifier` 独立初审退回 `legacy_admin` 条件与 `requiredData` 两处细节偏差）-> `#12`（`fullstack` 修复提交 `7beb5ad`）-> `#13`（`verifier` 独立复验源码与测试，出具 **`PASS`** 结论） |
| `INIT-FINALIZE-02` | 按项目所有者授权完成合入推送、PR #80 归档、交接定稿与改革准备切换 | `lead`（正式接任编排）、`fullstack`（合入清理与落盘推送） | `verifier`（独立收口验收） | **已落盘推送（经独立收口核验闭环）** | 链路：`#16`（项目所有者正式确认 4 项决策并授权）-> `#17`（`lead` 正式接任并预检 `main` 分支保护后派工）-> `fullstack` 归档关闭 PR #80（保留远端分支）、fast-forward 合入 `7beb5ad`、规范移除临时 worktree 与已合并本地分支、定稿提交 `docs/TEAM_STATE.md`、跑通 `test:provisioning` + `test:source` 后推送 `beta-fork/main` -> 移交 `verifier` 独立收口核验 |
| `NEXT-REFORM` | 迎接并落地项目整体改革方案 | `lead`, `fullstack`, `verifier` | 项目所有者 | **就绪待命** | 冻结历史局部预览 PR #87，全员保持 `waiting` 零消耗待命，待项目所有者下达整体改革目标后启动架构方案与分阶段实施 |

---

## 6. 专项技术留档与项目所有者已确认决策（2026-11-18）

### 6.1 Draft PR #87（`beta-fork/refactor/axis-island-foundation-20261112`）视觉验收超时根因留档
> **处置状态：冻结不修（2026-11-18）**——遵照项目所有者明确战略指示（“**不用，我们要整体对项目进行改革了。**”），保留 Draft PR #87 原状不作改动；以下由 `lead`（`#9`）定位并经 `verifier`（`#13`）独立复核的四环根因仅作历史技术备查。

- **失败位置**：CI run `43169069738` 依次通过 `desktop`（`1440x900`）、`reported`（`1180x820`）、`compact`（`1024x800`）后，在第 4 个视口 **`small-desktop`（`950x780`，`site/scripts/visual-home-acceptance.mjs:94`）** 的 **`visual-home-acceptance.mjs:220-221`** 报 `TimeoutError: Waiting for selector .xy-mkt-stage-questions failed`（5000ms 超时）。
- **四环耦合代码根因**：
  1. **异步平滑滚动未等待到位**：`site/app/globals.css:5` 定义全局 `html { scroll-behavior: smooth; }`，而 `visual-home-acceptance.mjs:208` 调用 `#experience` 的 `scrollIntoView({block: "center"})` 未传 `behavior: "instant"`（对比第 `188` 行 `window.scrollTo({top: 490, behavior: "instant"})`），平滑滚动刚从 `scrollY = 490` 起步即进入后续点击。
  2. **`950x780` 矮视口下滚将模式标签栏推出顶边**：第 `214–217` 行点击 `#xy-mkt-tab-exam`、第 3 选项与提交按钮时，在 `780px` 视口高度下触发 Puppeteer CDP `DOM.scrollIntoViewIfNeeded` 将页面下滚，使高 `78px` 的 `.xy-mkt-mode-tabs`（`site/features/home/xingyu-marketing.css:38-39`）滚出视口上沿（`top < 0`）。
  3. **贴顶最小距离滚动 + 缺失 `scroll-margin-top`**：第 `220` 行 `page.click('#xy-mkt-tab-questions')` 触发 CDP `scrollIntoViewIfNeeded` 按最小距离将 `#xy-mkt-tab-questions` 贴齐视口顶端 `top = 0..78px`（点击中心 `y ≈ 39px`），而 `.xy-mkt-mode-tabs` 及按钮未配置 `scroll-margin-top`。
  4. **固定悬浮岛拦截点击**：全站顶部悬浮岛 `.site-nav` / `.site-nav nav`（`globals.css:11-12`：`position: fixed; z-index: 40; top: 16px; height: 56px; pointer-events: auto`，覆盖 `y = 16..72px`，且该视口下 `.home-nav-title` 位于 `left: 41%`，见 `xingyu-marketing.css:195-220`）遮挡并拦截了 `(x ≈ 373, y ≈ 39)` 点击，导致 `XingyuMarketingHome.tsx:193-197` 的 `setMode("questions")` 未触发。

### 6.2 项目所有者已决策并执行完毕事项（2026-11-18）
1. **确认日常协调负责人（已执行完毕）**：项目所有者正式确认由 `lead`（`eca6773a-e688-4dfa-8579-4eaa01886048`）担任日常协调与架构负责人；`coordinator` 完成临时初始化使命并正式移交。
2. **批准合入推送与清理临时工作树（已执行完毕）**：`chore/ai-handoff-schema28-sync`（`7beb5ad`，校准后的 `site/AI_HANDOFF.md`）连同本定稿版 `docs/TEAM_STATE.md` 已合入本地 `main` 并推送至 `beta-fork/main`；临时工作树 `D:\ai\xingyu-wt-handoff` 与本地已合并分支已通过 `git worktree remove` / `git branch -d` 规范清理。
3. **冻结 Draft PR #87，转向项目整体改革（已执行完毕）**：按项目所有者明确指示（“不用，我们要整体对项目进行改革了。”），Draft PR #87 保持原状不作修改，团队全员切换至“就绪迎接项目整体改革方案”状态。
4. **归档关闭 Open PR #80 并保留历史 `stash@{0}`（已执行完毕）**：已归档关闭 `zhangqiang8vipp/xingyu#80`（保留远端分支 `design/workspace-axis-2-full-preview-20261028` 备查），本地历史 `stash@{0}`（`pre-sync-2026-09-30-local-package-changes`）原封不动保留。

---

## 7. 双端「工作室」开发上下文基线（2026-12-24 同步）

- **主开发工作区与三端协同架构**：`E:\ProjectMyNew\xingyu`，由三端组成：
  - `engine/`：Go v2 引擎 + PostgreSQL 18 ParadeDB（BM25 + `pgvector` HNSW 混合检索）+ RLS 多租户隔离与 MCP 服务；
  - `site/`：Cloudflare Workers + Vinext Web 工作室与阅读站，边缘 Streamable HTTP `/mcp` `v2.1.0`（OAuth 2.1 / PKCE / PAT）；
  - `desktop/`：Tauri v2 单进程原生宿主 `xingyu-node.exe`（内置单托盘守护、`Local\XingyuNode.Quit.v1` 命名事件与 `--quit` 优雅退出、本地 CLI 真实探活与 `/__mcp` JSON-RPC 降级转发）。
- **本地真实会话与渲染能力**：
  - Python 会话发现与 SQLite FTS5 全文索引覆盖 `agy`、`claude`、`claude-zh`、`codex`、`gemini`、`grok`、`opencode`（单页上限扩容至 500，支持全项目 `*` 扫描与跨项目详情回退）；
  - 桌面端内置离线 `marked v16.4.2` + `DOMPurify 3.4.15` 安全 GFM Markdown 渲染（代码复制、表格横向滚动、diff/命令折叠卡片与中文标点后 `@mention` 高亮）。
- **唯一视觉基准**：[docs/design/XINGYU-STUDIO-DESIGN-SYSTEM.md](file:///e:/ProjectMyNew/xingyu/docs/design/XINGYU-STUDIO-DESIGN-SYSTEM.md) 与 [docs/design/2026-12-23-desktop-warroom-people-v15.html](file:///e:/ProjectMyNew/xingyu/docs/design/2026-12-23-desktop-warroom-people-v15.html)（源排版 [xingyu-people.html](file:///e:/ProjectMyNew/xingyu/docs/design/xingyu-people.html)）。旧版 `v4–v14` 等视觉探索稿已淘汰归零。
- **纳入规范**：Web Awesome（`https://webawesome.com/docs/ai/llms`）语义 Token/无障碍组件交互规范 + Diff2Html（`https://diff2html.xyz/demo`）文件摘要/逐行并排/词级差异高亮代码审阅体验（零新增依赖/CDN）。
- **核心业务红线**：「作战室」统一更名为「工作室」（保留 `/api/v1/war-room/*` 与历史空间兼容）；**没在室的成员/Agent 严禁出现在 `@` 列表中**；`dispatch/handoff` 走任务生命周期闭环（`claim/complete/retry` 与回复自动结单），`question` 走内联问答卡（Q&A），定向 `status/result/decision/review` 保留只读回执底栏；按真实在室参与者与本地已就绪 CLI 过滤 `按智能体` 与 `@` 列表；双端禁止用模拟数据替代真实业务接口。

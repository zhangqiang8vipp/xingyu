<p align="center">
  <img src="docs/assets/xingyu-hero-banner.jpg" alt="XINGYU — AI-Native Sovereign Knowledge OS & Multi-Agent War Room" width="100%" />
</p>

<h1 align="center">星屿 XINGYU</h1>

<p align="center">
  <strong>AI 原生主权知识操作系统 · 多 Agent 工作室 · 可发布出版引擎</strong><br />
  让 ChatGPT、Claude Code、Codex、Cursor、Antigravity、Gemini、Grok 留在各自原生客户端里，共享同一套主权记忆、知识图谱与本地代码协作工作流。
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Engine-Go%20v2-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go v2" />
  <img src="https://img.shields.io/badge/Database-PostgreSQL%2018%20ParadeDB%20(BM25%20%2B%20pgvector)-336791?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL 18 ParadeDB" />
  <img src="https://img.shields.io/badge/MCP-43%20Tools%20%2B%20OAuth%202.1%20%2B%20%2Fmcp%2Fpublic-10B981?style=flat-square" alt="MCP 43 Tools" />
  <img src="https://img.shields.io/badge/Edge%20Web-Cloudflare%20Workers%20%2B%20Vinext-F38020?style=flat-square&logo=cloudflare&logoColor=white" alt="Cloudflare Workers" />
</p>

---

## 真实线上全链路实录（两台电脑同时在线 → MCP 派单 → 本地 Codex 隔离 Worktree 实跑回传）

<p align="center">
  <img src="docs/assets/xingyu-demo.gif" alt="XINGYU Real Production War Room Trace" width="100%" />
</p>

> 全部 UUID、时间戳、分支名与 Codex 输出均采集自线上真实运行（`2026-12-16T14:29:26Z`，`家里台式机` + `公司电脑` 双机在线）。高清视频版：[xingyu-demo.mp4](docs/assets/xingyu-demo.mp4)（302 KB）。

---

## 为什么做星屿 XINGYU？

今天的 AI 极客与小团队面临三个结构性痛点：

1. **跨 AI 失忆与平台绑架**：你的架构决策散落在 ChatGPT、Claude、Cursor、Codex 各自封闭的聊天记录里，换一个模型就要重头喂上下文。
2. **多 Agent 协作容易撞车**：想让不同 AI 在各自原生客户端里协同改同一个项目，却面临多台电脑盲抢任务、文件互相覆盖、每次新开空白对话窗口、AI 自动生成的窗口标题混乱不堪等问题。
3. **Token 烧得飞快，知识库没人维护**：传统 Wiki 靠人工搬运，写完就过时；传统 MCP 工具每次编辑都要整篇回传 Markdown，极其浪费上下文。

**星屿 XINGYU** 把三件事合成一个轻量闭环：
- **主权跨 AI 知识底座**：Go + PostgreSQL 18 ParadeDB（BM25 + `pgvector` HNSW 混合检索），自带 `context_pack` 一键上下文编排与 `document_patch` 增量编辑，省掉 70%+ 无效 Token。
- **多 Agent 工作室（兼容旧路由 `/war-room/*`）+ 本地原生 CLI 桥接器**：保留各家官方 CLI 原生体验，通过多 PC 命名防呆、`FOR UPDATE SKIP LOCKED` 原子认领、按会话隔离的 `git worktree`、`PreToolUse` 硬锁拦截、已有窗口复用与 `[XY:<room>/<session>]` 统一命名，彻底锁死多机多 Agent 撞车风险。
- **自生长知识飞轮 + 安全公开发布**：工作室沉淀的真实结论可一键蒸馏回知识库，配合矛盾守卫（Contradiction Guard）与敏感信息扫描/自动脱敏，一键发布为公开博客，并对外暴露免登录只读 `/mcp/public`。

---

## 系统架构全景

<p align="center">
  <img src="docs/assets/xingyu-war-room-architecture.jpg" alt="XINGYU Multi-Agent War Room Architecture" width="100%" />
</p>

```mermaid
flowchart TB
    subgraph Clients["AI 客户端与读者（保留各自原生体验）"]
        WebAI["ChatGPT / Claude / Cursor / Antigravity"]
        PublicAI["外部只读 AI 客户端"]
        Readers["公网读者浏览器"]
    end

    subgraph Edge["Cloudflare Workers 边缘层 (site/)"]
        Worker["Vinext SSR + Edge Proxy\n/mcp · /mcp/public · /.well-known/*"]
        UI["公开阅读站 & XCDP 26 组件渲染"]
    end

    subgraph Core["Go v2 主权知识引擎 (engine/)"]
        Auth["OAuth 2.1 + PKCE + PAT\n细粒度 Profile / ACL 鉴权"]
        MCP["MCP Streamable HTTP\n43 纯 v2 工具（默认只加载 11 个 core）· 4 Prompts · 3 Resources"]
        RAG["Hybrid RAG 编排\ncontext_pack · Contradiction Guard"]
        WarRoom["Multi-Agent War Room\nroom_read · room_post · room_lease"]
        PubSafety["Publish Safety\n密钥/内网 IP 扫描与自动脱敏"]
    end

    subgraph Storage["PostgreSQL 18 ParadeDB"]
        PG["BM25 pg_search + pgvector HNSW\nRLS 多租户隔离 · 版本历史 · 引用图谱"]
    end

    subgraph LocalPC["本地命名电脑（家里台式机 / 公司笔记本）"]
        Relay["xingyu_relay.py v2.5\n心跳 · Git 新鲜度 · 已有会话发现"]
        Sess["xingyu_sessions.py\n[XY:room/session] 统一命名"]
        Guard["xingyu_lease_guard.py\nPreToolUse 硬锁拦截"]
        CLIs["官方原生 CLI（隔离 Git Worktree）\nclaude · claude-zh · codex · agy · gemini · grok · opencode"]
    end

    WebAI -->|"OAuth 2.1 / PAT"| Worker
    PublicAI -->|"免登录只读 /mcp/public"| Worker
    Readers --> UI
    Worker --> Auth
    Auth --> MCP
    MCP --> RAG & WarRoom & PubSafety
    RAG & WarRoom & PubSafety --> PG
    Relay <-->|"原子认领 + 心跳"| WarRoom
    Relay --> Sess --> CLIs
    Guard -.->|"写入前硬校验租约"| CLIs
```

---

## 核心工作流

### 1. 多 Agent 工作室、多电脑防呆与已有会话复用

```mermaid
sequenceDiagram
    autonumber
    participant User as 用户 / 网页端 Agent
    participant Cloud as XINGYU War Room (PG18)
    participant Home as 本地 Relay（家里台式机）
    participant Office as 本地 Relay（公司笔记本）
    participant CLI as 原生 CLI (claude / codex / agy)

    Home->>Cloud: Heartbeat（Git 分支/提交时间/脏文件 + 本地已有会话列表）
    Office->>Cloud: Heartbeat（Git 分支/提交时间/脏文件 + 本地已有会话列表）
    User->>Cloud: room_read(room="xingyu")
    Cloud-->>User: 返回 online_relays、Git 新鲜度、active_leases 与已有本地窗口

    User->>Cloud: room_post(kind="dispatch", to_agent="claude", session="auth",<br/>session_title="OAuth2.1 加固", native_session_id/auto_attach)
    Note over Cloud: 多机安全守卫：<br/>1) >=2 台在线且未指定 target_node → 拒绝盲抢，提示询问用户<br/>2) 选中的电脑 Git 较旧 → 触发 confirm_stale 二次确认

    Home->>Cloud: room_read(claim_for="claude", node_id="家里台式机")
    Note over Cloud: FOR UPDATE SKIP LOCKED 原子认领（绝不双跑）
    Cloud-->>Home: 下发任务（含 session / model / native_session_id / session_title）

    Home->>CLI: 复用已有窗口或新建 → 原生改名为 [XY:xingyu/auth] OAuth2.1 加固
    Note over CLI: 隔离 git worktree + PreToolUse 硬租约拦截（冲突直接 exit 2）
    CLI-->>Home: 返回结构化结果 + session_id
    Home->>Cloud: room_post(kind="result") 写回精简结果卡片（完整日志落本地）
```

### 2. 自生长知识飞轮与安全发布流

```mermaid
flowchart LR
    Work["多 Agent 工作室实战\n决策 · 排障 · 方案收敛"] --> Check["knowledge_check_contradictions\npgvector + LLM 矛盾守卫"]
    Check --> Write["document_patch 增量更新\nmemory_remember 沉淀记忆\nrelation_create 建立引用图谱"]
    Write --> Index["PostgreSQL 18 ParadeDB\nBM25 + pgvector HNSW 混合索引"]
    Index --> Recall["context_pack 一键召回\n按 token_budget 自动裁剪"]
    Recall --> Work
    Index --> Sanitize["publication_preview / publish\nAPI Key / 私钥 / 内网 IP 扫描脱敏"]
    Sanitize --> Public["公开站 + /mcp/public\n免登录只读对外开放"]
```

---

## 核心特性一览

| 能力模块 | 关键实现 | 解决的实际问题 |
| --- | --- | --- |
| **省 Token MCP 协议** | `context_pack`、`document_patch`（5 种原子操作）、`document_get(outline)`、紧凑 JSON | 告别整篇回传与多轮盲搜，显著降低上下文消耗 |
| **混合语义检索 & 图谱** | PG18 ParadeDB `pg_search`（BM25）+ `pgvector`（1536d HNSW）+ RRF 融合 + 反链/语义推荐 | 中英文关键词与语义双路精准召回 |
| **真相守卫 & 安全发布** | `knowledge_check_contradictions` + `SanitizeMarkdown`（支持 `auto_redact=true`） | 防止新决策与历史规范打架，杜绝密钥与内网信息误公开 |
| **团队协同与治理** | `space_invite`、`document_propose`、PR 式 `proposal_review`、三方冲突解决、`knowledge_health` | 小团队共享 AI 知识库也能做到有审核、有版本、有审计 |
| **多机多 Agent 工作室** | 电脑显式命名、Git 新鲜度防呆、原子抢单、多会话隔离 Worktree、单次指定 `--model` | 多台电脑同时在线不乱抢、不写错旧代码、并行开发不互相覆盖 |
| **无卡顿非交互执行** | 官方非交互审批参数 + 仅首轮注入的本项目精简 Brief（`<= 1600` 字符）+ `[NEED_DECISION]` 自动升级为决策卡 | 彻底消除 CLI 弹窗卡住与反复追问，同时严格控住 Token 成本 |
| **交叉评审 & 自动合流** | `xingyu_merge_gate.py` 跨模型家族只读 Diff 评审 + 自动跑测试 + 一键 squash-merge | Claude 审 Codex、Codex 审 Claude，补齐并行开发最后一公里 |
| **两层知识飞轮 & 冷热分层** | `xingyu_knowledge.py`：第一层主空间硬隔离 + 第二层按人 `raw`（`vectorize=false`）→ `daily`（O(1) `derived` 边）→ `weekly` → `monthly` | 防止 AI 自动日志污染主知识库，支持海量条目下的 BM25 强锚点精准检索 |
| **漂移雷达 & ADR 因果链** | `knowledge_health` 自动比对近期 Git 改动标记 `drifted_docs`；`context_pack` 附带历史 `decision` 与否决方案 | 文档不再随代码变更静默腐烂，新模型零成本继承历史拍板原因 |
| **硬租约防撞车** | `xingyu_lease_guard.py` 挂载 Claude Code `PreToolUse` Hook | 防止长上下文中模型遗忘软锁而硬写他人锁定文件 |
| **已有会话复用 & 统一改名** | `xingyu_sessions.py` 扫描本机对话 + `[XY:<room>/<session>] <主题>` 原生改名 | 不必每次新开空白对话，彻底治理 AI 乱起标题的问题 |
| **开放公共 MCP** | `/mcp/public`（`public_list` / `public_search` / `public_get`） | 任何人都能直接用 AI 检索阅读你公开的知识文章 |

---

## MCP 工具全景（43 个纯 v2 工具，默认只加载 11 个 core）

- **Reader（18）**：`identity_whoami`、`space_list`、`document_list`、`knowledge_search`、`context_pack`、`knowledge_health`、`knowledge_check_contradictions`、`room_read`、`document_get`、`document_history`、`relation_list`、`memory_recall`、`category_list`、`page_get`、`attachment_list`、`proposal_list`、`conflict_list`、`space_members`
- **Writer（16）**：`space_create`、`space_update`、`space_invite`、`document_create`、`document_patch`、`document_update`、`document_propose`、`proposal_review`、`conflict_resolve`、`document_ingest_url`、`room_post`、`room_lease`、`document_archive`、`relation_create`、`memory_remember`、`page_update`
- **Publisher（3）**：`publication_preview`、`publication_publish`、`publication_retract`
- **Admin（3）**：`access_grant`、`access_revoke`、`audit_query`
- **内置 Prompts（4）**：`capture_conversation`、`weekly_audit`、`team_brief`、`deep_research_note`
- **动态 Resources（3）**：`xingyu://guide/product-manual`（产品使用手册，AI 首次接入读一次即懂全套规范）、`xingyu://spaces/tree`、`xingyu://memories/confirmed`
- **免登录公开端点（3）**：`/mcp/public` → `public_list`、`public_search`、`public_get`

---

## 仓库结构

| 目录 | 模块 | 说明 |
| --- | --- | --- |
| [`engine/`](engine/) | **XINGYU Go v2 Engine** | 主权知识引擎核心：OAuth 2.1、43 工具 MCP 服务（默认 11 个 core）、ParadeDB 混合 RAG、War Room、安全发布与数据库迁移 |
| [`engine/scripts/`](engine/scripts/) | **Local Native CLI Relay** | `xingyu_relay.py` v2.6（多机非交互调度）、`xingyu_context_sync.py`（本项目省 Token 规则同步）、`xingyu_sessions.py`（已有会话发现与统一改名）、`xingyu_merge_gate.py`（跨模型评审与合流）、`xingyu_lease_guard.py`（PreToolUse 硬锁） |
| [`desktop/`](desktop/) | **XINGYU Native Desktop** | Tauri v2 单进程原生桌面工作台，内置本地 CLI 探活、SQLite FTS5 会话全文检索、离线 GFM Markdown 渲染与系统托盘中继守护 |
| [`site/`](site/) | **XINGYU Edge Web** | Cloudflare Workers + Vinext 前端阅读站、管理后台与边缘 MCP/OAuth 代理 |
| [`site/packages/xingyu-components/`](site/packages/xingyu-components/) | **XINGYU Components** | 自包含 AI 原生受校验文档组件库（组件注册表与独立测试） |
| [`deploy/`](deploy/self-host/) | **Self-Host Deployment** | Docker Compose 一键自托管方案（PostgreSQL 18 ParadeDB + Go v2 引擎与自动迁移） |
| [`integrations/`](integrations/plugins/README.md) | **AI Client Plugins** | Claude Code、Codex、豆包等客户端的 MCP 与 Skill 同步适配器 |
| [`docs/`](docs/README.md) | **文档与架构资产** | 统一索引、设计规范、使用指南、运维手册与架构图资产 |

---

## 快速开始

### 1. 5 分钟自托管云端引擎（或接入已有实例）

- **一键自托管**：详见 [deploy/self-host/README.md](deploy/self-host/README.md)（复制 `.env.example` → `docker compose up -d --build`，自动拉起 PostgreSQL 18 ParadeDB + 自动迁移 + Go v2 引擎）。
- **认证端点（OAuth 2.1 / PAT）**：`https://<your-domain>/mcp`
- **公开只读端点（免登录）**：`https://<your-domain>/mcp/public`
- 首次接入后，AI 客户端会自动读取 `initialize.instructions` 或按需读取 `xingyu://guide/product-manual` 掌握完整工作流。

### 2. 一行命令安装 `xingyu` CLI 并启动本地多 Agent Relay

```powershell
# 一行安装全局 xingyu 命令（纯 Python 标准库，零第三方依赖，支持 Windows / macOS / Linux）
uv tool install "git+https://github.com/zhangqiang8vipp/xingyu.git#subdirectory=engine/scripts"
# 或从本地仓库安装：uv tool install ./engine/scripts

# 首次初始化 & 一键体检修复 & 启动工作室 Relay（也可不安装直接跑 python engine/scripts/xingyu.py ...）
xingyu init
xingyu doctor --fix
xingyu agents          # 查看本机自动探测出的所有可用 CLI（含 ~/.xingyu/agents.json 可插拔适配器）
xingyu up
xingyu status
```

### 3. 既有会话复用、项目 Brief 与跨模型评审合流

```powershell
# 扫描当前项目下已有的本地 CLI 会话（Claude / claude-zh / Codex / Antigravity / Grok / OpenCode）
python engine/scripts/xingyu.py sessions list

# 指定已有 session_id 加入工作室并统一改名为 [XY:xingyu/auth] OAuth2.1 回调加固
python engine/scripts/xingyu.py sessions attach --session auth --agent claude --id <SESSION_ID> --title "OAuth2.1 回调加固"

# 预览/刷新本项目精简上下文 Brief（<= 1600 字符）
python engine/scripts/xingyu.py brief --force

# 查看 Worktree 分支 → 跨模型交叉评审 → 安全 squash-merge 并清理（自动归档到第二层日志）
python engine/scripts/xingyu.py worktrees
python engine/scripts/xingyu.py review <branch> --test-cmd "go test ./..." --post
python engine/scripts/xingyu.py merge <branch> --prune

# 有界多轮自动流水线（实现 → 跑测 → 异构评审 → 4 道防死循环硬熔断 → 可选自动合流与整理）
python engine/scripts/xingyu.py pipeline --dir . --author <CLI> --task "..." --test-cmd "bun test" --max-rounds 3 --auto-merge --auto-curate

# 两层知识飞轮：按人记 raw → 单整理员汇总 daily / curate → 周报 / 月报
python engine/scripts/xingyu.py raw --agent claude --title "修复回调" --summary "..." --anchors "engine/internal/mcp/war_room.go"
python engine/scripts/xingyu.py daily
python engine/scripts/xingyu.py curate --agent auto --model <你指定的模型>
python engine/scripts/xingyu.py weekly
python engine/scripts/xingyu.py monthly
```

> **关于定时整理与模型选择**：
> - 直接复用你所用 AI 客户端自带的定时任务即可；如果只需把多个 Agent 的 `raw` 合并为 `daily`，`xingyu.py daily` 是零 LLM 消耗的确定性汇总。
> - 涉及 LLM 整理（`curate` / 定时任务）时，**完全由用户自行选择所用模型**，不在文档或工具里写死/推荐具体模型型号。

### 4. 实战边界：何时单兵，何时开工作室？

多 Agent 并非银弹，按任务规模务实选型效果最好：

- **适合单兵直出的场景**：小 Bug 修复、单文件改动、200 行以内一次性脚本——直接用单个客户端最快、最省 Token，无需额外编排开销。
- **适合开启工作室的场景**：多模块协同、前后端齐头并进、高并发/高风险改动需要**黑盒盲测 + 异构交叉评审**、以及需要跨天/跨周沉淀知识档案的持续研发项目。
- **并行不翻车的 3 条法则**：
  1. **契约先行**：先锁定共享接口/类型契约（如 `types.ts`），再按文件/模块边界多路并行，合流几乎零冲突；
  2. **分工独立上下文**：让不同会话各自保持干净上下文（实现 / 对抗测试 / 独立 `curator` 知识整理），避免单对话拉长后质量衰减；
  3. **有界自动、异常找人**：多轮自动审查必须带轮次上限、停滞检测、复审仅查 P0/P1 阻断项与耗时闸门，触发熔断立刻 `[NEED_DECISION]` 交回人类拍板。

### 5. 本地开发与验证

```powershell
# Go v2 引擎单元测试
cd engine
go test ./...

# Web 前端与组件库开发 / 全量 CI
cd ../site
npm install
npm run dev          # http://127.0.0.1:3000
npm run ci           # lint → typecheck → build → 源码/集成/组件库测试
```

---

## 延伸文档

- [文档总索引](docs/README.md)
- [桌面端说明](desktop/README.md)
- [写作与组件指南](docs/guides/xingyu-writing-showcase.md)
- [文档组件 MCP 指南](docs/guides/ai-document-blocks-mcp.md)
- [组件库 README](site/packages/xingyu-components/README.md)
- [组件库架构](site/packages/xingyu-components/docs/architecture.md)
- [组件库合并设计记录](docs/design/2026-12-04-xingyu-components-merge.md)

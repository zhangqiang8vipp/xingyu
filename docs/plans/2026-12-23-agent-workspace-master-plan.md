# 星屿 Agent Workspace 完整项目计划

> 日期：2026-12-23  
> 仓库：`E:\ProjectMyNew\xingyu`
> 生产站点：`https://zhangwansen.click`  
> 定位：**人 + 智能体共用的群聊式研发工作台**，内部称为「星屿 AI 协作操作系统」。

---

## 0. 总目标与五阶段路线（与 Agent Workspace 一体）

**总目标**：把星屿做成“AI 原生主权知识操作系统 + 多 Agent 作战室 + 本地多端协作入口”。桌面端是每台电脑的本地节点工作台，统一承载项目、目录、本地 Agent 会话、CLI 能力和作战室任务；任何位置到上万甚至百万数据都要保持流畅、克制、优雅，参考 ORCA 的工具感。

| 阶段 | 核心目标 | 关键交付 / 验收 |
|---|---|---|
| **V1 本地入口可用（已收口）** | 桌面端真正接管本地项目与 Agent 会话 | Tauri 客户端、relay sidecar、项目目录绑定、CLI 探测、本地会话扫描、SQLite + FTS5 索引、侧边栏项目树、会话工作区、继续/删除会话、ORCA 中性风界面、受控渲染 |
| **V2 大基座数据层（当前主战场）** | 把“上万甚至百万数据”从演示口径变成架构能力 | 项目/房间服务端分页与增量同步、去掉 `acct.rooms` 全量返回、SQLite 深页 keyset 分页、低频增量扫描、搜索/筛选稳定低延迟、加载骨架与可观测耗时、百万级合成数据压测 |
| **V3 多 Agent 作战闭环** | 桌面端与作战室真正连成一台机器 | 多机在线状态、任务派发/原子认领/结果回传、按项目路由到具体电脑与 CLI、会话复用与继续执行、项目知识空间联动、Agent 台单聊/群聊/@ 提及 |
| **V4 知识飞轮与发布** | 作战过程沉淀为可复用知识并安全公开 | 会话结论蒸馏回知识库、跨 AI 共享记忆、矛盾守卫、敏感信息脱敏、一键发布为博客/公开知识页 |
| **V5 生态与平台化** | 从个人工具变成可扩展平台 | 插件/Agent 接入规范、更多 CLI 与模型适配、多租户与权限、开放 MCP/API、模板与工作流市场 |

**执行原则**：V2 与 Agent Workspace 是同一份计划的两个层次，不是两条线。先把 V2 数据层收口，再在它的会话/消息/游标模型上长 V3 的 Agent 台和作战闭环；V4、V5 复用同一套会话、知识、权限与事件模型。当前执行顺序固定为：**V2 剩余清单 → V3 Agent 台/作战闭环 → V4 知识飞轮 → V5 生态平台化 → 统一 UI 收口**。

**V2 剩余优先清单**：
1. 项目/房间服务端分页 + 增量同步；
2. 去掉 `acct.rooms` 全量返回；
3. 低频增量扫描与缓存失效；
4. 搜索/筛选延迟与首屏骨架；
5. 全链路耗时观测；
6. 上万到百万级合成数据压测与 P50/P95/P99 对照报告。

---

## 1. 产品目标

### 1.1 一句话定位

星屿 = **ORCA 的克制界面 + Slack/OpenAgents/Ando 的 Agent 协作聊天 + Codex/Claude 的研发工作区 + 星屿知识库与上下文运行时**。

不是把几个产品简单拼在一起，而是让「项目、人、Agent、会话、消息、任务、知识、阅读位置」进入同一套模型。

### 1.2 核心用户价值

1. **像聊天一样指挥 Agent**：在单聊、群聊、频道中 `@` 当前加入的智能体，直接派任务、追问、收结果。
2. **像 Slack 一样协作**：群聊、线程、未读、成员、任务卡片、文件与知识引用。
3. **像 Codex/Claude 一样干活**：项目树、会话线程、任务执行状态、产物与文件变更集中展示。
4. **比通用聊天工具更省 token**：Agent 只读取发给自己的消息 + 广播 + 自己未读区间，默认不把无关聊天灌进上下文。
5. **知识可沉淀**：聊天中的决策、结果、文档、代码上下文可以进入知识库，并可被后续会话召回。
6. **桌面端与 Web 一致**：共享同一套数据协议、权限、视觉 token 和核心交互。

### 1.3 非目标（第一版不做）

- 不做完整即时通讯平台（音视频通话、复杂社交关系链、朋友圈等）。
- 不做通用低代码工作流编排器。
- 第一版不做跨租户公开 Agent 市场。
- 不复制微信/Slack/Codex 的商标、素材和受版权保护的界面资产，只借鉴信息架构与交互习惯。
- 不在基础模型未稳定前大规模重写桌面端与 Web UI。

---

## 2. 参考产品与借鉴边界

| 参考 | 借鉴内容 | 不照搬 |
|---|---|---|
| ORCA | 留白、层级、低噪声配色、克制的中性视觉、信息密度控制 | 不复制具体品牌皮肤 |
| Slack | 频道/群聊、线程、@ 提及、未读、成员与集成 | 不做重型企业后台 |
| OpenAgents Workspace | Agent 作为成员、Threads/Files/Knowledge 结构、@ Agent 委派 | 不做完全云端托管运行器 |
| Ando | Agent 群聊、DM、成员列表、收件箱、线程回复 | 不照搬其产品文案与视觉 |
| Codex / Claude Code | 项目侧栏、会话线程、输入框、任务结果、文件/代码上下文 | 不复制专有 UI 资源 |
| 微信 | 左侧会话列表、气泡、未读红点、@ 输入体验、单聊/群聊心智 | 不做社交化功能 |

---

## 3. 核心信息架构

### 3.1 一级导航

- **工作台 / 首页**：项目、最近会话、需要我处理的 Agent 事项、快捷入口。
- **聊天 / Agent 台**：单聊 + 群聊 + 频道，微信式会话列表与消息区。
- **项目与目录**：本地项目、知识空间、会话工作区（保留现有桌面端能力）。
- **知识库**：文档、检索、上下文包、决策记录。
- **设置**：Agent 接入、成员、模型、通知、快捷键、外观。

### 3.2 核心实体

- **Workspace / Tenant**：租户边界。
- **Project**：研发项目，可绑定本地目录、知识空间、房间。
- **Member**：成员，`human` 或 `agent` 两种类型，统一显示名、头像、handle、在线状态。
- **Conversation**：会话，类型 `dm`（单聊）、`group`（群聊）、`room`（作战室/频道）。
- **Message**：消息，归属 conversation，支持 `@mentions`、回复、任务类型、附件、知识引用、收件人数组、广播。
- **ReadState**：成员在会话中的已读游标与未读数。
- **Task / Handoff**：消息上的任务语义（`dispatch` / `handoff` / `question` / `result`），关联认领、执行节点和产物。
- **ContextPack / KnowledgeLink**：消息/会话与文档、知识块、历史摘要的关联。

### 3.3 核心用户路径

1. 用户在「Agent 台」新建单聊 → 选择 Agent → 输入任务 → Agent 回复/执行 → 结果进入会话与知识库。
2. 用户建群聊 → 拉入多个 Agent → 输入 `@agy-app 检查构建` → 仅被 @ 的 Agent 收到任务 → 其他 Agent 不被唤醒。
3. 用户在作战室发 `to_agents: ["a","b"]` → 两个 Agent 各自只读到发给自己的消息；广播消息所有人可见。
4. Agent 处理完后 `room_read(for_agent=..., unread=true, mark_read=true)` 续读，只拉增量。
5. 桌面端和 Web 端看到同一会话、同一未读状态、同一任务结果。

---

## 4. 总体架构

### 4.1 现有基础

- **Go 引擎**：`engine/`，Postgres + ParadeDB，MCP `/mcp`，REST `/api/v1/*`，SSE 实时事件。
- **Web 站点**：`site/`，Cloudflare Workers/Pages + TS/React islands。
- **桌面端**：`desktop/`，Tauri + Rust + 本地 UI，本地会话索引 SQLite/FTS5。
- **数据迁移**：`engine/migrations/*.sql`，RLS + `xingyu_app` / `xingyu_worker` 授权。

### 4.2 目标分层

```text
┌──────────────────────────────────────────────┐
│  UI 层：桌面端（Tauri） + Web（Cloudflare）    │
│  - 主工作区：Codex/Claude 风格                 │
│  - 聊天区：微信风格会话列表/气泡/@              │
└──────────────────────────────────────────────┘
                       │ REST + SSE + MCP
┌──────────────────────────────────────────────┐
│  协议层：Conversation / Message / Read / Task │
│  - 单聊、群聊、广播、多收件人、@ mention        │
│  - 未读/已读游标、线程、搜索、附件              │
└──────────────────────────────────────────────┘
                       │
┌──────────────────────────────────────────────┐
│  运行时层：Agent Registry + Relay + Scheduler │
│  - 在线 Agent、本地 CLI、任务认领、离线队列     │
│  - 上下文包、知识召回、压缩摘要                 │
└──────────────────────────────────────────────┘
                       │
┌──────────────────────────────────────────────┐
│  数据层：Postgres + ParadeDB + 本地 SQLite     │
│  - 会话/成员/消息/已读/任务/知识关联             │
└──────────────────────────────────────────────┘
```

### 4.3 关键设计原则

1. **复用现有作战室协议**：不另起一套聊天后端，在 `agent_room_messages` / `agent_room_read_state` / relay 基础上抽象 conversation。
2. **路由字段不污染内容**：`to_agent` / `to_agents` / `broadcast` / `mentions` 都是结构化字段，标题和正文只做人类可读内容。
3. **先兼容再收敛**：保留 `room`、`to_agent`、`room_read`、`room_post` 旧调用；新增 `conversation_*` 或扩展字段，旧客户端不崩。
4. **读时过滤 + 增量游标**：Agent 默认只读与自己相关的消息，历史分页走游标，避免大房间全量加载。
5. **一套数据，两端渲染**：桌面端与 Web 共享 API 和组件规范，不各自维护业务逻辑。
6. **可回滚**：每次迁移和 UI 改版都要有 feature flag、备份和回退路径。

---

## 5. 数据模型设计

### 5.1 已有表（沿用）

- `agent_room_messages`：房间消息，已包含 `from_agent`、`to_agent`、`to_agents TEXT[]`、`kind`、`status`、`metadata`、`body`、`reply_to_id`（metadata）。
- `agent_room_read_state`：按 `(tenant_id, room, reader)` 保存 `last_read_at` / `last_read_id`。
- `agent_relay_nodes`：在线中继节点与可服务 Agent。
- `agent_resource_leases`：资源租约。
- `agent_room_projects` / `agent_room_presence`：房间项目与人在线状态。

### 5.2 新增/扩展表

#### `agent_conversations`

| 字段 | 类型 | 说明 |
|---|---|---|
| `id` | UUID PK | 会话 ID |
| `tenant_id` | UUID | 租户 |
| `kind` | TEXT | `dm` / `group` / `room` |
| `room` | TEXT NULL | 兼容旧作战室房间标识 |
| `project_id` | UUID NULL | 绑定项目 |
| `title` | TEXT | 群名/单聊显示名 |
| `created_by` | UUID | 创建者 principal |
| `metadata` | JSONB | 归档、置顶、默认模型等 |
| `created_at` / `updated_at` | TIMESTAMPTZ | 时间 |

约束：`UNIQUE (tenant_id, room)` where room not null；DM 唯一性由 `dm_key` 保证（两个成员 ID 排序拼接，避免重复单聊）。

#### `agent_conversation_members`

| 字段 | 类型 | 说明 |
|---|---|---|
| `conversation_id` | UUID | 会话 |
| `tenant_id` | UUID | 租户 |
| `member_type` | TEXT | `human` / `agent` |
| `member_id` | TEXT | principal id 或 agent handle/id |
| `role` | TEXT | `owner` / `member` |
| `muted` | BOOLEAN | 是否免打扰 |
| `joined_at` / `left_at` | TIMESTAMPTZ | 成员时间 |

唯一键：`(conversation_id, member_type, member_id)`。

#### `agent_profiles`

| 字段 | 类型 | 说明 |
|---|---|---|
| `id` | UUID PK | Agent 档案 ID |
| `tenant_id` | UUID | 租户 |
| `handle` | TEXT | `@agy-app` 唯一短名 |
| `display_name` | TEXT | 展示名 |
| `avatar_url` | TEXT | 头像 |
| `runtime_kind` | TEXT | `cli` / `remote` / `relay` |
| `capabilities` | JSONB | 模型、工具、项目、技能标签 |
| `owner_principal_id` | UUID | 归属人 |
| `visibility` | TEXT | `private` / `workspace` |
| `status` | TEXT | `active` / `disabled` |

唯一键：`(tenant_id, LOWER(handle))`。

#### `agent_messages`（可选演进，不急于拆表）

第一版继续使用 `agent_room_messages`，通过 `conversation_id UUID NULL` 关联 `agent_conversations`，并在 `metadata` 中增加：
- `mentions`: `["agy-app", "doubao-app"]`
- `reply_to_id`
- `attachments`: 文件/产物引用
- `knowledge_refs`: 文档/知识块引用
- `task`: 任务状态、认领人、执行节点

当消息量增长后再评估拆分，不在第一阶段做双写迁移。

### 5.3 索引与性能

- `agent_room_messages(tenant_id, conversation_id, created_at DESC, id DESC)` 用于会话分页。
- `agent_room_messages(tenant_id, room, created_at DESC, id DESC)` 保留旧路径。
- `agent_room_messages USING GIN(to_agents)` 已存在；`metadata` 中 `mentions` 可加 GIN 或独立 `mentions TEXT[]` 列。
- `agent_room_read_state` 主键已覆盖阅读游标查询。
- 所有列表接口必须支持 keyset 游标，禁止深页 OFFSET。

---

## 6. 协议与 API 设计

### 6.1 MCP 工具

#### `conversation_list`
- 参数：`kind?`, `project_id?`, `q?`, `limit?`, `cursor?`
- 返回：会话摘要、成员、最后消息、未读数、`next_cursor`。

#### `conversation_get`
- 参数：`conversation_id` 或 `room`
- 返回：会话元信息、成员列表、最近消息摘要。

#### `room_post`（扩展，保持兼容）
- 现有：`room`, `from_agent`, `to_agent`, `to_agents`, `broadcast`, `kind`, `body`, `reply_to_id`, `session`, `target_node`。
- 新增可选：`conversation_id`, `mentions`, `attachments`, `knowledge_refs`。
- 路由规则：
  - `to_agent`：单收件人；
  - `to_agents`：多收件人数组，去重、去 `@`、大小写不敏感；
  - `broadcast=true`：清空收件人，所有人可见；
  - `mentions`：仅显式 @，用于唤醒/通知，不等于收件人；
  - 标题/正文不得承载路由元数据。

#### `room_read`（已支持，继续增强）
- `for_agent`：只返回发给自己的（`to_agent` 或 `to_agents` 包含自己）+ 广播；不传时才返回全量。
- `reader`：阅读游标主体，默认 `agent:<for_agent>` 或 `principal:<uid>`。
- `unread=true`：从上次游标之后读取。
- `after/before`：增量/历史游标。
- `mark_read=true`：推进到本页最新。
- 返回：`messages`, `next_cursor`, `has_more`, `unread_remaining`, `read_cursor`, `newest_cursor`, `order`。

#### `conversation_send` / `conversation_read`（面向聊天 UI 的薄封装）
- 内部复用 `room_post` / `room_read`，对外提供更符合聊天语义的参数与返回。
- 第一阶段可先让前端直接调 REST，MCP 封装放第二阶段。

### 6.2 REST API

- `GET /api/v1/conversations?kind=&project_id=&cursor=&limit=`
- `POST /api/v1/conversations`（创建 DM/群聊，body: `kind`, `member_ids`, `title`, `project_id`）
- `GET /api/v1/conversations/:id/messages?before=&after=&limit=`
- `POST /api/v1/conversations/:id/messages`（body: `body`, `mentions`, `reply_to_id`, `kind`, `to_agent`, `to_agents`, `broadcast`, `attachments`）
- `POST /api/v1/conversations/:id/read`（body: `message_id?`）
- `POST /api/v1/conversations/:id/members` / `DELETE .../members/:member_id`
- `GET /api/v1/agents`（当前已加入的智能体、在线状态、能力、所属项目）
- `GET /api/v1/war-room/activity` / `POST /api/v1/war-room/read`（现有，保持兼容）

统一响应规范：`{data, next_cursor, has_more, unread}`；错误使用现有 `domain.Error` 结构。

### 6.3 实时事件

沿用 SSE channel，新增/扩展事件：
- `conversation.message`：新消息（含 `conversation_id`, `room`, `message_id`, `from`, `mentions`, `to_agents`, `broadcast`）
- `conversation.read`：已读游标变化
- `conversation.member`：成员加入/离开
- `agent.status`：Agent 上下线
- 事件只发给会话成员；未读计数由服务端按成员计算。

### 6.4 Agent 路由与 token 策略

- 定向消息：`to_agent` / `to_agents` 命中才进入该 Agent 的 `room_read(for_agent=...)` 结果与未读计数。
- 广播：`broadcast=true` 或 `to_agent=""` + 空 `to_agents`，所有 Agent 可见。
- `@mention`：触发被 @ Agent 的任务唤醒；未被 @ 的成员不触发执行。
- 默认不传 `for_agent` 时保留全量读取，兼容管理端和旧调用；Agent SDK/提示词强制要求传 `for_agent` + `reader` + `unread=true`。
- `compact=true` 或服务端摘要用于长上下文，原始消息仍可分页回溯。

---

## 7. 界面设计

### 7.1 设计语言：ORCA

- 中性色为主，低饱和强调色；避免大面积高饱和渐变。
- 统一 spacing / radius / shadow / typography token，桌面端与 Web 共用一份 token 定义。
- 信息层级：导航 → 列表 → 内容 → 辅助信息；默认不展示调试字段。
- 密度可调：舒适/紧凑两档；列表支持键盘上下、Enter 打开、Esc 返回。

### 7.2 聊天区：微信式体验

**左侧会话列表**
- 单聊/群聊分组，头像 + 名称 + 最后消息摘要 + 时间 + 未读红点/数字。
- 置顶、免打扰、搜索、未读筛选。
- 群聊头像可组合显示多个 Agent 标识。

**中间消息区**
- 气泡：自己右侧，他人/Agent 左侧；Agent 显示名称、模型/运行状态小标签。
- 时间分隔、未读分隔线、系统消息（入群、任务认领、结果完成）。
- `@` 高亮；任务消息渲染为卡片（状态、执行节点、结果链接、认领按钮）。
- 顶部：会话名称、成员数、搜索、置顶/免打扰、更多。
- 底部：多行输入框、`@` 弹层（只列当前会话已加入 Agent）、附件、发送快捷键。

**右侧信息面板（可折叠）**
- 群成员/Agent 列表与在线状态。
- 共享文件、知识引用、任务列表。
- 群设置：名称、成员管理、绑定项目、默认 Agent。

### 7.3 主工作区：Codex / Claude 风格

- 左侧：项目与目录树、最近会话、知识空间入口。
- 中间：当前会话线程/任务流，支持消息、工具调用、结果、文件变更摘要。
- 右侧/底部：输入框、上下文引用（文档/代码/历史消息）、运行状态。
- 保留桌面端本地能力：本地项目路径、CLI 会话索引、继续会话、打开终端。
- 首页不堆功能卡片，首屏聚焦「继续最近工作 / 新建会话 / 待处理任务」。

### 7.4 桌面端与 Web 同步

- 共享：数据接口、类型定义、设计 token、组件命名、快捷键约定。
- 差异：桌面端保留本地项目/终端/本地索引；Web 端侧重远程访问与轻量聊天。
- 统一改版放在基础与功能完成后，避免两次返工；先以 feature flag 灰度。

---

## 8. 分阶段实施计划

### Phase 0：基线与收口（约 1 周）

**目标**：把当前 V1/V2 能力稳定下来，建立后续迭代基线。

- 盘点现有 `room_*` API、MCP schema、数据库迁移、桌面端与 Web 端功能差异。
- 固化测试基线：`go test ./...`、`npm run typecheck`、`npm run build`、关键 e2e。
- 建立性能基线：万级消息房间列表/读取/未读查询的 P50/P95/P99。
- 定义 ORCA token 与组件清单，输出设计约束文档。
- 给新功能加 feature flag / 灰度开关方案。

**验收**：基线报告、测试全绿、设计 token 文档、回滚步骤明确。

### Phase 1：基础模型与协议（约 2 周）

**目标**：统一会话/成员/消息/已读/收件人模型，先不追求 UI 大改。

- 迁移 `agent_conversations`、`agent_conversation_members`、`agent_profiles`。
- 扩展 `agent_room_messages`：`conversation_id`、`mentions`、附件/知识引用 metadata；兼容旧 `room`。
- 实现 DM/群聊/房间的 CRUD、成员管理、权限校验、RLS 与索引。
- 扩展 `room_post` / `room_read`：多收件人、广播、@ 提及、会话过滤、未读统计。
- 提供 `GET /api/v1/agents`、会话列表/消息分页/已读接口与 SSE 事件。
- 补齐单元/集成测试：多收件人、广播、重复 @、大小写、旧数据回填、并发认领。

**验收**：
- 旧 `room_*` 调用完全兼容；
- 一条消息发给多个 Agent / 广播，各 Agent 只读到相关消息；
- 万级消息会话 keyset 分页 P95 达标；
- `migrations` 可在空库与生产快照上重复验证。

### Phase 2：Agent 台功能（约 2–3 周）

**目标**：把“可以聊天和派活”跑通。

- 单聊：选择 Agent 创建 DM，消息发送、流式/异步回复、历史分页、已读。
- 群聊：创建群、拉人/Agent、@ 弹层、仅被 @ Agent 唤醒、群成员状态。
- 任务流：`dispatch` / `handoff` / `question` / `result` 卡片，认领、完成、失败重试。
- 离线与队列：Agent 不在线时任务排队，上线后按未读游标拉取。
- 知识上下文：消息引用文档/知识块，Agent 回复附来源；会话摘要写入知识库的开关。
- 搜索：会话内搜索 + 全局消息搜索（FTS/ParadeDB）。
- MCP 文档与提示词同步：明确 `for_agent + reader + unread + mark_read` 用法。

**验收**：
- 用户 @ 一个 Agent 能收到任务并回复；
- 多 Agent 群聊中未被 @ 的 Agent 不会收到任务；
- 断线重连后未读与任务不丢；
- Agent 读取 token 相比全量房间读取显著下降（按消息数/字符数度量）。

### Phase 3：UI 统一改版（约 2–3 周）

**目标**：桌面端 + Web 端一起换新壳，但不改变已稳定的数据协议。

- 落地 ORCA 设计 token 与基础组件：按钮、输入、列表、气泡、徽标、弹层、Toast、骨架屏。
- Web 作战室：微信式会话列表 + 消息区 + 右侧信息面板；房间未读、加载更早、已读推进接入新协议。
- 桌面端：主工作区改为 Codex/Claude 风格三栏，保留本地项目/目录/会话索引。
- 统一 `@` 交互、任务卡片、Agent 在线状态、空状态、错误状态。
- 性能：列表虚拟滚动、分页缓存、图片/头像懒加载、首屏骨架。
- 响应式：桌面宽屏、窄窗口、移动 Web 基础可用。

**验收**：
- 桌面端与 Web 视觉一致、核心操作路径一致；
- 首屏不因项目/会话多而卡顿；
- 10k 条消息会话滚动与加载更早流畅；
- 截图对照通过 ORCA 视觉评审。

### Phase 4：加固、灰度与发布（约 1–2 周）

**目标**：可上线、可回滚、可观测。

- 安全：成员权限、跨租户隔离、附件访问、@ 注入、消息长度/频率限制。
- 性能压测：消息写入、读取、未读统计、SSE 广播、深页分页。
- 数据迁移演练：备份 → 迁移 → 回滚 → 再迁移。
- 灰度：feature flag 按租户/用户开启；桌面端分发包与 Web 版本号记录。
- 文档：MCP 工具说明、产品手册、部署 runbook、用户帮助。
- 提交 `beta-fork/main`，部署引擎与 Cloudflare，验证健康与核心接口。

**验收**：发布检查清单全过、生产健康、回滚演练成功、文档齐全。

---

## 9. 测试与验收矩阵

| 层级 | 覆盖 |
|---|---|
| 单元测试 | 收件人解析、@ 解析、游标编码、权限判断、未读计算 |
| 集成测试 | Postgres 迁移、RLS、并发写入、认领、分页、搜索 |
| 协议测试 | MCP `room_post` / `room_read` 兼容旧参数与新增 `to_agents` / `broadcast` |
| UI 测试 | 新建单聊/群聊、@ 弹层、未读红点、加载更早、任务卡片 |
| 性能测试 | 1 万/10 万消息房间、100 个会话、并发 SSE |
| 回归测试 | 旧作战室页面、旧 MCP 客户端、桌面端本地会话 |

关键验收指标：
- 消息列表/读取 P95 < 300ms（生产同口径，1 万级会话）；
- 未读统计 P95 < 500ms；
- 深页分页不使用 OFFSET；
- Agent 默认读取仅包含自己 + 广播，未读计数一致；
- 桌面端与 Web 核心路径截图对照通过。

---

## 10. 风险与应对

| 风险 | 影响 | 应对 |
|---|---|---|
| 旧 `room` 与 `conversation` 双模型分叉 | 数据不一致 | 第一阶段只扩展不拆表；`conversation.room` 兼容映射；逐步迁移 |
| 多 Agent 群聊消息风暴 | token/性能爆炸 | 只唤醒被 @ Agent；广播限流；摘要与 compact；分页游标 |
| 桌面端/Web 同时改版范围过大 | 返工、延期 | 严格按 Phase 0→1→2→3；先协议后 UI；feature flag |
| 本地 Agent 在线状态不稳定 | 任务丢失 | 离线队列 + 未读游标 + 重连补偿 |
| 生产迁移风险 | 服务不可用 | 备份、幂等迁移、灰度、回滚脚本 |
| UI 变成多产品拼贴 | 体验割裂 | ORCA token 统一约束；每阶段做视觉评审 |

---

## 11. 执行节奏

- **每日**：小步提交、测试、更新计划进度；每 10 分钟自动唤醒在平台限制下改为可用周期（见备注）。
- **每周**：一次阶段性验收（功能、性能、截图、部署），确认下一周 backlog。
- **发布**：引擎变更走 `go test` + 迁移 + 健康检查；站点走 typecheck/build/deploy；桌面端走 release 构建与单实例验证。
- **分支**：持续推送 `beta-fork/main`；`origin` 暂不作为发布基线。

> 备注：平台定时任务最短间隔为 1 小时，10 分钟周期需使用本机计划任务或外部调度器；在未确认前不创建不合规 cron。

---

## 12. 近期 Backlog（按优先级）

**P0（先做）**
1. `agent_conversations` / `agent_conversation_members` / `agent_profiles` 迁移与 RLS。
2. `conversation_list/get/messages/read` REST + MCP 薄封装。
3. `room_post` 多收件人/广播/@ mentions 与会话字段兼容。
4. 未读与阅读游标按成员统一；现有 Web 作战室接新接口。
5. 基础测试与性能基线。

**P1（功能）**
1. 单聊创建与 Agent 选择。
2. 群聊成员管理、@ 弹层、仅被 @ 唤醒。
3. 任务卡片（dispatch/handoff/result）与离线队列。
4. 消息搜索、附件、知识引用、会话摘要。
5. Agent 在线状态与 relay 展示。

**P2（UI 统一）**
1. ORCA token 与组件库。
2. Web 微信式聊天界面。
3. 桌面端 Codex/Claude 风格主工作区。
4. 桌面端与 Web 截图对照与性能优化。

---

## 13. Definition of Done

- 数据模型有迁移、索引、RLS、回滚说明；
- 新旧协议均有测试，旧调用不回归；
- 消息路由不依赖标题/正文；
- Agent 只读相关消息且未读准确；
- 桌面端与 Web 核心流程可走通；
- 性能指标在目标范围内并留存前后对照；
- 文档、MCP 说明、产品手册同步；
- 生产部署健康，提交已推送 `beta-fork/main`。

---

## 14. 实施进度（滚动更新）

### 2026-12-23 作战室多收件人 / 显式广播

- 迁移 `0017_room_multi_recipients.sql`：`agent_room_messages.to_agents TEXT[]`（规范收件人数组）+ GIN 索引，并按旧 `to_agent` 回填；`to_agent` 保留为逗号连接的兼容/展示字段，空数组表示广播。
- `room_post`：新增 `to_agents`、`broadcast`；`resolveRoomRecipients` 合并 `to_agent`+`to_agents`、去 `@`、忽略大小写去重，`broadcast=true` 清空收件人；标题/正文不承载路由。
- `room_read`：`for_agent` 只返回发给自己的（`to_agent` 精确 或 `to_agents` 包含）与广播，未读计数同口径；消息项新增 `to_agents`、`broadcast` 字段；`claim_for` 认领同样按收件人数组匹配。
- 网页作战室：`/api/v1/war-room/activity` 返回 `to_agents`/`broadcast`；指令栏支持「＋添加收件人」多选与「广播」开关；消息流、调度看板、Agent 状态均按收件人数组匹配与展示。
- 测试与部署：新增 `war_room_recipients_test.go`；`go test ./...`、站点 `typecheck`/`build` 通过；迁移 0017 及引擎已部署生产（回填核对：非空 `to_agents` 17 条、缺失 0 条），站点已发布。

### 2026-12-23 V2/V3 数据层与 Agent 台基础

- 新增游标分页房间列表 `GET /api/v1/war-room/rooms`（`cursor`/`limit`，返回 `has_more`、`next_cursor`）。
- 迁移 `0018_agent_conversations.sql`：`agent_profiles` / `agent_conversations` / `agent_conversation_members`（含 RLS）；新增 `GET /api/v1/agents`、`GET /api/v1/conversations`、`POST /api/v1/conversations`。
- 已部署生产：迁移 0018 已执行，引擎健康，`/api/engine/api/v1/{agents,conversations,war-room/rooms}` 经站点 Worker 代理可达（未鉴权返回 401）；站点版本 `afcd09bb-1f7d-42e4-8c3a-f4213c8b167f`。
### 2026-12-23 V3 会话消息闭环（引擎 + Agent 台 Web）

- 迁移 `0019_conversation_messages.sql`：`agent_conversations.room` 回填、消息 `kind` 放开 `chat`、补会话成员/房间时间线索引。
- 引擎 `conversations.go` 重写：会话列表 keyset 游标分页（`updated_at,id`，返回最后消息/未读数/成员）；会话详情、消息 `before/after` 分页与未读数、发送消息（`@handle` 定向、不 @ 广播、DM 默认对方，显式 `to_agent/to_agents/broadcast` 优先，@ 仅匹配会话内 Agent 成员）；已读推进（`user:<uid>` 写 `agent_room_read_state`，幂等不回退）；成员增删（软删 `left_at`，DM 不可随意加人/群聊可增删）；`/api/v1/agents` 合并 `agent_profiles`、relay 在线节点与历史发送者。
- 测试：`conversations_test.go` 纯函数单测 + `conversations_live_test.go`（`XINGYU_LIVE_DB_TEST=1`）覆盖建群/幂等 DM、@ 路由、广播、before 分页、未读 3→0、会话列表游标分页、成员增删、跨租户 404 与 DB 路由列核对；`go test ./...` 全绿。
- 站点：新增 Studio 视图 `view=chat`（Agent 台），左侧微信式会话列表（搜索/未读角标/最后消息/加载更多/骨架），右侧线程（分组气泡、@ 高亮、消息类型徽标、路由展示、加载更早保持滚动位置、4s 增量轮询、已读推进），输入框 @Agent 弹层（只唤醒被 @ 的 Agent），新建单聊/群聊弹窗与成员增删。
- 已部署生产：迁移 0019 已执行（`schema_migrations` 最新 `0019_conversation_messages.sql`），引擎已重启健康，`/api/v1/{agents,conversations}` 经 `mcp.zhangwansen.click` 与站点 `/api/engine/*` 返回 401；站点已发布，版本 `9c21038e-b142-4b8c-90db-9264fc8a1d1d`。
- 待闭环：Agent 回传仍走 MCP `room_post/room_read(room=<conversation.room>)`，尚未提供 `conversation_*` MCP 封装与专属 SSE；`broadcast` 暂由空收件人推断；V2 全链路耗时观测与压测报告未补齐，V4/V5 与桌面端统一尚未开始。

### 2026-12-23 V4 知识飞轮入口 + V5 接入规范 + 桌面端统一入口

- V4 沉淀闭环：新增 `POST /api/v1/conversations/{id}/digest`——读取会话最近 500 条消息，生成 Markdown 知识文档（决策/结果置顶 + 完整时间线保留消息 id + 来源会话/房间链），经 `mcp.SanitizeMarkdown` 自动脱敏密钥与内网 IP，写入用户可编辑知识空间（`agent-session`、`conversation-digest` 标签，`legacy_source_*` 溯源）。文档立即进入 `knowledge_search`/`context_pack` 供跨 AI 共享，并可经既有 `publication_preview` → `publication_publish(auto_redact=true)` 一键发布。Agent 台线程头部新增「沉淀为知识」按钮与结果条（显示消息数/决策数/脱敏数，并跳转知识库）。
- V4/V5 证据：`conversations_live_test.go` 扩展用例在本地真实 PG（迁移 0012–0019）验证：群聊消息 → 含伪造密钥的消息 → digest 201 → 文档可读且密钥已被脱敏；`go test ./...` 全绿。
- V5 接入规范：新增 `docs/guides/agent-integration-v1.md`（MCP Streamable HTTP/stdio、PAT scope、成员声明、收件箱循环、派单/回传 kind 约定、知识飞轮/发布、插件接入检查清单）；MCP 新增 core 工具 `conversation_list`（按 `for_agent` 只列出所属会话 id/room/title；`room_read/room_post` 继续作为统一读写实现），总工具面 30、core 8；OpenAPI 补齐 agents/conversations/digest 路由。
- 桌面端统一入口：`desktop/src-tauri/src/main.rs` 新增 `open_studio_view(view)`（白名单 chat/rooms/library/publish，复用配置中的站点基址）；桌面侧边栏新增「Agent 台」「知识库」快捷入口，Ctrl+K 命令面板新增对应动作；`cargo check` 通过、`node --check app.js` 通过。
- 已提交推送 `61f91b5` 并部署生产：engine 重启健康，`/api/v1/conversations/.../digest` 未鉴权 401、`/openapi.json` 已含 digest 路由；站点发布版本 `9ba1d35b-9e27-4db9-a106-76e9483e2a60`，`/studio?view=chat` 200。
- 待继续：V5 多租户/模板市场/更多 CLI 适配；桌面端新二进制需重新打包替换本机常驻进程；V2 压测与全链路耗时看板仍未完成。

### 2026-12-23 MCP 会话收件箱工具补全（Phase 1 / Phase 2）

- 将已有 `handleConversationRead` / `handleConversationSend` 正式注册为 MCP core 工具 `conversation_read`、`conversation_send`：按 `conversation_id`（或 `room`）解析会话，分别薄封装 `room_read` / `room_post`，继承 `for_agent` 收件人过滤、未读游标、`mark_read`、多收件人/广播与任务卡片 kind 语义；Agent 无需切出 core 工具集即可完成「发现 → 增量读取 → 回传结果」闭环。
- 工具面：core 8 → 10，总工具 30 → 32（`compact_test.go` 同步校验 core 必含三个 `conversation_*` 工具、角色 profile 权限与 catalog 计数）；`prompts_resources.go` 与 `docs/guides/agent-integration-v1.md` 已同步。
- 验证：`go test ./...` 全绿（含 MCP 工具面治理与权限测试）。
- 已部署生产（提交 `186d5e1`）：交叉编译 Linux arm64 引擎替换 `/opt/xingyu/xingyu-engine`（旧版备份 `xingyu-engine.bak-mcpconv`），用 `docker compose --env-file .env.prod -f docker-compose.oracle.yml build/up -d engine` 重建重启，`xingyu-engine` healthy；生产 `/mcp?toolset=all` 实测列出 `conversation_list, conversation_read, conversation_send`。

### 2026-12-23 会话消息 SSE 实时事件（Phase 1）

- `POST /api/v1/conversations/{id}/messages` 成功写入后，通过租户级 SSEHub 广播 `conversation.message` 事件（字段：`conversation_id`、`room`、`message_id`、`kind`、`from_agent`、`to_agent`、`to_agents`、`broadcast`、`at`），载荷保持轻量，消息正文与未读仍走 REST 增量拉取。
- 复用既有 `GET /api/v1/events/stream`（PAT 鉴权、25s 心跳、租户隔离）；桌面端/Web 现有 4s 轮询可平替为事件触发刷新。
- 测试：`TestConversationLoopLive` 扩展断言——订阅 SSEHub 后发消息可收到 `conversation.message` 且 `conversation_id`/`message_id` 匹配；本地真实 PG 实跑通过，`go test ./internal/httpapi/... ./internal/mcp/...` 全绿。
- 已提交推送 `4c97542` 并部署生产：arm64 引擎重建重启（旧版备份 `xingyu-engine.bak-sse`），`xingyu-engine` healthy，`/api/v1/agents` 未鉴权返回 401 正常。

### 2026-12-23 会话消息搜索（Phase 2）

- 新增 `GET /api/v1/conversations/{id}/messages/search?q=&before=&limit=`（会话内搜索，校验会话成员）与 `GET /api/v1/conversations/messages/search?q=&before=&limit=`（跨当前用户所属全部会话搜索，返回 `message` + `conversation_id/title/kind`）。
- 两者均为 keyset 游标分页（`has_more`/`next_cursor`，默认 30、上限 100），对 `q` 做 `% _ \` 转义避免通配符注入，自动排除 compacted/retracted 消息；全局搜索按人类成员关系过滤，租户隔离。
- 迁移 `0020_conversation_message_search.sql`：启用 `pg_trgm`，为 `body` 建 GIN trgm 索引及 `(tenant_id, conversation_id, created_at DESC, id DESC)` 复合索引，支撑 10k+ 消息搜索不扫全表。
- 测试：`TestConversationLoopLive` 增加会话内命中、通配符转义为空、全局命中带会话信息、跨租户隔离四项断言；本地真实 PG 迁移并运行通过；`go test ./...` 全绿；OpenAPI 已补齐。
- 已提交推送 `ae2988c` 并部署生产：重建上传 arm64 引擎与 migrator（旧版备份 `.bak-search`），migrator 日志 `migrations completed successfully`，`xingyu-engine` healthy；生产 PAT 实测全局搜索 `q=agy` 返回 1 条命中。

### 2026-12-23 桌面端接入消息搜索与交互修复（Phase 2）

- 桌面 Agent 台会话头部新增「搜索」入口：可切换「本会话 / 全局」，输入防抖 260ms 自动搜索并高亮命中词；结果展示发送者、时间、会话名与消息类型，点击结果跳转对应会话并定位高亮原消息；支持 Enter 触发与 Esc/关闭按钮退出。
- 修复从知识库视图点击左栏会话不切回 Agent 台的问题（先切视图再打开会话）。
- 修复「新建对话」弹窗不支持 Esc 关闭、标题输入框继承胶囊圆角的问题。
- 已通过 `node --check`、桌面 `cargo build --release --offline` 重建并重启实测：本会话搜索「桌面端」命中 1 条且高亮，切全局后命中带「单聊 · agy」来源并正常返回。

### 2026-12-23 Web 作战室接入消息搜索（Phase 2）

- `site/features/islands/chat/api.ts` 新增 `searchConversationMessages` / `searchAllMessages`，统一归一化会话内（平铺消息）与全局（带 `message` 与会话信息）两种返回结构。
- `site/features/islands/chat/index.tsx` 会话头部新增「搜索」按钮：搜索栏支持「本会话 / 全局」切换，260ms 防抖，Esc/关闭退出；结果展示发送者、时间、会话名、消息类型与命中词高亮，点击结果可切换到对应会话并收起搜索；演示模式禁用。
- `chat.css` 追加搜索栏、结果卡片、高亮与激活按钮样式，沿用 Studio ORCA token，支持暗色主题。
- 校验：`npm run typecheck`、`npm run build` 均通过；`wrangler deploy --config wrangler.production.jsonc` 已发布至 `zhangwansen.click`（Version ID `1ecc2790-1094-4384-9017-82022afd0297`）。
### 2026-12-23 任务流卡片生命周期（Phase 2）

- 引擎新增 `POST /api/v1/conversations/{id}/messages/{messageID}/claim|complete|retry`：仅对 `dispatch` / `handoff` / `question` 生效，事务内 `SELECT … FOR UPDATE` 校验状态机（open → claimed → done → open），冲突返回 409，非任务消息返回 400，非成员/跨租户返回 404；写入认领/完成/重试元数据与 `retry_count`，成功广播 SSE `conversation.task` 事件；OpenAPI 已同步。
- 测试：`TestConversationLoopLive` 补充认领、重复认领 409、完成、重试、重复重试 409、普通聊天消息 400 与跨租户 404 断言；`go test ./...` 全绿。
- 桌面端与 Web 作战室任务气泡新增状态徽标（待认领 / 处理中 / 已完成）与「认领 / 完成 / 重试」操作，操作后即时刷新消息。
- 已部署：arm64 引擎重建上传（备份 `xingyu-engine.bak-tasks`），`xingyu-engine` healthy；生产 PAT 实测 `dispatch → claimed → done → open` 全链路成功。站点 `wrangler deploy` 发布（Version ID `2fa54d64-6f9e-405f-8068-9c9abc9afa09`），桌面 release 已重建并重启。

### 2026-12-23 桌面端与 Web 接入 SSE 实时事件（Phase 2 / Phase 3）

- 桌面端：Rust 新增 `studio_sse_start` 命令，后台线程订阅 `/api/v1/events/stream?access_token=...`，解析 SSE 事件并通过 Tauri 事件 `studio-sse` 转发；重连采用代数（generation）防重复订阅；前端监听 `conversation.message` / `conversation.task` / `war_room.*`，命中当前会话时增量刷新消息并刷新会话列表；4 秒轮询降级为 30 秒兜底。
- Web 作战室：聊天岛新增 EventSource 订阅 `/api/engine/api/v1/events/stream`，收到会话事件后立即增量拉取并刷新会话列表；4 秒轮询改为 30 秒兜底（会话列表保持 15 秒兜底）。
- 校验：桌面 `node --check`、`cargo build --release --offline` 通过并重启，空闲 8 秒仍保持 1 条长连接（SSE）；站点 `npm run typecheck`、`npm run build` 通过，已 `wrangler deploy` 发布（Version ID `c178adcc-f704-4e2a-9ce5-1e1da2f6d7d1`）。

### 2026-12-23 会话发送频率限制（Phase 4 安全加固）

- 引擎 `Router` 新增 `convPostLimiter`（`security.RateLimiter`，120 次/分钟，按 tenant+actor 令牌桶）；`POST /api/v1/conversations/{id}/messages` 超限返回 `429 RATE_LIMITED`「发送过于频繁，请稍后再试」（在 writer 校验后、解析正文前拦截）。
- 测试：`TestConversationLoopLive` 追加限流断言（把限流器重置为 2 RPM，两次发送成功、第三次 429）；本地真实 PG 通过，`go test ./...` 全绿。
- 生产：交叉编译 arm64 引擎替换 `/opt/xingyu/xingyu-engine`（备份 `.bak-ratelimit`）并重建 `xingyu-engine` 容器，健康检查通过。

### 2026-12-23 会话重命名（Phase 2 / Phase 3）

- 引擎：新增 `PATCH /api/v1/conversations/{id}`（`renameConversation`），要求 writer profile 且为会话成员；标题 trim 后非空、最多 80 个字符；更新 `agent_conversations.title`（不改变会话排序）并广播 SSE `conversation.updated`（`conversation_id`、`title`）。`router.go`、`openapi.go` 同步。
- 测试：`TestConversationLoopLive` 追加重命名断言（200 且标题去除首尾空格、空标题 400、超长 400、跨租户 404）；本地 live 与 `go test ./...` 全绿。
- 桌面端：侧栏会话行支持点击 ✎ 行内重命名（Enter 保存、Esc 取消，失焦保存）；SSE 收到 `conversation.updated` 时同步当前会话标题并刷新列表。
- Web 作战室：`renameConversation` API；会话列表标题支持双击行内重命名；SSE 响应 `conversation.updated` 刷新列表。
- 部署：arm64 引擎更新（备份 `.bak-rename`）并健康；桌面 release 重建重启；站点 `npm run build` 通过并发布（Version ID `e57fc90e-8a08-4969-ae16-310fd14629b1`）。

### 2026-12-23 会话删除（软删除，Phase 2 / Phase 3）

- 迁移 `0021_conversation_soft_delete.sql`：`agent_conversations.deleted_at TIMESTAMPTZ` 与活跃索引 `idx_agent_conversations_active (tenant_id, updated_at DESC, id DESC) WHERE deleted_at IS NULL`，附回滚说明。
- 引擎：新增 `DELETE /api/v1/conversations/{id}`（`deleteConversation`），要求 writer profile + 会话成员且为创建者（`created_by`，旧数据为 NULL 时放行）；更新 `deleted_at` 并写 `metadata.deleted_by`，广播 SSE `conversation.deleted`。列表、成员校验（从而所有消息/任务/成员/沉淀接口）和全局搜索均过滤 `deleted_at IS NULL`。
- 测试：`TestConversationLoopLive` 追加软删除断言（DELETE 200、后续 GET/消息发送 404、列表不含、全局搜索不含、重复 DELETE 404）；本地 live 与 `go test ./...` 全绿。
- 桌面端：会话行新增 × 删除按钮（带确认框），删除当前会话后清空工作区；SSE 收到 `conversation.deleted` 时若为当前会话则回到空状态并刷新列表。
- Web 作战室：`deleteConversation` API，会话行悬停显示 × 删除按钮并确认；SSE 事件同步清理当前会话。
- 部署：arm64 引擎与 migrator 更新（备份 `.bak-delete`），生产迁移日志 `migrations completed successfully`，`xingyu-engine` healthy；桌面 release 重建重启；站点发布 Version ID `9dbdd1ae-853e-4774-a753-d4da6e513d4a`。

### 2026-12-23 断线重连后的未读补偿（Phase 2）

- 桌面端：SSE 回调识别 `connected` 事件（服务端每次建连/重连都会下发），触发会话列表与本会话消息的即时补偿刷新，避免断线期间漏消息。
- Web 作战室：`EventSource` 增加 `connected` 事件监听，重连后刷新会话列表并调用 `syncLatest` 增量补齐当前会话消息与未读游标。
- 校验：生产 SSE 实测返回 `event: connected` 载荷；桌面 `node --check`、`cargo build --release --offline` 通过并重启；站点 `npm run typecheck`、`npm run build` 通过并发布（Version ID `7ad8c278-1485-412b-b50c-7e26427e66af`）。

### 2026-12-23 Phase 0 性能基线（万级消息会话）

- 新增 `engine/internal/httpapi/conversations_perf_live_test.go`（`XINGYU_LIVE_DB_TEST=1` 启用）：单会话 10,000 条消息、n=40 端到端 HTTP 采样，覆盖会话列表/未读、最新 80 条、深页 keyset `before`、已读后列表。
- 本地 PostgreSQL 基线：会话列表 P95 14.3ms、最新消息 P95 15.5ms、深页消息 P95 14.3ms、已读后列表 P95 13.8ms，P99 均 ≤16.1ms，远低于计划阈值（列表 300ms / 未读 500ms）。报告见 `docs/performance/2026-12-23-conversation-baseline.md`。
- 复现：`$env:XINGYU_LIVE_DB_TEST="1"; go test ./internal/httpapi -run TestConversationPerfLive -count=1 -v`（配合本地 DATABASE_*_URL）。全量 `go test ./...` 通过。

### 2026-12-23 任务列表接口（Phase 2）

- 新增 `GET /api/v1/conversations/{id}/tasks?status=open|claimed|done`：仅成员可读，返回会话内 `dispatch/handoff/question` 任务卡片（最新优先，上限 200），非法 status 返回 400。路由与 OpenAPI 同步。
- 验证：性能/实库测试补充空列表、open=1、done=0、非法状态 400 断言；本地 live 与 `go test ./...` 通过。
- 生产部署：arm64 引擎更新并 healthy；补跑 migrator 发现生产此前仅到 `0020`，本次实际应用 `0021_conversation_soft_delete.sql`，会话列表与任务接口实测 200（生产 open 任务 1 条）。

### 2026-12-23 MCP 过滤已删除会话

- `internal/mcp/conversations.go`：`conversation_list` 与 `resolveConversationRoom`（供 `conversation_read`/`conversation_send`）增加 `deleted_at IS NULL` 条件，避免 Agent 通过 MCP 继续发现或读写已软删除的会话。
- 测试：`go test ./internal/mcp ./internal/httpapi` 通过；arm64 引擎已部署（备份 `.bak-mcpdel`）。

### 2026-12-23 @ 提及防注入（Phase 4 安全加固）

- `internal/httpapi/conversations.go`：新增 `restrictMentionsToMembers`，将请求 `mentions` 与正文提取的 `@handle` 合并后，仅保留当前会话 active agent 成员并返回成员规范 ID（大小写不敏感、去重）；未知/非成员提及不再参与收件人路由。
- 测试：新增 `TestRestrictMentionsToMembers`，`go test ./...` 全绿；arm64 引擎已重建并强制重建容器（备份 `.bak-mention`），容器 healthy。

### 2026-12-23 桌面端任务列表视图（Phase 2 / Phase 3）

- 桌面会话头部新增「任务」按钮与任务面板：调用 `GET /conversations/{id}/tasks`，支持 全部/待认领/处理中/已完成 筛选，展示任务卡片正文、收件人、状态，并可直接执行认领/完成/重试（动作后同步刷新消息与列表）。
- 与消息搜索面板互斥，切换会话自动关闭；`node --check` 通过，`cargo build --release --offline` 成功并重启本机客户端。

### 2026-12-23 Web 作战室任务列表视图（Phase 2 / Phase 3）

- `site/features/islands/chat/api.ts`：新增 `listConversationTasks` 调用 `GET /conversations/{id}/tasks`。
- `index.tsx`：会话头部新增「任务」按钮与任务面板，与搜索互斥、切换会话自动关闭；支持 全部/待认领/处理中/已完成 筛选，展示收件人/时间/类型/正文/状态，可直接认领、完成、重试并在筛选下同步更新。
- 验证：`npm run typecheck`、`npm run build` 通过；`wrangler deploy` 成功，Version ID `bc4eba64-c6db-40d1-825c-d30fc67068f5`。

### 2026-12-23 Phase 0 设计约束与灰度约定

- 新增 `docs/design/2026-12-23-orca-design-constraints.md`：固化桌面端与 Web 端 ORCA token 对照表、双端组件清单约束与 feature flag 灰度/回滚约定。
- 明确了按钮/输入/列表/气泡/徽标/任务卡片/弹层/Toast/空状态的双端对应类名与尺寸规范，后续 Phase 3 页面改动以此为评审基线。

### 2026-12-23 MCP 任务流工具（Phase 2 离线队列）

- 新增 `conversation_task`（rooms 扩展工具集，writer）：`action=list` 按会话列出 dispatch/handoff/question 任务卡，支持 `status` 与 `for_agent` 过滤（收件人含该 agent、被 @ 或广播）；`claim`/`complete`/`retry` 按 `message_id` 行锁推进 open→claimed→done→open，冲突返回 409，并广播 `conversation.task` SSE。
- 更新 MCP 工具面测试与产品手册（总计 33 个工具，core 仍为 10 个；`rooms` 增加 `conversation_task`）。
- 验证：`go test ./...` 全绿；arm64 引擎重建部署（备份 `.bak-mcptask`），生产 MCP `tools/list?toolset=rooms` 返回 `conversation_task`，对现有会话只读 list 正确返回 open 任务 `01a29f24-0a25-72f9-9ea8-250233c0d769`。

### 2026-12-23 服务端 Feature Flag 与灰度快照（Phase 0 / Phase 4）

- 引擎 `config.Config` 新增 `FeatureFlags`（`XINGYU_FEATURES` CSV，默认六个开关全开，`none` 可全关）；`cmd/xingyu-engine` 将开关快照注入 `httpapi.Services.Features`。
- 新增 `httpapi/features.go`：`featureOn`/`requireFeature` 统一判定，关闭时返回 `404 NOT_FOUND (feature disabled: <name>)`；门禁覆盖既有六项：`conv_tasks`（任务列表与认领/完成/重试）、`conv_search`、`conv_sse`（事件流，客户端仍有轮询兜底）、`conv_rename`、`conv_delete`、`conv_mention_guard`（关闭时跳过 @ 提及成员过滤）。
- 新增认证接口 `GET /api/v1/features` 返回当前生效快照，供双端隐藏不可用入口；OpenAPI 同步。
- 测试：新增 `features_test.go` 与 `config_test.go`，覆盖默认全开、关闭门禁 404、快照接口与 env 解析；`go test ./...` 全绿。
- 部署：arm64 引擎重建并强制重建容器（备份 `.bak-flags`），生产 `/api/v1/features` 实测六项均为 `true`。

### 2026-12-23 会话并发写入 / 读取 / SSE 广播压测（Phase 4）

- 新增 `engine/internal/httpapi/conversations_stress_live_test.go`（`XINGYU_LIVE_DB_TEST=1`）：单会话 10 并发写协程 × 10 条消息，同时 4 个读协程请求最新 50 条，并通过 `GET /api/v1/events/stream` 订阅 SSE 校验 `conversation.message` 事件送达与最终持久化。
- 本地 PG 实测：并发写入 P50 35.8 / P95 101.0 / P99 114.3ms（100/100 成功）；写负载下并发读取 P50 22.6 / P95 90.1 / P99 132.0ms（54 次全部 200）；SSE 100/100 事件在 512ms 窗口内送达。报告见 `docs/performance/2026-12-23-conversation-stress.md`。
- 加固：`events.SSEHub.Subscribe` 每订阅者缓冲由 32 提升至 128，降低突发广播丢事件概率；`go test ./...` 全绿。
- 部署：arm64 引擎重建并强制重建容器（备份 `.bak-ssebuf`），生产会话列表接口 200。

### 2026-12-23 迁移回滚演练（Phase 4）

- 在本地临时库 `xingyu_drill` 完成「pg_dump 备份 → pg_restore 恢复 → 按 0021 回滚说明删索引/列并清理 schema_migrations → `xingyu-engine migrate` 再迁移」全流程演练：恢复后 21 条迁移记录，回滚后 `0021` 记录与 `deleted_at` 列消失，再迁移输出 `applied migration 0021_conversation_soft_delete.sql` 且列与活跃索引恢复。演练后已清理临时库与备份文件。
- 新增 `docs/runbooks/2026-12-23-migration-rollback-drill.md`，记录演练步骤、生产发布前检查清单与 schema 回滚顺序/风险。
- 只读核对生产 `schema_migrations` 最新三条为 `0021`、`0020`、`0019`；本轮不改生产。

### 2026-12-23 双端 UI 读取 Feature Flag 快照（Phase 0 / Phase 4）

- 桌面端 `desktop/ui/app.js`：进入 Agent 台先拉取 `GET /api/v1/features`，按开关隐藏不可用入口——`conv_tasks` 隐藏「任务」并关闭任务面板、`conv_search` 隐藏「搜索」并关闭搜索面板、`conv_rename`/`conv_delete` 隐藏会话重命名与删除按钮并在处理函数内再次拦截、`conv_sse` 关闭时不建立 SSE 并提速轮询兜底（8s）。接口不可用时保持全部开启（兼容旧引擎）。
- Web 端 `site/features/islands/chat/api.ts` 新增 `getFeatures`/`FeatureFlags`；`index.tsx` 初始化拉取快照并按同样六项中的五项控制任务、搜索、重命名、删除与 SSE/轮询（SSE 关闭时 8s 兜底），不可用时默认全开。
- 验证：桌面端 `node --check desktop/ui/app.js` 通过，`cargo build --release --offline` 成功并重启客户端；Web `npm run typecheck`、`npm run build` 通过，`wrangler deploy` 成功（Version ID `81a1026a-e9ac-4f73-abc3-43f974a5ef9a`）；生产 `/api/v1/features` 六项均为 `true`。

### 2026-12-23 会话自动沉淀开关（Phase 2 知识上下文）

- 引擎：`conversations.go` 的会话响应新增 `auto_digest`（来自 `metadata.auto_digest`）；`PATCH /api/v1/conversations/{id}` 支持只传 `auto_digest` 或 `title`（空 body 返回 400）；开启后发送 `result` / `decision` 消息会在同请求内自动沉淀并返回 `digest` 字段，失败仅记录 WARN 不影响发消息。
- `digest.go` 抽为可复用的 `createConversationDigest`；同一会话重复沉淀会更新已有 `xingyu-conversation` 文档（按 `legacy_source_system/legacy_source_id` 查找）而不是新建，避免违反唯一约束并减少重复文档。
- 双端 UI：桌面端会话头部新增「自动沉淀：开/关」按钮；Web 端新增同名按钮并调用 `setConversationAutoDigest`，均立即刷新当前会话状态并提示。
- 测试：`TestConversationLoopLive` 扩展覆盖开关开启→`result` 消息自动返回 `digest.document_id`→关闭→`decision` 不再自动沉淀→空 PATCH 400；`go test ./...` 全绿。
- 部署：arm64 引擎重建部署（备份 `.bak-autodigest`）且 healthy，生产会话 GET 返回 `auto_digest:false`；Web 发布 Version ID `7a5d8a2f-9f6e-493a-9dc4-4c0017a3ac82`；桌面 release 重建并重启。

### 2026-12-23 消息引用与来源（Phase 2 知识上下文）

- REST `POST /api/v1/conversations/{id}/messages` 新增可选 `references` / `sources` 字符串数组（文档 id、知识块指针、URL 等），写入消息 `metadata` 并在消息列表、会话沉淀与响应中回显；每项最长 300 字符、最多 20 项、自动去重，超限返回 400。
- MCP `room_post` / `conversation_send` 同步接受 `references` / `sources`，写入同一 metadata 字段。
- 会话沉淀（手动与 `auto_digest`）的时间线条目附带「引用：… · 来源：…」，方便从知识文档回溯原始引用。
- 测试：`TestConversationLoopLive` 新增引用/来源归一化、持久化回读与超过 20 项返回 400 的断言；`go test ./...` 全绿。
- 部署：arm64 引擎重建部署（备份 `.bak-cite`）并重启容器。

### 2026-12-23 Feature Flag 按租户/用户覆盖（Phase 4 灰度）

- 新增迁移 `0022_feature_flag_overrides.sql`：`feature_flag_overrides` 表按 `(tenant_id, subject_type, subject_id, feature)` 存储覆盖值，带租户 RLS 与 app/worker 授权。
- 解析优先级改为：进程 `XINGYU_FEATURES` 快照 < 租户覆盖 < 用户覆盖；`GET /api/v1/features` 返回调用者实际生效值，`requireFeature` / mention guard 均按请求身份实时判断。
- 新增 `PUT /api/v1/features/{name}`（admin scope）写入租户或用户覆盖，`DELETE /api/v1/features/{name}?subject_type=&subject_id=` 移除覆盖回落下一级；OpenAPI 已同步。
- 测试：`features_test.go` 覆盖非 admin 403 与未知 flag 400；`TestConversationLoopLive` 覆盖租户关闭→搜索 404→用户覆盖开启→删除用户回落到租户→删除租户恢复快照；`go test ./...` 全绿。
- 部署：生产已应用迁移 `0022`，arm64 引擎重建部署（备份 `.bak-overrides`）并重启。

### 2026-12-23 双端消息引用与来源展示（Phase 3/4 UI）

- 桌面端 `desktop/ui/app.js` 消息气泡下方新增引用/来源标签行（`chat-cites`），超长自动省略并悬浮显示全文；`style.css` 增加对应样式。
- Web 端 `site/features/islands/chat/api.ts` 的 `ChatMessage` 补齐 `references` / `sources`，`index.tsx` 在气泡下方按「引用 / 来源」两行渲染省略标签，`chat.css` 新增 `xm-cites` 样式。
- 验证：`node --check desktop/ui/app.js` 通过，站点 `npm run typecheck` / `npm run build` 通过并部署（Version ID `00425119-d92b-4e4b-b4ac-d1c5ab7ce3f8`），桌面 release 重建并重启。

### 2026-12-23 MCP `conversation_task` 接入 Feature Flag（Phase 4 收尾）

- `mcp.Server` 新增 `SetFeatures` 进程快照与 `featureEnabled` 解析（快照 < 租户覆盖 < 用户覆盖，复用 `feature_flag_overrides`），`cmd/xingyu-engine/main.go` 注入与 REST 相同的开关集合。
- `conv_tasks` 关闭时：`tools/list` 在 rooms toolset 中隐藏 `conversation_task`，直接 `tools/call` 返回 404 `feature disabled: conv_tasks`。
- 新增 `internal/mcp/features_test.go` 覆盖快照 nil 全开、关闭隐藏与调用拒绝、开启恢复；`go test ./...` 全绿。
- 已重建 arm64 引擎并部署（备份 `.bak-mcpflag`），生产 MCP `tools/list?toolset=rooms` 正常返回 `conversation_task`。

### 2026-12-23 Web 作战室移动端基础可用（Phase 3 响应式）

- `site/features/islands/chat/index.tsx` 新增 `mobileThread` 视图状态：窄屏选中会话进入消息线程，标题栏提供返回会话列表按钮；桌面布局不受影响。
- `chat.css` 新增 ≤640px 断点：列表/线程单列切换、全高 `100dvh` 布局、输入框 16px 防 iOS 缩放、操作按钮换行与紧凑内边距、引用标签限宽。
- 验证：`npm run typecheck` / `npm run build` 通过并部署（Version ID `520989fb-e510-4680-acdb-0ed7d0f16a19`）。

### 2026-12-23 附件访问安全加固（Phase 4 加固）

- `storage.Service.WriteAndFinalize` 增加上传者校验：非 `uploaded_by` 且非 admin 将无法抢占/完成他人在同租户内的 pending 上传会话，返回 403 `FORBIDDEN_ACL`。
- 新增 `storage.Service.BlobAccess`：返回 blob 上传者及仍在生效、引用该 blob 的文档所属空间列表。
- `GET /api/v1/blobs/{id}` 已认证读取改为经 `authorizeBlobRead` 鉴权：仅上传者本人、admin，或对某个引用该 blob 的活跃文档所在空间具备 `viewer` 权限的成员可读；其他同租户用户统一返回 404，不再仅凭租户隔离即可枚举读取；公开发布快照的匿名读取路径保持原有白名单与撤回即时失效逻辑。
- 新增 live 测试 `TestBlobAccessHardeningLive` 覆盖：同租户跨用户 finalize 被拒、未引用 blob 仅上传者可读、跨租户/匿名拒绝、空间 `viewer` 授权后引用 blob 可读、引用文档撤回后读者权限即时失效而上传者仍可读。
- 验证：`go test ./...` 全绿；live 测试通过；已交叉编译 arm64 并部署生产 `xingyu-engine`（备份 `.bak-blobacl`，容器 healthy，六个 feature flag 全 true）。

### 2026-12-23 MCP 工具说明、产品手册与部署 Runbook 完善（Phase 4 文档）

- MCP 工具面：`room_post` 与 `conversation_send` 的输入 schema 补齐 `references`/`sources` 引用字段并在描述中说明上限（≤20 条、单条 ≤300 字符、自动去重），与后端能力对齐。
- `xingyu://guide/product-manual` 新增「Agent Desk & Conversations」章节，覆盖 DM/群聊与 @ 提及、任务卡片与 `conversation_task`、引用来源、digest/auto_digest、SSE 事件与重连补偿、Feature Flag 覆盖接口、附件访问边界。
- 新增 `docs/guides/2026-12-23-agent-desk-guide.md` 用户使用指南，以及 `docs/runbooks/2026-12-23-agent-desk-deploy-verification.md` 生产部署/验证/回滚 Runbook。
- 验证：`go test ./...` 全绿；arm64 引擎已部署生产（备份 `.bak-mcpdocs`），容器 healthy，生产 MCP `resources/read` 已返回更新后的产品手册。

### 2026-12-23 桌面端窄窗口适配与 Agent 台路由文档修正（Phase 3 响应式）

- 桌面端：侧边栏折叠断点由 840px 调整为 720px（低于窗口 `minWidth: 840`），避免窗口缩到最小宽度时 66px 侧栏挤坏「最近会话」列表；新增 ≤900px 下 Agent 台标题栏换行、消息气泡 92% 宽度、输入区/搜索区/引用标签紧凑间距；会话名称支持弹性省略。
- 文档：修正 Agent 台使用指南与部署 Runbook 中的 Web 路径为实际可访问的 `/studio?view=chat`（`?demo=1` 免登录演示），已实测生产 `/studio?view=chat` 与 `?demo=1` 均返回 200。
- 验证：`node --check desktop/ui/app.js` 通过；`cargo build --release --offline` 通过；重启 `xingyu-node` 后将窗口缩至 840×760 截图确认侧栏会话列表、消息线程与操作按钮布局正常，随后恢复窗口尺寸。

### 2026-12-23 桌面端 Agent 台「加载更早」与长消息列表渲染隔离（Phase 3 性能/分页）

- 桌面端 `desktop/ui/app.js`：Agent 台会话消息补齐游标分页状态（`messagesConvId / msgHasMore / msgCursor / msgOlderLoading`）；`loadMessages` 静默刷新改为按 ID 合并最新 80 条并更新任务状态，不再覆盖已加载的旧历史或重置滚动位置；新增「↑ 加载更早的消息」按钮与 `loadOlderChatMessages()`（`before` 游标 + 滚动锚点保持）；发送消息后保留已加载历史。
- 长列表渲染：桌面 `.chat-msg` 与 Web `.xm-msg-row` 增加 `content-visibility: auto` + `contain-intrinsic-size`，让长会话仅渲染可视区域附近消息，降低 10k 条历史滚动成本。
- 验证：`node --check desktop/ui/app.js`、Web `npm run typecheck` 与 `npm run build` 通过；生产接口 `GET /api/v1/conversations/{id}/messages?limit=1` 返回 `has_more=true` 与 `next_cursor`，使用 `before` 翻页返回更早一条且 `has_more=false`；Web Worker 已部署（Version ID `baa1dd99-76d6-467d-be91-58f641cd725b`），桌面 release 已重建并重启，`/studio?view=chat&demo=1` 返回 200。

### 2026-12-23 桌面端 Agent 台首屏骨架屏（Phase 3 首屏体验）

- 桌面端 `desktop/ui/app.js`：会话列表首次加载显示 5 行骨架占位（带 `aria-busy`）；切换到尚未缓存的消息会话时先渲染 4 行左右交替的消息气泡骨架，并加入 `msgSeq` 请求序号防竞态，避免快速切换会话时旧响应覆盖或骨架悬空；加载失败时按是否静默刷新决定是否展示错误。
- `desktop/ui/style.css`：新增 `.side-conv-skel`、`.chat-skel`、`.chat-msg-skel` 等骨架样式，复用 `blink` 呼吸动画，并在 `prefers-reduced-motion` 下关闭动画。
- 验证：`node --check desktop/ui/app.js`、`cargo build --release --offline` 通过；桌面端已重启，窗口正常加载会话列表，无布局回归。

### 2026-12-23 桌面端侧栏会话列表游标分页与刷新合并（Phase 3 性能/分页）

- 桌面端 `desktop/ui/app.js`：会话列表改为 `limit=30` 游标分页，新增 `convCursor / convHasMore / convMoreLoading / convSeq`；首屏或静默刷新拉取第一页后按 ID 合并，保留已加载的旧分页会话，不清空历史；新增「加载更多会话」按钮与 `loadOlderConversations()`，按 `cursor` 追加去重，并用请求序号防止刷新与翻页竞态。
- `desktop/ui/style.css`：新增 `.side-conv-more` 按钮样式与禁用态。
- 验证：`node --check desktop/ui/app.js`、`cargo build --release --offline` 通过；生产 `GET /api/v1/conversations?limit=1` 返回标准 `data / has_more / next_cursor` 结构；桌面端已重启并正常加载侧栏会话列表。

### 2026-12-23 Agent 定向读取 Token 节省测量（Phase 2 验收）

- 新增 `engine/internal/mcp/conversations_token_live_test.go`（`XINGYU_LIVE_DB_TEST=1` 时运行）：在 10 Agent 群聊中构造 112 条消息（100 条发给其他 Agent、8 条定向 `agy`、4 条广播），对比全量房间读取与 `conversation_read(for_agent=agy)` 第一页响应。
- 实测：全量读取 50 条 / 8,538 字符 / 约 7,610 token；定向读取 12 条 / 2,040 字符 / 约 1,644 token；消息数 -76%、估算 token 约 -78%。
- 报告：`docs/performance/2026-12-23-agent-token-savings.md`（含复现命令与本地合成场景边界）。

### 2026-12-23 双端会话消息列表分页缓存（Phase 3 性能/分页缓存）

- 桌面端 `desktop/ui/app.js`：`ws` 新增按会话的 LRU 消息缓存 `msgCache`（最多保留 8 个会话，含消息列表、`msgCursor`、`msgHasMore`）。切换回已访问会话时立即恢复历史与分页状态并渲染，不再显示骨架屏，再静默拉取最新 80 条按 ID 合并；发送、加载更早、静默刷新后同步写回缓存；会话删除（本地删除与 SSE `conversation.deleted`）同步清理对应缓存。
- Web 端 `site/features/islands/chat/index.tsx`：`msgCacheRef` 缓存每个会话的消息与分页游标，状态变化时自动同步；`selectConversation` 命中缓存时先恢复消息与「加载更早」状态，再拉取最新 60 条增量合并（保留已加载旧历史与游标），无缓存才显示加载态；删除会话与 SSE 删除事件同步清理缓存。
- 验证：`node --check desktop/ui/app.js`、`cargo build --release --offline` 通过并重启桌面客户端；Web `npm run typecheck`、`npm run build`、`wrangler deploy` 通过，Version ID `e6d11911-f39e-454e-a27c-ad22e313b7b1`，生产 `/studio?view=chat` 返回 200。

### 2026-12-23 按路由模板的 HTTP 耗时与状态观测（V2 全链路耗时观测 / Phase 4 可观测）

- 引擎 `internal/httpapi/middleware.go`：新增 `Metrics.ObserveRoute(method, pattern, status, duration)`，使用 Go 1.22 ServeMux 匹配到的路由模板（去掉 `METHOD` 前缀、未匹配统一归为 `unmatched`，最多 300 条）记录低基数耗时直方图与状态类别计数，避免把真实路径中的会话 id 带入标签。
- `/metrics` 新增 `xingyu_http_route_requests_total{method,route,class}` 与 `xingyu_http_route_duration_ms_{bucket,sum,count}{method,route}`，沿用 10/50/250/1000/+Inf 毫秒分桶；`Router.ServeHTTP` 在既有全局指标之外同步记录路由级指标。
- 测试：新增 `middleware_metrics_test.go` 覆盖分桶累计、状态分类、`unmatched` 归并，以及经 `http.ServeMux` 匹配后真实路径被归一化为 `/api/v1/conversations/{id}/messages`；`go test ./...` 全绿。
- 部署与验证：arm64 引擎重建部署（备份 `.bak-route`），容器 healthy；生产通过容器内 `127.0.0.1:8080/metrics` 校验（外部经代理仍返回 404 防止枚举），带 PAT 请求生产会话列表后 `GET /api/v1/conversations` 的 2xx 计数递增到 2。

### 2026-12-23 组织内其他成员 Agent 名册与双端范围视图（用户反馈：不只自己的智能体）

- 引擎 `GET /api/v1/agents`：新增归属字段 `owner_principal_id`、`owner_name` 与范围字段 `scope=mine|org`；合并本租户内 `agent_profiles`、共享 relay 节点与历史发送者。工作区可见（`visibility=workspace`）的同组织其他成员 Agent 全部返回，`private` 仅归属人自己可见；新增 `?scope=all|mine|org` 过滤与响应 `counts {mine,org}`，非法 scope 返回 400，租户隔离保持不变。
- 单测/live 测试：`conversations_live_test.go` 覆盖本组织同事的 workspace/private 档案、无归属共享档案与 relay 节点，验证同事 Agent 出现在 `scope=org` 且带 `owner_name`、私有 Agent 不泄漏、`scope=mine` 仅返回本人、非法 scope 400、其他租户不可见。`go test ./...` 全绿。
- 桌面端：Agent 台空态新增「全部 / 我的 Agent / 组织内其他 Agent」范围标签与分组计数，卡片展示「我的 / 组织 · 归属人 / 组织共享」；新对话选择器同步展示 Agent 归属范围。
- Web 端：新建会话弹窗新增范围筛选（全部 / 我的 / 组织内其他）与归属说明，添加成员下拉同步标注归属；`api.ts` 扩展 `AgentProfile` 字段。
- 部署验证：arm64 引擎重建部署（备份 `.bak-orgagents`），容器 healthy；生产 `GET /api/v1/agents` 返回 16 个组织共享 Agent（`counts.mine=0, counts.org=16`），`?scope=org` 同样 16 个。桌面 release 重建并重启；Web 已部署，Version ID `434470a9-a19c-41e4-9793-210415f4f0c1`。

### 2026-12-23 Agent 档案注册、更新与停用 API（Phase 0/1 基础协议）

- 引擎 `POST /api/v1/agents`：登录用户登记自己的 Agent 档案（`handle` 规范化小写并校验 1–32 位、`display_name`、`avatar_url`、`runtime_kind=cli|remote|relay`、`capabilities` ≤4KB、`visibility=private|workspace`）；重复 handle 返回 409，非法参数 400。
- 引擎 `PATCH /api/v1/agents/{handle}`：仅归属人可修改展示名、头像、运行时、能力、可见性与状态，非归属人返回 403；`DELETE /api/v1/agents/{handle}` 仅归属人可停用（软禁用，不再出现在名册）。
- 测试：`TestConversationLoopLive` 增加注册、重复冲突、非法参数、同事可见但不可修改、切换私有后对同事隐藏、归属人停用后名册移除等断言；live 与 `go test ./...` 全绿。

### 2026-12-23 桌面端群聊管理面板（成员增删 / 群名称）

- 桌面端 Agent 台新增 `chatMembersPane`：群聊显示「群聊管理」，包含群名称编辑（复用 `conv_rename` 门禁与 PATCH 接口）、成员列表（归属范围、在线状态、群主标记）以及添加入口（组织内可发现的 Agent，显示「我的 / 组织 · 归属人 / 组织共享」）与移出入口（带头像、在线状态与确认提示）；单聊显示「单聊成员」并说明成员固定。
- 成员添加/移出复用 `POST /conversations/{id}/members` 与 `DELETE /conversations/{id}/members/{handle}?type=agent`，操作后重新拉取会话详情并同步侧栏与头部；群聊管理、任务面板、消息搜索三者互斥切换。
- 验证：`node --check desktop/ui/app.js`、`cargo build --release --offline` 通过并重启桌面端。

### 2026-12-23 群公告（元数据 + 双端展示与编辑）

- 引擎：`PATCH /api/v1/conversations/{id}` 在 `title`、`auto_digest` 之外新增 `announcement`（trim 后 ≤1000 rune，空字符串清空），写入 `agent_conversations.metadata.announcement`；会话列表/详情响应新增 `announcement` 字段，SSE `conversation.updated` 同步广播。无需新迁移。
- 测试：`TestConversationLoopLive` 覆盖设置公告、GET 回读、超长 400、清空返回空串；live 与 `go test ./...` 全绿。
- 桌面端：群聊顶部新增公告条（含「编辑」入口），群聊管理面板新增「群公告」多行编辑与保存/清空；`conversation.updated` SSE 实时刷新标题与公告。
- Web 端：群聊头部新增「群公告」按钮与内联编辑区，消息区顶部展示公告条，`api.ts` 新增 `setConversationAnnouncement`。
- 部署验证：arm64 引擎重建部署（备份 `.bak-announce`），容器 healthy；桌面 release 重建并重启；Web 部署 Version ID `78c5fa60-1fe2-4994-9e87-d7dcc0a63e6d`，`/studio?view=chat` 返回 200。

### 2026-12-23 消息撤回（发送者/群主权限 + 双端墓碑展示）

- 引擎：新增 `POST /api/v1/conversations/{id}/messages/{messageID}/retract`（复用 `conv_delete` 门禁与 writer 权限），发送者可撤回自己的消息，群主可撤回群内任意消息，其他成员 403；消息以 `metadata.retracted=true` 墓碑保留，重复撤回幂等，不存在的消息返回 404；搜索与未读/最后消息自动排除撤回消息，SSE 广播 `conversation.message` 携带 `retracted:true`。
- 测试：`TestConversationLoopLive` 覆盖群主撤回他人消息、成员撤回群主消息 403、本人撤回、幂等重复、404、消息列表 `retracted:true` 墓碑以及搜索结果排除；live 与 `go test ./...` 全绿。
- 桌面端：本人消息显示「撤回」按钮（带确认），撤回后显示「此消息已撤回」墓碑样式，隐藏引用、来源与任务操作。
- Web 端：`api.ts` 新增 `retractMessage`；消息元信息内新增「撤回」按钮与「已撤回」标签，撤回后展示墓碑气泡。
- 部署验证：arm64 引擎重建部署（备份 `.bak-retract`），容器 healthy；桌面 release 重建并重启；Web 部署 Version ID `733cd20a-d08b-4de4-9652-89db26e7e763`，`/studio?view=chat` 返回 200。

### 2026-12-23 群成员角色与权限矩阵（owner / admin / member / readonly）

- 迁移 `0023_conversation_member_roles.sql`：放宽 `agent_conversation_members.role` 约束，支持 `owner, admin, member, readonly`。
- 引擎：新增 `PATCH /api/v1/conversations/{id}/members/{memberID}?type=human`（仅群聊，群主/管理员可调用；群主可授予或撤销管理员，管理员仅可切换 member/readonly；群主角色不可被修改，暂不支持转让群主；不可改自己的角色；非法角色 400、成员不存在 404、越权 403）。会话读取新增 `my_role` 字段。
- 权限矩阵落地：readonly 成员禁止发言（403）；群聊加成员、移出成员、编辑群名/公告/自动沉淀仅群主与管理员可用；管理员不可移出群主或其他管理员；群主与管理员均可撤回群内任意消息，消息撤回错误提示同步更新。
- 测试：`TestConversationLoopLive` 新增 12c 段，覆盖普通成员加人/改名/移出群主 403、群主提升管理员、管理员不可改群主角色、授予 owner 400、非法角色 400、不存在成员 404、降级后权限即时失效、readonly 发言 403、恢复 member 后发言 201、`my_role=owner` 回读；live 与 `go test ./...` 全绿。
- 部署验证：arm64 引擎与 migrator 重建部署（引擎备份 `.bak-roles`，migrator 备份 `.bak-0023`），生产 `schema_migrations` 已包含 `0023_conversation_member_roles.sql`，容器 healthy。

### 2026-12-23 桌面端群成员角色管理 UI 与成员显示名

- 引擎：会话成员列表新增人类成员 `display_name`（关联 `principals`）；会话读取新增 `my_member_id`，供前端识别“当前账号”。
- 桌面端群聊管理面板：按 `my_role` 显示管理权限，仅群主/管理员可见群名称、群公告、添加 Agent、移出按钮；人类成员显示真实姓名与角色标签（群主/管理员/成员/只读/当前账号）；群主可为其他成员选择 admin/member/readonly，管理员可在 member/readonly 间切换，群主角色不可修改；支持移出非群主人类成员（管理员不可移出管理员）；只读角色切换带确认提示；非管理成员看到权限说明提示。
- 测试与部署：`go test ./internal/httpapi` 与 live 会话测试通过；桌面 `node --check` 通过并重建 release、重启成功；arm64 引擎重建部署（备份 `.bak-rolesui`）。

### 2026-12-23 群成员禁言（后端 + 桌面端）

- 迁移 `0024_conversation_member_mute_until.sql`：为 `agent_conversation_members` 增加 `muted_until`，支持限时禁言。
- 引擎 `PATCH /api/v1/conversations/{id}/members/{memberID}?type=human` 扩展为可同时修改 `role` 与 `muted` / `muted_until`（RFC3339，必须晚于当前时间）；仅群聊、仅群主/管理员；不能禁言群主/自己，管理员不能操作管理员；禁言期间成员发言返回 403 "you are muted in this conversation"；解除禁言清空到期时间；SSE `conversation.updated` 推送成员 `muted` / `muted_until`；成员列表与会话成员响应带 `muted` / `muted_until`。
- live 测试新增禁言段：无限期禁言发言 403、不能禁言自己、过去时间 400、限时禁言返回 `muted_until` 且发言 403、解除禁言后发言恢复 201。
- 桌面端群聊管理面板：人类成员显示“已禁言”，群主/管理员可对非群主成员点击“禁言/解除禁言”（带确认），操作后刷新成员并 toast 提示。
- 验证与部署：`go test ./...`、live 会话测试、`node --check` 通过；桌面 release 重建重启；arm64 引擎与 migrator 重建部署（备份 `.bak-mute` / `.bak-0024`），生产已应用 0024。

### 2026-12-23 Web 端群成员角色 / 禁言管理

- Web `api.ts`：`ChatMember` 增加 `display_name` / `muted` / `muted_until`，会话增加 `my_role` / `my_member_id`；新增 `updateMember(id, memberId, {role, muted, muted_until})` 调用 `PATCH /api/v1/conversations/{id}/members/{memberID}?type=human`。
- Web Agent 台群聊头部成员区：展示人类成员显示名与角色标签（群主/管理员/成员/只读）、当前账号“（我）”、已禁言标签；群主/管理员可调整人类成员角色（群主可任免管理员，管理员仅可切换成员/只读）、禁言/解禁、移出成员；Agent 移出与添加仅对有管理权限者展示；普通成员看到权限说明提示。
- 校验与部署：`npm run typecheck`、`npm run build` 通过；wrangler 部署成功，最新 Version ID `2830e9e9-0629-4ec0-a480-1a4ea069eccd`；`/studio?view=chat` 返回 200。

### 2026-12-23 @全体成员（后端权限 + 双端 @ 选择器）

- 引擎：群聊消息识别 `@all` / `@全体成员` / `@所有人` 以及显式 `mentions` 中的 all 别名；仅群主/管理员可用，普通成员返回 403 "only the group owner and admins can mention all members"；通过后将提及展开为全部活跃 Agent 成员并设置 `metadata.mention_all=true`，路由指向全部 Agent；单聊中该标记被忽略。
- 测试：`TestConversationLoopLive` 覆盖普通成员 `@all` 与显式 all 403、群主 `@全体成员` 201 且 mentions 包含全部 Agent、管理员 `@all` 201；`go test ./...` 与 live 会话测试全绿。
- 双端：桌面端 @ 弹层与 Web Agent 台 @ 选择器在群聊中对群主/管理员新增 `@all · 全体成员` 选项，普通成员不显示；Web 消息正文高亮 `@全体成员` / `@所有人`。
- 部署验证：arm64 引擎重建部署（备份 `.bak-all`），容器 healthy；桌面 release 重建重启；Web 部署 Version ID `165768c7-70ad-4660-81f3-bf09b5f94841`，`/studio?view=chat` 返回 200。

### 2026-12-23 全员禁言（群级禁言）

- 引擎：`PATCH /api/v1/conversations/{id}` 新增 `muted_all` 与 `muted_all_until`（RFC3339 未来时间，可空表示不限时）；仅群聊、仅群主/管理员可设置；会话列表/详情返回 `muted_all`、`muted_all_until`；全员禁言期间普通成员（非 owner/admin）发消息返回 403 "group is muted by an admin"，群主与管理员仍可发言；解除后恢复。
- 测试：`TestConversationLoopLive` 覆盖普通成员设置 403、过去时间 400、开启后成员发言 403 且群主仍可发言 201、GET 回读 `muted_all=true`、解除后成员恢复 201；`go test ./...` 与 live 测试全绿。
- 双端：桌面端群聊管理面板新增「全员禁言 / 解除全员禁言」开关与生效状态提示；Web Agent 台群聊头部对群主/管理员新增全员禁言按钮，并在聊天区顶部展示「全员禁言中」提示条。
- 部署验证：arm64 引擎重建部署（备份 `.bak-gmute`），容器 healthy；桌面 release 重建重启；Web 部署 Version ID `b61aa77c-2c61-4d92-93c2-b59b06ff2668`，`/studio?view=chat` 返回 200。

### 2026-12-23 慢速模式（普通成员发言间隔）

- 引擎：`PATCH /api/v1/conversations/{id}` 新增 `slow_mode_seconds`（0–300，0 关闭，仅群聊、仅群主/管理员）；会话列表/详情返回 `slow_mode_seconds`；慢速模式下普通成员在间隔内再次发言返回 429 `RATE_LIMITED`（提示还需等待秒数），群主/管理员不受限。
- 测试：`TestConversationLoopLive` 覆盖普通成员设置 403、越界 301 400、开启 1 秒后立即发言 429、群主仍可发言 201、等待 1.1 秒后普通成员恢复 201、关闭慢速 200；`go test ./...` 与 live 测试全绿。
- 双端：桌面端群聊管理面板新增慢速模式下拉（关闭 / 5 / 10 / 30 / 60 秒）；Web Agent 台群聊头部对群主/管理员新增慢速模式下拉选择。
- 部署验证：arm64 引擎重建部署（备份 `.bak-slow`），容器 healthy；桌面 release 重建重启；Web 部署 Version ID `45106051-c558-449b-ad6a-64ecc61b0ad7`，`/studio?view=chat` 返回 200。

### 2026-12-23 消息置顶（群主/管理员，单聊成员可置顶）

- 引擎：新增 `POST /api/v1/conversations/{id}/messages/{messageID}/pin` 与 `DELETE .../pin`。群聊仅群主/管理员可置顶或取消置顶，单聊任意成员可操作；消息必须存在且未撤回（不存在 404，已撤回 400，取消置顶时若当前置顶不是该消息返回 404）。置顶信息写入会话 `metadata`（`pinned_message_id` / `pinned_by` / `pinned_at`），会话列表与详情返回 `pinned_message_id`、`pinned_by`、`pinned_at`、`pinned_body`、`pinned_from`，SSE 广播 `conversation.updated`。
- 测试：`TestConversationLoopLive` 覆盖普通成员置顶 403、群主置顶 200、详情回显置顶正文、置顶不存在消息 404、取消非置顶消息 404、普通成员取消置顶 403、群主取消置顶 200、置顶已撤回消息 400；`go test ./...` 与 live 测试全绿。
- 双端：桌面端聊天顶部新增置顶条（显示发送者与正文预览、点击定位到原消息、取消置顶按钮），消息元信息新增「置顶 / 取消置顶」按钮；Web Agent 台新增置顶提示条与消息置顶/取消置顶按钮，仅群主/管理员（或单聊成员）可见。
- 部署验证：arm64 引擎重建部署（备份 `.bak-pin`、`.bak-pin2`），容器 healthy；桌面 release 重建重启；Web 部署 Version ID `5cd92297-f88d-4b3e-a4d9-49b60942bfa7`，`/studio?view=chat` 返回 200。

### 2026-12-23 群归档、退群与群主转让

- 引擎：`PATCH /api/v1/conversations/{id}` 新增 `archived`（仅群聊，群主/管理员可设置），会话返回 `archived`，群归档后所有成员发言返回 403 "group is archived"（SSE 广播 `conversation.updated` 带 `archived`）。
- 引擎：新增 `POST /api/v1/conversations/{id}/transfer-owner`（仅群主，`member_id` 为群内其他人类成员；转让后原群主变为管理员；响应 `owner_id` / `previous_owner_id`）与 `POST /api/v1/conversations/{id}/leave`（仅群聊，非群主可退群；群主需先转让群主，否则 400）。重新添加成员时重置为 `member`、解除禁言与禁言到期时间。
- 测试：`TestConversationLoopLive` 覆盖归档后群主与成员发言 403、取消归档恢复发言、群主退群 400、非群主转让 403、转让给自己 400、成员不存在 404、成功转让后新旧群主 `my_role` 分别为 owner/admin、新群主退群 400、原群主退群 200 且再访问 404；`go test ./...` 与 live 测试全绿。
- 双端：桌面端群管面板新增群归档/取消归档、转让群主（群主可见）与退出群聊（非群主可见），归档状态在聊天顶部提示并拦截发送；Web Agent 台新增归档/取消归档按钮、群主转让下拉、非群主退群按钮及归档只读提示。
- 部署验证：arm64 引擎与 migrator 重建部署（备份 `.bak-gov`），容器 healthy；Web 部署 Version ID `0d8116c6-0511-4683-a5b3-6400565e670e`，`/studio?view=chat` 返回 200；桌面 release 重建并重启（PID 20584）。

### 2026-12-23 群邀请链接与入群审批

- 迁移 `0025_conversation_invites.sql`：新增 `agent_conversation_invites`（token、需审批、过期时间、次数上限/已用、撤销时间）与 `agent_conversation_join_requests`（pending/approved/rejected，部分唯一索引保证同用户仅一条待审批），带 RLS 与 `xingyu_app, xingyu_worker` 授权。
- 引擎新增 REST：`POST/GET /api/v1/conversations/{id}/invites`（群主/管理员，创建/列出邀请，可设置需审批、最大使用次数、过期秒数）、`DELETE /api/v1/conversations/{id}/invites/{inviteID}`（撤销）、`GET /api/v1/conversation-invites/{token}`（预览状态：valid/revoked/expired/exhausted 与是否已是成员）、`POST /api/v1/conversation-invites/{token}/join`（直接入群或生成待审批申请，已是成员幂等返回，归档群禁止加入）、`GET /api/v1/conversations/{id}/join-requests?status=`、`POST .../join-requests/{requestID}/approve|reject`（群主/管理员审批，同意后加为普通成员并广播 `conversation.updated`）。`openapi.go` 已同步描述。
- 测试：`TestConversationLoopLive` 新增邀请链接段，覆盖创建、预览、直接加入、次数用尽、成员无权创建、审批申请/列表/同意后入群、撤销预览与撤销后加入 400、重复撤销 404；`go test ./...` 与 live 测试全绿。
- 双端：Web Agent 台新增「邀请」面板（生成/复制/撤销邀请链接、审批开关与次数上限、待审批列表同意/拒绝），并支持 `/studio?view=chat&invite=<token>` 打开邀请横幅一键加入或申请；桌面群管面板新增同套邀请链接与入群审批管理区。
- 部署验证：arm64 引擎与 migrator 重建部署（备份 `.bak-invites`），生产已应用迁移 0025，容器 healthy；Web Version ID `dd6c9871-ba10-4a86-b950-be9a78149518`，`/studio?view=chat` 200；桌面 release 重建并重启（PID 33140）。

### 2026-12-23 群管理操作日志

- 迁移 `0026_conversation_events.sql`：新增 `agent_conversation_events`（actor_type/actor_id、action、target_type/target_id、detail jsonb、created_at），索引 `(tenant_id, conversation_id, created_at DESC, id DESC)` 与 `(tenant_id, conversation_id, action)`，带 RLS 与 `xingyu_app, xingyu_worker` 授权。
- 引擎：新增 `engine/internal/httpapi/conversation_events.go`，`recordConversationEvent` 在治理动作事务内以 best-effort 方式落审计记录；`GET /api/v1/conversations/{id}/events?limit=&before=`（群聊仅群主/管理员可读，普通成员 403，单聊任意成员；按时间倒序游标分页返回 `data` 与 `has_more`）。
- 已埋点动作：`conversation.created`、`conversation.updated`（改名/公告/全员禁言/慢速模式/归档等字段详情）、`member.added`、`member.joined`（邀请直入）、`member.removed`、`member.left`、`member.role_changed`、`member.muted`/`member.unmuted`、`message.retracted`、`message.pinned`/`message.unpinned`、`owner.transferred`、`invite.created`/`invite.revoked`、`join_request.created`/`join_request.approved`/`join_request.rejected`。`router.go` 与 `openapi.go` 已同步。
- 测试：`TestConversationLoopLive` 新增审计段：群主可拉取日志并包含 invite/join_request/member.joined/conversation.updated 等动作、`limit=1` 返回 `has_more=true`、普通成员访问 403；`go test ./...` 与 live 测试全绿。
- 双端：Web Agent 台头部新增「操作日志」按钮与面板（动作中文/英文映射、操作人、目标、时间、加载更多）；桌面群管面板新增「群管理操作日志」区（与邀请/待审批一同加载，支持加载更多）。
- 部署验证：arm64 引擎与 migrator 重建部署（备份 `.bak-events`），生产已应用迁移 0026，容器 healthy；Web Version ID `6bf317b8-4435-4ecd-8867-024378e9821d`，`/studio?view=chat` 200；桌面 release 重建并重启（PID 33724）。

### 2026-12-23 添加人类成员（组织成员目录 + 双端搜索添加）

- 引擎：新增 `engine/internal/httpapi/directory.go`，提供 `GET /api/v1/directory/humans?q=&limit=`，仅返回当前租户的人类账号（凭证归属 / ACL 授权 / 组织成员邮箱匹配三种来源，合并去重，按本人优先、来源优先级与姓名排序；`q` 支持姓名/handle/邮箱模糊匹配，`limit` 默认 20、上限 50）。
- 引擎：`POST /api/v1/conversations/{id}/members` 添加 `member_type=human` 时校验 UUID 与 active 用户主体（不存在返回 404 “human member not found”，非法 id 返回 400），新增成员后广播 SSE `conversation.updated`（`added_members`）。`router.go` 与 `openapi.go` 已同步。
- 测试：`TestConversationLoopLive` 新增目录断言：本租户可按姓名搜到同事；其他租户目录不泄漏；添加不存在的 human 返回 404；`go test ./...` 与 live 全绿。
- 双端：Web Agent 台群成员区新增「＋ 添加成员（姓名/邮箱）」搜索框，防抖调用目录并过滤已在群成员，点击结果直接加入；桌面群管面板新增「添加成员（人类）」搜索区，同样支持防抖搜索与点击添加。
- 部署验证：arm64 引擎与 migrator 重建部署（备份 `.bak-directory`），容器 healthy；生产 `GET /api/v1/directory/humans` 返回当前租户用户；Web Version ID `1bda1ba5-bbaa-498d-80c3-11c3dc6516fe`，`/studio?view=chat` 200；桌面 release 重建并重启（PID 34008）。

### 2026-12-23 Agent 档案登记与编辑界面（双端）

- Web：`api.ts` 新增 `createAgentProfile` / `updateAgentProfile` / `disableAgentProfile` 与 `AgentProfile.capabilities`；`index.tsx` 在「新建会话」弹窗 Agent 范围内新增「＋ 登记我的 Agent」入口与档案表单弹窗（handle、显示名称、运行方式 cli/remote/relay、可见范围 workspace/private、头像地址、能力 JSON），登记成功后自动勾选并回到「我的」范围；属于本人且 `source=profile` 的 Agent 增加「编辑」按钮，编辑弹窗内支持停用；保存/停用后刷新名册与计数。
- 桌面：Agent 台顶部新增「＋ 登记我的 Agent」与提示；本人登记档案卡片旁新增「编辑」按钮；新增 `#agentModal` 弹窗（`#afHandle/#afDisplay/#afRuntime/#afVisibility/#afAvatar/#afCaps/#afErr/#afDisable` 等），支持新建、编辑、停用并刷新卡片；弹窗支持 Esc 与点击遮罩关闭。
- 验证：Web `npm run typecheck` 与 `npm run build` 通过并部署，Version ID `90a572de-a618-4263-a332-63cd7b486665`，`/studio?view=chat` 200，生产 `GET /api/v1/agents?scope=all` 正常；桌面 `node --check` 与 release 重建通过，重启后 PID 31308。

### 2026-12-23 邀请二维码（双端，纯本地二维码编码）

- 新增零依赖 QR 编码器（字节模式、纠错等级 M、版本 1–10 自动选择、掩码 0）：Web `site/features/islands/chat/qr.ts`（`makeQr` / `qrSvg` + `InviteQr` 组件），桌面 `desktop/ui/qr.js`（`window.XingyuQR.make` + `buildQrSvg`）。与 python-qrcode 参考实现逐模块比对，v1–v10（含 v7+ 版本信息位与 UTF-8 中文）矩阵完全一致。
- Web：邀请面板每条有效邀请新增「二维码 / 收起二维码」切换，内联 SVG 展示完整邀请链接二维码与扫码提示；群聊邀请预览条新增「二维码」按钮，可在横幅下方展开二维码。
- 桌面：群成员面板邀请列表新增「二维码 / 收起二维码」按钮，展开后显示二维码卡片（白底深色码）与扫码提示；关闭成员面板时自动收起。
- 验证：Web `npm run typecheck`、`npm run build` 通过并部署，Version ID `7b6883f8-1ace-46ed-b896-e95d1e653035`，`/studio?view=chat` 200；桌面 `node --check app.js qr.js` 通过，release 重建并重启（PID 36364）。

### 2026-12-23 Web 独立成员面板

- 会话头部操作区新增「成员 (N)」按钮（带用户图标），点击在头部内展开独立成员面板 `xm-members-panel`：顶部显示人类/Agent 数量与「收起」，下方收纳全部成员 chip（群主/管理员/成员/只读角色选择、禁言/解禁、移出）、Agent 在线状态与移出、添加 Agent 下拉、添加人类成员搜索（组织目录）与只读提示；切换会话时自动收起。
- 原先直接铺在头部的成员 chip 全部收进面板，头部更清爽；面板沿用主题变量 `--xm-soft / --xm-line`，适配暗色与 ≤640px 移动端。
- 验证：Web `npm run typecheck`、`npm run build` 通过并部署，Version ID `14dd58f4-53e7-4322-a1e3-0f9645d28377`，`/studio?view=chat` 200。

### 2026-12-23 Web 会话列表虚拟滚动（Phase 3 性能）

- `site/features/islands/chat/index.tsx`：侧栏会话列表改为 virtualization 渲染——`CONV_ROW = 54` 固定行高，外层 `.xm-conv-list` 作为滚动容器，`rAF` 节流监听 `scroll` 并用 `ResizeObserver` 同步视口高度；只渲染视口上下各 4 行（overscan）的会话行，行绝对定位在 `.xm-conv-vlist`（高度 = 行数 × 54）内；搜索过滤词变化时自动回到顶部；空态、骨架屏与「加载更多会话」保持不变。
- `chat.css` 新增 `.xm-conv-vlist`（relative）与行定位样式（`.xm-conv` 绝对定位、52px 高、上下留 2px 间隔）。
- 验证：Web `npm run typecheck`、`npm run build` 通过并部署，Version ID `1b8ef028-b51c-4894-8a7e-f86a68178d5c`，`/studio?view=chat` 200。

### 2026-12-23 Web 移动端真实截图验收与头部布局修复（Phase 3 响应式）

- 用本地 Chrome headless + CDP（390×844 手机视口）真实渲染 `https://zhangwansen.click/studio?view=chat&demo=1`，走查列表、会话页与成员面板：
  - 修复手机端 `.xm-chat` 仍按 `312px 1fr` 排版导致横向溢出的问题（≤640px 改为 `minmax(0, 1fr)`，实测 `scrollWidth=390=innerWidth`）。
  - 修复移动端头部操作区与标题重叠：基础规则 `.xm-main-actions{margin-top:-28px}` 源码顺序晚于媒体查询覆盖，改为在文件末尾用更高特异性的 `.xm-chat .xm-main-actions{margin-top:0}` 并允许换行、按钮 `flex:none;white-space:nowrap`。
  - 将原先散落在 `</header>` 之后、整行拉伸的「归档 / 转让群主 / 退群」控件移入头部 `.xm-main-actions`，桌面端与移动端统一为紧凑胶囊按钮行。
  - `.xm-digest-btn` 基础样式补充 `inline-flex + nowrap`，修复「成员 (N)」在桌面/移动端被折成两行。
- 验收：390×844 下会话页头部 111px、无横向滚动，成员面板正常展开；1440×900 桌面端头部单行 54px。Web 部署 Version ID `971220ec-fdea-4a1f-9125-4b1f1cd081d7`。

### 2026-12-23 群主解散群聊（引擎 + Web + 桌面端）

- 引擎：新增 `POST /api/v1/conversations/{id}/dissolve`（复用 `conv_delete` 特性开关）：仅群主可解散群聊（非群聊 400 "dissolve is only supported for group conversations"、非群主 403 "only the group owner can dissolve the group"）；软删除群聊（写 `deleted_at` 与 `metadata.dissolved_at/dissolved_by`）、所有成员置 `left_at`、撤销未撤销的邀请链接、记录 `conversation.dissolved` 审计事件并广播 SSE `conversation.deleted`（含 `dissolved:true`）；OpenAPI 已补齐。
- 测试：`TestConversationLoopLive` 扩展断言（成员解散 403、单聊 400、群主 200、解散后 GET 404/列表不出现、邀请预览与加入 404、`dissolved_at` 元数据、邀请全部撤销、审计事件存在）；`go test ./internal/httpapi/` 与 live 测试通过（修复本地 Docker 端口转发后经 127.0.0.1 直连通过）。
- 双端 UI：Web 头部群主操作区新增危险样式「解散群聊」按钮与二次确认（`dissolveConversation` API、`onDissolveGroup`、`.xm-digest-btn.is-danger`）；桌面端成员面板群主区新增「解散群聊（不可恢复）」区块与 `dissolveGroupConversation`，审计文案补充 `conversation.dissolved`。
- 部署：引擎 arm64 重新构建上线（旧版备份 `.bak-dissolve`，`xingyu-engine` healthy，生产 `/dissolve` 路由生效、OpenAPI 含该路由）；站点发布 Version ID `921a293e-ffbd-450d-836f-6ba04a686177`（`/studio?view=chat` 200）；桌面 release 重建并重启（新 PID 192736，exe 11:49）。

### 2026-12-23 群资料：群名称 + 群简介 + 群头像 URL（引擎 + Web + 桌面端）

- 引擎：`PATCH /api/v1/conversations/{id}` 新增 `description`（≤500 字，自动裁剪首尾空白）与 `avatar_url`（≤500 字符，非空必须是 http(s) URL），仅群聊可设置（单聊返回 400）；存入 `agent_conversations.metadata`，会话列表/详情 JSON 透出 `description` 与 `avatar_url`；审计事件、响应体与 `conversation.updated` SSE 均同步携带；OpenAPI 描述更新。无需新迁移。
- 测试：`TestConversationLoopLive` 新增群资料断言（设置并裁剪、GET 回读、5 组非法输入 400、单聊 400、清空后省略字段）；`go test ./internal/httpapi/` 与 live 测试通过。
- Web：会话头部显示群头像与群简介；群主/管理员操作区新增「群资料」按钮与编辑面板（群名称 / 群简介 / 群头像 URL，保存后即时更新列表与提示），`api.ts` 新增 `setConversationProfile`；demo 群聊补简介便于演示。`npm run typecheck`、`npm run build` 通过。
- 桌面端：头部新增 `#chatAvatar` 与 `#chatDesc`（群头像 + 群简介），SSE `conversation.updated` 与刷新逻辑同步这两个字段；成员管理面板在「群名称」后新增「群简介 / 群头像 URL / 保存群资料」区块并校验 URL；`node --check app.js` 通过。
- 部署：引擎 arm64 重新构建上线并 healthy（旧版备份 `.bak-groupprofile`；生产探针非法 `avatar_url` 返回 400 "avatar_url must be an http(s) URL"，合法 description 对不存在会话返回 404 说明路由生效，OpenAPI 已含新描述）；站点发布 Version ID `d2e6bef3-273a-4c2f-ae40-c8f1ee86a2d9`（`/studio?view=chat` 200）；桌面 release 重建并重启（新 PID 449756）。

### 2026-12-23 消息引用回复（回复 / 引用预览 / 点击跳转原消息，双端）

- 复用既有 `reply_to_id` 协议（引擎 `POST /api/v1/conversations/{id}/messages` 接收 `reply_to_id` 存入 `metadata`，消息列表返回 `reply_to_id`），无需引擎改动与迁移。
- Web：消息操作区新增「回复」按钮；发送前在输入框上方显示回复条（可取消 / Esc 关闭）；消息气泡上方渲染引用块（作者 + 原文摘要，点击平滑滚动并高亮原消息；原消息未加载时提示）；发送时携带 `reply_to_id` 并在成功后清空回复目标；`postMessage` 入参新增 `reply_to_id`；适配 demo 本地消息。
- 桌面端：消息元信息新增「回复」按钮；输入区上方 `#chatReplyBar` 回复条 + 「取消」按钮；气泡上方 `chat-quote` 引用块与点击跳转高亮；切换会话自动清空回复目标；`sendChat` 携带 `reply_to_id`。
- 验证与部署：`node --check app.js` 通过；`npm run typecheck`、`npm run build` 通过；站点已发布（Version ID `0f7da52b-c4bd-4d6c-9046-f2050d64e0ac`，生产 `/studio?view=chat` 200）；桌面 release 重建并重启（新 PID 408696，exe 12:20:02）。

### 2026-12-23 「@我」消息过滤（引擎 + Web + 桌面端）

- 引擎：`GET /api/v1/conversations/{id}/messages` 新增 `mention=me` 过滤参数（其他值返回 400 `mention must be me`），命中 `metadata.mention_all=true` 或 `metadata.mention_users` 包含当前用户；发送消息时按活跃人类成员的 `principals.handle` 与显式 UUID/handle 解析人类提及并写入 `metadata.mention_users`，不进入 Agent `mentions` 收件人路由。无需迁移。
- 测试：`go test ./... -count=1` 全绿；`XINGYU_LIVE_DB_TEST=1 go test ./internal/httpapi -run TestConversationLoopLive` 通过，覆盖同事可见定向 @ 与 @all、群主不可见同事专属提及、非法 `mention` 参数 400。OpenAPI 描述同步。
- Web：会话操作区新增「@我 / 查看全部」开关；过滤态独立拉取与分页，不覆盖普通消息缓存，SSE/轮询同步与发送后刷新均携带 `mention=me`，空态提示「还没有 @你 或 @全体成员 的消息」。`npm run typecheck`、`npm run build` 通过并发布 Version ID `f22fe480-a013-41b5-9ac1-fe9ef8f74afd`，`/studio?view=chat` 返回 200。
- 桌面端：聊天头部新增 `#btnChatMentionOnly` 开关与过滤态空文案；`loadMessages` / `loadOlderChatMessages` 携带 `mention=me`，过滤态不写普通会话缓存，切会话自动复位。`node --check app.js` 与 `cargo build --release --offline` 通过，已重启 PID 34732（exe 13:27:42）。
- 部署：生产引擎 arm64 交叉编译上传，旧二进制备份 `xingyu-engine.bak-mentionme`，容器重建后 `/readyz` healthy（迁移仍为 0001–0026），生产 OpenAPI 已包含 `mention=me` 描述。

### 2026-12-23 人类成员 @ 候选与中文显示名解析（引擎 + Web + 桌面端）

- 引擎：会话成员响应新增人类 `handle`；发送消息时除 `@handle`、用户 UUID 与显式 `mentions` 外，支持按会话内活跃人类成员的 `display_name` 字面量解析 `@中文名`，写入 `metadata.mention_users`；人类提及仍不进入 Agent `mentions` 收件人路由。匹配要求 @ 前后为非字词边界，避免邮箱前缀和长姓名前缀误匹配。OpenAPI 描述同步。
- 测试：`go test ./... -count=1` 全绿；`XINGYU_LIVE_DB_TEST=1 go test ./internal/httpapi -run TestConversationLoopLive` 通过。live 用例把同事显示名改为「同事小星」，校验成员响应含 handle/display_name、`@中文名` 进入同事 `mention=me` 结果且不泄漏给群主。
- Web：@ 弹层合并会话内人类成员与 Agent，支持按 handle、显示名和中文名过滤，展示「人类成员 · 姓名」/在线状态；输入识别从 ASCII handle 扩展为非空白 token，回车选择首个候选。
- 桌面端：@ 弹层改为会话成员候选（人类 + Agent），同样支持中文显示名过滤、副文案与回车选择；补充候选文本省略样式。
- 验证与部署：Web `npm run typecheck`、`npm run build` 通过并发布 Version ID `795071a0-dd4d-4551-9e44-0a73bbc6aa2c`，`/studio?view=chat` 200；桌面 `node --check app.js`、`cargo build --release --offline` 通过并重启 PID 263468（exe 13:38:21）；arm64 引擎已部署，旧二进制备份 `xingyu-engine.bak-mentionpick`，`/readyz` healthy（迁移仍为 0001–0026），生产 OpenAPI 含人类显示名说明。

### 2026-12-23 消息内中文 @ 高亮（Web + 桌面端）

- Web：消息正文高亮从 ASCII handle 扩展到当前会话人类成员 `display_name`、`@全体成员`/`@所有人`/`@all` 与 Agent handle；按姓名长度优先匹配，并加 Unicode 字词边界，避免 `x@中文名` 邮箱前缀和短姓名前缀误高亮。
- 桌面端：消息气泡从纯 `textContent` 改为安全 DOM 文本分段渲染（不拼 HTML），新增同款 mention 高亮；自己消息使用暗色可读强调色。
- 验证：`npm run typecheck`、`npm run build`、`node --check app.js`、`cargo build --release --offline` 均通过；Node 正则样例覆盖中文姓名、带连字符 handle、邮箱前缀与短姓名前缀。桌面已重启 PID 525724（exe 13:45:14）。
- 部署阻塞：Web 构建成功，但 `wrangler deploy` 连续 3 次在 Cloudflare API 请求阶段 `fetch failed`；本机代理 `127.0.0.1:7897` 访问 `https://api.cloudflare.com/client/v4/` 报 SSL 连接失败，清空代理环境变量直连仍失败，生产站点本身返回 200。代码先提交，待 Cloudflare API 网络恢复后补发 Web 版本。
- 补发（2026-12-23 网络恢复后）：`ef1baa9` 已推送 `beta-fork/main`；Web 已重新部署，Version ID `d9d62439-df9c-4e1d-adac-ee59d253e36f`，`/studio?view=chat` 200。

### 2026-12-23 生产端到端冒烟：Feature Flag 用户级覆盖 + Agent 档案 CRUD（Phase 4 验收补测）

- 使用本机 PAT（admin、`*` scope）经站点代理在生产 API 实测，报告见 `docs/runbooks/2026-12-23-production-e2e-smoke.md`。
- Feature Flag：`PUT /api/v1/features/conv_tasks`（user 级 `enabled:false`）→ `/features` 显示 `conv_tasks:false` 其余不变 → 受门禁的 `/conversations/{id}/tasks` 返回 404 `feature disabled: conv_tasks` → `DELETE` 覆盖 → `/features` 与门禁结果即时恢复；全程 `feature_flag_overrides` 验证后归零。
- Agent 档案：`POST /agents` 创建 `e2e-smoke-12231352`（201）→ `scope=mine` 可见且 `counts.mine=1` → `PATCH` 改显示名与 `visibility=workspace`（200）→ `DELETE` 停用（200）→ `scope=mine` 归零，`scope=all` 不再出现。
- 清理：验证后在生产库按租户 + handle + `status='disabled'` 删除测试档案（`DELETE 1`）；复核 `e2e_agents_left=0`、`overrides_left=0`、`agents_total=0`，与验证前一致。
- 结论：关闭 Phase 4 两项遗留验收（生产 Feature Flag 按用户覆盖端到端、生产 Agent 档案创建/编辑/停用端到端）。剩余未闭环：10k 条消息前端滚动 P50/P95/P99 对照、双端真实登录态完整核心路径截图走查。

### 2026-12-23 10k 条消息前端滚动 P50/P95/P99 前后对照（Web 消息列表虚拟化）

- Web 作战室聊天区消息列表虚拟化（`site/features/islands/chat/index.tsx` + `chat.css`）：≥120 条消息启用 `useVirtualizer`（`@tanstack/react-virtual`，`overscan 8`，`anchorTo:"end"`，`followOnAppend:"instant"`，按消息 id 作 key；`estimateSize` 消息 86 / 「加载更早」46）；少于 120 条保留原全量路径。虚拟化列表加 `.is-virtual`（`scroll-behavior: auto`，避免平滑滚动穿过未测量行中途卡住）。
- 修复与适配：`scrollToBottom` 改为最多 5 帧 rAF 收敛（原单次 `scrollIntoView` 在打开会话首帧是空操作，会停在顶部）；引用跳转在虚拟模式下 `scrollToOffset` 瞬时居中 + 6 帧 DOM 微调，未挂载行先 `scrollToIndex` 再等挂载；「加载更早」记录首个可见行，前置提交后在 effect 里按 `getOffsetForIndex` 回写并 6 帧微调（锚点位置差 0px）；demo 增加 `&perf=N` 合成消息种子（上限 20,000，含 `reply_to_id` 与 2 页合成历史）与 `buildPerfDemoMessages`。
- 基准（`site/scripts/chat-msg-scroll-bench.cjs`，本地 wrangler dev + headless Chrome 1280×900，`perf=10000` 合成会话，3 轮×（90 帧上滚 + 90 帧下滚），步进 520px，531 样本）：帧间隔 P50 50.0→16.7ms、P95 83.3→16.8ms、P99 100.0→16.8ms、最长帧 100.1→16.8ms、>33.4ms 帧 391→0、Long Task 287（最大 115ms）→0；DOM 节点 111,210→426（消息行 10,000→15）；打开会话到最新消息可见 248→35ms；打开后贴底 19,426px 偏差→0px。
- 功能区验收（`site/scripts/chat-msg-virt-check.cjs`）：桌面 `perf=1000` 虚拟启用/贴底/发送追加贴底/引用跳转高亮命中/加载更早锚点差 0px/回到底部贴底；移动端 390×844 `perf=200` 虚拟启用、贴底、无横向溢出；`perf=60` 非虚拟路径行为不变。`npm run typecheck`、`npm run build` 通过。
- 报告：`docs/performance/2026-12-23-chat-message-virtualization.md`（含口径、边界：本地沙箱非生产公网、合成数据、桌面端消息列表未虚拟化、未在 10k 真实库数据复测）。关闭 Phase 4 遗留验收「10k 条消息前端滚动 P50/P95/P99 对照」；剩余未闭环仅「双端真实登录态完整核心路径截图走查」。
- 提交与部署：`4816832` 已推送 `beta-fork/main`（基线 `1683e99`）；站点已发布 Version ID `7d98c693-a470-4b93-a15e-38bb82741de4`（`/studio?view=chat` 200）。生产冒烟 `…/studio?view=chat&demo=1&perf=10000`（1 轮 30+30 帧，57 样本）：`virtual=true`、挂载 15 行、DOM 429 节点、贴底 0px、P50 16.7 / P95 16.8 / P99 16.8ms、>33ms 0、Long Task 0、无异常。

### 2026-12-23 双端真实登录态核心路径走查 + 3 项缺陷修复（Phase 4 验收收口）

- 走查：Web（生产，真实 PAT 写入 `xingyu_session` Cookie，headless Chrome/CDP）与桌面端（Tauri `xingyu-node`，真实 PAT，`WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--remote-debugging-port=9311` 直连 WebView2）在同一真实账号下走查生产临时群聊（人 1 + @agy/@claude/@codex，含广播、@、引用回复、派单卡片）与单聊：会话列表、未读、消息、成员面板、任务视图、搜索、@ 候选、新建群聊弹窗全部一致；API 新消息 → Web 未读 1 → 桌面端未读 1 → 桌面端点开已读 → Web 刷新未读 0，双端共享已读游标。报告 `docs/reviews/2026-12-23-agent-desk-real-login-walkthrough.md`，截图 20 张存 `docs/reviews/evidence/2026-12-23-agent-desk-real-login/`。
- 修复 1（Web）：群聊头部 14 个操作按钮在 1280 宽下以 `margin-top:-28px` 压住标题并溢出侧栏 → `.xm-main-actions` 改为独立换行行；生产复测 `overlapTitle=0`、`outsideHead=0`，移动端 390px 无横向溢出。站点已发布 Version ID `027334ca-3874-4c4e-a01d-c6bb845e6282`。
- 修复 2（桌面端）：打开会话 `/read` 成功后侧栏未读角标不清除 → `openConversation` 本地置 0 并 `renderSideConvs()`；重编 release 并重启，实测未读 1 → 打开即清除，Web 刷新同为 0。
- 修复 3（引擎）：已软删除单聊无法重建（按 `dm_key` 命中软删行后返回 404 会话）→ `createConversation` 就地恢复软删 DM（清 `deleted_at`、成员 `left_at` 置空、记 `conversation.restored` 审计事件、201 `created=true`），查询错误仅忽略 `ErrNoRows`；live 测试新增第 14 步，`go test ./internal/httpapi -count=1`（含 live）与 `go vet` 通过；引擎已发布（备份 `xingyu-engine.bak-20261223-dmrevive`），生产实测创建→删除→重建同 id→发消息 201。
- 清理：生产临时会话（群聊 + 单聊 + 验证用 gemini 单聊）按 ID 物理删除 `agent_room_messages` / `agent_room_read_state` / `agent_conversations`（级联成员与事件），`agent_conversations` 恢复为走查前的 3 条历史软删行。
- 关闭 Phase 4 遗留验收「桌面端与 Web 核心路径截图对照通过」；计划内 Phase 0–4 与 §9 关键验收指标均已闭环。遗留边界：真实 Agent 被 @ 后自动回复/任务回传未在走查中触发；桌面端消息列表未虚拟化；§12 5 项待定范围需求与历史 3 条软删单聊/1 个 open 任务是否清理仍待用户决定。

### 2026-12-23 桌面端消息列表虚拟化（Tauri WebView2）+ 滚动/SSE 修复

- 桌面端 `desktop/ui/app.js` + `style.css`：与 Web 同口径的消息列表虚拟化——≥120 条消息启用（首屏 `limit=80`，点一次「加载更早」+50 即跨阈值），`.chat-vlist` + 绝对定位 `.chat-vrow`（`translateY` 偏移表、实测高度缓存按消息 id、估算 86 / 老按钮 46、overscan 700px），窗口滚动 rAF 节流重建并补偿高度差；不足 120 条保留原全量路径（`content-visibility:auto`）。
- 交互适配：`renderMessages(opts)` 统一锚定（记录首可见消息 id + 相对容器顶部偏移；`加载更早` 显式传锚点并按 `paddingTop + offset - anchorTop` 回写）；`scrollChatToBottom()` 多帧 rAF 收敛贴底（虚拟/非虚拟通用）；`scrollToChatMessage` 支持未挂载目标（按偏移表定位 → 等挂载 → 居中微调 2 帧 → 高亮），搜索命中 / 引用 / 置顶共用；所有 `scrollTop = scrollHeight` 赋值点改走该函数。
- 顺带修复：① `.chat-messages` 加 `overflow-anchor:none`——此前打开含长消息的会话会因浏览器滚动锚定停在半空（80 条首屏 gap 1,917px），修复后 `gap=0`；② SSE `conversation.message` 暴风时按 180ms 合帧（`sseScheduleRefresh`，原每事件各刷一次列表+消息），`conversation.deleted` 同步从 `ws.convs` 移除已删会话（此前侧栏残留到重启）。
- 验证（`desktop/scripts/chat-virt-check.cjs`，生产真实登录态 + WebView2 CDP，临时 200 条群聊，含长消息/引用/唯一检索词）：首屏 80 条非虚拟贴底 `gap=0`（DOM 1,373）；130 条进入虚拟后挂载 16 行、DOM 938；加载更早锚点差 -0.4px / +0.2px；滚动 90 帧上+90 帧下 P50 10.0 / P95 10.1 / P99 10.2ms（该 WebView2 宿主 rAF 节拍约 10ms）；搜索命中与引用跳转目标居中差 0px 并高亮；发送新消息追加贴底 `gap=0`；重开会话保持虚拟贴底；`errors=[]`。截图 8 张与 `report.json` 存 `docs/reviews/evidence/2026-12-23-desktop-chat-virt/`。
- 报告：`docs/performance/2026-12-23-desktop-chat-message-virtualization.md`（边界：验证会话 200 条非 10k、单轮滚动样本、非优化前后对照）。桌面端 release 已重编并正常重启（无调试端口）；生产临时会话已物理清理，`agent_conversations` 恢复为 3 条历史软删单聊。
- 关闭 `docs/performance/2026-12-23-chat-message-virtualization.md` 中的边界「桌面端消息列表未虚拟化」；§12 5 项待定范围需求仍待用户决定。

### 2026-12-23 会话级模型选择（§12 待定 Backlog 第 1 项）

- 用户回复“做”同意推进 §12 5 项待定 Backlog；本轮落地「会话级模型选择」，其余 4 项（全链路耗时看板/压测聚合报告、V5 多租户细分权限、模板与工作流市场、项目树分组会话）留待后续轮次。
- 引擎 `conversations.go`：会话 `metadata.model`（trim，≤64 字符、仅可打印 ASCII 且不含空格，空串清空）；`PATCH /api/v1/conversations/{id}` 新增 `model` 字段（群聊需 owner/admin，单聊成员可设）；`conversationRow` / `conversationSelectCols` / `requireConversationMemberByID` 带出 `model`，列表、详情、创建响应均返回（清空后省略）；`postMessage` 未显式传 `model` 时继承会话默认模型写入消息 `metadata.model`，显式传入则覆盖；`conversation.updated` SSE 与审计事件携带 `model`；`openapi.go` 描述更新。
- MCP `internal/mcp/conversations.go`：`conversation_list` 每项带 `model`，`conversation_read` 响应带会话 `model`，Agent 可据此选择模型。
- Web `site/features/islands/chat/`：`api.ts` 会话/消息类型加 `model`、新增 `setConversationModel`；头部新增「模型：默认 / 模型：<name>」按钮与内联编辑条（datalist 预置常见模型、Enter 保存、留空保存清空），`chat.css` 新增 `.xm-model-input`。
- 桌面端 `desktop/ui/app.js` + `index.html` + `style.css`：头部新增 `#btnChatModel` 按钮与 `#chatModelEdit` 编辑条（输入 + 保存/取消），`saveChatModel()` PATCH 会话并同步 `ws.convs`，`conversation.updated` SSE 同步 `model`，切换会话关闭编辑条。
- 验证：live 测试新增 model 段（设置/trim/非法值 400：空格、>64、非 ASCII；消息继承；消息显式覆盖；清空后 GET 省略且新消息不带 model）；`go build ./...`、`go vet ./internal/httpapi ./internal/mcp`、`go test ./internal/httpapi ./internal/mcp -count=1`（含 live）全部通过；Web `npm run typecheck` + `npm run build` 通过；`node --check desktop/ui/app.js` 通过。
- 发布：引擎镜像已重建并重启（`xingyu-engine` healthy，备份 `xingyu-engine.bak-20261223-model`）；Web 已部署（Version ID `594db8a1-468d-4dfd-8f1b-af40d6de14fa`）；桌面 release 已重编并正常重启（无调试端口，CDP 实测 `#btnChatModel` 文本「模型：默认」）。
- 生产实测（临时群聊 `4a29406a-43e1-466d-9bf6-600a152d854f`）：PATCH 设 `claude-opus-4.5` 200 → GET/列表同值 → 未带模型消息继承 `claude-opus-4.5` → 显式 `gpt-5.2-codex` 覆盖 → 非法值 400 → 清空后新消息无 model → DELETE 200；验证后已按 ID 物理清理 `agent_room_messages` / `agent_room_read_state` / `agent_conversations`，生产 open 会话恢复为 0。

### 2026-12-23 桌面端沉浸式改版（按 `docs/design/2026-12-23-desktop-immersive-redesign-mockup.html`）

- 用户暂停 §12 Backlog，要求先按原型风格改造 UI；本轮完成桌面端（`desktop/ui`）改版，原型文件保持未跟踪不动。
- 外壳：58px 图标轨 `#railNav`（Agent 台 / 知识库 / 节点 / 快速打开 / 节点设置+运行状态点）+ 272px 会话列表面板（折叠按钮、会话搜索、新对话、项目树）+ 主舞台；节点锚点改为顶部胶囊条 `#nav.node-tabs`；Ctrl+B 专注模式（列表折叠/展开）。
- 视觉：`:root` 与暗色 token 换为原型调色板；追加覆盖层重做 Hero、聊天气泡、compose 卡片（模型按钮移入底栏 `#btnChatModel.chat-pill`）、知识库三栏衬线阅读、弹层与命令面板、消息入场动画。
- 交互：`setPrimaryActive` 同步图标轨高亮；会话搜索本地过滤；`renderState` 同步 `#railDot`；未新增任何按钮生命周期之外的接口。
- 验证：CDP 生产真实登录态走查 7 步（节点/知识库/Hero/群聊线程/模型编辑/专注模式/搜索）0 异常、0 横向溢出，截图与 `report.json` 在 `docs/reviews/evidence/2026-12-23-desktop-immersive/`；细节见 `docs/design/2026-12-23-desktop-immersive-implementation.md`；临时群聊已物理清理；桌面 release 已重编并正常重启。
- 未覆盖：原型「通讯录」视图（桌面端无联系人数据）、暗色模式截图验证、Web 端同步改版。

### 2026-12-23 全链路耗时看板后端：`GET /api/v1/ops/metrics` + 压测聚合报告脚本

- 用户口径「页面暂时不需要处理」→ 只做引擎功能，不改桌面端 / Web 页面。
- 引擎：`Metrics.Snapshot(appPool)` 输出 JSON 快照（HTTP 总览 + 按路由模板排序的明细，含 `count/sum_ms/2xx/4xx/5xx/error_rate/avg_ms/p50_ms/p95_ms` 与 10/50/250/1000ms/`>1000ms` 桶计数）；P50/P95 为桶内线性插值估算（>1000ms 桶取 `max(1000, 均值)`）；`histQuantileMs` 处理空/单样本/溢出，`Snapshot` 对 nil `Metrics` 兜底。
- 接口：`GET /api/v1/ops/metrics`（`internal/httpapi/ops.go`，admin scope 校验，401/403 走 `ErrScopeInsufficient`，响应 `Cache-Control: no-store`，`data` 内含 `uptime_seconds/goroutines/http/routes/mcp_requests_total/rag_searches_total/active_sse_streams/active_ws_sessions/panics_recovered/db_pool`）；路由与 OpenAPI 描述同步。
- 测试：`ops_metrics_test.go` 覆盖分位数估算（5/200/2000ms 样例、单样本桶中值、unmatched 归并、HTTP 聚合 12+800ms）、空快照与 nil Metrics、非 admin 403 与 admin 200。
- 脚本：`engine/scripts/ops-metrics-report.mjs`（Node 22，无依赖）以 PAT 轮询 `/ops/metrics` N 次，按首尾快照差值（请求/RPS/错误率/路由耗时，直接使用精确 `sum_ms`）输出 Markdown + JSON；`--probe=N` 轮询 `/features`、`/agents?scope=all`、`/conversations?limit=1` 制造真实流量。
- 部署与验证：引擎已重建容器上线（备份 `xingyu-engine.bak-20261223-opsmetrics`），生产 `GET /api/v1/ops/metrics` 返回 200、`Cache-Control: no-store`；生产采样报告见 `docs/performance/2026-12-23-ops-metrics-dashboard.md`（6 次 × 1s，20 次探针：窗口 47 请求、0 错误、P95 均 <10ms，DB 池 total 3/max 32）。
- 本地：`go vet`、`go build ./...`、`go test ./internal/httpapi ./internal/mcp ./internal/doc` 离线单测通过；live DB 测试因本机 Postgres 未启动跳过（本轮改动不触及 DB 路径）。

### 2026-12-23 模板与工作流市场（§12 待定 Backlog 第 3 项，V5）

- 用户口径「页面暂时不需要处理」→ 只做引擎功能，不改桌面端 / Web 页面。
- 迁移 `engine/migrations/0027_workflow_templates.sql`：`workflow_templates`（租户自定义模板，owner/visibility org|private/status active|disabled/category/icon/tags/definition JSONB）与 `workflow_template_uses`（每次 apply 记录 template_id/used_by/conversation_id/variables），均启用 FORCE RLS 租户隔离并授权 `xingyu_app, xingyu_worker`。
- 路由（`/api/v1/workflow-templates`，避开既有 `registry` 的文档模板 `/api/v1/templates`）：
  - `GET` 列表：内置官方模板（代码内置 5 个：代码评审/发布核对清单/故障复盘/会议纪要/内容大纲）+ 可见租户模板；`scope=all|mine|org|official`、`q`、`category`、`limit`、`offset`；按官方优先→使用次数→名称排序；`mine` 按更新时间倒序。
  - `GET /{id}`：`builtin:<slug>` 或 uuid；带租户内使用次数；`private`/已停用对非所有者/管理员返回 404。
  - `POST` 创建 / `PATCH /{id}` 更新 / `DELETE /{id}` 软停用：仅所有者或 admin（`admin` / `admin:manage`）可管理，内置模板只读（403）。
  - `POST /{id}/apply`：变量校验（`{{var}}` 声明+自动推断，最多 20 个）→ 缺失返回 400 + `details.missing_variables`；渲染 `system_prompt`/`steps`/`starter_message`（未提供的未知占位符保留原样）；可选 `conversation_id`（须为调用者所在且未删除的会话）绑定；写入 `workflow_template_uses` 并返回 `use_id/uses/rendered`。
- 测试：`templates_test.go` 覆盖定义校验与变量推断、渲染/缺失变量、meta 与 visibility/scope 归一化、过滤排序、内置目录完整性、无 DB 下的 400/403/503 与官方列表/查询/分页；`templates_live_test.go` 覆盖真实 DB 的创建/可见性隔离/越权 403 与 admin 覆盖/apply 渲染与计数/会话绑定/软删与恢复（本地 live 跳过，生产已按下述冒烟验证）。
- 部署与验证：`go vet`、`go build ./...`、`go test ./internal/httpapi ./internal/mcp ./internal/doc` 通过；生产备份 `xingyu-engine.bak-20261223-templates`，执行 migrator 应用 0027 并重建引擎容器（healthy）；生产冒烟（PAT）验证：官方列表 total=5、内置详情、创建 201、查询命中、PATCH 更新、缺变量 400（missing: env）、带变量 apply 200 且渲染「Deploy engine to prod」、内置 apply uses 累加、软删 200、非所有者不可见；冒烟产生的模板与使用记录已物理清理（`workflow_templates` 0 / `workflow_template_uses` 0）。
- 未覆盖：MCP 工具封装（后续可补 `template_list`/`template_apply`）、跨租户公开市场（当前为租户内组织共享 + 官方内置）、Web/桌面端入口按用户口径暂不做。

### 2026-12-23 V5 多租户细分权限（§12 待定 Backlog 第 4 项）

- 用户口径「页面暂时不需要处理」→ 只做引擎功能，不改桌面端 / Web 页面。
- 迁移 `engine/migrations/0028_tenant_members.sql`：`tenant_members`（显式租户角色覆盖：`role IN (owner, admin, member, readonly)`、`status IN (active, suspended)`、唯一 `(tenant_id, principal_id)`、`invited_by`），FORCE RLS 租户隔离并授权 `xingyu_app, xingyu_worker`；回滚注释随迁移。
- 角色解析（`internal/auth/tenant_roles.go`）：会话按租户解析有效角色——`tenant_members` 显式覆盖优先（`suspended` 直接 403 拒绝会话）→ 否则取隐式最高角色（`principal_credentials` 的 password/external_oidc 凭据（PAT 不算成员资格）、`acl_grants` 的 tenant/workspace/space 授予、`organization_members` 按邮箱匹配）；无法解析时 fail-closed 为 `readonly`。会话 scope 由角色映射：`owner/admin` → `knowledge:read/knowledge:write/publication:publish/admin:manage`；`member` → 去 `admin:manage`；`readonly` → 仅 `knowledge:read`；ToolProfiles 同步（admin→4、member→3、readonly→reader）。PAT 保持自身显式 scope 不变。会话角色写入 15s 缓存，变更成员时按 `(tenant_id, principal_id)` 立即失效；`ListMyTenants`/`SwitchTenant` 同步纳入显式覆盖与 suspended 过滤；`acl_grants` 的 owner 授予映射为 `owner`（不再降级为 admin）。`/api/v1/me` 的 `role` 返回会话有效租户角色。
- 接口（`internal/httpapi/tenant_members.go`，路由在 `router_v2.go`，OpenAPI 同步）：
  - `GET /api/v1/tenant/roles`：静态角色→权限矩阵（含 scopes/tool_profiles/manage_members/manage_owners）与 `current_role`。
  - `GET /api/v1/tenant/members`：admin:manage 才能访问；合并隐式成员来源 + 显式覆盖，返回每人的 `role/base_role/override/status/scopes`，支持 `q` 过滤，按角色高低→姓名排序，`Cache-Control: no-store`。
  - `PUT /api/v1/tenant/members/{principalID}`：设置显式 `role`（owner/admin/member/readonly，兼容 editor/viewer 等旧名）与 `status`（active/suspended）；仅 `owner` 会话或 `admin/*` PAT 可授予/变更 owner 角色；保护最后一个 owner（降级/挂起返回 409）；写 `audit_events`（`tenant.member.role_set`）并失效会话缓存。
  - `DELETE /api/v1/tenant/members/{principalID}`：移除显式覆盖回退隐式角色（同样受 owner 授权与最后 owner 保护），无覆盖返回 404；写 `tenant.member.override_removed` 审计。
- 测试：`internal/auth/tenant_roles_test.go`（角色归一化、scope/tool profile 映射与 fail-closed、权限矩阵顺序与标志、会话上下文按角色、缓存失效、无连接池兜底）；`internal/httpapi/tenant_members_test.go`（覆盖合并、视图 scopes、排序与查询、owner 判定、无 DB 下 403/400/503 与角色矩阵）；`tenant_members_live_test.go`（live 用例：角色解析/覆盖授权/越权 403/最后 owner 409/挂起 403/删除回退/缓存即时失效/审计计数，本地无 Postgres 跳过）。
- 部署与验证：`go vet ./internal/auth ./internal/httpapi`、`go build ./...`、`go test ./internal/httpapi ./internal/mcp ./internal/doc ./internal/auth -count=1` 全过；arm64 引擎已发布（备份 `xingyu-engine.bak-20261223-tenantmembers`），migrator 应用 0028 成功，容器 healthy；OpenAPI 已含新路由、未鉴权 401。生产冒烟（临时 principal + 临时会话 + 真实 owner 会话，35 项全过）：真实 owner 由 `acl_grants owner:tenant` 解析为 owner 且具备完整 scopes；最后 owner 降级/挂起均 409 且未被改动；临时会话依次经历 readonly→member→owner→suspended(403)→admin→移除覆盖回 readonly；成员列表/查询过滤/角色 scopes/参数校验 400/未知 principal 404/重复删除 404 均符合预期；冒烟会话、审计、临时 principal 与覆盖记录已物理清理（`tenant_members` 0）。
- 未覆盖：Web/桌面端成员管理界面（按用户口径暂不做）；跨租户成员邀请流程（当前由管理员按 principalID 显式设置）；live 测试本地未连 Postgres 实跑（已在生产按同路径冒烟覆盖）。

### 2026-12-23 模板市场 MCP 工具封装（`template_list` / `template_get` / `template_apply`）

- 背景：模板与工作流市场上一轮只做了 REST，Agent 侧通过 MCP 无法发现/应用模板。本轮把共享逻辑抽到 `engine/internal/workflowtpl`（内置目录、`NormalizeDefinition`/`RenderDefinition`/`MissingVariables`/`ScopeFilter`/`Filter`、`ScanTemplateRow`/`SelectColumns`/`UsesCount`/`ValidateConversation` 等），`httpapi/templates.go` 改为类型别名 + 薄包装，REST 行为不变。
- MCP 新增 `templates` 工具集（不挤占 11 个 core 工具，默认 core 不加载，`?toolset=templates` 或 `all` 可见）：
  - `template_list`（reader）：按 `scope=all|official|org|mine`、`q`、`category`、`limit/offset` 列出官方内置 + 租户可见自定义模板，返回紧凑字段（无 `definition`，含 `variables/uses`）。
  - `template_get`（reader）：按 `builtin:<key>` 或 uuid 返回完整模板定义（含 `definition` 与 `uses`）；私有/停用模板对非所有者与管理员返回 not found。
  - `template_apply`（writer）：归一化变量、缺变量报错并列出缺失项、按 `conversation_id` 校验会话成员资格、渲染 `system_prompt/steps/starter_message` 并写入 `workflow_template_uses`，返回 `use_id/rendered/uses`；非 writer profile 直接 403。
- 顺带修正 `toolAllowedByToolset`：未知/新增工具集名（如 `templates`）此前对不匹配工具会误回落 core 工具，现在显式标记已识别，过滤结果只含该工具集工具。
- 测试：新增 `engine/internal/mcp/workflow_templates_test.go`（工具集可见性/profile/注解、无 DB 下列表与内置详情、参数校验、缺变量、writer 限制、无 DB 503 兜底）；更新 `compact_test.go` 总工具数 34→37 并断言 `templates=3`。`go vet ./internal/workflowtpl ./internal/mcp ./internal/httpapi`、`go build ./...`、`go test ./internal/httpapi ./internal/mcp ./internal/doc ./internal/auth ./internal/workflowtpl -count=1` 全过。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-mcptemplates`），容器 healthy；生产 MCP 冒烟 13/13 通过（`?toolset=templates` 恰 3 个工具、默认 core 仍 11 且不含 template_*、official 列表 5、`q=复盘` 命中 incident-review、内置详情 3 步 2 变量、非法 scope/缺变量/坏 conversation_id/未知 uuid/未知会话/未暴露 `template_delete` 均按预期报错、`template_apply` 成功渲染并累加 uses）；REST `/workflow-templates?scope=official` 与详情回归正常；冒烟产生的 usage 行已物理清理（`workflow_template_uses` 0 / `workflow_templates` 0）。
- 未覆盖：模板的创建/更新/删除/停用仍只走 REST（MCP 仅开放发现、读取、应用）；Web/桌面端界面按用户口径暂不做。

### 2026-12-23 MCP 会话消息搜索（`conversation_search`，Phase 2 / §12 P1-4）

- 背景：会话消息搜索此前只有 REST（`/api/v1/conversations/{id}/messages/search` 与 `/api/v1/conversations/messages/search`），Agent 经 MCP 只能整段翻 `conversation_read`，无法按关键词回忆历史决策/结果。本轮补 MCP 侧搜索工具（仅引擎，不改页面）。
- 新增 `engine/internal/mcp/conversation_search.go`：工具 `conversation_search`（Profile `reader`，Toolset `rooms`，不挤占 11 个 core，需 `?toolset=rooms` 或 `all` 加载；受 `conv_search` feature flag 控制）。
  - 入参：`q`（必填，大小写不敏感子串，≤200 字符，`%`/`_`/`\` 按字面量转义）、`conversation_id` 或 `room`（可选，限定单会话）、`for_agent`（可选，按该 Agent 的活跃成员资格限定范围；不传则按调用者的人类成员资格）、`limit`（默认 20，上限 50）、`before`（消息 id 游标，最新优先 keyset 分页）、`max_body_chars`（默认 480，上限 4000）、`full`（取全文）。
  - 语义与 REST 对齐：排除 `retracted` / `compacted` 消息与已软删会话；限定会话时校验活跃成员资格（`for_agent` 校验 `member_type='agent'`，否则校验 `member_type='human'` + `EffectiveUserID`），不满足返回 404 conversation not found；不限定时只搜索调用者（或 `for_agent`）为活跃成员的会话，且只返回有会话关联（join 未删除会话）的消息。
  - 返回：`messages`（`id/message_id/conversation_id/room/conversation_title/conversation_kind/kind/status/from_agent/to_agent/to_agents/broadcast/mentions/body/truncated/at/reply_to_id/model/session`）、`total/limit/has_more/next_cursor/q`、`scope`（`all` 或 `conversation` + `conversation_id/room/conversation_title/conversation_kind`）与 `hint`。
- 注册：`server.go` 的 `NewServer` 追加 `finalizeToolDefs(append(workflowTemplateTools(), conversationSearchTool()))`，`callTool` 增加 `conversation_search` case；`prompts_resources.go` 产品手册的 `rooms` 工具集清单与 Agent Desk 小节同步说明；`docs/guides/2026-12-23-agent-desk-guide.md` 补充条目。
- 测试：新增 `internal/mcp/conversation_search_test.go`（工具集可见性与注解、core 仍 11 且不含该工具、reader 可见；q 必填 / conversation_id 与 before 校验 / 无 DB 503；feature flag 关闭返回 feature disabled）；新增 `conversation_search_live_test.go`（live：限定会话分页、按 room、人类 vs Agent 非成员隔离、已撤回/折叠/删除会话排除、LIKE 通配符字面量、正文截断与 full、跨会话 before 游标 400、未知会话 404；本地无 Postgres 跳过，已在生产按同路径冒烟覆盖）；`compact_test.go` 总工具数 37→38 并断言 `rooms=4`。`gofmt`、`go vet ./internal/mcp`、`go build ./...`、`go test ./internal/mcp ./internal/httpapi ./internal/doc ./internal/auth ./internal/workflowtpl -count=1` 全过。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-csearch`），容器 healthy，无新迁移；生产数据播种 3 个临时会话（A：owner+agy+codex，B：owner+grok，C：已软删）与 9 条消息后，MCP 冒烟 25/25 通过（`?toolset=rooms` 4 工具且含 conversation_search、默认 core 11 不含、`all` 38；参数校验各类报错；A 分页 3+1 与按 room 4 条；人类不限会话 6 条含 B 不含 C；`for_agent=agy` 不限会话仅 A 5 条、限定 B 404、限定 A 5 条；已删会话 404；`100%`/`%` 字面量各 1 条；默认截断 ≤481 字符 `truncated=true`、`full=true` 499 字符；跨会话 before 游标 400）。REST 搜索回归 `/conversations/{id}/messages/search` 返回 4 条。冒烟会话/成员/消息已物理清理（live 会话 0、冒烟消息 0；生产同期真实 Agent 消息未触碰）。
- 未覆盖：搜索仅按正文 `ILIKE` 子串（无分词/全文索引/高亮）；MCP 未暴露跨租户搜索；REST 侧行为保持不变。

### 2026-12-23 MCP 模板写操作（`template_create` / `template_update` / `template_delete`，Phase 2 / 模板市场 V5）

- 背景：模板市场此前 MCP 只封装了只读的 `template_list`/`template_get` 与 `template_apply`，创建/更新/停用仍只能走 REST，Agent 无法自助沉淀团队模板。本轮补齐写操作（仅引擎，不改页面）。
- `engine/internal/mcp/workflow_templates.go` 新增 3 个工具（均 `Profile: writer`、`Toolset: templates`，与 REST 语义对齐）：
  - `template_create`（name、definition 必填；可选 description/category/icon/tags/visibility）：在元数据/可见性/definition 校验通过后才检查 DB（无 DB 返回 503 `db unavailable`）；INSERT `workflow_templates`，返回创建后的模板（含 uuid `id`、自动推断的 `definition.variables`、`is_owner=true`）。
  - `template_update`（id 必填，其余字段可选仅更新传入项；visibility `org|private`、status `active|disabled`）：内置 `builtin:*` 返回 403 `built-in templates are read-only`；非所有者对 `org` 模板 403、对 `private`/已停用模板 404 不泄露存在性；管理员（`IsAdmin`）可改任意模板；返回更新后模板与 `uses`。
  - `template_delete`（id 必填）：软停用（`status='disabled'`），规则同 update（内置只读 403，非所有者 403/404）；返回 `{ok, id, status:"disabled"}`；可用 `template_update(status=active)` 恢复。
- 注册：`server.go` `callTool` 增加 3 个 case；`compact_test.go` 总工具数 38→41、断言 `templates=6`（≤8 上限内）；`prompts_resources.go` 产品手册工具集清单补 `templates` 6 工具并在 Agent Desk 小节加模板说明。
- 测试：`workflow_templates_test.go` 更新工具集断言（6 工具、writer 专属、非只读提示），新增 `TestTemplateWriteValidationWithoutDB`（reader 直接调用 3 个写工具被拒；create 的 name/visibility/definition/step 校验与 503；update 内置只读、id 格式、缺 id 与 503；delete 同规则）；`gofmt`、`go vet ./internal/mcp`、`go build ./...`、`go test ./internal/mcp ./internal/httpapi ./internal/doc ./internal/auth ./internal/workflowtpl -count=1` 全过。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-tplwrite`），容器 healthy，无新迁移；生产 MCP 冒烟 28 项中 27 项通过、1 项为脚本期望写错（tags `["smoke","Smoke"]` 按大小写不敏感去重为 `["smoke"]`，与 REST 一致，属正确行为）：`all`=41、core=11 不含 `template_*`、`templates`=6；create 字段/变量推断、get、scope=mine 命中；apply 缺变量列出 missing_variables、补全后渲染 `Review engine carefully`/`Check engine` 且 uses=1；update 非法 visibility/status、内置只读 403、未知 404、部分更新保留 definition、改 org 后 scope=org 命中、停用后列表隐藏且不可 apply、reenable；delete 内置 403、停用后 owner get 可见 disabled、all 列表隐藏；create 缺 name/空 definition/非法 visibility 校验。REST 回归 `GET /api/v1/workflow-templates?scope=official` 返回 5 个内置模板。冒烟模板与使用记录已物理删除（`workflow_templates`/`workflow_template_uses` 归零）。
- 未覆盖：跨租户公开市场（plan §1.3 第一版不做）；模板重命名唯一性无约束（与 REST 一致，同一租户允许同名模板）。

### 2026-12-23 会话 SSE 按成员隔离 + MCP conversation_send 绑定会话时间线（Phase 1 / Phase 2 收尾）

- 背景：会话事件此前按租户广播，单聊/群聊的 `conversation.message` 等事件会推到同租户所有 SSE 连接（与计划 §6.3「事件只发给会话成员」不符）；同时 MCP `conversation_send`/`room_post` 写 agent 消息时未写 `conversation_id`，Agent 回复不会出现在 REST/Web/桌面端时间线、未读数与搜索中。
- SSE 成员隔离：`events.SSEHub` 新增 `SubscribeScoped(tenantID, principalID)` 与 `BroadcastScoped(tenantID, eventType, payload, recipients)`（`Subscribe`/`Broadcast` 保留为不限范围订阅/广播，供内部与 presence 使用）；`GET /api/v1/events/stream` 改为按 `pc.EffectiveUserID()` 订阅；`principalID` 不在 recipients 内的连接收不到该事件。
- 会话事件全部改走成员范围广播：新增 `httpapi/conversation_sse.go`（`conversationEventRecipientsTx`/`conversationEventRecipients`/`broadcastConversationEvent`/`broadcastConversationEventRoles`，成员查询失败 fail-closed 不广播）；覆盖发消息、自动纪要、撤回、置顶/取消、任务流转、加成员、改角色、改会话资料、转让群主、删除会话；退群/移除成员/解散群在事务内先取成员列表再变更，保证当事人也收到最后一条事件；入群申请 `conversation.join_request` 只推送给群主/管理员；移除成员新增 `conversation.updated(removed_member)` 事件；入群邀请自动/审批通过改成员范围。
- MCP：`EventBroadcaster` 接口新增 `BroadcastScoped`；`handleRoomPost` 支持 `conversation_id`（校验 uuid 且会话未删除），未显式传入时按 `room` 反查未删除会话并写入 `conversation_id`、刷新会话 `updated_at`，事务后向会话成员广播 `conversation.message`（会话消息不再发租户级 `war_room.message`）；`handleConversationSend` 透传解析后的 `conversation_id`，未指定 `kind` 时默认 `chat`（与 REST 一致），`room_post`/`conversation_send` 允许 `kind=chat`；`conversation_task` 事件改为成员范围；`conversation_send` 工具 schema 枚举补 `chat`，产品手册同步。
- 顺带修复：`POST /api/v1/conversations` 复用/恢复已有 DM 时返回的 `room` 改为会话实际存储的 room key（此前返回新生成的 uuid，与真实 room 不一致）。
- 测试：`events/sse_hub_test.go`（按成员过滤、空 recipients 不投递、租户广播仍达 scoped 订阅者、内部订阅者可达、退订关闭通道）；`httpapi/conversation_sse_test.go`（成员 principal 解析跳过 agent handle/非法值/重复/nil）；`mcp/conversation_send_test.go`（非法 conversation_id 400、无 DB 503 fail-closed、仅 room 发送无 DB 503）；`gofmt`、`go vet`、`go build ./...`、离线全量测试（events/mcp/httpapi/doc/auth/workflowtpl）全过。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-ssescope`），容器 healthy，无新迁移；生产冒烟 11/11 通过：创建临时 DM → SSE 连接成员收到 `connected` → MCP `conversation_send(conversation_id)` 默认 kind=chat 成功并返回 `conversation_id` → REST 时间线可见该 agent 消息且 kind=chat → 成员 SSE 收到 `conversation.message` → 仅传 `room` 的 `conversation_send` 同样绑定会话并出现在时间线 → 会话发送未产生租户级 `war_room.message` → 非法 `conversation_id` 被拒绝。冒烟会话/消息/事件/已读状态已物理清理（`agent_conversations` 恢复 3 行、冒烟消息 0 行），临时文件已清。
- 未覆盖：仅用单 principal PAT 验证「成员可收到」，非成员收不到由 `SSEHub` 单测覆盖（生产无第二人类账号 PAT 可测）；`war_room.*` 事件仍为租户级（作战室本身是租户范围协作）。

### 2026-12-23 会话已读游标事件 `conversation.read`（Phase 1 协议 §6.3 收尾：多端未读同步）

- 背景：计划 §6.3 的事件清单包含 `conversation.read`（已读游标变化），但此前推进已读游标后没有任何事件，同一用户的多端（Web/桌面端/多标签页/旧作战室）未读徽标无法同步，只能刷新或重连。
- 实现：新增 `conversation.read` SSE 事件，**只推给推进游标的用户本人**（`SSEHub.BroadcastScoped` recipients 仅 `pc.EffectiveUserID()`；on-behalf-of 时取被代表用户），不会发给会话其他成员；payload：`conversation_id`、`room`、`reader`、`last_read_id`、`last_read_at`（UTC RFC3339）、`unread`、`source`。
  - REST `POST /api/v1/conversations/{id}/read`：事务内捕获会话 id，游标推进（`last_read_id` 非空）后广播，`source=rest`、`unread=0`。
  - 旧接口 `POST /api/v1/war-room/read`：同一 `agent_room_read_state` 表，事务内反查该 room 对应的未删除会话后广播，`source=war-room`（旧客户端推进的游标也同步给新端）。
  - MCP `room_read`（含 `conversation_read`/`conversation_send` 同一路径）`mark_read=true`：仅当 reader key 是该用户的人类键（`user:<uid>` 或 MCP 默认 `principal:<uid>`）时广播，`source=mcp`，`unread=remaining_unread`；Agent 游标（`agent:<handle>`）、命名游标、其他 principal 以及非会话房间都不触发（`humanReaderPrincipal` 判定）。
- 测试：`httpapi/conversation_sse_test.go` 新增 `conversationReadPayload`（UTC 格式、nil 会话/游标返回 nil）与 `selfRecipients`（nil/零 principal、actor、on-behalf-of 只发被代表用户）；`mcp/conversation_read_test.go` 新增 `humanReaderPrincipal` 11 种 reader key 与 `announceHumanConversationRead` 无 SSE/无 DB 降级测试（Agent 游标不广播、不 panic）；`gofmt`、`go vet ./internal/httpapi ./internal/mcp`、`go build ./...`、离线全量测试（events/mcp/httpapi/doc/auth/workflowtpl）全过。产品手册 §4 Realtime 同步补 `conversation.read` 说明。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-sseread`），容器 healthy，无新迁移；生产冒烟：创建临时 DM（标题 `sseread-smoke`）→ 发消息 → 同一 PAT 的 SSE 连接 → REST 标记已读收到 `conversation.read`（`source=rest`、`conversation_id/room/reader/last_read_id` 与接口响应一致、`unread=0`）→ 再发一条消息 → MCP `room_read(room, unread=true, mark_read=true)` 默认 `principal:` reader 推进游标并收到第二条 `conversation.read`（`source=mcp`、`unread=0`）。脚本唯一 FAIL 为对 `connected` 帧格式的旧假设（服务端 `connected` 帧 data 不含 `event` 字段），不影响事件接收（两条 `conversation.read` 均收到）。冒烟数据已物理清理（读游标 2、事件 1、消息 2、成员 2、会话 1 删除；`agent_conversations` 恢复 3 行、冒烟消息/成员/事件均 0），临时文件已清。
- 未覆盖：生产仅单 principal PAT，「其他成员收不到」由 `SSEHub` 单测与 scoped recipients 实现保证；Web/桌面端前端消费 `conversation.read` 刷新未读徽标按用户口径暂不做页面改动（后端事件已就绪）。

### 2026-12-23 会话 @提及写入站内通知中心（Phase 2 功能：通知中心首次接通真实数据）

- 背景：Web 早已有「通知中心」（`GET /api/v1/notifications`、`POST /api/v1/notifications/{id}/read`，并监听 SSE 自动刷新），但引擎侧 `WebhookService.Notify` 此前零调用方，通知中心永远为空；REST 发消息 @ 了人类成员后对方除未读计数外没有任何通知。
- 实现（`engine/internal/httpapi/conversation_notify.go` + `postConversationMessage` 接线）：
  - 在消息发送事务内复用已有的 `mentionUsers`/`mentionAllActive`/`humanIDs` 计算结果，`conversationMentionNotifyTargets` 生成接收者：普通 @ 取被 @ 的人类成员，`@全体成员`/`@all` 取全部活跃人类成员，均排除发送者（`EffectiveUserID`）、去重、按出现顺序、单条消息上限 100 人；事务内顺带取发送者显示名（`display_name` → `handle`）。
  - 事务提交并广播 SSE 后调用 `notifyConversationMentions` → `Webhooks.Notify` 为每个接收者写一条 `event_type=conversation.mention`：标题「<发送者> 在「<群名/会话名>」@ 了你」或「… @ 了所有人」（无标题时回退「群聊」/「单聊」，无发送者名回退「成员」），正文为消息前 120 字（空白折叠、按 rune 截断加「…」），`resource_type=conversation`、`resource_id=会话 id`。
  - 失败策略：通知写入失败只 `slog.Warn`，不影响消息发送；被禁言成员仍会收到被 @ 通知（与常见 IM 一致）；`Webhooks` 未接线时静默跳过。
- 测试：新增 `httpapi/conversation_notify_test.go`（接收者解析：去重/排除发送者/非法 uuid/nil/@全体成员覆盖/100 上限；正文空白折叠与 rune 截断；标题普通/@全体/空标题回退/空发送者；无 Webhooks 静默 no-op）全过；`gofmt`、`go vet ./internal/httpapi ./internal/mcp`、`go build ./...`、离线全量测试全过。产品手册 §4 与使用指南新增 §4.5 同步说明。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-ssenotify`），容器 healthy，无新迁移。生产冒烟（因生产仅 1 个人类 principal，临时 SQL 插入一个冒烟人类账号 `ssenotify-tmp` 作为第二成员）：创建临时群（群主 + 冒烟人类 + 冒烟 agent）→ 群主发 `@ssenotify-tmp 请看这个 PR\n第二行` → `notifications` 表出现 1 条 `conversation.mention`：标题「星屿 在「ssenotify-smoke」@ 了你」、正文「@ssenotify-tmp 请看这个 PR 第二行」（换行折叠）、resource 指向会话；再发 `@全体成员 今晚发版` → 第 2 条标题「星屿 在「ssenotify-smoke」@ 了所有人」；群主本人 `GET /api/v1/notifications` 仍为空（不通知发送者）。冒烟临时账号/群/通知/成员/消息/事件已物理清理（`principals=1`、`notifications=0`、`agent_conversations=3`，冒烟行全 0），临时文件已清。
- 未覆盖：MCP `room_post`/`conversation_send` 暂未解析 `@human` 提及（MCP 工具无 `mentions` 入参，仅 REST 发消息产生人类 @通知）；前端「通知中心」页无需改动即自动刷新显示（SSE onmessage 触发 refresh）。

### 2026-12-23 MCP 会话消息提及解析（Agent 可 @ Agent / @ 人类并触发通知，补齐 mentions 列与路由）

- 背景：MCP `conversation_send` / `room_post` 此前完全不解析 `mentions` 与正文 `@handle`：工具文档写着「group chat supports @handle mentions」但实际未落到 `agent_room_messages.mentions` 列（导致 MCP 消息在 `room_read(for_agent=...)` 的 mentions 过滤、`conversation_search` 的 mentions 输出中缺失），未按被 @ 的 Agent 路由，也不会为被 @ 的人类成员生成 `conversation.mention` 通知（上轮遗留的 MCP 缺口）。
- 实现（新增 `engine/internal/mcp/conversation_mentions.go`，接线 `war_room.go` `handleRoomPost`）：
  - 仅对绑定会话的消息（`conversation_id` 或 room 命中 `agent_conversations`）解析：在发送事务内读取会话 `title`/`kind` 与所有活跃成员（`agent_conversation_members.left_at IS NULL`）。
  - Agent 提及：`mentions[]` 与正文 `@handle` 仅匹配活跃 Agent 成员（大小写不敏感、去重、忽略 `@all`/`@全体成员`/`@所有人` 等全体 token）；写入 `agent_room_messages.mentions` 列；当未显式指定 `to_agent`/`to_agents`/`broadcast`（且未用 `to_human`）时，按被提及的 Agent 自动路由（`to_agent` 单值 + `to_agents` 列表，与 REST `resolveConversationRecipients` 的提及分支一致）。
  - 人类提及：`mentions[]` 与正文 `@handle` / `@显示名`s 仅匹配会话内活跃人类成员（`principals.principal_type='user' AND status='active'`），支持 principal uuid；写入 `meta.mention_users`，并在事务提交/SSE 广播后为每个被提及人类写一条 `conversation.mention` 通知（标题「<from_agent> 在「<会话名>」@ 了你」，空会话名按 `dm`→「单聊」/其他→「群聊」、空发送者→「成员」；正文消息前 120 字空白折叠截断；排除发送者/被代表用户、去重、上限 100；写入失败只记日志不影响发消息；MCP 不支持人类 `@全体成员`，请用 `broadcast=true` 通知 Agent、人类 @全体成员 仅限 REST 群主/管理员）。
  - 输出新增可选 `mentions`（Agent 提及规范 handle 列表）与 `mention_users`（被提及人类 uuid 列表）；`conversation_send` 与 `room_post` 的 MCP 工具 schema 增加 `mentions: string[]` 并更新描述，产品手册 §4 与使用指南 §4.5 同步说明。
- 测试：新增 `internal/mcp/conversation_mentions_test.go`（`mcpNormalizeMentions`、`mcpExtractHandleMentions`、`mcpExtractDisplayNameMentions`、`conversationMentionSnippet`、`conversationMentionNotification`、`conversationMentionTargets` 排除发送者/去重/非法 uuid/100 上限、`TestNotifyConversationMentionsNoop`）；`gofmt`、`go vet ./internal/mcp ./internal/httpapi`、`go build ./...`、离线全量测试（events/mcp/httpapi/doc/auth）全过，工具数量/描述治理测试（compact_test）仍过。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-mcpmention`），容器 healthy，无新迁移。生产冒烟（临时 SQL 插入人类冒烟账号 `mcpmention-tmp` 作第二成员）：REST 建临时群 `mcpmention-smoke`（群主 + 冒烟人类 + Agent `agy-app`）→ MCP `conversation_send(from_agent=claude-smoke, body="@MCP通知冒烟 请看一下这个 PR\n@agy-app 同步一下", mentions=["mcpmention-tmp"])` 返回 `mentions=["agy-app"]`、`mention_users=[<冒烟人类 uuid>]`、`to_agent=agy-app`、`to_agents=[agy-app]`、`broadcast=false`；DB 核对 `agent_room_messages.mentions={agy-app}`、`metadata.mention_users=["<冒烟人类 uuid>"]`、`notifications` 表仅 1 条（recipient=冒烟人类，`conversation.mention`，标题「claude-smoke 在「mcpmention-smoke」@ 了你」，正文换行折叠），群主（发送者）通知数 0。冒烟数据已物理清理（notifications/事件/消息/成员/会话/临时 principal 全部删除；`principals=1`、`notifications=0`、`agent_conversations=3`、冒烟行全 0），本地/远端临时文件已清。
- 未覆盖：MCP 不支持人类 `@全体成员` 通知（安全考虑仅 REST 群主/管理员可用）；Agent 被 @ 后自动回复/任务回传链路仍依赖外部 relay，未在生产触发验证。

### 2026-12-23 会话/房间消息幂等发送（`client_msg_id`，REST + MCP）

- 背景：REST `POST /api/v1/conversations/{id}/messages` 与 MCP `conversation_send` / `room_post` 此前都没有幂等键：Agent relay 或客户端在超时后重试会重复发消息、重复广播 SSE、重复触发 `conversation.mention` 通知与任务卡片。
- 迁移 `engine/migrations/0029_message_client_msg_id.sql`：`agent_room_messages.client_msg_id TEXT` + 部分唯一索引 `agent_room_messages_client_msg_uidx (tenant_id, room, client_msg_id) WHERE client_msg_id IS NOT NULL AND client_msg_id <> ''`（回滚注释随迁移）。
- REST：新增 `engine/internal/httpapi/conversation_idempotency.go`（`ClientMsgIDMaxLen=128`、`normalizeClientMsgID` 去空白/长度/控制字符校验返回 400、`isClientMsgIDUniqueViolation`、`findConversationMessageByClientMsgID`）。`postConversationMessageRequest` 增 `client_msg_id`；`conversationMessage` 与 `conversationMessageCols`/`scanConversationMessage` 增 `client_msg_id`（消息列表/详情/搜索/摘要回显）。发送事务在 `requireConversationMember` 之后、禁言/慢速/归档校验之前按 `(tenant, room, client_msg_id)` 查已有消息：命中则返回 200 `{data, id, at, deduplicated:true}`，不发 SSE、不触发通知与自动纪要；`INSERT` 增写 `NULLIF(client_msg_id,'')`；并发重试撞唯一索引（23505 且约束名匹配）时重新查询并返回胜出消息。不带 `client_msg_id` 时行为不变。
- MCP：新增 `engine/internal/mcp/conversation_idempotency.go`（`mcpNormalizeClientMsgID`、`isMCPClientMsgIDUniqueViolation`、`findRoomPostByClientMsgID`、`roomPostDeduplicatedOutput`）。`handleRoomPost` 输入增 `client_msg_id`（`conversation_send` 经透传同样支持，`room` 取会话实际 room key），在会话绑定之后、人类指派/提及解析/relay 预检之前查重：命中直接返回原 `message_id`/`room`/`from_agent`/`to_agent`/`to_agents`/`broadcast`/`kind`/`status`/`created_at`/`conversation_id`/`mentions` 与 `deduplicated:true`，跳过 SSE 广播与 `conversation.mention` 通知；`INSERT` 增 `client_msg_id` 列；唯一索引冲突同样回查返回胜出消息。`room_post`/`conversation_send` 工具 schema 增 `client_msg_id` 并更新描述，产品手册 §4 与使用指南同步。
- 测试：`internal/httpapi/conversation_idempotency_test.go`（去空白、128 字符（含多字节）上限、129 字符 400、控制字符 400、唯一索引错误匹配/包裹/其他约束）；`internal/mcp/conversation_idempotency_test.go`（校验、唯一索引匹配、去重输出字段与广播/空数组/省略字段）。`gofmt`、`go vet ./internal/mcp ./internal/httpapi`、`go build ./...`、离线全量（events/mcp/httpapi/doc/auth）全过，含工具数量/描述治理测试。
- 部署与生产验证：arm64 引擎与 **migrator 镜像**（须另外执行 `docker compose --env-file .env.prod -f docker-compose.oracle.yml build migrator` 才会用上新内嵌迁移）均已构建，migrator 应用 0029 成功（`schema_migrations` 最新 `0029_message_client_msg_id.sql`，列与唯一索引各 1），容器 healthy；备份 `xingyu-engine.bak-20261223-clientmsg`/`-clientmsg2`、`xingyu-migrate.bak-20261223-clientmsg`。生产冒烟 15 项中 14 项通过、1 项为脚本断言时机写错（消息列表查询早于 MCP 发送；DB 复核确认共 4 条幂等消息无重复）：REST 首次 201 并回显去空白后的 `client_msg_id`；同 key 重试（改正文）返回 200 + 原消息原文 + `deduplicated=true`；6 个并发同 key 请求得到 1×201 + 5×200 `deduplicated=true` 且同一 id；>128 字符/控制字符 400；同 key 在另一会话正常 201 新消息；MCP `conversation_send` 首次成功、重试返回原 `message_id` + `deduplicated=true`、>128 报错；MCP 用 REST 的 key 重试返回 REST 那条消息（跨路径同 room 去重）。冒烟临时会话/消息/成员/事件已物理清理（`agent_conversations=3`、冒烟消息 0、`notifications=0`），本地与远端临时文件已清。
- 未覆盖：幂等键按 `(tenant, room, client_msg_id)` 隔离（未按发送者再分；同房间内同 key 视为同一次发送，符合幂等语义）；已撤回/被 supersede 的消息仍占用 key（重试返回原墓碑消息）；未加过期清理（消息表本身长期保留）；MCP 的 `client_msg_id` 未在 `room_read`/`conversation_read` 输出中额外暴露（仅 REST 消息结构回显）。

### 2026-12-23 会话消息外发 Webhook（`conversation.message` → outbox → webhook_dispatcher）

- 背景：Webhook 基础设施（`webhooks` / `webhook_deliveries` / outbox worker `webhook_dispatcher` + HMAC-SHA256 签名）早已存在，但只有文档事件（`document.updated` 等）进入 outbox；租户给外部集成订阅 `conversation.message` 永远收不到任何投递。
- 事件发射（`engine/internal/events/outbox.go` 新增 `EmitWebhookOnlyTx`）：在调用方租户事务内先查本租户是否存在启用且订阅该事件（或 `*`）的 Webhook（`SELECT EXISTS ... webhooks WHERE enabled`），没有则不写 outbox（零开销、不污染 outbox）；有则仅以 `webhook_dispatcher` 为消费者调用 `EmitTx`（不调度 `sse_hub` 消费者，避免绕过会话成员 SSE 隔离造成租户级泄漏）。
- REST（`engine/internal/httpapi/conversation_webhooks.go` 新增 + `postConversationMessage` 接线）：发送并广播 SSE/通知后，best-effort 调用 `emitConversationMessageWebhook`，写 `EventEnvelope{EventType:"conversation.message", AggregateType:"conversation", AggregateID:会话id, SchemaVersion:1}`；payload 由纯函数 `conversationMessageWebhookPayload` 生成：`conversation_id/room/conversation_title/conversation_kind/message_id/kind/status/from_agent/to_agent/to_agents/broadcast/mentions/body/created_at`，有则带 `mention_users/client_msg_id/reply_to_id/session/model/sender_principal_id`（REST 发送人 principal）。幂等重试（`deduplicated` 提前返回）不会重复外发；失败只记 `slog.Warn` 不影响发送。
- MCP（`engine/internal/mcp/conversation_webhooks.go` 新增 + `handleRoomPost` 接线）：会话绑定的 `conversation_send`/`room_post` 在成员 SSE 广播与 `conversation.mention` 通知之后调用 `emitConversationMessageWebhook`，payload 由 `conversationWebhookMessage.payload()` 生成（无 `sender_principal_id`，`from_agent` 为 Agent handle；`to_agent`/`to_agents`/`mentions`/`mention_users`/`client_msg_id` 等同上）；未绑定会话的纯 war-room 消息不外发；幂等重试返回 `deduplicated` 时不外发。
- 文档：产品手册 §4 新增 Outbound webhooks 条目与事件字段说明；`docs/guides/2026-12-23-agent-desk-guide.md` 新增「会话消息外发 Webhook」条目。
- 测试：新增 `internal/httpapi/conversation_webhooks_test.go`（payload 全字段、定向/广播推断、空数组归一化、可选字段省略、显式 broadcast）；`internal/mcp/conversation_webhooks_test.go`（同上，MCP 消息含 `mention_users`/换行正文）。`gofmt`、`go vet ./internal/events ./internal/httpapi ./internal/mcp`、`go build ./...`、离线全量（events/mcp/httpapi/doc/auth）全过。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-whconv`），容器 healthy，无新迁移。生产冒烟：建临时群 + `POST /api/v1/webhooks`（订阅 `["conversation.message"]`，目标 `https://example.com/xingyu-webhook-smoke-*`）→ 建 Webhook 前的消息不产生 outbox（`oe_count=2` 而非 4）；建 Webhook 后 REST 发消息（`to_agent=agy-app`、`mentions=["agy-app"]`、`client_msg_id`、`kind=dispatch`）与 MCP `conversation_send` 各产生 1 条 `outbox_events`，payload 字段核对（`message_id`、`from_agent=human`/`claude-smoke`、`to_agent=agy-app`、`broadcast=false`、`mentions`、`body`、`conversation_title/kind`、`client_msg_id`、`sender_principal_id`）全部正确；同 key 幂等重试返回 `deduplicated=true` 且未新增 outbox 事件；`outbox_deliveries` 仅 2 条且 `consumer_name=webhook_dispatcher`（无 `sse_hub` 消费者、无租户级泄漏），均 `succeeded`；`webhook_deliveries` 有 2 条投递记录（example.com 对 POST 返回 405，记为 failed 并留存响应摘要，证明签名请求已实际发出）。冒烟会话/消息/成员/事件/Webhook/投递/outbox 行已物理清理（`webhooks=0`、`conversation` 遗留 outbox=0、`agent_conversations=3`、`notifications=0`），本地与远端临时文件已清。
- 未覆盖：`conversation.task`/`conversation.updated` 等其它会话事件暂不外发（仅 `conversation.message`）；Webhook 投递仍为单次尝试 + 既有连续失败 10 次熔断，无重试退避；Webhook 无按会话过滤（租户级订阅）；生产冒烟目标为 example.com（未验证 2xx 成功投递响应体与 HMAC 验签，验签逻辑沿用既有 `DeliverEvent` 单测/实现）。

### 2026-12-23 站内通知中心后端升级（未读计数 + 游标分页 + 全部已读，REST）

- 背景：`GET /api/v1/notifications` 此前固定返回最近 50 条（`unread_only=true` 过滤），没有分页游标、没有未读总数、也没有「全部已读」；Web「通知中心」只能靠提示「仅显示最近 50 条通知」兜底。
- 服务层（`engine/internal/events/notifications.go` 新增）：`NotificationListOptions{UnreadOnly, Limit, BeforeAt, BeforeID}`、`NotificationPage{Notifications, UnreadCount, HasMore}`、`(*WebhookService).ListNotificationsPage`（`ORDER BY created_at DESC, id DESC`，keyset 条件 `(created_at, id) < ($cursor)`，取 `limit+1` 判断 `has_more`，并在同一租户事务里查 `unread_count = COUNT(*) WHERE recipient_id=当前用户 AND is_read=FALSE`，不受 `unread_only` 与 cursor 影响）；`normalizeNotificationLimit`（≤0→50，>200→200）。新增 `(*WebhookService).MarkAllRead`（`UPDATE notifications SET is_read=TRUE WHERE recipient_id=$1 AND is_read=FALSE`，返回变更行数）。旧 `ListNotifications` 改为委托 `ListNotificationsPage`（limit 50），签名不变（`internal/e2e_test.go` 调用不受影响）。
- REST（`engine/internal/httpapi/notifications.go` 新增，`router_v2.go` 接线）：`GET /api/v1/notifications` 支持 `limit`（默认 50、最大 200，无法解析/≤0 回退默认，与既有列表接口一致）、`cursor`（不透明 keyset，格式同会话游标；非法 cursor 返回 400）、`unread_only`（`true/1/yes`，大小写不敏感）；响应在保留原有 `notifications` 数组（旧客户端兼容）的基础上新增 `unread_count`、`has_more`、`next_cursor`（仅 `has_more=true` 时有值，指向本页最后一条）。新增 `POST /api/v1/notifications/read-all` → `{status:"read", marked:<n>, unread_count:0}`；`POST /api/v1/notifications/{id}/read` 保持不变。`openapi.go` 增补条目。
- 文档：`docs/guides/2026-12-23-agent-desk-guide.md` §4.5 新增「通知中心列表能力」条目。
- 测试：新增 `internal/events/notifications_test.go`（limit 归一化）、`internal/httpapi/notifications_test.go`（cursor 往返与非法值、`parseNotificationListQuery` 全部参数分支与 400 校验、`notificationListResponse` 空页/满页/末页与 `unread_count`）；`gofmt`、`go vet ./internal/events ./internal/httpapi ./internal/mcp`、`go build ./...`、离线全量（events/mcp/httpapi/doc/auth/workflowtpl）全过。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-notifpage`，无新迁移），容器 healthy。生产冒烟（在 `notifications` 为 owner 预置 3 条未读 `conversation.mention` 通知——通知生成路径已在前几轮生产验证；本轮冒烟中先试用 PAT 身份的 MCP `conversation_send` `@xingyu` 时发现发送者=被 @ 用户会被正确去重不通知自己，故改为直接种数据测接口）：`limit=2` 返回最新 2 条（顺序「3、2」）+ `unread_count=3` + `has_more=true` + 非空 `next_cursor`；带 `cursor` 第二页返回第 3 条 + `has_more=false` + `next_cursor=""` + `unread_count` 仍为 3，两页不重叠；`limit=9999` 被钳制返回 3 条；`unread_only=true` 返回 3 条未读；`cursor=garbage` → 400；单条 read 后未读=2；`read-all` 返回 `marked=2, unread_count=0`，再查 `unread_only=true` 为 0 条，再次 `read-all` 幂等 `marked=0`；全量列表 3 条已读、旧字段（`id/is_read/event_type`）不变。冒烟通知与临时会话已物理清理（`notifications=0`、`agent_conversations=3`、无 `notifpage-smoke` 残留），本地/远端临时文件已清。首次失败尝试创建并软删之外还顺带物理清理了该临时群（含 3 条消息、成员、事件）。
- 未覆盖：MCP 侧仍无通知列表/已读工具（仅 REST）；未提供单独 `GET /api/v1/notifications/unread-count` 轻量接口（列表响应已带 `unread_count`）；`POST /api/v1/notifications/{id}/read` 对不存在/非本人 id 的错误信息仍为通用错误（本轮未改）。

### 2026-12-23 MCP 会话管理工具 `conversation_manage`（建群/建单聊/加人/移人/改标题，补齐 MCP 对等）

- 背景：此前 Agent 只能通过 REST/Web/桌面端建会话与管理成员（`POST /api/v1/conversations`、成员增删、`PATCH /conversations/{id}`），MCP 侧只有 `conversation_list/read/send/search/task`，Agent 无法自行拉群把人类或其他 Agent 拉进来协作。
- 新工具（`engine/internal/mcp/conversation_manage.go` 新增，`server.go` 注册到 `rooms` 工具集、writer profile，`?toolset=rooms` 或 `all` 加载；工具总数 41→42、`rooms` 4→5，`compact_test.go` / `conversation_search_test.go` 治理断言同步更新）：
  - `action=create`：`kind=group`（默认）或 `kind=dm`（`members[]` 必须恰好 1 个其他成员）；调用者（人类账号 `pc.EffectiveUserID()`）自动成为 `human` owner 成员；`members[]` 接受 `"agent:<handle>"`、`"human:<uuid>"`，裸值按 Agent handle 处理，`@` 前缀忽略，Agent handle 小写归一，重复项（大小写/@ 不敏感）自动去重，非法条目整单 400，每条请求上限 50 人；人类成员必须为活跃 user principal 否则 404；`title` 可省略（`单聊 · <peer>` / `群聊 · a, b` / `群聊`），≤80 字；`dm` 按 `dm_key = sorted(type:lower(id))|...` 查找既有会话（含已软删）原地复用/恢复并返回 `created=false`（恢复时写 `conversation.restored` 审计）。
  - `action=add_members`：`conversation_id` 或 `room` + `members[]`；群要求调用者有效角色为 owner/admin（由人类成员身份与 `from_agent` 对应 Agent 成员身份取较高者），DM 任意成员可加（与 REST 一致）；upsert 成员（`left_at=NULL`、role 重置 member、解除禁言）；写 `member.added` 审计并广播 `conversation.updated {added_members}` 给会话成员。
  - `action=remove_member`：`member`（`agent:<handle>` / `human:<uuid>`）；不能移除自己（人类调用者）、群主不可被移除、管理员不能移除其他管理员、目标非活跃成员 → 404 `member not found`；先取成员收件人快照再关闭 `left_at`，提交后向（含被移除者在内的）成员广播 `conversation.updated {removed_member}`；写 `member.removed` 审计。
  - `action=rename`：写 `title`（必填、≤80 字），受 `conv_rename` 特性开关控制（关闭时 404 `feature disabled: conv_rename`），群要求 owner/admin；写 `conversation.updated` 审计并广播 `conversation.updated {title}`。
  - 非成员对任何目标动作一律 404 `conversation not found`（不泄露存在性）；所有审计事件 `actor_type=human`、`detail.via=mcp`；返回体含 `conversation_id/room/title` 与最新活跃 `members`（`member_type/member_id/role`）。
- 文档：产品手册 §0/§4（`rooms` 工具列表加 `conversation_manage`，§4 新增条目）、`docs/guides/2026-12-23-agent-desk-guide.md` §3 新增「Agent 侧会话管理」条目。
- 测试：新增 `internal/mcp/conversation_manage_test.go`（工具治理/rooms 工具集/reader 不可见、无 DB 校验与 503、`conv_rename` 开关、`parseConversationMemberSpec` 14 组、`parseConversationMemberList` 去重/跳过自己/非法 400/50 上限、`conversationDMKey` 与默认标题、`bestConversationRole`/角色排序）；`gofmt`、`go vet ./internal/events ./internal/httpapi ./internal/mcp`、`go build ./...`、离线全量（events/mcp/httpapi/doc/auth/workflowtpl）全过。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-convmanage`，无新迁移），容器 healthy。生产冒烟（MCP `POST /mcp?toolset=rooms`）：`conversation_manage` 在 `rooms` 工具列表可见；create group（`agent:agy-app`、`agent:claude-smoke`）→ `created=true`、3 成员、创建者 human owner；非法成员条目 400、dm 传 2 个其他成员 400、未知 action 400、对不存在会话 add_members → 404；add_members（含大小写/@ 重复项）→ 列表内去重后 `added=2`、成员 4 人、无重复活跃成员；rename → 返回新标题且 REST `GET /conversations/{id}` 读到新标题与 4 名成员（REST/MCP 数据互通）；remove_member 移除 Agent 后剩 3 人、移除自己 → 400 `cannot remove yourself`、再移除另一 Agent 剩 2 人、移除不在会话的成员与已移除成员均 404 `member not found`；`room` 作为目标 add_members 成功；create dm（临时 Agent `manage-smoke-agent`）→ `created=true`、标题「单聊 · manage-smoke-agent」、2 成员，再次 create 同 pair → `created=false` 且同 `conversation_id`，dm 中 remove_member 允许（剩 1 人）。冒烟产生的 2 个会话及其成员/消息/审计事件已物理清理（`agent_conversations=3`、`smoke_left=0`、`notifications=0`、`agent_conversation_events=0`），本地/远端临时文件已清。
- 说明与未覆盖：`add_members` 的 `added` 与 REST 语义一致，为本次处理（upsert）的成员数（请求内去重后），不是「净新增数」；未提供 `dissolve`/`leave`/`transfer_owner`/禁言/角色变更等其它管理动作（REST 已有，暂未 MCP 化）；未做 `conversation_manage` 的 live Go 测试（本地无 Postgres，生产冒烟按同路径覆盖）。

### 2026-12-23 MCP 站内通知工具 `notification_manage`（列表分页/未读数/标记已读/全部已读，补齐 MCP 对等）

- 背景：站内通知中心（`conversation.mention` 等通知）此前只有 REST 接口（`GET /api/v1/notifications`、`POST /api/v1/notifications/{id}/read`、`POST /api/v1/notifications/read-all`），Agent 通过 MCP 无法查看或清理被调用用户的站内通知（例如被 @ 后并不知道在通知中心有待处理项）。
- 服务层（`engine/internal/events/notifications.go`）：将通知 keyset 游标编解码导出为 `EncodeNotificationCursor` / `DecodeNotificationCursor`（格式不变，REST 与 MCP 共用），导出 `NormalizeNotificationLimit`；新增 `(*WebhookService).MarkReadCounted(ctx, pc, id)`：同一事务内把本人指定通知标为已读并返回剩余未读数，不存在或非本人返回 404 `notification not found`。`httpapi/notifications.go` 的私有游标函数改为委托 events（REST 行为不变）；`POST /api/v1/notifications/{id}/read` 改用 `MarkReadCounted`，响应由 `{status:"read"}` 增补为 `{status:"read", unread_count:<剩余未读数>}`（additive，旧客户端兼容）。
- 新 MCP 工具（`engine/internal/mcp/notification_manage.go` 新增，`server.go` 注册到 `rooms` 工具集、writer profile，`?toolset=rooms` 或 `all` 加载；工具总数 42→43、`rooms` 5→6，`compact_test.go` / `conversation_search_test.go` 治理断言同步更新）：
  - `action=list`：参数 `unread_only?`、`limit?`（默认 50、>200 钳制、非法/≤0 回退默认）、`cursor?`（与 REST 同格式的不透明 keyset，非法 400 `invalid cursor`）；按 `created_at DESC, id DESC` 返回 `notifications`、`unread_count`（不受 unread_only/cursor 影响）、`has_more`、`next_cursor`（仅 has_more=true 有值），响应结构与 REST 完全一致。
  - `action=mark_read`：必填 `notification_id`（uuid，缺失/非法 400 `notification_id must be a uuid`），只标记属于调用主体 `pc.EffectiveUserID()` 的通知，返回 `{status:"read", notification_id, unread_count}`；重复标记幂等；不存在或非本人 404 `notification not found`。
  - `action=mark_all_read`：把调用主体全部未读通知标为已读，返回 `{status:"read", marked, unread_count:0}`，再次调用 `marked=0`。
  - 校验顺序：action/参数校验先于 DB 可用性检查（无 DB 时确定性返回 400 / 503 `db unavailable`）；通知全部按调用主体隔离。
- 文档：产品手册 §0（`rooms` 工具列表加 `notification_manage`）、§4 新增条目；`docs/guides/2026-12-23-agent-desk-guide.md` §4.5 新增「Agent 侧站内通知（MCP `notification_manage`）」并更新单条已读 REST 响应说明。
- 测试：新增 `internal/mcp/notification_manage_test.go`（工具治理/rooms 工具集/reader 不可见、无 DB 校验 400 与 503、`notificationListResult` 空页/分页/游标解码）；`internal/events/notifications_test.go` 增补导出游标往返与 `NormalizeNotificationLimit` 测试；`gofmt`、`go vet ./internal/events ./internal/httpapi ./internal/mcp`、`go build ./...`、离线全量（events/mcp/httpapi/doc/auth/workflowtpl）全过。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-notifmcp`，无新迁移），容器 healthy。生产冒烟（SQL 预置 owner 3 条未读 `conversation.mention` 通知）：`?toolset=rooms` 工具数 6 且含 `notification_manage`；MCP `list limit=2` 返回「3、2」+ `unread_count=3` + `has_more=true` + 86 位 `next_cursor`，带 cursor 第二页返回「1」+ `has_more=false` + `next_cursor=""`，`unread_count` 仍为 3；把 REST `limit=1` 返回的 cursor 直接喂给 MCP list 返回「2、1」（REST/MCP 游标互通）；`unread_only=true&limit=9999` 返回 3 条且无更多；非法 cursor 400、未知 action 400、`mark_read` 缺 id 400；MCP `mark_read` 目标通知 → `unread_count=2`，重复标记仍为 2；随机 uuid → 404 `notification not found`；REST `POST /notifications/{id}/read` 返回 `{status:"read", unread_count:1}`；MCP `mark_all_read` → `marked=1, unread_count=0`，再次调用 `marked=0`；REST `unread_only=true` 最终 0 条。冒烟通知已物理清理（`notifications=0`），本地/远端临时文件已清。
- 说明与未覆盖：工具为 writer profile（与 `conversation_task` 一致，reader 主体不可见，需 writer/admin）；未提供 MCP 侧 `unread_count` 单独查询 action（可用 `list limit=1` 获取）；生产冒烟的「非本人通知」路径通过随机 uuid 的 404 覆盖，未创建第二用户验证跨主体隔离（SQL 条件与 REST 相同的 `recipient_id = EffectiveUserID()`）。
### 2026-12-23 MCP `conversation_manage` 增加 `leave` / `transfer_owner` / `dissolve`（补齐群生命周期对等）

- 背景：REST 已有退群（`POST /conversations/{id}/leave`）、转让群主（`/transfer-owner`）、解散群（`/dissolve`），MCP `conversation_manage` 只有 create/add_members/remove_member/rename，Agent 无法退群、交接群主或解散群。
- `engine/internal/mcp/conversation_manage.go`：工具 enum 扩为 7 个动作（`create,add_members,remove_member,rename,leave,transfer_owner,dissolve`），描述/标题同步更新；新增 `humanConversationMembershipRole` 辅助与三个处理器：
  - `action=leave`：调用者人类账号退出群聊（`left_at=NOW()`，单聊 400 `leave is only supported for group conversations`，群主 400 `group owner must transfer ownership before leaving`）；成员关系关闭前先取收件人，经 `BroadcastScoped` 向全体成员（含本人）广播 `conversation.updated`（`left=true, member_id`）；返回 `{conversation_id, room, left, member_id, via:"mcp"}`。
  - `action=transfer_owner`：`member` 必须为 `human:<uuid>`（缺失/非法/传给自己在连库前即 400，确定性校验先于 DB 可用性检查）；仅群主可执行（否则 403 `only the group owner can transfer ownership`），目标须为活跃人类成员（否则 404 `member not found`），目标已是群主 400 `member is already the group owner`；目标升 `owner`、原群主降 `admin`，审计 `owner.transferred`（`previous_owner_id`），广播 `conversation.updated`（`owner_id/previous_owner_id/member`）；返回 `{conversation_id, room, owner_id, previous_owner_id, via:"mcp"}`。
  - `action=dissolve`：受 `conv_delete` 开关控制（关闭时 404 `feature disabled: conv_delete`，与 rename/`conv_rename` 同模式）；仅群主（403），仅群聊（400）；软删会话（`deleted_at/updated_at`、metadata 记 `dissolved_at/dissolved_by/deleted_by`）、关闭全部成员关系、撤销未用邀请；关闭前先取收件人并广播 `conversation.deleted`（`dissolved=true, dissolved_by`）；审计 `conversation.dissolved`；返回 `{conversation_id, room, dissolved, dissolved_by, via:"mcp"}`。
  - 三个动作均以调用者人类账号身份执行（不因 `from_agent` 的 Agent 成员角色提权），语义对齐 REST 处理器。
- 文档：`prompts_resources.go` 产品手册 §4 `conversation_manage` 条目补充三动作；`docs/guides/2026-12-23-agent-desk-guide.md` 新增「Agent 侧群生命周期」条目。
- 测试：`conversation_manage_test.go` 更新 enum 与动作校验断言，新增 dissolve 的 `conv_delete` 开关测试、transfer_owner 连库前 400（非法目标/转给自己）、三动作无 DB 返回 503；`gofmt`、`go vet ./internal/mcp`、`go build ./...`、离线全量（mcp/doc/events/httpapi/auth/workflowtpl）全过。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-convlife`，无新迁移），容器 healthy。生产冒烟 22 项全 PASS：`?toolset=rooms` 6 工具且 enum/描述含三新动作；连库前校验（agent 目标 400、转给自己 400、未知 action 400）；群 A 创建（3 成员）→ 转让给不存在成员 404 → 群主退群 400 → `transfer_owner` 成功（`owner_id/previous_owner_id/via`）→ 原群主再次转让 403 → REST GET 成员角色已变（临时人类 `owner`、星屿 `admin`）→ admin `leave` 成功 → 重复 leave 404 → 已退群后 dissolve 404；群 B 创建 → 群主退群 400 → REST 建邀请（201）→ `dissolve` 成功 → 重复 dissolve 404 → leave 404 → REST GET 404。DB 核对：群 B `deleted_at` 已置且 `dissolved_by` 正确、活跃成员 0、邀请 1/1 被撤销；群 A 活跃成员仅剩临时人类 owner 与 Agent member；审计事件 `conversation.created`×2、`owner.transferred`、`member.left`、`conversation.dissolved` 均 `via=mcp`。冒烟会话/事件/成员/邀请/临时人类用户已全部物理清理（`0|0`），本地与远端临时文件已删。
- 说明与未覆盖：`changeConversationMemberRole`（角色调整/禁言）仍未 MCP 化；生产冒烟未验证 SSE 推送实际到达（收件人范围逻辑与既有 add/remove 同路径）；解散后 REST GET 404 已验，列表不再出现未单独验。
### 2026-12-23 MCP `conversation_manage` 增加 `update_member`（成员角色与禁言，补齐成员治理对等）

- 背景：REST `PATCH /api/v1/conversations/{id}/members/{memberID}`（`changeConversationMemberRole`）支持群主/管理员调整人类成员角色（admin/member/readonly）与禁言（`muted` / `muted_until`），MCP `conversation_manage` 此前无法设置角色或禁言。
- `engine/internal/mcp/conversation_manage.go`：enum 扩为 8 个动作（`create,add_members,remove_member,rename,update_member,leave,transfer_owner,dissolve`），新增参数 `role`（enum admin/member/readonly）、`muted`（bool）、`muted_until`（RFC3339）；新增 `parseUpdateMemberInput`（连库前确定性校验：至少提供 role/muted/muted_until 之一、`member` 必须为 `human:<uuid>`、`role=owner` → 400 `use transfer_owner to change group ownership`、非法角色 400、`muted_until` 非 RFC3339/已过期 400、不能禁言自己/改自己角色 400）与 `conversationManageUpdateMember`：
  - 仅群聊（400 `roles and mute are only supported in group conversations`），调用者须群主/管理员（人类成员身份或 `from_agent` 对应 Agent 成员身份取较高角色，否则 403）。
  - 目标活跃人类成员 `FOR UPDATE` 查询（不存在 404 `member not found`）；群主不可改（403 `the group owner cannot be changed`）；管理员不能管理其他管理员（403 `only the group owner can manage admins`）也不能授予管理员（403 `only the group owner can manage admin roles`）。
  - 更新 `role/muted/muted_until`；审计 `member.role_changed`（from/to）、`member.muted`（muted_until?）/`member.unmuted`，均带 `via=mcp`；返回 `{conversation_id, room, member:{member_type, member_id, role, muted, muted_until?}, via:"mcp"}` 并向成员范围广播 `conversation.updated`（`member` 载荷）。
- 文档：`prompts_resources.go` 产品手册 §4 `conversation_manage` 条目补 `update_member`；`docs/guides/2026-12-23-agent-desk-guide.md` 新增「Agent 侧成员角色与禁言」条目并在会话管理条目中提及。
- 测试：enum/错误消息断言更新为 8 动作，无 DB 503 列表加入 update_member，新增 8 条连库前校验（role=owner、agent member、全空、非法角色、非法/过期 muted_until、禁言自己、改自己角色）；`gofmt`、`go vet ./internal/mcp`、`go build ./...`、离线全量（mcp/doc/events/httpapi/auth/workflowtpl）全过。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-convroles`，无新迁移），容器 healthy。生产冒烟（临时人类 `22222222-3333-4444-8555-666666666666`、群 `convroles-smoke-a`）全部通过：`?toolset=rooms` 6 工具且 enum/描述/schema 正确；8 项连库前 400 校验；创建群 → 升 admin（REST GET `data.members` 显示 role=admin）→ 降 member → `muted_until` 禁言（`muted=true` 且返回 `muted_until`）→ `muted=false` 解禁（返回无 `muted_until`）→ 设 readonly；非成员 404 `member not found`、不存在会话 404 `conversation not found`。DB 核对：成员行 `role=readonly, muted=f, muted_until=NULL`；审计事件 `conversation.created`、`member.role_changed`×3、`member.muted`、`member.unmuted` 均 `via=mcp`。冒烟会话/事件/成员/临时人类已物理清理（`0|0|0|0|0`），本地临时文件已删。
- 说明与未覆盖：管理员视角分支（admin 不能管理 admin / 不能授 admin）未在生产用第二个管理员 PAT 实跑，逻辑与 REST 同构并由单测覆盖参数校验；`conversation_manage` 至此与 REST 群管理能力（建群/DM、加人、移人、改标题、改角色/禁言、退群、转让群主、解散）对齐。
### 2026-12-23 会话生命周期事件外发 Webhook（`conversation.updated` / `conversation.deleted` / `conversation.task`）

- 背景：外发 Webhook 此前只覆盖 `conversation.message`，成员变更、角色/禁言、改名、任务流转、退群/解散/删除等会话生命周期事件只能靠 SSE 或轮询，外部集成无法订阅。
- 实现（统一出口，不改各处理器的业务逻辑）：
  - REST（`internal/httpapi/conversation_webhooks.go`、`conversation_sse.go`、`conversations.go`）：新增 `ConversationLifecycleWebhookEvents` 白名单与 `emitConversationLifecycleWebhook`（best-effort 写 `outbox_events`，封套 `aggregate_type=conversation`、`aggregate_id=conversation_id`、`event_type=<事件>`、`payload` 为 SSE 载荷并保证含 `conversation_id`；用 `events.EmitWebhookOnlyTx`，无匹配启用 Webhook 零开销）。`broadcastConversationEventRoles` 在 SSE 之前统一发射（SSE 未配置也发射）；新增 `broadcastConversationEventToRecipients`，把 removeMember/leave/dissolve 三处直接 `BroadcastScoped` 收编（先取收件人再关成员关系，Webhook 与 SSE 同源）。
  - MCP（`internal/mcp/conversation_webhooks.go`、`conversations.go`、`conversation_manage.go`）：同样的白名单与 `emitConversationLifecycleWebhook`；`broadcastConversationEvent` 先发射 Webhook 再做 SSE 成员范围广播（原 `s.sse == nil` 早退不再阻止 Webhook，仅要 `appPool` 非空）；新增 `broadcastConversationEventToRecipients` 收编 `conversation_manage` 的 leave / dissolve / remove_member 三处直接广播；`conversation_task` 的 `conversation.task` 事件同样覆盖。
  - 覆盖事件：`conversation.updated`（加人/移人/退群/角色禁言/改名及属性变更/邀请审批）、`conversation.deleted`（删除/解散）、`conversation.task`（claim/complete/retry）；`conversation.created`、`conversation.read`、`conversation.join_request`、`conversation.mention` 不外发。
- 文档：`prompts_resources.go` 产品手册 §4 Webhook 条目改写（生命周期事件与订阅方式）；`docs/guides/2026-12-23-agent-desk-guide.md` 新增「会话生命周期事件外发 Webhook」条目并修正原「暂不外发」表述。
- 测试：新增 `internal/httpapi/conversation_webhooks_test.go` 与 `internal/mcp/conversation_webhooks_test.go`（白名单包含三事件、不含 message/read/join_request/mention；nil Router/Server/nil pool 安全 no-op）；`gofmt`、`go vet`、`go build ./...`、离线全量（mcp/doc/events/httpapi/auth/workflowtpl）全过。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-convwebhook`，无新迁移），容器 healthy。生产冒烟（新建 Webhook 订阅 `conversation.updated` + `conversation.deleted`，target example.com；临时人类 `33333333-4444-4555-8666-777777777777`，群 `convwh-smoke-a`）：POST /webhooks 201 → MCP 建群 → `update_member` 升 admin → `rename` → `dissolve` 全部成功；DB 核对 `outbox_events` 恰好 3 条（`conversation.updated`×2，payload 分别为 member 角色载荷与 title 载荷，`conversation.deleted`×1 含 `dissolved=true`/`dissolved_by`），无 `conversation.created`；`webhook_deliveries` 为 3 条（Worker 已消费并按 Webhook 投递）。冒烟数据已物理清理：webhook_deliveries×3、webhooks×1、outbox_deliveries×3、outbox_events×3、会话事件/成员/会话/临时人类各清零（核对外键残留 `0|0`），本地临时文件已删。
- 说明与未覆盖：`conversation.task` 的 Webhook 走同一 `broadcastConversationEvent` 出口但未在生产单独冒烟（REST/MCP 任务事件均经该出口）；REST 侧 `conversation.task` 与 MCP 侧 task 广播外层仍有 `if SSE != nil` 前置判断（生产 SSE 始终装配，不影响）；无 Webhook 删除 REST 接口，冒烟临时 Webhook 经 SQL 清理。
### 2026-12-23 Webhook 管理 REST API（列表 / 详情 / PATCH / DELETE）

- 背景：外发 Webhook 此前只有 `POST /api/v1/webhooks`，注册后无法查看、改名/换目标/改订阅/启停或删除，Webhook 生命周期只能靠 SQL 手工维护。
- 实现：
  - `internal/events/webhook_manage.go`：新增 `Webhook` 视图（`id/name/target_url/subscribed_events/enabled/consecutive_failures/created_by/created_at`，永不外泄 `signing_secret`/`secret_hash`）、`NormalizeWebhookEvents`（去空白、去空项、去重保序、单条 ≤128 字符、总数 ≤64，空列表 400）、`validateWebhookUpdate`（空更新 400；`name` 去空白非空 ≤200 字符；`target_url` 去空白非空并重新 `security.ValidateExternalURL` SSRF 校验，非法 422；`subscribed_events` 归一化）、`ListWebhooks`（本租户，`created_at DESC, id DESC`）、`GetWebhook`（404 `webhook not found`）、`UpdateWebhook`（单条 `UPDATE ... COALESCE` 部分更新，`enabled=true` 同时清零 `consecutive_failures` 复位熔断，零行 404）、`DeleteWebhook`（同事务先删 `webhook_deliveries` 再删 `webhooks`，零行 404）。`CreateWebhook` 非空 `subscribed_events` 改走 `NormalizeWebhookEvents`（空列表仍用原默认两事件）。
  - `internal/httpapi/webhooks.go` + `router_v2.go`：新增 `GET /api/v1/webhooks`（`{"webhooks":[...],"total":n}`）、`GET /api/v1/webhooks/{id}`、`PATCH /api/v1/webhooks/{id}`、`DELETE /api/v1/webhooks/{id}`（返回 `{"status":"deleted","id":...}`）；均要求 `tenantAdminOK`（owner/admin 会话或带 `admin`/`admin:manage`/`*` scope 的 PAT），否则 403 `SCOPE_INSUFFICIENT`；非法 uuid 400。`POST /api/v1/webhooks` 鉴权与 201 响应不变（仅创建时返回一次 `signing_secret`）。`decodeUpdateWebhookRequest` 用指针区分未提供与显式值。
  - `openapi.go` 补三条路径；`prompts_resources.go` 手册 §4 Outbound webhooks 条目与 `docs/guides/2026-12-23-agent-desk-guide.md` 新增「Webhook 管理 REST API」条目。
- 测试：新增 `internal/events/webhook_manage_test.go`（归一化：trim/去重/保序/空或仅空白 400/超长 400/超 64 条 400；校验：空更新 400、name 去空白与长度边界、loopback target 422 SSRF、空 target 400、合法 target 去空白、events 归一化、enabled=false 透传）与 `internal/httpapi/webhooks_test.go`（JSON 指针解码、非法 JSON/非对象 400、四个管理 handler 无 admin scope 均 403 `SCOPE_INSUFFICIENT`、admin 下非法 uuid 400、`tenantAdminOK` 矩阵）；`gofmt`、`go vet ./internal/events ./internal/httpapi`、`go build ./...`、离线全量 `go test ./internal/mcp ./internal/doc ./internal/events ./internal/httpapi ./internal/auth ./internal/workflowtpl -count=1` 全过。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-whmanage`，无新迁移），容器 healthy。生产冒烟 16 项全 PASS：`GET /webhooks` 200（`webhooks`+`total`）；`POST` 建 `wh-smoke-manage`（订阅含空白与重复项→归一化为 `["conversation.updated"]`）201 且返回 `whsec_` 密钥；`GET/{id}` 200 且无 `signing_secret`/`secret_hash`；列表含该条且无密钥；`PATCH {name, enabled:false}` 200（`target_url` 未变）；`PATCH {enabled:true, subscribed_events:[" conversation.deleted ","conversation.deleted",""]}` 200（归一化为 `["conversation.deleted"]`、`consecutive_failures:0`）；`PATCH target_url=http://127.0.0.1:8080/x` 422 SSRF；`PATCH {}` 400；`PATCH` 空白 events 400；`PATCH` 非法 uuid 400；`GET` 不存在 uuid 404；`DELETE` 200 `{"status":"deleted","id":...}`；删除后 `GET` 404、二次 `DELETE` 404、列表不含。DB 核对 `webhooks|0`、`webhook_deliveries|0`、`wh_named_smoke|0`（删除接口已清理测试 Webhook，无残留）；本地临时 `.sql/.cjs` 已删。
- 未覆盖：非 admin 角色 403 仅单测覆盖（生产只有一个 owner 主体，无第二非管理员 PAT 实跑）；带 `webhook_deliveries` 记录的删除路径未在生产真实投递后实跑（同一事务逻辑：先删历史再删注册）；`POST /api/v1/webhooks` 仍保持原“任意认证主体可创建”，仅 list/get/patch/delete 要求 admin scope。
### 2026-12-23 Webhook 投递历史查询 API（`GET /api/v1/webhooks/{id}/deliveries`）

- 背景：Webhook 管理 API 补齐后，租户管理员仍看不到某个 Webhook 的外发是否成功、接收端回了什么，投递失败只能查 SQL。
- 实现：
  - `internal/events/webhook_deliveries.go`：新增 `WebhookDelivery` 视图（`id/webhook_id/event_id/event_type/http_status/attempt_count/status/response_excerpt/delivered_at`，`http_status` 在未收到 HTTP 响应时为 `null`，`event_type` 左连接 `outbox_events` 取得）、`NormalizeWebhookDeliveryStatus`（空 / `succeeded` / `failed` / `retrying`，其余 400）、`ListWebhookDeliveries`（先校验 Webhook 归属本租户不存在即 404 `webhook not found`；按 `(delivered_at, id)` 做 keyset 倒序分页，`limit` 默认 20 最大 100，可按 `status` 过滤；同事务返回匹配状态过滤的 `total`，`limit+1` 探测 `has_more`）。游标复用通知中心的 `EncodeNotificationCursor`/`DecodeNotificationCursor` 格式。
  - `internal/httpapi/webhooks.go` + `router_v2.go`：新增 `GET /api/v1/webhooks/{id}/deliveries`，要求 `tenantAdminOK`（否则 403 `SCOPE_INSUFFICIENT`），非法 uuid 400，`status` 非法 400，`cursor` 非法 400，`limit` 非数值或 ≤0 回落默认 20、超过 100 截断；响应 `{"webhook_id","deliveries":[...],"total","has_more","next_cursor"}`（`next_cursor` 仅 `has_more` 时非空）。`openapi.go` 补路径；`prompts_resources.go` 手册 §4 与 `docs/guides/2026-12-23-agent-desk-guide.md` 新增说明。
  - 迁移 `0030_webhook_deliveries_index.sql`：`CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_webhook ON webhook_deliveries (tenant_id, webhook_id, delivered_at DESC, id DESC)` 支撑分页查询（回滚说明写在文件头）。
- 测试：新增 `internal/events/webhook_deliveries_test.go`（状态归一化与非法状态 400、limit 归一化边界、nil id / 非法状态在连库前拒绝）与 `httpapi/webhooks_test.go` 扩展（查询参数解析：默认值/状态 trim/limit 截断与非数值回落/非法状态 400/非法 cursor 400/合法 cursor 往返；响应形状：`next_cursor` 取末条 `(delivered_at, id)`、空页返回空数组且 `next_cursor` 为空；403 与非法 id 用例覆盖新 handler）；`gofmt`、`go vet`、`go build ./...`、离线全量测试全过。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-whdeliv`），重建 `engine` 与 `migrator` 镜像并执行 `run --rm migrator`，`schema_migrations` 最新为 `0030_webhook_deliveries_index.sql`，索引 `idx_webhook_deliveries_webhook` 存在，容器 healthy。生产冒烟 17 项全 PASS：列表 200、`POST` 建 `wh-deliv-smoke-*`（订阅 `conversation.updated`）201 返回 `whsec_`；空投递 200（`deliveries:[]`、`total:0`、`has_more:false`、`next_cursor:""`）；`status=bogus` 400、`cursor=bad-cursor` 400、`limit=abc` 回落 200、非法 id 400、不存在 id 404；MCP `conversation_manage` 建群 + 连续两次 `rename` 触发两条 `conversation.updated` → outbox Worker 真实向 example.com 投递（HTTP 405 → `status:"failed"`、`response_excerpt` 为 HTML 片段），投递记录 `total=2`；`status=failed&limit=1` 返回 1 条且 `has_more:true` 带 `next_cursor`，用该 cursor 取第二页得到另一条记录；`status=retrying&limit=10` 为 0 条且 `total:0`；MCP `dissolve` 解散测试群；`DELETE` Webhook 200 后其投递历史同事务清除、`GET /deliveries` 404、列表不含。DB 核对与清理：清理前 `webhooks|0`、`webhook_deliveries|0`（DELETE 已联动清除）、`outbox_events|2`（按会话清理 outbox_deliveries×2 + outbox_events×2、审计事件×4、成员×1、会话×1），清理后 `webhooks|0`、`webhook_deliveries|0`、outbox / 会话 / 审计 / 成员残留均 0，临时 SQL/JS 已删。
- 未覆盖：非 admin 403 仅单测覆盖（生产只有一个 owner 主体）；`status` 过滤值 `retrying` 与 `succeeded` 的真实数据行未在生产出现（分别为 0 行与仅 `failed` 行，按同 SQL 路径覆盖）；`http_status` 为 `null` 的传输失败路径未在生产实际触发（example.com 返回了 HTTP 405）。
### 2026-12-23 Webhook 失败投递重试 API（`POST /api/v1/webhooks/{id}/deliveries/{deliveryID}/retry`）

- 背景：投递历史查询让管理员能看到 `failed` 记录与接收端响应，但失败后只能等人工重建 Webhook；补齐受控的失败重投入口。
- 实现：
  - `internal/events/webhook_deliveries.go`：新增 `WebhookDeliveryRetry`（`status/webhook_id/delivery_id/event_id/outbox_delivery_id`）与 `RetryWebhookDelivery`：租户事务内依次校验 Webhook 存在（404 `webhook not found`）、投递记录归属该 Webhook（404 `webhook delivery not found`）、Webhook 已启用（否则 409 `webhook is disabled; re-enable it before retrying`）、投递 `status=failed`（否则 409 `only failed deliveries can be retried`），`FOR UPDATE` 锁定对应 `outbox_deliveries`（`consumer_name=webhook_dispatcher`）行并校验仍订阅该事件类型（否则 409 `webhook is not subscribed to this event type`）、未处于 `processing`（否则 409 `delivery is already being processed`；outbox 行缺失 409 `outbox delivery no longer exists`），随后重置 `delivery_status='pending'`、`attempt_count=0`、`run_after=NOW()`、`lease_until=NULL`、`last_error=NULL`，由既有 outbox Worker 下一轮轮询真实重投；新增 `webhookSubscribedTo` 辅助判断（精确或 `*`）。重投与普通事件一致按当前启用的订阅广播到所有匹配 Webhook，完成后在 `webhook_deliveries` 追加新记录，原失败记录保留。
  - `internal/httpapi/webhooks.go` + `router_v2.go`：新增 `POST /api/v1/webhooks/{id}/deliveries/{deliveryID}/retry`（要求 `tenantAdminOK`，否则 403 `SCOPE_INSUFFICIENT`；非法 id/deliveryID 400「invalid webhook id」/「invalid delivery id」；成功 202 `{status:"retry_scheduled",...}`）；`openapi.go` 补路径；`prompts_resources.go` 手册 §4 与 `docs/guides/2026-12-23-agent-desk-guide.md` 新增说明。
  - 无需新迁移（复用 `outbox_deliveries` 与既有 `webhook_deliveries` 索引）。
- 测试：`internal/events/webhook_deliveries_test.go` 新增 `RetryWebhookDelivery` nil webhook/delivery id 连库前 400 拒绝与 `webhookSubscribedTo`（精确/`*`/不匹配/空）；`internal/httpapi/webhooks_test.go` 把 `retry` 加入 403 与非法 id 用例并新增非法 deliveryID 用例（校验 400 文案）。`gofmt`、`go vet ./internal/events ./internal/httpapi ./internal/mcp`、`go build ./...`、离线全量测试全过。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-whretry`，仅重建 `engine` 容器，无新迁移），healthy。生产冒烟 25 项全 PASS：建 `wh-retry-smoke-*`（订阅 `conversation.updated`，target example.com），MCP `conversation_manage` 建群 + 两次 `rename` → 2 条 `failed` 投递（`event_type=conversation.updated`），`consecutive_failures=2`；非法 webhook/delivery id → 400，未知 webhook → 404 `webhook not found`，未知 delivery → 404 `webhook delivery not found`；`PATCH enabled=false` 后重试 → 409 disabled，`enabled=true` 复位 `consecutive_failures=0`；改订阅为 `conversation.message` 后重试 → 409 not subscribed，改回后恢复；对 `failed` 投递重试 → 202 `retry_scheduled` 且回传 `outbox_delivery_id`，Worker 重投 example.com 仍 405 → 追加第 3 条 `failed` 记录（新 id、原记录保留）；随后把 `target_url` 改为 `https://httpbin.org/status/200` 再重试 → 真实 2xx 投递记 `succeeded`/`http_status=200` 且 `consecutive_failures` 复位 0；对 `succeeded` 投递重试 → 409 `only failed deliveries can be retried`；MCP `dissolve` 解散测试群，`DELETE` Webhook 200 后投递历史 404。DB 核对清理：已删 outbox_deliveries×2、outbox_events×2、`agent_conversation_events`×4、成员×1、会话×1，清理后 `webhooks|0`、`webhook_deliveries|0`、会话/成员/事件/outbox 残留均 0，临时 SQL/JS 已删。
- 未覆盖：非 admin 403 仅单测覆盖（生产仅一个 owner 主体）；outbox 行不存在、`processing` 进行中两条 409 分支未在生产实际构造（单测逻辑外的状态判断，生产仅覆盖 disabled/not subscribed/non-failed 三类 409）；多 Webhook 同时订阅时的重投广播 fan-out 未单独构造。
### 2026-12-23 会话成员偏好：置顶与免打扰（`PATCH /api/v1/conversations/{id}/preferences`）

- 背景：计划 §7 会话列表的「置顶、免打扰」与 §5 `agent_conversation_members.muted`（管理员禁言）语义不同，此前缺少按成员本人的会话偏好与列表置顶排序，本轮补齐后端。
- 迁移 `engine/migrations/0031_conversation_member_prefs.sql`：`agent_conversation_members` 新增 `pinned BOOLEAN NOT NULL DEFAULT FALSE`、`pinned_at TIMESTAMPTZ`、`notify_muted BOOLEAN NOT NULL DEFAULT FALSE`（回滚：三列 `DROP COLUMN IF EXISTS`）。
- REST：
  - 新文件 `internal/httpapi/conversation_preferences.go`：`PATCH /api/v1/conversations/{id}/preferences`（`knowledge:read` + writer profile，否则 403；body `{"pinned"?:bool,"notify_muted"?:bool}` 至少一项，否则 400；空/非法 JSON 400）。事务内 `requireConversationMember` + 锁本人成员行；置顶时记录 `conversation_pinned_at`（已置顶重复置顶保留原时间、取消置顶清空），`notify_muted` 直接切换；返回 200 `{"ok":true,"preferences":{"conversation_id","pinned","conversation_pinned_at"(置顶时),"notify_muted"}}`。偏好仅属于调用者，不广播 SSE、不写审计事件、不触发 Webhook。
  - `conversations.go`：`conversationRow` 增加 `pinned` / `conversation_pinned_at` / `notify_muted`（时间戳命名避开群置顶消息的 `pinned_at` 字段），列表与详情共用 `conversationSelectCols`；会话列表排序改为 `ORDER BY m.pinned DESC, c.updated_at DESC, c.id DESC`，keyset 游标升级为 v2（base64url `v2|<0|1>|<RFC3339Nano>|<uuid>`，`decodeConversationCursor` 兼容旧 v1 游标按未置顶处理），新增 `?pinned=true|false` 过滤（非法值 400）。
  - 免打扰跳过 @提及通知：`conversation_notify.go` 新增 `excludeMutedNotifyTargets`；`postConversationMessage` 读取成员 `notify_muted`，被 @ 或群 @全体成员 命中但开启免打扰的成员仍记录在 `mention_users` 元数据中、仍可被提及，只是不再写入站内通知中心 `conversation.mention` 行。
- MCP：`conversation_manage` 新增 `action=set_preferences`（`conversation_id` 或 `room` + `pinned`/`notify_muted`，作用于调用者本人的 human 成员行；均省略 400，非成员/不存在 404 `conversation not found`；返回 `conversation_id/pinned/conversation_pinned_at/notify_muted/via=mcp`）；`mcp/conversation_mentions.go` 的 `resolveConversationMentions` 读取成员 `notify_muted` 并同样用 `excludeMutedNotifyTargets` 过滤 `notifyTargets`。工具描述/enum、`prompts_resources.go` 产品手册、`openapi.go` 路径、`docs/guides/2026-12-23-agent-desk-guide.md` 已同步。
- 测试：`httpapi/conversation_preferences_test.go`（解析/空 body/非法 JSON、`applyConversationPreferences` 首次置顶/重复置顶保留时间/缺时间补戳/取消清空/只改免打扰、writer 权限 403、bad body 400、`excludeMutedNotifyTargets`）；`conversations_test.go` 游标 v2 pinned 往返 + v1 兼容 + 非法标志拒绝；`mcp/conversation_manage_test.go` enum、`set_preferences` 校验与分发、`validateConversationPreferencesInput`；`mcp/conversation_mentions_test.go` `excludeMutedNotifyTargets`。`gofmt`、`go vet ./internal/httpapi ./internal/mcp ./internal/events`、`go build ./...`、离线全量测试全过。
- 部署与生产验证：arm64 引擎发布（备份 `xingyu-engine.bak-20261223-convprefs`），`build engine migrator` + `run --rm migrator`（迁移 0031 已应用，三列存在）+ 重建 `engine`，healthy。生产冒烟：第 1 阶段 26 项全 PASS——`pinned=maybe` 400；列表行带布尔 `pinned/notify_muted` 默认 false；MCP 建群 A/B（A 较早）+ REST 添加临时人类成员；`PATCH pinned=true` 200 带 `conversation_pinned_at`、重复置顶时间不变、`GET /conversations/{id}` 回显；`?pinned=true` 首条为 A 且全部 pinned、`?pinned=false` 不含 A 且含 B；默认列表把较早的置顶 A 排在更新的 B 前；`limit=1` 首页为 A 且 `next_cursor` 翻页得到未置顶 B 且不含 A；旧 v1 游标仍 200；`{}`/非法 JSON 400；同时改 `pinned+notify_muted` 与全关（`conversation_pinned_at` 消失）；MCP `set_preferences` 空参数报错、未知会话 not found、取消置顶后 REST 回显 `pinned=false` 且无时间戳、再置顶后列表回到首位。第 2 阶段免打扰：SQL 将临时成员 `notify_muted=true` 后，REST 发带 `mentions` 的 @消息与 MCP `conversation_send` 提及消息均 201 成功且 `mention_users` 元数据仍记录该成员，`notifications` 中该成员对应行数为 0；SQL 置回 `notify_muted=false` 后再发 @消息，`notifications` 出现 1 条 `conversation.mention`（「星屿 在「prefs-smoke-A-*」@ 了你」）。清理后残留：notifications/消息/事件/成员/会话/outbox/临时 principal 均 0，基线 `webhooks|0`、`webhook_deliveries|0`、`notifications|0`、`agent_conversations|3`（历史软删 DM）、`principals|1`；临时 SQL/JS 已删。
- 未覆盖：非 writer/非成员 403/404 与多端 SSE 未在生产构造（单测与既有权限路径覆盖）；`@全体成员` 在免打扰下的跳过仅由同一 `excludeMutedNotifyTargets` 单测覆盖（生产冒烟用显式 @提及）；MCP 侧免打扰仅验证提及通知被跳过，未在生产单独验证取消免打扰后 MCP 提及恢复通知（REST 已验证，两者共用同一排除逻辑）。

## 15. 2026-12-23 交付记录：消息幂等键按发送者隔离（client_msg_id per sender）

- 背景与问题：旧唯一索引 `agent_room_messages_client_msg_uidx (tenant_id, room, client_msg_id)`（0029）只按房间去重，不区分发送者。同一房间内两个不同发送者（不同 `from_agent` 的 Agent、两个主体、或人类与 Agent）复用同一 `client_msg_id` 时，后发者会被误判为前者的重试，返回别人的消息（`deduplicated:true`）并丢掉自己的消息。
- 迁移 `engine/migrations/0032_message_client_msg_sender_scope.sql`：`DROP INDEX IF EXISTS agent_room_messages_client_msg_uidx`，新建部分唯一索引 `agent_room_messages_client_msg_sender_uidx ON agent_room_messages (tenant_id, room, COALESCE(from_agent,''), COALESCE(actor_id, 全零 uuid), client_msg_id) WHERE client_msg_id IS NOT NULL AND client_msg_id <> ''`；新键严格细于旧键，存量数据不会冲突。回滚注释为重建旧索引。
- 引擎：`httpapi/conversation_idempotency.go`（冲突检测约束名改新索引；`findConversationMessageByClientMsgID` 新增 `fromAgent string, actorID uuid.UUID` 参数并在查询里按 `COALESCE(from_agent,'')=$4 AND COALESCE(actor_id, 全零 uuid)=$5` 过滤；新增常量 `conversationMessageSender="human"` 对应 REST INSERT 固定写入的 `from_agent='human'`），`httpapi/conversations.go` 两处调用（发送前预查与并发冲突兜底）传 `conversationMessageSender, pc.ActorID`；`mcp/conversation_idempotency.go`（`isMCPClientMsgIDUniqueViolation` 约束名改新索引；`findRoomPostByClientMsgID` 新增 `fromAgent, actorID` 参数同条件过滤；`roomPostExisting` 增加 `ClientMsgID`，重放输出带 `client_msg_id`），`mcp/war_room.go` 两处调用（`handleRoomPost` 预查与并发兜底）传 `fromAgent, pc.ActorID`（`from_agent` 缺省仍为 `agent`，不转小写，按原值匹配）；同时 `room_read`（`conversation_read` 为其薄包装）消息行新增回显 `client_msg_id`（SELECT 增加 `COALESCE(client_msg_id,'')`，非空时写入 `item["client_msg_id"]`）。
- 文档：`engine/internal/mcp/prompts_resources.go` 产品手册 §4 同步（同发送者重放去重并回显 `client_msg_id`；其他发送者复用同 key 正常新建；`room_read`/`conversation_read` 回显 `client_msg_id`）；`docs/guides/2026-12-23-agent-desk-guide.md` 幂等条目同步（索引名、发送者口径、回显说明）。
- 测试：`httpapi/conversation_idempotency_test.go` 与 `mcp/conversation_idempotency_test.go` 改用新约束名并断言旧索引名不再命中；`mcp` 重放输出测试断言 `client_msg_id` 在有值时回显、空值省略。`gofmt`、`go vet ./internal/httpapi ./internal/mcp ./internal/events`、`go build ./...`、离线全量测试（mcp/doc/events/httpapi/auth/workflowtpl）全过。
- 部署与生产验证：arm64 引擎发布（备份 `/opt/xingyu/xingyu-engine.bak-20261223-msgkey`），`build engine migrator` + `run --rm migrator`（迁移 0032 已应用、旧索引已删、新索引定义与迁移一致）+ 重建 `engine`，healthy。生产冒烟 12 项全 PASS：MCP `conversation_send` `from_agent=smoke-a` 与 `smoke-b` 用同一 `client_msg_id` 在新建群内分别创建两条消息（id 不同、均非 deduplicated）；`smoke-a` 换正文重放返回 m1 且 `deduplicated:true`、回显 `client_msg_id`；`smoke-b` 重放返回 m2 而非 m1；REST 人类用同一 key 再发返回 201 新消息 m3 并回显 `client_msg_id`，REST 重放返回 200 `deduplicated:true` 原 m3；REST 消息列表恰 3 条且 3 条都带该 key；MCP `conversation_read` 与 `room_read` 均回显 3 条 `client_msg_id`。清理后残留全 0，基线 `agent_conversations|3`（历史软删 DM）、`agent_room_messages|110`、`notifications|0`、`webhooks|0`；临时 SQL/JS 已删。
- 未覆盖：并发竞态（23505 兜底）在生产未人为构造，由约束名匹配单测与索引唯一性保证；REST 与 MCP 使用不同主体（两个 principal）复用同 key 的跨主体场景未单独冒烟（SQL 条件 `actor_id` 由索引与查询同构覆盖）；未做历史幂等键过期清理。

## 16. 2026-12-23 交付记录：MCP 会话广播（broadcast=true）通知人类成员

- 背景与问题：REST 已有 `@全体成员`（群主/管理员）通知全员，但 MCP `conversation_send` / 绑定会话的 `room_post` 使用 `broadcast=true` 时只广播给 Agent，会话内人类成员收不到任何通知，也不写入 `mention_all` 元数据，REST `?mention=me` 视图看不到这类广播消息。
- 引擎（仅 `internal/mcp`，无迁移）：
  - `conversation_mentions.go`：`conversationMentionResolution` 新增 `broadcastNotifyTargets`（在 `resolveConversationMentions` 内基于活跃人类成员 principal，用新助手 `conversationBroadcastTargets(sender, activeHumanIDs)` 排除发送者、去重、封顶 100，再经 `excludeMutedNotifyTargets` 过滤 `notify_muted` 免打扰成员）；`conversationMentionNotification` 新增 `mentionAll bool` 参数（false → 「@ 了你」，true → 「@ 了所有人」）；`notifyConversationMentions` 新增 `mentionAll bool` 参数透传。
  - `war_room.go`（`handleRoomPost`）：会话绑定消息解析提及后，若 `in.Broadcast` 为真则 `notifyTargets = mres.broadcastNotifyTargets`、`notifyMentionAll = len(notifyTargets) > 0`，并在消息元数据写入 `meta["mention_all"] = true` 后重新序列化 `metaJSON`（与 REST `@全体成员` 元数据契约一致）；通知在事务提交后 best-effort 落库，标题按 mentionAll 生成。正文里的 `@all`/`@全体成员` 在 MCP 仍不解析（避免绕过 broadcast 语义与 REST 群主/管理员权限），仅 `broadcast=true` 触发。
  - 工具描述与文档：`server.go` 中 `room_post`、`conversation_send` 描述补充 broadcast 对人类成员的通知与 `mention_all` 元数据；`prompts_resources.go` 产品手册 §4 同步；`docs/guides/2026-12-23-agent-desk-guide.md` 同步（MCP 正文不解析 @全体成员/@all；REST 群主/管理员 @全体成员；MCP `broadcast=true` 通知全部活跃人类成员为「@ 了所有人」、免打扰跳过、元数据 `mention_all: true`、`?mention=me` 可查）。
- 测试：`mcp/conversation_mentions_test.go` 更新通知签名用例并新增 `mentionAll=true` 标题断言、`TestConversationBroadcastTargets`（排除发送者/去重/跳过 Nil/封顶 100/与 `excludeMutedNotifyTargets` 组合）；`TestNotifyConversationMentionsNoop` 覆盖 mentionAll 透传空跑。`gofmt`、`go vet ./internal/httpapi ./internal/mcp ./internal/events`、`go build ./...`、离线全量测试（mcp/doc/events/httpapi/auth/workflowtpl）全过。
- 部署与生产验证：arm64 引擎发布（备份 `/opt/xingyu/xingyu-engine.bak-20261223-convbcast`，无新迁移仅重建 engine 镜像），healthy。生产冒烟：SQL 插入临时人类 principal（`bcast-bob-*`）→ MCP 建群 + `add_members` 添加 `human:<uuid>`；`conversation_send(from_agent="bcast-agent", broadcast=true)` 后临时人类 1 条 `conversation.mention` 标题「bcast-agent 在「bcast-smoke-*」@ 了所有人」正文「全员通知-1」，发送者主体(owner) 0 条；不带 broadcast/mention 的普通消息不新增通知；正文 `@bcast-bob-*` 显式提及仍新增 1 条「@ 了你」（累计 2）；SQL 将临时成员 `notify_muted=true` 后 broadcast 不新增通知（仍 2），置回 false 后 broadcast 新增第 3 条「@ 了所有人」；补测 `GET /conversations/{id}/messages?mention=me` 恰返回该广播消息（仅 1 条，不含普通消息）、广播消息库里 `metadata->>'mention_all'='true'`、普通消息无 `mention_all`、不过滤列表两行齐全（首轮脚本对 `?mention=me` 的断言误把「提及 bob 的消息」算进 owner 的 me 视图，属脚本预期错误，已用专项复核 4 项全 PASS 修正）。清理后残留：消息/会话/临时 principal/通知/事件全 0，基线 `agent_conversations|3`、`agent_room_messages|110`、`notifications|0`；临时 SQL/JS 已删。
- 未覆盖：人类做发送者（人类主体自己经 MCP broadcast 时排除自身）由 `conversationBroadcastTargets` 单测覆盖，生产冒烟里发送者主体即 owner 且已验证 owner 不收通知；`>100` 人类成员封顶仅单测；MCP 绑定会话的 `room_post` 与 `conversation_send` 共用 `handleRoomPost` 同一路径，冒烟用 `conversation_send` 验证。

## 17. 2026-12-23 交付记录：Webhook 按会话过滤（conversation_ids）

- 背景：此前租户注册的 outbound Webhook 只能按事件类型（`subscribed_events`）订阅，所有会话的 `conversation.message`/`conversation.updated`/`conversation.deleted`/`conversation.task` 都会投递给每个订阅者；无法让某个 Webhook 只关注指定会话，消息量大的租户要么全量接收要么放弃订阅。
- 迁移 `engine/migrations/0033_webhook_conversation_filter.sql`：`ALTER TABLE webhooks ADD COLUMN IF NOT EXISTS conversation_ids UUID[] NOT NULL DEFAULT '{}'`；空数组=不过滤（默认，向后兼容），回滚注释 `DROP COLUMN IF EXISTS conversation_ids`。
- 引擎 `internal/events`：
  - `webhook_manage.go`：`Webhook` 结构新增 `ConversationIDs []uuid.UUID json:"conversation_ids"`（scan 时 nil 归一为 `[]`）；`UpdateWebhookInput` 新增 `ConversationIDs *[]string`；新增 `WebhookConversationFilterMax=50`、`NormalizeWebhookConversationIDs`（去空白/去空串、解析 UUID 并拒绝非法或全零 UUID 返回 400 "conversation_ids entries must be uuids"、去重保序、超 50 返回 400 "conversation_ids supports at most 50 ids"；空列表=清空过滤）、`WebhookConversationFilterAllows(filter, aggregateID)` 纯函数；`validateWebhookUpdate` 返回第 4 个值 `conversationIDs *[]uuid.UUID`，空更新错误文案改为 "at least one of name, target_url, subscribed_events, conversation_ids or enabled is required"；`webhookSelectColumns` 追加 `conversation_ids`；`UpdateWebhook` 新参数 `$7::uuid[]` 用 `COALESCE($7::uuid[], conversation_ids)`（省略不改，显式 `[]` 清空）。
  - `webhook.go`：`CreateWebhook(ctx, pc, name, targetURL, subscribed, conversationIDs []string)` 新增可选过滤参数（空 slice 归一为 `{}`）并写入 INSERT；`DeliverEvent` 分发查询追加 `AND (cardinality(conversation_ids) = 0 OR $2 = ANY(conversation_ids))`（`$2=env.AggregateID`），不匹配的 Webhook 不收到请求、不产生投递记录。
  - `outbox.go`：`EmitWebhookOnlyTx` 的「是否有感兴趣 Webhook」预检同样追加聚合过滤条件，不匹配会话的事件在写 outbox 前即跳过（零开销）。
  - `webhook_deliveries.go`：`RetryWebhookDelivery` 读取 `conversation_ids` 与 outbox 事件 `aggregate_id`，当前过滤不含该事件聚合时返回 409 `CONFLICT` "webhook conversation filter does not match this event"（在其他重试前置校验之后、状态 mutating 之前判定）。
- 引擎 `internal/httpapi`：`router_v2.go` 的 `POST /api/v1/webhooks` body 新增 `conversation_ids []string` 并传给 `CreateWebhook`；`webhooks.go` 的 `decodeUpdateWebhookRequest` 新增 `ConversationIDs *[]string`（省略为 nil 不改，`[]` 为显式清空）；`GET`/列表/PATCH 返回结构直接透出 `conversation_ids`；`internal/e2e_test.go` 调用签名同步。
- 文档：`docs/guides/2026-12-23-agent-desk-guide.md` 追加「Webhook 会话过滤（`conversation_ids`）」条目；`engine/internal/mcp/prompts_resources.go` 产品手册 Webhook 段同步（POST/PATCH 接受 `conversation_ids`、行暴露该字段、不匹配在 outbox 写入前跳过、重试不匹配 409）。
- 测试：`events/webhook_manage_test.go` 更新 `validateWebhookUpdate` 5 返回值用例并新增 `TestNormalizeWebhookConversationIDs`（非法 UUID 400、nil/空白→空过滤、trim+去重保序、全零 UUID 拒绝、51 个拒绝）与 `TestWebhookConversationFilterAllows`（空过滤全放行、命中/未命中/Nil 聚合拒绝）；新增 conversation_ids 部分更新/显式清空/非法拒绝断言；`httpapi/webhooks_test.go` 新增 `conversation_ids` 解码（省略 nil、单条解析、显式 `[]` 非 nil 空切片）断言。`gofmt`、`go vet ./internal/httpapi ./internal/mcp ./internal/events`、`go build ./...`、离线全量测试（mcp/doc/events/httpapi/auth/workflowtpl）全过。
- 部署与生产验证：arm64 引擎发布（备份 `/opt/xingyu/xingyu-engine.bak-20261223-whfilter`），`build engine migrator` + `run --rm migrator`（迁移 0033 已应用，`webhooks.conversation_ids` 为 `uuid[] NOT NULL DEFAULT '{}'`）+ 重建 `engine`，healthy。生产冒烟 24 项 PASS + 1 项脚本预期错误：建会话 A/B；`POST /webhooks` 带 `conversation_ids:[A]` 201，`GET`/列表回显 `[A]`；非法 UUID 与 51 个 id 均 400；A 发消息 → 唯一投递 `aggregate_id=A|succeeded|200`；B 发消息 → 无投递且 outbox 中 B 的 conversation.message 事件为 0（写 outbox 前已跳过）；`PATCH [B]` 后 B 消息投递（第 2 条 `aggregate_id=B|succeeded|200`）、A 再发不产生 outbox（A 事件仍 1、投递仍 2）；`PATCH []` 清空后 A 消息恢复投递（第 3 条 `aggregate_id=A|succeeded|200`）；PATCH 非法 / `{}` 均 400；W2（`example.com`，过滤 [A]）A 消息投递 failed 405；专项复核：PATCH W2 到另一会话后 `POST .../retry` 返回 409 `CONFLICT` "webhook conversation filter does not match this event"，PATCH 回 [A] 后重试 202 `retry_scheduled`。主冒烟里「移到 [B] 后重试应 409」那一条 FAIL 是脚本漏写 PATCH 步骤（当时过滤仍是 [A]，202 属正确行为），已用专项脚本 5 项全 PASS 修正。清理后残留：临时 webhook/webhook_deliveries/会话/消息/事件/成员/通知及对应 outbox 事件与投递全 0，基线 `agent_conversations|3`、`agent_room_messages|110`、`webhooks|0`、`notifications|0`；临时 SQL/JS 已删。（`outbox_events|228`、`outbox_deliveries|456` 为生产既有其他聚合的历史行，非本轮产生。）
- 未覆盖：`conversation.updated`/`deleted`/`task` 等生命周期事件的过滤与 `conversation.message` 共用同一 `EmitWebhookOnlyTx`/`DeliverEvent` 条件，仅由 SQL 条件与单测覆盖，生产冒烟只走 `conversation.message`；超过 50 个 id 与跨事件类型过滤未逐一构造。

## 18. 2026-12-23 交付记录：跨会话消息搜索按会话过滤（conversation_ids，REST + MCP）

- 背景：REST `GET /api/v1/conversations/messages/search` 与 MCP `conversation_search` 的跨会话搜索此前只能搜索「调用者所属全部会话」，无法收窄到指定几个会话（单会话搜索只能传一个 `conversation_id`/`room`）；会话多了以后 Ag/人想只在某几个项目群里回忆历史只能逐会话查或翻全部结果。上轮 Webhook 已支持 `conversation_ids`，本轮把同一筛选口径补到搜索侧（仅引擎，无迁移，不改页面）。
- REST（`engine/internal/httpapi/conversations.go`）：
  - 新增 `conversationSearchFilterMax=50`、`parseConversationSearchFilter(values []string)`：支持重复参数与逗号分隔（`conversation_ids=a,b` 或 `conversation_ids=a&conversation_ids=b`），逐项 trim、丢空串、按 UUID 解析（非法或全零 UUID 返回 400 "conversation_ids entries must be uuids"）、去重保序；去重后超过 50 个返回 400 "conversation_ids supports at most 50 ids"；空结果=不过滤（原行为）。新增 `uuidStrings` 辅助。
  - `searchAllConversationMessages`：解析 `conversation_ids`（在开事务前即校验，非法直接 400）；非空时在 SQL 追加 `AND m.conversation_id = ANY($n::uuid[])`（仍叠加成员 JOIN 与 `deleted_at IS NULL`，非成员或已删除会话 id 只是查不到、不泄露）；`before` 游标与 `limit` 不受影响；响应在带过滤时回显归一化后的 `conversation_ids` 数组。单会话 `GET /api/v1/conversations/{id}/messages/search` 不变。
  - `openapi.go` 该接口描述补充 `conversation_ids` 参数说明。
- MCP（`engine/internal/mcp/conversation_search.go`）：
  - 工具 `conversation_search` 新增可选参数 `conversation_ids`（字符串数组，inputSchema 与工具描述同步，说明最多 50 个且不能与 `conversation_id`/`room` 同用）；新增 `conversationSearchFilterMax=50` 与 `normalizeConversationSearchFilter`（同 REST 规则与错误文案）。
  - 校验顺序：q 必填 → `conversation_ids` 归一化（非法/全零 400） → 与 `conversation_id`/`room` 同用 400 "conversation_ids cannot be combined with conversation_id or room" → 原有 before/参数校验。空数组视为不过滤。
  - 非限定（全所属会话）分支：`AND m.conversation_id = ANY($n::uuid[])` 接在成员 JOIN 条件之后（同样受 `for_agent` 成员身份约束，交集语义）；`before` 游标序号自适应。返回体在 `scope=all` 基础上回显 `conversation_ids`（首次出现顺序的字符串数组）；`scope=conversation`（单会话模式）不回显。
- 文档：`prompts_resources.go` 产品手册 `conversation_search` 条目更新签名与 `conversation_ids` 说明；`docs/guides/2026-12-23-agent-desk-guide.md` 第 23 行 MCP 条目更新并新增 REST 跨会话搜索 `conversation_ids` 条目。
- 测试：新增 `httpapi/conversations_search_filter_test.go`（`TestParseConversationSearchFilter`：nil/空白、逗号+重复+去重保序、非法与全零 UUID 400 文案、51 个 400、50 个去重后通过；`TestUUIDStrings`）；`mcp/conversation_search_test.go` 工具 schema/描述断言追加 `conversation_ids`，新增 `TestConversationSearchConversationIDsValidation`（非法/全零/51 个/与 conversation_id 或 room 同用 400、合法与空数组落到 db unavailable、归一化函数）；`mcp/conversation_search_live_test.go` 追加 3b 段（[B] 只回 B、[A,B] 5 条、回显、`for_agent=agy`+[B] 0 条 / +[A] 4 条交集、已删会话 id 过滤 0 条）；`httpapi/conversations_live_test.go` 追加跨会话搜索过滤（命中、回显、不匹配 0 条、非法 400）。`gofmt`、`go vet ./internal/httpapi ./internal/mcp ./internal/events`、`go build ./...`、离线全量测试（mcp/doc/events/httpapi/auth/workflowtpl）全过。
- 部署与生产验证：arm64 引擎发布（备份 `/opt/xingyu/xingyu-engine.bak-20261223-searchfilter`），无新迁移，仅 `build engine` + `up -d --force-recreate engine`，healthy。首版 MCP 非限定分支的 `scope` 重赋值把 `conversation_ids` 回显覆盖掉（冒烟第 16 项抓到），修复为在非限定分支 scope 组装后回填并重新部署（备份未再复制，二进制已更新）。生产冒烟 25/25 PASS：建群 A（含临时 Agent 成员）与 B 各发一条唯一关键词消息；REST 无过滤 2 条、`[A]` 1 条且回显、逗号 `[A,B]` 2 条、重复参数去重 2 条、未知 id 0 条、非法 400、全零 400、51 个 400、`limit` 与既有参数正常；MCP 无过滤 2 条、`[A]` 1 条且 `scope=all` 回显、`[A,A,B]` 去重 2 条回显 2、未知 id 0 条、`for_agent` 非成员 + `[B]` 0 条、成员 + `[A]` 1 条、与 `conversation_id`/`room` 同用报 combine 错、非法/51 个被拒、空数组=不过滤。冒烟临时会话/成员/消息/通知已物理清理，残留 `conv|3 msg|110 notif|0`（基线）；临时脚本与二进制已删。首轮脚本中途崩溃残留的一批临时会话已按标题前缀 `searchfilter-%` 清理（`leftover|0`）。
- 未覆盖：REST 的 50 个正常上限与 `before` 游标叠加过滤的翻页仅由单测/参数顺序保证，生产冒烟只验证了 `limit=1` 与无过滤游标；MCP 的 `before` 分页叠加 `conversation_ids` 只由 live 测试（本地无 Postgres 跳过）覆盖，生产未构造；跨租户隔离沿用既有成员 JOIN 逻辑未再构造第二租户。

## 19. 2026-12-23 交付记录：REST 消息编辑（PATCH 消息正文，edited_at / edit_count，SSE 通知）

- 背景：会话消息此前只能发送、撤回、置顶和进入任务流，发错字只能撤回重发（丢失原上下文与引用关系）。本轮补齐「编辑自己的消息」这一基础模型能力：REST 新接口 + 消息行回显 + MCP 读取侧回显 + 审计/SSE（仅引擎，无迁移，不改页面）。
- REST（`engine/internal/httpapi/conversations.go`、`router.go`）：
  - 新增路由 `PATCH /api/v1/conversations/{id}/messages/{messageID}`（writer profile + `knowledge:read`，与发送/撤回同权限模型）。
  - 新增 `normalizeEditedMessageBody`：去首尾空白后非空（400 `body is required`）、≤64000 字节（400 `body too long`），规则与发送一致；`messageID` 非法 400 `invalid message id`，请求体非法 JSON 400。
  - `editConversationMessage` 在租户事务内 `FOR UPDATE` 锁消息：非成员/会话不存在沿用 `requireConversationMember`；归档群 403 `group is archived`；只读成员 403 `readonly members cannot edit messages`；消息不存在/不属于会话 404 `message not found`；仅原人类发送者（`from_agent='human'` 且 `actor_id = EffectiveUserID`）可编辑，否则 403 `only the sender can edit this message`；已撤回 409 `retracted message cannot be edited`。
  - 更新 `body` 并在 `metadata` 合并 `edited=true`、`edited_at`（UTC RFC3339）、`edit_count`（每次实质修改 +1），保留原始 `created_at`、`client_msg_id`、收件人、`mentions` 等元数据；不重新解析 @、不重发提及通知、不发 Webhook。正文与当前一致时为幂等无操作（200，`edited=false`，`edit_count` 与 `edited_at` 不变）。
  - 实际修改写审计 `message.edited`（target `message`，detail `edit_count`），并向会话成员广播 SSE `conversation.message`（`conversation_id`、`message_id`、`edited=true`、`edit_count`、`edited_at`）。
  - 响应 200：`data`（含 `edited_at`/`edit_count`）、`id`、`at`、`edited`、`edited_at`、`edit_count`。
  - `conversationMessage` 与 `conversationMessageCols` 增加 `edited_at`（omitempty）与 `edit_count`（omitempty）；列表、单会话/跨会话搜索、任务与单条查询统一回显；`openapi.go` 增加该接口条目。
- MCP 读取侧（`engine/internal/mcp/war_room.go`）：`room_read` / `conversation_read` 读取 `metadata` 时回显 `edited_at` 与 `edit_count`（有值才输出），无需改工具 schema（工具总数/工具集治理不变）。MCP 侧编辑工具本轮未加。
- 文档：`prompts_resources.go` 产品手册第 4 节新增「Message edits (REST)」条目；`docs/guides/2026-12-23-agent-desk-guide.md` 新增消息编辑条目（权限、错误码、回显、无操作语义、审计与 SSE）。
- 测试：新增 `httpapi/conversation_edit_test.go`（`TestNormalizeEditedMessageBody` 空白/裁剪/64000 边界/64001 拒绝；`TestEditConversationMessageRequiresWriter` 403；`TestEditConversationMessageRejectsBadInput` 非法 id、非法 JSON、空/空白正文、超长文案）；`httpapi/conversations_live_test.go` 追加 12b2 段（非发送者 403、发送者编辑 200 与裁剪/计数/时间戳、同文无操作不递增、超长 400、不存在 404、列表回显、搜索只命中新正文、撤回后编辑 409）。`gofmt`、`go vet ./internal/httpapi ./internal/mcp`、`go build ./...`、离线全量测试（mcp/doc/events/httpapi/auth/workflowtpl）全过。
- 部署与生产验证：arm64 引擎发布（备份 `/opt/xingyu/xingyu-engine.bak-20261223-msgedit`），无新迁移，仅 `build engine` + `up -d --force-recreate engine`，healthy。首版冒烟编辑返回 500（`jsonb_build_object('edit_count', $6)` 未加类型转换，PostgreSQL 无法推断参数类型），改为 `$6::int` 后重新部署（未覆盖备份）。复跑生产冒烟 **19/19 PASS**：建群并发言；编辑 200 `edited=true` 且正文裁剪、`edit_count=1`、`edited_at` 非空；列表回显；同文无操作 200 `edited=false` 计数不变；空白 400、64001 字节 400、非法 id 400、不存在 404；单会话搜索旧正文 0 条、新正文 1 条且带 `edit_count/edited_at`；二次编辑 `edit_count=2`；MCP `conversation_send` 发出的 Agent 消息经 REST 编辑被 403 拒绝；MCP `conversation_read` 回显新正文与 `edited_at/edit_count`；撤回后 409；无 PAT 401。临时会话/消息/成员/事件已物理清理，基线恢复 `conv|3 msg|110 notif|0 ev|0 mem|6`；临时 `.cjs` 与二进制已删。
- 未覆盖：只读成员 403 与归档群 403 分支仅代码路径（生产冒烟没有第二个人类成员去降权/归档）；SSE `edited=true` 事件未在生产单独订阅断言；MCP 编辑动作未实现（下一轮可选）。

## 20. 2026-12-23 交付记录：MCP `conversation_manage` 新增 `edit_message` / `retract_message`（Agent 侧消息编辑与撤回对等）

- 背景：上一轮补齐了 REST 消息编辑，但 MCP 侧 Agent 仍无法编辑或撤回自己发出的会话消息，只能重新发送或借助人类在 REST 操作。本轮在 `conversation_manage` 内新增两个动作（不新增工具，工具总数与工具集上限不变），补齐 MCP 对等（仅引擎，无迁移，不改页面）。
- 工具与参数（`engine/internal/mcp/conversation_manage.go`）：`action` 枚举扩展为 `create,add_members,remove_member,rename,update_member,leave,transfer_owner,dissolve,set_preferences,edit_message,retract_message`，新增 schema 属性 `message_id`、`body`、`reason`；工具标题/描述与 `prompts_resources.go` 产品手册第 4 节同步。`loadConversationManageTarget` 现在同时读取会话归档标志（`metadata.archived`）。
- `action=edit_message`（`engine/internal/mcp/conversation_messages.go`）：
  - 参数 `conversation_id` 或 `room`、`message_id`、`body`、`from_agent`（必填）。仅发送该消息的 Agent 可编辑：`from_agent` 与消息 `from_agent` 大小写不敏感匹配且消息不能由人类发送（人类消息仍走 REST 由原人类发送者编辑）。非发送者 403 `only the sender can edit this message`；已撤回 409 `retracted message cannot be edited`；归档群 403 `group is archived`；只读成员 403 `readonly members cannot edit messages`；消息不存在/不属于该会话 404 `message not found`。
  - 连库前校验：`message_id` 非法/全零 400 `message_id must be a uuid`；`body` 去首尾空白后为空 400 `body is required`、>64000 字节 400 `body too long`；缺 `from_agent` 400 `from_agent is required for edit_message`。
  - 与 REST 同语义：`metadata` 合并 `edited=true`、`edited_at`、递增 `edit_count`，保留 `created_at`/`client_msg_id`/`mentions` 等元数据（不重解析 @、不重发通知、不发 Webhook）；正文与当前一致时无操作（`edited=false`，计数不变）；实际修改写 `message.edited` 审计（detail 含 `via=mcp`）并向会话成员广播 SSE `conversation.message`（`edited=true`、`edit_count`、`edited_at`）。返回 `conversation_id`、`message_id`、`body`、`edited`、`edit_count`、`edited_at`（有值时）、`via=mcp`；`conversation_read`/`room_read` 回显 `edited_at`/`edit_count`。
- `action=retract_message`：
  - 参数 `conversation_id` 或 `room`、`message_id`、可选 `reason`（去空白后 ≤200 字符，否则 400 `reason too long`）；受 `conv_delete` 开关控制（关闭 404 `feature disabled: conv_delete`）。
  - 允许发送者（人类发送者按调用者账号判断，Agent 消息按 `from_agent` 判断）或群主/管理员撤回；否则 403 `only the sender, group owner, or admin can retract this message`。保留 tombstone，写 `metadata.retracted/retracted_by/retracted_at/retract_reason`（Agent 自发撤回另记 `retracted_by_agent`），写 `message.retracted` 审计（detail 含 `via=mcp`），广播 SSE `conversation.message`（`retracted=true`）；重复撤回幂等返回 200 且 `already_retracted=true`。返回 `ok`、`conversation_id`、`message_id`、`retracted`、`reason`（有值时）、`via=mcp`。
- 文档：`docs/guides/2026-12-23-agent-desk-guide.md` 新增「Agent 侧消息编辑/撤回（MCP `conversation_manage`）」条目。
- 测试：`conversation_manage_test.go` 更新 action 枚举与校验文案断言、断言新 schema 属性；新增 `TestConversationManageRetractRespectsFeatureFlag`、`TestMCPConversationMessageHelpers`（message_id 解析、body 裁剪/空/64000/64001、reason 200/201 字符）以及 `edit_message`/`retract_message` 连库前校验与 db unavailable 用例。`gofmt`、`go vet ./internal/httpapi ./internal/mcp ./internal/events`、`go build ./...`、离线全量测试（mcp/doc/events/httpapi/auth/workflowtpl）全过。
- 部署与生产验证：arm64 引擎发布（备份 `/opt/xingyu/xingyu-engine.bak-20261223-mcpedit`），无新迁移，仅 `build engine` + `up -d --force-recreate engine`，healthy。生产 MCP 冒烟 **27/27 PASS**：REST 建群（Agent 成员 `smoke-mcp-*`）→ MCP `conversation_send` 发消息 → 非发送者 Agent `edit_message` 403、Agent 编辑人类消息 403 → 缺 `from_agent`/空正文/64001 字节/非法或全零 `message_id` 400、不存在消息 404 → 发送者自编辑 200（正文裁剪、`edit_count=1`、`edited_at` 非空）→ 同文无操作 `edited=false` 计数不变 → `conversation_read` 回显 `edited_at/edit_count` 与新正文 → 以 `room` 二次编辑 `edit_count=2` → 人类群主撤回 Agent 消息 200、重复撤回 `already_retracted=true`、撤回后编辑 409、`conversation_read` 默认不返回已撤回消息 → DB 核对 retracted/edited 元数据 → Agent 自发撤回（带 reason，落库 `retracted_by_agent`）→ 人类撤回自己的消息 200 → `reason` 超长/非法 id 400、缺失 404 → `conversation_search` 不返回已撤回消息 → 无鉴权 401。临时会话/消息/成员/事件已清理，基线恢复 `conv|3 msg|110 notif|0 ev|0 mem|6`；临时脚本已删。
- 未覆盖：非群主/非管理员且非发送者的撤回 403 路径（生产仅单个人类账号，MCP 调用者即群主，无法在不新建账号的前提下构造）；只读成员/归档群 403 分支同 REST 仅代码路径；SSE `edited`/`retracted` 事件未单独订阅断言。

## 21. 2026-12-23 交付记录：MCP `conversation_manage` 新增 `update_settings`（群设置/归档对等）并补齐 MCP 发送门禁

- 背景：REST `PATCH /api/v1/conversations/{id}` 早已支持群公告/简介/头像/会话模型/自动沉淀/全员禁言/慢速模式/归档，但 MCP `conversation_manage` 只有 `rename`，Agent 无法配置群设置与归档；同时 MCP `conversation_send`/`room_post`（绑定会话时）完全绕过 REST 的发送门禁（归档群、只读成员、成员禁言、全员禁言、慢速模式），导致归档/禁言在 MCP 侧形同虚设。本轮一并补齐（仅引擎，无迁移，不改页面，工具总数仍为 43）。
- `action=update_settings`（`engine/internal/mcp/conversation_settings.go` + `conversation_manage.go`）：
  - `action` 枚举新增 `update_settings`；schema 新增 `announcement`、`description`、`avatar_url`、`model`、`auto_digest`、`muted_all`、`muted_all_until`、`slow_mode_seconds`、`archived`；工具标题/描述与 `prompts_resources.go` 产品手册第 4 节同步；标题仍走 `rename`（受 `conv_rename` 开关控制）。
  - 入参 `conversation_id` 或 `room` 加任意设置项，至少一项否则 400 `announcement, description, avatar_url, model, auto_digest, muted_all, muted_all_until, slow_mode_seconds, or archived is required`。连库前校验与 REST 完全一致：`announcement` 去空白 ≤1000 字符（`announcement too long`）、`description` ≤500（`description too long`）、`avatar_url` ≤500 且为 http/https 绝对 URL（`avatar_url too long` / `avatar_url must be an http(s) URL`）、`model` ≤64 且可打印 ASCII 无空格、空串清除会话级模型、`slow_mode_seconds` 0–300（`slow_mode_seconds must be between 0 and 300`）、`muted_all_until` 未来 RFC3339（`muted_all_until must be RFC3339` / `must be in the future`；与 `muted_all=false` 同传清空到期；单独传入隐含 `muted_all=true`）、`archived` 布尔。
  - 权限与 REST 相同：群聊需要群主/管理员（人类身份或 `from_agent` 角色，否则 403 `only group owner or admin can edit group settings`）；单聊仅接受 `auto_digest`、`model`、`announcement`，其余按 REST 顺序返回 400 `muted_all` → `slow_mode_seconds` → `archived` → `description` → `avatar_url` `is only supported for group conversations`；非成员 404。
  - 写入同一事务，`metadata` 与 REST 完全同构（`archived` 同时写/清 `archived_at`），写 `conversation.updated` 审计（detail 含 `via=mcp`），提交后广播 SSE `conversation.updated` 并触发 `conversation.updated` 生命周期 Webhook；返回 `conversation_id`、`room`、本次变更字段（含被清空的 `model`/`muted_all_until` 空串）与 `via=mcp`。
- MCP 发送门禁（`engine/internal/mcp/conversation_send_gates.go` + `war_room.go`）：
  - `handleRoomPost` 在会话绑定（显式 `conversation_id` 或 room 命中会话）并完成 `client_msg_id` 幂等重放之后、写入之前调用 `enforceConversationPostGatesTx`，REST `POST /conversations/{id}/messages` 的检查顺序与文案：归档群 403 `group is archived`（全员）；只读成员 403 `readonly members cannot send messages`；被禁言成员 403 `you are muted in this conversation`（`muted_until` 过期放行）；全员禁言群内非 owner/admin 403 `group is muted by an admin`（`muted_all_until` 过期放行）；人工发送（`from_agent` 为空或 `human`）在慢速模式窗口内 429 `slow mode: wait Ns`（按 `actor_id` 的最近一条 `from_agent='human'` 消息计时）。
  - 成员身份优先取 `from_agent` 对应的 Agent 成员记录，否则取调用人类成员；两者都无记录的房间消息不受门禁影响（保持旧 room 行为）。门禁判定抽成纯函数 `evaluateConversationPostGate` 便于单测。
- 文档：`docs/guides/2026-12-23-agent-desk-guide.md` 新增「Agent 侧群设置更新（MCP `conversation_manage` 的 `update_settings`）」条目并补充发送门禁说明；`prompts_resources.go` 产品手册第 4 节 `conversation_send` 与 `conversation_manage` 条目同步。
- 测试：`conversation_manage_test.go` 更新 action 枚举与 schema 属性断言，新增 `update_settings` 连库前校验与 db unavailable 用例、`TestMCPConversationSettingsHelpers`（空/上限/裁剪/URL/模型/静音逻辑/单聊群聊限制/settingsDetail）；新增 `conversation_send_gates_test.go` 的 `TestEvaluateConversationPostGate`（归档、只读、禁言与过期、全员禁言与 owner/admin 例外、慢速模式 429 与取整）。`gofmt`、`go vet`、`go build ./...`、离线全量（mcp/doc/events/httpapi/auth/workflowtpl）全过。
- 部署与生产验证：两次 arm64 发布（`3fc1567` 首次、`6adfd62` 门禁补齐后重发；备份 `/opt/xingyu/xingyu-engine.bak-20261223-mcpsettings` 与 `-mcpgates`），无新迁移，仅 `build engine` + `up -d --force-recreate engine`，healthy。生产 MCP 冒烟 **35/35 PASS**：建群 + 单聊；空设置/慢速越界/非法头像 URL/过去时间/非法模型/超长公告/非法会话 id 400、缺失会话 404；全量群设置（裁剪、`muted_all` + `until`、`model`、`auto_digest`、`slow_mode_seconds`）返回与 REST GET 回显一致；全员禁言时成员 Agent 发送 403 `group is muted by an admin`、REST 群主发送 201；`room` 局部更新清空模型与解除禁言后 REST 与 DB `metadata` 一致；仅 `muted_all_until`（+08:00 归一化为 UTC）隐含 `muted_all=true`、`muted_all=false` 清空到期；归档后 REST `archived=true`、成员 Agent 发送 403 `group is archived`，取消归档后发送恢复；单聊拒绝 `slow_mode_seconds`/`muted_all`/`archived`/`description`/`avatar_url`（各自 400 文案），接受 `auto_digest`/`model`/`announcement` 并由 REST 回显；DB 审计 `conversation.updated` detail `via=mcp` 且记录 `archived=true`；无鉴权 401。临时群/单聊/消息/审计/成员已清理回基线 `conv|3 msg|110 notif|0 ev|0 mem|6`，临时脚本已删。
- 未覆盖：只读成员 403 与成员级禁言 403 未在生产实测（生产仅单个人类账号且 MCP 群主身份无法把自己降为只读/禁言，由单测覆盖判定函数）；慢速模式 429 未在生产实测（MCP 默认 Agent 发送不触发，需 `from_agent=human` 且非管理员，由单测覆盖）；SSE/Webhook `conversation.updated` 未单独订阅断言；`member.removed` 等既有治理动作未在本轮冒烟。

## 22. Webhook 投递 `retrying` 状态落地（2026-12-23）

- 背景：`webhook_deliveries.status` 约束含 `retrying`，投递历史也接受 `status=retrying` 过滤，但 dispatcher 只写 `succeeded`/`failed`，重试接口只重置 outbox 行，`retrying` 过滤永远为 0 行。
- `engine/internal/events/webhook_deliveries.go`：`RetryWebhookDelivery` 在重置 `outbox_deliveries`（`pending`、`attempt_count=0`）后，把本次投递行 `status='failed'` 更新为 `'retrying'`；新增 `webhookDeliveryRetryable(status)`（`failed`/`retrying` 可重试，`retrying` 行再次重试为幂等重排队，outbox 处于 `processing` 时仍 409 `delivery is already being processed`，便于重试排队后 Webhook 被禁用导致卡住时重新启用后再排队）；`succeeded` 等仍 409 `only failed deliveries can be retried`。
- `engine/internal/events/webhook.go`：dispatcher 记录本次重投的新 `webhook_deliveries` 行后，把同租户、同 Webhook、同事件仍为 `retrying` 的旧行恢复为 `failed`（历史行永不改写为 `succeeded`，新结果只写在新行上）。
- 文档：`docs/guides/2026-12-23-agent-desk-guide.md` 新增「Webhook 投递状态 `retrying`（失败重试的中间态）」条目；`prompts_resources.go` 产品手册第 4 节投递历史与重试说明同步。
- 测试：`webhook_deliveries_test.go` 新增 `TestWebhookDeliveryRetryable`；`go vet ./internal/events ./internal/httpapi ./internal/mcp`、`go build ./...`、离线全量（events/mcp/doc/httpapi/auth/workflowtpl）全过。无新迁移。
- 部署与生产验证：arm64 发布（备份 `/opt/xingyu/xingyu-engine.bak-20261223-whretrying`），无新迁移，仅 `build engine` + `up -d --force-recreate engine`，healthy。生产冒烟 **17/17 PASS**：建 Webhook（订阅 `conversation.updated`，目标 example.com）+ REST 建群并改名触发真实投递得 `failed` 行（`attempt_count>=1`、`http_status` 非 200）；重试前 `status=retrying` 为空；`POST .../retry` 返回 202 `retry_scheduled` 后立即查 `status=retrying` 命中该行（`status:"retrying"`、`total>=1`）；`retrying` 行再次重试返回 202 或 409 `already being processed`；等待 outbox 重投完成回到 `retrying` 0 行、原行恢复 `failed` 且同事件新增一条 `failed` 行（`total>=2`）；未知投递 id 重试 404；恢复为 `failed` 后可再次 202 重试；`DELETE` Webhook 后投递历史清除且 `GET /deliveries` 404。临时 Webhook/会话/outbox/审计/成员已清理，基线恢复 `3|110|0|0|6`（outbox_events 228、outbox_deliveries 456、webhooks 0、webhook_deliveries 0），临时脚本已删。
- 未覆盖：`succeeded` 行重试 409 未在生产实测（example.com 始终失败，无法产生成功行，由 `webhookDeliveryRetryable` 单测覆盖）；Webhook 重试排队后被禁用导致 `retrying` 停留、再启用后幂等重排队路径仅单测/逻辑覆盖，未在生产实测。
## 23. 自定义模板活跃名称租户内唯一（2026-12-23）

- 背景：`workflow_templates` 无名称约束，同租户可创建/改名出多个同名 `active` 模板，列表与搜索出现重名混淆。
- 迁移 `0034_workflow_template_name_unique.sql`：部分唯一索引 `uq_workflow_templates_active_name ON workflow_templates (tenant_id, lower(name)) WHERE status = 'active'`（大小写不敏感；停用模板释放名称；回滚 `DROP INDEX IF EXISTS uq_workflow_templates_active_name`）。
- `engine/internal/workflowtpl/name_uniqueness.go`：`ActiveNameIndex` 常量、`NameConflictErr`（409 `template name already exists`，details 带 `name`）、`IsActiveNameUniqueViolation`（SQLSTATE 23505 且约束名匹配）、`MapActiveNameConflict`（并发竞态兜底映射 409）、`EnsureActiveNameAvailable`（同租户其他 `active` 模板 `lower(name)` 相同即 409，排除自身；停用模板不占用名称）。
- `engine/internal/httpapi/templates.go`：`createTemplate` 事务内插入前校验并映射唯一索引冲突；`updateTemplate` 在最终 `status=active` 时校验（改名、重新启用、改回 active 都覆盖），同一模板自身改名不冲突；`engine/internal/mcp/workflow_templates.go` 的 `template_create`/`template_update` 同步校验并更新工具描述。
- 文档：`prompts_resources.go` 产品手册模板条目补充活跃模板名唯一说明；`docs/guides/2026-12-23-agent-desk-guide.md` 新增「自定义模板重名校验（活跃模板租户内唯一）」条目。
- 测试：`workflowtpl/name_uniqueness_test.go` 覆盖 409 映射、唯一索引冲突识别（含包装错误、其他约束、其他 SQLSTATE、普通错误）、透传；`go vet ./internal/workflowtpl ./internal/httpapi ./internal/mcp ./internal/events`、`go build ./...`、离线全量（mcp/doc/events/httpapi/auth/workflowtpl）全过。
- 部署与生产验证：arm64 发布（备份 `/opt/xingyu/xingyu-engine.bak-20261223-tplname`），`build engine migrator` + `run --rm migrator`（`schema_migrations` 最新 `0034_workflow_template_name_unique.sql`，索引存在）+ 重建 `engine`，healthy。生产冒烟 **16/16 PASS**：REST 创建 Alpha 201；同名/大小写不同重复创建 409；改名到已有 active 名 409；改回自身名称 200；停用 Alpha 后复用该名创建 201；重新启用 Alpha 与在用的同名模板冲突 409；改名让出后再启用 200；MCP `template_create` 重名与大小写重名均 409、新名成功、`template_update` 改名到已有 active 名 409、改回自身名成功。另以裸 SQL 同事务插入两条仅大小写不同的 active 同名模板，数据库报 `duplicate key value violates unique constraint "uq_workflow_templates_active_name"`（事务整体回滚）验证索引兜底。临时模板 4 条已物理清理，`workflow_templates` 0 行、`workflow_template_uses` 0 行，基线恢复 `3|110|0|0|6`（outbox_events 228）；临时脚本已删。
- 未覆盖：并发创建/改名的竞态路径（唯一索引映射 409）仅单测 `MapActiveNameConflict` 覆盖，未在生产并发实测；内置 `builtin:*` 官方模板名不在租户唯一约束范围内（有意设计）。
## 24. 消息撤回释放幂等键（client_msg_id）（2026-12-23）

- 背景：消息撤回后原行仍保留 `client_msg_id` 并继续占用部分唯一索引 `agent_room_messages_client_msg_sender_uidx`，发送者用同一 `client_msg_id` 重试发送会命中原墓碑并返回 200 `deduplicated=true` 的已撤回消息，重试静默丢失消息。
- 修复（无迁移）：REST `POST /api/v1/conversations/{id}/messages/{messageID}/retract`（`engine/internal/httpapi/conversations.go`）与 MCP `conversation_manage` `retract_message`（`engine/internal/mcp/conversation_messages.go`）写撤回墓碑的 UPDATE 同时 `client_msg_id = NULL`，释放「房间/会话 + 发送者 + client_msg_id」幂等键。撤回后同 key 再发会正常创建新消息（201 / 新 `message_id`）；未撤回消息幂等重放行为不变（200 + 原消息 + `deduplicated=true`）；撤回墓碑 `client_msg_id` 回显为空；撤回本身仍幂等（重复撤回不再改写）。`room_rewind`（rewind_to/retract_one）与 `supersedes_id` 覆盖旧消息路径不释放幂等键（明确边界）。
- 文档：`engine/internal/mcp/prompts_resources.go` `retract_message` 描述与 `docs/guides/2026-12-23-agent-desk-guide.md` 新增「消息撤回后释放幂等键」条目（注意 REST 撤回路径为 `POST .../messages/{messageID}/retract`，不是 DELETE）。
- 测试与部署：`gofmt`；分步骤 `go vet ./internal/{mcp,httpapi,events,workflowtpl}`、`go build ./...`、离线全量（mcp/doc/events/httpapi/auth/workflowtpl）全过（一次多包 `go vet` 调用本机卡住约 13 分钟，拆单包即 0.3–0.6s，重启后正常）。arm64 发布（备份 `/opt/xingyu/xingyu-engine.bak-20261223-idemretract`，无新迁移不跑 migrator），容器 healthy。
- 生产冒烟 **14/14 PASS**：REST 建群 201；带 `client_msg_id` 发送 201；撤回前重放 200 `deduplicated=true` 且同 id；`POST .../retract` 200；墓碑 `retracted=true` 且 `client_msg_id` 已清空；撤回后同 key 再发 201 新消息 id 不同；新消息重放 200 去重到新 id；MCP `conversation_send` 带 key 成功、撤回前重放去重同 id；MCP `retract_message` 成功且墓碑 key 清空；MCP 撤回后同 key 再发得到新 `message_id`；REST 时间线可见新 MCP 消息带 key；`message.retracted` 审计两路径各 1 条。清理后基线 `3|110|0|228|6`（outbox_events 228）。临时脚本已删。
- 未覆盖：撤回后并发同 key 重放竞态（依赖既有部分唯一索引 23505 兜底 + 本修复清空键）未在生产人为构造；`room_rewind`/`supersedes_id` 旧消息保留原 key（未纳入本次范围）。
## 25. Outbox 死信查询与重排接口（2026-12-23）

- 背景：`outbox_deliveries` 在 Worker 重试 5 次后进入 `dead_letter` 状态，此前没有任何 REST/MCP 入口可以列出或恢复这些死信（遗留边界「Webhook `dead_letter` 无专门查询接口」）；运维只能直连数据库。
- 新增 REST（租户管理员 `admin` / `admin:manage` scope，否则 403 `SCOPE_INSUFFICIENT`；不改 MCP 工具与页面，无迁移）：
  - `GET /api/v1/ops/outbox/dead-letters`：按 `updated_at DESC, id DESC` 倒序分页列出本租户 `delivery_status='dead_letter'` 的 outbox 投递，响应 `{"consumer_name","deliveries":[...],"total","has_more","next_cursor"}`；可选 `consumer_name` 过滤（trim、≤128 字符，超长 400）、`limit` 默认 20 最大 100、`cursor` 走通知中心同款 keyset 游标（非法 400）。每行含 `id/event_id/consumer_name/dedup_key/event_type/aggregate_type/aggregate_id/attempt_count/last_error/run_after/updated_at`（`event_type/aggregate_type/aggregate_id` 来自关联 `outbox_events`）。
  - `POST /api/v1/ops/outbox/dead-letters/{id}/requeue`：租户事务内 `FOR UPDATE` 读取该行，仅 `dead_letter` 可重排；重置为 `delivery_status='pending'`、`attempt_count=0`、`run_after=NOW()` 并清空 `lease_until`/`last_error`，交由对应 consumer 的 Worker 下一轮重新投递；返回 202 `{"status":"requeued","id","event_id","consumer_name"}`。id 非法 400 `invalid outbox delivery id`；不存在/跨租户 404 `outbox delivery not found`；非死信 409 `only dead-letter deliveries can be requeued`。
- 代码：`engine/internal/events/outbox_dead_letters.go`（`ListOutboxDeadLetters`、`RequeueOutboxDeadLetter`、`normalizeDeadLetterLimit`/`normalizeDeadLetterConsumer`）；`engine/internal/httpapi/ops_dead_letters.go`（`parseOutboxDeadLetterQuery`、`outboxDeadLetterListResponse`、两个 handler）；路由 `engine/internal/httpapi/router.go`（旧版 `router_v2.go` 之外的通用路由段，紧邻 `/api/v1/ops/metrics`）；OpenAPI 清单 `engine/internal/httpapi/openapi.go` 同步。
- 测试：新增 `events/outbox_dead_letters_test.go`（limit 归一化、consumer_name trim/长度边界）；新增 `httpapi/ops_dead_letters_test.go`（非管理员 403、非法 id 400、查询参数默认/夹取/游标往返/非法 cursor 400/超长 consumer 400、列表响应空页与满页 `next_cursor` 往返）。`gofmt`、`go vet ./internal/events`、`go vet ./internal/httpapi`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）全部通过。
- 部署与生产冒烟 **16/16 PASS**（arm64 发布，备份 `/opt/xingyu/xingyu-engine.bak-20261223-deadletter`，无新迁移不跑 migrator，容器 healthy）：合成 2 条 `consumer_name=smoke_*` 的死信 outbox 事件/投递 → 列表 `limit=1` 第 1 页 200（最新行、全字段、`has_more=true`、`total=2`、`next_cursor` 非空）→ 游标第 2 页 200（另一行、`has_more=false`）→ `consumer_name=webhook_dispatcher` 过滤不混入 → 非法 cursor 400、超长 consumer 400、重排非法 id 400、未知 id 404 → 重排 OD1 返回 202 `requeued` 且库内变为 `pending|0|NULL|NULL|run_after 已到期` → 再次重排同一行 409 → 列表只剩 OD2。清理后 outbox 基线恢复 `228|456|0`（events|deliveries|dead_letter），无残留。临时脚本与二进制已删。
- 未覆盖：非管理员（真实 member/readonly 会话）403 仅单测覆盖（PAT 为 admin）；`.md` 外的手册 `prompts_resources.go` 未新增该运维端点（与 `/api/v1/ops/metrics` 一样属运维 REST，未进 Agent 产品手册）；不涉及 MCP 工具（工具总数仍 43）；`dead_letter` 死信的产生依赖 Worker 5 次失败，生产冒烟用合成行验证，未真实制造 Worker 连续失败。
## 26. 通知未读数轻量接口 + MCP `notification_manage` `unread_count`（2026-12-23）

- 背景：通知列表接口返回的 `unread_count` 已存在，但缺少只看未读徽标的轻量查询（§14 早前记录「未提供单独 `GET /api/v1/notifications/unread-count` 轻量接口」）；每轮轮询或只看红点都不得不拉一整页通知。
- 新增 REST `GET /api/v1/notifications/unread-count`（需认证，无额外 scope 要求；不改页面、无迁移）：返回 `{"unread_count": n}`，带 `Cache-Control: no-store`；语义与列表 / 单条已读 / 全部已读返回的未读数完全一致（`recipient_id = EffectiveUserID()` 且 `is_read = FALSE`）；无数据库时 503 `db unavailable`。OpenAPI 清单（events tag）已同步。
- MCP（rooms 工具集，writer）`notification_manage` 新增 `action=unread_count`：无必填参数，返回 `{"unread_count": n}`；枚举更新为 `list, unread_count, mark_read, mark_all_read`，校验错误文案同步；`prompts_resources.go` 产品手册同步。工具总数仍 43（core 11、rooms 6、templates 6 等），不超过每工具集 8 个上限。
- 代码：`engine/internal/events/notifications.go`（`WebhookService.CountUnread`，nil 服务/连接池降级为 503）、`engine/internal/httpapi/notifications.go`（`unreadNotificationCount`）、`engine/internal/httpapi/router_v2.go`（路由注册于 `/notifications` 与 `/notifications/read-all` 之间）、`engine/internal/httpapi/openapi.go`、`engine/internal/mcp/notification_manage.go`、`engine/internal/mcp/prompts_resources.go`。
- 测试：`engine/internal/httpapi/notifications_test.go` 新增 `TestUnreadNotificationCountHandlerWithoutDB`（无连接池 503 `db unavailable` 且响应头 `no-store`）与 `TestUnreadNotificationCountWithoutService`（nil `*events.WebhookService` 不 panic，返回 503 `AppError`）；`engine/internal/mcp/notification_manage_test.go` 更新枚举断言并把 `unread_count`（带/不带多余参数）纳入无数据库校验分支。`gofmt`、分步 `go vet ./internal/events|httpapi|mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）全部通过。
- 部署与生产冒烟 **19/19 PASS**（arm64 发布，备份 `/opt/xingyu/xingyu-engine.bak-20261223-unreadcount`，无新迁移不跑 migrator，容器 healthy）：未认证 401；基线未读数 200 且为 0、与列表 `unread_count` 一致、`cache-control: no-store`；合成 2 条 `event_type=smoke_unread_count` 的未读通知后 REST 与 MCP `unread_count` 均返回 2、列表 `unread_count=2`；REST 标记一条已读后 REST/MCP 未读数变 1；MCP `mark_read` 另一条后两边都回 0；MCP `mark_all_read` 正常（`marked=0`）；rooms 工具集仍 6 个工具且 `notification_manage` 枚举含 `unread_count`；全量 `?toolset=all` 仍 43 个工具。清理合成通知后 `notifications=0` 恢复基线。临时 `.cjs` 与二进制已删。
- 未覆盖：非认证主体以外的权限差异（无 scope 门槛，任意登录主体只能读自己的未读数，单测只覆盖无数据库 503 分支，未构造第二主体）；`unread_count` 在真实跨主体通知场景下未单独冒烟（计数 SQL 与列表/已读接口同源）；前端轮询接入按用户口径暂不做页面改动。
## 27. Webhook 创建收紧为租户管理员 + 创建响应禁缓存（2026-12-23）

- 背景：§14「Webhook 管理 REST API」交付时明确记录遗留不一致：`GET/PATCH/DELETE /api/v1/webhooks*` 与投递历史/重试都要求 `tenantAdminOK`（`admin`/`admin:manage`/`*` scope），但 `POST /api/v1/webhooks` 仍保持原样「任意认证主体可创建」。创建接口会签发 `signing_secret` 并允许把租户事件外推到任意外部 URL，权限口径必须与其余管理接口一致。
- 改动：`engine/internal/httpapi/router_v2.go` 把 `POST /api/v1/webhooks` 的内联匿名 handler 改为 `r.createWebhook`；`engine/internal/httpapi/webhooks.go` 新增 `createWebhook`，入口先 `Cache-Control: no-store` 再 `requireWebhookAdmin`（无权限 403 `SCOPE_INSUFFICIENT`，且在校验/解析请求体之前即返回），之后才解析 JSON 体并调用 `WebhookService.CreateWebhook`，201 响应结构与全部业务校验（SSRF、`subscribed_events`、`conversation_ids`）不变。`openapi.go` 中该路径描述更新为「admin scope, secret returned once」。无迁移、无 MCP 改动、不改页面。
- 测试：`engine/internal/httpapi/webhooks_test.go` 的 `TestWebhookManagementRequiresAdmin` 加入 `create`（非管理员 403 `SCOPE_INSUFFICIENT`）；新增 `TestCreateWebhookRejectsInvalidJSONAndDisablesCaching`（admin 传畸形 JSON → 400 且 `Cache-Control: no-store`；无 admin scope 主体即使畸形 JSON 也先 403，且带 `no-store`）。`gofmt`、`go vet ./internal/httpapi`、`go build ./...`、离线全量（httpapi/mcp/doc/events/auth/workflowtpl `-count=1`）通过。
- 部署与生产冒烟 **12/12 PASS**（arm64 发布，备份 `/opt/xingyu/xingyu-engine.bak-20261223-whcreate`，无新迁移，容器 healthy）：未认证创建 401；admin + 畸形 JSON 400 且 `cache-control: no-store`；admin 创建 201 返回 `id` 与 `signing_secret` 且带 `no-store`；列表可见且不返回 `signing_secret`/`secret_hash`；详情同样不含密钥；删除 200 `deleted`；列表回到 `total=0`；MCP `?toolset=all` 仍 43 工具。SQL 核对基线 `webhooks=0|webhook_deliveries=0|notifications=0|outbox_events=228|outbox_deliveries=456|dead_letter=0`。临时脚本已删。
- 未覆盖：生产为单账号（owner PAT 带 `*`），非管理员 403 仍仅单测覆盖，未构造第二非管理员主体实测；原并行会话的桌面端 `desktop/ui/*` 与设计稿未触碰。
## 28. MCP `conversation_manage` 群邀请与入群审批（2026-12-23）

- 背景：REST 已有群邀请（`POST/GET /api/v1/conversations/{id}/invites`、`DELETE .../invites/{inviteID}`）与入群申请审批（`GET .../join-requests`、`POST .../join-requests/{requestID}/approve|reject`），但 MCP `conversation_manage` 没有对等动作，Agent 无法代替群主/管理员生成邀请链接或审批入群申请（§12 Phase 2 群治理对等缺口）。
- 新增 MCP `conversation_manage`（rooms 工具集，writer；工具总数仍 43，rooms 仍 6）6 个动作：`create_invite`、`list_invites`、`revoke_invite`、`list_join_requests`、`approve_join_request`、`reject_join_request`。实现于新文件 `engine/internal/mcp/conversation_invites.go`（与 `conversation_manage.go` 同包），复用 `loadConversationManageTarget`（人类 + `from_agent` 取较高角色）、`recordMCPConversationEvent` 审计、`broadcastConversationEvent` SSE/Webhook；语义与文案对齐 REST：仅群聊（单聊 400 `invites/join requests are only supported for group conversations`）、owner/admin 才可操作（否则 403 `only group owner or admin can ...`）、非成员 404；`create_invite` 校验 `expires_in_seconds` 0..2592000、`max_uses` 0..10000（0=不限），签发 24 字节 base64url token，返回 `ok` + `invite{id,conversation_id,token,requires_approval,expires_at,max_uses,uses,created_at,join_path}`，审计 `invite.created`；`list_invites` 最新 50 条；`revoke_invite` 仅撤销未撤销行（重复/不存在 404 `invite not found`，审计 `invite.revoked`）；`list_join_requests` status 默认 `pending`、可选 `approved|rejected|all`，最新 100 条并带 `display_name`；`approve_join_request` upsert 成员、原邀请存在时 `uses+1`、更新会话 `updated_at`、审计 `join_request.approved` 并广播 `conversation.updated`；`reject_join_request` 审计 `join_request.rejected`；已决申请 400 `join request is already decided`，不存在 404 `join request not found`。非法 `invite_id`/`request_id`/`status`/范围参数在无数据库时也先返回确定性 400。`prompts_resources.go` 产品手册、工具标题/描述/InputSchema（新增 `invite_id/request_id/requires_approval/expires_in_seconds/max_uses/status` 属性）同步。
- 顺带修正（REST + MCP 同一 SQL）：`approve_join_request` / REST approve 的成员 upsert 原为 `DO UPDATE SET role='member'`，若申请人当前已是活跃群成员且角色为 owner/admin 会被降级为 member（生产冒烟首跑复现：审批后 owner 变 member 导致后续群管理动作 403）。现改为 `role = CASE WHEN agent_conversation_members.left_at IS NULL AND role IN ('owner','admin') THEN role ELSE 'member' END`：活跃 owner/admin 保持不变，离群后重新入群者或普通成员仍为 `member`。REST 侧改动在 `engine/internal/httpapi/conversation_invites.go`（同 SQL，经同一发布验证编译，REST 路径未单独生产冒烟）。
- 测试：`engine/internal/mcp/conversation_manage_test.go` 更新枚举/属性/错误文案断言，新增邀请与入群申请 11 条前置校验用例、8 条无数据库 503 用例与 `TestConversationInviteHelpers`（选项范围、status 归一化、token 无填充且不重复、群类型与角色门禁）。`gofmt`、分步 `go vet ./internal/mcp|httpapi`、`go build ./...`、离线全量（mcp/httpapi/doc/events/auth/workflowtpl `-count=1`）通过。
- 部署与生产冒烟 **35/35 PASS**（arm64 发布，备份 `/opt/xingyu/xingyu-engine.bak-20261223-mcpinvites`；首跑发现上述降级问题后修复并重新发布，容器 healthy）：rooms 工具集 6 个工具且 `conversation_manage` 枚举含 6 个新动作、标题含「群邀请与入群审批」；REST 建临时群 → `create_invite`（`requires_approval=true,expires_in_seconds=3600,max_uses=2`）返回 token/join_path/expires_at 且 `invite.created` 有 MCP 审计；`list_invites` 可见；`revoke_invite` 成功、重复撤销 404 `invite not found`、审计 1 条；无选项再建邀请返回 `requires_approval=false,max_uses=0` 且无 `expires_at`；SQL 合成待审申请（绑定该邀请）→ `list_join_requests` 默认 pending 可见（含 invite_id/display_name）→ `approve_join_request` 成功、邀请 `uses=1`、重复审批 400 `already decided`、`status=approved` 可见且 `decided_by` 为当前主体、`join_request.approved` 审计 1 条、原 owner 仍为 `owner` 且活跃；再合成待审申请 → `reject_join_request` 成功、pending 清零、`status=rejected` 可见、`join_request.rejected` 审计 1 条；6 类非法参数/未知会话/未知申请负例全部命中预期错误。临时群与全部关联行已清理，基线 `3|0|0|0|110` 恢复（会话|邀请|申请|会话事件|消息），outbox 保持 `228|456`、notifications/webhooks 为 0；临时脚本已删。
- 未覆盖：生产单账号（1 个 principal），非成员 404、普通成员 403、单聊 400、离群成员重新入群降为 `member` 等分支仅单测/代码对齐覆盖，未构造第二身份或离群成员实测；REST approve 的 SQL 修正随本版上线但未单独用 REST 路径冒烟（与 MCP 同一语句）；`from_agent` 以 Agent 管理员角色操作的路径与既有动作一致，未单独实测；不改页面。
## 29. Webhook 同步测试投递接口（`POST /api/v1/webhooks/{id}/test`）（2026-12-23）

- 背景：Webhook 管理已有列表/详情/PATCH/DELETE/投递历史/失败重试，但管理员在登记新 Webhook 或重新启用熔断禁用的 Webhook 前，无法验证目标地址能否收到并校验签名请求（必须真的发一条消息走 outbox 才能看到投递记录），且失败还会推高 `consecutive_failures`。
- 新增 REST `POST /api/v1/webhooks/{id}/test`：`tenantAdminOK`（admin / admin:manage / `*` scope，否则 403 `SCOPE_INSUFFICIENT`，与其他 Webhook 管理接口一致；响应统一 `Cache-Control: no-store`）。服务端同步向 `target_url` POST 一个真实格式的 `webhook.ping` 事件信封（`domain.EventEnvelope`：`event_type=webhook.ping`、`aggregate_type=webhook`、`aggregate_id=<id>`、`payload={webhook_id,name,test:true}`、`trace_id=webhook-ping`），请求头与真实投递一致（`Content-Type: application/json`、`X-XingYu-Event`、`X-XingYu-Timestamp`、`X-XingYu-Signature: sha256=...`），复用 `security.NewSSRFSafeClient(10s)`。成功/失败均返回 200 `WebhookPingResult{webhook_id,event,enabled,delivered,http_status,response_excerpt,duration_ms,timestamp,error?}`：2xx → `delivered=true`；非 2xx 或连接失败 → `delivered=false`（连接失败时 `http_status=null` 且在 `error` 返回原因），`response_excerpt` 最多 512 字节。完全无副作用：不写 outbox、不写 `webhook_deliveries`、不改 `enabled/consecutive_failures`，允许对 `enabled=false` 的 Webhook 测试（回显 `enabled:false`）。404 `webhook not found`、400 `invalid webhook id`。无迁移、MCP 无改动。
- 代码：`engine/internal/events/webhook_ping.go`（`WebhookPingEvent`、`WebhookPingResult`、可注入 `*http.Client` 的 `sendWebhookPing` 便于单测、`WebhookService.PingWebhook`：先校验 id（零 uuid 400）再判 `w == nil || w.appPool == nil` → 503 `db unavailable`，租户事务内查 `target_url/signing_secret/enabled/name`，无行 404）；`engine/internal/httpapi/webhooks.go`（`testWebhook` handler）、`router_v2.go`（注册 `POST /api/v1/webhooks/{id}/test`）、`openapi.go`（events tag 新增该路径）。
- 测试：`engine/internal/events/webhook_ping_test.go`（httptest 目标校验方法/Content-Type/`X-XingYu-Event`/`X-XingYu-Timestamp`/HMAC 签名与响应摘要、500 响应摘要截断到 512、连接失败返回 transport error 且无状态码、nil 连接池与 nil 服务 503 `db unavailable`、零 id 400）；`engine/internal/httpapi/webhooks_test.go`（`TestWebhookManagementRequiresAdmin` 加入 `test`、`TestWebhookHandlersRejectInvalidID` 加入 `test`、新增 `TestTestWebhookHandlerWithoutDB`：无连接池 503 且 `no-store`、nil 服务 503 不 panic）。`gofmt`、分步 `go vet ./internal/events|httpapi`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）通过。
- 部署与生产冒烟 **19/19 PASS**（arm64 发布，备份 `/opt/xingyu/xingyu-engine.bak-20261223-whtest`，无新迁移，容器 healthy）：未认证 401；非法 id 400 `invalid webhook id`；未知 Webhook 404 `webhook not found`；建临时 Webhook（目标 `https://example.com/xingyu-ping-smoke-*`，example.com 对 POST 返回 405）→ ping 返回 200 且 `cache-control: no-store`、`webhook_id/event=webhook.ping/enabled=true`、`http_status` 为数字（≥400）且 `delivered=false`、`response_excerpt` 非空、`timestamp` 为当前 Unix 秒字符串且 `duration_ms` 合理；ping 后 SQL 核对 `webhooks.enabled|consecutive_failures = true|0`、`webhook_deliveries` 无新行（无副作用）；PATCH `enabled=false` 后 ping 仍 200 且回显 `enabled=false`、状态不变；删除 Webhook 200、列表回到 `total=0`；SQL 基线 `webhooks=0|webhook_deliveries=0|outbox_events=228|outbox_deliveries=456` 前后一致。临时脚本已删。
- 未覆盖：生产无公网 2xx 接收端，`delivered=true` 成功分支仅由 httptest 单测覆盖（生产实跑的是 example.com 返回 405 的失败分支）；非管理员 403 仅 `TestWebhookManagementRequiresAdmin` 单测覆盖（生产单账号）；`duration_ms`/10 秒超时的真实慢目标未测；不改页面。
## 30. MCP `conversation_manage` 新增消息置顶/取消置顶（`pin_message` / `unpin_message`）（2026-12-23）

- 背景：REST 已有 `POST/DELETE /api/v1/conversations/{id}/messages/{messageID}/pin`（会话 `metadata.pinned_message_id/pinned_by/pinned_at` + `message.pinned`/`message.unpinned` 审计 + SSE `conversation.updated`），但 Agent 通过 MCP 无法置顶重要消息或清除置顶；`conversation_manage` 已有编辑/撤回消息动作，补齐置顶对等。
- 实现：新文件 `engine/internal/mcp/conversation_pin.go`：`conversationPinGate`（群聊要求 owner/admin，单聊任意成员；文案与 REST 一致 `only group owner or admin can pin/unpin messages`）、`conversationManagePinMessage`（校验 `message_id`、`resolveManageTargetID`、事务内 `loadConversationManageTarget` → 权限门槛 → `SELECT ... FOR UPDATE` 校验消息存在且未撤回 → `UPDATE agent_conversations SET metadata = metadata || {pinned_message_id, pinned_by, pinned_at}` → `recordMCPConversationEvent("message.pinned", "message", msgID, {via:"mcp", pinned_at})`；事务后 `broadcastConversationEvent("conversation.updated", …)`；返回 `{ok, conversation_id, pinned_message_id, pinned_by, pinned_at, via}`）、`conversationManageUnpinMessage`（锁定会话行读当前 `pinned_message_id`，不匹配 404 `message is not pinned`，清空三字段，`message.unpinned` 审计 + SSE，返回 `{ok, conversation_id, message_id, pinned_message_id:"", via}`）。`conversation_manage.go`：`action` 枚举/actionList 加 `pin_message`、`unpin_message`，`message_id` 在连库前校验（`message_id must be a uuid`），工具标题补「置顶消息」，描述补两动作说明；`prompts_resources.go` 产品手册新增「Message pinning through `conversation_manage`」条目（首字节 112 无 BOM）。
- 测试：`conversation_manage_test.go` 枚举断言更新为 20 个动作、actionList 断言更新、`TestConversationManageValidationWithoutDB` 新增 pin/unpin 的 message_id 400 用例（`pin_message` 缺/非 uuid/全零，`unpin_message` 用 `room` 缺/非法）与合法参数落 `db unavailable`、新增 `TestConversationPinGate`（单聊任意角色放行、群聊 member/readonly/空 403 文案与状态码、owner/admin 放行、工具描述与手册含 `action=pin_message`/`action=unpin_message`/`message is not pinned`/`conversation.updated`）。`gofmt`、`go vet ./internal/mcp`、`go build ./...`、离线全量测试通过。
- 部署与生产冒烟 **21/21 PASS**（arm64 发布，备份 `/opt/xingyu/xingyu-engine.bak-20261223-mcppin`，无迁移，容器 healthy）：`tools/list` 枚举含两动作且描述/标题更新；MCP 建临时群（成员 `agent:claude`）→ REST 发两条消息并撤回第二条；`pin_message` 非法/缺失 `message_id` → 400；未知消息 uuid → `message not found`；置顶 `msg1` → 返回 `pinned_message_id/pinned_by(=principal)/pinned_at/via=mcp`，SQL 核对 `metadata.pinned_message_id|pinned_by` 已写入且 `agent_conversation_events` 有 `message.pinned|message|msg1|mcp`；置顶已撤回 `msg2` → `retracted message cannot be pinned`；`unpin_message` 传错消息 ↔ `message is not pinned`；用真实 `room` 值 `unpin_message` → `ok`、`pinned_message_id=""`，SQL `metadata` 清空且审计 `message.unpinned|msg1|mcp`；再次 unpin → `message is not pinned`；重新置顶后 REST `GET /conversations/{id}` 回显 `msg1`；REST 删除临时群并按 FK 顺序清理会话数据，基线 `webhooks=0|webhook_deliveries=0|notifications=0|outbox_events=228|outbox_deliveries=456|agent_conversations=3|invites=0|join_requests=0|agent_conversation_events=0|agent_room_messages=110` 前后一致。临时脚本已删。
- 未覆盖：生产单账号无法构造群内非管理员成员做 403 冒烟（`from_agent` 为低角色成员时会与调用人类 owner 角色取较高者，仍为 owner），403 门槛由 `TestConversationPinGate` 单测覆盖；单聊置顶路径仅单测 gate 覆盖；SSE `conversation.updated` 实时帧未连流验证（`broadcastConversationEvent` 与既有动作同路径）。
## 31. MCP `conversation_manage` 新增审计事件查询 `list_events`（2026-12-23）

- **背景**：REST 已有 `GET /api/v1/conversations/{id}/events`（群主/管理员可读的群管理审计日志），MCP 侧无对等读取能力，Agent 无法自行核查谁改了角色、撤回了消息或审批了入群。
- **实现**：新增 `engine/internal/mcp/conversation_events.go`（`conversationAuditGate`、`parseConversationEventsArgs`、`conversationManageListEvents`），复用 `loadConversationManageTarget` 与 `resolveManageTargetID`。`conversation_manage.go` 枚举/schema/校验/dispatch 增加 `list_events` 及 `before`、`limit` 参数（共 21 动作，标题与描述同步）；`prompts_resources.go` 产品手册新增 Message audit events 条目。返回值：`{conversation_id, room, events[], count, has_more, next_before}`；分页用 `before`（RFC3339）游标，`next_before` 取当前页最后一条 `created_at`（RFC3339Nano），查询 `LIMIT limit+1` 判定 `has_more`。
- **权限与校验**：群聊 owner/admin（人类或 `from_agent` 取较高角色），否则 403 `only group owner or admin can view audit events`；单聊任意成员；`limit` 越界 400、`before` 非 RFC3339 400（连库前校验）；非成员 404。只读，无审计/SSE/Webhook 副作用。
- **测试**：`conversation_manage_test.go` 更新枚举（21 动作）、schema 断言、`list_events` 非法参数与 `db unavailable` 用例；新增 `TestConversationAuditGate`（DM 任意角色放行、群聊 member/readonly 403、owner/admin 放行、参数默认/边界/RFC3339 解析、描述与手册断言）。`go vet ./internal/mcp`、`go build ./...`、离线测试包（events/httpapi/mcp/doc/auth/workflowtpl）全绿。
- **部署与生产冒烟 27/27 PASS**：arm64 无迁移发布（备份 `xingyu-engine.bak-20261223-mcpEvents`，容器 healthy）。验证：`tools/list` rooms 6 工具、枚举含 `list_events`、描述与 schema 含 `before`/`limit`；limit 0/201 与非法 `before` 400；未知会话报错；建临时群后立即读到 `conversation.created`（含 `actor_name=星屿`）；改名 + 发消息 + REST 置顶后 `list_events` 含 `message.pinned`（`actor_type=human`、`target_id=message_id`、`detail` 存在），时间倒序；`room` 选择器 + `limit=1` 翻页首尾不重复且 `next_before` 有效；与 REST `GET /conversations/{id}/events` 行 id 顺序逐条一致；删除临时群并按 FK 顺序清理后基线恢复（`outbox 228|456`、`agent_conversations=3`、`agent_room_messages=110`）。
- **未覆盖**：生产单账号无法构造群内非管理员 403（单测覆盖）；单聊读取仅 gate 单测覆盖；`next_before` 在毫秒内多条事件同时间戳时的边界按 `id DESC` 由 SQL 保证，未单独生产构造。
## 32. MCP `conversation_read` 新增 `mention=me` 过滤（2026-12-23）

- **背景**：REST 已有 `GET /api/v1/conversations/{id}/messages?mention=me`（看 @我 / @所有人 的消息），MCP `conversation_read` 无对等过滤，Agent 无法只拉取自己被提及的消息。
- **实现**：`engine/internal/mcp/war_room.go` 新增 `roomMentionPredicate(mention, forAgent, userID)`，仅在 `mention=me` 时生效：`for_agent` 非空按 Agent 视角（`mentions[]` 含该 handle 或 `metadata.mention_all=true`），否则按人类调用者视角（`metadata.mention_users @> [principal]` 或 `mention_all=true`）；零 principal 时只匹配 `mention_all`。SQL 占位符改为动态编号（mention 参数、游标、limit 顺序追加），`unread_remaining` 计数 SQL 同样拼入 mention 条件。`handleRoomRead` 顶部先解析并校验 `mention`（非 `me` 返回 400 `mention must be me`，nil DB 时同样校验），再走 nil-pool 返回。`conversations.go` `handleConversationRead` 输入/转发增加 `mention`；`server.go` `conversation_read` schema 增加 `mention`、描述写明 `mention=me`；`prompts_resources.go` 产品手册 §4 同步。顺带修复 `handleRoomRead` 中 `for_agent`、`claim_for` 先 `TrimPrefix("@")` 后 `TrimSpace` 的顺序 bug（`"  @Claude "` 之前地址过滤失效），改为先 trim 再去 `@`。
- **测试**：`conversation_read_test.go` 新增 `TestRoomMentionPredicate`（空/非 me 不过滤、Agent handle 归一化与占位符格式化、人类 mention_users JSONB 参数、零 principal 仅 mention_all）、`TestHandleRoomReadMentionValidation`（非法值 400 BAD_REQUEST、`mention=me` nil DB 正常返回）、`TestConversationReadToolAdvertisesMentionFilter`（core schema/描述/手册含 mention=me）。`go vet ./internal/mcp`、`go build ./...`、离线测试包全绿。
- **部署与生产冒烟 37/37 PASS**：arm64 无迁移发布（备份 `xingyu-engine.bak-20261223-mcpMention`、`-mcpMention2`，容器 healthy）。验证：core `tools/list` 11 工具且 `conversation_read` schema/描述含 `mention`；临时群内发 5 条（纯文本、`@claude`、`mentions=["claude"]`、`@全体成员`、`@星屿` 自发自提）；MCP 人类视角 `mention=me` 与 REST `mention=me` 返回消息 ID 逐条一致（含 `@全体成员` 与 `mention_users` 含本人那条，排除其余）；`for_agent=claude` 时含 `@claude`/`mentions[]`/`mention_all`，排除纯文本与仅人类提及，`"  @CLAUDE "` 结果一致；不带 mention 时 agent 能看到纯文本广播；`mention=anyone|all` 返回 `mention must be me`；`limit=1` 翻页游标不重复且不含纯文本；`mark_read` 建立游标后再发 `@claude` + 纯文本，`unread=true&mention=me` 只返回新 `@claude`、`order=asc`、`unread_remaining=0`（计数排除更新的纯文本），不带 mention 时返回两条；删除临时群并按 FK 顺序清理后基线恢复（`0|0|0|228|456|3|0|0|0|110`）。
- **未覆盖**：`room_read`（core）schema 未声明 `mention`（底层已支持，仅 `conversation_read` 对外披露）；真实 Agent 二次调用/群内多人类成员视角仅由单测与本次单账号冒烟覆盖。
## 33. MCP `conversation_list` 过滤/游标分页/未读对齐 + `room_read` 声明 `mention`（2026-12-23）

- **背景**：产品手册 §4 声称 `conversation_list` 返回未读数与最后一条消息，REST `GET /api/v1/conversations` 也已支持 `kind/project_id/q/pinned/cursor` 与 pinned-first 游标分页；但 MCP `conversation_list` 只接受 `for_agent` + `limit`，不传 `for_agent` 时甚至不校验成员身份（可列出整个租户的会话），缺陷与文档承诺不符。另外 §32 只在 `conversation_read` 上披露了 `mention=me`，底层已支持的 `room_read` 未声明。
- **实现**：新增 `engine/internal/mcp/conversation_list.go`（原 `handleConversationList` 从 `conversations.go` 移出）。`parseConversationListArgs` 连库前校验/归一化：`for_agent` 去 `@` 小写；`kind` 仅 `dm|group|room` 否则 400 `kind must be dm, group, or room`；`pinned` 接受字符串 `true|false|1|0` 或 JSON 布尔，否则 400 `pinned must be true or false`；`cursor` 非法 400 `invalid cursor`；`limit` 默认 30、上限 100。`encodeConversationListCursor`/`decodeConversationListCursor` 与 REST 完全同格式（base64url `v2|<0/1>|<RFC3339Nano>|<uuid>`，兼容旧 v1），MCP 与 REST 游标可互传翻页。`buildConversationListQuery`：无 `for_agent` 时按人类活跃成员（`member_type='human' AND LOWER(member_id)=LOWER(EffectiveUserID)`）收紧可见性，`unread` 读者键 `user:<uuid>`（与 REST 列表一致）；有 `for_agent` 时按 Agent 活跃成员（`member_type='agent'`），`unread` 读者键 `agent:<handle>` 并追加寻址过滤（`to_agent=handle OR to_agent='' OR handle IN to_agents[]`），与 `handleRoomRead` 的 `for_agent` 口径一致；排序 `mem.pinned DESC, c.updated_at DESC, c.id DESC`，游标条件 `(mem.pinned, c.updated_at, c.id) < (...)`，`LIMIT limit+1` 判断 `has_more`。响应每条含 `conversation_id/kind/room/title/project_id/message_count/updated_at/unread/pinned/my_role/last_message/last_from/last_at`（可选 `model`），整体 `{conversations,total,count,has_more,next_cursor,hint}`；nil DB 返回 503 `db unavailable`。`server.go`：`conversation_list` 描述与 schema 增补 `kind/project_id/q/pinned/cursor`，`room_read` 描述与 schema 增补 `mention`（底层逻辑沿用 §32）。`prompts_resources.go` 产品手册 §4 同步。
- **测试**：新增 `engine/internal/mcp/conversation_list_test.go`：`TestParseConversationListArgs`（归一化、布尔/字符串 `pinned`、limit 夹取、五类 400 错误码）、`TestConversationListCursorRoundTrip`（v2 往返、旧 v1 兼容、五类非法游标）、`TestBuildConversationListQuery`（人类/Agent 读者键与成员过滤、寻址过滤必须位于未读子查询内、游标占位 `$9..$11` 与 `LIMIT $12`、limit+1）、`TestConversationListValidationWithoutDB`（通过 `Dispatch` 校验三类 400 与合法参数 503 `db unavailable`）、`TestConversationListToolAdvertisesFilters`（core `tools/list` schema/描述、手册、`room_read` 的 `mention` 声明）。`gofmt`、`go vet ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）通过。
- **部署与生产冒烟 38/38 PASS**：arm64 无迁移发布（备份 `xingyu-engine.bak-20261223-mcpConvList`、`-mcpConvList2`、`-mcpConvList3`，容器 healthy）。首版冒烟暴露 `fmt.Sprintf` 实参顺序错误（`where` 被填进 SELECT 里的 `%s` 导致语法错误 42601），修正为 `unreadAddressFilter, where, len(args)` 并在单测中加固过滤位置断言后重新发布；首跑残留的两个临时群已按外键顺序清理，基线恢复 `0|0|0|228|456|3|0|0|0|110`。终跑验证：`?toolset=all` 仍 43 工具；`conversation_list` schema/描述含新字段，`room_read` 声明 `mention` 并含 `mention=me` 描述；非法 `kind/pinned/cursor` 均返回预期 400 文案；建两个临时群并置顶 conv2，conv1 发 3 条（纯文本、`@claude`、`to_agent=other-bot`）后：人类视角只返回 conv1（`q` 标题过滤），`unread=3` 且与 REST 列表一致，`last_message/last_from/last_at/message_count/my_role=owner/pinned=false/room/project_id` 正确；`for_agent="  @CLAUDE "` 视角 `unread=2`（纯文本广播 + `@claude`，排除 other-bot）、`my_role` 存在；MCP `conversation_read(for_agent=claude, mark_read=true)` 建游标后再发纯文本 + other-bot，Agent 视角 `unread=1`，`conversation_read(unread=true)` 只返回新纯文本；人类视角 `unread=5` 与 REST 一致；分页：`limit=1` 首页 pinned 的 conv2 在前、`has_more=true`、REST 首页 id 与 `next_cursor` 与 MCP 完全相同，MCP 用 REST 游标翻到 conv1、`has_more=false`、`next_cursor` 为空，REST 用 MCP 游标翻到同一 conv1；`pinned=true`（布尔与字符串）只返回 conv2，`pinned=false&kind=group` 只返回 conv1，不存在的 `project_id` 返回 `total=0` 且 `conversations=[]`；删除临时群并清理依赖行后基线恢复。
- **未覆盖**：生产单账号只有一个人类主体，无第二主体/非成员不可见、非成员会话被隐藏的分支仅由 SQL 语义与单测覆盖（未构造第二个登录主体实测）；`room_read` 的 `mention` 仅声明层补齐，行为沿用 §32 已冒烟；`message_count` 沿用原有口径（包含撤回/压缩消息的会话内总行数）；`q` 与 REST 一样做 `ILIKE` 子串匹配、不做通配符转义；不改页面。
## 34. 2026-12-24 交付记录：`room_rewind` / `supersedes_id` 撤回释放 `client_msg_id` + `conversation_send` 声明 `supersedes_id`/`rewind_ack_id`

- **背景**：§24 让 REST 撤回与 MCP `retract_message` 清空被撤回行的 `client_msg_id`，避免发送者用同一幂等键重试时命中墓碑；但作战室级撤回 `room_rewind(action=rewind_to|retract_one)` 和 `room_post`/`conversation_send` 的 `supersedes_id`（把旧消息标成 `retracted=true, superseded_by=新消息`）仍保留原 key，而幂等查找 `findRoomPostByClientMsgID` 不过滤撤回行，重试会返回已撤回/被覆盖的墓碑。另外 `conversation_send` 的 InputSchema 未声明 `supersedes_id`、`rewind_ack_id`（`handleConversationSend` 早已把原始参数透传 `handleRoomPost`，只是 Agent 看不到）。
- **实现**：`engine/internal/mcp/war_room_rewind.go` 把批量撤回 UPDATE 提为常量 `rewindRetractUpdateSQL`，SET 中追加 `client_msg_id = NULL`；`engine/internal/mcp/war_room.go` 把 `supersedes_id` 撤回 UPDATE 提为常量 `supersedeRetractUpdateSQL`，同样追加 `client_msg_id = NULL`。`server.go`：`conversation_send` schema 增补 `supersedes_id`、`rewind_ack_id`，描述说明撤回/被覆盖消息释放幂等键；`room_rewind` 描述说明撤回释放 `client_msg_id`。`prompts_resources.go` 产品手册 §2 Rewind 句与 §4 `conversation_send` 句同步。
- **测试**：新增 `engine/internal/mcp/war_room_rewind_test.go`：`TestRetractionPathsReleaseClientMsgID`（两条撤回 SQL 均含 `client_msg_id = NULL` 且位于 SET 子句）、`TestConversationSendAdvertisesSupersedesAndRewindAck`（`srv.tools` 中 `conversation_send` schema/描述、`room_rewind` 描述、产品手册）。`gofmt`、`go vet ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）通过。
- **部署与生产冒烟 20/20 PASS**：arm64 无迁移发布（备份 `xingyu-engine.bak-20261224-rewindKey`、`-rewindKey2`，容器 healthy）。冒烟验证：`?toolset=all` 仍 43 工具；`conversation_send` schema 含 `supersedes_id`/`rewind_ack_id`、描述含 key 释放，`room_rewind` 描述含 `client_msg_id`；建临时群，`conversation_send(client_msg_id=keyA)` 发 A 并重放得到 `deduplicated=true` 同 id；`room_rewind(retract_one, retract_id=A, mode=messages)` 后 DB 中 A 为 `retracted=true` 且 `client_msg_id IS NULL`，用 keyA 重发得到新 message_id（非去重）；发 B（keyB）后用 `supersedes_id=B` 发 C，DB 中 B 为 `retracted=true`、`superseded_by=C`、`client_msg_id IS NULL`，用 keyB 重发得到新消息；REST 消息列表含三条新消息；删除临时群并物理清依赖行后基线恢复 `0|0|0|228|456|3|0|0|0|110`。首跑清理 SQL 误把 `aggregate_id` 与 `id::text` 比较导致类型错误中断，修正后已清理残留并复跑全绿。
- **未覆盖**：`room_rewind(action=rewind_to)` 的批量撤回与 `retract_one` 共用同一 UPDATE，生产冒烟只走 `retract_one`；`room_rewind(action=restore)` 恢复后不回填旧 key（设计即如此，未单独构造）；`rewind_ack_id` 仅 schema/透传声明，实际确认路径沿用 `room_post` 既有逻辑；不改页面。
## 35. 2026-12-24 交付记录：MCP `conversation_task` 补齐 `room` 选择器、成员门禁与参数校验

- **背景**：`conversation_task` 的 InputSchema 声明了 `conversation_id` 与 `room`，但 handler 只解析 `conversation_id` 并要求 uuid，`room` 被完全忽略；参数（action/status/message_id）全部在开事务后才校验，`s.appPool == nil` 时直接解引用 panic。更严重的是：REST `GET /api/v1/conversations/{id}/tasks` 与 `POST .../messages/{messageID}/{claim|complete|retry}` 都通过 `requireConversationMember` 限制为会话成员，而 MCP 版本只按 `conversation_id` 查会话与任务，任意认证主体都能列出、认领、完成、重开本租户任意会话里的任务卡片（与 §33 修复的 `conversation_list` 同类隔离缺口）。
- **实现**：把 `handleConversationTask` 从 `engine/internal/mcp/conversations.go` 移到新文件 `engine/internal/mcp/conversation_task.go` 重写。
  - 连库前校验：`action` 仅 `list|claim|complete|retry`（空默认 `list`）；`status` 仅 `open|claimed|done`；`conversation_id` 为合法非零 uuid；未传 `conversation_id` 时 `room` 必填（否则 400 `conversation_id or room is required`）；非 list 动作 `message_id` 必须为非零 uuid；`limit` 默认 50、上限 200 夹取；无连接池返回 503 `db unavailable`。
  - 解析会话：`room` 选择器走 `conversationTaskRoomLookupSQL`（`COALESCE(NULLIF(room,''),id::text)=$2 AND deleted_at IS NULL`，多行取最近更新）；随后统一读取会话并校验未软删，不存在 404 `conversation not found`。
  - 成员门禁：`for_agent` 非空时要求该 handle 在 `agent_conversation_members` 为活跃 `member_type='agent'` 成员（`conversationTaskAgentMemberSQL`），否则要求调用人类（`pc.EffectiveUserID()`）为活跃 `member_type='human'` 成员（`conversationTaskHumanMemberSQL`，`LOWER(member_id)` 匹配）；无活跃成员行一律 404 `conversation not found`，不暴露会话是否存在。
  - 任务 SQL：`claim`/`complete` 的 UPDATE 追加 `AND conversation_id=$5`，`retry` 追加 `AND conversation_id=$3`，三条语句提为常量 `conversationTaskClaimSQL`/`CompleteSQL`/`RetrySQL`；list 的 `for_agent` 寻址条件补全为 `((to_agent='' AND cardinality(to_agents)=0) OR to_agent=$n OR to_agents[]=$n OR mentions[]=$n)`；状态读回同时取 `updated_at`。
  - 事件：非 list 成功后统一调用 `broadcastConversationEvent(..., "conversation.task", payload)`（SSE 仍只发给活跃人类成员；生命周期 webhook 不再受 `s.sse != nil` 限制），payload 对齐 REST：`conversation_id/room/message_id/kind/status/action/at`；返回值补充 `kind` 与 `updated_at`。
  - 对外声明：`server.go` 中 `conversation_task` 描述说明 `conversation_id or room`、成员要求（`for_agent` 优先，否则调用人类）与非成员 404；`prompts_resources.go` 产品手册任务卡片句同步。工具总数仍 43，rooms 仍 6。无迁移、无 REST 改动、不改页面。
- **测试**：新增 `engine/internal/mcp/conversation_task_test.go`：`TestConversationTaskValidationWithoutDB`（8 类 400 校验：缺选择器、非法/零 `conversation_id`、非法 action、非法 status、claim/complete/retry 缺或非法 `message_id`；4 组合法参数含 `room` 选择器落 503 `db unavailable`）、`TestConversationTaskSQLConventions`（claim/complete/retry 均按 tenant + message + conversation 限定，human/agent 门禁含 `left_at IS NULL` 与 `member_type=`，human 门禁 `LOWER(member_id)`，room 查询含 `deleted_at IS NULL`）、`TestConversationTaskToolAdvertisesRoomMembershipGate`（schema 属性、描述含 `conversation_id or room`/`active member`/`conversation not found`、手册同步）。`gofmt`、`go vet ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）通过。
- **部署与生产冒烟 30/30 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpTaskGate`，容器 healthy）。验证：`?toolset=rooms` 6 工具且 `conversation_task` schema 含 `room`、描述含成员约束；`?toolset=all` 仍 43 工具；缺选择器/非法 action/非法 status/claim 缺 `message_id`/全零 `message_id` 均 400 预期文案；REST 建临时群后 `conversation_task(conversation_id)` 空列表成功、`room` 选择器解析到同一会话、`for_agent=claude` 放行而 `for_agent=other-bot` 与不存在的 room 均 404 `conversation not found`；REST 发 `kind=dispatch,to_agent=claude` 任务卡后：未知 message uuid 404 `message not found`，`for_agent=claude&status=open` 可见任务、`for_agent=other-bot` 仍 404；`claim` 得 `status=claimed, kind=dispatch`，DB `claimed|主体` 已写；重复 claim 409 `task is already claimed`；`complete` 得 `done`，DB `completed_by_name` 已写；`retry` 回 `open`，DB `open|1`；对 open 再 retry 409；`status=done` 空、`status=open` 命中。删除临时群并按 FK 顺序清理后基线恢复 `0|0|0|228|456|3|0|0|0|110`。临时脚本已删。
- **未覆盖**：生产单账号只有一个人类主体（唯一 principal 同时是临时群 owner 与 `claude` agent 成员），「真实人类非成员 404」「人类是成员但 `for_agent` 非成员 404」由本次冒烟的 `for_agent=other-bot` 与单测 SQL 语义覆盖，未构造第二个人类登录主体；SSE `conversation.task` 实时帧与生命周期 webhook 投递未连流/建 Webhook 实收（与既有动作共用 `broadcastConversationEvent`，未新增 outbox 行）；REST `/tasks` 路径未改动未重测；不改页面。
## 36. 2026-12-24 交付记录：MCP `conversation_manage` 新增 `action=get`（会话详情对等）

- **背景**：REST 有 `GET /api/v1/conversations/{id}` 返回会话元数据、群设置、置顶消息、调用者偏好与未读数，而 MCP 侧只有 `conversation_list` 摘要与 `conversation_manage` 的写动作，Agent 想查看某个会话的成员、角色、群设置或未读数没有只读入口（成员数组只在变更动作的返回值里出现）。
- **实现**：新增 `engine/internal/mcp/conversation_get.go`，在 `conversation_manage` 加入 `action=get`（枚举由 21 增至 22，工具总数仍 43、rooms 仍 6）。
  - 连库前校验：`validateConversationManageSelector` 对 `get` 先检查选择器（缺选择器 400 `conversation_id or room is required`、非法 uuid 400 `conversation_id must be a uuid`），随后才进入 `s.appPool == nil` 的 503 `db unavailable`。
  - 权限：复用 `loadConversationManageTarget`，调用人类（`pc.EffectiveUserID()`）或 `from_agent` 对应 Agent 任一为活跃成员即可读取，取较高角色为 `my_role`；非成员与不存在会话均 404 `conversation not found`。
  - 读取内容：`conversationManageGetSQL`（kind/room/title/project_id/created_at/updated_at 及 metadata 的 archived、announcement、description、avatar_url、model、auto_digest、muted_all、muted_all_until、slow_mode_seconds、pinned_message_id、pinned_by、pinned_at）；`conversationManageGetMembersSQL` 列出活跃成员（`left_at IS NULL`，含 role、muted/muted_until、notify_muted、pinned/pinned_at、joined_at，人类成员 LEFT JOIN principals 取 display_name）；`conversationManageGetCallerSQL` 取调用人类（`LOWER(member_id)` 匹配）与 acting agent 的成员行，输出 `human_role`/`agent_role` 及人类偏好；`conversationManageUnreadSQL` 按 reader 游标计未读（带 `from_agent` 用 `agent:<handle>` 且只计发给该 Agent 或广播的消息，否则 `user:<uuid>`，排除撤回/压缩消息，与 `conversation_list`/`conversation_read` 同口径）。
  - 声明同步：`conversation_manage` 描述与标题补充 `action=get` 与 GET 对等说明；`prompts_resources.go` 产品手册新增一条 conversation_manage action=get 说明（首字节仍 112 无 BOM）。无迁移、无 REST 改动、不改页面。
- **测试**：新增 `engine/internal/mcp/conversation_get_test.go`：`TestConversationManageGetValidationWithoutDB`（缺选择器/空白 room/非法 uuid 均 400，合法选择器落 503 `db unavailable`）、`TestConversationManageGetSQLConventions`（会话 SQL 含 tenant/id/deleted_at 与 12 个 metadata 键，成员 SQL 仅活跃成员并含 display_name，caller SQL 区分 human/agent 且 `LOWER(member_id)`，未读 SQL 含 reader/room/compacted/retracted/unnest(to_agents)/last_read_at）、`TestConversationManageGetToolAdvertised`（枚举含 get、描述含 `action=get`/`GET /api/v1/conversations/{id}`/`my_role`/`unread`/`conversation not found`、手册同步）；同步更新 `conversation_manage_test.go` 的枚举与 actionList 断言。`gofmt`、`go vet ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）通过。
- **部署与生产冒烟 34/34 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpGet`，容器 healthy；首版 SQL 少读一列导致 Scan 目标数 19 对 18 返回 500，修正后重新发布）。验证：`?toolset=rooms` 6 工具、枚举含 `get`、描述含 GET 对等；缺选择器/非法 uuid 400，未知 uuid 与未知 room 404；REST 建临时群后人类按 `conversation_id` 读取得到 `my_role=owner/human_role=owner/reader=user:<uuid>/member_count=2` 且 agent 成员 claude 角色 member、人类成员带 `display_name`；`room` 选择器 + `from_agent=@Claude` 读取得到 `agent_role=member/reader=agent:claude/from_agent=claude`；`from_agent=other-bot`（人类为成员）放行且 `agent_role` 为空；REST PATCH 群设置与偏好后回显 `announcement/description/slow_mode_seconds/pinned/notify_muted/conversation_pinned_at`；发 1 条广播消息后人类 `unread=1`，标记已读后 `unread=0`；再发 `to_agent=claude` 定向消息后 claude `unread=2`（广播 + 定向）、other-bot `unread=1`（仅广播）、人类 `unread=1`；REST 置顶消息后回显 `pinned_message_id/pinned_by/pinned_at`。删除临时群并按 FK 顺序清理后基线恢复 `0|0|0|228|456|3|0|0|0|110`。临时脚本已删。
- **未覆盖**：生产单账号只有一个人类主体，「人类非成员 404」仅由未知 uuid/room 与单测覆盖，未构造第二个人类登录主体；`from_agent` 非成员但人类是成员的路径已冒烟（放行且 `agent_role` 为空，与其他 manage 动作一致）；`archived=true` 与 `muted_until`/`muted_all_until` 回显由同一 SQL 路径覆盖、未在生产单独置值；不改页面。
## 37. 2026-12-24 交付记录：MCP `conversation_task` 列表游标分页（`before` / `has_more` / `next_cursor`）

- **背景**：`conversation_task` 的 `action=list` 只接受 `limit`（默认 50、上限 200）并静默截断，没有游标与 `has_more`，任务卡片超过一页时无法继续翻看；§35 修复了选择器与成员门禁，本轮补齐分页。
- **实现**：`engine/internal/mcp/conversation_task.go` 新增输入 `before`（当前会话内的 `message_id`），连库前校验为合法非零 uuid（400 `before must be a uuid`）；事务内查该消息的 `created_at`（不存在或不在该会话 400 `before cursor message not found`），列表查询追加 `(created_at, id) < ($n, $n+1)` 条件，排序仍为 `created_at DESC, id DESC`。列表构建提取为 `buildConversationTaskListQuery(tenantID, convID, status, agent, beforeID, beforeAt, limit)`，统一取 `limit+1` 行并在 handler 中截断，响应新增 `limit`、`has_more`、`next_cursor`（有结果时为最后一条 `message_id`，空页为空串）与 `hint`；`status`、`for_agent` 过滤与分页可叠加，`kind IN ('dispatch','handoff','question')` 与撤回过滤不变。`server.go` 中 `conversation_task` 描述与 schema 增加 `before` 与分页说明，`prompts_resources.go` 产品手册任务卡片句同步（首字节仍 112 无 BOM）。工具总数仍 43、rooms 仍 6；无迁移、无 REST 改动、不改页面。
- **测试**：`engine/internal/mcp/conversation_task_test.go` 新增 `TestConversationTaskListQueryKeysetPaging`（基础查询 `LIMIT $3` 且取 `limit+1`、无过滤时不带 status/cursor 条件；带 status + for_agent + before 时占位符 `$3..$7`、`(created_at, id) < ($5, $6)`、`unnest(to_agents)`/`unnest(mentions)` 寻址与 args 顺序逐一断言），`TestConversationTaskValidationWithoutDB` 增加 `before` 非法/全零 uuid 两条 400 与两条合法 `before` 落 503 `db unavailable`，工具声明测试增加 `before` schema 属性与 `before=`/`has_more`/`next_cursor` 描述及手册断言。`gofmt`、`go vet ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）通过。
- **部署与生产冒烟 32/32 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-taskPage`，容器 healthy）。验证：`?toolset=rooms` 仍 6 工具、`conversation_task` schema 含 `before`、描述含 `before=`/`has_more`/`next_cursor`；`before` 非法与全零 uuid 400、合法 `before` 配未知 room 404；REST 建临时群并发 5 张 dispatch 任务卡 + 1 条 chat 后：未知 before 400 `before cursor message not found`；`limit=2` 第 1 页为 task5/task4 且 `has_more=true`、`next_cursor=task4 id`，第 2 页 task3/task2，第 3 页 task1 且 `has_more=false`，第 4 页为空且 `next_cursor=""`；`limit=50` 返回 5 张（chat 不计入）；`limit=500` 夹到 200、不传 `limit` 得默认 50；REST claim task5 后 `status=claimed` 只返回 task5、`status=open&limit=2` 第 1 页 task4/task3 `has_more=true`、第 2 页 task2/task1 `has_more=false`；`room` 选择器 + `for_agent=claude&limit=2` 命中且 `has_more=true`，`for_agent=other-bot` 非成员 404 `conversation not found`。删除临时群并按 FK 顺序清理后基线恢复 `0|0|0|228|456|3|0|0|0|110`。临时脚本已删。
- **未覆盖**：生产单账号只有一个人类主体，非成员 404 由 `for_agent=other-bot` 与单测覆盖；同一毫秒多条任务卡的 `(created_at, id)` 相等边界由 SQL 行值比较保证，未在生产人为构造；`before` 指向非任务卡消息（如 chat）时的行为由同一 `created_at` 查询覆盖（仅作为时间游标，不要求是任务卡），未单独冒烟；不改页面。
## 38. 2026-12-24 交付记录：MCP `conversation_list` 列表字段与 REST `GET /api/v1/conversations` 对等

- **背景**：`conversation_list` 此前只返回基础摘要（conversation_id/kind/room/title/project_id/message_count/updated_at/unread/pinned/my_role/last_message/last_from/last_at/model），而 REST 列表用 `conversationSelectCols` 已包含归档、公告、描述、头像、自动摘要、全员禁言、慢速模式、置顶消息（含正文与来源）、成员级免打扰/置顶时间与成员数，Agent 在 MCP 侧只能逐个再调 `conversation_manage(action=get)` 才能看到会话当前设置。
- **实现**：`engine/internal/mcp/conversation_list.go` 的 `buildConversationListQuery` SELECT 列在原有 14 列之后追加 REST 对等列：`c.created_at`、`archived`、`auto_digest`、`announcement`、`description`、`avatar_url`、`muted_all`、`muted_all_until`、`slow_mode_seconds`、`pinned_message_id`/`pinned_by`/`pinned_at`、`pm.body`/`pm.from_agent`（新增 `LEFT JOIN LATERAL` 按 `c.metadata->>'pinned_message_id'` 取置顶消息，与 REST `loadConversations` 同写法）、`mem.member_id`、`mem.notify_muted`、`mem.pinned_at`、`member_count`（活跃成员子查询）。`conversationListRow` 与 `Scan` 同步；响应每项新增始终输出的 `created_at`、`archived`、`auto_digest`、`muted_all`、`notify_muted`、`my_member_id`、`member_count`，并按 REST `omitempty` 口径条件输出 `announcement`/`description`/`avatar_url`/`muted_all_until`/`slow_mode_seconds`/`pinned_message_id`/`pinned_by`/`pinned_at`/`pinned_body`/`pinned_from`/`conversation_pinned_at`。WHERE 条件、排序、游标解码与绑定参数（`$1..$8` + cursor + limit）位置完全不变，游标跨 REST/MCP 仍互通；`hint` 改为提示这些字段并指向 `conversation_manage(action=get)` 取完整成员列表。`server.go` 描述与 `prompts_resources.go` 产品手册同步（首字节仍 112 无 BOM）；工具总数仍 43、无迁移、REST 未改、不改页面。
- **测试**：`engine/internal/mcp/conversation_list_test.go` 新增 `TestBuildConversationListQueryParityFields`（逐项断言 SELECT 列顺序/存在、置顶消息 lateral join 位于外层 WHERE 之前、补列后绑定参数位置与数量不变），工具声明测试补 `archived`/`announcement`/`notify_muted`/`member_count`/`conversation_manage(action=get)` 描述与手册断言。`gofmt`、`go vet ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）通过。
- **部署与生产冒烟**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-listParity`，容器 healthy）。主脚本 35/37：工具描述断言通过；建临时群、发广播消息、PATCH 公告/描述/头像/auto_digest/slow_mode_seconds、PATCH 偏好 pinned+notify_muted、置顶消息后，人类调用 `conversation_list(q=title)` 得 owner/pinned=true/notify_muted=true/`conversation_pinned_at`/auto_digest=true/archived=false/muted_all=false/slow_mode_seconds=30/announcement/description/avatar_url/`pinned_message_id`/`pinned_by`/`pinned_at`/`pinned_body` 等于原消息正文/`member_count=2`/`my_member_id`/`created_at`/message_count=1；`for_agent=claude` 得 my_role=member、自身偏好 pinned=false/notify_muted=false、其余设置与置顶字段齐全；归档后回显 archived=true、取消归档回显 false；删除并清理后基线恢复。未过的两条是脚本自身断言错误（当时库里只有 1 个活跃会话，`limit=1` 不可能 `has_more=true`），随后用独立分页脚本复验 8/8 PASS：建 2 个临时群，`limit=1` 首页 `has_more=true`、`next_cursor` 非空且含对等字段（空公告省略、archived=false、member_count=2、created_at 存在），第二页会话与首页不同且对等字段齐全；清理后基线恢复 `0|0|0|228|456|3|0|0|0|110`。临时脚本均已删除。
- **未覆盖**：`avatar_url`/`pinned_from` 在有非空值时的输出由主脚本 `avatar_url` 与单测列顺序覆盖，`pinned_from`（人类发消息时为空串）未单独构造 agent 置顶消息冒烟；`muted_all_until` 非空回显与 `conversation_pinned_at` 在 `for_agent` 下的语义由 SQL 列直出覆盖但未逐字段冒烟；不改页面。
## 39. 2026-12-24 交付记录：会话消息搜索按 `kind` / `from_agent` 过滤（REST + MCP 对齐）

- **背景**：`conversation_search` 与 REST `GET /conversations/{id}/messages/search`、`GET /conversations/messages/search` 此前只支持关键词 `q`、会话范围与 `before` 游标，无法只看任务卡（dispatch/result/handoff 等消息类型）或只看某个 Agent 发出的消息，Agent 只能取回整页再自行筛。
- **实现**：两端同步新增两个可选过滤。`kind`：消息类型，大小写不敏感，仅接受 `chat|handoff|decision|question|status|review|dispatch|result|checkpoint`（与发消息允许的 `conversationMessageKinds` 对齐），非法值连库前 400 `kind must be chat, handoff, decision, question, status, review, dispatch, result, or checkpoint`；`from_agent`：消息发送者 handle，trim、小写、去掉前导 `@`（与 `for_agent` 同规范化），SQL 用 `LOWER(m.from_agent) = LOWER($n)`，这是发送者过滤、与成员范围 `for_agent` 互不冲突，人类消息 `from_agent` 为空串不会被匹配。REST：`httpapi/conversations.go` 抽出 `parseConversationSearchKind` / `parseConversationSearchSender` / `conversationSearchKindError`，两个搜索 handler 在开启事务前校验并追加 `m.kind = $n` / `LOWER(m.from_agent) = LOWER($n)`（scoped 与 all 分支均支持，可与 `conversation_ids`、`before`、`limit` 叠加），响应回显 `kind`/`from_agent`（`openapi.go` 摘要同步）。MCP：`conversation_search` 输入加 `kind`/`from_agent`，schema 加 `kind` 枚举（9 值）与 `from_agent`，scoped（`conversation_id`/`room`）与 unscoped 两分支均加过滤条件，`scope` 回显两项过滤，`hint` 与描述更新，`prompts_resources.go` 产品手册同步（首字节仍 112 无 BOM）。工具总数仍 43、rooms 仍 6、无迁移、不改页面。
- **踩坑（生产冒烟抓到的变量遮蔽）**：MCP scoped 分支原有局部变量 `var room, title, kind string` 读取会话 `c.kind`（group/dm/room），新加的外层过滤变量 `kind` 被同名局部变量遮蔽，导致 scoped 搜索实际拼出 `m.kind = 'group'`，所有 scoped + 过滤组合都返回 0（首次冒烟 39/41，两条 scoped 失败）。把局部变量改名为 `convKind`（并加注释防止回归）后重新发布，该问题单测无法覆盖（无库），由生产冒烟捕获。
- **测试**：新增 `engine/internal/httpapi/conversations_search_kind_test.go`（9 种合法 kind 大小写/空白规范化、5 种非法值 400 与错误文案、`from_agent` 的 `@`/大小写/双 `@` 规范化），MCP `conversation_search_test.go` 扩展：非法 kind 三条 400 校验、5 组合法 kind/from_agent 参数（含大小写、`@`、与 `conversation_ids`/`for_agent` 叠加）落到 503 `db unavailable`、与非法 `before` 叠加仍报 cursor 错、schema `kind` 枚举与校验集合一致、`from_agent` 属性、描述与手册断言。`gofmt`、`go vet ./internal/mcp ./internal/httpapi`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）通过。
- **部署与生产冒烟 41/41 PASS**：arm64 无迁移发布两轮（首轮备份 `-searchFilter`，修正后备份 `-searchFilter1` 并确认健康；最终代码仅比部署二进制多一行注释）。rooms 仍 6 工具、`conversation_search` schema `kind` 枚举 9 项含 dispatch/checkpoint、含 `from_agent`、描述含过滤说明。建两个临时群并发 6 条不同 kind/发送者消息（人类 chat、人类 dispatch→claude、MCP claude result、MCP claude chat、第二群人类 chat、MCP codex decision）后：REST scoped 全量 4、`kind=dispatch` 仅任务卡、`kind=RESULT` 规范化后命中 result、`from_agent=@Claude` 2 条、`kind=chat&from_agent=claude` 仅 claude 那条、`kind=bogus` 400、`kind=dispatch&limit=1` 正常；REST all 全量 6、`kind=dispatch` 1、`kind=chat` 3、`from_agent=claude` 2、`kind=decision&from_agent=@CODEX` 1、`conversation_ids+kind=chat` 2、`kind=nope` 400；MCP 全量 6、`kind=dispatch` 1、`kind=chat` 3、`from_agent=@Claude` 2、`kind=chat&from_agent=claude` 1、scoped `conversation_id+kind=result` 1、scoped `room+from_agent=claude` 2、`for_agent=claude&kind=result` 1、`for_agent+from_agent+kind` 叠加 1、非法 kind 报错、空结果仍回显 `kind`/`from_agent`、过滤 + `limit=1` 两页翻页正确。删除两个临时群并按 FK 顺序清理后基线恢复 `0|0|0|228|456|3|0|0|0|110`，临时脚本已删。
- **未覆盖**：`from_agent` 传人类主体（无 `from_agent` 的消息）在 MCP/REST 上均不会命中，由 SQL 语义保证、未单独冒烟；`checkpoint`/`status`/`review`/`question`/`handoff` 等其余 kind 仅单测枚举覆盖，生产只构造了 chat/dispatch/result/decision；不改页面。
## 40. 2026-12-24 交付记录：MCP `conversation_manage` 新增 `action=digest`（会话沉淀对等，REST 与 MCP 共用构建器）

- **背景**：REST 已有 `POST /api/v1/conversations/{id}/digest`（把 DM/群聊/房间沉淀为可检索的知识文档，另有 `auto_digest` 自动钩子），但 Agent 通过 MCP 无法触发会话沉淀，`conversation_manage` 缺少对等动作；同时沉淀渲染逻辑写在 `httpapi/digest.go`，若在 MCP 复制一份容易漂移。
- **实现**：把沉淀核心逻辑从 `engine/internal/httpapi/digest.go` 抽到 `engine/internal/mcp/conversation_digest.go`，导出 `ConversationDigestTarget` 与 `BuildConversationDigest(ctx, pool, docSvc, spaceSvc, pc, target, spaceID, title)`，REST `createConversationDigest` 只保留成员校验（`requireConversationMemberByID`）后调用共享构建器，auto_digest 路径行为不变；内部拆出可单测的 `normalizeConversationDigestTitle`、`renderConversationDigestMarkdown`、`digestRecipientLabel`、`digestShortID`，消息 SQL 与既有文档查询提为常量 `conversationDigestMessagesSQL`/`conversationDigestExistingSQL`。MCP 侧新增 `conversationManageDigest`：`handleConversationManage` 的 action 枚举/校验/分发加入 `digest`（枚举 22 增至 23，仍 43 工具、rooms 仍 6），连库前校验选择器与 `space_id`（`space_id must be a uuid`）；在 `resolveManageTargetID` + `loadConversationManageTarget` 成员校验（人类或 `from_agent` 任一活跃成员，非成员 404 `conversation not found`）后调用共享构建器；`server.go` 中 `conversation_manage` 标题/描述/schema 增加 `action=digest` 与 `space_id`，`prompts_resources.go` 产品手册 Digests 句补充 MCP 对等说明（首字节仍 112 无 BOM）。无迁移、REST 路径/响应兼容不变、不改页面。
- **测试**：新增 `engine/internal/mcp/conversation_digest_test.go`：`TestNormalizeConversationDigestTitle`（回退会话标题/默认值、首尾空白、已有沉淀或纪要不再追加）、`TestRenderConversationDigestMarkdown`（高亮区先于时间线且含 3 行、广播/单收件人/多收件人/单 Agent 标签、正文换行缩进、引用与来源后缀、时间线 700 字不截断而高亮截断 600 加省略号、短 id）、`TestDigestRecipientLabel`、`TestConversationDigestSQLConventions`（消息 SQL 含 tenant/conversation/倒序/LIMIT 500/引用来源；既有文档查询含 legacy_source_system=xingyu-conversation）、`TestConversationManageDigestValidationWithoutDB`（缺选择器/空白 room/非法 conversation_id/非法 space_id 四类 400，三组合法参数落 503 `db unavailable`）、`TestConversationDigestToolAdvertised`（rooms 工具中枚举含 digest、schema 含 space_id、描述与手册同步）；同步更新 `conversation_manage_test.go` 枚举、actionList 与 schema 属性断言。`gofmt`、`go vet ./internal/mcp ./internal/httpapi`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）通过。
- **部署与生产冒烟 33/33 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpDigest`，容器 healthy）。验证：`?toolset=all` 仍 43 工具、`conversation_manage` 枚举含 `digest`、schema 含 `space_id`、描述含三种对等说明；缺选择器/非法 conversation_id/非法 space_id 均 400，未知会话 404 `conversation not found`；`space_list` 取可读空间；建临时群并发 3 条消息（chat、带假密钥 `sk-` 与内网 IP `192.168.1.42` 且带 references/sources 的 result、decision）后，MCP `digest` 首次调用返回 `document_id`、`message_count=3`、`highlights=2`、`redacted=true`、`redaction_findings>=2`、`source_conversation_id`/`source_room`、默认标题带“ · 会话沉淀”、`head_version=1` 且无 `updated`；DB 核对 `documents` 行 `legacy_source_system=xingyu-conversation`、`legacy_source_id=<conv>`、`space_id` 正确，正文含 `[REDACTED_API_KEY]`/`[REDACTED_INTERNAL_IP]`、不含原始假密钥、含引用/来源与“决策与结果”，`document_versions` 为 1；MCP 带 `title=Release review` 再次沉淀返回同一 `document_id`、`updated=true`、`head_version=2`、标题“Release review · 会话沉淀”；发第 4 条消息后 REST `POST /conversations/{id}/digest` 返回 201、同一 `document_id`、`updated=true`、`head_version=3`、`message_count=4`（验证共享构建器与唯一文档）；MCP 用 `room` 选择器 + `from_agent=claude` 再沉淀得同一文档 `head_version=4`；第二临时群空会话 `digest` 返回 400 `conversation has no messages to digest`。删除两个临时群并按 FK 顺序清理会话、文档（outbox 事件/投递、audit_events、document_chunks/blob_refs/document_versions/documents）后基线恢复 `0|0|0|228|456|3|0|0|0|110`，临时脚本已删。
- **未覆盖**：生产单账号只有一个人类主体，非成员 404 由未知会话 uuid 与单测覆盖，未构造第二个人类登录主体；`auto_digest` 自动钩子沿用原路径未在生产单独触发（其内部分支与 REST 共享同一构建器）；`space_id` 越权（无 editor 权限的空间）由 `doc.Service.Create` 的 `AuthorizeSpace` 现有逻辑保证、未单独冒烟；沉淀文档的异步检索索引消费者未等待验证；不改页面。
## 41. 2026-12-24 交付记录：会话消息列表 `kind`/`only_open` 过滤（REST 与 MCP 对齐并校验 `kind`）

- **背景**：REST `GET /api/v1/conversations/{id}/messages` 只有 `before`/`after`/`mention=me`/`limit`，缺少 MCP `room_read`/`conversation_read` 已支持的 `kind`（单消息类型过滤）与 `only_open`（仅 `status='open'`），Agent 与人类客户端能看到的过滤能力不一致；同时 MCP `room_read` 的 `kind` 此前不校验、任意拼写静默返回空。
- **实现**：`httpapi/conversations.go` 的 `listConversationMessages` 复用 `parseConversationSearchKind`（9 值枚举与统一 400 文案）并新增 `parseConversationOnlyOpen`（空/false/0→false，true/1 大小写与空白容错→true，其余 400 `only_open must be true or false`），WHERE 追加 `AND kind = $n` 与 `AND status = 'open'`，响应回显 `kind`/`only_open`；`openapi.go` 摘要同步。MCP `war_room.go` 的 `handleRoomRead` 把 kind 归一化和校验移到 mention 校验之后、连库之前，`conversation_read` 复用同一路径；`server.go` 把两工具 schema 的 `kind` 改为 9 值枚举并在描述中说明 `only_open=true` 与 REST `?kind=&only_open=` 对等；`prompts_resources.go` 产品手册同步（首字节仍 112 无 BOM）。无迁移、不改页面。
- **测试**：新增 `httpapi/conversations_messages_filter_test.go`（`parseConversationOnlyOpen` 真值/假值/7 种非法值 400 文案）；新增 `mcp/conversation_read_kind_test.go`（`room_read` 四种非法 kind 400、大小写/`only_open`/仅 only_open 通过校验、mention 校验优先、两工具 schema 枚举 9 值与 `conversationSearchMessageKinds` 一致、含 `only_open`、描述与手册断言）。`gofmt`、`go vet ./internal/mcp ./internal/httpapi`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）通过。
- **部署与生产冒烟 31/31 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-readFilters`，容器 healthy）。验证：`?toolset=all` 仍 43 工具，`room_read`/`conversation_read` schema `kind` 枚举 9 项含 dispatch/checkpoint/chat、含 `only_open`、描述含 `only_open=true` 与 `?kind=&only_open=`；建临时群（agent claude）并发 6 条消息（chat、dispatch 两条、handoff、decision、question），REST claim 第二条 dispatch、complete handoff 后：REST 全量 6 且回显 `kind=""`/`only_open=false`；`kind=dispatch` 2 条、`kind=HANDOFF` 规范化命中 1 条、`kind=chat` 1 条；`only_open=true` 排除 claimed/done 返回 4 条；`only_open=1&kind=dispatch` 仅剩 open 的 dispatch；`kind=bogus` 与 `only_open=yes` 均 400 且文案正确；`kind=dispatch&limit=1` 两页翻页游标正确；`mention=me&kind=dispatch` 0 条且回显 kind；MCP `conversation_read` 全量 6、`kind=DISPATCH` 与 `kind=handoff`、`only_open=true` 4 条、`kind=chat&only_open=true` 1 条、非法 kind 400；`room_read` 非法 kind 400、`kind=dispatch` 与 REST 结果集合一致。删除临时群并按 FK 顺序清理后基线恢复 `0|0|0|228|456|3|0|0|0|110`，临时脚本已删。
- **未覆盖**：MCP `room_read` 的 `only_open=true` 仅在生产用 `conversation_read` 侧覆盖（两者共享同一 SQL/参数路径），`room_read` 侧只冒烟了 `kind` 过滤与非法校验；`after` 游标与 `kind`/`only_open` 组合仅由 SQL 拼接语义保证、未单独冒烟；不改页面。
## 42. 2026-12-24 交付记录：会话未读重置（REST `DELETE /read` + MCP `conversation_manage action=mark_unread`）

- **背景**：会话只有推进已读（REST `POST /api/v1/conversations/{id}/read`、MCP `room_read`/`conversation_read` 的 `mark_read`），没有把会话重置回未读的能力；`agent_room_read_state` 也无清理入口。
- **实现**：REST 新增 `DELETE /api/v1/conversations/{id}/read`（`httpapi/conversations.go` 的 `conversationMarkUnread` + 可单测的 `parseConversationMarkUnreadFrom`，`router.go` 注册，`openapi.go` 摘要）：无 `from` 删除调用者 `user:<uid>` 的游标行；`?from=<message_id>` 查该消息并把游标写成会话内紧邻其前的消息 `(created_at,id)`（无前驱则删除游标）；事务内重算未读（口径与消息列表一致：排除 compacted/retracted，按游标 `(created_at,id)` 比较），响应 `{ok, room, reader, reset:true, unread, last_read_id?, last_read_at?}`，并向调用者自己的 SSE 连接广播 `conversation.read`（`reset:true`、`last_read_id` 为空串或前驱消息、`unread`），不动 Webhook/审计。MCP 新增 `mcp/conversation_unread.go` 的 `conversationManageMarkUnread`（前置校验 `validateConversationMarkUnreadMessageID`），`conversation_manage` 枚举/分发/描述/schema 加入 `mark_unread`（枚举 24，仍 43 工具、rooms 6）：复用 `resolveManageTargetID` + `loadConversationManageTarget` 成员门禁与 `conversationManageUnreadSQL` 未读口径；无 `from_agent` 用 `user:<uuid>`，带 `from_agent` 用 `agent:<handle>`（未读只计定向给该 Agent 或广播）；事务内完成游标删除/回写与未读重算，提交后对人类读者广播 `conversation.read`（`source:"mcp"`、`reset:true`），返回 `ok/conversation_id/room/reader/reset/unread/via/last_read_id?/last_read_at?/hint`。`prompts_resources.go` 产品手册补 Mark unread 段并把 Realtime 句改为「advances or is reset with reset=true」（首字节仍 112 无 BOM）。无迁移、不改页面。
- **测试**：新增 `httpapi/conversations_unread_test.go`（`parseConversationMarkUnreadFrom` 空/空白/大小写 uuid/3 种非法值 400 文案）；新增 `mcp/conversation_unread_test.go`（`validateConversationMarkUnreadMessageID`、`action=mark_unread` 缺选择器/非法 conversation_id/非法与全零 message_id 四类 400、三组合法形状落 503 `db unavailable`、枚举 24 值含 mark_unread、描述与手册断言）；同步更新 `conversation_manage_test.go` 枚举与 actionList 断言。`gofmt`、`go vet ./internal/mcp ./internal/httpapi`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）通过。
- **部署与生产冒烟 42/42 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-markUnread`，容器 healthy）。验证：`?toolset=all` 仍 43 工具、`conversation_manage` 枚举 24 项含 mark_unread、描述含 `action=mark_unread` 与 `DELETE /api/v1/conversations/{id}/read`；建临时群（agent claude）发 5 条消息（4 chat + 1 dispatch 给 claude）：初始未读 5，REST `POST /read` 后消息列表与会话列表未读均为 0；`DELETE /read` 后返回 `reset:true`/`unread:5`/无 `last_read_id`，列表未读回到 5 且 DB 游标行已删除；再次已读后 `DELETE /read?from=<m3>` 返回 `unread:3`、`last_read_id=<m2>`，DB 游标等于 m2，列表未读 3；`?from=<m1>` 清空游标未读 5；非法 `from` 400、未知消息 404、未知会话 404；MCP `mark_unread` 无 message_id 清空人类游标（reader `user:<principal>`、unread 5、`conversation_manage action=get` 未读 5），`message_id=<m4>` 返回 unread 2 且游标 m3，`room` 选择器 + 首条消息清空游标，缺选择器/非法 message_id 均 400，未知会话 404；Agent 隔离验证：MCP `conversation_read(for_agent=claude, mark_read=true)` 后 Agent 未读 0，新广播后 1，`mark_unread(from_agent=claude, message_id=<m6>)` 返回 reader `agent:claude`/unread 1/游标 m5，清空游标后 Agent 未读 6、人类未读保持 1 不受影响，`conversation_read(unread=true)` 返回全部 6 条且 `cursor_initialized=false`；REST `POST /read` 仅清零人类未读、Agent 未读仍 6。删除临时群并按 FK 顺序清理后基线恢复 `0|0|0|228|456|3|0|0|0|110`，临时脚本已删。
- **未覆盖**：SSE `conversation.read(reset=true)` 广播未在生产用长连接断言（payload 仅由单测/SQL 语义保证）；REST `?from` 指向 compacted/retracted/中段消息的边界只用普通消息冒烟；不改页面。
## 43. 2026-12-24 交付记录：MCP 阅读游标统一为规范人类键 `user:<uuid>`

- **背景**：MCP 与会话收件箱的未读游标键长期不一致：`room_read` 默认人类 reader 为 `principal:<uid>`，`conversation_read` 在无 `for_agent` 时甚至转发 `reader="agent:"`；而 REST `POST /api/v1/conversations/{id}/read`、`conversation_list`/`conversation_get`/`conversation_manage` 的未读统计都使用 `user:<uid>`。结果是人类经 MCP `mark_read=true` 推进已读后，REST/会话列表的未读徽标不会清零（或写到 `agent:` 空键），两端数据口径分叉。
- **实现**：`engine/internal/mcp/war_room.go` 新增 `resolveRoomReaderKey(pc, forAgent, explicit)`（显式 `reader` 优先，无冒号补 `reader:`；`for_agent` → `agent:<lower>`；人类默认 `user:<uuid>`；零 uuid 保留 `principal:<nil>`）与 `legacyRoomReaderKey(readerKey, pc)`（仅当键为调用者自己的 `user:<uid>` 时返回旧键 `principal:<uid>`）；`handleRoomRead` 在无数据库早退响应中也返回 `reader`，读游标先查规范键，缺失时回退旧 `principal:<uid>` 行，`mark_read` 写入规范键后同事务删除旧键行；`announceHumanConversationRead` 仍兼容两种人类键。`conversation_read`（`engine/internal/mcp/conversations.go`）改为仅 `for_agent` 非空时转发 `reader:"agent:<handle>"`，无 `for_agent` 时交由 `handleRoomRead` 取规范人类键。`server.go` 的 `room_read`/`conversation_read` 描述与 `prompts_resources.go` 产品手册补充规范键/旧键迁移说明（首字节仍 112 无 BOM）。无迁移、不改页面。
- **测试**：新增 `engine/internal/mcp/reader_key_test.go`：`TestResolveRoomReaderKey`（人类默认/带空白/agent 小写/显式命名/显式带前缀/显式旧键/on-behalf-of/零 uuid/nil pc/超长截断）、`TestLegacyRoomReaderKey`（仅自身规范键回退、其他键不回退）、`TestHandleRoomReadDefaultHumanReaderKey`、`TestHandleConversationReadDefaultHumanReaderKey`（无 DB 下验证 `conversation_read` 不再转发空 `agent:` 且人类默认 reader 为 `user:<uuid>`）、`TestReadCursorDocsMentionCanonicalHumanKey`（工具描述与手册断言）。`gofmt`、`go vet ./internal/mcp ./internal/httpapi`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）通过。
- **部署与生产冒烟 31/31 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-readCursorKey`，容器 healthy）。验证：`?toolset=all` 仍 43 工具且两工具描述含规范键说明；建临时群并发 3 条 chat + 1 条 dispatch（共 4 条），列表与会话详情未读均 4；MCP `conversation_read(mark_read=true)` 返回 `reader=user:<principal>`、`read_cursor=<最新消息>`，列表/详情未读立即为 0，DB 仅剩规范 `user:` 游标行；`room_read(unread=true)` 从规范游标续读返回 0 条且 `cursor_initialized=true`；手工在 DB 写入旧 `principal:<uid>` 游标（指向第 3 条）后 `room_read(unread=true)` 回退命中返回仅第 4 条且 `read_cursor=<第3条>`，`mark_read=true` 后规范行推进到第 4 条且旧 `principal:` 行被删除，列表未读 0；REST `DELETE /read` 重置未读 4 后再经 `conversation_read(mark_read=true)` 仍清零；Agent 隔离：重置人类未读为 4 后 `conversation_read(for_agent=claude, mark_read=true)` 写 `agent:claude` 游标、Agent 未读 0、人类未读保持 4；临时会话/消息/成员/事件/游标按 FK 顺序清理后基线恢复 `0|0|0|228|456|3|0|0|0|110`，临时脚本与二进制已删。
- **未覆盖**：`conversation_read` 的 `for_agent` 与人类双端同时在线 SSE 长连接未断言（`humanReaderPrincipal` 单测与既有广播路径覆盖）；旧 `principal:` 游标回退仅在 `room_read` 侧冒烟（`conversation_read` 共用同一 `handleRoomRead` 路径）；显式传 `reader=principal:<旧键>` 的原样保留语义由单测覆盖；不改页面。
## 44. 2026-12-24 交付记录：REST 任务卡列表 `GET /api/v1/conversations/{id}/tasks` 游标分页与 `for_agent` 过滤（对齐 MCP）

- **背景**：MCP `conversation_task` 在 §37 已有 `before` 游标、`limit`（默认 50、上限 200）、`has_more`/`next_cursor` 与 `for_agent`（发给该 Agent、提及该 Agent 或广播）过滤；REST `GET /api/v1/conversations/{id}/tasks` 只有 `?status=`，SQL 固定 `LIMIT 200` 静默截断，也无按 Agent 过滤入口，人类客户端与 Agent 侧能力不对等。
- **实现**：`engine/internal/httpapi/conversations.go` 重写 `listConversationTasks`，新增两个可单测解析函数 `parseConversationTaskLimit`（默认 50，>200 夹到 200，<=0 或非数字回落默认）与 `parseConversationTaskBefore`（空为无游标，非法或全零 uuid 返回 400 `before must be a uuid`）。handler：`status` 校验不变；`for_agent` 复用 `parseConversationSearchSender` 规范化（trim、小写、去前导 `@`）；事务内先 `requireConversationMember` 成员门禁，再查 `before` 指向消息的 `created_at`（不存在或不在本会话 400 `before cursor message not found`）；WHERE 追加：`for_agent` 条件与 MCP 相同（`(to_agent='' AND cardinality(to_agents)=0) OR LOWER(to_agent)=agent OR EXISTS(unnest(to_agents)) OR EXISTS(unnest(mentions))`），`before` 用行值比较 `(created_at, id) < (beforeAt, beforeID)`；取 `limit+1` 行、截断后计算 `has_more` 与 `next_cursor`（本页最后一张任务卡的 `id`，空页为空串）。响应保持原有 `data`/`tasks` 数组向后兼容，增量返回 `limit`/`has_more`/`next_cursor`/`status`/`for_agent`。`openapi.go` 该路径摘要同步说明参数与返回字段。无迁移、MCP 未改、不改页面。
- **测试**：新增 `engine/internal/httpapi/conversations_tasks_filter_test.go`：`TestParseConversationTaskLimit`（空/空白/1/25/200/201/500/0/负数/非数字/前导数字 12 组）、`TestParseConversationTaskBefore`（合法大小写与空白、空串与空白为无游标、非法/全零 uuid 400 `before must be a uuid`）、`TestConversationTasksOpenAPIPagination`（OpenAPI 摘要包含 newest first、for_agent 过滤与 `limit/has_more/next_cursor`）。`gofmt`、`go vet ./internal/httpapi`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）通过。
- **部署与生产冒烟 28/28 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-taskListPage`，容器 healthy）。建临时群（成员 claude、codex）发 1 条 chat + 5 张任务卡（T1 dispatch 广播、T2 dispatch→claude、T3 handoff→codex、T4 question 广播、T5 dispatch→claude）：默认列表 5 张且最新在前、chat 不计入、`limit=50`/`has_more=false`/`next_cursor=T1`/回显空 `status`/`for_agent`；`limit=2` 三页翻页分别为 T5/T4、T3/T2、T1（`has_more` 与 `next_cursor` 逐页正确）且第 4 页为空、`next_cursor=""`；`before` 非法与全零 400 `before must be a uuid`、未知 uuid 400 `before cursor message not found`、`status=bogus` 400；REST claim T5 后 `status=claimed` 仅 T5、`status=open` 为 4 张、`status=open&limit=2` 两页正确；`for_agent=claude` 返回 T5/T4/T2/T1（排除 T3）、`for_agent=@Codex` 规范化为 `codex` 返回 T4/T3/T1、`for_agent=claude&status=open` 返回 T4/T2/T1、`for_agent=claude&limit=2` 两页翻页正确、`for_agent=nobody` 仅广播 T4/T1；`limit=500` 夹到 200 且回显 200、`limit=1` 返回 T5 且 `has_more=true`。删除临时群并按 FK 顺序清理后基线恢复 `0|0|0|228|456|3|0|0|0|110`，临时脚本已删。
- **未覆盖**：REST `for_agent` 对 `mentions` 命中的任务卡仅由与 MCP 相同的 SQL 子句保证、未在生产单独构造 `@agent` 提及任务卡；同一毫秒多条任务卡的 `(created_at, id)` 行值边界未人为构造；REST 侧 `for_agent` 不做成员校验（仅展示过滤，成员门禁仍按调用人类），与搜索 `from_agent` 一致；不改页面。
## 45. 2026-12-24 交付记录：REST 会话审计事件 `GET /api/v1/conversations/{id}/events` 游标与校验对齐 MCP `list_events`

- **背景**：MCP `conversation_manage action=list_events` 返回 `events/count/has_more/next_before` 并严格校验 `limit` 1..200；REST `GET /api/v1/conversations/{id}/events` 的 `parseConversationEventLimit` 对非法值静默夹取/回落，响应只有 `data` 与 `has_more`，没有下一页游标，人类客户端无法按页遍历审计日志，两端契约不对等。
- **实现**：`engine/internal/httpapi/conversation_events.go` 将 `parseConversationEventLimit` 改为返回 `(int, error)`（缺省 50；显式值必须为 1..200 整数，否则 400 `limit must be between 1 and 200`），新增可单测的 `parseConversationEventBefore`（空为无游标，非 RFC3339 400 `before must be RFC3339`）；`listConversationEvents` 在事务内记录 `conversation_id`/`room`，响应保留 `data`/`has_more` 并新增 `conversation_id`、`room`、`count`、`limit`、`next_before`（`has_more=true` 时取当前页最旧一行 `created_at` 的 RFC3339Nano，否则空串）。排序、`before` 过滤、成员门禁与 group owner/admin 403 逻辑不变。`openapi.go` 该路径摘要同步。无迁移、MCP 未改、不改页面。
- **测试**：新增 `engine/internal/httpapi/conversation_events_test.go`：`TestParseConversationEventLimit`（空/空白/1/25/100/200 合法，0/-1/201/500/abc/12abc/1.5 返回 400 `limit must be between 1 and 200`）、`TestParseConversationEventBefore`（空/空白为 nil，RFC3339、带纳秒、带时区偏移合法且 `next_before` 的 RFC3339Nano 可回环解析，非时间/仅日期/空格分隔返回 400 `before must be RFC3339`）、`TestConversationEventsOpenAPICursorParity`、`TestConversationEventsResponseShape`（载荷含 7 个字段且 `next_before` 为 RFC3339Nano）。`gofmt`、`go vet`、`go build`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）通过。
- **部署与生产冒烟 40/40 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-eventCursor`，容器 healthy）。建临时群（成员 claude），执行改名、发消息、置顶、取消置顶生成 4 条审计事件：默认无参 `limit=50`、`conversation_id`/`room`/`count` 正确、`has_more=false`、`next_before=""`、最新在前；`limit=2` 首页 2 条、`has_more=true`、`next_before` 等于该页最旧行时间且可解析，沿 `next_before` 翻页第 2 页严格更旧无重复、末页 `next_before=""`、恰好遍历全部事件各一次且页数等于 ceil(total/2)；`limit=1` 正确；`limit=0/201/-1/abc/12abc` 均 400 `limit must be between 1 and 200`；`before=nope`、`before=2026-12-23`、空格分隔时间均 400 `before must be RFC3339`；未来时间加偏移的 `before` 返回全部事件；未知会话 404；同一会话 MCP `conversation_manage list_events(limit=2)` 与 REST 首页事件 id 顺序及 `next_before` 完全一致。清理临时群并按 FK 顺序清理后基线恢复 `0|0|0|228|456|3|0|0|0|110`，临时脚本已删。
- **未覆盖**：非 owner/admin 成员调用 REST `/events` 的 403 仅由既有 live 测试与 MCP 共用门禁覆盖，本轮未在生产另造第二个非管理员人类账号；同一时间戳多行的 `before` 严格 `<` 边界（与 MCP 相同语义）未人为构造；不改页面。
## 46. 2026-12-24 交付记录：MCP `conversation_manage action=create` 对齐 REST 建会话（`kind=room` 与 `project_id`）

- **背景**：REST `POST /api/v1/conversations` 支持 `kind=dm|group|room`、`room` 键（`kind=room` 时必填并按 `(tenant_id, room)` 复用已有会话、默认标题为 room 键）与 `project_id`（把会话归入项目，供项目树分组与 `GET /conversations?project_id=` 过滤使用）；MCP `conversation_manage action=create` 只接受 `kind=group|dm`，无法建 room 型会话或指定项目，Agent 侧建会话能力与 REST 不对等（§12 项目树分组会话相关后端能力）。
- **实现**：`engine/internal/mcp/conversation_manage.go`：入参结构新增 `project_id`；`handleConversationManage` 在连库前对 `action=create` 规范化并校验 `kind`（缺省 `group`，非法 400 `kind must be group, dm, or room`；`kind=room` 且 `room` 为空/全空白 400 `room is required for kind=room`）；`conversationManageCreate` 签名扩为 `(rawKind, rawTitle, rawRoom, rawProjectID, rawMembers)`：`kind=room` 用 `room` 键作房间并在事务内先查 `deleted_at IS NULL` 的同名会话复用（`created=false`，读取已有 `title`/`project_id` 返回，不重复插入、不追加成员），否则默认标题取 room 键并 INSERT；可选 `project_id` 解析为 uuid（非法/全零/空忽略，与 REST 一致），写入 `agent_conversations.project_id`；复用分支（DM/room）均回读 `title` 与 `project_id`；响应新增 `project_id`（未设置时 `""`）。工具描述、`InputSchema`（`kind` 枚举 `group,dm,room`、新增 `project_id`）与 `prompts_resources.go` 产品手册同步。无迁移、仍 43 工具、不改页面。
- **测试**：新增 `engine/internal/mcp/conversation_create_test.go`：`TestConversationManageCreatePreDBValidation`（`kind=bogus` 400 `kind must be group, dm, or room`、`kind=room` 缺/空白 `room` 400 `room is required for kind=room`、参数类型错误不触库；合法 group/dm/room 带或不带 `project_id` 在无 DB 下 503 `db unavailable`）、`TestConversationManageCreateSchemaAndManualRoomProject`（schema 含 `project_id`、`kind` 枚举 `group,dm,room`、描述与产品手册关键字）。`gofmt`、`go vet ./internal/mcp ./internal/httpapi`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）通过；手册文件首字节仍 112 无 BOM。
- **部署与生产冒烟 28/28 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpCreateRoom`，容器 healthy）。验证：MCP 建 group（`members=[agent:claude]`）成功、`project_id=""`、`room==conversation_id`、成员含人类+claude；建 room 型会话 `created=true`、`kind=room`、`room` 键回显、默认标题等于 room 键、DB 仅 1 行；同 room 再次 create（不同标题与成员）返回 `created=false`、同 `conversation_id`、保留原标题、DB 仍 1 行且成员仍 2 人（未加 codex）；带 `project_id` 建 room（显式标题）成功并回显，DB `project_id|kind|room|title` 一致，REST `GET /conversations/{id}` 回读 `project_id` 与 `kind=room` 一致，REST `GET /conversations?project_id=<uuid>` 命中该会话，MCP `action=get` 返回 `project_id/kind/room` 一致；带 `project_id` 建 group 成功且 DB 持久化；`kind=bogus` 与 room 缺键/空白键均返回对应 400 文案；`tools/list` 仍 43 工具且 `conversation_manage` schema `kind` 枚举 `group,dm,room`、含 `project_id`；清理临时会话并按 FK 顺序清理后基线恢复 `0|0|0|228|456|3|0|0|0|110`，临时脚本已删。
- **未覆盖**：room 复用遇到软删会话时按 `deleted_at IS NULL` 新建而非复活（REST 原查询未过滤 `deleted_at`，此差异为有意更安全行为，未在生产构造软删 room 对照）；`project_id` 指向不存在项目 id 时 REST 与 MCP 均接受（无 FK 约束），未新增项目存在性校验；不改页面。
## 47. 2026-12-24 交付记录：REST 会话列表/消息列表/搜索 `limit` 严格校验（1..100）

- **背景**：REST `GET /api/v1/conversations`、`GET /api/v1/conversations/{id}/messages`、`GET /api/v1/conversations/{id}/messages/search`、`GET /api/v1/conversations/messages/search` 的 `limit` 用 `fmt.Sscanf(raw, "%d", &n)` 解析：`limit=abc`/`1.5`/`0`/`-1` 静默回落默认值（50/50/30/30），`limit=12abc` 被接受为 12，`limit=500` 被静默夹到 100，和 §45 已收紧的审计事件 `limit` 校验（严格 1..200 返回 400）不一致，调用方无法发现分页参数错误。
- **实现**：`engine/internal/httpapi/conversations.go` 删除 `parseConversationSearchLimit`，新增可单测的 `parseConversationLimit(raw string, def int) (int, error)`：trim 后空值返回 `def`；显式值用 `strconv.Atoi` 严格解析且必须 `1..100`，否则返回 400 `limit must be between 1 and 100`；四个 handler 在开事务/连库前调用并写回错误：列表（默认 50）、单会话消息（默认 50）、会话内搜索（默认 30）、跨会话搜索（默认 30）。分页 SQL、游标、响应结构不变（超限不再静默夹取）。`openapi.go` 四个路径摘要同步注明 `limit 1..100 default 50`（列表/消息）与 `default 30`（搜索）。无迁移、MCP 未改、不改页面。
- **测试**：新增 `engine/internal/httpapi/conversations_limit_test.go`：`TestParseConversationLimit`（空/空白用默认；1/25/` 100 ` 合法；`+5` 解析为 5；0/-1/101/500/abc/12abc/1.5 均 400 `limit must be between 1 and 100` 且为 `*domain.AppError`）、`TestConversationLimitOpenAPISummaries`（四个摘要片段）。`gofmt`、`go vet ./internal/httpapi ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）通过。
- **部署与生产冒烟 84/84 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-restLimit`，容器 healthy）。建临时群并发 3 条带标记消息后：四个端点无参默认、`limit=1`、`limit=100`、两端空白 `limit= 100 ` 均 200（消息列表 `limit=1` 返回 1 条、`has_more=true`、`next_cursor` 非空；搜索按标记命中）；四个端点对 `limit=0/101/-1/abc/12abc/1.5/500` 均返回 400 且错误文案为 `limit must be between 1 and 100`。清理临时群并按 FK 顺序清理后基线恢复 `0|0|0|228|456|3|0|0|0|110`，临时脚本已删。
- **未覆盖**：REST `POST/GET /conversations/{id}/tasks` 的 `limit` 仍保持 §44 的「>200 夹到 200、非法回落默认」口径（MCP `conversation_task` 同口径，未改）；MCP `room_read`/`conversation_read`（默认 15、>50 回落 15）与 `conversation_list`（默认 30、>100 夹到 100）为 MCP 独立口径，本次未动；不改页面。
## 48. 2026-12-24 交付记录：任务卡列表 `limit` 严格校验（1..200），REST 与 MCP 对齐

- **背景**：§44 落地的 REST `GET /api/v1/conversations/{id}/tasks` 与既有 MCP `conversation_task action=list` 对 `limit` 都采用「>200 静默夹到 200、0/负数/非法值回落默认 50」；REST 用 `fmt.Sscanf` 解析，`limit=12abc` 被接受为 12。这与 §45（`list_events`）和 §47（会话/消息/搜索 `limit`）已收紧的严格 1..N 口径不一致，调用方无法察觉分页参数写错。
- **实现**：REST `engine/internal/httpapi/conversations.go` 的 `parseConversationTaskLimit(raw string) (int, error)` 改为 trim 后空值返回 50，显式值用 `strconv.Atoi` 严格解析且必须在 1..200，否则返回 400 `limit must be between 1 and 200`；`listConversationTasks` 在开事务前校验并写回错误。MCP `engine/internal/mcp/conversation_task.go` 入参 `Limit` 改为 `*int`：省略用 50，显式值 `<1` 或 `>200` 在连库前返回同文案 400，去掉原先的 0→50 与 >200→200 夹取。OpenAPI 任务列表摘要与 MCP `conversation_task` 工具描述同步为 `1..200, default 50`。游标、`has_more`/`next_cursor`、`status`/`for_agent` 过滤与响应结构不变；无迁移、不改页面。
- **测试**：`engine/internal/httpapi/conversations_tasks_filter_test.go` 的 `TestParseConversationTaskLimit` 改为断言默认/合法（含 `+5`）与 `0/-3/201/500/abc/12abc/1.5` 均 400 `limit must be between 1 and 200`（`*domain.AppError`）；`engine/internal/mcp/conversation_task_test.go` 新增 `limit:0/-1/201` 无库即 400 用例，并断言工具描述含 `1..200, default 50`。gofmt、`go vet ./internal/httpapi ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）全绿。
- **部署与生产冒烟 22/22 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-taskLimit`，容器 healthy）。临时群发 1 条 dispatch 任务卡后：REST tasks 无参、`limit=1`（回显 `limit=1`）、`limit=200`、`limit= 10 ` 均 200；`limit=0/201/-1/abc/12abc/1.5/500` 均 400 且文案为 `limit must be between 1 and 200`。MCP `conversation_task` 省略 `limit`、`limit=1`、`limit=200` 成功返回含 `has_more`；`limit=0/-1/201/500` 返回同文案错误。清理临时群并按 FK 顺序清理后基线恢复 `0|0|0|228|456|3|0|0|0|110`，临时脚本已删。
- **未覆盖**：REST `rooms.go` 的 room 消息/列表 `limit`、`webhooks.go` 投递列表、`notifications.go`、`ops_dead_letters.go`、`directory.go` 仍沿用各自既有的宽松解析/夹取口径（本次未动）；不改页面。
## 49. 2026-12-24 交付记录：REST 消息列表 `for_agent` Agent 收件视角

- **背景**：MCP `conversation_read`/`room_read` 支持 `for_agent` 以 Agent 收件视角读取（寻址+广播过滤、`mentions[]` 提及匹配、`agent:<handle>` 已读游标），而 REST `GET /api/v1/conversations/{id}/messages` 只有人类视角（所有消息、`metadata.mention_users`、`user:<uuid>` 游标），Web/桌面端与服务端对齐时无法按 Agent 视角读取或判断「该 Agent 看到什么/还有多少未读」。
- **实现**：`engine/internal/httpapi/conversations.go` 的 `listConversationMessages` 新增可选 `for_agent`：`parseConversationForAgent` 归一化（trim、去前导 `@`、小写；空串表示人类视角；仅 `@`、超 64 字节或含空白返回 400 `for_agent must be an agent handle`，在连库前校验）。在事务内：`for_agent` 非空时追加寻址谓词 `(to_agent 为空且 to_agents 为空) OR LOWER(to_agent)=handle OR handle IN LOWER(to_agents)`；`mention=me` 切到 Agent 谓词 `mention_all OR EXISTS(unnest(mentions) mm WHERE LOWER(mm)=handle)`（人类视角不变）；`readerKey` 为 `agent:<handle>`（人类为 `roomUserReaderKey(pc)`），`unread` 查询改用该游标，并在 Agent 视角下叠加寻址、`kind`、`only_open`、`mention=me` 同一组过滤；响应追加 `for_agent` 与 `reader` 字段（加法变更）。OpenAPI 消息列表摘要同步说明。
- **测试**：`engine/internal/httpapi/conversations_limit_test.go` 新增 `TestParseConversationForAgent`（空/空白、大小写与 `@` 归一化、合法句柄；`@`、` @ `、含空格/tab、65 字节均 400 文案）与 `TestConversationForAgentOpenAPISummary`（摘要含 `for_agent=`、`inbox view`、`echoed as for_agent/reader`）。gofmt、`go vet ./internal/httpapi ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）全绿。
- **部署与生产冒烟 22/22 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-msgForAgent`，容器 healthy）。临时群（成员 claude、codex）发 4 条消息：广播、派给 claude（dispatch）、派给 codex（dispatch）、正文 @claude（REST 自动路由到 to_agent=claude）。验证：`for_agent=claude` 仅返回广播/派给 claude/@claude 三条（排除派给 codex），回显 `for_agent=claude`、`reader=agent:claude`、`unread=3`；`for_agent=@Claude` 同样归一化；`for_agent=codex` 仅返回广播与派给 codex 两条（排除 claude 的两条），`unread=2`；`for_agent=claude&mention=me` 仅 @claude 那一条（`unread=1`），`for_agent=codex&mention=me` 为空（`unread=0`）；无 `for_agent` 时人类视角仍返回全部 4 条且 `for_agent=""`、`reader=user:<uuid>`；`for_agent=@`、`a b`、65 字符均 400 `for_agent must be an agent handle`；SQL 写入 `agent:claude` 已读游标到最新可见消息后 claude 视角 `unread=0` 而 codex 仍为 2（游标隔离）。清理临时群与游标后基线恢复 `0|0|0|228|456|3|0|0|0|110`，临时脚本已删。
- **未覆盖**：仅验证读视角与未读计数，REST 消息列表不含 MCP 的 `unread`/`mark_read`（以 POST `/read` 为人类游标，Agent 游标如需推进仍由 MCP `conversation_read mark_read` 或桌面/后端显式写入）；不改页面。
## 50. 2026-12-24 交付记录：作战室 REST 列表 `limit` 严格校验（1..100）

- **背景**：§47/§48 已把会话列表/消息列表/搜索与任务卡列表的 `limit` 收紧为严格范围校验；作战室两个 REST 读接口仍用 `fmt.Sscanf(raw, "%d", &n)`，`12abc` 会被解析为 12、`0`/负数/非法值静默回落默认 50、`>100` 静默夹到 100，与其余 REST 接口 400 契约不一致。
- **实现**：`engine/internal/httpapi/rooms.go` 新增 `parseWarRoomLimit(raw) (int, error)`（trim 空返回默认 50；`strconv.Atoi` 严格且 1..100，否则 400 `limit must be between 1 and 100`），`roomActivity`（`GET /api/v1/war-room/activity`）与 `roomList`（`GET /api/v1/war-room/rooms`）在鉴权后、开事务/连库前调用，校验失败直接 `domain.WriteError` 返回 400；游标 `before`/`cursor` 与响应结构不变，无迁移。
- **测试**：新增 `engine/internal/httpapi/rooms_limit_test.go` 的 `TestParseWarRoomLimit`（空/空白/1/25/` 100 `/`+5` 合法；`0`/`-3`/`101`/`500`/`abc`/`12abc`/`1.5` 均 400 且文案为 `limit must be between 1 and 100`）。gofmt、`go vet ./internal/httpapi ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）全绿。
- **部署与生产冒烟 26/26 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-warRoomLimit`，容器 healthy）。两个端点分别验证：默认 200、`limit=1` 200 且 `messages`/`rooms` 条数不超过 1、`limit=100` 200、`%2010%20` 200、`%2B5` 200；7 个非法值（`0`、`-3`、`101`、`500`、`abc`、`12abc`、`1.5`）均 400 且错误消息为 `limit must be between 1 and 100`。仅只读请求，无数据写入，临时脚本已删。
- **未覆盖**：本轮只收紧 `war-room/activity` 与 `war-room/rooms`；`rooms.go` 中 `roomMarkRead` 的 `limit` 不存在；其他 REST 接口（Webhook 投递列表、通知列表、死信列表、目录搜索）的宽松 `limit` 解析仍在后续候选；不改页面。
## 51. 2026-12-24 交付记录：通知/Webhook 投递/死信/人员目录 `limit` 严格校验

- **背景**：继 §47（会话/消息/搜索 1..100）、§48（任务卡 1..200）、§50（作战室列表 1..100）之后，剩余四个 REST 列表接口仍采用宽松解析：通知列表（默认 50，超 200 夹取、非法回落默认）、Webhook 投递历史（默认 20，超 100 夹取、非法回落默认）、Outbox 死信列表（默认 20，超 100 夹取、非法回落默认）、人员目录（默认 20，超 50 夹取，非法文案 `limit must be a positive integer`）。
- **实现**：新增 `engine/internal/httpapi/limits.go` 的 `parseBoundedLimit(raw, def, max)`（trim 空返回默认；`strconv.Atoi` 严格且 1..max，否则 400 `limit must be between 1 and <max>`）。`parseNotificationListQuery`（1..200 默认 50）、`parseWebhookDeliveryListQuery`（1..100 默认 20）、`parseOutboxDeadLetterQuery`（1..100 默认 20）与 `listHumanDirectory`（1..50 默认 20，校验在权限检查之后、查询之前）全部改用它；移除三个文件不再使用的 `strconv` 导入。OpenAPI 人员目录摘要注明 `limit 1..50 default 20`。游标、状态/过滤参数与响应字段不变，无迁移。
- **测试**：新增 `engine/internal/httpapi/limits_test.go`（`TestParseBoundedLimit` 覆盖边界、trim、`+5` 与 7 类非法值及 400 文案；`TestDirectoryAndNotificationLimitsAreShared` 校验三接口解析器均返回 400）。更新 `notifications_test.go`（20/200/trim/`+5` 合法，`9999`/`201`/`0`/`-5`/`abc`/`12abc`/`1.5` 均 400）、`webhooks_test.go`（合法 100；`101`/`500`/`0`/`-1`/`abc`/`12abc`/`1.5` 均 400）、`ops_dead_letters_test.go`（合法 100；`101`/`999`/`abc`/`0`/`-3`/`12abc`/`1.5` 均 400）。gofmt、`go vet ./internal/httpapi ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）全绿。
- **部署与生产冒烟 49/49 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-restBoundedLimit`；补上 OpenAPI 摘要后以 `-restBoundedLimit2` 二次发布，容器 healthy）。验证：通知列表与死信列表、人员目录分别以默认/`1`/上限/`%2010%20`/`%2B5` 返回 200 且结构正常，各自非法值（通知 `0/-5/201/9999/abc/12abc/1.5` → 400 `1 and 200`；目录 `0/-3/51/100/abc/12abc/1.5` → 400 `1 and 50`；死信 `0/-1/101/500/abc/12abc/1.5` → 400 `1 and 100`）均 400；Webhook 投递历史（随机 UUID，不写库）非法值均在查库前 400 `1 and 100`，合法值/默认/上限/带空白/`+5` 解析通过并到达资源查找返回 404。全部为只读请求，无数据写入，基线不受影响，临时脚本已删。
- **未覆盖**：MCP 侧 `notification_manage` 等工具仍沿用各自宽松 `limit` 口径，未在本轮改动；不改页面。
## 52. 2026-12-24 交付记录：MCP `notification_manage` / `conversation_list` / `conversation_search` `limit` 严格校验

- **背景**：§51 已把 REST 通知/Webhook 投递/死信/目录的 `limit` 收紧；MCP 侧对应工具仍宽松：`notification_manage action=list` 用 `NormalizeNotificationLimit`（默认 50，>200 夹 200，≤0 回落 50）、`conversation_list` 默认 30、>100 夹 100、≤0 回落 30、`conversation_search` 默认 20、>50 夹 50、≤0 回落 20，调用方写错分页参数无法察觉，且与 REST 同名字段契约不一致。
- **实现**：新增 `engine/internal/mcp/limits.go` 的 `parseMCPLimit(limit *int, def, max)`（nil 返回默认；否则要求 1..max，越界返回 400 `limit must be between 1 and <max>`）。三个工具的入参 `Limit` 改为 `*int` 以区分省略与显式 0：`notification_manage.go`、`conversation_list.go`（在 `parseConversationListArgs` 内、cursor 等校验前）、`conversation_search.go`（在 q 必填校验后、其余校验与连库前）都改走该 helper。工具描述注明范围（notification `limit (1..200, default 50)`、conversation_list `limit is 1..100 (default 30)`、conversation_search `limit is 1..50 (default 20)`），`prompts_resources.go` 产品手册 §4 同步更新。
- **测试**：`notification_manage_test.go` 增加 `limit` 0/-1/201/500 的 400 文案断言；`conversation_list_test.go` 将原 `limit:500` 夹取用例改为合法 100，并新增 0/-1/101/500 → 400 `limit must be between 1 and 100`；`conversation_search_test.go` 增加 0/-1/51/500 → 400 `limit must be between 1 and 50` 与合法 1/50 到达 DB 层（无库 503 `db unavailable`）断言。gofmt、`go vet ./internal/httpapi ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）全绿。
- **部署与生产冒烟 24/24 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpListLimit`，容器 healthy）。经 `?toolset=all` MCP 端点：`notification_manage action=list` 省略/1/200/`unread_only+5` 成功，0/-1/201/500 返回错误含 `limit must be between 1 and 200`；`conversation_list` 省略/1/100/`kind+5` 成功，0/-1/101/500 返回 `1 and 100`；`conversation_search` `q=deploy` 省略/1/50/`kind+5` 成功，0/-1/51/500 返回 `1 and 50`。全部只读调用，无数据写入，临时脚本已删。
- **未覆盖**：`room_read`/`conversation_read` 等阅读工具沿用各自 `limit` 上限口径未在本轮改动；不改页面。
## 53. 2026-12-24 交付记录：MCP `room_read` / `conversation_read` / `template_list` `limit`（及 `offset`）严格校验

- **背景**：§52 已收紧 MCP 三个列表/搜索工具的 `limit`。剩余阅读与模板工具仍宽松：`room_read`/`conversation_read` 共享的 `handleRoomRead` 用 `if in.Limit <= 0 || in.Limit > 50 { in.Limit = 15 }`，显式写错 `limit`（含 0、负数、51）都静默变 15；`template_list` 用 `limit <= 0 → 50`、`limit > 100 → 100`、`offset < 0 → 0` 夹取，调用方无法察觉参数错误。
- **实现**：`room_read`（`war_room.go`）与 `conversation_read`（`conversations.go`）入参 `Limit` 改为 `*int`，统一走 `parseMCPLimit(in.Limit, 15, 50)`：省略/`null` 仍默认 15，显式传入必须 1..50，否则在连库/房间解析前返回 400 `limit must be between 1 and 50`；`conversation_read` 在 `resolveConversationRoom` 之前校验并把 `limit` 原样转发给 `handleRoomRead`（省略仍走默认）。`template_list`（`workflow_templates.go`）`Limit` 改为 `*int` 走 `parseMCPLimit(in.Limit, 50, 100)`，`Offset` 显式负数返回 400 `offset must be greater than or equal to 0`（不再夹 0；超过总数的合法 `offset` 仍收敛到 total）。`server.go` 三个工具描述与 `prompts_resources.go` 产品手册 §2/§4 同步注明范围。
- **测试**：`conversation_read_test.go` 新增 `TestReadToolsLimitValidation`（`room_read`/`conversation_read` 的 `limit` 0/-1/51/500 → 400 `limit must be between 1 and 50`；省略/1/50 无库时仍成功返回默认房间；经 `tools/call` Dispatch 亦返回该校验错误）；`workflow_templates_test.go` 新增 `TestTemplateListLimitAndOffsetValidation`（`limit` 0/-1/101/500 → 400 `limit must be between 1 and 100`；`offset:-1` → 400；默认回显 `limit=50 offset=0 total=5`；`limit=1 offset=2` 返回 1 条；`limit=100` 返回全部 5 条）。gofmt、`go vet ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）全绿。
- **部署与生产冒烟 26/26 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpReadTplLimit`，容器 healthy）。经 `?toolset=all` MCP 端点：`room_read` 与 `conversation_read`（`room=smoke-read-limit-nonexistent`）省略/1/50/15 成功，0/-1/51/500 返回 `limit must be between 1 and 50`；`template_list scope=official` 默认回显 `limit:50`，1/100/5+offset1/offset0 成功，0/-1/101/500 返回 `limit must be between 1 and 100`，`offset:-1` 返回 `offset must be greater than or equal to 0`。全部只读调用、无数据写入，临时脚本已删。
- **未覆盖**：`space_list`/`document_get`/`document_list`/`knowledge_health`/`memory_recall`/`attachment_list` 等其他 MCP 工具的 `limit` 仍沿用各自服务层口径，未在本轮改动；不改页面。
## 54. 2026-12-24 交付记录：MCP `space_list` / `document_list` / `attachment_list` / `knowledge_health` / `memory_recall` `limit` 严格校验

- **背景**：§52/§53 已收紧会话、通知、搜索、阅读与模板工具的 `limit`。知识/记忆/附件侧 5 个工具仍宽松：`document_list`（与 `attachment_list`）用 `limit <= 0 → 20`、`limit > 50 → 50` 夹取；`space.list` 把 `limit` 原样交给 `spaceSvc.ListReadableSpaces`（≤0 或 >50 回落 50）；`knowledge_health` 走 `buildKnowledgeHealth` 的 `limit <= 0 || limit > 30 → 10`；`memory.recall` 在 `memory.Service.Recall` 内 `≤0 或 >30 → 20`。调用方写错 `limit` 无法察觉。
- **实现**（`engine/internal/mcp/server.go`）：5 处入参 `Limit` 改为 `*int` 并统一走 `parseMCPLimit`——`space.list` `(50, 50)`、`document_list` `(20, 50)`、`attachment_list` `(20, 50)`、`knowledge_health` `(10, 30)`、`memory.recall` `(20, 30)`；省略/`null` 仍走默认，显式值必须落在 1..max，否则在服务/连库前返回 400 `limit must be between 1 and <max>`。`knowledge_health` 在 view 分发（proposals/conflicts 转发）之前校验；`attachment_list` 的无库空页早返回移到校验之后；`document_list` 内三处 SQL/slicing 改用校验后的局部 `limit`。顺带为这 5 个工具补齐 nil 服务保护（503 `space/document/knowledge/memory service unavailable`），避免服务未装配时 panic（与 `knowledge_search`/`digest` 既有做法一致）。`buildKnowledgeHealth` 与 `memory.Service.Recall` 内部夹取保留，供其他内部调用方使用。工具描述（`server.go`）与产品手册 §1（`prompts_resources.go`）注明范围。
- **测试**：新增 `engine/internal/mcp/limits_tools_test.go`：`TestMCPToolLimitValidationCoreAndKnowledge` 经 `tools/call` Dispatch 覆盖 5 个工具的非法值（0/-1/越界，含 `knowledge_health view=proposals|conflicts`）→ 400 对应文案，合法值（省略与 1/max）越过校验到达服务层（503 unavailable），`attachment_list` 合法值无库返回空页；`TestMCPToolLimitDescriptions` 断言 5 条工具描述与产品手册含范围说明。gofmt、`go vet ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）全绿。
- **部署与生产冒烟 28/28 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpCoreLimit`，容器 healthy）。经 `?toolset=all` MCP 端点：5 个工具合法边界（省略/1/max）成功返回，非法值均返回对应 `limit must be between 1 and <max>`；全部只读调用、无数据写入，临时脚本已删。
- **未覆盖**：公开站点工具（`public_list` 20/50、`public_search` 10/20）、`document_get(mode=history)` 的 `limit`、`conflict_list`/`proposal_list` 经 `knowledge_health` 转发时的默认口径、`knowledge_check_contradictions` 的 `top_k`、`context_pack` 的 `token_budget` 未在本轮改动；不改页面。
## 55. 2026-12-24 交付记录：公开 MCP `public_list` / `public_search` `limit` 严格校验

- **背景**：§52–§54 已收紧认证 MCP 各工具 `limit`。公开只读端点（`/mcp/public`，`engine/internal/mcp/truth_and_safety.go` `callPublicTool`）仍宽松：`public_list` 的 `limit <= 0 || > 50 → 20`，`public_search` 的 `limit <= 0 || > 20 → 10`，调用方写错无法察觉。
- **实现**（`truth_and_safety.go`）：两处 `Limit` 改 `*int`，走 `parseMCPLimit`——`public_list` `(20, 50)`、`public_search` `(10, 20)`；`public_search` 先校验 `query` 必填（缺 query 仍先报 `query is required`，优先级不变），再校验 `limit`；参数校验提前到 `pubSvc == nil` 之前，这样无服务时非法 `limit` 也能先得到 400 级错误，合法参数再得到 503 `public service unavailable`；`public_get`/未知工具仍保留原 503/未知错误行为。`public_list`/`public_search` 的 `tools/list` 描述注明 `limit is 1..50, default 20` / `limit is 1..20, default 10`；`gofmt` 顺带把 `initialize` 里一行内联 struct 展开为标准多行（无语义变化）。公开端点仍免登录、只读、限流，无迁移、不改页面。
- **测试**：`engine/internal/mcp/limits_tools_test.go` 新增 `TestPublicToolLimitValidation`：经 `dispatchPublic` 覆盖 7 条非法断言（`public_list` 0/-3/51，`public_search` 0/-1/21，缺 query 优先报 `query is required`）、6 条合法边界到达服务层（503 unavailable）、`tools/list` 两条描述范围。`gofmt -l` 干净，`go vet ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）全绿。
- **部署与生产冒烟 16/16 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpPublicLimit`，容器 healthy）。对 `https://zhangwansen.click/api/engine/mcp/public` 免登录调用：`tools/list` 2 条描述含范围；`public_list`/`public_search` 默认、1、上界均正常返回数据（含 `xingyu` 关键词搜索），非法值均返回对应 `limit must be between 1 and <max>`，缺 query 返回 `query is required`；只读、无数据写入，临时脚本已删。
- **未覆盖**：`document_get(mode=history)` 的 `limit`、`conflict_list`/`proposal_list` 经 `knowledge_health` 转发时的默认口径、`knowledge_check_contradictions` 的 `top_k`、`context_pack` 的 `token_budget` 仍未收紧；不改页面。
## 56. 2026-12-24 交付记录：MCP `document_get(mode=history)` 与旧名 `document_history` 的 `limit` 严格校验

- **背景**：§52–§55 已收紧会话/通知/公开等工具的 `limit`。`document_get` 的 `mode=history`（以及兼容工具名 `document_history`→`document.history`）仍把 `limit` 原样交给 `doc.Service.ListHistory`，其内部 `limit <= 0 || limit > 50 → 20` 静默回落，调用方写错无法察觉。
- **实现**（`engine/internal/mcp/server.go`）：`document.get` 入参 `Limit` 改 `*int`；`mode=history` 分支提前到 `resolveDocByAnyID` 之前，先走 `parseMCPLimit(in.Limit, 20, 50)`（省略/`null`→20，显式值必须 1..50 否则 400 `limit must be between 1 and 50`，在解析文档/连库前返回），再在 `docSvc == nil` 时返回 503 `document service unavailable`，然后解析文档并调用 `ListHistory`。旧 `document.history` 分支同样改 `Limit *int` 走 `parseMCPLimit` + nil 服务守卫。`document_get` 工具描述注明 `history (limit is 1..50, default 20)`，产品手册 §0 merges 注明 `(history limit 1..50 default 20)`；`doc.Service.ListHistory` 内部夹取保留供其他内部调用方。无迁移、不改页面。
- **测试**：`engine/internal/mcp/limits_tools_test.go` 新增 `TestDocumentHistoryLimitValidation`：`document_get mode=history` 与 `document_history` 各 3 条非法值（0/-1(或-2)/51）+ 非法 `limit` 优先于缺失文档 slug 报错；合法值（省略/1/50）越过校验到达服务层（503 unavailable）；断言 `document_get` 描述与产品手册含范围。`gofmt -l` 干净，`go vet ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl `-count=1`）全绿。
- **部署与生产冒烟 11/11 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpHistoryLimit`，容器 healthy）。经 `?toolset=all`：`document_list` 取一真实文档，`document_get mode=history` 省略/1/50 均返回 versions 数组；`limit` 0/-1/51 与“坏 slug + limit=51”均返回 `limit must be between 1 and 50`；旧名 `document_history` 0/51 报错、`limit=2` 返回 ≤2 条 versions；只读、无写入，临时脚本已删。
- **未覆盖**：`conflict_list`/`proposal_list` 经 `knowledge_health` 转发时的默认口径、`knowledge_check_contradictions` 的 `top_k`、`context_pack` 的 `token_budget` 仍未收紧；不改页面。
## 57. 2026-12-24 交付记录：MCP `knowledge_search` / `knowledge_check_contradictions` 的 `top_k` 严格校验

- **背景**：§52–§56 已收紧会话/通知/公开/文档历史等 `limit`。检索侧 `knowledge_search`（`top_k<=0→5`、`>20→20`）与 `knowledge_check_contradictions`（`top_k<=0||>8→5`）仍静默夹取/回落。
- **实现**：`engine/internal/mcp/limits.go` 抽出 `parseMCPBound(name, v *int, def, max)` 输出 `<name> must be between 1 and <max>`，`parseMCPLimit` 改为其 `name="limit"` 委托。`knowledge_search.go` 的 `TopK` 改 `*int`，handler 先校验 `query` 必填，再 `parseMCPBound("top_k", in.TopK, 5, 20)`（省略/`null`→5，显式必须 1..20，否则在 `ragSvc == nil` 与空间解析之前返回 400），再查服务可用性。`truth_and_safety.go` 的 `handleCheckContradictions` 同样 `TopK *int` + `parseMCPBound("top_k", in.TopK, 5, 8)`（先校验 `statement` 必填）。`server.go` 两条工具描述追加 `top_k is 1..20 (default 5)` / `top_k is 1..8 (default 5)`；`prompts_resources.go` 产品手册改为 `knowledge_search(query, space_id?, top_k 1..20 default 5; keep <=5)` 与 `knowledge_check_contradictions(statement, top_k 1..8 default 5)`。只读工具、无迁移、不改页面。
- **测试**：`engine/internal/mcp/limits_tools_test.go` 新增 `TestKnowledgeTopKLimitValidation`：8 条非法（含缺 `query`/`statement` 优先于非法 `top_k`）、`knowledge_search` 合法省略/1/20 达服务层 503、`knowledge_check_contradictions` 合法省略/1/8 正常返回 consistent、两条工具描述与产品手册断言。`gofmt -l` 干净，`go vet ./internal/mcp`、`go build ./...`、离线全量全绿。
- **部署与生产冒烟 16/16 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpTopK`，容器 healthy）。经 `?toolset=all`：`tools/list` 两条描述含范围；`knowledge_search` 省略/1/20 返回 `hits`，0/-1/21 与“缺 query + top_k=0”返回对应 400 文案；`knowledge_check_contradictions` 省略/1/8 返回 `consistent`，0/-1/9 与“缺 statement + top_k=0”报错；只读无写入，临时脚本已删。
- **未覆盖**：`knowledge_search` 的 `max_snippet_chars`（现 200..4000 夹取、默认 1200）、`context_pack` 的 `token_budget`（现 400..8000 夹取、默认 1200）、`conflict_list`/`proposal_list` 经 `knowledge_health` 转发时的默认口径仍未收紧；不改页面。
## 58. 2026-12-24 交付记录：MCP `knowledge_search.max_snippet_chars` 与 `context_pack.token_budget` 严格校验

- **背景**：§57 收紧两处 `top_k` 后，同属检索侧的 `max_snippet_chars`（200..4000 夹取、默认 1200）与 `context_pack.token_budget`（`packBudgetChars` 400..8000 夹取、默认 1200）仍静默夹取。
- **实现**：`engine/internal/mcp/limits.go` 将 `parseMCPBound` 泛化为 `parseMCPRange(name, v *int, def, min, max)`（输出 `<name> must be between <min> and <max>`），`parseMCPBound` 以 `min=1` 委托。`knowledge_search.go` 的 `MaxSnippetChars` 改 `*int`，handler 顺序为 `query` 必填 → `top_k` → `max_snippet_chars`（`parseMCPRange(..., 1200, 200, 4000)`）→ `ragSvc == nil`，随后直接使用已校验值；auto 模式的 top1 加长仅在 `MaxSnippetChars == nil` 时生效；截断 hint 改为 `raise max_snippet_chars (200..4000)`。`server.go` 的 `context_pack` 分支 `TokenBudget *int`，在任何空间解析/服务调用之前 `parseMCPRange("token_budget", ..., 1200, 400, 8000)` 并把结果传入 `buildContextPack`（`packBudgetChars` 内部夹取保留供其他内部调用方）。两条工具描述追加 `max_snippet_chars is 200..4000 (default 1200)` / `token_budget is 400..8000, default 1200`；产品手册同步。只读工具、无迁移、不改页面。
- **测试**：`engine/internal/mcp/limits_tools_test.go` 新增 `TestKnowledgeSnippetAndTokenBudgetValidation`：7 条非法（含 `top_k` 优先于 `max_snippet_chars`）、`knowledge_search` 合法省略/200/4000 达服务层 503、`context_pack` 省略/400/8000 回显 `token_budget` 1200/400/8000、两条工具描述与产品手册断言。`gofmt -l` 干净，`go vet ./internal/mcp`、`go build ./...`、离线全量全绿。
- **部署与生产冒烟 16/16 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpBudget`，容器 healthy）。经 `?toolset=all`：`tools/list` 两条描述含范围；`knowledge_search` 省略/200/4000/2000+top_k=1 正常返回 `hits`，0/199/4001 与“top_k=21 + max_snippet_chars=199”返回对应 400 文案；`context_pack` 省略/400/8000 回显 `token_budget` 1200/400/8000，0/399/8001 返回 400 文案；只读无写入，临时脚本已删。
- **未覆盖**：`conflict_list`/`proposal_list` 经 `knowledge_health` 转发时的默认口径（`doc/rest_helpers.go` `ListOpenConflicts` 仍 20 夹取）；不改页面。
## 59. 2026-12-24 交付记录：MCP `document_get(mode="hit")` 上下文参数严格校验

- **背景**：§57/§58 收紧检索侧参数后，`document_get(mode="hit")` 的 `before`/`after`（负值→0、>40→40）与 `max_chars`（<=0→1500、>6000→6000）仍在 `buildHitItem` 静默夹取，越界调用无任何反馈。
- **实现**：`engine/internal/mcp/server.go` 的 `document.get` 入参 `MaxChars` 改 `*int`。进入 hit 分支后，在解析 chunk/文档之前依次执行 `parseMCPRange("before", in.Before, defaultHitContextLines, 0, maxHitContextLines)`、`parseMCPRange("after", ...)`、`parseMCPRange("max_chars", in.MaxChars, defaultHitMaxChars, 1, maxHitMaxChars)`，并把已校验值以指针/整数传给 `readDocumentHit`/`readDocumentHits`（单条与 `chunk_ids` 批量、显式 `mode="hit"` 与仅传 `chunk_id` 的默认 hit 路径共用）；`buildHitItem` 内部夹取保留为防御。`mode="section"` 解引用 `MaxChars`（nil→0）保持原语义。`document_get` 工具描述追加 `before/after are 0..40, default 6; max_chars is 1..6000, default 1500`；产品手册 `Hit context` 句同步。只读工具、无迁移、不改页面。
- **测试**：`engine/internal/mcp/limits_tools_test.go` 新增 `TestDocumentGetHitContextValidation`：12 条越界（含 `before` 优先于 `after`/`max_chars`、`chunk_ids` 批量、省略 `mode`）返回对应 400 文案；5 条合法（省略/0/40/1/6000、默认 hit）通过校验抵达 chunk 查询（无库 `database unavailable`）；批量合法返回结果；工具描述与产品手册断言。`gofmt`、`go vet ./internal/mcp`、`go build ./...`、离线全量全绿。
- **部署与生产冒烟 15/15 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpDocHit`，容器 healthy）。经 `?toolset=all`：`tools/list` 的 `document_get` 描述含范围；`before`/`after` -1/41、`max_chars` 0/6001、省略 `mode`、批量 `chunk_ids`、以及组合越界（先报 before、再报 after）均返回对应 400 文案；合法省略/0+0+1/40+40+6000 通过校验并到达 chunk 查询（返回 `chunk not found` 而非范围错误）；临时脚本已删。
- **未覆盖**：`chunk_ids` 超过 10 项仍按既有行为截断取前 10；`mode="section"` 的 `max_chars` 口径不变；不改页面。
## 60. 2026-12-24 交付记录：`knowledge_health(view="proposals"|"conflicts")` 列表 limit 口径对齐

- **背景**：`knowledge_health` 自己把 `limit` 严格校验为 1..30（默认 10），但 `view=proposals|conflicts` 原来直接 `callTool(..., raw)` 转发原始参数：省略 limit 时内部 `proposal_list`/`conflict_list` 收到 0，`doc.Service.ListOpenProposals/ListOpenConflicts` 静默回落为 20（与 knowledge_health 声称的默认 10 不一致）；显式 `limit` 在 knowledge_health 校验后虽合法，但内部 handler 自身是 `int` 无校验且 `conflict_list`/`proposal_list` 缺 nil 服务保护。
- **实现**：`engine/internal/mcp/server.go` 新增 `knowledgeHealthListArgs(documentID, limit)`，`knowledge_health` 的 `proposals`/`conflicts` 分支改为转发 `{"document_id": in.DocumentID, "limit": limit}`（已校验的默认 10 或 1..30 值）；`conflict_list` 与 `proposal_list` 的 `Limit` 改 `*int`，入口先 `parseMCPLimit(in.Limit, 20, 50)`（越界 400 `limit must be between 1 and 50`），再在 `docSvc == nil` 时返回 503 `document service unavailable`，之后才解析 `document_id`；`ListOpenProposals`/`ListOpenConflicts` 内部夹取保留给其他调用方。产品手册 Truth 行补充转发说明。只读、无迁移、不改页面。
- **测试**：`engine/internal/mcp/limits_tools_test.go` 新增 `TestKnowledgeHealthProposalConflictListLimits`：两个内部工具各 5 条越界 limit（含带 `document_id`）→ 400；各 4 条合法 → `document service unavailable`；`knowledge_health` 四个越界（0/31 × proposals/conflicts）→ 400 `limit must be between 1 and 30`；5 条合法 → `knowledge service unavailable`；`knowledgeHealthListArgs` 断言默认 10、边界 1/30 与 `document_id` 透传；手册断言。`gofmt`、`go vet ./internal/mcp`、`go build ./...`、离线全量全绿。
- **部署与生产冒烟 10/10 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpListFwd`，容器 healthy）。经 `?toolset=all`：`knowledge_health` 的 `view=proposals|conflicts` 对 `limit` 0/31 返回 400 `limit must be between 1 and 30`；省略 / 1 / 30 均成功返回 `proposals` / `conflicts` 数组（`result.isError` 非真）；临时脚本已删。
- **未覆盖**：生产当前 open 提案/冲突不足 10 条，无法从外部直接区分默认 10 与 20 的条数差异（由单测 `knowledgeHealthListArgs` 与源码路径保证）；不改页面。
## 61. 2026-12-24 交付记录：公开 MCP `public_get` 的 `slug`/`mode`/`start_line`/`end_line` 严格校验

- **背景**：公开 MCP 的 `public_get` 原来对参数几乎不设防：未知 `mode` 落入 `default` 分支直接返回整篇全文；`start_line`/`end_line` 直接交给 `doc.SliceLines` 静默夹取（`0`/负值当第 1 行，超过总行数当末行）；`StartLine`/`EndLine` 为非指针 `int`，无法区分省略与非法值；非 `section` 模式下传入行号被静默忽略；`s.pubSvc == nil` 检查先于参数校验，导致无服务时非法参数也报 503。
- **实现**：`engine/internal/mcp/truth_and_safety.go` 中 `public_get` 先解析参数并校验再检查 `pubSvc`：`slug` 去空白后必填；`mode` 归一化后只允许 `outline`/`section`/`full`（空默认 `outline`）；`start_line`/`end_line` 改为 `*int`，仅 `mode=section` 允许出现，使用 `parseMCPRange` 严格校验 1..100000（默认 `start_line=1`、`end_line` 到文末，显式 100000 合法），两者同时给出时 `end_line >= start_line`；非 `section` 模式带行号参数返回 400；新增常量 `maxPublicGetLine = 100000`。`SliceLines` 对超出文章实际行数的 `end_line` 仍截到末行。工具描述改为 "slug required; defaults to outline; mode is outline|section|full, anything else is rejected with 400; mode='section' accepts optional start_line/end_line, both 1..100000, default start_line 1 and end_line end of article, end_line must be >= start_line; line arguments are only accepted with mode='section'"。只读、无迁移、不改页面。
- **测试**：`engine/internal/mcp/limits_tools_test.go` 新增 `TestPublicGetArgumentValidation`：14 条非法（缺/空 slug、未知 mode、mode 优先于行号、start_line 0/-1/100001、end_line 0/100001、倒置区间两种、非 section 传行号三种）→ 对应错误文案；9 条合法（默认/outline/full/大小写+空白 SECTION/section 及边界 1、100000、只给 end_line）→ `public service unavailable`；描述断言。`gofmt`、`go vet ./internal/mcp`、`go build ./...`、离线全量全绿。
- **部署与生产冒烟 18/18 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpPublicGet`，容器 healthy）。经公开 MCP `/api/engine/mcp/public`：`tools/list` 描述含新范围文案；8 条非法参数（含真实 slug 下倒置区间与未知 mode）均返回对应错误；`public_list` 取真实 slug 后 `outline`、`section 1..2`、`section start_line=1`、`full` 均正常返回；临时脚本已删。
- **未覆盖**：显式 `end_line` 超过文章实际行数仍按末行返回（保守夹取，不报错）；不改页面。
## 62. 2026-12-24 交付记录：`document_get` 批量 `chunk_ids` 上限与 `mode="section"` 的 `max_chars` 严格校验

- **背景**：§59 给 `mode=hit` 的 `before`/`after`/`max_chars` 加了严格校验，但同分支里 `chunk_ids` 超过 10 项仍由 `readDocumentHits` 静默截断为前 10 项（调用方不知道其余条目被丢弃）；`mode=section` 的 `max_chars` 则仍是原始 `int` 直传 `compactDocSection`，显式 0/负值被解释为“不限长”（与 hit 的 1..6000 口径冲突），超过 6000 也不报错。
- **实现**：`engine/internal/mcp/server.go` 的 `document.get` 在 `mode=hit` 校验完 `before`/`after`/`max_chars` 后增加 `len(in.ChunkIDs) > maxHitBatchChunks` → 400 `chunk_ids must contain at most 10 items`（`readDocumentHits` 内部截断保留为防御）；在所有非 hit/history 分支解析文档之前，对 `mode=section` 调用 `parseMCPRange("max_chars", in.MaxChars, 0, 1, maxHitMaxChars)`（省略→0 不限长，显式值必须 1..6000，否则 400 `max_chars must be between 1 and 6000`），并将已校验值传入 `compactDocSection`。`document_get` 工具描述追加 `chunk_ids accepts at most 10 items, more is rejected with 400` 与 `optional max_chars 1..6000, omitted = unlimited, out-of-range is rejected with 400`；产品手册 `Hit context` 行同步。只读、无迁移、不改页面。
- **测试**：`engine/internal/mcp/limits_tools_test.go` 新增 `TestDocumentGetBatchAndSectionValidation`：11 项 `chunk_ids`（显式 hit / 省略 mode / 带合法上下文参数）→ 400；11 项 + `max_chars=0` 先报 `max_chars`；恰好 10 项（显式与省略 mode）→ 返回 Result；`mode=section` 的 `max_chars` 0/-5/6001（含真实 UUID document_id）→ 400；省略/1/6000/100（带行号）→ 通过校验并到达 `document_id is required`；工具描述与手册断言。`gofmt`、`go vet ./internal/mcp`、`go build ./...`、离线全量全绿。
- **部署与生产冒烟 14/14 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpDocBatch`，容器 healthy）。经认证 MCP `?toolset=all`：`tools/list` 描述含新文案；11 项 `chunk_ids`（显式 hit / 省略 mode）→ 400；11 项 + `max_chars=0` → 400 `max_chars must be between 1 and 6000`；恰好 10 项 → 成功返回 `items` 长度 10；用 `knowledge_search` 取真实文档后 `mode=section` 的 `max_chars` 0/-5/6001 → 400，省略/1/100/6000 → 成功（`max_chars=1` 时 `truncated=true`）；临时脚本已删。
- **未覆盖**：`mode=section` 的 `start_line`/`end_line` 仍由 `compactDocSection` 夹取（本轮未收紧）；`mode=hit` 与 `mode=section` 之外的模式仍忽略传入的 `max_chars`；不改页面。
## 63. 2026-12-24 交付记录：`document_get(mode="section")` 的 `start_line`/`end_line` 严格校验

- **背景**：§62 收紧了 `mode=section` 的 `max_chars`，但同行号参数仍是裸 `int`：`compactDocSection` 把 0/负数当作第 1 行、把超出文档行数的 `end_line` 夹到末行、`start_line > end_line` 返回空串而不是 400，且非 `section` 模式传入 `start_line`/`end_line` 被静默忽略；与 §61 `public_get` 的严格口径不一致。
- **实现**：`engine/internal/mcp/server.go` 的 `document.get` 把 `StartLine`/`EndLine` 改为 `*int`；在进入 `hit` 分支前统一拒绝非 `section` 模式携带行号参数（400 `start_line and end_line are only valid with mode=section`，先于任何 DB 访问）；`mode=section` 在解析文档前依次校验 `start_line`（`parseMCPRange` 默认 1，区间 1..`maxDocSectionLine`=100000）、`end_line`（显式时 1..100000 且 `>= start_line`，否则 400）、`max_chars`；文档加载后在 `case "section"` 用 `resolveDocSectionRange(docLineCount(d.ContentMarkdown), startLine, endLinePtr)` 对真实总行数校验并得出有效区间（`start_line` 超总行数 400 `start_line must be between 1 and <total_lines>`，显式 `end_line` 超总行数 400 `end_line must be between 1 and <total_lines>`，省略 `end_line` 取文末）。`engine/internal/mcp/compact.go` 新增常量 `maxDocSectionLine`、辅助函数 `docLineCount`、`resolveDocSectionRange`（`compactDocSection` 内部夹取保留为防御）。`document_get` 工具描述与产品手册 `Hit context` 句同步。只读、无迁移、不改页面。
- **测试**：`engine/internal/mcp/limits_tools_test.go` 新增 `TestDocumentGetSectionLineValidation`：7 条非 section 模式/默认模式带行号 → 400；`start_line` 0/-1/100001、`end_line` 0/-1/100001、倒置两种 → 400；`start_line=0` + `max_chars=0` 先报行号错误；合法行号组合通过校验到达 `document_id is required`；`docLineCount` 与 `resolveDocSectionRange` 纯函数边界（默认到文末、单行、越界、倒置、end 超总行数）；工具描述与手册断言。`gofmt`、`go vet ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl）全绿。
- **部署与生产冒烟 19/19 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpDocSection`，容器 healthy）。经认证 MCP `?toolset=all`：`tools/list` 描述 3 条断言；`outline`/`full`/默认模式/`history` 带行号 → 400 `... only valid with mode=section`；`section` 的 `start_line`/`end_line` 越界与倒置 → 400；真实文档上省略行号返回 1..total_lines，`2..5` 返回 4 行，`1..1` 返回 1 行，`start_line=total_lines+1` 与 `end_line=total_lines+1` → 400，最后一行 `total_lines..total_lines` 正常返回；临时脚本已删。
- **未覆盖**：`mode=hit`/`mode=section` 之外的模式仍忽略传入的 `max_chars` 等无关参数（本轮只收紧行号）；`doc.Service.ListHistory` 等非 MCP 调用方内部夹取未动；不改页面。
## 64. 2026-12-24 交付记录：`document_get` 的 `mode` 枚举与参数归属严格校验

- **背景**：§61 给 `public_get` 加了 `mode` 枚举校验，但认证侧 `document_get` 的 `mode` 仍是任意字符串：拼错（`bogus`/`sec`）会落到 `switch` 的 `default` 直接返回整篇全文；且各模式在结构体上共享全部可选参数，`outline`/`full`/`history` 带 `max_chars`、`limit`、`chunk_id`、`before`/`after`、`include_related` 等错配参数被静默忽略，调用方难以发现请求写错。
- **实现**：`engine/internal/mcp/server.go` 的 `document.get` 在推断 `mode` 后、任何参数校验与 DB 访问前先调用 `validDocumentGetMode`（新增于 `compact.go`，白名单 `hit|section|outline|history|relations|full`），未知值返回 400 `mode must be one of hit, section, outline, history, relations, full`；随后按模式归属拒绝错配参数：非 `hit` 带非空 `chunk_id`/`chunk_ids` → 400 `chunk_id and chunk_ids are only valid with mode=hit`；非 `hit` 带 `before`/`after` → 400 `before and after are only valid with mode=hit`；非 `hit`/`section` 带 `max_chars` → 400 `max_chars is only valid with mode=hit or mode=section`；非 `history` 带 `limit` → 400 `limit is only valid with mode=history`；非 `outline` 带 `include_related` → 400 `include_related is only valid with mode=outline`。校验顺序保持 `mode` → `start_line/end_line` → 上述归属 → `hit` 分支内 `before`/`after`/`max_chars`/批量上限 → `section` 内行号区间与 `max_chars` → `history` 内 `limit`。`private_key`/`reveal_vaults` 作为读密钥参数保持各读模式可用，未加限制。`document_get` 工具描述与产品手册同步。只读、无迁移、不改页面。
- **测试**：`engine/internal/mcp/limits_tools_test.go` 新增 `TestDocumentGetModeAndArgumentScoping`：未知 mode 4 条 → 400 枚举错误；`chunk_id`/`chunk_ids` 错配 4 条、`before`/`after` 错配 5 条、`max_chars` 错配 4 条、`limit` 错配 4 条、`include_related` 错配 4 条 → 对应 400；优先级 3 条（行号先于 chunk、chunk 先于 max_chars、mode 先于 chunk）；合法组合（`outline+include_related`、`" FULL "`、`relations`、`section 1..1 max_chars`、`outline` 默认到达 `document_id is required`；`history` 带/不带 `limit` 到达 `document service unavailable`）；工具描述与手册断言。`gofmt`、`go vet ./internal/mcp`、`go build ./...`、离线全量（events/httpapi/mcp/doc/auth/workflowtpl）全绿。
- **部署与生产冒烟 29/29 PASS**：arm64 无迁移发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpDocMode`，容器 healthy）。经认证 MCP `?toolset=all`：`tools/list` 描述 3 条断言；未知 mode 3 条 → 400；参数错配 17 条（`chunk_*` 4、`before/after` 4、`max_chars` 3、`limit` 4、`include_related` 2）→ 400；真实文档上 `" FULL "` 返回全文、`outline+include_related=true` 正常、`history limit=5` 正常、`section 1..1 max_chars=100` 正常、省略 mode 默认 `outline`、`hit` 仍走到 chunk 查询路径（未命中并非常规 400 校验）；临时脚本已删。
- **未覆盖**：`private_key`/`reveal_vaults` 仍不限制 `history`/`relations`（无副作用）；`document_get(full)` 仍无 `max_chars` 截断；不改页面。
## 65. 2026-12-24 交付记录：内置脚本 MCP 入参对齐严格范围校验

- **背景**：引擎侧 §53/§54/§58 把 `space_list`/`document_list` 的 `limit` 收紧为 1..50、`context_pack` 的 `token_budget` 收紧为 400..8000 后，`engine/scripts/` 里的内置脚本仍发送旧的字面量：`document_list`/`space_list` 传 `limit=200`（另有 1 处 `limit=100`），`context_pack` 传 `token_budget=350`。生产实测这些调用全部被 400 拒绝（`limit must be between 1 and 50` / `token_budget must be between 400 and 8000`）；由于脚本调用点普遍包在 `try/except` 或 `or {}` 里，失败是静默的：整理员按 slug 查旧文档会查不到而走新建分支，`xingyu_context_sync.py` 的简报只剩本地 Overview，Rules/Context/ADRs 全部丢失。
- **实现**：`xingyu_knowledge.py` 6 处 `document_list(limit=200)` 与 1 处 `limit=100` → `50`；`xingyu_curator.py` 1 处 `document_list(limit=200)` → `50`；`xingyu_agent_bootstrap.py` 3 处 `space_list(limit=200)`、2 处 `document_list(limit=200)` → `50`；`xingyu_context_sync.py` `token_budget: 350` → `400`。新增 `engine/scripts/test_xingyu_mcp_arg_limits.py` 静态 AST 守卫（`find_numeric_arg_violations` + `MCPArgLimitGuardTest`）：扫描全部非测试脚本里 `call_fn`/`mcp_call`/`*_mcp_call` 的第 3 参数工具名与第 4 参数字典（支持函数内 `name = {...}` 绑定），按镜像自引擎的 `NUMERIC_ARG_RULES` 校验字面量数值是否越界；含两条合成反例自检（字面量越界、变量字典越界）确保扫描器本身有效。只改脚本与测试，无引擎改动、无迁移、不改页面。
- **验证**：`test_xingyu_mcp_arg_limits` 3/3、`test_xingyu_knowledge` 11/11、`test_xingyu_agent_flow` 10/10 通过（mise Python 3.13.14）。生产只读冒烟 8/8 PASS：`space_list`/`document_list` 传 50 接受、传 200/100 返回 400，`context_pack token_budget=400` 返回完整 pack、350 返回 400；另以真实 PAT 执行一次 `sync_project_brief(room="xingyu", force=True)`（临时目录），产出 509 字符简报并成功带回 `## Rules` / `## Context` / `## ADRs` 三段（修复前只有 `## Overview`）。
- **未覆盖**：`document_list` 无游标分页，单空间文档超过 50 篇时旧 slug 仍可能翻不到（历史上限本就是 20，现为引擎允许的最大值 50）；未改页面。
## 66. 2026-12-24 交付记录：MCP 字符串枚举严格校验（消除静默回落与 DB CHECK 500）

- **背景**：§64 只收紧了 `document_get` 的 `mode`，系统排查其余 MCP 工具枚举参数后发现三类遗漏：`knowledge_search.detail` 未知值静默回落 `auto`；`context_pack.format` 未知值静默返回 JSON；`room_lease.action` 未知值被当作 `acquire` 并真的写入/覆盖租约（危险写放大）。另外 `document_create` 的 `ownership_type`、`relation_create` 的 `relation_type` 没有服务层校验，非法值一路落到 `documents`/`content_relations` 的 CHECK 约束，对外表现为 500 而非 400。
- **实现**：`mcp/knowledge_search.go` `resolveSearchDetail` 改为返回 `(string, error)`，仅接受 `auto`/`brief`/`compact`/`full`（空=auto，大小写/空白归一），在 `handleKnowledgeSearch` 入口校验（先于检索与 `ragSvc` 可用性检查）；`mcp/server.go` `context_pack` 校验 `format ∈ {json, markdown, md}`（空=json），未知值 400，且先于 pack 构建；`mcp/war_room.go` `handleRoomLease` 校验 `action ∈ {acquire, renew, release}`（空=acquire），未知值 400，并把参数解析/校验整体前移到 `appPool` 可用性检查之前（参数错误确定性 400）。`doc/service.go`：`Create` 在 `AuthorizeSpace` 之前校验并归一 `ownership_type`；`CreateRelation` 在 `Get` 之前校验并归一 `relation_type`（REST 与 MCP 共用同一服务层）。三处工具描述补齐“anything else is rejected with 400”契约；`prompts_resources.go` 产品手册不涉及这些具体参数，无需改动。
- **验证**：新增 `mcp/enum_validation_test.go` `TestMCPToolEnumValidation`（未知值 400、合法值与空值进入服务层、既有校验优先级：`top_k`/`query` 先于 `detail`、`token_budget` 先于 `format`、必填字段先于 `room_lease.action`、描述文案断言）；新增 `doc/enum_validation_test.go`（`ownership_type` 4 个非法值、`relation_type` 4 个非法值均 400 且服务零可用时也能确定性返回）。离线测试 `./internal/mcp ./internal/doc ./internal/events ./internal/httpapi ./internal/auth ./internal/workflowtpl` 全绿，`go build ./...`、`go vet ./internal/mcp ./internal/doc` 通过。已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpEnum`，容器 healthy）；生产只读冒烟 8/8 PASS：`knowledge_search detail=bogus` 400 / `detail=full` 正常、`context_pack format=yaml` 400 / `format=markdown` 正常、`room_lease action=delete` 400 / `action=release`（不存在的 key，无副作用）正常、`document_create ownership_type=team` 400（校验先于建库，无文档写入）、`relation_create relation_type=cites` 400。
- **未覆盖**：`document_get` 的 `private_key`/`reveal_vaults` 在 `history`/`relations` 模式仍被接受（无副作用，未收紧）；`publication_preview`/`publication_apply` 的 `visibility` 等自由字符串参数未系统排查；未改页面。
## 67. 2026-12-24 交付记录：发布可见性 visibility 严格校验（消除静默回显与 DB CHECK 500）

- **背景**：§66 收紧了其余 MCP 字符串枚举后，继续排查自由字符串参数发现发布链路遗漏：`publication_preview` 对任意 `visibility` 静默回显（预览看似通过）；`publication_apply(action=publish)` 与 REST `POST /api/v1/publications/publish` 直接把未知值写进 `publications` 行，撞上 `visibility IN ('public','unlisted','members_only','password')` 的 CHECK 约束，对外表现为 500 而非 400。
- **实现**：`pub/service.go` 新增导出 `NormalizeVisibility(v string) (string, error)`（trim + lower，空值=`public`，仅接受 `public`/`unlisted`/`members_only`/`password`，否则 400 `visibility must be one of public, unlisted, members_only, password`）；`Preview` 与 `Publish` 入口第一步即归一校验（先于任何 DB 访问与授权），`Preview` 回显归一后的值。`mcp/server.go` `publication.publish` 在 `json.Unmarshal` 之后、安全扫描与 `docSvc.Get` 之前调用 `pub.NormalizeVisibility` 并写回归一值（参数错误确定性 400）；`publication_preview`/`publication_apply` 工具描述补充 visibility 枚举与 400 契约；`prompts_resources.go` 产品手册 Publish 条目补充同样说明。
- **验证**：新增 `pub/visibility_test.go` `TestPublicationVisibilityValidation`（归一规则、5 个非法值、`Preview`/`Publish` 在零值 `Service` 上对非法值返回 400 且不触库）；`mcp/enum_validation_test.go` 追加 `publication_preview`/`publication_apply` 非法 visibility 400 用例与描述文案断言。离线测试 `./internal/mcp ./internal/pub ./internal/events ./internal/httpapi ./internal/doc ./internal/auth ./internal/workflowtpl` 全绿，`go build ./...`、`go vet ./internal/pub ./internal/mcp` 通过。已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-pubVis`，容器 healthy）；生产只读冒烟 6/6 PASS：REST publish `visibility=private`→400、`unlisted`→通过校验落入 404 文档不存在；MCP `publication_preview draft`→400、`publication_apply team`→400、`Members_Only`→通过校验落入 404；`tools/list` 描述含契约。
- **未覆盖**：预览/发布的 `slug`/`canonical_url`/`authors` 等其余字段无额外枚举校验；未改页面。
## 68. 2026-12-24 交付记录：REST 模板列表 `limit`/`offset` 严格校验（与 MCP `template_list` 对齐）

- **背景**：§53 收紧了 MCP `template_list` 的 `limit`（1..100 默认 50）与 `offset`（>= 0），但 REST `GET /api/v1/workflow-templates` 仍走 `workflowtpl.ClampInt` 静默夹取：`limit=0/101/abc` 被静默改成默认或边界值、`offset=-1` 变成 0、`offset` 上限被硬夹为 1<<20，客户端无法发现自己的分页参数写错，也与 MCP 口径不一致。
- **实现**：`httpapi/templates.go` `listTemplates` 改用 `parseBoundedLimit(q.Get("limit"), 50, 100)`（越界/非整数 400 `limit must be between 1 and 100`），新增 `templateParseOffset`（trim 后空=0，必须是 >= 0 的十进制整数，否则 400 `offset must be greater than or equal to 0`），删除不再使用的 `templateClampInt` 包装（`workflowtpl.ClampInt` 保留给其它调用面）；`mcp/workflow_templates.go` 工具描述、`httpapi/openapi.go` 与 `prompts_resources.go` 产品手册模板条目补充“越界 400”契约。
- **验证**：`httpapi/templates_test.go` 追加用例：`limit=0/101/-3/abc`、`offset=-1/abc` 全部 400 且文案精确匹配；`limit=1`、`limit=100`、`offset=0` 与带空白值仍 200。离线测试 `./internal/httpapi ./internal/mcp ./internal/pub ./internal/events ./internal/doc ./internal/auth ./internal/workflowtpl` 全绿，`go build ./...`、`go vet ./internal/httpapi ./internal/mcp` 通过。已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-tplLimit`，容器 healthy）；生产冒烟 9/9 PASS：REST `limit=0/101/abc`、`offset=-1/abc`→400，`limit=1`、`limit=100&offset=0`→200 含 `limit` 字段，MCP `template_list limit=101`→400，`tools/list` 描述含契约。
- **未覆盖**：REST 模板列表仍会先取最多 500 条自定义模板再在内存分页（保持原状）；未改页面。
## 69. 2026-12-24 交付记录：MCP `room_read` / `conversation_read` / `conversation_search` 的 `max_body_chars` 严格校验

- **背景**：§57–§64 已把 MCP 检索/文档读取类数值参数改为严格校验，但会话与作战室读取侧的 `max_body_chars` 仍静默夹取：`room_read` 与 `conversation_search` 把 `<=0` 改成 480、`>4000` 改成 4000，`conversation_read` 原样转发；客户端传 `max_body_chars: 0` 或 `99999` 时得到默认/边界结果而不报错，与其余数值参数口径不一致。
- **实现**：`mcp/war_room.go` `handleRoomRead` 的 `max_body_chars` 改为 `*int`，在 `limit` 校验之后、`appPool==nil` 判断之前调用 `parseMCPRange("max_body_chars", in.MaxBodyChars, 480, 1, 4000)`，越界/非整数 400 `max_body_chars must be between 1 and 4000`，删除原夹取分支；`mcp/conversations.go` `handleConversationRead` 同样在 `resolveConversationRoom` 之前校验并把校验后的值转发给 `handleRoomRead`；`mcp/conversation_search.go` 改为 `*int` + `parseMCPRange`，先校验显式值，再在 `full=true` 时置 0 取消截断（`full=true` 下显式非法值同样 400）。`room_read`/`conversation_read`/`conversation_search` 工具描述、`prompts_resources.go` 产品手册对应条目补充 1..4000 契约。
- **验证**：`mcp/limits_tools_test.go` 新增 `TestRoomAndSearchMaxBodyCharsValidation`：三种工具对 `0`/负数/`4001`（含 `full=true` 组合）返回 400 且文案精确匹配；`room_read` 合法值（省略/1/4000）返回空页，`conversation_search` 合法值通过校验走到 DB 不可用分支；断言三条工具描述与产品手册含契约文案。离线 7 包（mcp/pub/events/httpapi/doc/auth/workflowtpl）全绿，`go build ./...`、`go vet ./internal/mcp` 通过。已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-maxBodyChars`，容器 healthy）；生产冒烟 10/10 PASS：`room_read` `max_body_chars=0/4001`→400、`4000` 正常，`conversation_read` `-1`→400、`480` 通过参数校验，`conversation_search` `-1`→400、`4000` 通过参数校验，`tools/list` 三条描述均含 `max_body_chars` 契约。
- **未覆盖**：REST 侧无 `max_body_chars` 参数；未改页面。`room_read` 在 `full=true` 时仍忽略合法 `max_body_chars`（语义为不截断）。
## 70. 2026-12-24 交付记录：MCP `document_get(mode=hit)` 选择器互斥与必填严格校验

- **背景**：`document_get(mode=hit)` 同时接受 `chunk_id` 和 `chunk_ids` 两个选择器，但此前存在三处静默容错：两者同时传入时静默忽略 `chunk_id` 只读批量；显式 `mode=hit` 但两者都没传时，单条路径把空串送进 uuid 解析返回误导性 `chunk_id must be a valid uuid`，批量空数组则返回空结果；`chunk_ids` 中的空字符串被 `readDocumentHits` 静默跳过。调用方写错参数无法察觉，与 §62–§64 的严格口径不一致。
- **实现**：`mcp/server.go` `document.get` 的 `mode == "hit"` 分支在 `before`/`after`/`max_chars` 范围和 `chunk_ids` 10 项上限校验之后、读取之前新增：`chunk_id` 与 `chunk_ids` 同时提供 → 400 `chunk_id and chunk_ids cannot be used together`；`chunk_ids` 含空项（含纯空白）→ 400 `chunk_ids must not contain empty items`；两者都未提供（`chunk_id` 为空/空白且无 `chunk_ids`）→ 400 `mode=hit requires chunk_id or chunk_ids`。既有范围/上限错误优先级不变。`document_get` 工具描述与 `prompts_resources.go` 产品手册补充互斥、必填与空项契约。
- **验证**：`mcp/limits_tools_test.go` 新增 `TestDocumentGetHitSelectorValidation`：覆盖互斥（显式与推断 mode）、缺选择器（空对象/仅 document_id/空白 chunk_id/空数组）、空项（空串/空白/混合）、优先级（`before` 范围与 10 项上限仍先报错）、合法单条到达 DB-unavailable 分支、合法批量返回容器，以及工具描述与产品手册断言。离线 7 包全绿，`go build ./...`、`go vet ./internal/mcp` 通过。已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-hitSelector`，容器 healthy）；生产冒烟 9/9 PASS（互斥、缺选择器、空项、优先级、合法单条/批量、`tools/list` 描述）。
- **未覆盖**：未改页面；未改 REST。
## 71. 2026-12-24 交付记录：会话列表与消息搜索 `q` 长度统一严格校验（200 字符，REST + MCP）

- **背景**：同一关键词过滤 `q` 在四处口径不一：REST 会话内搜索与外层搜索（`searchConversationMessages`/`searchAllConversationMessages`）和 MCP `conversation_search` 会把超过 200 个字符的 `q` 静默截取前 200 字符再查询，调用方拿到的是另一个查询的结果却无法察觉；REST `GET /conversations?q=` 与 MCP `conversation_list` 则完全不限长直接进 SQL。
- **实现**：`httpapi/conversations.go` 新增 `conversationQueryMaxRunes = 200` 与 `trimConversationQuery(raw)`（trim 后按 `utf8.RuneCountInString` 计长，超限返回 400 `q must be at most 200 characters`），替换两处消息搜索的截断逻辑，并在 `listConversations` 的 `q` 解析处调用；`mcp/conversation_search.go` 把超长 `q` 的截断改为 400（同一文案）；`mcp/conversation_list.go` 新增 `conversationQueryMaxRunes` 并在 `parseConversationListArgs` 校验 `q`。空白 `q` 语义不变（搜索端 `q is required`，列表端无过滤）。`conversation_search`/`conversation_list` 工具描述、`httpapi/openapi.go` 三条摘要、`prompts_resources.go` 产品手册补充 200 字符契约。
- **验证**：`mcp/limits_tools_test.go` 新增 `TestConversationQueryMaxRunesValidation`（MCP 两工具 201 字符/多字节/带空白 400、200 字符多字节通过校验、空白 `q` 仍 required、`parseConversationListArgs` 边界、工具描述与手册断言）；新增 `httpapi/conversations_query_test.go` 的 `TestTrimConversationQuery`（trim、空白、200/201 多字节、`*domain.AppError` 400 文案）与 `TestListConversationsRejectsOverlongQuery`（nil Router 下 handler 先返回 400，证明校验早于 DB）。同步更新 `conversations_limit_test.go` 的 OpenAPI 摘要断言。离线 7 包全绿，`go vet`、`go build ./...` 通过。已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-qMaxRunes`，容器 healthy）；生产冒烟 11/11 PASS：REST 列表/全局搜索超长 `q`→400、200 字符→200、空白→`q is required`；MCP 两工具超长→400、200 字符通过、`tools/list` 描述已更新。
- **未覆盖**：未改页面；未改其他模糊查询参数（`from_agent`、`project_id` 等非 `q` 过滤保持不变）。
## 72. 2026-12-24 交付记录：`document_get` 密钥参数模式归属 + 文档服务空保护

- **背景**：`document_get` 的 `private_key`/`reveal_vaults` 在 `mode=history` 与 `mode=relations` 下被接受但完全忽略，和 §64 确立的「每个可选参数只在用它的模式里接受，否则 400」不一致（调用方误以为换了私钥/解密了密码库块）；同时 `mode=relations`、`outline`、`section`、`full` 在文档服务为 nil 时直接解引用 `s.docSvc` 会 panic（`mode=history` 已有 503 保护）。
- **实现**：`mcp/server.go` 在 `include_related` 归属校验之后新增：`history`/`relations` 且 `strings.TrimSpace(in.PrivateKey) != ""` 或 `in.RevealVaults != nil` → 400 `private_key and reveal_vaults are only valid with mode=hit, mode=section, mode=outline, or mode=full`（早于文档解析与 DB 访问；空白私钥视为未提供）；`mcp/compact.go` 的 `resolveDocByAnyID` 在 `document_id is required` 校验之后加 `s.docSvc == nil` → 503 `document service unavailable`，覆盖所有非 history 读取模式。`document_get` 工具描述与 `prompts_resources.go` 产品手册补 `private_key/reveal_vaults only with hit, section, outline, or full (otherwise 400)`。
- **验证**：`mcp/limits_tools_test.go` 新增 `TestDocumentGetKeyArgumentScopingAndNilServiceGuard`（history+private_key、history+reveal_vaults true/false、relations+private_key、relations+reveal_vaults、relations+private_key 无 document_id 全部 400；history+空白私钥、relations 无密钥通过校验；outline/section/full 带密钥与不带密钥、relations 在 nil 服务下均 503；缺 document_id 仍优先报 `document_id is required`；工具描述与手册断言）。离线 7 包全绿，`go vet`、`go build ./...` 通过。已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-keyScope`，容器 healthy）；生产冒烟 9/9 PASS：history+private_key→400、relations+reveal_vaults(true/false)→400、history+空白私钥 200、relations 无密钥 200、outline+private_key 200、full+reveal_vaults 200、`tools/list` 描述已更新、工具数仍 43。
- **未覆盖**：未改页面；`mode=full` 无截断上限、其余查询参数长度上限等候选仍留在后续轮次评估。
## 73. 2026-12-24 交付记录：REST 记忆检索与文档版本历史 `limit` 严格校验（+ 记忆过滤参数对齐 MCP）

- **背景**：`GET /api/v1/memories` 在 handler 里写死 `Limit: 50`，而 `memory.Service.Recall` 对 `<=0` 或 `>30` 静默重置为 20——REST 实际永远最多返回 20 条，`limit` 参数完全无法被调用方控制；`GET /api/v1/documents/{id}/versions` 写死 `50`，`doc.Service.ListHistory` 对越界值静默重置 20；两处与 MCP（`memory_recall` limit 1..30 默认 20、`document_get(mode=history)`/`document_history` limit 1..50 严格）口径不一致。
- **实现**：新文件 `httpapi/memory_versions.go` 承载两个 handler 方法（`listMemories`、`listDocumentVersions`），`router_v2.go` 注册改为 `r.withAuth(r.listMemories)` / `r.withAuth(r.listDocumentVersions)`。`parseMemoryRecallQuery` 用 `parseBoundedLimit(q.Get("limit"), 20, 30)` 严格校验（超限/非整数 400 `limit must be between 1 and 30`），并把 `q`、`scope_type`（trim）、`epistemic_filter`（trim）填入 `memory.RecallInput`，对齐 MCP `memory_recall` 入参。`listDocumentVersions` 先校验文档 UUID（`invalid document id` 优先），再 `parseBoundedLimit(q.Get("limit"), 50, 50)`（400 `limit must be between 1 and 50`），缺省 50 保持既有默认返回量，不改变现有调用方（site writing 页面不带参数）行为。`httpapi/openapi.go` 两条摘要更新。
- **验证**：新文件 `httpapi/memory_versions_test.go`：`TestParseMemoryRecallQuery`（空查询默认 20；`q="  deploy  "` 原样保留、`scope_type`/`epistemic_filter` trim、limit=5；1/30/带空白 30 通过；0/-1/31/abc/1.5 → 400 `limit must be between 1 and 30`）、`TestListMemoriesRejectsInvalidLimit`（nil Router 下 0/31/abc 直接 400，证明校验早于 DB）、`TestListDocumentVersionsRejectsInvalidLimit`（nil Router 下 0/-5/51/abc/2.5 → 400 `limit must be between 1 and 50`；非法 UUID 优先报 `invalid document id`）、`TestMemoryAndVersionsOpenAPISummaries`。离线 7 包全绿，`go vet`、`go build ./...` 通过。已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-memLimit`，容器 healthy）；生产冒烟 13/13 PASS：memories limit=0/31/abc→400、limit=5→200 ≤5、缺省→200 ≤20、带 `q/scope_type/epistemic_filter`→200；versions limit=0/51/abc→400、limit=2/1→200 ≤2/≤1、缺省→200、非法 ID→400 `invalid document id`。
- **未覆盖**：未改页面；`doc.Service.ListHistory`/`memory.Service.Recall` 内部的兜底夹取保留为最后防线（不再由 REST 触发）；`document_list` 游标分页、其他模糊查询参数长度上限等仍在候选。
## 74. 2026-12-24 交付记录：文档列表 REST 接口 `limit` 严格校验 + MCP `proposal_list`/`conflict_list` 带 `document_id` 时遵守 `limit`

- **背景**：`GET /api/v1/spaces/{id}/documents` 写死 50 传给 `doc.Service.ListBySpace`（越界值被静默重置 50）；`GET /api/v1/documents/{id}/proposals` 与 `GET /api/v1/documents/{id}/conflicts` 调用无 limit 参数的 `doc.Service.ListProposals`/`ListConflicts`，SQL 里写死 `LIMIT 50`。同时 MCP 内部工具 `proposal_list`/`conflict_list` 虽用 `parseMCPLimit(in.Limit, 20, 50)` 严格校验 `limit`，但在带 `document_id` 的分支把 `limit` 丢掉（`knowledge_health(view='proposals'|'conflicts', document_id=..., limit=...)` 转发的 1..30 限制实际不生效）。
- **实现**：`doc/rest_helpers.go`：`ListProposals(ctx, pc, docID, limit int)`、`ListConflicts(ctx, pc, docID, limit int)` 增加 `limit` 参数并改用 `LIMIT $2`，新增 `docListLimit(limit)` 作为兜底（1..50 原样使用，越界回退 50）。新文件 `httpapi/document_lists.go` 承载 `listSpaceDocuments`（1..100 默认 50）、`listDocumentProposals`（1..50 默认 50）、`listDocumentConflicts`（1..50 默认 50），均先校验路径 UUID 再 `parseBoundedLimit`，`router_v2.go` 三处内联闭包改为方法引用。`mcp/server.go` 的 `conflict_list`/`proposal_list` 带 `document_id` 分支改为传 `limit`。`httpapi/openapi.go` 三条摘要同步；`mcp/prompts_resources.go` 产品手册补充“limit 无论是否带 document_id 都生效”。
- **验证**：新文件 `httpapi/document_lists_test.go`：`TestListSpaceDocumentsRejectsInvalidLimit`（nil Router 0/-1/101/abc/2.5 → 400 `limit must be between 1 and 100`；非法 ID 优先 `invalid space id`）、`TestListDocumentProposalsAndConflictsRejectInvalidLimit`（0/-5/51/abc/2.5 → 400 `limit must be between 1 and 50`，非法 ID 优先）、`TestDocumentListOpenAPISummaries`。新文件 `doc/rest_helpers_limit_test.go`：`TestDocListLimit`（1/2/25/50 原样，0/-5/51 回退 50）。`mcp/limits_tools_test.go` 增补产品手册断言。离线 7 包全绿，`go vet`、`go build ./...` 通过。已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-docListLimit`，容器 healthy）；生产冒烟 26/26 PASS（spaces docs 0/-1/101/abc→400、limit=1→200 ≤1、缺省→200、非法 ID；proposals/conflicts 0/-5/51/abc→400、limit=2→200 ≤2、缺省→200、非法 ID；tools/list 43；MCP knowledge_health proposals limit=0→400、proposals/conflicts 带 document_id limit=5→200、limit=31→400）。
- **未覆盖**：未改页面；`doc.Service.ListBySpace`/`ListOpenProposals`/`ListOpenConflicts` 的兜底夹取保留；`relation.list` 缺 `docSvc == nil` 保护、其他查询参数长度上限仍在候选。
## 75. 2026-12-24 交付记录：REST `/memories` 与 MCP `memory_recall` 支持并严格校验 `scope_id`（UUID）

- **背景**：`memory.RecallInput` 已有 `ScopeID *uuid.UUID` 且 `Recall` 的 SQL 用 `($3::uuid IS NULL OR scope_id = $3)` 过滤，但 REST `GET /api/v1/memories` 从不读取 `scope_id` 查询参数，MCP `memory_recall` 的 schema/描述里也没有 `scope_id`；MCP 运行时直接 `json.Unmarshal` 进 `RecallInput` 且忽略错误，非法或非字符串的 `scope_id` 会被静默丢弃成“不过滤”。
- **实现**：`httpapi/memory_versions.go` 的 `parseMemoryRecallQuery` 在 `limit` 校验之后解析 `scope_id`（trim 后为空视为未提供；`uuid.Parse` 失败 400 `scope_id must be a valid uuid`），写入 `RecallInput.ScopeID`。`mcp/server.go`：`memory_recall` 工具描述改为 `optional scope_type/scope_id/epistemic_filter`，InputSchema 增加 `"scope_id": str`；`memory.recall` 分支在 `limit` 校验后用 `json.RawMessage` 单独解析 `scope_id`：`null`/空白视为不过滤，非字符串（数字/布尔）或非法 UUID 返回 400 `scope_id must be a valid uuid`（早于 nil 服务检查）。`httpapi/openapi.go` `/api/v1/memories` 摘要更新为 `Recall memories (limit 1..30, default 20; q/scope_type/scope_id/epistemic_filter mirror memory_recall)`。
- **验证**：`httpapi/memory_versions_test.go`：`TestParseMemoryRecallQuery` 增加 `scope_id` 用例（合法 UUID 带空白透传、空/空白为 nil、`not-a-uuid`/`123`/末位 g 非法 → 400 `scope_id must be a valid uuid`）；`TestListMemoriesRejectsInvalidLimit` 增加 REST 层 `scope_id` 400 断言；OpenAPI 摘要期望同步。`mcp/limits_tools_test.go` 新增 `TestMemoryRecallScopeIDValidation`（非法字符串/`123`/`true`/含空格 400；`limit=0` 优先；`{}`/空/空白/`null`/合法 UUID/带空白合法 UUID → 触及 `memory service unavailable`；schema 含 `scope_id` 且描述含契约）。离线 7 包全绿，`go vet`、`go build ./...` 通过。已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-scopeID`，容器 healthy）；生产冒烟 18/18 PASS（REST 非法 3 例→400、limit 优先、合法/空白→200；tools/list 43 且 `memory_recall` schema/描述含 `scope_id`；MCP 4 类非法→400、limit 优先、合法 4 组→200）。
- **未覆盖**：未改页面；`scope_type`/`epistemic_filter` 的取值枚举未加严格白名单（保持透传给 SQL 语义）；`relation.list` 缺 `docSvc == nil` 保护、其他查询参数长度上限仍在候选。
## 76. 2026-12-24 交付记录：记忆召回 `scope_type` / `epistemic_filter` 封闭枚举严格校验（REST + MCP + 服务层）

- **背景**：`scope_type`（`user|workspace|space|task`，DB CHECK 约束）与 `epistemic_filter`（`confirmed_only|all`）在 §73/§75 只是透传：未知 `scope_type` 静默匹配 0 行返回空列表，未知 `epistemic_filter` 静默等同 `all`，调用方打错字没有任何反馈。
- **实现**：`httpapi/memory_versions.go` `parseMemoryRecallQuery` 在 `limit`、`scope_id` 校验之后 trim 并校验两个枚举（空白视为未提供，非法值返回 400 `scope_type must be one of user, workspace, space, task` / `epistemic_filter must be one of confirmed_only, all`）。`mcp/limits.go` 新增 `parseMCPEnumArg(name, raw, allowed...)`（`null`/缺失/空白 → 空；非字符串或不在白名单 → 400 `<name> must be one of ...`）；`mcp/server.go` `memory.recall` 分支在 `scope_id` 解析后用 `json.RawMessage` 严格解析 `scope_type`、`epistemic_filter`（忽略式反序列化此前会把非字符串悄悄当空），再走 `memSvc == nil` 503 守卫；工具描述写明两枚举与 400 契约（保留 `scope_type/scope_id/epistemic_filter`、`limit is 1..30 (default 20)` 子串）。`memory/service.go` `Recall` 入口加同样枚举校验作为内部调用防线。`httpapi/openapi.go` `/api/v1/memories` 摘要更新为 `Recall memories (limit 1..30, default 20; q passthrough, scope_type user|workspace|space|task, scope_id uuid, epistemic_filter confirmed_only|all strictly validated like memory_recall)`。
- **验证**：`httpapi/memory_versions_test.go`：`TestParseMemoryRecallQuery` 增加合法/空白/大小写敏感/非法值用例与四级优先级（limit → scope_id → scope_type → epistemic_filter）断言；`TestListMemoriesRejectsInvalidLimit` 增加 REST 层两枚举 400；OpenAPI 摘要期望同步。`mcp/limits_tools_test.go` 新增 `TestMemoryRecallEnumValidation`（scope_type `org`/`tenant`/`project`/`WORKSPACE`/123/true/数组 → 400；epistemic_filter `confirmed`/`inferred`/`ALL`/1/false → 400；优先级；空白/null/全部合法值触及 `memory service unavailable`；描述契约断言）。离线 7 包 + memory 全绿，`go vet`（httpapi/doc/mcp/memory）、`go build ./...` 通过。已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-memEnum`，容器 `Up (healthy)`）；生产冒烟 36/36 PASS（REST 8 项 400/优先级 + 10 项合法 200；MCP 8 项 400/优先级 + 8 项合法返回 memories；tools/list 43 且描述含枚举契约）。
- **未覆盖**：未改页面；`memory_remember` 的 `scope_type`/`memory_type` 仍走 DB CHECK 报错；`relation.list` 与 `document_get(mode=relations)` 的 `docSvc == nil` 保护、`q` 长度上限仍在候选。
## 77. 2026-12-24 交付记录：记忆写入 `memory_type` / `scope_type` / `source_type` 封闭枚举严格校验 + 内置脚本对齐

- **背景**：`POST /api/v1/memories` 与 MCP `memory_remember` 将 `memory.RememberInput` 直接交给服务层写库，`memory_type`/`scope_type`/`source_type` 只靠 `agent_memories` CHECK 约束兜底（违例表现为 500）。内置脚本 `engine/scripts/xingyu_knowledge.py` 的 `record_daily_entry` 一直发送 `scope_type="project"`、`memory_type="decision"|"rule"`，每次都撞 CHECK 并被 `except Exception: pass` 静默吞掉，`memory_recorded` 永远为 false（与 §65 同类的静默降级）。另外 MCP `memory.remember` 分支缺 `memSvc == nil` 守卫（无服务时 panic）。
- **实现**：`memory/service.go` 新增导出函数 `ValidateRememberInput`：空值补默认（`semantic`/`user`/`agent_inferred`），三字段 trim 后白名单校验，非法返回 400 `memory_type must be one of episodic, semantic, procedural, contextual` / `scope_type must be one of user, workspace, space, task` / `source_type must be one of user_explicit, agent_inferred, document_extract, task_event`；`Remember` 入口首先调用（早于 canonical_key 缺失检查与连库）。`mcp/server.go` `memory.remember` 在 `json.Unmarshal` 后调用 `memory.ValidateRememberInput`，再走 `s.memSvc == nil` 503 守卫；`memory_remember` 工具描述写明三个枚举、默认值与 400 契约，InputSchema 增加 `scope_id`、`source_type`。REST `POST /memories` 复用服务层校验无需改动。`scripts/xingyu_knowledge.py`：`scope_type="space"` + `scope_id=log_space_id`、`memory_type="semantic" if adr else "procedural"`、`source_type="document_extract"`。
- **测试**：新文件 `memory/remember_validation_test.go`（默认值/trim/全部合法值/全部非法值与大小写敏感、空白的 400 文案；`Remember` 在 nil pool 下对非法枚举先报 400 证明早于连库；enum 优先于缺失 canonical_key）。`mcp/limits_tools_test.go` 新增 `TestMemoryRememberEnumValidation`（三类非法值与非字符串 400、优先级、合法/默认/trim 值触及 `memory service unavailable`、描述与 schema 断言）。`scripts/test_xingyu_mcp_arg_limits.py` 新增 `ENUM_ARG_RULES` 与 `find_enum_arg_violations`（含三元分支扫描）并纳入全脚本守卫；`scripts/test_xingyu_knowledge.py` 新增 `TestDailyEntryMemoryRememberPayload`（ADR/规则两分支的 `memory_type`/`scope_type`/`scope_id`/`source_type` 断言且 `memory_recorded=True`）。Go 8 包（含 memory）全绿，`go vet`（httpapi/doc/mcp/memory）、`go build ./...` 通过；Python 18 tests OK。已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-memRememberEnum`，容器 `Up (healthy)`）；生产冒烟 21/21 PASS（REST 5 项 400 + 2 项优先级 + 合法 trim 201；MCP 6 项 400 + 2 项优先级 + 合法/默认均入库返回 memory_id；tools/list 43 且描述/schema 含契约）。落库三行经 SQL 验证为 `space|procedural|document_extract`、`space|semantic|document_extract`、`user|semantic|agent_inferred`，已按前缀清理（3 条记忆 + 3 条审计事件，残留 0）。
- **未覆盖**：未改页面；`memory_remember` 的 `idempotency_key` 仍未参与去重（`source_ref` 透传）；`relation.list` 内部 case 的 nil 守卫、`document_get(mode=full)` 截断上限仍在候选。
## 78. 2026-12-24 交付记录：记忆召回与模板列表关键词过滤 `q`/`query` 统一 200 字符上限

- **背景**：§71 给会话列表/消息搜索的 `q` 加了 200 字符上限，但 `GET /api/v1/memories?q=`、MCP `memory_recall.query`、`GET /api/v1/workflow-templates?q=`、MCP `template_list.q` 仍然是无上限透传的自由文本：超长 payload 会直接进入 SQL `ILIKE` 模式或内存过滤；MCP 侧 `_ = json.Unmarshal(raw, &in)` 会把非字符串值静默丢弃当作未提供。
- **实现**：`httpapi/memory_versions.go` `parseMemoryRecallQuery` 在 `epistemic_filter` 之后校验 `q`（trim 后 `utf8.RuneCountInString` > 200 → 400 `q must be at most 200 characters`，保留原始值转发）；`httpapi/templates.go` 新增 `templateParseListQuery`（同规则，`listTemplates` 在 `scope→limit→offset` 之后校验并把 trim 后的值交给 `workflowtpl.Filter`）；`mcp/limits.go` 新增 `parseMCPStringArg(name, raw)`（null/缺失→空，非字符串→400 `<name> must be a string`）与 `parseMCPBoundedText(name, value, maxRunes)`（trim 后按 rune 上限，超长→400 `<name> must be at most <max> characters`），并定义 `memoryRecallQueryMaxRunes = 200`；`mcp/server.go` `memory.recall` 在枚举校验之后严格解析 `query` 并写回 `in.Query`（早于 `memSvc == nil` 503 守卫）；`mcp/workflow_templates.go` `templateListQueryMaxRunes = 200`，`handleTemplateList` 在 `scope→limit→offset` 之后严格解析并 trim `q`；`memory_recall`/`template_list` 工具描述、`httpapi/openapi.go` 两条摘要与 `mcp/prompts_resources.go` 产品手册（新增 Memory 条目，Templates 条目补 `q` 契约）同步更新。
- **测试**：`httpapi/memory_versions_test.go`（q 200/201 rune 多字节与带空白、优先级 `epistemic_filter` 先于 `q`、OpenAPI 摘要期望更新）；`httpapi/templates_test.go`（`q=201` ASCII/多字节 400、`limit`/`offset` 优先级、`q=200` 多字节 200、既有 `q=评审` 匹配不回归）；`mcp/limits_tools_test.go` 新增 `TestMemoryRecallQueryAndTemplateListQValidation`（两个工具的非字符串/超长/带空白/多字节/边界 200、全部优先级链、合法值到达 nil 服务守卫或官方目录、工具描述断言）。Go 8 包全绿，`go vet`（httpapi/doc/mcp/memory）逐包通过，`go build ./...` 通过。
- **部署与冒烟**：已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-qMax200`，容器 `Up (healthy)`）；生产冒烟 26/26 PASS（REST `/memories` 5 项 + REST 模板 6 项 + MCP `memory_recall` 6 项 + MCP `template_list` 6 项 + tools/list 43 与两处描述断言），全部为只读查询，未写入生产数据。
- **未覆盖**：未改页面；模板列表 `category` 仍为自由过滤串；`/conversations` 的 `from_agent` 等其余查询参数长度上限、`document_get(mode=full)` 截断、`relation.list` 内部 nil 守卫仍在候选。
## 79. 2026-12-24 交付记录：会话查询的 agent handle 过滤参数（for_agent/from_agent）REST 与 MCP 统一严格校验

- **背景**：`parseConversationSearchSender` 仅做 trim/去 `@`/小写，`from_agent`（`/conversations/{id}/messages/search`、`/conversations/messages/search`）与任务列表 `GET /conversations/{id}/tasks?for_agent=` 的任意超长/含空白值都会直接进入 SQL；MCP `conversation_search` 的 `for_agent`/`from_agent`、`conversation_list.for_agent`、`conversation_task.for_agent` 同样无长度/空白校验，且 `conversation_task` 在 DB 守卫之后才解析。
- **实现**：`httpapi/conversations.go` 新增 `conversationAgentHandleMaxBytes = 64` 与 `parseConversationAgentHandle(param, raw)`（trim、去单个前导 `@`、小写；省略/纯空白=不过滤；去 `@` 后为空、>64 字节或含空白 → 400 `<param> must be an agent handle`），`parseConversationForAgent` 与 `parseConversationSearchSender` 都委托它；两个搜索 handler 解析 `from_agent` 出错即 400，`listConversationTasks` 改回严格 `parseConversationForAgent`。`mcp/limits.go` 新增 `mcpAgentHandleMaxBytes = 64` 与 `parseMCPAgentHandle(param, raw)`；`mcp/conversation_search.go` 用其校验 `for_agent`（先）与 `from_agent`；`mcp/conversation_list.go` 在 `parseConversationListArgs` 中校验 `for_agent`；`mcp/conversation_task.go` 在校验后、DB 守卫前解析 `for_agent`。`conversation_search`/`conversation_list`/`conversation_task` 工具描述、`httpapi/openapi.go` 三条摘要（`/messages/search`、`/messages/search` 跨会话、`/tasks`）与 `mcp/prompts_resources.go` 产品手册同步记录契约。
- **测试**：`httpapi/conversations_search_kind_test.go` 重写 `TestParseConversationSearchSender`（64 字节边界、纯空白、裸 `@`、空白/超长、`for_agent` 参数名）；`httpapi/conversations_query_test.go` 新增 `TestConversationAgentHandleRejectsBadQueries`（nil Router 下 4 条查询在 DB 之前 400）；`httpapi/conversations_limit_test.go` OpenAPI 摘要期望更新；`mcp/agent_handle_test.go` 新增 `TestParseMCPAgentHandle` 与 `TestConversationAgentHandleValidation`（三工具非法/边界/优先级、工具描述与手册断言）。Go 8 包全绿，`go vet`（httpapi/mcp/doc/memory）逐包通过，`go build ./...` 通过。
- **部署与冒烟**：已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-agentHandle`，容器 `Up (healthy)`）；生产冒烟 29/29 PASS（REST 11 项 + MCP 14 项 + tools/list 43 与三处描述断言 4 项），全部为只读查询，未写入生产数据。（有效 handle 的 tasks 冒烟使用不存在的会话 uuid 验证“通过校验后返回 404 conversation not found”。）
- **未覆盖**：未改页面；`conversation_manage` 等写工具的 `from_agent` 身份参数仍保持原有解析方式；`for_agent` 在 `room_read`/`conversation_read` 中的解析不在本次范围。
## 80. 2026-12-24 交付记录：MCP 读写工具的 agent handle 参数（for_agent/claim_for/from_agent）严格校验

- **背景**：§79 只覆盖了 `conversation_search`/`conversation_list`/`conversation_task` 的 handle 过滤参数；`room_read` 的 `for_agent`/`claim_for` 仅 trim+去 `@`，`conversation_read` 的 `for_agent` 仅 trim+去 `@`+小写，`room_post`/`conversation_send` 的 `from_agent` 仅 TrimSpace（且 "@Claude" 会原样入库），`conversation_manage` 的 `from_agent` 经 `conversationCallerAgentHandle` 无长度/空白校验；`handleRoomPost` 的 nil 池守卫在解析入参之前，非法参数在无 DB 时返回 503 而非 400。
- **实现**：`mcp/war_room.go` `handleRoomPost` 用 `parseMCPAgentHandle("from_agent", in.FromAgent)` 校验并小写规范化（空仍默认 `agent`），把 `s.appPool == nil` 守卫移到 kind 校验之后；`handleRoomRead` 在校验 limit→max_body_chars 之后、nil 池守卫之前校验 `for_agent` 与 `claim_for`；`mcp/conversations.go` `handleConversationRead` 在 `resolveConversationRoom`（可能访问 DB）之前校验 `for_agent`；`mcp/conversation_manage.go` 在 action 白名单校验后立即校验 `from_agent` 并复用规范化结果（`edit_message` 仍要求非空）。`room_read`/`room_post`/`conversation_read`/`conversation_send` 工具描述、`conversation_manage` 描述与 `mcp/prompts_resources.go` 产品手册同步记录。REST 侧 §79 已覆盖，无改动。
- **测试**：新增 `mcp/agent_handle_tools_test.go`：`TestReadWriteAgentHandleValidation`（18 条非法参数均为 400 指定消息；`room_read`/`conversation_read` 合法 handle 走 nil 池读取路径；`room_post`/`conversation_send`/`conversation_manage` 合法 handle 到达 `db unavailable`；`room_read` `for_agent=@Claude` reader 为 `agent:claude`）与 `TestReadWriteAgentHandleDescriptions`（5 个工具描述 + 手册 3 处断言）。Go 8 包全绿，`go vet`（httpapi/mcp/doc/memory）逐包通过，`go build ./...` 通过。
- **部署与冒烟**：已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-rwHandle`，容器 `Up (healthy)`）；生产冒烟 32/32 PASS（18 条非法参数 400 断言 + 6 条合法只读调用 + tools/list 43 与 5 处描述 6 项 + REST/MCP 基线 2 项），全部只读未写生产数据，生产计数基线保持 `0|0|0|228|456|3|0|0|0|110`。
- **未覆盖**：未改页面；`room_post` 的 `to_agent`/`to_agents`/`mentions`、`room_read` 的 `reader` 显式游标名等非调用方 handle 参数不在本次范围；`room_post` 的 `from_agent` 现会小写规范化（此前大小写与 `@` 原样入库）。
## 81. 2026-12-24 交付记录：会话收件人（to_agent/to_agents）与 room_read 阅读游标（reader）严格校验

- **背景**：§80 只覆盖了调用方 handle 参数；`room_post`/`conversation_send` 与 REST 发消息的显式收件人 `to_agent`/`to_agents` 仍由 `resolveRoomRecipients` 宽松 trim+去 `@`（`@Claude` 原样入库、`@` 被静默丢弃变成广播、空白/超长一律放行）；`room_read` 的显式 `reader` 游标名无长度/空白校验，超长时在 `resolveRoomReaderKey` 里按字节 `key[:160]` 静默截断（还可能切断多字节字符）。
- **实现**：`mcp/limits.go` 新增 `parseMCPRecipientHandles`（`to_agent` 单个、`to_agents` 每项复用 `parseMCPAgentHandle`，空项跳过，大写/`@` 规范化小写）与 `parseMCPReaderCursor`（trim、解析键无冒号加 `reader:` 前缀、≤160 字节、禁止空白与控制字符）；`mcp/war_room.go` `handleRoomPost` 在 from_agent 校验之后调用，`handleRoomRead` 在 nil 池守卫之前校验 reader；`conversation_send` 转发到 `room_post` 自动获得同样校验。REST 侧 `httpapi/conversations.go` 新增 `parseConversationRecipients`，`postConversationMessage` 在 status 校验之后、进入事务之前校验，并把规范化结果传给 `resolveConversationRecipients`（显式收件人优先级、mentions/DM 兜底不变）。`room_read`/`room_post`/`conversation_send` 描述与 `mcp/prompts_resources.go` 产品手册同步更新（`reader:` 前缀表述避免内嵌引号）。`resolveRoomReaderKey` 内部兜底截断保留但已不可达。
- **测试**：新增 `mcp/room_recipients_reader_test.go`（`TestParseMCPRecipientHandles`、`TestRoomPostRecipientHandleValidation` 7 条 room_post 非法 + 2 条 conversation_send 非法 + 合法 handle 到 `db unavailable`、`TestRoomReadReaderCursorValidation` 5 条非法 + 4 条合法边界/规范化、`TestRoomRecipientReaderDescriptions`）与 `httpapi/conversation_recipients_test.go`（helper 单测 + `postConversationMessage` 7 条非法 `to_agent`/`to_agents` 400 断言，DB 访问前）。Go 8 包全绿，`go vet`（httpapi/mcp/doc/memory）逐包通过，`go build ./...` 通过。
- **部署与冒烟**：已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-recipReader`，容器 `Up (healthy)`）；生产冒烟 **28/28 PASS**（tools/list 43 + 3 处描述 4 项；room_post 7 项、conversation_send 2 项、REST 6 项非法收件人 400；room_read 4 项非法 reader 400 + 3 项合法只读回显；REST 基线 2 项），全部只读或 DB 前拒绝，生产计数基线保持 `0|0|0|228|456|3|0|0|0|110`（read_state 3）。
- **未覆盖**：未改页面；`mentions[]` 仍允许人类 handle/显示名/uuid（不可当 agent handle 校验）；`to_human`、`target_node`、`to_agent`/`to_agents` 中的行为变更（`@` 不再静默忽略、`@Claude` 入库为 `claude`）已在指南注明；生产上的写路径（带收件人发消息）仅由单测覆盖，冒烟为避免写生产数据未实际发消息。
## 82. 2026-12-24 交付记录：会话成员（members[] / member）agent handle 严格校验

- **背景**：§80/§81 覆盖了 `from_agent`/`for_agent`/收件人/reader 游标，但会话成员条目仍宽松：MCP `parseConversationMemberSpec` 允许 128 字符且只拦 ` \t\r\n` 四个字符；REST `normalizeMemberID` 对 agent 成员不做小写、不限长、不拦空白/控制字符，且 `POST /conversations` 与 `POST /conversations/{id}/members` 对非法成员条目静默 `continue`（REST 以大写 `Claude` 入库也不规范化）。
- **实现**：
  - `mcp/limits.go` 抽出 `validMCPAgentHandle(h)`（非空、≤64 字节、无 `unicode.IsSpace`/`IsControl`），`parseMCPAgentHandle` 与其共享；`mcp/conversation_manage.go` `parseConversationMemberSpec` 的 agent 分支改用 `validMCPAgentHandle`（同时支持 `agent:@Claude`）。`handleConversationManage` 在 `s.appPool == nil` 守卫之前预校验 `create`/`add_members` 的 `members[]`（复用 `parseConversationMemberList`，`add_members` 空列表 400 `members[] is required`）与 `remove_member` 的 `member`（400 `member is required (agent:<handle> or human:<uuid>)`），使非法入参在无 DB 时也确定性 400。
  - `httpapi/conversations.go` 新增 `validConversationAgentHandle` 与 `invalidConversationMemberError`；`normalizeMemberID` 的 agent 分支：`agent:` 前缀不区分大小写、去前导 `@`、小写、≤64 字节、禁止空白/控制字符（human 分支前缀亦改为不区分大小写，其余语义不变）。`createConversation` 的 `members[]` 与 `member_ids[]`、`addConversationMembers` 的 `members[]` 对非法条目改为 400 `invalid member "<raw>" (use agent:<handle> or human:<uuid>)`（不再静默跳过）；`addConversationMembers` 的 `member_type` 简写只接受 `human`/`agent`（省略默认 `agent`，其他 400 `member_type must be human or agent`）。
  - `conversation_manage` 工具描述与 `mcp/prompts_resources.go` 产品手册同步记录成员 handle 规则与 400 语义。
- **测试**：`mcp/conversation_manage_test.go`（`TestParseConversationMemberSpec` 新增 `agent:@Claude`、tab/控制字符、64/65 字节边界）；新增 `mcp/conversation_member_handle_test.go`（`TestConversationManageMemberHandleValidation` 10 条非法 400 + 3 条合法 handle 到 `db unavailable`、`TestConversationManageMemberDescriptions` 断言描述与手册 5 处）；`httpapi/conversations_test.go`（`TestNormalizeMemberID` 新增 6 条）；新增 `httpapi/conversation_members_validation_test.go`（`createConversation` 7 条、`addConversationMembers` 5 条、`removeConversationMember` 3 条 400，均在 DB 访问前）。Go 8 包全绿，`go vet`（httpapi/mcp/doc/memory）逐包通过，`go build ./...` 通过。
- **部署与冒烟**：已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-memberHandle`，容器 `Up (healthy)`）；生产冒烟 **23/23 PASS**（tools/list 43 + `conversation_manage` 描述 3 项；MCP 8 条非法 400 + 1 条合法 handle 只读查询验证；REST 8 条非法 400；基线 2 项），全部只读或 DB 前拒绝，生产计数基线保持 `0|0|0|228|456|3|0|0|0|110`（read_state 3）。
- **行为变更/未覆盖**：REST 显式提供的非法成员条目或未知类型由静默跳过改为 400；REST agent 成员入库统一小写；未改页面（站点/桌面端均发送 `{type:"agent", id:<handle>}`，兼容）；未在实际生产创建/修改会话成员（写路径仅单测覆盖）；REST human 成员在解析阶段仍不校验 uuid 格式（留待后续）。
## 83. 2026-12-24 交付记录：会话创建入参（project_id / title / dm 成员数）DB 前严格校验

- **背景**：§82 之后 `conversation_manage(action=create)` 与 REST `POST /api/v1/conversations` 仍有宽松处：`project_id` 非 UUID 时被静默丢弃（会话创建成功但不归档到项目，MCP 甚至接受零 UUID）；MCP 的 `title` 超长与 `kind=dm` 成员数检查在 `s.appPool == nil` 守卫之后（无 DB 时非法入参返回 503 而非 400）；REST 创建完全不限标题长度。
- **实现**：
  - `mcp/conversation_manage.go`：`handleConversationManage` 的 `create` 预校验块新增 `project_id`（非空必须 `uuid.Parse` 成功且非 `uuid.Nil`，否则 400 `project_id must be a uuid`）与 `title`（trim 后 rune 数 ≤80，否则 400 `title too long (max 80 characters)`）；成员预校验块在解析 `members[]` 后对 `kind=dm` 断言 `len(specs) == 1`，否则 400 `dm requires exactly one other member in members[]`（全部位于 `s.appPool == nil` 守卫之前）。`conversationManageCreate` 内部的 `project_id` 解析由“失败静默忽略”改为严格返回 400，作为直接调用的兜底。
  - `httpapi/conversations.go`：`createConversation` 在 `kind` 校验之后、成员解析之前新增 `project_id`（非空必须为合法非零 UUID，否则 400 `project_id must be a uuid`）与 `title`（trim 后 ≤80 rune，否则 400 `title too long`）校验，并把解析好的 `projectPtr` 复用给事务闭包（删除闭包内静默忽略的二次解析）。
  - `conversation_manage` 工具描述与 `mcp/prompts_resources.go` 产品手册同步记录 400 契约。
- **测试**：`mcp/conversation_create_test.go` 把 `project_id:"not-a-uuid"` 从合法用例移入 400 断言，并新增零 UUID、`dm` 无成员/两成员、81 rune 标题 4 条非法用例与 2 条合法边界（合法 project_id、`human:<uuid>` dm）；新增 `httpapi/conversation_create_validation_test.go`（`createConversation` 非 UUID/零 UUID/81 rune 标题 3 条 400 + 合法 project_id 与 80 rune 标题不被误拒）。Go 8 包全绿，`go vet`（httpapi/mcp/doc/memory）逐包通过，`go build ./...` 通过。
- **部署与冒烟**：已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-createInput`，容器 `Up (healthy)`）；生产冒烟 **15/15 PASS**（tools/list 43 + 描述 1 项；MCP 7 条非法 400 + 1 条合法 `dm human:<fake uuid>` 到达 DB 返回 404 `human member not found`；REST 4 条非法 400 + `GET /conversations?limit=1` 基线 200），全部只读或 DB 前拒绝，生产计数基线保持 `0|0|0|228|456|3|0|0|0|110`（read_state 3）。
- **行为变更/未覆盖**：MCP/REST 创建会话时非法 `project_id` 不再静默忽略；REST `POST /conversations` 新增标题 ≤80 字符上限；MCP `dm` 成员数与标题检查提前到无 DB 时也能 400；未改页面；生产未实际创建会话（写路径仅单测覆盖）；REST human 成员解析阶段仍不校验 uuid 格式与 `dm` 中重复成员的语义不变。
## 84. 2026-12-24 交付记录：REST 会话人类成员 ID 严格 UUID 校验（对齐 MCP）

- **背景**：§82 已把 REST 会话成员里的 agent handle 与 MCP 对齐（非法 400 在 DB 前拒绝），但 `human` 分支的 `normalizeMemberID` 仍然只 trim 后原样返回：`createConversation` 不做任何人类成员格式校验（非法 ID 会直接写入成员表），`addConversationMembers` 要进事务查到当前会话成员后才在循环里 `uuid.Parse` 返回 400 `invalid human member id`，`changeConversationMemberRole`/`transferOwner` 只做 DB 查询后落 404 `member not found`，`removeConversationMember` 甚至用 agent 规则去 normalize（只校验 handle 字符集）。MCP 的 `parseConversationMemberSpec` 早已要求 `human:<non-zero uuid>`。
- **实现**（`httpapi/conversations.go`）：
  - `normalizeMemberID` 的 `human:` 分支：在去掉 `human:` 前缀后再去掉可选前导 `@` 并 trim，`uuid.Parse` 必须成功且非零，返回规范化后的 `uid.String()`；否则返回 false。
  - `removeConversationMember`：先解析 `type` 查询参数（非 `human` 视为 `agent`），再用 `normalizeMemberID(typ+":", memberID)`，使 `type=human` 走 UUID 校验、agent 路径行为不变。
  - `transferConversationOwner`：空/空白 `member_id` 仍返回 400 `member_id is required`；非空但非法 UUID 返回 400 `invalid member id`（此前误报为 required）。
  - `createConversation`、`addConversationMembers`、`changeConversationMemberRole` 通过 `normalizeMemberID` 自动获得 DB 前 400；`addConversationMembers` 事务内的 `uuid.Parse` 保留为不可达兜底。
- **测试**：`conversations_test.go` 的 `TestNormalizeMemberID` 人类用例改为真实 UUID（含大写规范化、前导 `@`、非 UUID、零 UUID、空白）并新增 `conversation_human_member_validation_test.go`（create 5 条 / add 4 条 / remove、role、transfer-owner 各 3 条非法 + 空 member_id + 3 条合法 UUID 边界不被误拒）。Go 8 包全绿，`go vet`（httpapi/mcp/doc/memory）逐包通过，`go build ./...` 通过。
- **部署与冒烟**：已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-humanUUID`，容器 `Up (healthy)`）；生产冒烟 **13/13 PASS**（REST 3 条创建非法 400、2 条加成员非法 400、remove/role/transfer-owner 非法 400、transfer-owner 空值 400 `member_id is required`、remove 非法 agent handle 仍 400、`GET /conversations?limit=1` 与 `GET /notifications?limit=1` 基线 200、MCP tools/list 43），全部为只读或 DB 前拒绝，未写生产数据；生产计数基线保持 `0|0|0|228|456|3|0|0|0|110|3`。
- **行为变更/未覆盖**：REST 客户端若在 `member_ids[]` 裸值里传 agent handle（此前被当作 human ID 入库/查不到）现在会被 400 拒绝，需改传 `agent:<handle>`；`type=human` 的成员路径、角色修改与所有权转移均拒绝非 UUID；`create` 对合法 UUID 但不存在的人类仍然按原行为直接写入成员（存在性校验只在 `add_members`）；未改页面；未在生产执行写路径。
## 85. 2026-12-24 交付记录：发布入参（slug / canonical_url / authors）DB 前严格校验

- **背景**：`pub.PublishInput` 只有 `visibility` 做严格校验（§67）。`slug` 只 trim，含空格、斜杠或超长都能写入 `publications` 并拼进公开 URL（`/posts/{slug}` 路由不可用）；`canonical_url` 任意字符串（含 `ftp://`、相对路径、`javascript:`）直接落库；`authors` 无条数、`display_name`、`role`、`contribution_note` 校验，`publications.authors_snapshot` 原样存 JSON；MCP `publication_preview` 还用 `_ = json.Unmarshal(raw, &in)` 吞掉参数类型/格式错误。
- **实现**：
  - `pub/service.go`：新增 `NormalizePublishInput(in PublishInput) (PublishInput, error)`，先调用 `NormalizeVisibility`，再校验/规范化 `slug`（非空匹配 `^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$`）、`canonical_url`（≤2048 字节、无空白/控制字符、`url.Parse` 后 scheme 为 http/https 且 Host 非空）、`authors`（≤20 条；逐条 trim `display_name` 必填 ≤200 rune；`role` 小写、空默认 `author`、枚举 author/co_author/editor/ai_assisted；`contribution_note` trim ≤500 rune）；全部返回 400 `domain.NewError`。`Preview` 与 `Publish` 入口改为调用它（`s.appPool` 之前），REST `POST /api/v1/publications/publish` 与 MCP `publication_preview`/`publication_apply(action=publish)` 因此统一覆盖。
  - `mcp/server.go`：`publication.preview` 的 `json.Unmarshal` 错误改为返回 400 `invalid arguments`；`publication.publish` 的 `pub.NormalizeVisibility` 改为 `pub.NormalizePublishInput`；`publication_preview`/`publication_apply` 工具描述补充 slug / canonical_url / authors 规则。
- **测试**：新增 `pub/publish_input_test.go`（`TestNormalizePublishInput` 合法规范化 + 边界值 + slug 8 条 / canonical_url 7 条 / authors 6 类非法；`TestPreviewAndPublishRejectMalformedInputBeforeDB` 用零值 `Service` 验证 400 在 DB 前发生）与 `mcp/publication_input_test.go`（`publication_preview` 4 条、`publication_apply` 6 条非法参数在无服务实例下即 400）。Go 8 包全绿，`go vet`（httpapi/mcp/pub/doc/memory）逐包通过，`go build ./...` 通过。
- **部署与冒烟**：已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-pubInput`，容器 `Up (healthy)`）；生产冒烟 **17/17 PASS**（REST 6 条非法 400 + 1 条合法 slug 到 DB 返回 404 `document version not found`；MCP preview 非法 slug 报错 + 合法 slug 到 DB 返回 404 `publication site not found`；MCP apply 3 条非法报错 + 合法 slug 到 DB 返回 404 `document version not found`；tools/list 43 与 2 条描述断言；`GET /conversations?limit=1` 基线 200），全部只读或 DB 前拒绝，未写生产数据；生产计数基线保持 `0|0|0|228|456|3|0|0|0|110|3`。
- **行为变更/未覆盖**：发布时非法 slug / canonical_url / 作者信息不再入库（部分此前仅在公开页表现异常）；`authors[].principal_id` 仍可为零 UUID（未强制引用主体）；slug 重复仍由 DB 唯一索引兜底（未转成 409）；`publication.retract` 未改；未改页面；未在生产执行真实写入。
## 86. 2026-12-24 交付记录：会话人类成员（REST 创建 / 加入）活跃主体存在性校验

- **背景**：MCP `conversation_manage` 的 `create` / `add_members` 以及 REST `POST /api/v1/conversations/{id}/members` 都会校验 `human` 成员是活跃用户主体，唯独 REST `POST /api/v1/conversations`（§83/§84 只在入参层校验了非零 UUID）没有：只要传入一个格式合法但不存在的 UUID，该“幽灵成员”就会写进 `agent_conversation_members`，以后永远无法登录或收到通知；而同样参数走 MCP 会 404。REST `add_members` 的报错 `human member not found` 也不带是哪条 ID。
- **实现**：`httpapi/conversations.go` 新增 `requireActiveHumanMembers(ctx, q humanMemberQuerier, members)`：只对 `Type == "human"` 的成员执行 `SELECT 1 FROM principals WHERE id = $1 AND principal_type = 'user' AND status = 'active'`，`pgx.ErrNoRows` → 404 `human member not found: <uuid>`，非法/全零 UUID → 400 `invalid human member id`，其他查询错误原样透传；`createConversation` 在事务最开始（DM 复用/恢复、room 复用、插入之前）调用，`addConversationMembers` 在权限检查后对整个 `clean` 列表调用并删除原先逐条的内联检查（报错文案统一为带 ID 的 `human member not found: <uuid>`）。
- **测试**：新增 `httpapi/conversation_human_member_existence_test.go`（6 个用例：纯 agent 不查库；活跃 human 只查一次且 SQL 含 `principal_type = 'user'` / `status = 'active'`、参数为解析后的 UUID；未知 human 404 且文案含 ID；多 human 逐个校验并报告第二个；非法/全零 UUID 400 且不查库；查询错误原样透传）。Go 8 包全绿，`go vet`（httpapi/mcp/pub/doc/memory）逐包通过，`go build ./...` 通过。
- **部署与冒烟**：已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-humanExists`，容器 `Up (healthy)`）；生产冒烟 **10/10 PASS**（REST group / dm / group+agent / `human:` 前缀 / `member_ids` 五条幽灵成员 404 `human member not found`；非法 human 400 `invalid member`；已存在 room + 活跃自身 human 复用返回 200 `created:false`；MCP create 幽灵成员 404、非法成员 400；`GET /conversations?limit=1` 200），未写生产数据；生产计数基线保持 `0|0|0|228|456|3|0|0|0|110|3`，成员表 6 行不变。
- **行为变更/未覆盖**：REST 创建会话传入不存在的 human UUID 由“创建成功”变为 404；合法但已停用（非 active）的用户同样 404；REST `add_members` 报错文案由 `human member not found` 变为 `human member not found: <uuid>`；未校验 agent handle 是否存在于档案表（沿用既有约定）；未改 MCP；未改页面；未在生产执行真实写入。
## 87. 2026-12-24 交付记录：REST 人类目录与租户成员列表的 `q` 长度上限统一（200 字符）

- **背景**：会话列表/搜索、模板列表、记忆召回的 `q`/`query` 都已按 200 字符（trim 后、按 rune）严格校验，但 `GET /api/v1/directory/humans` 与 `GET /api/v1/tenant/members` 的 `q` 仍是无上限自由串：前者直接拼成 `ILIKE '%…%'` 模式进 SQL，后者在内存逐行做子串匹配；超长输入既浪费数据库/CPU，也和其它列表契约不一致。同时 `/directory/humans` 在 `AdminPool` 为 nil 时会空指针，而 `/tenant/members` 会降级 503。
- **实现**：`httpapi/limits.go` 新增共享 `queryTextMaxRunes = 200` 与 `trimBoundedQuery(raw)`（trim + 200 rune 校验，超限 400 `q must be at most 200 characters`）；`conversations.go` 的 `trimConversationQuery` 改为委托它（删除重复常量与实现）。`directory.go` 的 `listHumanDirectory` 与 `tenant_members.go` 的 `listTenantMembers` 改用 `trimBoundedQuery`，并把 `q` 校验提前到任何 DB 访问之前；`/directory/humans` 新增 `AdminPool == nil` 时 503 `db unavailable`；`/tenant/members` 的 `q` 校验提前到 `AdminPool == nil` 检查之前。
- **测试**：新增 `httpapi/bounded_query_test.go`：`trimBoundedQuery` 单测（trim、空白、恰好 200 个多字节字符通过、201 个 ASCII/多字节/padded 多字节均 400 且文案精确）；两个 handler 的 400-before-DB 测试（4 条超长，nil Router 字段下若触达 DB 会 panic）；200 rune 边界值在无 DB 时降级 503 `db unavailable`；非管理员访问 `/tenant/members` 仍 403。Go 8 包全绿，`go vet`（httpapi/mcp/pub/doc/memory）逐包通过，`go build ./...` 通过。
- **部署与冒烟**：已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-listQBound`，容器 `Up (healthy)`）；生产冒烟 **12/12 PASS**（`/directory/humans` 与 `/tenant/members` 的 201 ASCII / 201 多字节 `q` 均 400 且文案正确；padded 200 多字节边界 200；`/directory/humans?q=xingyu` 命中自身、`/tenant/members?q=xingyu` 命中自身、空白 `q` 200；`/directory/humans?limit=0` 仍 400；`/conversations?q=…201` 仍 400 回归），全部只读；生产计数基线冒烟前后均为 `0|0|0|228|456|3|0|0|0|110|3`，成员表 6 行不变。
- **行为变更/未覆盖**：两个列表接口的 `q` 超过 200 字符由“照常查询/匹配”变为 400；`/directory/humans` 无数据库时由 panic 变为 503；MCP 无对应工具，未改 MCP；未改 OpenAPI 文案（两接口本就未在 OpenAPI 单列 query 参数）；未改页面；未在生产执行写入。
## 88. 2026-12-24 交付记录：群邀请与入群申请列表的严格分页（limit + 不透明游标，REST 与 MCP 对等）

- **背景**：`GET /api/v1/conversations/{id}/invites`（固定 `LIMIT 50`）与 `GET /api/v1/conversations/{id}/join-requests`（固定 `LIMIT 100`）既不接受 `limit`，也没有游标，超过上限的行被静默截断且客户端无从翻页；MCP `conversation_manage` 的 `list_invites` / `list_join_requests` 同样固定上限。两者都按 `created_at DESC` 排序但没有唯一 tie-breaker，翻页契约也无法建立。
- **实现（REST，`httpapi/conversation_invites.go`）**：新增 `conversationListPage` 与 `parseConversationListPage(q, def, max)`，复用 `parseBoundedLimit` 做严格 `limit` 校验（1..100，邀请默认 50，入群申请默认 100，越界/非数字 400 `limit must be between 1 and 100`），复用通知游标 `decodeNotificationCursor`/`encodeNotificationCursor` 作为 `cursor`/`next_cursor`（不透明 base64url `RFC3339Nano|uuid`，非法 400 `invalid cursor`）。两处查询改为 `ORDER BY created_at DESC, id DESC` + 复合 keyset 条件 `(created_at, id) < ($before, $before_id::uuid)` + `LIMIT limit+1` 判定 `has_more`；校验在任何数据库访问之前完成。响应保留 `data`，新增 `conversation_id`、`count`、`limit`、`has_more`、`next_cursor`（无更多为空串）。
- **实现（MCP，`mcp/conversation_invites.go`、`mcp/conversation_manage.go`、`mcp/prompts_resources.go`）**：`conversation_manage` 入参新增 `cursor`，`list_invites`/`list_join_requests` 接受 `limit`（严格 1..100）与 `cursor`，在 `appPool == nil` 检查之前校验（400 `limit must be between 1 and 100` / `invalid cursor`），查询与 REST 完全一致，返回 `count`、`limit`、`has_more`、`next_cursor`；游标编码使用 `events.EncodeNotificationCursor`/`DecodeNotificationCursor`，与 REST 互通。工具描述与产品手册同步更新；OpenAPI 中两个 GET 接口的描述补充了分页契约。
- **测试**：新增 `httpapi/conversation_invites_paging_test.go`（`parseConversationListPage` 默认值/边界/非法 limit 6 种/游标回环/3 种非法游标；两个 handler 的 9 种 400-before-DB 用例与 6 种合法参数确实进入 DB 的 recover 断言）；新增 `mcp/conversation_invites_paging_test.go`（MCP 参数解析单测 + `conversation_manage` 的 8 种 400-before-DB 与 3 种合法参数到达 `db unavailable` 守卫的断言）；`conversation_manage_test.go` 属性清单补 `cursor`。Go 8 包全绿，`go vet`（httpapi/mcp/pub/doc/memory）逐包通过，`go build ./...` 通过。
- **部署与冒烟**：已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-invitePage`，镜像重建，容器 `Up (healthy)`）；生产冒烟 **17/17 PASS**，全部只读：REST 两个列表的 `limit=0/101/abc`、`cursor=nope`、`status=bogus` 均 400 且文案正确；合法 `limit=100` 与合法游标通过校验并在随机会话上返回 404（证明到达 DB 且未写库）；MCP `list_invites`/`list_join_requests` 的 `limit=0/101`、`cursor=nope`、`status=bogus` 均返回对应错误，合法参数与游标在随机会话上返回 `conversation not found`；`GET /conversations?limit=1` 仍 200。冒烟前后生产计数基线均为 `0|0|0|228|456|3|0|0|0|110|3`，成员表 6 行不变。
- **行为变更/未覆盖**：邀请与入群申请列表的排序新增 `id DESC` 作为同秒内 tie-breaker；默认返回数量与之前一致（50 / 100），超过 100 条后可通过 `next_cursor` 翻页而不是被静默截断；两处只做了只读冒烟（生产没有可写入测试的群邀请/入群申请数据），实际多页翻页的 SQL 行为仅在单测/代码层面覆盖；未改页面。
## 89. 2026-12-24 交付记录：会话审计事件列表支持不透明 keyset 游标（REST 与 MCP 对等，兼容旧 before）

- **背景**：`GET /api/v1/conversations/{id}/events` 与 MCP `conversation_manage` 的 `list_events` 只接受 `before=<RFC3339>` 时间戳分页，查询条件为 `e.created_at < $3`，虽然排序已有 `created_at DESC, id DESC`，但同一时间戳（同一事务内批量写入的角色变更、成员增删、邀请与入群审批等）在页边界会被 `before` 直接跳过；同时 §88 之后群邀请/入群申请已改用不透明 `(created_at, id)` 游标，审计日志仍是另一种风格。
- **实现（REST，`httpapi/conversation_events.go`）**：新增 `parseConversationEventCursor(rawBefore, rawCursor)`：`before` 走现有 `parseConversationEventBefore`（保持 400 `before must be RFC3339`）；`cursor` 复用 `decodeNotificationCursor`（与通知/Webhook/邀请列表同一编码，非法 400 `invalid cursor`）；两者同时出现 400 `cursor and before cannot be combined`；校验在 `WithTenantTx` 之前。SQL 条件改为 `($3::timestamptz IS NULL OR e.created_at < $3 OR ($4::uuid IS NOT NULL AND e.created_at = $3 AND e.id < $4))`（`before` 单独使用时保持严格早于的旧语义，`cursor` 使用时为 `(created_at, id)` 字典序 keyset）。响应新增 `next_cursor = encodeNotificationCursor(last.CreatedAt, last.ID)`（`has_more=true` 时，否则空串），保留 `next_before`。
- **实现（MCP，`mcp/conversation_events.go`、`mcp/conversation_manage.go`、`mcp/prompts_resources.go`）**：`parseConversationEventsArgs(rawBefore, rawCursor string, rawLimit *int)` 返回 `(*time.Time, *uuid.UUID, int, error)`，校验规则与文案同 REST（`before must be RFC3339` / `invalid cursor` / `cursor and before cannot be combined`），在 `appPool == nil` 守卫之前执行；`list_events` 复用 §88 已有的 `cursor` 入参（无需新增 schema 属性），查询与响应字段与 REST 对等（`events/count/has_more/next_before/next_cursor`）。工具描述、产品手册与 OpenAPI 描述同步更新。
- **测试**：`httpapi/conversation_events_test.go` 更新 OpenAPI 描述断言与响应形状断言（含 `next_cursor` 回环解码为 `(created_at, id)`），新增 `TestParseConversationEventCursor`（默认/仅 before/游标回环/下一跳游标/3 种非法游标/两者并存/非法 before 优先报错）与 `TestListConversationEventsValidatesBeforeDB`（6 种 DB 前 400 + 3 种合法参数确实到达 nil pool 的 recover 断言）；`mcp/conversation_manage_test.go` 更新参数校验断言并新增 list_events 的 `cursor` 非法（`invalid cursor`）、两者并存（`cursor and before cannot be combined`）与合法游标到达 `db unavailable` 守卫的用例。Go 8 包全绿，`go vet`（httpapi/mcp/pub/doc/memory）逐包通过，`go build ./...` 通过。
- **部署与冒烟**：已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-eventsCursor`，镜像重建，容器 `Up (healthy)`）；生产冒烟 **15/15 PASS**，全部只读：REST `limit=0/201`、`before=yesterday`、`cursor=nope`、`before+cursor` 均 400 且文案正确，默认 / 合法 `before` / 合法 `cursor` 在随机 UUID 会话上到达 DB 返回 404；MCP `list_events` 的 `limit=0`、`cursor=nope`、`before+cursor`、`before=yesterday` 均返回对应错误且不为 `db unavailable`，合法 `cursor` 与合法 `before` 返回 `conversation not found`；`GET /conversations?limit=1` 仍 200。冒烟后生产计数基线 `0|0|0|228|456|3|0|0|0|110|3`、成员表 6 行不变。
- **行为变更/未覆盖**：`before` 行为不变（严格早于）；新增的 `cursor` 是更推荐的翻页方式；生产没有可读取的群审计事件（当前 3 个会话均为软删 DM），多页翻页的 SQL 行为仅在单测/代码层面覆盖；未改页面。
## 90. 2026-12-24 交付记录：发布 slug 重复由数据库 500 改为 409 冲突（REST 与 MCP 对等）

- **背景**：`publications` 表有部分唯一索引 `uq_pub_site_slug_current ON publications(site_id, slug) WHERE is_current = TRUE AND withdrawn_at IS NULL`（migration 0001），但 `pub.Service.Publish` 的 INSERT 出错时直接把 pgx 错误向上返回，`domain.WriteError` 无法识别成 `*domain.AppError`，于是重复 slug 在 REST `POST /api/v1/publications/publish` 和 MCP `publication_apply(action='publish')` 两侧都表现为 500 `internal server error`，调用方无法判断是换 slug 还是服务故障；工作流模板名冲突此前已按同样模式改为 409（`workflowtpl/name_uniqueness.go`），此处补齐对等。
- **实现（`pub/slug_uniqueness.go`、`pub/service.go`）**：新增 `SlugCurrentIndex = "uq_pub_site_slug_current"`、`SlugConflictErr(slug)`（409 / `domain.ErrConflict` / message `slug already exists` / details `{"slug": slug}`）、`IsSlugUniqueViolation`（`errors.As` 匹配 `*pgconn.PgError`，要求 SQLSTATE `23505` 且约束名精确等于索引名）、`MapSlugConflict`（命中返回 409，其余错误原样透传）。`Publish` 的 INSERT 失败路径改为 `return MapSlugConflict(err, in.Slug)`；事务随之回滚，因此同一次发布里先做的旧版本 `is_current = FALSE` 更新、公开快照块清理与索引写入都不会落库。逻辑发布续发新版本时请求通常沿用自身 slug，同一行旧版本在本事务内先被置为非 current，故仍可成功；撤下（`withdrawn_at` 非空）的旧发布不占用该部分索引，slug 可被重新使用。
- **文档/工具描述**：MCP `publication_apply` 描述末尾补充“409 CONFLICT `slug already exists` 且不写入，撤下发布释放 slug”；产品手册 Publish 段同步一句。REST 路由不做额外描述。
- **测试**：新增 `pub/slug_uniqueness_test.go`（`IsSlugUniqueViolation`：nil/普通错误/命中索引/`fmt.Errorf` 包装/自定义 Unwrap 包装/同码异约束/缺约束名/非 23505；`MapSlugConflict`：命中映射为 409 + code + message + details、其余错误保持同一错误值透传、nil 透传）；`mcp/publication_input_test.go` 新增 `TestPublicationApplyDescriptionDocumentsSlugConflict` 断言工具描述与产品手册含冲突说明。`go test` 离线 8 包 + `internal/pub` 全绿，`go vet ./internal/pub ./internal/mcp` 通过，`go build ./...` 通过。
- **部署与冒烟**：已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-pubSlug`，容器 `Up (healthy)`）；生产冒烟 **10/10 PASS**：REST 非法 slug 400；REST 用现网有效 slug `claude-zh-wsl2-isolated-mirror-guide` + 另一文档版本发布返回 409，`error.code=CONFLICT`、`error.message=slug already exists`、`details.slug` 回显；MCP `tools/list` 的 `publication_apply` 描述含 409 说明；MCP 非法 slug 400、重复 slug 返回 `slug already exists` 且非 `db unavailable`/`internal server error`；`GET /conversations?limit=1` 200。冒烟后生产 `publications` 9 行、公开快照块 121、当前有效发布 6 条、成员表 6 行及会话基线 `0|0|0|228|456|3|0|0|0|110|3` 全部不变（事务回滚无写入）。
- **行为变更/未覆盖**：仅重复 slug 的状态码由 500 变为 409，成功路径不变；`publications(logical_publication_id, revision)` 唯一约束等其它 23505 仍按原错误透传（未映射为 409）；并发发布同一 slug 的竞态与顺序发布走同一索引冲突路径。
## 91. 2026-12-24 交付记录：模板列表 category 过滤参数严格校验（REST 与 MCP 对等）

- **背景**：`template_list` 的 `scope`/`q`/`limit`/`offset` 已做严格校验，但 `category` 一直是自由字符串：非法格式（空格、斜杠、超长、非 ASCII 等）不会报错，只是静默返回空列表，与模板创建/更新时 `NormalizeMeta` 对 category 的 `[a-z0-9][a-z0-9_-]{0,31}` 约束不一致；MCP 侧 `category` 为非字符串时整段 JSON 解析错误被忽略，等于静默丢弃过滤条件。
- **实现**：`workflowtpl/templates.go` 新增 `NormalizeCategoryFilter(category string) (string, error)`：trim + 小写，空值返回空；非空须匹配 `categoryRe`，否则返回 `ValidationErr("category must match [a-z0-9][a-z0-9_-]{0,31}")`（400）。REST `listTemplates` 在 `scope`/`limit`/`offset`/`q` 校验后、进入数据库事务前调用并传入 `filterTemplates`；MCP `handleTemplateList` 改为用 `parseMCPStringArg("category", raw)` 读取原始 JSON（非字符串返回 400 `category must be a string`）再调用同一校验，替换掉原先 `in.Category` 的静默丢参。合法但不存在于模板的分类仍合法（空结果 200）。
- **文档/工具描述**：MCP `template_list` 描述与产品手册 Templates 段补充 category 规则说明（trim/小写、非字符串或不符合正则 400）。
- **测试**：`workflowtpl/category_filter_test.go`（空值/trim 小写/32 字符边界/9 类非法值及精确 400 文案）；`httpapi/templates_category_test.go`（`scope=official` 无 DB 路径：非法 category 400 在 DB 前拒绝；大写带空白 `ENGINEERING` 命中 2 个 engineering 内置模板；空值 5 个；合法未知分类 0 个；32 字符边界 200）；`mcp/workflow_templates_category_test.go`（非法字符串与非字符串 123/true/[]/{}/… 均 400 精确文案；空/省略/空白/null 返回 5 个；大写带空白返回 2 个；未知合法分类 0 个；32 字符边界通过；并断言工具描述与产品手册含规则）。离线 8 包（含 `workflowtpl`）全绿，`go vet` 与 `go build ./...` 通过。
- **部署与冒烟**：已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-tplCat`，容器 `Up (healthy)`）；生产冒烟 **10/10 PASS**：REST 非法 `bad cat` 400、`  ENGINEERING ` 200 total=2、空值 total=5、合法未知分类 total=0；MCP 非法字符串 400、非字符串 123 返回 `category must be a string`、`  ENGINEERING ` total=2、合法未知分类 total=0、`tools/list` 描述含规则；`GET /conversations?limit=1` 200。全程只读，冒烟后生产 `publications` 9、公开快照块 121、当前有效发布 6、成员 6 及会话基线 `0|0|0|228|456|3|0|0|0|110|3` 均不变。
- **行为变更/未覆盖**：此前非法 `category` 返回 200 空列表，现返回 400；合法分类（含大小写与首尾空白）行为不变。REST/MCP 列表对自定义模板先 `LIMIT 500` 再内存过滤分页的截断问题仍未处理（另项）。
## 92. 2026-12-24 交付记录：room_post to_human 与 target_node 严格校验

- **背景**：`room_post` 的 `from_agent`/`to_agent`/`to_agents` 已严格校验，但 `to_human` 与 `target_node` 仍是自由字符串。`to_human` 畸形值（含空白/控制字符、裸 `@`、超长）只会落到数据库账号查询再报 404；`target_node` 畸形值匹配不到任何在线节点，在多台电脑同时在线的派单场景下会静默绕过"必须选择节点"与"陈旧节点确认"两道防误派单保护。
- **实现**：`mcp/limits.go` 新增 `parseMCPToHuman`（trim + 去掉一个前导 `@`，空值表示未指定；非空须 ≤254 字节且无空白/控制字符，否则 400 `to_human must be a human handle or email of at most 254 bytes without whitespace or control characters`）与 `parseMCPTargetNode`（trim，空值表示未指定；非空须 ≤128 字节且无空白/控制字符，否则 400 `target_node must be a node id of at most 128 bytes without whitespace or control characters`），共用 `badBoundToken`。`war_room.go` 的 `handleRoomPost` 在 `to_agent`/`to_agents` 之后、`kind` 默认值与 `appPool == nil` 守卫之前调用两者并复用结果，移除原先的 `strings.TrimSpace(strings.TrimPrefix(in.ToHuman, "@"))` 与 `strings.TrimSpace(in.TargetNode)` 就地处理；`conversation_send` 原样转发参数，自动对等生效。中文节点名（如生产 `公司笔记本`、`家里台式机`）与邮箱按字节上限照常通过。
- **文案**：`room_post`/`conversation_send` 工具描述与产品手册 War Room 段补充两条校验规则。
- **测试**：新增 `mcp/room_post_targets_test.go`：`TestRoomPostToHumanAndTargetNodeValidation` 覆盖 13 类非法入参（空白/制表/换行/控制字符/裸 `@`/`@ 加空格`/超长 255 与 129 字节、to_human 先于 target_node 报错、dispatch 带非法 to_human）精确 400 文案，8 类合法入参（handle、带 `@` 与空白、邮箱、254/128 字节边界、中文节点名、空值）通过校验止于 `db unavailable`，并验证 `conversation_send` 同规则；`TestRoomPostToHumanAndTargetNodeDescriptions` 断言两条工具描述与产品手册三处文案。离线 8 包全绿，`go vet`（mcp），`go build ./...` 通过。
- **部署与冒烟**：已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-roomTargets`，容器 `Up (healthy)`）；生产冒烟 **15/15 PASS**：`tools/list` 43 个工具、三条描述文案、`room_post` 非法 `to_human`（空格/裸 `@`/255 字节）与非法 `target_node`（空格/换行/129 字节）均 400、`conversation_send` 同规则 400、合法 `to_human`（带 `@` 与空白）与合法 `target_node` 通过校验后到达数据库查询返回 404 `no human account matches xy-no-such-human-zz`（事务回滚无写入）、`GET /conversations?limit=1` 200。冒烟后生产各类计数与会话基线 `0|0|0|228|456|3|0|0|0|110|3`、成员 6、发布 9、公开快照块 121、当前有效发布 6 均不变。
- **行为变更/未覆盖**：畸形 `to_human` 由"404 无匹配账号"改为 400；畸形 `target_node` 由"静默接受"改为 400；合法值（含中文节点名、邮箱、带 `@` 的 handle）行为不变。`room_post` 的 `mentions` 在非会话绑定房间仍不参与路由（既有语义，未改）。
## 93. 2026-12-24 交付记录：templates 全量分页、room_post 元数据校验、发布作者零 UUID 与 revision 冲突

- **模板列表去 500 截断**：REST `listTemplates` 与 MCP `handleTemplateList` 原先把可见自定义模板 `ORDER BY updated_at DESC LIMIT 500` 后内存过滤分页，超过 500 条会静默截断。现改为 `(updated_at, id)` keyset 游标循环（每批 500，`ORDER BY t.updated_at DESC, t.id DESC`）直到取完，再走原有 `workflowtpl.Filter` 排序与分页，输出语义不变。
- **room_post / conversation_send 元数据标签校验**：`mcp/limits.go` 新增 `parseMCPBoundedToken`（`session`/`native_session_id`/`snapshot_sha`/`git_commit` 上限 128 字节、`effort` 上限 32 字节，均须无空白/控制字符）、`parseMCPTextNoControl`（`session_title` ≤200 字符、无控制字符）、`parseMCPModel`（≤64 字节可打印 ASCII 无空格，与对话 model 设置同规则）。`handleRoomPost` 在 `appPool == nil` 守卫前调用并复用结果写入 metadata；`conversation_send` 原样转发自动生效。工具描述与产品手册 War Room 段、会话段同步。
- **发布作者显式零 UUID**：`pub.AuthorCredit` 增加自定义 `UnmarshalJSON` 记录 `principal_id` 是否显式出现；`NormalizePublishInput` 对显式零 UUID 返回 400 `authors[i].principal_id must not be the zero uuid`，省略仍允许（不关联主体）。输出 JSON 结构不变。
- **发布 revision 并发冲突 409**：`pub/slug_uniqueness.go` 新增 `RevisionUniqueConstraint`、`IsRevisionUniqueViolation`、`RevisionConflictErr`、`MapPublishConflict`；`Service.Publish` INSERT 的 23505 先判 `uq_pub_site_slug_current`（409 `slug already exists`），再判 `publications_logical_publication_id_revision_key`（409 `concurrent publish conflict, retry publish`），其他错误原样返回。
- **测试**：新增 `mcp/room_post_meta_test.go`（17 类非法元数据精确文案 + 9 类合法值止于 `db unavailable` + `conversation_send` 同规则）、`pub/publish_conflict_test.go`（显式零 UUID 400、省略通过；revision 冲突包装错误映射 409、slug 优先、无关错误不变）。离线 8 包全绿，`go vet`（mcp/httpapi/pub）与 `go build ./...` 通过。
- **部署与冒烟**：已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-hardening`，容器 healthy）；冒烟 **18/18 PASS**：`tools/list` 43 工具、两条新描述文案、`room_post` 非法 `model`（空格/65 字节）/`session`（空格）/`native_session_id`（空格）/`session_title`（换行）/`effort`（33 字节）/`snapshot_sha`（空格）/`git_commit`（空格）均 400、`conversation_send` 同规则 400、合法元数据+不存在人类到达数据库返回 404（回滚无写入）、元数据校验先于数据库、`GET /conversations?limit=1` 200、模板 `scope=official`/`scope=mine` 200。生产 `agent_room_messages` 由 110 变为 114 为另一活跃房间 `TrustmoreVulnerabilityFix` 的并发业务消息（02:10–02:18 UTC），其余基线计数不变。
- **仍未做（后续轮次）**：`document_list` 游标分页、`document_get` `mode=full` 的 `max_chars`、`doc` 内部列表兜底夹取清理。
## 94. 2026-12-24 交付记录：document_get mode=full 支持 max_chars

- **实现**：`document_get(mode='full')` 新增可选 `max_chars`（1..6000，省略/0 表示不限；越界 400 `max_chars must be between 1 and 6000`）。`mcp/compact.go` 新增 `truncatedDocView` / `truncatedDocViewOf`：超过上限时把 `content_markdown` 截断为前 `max_chars` 字符加 `…`，平铺保留原 Document 字段并追加 `truncated`、`total_chars`、`max_chars`；未传 `max_chars` 时仍返回原 `*doc.Document`，契约不变。`server.go` 的 `document_get` 参数归属校验允许 `full` 携带 `max_chars`，其他模式的错误文案改为 `max_chars is only valid with mode=hit, mode=section, or mode=full`。工具描述与产品手册同步。
- **测试**：新增 `mcp/document_full_maxchars_test.go`（`full` 的 0/6001/-1 越界 400、1/1500/6000 通过校验、outline/history 仍拒绝；`truncatedDocViewOf` 截断/未截断/零文档/不限字段与 JSON 形状）；更新 `limits_tools_test.go` 中原先把 `full+max_chars` 视为越界的断言。离线 httpapi/mcp/pub/doc 四包全绿，`go vet ./internal/mcp`、`go build ./...` 通过。
- **部署与冒烟**：已发布生产（备份 `/opt/xingyu/xingyu-engine.bak-20261224-docFull`，容器 healthy）；生产冒烟 **10/10 PASS**（对现网 843 行公开文档只读调用）：`tools/list` 43 工具、两条新描述、`full max_chars=10` 返回截断文本与 `truncated/total_chars/max_chars`、`max_chars=6000` 截断、`full` 不传 `max_chars` 输出不变、`max_chars=0/6001` 400、`outline+max_chars` 400、`outline` 正常。
- **仍未做（后续轮次）**：`document_list` 游标分页、`doc` 内部列表兜底夹取清理。
## 95. 2026-12-24 交付记录：document_list / 空间文档列表游标分页

- **实现**：`doc/list_page.go` 新增 `DocumentListCursor`、`EncodeDocumentListCursor` / `DecodeDocumentListCursor`（`v1|<RFC3339Nano>|<uuid>` 的 raw-url-safe base64，最长 256 字节，拒绝非法 base64、未知版本、非法时间、非法或零 UUID）以及 `Service.ListPage(ctx, pc, spaceIDs, limit, cursor) ([]DocumentSummary, hasMore bool, err error)`：先对每个空间 `AuthorizeSpace(..., "viewer")`，再用 `WHERE space_id = ANY($1::uuid[]) AND deleted_at IS NULL [AND (updated_at, id) < ($3, $4)] ORDER BY updated_at DESC, id DESC LIMIT limit+1` 取 keyset 页，多取一条判定 `has_more`。
- **MCP `document_list`**：新增可选 `cursor`；`limit` 1..50（默认 20）、非法游标 400 `invalid cursor` 均在访问服务前完成；带 `space_id` 时查该空间，不带时汇总 `ListReadableSpaces` 的可读空间一次查完全部分页（修复原先逐空间 `ListBySpace` 后按 limit 截断、无法翻页的问题）。响应新增 `limit`、`has_more`、`next_cursor`（`has_more=false` 时为空串），保留 `total`/`documents`/`space_id`/`space_name`/`hint`。工具描述与产品手册同步。
- **REST `GET /api/v1/spaces/{id}/documents`**：新增可选 `cursor`（非法 400 `invalid cursor`，先于服务校验），改用 `ListPage`，响应在 `documents` 基础上增加 `limit`、`has_more`、`next_cursor`；OpenAPI 摘要更新。
- **测试**：新增 `doc/list_page_test.go`（游标往返、非 UTC 归一、空白容忍、10 类畸形输入拒绝）与 `mcp/document_list_cursor_test.go`（5 类非法游标 400、合法游标进入服务守卫、工具描述/schema/手册契约）；`httpapi/document_lists_test.go` 新增 5 类畸形游标 400 用例并更新 OpenAPI 断言。离线 doc/mcp/httpapi/pub 四包全绿，`go vet ./internal/doc ./internal/mcp ./internal/httpapi`、`go build ./...` 通过。
- **部署与冒烟**：生产发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-docList`，容器 healthy），只读冒烟 **25/25 PASS**：`tools/list` 43 工具与 `document_list` 描述/schema；同一空间内 MCP 以 `limit=3` 走完全部页（6 篇、2 页）与 REST `limit=100` 全量结果的 id/顺序完全一致，无重复且严格 `updated_at DESC, id DESC`；REST 与 MCP 的 `next_cursor` 互相可作对方 `cursor` 取到相同第二页；不带 `space_id` 的跨空间分页第二页与第一页不重叠且有序；MCP 非法游标（乱码/坏时间/零 UUID）与越界 limit、REST 非法游标与 `limit=0` 均 400。冒烟前后生产基线行数不变（无写入）。
- **仍未做（后续轮次）**：`doc` 服务 `ListProposals`/`ListConflicts`/`ListOpenProposals`/`ListOpenConflicts`/`ListBySpace`/`docListLimit` 的内部兜底夹取清理。
## 96. 2026-12-24 交付记录：清理 doc 列表服务内部静默夹取，越界 limit 一律 400

- **背景**：§87 起 REST 与 MCP 入口已严格校验 `limit`，但 `doc.Service` 内部仍保留兜底改写（`docListLimit` 1..50 之外回退 50，`ListOpenProposals`/`ListOpenConflicts` 越界回退 20，`ListPage` 越界回退 50，`ListBySpace` 越界回退 50），一旦未来有新调用方漏校验就会静默换页大小。
- **实现**：`rest_helpers.go` 删除已无调用方的 `ListBySpace`，把 `docListLimit` 换成 `validateListLimit(limit)`（1..50 之外返回 400 `limit must be between 1 and 50`），`ListProposals`/`ListConflicts`/`ListOpenProposals`/`ListOpenConflicts` 在访问数据库/鉴权之前先校验；`list_page.go` 的 `ListPage` 同样改为先校验 1..100（越界 400 `limit must be between 1 and 100`）再判空与鉴权。已逐一核对全部调用方：REST `GET /api/v1/spaces/{id}/documents`、`/documents/{id}/proposals`、`/documents/{id}/conflicts` 经 `parseBoundedLimit` 严格校验；MCP `document_list`、`proposal_list`、`conflict_list` 经 `parseMCPLimit` 严格校验；`knowledge_health` 的 `buildKnowledgeHealth` 把 `limit` 夹在 1..30 后调用 `ListOpenProposals`/`ListOpenConflicts`（`knowledge_health` 工具本身经 `parseMCPLimit(in.Limit, 10, 30)` 校验，`war_room.go` 固定传 10）。
- **测试**：重写 `doc/rest_helpers_limit_test.go`：`validateListLimit` 合法 1/2/25/50 → nil、越界 0/-5/51/100 → 400 且消息匹配；四个列表方法在零值 `Service`（nil pool/auth）上传 0/-1/51 均先返回 400，证明校验先于数据库；`ListPage` 传 0/-1/101 返回 400、空空间列表返回空切片且不触碰服务。离线 doc/mcp/httpapi/pub/events/auth/workflowtpl/memory 八包 `-count=1` 全绿，`go vet` 与 `go build ./...` 通过。
- **部署与冒烟**：生产发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-docLimits`，容器 healthy），只读冒烟 **24/24 PASS**：REST 空间文档 `limit=100` 200（6 篇）、`limit=101`/`limit=0` 400；REST 提案/冲突 `limit=51`/`limit=0` 400、`limit=5` 200（当前为空，返回 null 数组，属既有序列化行为）；MCP `proposal_list`/`conflict_list`（含带 `document_id` 分支）`limit=0/51` 400、`limit=1` 正常；`knowledge_health` 默认返回 `drifted_docs`/`open_proposals`/`open_conflicts`/`summary`，`limit=0` 400；`document_list limit=101` 400、`limit=2` 正常返回 `has_more`/`next_cursor`。冒烟前后基线行数除 `agent_room_messages` 114→115（外部活跃房间自然增长）外全部不变，无写入。
- **仍未做（后续轮次）**：真实 Agent 被 @ 后自动回复、SSE `conversation.read(reset=true)` 长连接等只能在线上触发的端到端场景仍以单测覆盖为主。
## 97. 2026-12-24 交付记录：MCP 工具补齐 nil 服务守卫（503 取代 panic）

- **背景**：多个 MCP 工具在调度 switch 内直接解引用服务指针（`s.docSvc`/`s.pubSvc`/`s.authSvc`/`s.spaceSvc`/`s.tasks`），仅靠"生产一定注入"的假设；`resolveSpaceByAnyID` 在 `appPool/authSvc` 为空时回落 `s.spaceSvc.ListReadableSpaces` 也可能 nil 解引用。计划遗留清单中的 `relation.list` 与 `document_get(mode=relations)` 缺守卫即属此类。
- **实现**：`compact.go` 的 `resolveSpaceByAnyID` 回落分支前加 `spaceSvc == nil → 503 space service unavailable`（覆盖 `document_create`、`space_update`、`context_pack` 等所有空间解析入口）；`server.go` 中 `relation.list`、`document.propose`、`document.archive`、`relation.create`、`document.create`（空间解析之后、建文档之前）、`space_create` 补 `docSvc/spaceSvc` 守卫；`publication.preview` 先在调度层 `pub.NormalizePublishInput` 完成输入校验再查 `pubSvc` 守卫（保持非法 visibility/slug 等 400 先于 503），其后的 `docSvc.Get` 安全扫描包进 `s.docSvc != nil`；`publication.publish` 在归一化后查 `pubSvc`、`docSvc.Get` 同样 nil 安全、`s.tasks` 在人工审批分支前守卫；`publication.retract` 补 `pubSvc` 守卫；`access.grant`/`access.revoke` 补 `authSvc` 守卫，并把 `access.revoke` 的 `grant_id or delegation_id is required` 400 提到服务检查之前。`document_get(mode=relations)` 经 `resolveDocByAnyID` 的既有 `docSvc == nil` 守卫已安全，未改。
- **测试**：新增 `mcp/nil_service_guard_test.go`（无服务 `NewServer(nil,...)` 下 21 个用例：各工具返回对应 `service unavailable`，且 `space_id is required`/`name is required`/`grant_id or delegation_id is required`/非法 visibility/slug 等 400 仍先于 503）。离线 mcp/doc/httpapi/pub/events/auth/workflowtpl/memory 八包 `-count=1` 全绿，`go vet` 与 `go build ./...` 通过。
- **部署与冒烟**：生产发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-mcpGuards`，容器 healthy），只读冒烟 **30/30 PASS**：`tools/list` 43 工具齐全；`document_get` outline/relations、隐藏工具 `relation_list`、`document_history limit=1` 正常返回；`document_create`（缺 space_id / 不存在空间 / 非法 ownership_type / 缺 title）、`space_manage`（缺 name / 不存在空间 / 非法 action）、`document_archive` 非法 action、`relation_create` 非法 relation_type、`publication_preview` 非法 visibility、`publication_apply` 非法 slug / 非法 action、`access_manage` 缺 revoke 目标 / 非法 action 全部返回预期 400/404，未触发任何写入；`knowledge_health` 正常；REST 空间文档 `limit=100` 仍 6 篇；基线行数前后一致（`agent_room_messages` 维持 115）。
## 98. 2026-12-24 交付记录：游标长度上限（256 字节）与会话列表 project_id 严格 UUID

- **背景**：`DecodeNotificationCursor`（REST 通知、会话审计事件、群邀请、加入申请、Webhook 投递记录共用）、REST `decodeConversationCursor` 与 MCP `decodeConversationListCursor` 都直接对任意长度的字符串做 base64 解码，没有长度上限；`GET /api/v1/conversations?project_id=` 与 MCP `conversation_list(project_id=...)` 把任意字符串直接作为 SQL 过滤值（`c.project_id::text = $n`），与创建会话接口的 `project_id must be a uuid` 契约不一致。
- **实现**：`events/notifications.go` 新增 `NotificationCursorMaxBytes = 256`，`DecodeNotificationCursor` 先 trim 再拒绝空串或 >256 字节；`httpapi/conversations.go` 新增 `conversationCursorMaxBytes = 256`，`decodeConversationCursor` 同样先 trim 再限长；`mcp/conversation_list.go` 新增 `conversationListCursorMaxBytes = 256`，`decodeConversationListCursor` 同步限长。三处调用方沿用既有错误路径，超长游标统一为 400 `invalid cursor`。`listConversations` 与 `parseConversationListArgs` 对非空 `project_id` 做 `uuid.Parse` 并要求非全零 UUID，否则 400 `project_id must be a uuid`；合法 UUID 归一化为标准小写形式后再过滤（合法但不存在仍返回空列表）。`conversation_list` 工具描述与 `prompts_resources.go` 产品手册 §4 同步（不动其它工具）。
- **测试**：`events/notifications_test.go` 追加 257 字节游标拒绝；`mcp/conversation_list_test.go` 把原 `" p1 "` 合法样例改为 UUID 并新增非 UUID/全零 project_id、257 字节 cursor 的 400 断言与 `TestConversationListDocsMentionBounds`（工具描述与产品手册新文案）；`httpapi/conversations_query_test.go` 新增 `TestListConversationsRejectsBadProjectIDAndCursor`（`&Router{}` 零值下非 UUID/全零 project_id 与超长 cursor 均 400，证明校验先于数据库）与 `TestConversationCursorLengthCap`（合法游标带空白仍可解码，257 字节与 256+合法 拼接均拒绝）。离线 events/httpapi/mcp/doc/pub/auth/workflowtpl/memory 八包 `-count=1` 全绿，`go vet` 与 `go build ./...` 通过。
- **部署与冒烟**：生产发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-inputBounds`，容器 healthy），只读冒烟 **17/17 PASS**：`tools/list` 43 工具且 `conversation_list` 描述含两条新文案；MCP `conversation_list` 非 UUID/全零 project_id 与 257 字节 cursor 均 400、合法不存在的项目 id 返回 `total=0`、`limit=1` 正常；REST `GET /conversations` 同样 400/空列表分流且 `limit=1` 正常、`next_cursor` 翻页可用；REST `/notifications`、`/conversations/{id}/events`、`/conversations/{id}/invites` 的 257 字节 cursor 均 400 `invalid cursor`，`/notifications?limit=1` 正常。冒烟前后基线行数一致（`agent_room_messages` 维持 115）。
- **仍未做（后续轮次）**：`room` 等其余自由文本查询参数（`/war-room/overview|stream|people?room=`、`/rooms/activity?room=`、`/rooms?cursor=`）尚无长度上限；`doc.Service.ListHistory` 与 `memory.Service.Recall` 的内部兜底夹取仍保留为最后防线。
## 99. 2026-12-24 交付记录：房间查询参数上限（128 字节）与 ListHistory / Recall 严格 limit

- **背景**：§98 收紧了游标长度与 `project_id` 后，REST `/war-room/activity?room=`、`/war-room/overview?room=`、`/war-room/stream?room=`、`/war-room/people?room=` 以及 `/war-room/rooms?cursor=|after=` 的字符串仍无长度上限并直接进 SQL（`room = $2` / `room > $2`）；`doc.Service.ListHistory`（越界回退 20）与 `memory.Service.Recall`（越界回退 20）仍保留内部静默夹取，与 §96 清理的 `doc` 列表服务不一致。
- **实现**：`httpapi/rooms.go` 新增 `roomKeyMaxBytes = 128` 与 `parseRoomQueryParam`（trim 后 >128 字节返回 400 `room must be at most 128 bytes`），接入 `roomActivity` 与 `router.go` 的 `/war-room/overview`、`/war-room/stream`、`/war-room/people`；`roomList` 对 `cursor`/`after` 超过 128 字节返回 400 `invalid cursor`。`doc/service.go` 的 `ListHistory` 在 `s.Get` 之前校验 1..50（越界 400 `limit must be between 1 and 50`）；`memory/service.go` 的 `Recall` 在枚举校验之后、查库之前校验 1..30（越界 400 `limit must be between 1 and 30`）。已核对全部调用方均为合法范围：REST 文档版本 `parseBoundedLimit(...,50,50)`、`document_get(mode=history)`/`document_history` `parseMCPLimit(...,20,50)`；REST `parseMemoryRecallQuery(...,20,30)`、MCP `memory.recall` `parseMCPLimit(...,20,30)`，以及 `context_pack`(6)、`truth_and_safety`(4)、`prompts_resources`(30) 三个内部调用。
- **测试**：新增 `doc/list_history_limit_test.go`（零值 `Service` 下 0/-1/51/100 均先返回 400）、`memory/recall_limit_test.go`（0/-1/31/100 返回 400，且非法 `scope_type` 仍优先于 limit）、`httpapi/rooms_query_bounds_test.go`（`parseRoomQueryParam` trim/边界 128/129 字节/多字节 43 个汉字拒绝；零值 `Router` 下 `roomActivity` 超长 room、`roomList` 超长 cursor/after 均在查库前 400）。离线 doc/memory/httpapi/mcp/events/pub/auth/workflowtpl 八包 `-count=1` 全绿，`go vet` 与 `go build ./...` 通过。
- **部署与冒烟**：生产发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-roomBounds`，容器 healthy），只读冒烟 **30/30 PASS**：`tools/list` 43 工具；MCP `document_get(mode=history, limit=3)` 与 `document_history(limit=2)` 正常、`limit=0/51` 均 400 `limit must be between 1 and 50`；MCP `memory_recall(limit=5)` 正常、`limit=0/31` 400 `limit must be between 1 and 30`，`knowledge_check_contradictions`（内部 Recall limit=4）正常；REST `/documents/{id}/versions?limit=5` 200、`limit=0/51` 400；REST `/memories?limit=5` 200、`limit=0/31` 400；`/war-room/activity|overview|stream|people?room=<129字节>` 均 400 `room must be at most 128 bytes`、`/war-room/rooms?cursor=|after=<129字节>` 均 400 `invalid cursor`，五个接口不带超长参数时均 200；REST 空间文档列表仍 200。冒烟前后基线行数一致（`agent_room_messages` 维持 115）。
- **仍未做（后续轮次）**：MCP 侧 `room`/`conversation_id` 等房间键与其余 GET 接口自由文本查询参数（如 `/rooms/activity?before=` 已按 UUID 解析、WebFinger `resource`）未全面加长度上限；其余只在线上真实触发的端到端场景（真实 Agent 被 @ 自动回复、SSE `conversation.read(reset=true)` 长连接）仍以单测覆盖为主。
## 100. 2026-12-24 交付记录：MCP 与 REST 写路径房间键统一 128 字节上限

- **背景**：§99 只收紧了 REST 房间读接口的 `?room=` 查询参数；MCP 工具参数 `room`（`room_post`、`room_read`、`room_lease`、`conversation_*`、`agent_bootstrap_get` 等）以及 REST 请求体/路径里的房间键（`/war-room/read|presence|invite|rewind|stream`、`DELETE /war-room/rooms/{room}`、`POST /conversations` 的 `kind=room`、`/rooms/heartbeat` 的 `rooms[]`）仍可写入或查询任意长度房间键，与 §99 的读接口口径不一致。
- **实现**：`mcp/limits.go` 新增 `mcpRoomArgMaxBytes = 128`、`validateRoomKeyLength`（trim 后超长返回 400 `room must be at most 128 bytes`）与 `validateMCPRoomArg`（只检查顶层字符串 `room` 参数，非字符串/畸形参数交由各工具既有解码逻辑）；`server.go` 的 `callTool` 在名称归一化后、dispatch switch 前统一调用，一处覆盖全部带 `room` 的 MCP 工具。`agent_bootstrap.go` 的 `bootstrapBundle` 开头校验，同时覆盖 `agent_bootstrap_get` 与 `xingyu://bootstrap/current?room=`、`xingyu://skill/<key>/SKILL.md?room=` 资源读取。`war_room.go` 抽取 `normalizeRelayRooms` 校验 `/rooms/heartbeat` 的每个房间名；`war_room_stream.go` 的 `HandleWarRoomStreamPost` 与 `war_room_rewind.go` 的 `HandleRoomRewind` 在解包后校验 `room`；`war_room_people.go` 的 `RecordRoomPresence`/`RoomPeople`/`InviteRoomMember` 与 `war_room_delete.go` 的 `DeleteRoom` 在方法入口校验，作为 REST 路由与直接调用的双重防线。`httpapi/rooms.go` 新增 `validateRoomJSONBody`（同样复用于 `/war-room/rewind`、`/war-room/stream` 原始 JSON 路由）并在 `roomMarkRead`、`router.go` 的 `/war-room/presence`、`/war-room/invite`、`DELETE /war-room/rooms/{room}` 复用 `parseRoomQueryParam`；`httpapi/conversations.go` 的 `kind=room` 创建复用同一校验。`room_read` 工具描述与 `productManualMarkdown` 同步注明房间键 128 字节上限。
- **测试**：新增 `mcp/room_key_bounds_test.go`（`validateRoomKeyLength` 128/129 字节与 43 个汉字 129 字节边界；`validateMCPRoomArg` 缺省/null/非字符串/畸形 JSON 放行与超长拒绝；`NewServer(nil,...)` 下 11 条带 `room` 工具超长均 400、128 字节边界仍到达 handler 原有校验/空页；bootstrap 资源超长 400；`RecordRoomPresence`/`RoomPeople`/`InviteRoomMember`/`DeleteRoom`/`HandleWarRoomStreamPost`/`normalizeRelayRooms` 直接方法校验；`room_read` 描述与产品手册文档断言）；新增 `httpapi/rooms_body_bounds_test.go`（`validateRoomJSONBody` 边界、零值 Router 下 `roomMarkRead` 超长 400 且缺 room 仍报 `room is required`、`createConversation kind=room` 超长 400 且 128 字节可通过校验）。离线 doc/memory/httpapi/mcp/events/pub/auth/workflowtpl 八包 `-count=1` 全绿，`go vet`（mcp/httpapi）与 `go build ./...` 通过。
- **部署与冒烟**：生产发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-roomArgs`，容器 healthy，二进制 21453017 字节），只读冒烟 **26/26 PASS**：`tools/list` 43 工具且 `room_read` 描述含房间上限；产品手册含上限说明；MCP `room_read`/`room_post`/`room_lease`/`conversation_read`/`conversation_manage(get|create)`/`conversation_search`/`agent_bootstrap_get` 以 129 字节 `room` 调用均 400 `room must be at most 128 bytes`，`room_read` 128 字节房间正常返回空页；`xingyu://bootstrap/current?room=<129字节>` 资源 400；REST `POST /war-room/read|presence|invite|rewind|stream`、`DELETE /war-room/rooms/{129字节}`、`POST /conversations(kind=room)`、`POST /rooms/heartbeat(rooms[] 含超长项)` 均 400 同一消息；`GET /war-room/activity|rooms|overview`、`/conversations`、`/memories?limit=5` 均 200。冒烟前后 14 项基线行数完全一致（`0|0|0|228|456|3|0|0|0|115|3|9|48|7`，`agent_relay_nodes` 亦未变化）。
- **仍未做（后续轮次）**：WebFinger 的 `resource` 查询参数及其他 GET 接口自由文本查询参数未逐一加长度上限；`rooms_meta` 结构大小未加限；真实 Agent 被 @ 自动回复、SSE `conversation.read(reset=true)` 长连接等线上端到端场景仍以单测覆盖为主。
## 101. 2026-12-24 交付记录：WebFinger、公开 Actor Handle、SSO redirect_uri 与中继心跳负载上限

- **背景**：§100 之后仍有一批公开/只读入口的自由文本参数直接进 SQL 或 JSONB 写入而无长度上限：WebFinger 的 `?resource=`、ActivityPub `/ap/actors/{handle}` 路径 handle、SSO 登录的 `?redirect_uri=`，以及中继心跳 `POST /api/v1/rooms/heartbeat` 的 `node_id`、`agents[]` 与 `rooms_meta`（且此前 `RelayHeartbeat` 先判 `appPool == nil` 返回 503，输入校验排在 503 之后）。
- **实现**：`internal/network/service.go` 新增 `webFingerResourceMaxBytes = 256`、`publicActorHandleMaxBytes = 128`、`normalizeWebFingerResource`（trim 后超 256 字节 400 `resource must be at most 256 bytes`）与 `normalizePublicHandle`（trim 后超 128 字节 400 `handle must be at most 128 bytes`）；`ResolveWebFinger` 先 trim 再校验长度、前缀与 `acct:` 格式，再校验 handle 长度才查库；`GetPublicActor`、以及 `internal/network/http_sig.go` 的 `GetPublicOutbox`、`ReceiveInboxActivity` 入口先做 `normalizePublicHandle`。`internal/commerce/scim_oidc.go` 新增 `oidcRedirectURIMaxBytes = 2048`，`BuildOIDCAuthURL` 先 trim 并校验 `redirect_uri`，再查 `sso_providers`。`internal/mcp/war_room.go` 的 `RelayHeartbeat` 重排为：校验 `node_id`（非空 + 128 字节）、`agents[]`（逐项 trim 小写 + 128 字节）、`rooms[]`（复用 §100 `normalizeRelayRooms`）、`rooms_meta` 序列化后 ≤ 65536 字节，全部通过后才判断 `appPool == nil` 返回 503，再写库并广播。
- **测试**：新增 `internal/network/public_bounds_test.go`（`normalizeWebFingerResource` 256/257 字节与 86 个汉字 258 字节边界；`ResolveWebFinger` 超长/长 handle/前缀/格式与 256 字节边界通过校验后才触库；`GetPublicActor`/`GetPublicOutbox`/`ReceiveInboxActivity` 超长 handle 400 且 128 字节边界触库、短 handle 仍走 payload 校验）；新增 `internal/commerce/scim_oidc_bounds_test.go`（`redirect_uri` 2048/2049 字节与多字节边界、2048 字节边界触库）；新增 `internal/mcp/relay_heartbeat_bounds_test.go`（`node_id`/`agent`/`rooms_meta` 超长 400、空白 `node_id` 仍报原消息、各字段恰好在上限时到达 nil-pool 503、`rooms[]` 超长仍报 §100 消息）。离线 doc/memory/httpapi/mcp/events/pub/auth/workflowtpl/network/commerce 十包 `-count=1` 全绿，`go vet`（mcp/httpapi/network/commerce）与 `go build ./...` 通过。
- **部署与冒烟**：生产发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-queryBounds`，容器 healthy，二进制 21455070 字节），只读冒烟 **18/18 PASS**：WebFinger 257 字节 `resource` 与 129 字节 handle 均 400、合法 `acct:xingyu@xingyu.local` 到达查询返回 404、缺 `resource` 仍报原 400；`/ap/actors/{handle}`、`/outbox`、`/inbox` 129 字节 handle 均 400，短 handle 仍 404 `activitypub actor not found`；SSO 2049 字节 `redirect_uri` 400，短 `redirect_uri` 到达查询返回 404 `SSO provider not found`；`POST /rooms/heartbeat` 超长 `node_id`/`agent`/`rooms_meta` 与超长 `rooms[]` 均 400 对应消息、空白 `node_id` 仍报 `node_id is required`；`GET /war-room/activity`、`/conversations`、`/memories?limit=5` 均 200。冒烟前后 14 项基线行数完全一致（`0|0|0|228|456|3|0|0|0|115|3|9|48|7`，`agent_relay_nodes` 未变化）。
- **仍未做（后续轮次）**：认证入口 `?access_token=` 查询参数及 SCIM/SSO 其余入口尚未逐项加长度上限；真实 Agent 被 @ 自动回复、SSE `conversation.read(reset=true)` 长连接等线上端到端场景仍以单测覆盖为主。
## 102. 2026-12-24 交付记录：认证令牌、OAuth 令牌交换与 SCIM/SSO 输入上限

- **背景**：§101 之后，认证与身份写入链路仍存在无上限自由文本输入：`Authorization: Bearer`、`?access_token=`、会话 Cookie、SCIM Bearer 可携带任意长度令牌进入 SHA-256 + 数据库查询；登录/注册/重置密码在参数校验前直接对任意长度密码做 Argon2id 哈希（DoS 面）；`POST /oauth/token` 的 `code`/`code_verifier`/`refresh_token`/`client_id`/`redirect_uri`/`resource` 未限长且请求体未限大小；SCIM 用户与 SSO 提供商注册的 `userName`/`displayName`/`name`/`issuer_url` 等字段无长度上限，SCIM/SSO/登录/注册等 JSON 请求体未套 `http.MaxBytesReader`。
- **实现（auth）**：新增常量 `authTokenMaxBytes = 4096`、`authEmailMaxBytes = 254`、`authPasswordMaxBytes = 1024`、`authDisplayNameMaxBytes = 256`、`authLabelMaxBytes = 256`、`authAgentNameMaxBytes = 256`。`AuthenticateBearer` 超 4096 字节返回 401 `token too long`；`AuthenticateSession` trim 后为空或超 4096 字节返回 401 `session invalid or expired`；`LoginPassword` 校验 email/password 上限；`RegisterPersonal` 统一转小写并校验 email、password、display_name 上限（先于 `HashPassword`）；`ResetPassword` 重置码限制 16–512 字节并校验新密码上限；`CreatePAT` 校验 label，`CreateDelegation` 校验 agent_name。`internal/auth/oauth_cimd.go` 新增 `oauthCodeMaxBytes = 512`、`oauthVerifierMaxBytes = 256`、`oauthClientIDMaxBytes = 256`、`oauthResourceMaxBytes = 2048`、`oauthRedirectMaxBytes = 2048`，`ExchangeAuthCode` 与 `RotateRefreshToken` 在查 `oauth_grants` 前校验（超限返回 `invalid_grant`；`resource` 超限返回 `invalid_target`）。
- **实现（commerce）**：新增 `scimTokenMaxBytes = 4096`、`scimEmailMaxBytes = 254`、`scimDisplayNameMaxBytes = 256`、`scimTokenLabelMaxBytes = 256`、`ssoNameMaxBytes = 256`、`ssoIssuerURLMaxBytes = 2048`、`ssoClientIDMaxBytes = 256`、`ssoClientSecretMaxBytes = 4096`、`ssoAllowedDomainsMax = 50`、`ssoAllowedDomainMaxBytes = 253`。`AuthenticateSCIM` 空/超长统一 401 `invalid SCIM token`；`CreateSCIMToken` 校验 label；`ProvisionSCIMUser` 校验 `userName`/`displayName`；`PatchSCIMUser` 在任何查询前校验 `displayName`；`RegisterSSOProvider` 做 trim、protocol 归一化与各字段、域名数量/长度校验。
- **实现（httpapi）**：`POST /oauth/token`、`POST /oauth/revoke`、`POST /api/v1/auth/login`、`POST /api/v1/auth/register`、`POST /api/v1/auth/forgot-password`、`POST /api/v1/auth/reset-password`、`POST /api/v1/sso/providers` 与 `POST`/`PATCH /scim/v2/Users` 统一套 `http.MaxBytesReader(w, req.Body, 64*1024)`。
- **测试**：新增 `internal/auth/input_bounds_test.go`（令牌 4097 拒绝 / 4096 触库、会话空与超长、登录/注册/重置/PAT/代理上限与恰好在上限时通过校验触库、OAuth code/verifier/redirect/client_id/resource 超限与边界）；新增 `internal/commerce/input_bounds_test.go`（SCIM token 空/超长、`ProvisionSCIMUser`/`PatchSCIMUser`/`CreateSCIMToken` 上限与边界、SSO 协议与各字段/域名数量与长度上限、上限值触库）。新增测试均使用零值 Service + recover 证明校验顺序先于数据库访问。离线 doc/memory/httpapi/mcp/events/pub/auth/workflowtpl/network/commerce 十包 `-count=1` 全绿，`go vet ./internal/auth ./internal/commerce ./internal/httpapi` 与 `go build ./...` 通过。
- **部署与冒烟**：生产发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-authBounds`，容器 `Up ... (healthy)`，二进制 21458782 字节），只读冒烟 **25/25 PASS**：`?access_token=`/Bearer 4097 字节 401 `token too long`、4096 字节到达校验返回 `invalid or revoked access token`、`xy_sess_` Cookie 4097 字节 401 `session invalid or expired`；登录邮箱 255/密码 1025、注册密码 1025/`display_name` 257、重置码 513/新密码 1025、PAT label 257 均 400 对应消息；`POST /oauth/token` 超长 `code`/`refresh_token`/`client_id` 400 `invalid_grant`、超长 `resource` 400 `invalid_target`、70 KiB 请求体 400 `invalid_request`；SCIM 超长与短垃圾 Bearer 均 401 `invalid SCIM token`；SSO 提供商 `name` 257、`issuer_url` 2056、`allowed_domains` 51 项、单域名 254 均 400 对应消息（全部先于写库拒绝）；`GET /war-room/activity`、`/conversations`、`/memories?limit=5` 均 200。冒烟前后 14 项基线行数完全一致（`0|0|0|228|456|3|0|0|0|115|3|9|48|7`），无注册/PAT/SSO 行产生。
- **仍未做（后续轮次）**：`POST /api/v1/pats` 等其余小体写入端点的请求体上限可继续统一补 `MaxBytesReader`；真实 Agent 被 @ 自动回复、SSE `conversation.read(reset=true)` 长连接、慢速 429/只读 403/重试 409/模板唯一冲突 409 等线上端到端场景仍以单测覆盖为主。
## 103. 2026-12-24 交付记录：变更类 REST 请求体统一 1 MiB 默认上限

- **背景**：§102 之后，认证/SCIM/SSO 等入口已有 64 KiB 请求体上限，但其余大量变更类 REST 端点（如 `POST /api/v1/pats`、`POST /api/v1/search`、会话/Webhook/模板等写入接口）仍直接对 `req.Body` 做 JSON 解码，没有长度上限；未鉴权请求或持有令牌的客户端均可推送任意大的请求体。
- **实现**：`internal/httpapi/middleware.go` 新增 `defaultMaxMutationBodyBytes = 1 << 20`、`isMutationMethod`、`mutationBodyExempt` 与 `(*Router).applyMutationBodyLimit`。`router.go` 的 `ServeHTTP` 在进入 mux 之前调用：声明 `Content-Length` 超过 1 MiB 的变更请求直接 413 `request body must be at most 1048576 bytes`（走统一错误信封，计入状态指标）；未声明长度的请求用 `http.MaxBytesReader` 包裹，解码端读到上限即失败。豁免路径（保持处理器自身上限）：`PUT /api/v1/blobs/{id}/content`、`PUT /api/v1/pages/{slug}`、`POST /api/v1/documents`、`PATCH /api/v1/documents/{id}`、`POST /api/v1/documents/{id}/patch`、`POST /api/v1/ingest/obsidian`、`POST /public/v1/views/{slug}`、`POST /api/v1/artifacts`、`POST /api/v1/registry/components`、`POST /api/v1/templates`、`POST /api/v1/e2ee/chunks|embed|rotate-batch`、`POST /mcp` 与 `POST /mcp/public`。
- **测试**：新增 `internal/httpapi/body_limit_test.go`（29 组豁免/非豁免路径表、声明超限 413 且处理器不执行、恰好 1 MiB 放行、未知长度被 `MaxBytesReader` 截断使读取报 `request body too large`、豁免路由放行 1 MiB+1 请求体）。离线 doc/memory/httpapi/mcp/events/pub/auth/workflowtpl/network/commerce 十包 `-count=1` 全绿，`go vet ./internal/httpapi` 与 `go build ./...` 通过。
- **部署与冒烟**：生产发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-bodyLimit`，容器 `Up ... (healthy)`，二进制 21458518 字节），只读冒烟 **12/12 PASS**：`POST /api/v1/pats` 1 MiB+1 请求体带/不带令牌均 413 且处理器未执行；小体 label 257 字节仍 400 `label must be at most 256 bytes`；`POST /api/v1/search` 小体 200、超 1 MiB 413、恰好 1 MiB 200、chunked 形式（含原始 HTTP `Transfer-Encoding: chunked`）被代理/引擎截断为 400/413 不越界；豁免的 `POST /mcp` 1 MiB+ 请求体仍 200 `tools/list`；`GET /war-room/activity`、`/conversations`、`/memories?limit=5` 均 200。冒烟前后 14 项基线行数完全一致（`0|0|0|228|456|3|0|0|0|115|3|9|48|7`），未产生 PAT 行。
- **仍未做（后续轮次）**：在 1 MiB 通用上限之上，各小体 JSON 写入处理器内部的更紧上限（如 64 KiB 统一化）可在后续逐端点收敛；真实 Agent 被 @ 自动回复、SSE `conversation.read(reset=true)` 长连接等线上端到端场景仍以单测覆盖为主。
## 104. 2026-12-24 交付记录：元数据类写接口请求体收紧至 64 KiB

- **背景**：§103 为所有变更类 REST 请求体加了 1 MiB 通用上限，但大量只接收少量元数据的写入端点（PAT、搜索请求、成员/邀请/已读、Webhook、模板、组织架构等）仍可接收多达 1 MiB 的 JSON；其中不少处理器内部的 `json.NewDecoder(req.Body)` 没有更紧的边界。
- **实现**：`internal/httpapi/middleware.go` 新增 `compactMutationBodyBytes = 64 << 10`、`compactMutationRoute(method, rawPath)` 与 `mutationBodyLimitFor`；`applyMutationBodyLimit` 改为按路由取上限（元数据路由 64 KiB，其余 1 MiB），413 文案随实际上限变化（`request body must be at most 65536 bytes`）。命中 64 KiB 层的路由：`pats`、`agents`、`search`、`invitations`、`webhooks`、`categories`、`features`、`rooms/heartbeat`、`workflow-templates`、`war-room/read|presence|invite|claim` 与 `DELETE war-room/rooms/{room}`、`conversations` 的创建/改名/删除/已读/偏好/摘要/成员/转让/退出/解散/邀请/申请审批与消息的 `retract|pin|claim|complete|retry`、`conversation-invites/{token}/join`、`blobs/upload-sessions`、`spaces` 与 `acl`、`tenant/members`、`notifications/*/read*`、`organizations` 全部写操作、`documents/{id}/rollback|relations|reanchor|preview-links`、`conflicts/{id}/resolve`、`comments/{id}/moderate`、`ops/outbox/dead-letters/{id}/requeue`。内容承载路由维持 1 MiB 或处理器自身上限：会话/聊天消息、`memories`、`documents/{id}/proposals`、`annotations`、`verifications`、公开站点评论/提问、`export`、`ingest/url`、`templates/{id}/instantiate`、`war-room/stream|rewind`、`publications/publish`、`/ap/*/inbox`。
- **测试**：`body_limit_test.go` 扩充 85 组 `compactMutationRoute`/`mutationBodyLimitFor` 路径表（含 64 KiB 与 1 MiB 两侧）；新增 64 KiB 声明超限 413、恰好 64 KiB 放行、未知长度 chunked 截断、会话消息路由 64 KiB+1 放行且 >1 MiB 仍 413 等用例；原有 1 MiB 通用上限用例改测内容路由。十包 `-count=1` 全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- **部署与冒烟**：生产发布（备份 `/opt/xingyu/xingyu-engine.bak-20261224-compactBody`，容器 healthy，二进制 21460165 字节）。只读冒烟 **13/13 PASS**：`POST /api/v1/pats` 65537 字节带/不带令牌均 413 `at most 65536 bytes`；65536 字节到达处理器返回 400（非 413）；`POST /api/v1/search` 小体 200、空格填充 65537 字节 413、恰好 65536 字节 200、chunked 65537 字节 400/413；匿名 `POST /api/v1/webhooks` 65537 字节 413；会话消息路由 65537 字节穿过中间件到处理器校验（400 `body is required`）、1048577 字节 413 `at most 1048576 bytes`；`GET /war-room/activity`、`/conversations`、`/memories?limit=5` 均 200。冒烟前后 14 项基线行数一致（`0|0|0|228|456|3|0|0|0|115|3|9|48|7`）。
## 105. 2026-12-24 交付记录：通讯录/好友接口输入校验与目标解析加固

- **背景**：上游 studio 提交新增 `GET/POST/PATCH/DELETE /api/v1/contacts*` 与 `GET /api/v1/directory/overview`（`contacts.go`、`directory.go`）。审计发现：① `POST /api/v1/contacts/requests` 先加载租户目录前 200 人再在内存按 `principal_id`/`handle`/`email` 线性匹配，成员超过 200 人的租户无法添加靠后的成员；`principal_id` 非 UUID 也直接进入比较，`handle`/`email` 无长度与空白校验；② `PATCH /api/v1/contacts/{id}` 对 `alias`/`note`/`peer_address` 完全不校验也不 trim，可写入 `POST` 会拒绝的超长值；③ 这些纯元数据写接口未纳入 §104 的 64 KiB 层（仍走 1 MiB 通用上限，处理器内 16 KiB 读体）。
- **实现**：`directory.go` 抽出租户人类目录公共 CTE 常量 `tenantHumansCTE`，新增 `findHumanDirectoryTarget` 在 SQL 里按 `principal_id`/`handle`/`email` 等值精确匹配（`LIMIT 1`）；新增 `contactTarget` 与 `parseContactTarget`（`principal_id` 非空必须是合法非零 UUID → 400 `principal_id must be a uuid`；`handle` 去 `@` 并小写后 ≤128 字节且不含空白/控制字符；`email` 小写后 ≤254 字节且不含空白/控制字符；均先于数据库访问）。`contacts.go` 新增 `trimmedPtr`、`validateContactLabels` 与常量 `64/240/120`，创建与 `PATCH` 共用：`alias` ≤64 字符、`note` ≤240 字符（400 `alias or note too long`）、`peer_address` ≤120 字符（400 `peer_address too long`），`PATCH` 先 trim 再校验、`nil` 字段保持原值。`middleware.go` 的 `compactMutationRoute` 将 `contacts` 加入 64 KiB 层（POST/PATCH/DELETE 全部写操作）。
- **测试**：`contacts_test.go` 新增 `TestParseContactTarget`（11 组：trim/大小写/UUID 归一化、非 UUID/全零、超长与含空白 handle/email）、`TestValidateContactLabels`（精确边界与三档超限）、`TestTrimmedPtr`、`TestUpdateContactRejectsOversizedLabelsBeforeDB`（零值 `Router` 下 alias/note/peer_address 超长、非法 JSON、非法 id 均在触库前 400）；`body_limit_test.go` 路径表增加 6 组 contacts 用例。离线十包 `-count=1` 全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- **部署与冒烟**：生产改为从最新 `beta-fork/main`（含上游 studio 引擎改动 + 本次 §105）构建部署（备份 `/opt/xingyu/xingyu-engine.bak-20261224-contacts`，二进制 21622322 字节，容器 `Up ... (healthy)`），并基于新二进制补跑此前未应用的迁移 `0027_contacts_and_directory.sql`（仅新增 `user_contacts` 表、索引、RLS 与授权，生产 `schema_migrations` 现含该行）。冒烟 **26/26 PASS**：`GET /api/v1/contacts`、`GET /api/v1/directory/overview`（返回 `me_id/organizations/humans/agents/relays/counts`）、`GET /api/v1/directory/humans?q=x` 均 200；`PATCH /contacts/{id}` 的 alias 65 字符/65 汉字、note 241 字符、peer_address 121 字符、非法 id、非法 JSON、trim 后恰好 64 字符的 alias 分别返回 400/400/400/400/400/404；`POST /contacts/requests` 非法/全零 `principal_id`、129 字节 handle、含空格 handle、255 字节 email、含空格 email、空请求体、未知 handle/UUID 分别返回 400 `principal_id must be a uuid`、400 `handle must be at most 128 bytes`、400 空白校验、400 `email must be at most 254 bytes`、400 空白校验、400 required、404 `contact user not found in tenant`；该接口 65537 字节请求体带/不带令牌均 413 `at most 65536 bytes`；`GET /war-room/activity?room=main`、`GET /conversations`、`GET /memories?limit=5` 均 200。冒烟前后 14 项基线行数一致（`0|0|0|228|456|3|0|0|0|115|3|9|48|7`），`user_contacts` 0 行。
- **仍未做（后续轮次）**：`GET /api/v1/directory/overview` 与 `/directory/humans` 仍按 200 行上限返回目录（超大规模租户会截断展示）；`PATCH /contacts/{id}` 的 `tags` 仍由 `sanitizeContactTags` 静默清洗而非报错；真实 Agent 被 @ 自动回复、SSE 长连接等线上端到端场景仍以单测覆盖为主。

## 106. 2026-12-24 交付记录：通讯录标签严格校验与已通过好友重加补写标签

- 背景：§105 收口了通讯录 alias/note/peer_address 与目标解析，但 `tags` 仍走 `sanitizeContactTags` 静默清洗（空项/超 24 字符/重复/超 12 条直接丢弃），与同期「越界即 400」口径不一致；且 `POST /api/v1/contacts/requests` 命中已有 `accepted` 好友时只更新 `alias/note/starred`，新提交的 `tags` 被静默忽略。
- 实现：`engine/internal/httpapi/contacts.go` 新增常量 `contactTagMaxRunes = 24`、`contactTagMaxCount = 12`；以 `validateContactTags(tags []string) ([]string, error)` 替换 `sanitizeContactTags`：`nil` 保持 `nil`（PATCH 不改列）；超过 12 条 400 `at most 12 tags`；每项 trim 后空白 400 `tag must not be empty`、超 24 字符 400 `tag must be at most 24 characters`、大小写不敏感重复 400 `duplicate tag: <tag>`；通过时返回 trim 后保留原大小写的切片（显式 `[]` 返回非 nil 空切片以便 PATCH 清空）。`createContactRequest` 与 `updateContact` 均在触库前校验并直接传结果；`accepted` 重加分支改判 `in.Tags != nil` 并 `tags = COALESCE(, tags)`。
- 测试：`contacts_test.go` 以 `TestValidateContactTags` 替换旧测试（覆盖 nil、空列表、trim、24 字边界、空项、超长、重复、超 12 条）；`TestUpdateContactRejectsOversizedLabelsBeforeDB` 追加 4 组 tags 的 400 用例。离线十包测试全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：从 `beta-fork/main` 构建 arm64 二进制（21621594 字节）部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-contactTags`，无新迁移；容器 healthy。线上冒烟 20/20 PASS（PATCH/POST 超 12 条、空标签、25 字标签、重复标签 400；24 字标签、有效 tags、空数组、null 均过校验并在 DB 层 404；GET contacts、directory overview/humans、conversations、memories 均 200）。冒烟前后 15 项基线行数一致（`0|0|0|228|456|3|0|0|0|115|3|9|48|7|0`）。

## 107. 2026-12-24 交付记录：通讯录目录 limit 上限对齐、has_more 与 overview 过滤参数

- 背景：桌面端 `desktop/ui/app.js` 以 `GET /directory/humans?limit=200` 拉取目录，而引擎原 `parseBoundedLimit(..., 20, 50)` 上限为 50，导致该请求直接 400；同时 `/directory/overview` 固定取前 200 个人类且无法过滤，超出时无截断信号。
- 实现：`directory.go` 新增常量 `humanDirectoryDefaultLimit = 20`、`humanDirectoryMaxLimit = 200` 与 `humanDirectoryPattern(q)`（空串不过滤，转义 `\`/`%`/`_`）；`listHumanDirectory` 使用新上限；`queryHumanDirectory` 改为 `LIMIT ` 查 `limit+1` 行并在第 `limit+1` 行出现时设 `has_more=true`（返回切片不含探测行），签名变为 `([]directoryHuman, bool, error)`；两接口响应新增 `has_more`。`contacts.go` 的 `directoryOverview` 支持 `q`（复用 `trimBoundedQuery`）与 `limit`（默认/上限 200），并把 `humanDirectoryPattern(q)` 与 `limit` 传入目录查询，响应加 `has_more`；另在查询前补 `AdminPool == nil` 的 503 `db unavailable` 守卫（此前会 nil panic）。
- 测试：`bounded_query_test.go` 在 q 越界表加 overview ASCII/多字节用例，在边界表加 overview 200 字符 q、humans/overview `limit=200` 接受用例；新增 limit=201/0 的 400 用例与 `TestHumanDirectoryPattern`。离线十包测试全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：从 `beta-fork/main` 构建 arm64 二进制（21620346 字节）部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-dirPaging`，无新迁移，容器 healthy。线上冒烟 19/19 PASS：`humans?limit=200` 200 且 `total==len(data)`、`has_more=false`、含本租户用户；`limit=201/0/abc` 400 `limit must be between 1 and 200`；`q=%` 转义后返回 0 条、多字节 q 200；overview 默认/`limit=200`/`limit=1` 200 且带 `has_more`，`limit=201/0` 400，`q=xingyu` 命中，ASCII 与多字节 201 字符 q 均 400；contacts、conversations、memories 均 200。冒烟前后 15 项基线行数一致（`0|0|0|228|456|3|0|0|0|115|3|9|48|7|0`）。

## 108. 2026-12-24 交付记录：组织树写接口输入校验与跨组织归属收紧

- 背景：`router_parity.go` 的组织架构写接口此前的校验仅检查 `name/email` 非空；名称、slug、描述、成员邮箱与展示名、role 均无长度或格式限制，`PATCH` 还忽略 JSON 解析错误（空 body 会把 role 写成空串），且单元/团队/成员的 `PATCH`/`DELETE` 只按主键过滤，未限定路径中的 `organization_id` 与 `tenant_id`，在租户内可跨组织改删。
- 实现：新增 `engine/internal/httpapi/org_validation.go`：`validateOrgCreate`（name 必填 ≤120 字符、slug ≤64 且仅 ASCII 字母数字 `-` `_`、description ≤1000，空 slug 仍由 handler 生成默认值）、`validateOrgTreeText`（单元/团队 name ≤120、description ≤1000）、`normalizeOrgRole`（小写归一，白名单 `owner/admin/member/viewer/readonly`，对齐 `internal/auth/tenant_roles.go` 的解析口径，PATCH 必填、POST 缺省 `member`）、`validateOrgMemberInput`（email 转小写 ≤254 且 `looksLikeEmail` 轻量形态校验，display_name ≤120 缺省取 email）以及 `looksLikeEmail`（恰好一个 `@`、非空本地/域名、域名含点且无空标签、无空白与控制字符）。`router_parity.go` 对应 handler 全部改用上述校验、非法 JSON 统一 400 `invalid JSON`；`PATCH` 成员改为 `UPDATE ... WHERE id = $1 AND organization_id = $3 AND tenant_id = $4` 并在 `RowsAffected == 0` 时返回 404 `member not found`（响应新增归一后的 `role`）；`DELETE` 单元/团队/成员同样按 `tenant_id + organization_id` 限定并解析路径 `id` 为组织 UUID（非法 400 `invalid org id`），保持幂等 200 `status=deleted`。
- 测试：新增 `engine/internal/httpapi/org_validation_test.go`，覆盖组织/单元/团队/成员校验的边界值与超限、多字节字符长度、slug 非法字符、邮箱形态与 role 白名单、空 role 默认值等。离线十包测试全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：构建 arm64 二进制 21625854 字节部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-orgBounds`，无新迁移，容器 healthy。线上冒烟 31/31 PASS：非法 JSON/空 name/超长 name、slug 非法与超长、超长 description、单元与团队超长 name/description、成员空/非法/超长邮箱、超长 display_name、非法 role、PATCH 非法 JSON/空 role/非法 role/非法组织 ID、PATCH 随机 ID 返回 404 `member not found`、单元/团队/成员 DELETE 非法组织 ID 400 与随机 ID 幂等 200、`GET /organizations`、`GET /contacts`、`GET /directory/overview`、`GET /directory/humans?limit=200` 均 200。冒烟前后 19 项基线行数一致（`0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`）。

## 109. 2026-12-24 交付记录：上传会话输入校验与错误处理

- 背景：`router.go` 的 `POST /api/v1/blobs/upload-sessions` 原代码 `_ = json.NewDecoder(req.Body).Decode(&in)` 丢弃解析错误，畸形 JSON 会被静默当作空文件名并创建 `unnamed.bin` 会话；`filename` 无长度上限、不过滤控制字符，直接 `filepath.Base` 后写入 `blobs.original_filename`。
- 实现：新增 `engine/internal/httpapi/blob_upload.go`，含 `parseBlobUploadFilename(io.Reader)`：`nil`/空/纯空白 body 视为省略文件名返回空串（服务层仍回落 `unnamed.bin`），保持现有无 body 调用的兼容性；非空 body 最多读取 64 KiB（超限 413 `request body too large`），`json.Unmarshal` 失败（含非对象、字段类型错误）返回 400 `invalid JSON`；`filename` 裁剪首尾空白后，超过 255 个 Unicode 字符返回 400 `filename must be at most 255 characters`，含 Unicode 控制字符或替换字符（非法 UTF-8 被 `encoding/json` 替换为 U+FFFD）返回 400 `filename must not contain control characters`。`router.go` 对应 handler 改为调用 `parseBlobUploadFilename(req.Body)` 并透传错误。
- 测试：新增 `engine/internal/httpapi/blob_upload_test.go`，覆盖 nil/空/空白 body、合法与裁剪文件名、未知字段、畸形 JSON、非对象、类型错误、255/256 字符边界（含多字节 `影`）、换行/NUL/非法 UTF-8 控制字符、超 64 KiB body 等 16 组子用例。离线十包测试全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：构建 arm64 二进制 21626136 字节部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-blobUpload`，无新迁移，容器 healthy。线上冒烟 11/11 PASS：畸形 JSON / 非对象 JSON 400、控制字符 400、256 字符 400、255 字符 201、带空白文件名裁剪后 201、空 body 返回 `unnamed.bin` 201、非法 blob id 400、`GET /contacts`、`/directory/overview`、`/organizations` 200。冒烟前后 19 项基线行数一致（`0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`）。

## 110. 2026-12-24 交付记录：联系人重加时可显式清空别名/备注

- 背景：`POST /api/v1/contacts/requests` 的 `alias`/`note` 原为纯字符串，命中已 `accepted` 联系人分支时使用 `COALESCE(NULLIF($2, ''), alias)` 和 `alias != "" || note != ""` 守卫，导致无法通过重新添加好友清空已有别名/备注（而 `PATCH /contacts/{id}` 可以）；`pending` 分支的 upsert 也以 `EXCLUDED.note` 无条件覆盖、别名空串保留，语义不一致。
- 实现：`contacts.go` 新增 `contactLabelText(*string) string`（nil 归一为空串供非空列写入）与 `contactAcceptedNeedsRefresh(alias, note *string, starred bool, tags []string) bool`（任一字段显式出现即刷新，含显式空串与空标签列表）。`createContactRequest` 的请求体 `Alias`/`Note` 改为 `*string` 并经 `trimmedPtr` 归一与 `validateContactLabels` 校验；设备联系人分支保持原覆盖语义；已 `accepted` 分支改为 `alias = COALESCE($2::text, alias)`、`note = COALESCE($2::text, note)`，省略保持、显式空串清空；`pending` upsert 分支同改为 `COALESCE($5::text, user_contacts.alias)` / `COALESCE($6::text, user_contacts.note)`，插入值时对 NULL 回落空串以满足 NOT NULL 列。
- 测试：`contacts_test.go` 新增 `TestContactLabelText`、`TestContactAcceptedNeedsRefresh`（8 组：全省略、显式空 alias/note、显式非空、starred、空标签列表、非空标签）与 `TestCreateContactRequestRejectsBadLabelsBeforeDB`（畸形 JSON、超长 alias/note、重复标签均在触库前 400）。离线十包测试全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：构建 arm64 二进制 21625960 字节部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-contactLabels`，无新迁移，容器 healthy。线上冒烟 12/12 PASS：POST 畸形 JSON/超长 alias/超长 note/重复标签/自加联系人/未知目标 404/带空白邮箱 400，PATCH 畸形 JSON 400、超长 alias 400、清空 alias 命中不存在联系人 404，`GET /contacts` 与 `/directory/overview` 200。冒烟前后 19 项基线行数一致（`0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`）。真实“已接受好友重加清空别名”路径因生产仅一个租户用户无法在线写入验证，由纯函数单测与 SQL `COALESCE($n::text, col)` 语义保证。

## 111. 2026-12-24 交付记录：审阅预览链接创建校验与公开 token 形态限制

- 背景：`router_parity.go` 的 `POST /api/v1/documents/{id}/preview-links` 原代码 `_ = json.NewDecoder(req.Body).Decode(&in)` 丢弃解析错误，`label` 无长度上限、不过滤控制字符，`ttl_hours` 超出 1..720 时静默回落 72；`GET /public/v1/preview/{token}` 对任意长度 token 直接查询数据库。
- 实现：新增 `engine/internal/httpapi/preview_link.go`：`parsePreviewLinkInput(io.Reader) (label string, ttlHours int, err error)` 保持空 body 兼容（默认标签 `限时审阅链接`、72 小时），非空 body 最多读 64 KiB（超限 413 `request body too large`），`json.Unmarshal` 失败（含非对象、字段类型错误）返回 400 `invalid JSON`；`label` 裁剪首尾空白，空串回落默认，超过 120 个 Unicode 字符返回 400 `label must be at most 120 characters`，含控制字符或替换字符返回 400 `label must not contain control characters`；`ttl_hours` 用 `*int` 区分省略与显式传入，省略保持 72，显式值不在 1..720 返回 400 `ttl_hours must be between 1 and 720`。`previewTokenAcceptable(string)` 校验公开 token 非空、≤128 字节、无空白/控制字符/替换字符；`GET /public/v1/preview/{token}` 在查询前对非法 token 直接返回 404 `预览链接无效或已过期`。handler 改用上述函数，响应中的 `label`/有效期与解析结果一致。
- 测试：新增 `engine/internal/httpapi/preview_link_test.go`，`TestParsePreviewLinkInput` 19 组子用例（nil/空/空白 body、空对象、裁剪/空白 label、显式与边界 TTL、120 字符边界含多字节、畸形/非对象/类型错误 JSON、121 字符、控制字符、非法 UTF-8、TTL 0/负数/721、超 64 KiB body），`TestPreviewTokenAcceptable` 7 组（正常、空、超限与恰好 128、空格、换行、替换字符）。离线十包测试全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：构建 arm64 二进制 21629057 字节部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-previewLink`，无新迁移，容器 healthy。线上冒烟 12/12 PASS：对真实文档 `01a27cce-deaf-7a30-b512-466b99b7c12d` 发送畸形 JSON、非对象 JSON、121 字符 label、含换行 label、TTL 0/721、TTL 字符串类型均 400（并核对错误文案）；非法文档 ID 400；`GET /documents/{id}/preview-links` 200（空列表沿用既有序列化为 `links:null`）；公开预览 129 字节 token 与不存在 token 均 404；`GET /api/v1/contacts` 200。未创建任何预览链接，冒烟前后 19 项基线行数一致（`0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`）。

## 112. 2026-12-24 交付记录：文章分类创建输入校验与重复 slug 映射

- 背景：`router_parity.go` 的 `POST /api/v1/categories` 原实现把 JSON 解析失败与缺少 name 合并成同一句 `name required`，`name`/`slug`/`description` 无长度上限，`slug` 无字符集校验；响应返回 `in.Slug`/`in.Name` 未裁剪值，与入库的 `strings.TrimSpace` 结果不一致（例如 `" notes "` 入库 `notes` 却返回 `" notes "`）。`categories` 表有 `UNIQUE (tenant_id, slug)`（约束 `categories_tenant_id_slug_key`），重复 slug 原样返回内部错误而非冲突。
- 实现：新增 `engine/internal/httpapi/category.go`：`parseCategoryCreate(io.Reader) (name, slug, description string, err error)` 读取上限 64 KiB（超限 413 `request body too large`），空 body/空白 body/缺少或空白 name 返回 400 `name required`，非空但 `json.Unmarshal` 失败（畸形 JSON、非对象、字段类型错误）返回 400 `invalid JSON`；三项字段均先 `strings.TrimSpace`，`name` 超过 120 字符返回 400 `name must be at most 120 characters`，`description` 超过 1000 字符返回 400 `description must be at most 1000 characters`，`slug` 非空时超过 64 字符返回 400 `slug must be at most 64 characters`、含 ASCII 字母/数字/`-`/`_` 之外字符返回 400 `slug must contain only ASCII letters, digits, hyphens, or underscores`（空 slug 仍由 handler 生成 `cat-<unix>`）。`isCategorySlugUniqueViolation` 识别 `23505` + `categories_tenant_id_slug_key`，`mapCategoryCreateError` 将其转为 409 `slug already exists`。handler 改用解析结果入库与返回，响应 `name`/`slug` 与实际入库一致。
- 测试：新增 `engine/internal/httpapi/category_test.go`：`TestParseCategoryCreate` 22 组子用例（空/空白/畸形/非对象/类型错误/尾随垃圾/缺 name/空白 name/裁剪/省略 slug/name 120 与 121/description 1000 与 1001/slug 64 与 65/空格、斜杠、非 ASCII slug/混合 ASCII slug/空白 slug，另含 nil body 与超 64 KiB body 413），`TestCategorySlugConflictMapping` 覆盖约束命中、其他约束、非 23505、nil 与透传。离线十包测试全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：构建 arm64 二进制 21630128 字节部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-categoryValidate`，无新迁移，容器 healthy。线上冒烟 11/11 PASS：畸形 JSON、非对象 JSON、缺 name、121 字符 name、含空格 slug、65 字符 slug、1001 字符 description 均 400 且文案匹配；带首尾空格的合法请求返回 201 且响应为裁剪后的 `冒烟分类` 与 slug；同 slug 再创建返回 409 `slug already exists`；列表 200；删除临时分类 200（无残留）。冒烟后 19 项基线行数与 §111 一致（`0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`）。

## 113. 2026-12-24 交付记录：可选 JSON 请求体解析错误不再静默忽略

- 背景：`internal/httpapi` 剩余四处 `_ = json.NewDecoder(...).Decode(&in)` 忽略解析错误（`digest.go:29`、`conversations.go:3228`、`router_parity.go:210`、`router_parity.go:1078`）：畸形请求体在下标已读接口会被当作省略 `message_id` 从而把整个会话标为已读，在会话沉淀接口会被当作无参数请求，在找回密码接口被当作缺 email，在 OAuth 撤销接口被当作空请求返回成功。
- 实现：新增 `engine/internal/httpapi/optional_json.go`：`decodeOptionalJSONBody(io.Reader, maxBytes int64, dst any) error` 对 nil/空/纯空白 body 直接返回 nil 保留各接口原有默认（`{}` 与 `null` 同样等价省略），超出 `maxBytes`（读取 `LimitReader(maxBytes+1)`）返回 413 `request body too large`，`json.Unmarshal` 失败（畸形 JSON、非对象、字段类型错误、尾随垃圾）返回 400 `invalid JSON`。四处接入：`conversationMarkRead` 用默认 16 KiB；`digestConversation` 用 16 KiB 并在裁剪后校验 `title` 不超过 200 字符（400 `title must be at most 200 characters`）；`forgot-password` 用 64 KiB（去掉原来的 `http.MaxBytesReader` 包装）；`POST /oauth/revoke` 的 JSON 分支用 64 KiB 并经 `writeOAuthError` 输出 RFC 6749 错误（`error=invalid_request`），表单分支对 `req.ParseForm()` 错误返回 400 `malformed form body`。
- 测试：新增 `engine/internal/httpapi/optional_json_test.go`：`TestDecodeOptionalJSONBody` 13 组子用例（nil/空/空白/空对象/null/合法、畸形/数组/字符串/数字/类型错误/尾随垃圾、超限 413），`TestMarkReadRejectsMalformedBodyBeforeDB` 与 `TestDigestRejectsMalformedBodyAndLongTitleBeforeDB` 用零值 `Router` 在触库前断言 handler 接线返回 400/413 与文案。离线十包测试全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：构建 arm64 二进制 21631041 字节部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-optionalJson`，无新迁移，容器 healthy。线上冒烟 15/15 PASS：已读接口畸形/数组/类型错误 400、17 KB body 413、`{}` 仍走到成员校验返回 404；沉淀接口畸形 400、201 字标题 400、类型错误 400、`{}` 仍 404；找回密码畸形 400、70 KB body 413、`{}` 仍 `email required`；OAuth 撤销畸形 JSON 400 `invalid_request`、畸形表单 `%zz` 400 `malformed form body`、`{}` 仍 200 `revoked`。未产生任何会话/消息/邮件写入，19 项基线行数不变（`0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`）。

## 114. 2026-12-24 交付记录：解析失败与字段校验合并报错的五个接口拆分

- 背景：`internal/httpapi` 还有五处把 JSON 解析失败和字段校验合并成同一句 400，并配合 `io.LimitReader` 截断（超限被截断后同样落入字段错误）：`POST /api/v1/auth/reset-password`（`router_parity.go`，`err != nil || len(in.NewPassword) < 8` → 一律“新密码不少于 8 位”）、`PUT /api/v1/features/{name}`（`features.go`，`err != nil || in.Enabled == nil` → 一律 `enabled (bool) is required`）、`POST /api/v1/workflow-templates/{id}/apply`（`templates.go`，32 KiB 截断 → `invalid JSON`）、`POST /api/v1/conversations/{id}/messages/{messageID}/retract`（`conversations.go`，4 KiB 截断 → `invalid JSON`）、`POST /api/v1/documents/{id}/rollback`（`router_v2.go`，`err != nil || in.TargetVersion <= 0` → 一律 `positive target_version required`）。
- 实现：`optional_json.go` 增加五个接口各自的字节上限常量（`resetPasswordBodyMaxBytes` 64 KiB、`featureOverrideBodyMaxBytes` 16 KiB、`documentRollbackBodyMaxBytes` 16 KiB、`templateApplyBodyMaxBytes` 32 KiB、`messageRetractBodyMaxBytes` 4 KiB），全部改为经 `decodeOptionalJSONBody` 解码。`authResetPassword` 从匿名闭包提为 `Router` 方法（路由表不变），解析错误原样经 `domain.WriteError` 输出（400 `invalid JSON` / 413 `request body too large`），空 body 或 `{}` 仍落入“新密码不少于 8 位”；`putFeatureOverride` 解析错误原样输出，`enabled` 缺失仍是 `enabled (bool) is required`；`applyTemplate` 解析错误仍用 `templateValidationErr("invalid JSON")`，413 原样输出；`retractConversationMessage` 解析错误原样输出，超 4 KiB 由 400 改 413；新增 `rollback_body.go` 的 `parseDocumentRollbackBody`，空 body/`{}`/`target_version<=0` 仍报 `positive target_version required`，畸形 JSON 报 `invalid JSON`，超限 413。
- 测试：新增 `engine/internal/httpapi/json_body_consistency_test.go`：`TestResetPasswordSeparatesParseErrorsFromLengthValidation` 7 组、`TestPutFeatureOverrideSeparatesParseErrorsBeforeDB` 7 组、`TestApplyTemplateSeparatesParseErrorsBeforeDB` 6 组、`TestRetractMessageSeparatesParseErrorsBeforeDB` 5 组、`TestParseDocumentRollbackBody` 9 组，均在触库前断言状态码与文案。离线十包测试全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：构建 arm64 二进制 21630060 字节部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-jsonConsistency`，无新迁移，容器 healthy。线上冒烟 27/27 PASS：重置密码畸形/数组/类型错误 400 `invalid JSON`、70 KiB 413、`{}` 与短密码仍“新密码不少于 8 位”；功能开关畸形/数组/类型错误 400、17 KiB 413、`{}` 仍 `enabled (bool) is required`、非法 `subject_type` 仍 400；模板应用畸形/数组/类型错误 400、33 KiB 413、`{}` 仍 `template id must be a builtin key or uuid`；消息撤回畸形/类型错误 400、5 KiB 413、`{}` 走到成员校验 404；文档回滚畸形/数组/类型错误 400、17 KiB 413、`{}` 与 `0` 仍 `positive target_version required`。未产生任何写入，19 项基线行数不变（`0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`）。

## 115. 2026-12-24 交付记录：平行接口九个列表响应空列表统一为 `[]`

- 背景：`internal/httpapi/router_parity.go` 中九个列表 handler 用 `var out []xxxRow` 声明结果切片，无数据时 `out` 保持 nil，`encoding/json` 将其序列化为 `null`，与前端期望的数组契约不一致（前端普遍以 `?? []` 兜底但契约本身不统一）。
- 实现：`GET /api/v1/oauth/clients`（`clients`）、`GET /api/v1/mcp/activity`（`activities`）、`GET /api/v1/blobs`（`blobs`）、`GET /api/v1/documents/{id}/preview-links`（`links`）、`GET /api/v1/categories`（`categories`）、`GET /api/v1/organizations`（`organizations`）、`GET /api/v1/organizations/{id}/units`（`units`）、`GET /api/v1/organizations/{id}/teams`（`teams`）、`GET /api/v1/organizations/{id}/members`（`members`）的 `var out []T` 统一改为 `out := []T{}`，空结果序列化为 `[]`，非空结果与字段结构不变。
- 测试：新增 `engine/internal/httpapi/empty_list_json_test.go` 的 `TestParityListHandlersInitializeEmptySlices`，断言 `router_parity.go` 不再出现 `var out []` 形式的 nil 切片声明，并确认九个 row 类型均已以 `out := []T{}` 初始化。离线十包测试全绿，`go vet ./internal/httpapi` 通过。
- 部署与线上验证：arm64 二进制 21630124 字节部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-emptyListJson`，无新迁移，容器 healthy。线上冒烟 9/9 PASS，九个接口均返回 200 且对应字段为 JSON 数组，其中 `links`/`organizations`/`units`/`teams`/`members` 在生产空数据下返回 `[]`；19 项基线行数不变（`0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`）。

## 116. 2026-12-24 交付记录：删除房间与模板新建/修改请求体解析统一

- 背景：`internal/httpapi` 剩余两处显式 `io.LimitReader` 解码遗留问题：`DELETE /api/v1/war-room/rooms/{room}`（`router.go`）用 `io.LimitReader(req.Body, 32*1024)` 并容忍 `io.EOF`，超限被截断后误报 400 `invalid JSON`；`createTemplate` / `updateTemplate`（`templates.go`）用 `io.LimitReader(req.Body, 64*1024)` 直接 `json.NewDecoder`，同样把超限截断成 400 `invalid JSON`。
- 实现：`optional_json.go` 新增常量 `warRoomDeleteBodyMaxBytes`（32 KiB）、`templateMutationBodyMaxBytes`（64 KiB）与 `decodeRequiredJSONBody`（必填请求体版本：空/纯空白与畸形 JSON 均返回 400 `invalid JSON`，超限返回 413 `request body too large`）。`DELETE /war-room/rooms/{room}` 改走 `decodeOptionalJSONBody`，并将匿名闭包提为 `Router.deleteWarRoomRoom` 方法（路由注册改为 `r.withAuth(r.deleteWarRoomRoom)`，行为不变）；`createTemplate`/`updateTemplate` 改走 `decodeRequiredJSONBody`，新增 `writeTemplateMutationBodyErr` 保留历史 400 `invalid JSON` 校验文案并原样透传 413。`router.go`、`templates.go` 随之移除不再使用的 `errors`/`io` import。
- 测试：新增 `engine/internal/httpapi/json_body_mandatory_test.go`：`TestDecodeRequiredJSONBody` 12 组、`TestDeleteWarRoomRoomSeparatesParseErrorsBeforeService` 9 组、`TestCreateTemplateSeparatesParseErrorsBeforeDB` 8 组、`TestUpdateTemplateSeparatesParseErrorsBeforeDB` 8 组，全部在触库/触服务前断言状态码与文案。离线十包测试全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21631873 字节部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-mutationBodies`，无新迁移，容器 healthy。线上冒烟 17/17 PASS：DELETE 房间畸形/数组/类型错误 400 `invalid JSON`、33 KiB 413、空 body 与 `{}` 配合超长房间名走到 400 `room must be at most 128 bytes`；模板 POST 畸形/数组/类型错误/空 body 400 `invalid JSON`、`{}` 仍 400 `name is required`、65 KiB 413（外层 64 KiB 中间件文案 `request body must be at most 65536 bytes`）；模板 PATCH 畸形/数组/空 body 400 `invalid JSON`、`{}` 走随机 UUID 到 404 `template not found`、65 KiB 413。未产生任何写入，19 项基线行数不变（`0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`）。

## 117. 2026-12-24 交付记录：剩余必填请求体解码统一（21 处 `io.LimitReader` + `json.NewDecoder`）

- 背景：`internal/httpapi` 仍有 21 处必填请求体用 `json.NewDecoder(io.LimitReader(req.Body, N)).Decode(&in)` 解码，超过 N 字节时 body 被截断、解码报 `unexpected EOF`，接口返回 400 `invalid JSON` 而不是 413；且外层 `http.MaxBytesReader`（分块传输/未声明 Content-Length 时）超限的读取错误也会被误标成 400。
- 实现：`conversations.go`（createAgentProfile 1 MiB、updateAgentProfile 1 MiB、createConversation 64 KiB、postConversationMessage 256 KiB、editConversationMessage 256 KiB、addConversationMembers 32 KiB、changeConversationMemberRole 4 KiB、renameConversation 16 KiB、transferConversationOwner 4 KiB）、`contacts.go`（createContactRequest 16 KiB、updateContact 16 KiB）、`rooms.go`（roomMarkRead 16 KiB）、`router.go`（POST /war-room/stream 256 KiB、/war-room/invite 32 KiB、/war-room/claim 16 KiB）、`router_v2.go`（POST /auth/switch-tenant 16 KiB、POST /chat/sessions/{id}/messages 256 KiB、/stream 256 KiB、POST /public/v1/sites/{handle}/ask 128 KiB）、`tenant_members.go`（decodeTenantMemberInput 16 KiB）、`conversation_preferences.go`（parseConversationPreferences 4 KiB）全部改为 `decodeRequiredJSONBody`；错误经 `domain.WriteError(w, pc.RequestID, err)` 原样输出（公开 ask 保持空 request id）。`optional_json.go` 新增 `jsonBodyReadError`：读取错误若为 `*http.MaxBytesError` 返回 413 `request body too large`，否则仍 400 `invalid JSON`。随之移除 5 个文件不再使用的 `io` / `encoding/json` import。
- 测试：新增 `engine/internal/httpapi/json_body_required_routes_test.go`：源码守卫 `TestNoLimitReaderJSONDecoderRemains`（7 个文件不得再出现 `json.NewDecoder(io.LimitReader(`）、`TestDecodeJSONBodyMapsMaxBytesReaderTo413`、`TestDecodeJSONBodyKeepsReadErrorsAs400`、`TestDecodeTenantMemberInputSeparatesParseErrors`、`TestParseConversationPreferencesSeparatesParseErrors`、`TestConversationHandlersSeparateParseErrorsBeforeDB`（8 个 handler × 畸形/超限/触达字段校验）、`TestContactAndRoomHandlersSeparateParseErrorsBeforeDB`（3 个 handler × 3 类）。离线十包全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21629757 字节部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-requiredBodies`（旧 21631873），无新迁移，容器 healthy。线上冒烟 32/32 PASS：agents/conversations 畸形 JSON 400 `invalid JSON` 与字段校验 400；war-room read/claim/invite/stream、contacts requests/update、conversation preferences/members/rename/transfer-owner、messages/chat 等以 17 KiB/33 KiB/65 KiB/260 KiB 分别触发 handler 413 `request body too large`（agents 65 KiB 由外层 64 KiB 中间件先行返回 413）；tenant member PUT 与 auth/switch-tenant 畸形 400、17 KiB 413。全部在写库前失败，19 项基线行数不变（`0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`）。

## 118. 2026-12-24 交付记录：OAuth / 登录 / SCIM 路由请求体内联上限统一

- 背景：在 §117 清理完 `io.LimitReader` 之后，仍有 8 处在 handler 内手写 `req.Body = http.MaxBytesReader(w, req.Body, 64*1024)`（或 `json.NewDecoder(http.MaxBytesReader(...))`）后再 `json.NewDecoder` 解码，超限会被误报成 400 `invalid JSON` / `invalid SCIM JSON`，且分块传输时口径不一致。
- 实现：`router_parity.go` 的 `POST /oauth/register`、`POST /oauth/authorize/decision`、`POST /api/v1/auth/register`；`router.go` 的 `POST /oauth/token`（JSON 分支改 `decodeRequiredJSONBody`，form 分支保留 `http.MaxBytesReader` 64 KiB 限制 `ParseForm`）；`router_v2.go` 的 `POST /api/v1/auth/login`、`POST /api/v1/sso/providers`、`POST /scim/v2/Users`、`PATCH /scim/v2/Users/{id}`。统一返回 413 `request body too large`；OAuth 端点经 `writeOAuthError` 返回 RFC 6749 形状（413 + `error=invalid_request` + `error_description=request body too large`）；畸形 JSON 保留原 400 文案与 OAuth 错误码（register `invalid_client_metadata`、token/decision `invalid_request`、SCIM `invalid SCIM JSON`、其余 `invalid JSON`）。`optional_json.go` 新增 `jsonBodyTooLarge(err error) bool`；`oauth_http.go` 新增 `oauthJSONBodyError(code string, err error) error`（413 透传，其余映射回指定 OAuth 错误码）。`router_parity.go` 与 `router.go` 中仅剩的两处 `req.Body = http.MaxBytesReader(w, req.Body, 64*1024)` 位于支持 `application/x-www-form-urlencoded` 的 `POST /oauth/revoke` 与 `POST /oauth/token` 表单分支内。
- 测试：新增 `engine/internal/httpapi/auth_body_limits_test.go`：源码守卫 `TestNoInlineMaxBytesReaderDecoderRemains`（7 文件不含 `json.NewDecoder(http.MaxBytesReader(`，`router_v2.go` 不再手写 64 KiB `MaxBytesReader`）、`TestJSONBodyTooLarge`、`TestOAuthJSONBodyErrorMapping`、`TestOAuthRegisterSeparatesParseErrorsFromService`（通过 `registerParityRoutes` + `registerExtendedRoutes` 在 fresh mux 上直接打 `/oauth/register`：畸形 400 `invalid_client_metadata`、65 KiB 413 `invalid_request`）、`TestLoginAndRegisterSeparateParseErrorsFromService`（`/api/v1/auth/login` 畸形/类型错误 400、65 KiB 413；`/api/v1/auth/register` 畸形 400、65 KiB 413）。离线十包全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21628706 字节部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-authBodies`（旧 21629757），无新迁移，容器 healthy。线上冒烟 13/13 PASS：`/oauth/register`、`/oauth/token` 畸形 400 + OAuth 错误码、65 KiB 413 `invalid_request/request body too large`；带 PAT 的 `/oauth/authorize/decision` 与 `/sso/providers` 畸形 400 `invalid JSON`、65 KiB 413 `request body too large`；`/auth/login`（畸形/类型错误 400、65 KiB 413）、`/auth/register`（畸形 400、65 KiB 413）。全部在写库前失败，19 项基线行数不变（`0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`），`oauth_clients` 仍为 14。

## 119. 2026-12-24 交付记录：组织树写接口请求体上限与 handler 提取

- 背景：清单遗留项——组织树 5 个写接口（创建组织、单元、团队、成员及改成员角色）仍在 `router_parity.go` 的匿名闭包里用无字节上限的 `json.NewDecoder(req.Body).Decode(&in)` 解码，仅靠外层 compact 中间件 64 KiB 兜底；分块上传/直接调用时超限会落到 decode 错误 400，且无法在单测里直接调用 handler。
- 实现：新建 `engine/internal/httpapi/organizations_tree.go`，常量 `orgTreeBodyMaxBytes = 64 << 10`，把 5 个闭包体提取为 `Router.createOrganization`、`createOrganizationUnit`、`createOrganizationTeam`、`createOrganizationMember`、`updateOrganizationMember`（签名 `(w, req, pc)`），`router_parity.go` 对应路由改为 `r.withAuth(r.xxx)`（净减 171 行）；解码统一为 `decodeRequiredJSONBody(req.Body, orgTreeBodyMaxBytes, &in)` + `domain.WriteError(w, pc.RequestID, err)`，路径 ID 解析仍先于解码，字段校验（`validateOrgCreate`/`validateOrgTreeText`/`validateOrgMemberInput`/`normalizeOrgRole`）保持原顺序与文案。413 消息由外层中间件（`request body must be at most 65536 bytes`）或 handler（`request body too large`）按是否经过中间件给出。
- 测试：新增 `engine/internal/httpapi/organizations_tree_body_test.go`：`TestOrgTreeWriteHandlersSeparateParseErrorsBeforeDB`（24 组：非法路径 UUID、畸形/空 body 400、65 KiB 413、`{}` 落到 `name required`/`email required`/`role is required`、非法邮箱/slug/角色 400，均以 `&Router{}` 零值直接调用方法验证不触达数据库）、`TestOrgTreeWriteHandlersUseBoundedDecoder`（源码守卫：`organizations_tree.go` 恰有 5 处受限解码、`router_parity.go` 已改为方法委托且不再含内联 `INSERT INTO organization_members`）。离线十包全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21629794 字节部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-orgTreeBodies`（旧 21628706），无新迁移，容器 healthy。线上冒烟 16/16 PASS：5 个接口畸形 JSON 400 `invalid JSON`（PATCH 在路径 ID 合法后 400）；`{}` 分别落到 `name required`（组织/单元）、`email required`（成员）、`role is required`（PATCH）；`{"email":"a@b.com","role":"root"}` 400 角色枚举；65 KiB 声明长度与分块上传均 413（声明长度与分块均由中间件 `request body must be at most 65536 bytes` 拦截，handler 侧 413 已由单测覆盖）。全部在写库前失败，19 项基线行数不变（`0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`）。

## 120. 2026-12-24 交付记录：剩余无上限请求体解码统一（§120，router/router_e2ee/router_parity/webhooks/studio/invites）

- 背景：遗留清单——`router_parity.go`（§119 后剩 3 处）、`router.go`（8+1 处）、`router_e2ee.go`（7 处）、`webhooks.go`（2 处）、`studio.go`（1 处）仍用无字节上限的 `json.NewDecoder(req.Body)`（或 `json.NewDecoder(r)`），仅靠外层变更体中间件兜底；其中 `PUT /pages/{slug}`、`POST /documents`、`PATCH /documents/{id}`、`POST /documents/{id}/patch` 及 `POST /e2ee/{chunks,embed,rotate-batch}` 属于 `mutationBodyExempt`（外层完全不限额），是最需要 handler 自带上限的路由；`conversation_invites.go` 的 `io.ReadAll(io.LimitReader(req.Body, 8*1024))` 忽略读取错误并在超限时静默截断。
- 实现：新增 `engine/internal/httpapi/body_limits_remaining.go` 集中定义 23 个每路由上限（compact 路由 64 KiB，`war-room/rewind` 256 KiB，免外层限制路由 1 MiB / `e2ee/chunks` 8 MiB，邀请选项 8 KiB）。`router.go` 9 处、`router_e2ee.go` 7 处、`router_parity.go` 3 处、`webhooks.go` 2 处（`createWebhook` 与 `decodeUpdateWebhookRequest`）改为 `decodeRequiredJSONBody(req.Body, <limit>, &in)` + `domain.WriteError(w, pc.RequestID, err)`；`studio.go` 评审接口改为 `decodeRequiredJSONBody`，用 `jsonBodyTooLarge` 保留原有 400 `invalid review` 文案并让超限透传 413；`conversation_invites.go` 改为 `decodeOptionalJSONBody(req.Body, conversationInviteBodyMaxBytes, &in)`（空/纯空白保留默认值，畸形 400 `invalid JSON`，超 8 KiB 413）。`router.go` 其余 `json.NewDecoder` 用法保留（oauth form、`io.LimitReader` 等）；移除 `webhooks.go`/`studio.go`/`router_e2ee.go`/`router_parity.go` 的 `encoding/json`、`conversation_invites.go` 的 `encoding/json` 与 `io` 未用导入。`^M`/CRLF 文件统一按 LF 写回后 gofmt，`studio.go` 仅做最小替换避免无关格式化噪声。
- 测试：新增 `engine/internal/httpapi/remaining_body_limits_test.go`：`TestRemainingHandlersUseBoundedDecoders`（源码守卫：6 文件不含 `json.NewDecoder(`，`decodeRequiredJSONBody` 计数 router.go 13 / router_e2ee.go 7 / router_parity.go 6 / webhooks.go 2 / studio.go 1，邀请用 `decodeOptionalJSONBody`）、`TestRemainingBodyLimitsRejectOversizedPayloads`（核对 23 个常量值，并在恰好上限与上限+1 字节验证 200/413）、`TestConversationInviteOptionalBody`（空/空白/`{}` 保留默认、畸形、非对象、超限）、`TestWebhookBodyDecodingBounds`（创建与更新的畸形/空/超限）。离线十包全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21630306 字节部署（自 `4dd6197`，含远端 `b9c830d` 工作室清理提交），备份 `/opt/xingyu/xingyu-engine.bak-20261224-remainingBodies`（旧 21629794），无新迁移，容器 healthy。线上冒烟 35/35 PASS：全部 22 个路由畸形 body 400（`PUT /pages/{slug}`、`PATCH /spaces/{id}`、`PUT /admin/ask-config`、`POST /rooms/heartbeat`、`POST /war-room/{presence,rewind}`、`POST /spaces`、`POST /documents`、`PATCH /documents/{id}`、`POST /documents/{id}/patch`、`POST /search`、`POST /publications/publish`、`POST /e2ee/{keys,keys/k1/status,chunks,embed,rotate-batch,search,mcp-unlock}`、`POST /webhooks`、`PATCH /webhooks/{id}`、`POST /proposals/{id}/review`〔`invalid review`〕、`POST /conversations/{id}/invites`）；超限验证：`PUT /pages/smoke-does-not-exist` 与 `POST /documents` 1 MiB+10 → 413 `request body too large`（handler 级，免外层中间件）、`POST /e2ee/chunks` 8 MiB+10、`POST /e2ee/embed` 1 MiB+10 → 413 `request body too large`、`PUT /admin/ask-config` 64 KiB、`POST /e2ee/keys` 64 KiB、`POST /conversations/{id}/invites` 9 KiB → 413 `request body too large`；compact 路由 `rooms/heartbeat`、`war-room/presence`、`spaces`、`search`、`webhooks` 的 64 KiB 由外层中间件返回 413 `request body must be at most 65536 bytes`。全部在写库前失败，19 项基线行数不变（`0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`），未生成 `smoke-does-not-exist` 页面等任何数据。

## 121. 2026-12-24 交付记录：router_v2 扩展路由请求体与原始体读取收口

- 背景：§120 之后 `internal/httpapi` 仅剩 `router_v2.go` 的 20 处无上限 `json.NewDecoder(req.Body).Decode(&in)`，以及两处 `io.ReadAll(io.LimitReader(req.Body, N))`（`POST /api/v1/ingest/obsidian` 50 MiB、`POST /ap/actors/{handle}/inbox` 256 KiB）——`io.LimitReader` 超限时静默截断，不返回 413；其中 `POST /artifacts`、`POST /registry/components`、`POST /templates`、`POST /ingest/obsidian` 属于 `mutationBodyExempt`，外层中间件完全不限额。
- 实现：新增 `engine/internal/httpapi/body_limits_router_v2.go` 定义 22 个上限常量：`patCreateBodyMaxBytes`、`spaceACLGrantBodyMaxBytes`、`conflictResolveBodyMaxBytes`、`documentRelationBodyMaxBytes`、`commentModerateBodyMaxBytes`、`invitationCreateBodyMaxBytes`、`invitationAcceptBodyMaxBytes` = `compactMutationBodyBytes`（64 KiB）；`documentProposalBodyMaxBytes`、`memoryRememberBodyMaxBytes`、`publicCommentBodyMaxBytes`、`annotationCreateBodyMaxBytes`、`verificationCreateBodyMaxBytes`、`realtimeSessionBodyMaxBytes`、`realtimeFlushBodyMaxBytes`、`ingestURLBodyMaxBytes`、`artifactRegisterBodyMaxBytes`、`chatSessionCreateBodyMaxBytes`、`registryComponentBodyMaxBytes`、`templateCreateBodyMaxBytes`、`templateInstantiateBodyMaxBytes` = 1 MiB；`obsidianIngestMaxBytes` = 50 MiB；`activityPubInboxMaxBytes` = 256 KiB。`router_v2.go` 20 处解码改为 `decodeRequiredJSONBody(req.Body, <常量>, &in)` + `domain.WriteError(w, pc.RequestID, err)`（公开评论保持 `""`），路由注册位置与 UUID 解析顺序不变；`optional_json.go` 新增 `readBoundedRawBody(r io.Reader, maxBytes int64) ([]byte, error)`（超限 413 `request body too large`、`*http.MaxBytesError` 透传 413、其余读错误 400 `invalid request body`），两处原始读取改用它并移除 `router_v2.go` 的 `io` 导入。`router_v2.go` 不再包含任何 `json.NewDecoder(` 或 `io.ReadAll(io.LimitReader(...))`。
- 测试：新增 `engine/internal/httpapi/router_v2_body_limits_test.go`：`TestRouterV2HandlersUseBoundedDecoders`（源码守卫：`router_v2.go` 不含 `json.NewDecoder(`、两处旧 `io.LimitReader` 与 `"io"` 导入，`decodeRequiredJSONBody(` 计数 22 处现有+新增=28、`readBoundedRawBody(` 2 处，并逐条核对 22 个调用参数）、`TestRouterV2BodyLimitConstants`（22 个常量值）、`TestRouterV2JSONBodyLimitsAtBoundary`（20 个 JSON 上限的恰好上限通过、上限+1 字节 413 `request body too large`、畸形 400 `invalid JSON`）、`TestReadBoundedRawBody`（上限内/恰好上限、超限 413 不截断、nil/坏读取 400、MaxBytesReader 413、Obsidian 50 MiB 与 AP inbox 256 KiB 边界）。离线十包全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21629319 字节部署（自 `bbe5ba9`），备份 `/opt/xingyu/xingyu-engine.bak-20261224-routerV2Bodies`（旧 21630306），无新迁移，容器 healthy。线上冒烟 25/25 PASS：19 个需鉴权接口畸形 body 均 400 `invalid JSON`（`POST /pats`、`POST /spaces/{id}/acl`、`POST /documents/{id}/proposals`、`POST /conflicts/{id}/resolve`、`POST /documents/{id}/relations`、`POST /memories`、`PATCH /comments/{id}/moderate`、`POST /invitations`、`POST /invitations/accept`、`POST /realtime/sessions`、`POST /realtime/sessions/{id}/flush`、`POST /ingest/url`、`POST /artifacts`、`POST /chat/sessions`、`POST /registry/components`、`POST /templates`、`POST /templates/{id}/instantiate`、`POST /annotations`、`POST /verifications`）；超限：`POST /artifacts`、`POST /registry/components`、`POST /templates` 1 MiB+10、`POST /ingest/obsidian` 50 MiB+1、`POST /ap/actors/smoke-does-not-exist/inbox` 256 KiB+1 均 413 `request body too large`（handler 级，免外层中间件）；公开 AP inbox `{}` 仍 400 `invalid ActivityPub payload`；compact 的 `POST /pats` 64 KiB+10 由外层中间件 413 `request body must be at most 65536 bytes`。全部在写库前失败，19 项基线行数不变（`0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`）。`POST /public/v1/sites/{handle}/posts/{slug}/comments` 在解码前先查公开文章，未在线上写测试评论，解码路径由单测与源码守卫覆盖。

## 122. 2026-12-24 交付记录：组织树写接口管理员门禁、owner 授予限制与租户内引用校验

- 背景：§119 只补了组织树写接口的请求体上限，五个写接口仍仅 `withAuth`；`organization_members.role=owner` 会参与隐式租户角色解析（`internal/auth/tenant_roles.go`），任意租户成员可借此自提 owner。同时 `organization_units`/`organization_teams`/`organization_members` 的外键只校验 `organizations` 行存在，不校验同租户/同组织，跨租户组织 ID 或跨组织 `parent_unit_id`/`unit_id`/`team_id` 可被写入。
- 实现：`engine/internal/httpapi/organizations_tree.go` 新增 `requireOrgTreeAdmin`（admin scope，缺失 403 `admin scope required`）、`requireOrgOwnerGrant`（非租户 owner 授予 `owner` 403 `owner role requires tenant owner`）、`organizationSlugUniqueConstraint = "organizations_tenant_id_slug_key"` 与 `isOrganizationSlugUniqueViolation`（重复 slug 409 `slug already exists`）；新增窄接口 `orgTreeQuerier` 与引用校验 `requireOrgInTenant`（404 `organization not found`）、`requireOrgUnitInOrganization`（400 `parent_unit_id`/`unit_id` `does not belong to organization`）、`requireOrgTeamInOrganization`（400 `team_id does not belong to organization`）。五个写接口在解析前加管理员门禁，成员创建/更新在归一化角色后加 owner 授予校验，单位/团队/成员插入前在租户事务内校验组织与父节点归属。`router_parity.go` 三个内联 `DELETE /api/v1/organizations/{id}/{units|teams|members}/{...}` 提取为 `deleteOrganizationUnit`/`deleteOrganizationTeam`/`deleteOrganizationMember` 并同样加管理员门禁，路由改 `r.withAuth(r.delete...)`。
- 测试：新增 `engine/internal/httpapi/organizations_tree_auth_test.go`：8 个写接口非管理员 403（空 body 证明门禁早于解码）、admin 门禁放行、`requireOrgOwnerGrant` 组合、成员写接口 owner 授予在触库前 403、引用校验真假/错误传播/查询 SQL 断言、slug 唯一冲突识别、源码守卫（8 处管理员门禁、2 处 owner 授予门禁、引用校验与三条 DELETE 路由委托）；`organizations_tree_body_test.go` 的测试上下文升级为 owner+admin scope。离线十包全绿，`go vet`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21633383 字节部署（`ae4c546`，首版 `2f2f528` 21634785 已被覆盖），备份 `/opt/xingyu/xingyu-engine.bak-20261224-orgTreeGates`（21634785）与 `-orgTreeAuth`（21629319，§121 版）；无新迁移，容器 healthy。线上冒烟 17/17 PASS：未知组织 ID 的单位/团队/成员创建 404 `organization not found`（含 owner 角色与 unit/team 引用）、畸形 JSON 400、64 KiB+10 413、成员 owner 更新随机 ID 404 `member not found`、三条 DELETE 随机 ID 200 且错误组织 ID 400、`GET /organizations` 与 `GET /directory/overview` 200（organizations 0）；19 项基线保持 `0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`。非管理员 403 与跨组织引用 400 因生产仅有 owner PAT 且组织表为空，由单测与引用校验代码覆盖。

## 123. 2026-12-24 交付记录：`/directory/humans` 与 `/directory/overview` 人名列游标分页

- 背景：§107 给 `/directory/humans` 加上上限 200 + `has_more`，`/directory/overview` 固定 `limit=200`；租户人类成员超过 200 时没有翻页手段，且排序 `(p.id = $3) DESC, d.prio ASC, p.display_name ASC` 没有唯一 tiebreaker，翻页结果不稳定。
- 实现：`engine/internal/httpapi/directory.go` 新增 `directoryCursorMaxBytes=1024`、`humanDirectoryCursor{isMe,prio,name,id}`、`encodeHumanDirectoryCursor`/`decodeHumanDirectoryCursor`/`parseHumanDirectoryCursor`（base64url `v1|<0|1>|<prio 1..3>|<display_name>|<uuid>`，display_name 原样保留可含 `|`，uuid 从右切分；畸形/超长/越界/版本不符 400 `invalid cursor`）。`queryHumanDirectory` 改为接收可选游标并返回 `humanDirectoryPage{humans,hasMore,nextCursor}`，排序补 `p.id ASC` tiebreaker，keyset 谓词按 `(is_me DESC, prio ASC, display_name ASC, id ASC)` 严格跳过上一页末行，不使用 OFFSET；多取一行判定 `has_more` 并用末行生成 `next_cursor`。`listHumanDirectory` 与 `directoryOverview` 解析 `cursor` query 并在响应新增 `next_cursor`（原有字段不变），`directoryOverview` 的 `limit` 仍为默认/上限 200。
- 测试：新增 `engine/internal/httpapi/directory_cursor_test.go`：游标编码往返（中文、`|`、空名、换行）、15 种畸形游标拒绝且两个 handler 在触库前 400 `invalid cursor`、合法游标进入 DB 检查（503 `db unavailable`）、源码守卫（`parseHumanDirectoryCursor`、响应 `next_cursor`、keyset 谓词与 tiebreaker、无 OFFSET）。离线十包全绿，`go vet`、`go build ./...` 通过；`openapi.go` 更新 `/directory/humans` 描述。
- 部署与线上验证：arm64 二进制 21636369 字节部署（自 `dc1e347`），备份 `/opt/xingyu/xingyu-engine.bak-20261224-directoryCursor`（21633383，§122 版）；无新迁移，容器 healthy。线上冒烟 13/13 PASS：`/directory/overview` 与 `/directory/humans?limit=200|1` 200 且含 `next_cursor`；非法游标与字段越界游标均 400 `invalid cursor`；用首条人类记录手工编码 `v1|1|1|<name>|<id>` 作为 `cursor` 调两个接口均 200 且结果不含游标所在行（真实 Postgres keyset 查询验证）。19 项基线保持 `0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`。

## 124. 2026-12-24 交付记录：组织树 owner 降级与移除保护

- 背景：§122 已禁止非 tenant owner 把组织成员授予 owner 角色，但反向路径未封堵——租户 admin（非 owner）仍可对现有 `organization_members.role = 'owner'` 行执行 `PATCH`（改为 admin/member/...）或 `DELETE` 将其移除。活跃组织 owner 成员参与隐式租户 owner 角色解析（`internal/auth/tenant_roles.go`），降级/删除 owner 与授予 owner 同等敏感，可被用来绕过 §122 的 owner 授予门禁或清除真实 owner。
- 实现：`engine/internal/httpapi/organizations_tree.go` 新增 `orgOwnerProtectedError()`（403 `ErrScopeInsufficient` `owner role requires tenant owner`）、`orgMemberOwnerProtected(pc, currentRole)`（`strings.EqualFold/TrimSpace` 归一后等于 `auth.TenantRoleOwner` 且 `!tenantOwnerOK(pc)`）、`orgMemberRoleForUpdate(ctx, q orgTreeQuerier, tenantID, orgID, memberID)`（`SELECT role FROM organization_members WHERE id = $1 AND organization_id = $2 AND tenant_id = $3 FOR UPDATE`）。`updateOrganizationMember` 在租户事务内先锁行读取现有角色：`pgx.ErrNoRows` → 404 `member not found`（保持原语义），命中保护 → 返回 403，否则执行原 `UPDATE` 并保留 `RowsAffected()==0` 兜底 404。`deleteOrganizationMember` 同样先锁行：`pgx.ErrNoRows` 返回 nil（保持未知成员幂等 200 `deleted`），命中保护 → 403，否则执行原 `DELETE`。tenant owner（`tenantOwnerOK`：`TenantRole == owner` 或 `admin` scope）仍可自由降级/删除 owner；授予 owner 的门禁不变。
- 测试：新增 `engine/internal/httpapi/organizations_owner_protection_test.go`：`TestOrgMemberOwnerProtected`（admin/non-admin/owner × owner/`" OWNER "`/admin/member/空 8 组矩阵）、`TestOrgOwnerProtectedError`（403、`domain.ErrScopeInsufficient`、文案）、`TestOrgMemberRoleForUpdate`（SQL 含 `SELECT role FROM organization_members`/`id = $1`/`organization_id = $2`/`tenant_id = $3`/`FOR UPDATE`，参数顺序 member/org/tenant，`pgx.ErrNoRows` 与普通错误透传）、`TestOrgMemberOwnerProtectionWireGuard`（update/delete 两 handler 均按 lookup → owner 保护判断 → 返回 403 → Exec 的顺序，且更新/删除语句存在）。离线十包全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21638944 字节部署（自 `077514a`），备份 `/opt/xingyu/xingyu-engine.bak-20261224-orgOwnerProtect`（旧 21636369 §123 版），无新迁移，容器 healthy。线上冒烟 **12/12 PASS**：`GET /organizations` 200；随机组织/成员 `PATCH`（`{"role":"admin"}`）404 `member not found`、`DELETE` 200（证明新的 `FOR UPDATE` 查询在真实 Postgres 上正常执行且无行保持幂等）；畸形 JSON 400；70 KiB PATCH 413（外层中间件）；以现有 owner PAT 创建临时组织（201）→ 创建 owner 成员（201）→ PATCH 降级为 admin（200，owner 允许）→ PATCH 重新授予 owner（200）→ DELETE（200）→ 重复 DELETE（200）；`GET /directory/overview` 200。非 tenant owner 的 admin 尝试降级/删除 owner 返回 403 的路径因生产仅有 owner PAT 由单测覆盖。冒烟临时组织已在事务外按 ID 物理清理（`DELETE organization_members`/`organizations`），19 项基线保持 `0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`；临时 worktree/脚本/二进制已清理。

## 125. 2026-12-24 交付记录：组织树读取接口 keyset 游标分页

- 背景：组织树四个读取接口（`GET /api/v1/organizations`、`GET /api/v1/organizations/{id}/units|teams|members`）此前一次性全量加载租户下全部行，无上限也无分页；人类目录在 §123 已改为 keyset 游标分页，组织树读接口成为同类无界读取的最后一块。
- 实现：新增 `engine/internal/httpapi/organizations_tree_read.go`。常量 `orgTreeDefaultLimit = 50`、`orgTreeMaxLimit = 200`、`orgTreeCursorMaxBytes = 256`；游标 `orgTreeCursor{createdAt, id}` 编码为 `base64url("v1|<unix_nano>|<uuid>")`，`decodeOrgTreeCursor` 拒绝超长/非 base64/版本不符/负时间/非法或 nil UUID，`parseOrgTreeCursor` 空值返回 `(nil, nil)`、畸形返回 400 `invalid cursor`。四个 handler（`listOrganizations`、`listOrganizationUnits`、`listOrganizationTeams`、`listOrganizationMembers`）先校验 `limit`（`parseBoundedLimit`，400 `limit must be between 1 and 200`）与 `cursor`（子资源先校验 `{id}` 路径 UUID，400 `invalid org id`），再判 `AppPool == nil` 返回 503 `db unavailable`。SQL 统一 `ORDER BY created_at ASC, id ASC LIMIT limit+1`，keyset 谓词分别为 `WHERE (NOT $1::boolean OR created_at > $2 OR (created_at = $2 AND id > $3))`（组织）与 `WHERE organization_id = $1 AND (NOT $2::boolean OR created_at > $3 OR (created_at = $3 AND id > $4))`（units/teams/members），不使用 OFFSET。泛型 `collectOrgTreePage[T]` 消费 `limit+1` 探测行：多出的探测行只翻转 `has_more` 不返回，`next_cursor` 编码本页最后一行；空结果仍从 `make([]T, 0, limit)` 起步，序列化为 `[]`。响应在原列表字段基础上新增 `has_more` 与 `next_cursor`（末页为空字符串）。`router_parity.go` 四个内联 GET 闭包改为委托上述 handler；`organizations_tree_read.go`/`organizations_tree_read_test.go` 已 gofmt。
- 测试：新增 `engine/internal/httpapi/organizations_tree_read_test.go`：`TestOrgTreeCursorRoundTrip`、`TestOrgTreeCursorRejectsMalformed`（15 组畸形/超长/缺段/负时间/nil UUID）、`TestOrgTreeReadHandlersValidateBeforeDB`（18 个子用例：畸形游标/越界 limit/非法 org id 均 400 且先于数据库，合法输入到达 nil 池 503 守门）、`TestCollectOrgTreePageProbeSemantics`（用 `fakeOrgRows` 验证探测行翻转 has_more 且不返回、按游标续页、恰好 limit 无游标、空页为 `[]`）、`TestOrgTreeReadWireGuard`（锁定四条 keyset SQL/参数编号/ORDER BY/LIMIT、无 OFFSET、四 handler 定义与路由委托、旧无界 SQL 已移除）。更新 `empty_list_json_test.go`：`router_parity.go` 行类型列表去掉已迁移的 orgRow/unitRow/teamRow/memberRow，并检查新文件保留 `out := make([]T, 0, limit)`。离线十包全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21651116 字节（sha256 `f41ee211…62d0a`，自 `b42fd0f`）已部署，容器 healthy，无新迁移。首次部署恰逢另一会话同时部署其 MCP 瘦身构建（`5c3a3de`，21637493 字节），`/opt/xingyu/xingyu-engine` 被覆盖导致首轮冒烟仍返回旧响应；核对哈希后改用独立临时文件名重传并再次 `mv` + 重建容器，确认线上哈希一致后再测，并把对方构建备份为 `/opt/xingyu/xingyu-engine.bak-20261224-mcpSlim`（21637493）；本次部署备份 `/opt/xingyu/xingyu-engine.bak-20261224-orgTreePaging`（§124 版 21638944）。线上冒烟 **20/20 PASS**：`GET /organizations` 返回 `organizations[]`+`has_more`+`next_cursor`；`limit=0` 400 `limit must be between 1 and 200`；`cursor=bad` 400 `invalid cursor`；`/organizations/not-a-uuid/units` 400 `invalid org id`；用 owner PAT 创建两个临时组织（201）→ 临时组织 A 下创建 3 个单位、3 个团队（绑定单位）、3 个成员（绑定单位/团队）→ `units`/`teams`/`members?limit=2` 两页分别 2+1 条、`has_more` true→false、`next_cursor` 非空→空、顺序与创建一致、`cursor=not-a-cursor` 400；`GET /organizations?limit=1` 逐页遍历包含 A 与 B 且顺序为创建顺序。冒烟临时组织（`01a2a6e0-…` 首轮与 `01a2a6e2-5bf7-…`/`01a2a6e2-5cf1-…` 二轮）均按 ID 物理清理（先 `organization_members`/`organization_teams`/`organization_units` 再 `organizations`），19 项基线回到 `0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`。
- 说明与残留：`/directory/overview` 内嵌的组织树（organizations/units/teams/members 四查询）仍为全量加载，仍是后续候选；各子列表游标未绑定组织 id（跨组织使用只会返回空/错位分页，不泄漏数据）。临时脚本/二进制/worktree 已清理。

## 126. 2026-12-24 交付记录：目录总览内嵌组织树加载上限与截断标记

- 背景：§125 已把组织树四个独立读取接口改为 keyset 游标分页，但 `GET /api/v1/directory/overview` 仍在租户事务内对 `organizations`、`organization_units`、`organization_teams`、`organization_members` 各做一次无上限全表扫描并把整棵树嵌套进单次响应（每次加载所有组织/单位/团队/成员），是组织树读取的最后一块无界残留。
- 实现：新增 `engine/internal/httpapi/directory_overview_orgtree.go`：常量 `directoryOverviewOrgTreeMax = 200`（每张组织树表在总览中最多加载的行数）；`orgTreeRowBudget{max, accepted, truncated}` 与 `newOrgTreeRowBudget`/`accept()`（已接受行数达到上限后返回 false 并置 `truncated = true`，调用方在探测行处 `break` 不追加）。`contacts.go` 的 `directoryOverview` 四条查询统一改为 `ORDER BY created_at ASC, id ASC LIMIT $2` 并传 `directoryOverviewOrgTreeMax+1` 作为探测行：`organizations`、`organization_units`、`organization_teams`、`organization_members` 各建一个预算（`orgBudget`/`unitBudget`/`teamBudget`/`memberBudget`），循环顶部 `if !xxxBudget.accept() { break }`；四表任一截断即 `orgTreeTruncated = true`。响应新增布尔字段 `organizations_truncated`（未截断为 `false`），保留原 `me_id/organizations/humans/agents/relays/has_more/next_cursor/counts` 结构与语义；在 200 行上限内的成员照常合并到 `humans[].org_ids/unit_names/team_names/roles`。`contacts.go` 经 gofmt（响应 map 键对齐变化），同步更新 `directory_cursor_test.go` 中 `"next_cursor":             humansNextCursor` 的空白匹配。
- 测试：新增 `engine/internal/httpapi/directory_overview_orgtree_test.go`：`TestOrgTreeRowBudget`（超过上限时探测行被拒并置 truncated、恰好等于上限不截断、零预算立即拒绝）、`TestDirectoryOverviewOrgTreeWireGuard`（锁定四条查询的 `ORDER BY created_at ASC, id ASC LIMIT $2`、`directoryOverviewOrgTreeMax+1` 参数、四个预算与 `accept()`、截断合并表达式、`"organizations_truncated": orgTreeTruncated` 响应字段、四张表旧的 `ORDER BY created_at ASC` 无界查询已消失，以及常量定义）。离线十包全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21651948 字节（sha256 `a2487323…5319f`，自 `648eb16`）已部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-overviewOrgTree`（§125 版 21651116），无新迁移，容器 healthy。线上冒烟 **13/13 PASS**：`GET /directory/overview` 200 且含 `organizations[]`、`humans[]`、`has_more`、`next_cursor`、`organizations_truncated=false`、`counts.organizations == len(organizations)`；`?cursor=bad` 400 `invalid cursor`；`?limit=201` 400 `limit must be between 1 and 200`；用 owner PAT 建临时组织（201）→ 单位（201）→ 以现有租户人类邮箱建成员（201，绑定单位）→ 再取 overview：`organizations` 包含该临时组织且嵌套 units（1 条匹配单位 id）与 members（1 条匹配邮箱），对应 human 的 `org_ids` 含临时组织 id、`unit_names` 含单位名、`roles` 含 `member`，`organizations_truncated` 仍为 `false`、counts 与数组长度一致；`GET /organizations?limit=10` 仍返回分页结构并包含该临时组织。冒烟临时组织 `01a2a6eb-…` 已按 ID 物理清理（先 members/teams/units 再 organizations），19 项基线保持 `0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`；临时脚本/二进制/worktree 已清理。
- 说明与残留：超过 200 行的组织树在总览中按表截断并仅通过 `organizations_truncated` 提示（完整数据用分页的 `/organizations*` 接口）；总览内其余加载（`user_contacts` 注解、`agent_room_presence`、`agent_profiles`/`agent_relay_nodes` 合并）仍为租户内全量读取，列为后续候选。

## 127. 2026-12-24 交付记录：目录总览剩余旁路加载收敛（Agent/中继上限 + 在线状态与联系人注解按页收敛）

- 背景：§126 已给 `GET /api/v1/directory/overview` 内嵌的四张组织树表加上限与 `organizations_truncated`，但同一响应仍在租户事务内做三处无界读取：`loadMergedAgentsAndRelays` 对 `agent_profiles`（匹配 `visibility='workspace' OR owner IS NULL OR owner=me`）与 `agent_relay_nodes` 全量加载；`loadHumanPresence` 扫全表 `agent_room_presence`；联系人注解查询扫调用者全部 `user_contacts`。其中在线状态与注解只为当前页人类渲染，属于可精确收敛的读取。
- 实现：新增 `engine/internal/httpapi/directory_overview_limits.go`：常量 `directoryOverviewAgentsMax = 200`、`directoryOverviewRelaysMax = 200`；`agentLoadBudget{max, accepted, truncated}` 与 `accept()`（`max <= 0` 视为不设限且永不置 truncated，`max > 0` 用尽后拒绝探测行并置 truncated）；`agentLoadLimits{profiles, relays}` 与 `directoryOverviewAgentLoadLimits`（200/200）。`contacts.go` 的 `loadMergedAgentsAndRelays` 签名改为 `(ctx, tx, pc, limits agentLoadLimits) ([]*agentProfileRow, []directoryRelayOverview, bool, bool, error)`：仅在对应上限 > 0 时给两条 SQL 追加 `LIMIT $3`（profiles，参数 `limits.profiles+1`）/`LIMIT $2`（relays，参数 `limits.relays+1`）并在扫描前用 `profileBudget.accept()`/`relayBudget.accept()` 丢弃探测行，返回两个截断标志。`listContacts` 传 `agentLoadLimits{}` 保持原全量行为不变；`directoryOverview` 传 `directoryOverviewAgentLoadLimits`，响应新增 `agents_truncated` 与 `relays_truncated`（未截断为 `false`，原 `counts.agents/relays` 仍等于返回数组长度）。在线状态重构为 `humanPresenceEntry` 具名类型，保留 `loadHumanPresence` 给 `listContacts`，新增 `loadHumanPresenceFor(ctx, tx, tenantID, principalIDs []uuid.UUID)`：`principal_id = ANY($2::uuid[])`，空集合直接返回空 map 不查库；`directoryOverview` 仅以当前页 `dirHumans` 的 id 调用它。联系人注解查询改为 `AND contact_principal_id = ANY($3::uuid[])` 且当前页为空时跳过；两处都只为当前页人类服务，语义与原实现完全一致。
- 测试：新增 `engine/internal/httpapi/directory_overview_limits_test.go`：`TestAgentLoadBudget`（有界溢出置 truncated 并拒探测行、恰好上限不截断、`max<=0` 上千次仍不截断）与 `TestDirectoryOverviewLimitsWireGuard`（锁定 profiles/relays 的 `\n\t\tLIMIT $3`/`$2` 探测行参数、两个预算与 `accept()`、五返回值、`directoryOverviewAgentLoadLimits` 调用、两个截断标志响应字段、`loadHumanPresenceFor(..., humanIDs)`、`ANY($2::uuid[])`/`ANY($3::uuid[])`、旧无界注解查询已移除、`loadHumanPresence` 仅剩 `listContacts` 一处调用，以及常量定义）。离线十包全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21653316 字节（sha256 `728564c8…e77ed0`，自 `b7d8656`）已部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-overviewLimits`（§126 版 21651948），无新迁移，容器 healthy。线上冒烟 **18/18 PASS**（只读，无写入）：`GET /directory/overview` 200 且 `organizations_truncated=false`、`agents_truncated=false`、`relays_truncated=false`、`counts.agents/relays/humans/organizations` 均与数组长度一致、human 的 `is_friend/starred/org_ids/unit_names/team_names/roles` 结构保留；`?limit=1` 页大小 ≤1 且无更多时 `next_cursor` 为空串；`?q=xingyu` 200；坏游标 400 `invalid cursor`；`limit=201` 400 `limit must be between 1 and 200`；`GET /contacts` 200 且 `friends/devices` 计数与数组一致（验证 `listContacts` 走无界分支未受影响）；`GET /directory/humans?limit=2` 与 `GET /agents` 200。19 项基线保持 `0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`。
- 说明与残留：生产租户目前只有 1 位人类成员，overview 的人名游标续页与截断标记 true 分支仅由单测覆盖；`listContacts`（全量联系人 + 全量 Agent/中继/在线状态）、`listAgents`（`conversations.go` 内独立合并查询仍未设上限）、`listTenantMembers`、`listWebhooks` 仍为无界读取，列为后续候选。
## 128. 2026-12-24 交付记录：`GET /api/v1/agents` 档案与中继节点加载上限

- 背景：§127 把 `/directory/overview` 的 Agent/中继合并加载收敛为 200/200，但 `GET /api/v1/agents`（`conversations.go` 的 `listAgents`）仍保留一份独立的 `agent_profiles`（按 `visibility='workspace' OR owner IS NULL OR owner=me`）与 `agent_relay_nodes` 全量查询，只有历史发送者查询带 `LIMIT 200`；同一份合并逻辑在 `contacts.go` 与 `conversations.go` 各写一遍，前者已有上限、后者无界。
- 实现：新增 `engine/internal/httpapi/agents_limits.go`：常量 `listAgentsProfilesMax = 200`、`listAgentsRelaysMax = 200` 与 `listAgentsLoadLimits = agentLoadLimits{profiles, relays}`。`listAgents` 删除自己的 profiles/relays SQL 与节点合并循环，在租户事务内直接调用 `r.loadMergedAgentsAndRelays(req.Context(), tx, pc, listAgentsLoadLimits)`，把返回的合并 Agent 放进原有 `byHandle`/`put` 去重表（`mine`/`org` 作用域、在线状态、`nodes`/`rooms` 聚合逻辑与之前一致），再把两个截断标志写入响应新增字段 `profiles_truncated`/`relays_truncated`（未截断均为 `false`）；历史 `agent_room_messages` 发送者查询保留原有 `LIMIT 200`，`scope` 过滤、`counts` 与最终排序不变。入口在 `scope` 校验之后新增 `r.svc.AppPool == nil` → 503 `db unavailable` 判空（与 `directoryOverview` 等读接口一致）。`conversations.go` 经 LF + gofmt。
- 测试：新增 `engine/internal/httpapi/agents_limits_test.go`：`TestListAgentsLimitsConfig`（常量与 `listAgentsLoadLimits` 均为 200/200）、`TestListAgentsValidatesScopeBeforeDB`（缺 `knowledge:read` 403；`bogus`/`team`/`mine,org` 400 `scope must be all, mine, or org`；合法 scope 到 nil 池 503 `db unavailable`）、`TestListAgentsLimitsWireGuard`（源码守卫：`loadMergedAgentsAndRelays(..., listAgentsLoadLimits)` 1 处、截断赋值与两个响应字段、历史查询与唯一 `LIMIT 200`、`conversations.go` 不再含 `FROM agent_relay_nodes`/旧排序 SQL/`myID`、`AppPool == nil` 判空、`agents_limits.go` 常量与变量定义）。离线十包全绿，`go vet ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21653227 字节（sha256 `f1f66113…98408dc`，自 `27cb657`）已部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-agentsBounds`（§127 版 21653316），无新迁移，容器 healthy。线上只读冒烟 **21/21 PASS**：`GET /agents` 200 且 `data/total/counts/scope` 一致、`profiles_truncated=false`、`relays_truncated=false`、handle 去重、行结构（`handle/display_name/runtime_kind/online/nodes/rooms`）完整；`scope=mine|org|all` 过滤与 `counts` 对齐、`scope=bogus` 400、未认证 401；`/agents` 的非历史条目覆盖 `/directory/overview` 的全部 Agent、中继计数一致；`GET /directory/overview` 与 `GET /contacts` 200 且计数与数组一致。生产当前 `agents` 共 16 条（mine 0 / org 16，其中含 7 个中继节点的 Agent 与历史发送者）。19 项基线保持 `0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`。临时脚本/二进制/worktree 已清理。
- 说明与残留：生产租户 `agent_profiles` 为 0 行，`profiles_truncated=true` 与超过 200 条中继的截断分支仅由单测覆盖；`listContacts`（全量联系人 + 零值 limits 的 Agent/中继/在线状态）、`listTenantMembers`、`listWebhooks`、`GET /api/v1/categories` 仍为无界读取，列为后续候选。

## 129. 2026-12-24 交付记录：Webhook 列表 keyset 游标分页

- 背景：§128 之后剩余的无界读取候选之一是 `GET /api/v1/webhooks`：`events.WebhookService.ListWebhooks` 对本租户 `webhooks` 全表 `SELECT ... ORDER BY created_at DESC, id DESC` 无任何上限，handler 直接返回 `{"webhooks":..., "total": len(hooks)}`。同一文件里的 `GET /api/v1/webhooks/{id}/deliveries` 早已有 `limit/cursor` keyset 分页与 `has_more/next_cursor`，列表接口与之不对等。
- 实现：`engine/internal/events/webhook_manage.go` 新增常量 `WebhookListDefaultLimit = 50`、`WebhookListMaxLimit = 200`，类型 `WebhookListOptions{Limit, BeforeAt, BeforeID}` 与 `WebhookPage{Webhooks, HasMore, Total}`，`normalizeWebhookListLimit`（`<=0` 回落 50、超 200 截到 200），`ListWebhooks(ctx, pc, opts)` 改为返回 `*WebhookPage`：开头判 `w == nil || w.appPool == nil` 返回 503 `db unavailable`；SQL 增加 `AND ($2::timestamptz IS NULL OR (created_at, id) < ($2::timestamptz, $3::uuid))` 与 `LIMIT $4`（参数 `limit+1`），多取一行判定 `HasMore` 并裁到 `limit`，同事务 `SELECT COUNT(*) FROM webhooks WHERE tenant_id = $1` 得 `Total`。`engine/internal/httpapi/webhooks.go` 新增 `webhookListQuery`、`parseWebhookListQuery`（`parseBoundedLimit` 1..200 默认 50，越界 400 `limit must be between 1 and 200`；`cursor` 经 `events.DecodeNotificationCursor`，畸形/超 256 字节 400 `invalid cursor`）与 `webhookListResponse`（`webhooks` 为空时序列化 `[]`；`has_more && len>0` 时 `next_cursor = encodeNotificationCursor(last.CreatedAt, last.ID)`，否则空串；`total` 取 `page.Total`）；`listWebhooks` 在 `requireWebhookAdmin` 之后解析查询、把 options 传入服务并输出新响应；`openapi.go` 的 `/api/v1/webhooks` GET 摘要补充 `limit 1..200 default 50, cursor, webhooks/total/has_more/next_cursor`。
- 测试：新增 `engine/internal/httpapi/webhooks_list_test.go`：`TestParseWebhookListQuery`（默认 50、1/50/200 接受、0/-1/201/abc/1.5 400 文案、合法游标回填 `BeforeAt/BeforeID`、畸形/超长游标 400 `invalid cursor`）、`TestListWebhooksValidatesQueryBeforeDB`（非管理员即便带非法查询也先 403 `SCOPE_INSUFFICIENT`；管理员非法 `limit`/`cursor` 在触库前 400；合法查询到 nil 服务 503 `db unavailable` 且不 panic）、`TestListWebhooksNilPoolReturnsServiceUnavailable`（`NewWebhookService(nil,nil)` 与 nil 接收者）、`TestWebhookListResponse`（空页 `webhooks: []`、`total/has_more/next_cursor` 默认值、`has_more=true` 时游标解码等于本页最后一条 `(CreatedAt, ID)`、末页空游标）、`TestWebhookListPagingWireGuard`（服务端与 handler 源码守卫：新常量、`(created_at, id) <`、`LIMIT $4`、`limit+1`、`COUNT(*)`、handler 传参与响应字段，旧的无游标全量查询计数为 0）。离线十包全绿，`go vet ./internal/httpapi ./internal/events`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21652985 字节（sha256 `180d4b51e7893b9d3275875df0edc8a4e1cdb28d491a2d15924a0bd4e9310825`，自 `c24a84f`）已部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-webhookPage`（§128 版 21653227），无新迁移，容器 healthy。线上只读冒烟 **25/25 PASS**（无写入）：`GET /webhooks` 200，`webhooks` 为数组、`total==len`、`has_more=false`、`next_cursor=""`、`Cache-Control: no-store`、无 `signing_secret`/`secret_hash` 泄漏；生产本租户 `webhooks` 为 0 行（`total=0`），`limit=1/50/200` 均 200，`limit=0/201/abc/-1/1.5` 均 400 `limit must be between 1 and 200`；`cursor=bad/!!!/超 256 字节` 均 400 `invalid cursor`，合法 `base64url(ISO 时间|uuid)` 游标 200；未认证 401；`/openapi.json` 的 `/api/v1/webhooks` GET 摘要已含 `cursor` 与 `has_more`；回归 `/agents` 与 `/directory/overview?limit=5` 仍 200。19 项基线保持 `0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`。
- 说明与残留：生产 `webhooks` 为 0 行，因此真正多页翻页（`has_more=true` 与 `next_cursor` 续页）仅由单测与响应整形测试覆盖，线上只验证了空页与参数校验；`listContacts`（全量联系人 + 零值 limits 的 Agent/中继/在线状态）、`listTenantMembers`、`GET /api/v1/categories` 仍为无界读取，列为后续候选。另修正上一轮 §128 指南条目中因写入损坏丢失的字词（`agent_profiles`/`relays_truncated`/`false`/`agents_limits_test.go`）并合并断行。
## 130. 2026-12-24 交付记录：分类列表 keyset 游标分页

- 背景：§129 之后剩余的无界读取候选之一是 `GET /api/v1/categories`：`router_parity.go` 内联闭包直接 `SELECT id, slug, name, description, sort_order FROM categories ORDER BY sort_order ASC, created_at ASC` 无 LIMIT，返回 `{"categories": out}`；排序也未带 `id` 兜底，同 `sort_order` 且同 `created_at` 时顺序不稳定，无法做 keyset 续页。
- 实现：新增 `engine/internal/httpapi/categories_list.go`：常量 `categoryListDefaultLimit = 50`、`categoryListMaxLimit = 200`、`categoryListCursorMaxBytes = 256`；`categoryListCursor{sortOrder, createdAt, id}` 编解码 `base64url("v1|<sort_order>|<unix_nano>|<uuid>")`（允许负 `sort_order`，拒绝坏版本/缺段/多段/负 nano/非法或 Nil uuid/超长）；`parseCategoryListQuery`（`parseBoundedLimit` 1..200 默认 50，越界 400 `limit must be between 1 and 200`；`cursor` 非法 400 `invalid cursor`）；`categoryRow`（`id/slug/name/description/sort_order`，`created_at` 不序列化）、`categoryListPage`、`categoryListResponse`（空页 `categories: []`、仅 `has_more && len>0` 输出 `next_cursor`）。`listCategories` 先设 `Cache-Control: no-store`、解析查询、判 `AppPool == nil` → 503 `db unavailable`；SQL `WHERE (NOT $1::boolean OR sort_order > $2 OR (sort_order = $2 AND created_at > $3) OR (sort_order = $2 AND created_at = $3 AND id > $4)) ORDER BY sort_order ASC, created_at ASC, id ASC LIMIT $5`（参数 `hasCursor, curOrder, curCreatedAt, curID, limit+1`；展开式析取避免行值比较在负 `sort_order` 与 NULL 上的坑，且沿用 RLS 不加 `tenant_id` 过滤与旧查询一致）；多取一行判 `HasMore` 并裁到 `limit`，同事务 `SELECT COUNT(*) FROM categories` 得 `Total`，响应 `{categories, total, has_more, next_cursor}`。`router_parity.go` 的 `GET /api/v1/categories` 改为 `r.withAuth(r.listCategories)`（删除 29 行内联闭包），文件保留原 CRLF 与未 gofmt 状态（diff 仅 1 增 29 删）。`empty_list_json_test.go` 的 `catRow` 守卫从 `router_parity.go` 迁到 `categories_list.go`（校验 `page := categoryListPage{Categories: []categoryRow{}}` 与 `list = []categoryRow{}`）。
- 测试：新增 `engine/internal/httpapi/categories_list_test.go`：`TestCategoryListCursorCodec`（常量 50/200/256、往返含负 sort_order 与零 nano、15 种坏游标）、`TestParseCategoryListQuery`（默认 50、1/50/200/`" 25 "` 接受、0/-1/201/abc/1.5 400 文案、合法游标回填、畸形/超长 400 `invalid cursor`）、`TestListCategoriesValidatesQueryBeforeDB`（非法 limit/cursor 在触库前 400 且 `no-store`、`limit=999&cursor=bad` 先报 limit、合法查询到 `&Router{}` nil 池 503 `db unavailable` 不 panic）、`TestCategoryListResponse`（空页 `categories: []` 无 null、末页空游标、`has_more=true` 才带游标、空行 `has_more` 不输出游标、行结构不含 `created_at`）、`TestCategoryListPagingWireGuard`（handler 源码守卫：常量、解析、nil 池、SQL 四个条件与 `LIMIT $5`/`q.Limit+1`/`COUNT(*)`、旧无界查询与旧响应计数为 0；`router_parity.go` 委托路由 1 处）。离线十包全绿，`go vet ./internal/httpapi ./internal/events`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21656887 字节（sha256 `d076e6509e4c2f663ce79573e95a6654c66043eef44895534e6b7386f8be87e1`，自 `2d25aa9`）已部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-categoriesPage`（§129 版 21652985），无新迁移，容器 healthy。线上只读冒烟 **30/30 PASS**（无写入）：`GET /categories` 200、`categories` 数组、`total==len`（生产 4 条）、`has_more=false`、`next_cursor=""`、`Cache-Control: no-store`、行键为 `id/slug/name/description/sort_order` 且无 `created_at`、`sort_order` 非降；`limit=1` 逐页走完 4 页、每页 ≤1 条、`total` 恒为 4、唯一 id 覆盖全部 4 条、仅非末页出现 `has_more=true` 与游标；`limit=1/50/200` 200，`limit=0/201/abc/-1/1.5` 400 `limit must be between 1 and 200`；`cursor=bad/!!!/超 256 字节` 400 `invalid cursor`，合法形状游标 200；`limit=999&cursor=bad` 先报 limit；未认证 401；回归 `/agents` 200 含 `total`/`profiles_truncated`、`/directory/overview?limit=5` 200 含 `agents_truncated`。19 项基线保持 `0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`。
- 说明与残留：生产仅 4 个分类，`limit>4` 时的截断/`total>len` 与多页（`limit=1` 已线上走通）之外的大数据分页仅由单测覆盖；`listContacts`（全量联系人 + 零值 limits 的 Agent/中继/在线状态）与 `listTenantMembers`（全量成员 + Go 侧过滤排序）仍为无界读取，列为后续候选。
## 131. 2026-12-24 交付记录：租户成员列表 keyset 游标分页

- 背景：§130 之后剩余的无界读取候选之一是 `GET /api/v1/tenant/members`（`tenant_members.go` 的 `listTenantMembers`）：`tenantMemberListSQL` 一次查出全租户关联主体（凭据持有者、ACL 授权、组织成员、显式 `tenant_members` 覆盖）且无 LIMIT，在 Go 侧用 `tenantMemberMatchesQuery` 做 `q` 过滤、`sortTenantMemberViews` 全量排序后返回 `{"data": views, "total": len(views)}`，成员多时响应无界且无法续页。
- 实现：新增 `engine/internal/httpapi/tenant_members_list.go`：常量 `tenantMemberListDefaultLimit = 50`、`tenantMemberListMaxLimit = 200`、`tenantMemberCursorMaxBytes = 1024`；`tenantMemberCursor{rank, name, id}` 编解码 `base64url("v1|<role_rank>|<lower(display_name)>|<uuid>")`（rank 0..4 对齐 `auth.TenantRoleRank`，name 允许含 `|` 故从右切末段 uuid，拒绝坏前缀/越界 rank/非法或 Nil uuid/name>512 字节/超 1024 字节）；`parseTenantMemberListCursor`（缺省 nil，畸形 400 `invalid cursor`）；`tenantMemberSearchPattern`（复用 `escapeLikePattern` 转义 `\ % _`，空 q 返回空串）；`tenantMemberPage{views, hasMore, nextCursor}`；`queryTenantMembers(ctx, tenantID, pattern, limit, cursor)` 先 `SELECT COUNT(*) FROM visible` 得 `total`，再查 `SELECT ... FROM visible WHERE (NOT $3::boolean OR role_rank < $4 OR (role_rank = $4 AND LOWER(display_name) > $5) OR (role_rank = $4 AND LOWER(display_name) = $5 AND id > $6)) ORDER BY role_rank DESC, LOWER(display_name) ASC, id ASC LIMIT $7`（`limit+1` 探测行、无 OFFSET），Go 侧沿用 `applyTenantMemberOverride`/`tenantMemberViewScopes` 组装视图，游标取本页最后一行，空页为 `make([]tenantMemberView,0,limit)` 序列化为 `[]`。`tenant_members.go`：`tenantMemberListSQL` 在 `people` 后追加 `members`（SQL 侧按与 Go 相同规则计算 `effective_role`：无覆盖取归一化 base_role，有覆盖时 owner/admin/readonly(viewer) 其余为 member）与 `visible`（`$2` ILIKE 过滤 display_name/email/handle/id::text，并给出 `role_rank` CASE）；`listTenantMembers` 在 q 校验后新增 `limit`、`cursor` 解析（均触库前 400），DB 查询改调 `queryTenantMembers`，响应 `{data, total, has_more, next_cursor}`（`total` 由旧 `len(views)` 改为匹配总数）。`openapi.go` 该路由摘要同步为分页口径。无新迁移、不改页面。
- 测试：新增 `engine/internal/httpapi/tenant_members_list_test.go`：`TestTenantMemberCursorCodec`（常量 50/200/1024、往返含空 name 与含 `|` 的中文名、14 种坏游标）、`TestParseTenantMemberListCursor`（空白 nil、空白包裹合法游标回填、畸形 400 `invalid cursor`）、`TestTenantMemberSearchPattern`（空串与 `50%_off\x` 转义）、`TestListTenantMembersPagingValidatesBeforeDB`（`limit=0/201/abc/-1/1.5` 触库前 400 且 `no-store`、`cursor=bad/!!!/超 1024` 400 `invalid cursor`、`limit=999&cursor=bad` 先报 limit、合法查询到 `&Router{}` nil 池 503 `db unavailable`、非管理员带坏 limit 仍 403）、`TestTenantMemberListSQLGuard`（源码守卫：`visible AS`、排序、四个 keyset 条件、`LIMIT $7`、`COUNT(*) FROM visible`、响应含 `next_cursor`；禁止 `OFFSET`、旧无界 SQL 调用、`"total": len(views)` 与 handler 内 `sortTenantMemberViews`）。离线十包全绿，`go vet ./internal/httpapi ./internal/events`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21661012 字节（sha256 `07269bddfeff2e7fb8d4f085c7d0eba006f608ef26196a1fdc8480c9690763e5`，自 `de7fdeb`）已部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-memberPage`（§130 版 21656887），无新迁移，容器 healthy。线上只读冒烟 **34/34 PASS**（无写入）：`GET /tenant/members` 200、`Cache-Control: no-store`、响应键 `data/has_more/next_cursor/total`、`total=1`、`data` 1 条（生产唯一 owner `xingyu`，`role/base_role=owner`、`override=false`、`status=active`、`scopes` 含 `admin:manage`、`principal_id` 为 uuid）；`limit=1/50/200` 200；`limit=0/201/abc/-1/1.5` 400 `limit must be between 1 and 200`；`cursor=bad/!!!/超 1024 字节` 400 `invalid cursor`；`limit=999&cursor=bad` 先报 limit；合法游标 `v1|4|<lower(display_name)>|<owner_uuid>` 翻到末页后 `data=[]`、`total=1`、`has_more=false`、`next_cursor=""`，`v1|0||<非零 uuid>` 200；`q=xingyu` 命中 1 条，无匹配返回 `data=[]`+`total=0`，`q=%` 通配符转义为字面量返回 0 条，多字节 `q=张` 200；未认证（含带坏 limit）401；回归 `/agents`、`/directory/overview?limit=5`、`/categories` 200。19 项基线保持 `0|0|0|228|456|3|0|0|0|115|3|9|48|7|0|0|0|0|0`。
- 说明与残留：生产仅 1 位人类成员，多页翻页（`has_more=true` + 游标续页）与多成员排序仅由单测覆盖；Go 侧 `tenantMemberMatchesQuery`/`sortTenantMemberViews` 保留供既有单测，handler 不再调用；`q` 匹配与排序由 Go `strings.ToLower` 改为 SQL `ILIKE`/`LOWER`，受数据库 collation 影响（ASCII 与常见中文一致，极端 locale 下可能与旧 Go 排序不同）；`listContacts`（全量联系人 + 零值 limits 的 Agent/中继/在线状态）仍为无界读取，列为后续候选。

## 132. 2026-12-24 交付记录：联系人列表分页与按页收敛

- 背景：§131 之后剩余的无界读取候选是 `GET /api/v1/contacts`（`contacts.go` 的 `listContacts`）：单条 `SELECT ... FROM user_contacts ... ORDER BY c.starred DESC, c.updated_at DESC` 无 LIMIT 一次读出调用者全部联系人；同一事务里 `loadMergedAgentsAndRelays(..., agentLoadLimits{})`（零值=不限量）读取全租户 Agent 档案/中继节点，`loadHumanPresence` 读取全租户在线状态，再在 Go 侧分桶为 `friends/incoming_requests/outgoing_requests/devices` 并返回 `counts=len(...)`。桌面端 `directory.js` 依赖旧聚合响应结构，不能直接改成只返回分页结构。
- 实现：新增 `engine/internal/httpapi/contacts_list.go`。常量 `contactListDefaultLimit = 50`、`contactListMaxLimit = 200`、`contactListCursorMaxBytes = 1024`、`contactPageAgentsMax = 200`、`contactPageRelaysMax = 200` 与 `var contactPageAgentLoadLimits = agentLoadLimits{profiles: contactPageAgentsMax, relays: contactPageRelaysMax}`。分区 `friends/incoming/outgoing/devices` 映射 `contactSectionFilter`：`friends=human+accepted`、`incoming=human+pending_incoming`、`outgoing=human+pending_outgoing`、`devices=device`（忽略 status，与旧逻辑先判 `kind=="device"` 一致；`blocked` 人类行不暴露）。游标 `contactListCursor{section, starred, updatedAt, id}` 编解码 `base64url("v1|<section>|<0|1>|<unix_nano>|<uuid>")`：拒绝坏前缀/未知分区/分区不匹配（跨分区游标 400 `invalid cursor`）/非 0|1 星标/非数字或 ≤0 纳秒/非法或 Nil uuid/多余段/超过 1024 字节。`parseContactListQuery`：无 `section` 时若带 `limit` 或 `cursor` → 400 `section is required when limit or cursor is provided`，否则走旧聚合模式；非法 `section` → 400 `section must be one of friends, incoming, outgoing, devices`；`limit` 用 `parseBoundedLimit(..., 50, 200)`（越界/非数字 400 `limit must be between 1 and 200`，先于 cursor 校验）；`cursor` 畸形 400 `invalid cursor`。`queryContactSection(ctx, tx, tenantID, me, section, limit, cursor)`：先 `SELECT COUNT(*), COUNT(*) FILTER (WHERE c.starred) FROM user_contacts c WHERE c.tenant_id = $1 AND c.owner_principal_id = $2 AND c.kind = $3 AND ($4 = '' OR c.status = $4)` 得分区总数与星标数（SQL 统计，不随分页截断变化）；再查同过滤 + keyset 条件 `AND (NOT $8::boolean OR c.starred < $5 OR (c.starred = $5 AND c.updated_at < $6) OR (c.starred = $5 AND c.updated_at = $6 AND c.id < $7)) ORDER BY c.starred DESC, c.updated_at DESC, c.id DESC LIMIT $9`（`$9 = limit+1` 探测行，参数 `tenantID, me, kind, status, curStarred, curUpdatedAt, curID, hasCursor, limit+1`；保留原 `idx_user_contacts_owner (tenant_id, owner_principal_id, starred DESC, updated_at DESC)` 前缀，补 `id` 保证稳定排序；`user_contacts` 未迁移的 `42P01` 仍优雅返回空页）。`buildContactEnricher` 只加载一次响应所需侧数据：`loadMergedAgentsAndRelays(ctx, tx, pc, contactPageAgentLoadLimits)` 封顶各 200 并回传 `agentsTruncated`/`relaysTruncated`，`loadHumanPresenceFor(ctx, tx, pc.TenantID, ids)` 仅查当前页（聚合模式为四分页合集）出现的 `contact_principal_id`（去重、解析失败跳过）。`applyContactEnrichment` 与旧循环同逻辑（设备显示名回退 alias→peer_node_id、按小写 node_id 匹配中继并挂 relay agents、人类显示名回退 handle、在线状态与所属 Agent 摘要），逐页就地写入。`contacts.go` 的 `listContacts` 重写：`no-store` → `tenantReadOK(knowledge:read)` 403 → `parseContactListQuery` 400 → `AppPool == nil` 503 `db unavailable` → 单事务内按 `section` 查一页，或无 `section` 时对四分区各调 `queryContactSection(..., contactListMaxLimit, nil)`（旧聚合响应每分区最多 200 行，`counts` 改取 SQL 的 `total/starred`，`blocked` 人类行照旧不返回）→ 富化 → 响应。分区模式响应 `{data, total, has_more, next_cursor, agents_truncated, relays_truncated}`（`data` 为 `make([]contactRow,0,limit)` 空页序列化为 `[]`，`next_cursor` 仅 `has_more && len>0` 时取本页最后一行）；聚合模式保持 `{friends, incoming_requests, outgoing_requests, devices, counts{friends,starred,incoming,outgoing,devices}}` 并新增 `truncated{friends,incoming,outgoing,devices}`、`agents_truncated`、`relays_truncated`（向后兼容，桌面端现有读取不用改）。`directory_overview_limits_test.go` 守卫将 contacts.go 中 `r.loadHumanPresence(req.Context(), tx, pc.TenantID)` 期望计数由 1 改 0 并注明改走按页 `loadHumanPresenceFor`。无新迁移、不改页面、无 OpenAPI 条目（该路由本就没有 OpenAPI 描述）。
- 测试：新增 `engine/internal/httpapi/contacts_list_test.go`：`TestContactListCursorCodec`（常量 50/200/1024 与富化上限 200/200、四分区 × 星标真/假往返、跨分区拒绝、18 种坏游标/输入）、`TestParseContactListQuery`（空查询=零值聚合模式、默认 limit 50、显式 200、trim section、`limit`/`cursor` 缺 section 400 文案、三种非法 section、五种非法 limit 400 文案、三种坏 cursor 400、limit 先于 cursor、跨分区 cursor 400、合法游标回填）、`TestContactSectionFilter`（四分区 kind/status 映射）、`TestListContactsValidatesBeforeDB`（400 全部带 `no-store`、非法 limit/cursor 在触库前 400、`limit=999&cursor=bad` 先报 limit、合法请求到 `&Router{}` nil 池 503 `db unavailable` 不 panic、缺 scope 即使带坏 section/limit 也先 403）、`TestContactListSQLGuard`（源码守卫：`parseContactListQuery(req.URL.Query())`、`AppPool == nil`、`parseBoundedLimit(rawLimit, contactListDefaultLimit, contactListMaxLimit)`、三段错误文案、`COUNT(*) FILTER (WHERE c.starred)`、排序、四个 keyset 条件、`LIMIT $9`、`loadMergedAgentsAndRelays(ctx, tx, pc, contactPageAgentLoadLimits)`、`loadHumanPresenceFor`、分区/聚合响应键与 SQL 计数、`c.kind = $3 AND ($4 = '' OR c.status = $4)` 出现 2 次、未迁移回退 2 处、聚合模式 `contactListMaxLimit` 封顶；禁止 `OFFSET`、`agentLoadLimits{}`、旧无界查询、`r.loadHumanPresence` 与全租户 presence 调用）。离线十包全绿，`go vet ./internal/httpapi ./internal/events`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21732857 字节（sha256 `c71ee4fb1a8f4270919d0f84520e2a28e376bc32febb685a651aa674e98aebb8`，自 `594dda0`）已部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-contactsPage`（§131 版 21661012），无新迁移，容器 healthy。线上只读冒烟 **54/54 PASS**（无写入）：`GET /contacts` 聚合模式 200、`Cache-Control: no-store`、`friends/incoming_requests/outgoing_requests/devices` 均为数组、`counts` 五项为数字、`truncated` 四项为布尔、`agents_truncated=false`/`relays_truncated=false`、未截断时 `counts.friends==len(friends)` 且 `counts.devices==len(devices)`（生产调用者 0 联系人，counts 全 0）；`section=friends|incoming|outgoing|devices` 配默认/`limit=1`/`50`/`200` 共 16 组全部 200 且响应键 `data/total/has_more/next_cursor/agents_truncated/relays_truncated` 齐全、`data` 为数组；`section=friends&limit=1` 返回 `total=0`、`data=[]`、`has_more=false`；合法合成游标 `v1|friends|0|1700000000123456789|<uuid>` 与 `v1|devices|0|...` 均 200，把 devices 游标用于 friends 400 `invalid cursor`；`section=bogus` 400 `section must be one of friends, incoming, outgoing, devices`；`limit=10` 与 `cursor=abc` 缺 section 400 `section is required when limit or cursor is provided`；`section=friends&limit=0/201/abc/-1/1.5` 400 `limit must be between 1 and 200`；`cursor=bad/!!!/超 1024 字节` 400 `invalid cursor`；`limit=999&cursor=bad` 先报 limit；未认证 `GET /contacts` 与带坏 section 均 401；回归 `/agents`、`/directory/overview?limit=5`、`/categories` 200。19 项基线为 `0|0|0|230|460|3|0|0|0|115|3|9|48|7|0|0|0|0|0`：相较 §131 的 `228|456`，`outbox_events`/`outbox_deliveries` 各增 2/4 来自 16:11（本地）另一会话/用户对两篇文档的 `document.updated` 写入（`occurred_at 2026-12-24 08:11:29Z`、`08:11:38Z`，`outbox_events` 表行），本轮冒烟全部为 GET 且 `user_contacts` 仍为 0，其余 18 项不变。
- 说明与残留：生产调用者 `user_contacts` 0 行，分区模式的多页翻页（`has_more=true`+游标续页）、200 行截断、`counts` 与页长不一致、设备中继富化、星标排序与星标计数超过 1 条等分支仅由单测/源码守卫覆盖；聚合模式在联系人超过 200 时会截断并靠 `truncated` 提示（旧桌面端暂不读取 `truncated`，完整遍历需改用 `section` 分区接口；页面本轮按要求不改）；`loadHumanPresence` 全租户函数保留但已无 handler 调用（仅 `loadHumanPresenceFor` 使用）；Agents/Relay 富化仍沿用 `loadMergedAgentsAndRelays` 的「workspace 可见档案或本人档案 + 全部中继」口径并各封顶 200，`agents_truncated`/`relays_truncated` 提示截断。
## 133. 2026-12-24 交付记录：模板注册表列表游标分页

- 背景：§132 收口联系人列表后，继续审计 `engine/internal/httpapi` 与 `internal/registry` 的读取面：`GET /api/v1/templates`（`router_v2.go` 内联 handler）调用 `Registry.ListTemplates`，SQL 为 `SELECT ... FROM template_registry ORDER BY created_at DESC`（无 LIMIT），会把租户内全部模板连同每行完整的 `content_markdown` 一次性读出并序列化，随模板数量增长响应体无界。
- 实现：`engine/internal/registry/service.go`：新增常量 `TemplateListDefaultLimit = 50`、`TemplateListMaxLimit = 200`，`TemplateListOptions{Limit int; BeforeAt time.Time; BeforeID uuid.UUID}`、`TemplatePage{Templates []Template; HasMore bool; Total int64}`；删除旧的无界 `ListTemplates`，替换为 `ListTemplatesPage(ctx, pc, opts)`（`Limit` 越界回退默认 50；`hasBefore = opts.BeforeID != uuid.Nil`；SQL `SELECT id, scope_type, scope_id, slug, title, description, content_markdown, variables, created_at FROM template_registry WHERE (NOT $1::boolean OR created_at < $2 OR (created_at = $2 AND id < $3)) ORDER BY created_at DESC, id DESC LIMIT $4`，参数 `hasBefore, opts.BeforeAt, opts.BeforeID, limit+1`；扫描时第 `limit+1` 行只置 `HasMore=true` 不入页；同一 `WithTenantTx` 内 `SELECT COUNT(*) FROM template_registry` 得 `Total`；空页 `Templates` 初始化为 `[]Template{}`）。新增 `engine/internal/httpapi/templates_registry_list.go`：常量 `registryTemplateListDefaultLimit = registry.TemplateListDefaultLimit`、`registryTemplateListMaxLimit = registry.TemplateListMaxLimit`、`registryTemplateListCursorMaxBytes = 256`；`registryTemplateListCursor{createdAt, id}` 编解码 `base64url("v1|<unix_nano>|<uuid>")`（拒绝空/超 256 字节/坏 base64/坏前缀/缺段/多余段/非数字或负数纳秒/非法或 Nil uuid，允许纳秒 0）；`parseRegistryTemplateListQuery(q)` 用 `parseBoundedLimit(q.Get("limit"), 50, 200)`（越界/非数字 400 `limit must be between 1 and 200`，先于 cursor 校验）与畸形 cursor 400 `invalid cursor`；`registryTemplateListResponse(page, nextCursor)` 输出 `{templates, total, has_more, next_cursor}`（空/null 转 `[]`，`!has_more || len==0` 时清空 `next_cursor`）；`listRegistryTemplates`：`no-store` → 解析查询（400）→ `AppPool == nil || Registry == nil` 503 `db unavailable` → 调 `ListTemplatesPage` → `has_more && len>0` 时取本页最后一行生成 `next_cursor` → 写响应。`router_v2.go` 的 `GET /api/v1/templates` 改为 `r.withAuth(r.listRegistryTemplates)`；`openapi.go` 该路由摘要更新为分页口径。保留 `POST /api/v1/templates`、`/templates/{id}/instantiate` 不变；无新迁移、不改页面。
- 测试：新增 `engine/internal/httpapi/templates_registry_list_test.go`：`TestRegistryTemplateListCursorCodec`（常量 50/200/256、handler 与 service 常量一致、往返含两端空白、16 种坏游标、epoch-0 合法）、`TestParseRegistryTemplateListQuery`（空查询默认 50、limit=1/200、空白参数、五种非法 limit 400 文案、三种坏 cursor、limit 先于 cursor、合法游标回填）、`TestRegistryTemplateListResponseShape`（空页序列化为 `templates:[]` 且清空 stale `next_cursor`；非空页原样保留 `templates/total/has_more/next_cursor`）、`TestListRegistryTemplatesValidatesBeforeDB`（400 全部带 `no-store`、非法 limit/cursor 触库前 400、`limit=999&cursor=bad` 先报 limit、合法查询到 `&Router{}` nil 池 503 `db unavailable` 不 panic）、`TestRegistryTemplateListGuard`（源码守卫：handler/service/router 中分页关键片段、`GET /api/v1/templates` 路由计数 1；禁止 `OFFSET `、旧无界 SQL、`ListTemplates(req.Context(), pc)` 与旧响应 `"templates": list`）。离线测试全绿（含 `./internal/registry` 与十包），`go vet ./internal/httpapi ./internal/events ./internal/registry`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21735153 字节（sha256 `8558b6978e748e1250308fb8b56a02d78054f8c1e57422c50ad11c2ad7d1cd4c`，自 `7ecdae9`）已部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-templatePage`（§132 版 21732857），无新迁移，容器 healthy。线上只读冒烟 **45/45 PASS**（全部 GET，无写入）：`GET /templates` 200、`Cache-Control: no-store`、响应键恰为 `templates/total/has_more/next_cursor`、`templates` 为数组、`total=0`（生产 `template_registry` 0 行）、`has_more=false`、`next_cursor=""`、`templates.length==total`；`limit=1/25/50/200/" 10 "` 均 200 且结构齐全；`limit=0/201/abc/-1/1.5/999999` 400 `limit must be between 1 and 200`；8 种坏游标（`bad`、`!!!`、`v2|...`、`v1|abc|uuid`、`v1|-1|uuid`、Nil uuid、多余段、300 字节）400 `invalid cursor`；合法合成游标 `v1|1700000000123456789|<uuid>` 与 epoch-0 游标均 200（空页 `templates=[]`、`total=0`、`has_more=false`、`next_cursor=""`）；`limit=999&cursor=bad` 先报 limit；未知查询参数忽略仍 200；未认证（含带坏 limit）401；回归 `/sites`（仍返回 `sites` 数组）、`/contacts`、`/categories`、`/agents`、`/directory/overview?limit=5`、`/notifications`、`/workflow-templates` 均 200；`/api/engine/openapi.json` 含新分页摘要。19 项基线在冒烟前后均为 `0|0|0|230|460|3|0|0|0|115|3|9|48|7|0|0|0|0|0`，无变化。
- 说明与残留：生产 `template_registry` 0 行，多页翻页（`has_more=true` + `next_cursor` 续页）、同 `created_at` 的 id 次序与 `content_markdown` 负载裁剪仅由单测/源码守卫覆盖；`GET /api/v1/templates` 响应新增 `total/has_more/next_cursor` 且超 50 条时默认只返回最新 50 条（此前调用方未使用该接口，如需完整遍历需按 `next_cursor` 翻页）；仍为无界读取的后续候选：`GET /api/v1/sites`（`pub.ListSites` 无 LIMIT）、`GET /api/v1/registry/components`（`registry.ListComponents` 无 LIMIT）、`GET /api/v1/pats`（`auth.ListPATs` 无 LIMIT）。
## 134. 2026-12-24 交付记录：站点、组件注册表、PAT 列表游标分页（无界读取收口）

- 背景：§133 之后剩余的无界列表接口只有三处（均已由 `rg` 确认唯一调用方）：`GET /api/v1/sites` → `pub.ListSites`（`publication_sites ORDER BY created_at ASC` 无 LIMIT）、`GET /api/v1/registry/components` → `registry.ListComponents`（`component_packages ... ORDER BY p.created_at DESC` 无 LIMIT）、`GET /api/v1/pats` → `auth.ListPATs`（`principal_credentials ... ORDER BY created_at DESC` 无 LIMIT）。本轮一次收口，避免继续逐个唤醒处理。
- 实现：服务层三处改为 keyset 分页并删除旧的无界方法（各仅一个调用方）。`internal/pub/comments_moderation.go`：`SiteListDefaultLimit = 50`、`SiteListMaxLimit = 200`、`SiteListOptions{Limit, AfterAt, AfterID}`、`SitePage{Sites, HasMore, Total}`、`ListSitesPage`，SQL `WHERE (NOT $1::boolean OR created_at > $2 OR (created_at = $2 AND id > $3)) ORDER BY created_at ASC, id ASC LIMIT $4`（`limit+1` 探测，`SELECT COUNT(*) FROM publication_sites` 给 `Total`，沿用 `WithTenantTx` RLS）。`internal/registry/service.go`：`ComponentListDefaultLimit = 50`、`ComponentListMaxLimit = 200`、`ComponentListOptions{Limit, BeforeAt, BeforeID}`、`ComponentPage{Components, HasMore, Total}`、`ListComponentsPage`，保留 LATERAL 最新版本子查询（补 `id DESC` 使版本次序确定），SQL 加 `WHERE (NOT $1::boolean OR p.created_at < $2 OR (p.created_at = $2 AND p.id < $3)) ORDER BY p.created_at DESC, p.id DESC LIMIT $4` + `SELECT COUNT(*) FROM component_packages`。`internal/auth/session.go`：`PATListDefaultLimit = 50`、`PATListMaxLimit = 200`、`PATListOptions{Limit, BeforeAt, BeforeID}`、`PATPage{PATs, HasMore, Total}`、`ListPATsPage`（`adminPool` 绕过 RLS，故复用显式 `ownerFilter = principal_id = $1 AND tenant_id = $2 AND credential_type = 'pat' AND revoked_at IS NULL`，SQL 再加 `AND (NOT $3::boolean OR created_at < $4 OR (created_at = $4 AND id < $5)) ORDER BY created_at DESC, id DESC LIMIT $6`，关闭 rows 后同过滤 `SELECT COUNT(*)` 得 `Total`）。HTTP 层新增 `engine/internal/httpapi/resource_lists_paging.go`：共享常量 `timeIDCursorMaxBytes = 256`、`timeIDCursor{at, id}` 编解码 `base64url("v1|<unix_nano>|<uuid>")`（拒绝空/超长/坏 base64/坏前缀/缺段/多余段/负数纳秒/非法或 Nil uuid，允许纳秒 0）、`parseTimeIDListQuery(q, def, max)`（`parseBoundedLimit` 越界 400 `limit must be between 1 and 200`，先于 cursor；畸形 cursor 400 `invalid cursor`）、`keysetListResponse(key, items, total, hasMore, nextCursor)`（`!hasMore || nextCursor==""` 时清空游标）；三个 handler 均 `no-store` → 查询校验（400）→ nil 服务/池 503 `db unavailable` → 调分页服务 → `has_more && len>0` 时取页尾行生成 `next_cursor` → `{sites|components|pats, total, has_more, next_cursor}`。`router_v2.go` 三条 GET 路由改为 `r.withAuth(r.listSites)` / `r.withAuth(r.listRegistryComponents)` / `r.withAuth(r.listPATs)`；`openapi.go` 三条摘要同步为分页口径。无新迁移、不改页面；`GET /api/v1/auth/tenants`（`ListMyTenants`）属于账号维度固有少量、未改。
- 测试：新增 `engine/internal/httpapi/resource_lists_paging_test.go`：`TestTimeIDCursorCodec`（共享上限 256、三组服务常量均 50/200、往返含空白、16 种坏游标、epoch-0 合法）、`TestParseTimeIDListQuery`（默认 50、limit 1/200、空白参数、五种非法 limit、三种坏 cursor、limit 先于 cursor、合法游标回填）、`TestKeysetListResponseShape`（空页 `[]` 与清空 stale 游标、非空页保留、has_more 但无行清空游标）、`TestResourceListHandlersValidateBeforeDB`（三 handler 逐一：五种非法 limit 400 + `no-store`、三种坏游标 400、`limit=999&cursor=bad` 先报 limit、合法查询到 `&Router{}` 503 `db unavailable`）、`TestResourceListSQLGuard`（源码守卫三服务 SQL/排序/keyset 条件/COUNT/空页初始化、三 handler 校验与响应、三条路由委托；禁止 `OFFSET `、旧 `ListSites/ListComponents/ListPATs` 调用与旧响应 map）。离线测试全绿（含 `pub`/`auth`/`registry` 与十包），`go vet ./internal/httpapi ./internal/events ./internal/pub ./internal/auth ./internal/registry`、`go vet ./...`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21804319 字节（sha256 `7780958f8f1c29416a2ce6bd51a58a3b026068c6cd1d28aca63060952e523515`，自 `016e4bb`）已部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-resourcePage`（§133 版 21735153），无新迁移，容器 healthy。线上只读冒烟 **96/96 PASS**（全部 GET，无写入）：`/sites` 200 `no-store` 键恰为 `sites/total/has_more/next_cursor`、生产 1 条 `total=1`、`has_more=false`、`next_cursor=""`、行含 `id/handle/created_at`；`limit=1/200` 200；用该站精确 `(created_at 纳秒, id)` 游标翻页得空页且 `total` 仍 1；早 1 纳秒游标仍包含该站（验证 ASC `>`）；未来游标空页。`/registry/components` 生产 0 条：`components=[] total=0 has_more=false next_cursor=""`，limit 1/50/200 200，合法游标与 epoch-0 游标 200。`/pats` 生产 `total=2`：默认页 2 条按 `(created_at DESC, id DESC)` 排序且行含 `id/label/created_at`；`limit=1` 返回最新一条 + `has_more=true` + `next_cursor`，按游标续页得另一条且 `has_more=false`、`next_cursor=""`（末页）；用最旧一条精确位置游标得空页且 `total=2`；epoch-0 游标（DESC 末尾）空页；`limit=200` 返回 2 条。三个接口各验 `limit=0/201/abc/-1/1.5` 400 `limit must be between 1 and 200`、7 种坏游标 400 `invalid cursor`、`limit=999&cursor=bad` 先报 limit、未认证（含带坏 limit）401、未知参数忽略 200。回归 `/templates`、`/contacts`、`/categories`、`/agents`、`/directory/overview?limit=5`、`/notifications`、`/workflow-templates` 均 200；`openapi.json` 含三条新分页摘要。19 项基线冒烟前后均为 `0|0|0|230|460|3|0|0|0|115|3|9|48|7|0|0|0|0|0`。
- 说明与残留：`/pats` 因生产恰有 2 条 PAT，真实完成了 `limit=1` 两页翻页与空页验证；`/sites` 生产 1 条，多页 `has_more=true` 分支未线上触发；`/registry/components` 生产 0 条，仅单测/源码守卫覆盖。响应新增 `total/has_more/next_cursor`，超过默认 50 条时只返回最新（components/pats）或最早（sites）一页，需完整遍历时按 `next_cursor` 翻页（仓库内 `site` 仅用 `/pats` POST/DELETE，未见对这三个 GET 的依赖）。至此 handler 审计中已知的无界列表读取均已改为 keyset 分页或固定上限（`/auth/tenants` 为账号所属组织固有少量，保留全量）。
## 135. 2026-12-24 交付记录：空间 ACL 授权列表游标分页（最后一处无界读取收口）

- 背景：§134 收口站点/组件注册表/PAT 三处后，继续扫描 handler 与 service 的读 SQL，只剩 `GET /api/v1/spaces/{id}/acl` 调用的 `auth.ListResourceACL`（`SELECT ... FROM acl_grants WHERE resource_type=$1 AND resource_id=$2 AND grant_status='active' AND revoked_at IS NULL ORDER BY created_at DESC`，无 LIMIT，随授权条数无界增长）；`rooms.go:199`（按房间聚合的未读计数 map）、`POST /api/v1/export`（按设计的全量文档导出 zip）、`GET /api/v1/auth/tenants`（账号所属组织固有少量）属设计内全量，保留不改。本轮把 ACL 授权列表改为 keyset 分页；`site/features/islands/community/access.tsx` 仅读取 `grants` 键，分页响应保持兼容，不改页面。
- 实现：`engine/internal/auth/session.go`：新增 `ACLGrantListDefaultLimit = 50`、`ACLGrantListMaxLimit = 200`、`ACLGrantListOptions{Limit int; BeforeAt time.Time; BeforeID uuid.UUID}`、`ACLGrantPage{Grants []ACLGrantSummary; HasMore bool; Total int64}`；删除无界的 `ListResourceACL`（全仓唯一调用方是该 handler，已由 `rg` 确认），替换为 `ListResourceACLPage(ctx, pc, resourceType, resourceID, opts)`：保留 `resourceType == "space"` 先 `AuthorizeSpace(ctx, pc, resourceID, "admin")` 的授权前置，`Limit` 越界回退 50，`hasBefore = opts.BeforeID != uuid.Nil`，SQL `SELECT id, subject_type, subject_id, resource_type, resource_id, role, effect, grant_source, created_at FROM acl_grants WHERE `+resourceFilter+` AND (NOT $3::boolean OR created_at < $4 OR (created_at = $4 AND id < $5)) ORDER BY created_at DESC, id DESC LIMIT $6`（`resourceFilter = resource_type = $1 AND resource_id = $2 AND grant_status = 'active' AND revoked_at IS NULL`，参数 `limit+1`，第 `limit+1` 行只置 `HasMore=true`），关闭 rows 后同过滤 `SELECT COUNT(*)` 得 `Total`，空页初始化 `Grants: []ACLGrantSummary{}`。新增 `engine/internal/httpapi/acl_list.go`：`listSpaceACL` 顺序为 `no-store` → 解析 path id（400 `invalid space id`）→ `parseTimeIDListQuery(req.URL.Query(), auth.ACLGrantListDefaultLimit, auth.ACLGrantListMaxLimit)`（复用 §134 的 `timeIDCursor` 编解码与 limit/cursor 校验）→ `r.svc.Auth == nil` 503 `db unavailable` → 调 `ListResourceACLPage` → `has_more && len>0` 取页尾 `(CreatedAt, ID)` 生成 `next_cursor` → `keysetListResponse("grants", page.Grants, page.Total, page.HasMore, nextCursor)` 输出 `{grants, total, has_more, next_cursor}`。`router_v2.go` 的 `GET /api/v1/spaces/{id}/acl` 改为 `r.withAuth(r.listSpaceACL)`；`openapi.go` 该路由摘要改为分页口径。无新迁移、不改页面。
- 测试：新增 `engine/internal/httpapi/acl_list_test.go`：`TestACLListConstants`（50/200）、`TestSpaceACLHandlerValidationBeforeDB`（非法 space id 400 `invalid space id` 且带 `no-store`、space id 先于 `limit=0`；五种非法 limit 400 `limit must be between 1 and 200` + `no-store`；三种坏游标 400 `invalid cursor`；`limit=999&cursor=bad` 先报 limit；合法查询（默认/limit=1/200、合法游标）到 `&Router{}` nil Auth 503 `db unavailable` 不 panic）、`TestSpaceACLListSQLGuard`（源码守卫 service 的授权前置、`resourceFilter`、keyset 条件、`ORDER BY created_at DESC, id DESC LIMIT $6`、`SELECT COUNT(*) FROM acl_grants`、空页初始化与 handler 校验/响应/路由委托/openapi 摘要；禁止 `OFFSET `、旧 `ListResourceACL(req.Context(), pc`、旧 `map[string]any{"grants": grants}` 与无 id 次序的 `ORDER BY created_at DESC\n`）。离线测试全绿（`./internal/httpapi ./internal/auth ./internal/pub ./internal/registry ./internal/events`），`go vet ./internal/httpapi ./internal/auth`、`go vet ./...`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21804198 字节（sha256 `91472b0c4e11aed665b2aabcd582782ca9495a0bd600fa8a6a41328b4dd33412`，自 `82e313e`）已部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-spaceAcl`（§134 版 21804319），无新迁移，容器 healthy。线上只读冒烟 **41/41 PASS**（全部 GET，无写入）：生产空间 `01a27cce-8f10-715f-9e01-f5ff6f1cfa79` 的 `GET /spaces/{id}/acl` 返回 200、`Cache-Control: no-store`、`grants` 为数组且 `total=1`、`has_more=false`、`next_cursor=""`；`limit=1` 返回总 1 条且 `has_more=false`、`next_cursor=""`；epoch-0 游标得空页 `grants=[]`、`has_more=false`、`next_cursor=""`、`total=1`；`limit=200` 200、未知参数 200；非法 space id 400 `invalid space id`，且 `not-a-uuid&limit=0` 仍先报 `invalid space id`；`limit=0/201/abc/-1/1.5` 400 `limit must be between 1 and 200`；5 种坏游标（坏串/`v2|...`/非法 uuid/超 256 字节）400 `invalid cursor`；`limit=999&cursor=bad` 先报 limit；未认证（含带坏 limit）401；随机不存在空间返回 403/404（授权前置，不泄露）；回归 `/spaces/{id}/documents`、`/templates`、`/pats?limit=1`、`/sites?limit=1`、`/registry/components`、`/contacts?section=friends`、`/categories`、`/agents`、`/directory/overview?limit=5`、`/notifications`、`/workflow-templates` 均 200；线上 `openapi.json` 已含新分页摘要。19 项基线冒烟前后均为 `0|0|0|230|460|3|0|0|0|115|3|9|48|7|0|0|0|0|0`。
- 说明与残留：生产该空间仅 1 条 ACL 授权，多页翻页（`has_more=true` + `next_cursor` 续页）、同 `created_at` 的 id 次序与超过 200 条截断仅由单测/源码守卫覆盖；响应新增 `total/has_more/next_cursor`，超过默认 50 条时只返回最新一页，站点 `access.tsx` 仍读取 `grants` 键故兼容（页面本轮按要求不改）。至此 handler/service 审计中无界列表读取已全部改为 keyset 分页或固定上限/设计内全量，后端读取面的分页收口结束。
## 136. 2026-12-24 交付记录：memory_remember 幂等键生效（idempotency_key）

- 背景：`mcp` 工具 `memory_remember` 的 InputSchema 早已声明 `idempotency_key`，但 `memory.RememberInput` 没有该字段，MCP/REST 解码时被静默丢弃，同一幂等键重试（尤其载荷略有变化时）会多写一条记忆；§38 交付记录把此项列为未做候选。`agent_memories` 表已有从未使用的 `source_hash TEXT` 列，可复用为幂等标记而无须迁移。
- 实现：`engine/internal/memory/service.go`：`RememberInput` 新增 `IdempotencyKey string json:"idempotency_key,omitempty"`；`ValidateRememberInput` 在枚举校验之后 trim 并校验 `idempotency_key` 非空时 ≤128 字节且不含空白/控制字符（`unicode.IsSpace`/`unicode.IsControl`），否则 400 `idempotency_key must be at most 128 bytes without whitespace or control characters`（触库前完成）；新增 `maxIdempotencyKeyBytes = 128` 与 `idempotencySourceHash(key) = "idem:" + security.SHA256Bytes([]byte(key))`（稳定、不可逆，原始 key 不落库不回显）。`Remember` 计算 `idemHash`（key 为空时为空串），事务内先执行第 0 步幂等重放：`SELECT id, epistemic_status, lifecycle_status FROM agent_memories WHERE owner_principal_id = $1 AND source_hash = $2 ORDER BY created_at ASC LIMIT 1`，命中则返回原 `memory_id`/状态且 `deduplicated=true`（即使本次载荷与首次不同），非 `pgx.ErrNoRows` 错误直接返回；未命中继续原第 1 步精确去重、第 2 步 confirmed 冲突检查；INSERT 列表增加 `source_hash`，值 `NULLIF($16, '')`，参数末尾追加 `idemHash`（`source_ref` 仍透传，不存幂等键明文）。`internal/mcp/tools_registry.go` 的 `memory_remember` 描述、`internal/mcp/prompts_resources.go` 产品手册 Memory 段、`internal/httpapi/openapi.go` 的 `POST /api/v1/memories` 摘要同步声明该契约。无新迁移（复用 0001 表 `source_hash` 列）、不改页面。
- 测试：新增 `engine/internal/memory/remember_idempotency_test.go`：`TestValidateRememberInputIdempotencyKey`（trim、空白归空、128 字节边界通过、129 字节/空格/制表符/换行/控制字符 400 指定文案、枚举错误仍优先）；`TestIdempotencySourceHash`（确定性、不同 key 不同、`idem:`+64 hex、不含原始 key）；`TestRememberIdempotencySQLGuard`（源码守卫结构体字段、常量、哈希函数、第 0 步在精确去重之前、查询与 INSERT 含 `source_hash`/`NULLIF($16, '')`/`idemHash`，禁止把原始 `IdempotencyKey,` 作为参数或持久化、禁止 `OFFSET `；并守卫 MCP 工具描述、产品手册、openapi 摘要）。离线测试全绿（含 `memory`/`mcp`/`httpapi` 与十包），`go vet ./internal/memory ./internal/mcp ./internal/httpapi`、`go vet ./...`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21806494 字节（sha256 `f203175ee804bb2b7492c304b4639dd77de2d671ad9fb447aae4a6803ace79cd`，自 `d1081ed`）已部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-memIdem`（§135 版 21804198），无新迁移，容器 healthy。线上只读冒烟 **20/20 PASS**（无成功写入）：`GET /memories?limit=5` 200 且 `memories` 为数组；五个被拒 `POST /memories`（全不写行）：`idempotency_key` 含空格 / 129 字节 / 制表符均 400 `idempotency_key must be at most 128 bytes without whitespace or control characters`，非法枚举 + 坏幂等键 400 `memory_type must be one of episodic, semantic, procedural, contextual`（枚举优先），非字符串幂等键 400；未认证 POST 401；线上 `openapi.json` 的 `POST /api/v1/memories` 摘要含 `idempotency_key`；回归 `/spaces/{id}/acl`、`/templates`、`/pats?limit=1`、`/sites?limit=1`、`/registry/components`、`/contacts?section=friends`、`/categories`、`/agents`、`/directory/overview?limit=5`、`/notifications`、`/workflow-templates` 均 200。19 项基线本轮前后均为 `0|0|0|230|460|4|0|0|1|115|3|9|48|7|0|0|0|0|0`（相较 §135 的 `3|0|0|0`，`agent_conversations` 3→4、`agent_conversation_events` 0→1 来自 08:40 UTC 另一会话/用户新建的 DM「单聊 · agy-app」，同时 `agent_memories` 0→3 亦为该活动写入；冒烟全部为 GET 或被拒 POST，`agent_memories WHERE canonical_key='k'` 冒烟后仍为 0，证明无写入）。
- 说明与残留：生产未执行成功 remember（保持只读边界），幂等重放命中（相同 key 载荷不同返回原 `memory_id` + `deduplicated=true`）、跨 owner 隔离、并发双写未加唯一约束（`source_hash` 无唯一索引，极端并发重试仍可能各插一行，依赖精确去重唯一索引兜底同载荷场景）仅由单测/源码守卫覆盖；如后续需要强一致可在新迁移中加 `(tenant_id, owner_principal_id, source_hash)` 部分唯一索引。
## 137. 2026-12-24 交付记录：记忆幂等部分唯一索引与并发重放（迁移 0035）

- 背景：§136 让 `memory_remember` 的 `idempotency_key` 生效，但只在事务内先查 `source_hash`，`agent_memories` 上没有对应唯一约束；同 owner 同 key 的极端并发重试可能都查不到旧行，随后各自 INSERT 一条。§136 交付记录将此列为残留项。
- 实现：新增迁移 `engine/migrations/0035_agent_memories_idempotency_unique.sql`：`CREATE UNIQUE INDEX IF NOT EXISTS uq_agent_memories_owner_idem_hash ON agent_memories (tenant_id, owner_principal_id, source_hash) WHERE source_hash LIKE 'idem:%';`（回滚注释 `DROP INDEX`），只约束 `idem:` 前缀行，不干扰原有普通 `source_hash`。`engine/internal/memory/service.go`：新增常量 `idempotencyUniqueIndex`、哨兵错误 `errIdempotencyUniqueViolation`、`isIdempotencyUniqueViolation`（`pgconn.PgError` Code `23505` 且 ConstraintName 匹配）、`lookupRememberByIdempotency`（抽出原第 0 步查询，返回 `RememberResult{..., Deduplicated:true}`）；`Remember` 的 INSERT 若命中该唯一索引则返回 `errIdempotencyUniqueViolation` 触发回滚，`WithTenantTx` 之后检测该哨兵并在新租户事务中重放已提交的胜者记录（唯一冲突只会发生在胜者提交之后），无其他错误码被吞并。接口、响应结构、MCP 工具描述均无变化。
- 测试：新增 `engine/internal/memory/remember_race_test.go`：`TestIsIdempotencyUniqueViolation`（正确索引/码命中，其他约束或其他码与 nil 不命中，索引名常量）；`TestRememberIdempotencyRaceRecoveryGuard`（源码守卫常量、哨兵、分类函数、查询复用、INSERT 冲突分支、失败后新事务重放、禁止原始 key 入参；校验迁移 0035 索引、列、谓词与回滚语句）。`remember_idempotency_test.go` 的换行缩进期望适配抽取后的 helper（仍守卫 `ORDER BY created_at ASC` + `LIMIT 1`）。离线十包测试全绿，`go vet ./...`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21806877 字节（sha256 `40953c26e91b951e2c1474f66cf1faf346a59ed5ecf83ab64f59229102f15d83`，提交 `871a715`）已部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-memUidx`（§136 版 21806494）；重新构建 engine/migrator 镜像并执行 `migrator` 成功，`schema_migrations` 出现 `0035_agent_memories_idempotency_unique.sql`，`pg_indexes` 确认索引定义 `(tenant_id, owner_principal_id, source_hash) WHERE (source_hash ~~ 'idem:%'::text)`，现存 `source_hash LIKE 'idem:%'` 行数 0；容器 healthy。线上只读冒烟 **16/16 PASS**：`GET /memories?limit=5` 200 数组、两类非法 `POST /memories` 仍 400 指定文案、未认证 401、`openapi.json` 含 `idempotency_key`，以及 `/spaces/{id}/acl`、`/templates`、`/pats?limit=1`、`/sites?limit=1`、`/registry/components`、`/contacts?section=friends`、`/categories`、`/agents`、`/directory/overview?limit=5`、`/notifications`、`/workflow-templates` 均 200；19 项基线前后均为 `0|0|0|230|460|4|0|0|1|115|3|9|48|7|0|0|0|0|0`（冒烟无可写请求）。
- 说明与残留：保持只读边界，生产未执行成功 remember 或真实并发双写；索引存在性与迁移已在线核验，`23505` 分类与重放路径由单测/源码守卫覆盖，端到端并发重放需在带 Postgres 的集成环境实际验证；未来若普通 `source_hash` 也需要唯一性，应另建独立部分索引，避免影响非幂等来源。
## 138. 2026-12-24 交付记录：补齐 SSE `conversation.member` 成员变更事件

- 背景：计划 §6.3 协议约定实时事件含 `conversation.message`、`conversation.task`、`conversation.updated`、`conversation.member`、`conversation.deleted`、`conversation.read`，实现与产品手册一直只覆盖另外五种；成员增删/退出/加入只发 `conversation.updated`，客户端无法区分“成员变化”与其他会话更新，属于核心协议未闭环项。
- 实现：`engine/internal/httpapi/conversation_sse.go` 新增 `conversationMemberPayload(convID, action, members, actor)`，载荷固定为 `{conversation_id, action, members[], actor_principal_id?}`（action 取值 `added|removed|left|joined`，空 members 归一为 `[]`，nil actor 省略，nil 会话或空 action 返回 nil）。REST 接入五处：`conversations.go` 的 add members（`added`，提交后对当前成员广播）、remove member 与 leave（`removed`/`left`，沿用变更前抓取的 recipients，使被移除/退出的成员现有连接也能收到）；`conversation_invites.go` 的邀请直接加入与 join request approve（`joined`），并保留原有 `conversation.updated` 广播。MCP 在 `mcp/conversations.go` 增加同构 `conversationMemberEventPayload`，接入 `conversation_manage.go` 的 `add_members`/`remove_member`、`conversation_manage_members.go` 的 `leave`、`conversation_invites.go` 的 `approve_join_request`。`conversation.member` 不在 `conversationLifecycleWebhookEvents` 映射中，因此只走 SSE、不产生额外 webhook/outbox 写入；`conversation.updated` 既有行为保持不变。`mcp/prompts_resources.go` 产品手册 Realtime 段补充事件名、载荷与“移除/退出成员仍收到事件”的说明。
- 测试：`httpapi/conversation_sse_test.go` 新增 `TestConversationMemberPayload`（字段、action、actor 省略、nil members 归一、nil 会话/空 action 返回 nil）；新增 `httpapi/conversation_member_event_test.go` 的 `TestConversationMemberEventWiring` 源码守卫（REST 五处、MCP 四处、两个 payload helper、产品手册契约）。离线十包测试全绿，`go vet ./internal/httpapi ./internal/mcp`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21808486 字节（sha256 `5cb86d788476f1f84c76c332e9c84d2594d7b9c9ca83dd97dce808feac62d830`，提交 `107ac1e`）已部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-convMember`（§137 版 21806877），无新迁移，容器 healthy。线上只读冒烟 **16/16 PASS**：`GET /conversations?limit=5` 200 且 `data` 为数组、`openapi.json` 含 `/api/v1/events/stream`、MCP `resources/read` 读取 `xingyu://guide/product-manual` 200 且含 `conversation.member` 与 `actor_principal_id`、SSE `/api/v1/events/stream` 200 并收到 `event: connected`，回归 `/spaces/{id}/acl`、`/templates`、`/pats?limit=1`、`/sites?limit=1`、`/registry/components`、`/contacts?section=friends`、`/categories`、`/agents`、`/directory/overview?limit=5`、`/notifications`、`/workflow-templates` 均 200；19 项基线前后均为 `0|0|0|230|460|4|0|0|1|115|3|9|48|7|0|0|0|0|0`。
- 说明与残留：保持只读边界，未在生产执行成员增删，因此 `conversation.member` 的端到端推送仅由 payload 单测 + 源码守卫覆盖（包括 recipients 取自变更前事务）；页面适配未做（按用户“页面不用管”）；计划 §6.3 中另一个仅文档事件 `agent.status` 仍未实现，留作后续协议收口。
## 139. 2026-12-24 交付记录：补齐 SSE `agent.status` Agent 上下线事件（§6.3 事件全集收口）

- 背景：计划 §6.3 实时事件约定最后一项 `agent.status`（Agent 上下线）此前只有协议文字，实现只有租户级 `war_room.heartbeat` 原始心跳广播，客户端无法直接得知某个 Agent 从离线变在线或反之；§138 交付记录将其列为下一项。
- 实现：`engine/internal/mcp/war_room.go` 新增 `agentStatusChange{Agent,Status}`、`relayOnlineTTL = 90 * time.Second` 与 `relayAgentStatusChanges(prevOnline, nextOnline, onlineElsewhere)`（纯函数，按 agent 排序返回 online/offline 变化；已在本节点在线不重复在线、仍由其他在线节点托管的 agent 不报离线）。`RelayHeartbeat` 在 `WithTenantTx` 内先 `SELECT agents, status, (last_seen_at > NOW() - INTERVAL '90 seconds') ... FOR UPDATE` 得本节点旧快照（仅 `status='online'` 且未过期才算此前在线，过期节点心跳恢复时其 agents 按重新上线处理），再 upsert 新快照并构造 new online 集合（显式 `status=offline` 时为空）；仅对本节点新增/移除的候选 agent 查询其他节点：`SELECT DISTINCT LOWER(a) FROM agent_relay_nodes, LATERAL unnest(agents) AS a WHERE tenant_id=$1 AND node_id<>$2 AND status='online' AND last_seen_at > NOW()-INTERVAL '90 seconds' AND LOWER(a)=ANY($3)` 得 `onlineElsewhere`，计算变化并在提交后逐个 `s.sse.Broadcast(pc.TenantID, "agent.status", {agent, status, node_id, last_seen_at})`（`last_seen_at` 为 UTC RFC3339）；原 `war_room.heartbeat` 广播保留不变。`mcp/prompts_resources.go` 产品手册 Realtime 段补充 `agent.status` 生效条件与载荷契约。无新接口、无迁移、不改页面。
- 测试：新增 `engine/internal/mcp/agent_status_test.go`：`TestRelayAgentStatusChanges` 覆盖新上线排序、稳定心跳无事件、移出离线、显式离线、其他节点仍托管不报离线、他节点已在线不重复上线、同时上下线排序；`TestAgentStatusEventWiring` 源码守卫旧快照 `FOR UPDATE`、90 秒新鲜窗口、他节点候选查询、纯函数调用、`agent.status` 广播字段、`war_room.heartbeat` 保留及产品手册契约。离线十包测试全绿，`go vet ./internal/mcp ./internal/httpapi`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21811848 字节（sha256 `29eae3151fb71fcc08ddba1af36bac59dd3175107b0ce5de5db85fccc94cf242`，提交 `e17d3ba`）已部署，备份 `/opt/xingyu/xingyu-engine.bak-20261224-agentStatus`（§138 版 21808486），无新迁移，容器 healthy。线上只读冒烟 **16/16 PASS**：`GET /conversations?limit=5` 200（`data` 数组）、`openapi.json` 含 `/api/v1/events/stream`、MCP `resources/read` 读取 `xingyu://guide/product-manual` 200 且含 `` `agent.status` `` 与 `{agent, status (online|offline), node_id, last_seen_at}` 契约、SSE 流 200 并收到 `event: connected`，回归 `/spaces/{id}/acl`、`/templates`、`/pats?limit=1`、`/sites?limit=1`、`/registry/components`、`/contacts?section=friends`、`/categories`、`/agents`、`/directory/overview?limit=5`、`/notifications`、`/workflow-templates` 均 200；19 项基线前后均为 `0|0|0|230|460|4|0|0|1|115|3|9|48|7|0|0|0|0|0`。
- 说明与残留：保持只读边界，未在生产发送心跳或改 relay 状态，`agent.status` 的实时推送由纯函数单测 + 源码守卫覆盖；90 秒过期仅有查询侧 TTL，未增加后台定时扫描主动为用户补发 offline（节点显式 `status=offline`、心跳列表移除 agent 或切换节点时会发）；计划 §6.3 六类事件（message/task/updated/member/deleted/read）加 `agent.status` 至此均有实现与文档。
## 140. 2026-12-24 交付记录：后台清扫过期中继节点并补发 `agent.status` offline

- 背景：§139 交付记录残留「`agent.status` 90 秒过期只有查询侧 TTL，无后台定时扫描补发 offline」——中继节点静默死亡（没有显式 `status=offline` 心跳、也没有从 agents 列表移除）时 `agent_relay_nodes` 行永远保持 `status='online'`，其 agents 不会收到 `offline` 事件，客户端依赖 90 秒窗口自行判断且恢复前无重放。本轮补后台清扫闭环。
- 实现：`engine/internal/mcp/agent_status_sweep.go`（新增）新增 `RelaySweepInterval = 30 * time.Second`、`staleRelayNode`/`staleRelayStatusChange` 与纯函数 `staleRelayStatusChanges(stale, onlineElsewhere)`（小写去空白归一化、空 handle 跳过、按 agent 排序；多个过期节点同时列出同一 agent 时取 `last_seen_at` 最新节点，平局取 `node_id` 较小者；仍被其他新鲜在线节点托管的 agent 抑制不发）。`Server.SweepStaleRelays(ctx)` 用 `adminPool` 查询 `SELECT id FROM tenants WHERE status = 'active'`，逐租户调 `sweepStaleRelaysTenant`：在 `appPool.WithTenantTx` 内 `UPDATE agent_relay_nodes SET status = 'offline' WHERE tenant_id = $1 AND status = 'online' AND last_seen_at <= NOW() - INTERVAL '90 seconds' RETURNING node_id, agents, last_seen_at`（已持行锁，心跳并发更新 `last_seen_at` 后该行不满足条件自动跳过），无过期行直接返回；有则对候选 agents 查询 `SELECT DISTINCT LOWER(a) FROM agent_relay_nodes, LATERAL unnest(agents) AS a WHERE tenant_id = $1 AND status = 'online' AND last_seen_at > NOW() - INTERVAL '90 seconds' AND LOWER(a) = ANY($2)` 得 `onlineElsewhere`，提交后对每个变化 `s.sse.Broadcast(tenantID, "agent.status", {agent, status: "offline", node_id, last_seen_at})`。`server.go` 的 `Server` 增 `adminPool *db.Pool` 与 `SetAdminPool`；`cmd/xingyu-engine/main.go` 的 `buildApp` 调 `mcpSrv.SetAdminPool(adminPool)`，`serve` 模式新增第 5 个后台 goroutine 每 `mcp.RelaySweepInterval` 调 `app.mcpServer.SweepStaleRelays(ctx)`（`ctx.Done()` 退出）。因只选 `status='online'` 行，清扫后状态翻 `offline` 保证幂等不重复发；节点恢复心跳时旧快照读到 `offline` 会把其 agents 重新按 `online` 广播。`mcp/prompts_resources.go` 产品手册 Realtime 段补充 30 秒清扫说明。无新接口、无迁移、不改页面。
- 测试：新增 `engine/internal/mcp/agent_status_sweep_test.go`：`TestStaleRelayStatusChanges` 6 场景（空输入、归一化+排序、双过期节点同一 agent 取最新心跳、平局取小 node_id、其他新鲜节点托管抑制、全部他处托管不发）；`TestRelaySweepWiring` 源码守卫清理 SQL 条件/`RETURNING`、`onlineElsewhere` 查询、纯函数调用、`agent.status` 广播字段、`server.go` 字段与 setter、`main.go` 装配与 30 秒 ticker、产品手册清扫说明。离线十一包测试全绿（mcp 0.084s、httpapi 0.357s 等），`go vet ./internal/mcp ./cmd/xingyu-engine`、`go build ./...` 通过。
- 部署与线上验证：arm64 二进制 21813826 字节（sha256 `0fc7db1558b5f93d3e0d8e47f7c74d308c9ecf0bd083718baf21677be00c46f7`，提交 `786b7d2`）。注意部署前发现生产被另一并发会话在两分钟内替换过两次（`xingyu-engine` 分别变为 15335584 / sha `63a1daec…` 与 15401120 / sha `4d9e75ec…`，备份 `xingyu-engine.bak-20261224-relayPoll`；该二进制含 `relay_poll` 但缺 §139 `agent.status`，未推送到 `beta-fork/main`），按任务约定以当前生产状态为准守卫部署：先确认线上 sha 仍为 `4d9e75ec…`，将并发版本留存为 `/opt/xingyu/xingyu-engine.bak-20261224-staleSweep-prev`（15401120），再替换并重建 engine 容器，healthy，`/tmp/x-staleSweep.log` 已删；无新迁移。线上只读冒烟 **17/17 PASS**：`GET /conversations?limit=5` 200、`openapi.json` 含 `/api/v1/events/stream`、MCP `resources/read` 产品手册含 `agent.status` 与 30 秒清扫说明、SSE 收到 `connected`、11 个回归接口（`/spaces/{id}/acl`、`/templates`、`/pats?limit=1`、`/sites?limit=1`、`/registry/components`、`/contacts?section=friends`、`/categories`、`/agents`、`/directory/overview?limit=5`、`/notifications`、`/workflow-templates`）均 200；19 项基线前后一致 `0|0|0|230|460|4|0|0|1|115|3|9|48|7|0|0|0|0|0`；远端二进制字符串确认含 `relay sweep list tenants failed`。
- 说明与残留：保持只读边界，生产未人为制造失联节点，清扫路径由纯函数单测与源码守卫覆盖（`SweepStaleRelays` 的 SQL 事务分支无本地 Postgres 实跑）；生产清扫实际触发时若与并发部署交错，以线上当前二进制为准。另一并发会话的 `relayPoll` 版本未在 `beta-fork/main`，如对方继续发布请以其重推后的线上状态复核。计划 §6.3 事件与 §139 的 90 秒 TTL 残留至此闭环。
- 并发推送收口（补记）：推送文档时发现另一并发会话基于本提交 `786b7d2` 推送了 `51f9bdf perf(relay): batch poll rooms and stop counting heartbeat room_read`（仅 `relay_poll` 相关，不触及本文件改动），本轮文档提交已 rebase 到 `51f9bdf` 之上再推送（文档提交 `40d12ef`）；为不丢失该并发能力，随后以 `40d12ef` 重新构建 arm64 二进制 21818576 字节（sha256 `befae95ea82bef448d6ac8f4d75020714bdea78bd56c9e00dad19e10b4d1188d`）并守卫部署（旧 `0fc7db…` 留存为 `/opt/xingyu/xingyu-engine.bak-20261224-staleSweep`，15401120 的并发 relayPoll 版仍在 `-staleSweep-prev`），容器 healthy；远端字符串确认同时含 `relay_poll`（2）与 `relay sweep list tenants failed`（1）；组合构建上重跑只读冒烟仍 **17/17 PASS**，19 项基线前后一致 `0|0|0|230|460|4|0|0|1|115|3|9|48|7|0|0|0|0|0`。`51f9bdf` 的 `mcp`/`httpapi` 离线测试同树复跑全绿（0.081s / 0.305s）。
## 141. 2026-12-24 交付记录：`GET /api/v1/e2ee/keys` keyset 分页（本人密钥优先）

- 背景：继续盘点后端无界读取，`GET /api/v1/e2ee/keys`（`httpapi/router_e2ee.go`）此前直接调用 `doc.Service.ListE2EEKeys`，SQL 无 `LIMIT`：默认 scope 一次返回本人全部状态密钥，`scope=tenant` 一次返回全租户所有主体 `active` 密钥（含公钥）。客户端 `site/features/crypto/client-sync.ts` 与桌面端 `desktop/ui/bridge.js` 仍只消费 `keys` 数组。
- 实现：`engine/internal/doc/e2ee.go` 新增 `E2EEKeyListDefaultLimit = 100`、`E2EEKeyListMaxLimit = 200`、`E2EEKeyListOptions{Scope, Limit, BeforeOwn, BeforeAt, BeforeID}`、`E2EEKeyPage{Keys, HasMore, Total}` 与 `ListE2EEKeysPage`：在 `WithTenantTx` 内，`scope == "tenant"` 走 `WHERE status = 'active' AND (NOT $2::boolean OR ((principal_id = $1), created_at, id) < ($3::boolean, $4::timestamptz, $5::uuid)) ORDER BY (principal_id = $1) DESC, created_at DESC, id DESC LIMIT $6`，其它 scope 走 `WHERE principal_id = $1 AND (NOT $2::boolean OR (created_at, id) < ($3::timestamptz, $4::uuid)) ORDER BY created_at DESC, id DESC LIMIT $5`；两者均以 `limit+1` 判 `HasMore`，显式 `rows.Close()` 后再用同范围 `COUNT(*)` 填 `Total`。原 `ListE2EEKeys` 保留为内部包装（`Limit = E2EEKeyListMaxLimit`），MCP `ResolveMCPKeyForEncrypt` 不受影响。`engine/internal/httpapi/e2ee_keys_list.go`（新增）实现游标 `encodeE2EEKeyCursor`/`decodeE2EEKeyCursor`（`base64url("v1|<own 0|1>|<unix_nano>|<uuid>")`，上限 256 字节；错版本、非法 own、缺字段、负纳秒、`uuid.Nil`、多余字段全部拒绝）与 `listE2EEKeys` handler：`limit` 经 `parseBoundedLimit`（默认 100、1..200，先于 cursor 校验），畸形 cursor 400 `invalid cursor`，`r.svc.Doc == nil` 返回 503 `db unavailable`；响应经 `keysetListResponse("keys", page.Keys, page.Total, page.HasMore, nextCursor)` 保留 `keys` 键并追加 `total`/`has_more`/`next_cursor`，`next_cursor` 以最后一条的 `own = (last.PrincipalID == pc.EffectiveUserID())` 编码。`router_e2ee.go` 注册改为 `r.withAuth(r.listE2EEKeys)`。无新迁移、无新接口、不改页面。
- 测试：`engine/internal/httpapi/e2ee_keys_list_test.go`（新增）含 `TestE2EEKeysListConstants`、`TestE2EEKeyCursorRoundTrip`（own true/false 往返、epoch-0 接受、13 种畸形拒绝）、`TestE2EEKeysHandlerValidationBeforeDB`（limit/cursor 校验先于 DB、`no-store`、无 DB 503）、`TestE2EEKeysListSQLGuard`（两条 SQL 的行值比较/`ORDER BY`/`LIMIT`、`COUNT(*)`、路由与响应形状源码守卫，并禁止旧写法与 `OFFSET`）。离线 11 包测试全绿（`doc` 0.032s、`httpapi` 0.264s 等），`go build ./internal/... ./cmd/...`、`go vet ./internal/doc ./internal/httpapi` 通过。
- 部署与线上验证：自 `01b0a5c` 构建 arm64 二进制 21822386 字节（sha256 `9e686a94dd27285e80953587b3fe4c81d91aec4262e5696859de8de4c40d3332`），守卫旧 `befae95e…` 部署，旧版留存 `/opt/xingyu/xingyu-engine.bak-20261224-e2eeKeys`（21818576），容器 `xingyu-engine` healthy。只读冒烟 **20/20 PASS**：`GET /api/v1/e2ee/keys?limit=50` 200 且响应含 `keys[]`/`total`/`has_more`/`next_cursor`、`scope=tenant&limit=10` 200、`limit=999` 400 `limit must be between 1 and 200`、`cursor=!!bad` 400 `invalid cursor`，以及 16 项回归（会话列表、OpenAPI、MCP 产品手册含 `agent.status` 清扫说明、SSE `connected`、11 个列表/概览接口 200）。19 项基线前后一致 `0|0|0|230|460|4|0|0|1|115|3|9|48|7|0|0|0|0|0`。
- 说明与残留：本机无 Postgres，跨页游标与 `scope=tenant` 行值比较只由纯函数单测与源码守卫覆盖（生产只读边界下未人为造第二密钥/第二主体）；`POST /api/v1/e2ee/keys` 仍未限制每主体可注册密钥数量（单条 body 已有 64 KiB 上限）；`GET /api/v1/documents/{id}/review` 仍一次返回该文档全部批注（`document_annotations` 查询无 `LIMIT`），留待下一轮。
## 142. 2026-12-24 交付记录：文档复核批注分页与 E2EE 密钥注册上限

- 背景：§141 残留两项加固——`GET /api/v1/documents/{id}/review`（`httpapi/studio.go` 的 `reviewDetails`）一次返回该文档全部批注且 `ORDER BY created_at DESC` 无 `LIMIT`、无并列次序；`POST /api/v1/e2ee/keys`（`doc.Service.RegisterE2EEKey`）未限制单主体密钥数量，且 `kid`/`label` 无长度上限，反复注册/吊销可无界增长 `user_e2ee_keys`。
- 实现：
  - 复核批注分页：新文件 `engine/internal/httpapi/document_review_list.go` 定义 `reviewAnnotationListDefaultLimit = 100`、`reviewAnnotationListMaxLimit = 200`；`reviewDetails` 先经 `parseTimeIDListQuery(req.URL.Query(), ...)` 校验 `limit`/`cursor`（畸形 400，先于授权/DB），补 `r.svc.Doc == nil || r.svc.AppPool == nil` 503 `db unavailable`；查询改 `WHERE document_id=$1 AND (NOT $2::boolean OR created_at < $3 OR (created_at = $3 AND id < $4)) ORDER BY created_at DESC, id DESC LIMIT $5`（`limit+1` 判 `has_more`），显式 `rows.Close()` 后回查 `SELECT COUNT(*) FROM document_annotations WHERE document_id=$1`；结果 `{annotations, verification, total, has_more, next_cursor}`，`next_cursor` 复用 `encodeTimeIDCursor`（`v1|<unix_nano>|<uuid>`），空批注由 `var annotations []collab.Annotation` 改为 `make([]collab.Annotation, 0)` 返回 `[]`。`register("GET /api/v1/documents/{id}/review", "knowledge:read", r.reviewDetails)` 路由不变，`site/features/islands/writing/review-api.ts` 仅取 `verification`/`annotations`，向后兼容。
  - E2EE 密钥注册上限：`engine/internal/doc/e2ee.go` 新增 `E2EEKeyActiveMaxPerPrincipal = 32`、`E2EEKeyTotalMaxPerPrincipal = 200`；`RegisterE2EEKey` 在解析公钥前先校验 `kid` ≤128 字节（400 `kid must be at most 128 bytes`）与 `label` ≤120 字符（`utf8.RuneCountInString`，400 `label must be at most 120 characters`）；事务内先 `SELECT pg_advisory_xact_lock(hashtext('e2ee_keys:' || $1::text))` 按主体串行化，再 `SELECT COUNT(*) FILTER (WHERE status = 'active' AND kid <> $2), COUNT(*) FILTER (WHERE kid <> $2) FROM user_e2ee_keys WHERE principal_id = $1`：活跃数（排除当前 `kid`，同 `kid` 重复注册/重激活不占新名额）达 32 返回 409 `CONFLICT` `active E2EE key limit reached (max 32); rotate or revoke a key first`，总数达 200 返回 409 `CONFLICT` `E2EE key limit reached (max 200); reuse an existing kid`；`UpdateE2EEKeyStatus` 置 `rotated`/`revoked` 后自动释放活跃名额。无新迁移、无新接口、不改页面。
- 测试：`engine/internal/doc/e2ee_key_limit_test.go`（新增：上限常量、`kid`/`label` 超限与边界值在解析公钥/触库前 400、`e2ee.go` 源码守卫含 advisory xact lock 与两条 409 文案并禁止会话级 `pg_advisory_lock(`）；`engine/internal/httpapi/document_review_paging_test.go`（新增：默认/上限常量、`reviewDetails` limit/cursor 校验先于 DB 且无 DB 返回 503、SQL/响应形状/路由源码守卫并禁止 `OFFSET` 与旧无界查询）。离线 11 包测试全绿（`doc` 0.028s、`httpapi` 0.251s 等），`go build ./internal/... ./cmd/...`、`go vet ./internal/doc ./internal/httpapi` 通过。
- 部署与线上验证：自 `68540d3` 构建 arm64 二进制 21824231 字节（sha256 `e7ca53118fda5cc2aad9572f7ddb465b4089ecbe940b7e82bc5dd7394260593c`），守卫旧 `9e686a94…` 部署，旧版留存 `/opt/xingyu/xingyu-engine.bak-20261224-harden142`（21822386），容器 `xingyu-engine` healthy。只读冒烟 **23/23 PASS**：`GET /api/v1/documents/01a27cce-deaf-7a30-b512-466b99b7c12d/review` 200 且含 `annotations[]`/`verification`/`total`/`has_more`/`next_cursor`、`limit=1` 200 且批注 ≤1、`limit=999` 400 `limit must be between 1 and 200`、`cursor=!!bad` 400 `invalid cursor`，加 §141 的 E2EE 密钥列表 4 项与本轮回归 15 项（会话、OpenAPI、MCP 产品手册、SSE `connected`、11 个列表/概览接口 200）。19 项基线前后一致 `0|0|0|230|460|4|0|0|1|115|3|9|48|7|0|0|0|0|0`。
- 说明与残留：生产保持只读边界，未调用 `POST /api/v1/e2ee/keys` 触发上限（未造真实密钥数据），注册上限、advisory 锁与并发串行化仅由纯单测与源码守卫覆盖；本机无 Postgres，复核分页跨页翻页与 `scope=tenant` 行值比较同样未在库上实跑。前端组件未消费新增的 `total`/`has_more`/`next_cursor` 字段（按用户口径暂不改页面）。此前列的「仅单测/源码守卫覆盖、生产未实测」分支属验证边界，未新增写操作冒烟。

## 143. 2026-12-24 交付记录：项目知识空间文档计数按已载入空间收敛

- 背景：继续按「万级至百万级数据大基座、优先保障速度」盘点后端无界读取。MCP `engine/internal/mcp/project_knowledge.go` 的 `loadProjectSpacesTx`（供 `projectKnowledgeMapTx`，被 `WarRoomOverview`（`GET /api/v1/war-room/overview`，`mcp/war_room.go`）在每次概览调用；以及 `findProjectKnowledgeTx`，被 `mcp/war_room_delete.go` 删除链路调用）对 `documents` 执行 `SELECT space_id, COUNT(*) FROM documents WHERE deleted_at IS NULL GROUP BY space_id`——无 `WHERE space_id` 限制、无 `LIMIT`，大租户每次房间概览都会全表聚合全部文档；而 `documents` 已有 `idx_documents_space_active(tenant_id, space_id, lifecycle_status, sort_key) WHERE deleted_at IS NULL`，按 `space_id` 过滤可走索引。
- 实现：`engine/internal/mcp/project_knowledge.go` 新增纯函数 `projectSpaceIDs(nodes []projectSpaceNode) []uuid.UUID`（空输入返回 `nil`，否则按节点顺序收集 id）；`loadProjectSpacesTx` 加载空间节点后若 `len(nodes) == 0` 直接返回 `(nodes, docs, nil)` 短路，否则计数 SQL 改为 `SELECT space_id, COUNT(*) FROM documents WHERE deleted_at IS NULL AND space_id = ANY($1::uuid[]) GROUP BY space_id` 并传 `projectSpaceIDs(nodes)`，错误仍按原逻辑忽略（`if err == nil`）。返回的计数语义不变（结果只查询已载入空间，调用方只读取这些空间的计数）。无新接口、无迁移、不改页面。
- 测试：新增 `engine/internal/mcp/project_knowledge_limits_test.go`：`TestProjectSpaceIDs`（`nil`/空切片返回 `nil`、顺序保持）；`TestProjectKnowledgeCountsScopedToSpaces` 源码守卫（`projectSpaceIDs` 定义与空短路分支、`space_id = ANY($1::uuid[])`、`GROUP BY space_id` 传参 `projectSpaceIDs(nodes)`，并禁止旧的无界 `FROM documents ... GROUP BY space_id` 写法）。离线十一包测试全绿（`doc` 0.040s、`memory` 0.042s、`httpapi` 0.277s、`mcp` 0.071s 等），`go vet ./internal/mcp`、`go build ./internal/... ./cmd/...` 通过。
- 部署与线上验证：代码 `3ba40c6`。自 `3ba40c6` 构建 arm64 二进制 21824791 字节（sha256 `dbf333f47e049f081e9e315c164b458dae072b4c8f701685e66e8cb2819c263d`），守卫旧 `e7ca5311…` 部署，旧版留存 `/opt/xingyu/xingyu-engine.bak-20261224-projCount`（21824231），容器 `xingyu-engine` healthy，远端 `/tmp/x-projCount.log` 已删；无新迁移。只读冒烟 **24/24 PASS**：新增 `GET /api/v1/war-room/overview` 200（覆盖 `projectKnowledgeMapTx` 路径），并复测 §142 复核批注 4 项、§141 E2EE 密钥 4 项、会话列表、OpenAPI、MCP 产品手册、SSE `connected` 与 11 个回归接口。19 项基线前后一致 `0|0|0|230|460|4|0|0|1|115|3|9|48|7|0|0|0|0|0`。
- 说明与残留：生产只读边界下未在 `EXPLAIN` 上比对百万行计划，索引可用性依据 `0001_initial_schema.sql` 的 `idx_documents_space_active` 定义与 SQL 过滤条件；`spaces` 查询仍按租户加载全部未删除空间（受租户空间数约束，未加硬上限以免截断项目树）。页面侧未消费各种新增分页字段与实时事件，按用户「页面不用管」口径不动。

## 144. 2026-12-24 交付记录：项目知识空间快照空间数上限

- 背景：§143 说明中遗留——`loadProjectSpacesTx`（`engine/internal/mcp/project_knowledge.go`，供 `projectKnowledgeMapTx` 的 `GET /api/v1/war-room/overview` 概览与 `findProjectKnowledgeTx` 的删除链路）加载租户下全部未删除空间 `FROM spaces s JOIN workspaces w ON w.id = s.workspace_id WHERE s.deleted_at IS NULL`，无 `ORDER BY`、无 `LIMIT`，空间极多的租户会在每次概览/删除时无界读取并建图。
- 实现：`engine/internal/mcp/project_knowledge.go` 新增 `const projectSpaceScanLimit = 5000`；`loadProjectSpacesTx` 的空间查询追加 `ORDER BY s.created_at, s.id` 与 `LIMIT $1`，绑定 `projectSpaceScanLimit`，保证快照确定性且最多 5000 个空间；文档计数仍走 §143 的 `space_id = ANY($1::uuid[])` 并只针对已载入节点，无节点时短路跳过计数。无新接口、无迁移、不改页面。
- 测试：`engine/internal/mcp/project_knowledge_limits_test.go`（§143 新增文件）补充源码守卫：断言 `projectSpaceScanLimit = 5000`、`ORDER BY s.created_at, s.id` 与 `LIMIT $1` 传参 `projectSpaceScanLimit)`，并把旧的无排序无上限空间查询片段列入禁止项；保留 `TestProjectSpaceIDs` 与 §143 文档计数守卫。离线十一包测试全绿（`doc` 0.042s、`memory` 0.042s、`httpapi` 0.286s、`mcp` 0.082s 等），`go vet ./internal/mcp`、`go build ./internal/... ./cmd/...` 通过。
- 部署与线上验证：代码 `598b5f0`。自 `598b5f0` 构建 arm64 二进制 21824759 字节（sha256 `2670090e48fbd6be8f13e783773c9e0de33b864e9617964e89725285c765e9a2`），守卫旧 `dbf333f4…` 部署，旧版留存 `/opt/xingyu/xingyu-engine.bak-20261224-spaceCap`（21824791），容器 `xingyu-engine` healthy；无新迁移。只读冒烟 **24/24 PASS**（复核批注 4 项、E2EE 密钥 4 项、`/war-room/overview` 200、会话列表、OpenAPI、MCP 产品手册、SSE `connected`、11 个回归接口 200）；19 项基线前后一致 `0|0|0|230|460|4|0|0|1|115|3|9|48|7|0|0|0|0|0`。
- 说明与残留：生产只有几十个空间，5000 上限截断分支未在生产触发，仅由源码守卫覆盖；达到上限时按创建时间最早 5000 个空间为准。前端未改动（按用户「页面不用管」口径）。

## 145. 2026-12-24 交付记录：作战室活跃接口房间列表改 loose index scan

- 背景：继续按大基座速度要求审计热路径。`GET /api/v1/war-room/activity`（`engine/internal/httpapi/rooms.go` 的 `roomActivity`，`router.go:438` 注册）在每次轮询事务开头执行 `SELECT ARRAY(SELECT DISTINCT room FROM agent_room_messages WHERE tenant_id = $1 ORDER BY room)`：`DISTINCT` 会遍历该租户在 `idx_agent_room_msg_room_created (tenant_id, room, created_at DESC)` 上的全部消息索引项（除重），消息量越大成本越高，而结果只取决于不同房间名。
- 实现：`engine/internal/httpapi/rooms.go` 新增包级常量 `roomListLooseScanSQL`，把房间列表查询改为递归 CTE loose index scan：锚点为 `SELECT MIN(room) AS room FROM agent_room_messages WHERE tenant_id = $1`，递归项为 `SELECT (SELECT MIN(m.room) FROM agent_room_messages m WHERE m.tenant_id = $1 AND m.room > room_list.room) FROM room_list WHERE room_list.room IS NOT NULL`，最终 `SELECT COALESCE(ARRAY(SELECT room FROM room_list WHERE room IS NOT NULL ORDER BY room), ARRAY[]::text[])`；`roomActivity` 改为 `tx.QueryRow(req.Context(), roomListLooseScanSQL, pc.TenantID).Scan(&rooms)`。语义与原查询一致：返回按名称升序的房间数组，无消息时为空数组；每步走 `(tenant_id, room)` 索引定位下一个房间名，成本按房间数而不是消息行数增长。无新接口、无迁移、不改页面。
- 测试：新增 `engine/internal/httpapi/rooms_list_scan_test.go` 的 `TestRoomListLooseScanGuard`：源码守卫断言常量定义、`WITH RECURSIVE room_list`、锚点与递归 `MIN(m.room)`/`m.room > room_list.room`、终止条件、最终 `COALESCE(ARRAY(... ORDER BY room), ARRAY[]::text[])` 与 `roomActivity` 的调用点，并禁止旧的 `SELECT ARRAY(SELECT DISTINCT room FROM agent_room_messages` 写法。离线十一包测试全绿（`httpapi` 0.284s 等），`go vet ./internal/httpapi`、`go build ./internal/... ./cmd/...` 通过。
- 库上核对与线上验证：部署前在生产 PostgreSQL 上以只读方式对比新旧 SQL（租户 `01a27ccc-f9ae-7150-90f7-2e0997e6a521`），两者结果均为 `{cf-2291a,TrustmoreVulnerabilityFix,xingyu}`；`EXPLAIN (COSTS OFF)`（`enable_seqscan=off`）确认递归项为 `Limit -> Index Only Scan using idx_agent_room_msg_room_created`，而旧 `DISTINCT` 计划为 `Unique -> Index Only Scan` 需要扫全部消息索引项。代码 `b1b9309`，自该提交构建 arm64 二进制 21824783 字节（sha256 `7384240562c95be14ff95eb3e24b9090f2c4f691021a7b7b03bce5fdcd4e3124`），守卫旧 `2670090e…` 部署，旧版留存 `/opt/xingyu/xingyu-engine.bak-20261224-looseRooms`（21824759），容器 `xingyu-engine` healthy，远端 `/tmp/x-looseRooms.log` 已删；无新迁移。只读冒烟 **26/26 PASS**：新增 `GET /api/v1/war-room/activity` 200（`rooms` 为 `["cf-2291a","TrustmoreVulnerabilityFix","xingyu"]`、`messages` 为数组）与 `limit=5` 200，复测 §142–§144 全部项目与 11 个回归接口。19 项基线前后一致 `0|0|0|230|460|4|0|0|1|115|3|9|48|7|0|0|0|0|0`。
- 说明与残留：生产消息量小（115 行），seqscan 关闭下的计划用于确认索引路径可用，未构造百万行数据做耗时对比；`roomActivity` 返回的房间仍是全量数组（未分页），本次只消除随消息数增长的扫描成本。页面未改动（按用户口径）。

## 146. 2026-12-24 交付记录：`room_rewind` 参数边界与撤回扇出上限

- 背景：继续审计 MCP/作战室写路径的输入与扇出边界。`room_rewind`（`engine/internal/mcp/war_room_rewind.go` 的 `HandleRoomRewind`，REST `POST /api/v1/war-room/rewind` 与 MCP `room_rewind` 共用，请求体上限 256 KiB）此前只校验 `room` 长度（§100 的 128 字节）、`mode` 枚举与锚点 UUID：`session`、`reason`、`batch_id` 没有长度/字符约束（`reason` 可接近整包大小并被完整写入 checkpoint 消息的 `metadata.reason` 与审计事件），`rewind_to` 对截止点之后的消息、`retract_one` 对 `reply_to_id` 派生消息都是无上限读取，随后整批传入 `UPDATE ... WHERE id = ANY($1::uuid[])` 并把全部 id 写进 checkpoint `aborted_ids` 与响应 `retracted_ids`。
- 实现：`engine/internal/mcp/war_room_rewind.go` 新增常量 `rewindMaxRetractMessages = 2000`、`rewindReasonMaxChars = 500`、`rewindBatchIDMaxBytes = 64`；`HandleRoomRewind` 调整为先做全部纯参数校验、再检查 `s.appPool == nil`（畸形输入不再被 503 遮蔽，与 `room_post` 等工具一致）：`session` 走 `parseMCPBoundedToken("session", in.Session, 128)`、`reason` 走 `parseMCPTextNoControl("reason", in.Reason, rewindReasonMaxChars)`、`batch_id` 走 `badBoundToken(batchArg, rewindBatchIDMaxBytes)`，`action` 枚举校验收敛到 mode 校验之前，`restore` 缺 `batch_id` 仍在 DB 前返回 400 `batch_id is required for action=restore`。两条扫描查询都补 `ORDER BY created_at ASC, id ASC` 与 `LIMIT $4`（参数 `rewindMaxRetractMessages+1`）；在 `tx.Exec(ctx, rewindRetractUpdateSQL, ...)` 之前新增 `if len(retractIDs) > rewindMaxRetractMessages` 守卫，超过 2000 条直接返回 400 `too many messages to rewind (max 2000); choose a later checkpoint or narrow the session`（事务回滚、零写入）。`tools_registry.go` 的 `room_rewind` 描述与 `prompts_resources.go` 产品手册 Rewind 段补充参数与 2000 条上限说明。无新接口、无迁移、不改页面。
- 测试：新增 `engine/internal/mcp/room_rewind_bounds_test.go`：常量断言；`TestRoomRewindRejectsMalformedArgsBeforeDB` 用空池服务器直接调用 `HandleRoomRewind`，覆盖 9 个畸形输入（含空白/换行/超长 session、换行/tab/501 字 reason、空白/超长/缺失 batch_id）断言 400 文案与 HTTPStatus，以及 4 个边界值（128 字节 session、500 字 reason、64 字节 batch_id、正常 `rw-...`）穿过校验停在 `db unavailable`；`TestRoomRewindBoundsGuards` 源码守卫断言三个常量、三处校验调用、两条带 `LIMIT $4` 的查询与 400 文案、上限守卫位于 `rewindRetractUpdateSQL` 执行之前，并禁止旧的 `ORDER BY created_at ASC` 无 LIMIT 片段与 `retract_one` 无 LIMIT 查询，另校验工具描述与产品手册包含 `at most 2000 messages`。离线十一包测试全绿（`mcp` 0.091s、`httpapi` 0.303s 等），`go vet ./internal/mcp`、`go build ./internal/... ./cmd/...` 通过。
- 线上验证：代码 `0eb5b58`，自该提交构建 arm64 二进制 21823831 字节（sha256 `57d62234e0772bf532e43cfe6ff6856268b5aa7ffb21ceee8ccdc7d092a6bcbf`，`strings` 确认含 400 文案与工具描述/手册新句），守卫旧 `7384240562c95be14ff95eb3e24b9090f2c4f691021a7b7b03bce5fdcd4e3124`（21824783，§145）部署，旧版留存 `/opt/xingyu/xingyu-engine.bak-20261224-rewindBounds`，容器 `xingyu-engine` healthy，远端 `/tmp/x-rewindBounds.log` 已删；无新迁移。只读冒烟 **33/33 PASS**：§145 的 26 项全部复测通过，另新增 7 项——手册含 `at most 2000 messages`、MCP `tools/list` 的 `room_rewind` 描述含上限、MCP `room_rewind` 坏 `session`/超长 `reason`/坏 `batch_id` 三例均 400（校验先于 DB，不落库）、REST `POST /war-room/rewind` 坏 `batch_id` 400。19 项基线实测 `0|0|0|230|460|4|0|0|1|115|3|9|48|7|0|0|0|0|0` 与上一轮一致（校验探针零写入）。
- 说明与残留：保持只读边界，生产未执行成功的撤回或超过 2000 条的消息扇出，`too many messages to rewind` 截断分支仅由单测与源码守卫覆盖；`restore` 路径的 `batch_id` 现在在 `HandleRoomRewind` 入口即校验并截断空白（`handleRoomRewindRestore` 仍保留空值守卫）；`retract_one` 的消息查询新增了 `ORDER BY created_at ASC, id ASC` 以保证 2001 行截断顺序确定，语义与原无序扫描一致。页面未改动（按用户口径）。

## 147. 2026-12-24 交付记录：`room_post`/`conversation_send` 正文与元数据上限

- 背景：继续审计 MCP 写路径与 REST 的对等性。REST `POST /api/v1/conversations/{id}/messages` 与 `PATCH .../messages/{messageID}` 已把正文限制为 ≤64000 字节，产品手册也写明 MCP `conversation_send` 走 `room_post` 规则，但 `engine/internal/mcp/war_room.go` 的 `handleRoomPost` 只检查正文非空（无长度上限），`metadata` 是任意 JSON 对象、直接 `json.Marshal` 后写入 `agent_room_messages.metadata`；两者都仅受 `/mcp` 约 4 MiB 的请求体上限约束，可产生接近 4 MiB 的单条消息行且绕过 REST 的长度契约。
- 实现：`war_room.go` 新增常量 `roomPostBodyMaxBytes = 64000`、`roomPostMetadataMaxBytes = 64 * 1024`；`handleRoomPost` 在 `body == ""` 之后新增 `len(body) > roomPostBodyMaxBytes` 返回 400 `body too long`（与 REST 文案一致）；在全部元数据标签（`reply_to_id`/`session`/`session_title`/`native_session_id`/`auto_attach`/`model`/`effort`/`snapshot_sha`/`turn_watermark`/`supersedes_id`/`git_commit`/`rejected_alternatives`/`references`/`sources`）合并、`json.Marshal(meta)` 之后新增 `len(metaJSON) > roomPostMetadataMaxBytes` 返回 400 `metadata is too large (max 65536 bytes)`。同时把 `if s.appPool == nil` 与 `s.authorizeRoom(...)` 下移到元数据上限检查之后、`resolveDocByAnyID` 之前：纯参数校验与元数据上限 → 503 DB 守卫 → 房间授权 → 文档解析，畸形正文/元数据在触库前即 400。`conversation_send` 经 `handleConversationSend` 汇入同一函数，自动生效。`tools_registry.go` 的 `room_post` 与 `conversation_send` 描述、`prompts_resources.go` 产品手册 War Room 段补充 `body<=64000 bytes、metadata<=65536 bytes` 与 400 文案。无新接口、无迁移、不改页面。
- 测试：新增 `engine/internal/mcp/room_post_bounds_test.go`：常量断言；`TestRoomPostRejectsOversizedBodyAndMetadataBeforeDB` 用空池服务器直接调用 `handleRoomPost`/`handleConversationSend`，覆盖 64001 字节正文（400 `body too long`，直接调用与 `conversation_send` 两条路径）、单键 metadata 65536 字节（超出上限 11 字节 → 400 `metadata is too large (max 65536 bytes)`）、由 30 条 3000 字符 `rejected_alternatives` 撑破合并后元数据（证明校验作用于合并后的 `metaJSON`），以及三个边界值（64000 字节正文、带首尾空白的 64000 字节正文、恰好 65536 字节的 metadata）穿过校验停在 `db unavailable`；`TestRoomPostBoundsGuards` 源码守卫断言两个常量、两处 400 校验、正文校验先于 nil-pool 守卫、元数据校验先于 nil-pool 守卫/`relayCandidate`/事务、`resolveDocByAnyID` 仍在守卫之后，并校验两个工具描述都带 `body<=64000 bytes、metadata<=65536 bytes`、产品手册含新句。离线十一包测试全绿（`mcp` 0.082s、`httpapi` 0.323s 等），`go vet ./internal/mcp`、`go build ./internal/... ./cmd/...` 通过。
- 线上验证：代码 `eb0e7dc`，自该提交构建 arm64 二进制 21826439 字节（sha256 `f9d3ef37e904e8c90bc6dfe3ca90ff0b26db4d2b323fd312bded548e5454b129`，`strings` 确认含三条新文案），守卫旧 `57d62234e0772bf532e43cfe6ff6856268b5aa7ffb21ceee8ccdc7d092a6bcbf`（21823831，§146）部署，旧版留存 `/opt/xingyu/xingyu-engine.bak-20261224-roomPostBounds`，容器 `xingyu-engine` healthy，远端 `/tmp/x-roomPostBounds.log` 已删；无新迁移。只读冒烟 **38/38 PASS**：§145/§146 的 33 项全部复测通过，另新增 5 项——手册含 `The message body is at most 64000 bytes (400 body too long) and the assembled metadata at most 65536 bytes`、MCP `tools/list` 的 `room_post` 与 `conversation_send` 描述均含 `body<=64000 bytes`+`metadata<=65536 bytes`、MCP `room_post` 64001 字节正文 400 `body too long`、MCP `room_post` 超大 metadata 400 `metadata is too large (max 65536 bytes)`、MCP `conversation_send` 64001 字节正文 400 `body too long`（三例均在触库前拒绝）。19 项基线实测 `0|0|0|230|460|4|0|0|1|115|3|9|48|7|0|0|0|0|0` 与上一轮一致（校验探针零写入）。
- 说明与残留：保持只读边界，未在生产发送任何合法 `room_post`/`conversation_send` 新消息，64000 字节正文与 65536 字节 metadata 的放行分支仅由单测覆盖；`mention_users`/`mention_all` 在事务内二次合并、二次 `json.Marshal` 的增量受会话成员数约束，未纳入该上限（未改变其行为）；`handleRoomPost` 中 `authorizeRoom` 与 `resolveDocByAnyID` 相对顺序保持原样（授权仍在文档解析之前）。页面未改动（按用户口径）。

## 148. 2026-12-24 交付记录：ACL 授权与邀请创建的授权及入参校验

- 背景：继续审计 MCP 与 REST 共用的写路径时发现两处高危授权缺口。① `engine/internal/auth/service.go` 的 `GrantACL`（REST `POST /api/v1/spaces/{id}/acl` 与 MCP `access_manage(action='grant')` 共用）没有任何授权检查，只做 insert，`role`/`effect`/`subject_type`/`resource_type` 也不校验直接入库；② `engine/internal/collab/service.go` 的 `CreateInvitation`（REST `POST /api/v1/invitations` 与 MCP `space_manage(action='invite')` 共用）只对 `resource_type == "space"` 调 `AuthorizeSpace(admin)`，任意已认证用户可传 `resource_type: "workspace"` + 任意 `role`（如 `owner`）创建邀请，`AcceptInvitation` 把 `role` 原样写入 `acl_grants`；而 `auth/tenant_roles.go` 的 `tenantMemberBaseRoleSQL`/`CountTenantOwners` 从任意 `subject_type='user' AND role='owner' AND effect='allow' AND active` 的 `acl_grants` 行（不区分 `resource_type`）推导隐式租户 owner/admin，任意成员可自提为租户 owner（admin scope / admin tool profile）。DB CHECK 约束：`acl_grants.subject_type IN (user, agent, group, public, share_token)`、`resource_type IN (tenant, workspace, space, document, publication_site)`、`role IN (owner, admin, editor, commenter, viewer, publisher, member)`、`effect IN (allow, deny)`；`workspace_invitations.resource_type IN (workspace, space, org_group)`，但 `role` 无 CHECK。
- 实现：新增 `engine/internal/auth/acl_guard.go`：`normalizeACLGrantInput` 校验调用者（nil → 401 `unauthenticated`）、`effect`（trim/lower，空 → `allow`，非 `allow|deny` → 400 `effect must be allow or deny`）、`subject_type`（非法 → 400 `subject_type must be one of user, agent, group, public, share_token`）、`subject_id`（非 nil 的零 UUID → 400 `subject_id must not be the zero uuid`；除 `public`/`share_token` 外为 nil → 400 `subject_id is required`）、`role`（非法 → 400 `role must be one of owner, admin, editor, commenter, viewer, publisher, member`）、`resource_type`（非法 → 400 `resource_type must be one of tenant, workspace, space, document, publication_site`）、`resource_id`（零 UUID → 400 `resource_id is required`）；`authorizeACLGrant` 按资源区分——`space` 调 `AuthorizeSpace(ctx, pc, resourceID, "admin")` 并拒绝高于自身角色的授予（`aclRoleRank(in.role) > aclRoleRank(callerRole)` → 403 `cannot grant a role higher than your own`），`workspace` 用新增的 `(*Service).WorkspaceRole`（事务内查 `workspaces.owner_principal_id` 为 owner，否则查 `acl_grants resource_type='workspace'` 最高角色，镜像 `mcp/war_room_people.go` 的 `workspaceRoleTx`）要求 owner/admin（403 `insufficient workspace permission (need admin)`）并做同样的角色天花板，其余类型（`tenant`/`document`/`publication_site`）用新增的 `(*Service).RequireTenantAdmin`（`ResolveTenantRole` + `NormalizeTenantRole`，非 owner/admin → 403 `insufficient tenant permission (need admin)`）并按 `tenantRoleCapRank` 做天花板。`GrantACL` 改为 `normalizeACLGrantInput` → nil pool 503 `db unavailable` → `authorizeACLGrant` → 事务内按归一化值插入、`bumpResourceEpochTx`、审计 `access.grant`（结果字段改用 `in.effect`）。新增 `engine/internal/collab/invitation_guard.go`：`normalizeInvitationInput` 校验调用者、`resource_type`（仅 `space|workspace|org_group` → 400 `resource_type must be one of space, workspace, org_group`）、`resource_id`（零 → 400 `resource_id is required`）、`role`（trim/lower 空 → `viewer`，不在角色表 → 400 角色列表文案）、`max_uses`（>10000 → 400 `max_uses must be at most 10000`）、`ttl_hours`（>8760 → 400 `ttl_hours must be at most 8760`；非正值仍默认 `max_uses=1`/`ttl_hours=72`）；`authorizeInvitation` 要求 `authSvc` 非空（503 `auth service unavailable`），`space` 调 `AuthorizeSpace(admin)`、`workspace` 用 `WorkspaceRole` 要求 owner/admin、`org_group` 调 `RequireTenantAdmin`，`space`/`workspace` 不得高于自身角色（403 `cannot invite with a role higher than your own`）。`CreateInvitation` 改为 `normalizeInvitationInput` → nil pool 503 → `authorizeInvitation` → 按归一化值插入；`AcceptInvitation` 顶部新增 token ≤4096 字节（400 `token must be at most 4096 bytes`）与 `adminPool` 判空（503 `db unavailable`），并在 `INSERT INTO acl_grants` 之后、`tx.Commit` 之前对 `space`/`workspace` 执行 `authorization_epoch = authorization_epoch + 1`（`org_group` 跳过）。`tools_registry.go` 的 `space_manage`/`access_manage` 描述与 `prompts_resources.go` 产品手册补充 §148 文案。无新接口、无迁移、不改页面（既有页面 `site/features/islands/community/access.tsx` 由空间 owner 调用 `POST /api/v1/spaces/{id}/acl` 与 `POST /api/v1/invitations`（`resource_type:"space"`），可通过新校验）。
- 测试：新增 `engine/internal/auth/acl_guard_test.go`：`TestNormalizeACLGrantInputRejectsInvalidArguments`（10 例，含 `effect` 先于 `subject_type`、`role` 先于 `resource_type` 的校验顺序）、`TestNormalizeACLGrantInputNormalizesValues`、`TestGrantACLValidInputStopsAtDBGuard`（5 组合法输入 → 503，nil 服务调用不 panic）、`TestTenantRoleCapRank`、`TestGrantACLAuthorizationGuards`（源码顺序 norm→pool→auth→insert、插入归一化值、审计用 `in.effect`、三处天花板文案计数=3、全部 400/403 文案与 SQL 片段）。新增 `engine/internal/collab/invitation_guard_test.go`：`TestCreateInvitationRejectsInvalidInputBeforeDB`（9 例）、`TestCreateInvitationValidInputStopsAtDBGuard`（5 例 → 503 与 nil 服务）、`TestNormalizeInvitationInputDefaultsAndNormalization`、`TestAcceptInvitationTokenBound`（4097 → 400，4096/空 → 503，nil 服务 → 503）、`TestInvitationAuthorizationGuards`（顺序与常量、天花板文案计数=2、epoch SQL、不含旧 `if resourceType == "space"` 分支）。新增 `engine/internal/mcp/acl_guard_docs_test.go`（工具描述与产品手册含 §148 文案）。离线十二包全绿（`doc` 0.031s、`memory` 0.032s、`httpapi` 0.325s、`mcp` 0.119s、`events` 0.243s、`pub` 0.056s、`auth` 0.146s、`workflowtpl`、`network`、`commerce` 0.045s、`registry` 无测试、`collab` 0.047s），`go build ./internal/... ./cmd/...` 与 `go vet ./internal/auth ./internal/collab ./internal/mcp ./internal/httpapi` 通过。
- 部署与线上验证：代码 `d9646b6`，自该提交构建 arm64 二进制 21831930 字节（sha256 `a1dd9b768ada576d97ab32867a352b0775d77a8615af488807f40922f23cb274`，Node `Buffer.includes` 确认含 6 条新文案），守卫旧 `f9d3ef37e904e8c90bc6dfe3ca90ff0b26db4d2b323fd312bded548e5454b129`（21826439，§147）部署，旧版留存 `/opt/xingyu/xingyu-engine.bak-20261224-aclInviteGuards`，容器 `xingyu-engine` healthy，远端 `/tmp/x-aclInviteGuards.log` 已删；无新迁移。只读冒烟 **46/46 PASS**（全部为拒绝路径或只读 GET，零写入）：REST `POST /spaces/{rand}/acl` 非 UUID 400 `invalid space id`、非法 `role`/`effect`/`subject_type`、零 `subject_id`、缺 `subject_id` 均 400；合法参数打在随机 space 上 403 `insufficient space permission (need admin)`、未认证 401。REST `POST /invitations`：`resource_type=document` 400、零 `resource_id` 400、非法 `role` 400、`max_uses=10001` 400 `max_uses must be at most 10000`、`ttl_hours=8761` 400 `ttl_hours must be at most 8760`、`org_group` + 非法 role 400、随机 space 403 `insufficient space permission (need admin)`、随机 workspace 403 `insufficient workspace permission (need admin)`。`POST /invitations/accept`：4097 字节 token 400 `token must be at most 4096 bytes`、不存在的 token 404 `invitation invalid or revoked`。MCP `tools/list` 的 `space_manage`/`access_manage` 描述、`resources/read` 产品手册均含 §148 新句并保留 §147 句；MCP `access_manage(grant)` 非法 role 被拒、随机 space 403 文案；MCP `space_manage(invite)` 用真实 space + 非法 role / `max_uses=10001` / `ttl_hours=8761` 均在触库前被拒。17 个回归 GET（`/spaces/{id}/acl`、`/templates`、`/pats?limit=1`、`/sites?limit=1`、`/registry/components`、`/contacts?section=friends`、`/categories`、`/agents`、`/directory/overview?limit=5`、`/notifications`、`/workflow-templates`、`/war-room/activity`、`/war-room/overview`、`/conversations?limit=5`、`/documents/{id}/review?limit=1`、`/e2ee/keys?limit=50`、`/memories?limit=5`）全部 200，`/spaces/{id}/acl` 保持 `grants`/`total`/`has_more` 形状。19 项基线前后一致 `0|0|0|230|460|4|0|0|1|115|3|9|48|7|0|0|0|0|0`，且 `acl_grants` 25 行、`workspace_invitations` 1 行、`audit_events` 277 行均未变。
- 说明与残留：保持只读边界，未在生产执行任何成功的授权、邀请创建或邀请接受，因此合法管理员放行分支、403 `cannot grant/invite a role higher than your own` 天花板路径、`AcceptInvitation` 的 epoch bump 均仅由单测与源码守卫覆盖；`GrantACL` 对 `document`/`publication_site`/`tenant` 现要求租户 owner/admin（非空间 ACL 授权）；`RevokeACL`（`auth/service.go`，仅 MCP `access.revoke` 可调，需 admin profile）本轮未加资源级授权校验，留作后续候选；`InviteRoomMember`（`mcp/war_room_people.go`）email 仅校验非空含 `@`、无长度上限，仍留作候选。页面未改动（按用户口径）。

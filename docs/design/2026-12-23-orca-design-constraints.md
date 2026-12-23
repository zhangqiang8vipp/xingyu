# ORCA 设计约束与组件清单（Phase 0 基线）

日期：2026-12-23
适用：星屿桌面端（`desktop/ui`）与 Web 工作室（`site/features/islands/chat`、`site/features/islands/rooms`）。

## 1. 原则

1. **克制工具感**：中性暖灰底、单一强调色（`--sea` / `--xm-accent`），不使用高饱和装饰色。
2. **语义色仅表状态**：绿=成功/完成，红=危险/错误，琥珀=待处理（open / 待认领）。
3. **层级来自留白与 1px 分隔线**，不依赖重阴影；卡片阴影仅作辅助。
4. **双端同构**：桌面端用 `--paper/--ink/--line` 等原生 token；Web 端在 `.xm-chat` 内把 Studio 的 `--paper/--ink/--rule/--faint/--sea/--wash` 映射为 `--xm-*`，禁止在组件中直接写死新色值（状态色除外）。
5. **明暗双主题**：桌面端由 `prefers-color-scheme` 切换 `:root`，Web 端由 `html[data-theme="dark"]` 覆盖 `--xm-ok` 与气泡底色。

## 2. Token 对照

| 语义 | 桌面端 token | Web 端 token | 说明 |
| --- | --- | --- | --- |
| 画布底 | `--paper` | `--xm-bg` → `--paper` | 浅色 `#f5f5f4`，深色 `#0a0a0a` |
| 面板/卡片 | `--panel` / `--sel` | `--xm-panel` → `--paper` | 桌面卡片纯白，Web 保持纸面 |
| 次级填充 | `--tint` / `--chip` | `--xm-soft` → `--wash` | 输入框、悬停底 |
| 主文字 | `--ink` | `--xm-text` | 浅色 `#171717` |
| 次文字 | `--ink2` | — | `#666666` |
| 弱文字 | `--ink3` | `--xm-muted` → `--faint` | 占位、时间、辅助说明 |
| 分隔线 | `--line` / `--line-2` | `--xm-line` → `--rule` | 1px，禁止加深 |
| 强调 | `--sea` | `--xm-accent` → `--sea` | 单色强调，不用品牌蓝 |
| 自身气泡 | — | `--xm-mine` | `sea` 16% 混 `paper`；深色 26% |
| 成功 | `--green` / `--green-soft` | `--xm-ok` | 完成、在线 |
| 危险 | `--red` / `--red-soft` | — | 删除、错误 |
| 待处理 | `--amber` / `--amber-soft` | `.xm-task-foot.is-open` | 任务 open |
| 字体 | `--sans` / `--serif` / `--mono` | 继承 Studio | 正文无衬线，代码等宽 |
| 圆角 | 9–14px | 9–14px | 弹层 14px，按钮/输入 9px，徽标 999px |

## 3. 组件清单（双端对齐）

| 组件 | 桌面端 | Web 端 | 约束 |
| --- | --- | --- | --- |
| 按钮 | `.btn` / `.ghost` | `.xm-ghost` | 高 34px、圆角 9px；选中态 `.is-on` |
| 输入框 | 搜索/新会话输入 | `.xm-msg-search-input` | 高 34px、`--tint/--wash` 底 |
| 列表行 | 左栏会话/项目行 | `.xm-conv` | 单行省略 + 摘要两行内 |
| 气泡 | `.msg` | `.xm-msg` | 我方 `--xm-mine`，对方面板底 |
| 徽标 | 未读/状态胶囊 | `.xm-task-status` | 999px，小号 10.5–11px |
| 任务卡片 | `.chat-task-card` | `.xm-task-card` | 正文可换行，底部状态+动作 |
| 弹层 | 新建对话/成员 | `.xm-modal` | 圆角 14px，Esc 关闭 |
| Toast/错误 | 内联错误条 | `.xm-err` | 不阻塞输入 |
| 空状态 | 居中说明文案 | 居中说明文案 | 必须给出下一步动作 |

## 4. Feature flag / 灰度方案

引擎侧开关已实现（`engine/internal/httpapi/features.go`）；新增会话/任务/搜索等能力按以下方式灰度，避免一次全量暴露：

1. **配置来源**：引擎进程环境变量（`XINGYU_FEATURES`，逗号分隔）；未设置时默认开启全部六个开关，设为 `none` 可关闭全部。按租户覆盖可后续写入 `tenant_settings`，按用户覆盖仅用于内部测试账号。
2. **命名**：`conv_tasks`、`conv_search`、`conv_sse`、`conv_rename`、`conv_delete`、`conv_mention_guard`。
3. **判定**：请求进入 handler 时读取进程内开关快照；关闭时返回 `404 NOT_FOUND`（`feature disabled: <name>`），保持旧协议兼容，不删除数据。认证后的 `GET /api/v1/features` 返回当前生效快照，供 UI 隐藏不可用入口。
4. **回滚**：任何开关关闭即回退到旧行为；迁移只做加法（新增列/索引均可空或带默认值），回滚不执行破坏性 DDL。SSE 关闭时客户端仍有轮询兜底。
5. **桌面端分发**：记录构建版本（`xingyu-node --version` / 构建提交号）；Web 端记录 Wrangler Version ID，发布记录写入 `docs/releases`。
6. **验证**：每次灰度先在生产只读接口确认健康与 `/features` 快照，再用单一测试账号走闭环，最后全量。
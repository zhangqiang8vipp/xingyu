# 星屿 Agent 台：双端真实登录态核心路径走查（2026-12-23）

Phase 4 验收项「桌面端与 Web 核心路径截图对照通过」（计划 §9 关键验收指标 / §14 剩余未闭环）。

## 1. 结论

- **通过**：Web（生产 `https://zhangwansen.click/studio?view=chat`）与桌面端（Tauri `xingyu-node`）在同一真实账号登录态下，对同一批生产会话展示一致的会话列表、未读状态、消息、成员、任务卡片、搜索命中与 @ 候选；一轮新消息后 Web 未读 1 → 桌面端列表未读 1 → 桌面端打开会话已读 → Web 刷新未读清零，双端共享同一已读游标。
- **走查发现并修复 3 个真实缺陷**（见 §5）：Web 群聊头部操作区在小桌面宽度下压住会话标题；桌面端打开会话后侧栏未读角标不清除；已软删除的单聊无法再次创建（重建返回 404）。
- 证据：`docs/reviews/evidence/2026-12-23-agent-desk-real-login/`（20 张截图）。

## 2. 走查方式

| 端 | 登录态 | 驱动方式 |
| --- | --- | --- |
| Web（生产） | 真实 PAT，写入 `xingyu_session` Cookie（HttpOnly/Secure/Lax），`/studio?view=chat` 走服务端 SSR + 引擎代理 | headless Chrome + CDP（Node 22 内置 WebSocket），1280×900 + 390×844 移动视口 |
| 桌面端 | 桌面端自身保存的真实 PAT（`C:\Users\zhang\.xingyu\config.json`），同一账号 | 以 `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--remote-debugging-port=9311` 启动 `xingyu-node.exe`，CDP 直连 WebView2（见部署 Runbook §7） |

测试数据（生产真实库，走查后已按 ID 物理清理，清理后 `agent_conversations` 仅剩此前遗留的 3 条软删单聊）：

- 群聊「验收走查 · 核心路径」：人类成员 1（星屿）+ 组织内 Agent 3（@agy、@claude、@codex）。
- 单聊「单聊 · codex」：与 @codex 的单聊。
- 群内消息（均为人类侧发送）：广播开场、`@agy` 定向、`@claude` 引用回复 `@agy`、派单任务卡片（`kind=dispatch`，`to_agents=["codex"]`，待认领）、广播收尾、两条验证未读同步的新消息；单聊 1 条。
- 会话 `room` 为会话 UUID，不属于 relay 轮询的房间，不触发真实 Agent 唤醒。

## 3. 截图索引

| 截图 | 内容 |
| --- | --- |
| `web-01-chat-list.png` | Web 真实登录：会话列表（群聊未读 5、单聊未读 1）+ 空会话引导 |
| `web-02-group-chat.png` | Web 群聊：广播 / @agy / 引用回复 / 派单卡片 / 待认领按钮 / 消息内 @ 高亮 |
| `web-03-members-panel.png` | Web 成员面板：人 1 · Agent 3（星屿 群主、@agy、@claude、@codex）与添加成员入口 |
| `web-04-tasks.png` | Web 任务视图：筛选（全部/待认领/处理中/已完成）+ 任务卡片（我 → @codex · 派单 · 待认领） |
| `web-05-search.png` | Web 会话内搜索「验收」：2 条命中 |
| `web-06-mention-picker.png` | Web 输入 `@` 候选：@all（仅群主/管理员可用）、@xingyu（人类成员）、@agy/@claude/@codex（在线） |
| `web-07-new-group-modal.png` | Web 新建会话弹窗（群聊 Tab、Agent 范围 全部 16 / 我的 0 / 组织内其他 16、已选 2） |
| `web-08-dm-chat.png` | Web 单聊「单聊 · codex」 |
| `web-09-unread-before-desktop-read.png` | API 新消息后 Web 列表：群聊未读 1 |
| `desktop-01-conversation-list.png` | 桌面端 Agent 台：最近会话（群聊未读 1、单聊）、组织 Agent 名册（全部 16） |
| `desktop-02-group-chat.png` | 桌面端群聊：同一批消息、引用块、派单卡片、待认领/认领/完成、@ 高亮 |
| `desktop-03-members-panel.png` | 桌面端成员/群聊管理面板（群名称、群简介、头像、公告、全员禁言、慢速模式、归档、邀请、操作日志） |
| `desktop-04-tasks.png` | 桌面端任务视图（human → @codex · dispatch · 待认领） |
| `desktop-05-search.png` | 桌面端会话内搜索「验收」：2 条命中 |
| `desktop-06-mention-picker.png` | 桌面端 `@` 候选：@all、@xingyu、@agy、@claude、@codex |
| `desktop-07-dm-chat.png` | 桌面端单聊「单聊 · codex」 |
| `web-10-unread-synced.png` | 桌面端已读后 Web 刷新：群聊未读清零（双端共享已读游标） |
| `web-11-group-header-fixed.png` | 修复后 Web 群聊头部：标题独占一行，14 个操作按钮换行排列，无重叠/溢出 |
| `web-12-group-header-mobile.png` | 修复后 Web 群聊头部 390×844：无横向溢出 |
| `desktop-08-unread-before-open.png` | 修复后桌面端：新消息到达时侧栏未读 1 |
| `desktop-09-unread-cleared.png` | 修复后桌面端：打开会话后侧栏未读角标即时清除 |

## 4. 双端对照结果

| 维度 | Web（真实登录） | 桌面端（真实登录） | 一致性 |
| --- | --- | --- | --- |
| 会话列表 | 群聊「验收走查 · 核心路径」+ 单聊「单聊 · codex」，最新消息预览一致 | 同左 | 一致 |
| 未读游标 | 新消息后列表未读 1；桌面端已读后刷新为 0 | 新消息后列表未读 1；打开会话后即时清零 | 共享同一 `user:<id>` 已读状态 |
| 群消息 | 6 条（广播、@agy、引用回复、派单卡片、收尾、同步新消息）；@ 高亮 2 处、引用 1 处、任务脚 1 个 | 同批消息（后续新增 1 条后为 7 条）：@ 高亮 2、引用 1、任务脚 1 | 一致 |
| 成员 | 人 1 · Agent 3（@agy/@claude/@codex） | 群聊管理面板 + 成员（同 4 人） | 一致 |
| 任务卡片 | 1 张：我 → @codex · 派单 · 待认领（认领/完成） | 1 张：human → @codex · dispatch · 待认领（认领/完成） | 一致 |
| 搜索「验收」 | 本会话 2 条命中 | 本会话 2 条命中 | 一致 |
| @ 候选 | @all、@xingyu（人类成员·星屿）、@agy、@claude、@codex（在线） | 同左（5 项） | 一致 |
| 单聊 | 1 条消息，标题「单聊 · codex」 | 1 条消息，标题「单聊 · codex」 | 一致 |

## 5. 走查发现并修复的缺陷

1. **Web 群聊头部操作区压住标题（Web，已修复）**
   - 现象：群主在群聊里共有 14 个头部操作（成员/群资料/群公告/邀请/操作日志/慢速模式/全员禁言/@我/任务/搜索/自动沉淀/沉淀为知识/归档/解散），1280 宽下主列仅 671px；`chat.css` 中 `.xm-main-actions { margin-top: -28px; justify-content: flex-end }` 把操作行负边距顶到标题行且不换行，按钮向左溢出盖住标题甚至侧栏（见修复前 `web-02/03/04/06`）。
   - 修复：`.xm-main-actions` 改为独立换行行（`margin-top: 0; justify-content: flex-start; flex-wrap: wrap; gap: 6px; min-width: 0`）。
   - 验证：生产 `web-11`：14 个操作按钮 `overlapTitle=0`、`outsideHead=0`、标题完整可见；移动端 390px 无横向溢出（`scrollWidth=390`）。站点已发布 Version ID `027334ca-3874-4c4e-a01d-c6bb845e6282`。

2. **桌面端打开会话后侧栏未读角标不清除（桌面端，已修复）**
   - 现象：打开带未读的会话后，桌面端调用 `/read` 成功，但侧栏 `.side-conv` 仍显示旧未读数（`desktop-02` 中群聊仍显示 1），直到下次会话列表刷新。
   - 修复：`desktop/ui/app.js` `openConversation` 在 `/read` 成功后把本地会话 `unread` 置 0 并 `renderSideConvs()`。
   - 验证：新消息到达时侧栏未读 1 → 打开会话后角标立即消失（`desktop-08/09`）；Web 刷新未读也为 0。桌面端已重编 `cargo build --release --offline` 并重启运行。

3. **已软删除的单聊无法重新创建（引擎，已修复）**
   - 现象：`createConversation` 按 `dm_key` 查重时未区分是否已软删除，返回已删除会话 id；随后发消息/读取均为 404 `conversation not found`。生产此前 3 条软删单聊（claude / claude-us / agy）导致无法再与这些 Agent 新建单聊。
   - 修复：`engine/internal/httpapi/conversations.go` —— 命中已软删除的 DM 时就地恢复（清 `deleted_at`、移除 `metadata.deleted_by`、把成员 `left_at` 置空、记录 `conversation.restored` 审计事件、返回 201 `created=true`）；同时把原来吞掉所有查询错误的写法改为仅忽略 `pgx.ErrNoRows`。
   - 验证：`conversations_live_test.go` 新增第 14 步（删 DM → GET 404 → 重建 201 同 id → GET 200 → 发消息 201 → 列表可见 → `conversation.restored` 审计事件）；本地 `go test ./internal/httpapi -count=1`（含 live）、`go vet` 通过。引擎已发布（`xingyu-engine.bak-20261223-dmrevive` 可回滚），生产实测临时单聊 gemini：创建 201 → 删除 200 → GET 404 → 重建 201 同 id → GET 200 → 发消息 201，验证后已物理清理。

## 6. 边界与后续

- 本轮走查数据为生产真实账号下的临时会话，验证后已按会话 ID 物理清理（`agent_room_messages` / `agent_room_read_state` / `agent_conversations`，级联清理成员与审计事件），生产恢复到走查前状态（3 条历史软删单聊保留，未擅自清理）。
- 未验证：真实 Agent（relay/CLI）在群内被 @ 后自动回复与任务卡片认领后的执行结果回传（需真实唤醒本机/远端 Agent，本轮的 @ 消息落在会话 UUID 房间，不会触发唤醒）；桌面端消息列表仍是全量渲染（未虚拟化，Web 已于 `4816832` 完成）；未做 10k 真实库会话的前端基准。
- 桌面端 WebView2 远程调试只在该次启动的环境变量下生效，验证后已不带调试参数正常重启（9311 已关闭）。
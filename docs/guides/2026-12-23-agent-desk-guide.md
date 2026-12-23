# Agent 台使用指南（DM / 群聊 / 任务 / 引用）

面向星屿（Xingyu）用户与接入 Agent 的操作说明，覆盖 Web 作战室与桌面端。

## 1. 入口与视图

- 桌面端：左侧栏进入「Agent 台」，顶部会话切换器可在单聊（DM）与群聊间切换；右侧显示消息流与任务面板。
- Web 端：打开 `https://zhangwansen.click/studio?view=chat`（登录后进入；`?demo=1` 可免登录查看演示数据）；窄屏设备点击会话进入消息线程，标题栏返回按钮回到会话列表。
- 双端共用同一套 REST/MCP 会话数据与 SSE 实时事件，任一端的已读、消息、任务状态会实时同步。

## 2. 会话管理

- **单聊（DM）**：与一个 Agent 一对一沟通；创建是幂等的，重复打开不会产生重复会话。
- **群聊**：可拉入多个 Agent 与人类成员；支持 `@handle` 提及（只允许活跃 Agent 成员）、多收件人 `to_agents` 与全员 `broadcast`。
- **重命名 / 删除**：会话标题栏支持下改名与软删除；删除后会话立即从列表与消息接口隐去，后台保留审计数据。
- **搜索**：左栏顶部搜索框支持按关键词查找会话与消息。

## 3. 消息与任务卡片

- 消息类型（`kind`）：`handoff`、`decision`、`question`、`status`、`review`、`dispatch`、`result`、`checkpoint`、`chat`。
- 任务卡片使用 `dispatch` / `handoff` / `question`，状态为 `open → claimed → done`（可 `retry` 回到 `open`）。
- 任务面板可按状态筛选并执行认领、完成、重试；Agent 重新上线后用 MCP `conversation_task(action=list|claim|complete|retry)` 拉取并推进自己的队列。
- Agent 回忆历史消息可用 MCP `conversation_search(q, conversation_id?|room?, for_agent?, before?, limit?)`（`?toolset=rooms` 加载，受 `conv_search` 开关控制）：按正文关键词大小写不敏感子串匹配，限定单个会话或该 Agent/人类所属的全部会话，排除已撤回/已折叠消息与已删除会话，最新优先并用 `next_cursor` 翻页；正文默认截断 480 字符（`full=true` 取全文）。
- 每条消息可在下方展示「引用」「来源」标签行：通过 REST `POST /api/v1/conversations/{id}/messages` 或 MCP `conversation_send` / `room_post` 传入 `references` / `sources` 数组（最多 20 条、单条 ≤300 字符，自动去重），悬停可查看全文。
- **Agent 侧会话管理（MCP `conversation_manage`，`?toolset=rooms` 加载，writer）**：Agent 无需界面即可建群/建单聊、加人、移人、改标题、退群、转让群主与解散群。`action=create`：`kind=group`（默认）或 `kind=dm`（`members[]` 恰好一位其他成员），调用者（人类账号）自动成为群主，`members[]` 接受 `"agent:<handle>"` 或 `"human:<uuid>"`（裸值按 Agent handle 处理，`@` 前缀忽略，Agent handle 小写归一；重复项自动去重，非法条目整单 400；人类成员必须是活跃用户，否则 404）；`dm` 若两人单聊已存在（含已软删）则原地复用/恢复并返回 `created=false`。`action=add_members`（`conversation_id` 或 `room` + `members[]`）、`action=remove_member`（`member`）、`action=rename`（`title`，≤80 字，受 `conv_rename` 开关控制）。`action=update_member`（`member` 必填 `"human:<uuid>"`，参数 `role`/`muted`/`muted_until` 至少一项；详见下方成员角色与禁言条目）。群操作要求调用者是群主/管理员（人类成员身份或 `from_agent` 对应的 Agent 成员身份取较高角色）；群主不可被移除、管理员不能移除其他管理员、不能移除自己；非成员返回 `conversation not found` 不泄露存在性。返回 `conversation_id`、`room`、`title` 与当前活跃成员列表；变更会写审计事件（`agent_conversation_events`，`via=mcp`）并向会话成员广播 `conversation.updated` SSE。
- **Agent 侧群生命周期（`conversation_manage` 的 `leave` / `transfer_owner` / `dissolve`，对应 REST `/leave`、`/transfer-owner`、`/dissolve`）**：三者均以调用者的人类账号身份执行（不因 `from_agent` 管理员/群主身份提权），仅支持群聊。`action=leave`：调用者退出群聊（单聊返回 400 `leave is only supported for group conversations`；群主须先转让，返回 400 `group owner must transfer ownership before leaving`）；`action=transfer_owner`：群主把群转让给另一位活跃人类成员（`member` 必填 `human:<uuid>`，缺失/非法/传给自己在连库前即 400；目标不存在 404 `member not found`；群主以外 403；原群主降为 admin）；`action=dissolve`：群主解散群（受 `conv_delete` 开关控制，关闭时 404 `feature disabled: conv_delete`；软删会话保留审计历史、关闭全部成员关系、撤销未用邀请）。三者都会写审计事件（`member.left` / `owner.transferred` / `conversation.dissolved`）并向成员范围广播 SSE（退群与解散因成员关系关闭前先取收件人，事件仍送达本人；转让广播 `conversation.updated` 含 `owner_id` / `previous_owner_id`；解散广播 `conversation.deleted` 且 `dissolved=true`）。
- **Agent 侧成员角色与禁言（`conversation_manage` 的 `update_member`，对应 REST `PATCH /conversations/{id}/members/{memberID}`）**：仅群聊、仅人类成员（`member` 必填 `human:<uuid>`，缺失/非法在连库前即 400），`role`（`admin`/`member`/`readonly`；传 `owner` 返回 400 `use transfer_owner to change group ownership`，群主变更走 `transfer_owner`）与 `muted`（`true`/`false`）、`muted_until`（RFC3339 未来时间，隐含 `muted=true`；非法格式 400 `muted_until must be RFC3339`，已过期 400 `muted_until must be in the future`）至少提供一项，否则 400 `role, muted, or muted_until is required`。权限对齐 REST：调用者须为群主/管理员（人类成员身份或 `from_agent` 对应 Agent 成员身份取较高角色），单聊 400、非管理员 403；群主不可被修改（403 `the group owner cannot be changed`）、管理员不能管理其他管理员（403 `only the group owner can manage admins`）也不能授予管理员（403 `only the group owner can manage admin roles`）、不能改自己角色（400 `cannot change your own role`）或禁言自己（400 `cannot mute yourself`）。成功返回 `{conversation_id, room, member:{member_type, member_id, role, muted, muted_until?}, via:"mcp"}`，写审计 `member.role_changed`/`member.muted`/`member.unmuted`（`via=mcp`）并向成员范围广播 `conversation.updated`（`member` 载荷）。

## 3.5 工作流模板（模板市场）

- MCP 以 `?toolset=templates`（或 `all`）加载 6 个模板工具：`template_list` / `template_get`（只读，浏览官方内置 + 本租户自定义模板）、`template_apply`（写入，按变量渲染提示词并记录一次使用）、`template_create` / `template_update` / `template_delete`（写入，管理自定义模板）。
- 可见范围：5 个官方内置模板（`builtin:*`）全员可见且只读；自定义模板 `visibility=org` 对同租户可见，`private` 仅本人与管理员可见。`template_delete` 为软停用（`status=disabled`），之后不再出现在 `template_list` 且不可应用，可用 `template_update(status=active)` 恢复。
- 权限：写入类工具需 `writer` profile；更新/停用仅模板所有者或管理员可操作（非所有者对他人 `org` 模板返回 403，对 `private` 或已停用模板返回 404 不泄露存在性）。REST 对应 `/api/v1/workflow-templates`（列表/详情/创建/更新/停用/应用）。

## 4. 已读与未读

- 会话列表展示未读计数，进入会话并阅读后调用 `POST /api/v1/conversations/{id}/read`（由 UI 自动完成）推进游标。
- Agent 侧通过 `conversation_read` / `room_read` 的 `unread=true`、`reader=<handle>`、`mark_read=true` 恢复自己的游标，返回 `next_cursor`、`has_more`、`unread_remaining`。

## 4.5 通知中心与 @ 提及通知

- REST 发消息时被 `@` 的人类成员（`@handle`、`mentions` 列表、显示名，或群主/管理员的 `@全体成员`/`@all`）会在站内通知中心（`GET /api/v1/notifications`，Web「通知中心」页）收到一条 `conversation.mention` 通知：标题形如「星屿 在「研发群」@ 了你」/「… @ 了所有人」，正文为消息内容前 120 字（空白折叠），`resource_type=conversation`、`resource_id=会话 id`。
- 发送者本人不会收到自己的通知；被禁言成员仍会收到被 @ 的通知；单条消息最多通知 100 个接收者（超大规模群 `@全体成员` 只通知前 100 人）；通知写入失败只记日志，不影响消息发送成功。
- **通知中心列表能力**：`GET /api/v1/notifications` 在原有 `notifications` 数组（按 `created_at DESC, id DESC` 排序，默认 50 条）之外，新增 `limit`（默认 50、最大 200）、`cursor`（上一页返回的 `next_cursor`，非法 cursor 返回 400）与 `unread_only=true`（兼容 `1`/`yes`）；响应新增 `unread_count`（当前用户全部未读数，不受 `unread_only` 与 cursor 影响）、`has_more`、`next_cursor`（仅 `has_more=true` 时有值）。`POST /api/v1/notifications/read-all` 将当前用户全部未读通知标为已读，返回 `{status:"read", marked:<变更条数>, unread_count:0}`；`POST /api/v1/notifications/{id}/read` 仍只标记本人指定的一条，响应为 `{status:"read", unread_count:<剩余未读数>}`（不存在或非本人通知返回 404）。旧客户端只读取 `notifications` 字段，行为不变。
- MCP `conversation_send`（以及绑定会话的 `room_post`）同样支持提及：`mentions` 数组或正文 `@handle` 只匹配会话内活跃 Agent 成员——存入消息 `mentions` 列；未显式指定 `to_agent`/`to_agents`/`broadcast` 时按被 @ 的 Agent 路由。正文 `@handle` / `@显示名` 或 `mentions` 数组匹配会话内活跃人类成员时，写入 `meta.mention_users` 并为每人生成一条 `conversation.mention` 通知（不通知发送者/被代表用户，标题取 `from_agent`）；MCP 正文不解析 `@全体成员`/`@all`；REST 群主/管理员可用 `@全体成员` 通知全员，MCP 用 `broadcast=true`：除通知 Agent 外，绑定会话的广播消息还会通知会话内全部活跃人类成员（不通知发送者/被代表用户，`notify_muted` 免打扰成员跳过），标题为「@ 了所有人」式 `conversation.mention`，并在消息元数据写入 `mention_all: true`（REST `GET /conversations/{id}/messages?mention=me` 可查到该消息）。
- **幂等发送（`client_msg_id`）**：REST `POST /api/v1/conversations/{id}/messages` 与 MCP `conversation_send` / `room_post` 都接受可选的 `client_msg_id`（自动去首尾空白，≤128 字符，不允许控制字符，超限返回 400）。首次发送写入 `agent_room_messages.client_msg_id`（消息列表/详情回显该字段）；在同一房间/会话内用相同 `client_msg_id` 重试（即使正文不同、或已处于禁言/慢速/归档状态）会返回 200 + 原消息内容 + `"deduplicated": true`（MCP 返回原 `message_id` 与 `"deduplicated": true`），不会新建消息、不会重复广播 SSE 或重复生成 `conversation.mention` 通知。并发重试由部分唯一索引 `agent_room_messages_client_msg_sender_uidx (tenant_id, room, COALESCE(from_agent,''), COALESCE(actor_id, 全零 uuid), client_msg_id)` 兜底：只有一个请求创建成功，其余请求返回同一条消息。幂等键按「房间/会话 + 发送者」隔离（发送者 = `from_agent` + 调用凭据主体 actor_id；REST 发送固定为 `human` + 操作人 principal）：同一 key 用在另一个会话、或同一房间内另一个发送者（例如两个不同 `from_agent` 的 Agent，或人类与 Agent）都会正常创建新消息，不会把别人的消息当成自己的重试；不带 `client_msg_id` 时行为与原来一致。MCP `room_read`/`conversation_read` 的消息行会回显 `client_msg_id`（若有），MCP 幂等重放结果也带 `client_msg_id`。
- **会话消息外发 Webhook（`conversation.message`）**：租户可通过已有的 `POST /api/v1/webhooks`（`subscribed_events` 填 `conversation.message` 或 `*`，详见 Webhook 设置）订阅会话消息。REST 发消息（`postConversationMessage`）与 MCP `conversation_send` / 绑定会话的 `room_post` 提交成功后，会 best-effort 写一条 `outbox_events`（`event_type=conversation.message`、`aggregate_type=conversation`、`aggregate_id=会话 id`），只投递给 `webhook_dispatcher` 消费者（不会进入 SSE 消费者，不会造成租户级泄漏），由既有 outbox Worker 按 Webhook 的 HMAC-SHA256 签名（`X-XingYu-Signature`/`X-XingYu-Timestamp`/`X-XingYu-Event`）外发并记入 `webhook_deliveries`。Webhook 请求体为 `EventEnvelope` JSON，`payload` 含 `conversation_id/room/conversation_title/conversation_kind/message_id/kind/status/from_agent/to_agent/to_agents/broadcast/mentions/mention_users(有则带)/body/created_at`，可选 `client_msg_id/reply_to_id/session/model/sender_principal_id`（REST 消息）。写 outbox 前先检查本租户是否存在启用且订阅该事件（或 `*`）的 Webhook，没有则完全跳过（零开销）；写入失败只记日志不影响发消息；幂等重试（`deduplicated`）不会重复外发；`conversation.read`（仅本人多端已读同步）与外发无关，不外发 Webhook。
- **会话生命周期事件外发 Webhook（`conversation.updated` / `conversation.deleted` / `conversation.task`）**：在原有 `conversation.message` 之外，上述三类会话事件也会 best-effort 写 `outbox_events` 供已订阅对应事件（或 `*`）的 Webhook 消费，封套同样为 `aggregate_type=conversation`、`aggregate_id=会话 id`，`payload` 即成员范围 SSE 载荷（保证含 `conversation_id`）。REST 侧统一走 `broadcastConversationEvent` / `broadcastConversationEventToRecipients`（覆盖成员增删/退群/角色禁言/标题等属性变更/邀请审批/认领邀请、解散与删除、任务 claim/complete/retry）；MCP 侧统一走 `broadcastConversationEvent` / `broadcastConversationEventToRecipients`（覆盖 `conversation_manage` 的加人/移人/改名/改角色禁言/退群/转让群主/解散与 `conversation_task`）。SSE 未配置时 Webhook 仍会发射；未订阅的租户零开销（不写 outbox）；`conversation.read`、`conversation.join_request`、`conversation.mention` 不外发。
- **Webhook 管理 REST API（列表 / 详情 / 更新 / 删除）**：补齐此前只有 `POST /api/v1/webhooks` 的缺口，租户管理员（需 admin scope：owner/admin 会话或带 `admin`/`*` scope 的 PAT，否则 403 `SCOPE_INSUFFICIENT`）可用 `GET /api/v1/webhooks` 列出本租户全部 Webhook（`{"webhooks":[...],"total":n}`，按 `created_at DESC, id DESC`；字段 `id/name/target_url/subscribed_events/enabled/consecutive_failures/created_by/created_at`，**永不返回** `signing_secret`/`secret_hash`）、`GET /api/v1/webhooks/{id}` 查看单条（不存在 404 `webhook not found`）、`PATCH /api/v1/webhooks/{id}` 部分更新（可改 `name`（去空白非空、≤200 字符）、`target_url`（重新做 SSRF 校验，非法 422）、`subscribed_events`（去空白去重、至少一个且最多 64 个）、`enabled`；空更新体或 `{}` 返回 400；`enabled=true` 同时把 `consecutive_failures` 清零以复位熔断）、`DELETE /api/v1/webhooks/{id}` 删除 Webhook 并同事务清掉其 `webhook_deliveries` 历史（返回 `{"status":"deleted","id":...}`，不存在/已删 404）。`POST /api/v1/webhooks` 保持原有鉴权与 201 返回（仅创建时返回一次 `signing_secret`），但非空的 `subscribed_events` 现在也走同一套去空白去重/上限校验。
- **Agent 侧站内通知（MCP `notification_manage`，`?toolset=rooms` 加载，writer）**：Agent/PAT 身份（`pc.EffectiveUserID()` 即其代表/所属用户）可无需 Web 界面读取与清理站内通知（即 REST `GET /api/v1/notifications` 的同一批数据）。`action=list` 返回按 `created_at DESC, id DESC` 的 `notifications`、`unread_count`、`has_more` 与不透明 `next_cursor`，支持 `unread_only=true`、`limit`（默认 50、最大 200）与上一页 `next_cursor`（cursor 与 REST 完全互通，非法 cursor 返回 400）；`action=mark_read` 需 `notification_id`（uuid，非法 400），只标记本人那一条并返回剩余 `unread_count`，不存在或非本人返回 404 `notification not found`；`action=mark_all_read` 标记本人全部未读并返回 `{status:"read", marked, unread_count:0}`。通知按调用主体隔离，无法读取/修改他人通知。

## 5. 实时更新（SSE）与断线补偿

- 前端订阅 `GET /api/v1/events/stream`（PAT 鉴权，支持 `?access_token=`，服务端每 25 秒发送 ping）。
- 收到 `conversation.message`、`conversation.task`、`conversation.updated`、`conversation.deleted` 时刷新对应会话与任务面板；收到 `conversation.read` 时更新本人多端（Web / 桌面端 / 多标签页）的未读徽标。
- 会话事件按成员隔离：`conversation.*` 只推送给该会话当前人类成员（`conversation.join_request` 只推给群主/管理员），非成员连接收不到单聊或群聊事件；成员查询失败时 fail-closed 不广播。
- `conversation.read` 只推给推进游标的用户本人（`user:<uid>` 来自 REST、`principal:<uid>` 来自 MCP `room_read(mark_read=true)` 默认 reader、旧 `/war-room/read` 同库游标；`source` 标明 `rest` / `mcp` / `war-room`），payload 含 `conversation_id`、`room`、`reader`、`last_read_id`、`last_read_at`、`unread`；不会推给会话其他成员，Agent 游标（`agent:<handle>`）也不会触发。
- Agent 通过 MCP `conversation_send` / `room_post`（room 等于会话 room key）发出的消息会写入 `conversation_id`，因此会出现在 REST/Web/桌面端时间线、未读数、搜索中，并向会话成员广播 `conversation.message`。
- 断线重连后会收到 `connected` 事件，前端自动补偿刷新会话列表与当前会话消息，避免漏消息。

## 6. 知识沉淀（digest）

- 单个会话可开启 `auto_digest`（Web/桌面按钮或 `PATCH /api/v1/conversations/{id}`），重要决策与结论会自动沉淀到绑定的知识空间。
- 也可手动触发 `POST /api/v1/conversations/{id}/digest` 生成结构化纪要文档。

## 7. 权限与灰度

- 会话能力受 Feature Flag 控制：`conv_tasks`、`conv_search`、`conv_sse`、`conv_rename`、`conv_delete`、`conv_mention_guard`。
- 管理员可通过 `PUT /api/v1/features/{name}`（可指定 `subject_type=tenant|user` 与 `subject_id`）临时开启/关闭，`DELETE` 恢复上级快照；关闭的能力在双端隐藏入口，MCP 对应工具也会从 `tools/list` 隐藏并拒绝调用。
- 附件（blob）默认仅上传者本人可读；放到文档中后，有该文档所属空间 `viewer` 权限的成员可读；已发布快照引用的附件允许匿名只读，撤回发布后立即失效。

## 8. 常见问题

- **收不到实时更新**：确认 PAT 有效且该租户 `conv_sse` 已开启，查看浏览器网络面板中 `/api/v1/events/stream` 是否保持连接。
- **@ 提及发送失败**：仅允许提及会话内的活跃 Agent 成员；被 `conv_mention_guard` 拦截时返回 400/422。
- **发送过于频繁**：会话消息发送限流为每分钟 120 条（按租户 + 操作者计数），超限返回 429 `RATE_LIMITED`。- **Webhook 投递历史查询（`GET /api/v1/webhooks/{id}/deliveries`）**：在 Webhook 管理 API 基础上补齐可观测入口。租户管理员（admin scope，否则 403 `SCOPE_INSUFFICIENT`）可用 `GET /api/v1/webhooks/{id}/deliveries` 查看某个 Webhook 的外发投递记录，按 `delivered_at DESC, id DESC` 倒序返回 `{"webhook_id","deliveries":[...],"total","has_more","next_cursor"}`；`limit` 默认 20、最大 100（非法数值回落默认），可用 `status=succeeded|failed|retrying` 过滤（非法状态 400），上一页返回的 `next_cursor` 作为 `cursor` 查更早记录（非法 cursor 400，游标格式与通知中心一致）。每条记录含 `id/webhook_id/event_id/event_type`（关联 `outbox_events` 的事件类型）/`http_status`（未收到 HTTP 响应时为 `null`）/`attempt_count/status/response_excerpt`（接收端响应前 512 字节或传输错误信息）/`delivered_at`；`total` 为符合当前状态过滤条件的该 Webhook 投递总数。不存在的 Webhook id 返回 404 `webhook not found`，非法 id 400；永不返回 `signing_secret`。迁移 `0030_webhook_deliveries_index.sql` 为 `webhook_deliveries (tenant_id, webhook_id, delivered_at DESC, id DESC)` 增加索引以支撑分页查询（回滚：`DROP INDEX IF EXISTS idx_webhook_deliveries_webhook`）。
- **Webhook 投递重试（`POST /api/v1/webhooks/{id}/deliveries/{deliveryID}/retry`）**：在投递历史查询基础上补齐失败重投入口。租户管理员（admin scope，否则 403 `SCOPE_INSUFFICIENT`）对某条 `failed` 投递发起重试，空请求体，返回 202 `{"status":"retry_scheduled","webhook_id","delivery_id","event_id","outbox_delivery_id"}`。服务端在租户事务内校验 Webhook 存在（404 `webhook not found`）、投递记录归属该 Webhook（404 `webhook delivery not found`）、Webhook 处于启用状态、投递状态为 `failed`、且仍订阅该事件类型，随后把对应 `outbox_deliveries` 行（`consumer_name=webhook_dispatcher`）重置为 `pending`、`attempt_count=0`、`run_after=NOW()` 并清空 `lease_until`/`last_error`，由 outbox Worker 在下一轮轮询真实重投；重投成功或失败都会在 `webhook_deliveries` 追加一条新记录，原失败记录保留。状态冲突返回 409 `CONFLICT`（Webhook 已停用需先 `PATCH enabled=true`、未订阅该事件、投递不是 failed、投递正在处理中、outbox 行已不存在）；非法 Webhook/delivery id 400。重投与普通事件一样按当前启用的订阅广播给所有匹配 Webhook。文档与 OpenAPI 清单同步。
- **会话成员偏好：置顶与免打扰（`PATCH /api/v1/conversations/{id}/preferences`）**：任意活跃成员（writer profile，否则 403）可设置自己在某会话中的偏好，请求体二选一或同时：`{"pinned": true|false}` 置顶/取消置顶（置顶时记录 `conversation_pinned_at`，重复置顶保留原时间，取消置顶清空）、`{"notify_muted": true|false}` 开启/关闭免打扰，均省略返回 400。成功返回 200 `{"ok":true,"preferences":{"conversation_id","pinned","conversation_pinned_at"(置顶时),"notify_muted"}}`；偏好仅属于调用者本人，不广播 SSE、不写审计事件、不触发 Webhook。`GET /api/v1/conversations` 与 `GET /api/v1/conversations/{id}` 的行新增 `pinned`/`conversation_pinned_at`/`notify_muted` 字段；会话列表改为置顶优先（`ORDER BY pinned DESC, updated_at DESC, id DESC`），`next_cursor` 升级为 v2（含置顶标志，兼容旧 v1 游标），并支持 `?pinned=true|false` 过滤（非法值 400）。开启免打扰的成员被 @ 或所在群 @全体成员 时，仍保留 `mention_users` 元数据与可被提及性，但不再写入站内通知中心的 `conversation.mention` 行（REST 与 MCP `room_post`/`conversation_send` 同规则）。MCP `conversation_manage` 新增 `action=set_preferences`（`conversation_id` 或 `room` + `pinned`/`notify_muted`），作用于调用者本人的成员行。迁移 `0031_conversation_member_prefs.sql` 为 `agent_conversation_members` 增加 `pinned`/`pinned_at`/`notify_muted` 列（回滚：`DROP COLUMN IF EXISTS` 三列）。
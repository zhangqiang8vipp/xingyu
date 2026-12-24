# 星屿 V9 Web 与桌面共享工作台设计

状态为分阶段实施中。当前代码从 Web 的 Agent 台「V9 ↗」或桌面侧栏「新版工作台」进入。Web 直达路径为 `/studio?view=chat&ui=v9`，原版仍是默认入口。Web 登录与旧版功能路由不变，桌面使用同一窗口整页切换。下文的后续增强和验收关卡属于设计目标。

当前实现包含真实 REST 读写、SSE 触发刷新、消息 Markdown、编辑、撤回、置顶、独立会话草稿、单目标派发、任务操作、成员星图、知识阅读和本机只读变更。未迁移的管理、复杂消息操作、本地会话和设置从原版进入。草稿只在当前页面内保留，刷新、退出或切换到原版会丢失。首次点击成员打开私聊可能创建 DM。自动测试通过隔离的接口替身运行，不会向真实节点派单。两端的测试覆盖私聊与主会话草稿隔离、星图选人、指定设备派发、编辑本人消息、任务认领、知识引用、旧工作室首次发送、快捷搜索和窄屏切换。真人身份与本人编辑依赖新版 Go 服务返回 sender_id。

在两端安装依赖并执行桌面 `npm run ui` 后，从仓库根运行 `node site/scripts/studio-v9-smoke.mjs`。测试依赖 Playwright Chromium，可用 CHROMIUM_PATH 指定本机浏览器。

依据当前工作区源码，包含尚未纳入 Git 的 `xingyu-v9/`。本方案覆盖 Web 工作室与 Windows 桌面端，保留公开站点、原生 CLI 和 MCP 客户端的既有入口。未连接线上服务验证。

## 1. 决策

Web 和桌面共用 V9。桌面在现有 `xingyu-node.exe` 的主窗口中提供可切换的 V9 工作台。先迁会话和右侧面板，旧版继续承载尚未迁移的功能。保留现有配置、托盘、Relay 进程和服务端数据。发布包内直接装载静态资源，运行时不启动 5279 服务。

**可以先用现有后端打通真实收发。首个面向多人使用的版本建议同步补齐发送者身份。** 逐目标并行执行、逐人回执、按人授权设备分别设计，均不阻塞第一轮接入。首轮不需要新建服务或迁移数据库。

## 2. 从现有工程到目标结构

| 层 | 已有实现 | 接入方式 |
|---|---|---|
| V9 | React 19、TypeScript、Vite。main 管导航与数据，Tools 管输入和选择，Orbit 管头像回执，Atlas/Map 管星图，Bench 管任务、变更、阅读 | 保留布局、样式、操作习惯。抽出页面状态，替换所有模拟数据源 |
| 现有桌面 | desktop/ui 下 app、chat、directory、preferences、markdown、bridge 以全局对象与 DOM 协同 | 复用交互规则、请求协议、Markdown 清洗和回归用例。旧脚本仅在旧页面加载 |
| Tauri | desktop/src-tauri/src/main.rs 注册 21 个命令，main 窗口拥有默认权限，frontendDist 当前为 ../ui | 同一窗口整页切换，保留原生命令。切换页面不重启节点 |
| 网络 | Rust studio_api 读取配置和 PAT。api_base 选择直连 /api/v1 或经 /api/engine/api/v1。另有 /__mcp 特殊转发 | React 只传相对业务路径，凭据留在宿主。既有 REST 足够的功能不走 MCP |
| 实时 | Go events/stream → Rust studio_sse_start → studio-sse → UI | 全局单订阅，事件触发局部刷新，REST 返回权威数据 |
| 执行 | engine/scripts/xingyu.py 和 xingyu_relay.py、MCP war_room.go、工作树、本地 CLI | 沿用节点原子认领与结果回传。UI 只发任务，不直接启动第二个执行器 |
| Web 与数据 | site/app/api/engine 的代理转发 Authorization 和事件流。site/features/islands 有独立工作室。Go 与 PostgreSQL 维护租户、会话、文档、检索、记忆、发布等 | Web 先迁移 Agent 台。检索、蒸馏、发布、权限控制继续由原服务处理 |

### 一套工作台，两个运行入口

把 V9 的工作台组件树、样式、消息和任务状态、API 类型与业务规则放在现有的 `site/packages/studio/`，两端直接引用同一份源码。共享范围先覆盖协作工作台。跨机器代码评审和代码行批注移出产品范围，保留现有 Web 内容评论与审阅。远程协作先通过任务回复、测试结果和可用的提交链接完成。

| 责任 | Web | Windows |
|---|---|---|
| 启动与身份 | 保留 [StudioPage](../../site/app/studio/page.tsx) 的 Cookie 鉴权、语言与账号预取，保留浏览器加密密钥的账号隔离 | Tauri 获取账号状态，Rust 持有 PAT |
| 网络适配 | 同源 /api/engine/api/v1 + EventSource，延续登录失效处理 | studio_api + studio-sse，处理节点重连 |
| 平台功能 | 浏览器 URL、前进后退和移动布局，保留写作、发布等 Web 视图 | 托盘、项目绑定、CLI 历史、只读 Git 和节点设置 |
| 构建 | 现有 Vinext 工作室按需加载 V9 | desktop/studio 仅保留 Vite 入口、原生适配和构建配置，静态资源随 EXE 分发 |

**先抽取现有实现。** 从 [Web 会话 API](../../site/features/islands/chat/api.ts) 提炼类型、分页、旧房间合并与消息操作，把网络依赖改成由入口传入的 request 和 subscribe。参考 [多端协作 API](../../site/features/islands/rooms/api.ts) 的事件与在线状态处理。两端都挂载同一个 StudioApp，按可用能力显示本机功能，组件内不直接调用 Tauri、读取 Cookie 或拼代理前缀。

**按入口迁移。** [Web 视图分发](../../site/features/islands/studio.tsx) 先通过开关让 /studio?view=chat 加载 V9。避免旧导航和 V9 双重侧栏。/studio?view=rooms 保留在线、历史回溯等差异功能，逐项核对后合并重复会话入口并保留旧链接。工作台之外的编辑、发布、模板等页面继续使用原入口。桌面与 Web 在同一阶段接入只读工作台，独立回退。功能对齐后删除两端旧聊天实现，避免长期维护三个版本。

**构建约束。** 共享源码使用宿主的 React 和 react-dom，桌面 Vite 通过 dedupe 统一解析依赖，每个产物只加载一份 React。分别维护宿主锁文件，确认 CI 和部署上下文包含共享目录，修改共享包同时触发两端构建。V9 的 window、document、matchMedia、localStorage 在客户端挂载后访问，样式作用域限制在工作台根元素。测试覆盖 Web 刷新与深链接、桌面离线启动、同账号跨端去重和不同账号隔离。Web 与 EXE 独立发版，服务端保留旧协议兼容。

### 桌面构建与回退

1. 保留原 demo 作为视觉基准。仅将需要的源码、样式、授权素材、依赖及锁文件纳入 `site/packages/studio/`。不要把 demo 的缓存、压缩包、dist、演示服务器和依赖目录打包。生产构建不依赖仓库外或未跟踪目录。
2. 构建脚本生成 `desktop/dist/`。根 index.html 保持旧版入口，侧栏进入 `v9/index.html`。旧 UI 复制时保持内部结构，Vite 设置相对 base，修正 JSX 中以 / 开头的纹理和头像路径。旧版先作为默认入口，两个页面都提供切换入口。冷启动允许强制回旧版，防止 V9 初始化失败后反复重载。
3. Tauri 的 frontendDist 指向生成目录。接入 tauri dev/build 的资源准备步骤，兼顾 desktop/README.md 中直接 cargo build 的路径，在 build.rs 检查产物或统一封装构建命令。CI 从干净检出验证。开发时也用相同目录结构验证双入口。
4. 同一时刻只挂载一个客户端。跨页只传目的视图与必要 ID，返回时按当前租户重新解析权限。切换前处理未发送草稿，避免丢失。旧版需增加可定位设置、项目、群管理等入口的启动参数解析。禁止把凭据或正文放入跳转参数。

## 3. 桌面交互与功能去向

默认窗口 1320×860。建议左侧 248px 放工作室、最近会话、搜索和未读，中间至少 520px，右侧约 360px 放任务、变更、知识。小于 1160px 时右栏改覆盖抽屉，960×640 时允许折叠左栏。V9 当前主逻辑以 900px 为窄屏阈值，低于 Tauri 最小宽度，需单独适配。星图占用右侧空间，主会话和输入框保持挂载。点击头像打开私聊卡，Esc 逐层关闭并恢复焦点。

| 用户操作 | 首版实现 | 后续或保留入口 |
|---|---|---|
| 连接、账号、节点 | 从 get_state 判定配置，未绑定进入旧版连接页。读取 /me，区分未登录、无权限、网络异常和空列表 | 节点名、PAT、项目目录、自动启动、托盘、日志、Relay 启停和诊断继续由旧版管理 |
| 工作室和最近会话 | /conversations 分页，按 dm、group、room 展示。支持新建、未读、偏好、切换及历史加载 | 旧 war-room 房间可能只有 room: 前缀的本地标识，沿用 chat.js 首发前创建或取得真实会话的逻辑，迁移草稿键 |
| 会话与时间线 | 同一份消息按类型或时间投影。保留 chat、dispatch、handoff、decision、question、status、result、review、checkpoint，处理回复、问答、定向汇报、撤回、编辑、置顶、已读 | 收藏等个人状态按实际接口显示。保持消息虚拟列表、Markdown 清洗、代码复制和命令折叠 |
| 私聊与成员卡 | 头像和星图共用同一 DM 查询。按成员类型和 ID 查已有会话，首次明确发起时 POST /conversations，kind=dm，后端 dm_key 去重。打开资料不创建会话 | 主聊、私聊各自持有草稿和未读位置。没有明确成员身份时禁止从消息头像发起私聊 |
| 通讯录与 @ | /directory/overview、/directory/humans、/agents?scope=all、/war-room/overview，优先会话成员。人使用 mentions，Agent 使用 to_agent 或 to_agents | 组织、部门、小组、好友申请、备注、星标、局域网发现、Agent 注册与管理保留旧页。目录可见性不能代替执行授权 |
| 输入与派发 | 普通聊天和派发分开。派发选一个 Agent，可选已知节点、模型、effort、CLI 会话。保留引用和回复。移除模拟转发及任意切换发件人 | 未确认模型支持时仅提供默认值。附件上传须验证二进制通道、访问权限和消息引用后再开放，禁止发送只有本机可读的路径 |
| 任务与进度 | /conversations/{id}/tasks 与消息 claim、complete、retry。按服务端状态和角色决定操作。点击任务定位源消息 | 派发状态 open 显示待认领，开放的 question 显示待回答，claimed 显示已认领，done 显示已完成。无执行证据不显示运行中。进度用已完成数/总数，分页未取全时标明范围。全局任务中心不得把当前会话冒充全局 |
| 星图与回执 | 由成员、Agent、目标、回复链及认领节点投影。区分指定节点与实际认领节点。无归属的 Agent 单列，广播不猜测接收者 | 大群优先展示活跃子图，超过六个目标提供列表。无真实轨迹时只显示关系，不播放送达动画 |
| 变更 | 仅绑定本机项目后调用 get_project_git_diff，标明分支、目录和快照时间。桌面可选只读查看，Web 隐藏此页签 | 不能把本机当前工作区标作远端任务结果。不上传补丁，不做代码行批注 |
| 知识 | /spaces、/spaces/{id}/documents、/documents/{id}、/search。按权限阅读与检索，按标题、版本和锚点引用，分页为显示层行为 | 旧页保留空间与文档创建、编辑、版本、回滚、导出。会话 digest 和 auto_digest 沿用现有服务。避免把受限文档正文自动复制到群聊 |
| Ctrl+K | 分组展示会话标题、/conversations/messages/search、知识检索和 list_project_sessions 的本机 FTS 结果 | 本地会话详情、恢复、删除、项目绑定继续走 Tauri。云端和本机结果分区，禁止自动上传本机检索结果 |
| 群治理和设置 | 从会话菜单定位旧页，保留公告、成员角色、禁言、慢速、邀请、审批、审计、转让、退出、解散 | 租户切换、令牌、功能开关、加密设备沿用旧页。V9 保留主题、明暗、语言、减少动效，统一偏好键 |

## 4. 数据契约与接入顺序

建议在 site/packages/studio 内按 transport、api、state、features 分层。transport 定义请求和事件订阅接口，由平台入口注入实现，api 解码现有 data、messages 等响应并归一化错误，state 管理实体和请求生命周期，React 页面只拿视图数据。原 bridge.js 在无 Tauri 时会自动进入 demo，生产入口不能沿用这个分支。测试数据只由独立测试入口注入。

- 将 model.ts 的数字索引替换为稳定字符串标识。人使用 principal ID，Agent 以服务端资料 ID 标识、按协议用 handle 寻址，节点使用 node ID。owner_principal_id 缺失时保持未知。不要把品牌、头像、数组位置当身份。
- 以租户、当前账号、会话 ID 隔离消息、草稿、滚动、任务与选择状态。尚未建 DM 时临时键含对方类型与 ID。切换租户取消旧请求并拒收旧响应，清除私密缓存，重新订阅。旧版会话别名提升后同步替换所有关联键。
- 首次加载先订阅并暂存事件，再取快照并处理间隙更新。历史用 before，追新用 after，两者互斥。按服务端返回的游标翻页，按消息 ID 合并。编辑、撤回、任务变化要刷新已有记录，不能只取新增消息。长时间断线后重拉会话摘要、可见页和任务。
- 发送时为一次用户动作生成固定 client_msg_id，失败重试复用。服务端返回 data 后用真实 ID 替换待发送行。处理 SSE 先于 HTTP、重复事件、超时和切房迟到响应。只有窗口可见且消息实际可见时推进已读。
- conversation.message 是轻量通知，不含完整正文。conversation.read 用于本人多端同步。会话 /events 是管理审计，不能当逐人送达流。订阅释放、连接状态、重连后补拉由一个协调器负责。

单目标派发示例，路径相对 studio_api 的 API 基址。实际 ID、handle、节点和模型以当前授权数据为准。

~~~json
{
  "kind": "dispatch",
  "body": "检查本次变更，回复测试结果",
  "to_agent": "codex",
  "target_node": "<node-id>",
  "client_msg_id": "<uuid>"
}
~~~

## 5. 后端改动边界

| 优先级 | 改动 | 验收条件 |
|---|---|---|
| 多人首版 | Go 会话消息增加可选且可授权解析的 sender 字段，保留 from_agent。覆盖列表、发送响应、幂等重放、搜索、任务及写操作返回。REST 已写 actor_id，先核对代理身份与 EffectiveUserID 的区别 | 两个人在同群发送同样文字，头像、本人标记及 DM 对象仍正确。历史无身份记录显示未知。仅补查询与序列化时无需迁表 |
| 桌面首版 | Rust 的 studio_api 当前同步执行阻塞 HTTP，改用异步命令包装阻塞任务。SSE 优先用 Authorization 请求头，补取消、断开与重连通知，保留现有事件名 | 慢网不冻结窗口，重进页面无重复推送，直连和站点代理均通过。凭据不进入 URL |
| 变更面板启用前 | Rust 校验绑定目录和允许的工作树，在 UTF-8 边界截断并返回 truncated、来源和错误状态。现有代码直接按 512 KiB 字节切片 | 大型中文 diff 不崩溃，Git 不可用与零变更能区分，不读取未授权目录 |
| 精确选择共享资源 | 先复用 Agent 资料的 owner、visibility、capabilities、nodes。若要按人展示可执行设备和模型，补会话范围的可用目标查询，派发及认领时复核授权、节点在线性和运行能力。必要时 Relay 上报模型清单及时间 | 同品牌不同归属可区分。不可用目标不能静默改派，撤权后旧选择不能继续执行 |
| 多目标各自执行 | 现有消息只有一组 target_node/model/status/claimed_by_node。MCP 对同一行原子认领。首版限制单目标执行。后续可用一个批次关联多条独立 dispatch，每条有独立幂等键与状态，先复用现有 Relay | 两个目标分别执行一次，单项失败只重试该项。批次部分成功可恢复。需要原子批量创建时再加 Go 事务接口与持久化关联 |
| 逐收件人回执 | 明确区分服务器接收、设备确认、用户已读与任务完成。需要逐人状态时增加按消息与目标隔离的记录、确认写入、可见范围和增量事件。设备送达需要客户端或 Relay 主动确认 | 离线不显示送达，撤权后停止访问。不可把本人的 read 游标、定时器或任务完成推断为他人已读 |

**不建议首版新增星图专用服务。** 将 Atlas.tsx 的固定 owners 和 Map.tsx 的槽位换成动态拓扑，将 Orbit.tsx 的计时回执和 main.tsx 的模拟回复全部移出生产。只在可验证的消息关系上展示路径。精确到工具执行步骤的实时追踪才需要新的执行事件。

## 6. 实施关卡与验证

1. **双端只读。** 先用同一共享组件在 Web Agent 台和桌面展示同一会话，验证登录、路由和两端构建。 在真实 WebView2 中验证干净构建、离线启动、旧版回退、节点未重复启动。接通账号、会话、分页、只读消息。无 PAT、无权限、服务不可达均不显示演示数据。
2. **真实协作。** 补发送者字段，接通主聊、头像私聊、房间提升、单节点派发、问答、结果回传和任务定位。用两账号、两节点、同一 Agent 验证定向认领、断网重试、跨窗口未读与无重复执行。
3. **工作台。** 接通动态星图、真实知识阅读、本机 Diff、搜索与旧页跳转。验证 960×640、1320×860、高 DPI、中文输入法、键盘、减少动效、大群、长会话、权限撤销。补充脚本覆盖旧版 desktop/scripts/chat-virt-check.cjs 与 V9 smoke.mjs 中的关键行为。
4. **切换默认。** 核对旧功能逐项可达，完成版本回退演练，再将 V9 设为默认。增强能力按服务端能力开关逐项开放，旧服务连接时隐藏不支持的动作。数据库和 MCP 的旧契约在此期间保留。

回归时优先复用 engine/internal/httpapi 下 conversation_recipients、conversation_events、conversation_edit、conversation_preferences、conversations_live 等测试。新增多人身份、重放、跨租户隔离和真实 Tauri 事件测试。浏览器演示测试无法证明原生、代理或 Relay 链路可用。

## 7. 关键源码索引

- [V9 入口](../../xingyu-v9/src/main.tsx) · [模型](../../xingyu-v9/src/model.ts) · [选择器](../../xingyu-v9/src/Tools.tsx) · [星图](../../xingyu-v9/src/Atlas.tsx) · [工作台](../../xingyu-v9/src/Bench.tsx) · [回执](../../xingyu-v9/src/Orbit.tsx)
- [桌面打包](../../desktop/src-tauri/tauri.conf.json) · [原生命令](../../desktop/src-tauri/src/main.rs) · [桥接](../../desktop/ui/bridge.js) · [初始化](../../desktop/ui/app.js) · [会话](../../desktop/ui/chat.js) · [目录、项目与知识](../../desktop/ui/directory.js) · [偏好](../../desktop/ui/preferences.js)
- [Go 会话与任务](../../engine/internal/httpapi/conversations.go) · [幂等](../../engine/internal/httpapi/conversation_idempotency.go) · [路由](../../engine/internal/httpapi/router.go) · [扩展路由](../../engine/internal/httpapi/router_v2.go) · [原子认领](../../engine/internal/mcp/war_room.go) · [中继](../../engine/scripts/xingyu_relay.py)

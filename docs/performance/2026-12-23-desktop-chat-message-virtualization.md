# 桌面端消息列表虚拟化（Tauri WebView2，2026-12-23）

对象：桌面端 `desktop/ui/app.js` + `desktop/ui/style.css` 的聊天消息列表。此前桌面端只有 `.chat-msg { content-visibility:auto; contain-intrinsic-size:auto 64px }`（80 条首屏 + 每次「加载更早」50 条全部驻留 DOM）；本轮补齐与 Web 一致的消息列表虚拟化（Web 侧见 `docs/performance/2026-12-23-chat-message-virtualization.md`）。

## 实现口径

- **阈值与估算**：与 Web 相同——`MSG_VLIST_THRESHOLD=120`、`MSG_VROW_EST=86`、`MSG_VOLDER_EST=46`、`MSG_VOVERSCAN_PX=700`。桌面端首屏 `limit=80`，点一次「加载更早」（+50）即 130 条，进入虚拟模式；不足 120 条保留原全量渲染路径（含 `content-visibility:auto`）。
- **结构**：`#chatMessages` 加 `.is-virtual`（`display:block; overflow-anchor:none`），内部单个 `.chat-vlist`（高度 = 已测高度偏移表总和）承载绝对定位的 `.chat-vrow`（`transform: translateY(offset)`，`padding-bottom:14px` 充当消息间距；虚拟行内 `.chat-msg` 取消 `content-visibility:auto` 以便量高）。行 DOM 由 `buildChatMessageRow` / `buildOlderChatButton` 生成，与全量路径共用。
- **偏移表**：`ws.vlist.heights` 按消息 id 缓存实测高度（`getBoundingClientRect().height`），未测行用估算值；换会话时清空。
- **窗口**：仅挂载 `[scrollTop-700, scrollTop+clientHeight+700]` 范围的行。滚动监听（rAF 节流）在窗口变化时重建行并回写偏移表，按首可见行视口位置补偿高度修正，避免跳位。
- **锚定**：`renderMessages(opts)` 在清空 DOM 前记录视口首条可见消息 id 与相对容器顶部的偏移；「加载更早」显式传入该锚点，`vlistRender` 迭代量高重排后按 `paddingTop + offset(anchor) - anchorTop` 回写 `scrollTop`。
- **贴底**：`scrollChatToBottom()` 在虚拟/非虚拟两种模式都最多 3–6 帧 rAF 收敛贴底；`ws.vlist.stick` 记录用户是否位于底部（<80px），新消息到达时据此贴底或保持阅读位置。
- **跳转**：`scrollToChatMessage(id, cls)` 虚拟模式下找不到目标行时按偏移表直接定位并等滚动 rAF 挂载目标行，再按视口中心微调 2 帧后打高亮（搜索命中 `is-search-hit`、引用跳转/置顶定位 `is-quote-hit`/`is-pinned-flash` 共用）。
- **顺带修复**（验证中暴露）：① 全部滚动赋值点改为 `scrollChatToBottom()` 并加 `overflow-anchor:none`——此前打开含长消息的会话会因浏览器滚动锚定停在半空（80 条首屏 `gap=1917px`），修复后 `gap=0`；② SSE `conversation.message` 暴风（200 条连发）时每个事件各触发一次列表+消息刷新，改为 180ms 合帧（`sseScheduleRefresh`），`conversation.deleted` 同步从 `ws.convs` 移除已删会话（此前侧栏残留到重启）。

## 验证口径

- **环境**：本机 Windows 11 + Tauri release `xingyu-node.exe`（`cargo build --release --offline`，frontendDist 内嵌 `ui/`），`WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--remote-debugging-port=9311 --remote-allow-origins=*`，Node 22 内置 WebSocket 直连 WebView2 CDP（`http://tauri.localhost/`），窗口 1080×810（消息区 clientHeight=620）。
- **数据**：生产临时群聊「验收走查 · 桌面虚拟化」，真实 PAT 经生产 API 写入 200 条消息（其中每 9 条一条 5 行长消息；第 100 条含唯一检索词 `ALPHA-100`；第 170 条 `reply_to_id` 指向第 100 条）。
- **脚本**：`desktop/scripts/chat-virt-check.cjs`（跑完自动 API 删除临时会话；随后 SQL 物理清理）。原始输出：`docs/reviews/evidence/2026-12-23-desktop-chat-virt/report.json`，截图 8 张同目录。
- **边界**：真实生产引擎 + 真实登录态，但验证会话为临时种子数据（200 条，非 10k）；滚动帧样本为单轮 90 帧上滚 + 90 帧下滚（该 WebView2 宿主本次 rAF 节拍约 10ms/帧），非多轮分位统计；未在 10k 真实库会话上测桌面端。**非优化前后对照**（未保留旧版虚拟化前基准）。

## 结果（`ok=true`，`errors=[]`）

| 步骤 | 结果 |
| --- | --- |
| 打开会话（首屏 80 条，非虚拟） | 80 行全量渲染，DOM 1,373，贴底 `gap=0`，末条为第 200 条 |
| 点「加载更早」→ 130 条（跨阈值进入虚拟） | `.is-virtual` 生效；挂载 16 行（DOM 938）；锚点行（第 193 条）视口位置差 **-0.4px**；贴底仍为第 200 条（`gap=13`） |
| 滚动基准（底→顶 90 帧，每帧插值；窗口随滚动更新） | 帧间隔 P50 10.0 / P95 10.1 / P99 10.2 / 最长 10.2ms；过程中 DOM 940 节点、消息行 16；到顶后首行 = 第 71 条 + 「加载更早」按钮 |
| 滚动基准（顶→底 90 帧） | P50 10.0 / P95 10.1 / P99 10.1ms；到底 `gap=0`，末条第 200 条；DOM 938 |
| 搜索命中跳转（`ALPHA-100` → 第 100 条） | 命中行挂载并高亮 `is-search-hit`，视口中心差 **0px**，此时挂载 26 行 |
| 引用跳转（第 170 条引用块 → 第 100 条） | 目标行挂载并高亮 `is-quote-hit`，视口中心差 **0px** |
| 顶部再点「加载更早」（130→180 条） | 锚点行（第 71 条）视口位置差 **0.2px**；挂载 26 行（DOM 1,018）；未自动贴底 |
| 输入框发送新消息 | 追加为末行并贴底 `gap=0`，挂载 16 行（DOM 938），输入框清空 |
| 重新点击该会话（缓存恢复 + 增量合并） | 虚拟模式保持、贴底 `gap=0`、末条为刚发送的消息 |

## 截图

- `desktop-virt-01-initial-80-nonvirtual.png`：首屏 80 条（非虚拟）贴底。
- `desktop-virt-02-virtual-130.png`：130 条进入虚拟、贴底，长消息多行正常，16 行挂载。
- `desktop-virt-03-scrolled-top.png`：滚到顶，「加载更早」按钮在顶部。
- `desktop-virt-04-scrolled-bottom.png`：滚回底部贴底。
- `desktop-virt-05-search-pane.png`：会话内搜索结果面板（`ALPHA-100`）。
- `desktop-virt-06-search-hit-jump.png`：搜索命中行居中并高亮。
- `desktop-virt-07-quote-jump.png`：引用跳转目标行居中并高亮。
- `desktop-virt-08-after-send-bottom.png`：发送新消息后贴底。

## 复现

```powershell
# 1) 构建并带调试端口启动桌面端（需先关闭已运行的 xingyu-node）
cd E:\ProjectMyNew\xingyu\desktop\src-tauri; $env:CARGO_NET_OFFLINE="true"; cargo build --release --offline
$env:WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS="--remote-debugging-port=9311 --remote-allow-origins=*"
Start-Process E:\ProjectMyNew\xingyu\desktop\src-tauri\target\release\xingyu-node.exe
# 2) 运行走查脚本（清空代理变量，NO_PROXY 放行 zhangwansen.click / 127.0.0.1）
node E:\ProjectMyNew\xingyu\desktop\scripts\chat-virt-check.cjs
# 3) 走查完去掉环境变量正常重启，确认 9311 已关闭；临时会话用 SQL 物理清理
```

## 生产数据清理

验证结束后以脚本给出的会话 ID 物理删除 `agent_room_messages`（1,594 行）/ `agent_room_read_state`（6 行）/ `agent_conversations`（10 个测试群聊，含中途调试用的 6 个），生产 `agent_conversations` 恢复为走查前的 3 条历史软删单聊（`c0d4d5ee…` agy、`6f872719…` claude-us、`093e3a30…` claude）。
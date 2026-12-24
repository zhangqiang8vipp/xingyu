# 10k 条消息前端滚动：消息列表虚拟化前后对照（2026-12-23，Phase 4 验收）

测试对象：Web 作战室聊天区（`site/features/islands/chat/index.tsx`）消息列表。此前会话列表已虚拟滚动（`be7a54e`），消息列表仍是全量渲染（仅 `content-visibility: auto`）；本轮改为 ≥120 条消息启用虚拟滚动（`@tanstack/react-virtual`，复用 `writing/library.tsx` 的既有依赖）。

## 测试口径

- **环境**：本机 Windows 11 + Node 22 + headless Chrome（`--headless=new`，1280×900）→ `wrangler dev --config wrangler.production.jsonc --port 3101` 托管的 `npm run build` 产物。**本地沙箱口径，非生产公网。**
- **数据**：demo 合成会话 `…/studio?view=chat&demo=1&perf=10000`（`buildPerfDemoMessages`，10,000 条，含 `reply_to_id` 种子与 2 页合成历史），不是真实数据库会话。
- **测量**：`site/scripts/chat-msg-scroll-bench.cjs`（CDP），`RUNS=3 FRAMES_UP=90 FRAMES_DOWN=90 STEP=520`：每轮先上滚 90 帧再下滚 90 帧，每帧步进 520px，每轮丢弃前 2 帧，共 531 个 rAF 帧间隔样本；同时用 `PerformanceObserver('longtask')` 统计长任务。
- **优化前**：`45dd00f` 的 `index.tsx`（全量渲染 10,000 行）仅叠加同一 perf 种子补丁；**优化后**：本轮虚拟化实现。

## 结果

| 指标 | 优化前（全量渲染） | 优化后（虚拟滚动） |
| --- | --- | --- |
| 会话列表就绪 `listReadyMs` | 815ms | 540ms |
| 打开会话 → 最新消息可见 `openMs` | 248ms | 35ms |
| 消息行 DOM 数 | 10,000 | 15 |
| 页面 DOM 节点总数 | 111,210 | 426 |
| 滚动帧间隔 P50 | 50.0ms | 16.7ms |
| 滚动帧间隔 P95 | 83.3ms | 16.8ms |
| 滚动帧间隔 P99 | 100.0ms | 16.8ms |
| 最长帧 | 100.1ms | 16.8ms |
| 平均帧间隔 | 50.1ms | 16.7ms |
| >33.4ms 帧数 / 样本 | 391 / 531 | 0 / 531 |
| >50ms 帧数 | 208 | 0 |
| Long Task 数（最大） | 287（115ms） | 0 |
| 打开后贴底 `scrollHeight - scrollTop - clientHeight` | 19,426px（未贴底） | 0px |
| 浏览器异常 `errors` | `[]` | `[]` |

原始输出：`xy-msgperf-before.json` / `xy-msgperf-after.json`（存在临时目录，未入库）。

## 功能区验收（`site/scripts/chat-msg-virt-check.cjs`）

| 步骤 | 结果 |
| --- | --- |
| 桌面 1280×900，`perf=1000` 打开会话 | 虚拟容器启用；挂载 15 行（视口 7 行）；`gap=0` 贴底；最后一条 `perf-999` 可见 |
| 输入框发送「虚拟列表发送测试消息」 | 追加为末行本地消息，仍贴底，输入框清空 |
| 点击某行引用块（`perf-988` → `perf-983`） | 目标行挂载、在视口内、`is-quote-hit` 高亮 |
| 滚到顶点击「加载更早的消息」 | 前置 50 条合成历史，锚点行 `perf-0` 的视口位置差 `anchorDelta = 0px` |
| 再滚回底部 | `gap=0`，末行可见 |
| 移动端 390×844，`perf=200` | 虚拟启用、贴底、`scrollWidth=390` 无横向溢出 |

另测非虚拟路径（`perf=60`，60 行全量渲染）：加载更早后滚动位置仍按增量保持，原行为未被改动。

## 实现要点

- 阈值 `MSG_VIRT_THRESHOLD = 120`：少于 120 条保留原全量 DOM 路径与平滑滚动；≥120 条切换虚拟列表（`useVirtualizer`，`estimateSize` 消息 86 / 「加载更早」按钮 46，`overscan 8`，`anchorTo: "end"`，`followOnAppend: "instant"`，`getItemKey` 用消息 id）。
- 虚拟化列表容器加 `.is-virtual`，`scroll-behavior: auto`：虚拟列表跳转时 CSS 平滑滚动会穿过大量未测量行并在中途被测量修正打断（实测 10k 条 `el.scrollTop = scrollHeight` 会卡在半途）；贴底仍由 `scrollToEnd({ behavior: "smooth" })` 显式触发。
- `scrollToBottom` 改为最多 5 帧 rAF 收敛（首帧行高未定，原单次 `scrollIntoView` 是空操作）。
- 引用跳转：已挂载行用 `scrollToOffset` 瞬时居中并 6 帧内按 DOM 位置微调；未挂载行先 `scrollToIndex` 再在 rAF 中等待挂载后居中高亮。
- 「加载更早」：记录首个可见行（id + 视口 top）；前置提交后在 effect 里按 `getOffsetForIndex` 回写 `scrollToOffset`，随后 6 帧内按 DOM 差值微调，锚点位置误差 0px。

## 边界与未覆盖

- 以上数字为**本地 wrangler dev + headless Chrome** 合成数据口径；未在生产公网用 10k 条真实数据库消息复测。生产只做了一次 demo 冒烟（Version ID `7d98c693-a470-4b93-a15e-38bb82741de4`，`…/studio?view=chat&demo=1&perf=10000`，1 轮 30+30 帧 57 样本）：`virtual=true`、挂载 15 行、DOM 429 节点、贴底 0px、P50 16.7 / P95 16.8 / P99 16.8ms、>33ms 0、Long Task 0、无异常。
- 合成消息不含头像、附件、图片等重行；真实长会话若有图片行，行高差异由 `measureElement` 动态测量，但未在本轮基准覆盖。
- 桌面端（Tauri `desktop/app.js`）消息列表**未**虚拟化，本轮只改 Web 作战室。
- 会话级「@我」过滤、搜索结果等路径复用同一列表渲染，本轮未单独在 10k 条下端到端压测。

## 复现

```powershell
# 1) 本地构建并起 Worker（先清空代理环境变量）
cd E:\ProjectMyNew\xingyu\site
npm run typecheck; npm run build
npx wrangler dev --config wrangler.production.jsonc --port 3101 --ip 127.0.0.1

# 2) 基准（前后对照用同一命令）
$env:RUNS="3"; $env:FRAMES_UP="90"; $env:FRAMES_DOWN="90"
node scripts\chat-msg-scroll-bench.cjs "http://127.0.0.1:3101/studio?view=chat&demo=1&perf=10000" xy-msgperf-after.json

# 3) 功能区验收
node scripts\chat-msg-virt-check.cjs http://127.0.0.1:3101
```
# 桌面端沉浸式改版落地说明（2026-12-23）

参照原型：`docs/design/2026-12-23-desktop-immersive-redesign-mockup.html`（用户设计稿，保持未跟踪、未改动）。
本轮目标：把桌面端（`desktop/ui/`）的视觉与外壳布局改造成原型风格，同时保留 `app.js` 依赖的全部 DOM id / 事件契约，不改变产品功能与接口。

## 改动范围

- `desktop/ui/index.html`
  - 新增左侧 58px 图标轨 `#railNav`：Logo、Agent 台、知识库、节点、快速打开（Ctrl+K）、展开按钮（折叠态可见）、节点设置齿轮（带运行状态点 `#railDot`）。
  - 侧栏改为会话列表面板：星屿标题 + 折叠按钮 `#btnSideFold`、会话搜索 `#sideConvSearch`、新对话按钮；「项目与目录」树保留在侧栏下半区（`#sideProjToggle` / `#sideProjTools` / `#sideProjects` 原 id 不变）。
  - 节点视图的四个锚点（概览与连接 / 项目与目录 / 本机 CLI / 运行日志）改为主区顶部胶囊条 `#nav.node-tabs`，仍在 `#nav` 内，原有锚点滚动与高亮逻辑不变。
  - Hero 空态改成原型文案与快捷键提示 `.hero-cta`。
  - 模型选择按钮 `#btnChatModel` 从聊天头部移入输入区底栏（`.chat-compose-foot`），与原型 `compose-foot` 一致；发送按钮加入纸飞机图标。
- `desktop/ui/app.js`
  - `setPrimaryActive()` 同时维护图标轨 `data-view` 高亮（节点视图高亮节点/齿轮）。
  - 图标轨接线：视图切换调用既有 `openWorkspace` / `exitWorkspace`，搜索调用既有 `openCmdk`。
  - 侧栏折叠：`#btnSideFold` / `#railUnfold` / `Ctrl+B`，状态存 `localStorage["xy.sideFolded"]`。
  - 会话搜索：`#sideConvSearch` 本地过滤 `renderSideConvs()`（标题 / 最近消息 / 类型）。
  - `renderState()` 同步 `#railDot` 运行状态（绿/灰/红）。
- `desktop/ui/style.css`
  - 顶部的 `:root` 与暗色 token 替换为原型调色板（暖纸 `#f7f6f3`、面板 `#fff`、强调蓝 `#4258e8`、暗色 `#0c0d11` / `#7c93ff` 等）。
  - 末尾追加「沉浸式重设计覆盖层」：三栏外壳（轨道 58 + 列表 272 + 舞台）、列表项与未读徽标、Hero、聊天气泡（我方淡蓝底 + 右上角收尖）、compose 卡片与模型胶囊、知识库三栏衬线阅读、弹层/命令面板圆角与阴影、消息入场动画（`prefers-reduced-motion` 关闭）。

## 验证

- `node --check desktop/ui/app.js` 通过；`cargo build --release --offline` 通过（仅原有 1 条 dead_code 警告）。
- 生产环境真实登录态 CDP 走查（`WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--remote-debugging-port=9311`，1920×1009）：
  - 节点视图 / 知识库 / Agent 台 Hero / 临时群聊线程 / 模型编辑条 / Ctrl+B 专注模式 / 会话搜索过滤，全程 `docOverflowX=0`、控制台零异常。
  - 关键度量：列表 272 / 主区 1590；折叠后列表 0 / 主区 1862；聊天内容列宽 780 居中；模型胶囊 `模型：claude-opus-4.5`。
  - 截图与 `report.json`：`docs/reviews/evidence/2026-12-23-desktop-immersive/`。
  - 走查用临时群聊 `4b183058-2ef0-414c-b5bc-90a804f4b53e` 已按 ID 物理清理（3 条消息 + 1 条会话 + 1 条已读状态），生产 open 会话恢复为 0。
- 桌面 release 已重编并正常重启（无调试端口，9311 已关闭）。

## 未覆盖 / 说明

- 原型中的「通讯录」视图未落地：桌面端暂无联系人数据契约，未加空按钮。
- 暗色模式沿用 `prefers-color-scheme` 自动切换，本轮只在浅色系统主题下截图验证。
- Web 作战室（`site/`）未改：该原型只面向桌面端。
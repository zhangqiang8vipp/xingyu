# 星屿桌面端 · Xingyu Desktop

星屿的 Windows 原生桌面工作室客户端（Tauri v2，单进程二进制 `xingyu-node.exe`）。集成本地 CLI 节点守护与完整的多端协作工作台。

## 核心能力

- **单进程与系统托盘守护**：基于互斥锁（`Local\XingyuNode.SingleInstance.v1`）保持单实例与单托盘常驻；关窗口隐藏到托盘，支持 `--quit`（`Local\XingyuNode.Quit.v1` 命名事件）优雅停掉中继子进程并退出。
- **协作工作室界面**：对齐双端 v15 视觉规范（支持深浅色切换），涵盖协作会话（全部 / 未读 / 私聊 / 工作室 / 按智能体）、多组织通讯录、本地项目与会话、知识文库与偏好设置。
- **真实本地 CLI 探活与全文检索**：探测本机已安装 CLI（`claude`、`claude-zh`、`codex`、`agy`、`gemini`、`grok`、`opencode` 等）与本地模型，通过 SQLite FTS5 全文检索全项目本地会话标题、正文与会话 ID。
- **离线安全 Markdown 与任务回执**：内置离线版 `marked`（v16.4.2）+ `DOMPurify`（v3.4.15）GFM 渲染（含中文标点后 `@mention` 高亮、代码块复制、diff/命令折叠卡片），支持 `dispatch/handoff` 任务流转、内联 `question` 问答卡以及定向汇报只读回执底栏。
- **本地配置与降级兼容**：读写 `~/.xingyu/config.json`（节点名、服务地址、PAT、项目工作室 → 本地目录），支持 `/__mcp` JSON-RPC 降级转发、实时日志查看与开机自启（`--minimized`）。

## 开发与构建

原版前端位于 `desktop/ui/`。从侧栏「新版工作台」进入 V9，底部「原版工作台」可返回。V9 使用 `site/packages/studio/` 的共享组件和 `desktop/studio/` 的 Tauri 适配器。Vite 将 V9 写入 `desktop/dist/v9/`，原版资源保留在 dist 根目录。运行 EXE 时无需 Node 或演示服务器。

在 desktop 目录运行 `npm ci` 安装构建依赖。使用 `npm run build` 时 Tauri 自动准备前端资源。直接调用 Cargo 前需先运行 `npm run ui`，每次改动前端后需重新生成。`npm run check` 可单独检查桌面端类型。

构建原生宿主需要 Rust `x86_64-pc-windows-gnu` 工具链（MinGW `gcc` / `windres` 在 `PATH` 中）：

```powershell
cd desktop
npm ci
npm run check
npm run ui
cd src-tauri
cargo +1.95.0-x86_64-pc-windows-gnu check            # 快速检查
cargo +1.95.0-x86_64-pc-windows-gnu build --release  # 产物：target\release\xingyu-node.exe
```

优雅退出正在运行的发布版进程（同时清理子进程 `xingyu.py up`）：

```powershell
.\target\release\xingyu-node.exe --quit
```

## Relay 与 Python 解析顺序

1. 环境变量 `XINGYU_RELAY_EXE` 或可执行文件同目录 `xingyu-relay.exe`、`sidecar/xingyu-relay.exe`（为打包 sidecar 预留）。
2. 开发态：`XINGYU_ENGINE_DIR` → 当前目录 / 上级目录的 `engine/scripts/xingyu.py` → 可执行文件向上回溯目录中的 `engine/scripts/xingyu.py`。
3. Python：`XINGYU_PYTHON` → `uv` 管理的 CPython 3.10+ → `mise which python` → `PATH` 中的 `python.exe`（跳过应用自带 sandbox runtime）。

## 环境变量

| 变量 | 作用 |
| --- | --- |
| `XINGYU_RELAY_EXE` | 指定打包后的 relay sidecar 路径（可选） |
| `XINGYU_ENGINE_DIR` | 指定 `engine` 目录（开发态） |
| `XINGYU_PYTHON` | 指定 `python.exe`（需 Python 3.10+） |

# 星屿节点 · Xingyu Node

星屿的 Windows 桌面客户端（Tauri v2）。定位：**本机节点运行时**，不是 IDE。

## 功能（v0）

- 托盘常驻：关窗口只隐藏到托盘；托盘菜单「显示主窗口 / 打开工作室 / 重启节点 / 退出星屿节点」
- 节点运行时：启动 / 停止 / 重启本机 relay（`xingyu.py up`，或同目录打包后的 `xingyu-relay.exe`）
- 绑定与项目：编辑并写回 `~/.xingyu/config.json`（节点名、服务地址、PAT、项目工作室 → 本地目录）
- 本机 CLI 适配：调用 `xingyu.py agents` 探测本机已装 CLI（claude / codex / agy / dsh / opencode / hermes …）
- 实时日志：relay stdout / stderr 汇总显示
- 一键打开 Web 指挥台（`/studio?view=rooms`）与配置目录
- 开机自启开关（写入 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`，值名 `XingyuNode`，参数 `--minimized`）

## 开发 / 构建

需要 Rust 的 `stable-x86_64-pc-windows-gnu` 工具链（mingw 的 `gcc` / `windres` 在 PATH 中）。

```powershell
$env:PATH = "D:\dev\scoop\apps\mingw\current\bin;$env:PATH"
cd D:\ai\xingyu\desktop\src-tauri
cargo build            # debug → target\debug\xingyu-node.exe
cargo build --release  # release → target\release\xingyu-node.exe
```

`pnpm tauri dev` / `pnpm tauri build` 也可用（先 `pnpm install`），前端是纯静态 `ui/`，无需构建。

## relay 解析顺序

1. 环境变量 `XINGYU_RELAY_EXE` / 可执行文件同目录 `xingyu-relay.exe`、`sidecar/xingyu-relay.exe`（为 PyInstaller 打包预留）
2. 开发态：`XINGYU_ENGINE_DIR` → 当前目录 / 上级目录的 `engine/scripts/xingyu.py` → exe 向上 6 级的 `engine/scripts/xingyu.py`
3. Python：`XINGYU_PYTHON` → `mise which python` → PATH 中的 `python.exe`（跳过应用自带 sandbox runtime）

## 环境变量

| 变量 | 作用 |
| --- | --- |
| `XINGYU_RELAY_EXE` | 指定打包后的 relay sidecar 路径（可选，当前走同目录探测） |
| `XINGYU_ENGINE_DIR` | 指定 `engine` 目录（开发态） |
| `XINGYU_PYTHON` | 指定 `python.exe` |

## 待办（下一阶段借鉴开源）

- 终端：`portable-pty`（MIT）+ `xterm.js`（MIT），即 ORCA 同款组合
- diff 评审：Monaco Editor diff（MIT）或 CodeMirror 6 merge view（MIT）
- 打包 sidecar：PyInstaller 单文件 `xingyu-relay.exe`
- 自动更新：`tauri-plugin-updater`
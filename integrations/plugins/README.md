# XINGYU MCP 插件包

每个目录都是自包含的安装包，包含：

- `skills/xingyu-knowledge/SKILL.md`：薄路由 skill，只规定触发边界、最短调用顺序和停止条件，不复制工具 schema。
- MCP 配置：指向 `https://mcp.zhangwansen.click/mcp`，鉴权使用 XINGYU PAT。

> 不要把 PAT 写进仓库。统一使用环境变量 `XINGYU_MCP_TOKEN`，或在客户端弹窗/配置文件中单独填写。

## 目录

| 平台 | 目录 | 用法 |
|---|---|---|
| Claude Code | `claude/` | `.claude-plugin/plugin.json` + `.mcp.json` + `skills/`，整体作为插件安装 |
| OpenAI Codex / ChatGPT | `codex/` | `.codex-plugin/plugin.json` + `.mcp.json` + `skills/`，整体作为插件安装 |
| Cursor | `cursor/` | `.cursor/skills/` + `.cursor/mcp.json`，可复制到项目或用户目录 |
| 豆包工作 | `doubao/` | 技能上传 `skills/xingyu-knowledge/`；连接器/插件配置参考 `mcp.json` |

## Claude Code

```bash
export XINGYU_MCP_TOKEN="<your-pat>"
claude --plugin-dir integrations/plugins/claude
```

- 插件安装时会通过 `userConfig.mcp_token` 询问 PAT（sensitive），写入 `Authorization: Bearer ${user_config.mcp_token}`。
- 已发布到 marketplace 后，用 `/plugin marketplace add ...` 或 `/plugin install xingyu-knowledge@...` 安装。
- `knowledge_search` 和 `document_get` 的 MCP 定义带 `_meta.anthropic/alwaysLoad: true`，Claude Code 会优先常驻这两个读取工具。

## Codex

```bash
export XINGYU_MCP_TOKEN="<your-pat>"
# 本地试用：把插件目录放入个人插件目录，并加入 marketplace
mkdir -p ~/.codex/plugins
cp -R integrations/plugins/codex ~/.codex/plugins/xingyu-knowledge
```

然后是选择 marketplace：
```bash
# 直接从 GitHub 仓库添加（仓库根目录已提供 .agents/plugins/marketplace.json）
codex plugin marketplace add https://github.com/zhangqiang8vipp/xingyu
codex plugin add xingyu-knowledge@xingyu
```

- `.mcp.json` 使用 `bearer_token_env_var: "XINGYU_MCP_TOKEN"`；也可在 `~/.codex/config.toml` 手动配置同样的 `[mcp_servers.xingyu]`。
- Codex 会读取 XINGYU MCP 的 `instructions`，并由插件安装同一份 `SKILL.md`。

## Cursor

```bash
# 项目级
cp -R integrations/plugins/cursor/.cursor <your-project>/.cursor
# 或只装 skill 到全局
mkdir -p ~/.cursor/skills
cp -R integrations/plugins/cursor/.cursor/skills/xingyu-knowledge ~/.cursor/skills/
```

- 合并 `.cursor/mcp.json` 到项目 `.cursor/mcp.json`（或 Cursor 的 MCP 设置）。
- 若当前 Cursor 版本不展开 `${env:XINGYU_MCP_TOKEN}`，把该值替换成 PAT，且不要提交到 Git。

## 豆包工作

1. 在「技能」中新建/上传技能，内容取 `doubao/skills/xingyu-knowledge/` 目录（`SKILL.md` 为入口）。
2. 在「技能 → 连接器/插件」中添加 XINGYU MCP：地址 `https://mcp.zhangwansen.click/mcp`，Header 为 `Authorization: Bearer <PAT>`；`doubao/mcp.json` 是配置参考。
3. 若发布为插件，将技能和连接器绑定到同一个插件包，用户安装一次即可同时获得工具和最短路径规则。

## 服务端资源同步

除上述安装包外，XINGYU MCP 也通过 `resources/list` 暴露：

- `xingyu://skill/xingyu-knowledge/SKILL.md`
- `xingyu://skill/xingyu-knowledge/manifest.json`

支持“连接 MCP 后同步技能资源”的客户端可以直接拉取并安装。
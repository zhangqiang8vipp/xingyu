# XINGYU MCP 插件包

按开放标准组织，不再为每个平台复制一套插件：

- Agent Skills 标准：`SKILL.md`（YAML frontmatter + Markdown，按需加载）。
- Agent Plugins 1.0 标准：根目录 `plugin.json` + `skills/` + `mcp.json`，用于可移植插件包。
- MCP：远程工具协议；远程服务器配置放在 `mcp.json`。

## 目录

| 路径 | 定位 |
|---|---|
| `xingyu-knowledge/` | 唯一的标准 Agent Plugin 包：根 `plugin.json`、`mcp.json`、`skills/xingyu-knowledge/SKILL.md` |
| `adapters/claude/` | Claude Code 适配：Claude 仍读取 `.claude-plugin/plugin.json` 与 `.mcp.json`，并用 `userConfig.mcp_token` 安全保存 PAT |
| `adapters/codex/` | Codex 适配：标准包不能携带凭据，Codex 适配用 `bearer_token_env_var: XINGYU_MCP_TOKEN` 补上认证 |
| `adapters/doubao/` | 豆包工作适配：上传技能 `skills/xingyu-knowledge/`，连接器/插件里配置 MCP 地址与 PAT |
| `sync-skills.mjs` | 把标准包里的 `SKILL.md` 同步到各适配目录，保证三份内容一致 |
| `PRIVACY.md` | 插件隐私说明 |

## 为什么还有适配层

- Claude Code 目前不读取根 `plugin.json`，仍使用 `.claude-plugin/plugin.json` + `.mcp.json`。
- Agent Plugins 1.0 规定 `mcp.json` 的远程 `headers` 是字面量，不能包含秘密；也不定义 OAuth/凭据引用字段，认证由各客户端管理。
- XINGYU MCP 使用 PAT（请求头 `Authorization: Bearer <token>`），因此：
  - 支持标准包的客户端（Cursor、VS Code、GitHub Copilot、Antigravity、Kiro、Grok Bot、Devin、Perplexity Computer、Hermes、OpenClaw、NanoClaw、OpenHands、Command Code 等）直接安装 `xingyu-knowledge/`，再在客户端 MCP 设置里补 PAT。
  - Claude、Codex、豆包使用各自的薄适配，保证安装后认证开箱可用。

## 标准包安装

### Cursor

Cursor 原生支持 Agent Plugins：

```bash
mkdir -p ~/.cursor/plugins/local
cp -R integrations/plugins/xingyu-knowledge ~/.cursor/plugins/local/xingyu-knowledge
```

重启或 Reload Window，在 Customize 中确认技能与 MCP；在 MCP 设置里给 `xingyu` 补上 `Authorization: Bearer <PAT>`（标准 `mcp.json` 不含凭据）。

### 其他标准客户端

将 `integrations/plugins/xingyu-knowledge/` 作为 Agent Plugin 导入，并在客户端 MCP 认证设置中配置 XINGYU PAT。

## 适配安装

### Claude Code

```bash
export XINGYU_MCP_TOKEN="<your-pat>"
claude --plugin-dir integrations/plugins/adapters/claude
```

`plugin.json` 里的 `userConfig.mcp_token` 会以敏感输入方式询问 PAT，并写入 `Authorization: Bearer ${user_config.mcp_token}`。`knowledge_search`、`document_get` 带 `_meta.anthropic/alwaysLoad: true`。

### Codex

仓库根目录 `.agents/plugins/marketplace.json` 已指向 `adapters/codex`：

```bash
export XINGYU_MCP_TOKEN="<your-pat>"
codex plugin marketplace add https://github.com/zhangqiang8vipp/xingyu
codex plugin add xingyu-knowledge@xingyu
```

适配里的 `.mcp.json` 使用 `bearer_token_env_var: "XINGYU_MCP_TOKEN"`，`codex mcp list` 可识别为 `streamable_http`。

### 豆包工作

1. 在「技能」中上传 `adapters/doubao/skills/xingyu-knowledge/`（入口 `SKILL.md`）。
2. 在技能/插件的连接器中添加 XINGYU MCP：URL `https://mcp.zhangwansen.click/mcp`，Header `Authorization: Bearer <PAT>`；`adapters/doubao/mcp.json` 是配置参考。
3. 发布为插件时把技能和连接器绑定在一起。

## 维护

只修改标准包里的 `integrations/plugins/xingyu-knowledge/skills/xingyu-knowledge/SKILL.md`，然后同步到适配目录：

```bash
node integrations/plugins/sync-skills.mjs
```

服务端同时通过 MCP resource 暴露 `xingyu://skill/xingyu-knowledge/SKILL.md` 和 `manifest.json`。
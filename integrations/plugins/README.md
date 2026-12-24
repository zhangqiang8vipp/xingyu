# XINGYU MCP 插件包

按开放标准组织，不再为每个平台复制一套插件：

- Agent Skills 标准：`SKILL.md`（YAML frontmatter + Markdown，按需加载）。
- Agent Plugins 1.0 标准：根目录 `plugin.json` + `skills/` + `mcp.json`，用于可移植插件包。
- MCP：远程工具协议；远程服务器配置放在 `mcp.json`。
- 远程认证：OAuth 2.1（RFC 9728 protected resource metadata + RFC 8414 authorization server metadata + CIMD / DCR + PKCE S256 + RFC 8707 resource binding + refresh rotation）。

## 目录

| 路径 | 定位 |
|---|---|
| `xingyu-knowledge/` | 唯一的标准 Agent Plugin 包：根 `plugin.json`、`mcp.json`、`skills/xingyu-knowledge/SKILL.md` |
| `adapters/claude/` | Claude Code 适配：Claude 仍读取 `.claude-plugin/plugin.json` 与 `.mcp.json`，MCP 配置走 OAuth |
| `adapters/codex/` | Codex 适配：通过仓库 marketplace 安装，MCP 配置走 OAuth |
| `adapters/doubao/` | 豆包工作适配：上传技能 `skills/xingyu-knowledge/`，连接器里配置 MCP 地址（支持 OAuth 则直接授权，否则用 PAT） |
| `sync-skills.mjs` | 把标准包里的 `SKILL.md` 同步到各适配目录，保证三份内容一致 |
| `PRIVACY.md` | 插件隐私说明 |

## 认证方式

XINGYU MCP 已实现远程 MCP OAuth 2.1：

- 未登录请求 `/mcp` 返回 `401` + `WWW-Authenticate: Bearer resource_metadata="https://mcp.zhangwansen.click/.well-known/oauth-protected-resource/mcp"`。
- 客户端按 RFC 9728 读取受保护资源元数据，再按 RFC 8414 读取授权服务器元数据，随后用 CIMD 或 DCR 注册客户端，并走 Authorization Code + PKCE S256 完成浏览器授权。
- 访问令牌绑定 `https://mcp.zhangwansen.click/mcp` 受众；刷新令牌轮换，重放会吊销整个 token family。
- OAuth 只授予 `knowledge:read`、`knowledge:write`、`publication:publish`、`offline_access`，不会授予 admin；PAT 仍保留作为手动兜底。

标准 `mcp.json` 不含凭据，符合 Agent Plugins 1.0 的约束；客户端通过上面的 OAuth 发现流程自行完成认证。

## 标准包安装

### Cursor

Cursor 原生支持 Agent Plugins：

```bash
mkdir -p ~/.cursor/plugins/local
cp -R integrations/plugins/xingyu-knowledge ~/.cursor/plugins/local/xingyu-knowledge
```

重启或 Reload Window，在 Customize 中确认技能与 MCP；首次连接 `xingyu` 时按客户端提示在浏览器完成 OAuth 授权。

### 其他标准客户端

将 `integrations/plugins/xingyu-knowledge/` 作为 Agent Plugin 导入，首次连接 MCP 时按客户端 OAuth 流程授权即可；如果客户端不支持 OAuth，可手动配置 PAT 请求头 `Authorization: Bearer <PAT>`。

## 适配安装

### Claude Code

```bash
claude --plugin-dir integrations/plugins/adapters/claude
```

首次使用 `/mcp` 连接 `xingyu` 时完成 OAuth 授权；如需 PAT 兜底，可在客户端 MCP 配置中手动加 `Authorization: Bearer <PAT>`。`knowledge_search`、`document_get` 带 `_meta.anthropic/alwaysLoad: true`。

### Codex

仓库根目录 `.agents/plugins/marketplace.json` 已指向 `adapters/codex`：

```bash
codex plugin marketplace add https://github.com/zhangqiang8vipp/xingyu
codex plugin add xingyu-knowledge@xingyu
```

适配里的 `.mcp.json` 只配置 URL，认证走 OAuth；`codex mcp list` 可识别为 `streamable_http`。如需 PAT 兜底，可在 `~/.codex/config.toml` 手动加 `bearer_token_env_var = "XINGYU_MCP_TOKEN"`。

### 豆包工作

1. 在「技能」中上传 `adapters/doubao/skills/xingyu-knowledge/`（入口 `SKILL.md`）。
2. 在技能/插件的连接器中添加 XINGYU MCP：URL `https://mcp.zhangwansen.click/mcp`；连接器支持 OAuth 时按提示授权，否则填 Header `Authorization: Bearer <PAT>`。`adapters/doubao/mcp.json` 是 PAT 配置参考。
3. 发布为插件时把技能和连接器绑定在一起。

## 维护

只修改标准包里的 `integrations/plugins/xingyu-knowledge/skills/xingyu-knowledge/SKILL.md`，然后同步到适配目录：

```bash
node integrations/plugins/sync-skills.mjs
```

服务端同时通过 MCP resource 暴露 `xingyu://skill/xingyu-knowledge/SKILL.md` 和 `manifest.json`。

云端四层 Agent 配置（个人 > 项目 > 组织内部 > XINGYU 全局）也直接对接到 MCP：

- 工具 `agent_bootstrap_get(room, agent, include_content?)`：默认返回合并后的轻量 `effective` manifest（`key/hash/source`，skills 带 `content_uri`）；传 `include_content=true` 才返回 rules/skills 正文与 MCP config，供客户端安装到项目 Agent 目录。
- 资源 `xingyu://bootstrap/current?room=&agent=&include_content=true`（四层合并后的完整配置）、`xingyu://skill/<key>/SKILL.md?room=&agent=`（单个云端技能全文）。

`xingyu bootstrap --apply` 会优先调用 `agent_bootstrap_get`，旧服务端不支持时自动回退逐篇读取配置文档。
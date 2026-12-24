# Agent 项目自举、自动留痕与 Curator 总结

日期：2026-12-23

本篇说明 XINGYU 本地 Agent 的零起步接入流程：项目级规则 / 技能 / MCP 自举、抽象身份提示、本地 `.ai` 与云端 Tier-2 双写、以及由 Curator 统一生成的日 / 周 / 月总结。

## 1. 云端配置入口

无需额外数据库表：云端配置直接使用保留 slug 的 XINGYU 文档，内容为 JSON（可用 ```` ```json ```` 围栏包裹）。

- XINGYU 全局（平台基线，最低优先级）：`xingyu-bootstrap-global`（空间 `星屿配置`；发布 scope `xingyu` / `global`）
- 组织内部：`xingyu-bootstrap-org`（空间 `星屿配置 / 组织配置`；发布 scope `org`）
- 项目级：项目空间中的 `xingyu-bootstrap-project`（发布 scope `project`；兼容任意空间 `xingyu-bootstrap-project-<room>`）
- 个人（最高优先级）：`xingyu-bootstrap-personal`，或按 Agent 私有 `xingyu-bootstrap-agent-<agent>`（空间 `星屿配置 / 个人配置`；发布 scope `personal`）

优先级从高到低固定为：**个人 > 项目 > 组织内部 > XINGYU 全局**。

### 怎么放到云端

推荐用 CLI 直接发布（自动创建 `星屿配置` / `组织配置` / `个人配置` 空间并 upsert 文档；重复发布会更新同一篇文档而不是新建）：

```powershell
# 1) 写 JSON 文件，例如 E:\tmp\xingyu-global.json
# 内容就是 {"mcp": {...}, "rules": {...}, "skills": {...}}

# 2) 发布 XINGYU 全局基线（写到 星屿配置/xingyu-bootstrap-global）
xingyu bootstrap-publish --scope xingyu --file E:\tmp\xingyu-global.json

# 3) 发布组织内部配置（写到 星屿配置/组织配置/xingyu-bootstrap-org）
xingyu bootstrap-publish --scope org --file E:\tmp\xingyu-org.json

# 4) 发布项目级配置（写到当前项目空间的 xingyu-bootstrap-project）
xingyu bootstrap-publish --scope project --room my-project --file E:\tmp\xingyu-project.json

# 5) 发布个人跨项目配置（写到 星屿配置/个人配置/xingyu-bootstrap-personal）
xingyu bootstrap-publish --scope personal --file E:\tmp\xingyu-personal.json

# 6) 发布某个 Agent 的个人配置（写到 xingyu-bootstrap-agent-codex）
xingyu bootstrap-publish --scope personal --agent codex --file E:\tmp\xingyu-codex.json
```

也可以在 XINGYU 网页知识库里手工新建同 slug 的文档；或者用 MCP `document_create` 按同样 slug 写入。发布后，客户端首次接入执行 `xingyu bootstrap --dir . --agent <agent> --room <room> --apply` 时会优先通过 MCP `agent_bootstrap_get` 一次性拿到四层合并结果并安装；旧服务端不支持该工具时自动回退为逐篇读取文档。

### MCP 直接对接

XINGYU MCP 服务端已直接暴露自举配置与云端技能：

- 工具 `agent_bootstrap_get(room, agent, project_space_id?, include_layers?, include_content?)`：服务端按 **个人 > 项目 > 组织内部 > XINGYU 全局** 解析文档、合并、去重，返回 `{effective, counts, sources, warnings}`。默认只返回轻量 manifest（key/version/description/source/hash，skills 带 `content_uri`），需要安装正文/config 时传 `include_content=true`（CLI `xingyu bootstrap --apply` 会自动传）。
- 资源 `xingyu://bootstrap/current?room=&agent=&project_space_id=`：与工具相同，额外带 `layers`，支持 `resources/read`。
- 资源 `xingyu://skill/<key>/SKILL.md?room=&agent=`：直接读取云端生效技能全文（`effective` 中已包含全部 skills/rules/mcp）；内置 `xingyu://skill/xingyu-knowledge/SKILL.md` 仍可用。
- 内置技能 `xingyu-knowledge` 的最短路径已加入 `agent_bootstrap_get` 与上述资源入口，客户端读取该技能后无需再逐层扫配置文档。

示例：

```json
{
  "schema": 1,
  "mcp": {
    "xingyu": {
      "version": "2.8",
      "config": {"type": "http", "url": "https://zhangwansen.click/mcp"}
    }
  },
  "rules": {
    "project-standard": {"version": "1", "content": "这里的 Markdown 会安装为项目规则"}
  },
  "skills": {
    "xingyu-knowledge": {"version": "1", "content": "---\nname: xingyu-knowledge\n---\n..."}
  }
}
```

合并规则：

1. 优先级：**个人 > 项目 > 组织内部 > XINGYU 全局**；同 `kind + key` 高优先级整体覆盖低优先级；任意高层写 `{"enabled": false}` 可屏蔽低层的同名条目。
2. 不同 key 合并保留；内容 hash 相同的条目只安装一次（高优先级层优先）。
3. 安装位置为当前项目下该 Agent 的项目级目录（默认映射：`claude* → .claude`、`codex → .codex`、`cursor → .cursor`、其他 → `.<agent>`）：
   - 技能：`<agent_dir>/skills/<key>/SKILL.md`
   - 规则：`<agent_dir>/rules/<key>.md`
   - MCP：`<agent_dir>/xingyu/mcp.json`；Claude 系列同时合并到项目根 `.mcp.json` 的 `mcpServers`（保留已有其他 server）
4. 本地清单：`.xingyu/bootstrap/<agent>.json`。客户端只查本地清单和文件完整性，不会每条消息访问云端。

## 2. 首次接入与身份

- 只在首次交互（新会话的第一轮）注入提示；后续轮次不重复注入。
- 不提供身份模板、不写死角色。提示只告诉 Agent：**它需要自行判断是否为自己设定身份/职责边界，由它自己设置，不需要可跳过。**
- 若本地缺少 manifest 或文件不完整，首轮提示同时要求 Agent 自行统一调度完成自举，再执行任务。
- 本地检查：`xingyu bootstrap --dir . --agent codex --room <room> --check`
- 正式安装：`xingyu bootstrap --dir . --agent codex --room <room> --apply`

## 3. 自动留痕（本地 + 云端同内容双写）

Relay 任务完成后自动调用 `xingyu_agent_journal.record_agent_work()`：

- 每个 Agent 只写自己的记录，避免并发覆盖。
- 本地：`.ai/daily/<日期>-<时间>-<agent>-<主题>-<hash>.md`
- 云端：Tier-2 自动记录空间的 `raw-YYYY-MM-DD-<agent>`
- 同一个 Markdown 记录块只生成一次，本地与云端写入同一块，不额外消耗模型 token。
- 写入前会脱敏 Bearer / `sk-*` / `ghp_*` / `xox*` / `AKIA*` / `token=...` 等明显凭据。

## 4. 专用 Curator 总结

触发方式：

- 带 `batch_id` 与 `batch_agents`/`expected_agents` 的派工：`xingyu_relay._auto_record_dispatch()` 在全部期望 Agent 完成后自动触发当日总结。
- 独立监听 CLI：`xingyu curator-watch --dir . --room <room> --once`（或常驻轮询）。
- 手动补跑：`xingyu curator-summary daily|weekly|monthly --dir . --room <room>`。

总结后端（写在 `~/.xingyu/config.json` 的 `curator` 字段，或 CLI 参数覆盖）：

```json
{
  "curator": {
    "backend": "model",
    "model": {
      "base_url": "https://api.example.com/v1",
      "model": "your-summarizer-model",
      "api_key_env": "XINGYU_CURATOR_API_KEY"
    }
  }
}
```

或指定 CLI：

```json
{
  "curator": {
    "backend": "cli",
    "cli": {"command": ["your-summary-cli"], "timeout_sec": 300}
  }
}
```

规则：

1. `daily` 读取当日各 Agent 的原始记录；`weekly` **只读每日总结**；`monthly` **只读周度总结**。
2. 每层只调用一次模型/CLI，生成一份 Markdown，然后本地与云端镜像同一内容：
   - 本地：`.ai/daily/<日期>-curator-summary.md`、`.ai/weekly/<周>.md`、`.ai/monthly/<月>.md`
   - 云端 Tier-2：`daily-<日期>`、`weekly-<周>`、`monthly-<月>`
3. 自动提炼项目级 `.ai/notes.md` 与 `.ai/decisions.md`（去重追加）。
4. 输入 hash 记录在 `.ai/.curator-state.json`；输入未变化时直接命中缓存，不重复调用模型或云端。

## 5. 测试

```powershell
cd E:\ProjectMyNew\xingyu\engine\scripts
python -m unittest test_xingyu_agent_flow -v
python -m unittest discover -p "test_*.py" -v
```
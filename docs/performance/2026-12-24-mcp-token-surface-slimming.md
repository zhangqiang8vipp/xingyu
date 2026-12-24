# MCP 工具面瘦身 & 自举按需加载（2026-12-24）

目标：降低每次会话首次 `tools/list` 与 `agent_bootstrap_get` 的 Token 开销，同时把评测/压测/契约变成可执行门禁。

## 1. 工具描述瘦身

- `engine/internal/mcp/server.go` 的 `registerCoreTools` 拆到 `tools_registry.go`，传输/分发与工具定义分离。
- 默认 11 个 core 工具描述合计：**12,207 → 4,748 bytes（-61.1%）**；`knowledge_search` 仍排第一并保留中英文发现关键词（文档/章节/台账/告警/行号/检索片段等）。
- `conversation_manage` 描述：**10,776 → 546 bytes（-94.9%）**，24 个 action 的详细契约保留在 `xingyu://guide/product-manual`。
- `conversation_manage.go`（62 KB）拆出成员/偏好类 action 到 `conversation_manage_members.go`（约 20 KB），dispatch 主文件降到约 41 KB。
- 新增测试 `TestCoreToolDescriptionsStayWithinTokenBudget`：core 描述超过 6000 bytes 或 `conversation_manage` 超过 1200 bytes 直接失败。

## 2. Agent Bootstrap 默认轻量 manifest

- `agent_bootstrap_get(room, agent, project_space_id?, include_layers?, include_content?)`：
  - 默认 `include_content=false`：`effective` 只返回 `key/source/hash/version/description`，skills 额外带 `content_uri`（`xingyu://skill/<key>/SKILL.md?room=&agent=`）；
  - `include_content=true`：返回 rules/skills `content` 与 MCP `config`，兼容旧安装行为；
  - 资源 `xingyu://bootstrap/current?...&include_content=true` 同样支持；
  - CLI `xingyu bootstrap --apply` 调用 `agent_bootstrap_get` 时显式传 `include_content=true`，不改变安装结果。
- 新增测试 `TestBootstrapEffectiveViewManifestByDefault` 校验默认不泄漏正文/config、按需 URI 与 `include_content=true` 完整返回。

## 3. CI / 定时门禁

- `.github/workflows/engine-ci.yml` 新增 `live-db-gates` job：用 ParadeDB service container 跑
  - `TestConversationReadTokenSavingsLive`（`conversation_read(for_agent)` Token 节省）
  - `TestConversationStressLive`（REST + MCP 会话压测）
- `.github/workflows/retrieval-eval.yml` 新增每周一 02:00 UTC + 手动触发的检索评测：
  - 离线先跑 `go test ./cmd/xingyu-eval` 校验评测集 fixture；
  - 需在仓库 Secrets 配置只读 PAT `XINGYU_EVAL_PAT`，对生产 MCP 跑 `retrieval-eval.json`，失败即红并上传 JSON 报告。
- 本地原有 `go test ./...` 与 Python CLI 测试保持全绿。
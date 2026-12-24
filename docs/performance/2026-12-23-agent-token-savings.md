# Agent Desk 定向读取 Token 节省测量（2026-12-23）

## 目的

验证 Phase 2 验收项：Agent 通过 `conversation_read(for_agent)` 只读取发给自己的消息与广播，相比全量房间读取能显著减少消息数、字符数与估算 token。

## 场景

- 测试：`engine/internal/mcp/conversations_token_live_test.go` 中 `TestConversationReadTokenSavingsLive`
- 环境：本地 PostgreSQL（`XINGYU_LIVE_DB_TEST=1`），一次性租户与群聊，测试结束自动清理
- 群成员：10 个 Agent（`agy` 等）
- 消息构成：112 条中文消息，其中 100 条发给其他 Agent、8 条定向发给 `agy`、4 条广播
- 口径：`limit=50`，对比未过滤房间读取与 `for_agent=agy` 读取的第一页响应；token 使用 `estimateTokens`（CJK 约 1 字/token、拉丁约 4 字符/token）

## 结果

| 读取方式 | 消息数 | 正文字符 | 估算 Token |
|---|---:|---:|---:|
| 全量房间读取（limit=50） | 50 | 8,538 | ~7,610 |
| `conversation_read(for_agent=agy)` | 12 | 2,040 | ~1,644 |
| 节省 | -76% | -76% | ~-78% |

## 复现

```powershell
cd E:\ProjectMyNew\xingyu\engine
$env:XINGYU_LIVE_DB_TEST='1'
$env:DATABASE_MIGRATOR_URL='postgres://xingyu_migrator:xingyu_dev_pass@127.0.0.1:5432/xingyu?sslmode=disable'
$env:DATABASE_APP_URL='postgres://xingyu_app:xingyu_app_dev@127.0.0.1:5432/xingyu?sslmode=disable'
$env:DATABASE_WORKER_URL='postgres://xingyu_worker:xingyu_worker_dev@127.0.0.1:5432/xingyu?sslmode=disable'
go test ./internal/mcp -run TestConversationReadTokenSavingsLive -v -count=1
```

## 边界

- 该数据来自本地 PostgreSQL 合成场景，用于验证过滤逻辑与 token 节省量级，不等同于生产流量分布。
- 估算 token 仅统计返回消息正文，不含 JSON 信封与工具描述开销。

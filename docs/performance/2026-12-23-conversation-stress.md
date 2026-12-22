# 会话并发写入 / 读取 / SSE 广播压测（2026-12-23，Phase 4）

测试对象：`TestConversationStressLive`（`engine/internal/httpapi/conversations_stress_live_test.go`），本地 PostgreSQL 实库，httptest 端到端 HTTP，非生产公网口径。

场景：单群聊会话；10 个并发写协程各写 10 条消息（共 100 条）；写入期间 4 个读协程持续请求最新 50 条；同时通过 `GET /api/v1/events/stream` 订阅 SSE，统计 `conversation.message` 事件送达。

| 场景 | P50 | P95 | P99 | 样本/结果 |
| --- | --- | --- | --- | --- |
| 并发消息写入（10×10） | 35.8ms | 101.0ms | 114.3ms | 100/100 成功 |
| 写负载下并发读取最新 50 条 | 22.6ms | 90.1ms | 132.0ms | 54 次全部 200 |
| SSE 广播送达 | — | — | — | 100/100 事件在 512ms 窗口内送达 |

补充：`events.SSEHub.Subscribe` 的每订阅者缓冲由 32 提升到 128，降低突发广播时慢消费者丢事件概率；客户端仍保留 `connected` 重连补偿兜底。压测后校验最新 100 条消息全部持久化。

复现（本地 PG）：

```powershell
$env:XINGYU_LIVE_DB_TEST='1'
$env:DATABASE_MIGRATOR_URL='postgres://xingyu_migrator:xingyu_dev_pass@127.0.0.1:5432/xingyu?sslmode=disable'
$env:DATABASE_APP_URL='postgres://xingyu_app:xingyu_app_dev@127.0.0.1:5432/xingyu?sslmode=disable'
$env:DATABASE_WORKER_URL='postgres://xingyu_worker:xingyu_worker_dev@127.0.0.1:5432/xingyu?sslmode=disable'
go test ./internal/httpapi -run TestConversationStressLive -count=1 -v -timeout 180s
```

边界：以上为单机本地实库数字，仅用于回归对比；未覆盖多实例广播、慢消费者背压与生产公网 RTT。
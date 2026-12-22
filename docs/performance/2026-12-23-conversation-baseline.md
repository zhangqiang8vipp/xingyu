# 会话性能基线（2026-12-23，Phase 0）

测试对象：`TestConversationPerfLive`（`engine/internal/httpapi/conversations_perf_live_test.go`），本地 PostgreSQL 实库，单会话 10,000 条消息，`n=40`，httptest 端到端 HTTP。

| 场景 | P50 | P95 | P99 |
| --- | --- | --- | --- |
| 会话列表（含未读统计） | 12.6ms | 14.3ms | 14.4ms |
| 最新消息 80 条 | 13.6ms | 15.5ms | 16.1ms |
| 深页消息 80 条（`before` keyset，中间位置） | 13.2ms | 14.3ms | 14.5ms |
| 标记已读后会话列表 | 13.1ms | 13.8ms | 14.2ms |

阈值：消息列表/读取 P95 < 300ms，未读统计 P95 < 500ms，当前基线均远低于阈值。复现命令见计划文档 §14。

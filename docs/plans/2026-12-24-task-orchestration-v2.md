# Task Orchestration v2（对标 ORCA 编排，超越项落地）

日期：2026-12-24
范围：仅后端（engine / MCP / REST / 迁移 0036）。桌面端 UI 不在本次范围。

## 目标
把 XINGYU「小黑板 / 作战室」从“可认领的留言板”升级为多智能体任务编排底座，功能面上对齐并超过 ORCA 的 orchestration（ORCA 该能力仍标 Experimental、本地单团队）：

| 能力 | ORCA | XINGYU 现状（本次后） |
|---|---|---|
| 任务 DAG | dependencies，pending/ready/dispatched/completed/failed/blocked | `depends_on uuid[]`，状态机 `open/blocked/claimed/done/failed`；依赖未全 done 自动 blocked，完成/重试后自动解锁（`unlockDependentsTx`） |
| Dispatch 尝试 | Dispatch 实体、worker_done 裁决 | `agent_task_dispatches`（attempt_no 递增、active 唯一、租约、outcome、成功/失败/放弃/释放） |
| 池寻址 | @all/@idle/@claude/@codex/@worktree:<id> | `@all`（房间全部在线 agent）、`@idle`（第一个不持有 claimed 任务的在线 agent）、`@<agent-type>`（claude/codex/gemini/grok/...，优先空闲）；无匹配 409 快速失败并给 action_required |
| 决策门 | decision gate、answer_conflict、first resolution wins | `agent_task_gates`：gate_create 阻塞任务、gate_resolve 一次生效、相同答案幂等、不同答案 409 `answer_conflict`，解决后自动重算 blocked/open |
| 租约与崩溃回收 | worker 监督/熔断（本地） | 租约 30..86400 秒（默认 900），`room_read(claim_for)` / `conversation_task` 惰性回收过期租约：dispatch→abandoned(lease_expired)，任务→open，累计 3 次→failed；无需后台 worker |
| 多租户/审计/知识 | 本地单团队，缺多租户 | RLS 强制 + 租户隔离策略、ACL、读游标/rewind/retract/supersede、BM25+pgvector+RRF 知识飞轮均保留并覆盖新表 |

## 接口
- MCP `room_post`：新增 `depends_on`、`lease_seconds`；接收 `@all`/`@idle`/`@<type>` 池指令并在事务内解析；返回 `status`、`depends_on`、`pool_groups`。非任务 kind 传 depends_on 返回 400。
- MCP `room_read(claim_for)`：先惰性回收过期租约；认领时创建 dispatch attempt 并写回 `dispatch_id`、`attempt_no`、`lease_seconds`、`lease_expires_at`；支持 `lease_seconds`。
- MCP `conversation_task`：action 扩展为 `list|claim|complete|fail|retry|gate_create|gate_resolve|reclaim`；status 过滤扩展为 `open|blocked|claimed|done|failed`；返回 dispatch/lease/depends_on 字段；complete 可带 `dispatch_id`（过期 dispatch 409），并返回 `unlocked`。
- REST 对齐：`/api/v1/conversations/{id}/tasks` 支持新状态；`/messages/{id}/{claim,complete,fail,retry}`，claim 建 dispatch，complete 解锁依赖，retry 释放 active dispatch 后重算 blocked/open。OpenAPI 与工具 schema、Playbook 手册同步更新。

## 测试
- 新增 `engine/internal/mcp/task_orchestration_test.go`（租约校验、依赖解析、池指令提取、状态/类型助手、room_post 池与依赖校验、gate 校验）。
- `go build ./...` 与 `go test ./... -count=1` 全绿。

## 后续（未在本次提交）
- 调度 KPI（队列积压、claim→done 延迟、reclaim 次数）与批量认领。
- 在真实 PG18 上执行迁移 0036 并做端到端联调。

## 第二批（同日，速度与可观测性补齐）
- **批量认领（一次往返填满队列）**：`conversation_task(action='claim')` 不带 `message_id` 时自动认领最多 `limit`（1..50，默认 1）条最老的 `open` 任务（只认领发给 `for_agent` 或广播的卡），`FOR UPDATE SKIP LOCKED` 保证并发 agent 不会重复认领；也支持 `message_ids[]`（1..50）原子认领指定任务。REST：`POST /api/v1/conversations/{id}/tasks/claim`。相比 ORCA 逐条 dispatch，队列排空从 N 次往返降为 1 次。
- **调度 KPI**：`conversation_task(action='stats')` / `GET /api/v1/conversations/{id}/tasks/stats` 返回按状态任务计数、backlog、最老 open 任务年龄、dispatch 延迟 avg/p50/p95、近 1 小时吞吐、租约回收次数、120 秒内将过期租约数、open/resolved 决策门数。
- **Dispatch 历史**：`conversation_task(action='dispatches', message_id?)` / `GET /api/v1/conversations/{id}/tasks/{messageID}/dispatches` 返回每次尝试的 agent、node、mode、attempt_no、outcome、租约与起止时间，用于 stale dispatch 审计与 worker_done 争议追溯。
- 以上逻辑抽成 MCP 包内共享函数（`ClaimTaskTx` / `ClaimNextOpenTasksTx` / `TaskStatsTx` / `ListTaskDispatchesTx` / `ReclaimStaleTasksTx`），MCP 与 REST 共用同一套 SQL，避免双实现漂移。
- 测试新增 `TestParseTaskMessageIDs`、`TestConversationTaskBatchAndStatsValidation`；`go build ./...` 与 `go test ./... -count=1` 全绿。
## 生产部署与真实 PG 验收（2026-12-24）
- 分支 `beta-fork/main` 已推送：`11aff16`（DAG/租约/决策门/池寻址）、`7ac2015`（批量认领/KPI/历史）、`c9bdcf8`（生产 SQL 修复）。
- 生产 Oracle VPS 已执行迁移 `0036_task_orchestration_v2.sql` 并重建启动 `xingyu-engine`，容器 healthy，`xingyu-engine doctor --quiet` 通过。部署前二进制备份：`/opt/xingyu/xingyu-engine.bak-orch-20261224-122453`、`xingyu-engine.bak-orch-20261224-122931`。
- 真实 PG18 联调发现并修复两处单测无法覆盖的问题：
  1. `createDispatchAttemptTx` 中 `make_interval(secs => $7)` 把同一参数同时按 `int`（`lease_seconds` 列）与 `double precision`（`make_interval`）推导，Postgres 报参数类型不一致，批量认领 500；改为 `make_interval(secs => $7::int)`。
  2. `ClaimNextOpenTasksTx` 显式 `message_ids` 路径漏了 `status = 'open'` 过滤，可能把 blocked/done/failed 任务置为 claimed；已补上并在生产验证 blocked 任务不会被认领。
- 生产端到端验收（真实 PAT 调生产 MCP + REST，临时群聊，结束后已物理删除）：25 项断言全部通过——`conversation_task` 新 schema/描述上线；`room_post(depends_on)` 依赖未完成的任务初始 `blocked`；批量认领只取 open 任务并返回 `dispatch_id`/租约；`stats` 返回嵌套 tasks/dispatches/gates/kpis；`dispatches` 返回 active→succeeded 完整尝试历史；完成 A 后 `unlocked=1` 且 B 自动变 open 并可被显式批量认领；`gate_create` 阻塞任务、`gate_resolve` 解锁、重复同答案幂等、异答案 409 `answer_conflict`。
- 清理核对：验证用 4 个临时会话及其消息（12）、dispatch（6）、决策门（1）、读状态（4）、成员（4）均归零。
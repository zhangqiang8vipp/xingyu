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
## 第三批：Workflow Runs v3（2026-12-24）
- 模板步骤支持编排语义：`Step.DependsOn *[]int`（缺省=线性依赖上一步；显式 `[]`=并行无依赖；索引只能引用更早步骤）、`GateQuestion`（<=500 字）+ `GateOptions`（<=8 项，每项 1..120 字，去重；设置 options 必须给 question）；`NormalizeDefinition` 校验并在归一化 JSON 中保留，`RenderDefinition` 渲染变量时保留依赖与门字段。
- 新迁移 `0038_workflow_runs.sql`：`workflow_runs` 审计表（run 状态 running|succeeded|failed|canceled、total_steps、variables、幂等键唯一部分索引、RLS FORCE + tenant_isolation 策略、授权 xingyu_app/xingyu_worker），另建表达式索引加速按 `metadata->>'workflow_run_id'` 查步骤卡。
- 任务卡复用 `agent_room_messages`（kind=dispatch）：每步一张卡，body 为渲染后的 prompt，depends_on 指向前置步骤卡，metadata 记录 workflow_run_id/模板/步骤索引与标题/可选 gate_id；步骤 agent 支持池指令（@all/@idle/@claude/@codex… 解析为收件人）或静态 handle；带门步骤初始 blocked 并插入 `agent_task_gates` 行。
- MCP：`templates` 工具集新增第 7 个工具 `template_run`（writer），action=`start|get|list|cancel`。start 校验模板可见性与必填变量，支持幂等键（租户内唯一，重复返回既有 run 且 `idempotent=true`），并写 `workflow_template_uses`；get 返回步骤卡、计数与派生状态（done==total→succeeded；failed>0 且无 open/claimed→failed；canceled 粘性）；list 按 (created_at,id) 倒序 keyset 分页（limit 1..50 默认 20）；cancel 仅允许未结束 run，活跃 dispatch 结为 failed(workflow_canceled)、open gate 置 resolved(canceled)、未完成卡置 failed 并写 `workflow_canceled=true`。
- REST：`POST /api/v1/workflow-templates/{id}/runs`（201；幂等重放 200）、`GET /api/v1/workflow-runs/{runID}`、`POST /api/v1/workflow-runs/{runID}/cancel`、`GET /api/v1/conversations/{id}/workflow-runs`；全部受 `conv_tasks` 功能开关约束，OpenAPI 与 Playbook 手册同步更新。
- 测试：新增 `workflowtpl/step_plan_test.go`（依赖/门校验与渲染、变量推断）、`mcp/workflow_templates_test.go`（template_run 参数校验与状态推导）；工具面总数 45→46（templates 6→7）。`go build ./...` 与 `go test ./... -count=1` 全绿。

## Workflow Runs v3 生产部署与真实 PG 验收（2026-12-24）
- 分支 `beta-fork/main` 已推送：`4595ff4`（Workflow Runs v3）、`42ba877`（修复 workflow_runs 幂等 INSERT 的 ON CONFLICT 位置）。
- 生产 Oracle VPS 已重建 engine/migrator 镜像并执行迁移，日志确认应用 `0038_workflow_runs.sql`；重启 `xingyu-engine` 后 `doctor --quiet` 输出 `DOCTOR_OK`，`doctor` 健康检查 `healthy: true`，`workflow_runs` 表存在。
- 真实 PG18 联调发现并修复：幂等 INSERT 的 `ON CONFLICT (...) WHERE ... DO NOTHING` 误拼在 `RETURNING` 之后导致 `syntax error at or near "ON"`，已调整为先 ON CONFLICT 再 RETURNING。
- 生产端到端验收（真实 PAT 调生产 MCP `toolset=templates,rooms` 与 REST，临时私有模板 + 临时群聊，结束后已物理清理）：30 项断言全部 PASS——
  创建 4 步模板（线性默认依赖 + 显式 `depends_on:[]` 并行 + 双前置依赖 `[0,1]` + 第 4 步决策门 `Approve/Reject`）；`template_run start` 初始状态 open/open/blocked/blocked，渲染变量与 gate 创建正确；同幂等键重放返回同一 run 且 `idempotent=true`、会话仍只有 4 张任务卡；缺少变量报错列出 `topic`；REST `GET /workflow-runs/{id}`、`GET /conversations/{id}/workflow-runs` 正常；批量认领只取两张并行卡；依次完成步骤 0/1 后步骤 2 解锁而步骤 3 仍被门阻塞；完成步骤 2 后门未解步骤 3 仍 blocked；`gate_resolve=Approve` 后步骤 3 变 open，认领并完成后 run 派生为 `succeeded`（done=4）；取消已完成 run 返回 409；新建第二个 run 后 REST cancel 返回 `canceled` + `canceled_at`，4 张卡全部 failed，重复 cancel 幂等；`limit=1&before=` 游标分页正确返回两条 run。
- 部署前二进制备份：`/opt/xingyu/xingyu-engine.bak-workflow-<timestamp>`（首次部署与 SQL 修复部署各一份）。临时验证产物已清理：`wf-e2e-%`/`orch-e2e-%` 会话 0、`wf-e2e-tpl-%` 模板 0。

## 第三批：P2 任务编排增强 + ACP 桥接

### 已实现能力
- **长轮询认领（零空转等待）**：MCP `conversation_task(action='claim')` 与 REST `POST /api/v1/conversations/{id}/tasks/claim` 新增 `wait_seconds`（0..25，仅无 `message_id`/`message_ids` 的批量认领可用）。队列为空时服务端在租户事务外每 200ms 重试，直到认领成功或超时；返回 `waited_seconds`，超时带 `timed_out:true`。agent 不再需要按秒轮询空队列。
- **后台租约清扫 + 指数退避**：新增 `engine/internal/mcp/task_sweep.go`（`TaskLeaseSweepInterval=15s`，`Server.SweepTaskLeases`），引擎启动第 6 个后台 goroutine 定时枚举 active tenant 并回收过期租约。`reclaimStaleTasksTx` 改为单条 CTE：过期 dispatch 置 `abandoned`，任务 `retry_count+1`、记录 `last_error=lease_expired`、写 `retry_backoff_seconds`/`retry_after_epoch`；退避梯度 5s → 15s → 60s，达到 `maxTaskRetries` 后 `failed`。自动认领 SQL 过滤 `retry_after_epoch <= now`，手动 `retry` 立即清除退避并生效。
- **优先级 / 截止时间 / 取消**：任务卡 metadata 新增 `priority`（1..5，默认 3，数字越大越优先）与 `due_at`（UTC RFC3339 规范文本）。创建入口：MCP `room_post` 与 REST `POST /conversations/{id}/messages` 支持 `priority`/`due_at`（仅 dispatch/handoff/question）；批量认领按 `priority DESC → due_at ASC（无截止排后）→ created_at ASC` 排序，仍保留 `FOR UPDATE SKIP LOCKED`。MCP `conversation_task` 新增 `action='update'`（改优先级/截止，`due_at=""` 清除）与 `action='cancel'`（释放 active dispatch、关闭 open 决策门、任务置 `failed + canceled=true`；重复取消幂等，已完成返回 409）；REST 对应 `POST /api/v1/conversations/{id}/messages/{messageID}/update|cancel`。任务与消息行返回 `priority`、`due_at`、`overdue`（仅 open/blocked/claimed 且已过期）与 `canceled`。
- **结构化 handoff / usage**：新增 `engine/internal/mcp/task_bundle.go`。`handoff` 支持 `summary`（≤2000）、`notes`（≤4000）、`artifacts[]`（复用房间 artifacts 校验）、`next_steps[]`/`decisions[]`（各≤20 项、每项 1..500 字、去重），不可全空；`usage` 支持 `model`（≤64）、`input_tokens`/`output_tokens`（0..1e12）、`cost_usd`（0..1e6）、`duration_seconds`（0..86400），全空拒绝。MCP `complete` 支持 `handoff + usage`，`fail` 支持 `usage`；REST 单任务 `complete/fail` 同等支持。请求体上限 256KiB（不再走 64KiB compact 限制，避免大交接包被截断）。
- **用量 / 成本统计**：`conversation_task(action='stats')` 与 REST `GET /conversations/{id}/tasks/stats` 新增 `tasks.overdue`、`tasks.priority`（1..5 计数）、`usage` 汇总（input/output/total tokens、cost_usd、duration_seconds、tasks_with_usage、按 agent 分组 by_agent）以及 `kpis.overdue`、`kpis.total_tokens`、`kpis.total_cost_usd`。REST 任务列表额外返回 `retry_count`/`retry_after`。
- **ACP（Agent Client Protocol）桥接**：新增 `engine/internal/mcp/acp_bridge.go` 与 `engine/internal/httpapi/acp.go`，路由 `POST /api/v1/acp`（JSON-RPC 2.0，256KiB，writer profile + `conv_tasks`）。支持 `initialize`（protocolVersion=1、能力声明）、`ping`、`session/new|load`（sessionId 即 conversation_id，默认 agent=`acp`）、`session/prompt`（把 text block 落成普通 dispatch 任务卡，支持 `_meta.priority/due_at/agent`）、`session/cancel`（未知通知 id 返回 202 空体；取消该 session 下 ACP 卡）、`xingyu/tasks/list`。标准错误码 -32700/-32600/-32601/-32602/-32000。
- **认领响应补齐**：MCP/REST claim 返回的任务项统一携带 `priority`、`due_at`、`overdue`、`body`，worker 一次调用即可看到任务内容与调度信息。
- **工具 schema / Playbook / OpenAPI / 测试**：更新 `room_post` 与 `conversation_task` 的 schema 与描述、产品 Playbook、OpenAPI 摘要与路由；新增 `task_bundle_test.go`、`task_action_p2_test.go`。`go test ./... -count=1` 全绿。

### 生产部署与验收
- 无新 SQL 迁移（复用 `0038_workflow_runs.sql`）。本地交叉编译 `linux/arm64` 二进制并部署 Oracle VPS：备份旧二进制 → 替换 `/opt/xingyu/xingyu-engine` → `docker compose build engine` → `up -d --force-recreate engine` → `doctor --quiet` 输出 `DOCTOR_OK`。
- 生产端到端验收（临时群聊 + 真实 PAT，脚本结束后物理清理，`REMAIN_CONV=0`）：41 项断言全部 PASS——chat 拒绝 priority(400)；3 张不同优先级/截止任务卡创建与列表字段；MCP update / REST update / 清空 due_at；批量 claim 顺序与返回字段；MCP complete handoff+usage；REST fail+usage；REST cancel 幂等与已完成 409；MCP cancel；stats token/cost/priority/失败数；MCP 与 REST 长轮询 2s 超时、并发延迟 900ms 发卡唤醒 8s 等待；后台 sweeper 15s 内回收并写入 `retry_backoff=5s`，退避期间 claim=0，6s 后可认领，二次回收退避 15s；ACP initialize/session/new/prompt/tasks/list/claim/complete/cancel/未知方法 -32601/坏 JSON -32700；最终统计 token 与失败计数一致。

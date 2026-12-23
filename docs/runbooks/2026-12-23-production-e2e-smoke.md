# 生产端到端冒烟：Feature Flag 用户级覆盖 + Agent 档案 CRUD（2026-12-23）

范围：在生产环境（`https://zhangwansen.click/api/engine/api/v1`）通过真实 PAT 验证两项此前只在本地 live 测试覆盖的链路。测试数据在验证结束后全部清理，生产库恢复验证前状态。

## 1. 验证前生产状态

通过 SSH 在生产数据库只读查询：

| 项 | 值 |
| --- | --- |
| `feature_flag_overrides` 行数 | 0 |
| `agent_profiles` 中 `handle LIKE 'e2e-%'` 行数 | 0 |
| `agent_profiles` 总行数 | 0 |
| `agent_conversations` 活跃会话数 | 0 |

调用身份：本机 `~/.xingyu/config.json` 中的 PAT（`AuthMethod=pat`，`role=admin`，`Scopes={"*":true}`，actor `01a27ccc-f9ae-7153-b679-050f2055b0b8`）。

## 2. Feature Flag 用户级覆盖（`conv_tasks`）

受 `conv_tasks` 门禁的接口：`GET /api/v1/conversations/{id}/tasks`（`requireFeature` 位于处理函数最前）。使用不存在的会话 UUID `00000000-0000-0000-0000-000000000000` 来区分「功能被关闭」与「会话不存在」。

| # | 请求 | 状态 | 关键响应 |
| --- | --- | --- | --- |
| 1 | `GET /features`（基线） | 200 | 六项均 `true` |
| 2 | `GET /conversations/000…/tasks`（基线） | 404 | `conversation not found` |
| 3 | `PUT /features/conv_tasks` `{"enabled":false,"subject_type":"user","subject_id":"<actor>"}` | 200 | `enabled:false, feature:conv_tasks, subject_type:user` |
| 4 | `GET /features`（覆盖生效） | 200 | `conv_tasks:false`，其余五项仍 `true` |
| 5 | `GET /conversations/000…/tasks`（覆盖生效） | 404 | `feature disabled: conv_tasks` |
| 6 | `DELETE /features/conv_tasks?subject_type=user&subject_id=<actor>` | 200 | `deleted:true` |
| 7 | `GET /features`（还原） | 200 | 六项恢复 `true` |
| 8 | `GET /conversations/000…/tasks`（还原） | 404 | 恢复为 `conversation not found` |

结论：生产上 user 级覆盖优先级高于进程快照、门禁返回 `404 feature disabled: conv_tasks`，删除覆盖后即时回退，符合设计。

## 3. Agent 档案 创建 → 编辑 → 停用

测试 handle：`e2e-smoke-12231352`。

| # | 请求 | 状态 | 关键响应 |
| --- | --- | --- | --- |
| 1 | `POST /agents` `{"handle":"e2e-smoke-12231352","display_name":"E2E 冒烟","runtime_kind":"cli","visibility":"private"}` | 201 | `id=01a2a175-bac7-733d-b86c-ed00d5b382d9`，`status=active`，`scope=mine` |
| 2 | `GET /agents?scope=mine` | 200 | `counts.mine=1 / org=17`，包含该档案且 `owner_principal_id` 为本人 |
| 3 | `PATCH /agents/e2e-smoke-12231352` `{"display_name":"E2E 冒烟 v2","visibility":"workspace"}` | 200 | `display_name="E2E 冒烟 v2"`，`visibility=workspace` |
| 4 | `GET /agents?scope=org` | 200 | `counts.mine=1 / org=17`；本人拥有的档案按 `listAgents` 语义归 `mine`，不出现在 `org` 列表（设计如此，非缺陷） |
| 5 | `DELETE /agents/e2e-smoke-12231352` | 200 | `{"ok":true,"handle":"e2e-smoke-12231352","status":"disabled"}` |
| 6 | `GET /agents?scope=mine` | 200 | `counts.mine=0 / org=17`，`data=[]` |
| 7 | `GET /agents?scope=all` | 200 | 仅 `org=17`，被停用档案不再出现在名册 |

结论：生产 Agent 档案创建、修改（显示名/可见范围）、停用、停用后从名册消失均符合预期。

## 4. 清理与复核

验证结束在生产库执行（按租户 + handle + `status='disabled'` 精确匹配）：

```sql
DELETE FROM agent_profiles
WHERE tenant_id = '01a27ccc-f9ae-7150-90f7-2e0997e6a521'
  AND handle = 'e2e-smoke-12231352' AND status = 'disabled';
```

复核结果：`DELETE 1`；`e2e_agents_left=0`、`overrides_left=0`、`agents_total=0`，与验证前一致。生产 API 的 `/features` 保持六项 `true`。

## 5. 复现方式

使用本机 PAT 经站点代理调用 REST（脚本不落库，放在 `$env:TEMP\xy-prod-e2e-smoke.ps1`）：

1. `GET /features` → `PUT /features/conv_tasks`（user 级 false）→ `GET /features` 与 `/conversations/<不存在 id>/tasks` → `DELETE` 覆盖 → 复查。
2. `POST /agents` → `GET ?scope=mine` → `PATCH` → `DELETE` → `GET ?scope=mine`。
3. 结束务必删除被停用的测试档案并确认 `feature_flag_overrides` 无残留。

## 6. 意义

关闭 Phase 4 清单中「Feature Flag 按租户/用户覆盖未在生产端到端验证」与「生产 Agent 档案创建/编辑/停用未实测」两项遗留验收；本地 `TestConversationLoopLive` 仍是主回归，本次为生产同口径冒烟。
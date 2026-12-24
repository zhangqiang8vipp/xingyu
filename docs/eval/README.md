# XINGYU 检索评测集

`docs/eval/retrieval-eval.json` 是线上 MCP `knowledge_search` 的回归评测集。每个用例检查 Top1 的 `document_id` 必须命中可接受集合，并且 `ast_path` 包含指定锚点。

## 运行

在仓库根目录执行：

```powershell
$env:XINGYU_TOKEN = "你的 PAT"
cd engine
go run ./cmd/xingyu-eval -cases ..\docs\eval\retrieval-eval.json -url https://mcp.zhangwansen.click/mcp -json-out eval-report.json
```

如果本机走代理，请先设置 `HTTPS_PROXY` / `HTTP_PROXY`。也可以使用 `-header-file` 读取 curl 风格请求头文件里的 `Authorization`，避免把 PAT 放进命令行。

## 当前用例

- 8 条历史检索基线（卫健委告警、证书续期、录像回放、报警推送、ParadeDB 502、GameViewer 逆向、xingyu 部署端口等）。
- 2 条来自线上 `rag_query_logs` 的真实问题（个人密码账号、服务密钥与接入凭证总表）。
- `xingyu 引擎 部署 端口` 存在同分文档（周报与正式规范都包含同一条 RULE），当前允许两个文档 ID，避免分页顺序造成假失败。

## 2026-12-24 校准

- 线上复跑发现 `alarm_push_config` 失败：原验收文档指向 TrustMore《辅警无 6443 页面环境授权操作》，与“报警推送怎么配置”无关，属于历史用例标注错误。
- 已将验收文档校准为丰台卫健委《视频安防平台运维与交接手册（综合版）》的“六、通用原理与排障 > 5. 边缘模拟告警接口（验证全链路）”章节，校准后线上复跑 10/10 通过。

## 2026-12-22 首轮日志观察

- `mcp_activity_logs` 在 2026-12-16 至 12-22 共 394,477 行，但几乎全部是 `POST / mcp.rpc / 200`，平均 0.7ms、p95 1ms。原因是旧实现把 HTTP method 当 method、把 `mcp.rpc` 硬编码成 tool_name，无法看出真实工具调用。本次已改为记录 JSON-RPC method（如 `tools/list`、`tools/call`）和真实 tool_name（如 `knowledge_search`），并改为异步落库避免拖慢响应。
- `rag_query_logs` 原先只有 8 条真实查询（含 2026-12-22 08:07 的一条 miss：`Navicat`），其余查询以 `密码`、`服务密钥与接入凭证总表`、`个人密码账号在哪呢？` 为主，全部命中。`Navicat` 无命中说明知识库暂缺该主题内容，属于后续可补录项。
- 评测集首轮线上回放：10/10 通过。10 条用例在 `rag_query_logs` 中记录的服务端检索耗时为 44～92ms，Top1 均符合预期。
- `xingyu 引擎 部署 端口` 的周报与正式规范存在同分情况，分页顺序可能互换，因此评测集接受两个文档 ID；后续若需要强制唯一 Top1，应单独增加稳定 tie-break 规则，而不是让评测假失败。

## 真实日志采集说明

- MCP `knowledge_search` 现在会异步写入 `rag_query_logs`（E2EE 私钥查询不落库），记录 query、strategy、hit_count、top_score、latency_ms、is_miss。
- `mcp_activity_logs` 现在记录真实 JSON-RPC method 和 `tools/call` 的 tool_name，不再统一写成 `mcp.rpc`。
- 常用查询：

```sql
SELECT query_text, strategy_used, hit_count, round(top_score::numeric, 4), latency_ms, is_miss, created_at
FROM rag_query_logs ORDER BY created_at DESC LIMIT 50;

SELECT method, tool_name, status_code, count(*) AS calls,
       round(avg(duration_ms)::numeric, 1) AS avg_ms,
       percentile_disc(0.95) WITHIN GROUP (ORDER BY duration_ms) AS p95_ms
FROM mcp_activity_logs
WHERE created_at > now() - interval '7 days'
GROUP BY 1, 2, 3 ORDER BY calls DESC;
```
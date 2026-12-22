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
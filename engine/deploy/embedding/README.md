# 本地 embedding sidecar

为目标部署提供 OpenAI 兼容的本地 `/v1/embeddings` 接口，把查询向量计算从外部 API（实测 200-500ms）搬到 compose 内网（实测单查询 6-30ms）。

- 默认模型：`BAAI/bge-small-zh-v1.5`（512 维，CPU/ONNX，模型已打进镜像，启动不需要联网）
- 接口：`GET /healthz`、`POST /v1/embeddings`
- 查询请求由引擎附带 `X-Xingyu-Embedding-Role: query`，sidecar 对该角色应用模型对应的查询前缀
- 文档侧按 `batch_size=8` 分批推理，避免 2 核 ARM 机器上大 batch 注意力膨胀

## 配置

`docker-compose.oracle.yml` 默认启用本服务；如需切换模型，在 `.env.prod` 设置：

```
LOCAL_EMBEDDING_MODEL=BAAI/bge-small-zh-v1.5
LOCAL_EMBEDDING_DIM=512
```

`embedding` 与 `engine` 会共用这两个变量（模型与维度必须匹配）。切换模型后需要执行一次全量重建：

```bash
docker compose -f docker-compose.oracle.yml --env-file .env.prod build embedding engine
docker compose -f docker-compose.oracle.yml --env-file .env.prod up -d --no-deps embedding engine
docker exec xingyu-engine /usr/local/bin/xingyu-engine reindex --tenant <tenant_uuid>
```

旧的 OpenAI 配置仍可从 `.env.prod` 读回：把 `docker-compose.oracle.yml` 中 engine 的 `EMBEDDING_*` 四项改回 `${EMBEDDING_BASE_URL:-}` 等即可，无需重新构建镜像。
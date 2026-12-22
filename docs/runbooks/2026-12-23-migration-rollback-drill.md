# 迁移回滚演练与发布检查（2026-12-23）

## 范围

以会话功能最近的迁移 `0021_conversation_soft_delete.sql` 为样本，在本地临时库 `xingyu_drill` 演练「备份 → 恢复 → 回滚 → 再迁移」，不触碰生产数据。

## 演练步骤（已在本地执行）

1. 备份本地 `xingyu` 库：
   `docker exec xingyu-paradedb pg_dump -U xingyu_migrator -d xingyu -Fc -f /tmp/xingyu-drill.dump`
2. 建临时库并恢复：`CREATE DATABASE xingyu_drill OWNER xingyu_migrator`，`pg_restore -U xingyu_migrator -d xingyu_drill --no-owner /tmp/xingyu-drill.dump`。
   恢复后 `schema_migrations` 共 21 条（截至 `0021`）。
3. 按 `0021` 头部注释回滚：
   ```sql
   DROP INDEX IF EXISTS idx_agent_conversations_active;
   ALTER TABLE agent_conversations DROP COLUMN IF EXISTS deleted_at;
   DELETE FROM schema_migrations WHERE version = '0021_conversation_soft_delete.sql';
   ```
   校验：`schema_migrations` 中 `0021` 为 0 条，`deleted_at` 列不存在。
4. 再迁移（`DATABASE_*_URL` 指向 `xingyu_drill`）：
   `go run ./cmd/xingyu-engine migrate`
   输出 `applied migration 0021_conversation_soft_delete.sql` 与 `migrations completed successfully`。
5. 校验：`schema_migrations` 中 `0021` 恢复为 1 条，`deleted_at` 列与 `idx_agent_conversations_active` 索引均存在。
6. 清理：删除临时库 `xingyu_drill` 与容器内 `/tmp/xingyu-drill.dump`。

## 生产发布前检查清单

- 生产 `schema_migrations` 最新三条：`0021_conversation_soft_delete.sql`、`0020_conversation_message_search.sql`、`0019_conversation_messages.sql`（已核对）。
- 发布引擎前先 `pg_dump` 备份到 `/opt/xingyu/backups/`；迁移由 `xingyu-migrator` 执行，日志确认 `applied migration` 与 `migrations completed successfully`。
- 回滚顺序：先回退引擎镜像/二进制（保留 `.bak-*` 备份），再按迁移文件头部的 Rollback 注释处理 schema，并删除对应 `schema_migrations` 记录，最后重启容器并核对 `docker ps` 为 healthy。
- 涉及删除列的回滚会丢失该列数据（如 `0021.deleted_at`），仅在确认不需要软删除审计状态时执行；优先用 feature flag 关闭入口，而不是回滚 schema。
-- 0030_webhook_deliveries_index.sql
-- Supports keyset pagination of a webhook's delivery history ordered by (delivered_at DESC, id DESC).
-- Rollback:
--   DROP INDEX IF EXISTS idx_webhook_deliveries_webhook;

CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_webhook
    ON webhook_deliveries (tenant_id, webhook_id, delivered_at DESC, id DESC);
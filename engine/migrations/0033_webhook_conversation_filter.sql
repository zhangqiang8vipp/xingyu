-- 0033_webhook_conversation_filter.sql
-- Optional per-conversation filter for outbound webhooks: when conversation_ids is non-empty,
-- the webhook only receives events whose aggregate_id is one of those conversation ids.
-- Empty array (default) keeps the previous behaviour: every subscribed event is delivered.
-- Rollback:
--   ALTER TABLE webhooks DROP COLUMN IF EXISTS conversation_ids;

ALTER TABLE webhooks
    ADD COLUMN IF NOT EXISTS conversation_ids UUID[] NOT NULL DEFAULT '{}';
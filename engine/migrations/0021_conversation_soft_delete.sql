-- 0021: soft delete for conversations.
-- Deleting a conversation hides it from lists/search and rejects further reads or posts,
-- while retaining messages for audit. Rollback:
--   DROP INDEX IF EXISTS idx_agent_conversations_active;
--   ALTER TABLE agent_conversations DROP COLUMN IF EXISTS deleted_at;

ALTER TABLE agent_conversations
    ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_agent_conversations_active
    ON agent_conversations (tenant_id, updated_at DESC, id DESC)
    WHERE deleted_at IS NULL;
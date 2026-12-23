-- 0031_conversation_member_prefs.sql
-- Per-member conversation preferences: pinned (置顶) and notify_muted (免打扰).
-- pinned_at records when the member pinned the conversation and clears on unpin.
-- Rollback: ALTER TABLE agent_conversation_members DROP COLUMN IF EXISTS pinned, DROP COLUMN IF EXISTS pinned_at, DROP COLUMN IF EXISTS notify_muted;

ALTER TABLE agent_conversation_members
    ADD COLUMN IF NOT EXISTS pinned BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS pinned_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS notify_muted BOOLEAN NOT NULL DEFAULT FALSE;
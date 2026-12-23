-- 0023_conversation_member_roles.sql
-- Extend group member roles to support admin and readonly members.

ALTER TABLE agent_conversation_members
    DROP CONSTRAINT IF EXISTS agent_conversation_members_role_check;
ALTER TABLE agent_conversation_members
    ADD CONSTRAINT agent_conversation_members_role_check
    CHECK (role IN ('owner', 'admin', 'member', 'readonly'));
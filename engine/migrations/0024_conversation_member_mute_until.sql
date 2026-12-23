ALTER TABLE agent_conversation_members ADD COLUMN IF NOT EXISTS muted_until TIMESTAMPTZ;

-- Trigram indexes back conversation message search (ILIKE '%term%') for both
-- per-conversation and cross-conversation queries without full table scans.
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE INDEX IF NOT EXISTS idx_agent_room_messages_body_trgm
  ON agent_room_messages USING GIN (body gin_trgm_ops);

CREATE INDEX IF NOT EXISTS idx_agent_room_messages_conversation_created
  ON agent_room_messages (tenant_id, conversation_id, created_at DESC, id DESC);
-- 0019_conversation_messages.sql
-- Conversation-scoped chat: every DM/group conversation gets its own room key so
-- messages, read cursors and room_read(for_agent) work on conversations unchanged.
-- Adds the neutral 'chat' message kind and keyset indexes for conversation timelines.

UPDATE agent_conversations SET room = id::text WHERE room IS NULL;

ALTER TABLE agent_room_messages DROP CONSTRAINT IF EXISTS agent_room_messages_kind_check;
ALTER TABLE agent_room_messages ADD CONSTRAINT agent_room_messages_kind_check
  CHECK (kind IN ('handoff', 'decision', 'question', 'status', 'review', 'dispatch', 'result', 'checkpoint', 'chat'));

CREATE INDEX IF NOT EXISTS idx_agent_conv_members_conv
  ON agent_conversation_members (tenant_id, conversation_id) WHERE left_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_agent_room_msg_room_created_id
  ON agent_room_messages (tenant_id, room, created_at DESC, id DESC);
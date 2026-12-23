-- 0029_message_client_msg_id.sql
-- Idempotent message send: an optional client-supplied idempotency key (client_msg_id)
-- stored on agent_room_messages. A retried send with the same key in the same room
-- returns the original message instead of creating a duplicate.
-- Rollback:
--   DROP INDEX IF EXISTS agent_room_messages_client_msg_uidx;
--   ALTER TABLE agent_room_messages DROP COLUMN IF EXISTS client_msg_id;

ALTER TABLE agent_room_messages
    ADD COLUMN IF NOT EXISTS client_msg_id TEXT;

CREATE UNIQUE INDEX IF NOT EXISTS agent_room_messages_client_msg_uidx
    ON agent_room_messages (tenant_id, room, client_msg_id)
    WHERE client_msg_id IS NOT NULL AND client_msg_id <> '';
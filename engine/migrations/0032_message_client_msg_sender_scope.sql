-- 0032_message_client_msg_sender_scope.sql
-- Scope the client_msg_id idempotency key per sender (from_agent + actor_id) instead of per room,
-- so two different senders in the same room can reuse the same client_msg_id independently
-- (previously the second sender silently received the first sender's message as a duplicate).
-- The new key is strictly finer than the old (tenant_id, room, client_msg_id) key, so the new
-- index cannot conflict on existing rows.
-- Rollback:
--   DROP INDEX IF EXISTS agent_room_messages_client_msg_sender_uidx;
--   CREATE UNIQUE INDEX IF NOT EXISTS agent_room_messages_client_msg_uidx
--       ON agent_room_messages (tenant_id, room, client_msg_id)
--       WHERE client_msg_id IS NOT NULL AND client_msg_id <> '';

DROP INDEX IF EXISTS agent_room_messages_client_msg_uidx;

CREATE UNIQUE INDEX IF NOT EXISTS agent_room_messages_client_msg_sender_uidx
    ON agent_room_messages (
        tenant_id,
        room,
        COALESCE(from_agent, ''),
        COALESCE(actor_id, '00000000-0000-0000-0000-000000000000'::uuid),
        client_msg_id
    )
    WHERE client_msg_id IS NOT NULL AND client_msg_id <> '';
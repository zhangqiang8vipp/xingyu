-- 0017_room_multi_recipients.sql
-- Explicit multi-recipient addressing for War Room messages. `to_agent` stays
-- as the display/compat string; `to_agents` is the canonical recipient array.
-- Broadcast remains to_agent = '' with an empty array.

ALTER TABLE agent_room_messages
    ADD COLUMN IF NOT EXISTS to_agents TEXT[] NOT NULL DEFAULT '{}';

UPDATE agent_room_messages
SET to_agents = ARRAY[to_agent]
WHERE to_agent <> '' AND cardinality(to_agents) = 0;

CREATE INDEX IF NOT EXISTS idx_agent_room_msg_to_agents
    ON agent_room_messages USING GIN (to_agents);
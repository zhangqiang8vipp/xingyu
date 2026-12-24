-- 0037_war_room_enhancements.sql
-- War Room Phase 1 enhancements:
-- 1) Room lifecycle state (active | closed | archived) for patrol auto-exit.
-- 2) Allow 'close' message kind in agent_room_messages.
-- 3) Message resolution link (resolves_id) for open blocker closure.
-- 4) Structured delivery artifacts JSONB array on messages.
-- 5) Backfill legacy comma/whitespace-packed to_agents entries into normalized lowercase arrays.

CREATE TABLE IF NOT EXISTS agent_room_state (
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    room            TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'closed', 'archived')),
    closed_by       TEXT NOT NULL DEFAULT '',
    close_reason    TEXT NOT NULL DEFAULT '',
    closed_at       TIMESTAMPTZ,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, room)
);
CREATE INDEX IF NOT EXISTS idx_agent_room_state_status
    ON agent_room_state (tenant_id, status, updated_at DESC);

GRANT SELECT, INSERT, UPDATE, DELETE ON agent_room_state TO xingyu_app, xingyu_worker;

DO $$
BEGIN
  ALTER TABLE agent_room_state OWNER TO xingyu_owner;
  ALTER TABLE agent_room_state ENABLE ROW LEVEL SECURITY;
  ALTER TABLE agent_room_state FORCE ROW LEVEL SECURITY;
  DROP POLICY IF EXISTS tenant_isolation_agent_room_state ON agent_room_state;
  CREATE POLICY tenant_isolation_agent_room_state ON agent_room_state TO xingyu_app, xingyu_worker
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
END $$;

ALTER TABLE agent_room_messages DROP CONSTRAINT IF EXISTS agent_room_messages_kind_check;
ALTER TABLE agent_room_messages ADD CONSTRAINT agent_room_messages_kind_check
    CHECK (kind IN ('handoff', 'decision', 'question', 'status', 'review', 'dispatch', 'result', 'checkpoint', 'chat', 'close'));

ALTER TABLE agent_room_messages
    ADD COLUMN IF NOT EXISTS resolves_id UUID REFERENCES agent_room_messages(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_agent_room_msg_resolves
    ON agent_room_messages (tenant_id, room, resolves_id)
    WHERE resolves_id IS NOT NULL;

ALTER TABLE agent_room_messages
    ADD COLUMN IF NOT EXISTS artifacts JSONB NOT NULL DEFAULT '[]'::jsonb;

-- Backfill legacy packed recipient strings (e.g. ARRAY['agy-app, workbuddy-app']) into canonical lowercase arrays.
WITH dirty AS (
    SELECT m.id,
           ARRAY(
               SELECT elem
               FROM (
                   SELECT DISTINCT ON (tok) tok AS elem, ord
                   FROM (
                       SELECT LOWER(LTRIM(BTRIM(part), '@')) AS tok, raw.ord * 1000 + p.ord AS ord
                       FROM unnest(m.to_agents) WITH ORDINALITY AS raw(val, ord),
                            regexp_split_to_table(raw.val, '[,，\s]+') WITH ORDINALITY AS p(part, ord)
                   ) split_tokens
                   WHERE tok <> ''
                   ORDER BY tok, ord
               ) dedup
               ORDER BY ord
           ) AS normalized
    FROM agent_room_messages m
    WHERE EXISTS (
        SELECT 1 FROM unnest(m.to_agents) elem
        WHERE elem ~ '[,，\s]' OR elem <> LOWER(LTRIM(BTRIM(elem), '@'))
    )
)
UPDATE agent_room_messages m
SET to_agents = d.normalized,
    to_agent = array_to_string(d.normalized, ',')
FROM dirty d
WHERE m.id = d.id;

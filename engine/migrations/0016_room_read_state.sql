-- 0016_room_read_state.sql
-- Per-reader read cursors for War Room messages: lets agents and humans resume
-- from the last message they actually processed instead of re-reading the tail.

CREATE TABLE IF NOT EXISTS agent_room_read_state (
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    room            TEXT NOT NULL,
    reader          TEXT NOT NULL,
    last_read_at    TIMESTAMPTZ NOT NULL,
    last_read_id    UUID,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, room, reader)
);
CREATE INDEX IF NOT EXISTS idx_room_read_state_reader
    ON agent_room_read_state (tenant_id, reader, updated_at DESC);

GRANT SELECT, INSERT, UPDATE, DELETE ON agent_room_read_state TO xingyu_app, xingyu_worker;

DO $$
BEGIN
  ALTER TABLE agent_room_read_state OWNER TO xingyu_owner;
  ALTER TABLE agent_room_read_state ENABLE ROW LEVEL SECURITY;
  ALTER TABLE agent_room_read_state FORCE ROW LEVEL SECURITY;
  DROP POLICY IF EXISTS tenant_isolation_agent_room_read_state ON agent_room_read_state;
  CREATE POLICY tenant_isolation_agent_room_read_state ON agent_room_read_state TO xingyu_app, xingyu_worker
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
END $$;
-- 0015_room_people.sql
-- Humans in the War Room: bind a room to an existing workspace/project, track human presence,
-- and allow dispatch/hand-off messages to be assigned to a human principal.

CREATE TABLE IF NOT EXISTS agent_room_projects (
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    room            TEXT NOT NULL,
    workspace_id    UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    created_by      UUID REFERENCES principals(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, room)
);
CREATE INDEX IF NOT EXISTS idx_room_projects_workspace ON agent_room_projects (tenant_id, workspace_id);

CREATE TABLE IF NOT EXISTS agent_room_presence (
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    principal_id    UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    room            TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'online' CHECK (status IN ('online', 'away')),
    last_seen_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, principal_id)
);
CREATE INDEX IF NOT EXISTS idx_room_presence_seen ON agent_room_presence (tenant_id, last_seen_at DESC);

ALTER TABLE agent_room_messages
  ADD COLUMN IF NOT EXISTS assignee_principal_id UUID REFERENCES principals(id);

CREATE INDEX IF NOT EXISTS idx_room_msg_assignee
  ON agent_room_messages (tenant_id, assignee_principal_id, status, created_at DESC)
  WHERE assignee_principal_id IS NOT NULL;

GRANT SELECT, INSERT, UPDATE, DELETE ON agent_room_projects, agent_room_presence TO xingyu_app, xingyu_worker;

DO $$
DECLARE
  tbl TEXT;
  room_tables TEXT[] := ARRAY['agent_room_projects', 'agent_room_presence'];
BEGIN
  FOREACH tbl IN ARRAY room_tables LOOP
    EXECUTE format('ALTER TABLE %I OWNER TO xingyu_owner', tbl);
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', tbl);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', tbl);
    EXECUTE format('DROP POLICY IF EXISTS tenant_isolation_%I ON %I', tbl, tbl);
    EXECUTE format(
      'CREATE POLICY tenant_isolation_%I ON %I TO xingyu_app, xingyu_worker ' ||
      'USING (tenant_id = NULLIF(current_setting(''app.current_tenant_id'', true), '''')::uuid) ' ||
      'WITH CHECK (tenant_id = NULLIF(current_setting(''app.current_tenant_id'', true), '''')::uuid)',
      tbl, tbl
    );
  END LOOP;
END $$;
-- 0018_agent_conversations.sql
-- Unified Agent Workspace model: agent profiles, DM/group/room conversations,
-- membership and conversation-scoped message metadata.

CREATE TABLE IF NOT EXISTS agent_profiles (
    id                  UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           UUID NOT NULL REFERENCES tenants(id),
    handle              TEXT NOT NULL,
    display_name        TEXT NOT NULL,
    avatar_url          TEXT NOT NULL DEFAULT '',
    runtime_kind        TEXT NOT NULL DEFAULT 'cli' CHECK (runtime_kind IN ('cli', 'remote', 'relay')),
    capabilities        JSONB NOT NULL DEFAULT '{}'::jsonb,
    owner_principal_id  UUID REFERENCES principals(id) ON DELETE SET NULL,
    visibility          TEXT NOT NULL DEFAULT 'workspace' CHECK (visibility IN ('private', 'workspace')),
    status              TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_agent_profiles_handle
    ON agent_profiles (tenant_id, LOWER(handle));
CREATE INDEX IF NOT EXISTS idx_agent_profiles_status
    ON agent_profiles (tenant_id, status, display_name);

CREATE TABLE IF NOT EXISTS agent_conversations (
    id          UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id   UUID NOT NULL REFERENCES tenants(id),
    kind        TEXT NOT NULL CHECK (kind IN ('dm', 'group', 'room')),
    room        TEXT,
    dm_key      TEXT,
    project_id  UUID,
    title       TEXT NOT NULL DEFAULT '',
    created_by  UUID REFERENCES principals(id) ON DELETE SET NULL,
    metadata    JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_agent_conversations_room
    ON agent_conversations (tenant_id, room) WHERE room IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uq_agent_conversations_dm
    ON agent_conversations (tenant_id, dm_key) WHERE dm_key IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_agent_conversations_recent
    ON agent_conversations (tenant_id, updated_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS agent_conversation_members (
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    conversation_id UUID NOT NULL REFERENCES agent_conversations(id) ON DELETE CASCADE,
    member_type     TEXT NOT NULL CHECK (member_type IN ('human', 'agent')),
    member_id       TEXT NOT NULL,
    role            TEXT NOT NULL DEFAULT 'member' CHECK (role IN ('owner', 'member')),
    muted           BOOLEAN NOT NULL DEFAULT FALSE,
    joined_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    left_at         TIMESTAMPTZ,
    PRIMARY KEY (conversation_id, member_type, member_id)
);
CREATE INDEX IF NOT EXISTS idx_agent_conv_members_member
    ON agent_conversation_members (tenant_id, member_type, member_id) WHERE left_at IS NULL;

ALTER TABLE agent_room_messages
    ADD COLUMN IF NOT EXISTS conversation_id UUID REFERENCES agent_conversations(id) ON DELETE SET NULL;
ALTER TABLE agent_room_messages
    ADD COLUMN IF NOT EXISTS mentions TEXT[] NOT NULL DEFAULT '{}';

CREATE INDEX IF NOT EXISTS idx_agent_room_msg_conversation
    ON agent_room_messages (tenant_id, conversation_id, created_at DESC, id DESC)
    WHERE conversation_id IS NOT NULL;

GRANT SELECT, INSERT, UPDATE, DELETE ON agent_profiles, agent_conversations, agent_conversation_members TO xingyu_app, xingyu_worker;

DO $$
DECLARE
  tbl TEXT;
  ws_tables TEXT[] := ARRAY['agent_profiles', 'agent_conversations', 'agent_conversation_members'];
BEGIN
  FOREACH tbl IN ARRAY ws_tables LOOP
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
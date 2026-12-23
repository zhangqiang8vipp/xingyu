-- 0026_conversation_events.sql
-- Group management audit log (Phase 2 group governance).

CREATE TABLE IF NOT EXISTS agent_conversation_events (
    id              UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    conversation_id UUID NOT NULL REFERENCES agent_conversations(id) ON DELETE CASCADE,
    actor_type      TEXT NOT NULL DEFAULT 'human',
    actor_id        TEXT NOT NULL,
    action          TEXT NOT NULL,
    target_type     TEXT NOT NULL DEFAULT '',
    target_id       TEXT NOT NULL DEFAULT '',
    detail          JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_agent_conv_events_conv
    ON agent_conversation_events (tenant_id, conversation_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_agent_conv_events_action
    ON agent_conversation_events (tenant_id, conversation_id, action);

ALTER TABLE agent_conversation_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_conversation_events FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation_agent_conversation_events ON agent_conversation_events;
CREATE POLICY tenant_isolation_agent_conversation_events ON agent_conversation_events TO xingyu_app, xingyu_worker
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON agent_conversation_events TO xingyu_app, xingyu_worker;
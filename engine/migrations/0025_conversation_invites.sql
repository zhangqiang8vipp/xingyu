-- 0025_conversation_invites.sql
-- Group invite links and join requests (Phase 2 group governance).

CREATE TABLE IF NOT EXISTS agent_conversation_invites (
    id                UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id         UUID NOT NULL REFERENCES tenants(id),
    conversation_id   UUID NOT NULL REFERENCES agent_conversations(id) ON DELETE CASCADE,
    token             TEXT NOT NULL UNIQUE,
    created_by        UUID REFERENCES principals(id) ON DELETE SET NULL,
    requires_approval BOOLEAN NOT NULL DEFAULT FALSE,
    expires_at        TIMESTAMPTZ,
    max_uses          INT NOT NULL DEFAULT 0 CHECK (max_uses >= 0),
    uses              INT NOT NULL DEFAULT 0 CHECK (uses >= 0),
    revoked_at        TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_agent_conv_invites_conv
    ON agent_conversation_invites (tenant_id, conversation_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_conv_invites_token
    ON agent_conversation_invites (token);

CREATE TABLE IF NOT EXISTS agent_conversation_join_requests (
    id              UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    conversation_id UUID NOT NULL REFERENCES agent_conversations(id) ON DELETE CASCADE,
    user_id         UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    invite_id       UUID REFERENCES agent_conversation_invites(id) ON DELETE SET NULL,
    status          TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    decided_by      UUID REFERENCES principals(id) ON DELETE SET NULL,
    decided_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_agent_conv_join_requests_pending
    ON agent_conversation_join_requests (conversation_id, user_id) WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS idx_agent_conv_join_requests_conv
    ON agent_conversation_join_requests (tenant_id, conversation_id, status, created_at DESC);

ALTER TABLE agent_conversation_invites ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_conversation_invites FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation_agent_conversation_invites ON agent_conversation_invites;
CREATE POLICY tenant_isolation_agent_conversation_invites ON agent_conversation_invites TO xingyu_app, xingyu_worker
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON agent_conversation_invites TO xingyu_app, xingyu_worker;

ALTER TABLE agent_conversation_join_requests ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_conversation_join_requests FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation_agent_conversation_join_requests ON agent_conversation_join_requests;
CREATE POLICY tenant_isolation_agent_conversation_join_requests ON agent_conversation_join_requests TO xingyu_app, xingyu_worker
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON agent_conversation_join_requests TO xingyu_app, xingyu_worker;
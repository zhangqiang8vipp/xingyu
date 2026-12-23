-- 0028_tenant_members.sql
-- V5: fine-grained multi-tenant membership roles. tenant_members stores an explicit
-- per-tenant role override (owner / admin / member / readonly) for a human principal.
-- When an active override exists it takes precedence over the implicit role derived from
-- principal_credentials (personal tenant owner), acl_grants and organization_members;
-- a suspended override blocks the principal from the tenant entirely.
-- Rollback:
--   DROP TABLE IF EXISTS tenant_members;

CREATE TABLE IF NOT EXISTS tenant_members (
    id           UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    principal_id UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    role         TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'member', 'readonly')),
    status       TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    invited_by   UUID REFERENCES principals(id) ON DELETE SET NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, principal_id)
);
CREATE INDEX IF NOT EXISTS idx_tenant_members_tenant_role
    ON tenant_members (tenant_id, role, status);
CREATE INDEX IF NOT EXISTS idx_tenant_members_principal
    ON tenant_members (principal_id, status);

ALTER TABLE tenant_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_members FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation_tenant_members ON tenant_members;
CREATE POLICY tenant_isolation_tenant_members ON tenant_members TO xingyu_app, xingyu_worker
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON tenant_members TO xingyu_app, xingyu_worker;
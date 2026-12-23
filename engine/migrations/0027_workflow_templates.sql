-- 0027_workflow_templates.sql
-- V5: tenant template & workflow marketplace (built-in official templates live in code;
-- tenant members publish org/private templates and record apply usage).
-- Rollback:
--   DROP TABLE IF EXISTS workflow_template_uses;
--   DROP TABLE IF EXISTS workflow_templates;

CREATE TABLE IF NOT EXISTS workflow_templates (
    id           UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id    UUID NOT NULL REFERENCES tenants(id),
    owner_id     UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    category     TEXT NOT NULL DEFAULT 'general',
    icon         TEXT NOT NULL DEFAULT '',
    tags         TEXT[] NOT NULL DEFAULT '{}',
    definition   JSONB NOT NULL,
    visibility   TEXT NOT NULL DEFAULT 'org' CHECK (visibility IN ('org', 'private')),
    status       TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_workflow_templates_tenant
    ON workflow_templates (tenant_id, status, category, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_workflow_templates_owner
    ON workflow_templates (tenant_id, owner_id, updated_at DESC);

ALTER TABLE workflow_templates ENABLE ROW LEVEL SECURITY;
ALTER TABLE workflow_templates FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation_workflow_templates ON workflow_templates;
CREATE POLICY tenant_isolation_workflow_templates ON workflow_templates TO xingyu_app, xingyu_worker
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON workflow_templates TO xingyu_app, xingyu_worker;

-- One row per successful template apply. template_id is either a built-in key
-- ("builtin:<slug>") or the UUID string of a tenant workflow_templates row.
CREATE TABLE IF NOT EXISTS workflow_template_uses (
    id              UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    template_id     TEXT NOT NULL,
    used_by         UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    conversation_id UUID REFERENCES agent_conversations(id) ON DELETE SET NULL,
    variables       JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_workflow_template_uses_template
    ON workflow_template_uses (tenant_id, template_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_workflow_template_uses_user
    ON workflow_template_uses (tenant_id, used_by, created_at DESC);

ALTER TABLE workflow_template_uses ENABLE ROW LEVEL SECURITY;
ALTER TABLE workflow_template_uses FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation_workflow_template_uses ON workflow_template_uses;
CREATE POLICY tenant_isolation_workflow_template_uses ON workflow_template_uses TO xingyu_app, xingyu_worker
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON workflow_template_uses TO xingyu_app, xingyu_worker;
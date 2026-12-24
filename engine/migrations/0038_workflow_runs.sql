-- 0038_workflow_runs.sql
-- Workflow Runs v3: a workflow template can be instantiated as a durable DAG of
-- task cards (agent_room_messages) linked by depends_on, with an audit row here.
-- Step-level metadata on each card carries workflow_run_id / step index.

CREATE TABLE IF NOT EXISTS workflow_runs (
    id              UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    conversation_id UUID NOT NULL REFERENCES agent_conversations(id) ON DELETE CASCADE,
    room            TEXT NOT NULL DEFAULT '',
    template_id     TEXT NOT NULL,
    template_name   TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'succeeded', 'failed', 'canceled')),
    total_steps     INT NOT NULL DEFAULT 0,
    idempotency_key TEXT NOT NULL DEFAULT '',
    variables       JSONB NOT NULL DEFAULT '{}'::jsonb,
    metadata        JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by      UUID NOT NULL REFERENCES principals(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    canceled_at     TIMESTAMPTZ,
    canceled_by     UUID REFERENCES principals(id)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_workflow_runs_idempotency
    ON workflow_runs (tenant_id, idempotency_key) WHERE idempotency_key <> '';
CREATE INDEX IF NOT EXISTS idx_workflow_runs_conv
    ON workflow_runs (tenant_id, conversation_id, created_at DESC, id DESC);

ALTER TABLE workflow_runs OWNER TO xingyu_owner;
ALTER TABLE workflow_runs ENABLE ROW LEVEL SECURITY;
ALTER TABLE workflow_runs FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation_workflow_runs ON workflow_runs;
CREATE POLICY tenant_isolation_workflow_runs ON workflow_runs TO xingyu_app, xingyu_worker
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON workflow_runs TO xingyu_app, xingyu_worker;

-- Fast lookup of the task cards belonging to one workflow run.
CREATE INDEX IF NOT EXISTS idx_agent_room_msg_workflow_run
    ON agent_room_messages (tenant_id, conversation_id, (metadata->>'workflow_run_id'))
    WHERE metadata ? 'workflow_run_id';
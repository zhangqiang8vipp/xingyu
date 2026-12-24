-- 0036_task_orchestration_v2.sql
-- Task orchestration v2: DAG dependencies, dispatch attempts with leases,
-- decision gates, and board indexes. Backend-only (no UI).

-- 1) Task dependencies on the blackboard message (dispatch/handoff/question).
ALTER TABLE agent_room_messages
    ADD COLUMN IF NOT EXISTS depends_on UUID[] NOT NULL DEFAULT '{}';

-- Task status machine: open -> claimed -> done | failed | blocked
--   open    : ready to be claimed/assigned (all dependencies done, no open gate)
--   blocked : waiting on a dependency or a decision gate
--   claimed : a worker holds the task under a lease (dispatch attempt is active)
--   failed  : last attempt failed; retry moves it back to open/blocked
--   done    : finished; unlocks dependents
ALTER TABLE agent_room_messages DROP CONSTRAINT IF EXISTS agent_room_messages_status_check;
ALTER TABLE agent_room_messages ADD CONSTRAINT agent_room_messages_status_check
    CHECK (status IN ('open', 'blocked', 'claimed', 'done', 'failed'));

CREATE INDEX IF NOT EXISTS idx_agent_room_msg_task_board
    ON agent_room_messages (tenant_id, conversation_id, status, created_at DESC)
    WHERE kind IN ('dispatch', 'handoff', 'question');

-- 2) Dispatch attempts: one row per claim/assign attempt of a task on a node/agent.
CREATE TABLE IF NOT EXISTS agent_task_dispatches (
    id               UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id        UUID NOT NULL REFERENCES tenants(id),
    task_id          UUID NOT NULL REFERENCES agent_room_messages(id) ON DELETE CASCADE,
    conversation_id  UUID REFERENCES agent_conversations(id) ON DELETE SET NULL,
    attempt_no       INT NOT NULL DEFAULT 1,
    mode             TEXT NOT NULL DEFAULT 'claim' CHECK (mode IN ('claim', 'assign')),
    agent            TEXT NOT NULL DEFAULT '',
    node_id          TEXT NOT NULL DEFAULT '',
    status           TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'succeeded', 'failed', 'abandoned', 'released')),
    outcome          TEXT NOT NULL DEFAULT '',
    lease_seconds    INT NOT NULL DEFAULT 900 CHECK (lease_seconds BETWEEN 30 AND 86400),
    lease_expires_at TIMESTAMPTZ NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at      TIMESTAMPTZ
);

-- At most one active attempt per task.
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_task_dispatches_active
    ON agent_task_dispatches (task_id) WHERE status = 'active';
-- Lease-expiry sweep (lazy reclaim) and history listing.
CREATE INDEX IF NOT EXISTS idx_agent_task_dispatches_lease
    ON agent_task_dispatches (tenant_id, lease_expires_at) WHERE status = 'active';
CREATE INDEX IF NOT EXISTS idx_agent_task_dispatches_task
    ON agent_task_dispatches (tenant_id, task_id, attempt_no DESC);

ALTER TABLE agent_task_dispatches OWNER TO xingyu_owner;
ALTER TABLE agent_task_dispatches ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_task_dispatches FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation_agent_task_dispatches ON agent_task_dispatches;
CREATE POLICY tenant_isolation_agent_task_dispatches ON agent_task_dispatches TO xingyu_app, xingyu_worker
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON agent_task_dispatches TO xingyu_app, xingyu_worker;

-- 3) Decision gates: a coordinator-owned question that blocks a task until resolved.
CREATE TABLE IF NOT EXISTS agent_task_gates (
    id              UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id       UUID NOT NULL REFERENCES tenants(id),
    task_id         UUID NOT NULL REFERENCES agent_room_messages(id) ON DELETE CASCADE,
    conversation_id UUID REFERENCES agent_conversations(id) ON DELETE SET NULL,
    question        TEXT NOT NULL,
    options         JSONB NOT NULL DEFAULT '[]'::jsonb,
    status          TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved')),
    resolution      TEXT NOT NULL DEFAULT '',
    resolved_by     UUID REFERENCES principals(id),
    resolved_at     TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_agent_task_gates_open
    ON agent_task_gates (tenant_id, task_id) WHERE status = 'open';
CREATE INDEX IF NOT EXISTS idx_agent_task_gates_conv
    ON agent_task_gates (tenant_id, conversation_id, created_at DESC);

ALTER TABLE agent_task_gates OWNER TO xingyu_owner;
ALTER TABLE agent_task_gates ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_task_gates FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation_agent_task_gates ON agent_task_gates;
CREATE POLICY tenant_isolation_agent_task_gates ON agent_task_gates TO xingyu_app, xingyu_worker
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON agent_task_gates TO xingyu_app, xingyu_worker;
-- 0039_web_push_subscriptions.sql
-- Standard Web Push (RFC 8291 / VAPID) subscriptions for real-time mobile/desktop
-- approval card notifications (zero Feishu dependency).

CREATE TABLE IF NOT EXISTS web_push_subscriptions (
    id           UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id    UUID NOT NULL REFERENCES tenants(id),
    principal_id UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    endpoint     TEXT NOT NULL,
    p256dh       TEXT NOT NULL,
    auth         TEXT NOT NULL,
    user_agent   TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_web_push_tenant_endpoint
    ON web_push_subscriptions (tenant_id, endpoint);
CREATE INDEX IF NOT EXISTS idx_web_push_tenant_principal
    ON web_push_subscriptions (tenant_id, principal_id);

ALTER TABLE web_push_subscriptions OWNER TO xingyu_owner;
ALTER TABLE web_push_subscriptions ENABLE ROW LEVEL SECURITY;
ALTER TABLE web_push_subscriptions FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation_web_push_subscriptions ON web_push_subscriptions;
CREATE POLICY tenant_isolation_web_push_subscriptions ON web_push_subscriptions TO xingyu_app, xingyu_worker
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON web_push_subscriptions TO xingyu_app, xingyu_worker;

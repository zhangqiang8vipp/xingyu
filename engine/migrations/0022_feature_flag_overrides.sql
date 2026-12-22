-- 0022: per-tenant / per-user feature flag overrides (Phase 4 gradual rollout).
-- Overrides take precedence over the process-level XINGYU_FEATURES snapshot:
-- user override > tenant override > env snapshot. Rollback:
--   DROP TABLE IF EXISTS feature_flag_overrides;

CREATE TABLE IF NOT EXISTS feature_flag_overrides (
    tenant_id    UUID NOT NULL,
    subject_type TEXT NOT NULL CHECK (subject_type IN ('tenant', 'user')),
    subject_id   UUID NOT NULL,
    feature      TEXT NOT NULL,
    enabled      BOOLEAN NOT NULL,
    updated_by   UUID,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, subject_type, subject_id, feature)
);

CREATE INDEX IF NOT EXISTS idx_feature_flag_overrides_lookup
    ON feature_flag_overrides (tenant_id, subject_id);

ALTER TABLE feature_flag_overrides ENABLE ROW LEVEL SECURITY;
ALTER TABLE feature_flag_overrides FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation_feature_flag_overrides ON feature_flag_overrides;
CREATE POLICY tenant_isolation_feature_flag_overrides ON feature_flag_overrides TO xingyu_app, xingyu_worker
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

GRANT SELECT, INSERT, UPDATE, DELETE ON feature_flag_overrides TO xingyu_app, xingyu_worker;
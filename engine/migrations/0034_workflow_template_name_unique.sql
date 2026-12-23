-- 0034_workflow_template_name_unique.sql
-- Keep active custom template names unique per tenant (case-insensitive) so lists and search never
-- show two active templates with the same name. Disabled templates free their name for reuse.
-- Rollback:
--   DROP INDEX IF EXISTS uq_workflow_templates_active_name;

CREATE UNIQUE INDEX IF NOT EXISTS uq_workflow_templates_active_name
    ON workflow_templates (tenant_id, lower(name))
    WHERE status = 'active';
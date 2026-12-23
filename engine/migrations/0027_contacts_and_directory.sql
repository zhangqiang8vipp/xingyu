-- 0027_contacts_and_directory.sql
-- Friends, personal contacts, and LAN/relay peer devices for unified multi-org address book.

CREATE TABLE IF NOT EXISTS user_contacts (
    id                   UUID PRIMARY KEY DEFAULT uuidv7(),
    tenant_id            UUID NOT NULL REFERENCES tenants(id),
    owner_principal_id   UUID NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    contact_principal_id UUID REFERENCES principals(id) ON DELETE CASCADE,
    peer_node_id         TEXT NOT NULL DEFAULT '',
    peer_address         TEXT NOT NULL DEFAULT '',
    kind                 TEXT NOT NULL DEFAULT 'human' CHECK (kind IN ('human', 'device')),
    status               TEXT NOT NULL DEFAULT 'accepted' CHECK (status IN ('pending_outgoing', 'pending_incoming', 'accepted', 'blocked')),
    alias                TEXT NOT NULL DEFAULT '',
    note                 TEXT NOT NULL DEFAULT '',
    starred              BOOLEAN NOT NULL DEFAULT FALSE,
    tags                 TEXT[] NOT NULL DEFAULT '{}'::text[],
    created_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_user_contacts_human
    ON user_contacts (tenant_id, owner_principal_id, contact_principal_id)
    WHERE contact_principal_id IS NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_user_contacts_device
    ON user_contacts (tenant_id, owner_principal_id, LOWER(peer_node_id))
    WHERE contact_principal_id IS NULL AND peer_node_id <> '';

CREATE INDEX IF NOT EXISTS idx_user_contacts_owner
    ON user_contacts (tenant_id, owner_principal_id, starred DESC, updated_at DESC);

ALTER TABLE user_contacts OWNER TO xingyu_owner;
ALTER TABLE user_contacts ENABLE ROW LEVEL SECURITY;
ALTER TABLE user_contacts FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation_user_contacts ON user_contacts;
CREATE POLICY tenant_isolation_user_contacts ON user_contacts TO xingyu_app, xingyu_worker
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON user_contacts TO xingyu_app, xingyu_worker;

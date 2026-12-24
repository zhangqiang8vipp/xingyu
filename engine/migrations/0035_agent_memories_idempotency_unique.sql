-- 0035_agent_memories_idempotency_unique.sql
-- Enforce one memory per (tenant, owner, idempotency hash) so concurrent memory_remember retries
-- carrying the same idempotency_key cannot each insert a row; the loser replays the winner.
-- Only rows tagged with the "idem:" prefix participate, leaving ordinary source_hash values alone.
-- Rollback:
--   DROP INDEX IF EXISTS uq_agent_memories_owner_idem_hash;

CREATE UNIQUE INDEX IF NOT EXISTS uq_agent_memories_owner_idem_hash
    ON agent_memories (tenant_id, owner_principal_id, source_hash)
    WHERE source_hash LIKE 'idem:%';
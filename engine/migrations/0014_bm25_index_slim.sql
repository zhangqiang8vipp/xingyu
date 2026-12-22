-- Slim the ParadeDB BM25 index to the only text column queried by search_chunks_bm25.
-- contextual_text and title_text remain stored on document_chunks (for indexing/display),
-- but no query uses `@@@` against them; indexing them duplicated ~12MB of BM25 data.

DROP INDEX IF EXISTS idx_chunks_bm25;

CREATE INDEX idx_chunks_bm25 ON document_chunks
USING bm25 (id, search_tokens, tenant_id, space_id, is_public_snapshot)
WITH (
  key_field = 'id',
  text_fields = '{
    "search_tokens": {"tokenizer": {"type": "whitespace"}}
  }'
);
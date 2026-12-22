-- HNSW index for the production embedding space (text-embedding-3-small, 1536 dims).
--
-- chunk_embeddings.embedding is an untyped vector because one table can host spaces with
-- different dimensions. pgvector HNSW requires a declared dimension, so index a typed
-- expression guarded by vector_dims() (partial index) and let the query use the same typed
-- expression when its embedding dimension is 1536. Other dimensions keep the seq-scan path.

CREATE INDEX IF NOT EXISTS idx_chunk_embeddings_hnsw_1536
ON chunk_embeddings
USING hnsw ((embedding::vector(1536)) vector_cosine_ops)
WHERE vector_dims(embedding) = 1536;
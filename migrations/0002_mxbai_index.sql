-- Second local embedder for the M2 comparison (bge-m3 vs mxbai-embed-large, both 1024 dims).
CREATE INDEX IF NOT EXISTS embeddings_mxbai_hnsw ON embeddings
  USING hnsw (embedding vector_cosine_ops) WHERE model = 'ollama/mxbai-embed-large';

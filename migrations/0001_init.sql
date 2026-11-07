-- Knowledge base schema (DESIGN §4.2).
-- Changes from the design draft, so experiments in M2 don't need a wipe:
--   * chunks carry the chunker config that produced them (chunk size 400 vs 800 can coexist);
--   * embeddings live in their own table keyed by (chunk, model), so two embedders can coexist.
--     The column is fixed at 1024 dimensions: bge-m3 and mxbai-embed-large both produce 1024.
--     Each model gets its own partial HNSW index (see 0002+ when a model is added).

CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE documents (
  id          TEXT PRIMARY KEY,                -- path-based, stable: "runbooks/webhook-5xx"
  doc_type    TEXT NOT NULL CHECK (doc_type IN ('runbook', 'postmortem', 'reference', 'api')),
  title       TEXT NOT NULL,
  updated_at  TIMESTAMPTZ NOT NULL,
  sha256      TEXT NOT NULL                    -- skip re-chunking and re-embedding unchanged docs
);

CREATE TABLE chunks (
  id          BIGSERIAL PRIMARY KEY,
  document_id TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
  chunker     TEXT NOT NULL,                   -- config id, e.g. "md-800-15"
  ord         INT  NOT NULL,
  heading     TEXT NOT NULL,                   -- breadcrumb: "Runbook › Webhooks › 5xx from merchant"
  body        TEXT NOT NULL,
  tokens      INT  NOT NULL,
  tsv         TSVECTOR GENERATED ALWAYS AS (to_tsvector('english', heading || ' ' || body)) STORED,
  UNIQUE (document_id, chunker, ord)
);
CREATE INDEX chunks_tsv_idx ON chunks USING GIN (tsv);
CREATE INDEX chunks_chunker_idx ON chunks (chunker);

CREATE TABLE embeddings (
  chunk_id    BIGINT NOT NULL REFERENCES chunks(id) ON DELETE CASCADE,
  model       TEXT   NOT NULL,                 -- e.g. "ollama/bge-m3", "ollama/mxbai-embed-large"
  embedding   VECTOR(1024) NOT NULL,
  PRIMARY KEY (chunk_id, model)
);

-- Default local embedder. Queries must filter on the same model literal to use this index.
CREATE INDEX embeddings_bge_m3_hnsw ON embeddings
  USING hnsw (embedding vector_cosine_ops) WHERE model = 'ollama/bge-m3';

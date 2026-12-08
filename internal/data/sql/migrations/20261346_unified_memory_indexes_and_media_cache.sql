-- 20261346 unified_memory_indexes_and_media_cache:
-- 1. Persistent SHA-256 multimodal caption/OCR cache (eliminates repeated VLM
--    calls across restarts for identical image/document attachments).
-- 2. Partial indexes on memory_facts accelerating code/multimodal domain recall
--    and embedder_epoch drift sweeping (P20).
-- 3. Scoped cross-modal visual vector store (memory_visual_vectors) supporting
--    SigLIP2 / Qwen-VL-Embedding text-to-image and image-to-image recall.
-- Idempotent; safe to re-run (standard SQL compatible with PG & SQLite;
-- pgvector column upgrade is applied lazily by CrossModalVectorStore on PG).

CREATE TABLE IF NOT EXISTS memory_media_caption_cache (
  sha256 TEXT PRIMARY KEY,
  mime TEXT NOT NULL DEFAULT '',
  caption TEXT NOT NULL DEFAULT '',
  ocr_text TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  version INTEGER NOT NULL DEFAULT 1,
  updated_at TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_memory_facts_code_kind
  ON memory_facts(scope_type, scope_id, fact_kind, updated_at DESC)
  WHERE fact_kind LIKE 'code_%' AND status = 'active' AND deleted_at = '';

CREATE INDEX IF NOT EXISTS idx_memory_facts_multimodal_kind
  ON memory_facts(scope_type, scope_id, fact_kind, updated_at DESC)
  WHERE (fact_kind LIKE 'visual_%' OR fact_kind = 'media_transcript') AND status = 'active' AND deleted_at = '';

CREATE INDEX IF NOT EXISTS idx_memory_facts_embedder_epoch
  ON memory_facts(embedder_epoch, embedding_status, updated_at ASC)
  WHERE status = 'active' AND deleted_at = '';

CREATE TABLE IF NOT EXISTS memory_visual_vectors (
  fact_id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL DEFAULT '',
  agent_id TEXT NOT NULL DEFAULT '',
  artifact_id TEXT NOT NULL DEFAULT '',
  statement TEXT NOT NULL DEFAULT '',
  metadata_json TEXT NOT NULL DEFAULT '{}',
  model_id TEXT NOT NULL DEFAULT '',
  embedding_json TEXT NOT NULL DEFAULT '[]',
  updated_at TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_memory_visual_vectors_scope
  ON memory_visual_vectors(user_id, agent_id, updated_at DESC);

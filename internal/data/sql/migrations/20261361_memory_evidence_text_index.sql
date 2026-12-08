-- 20261361 memory_evidence_text_index (Postgres only):
-- lexical lane indexes for memory_evidence_chunks. pg_trgm word similarity
-- covers continuous Chinese (the 'simple' tsvector config does not segment
-- CJK); the FTS index covers alphanumeric tokens (names, codes, numbers).
-- Same operator choices as memory_facts (20261128 / 20261242).
-- Idempotent. The registry Func gates this file to Postgres.
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE INDEX IF NOT EXISTS idx_memory_evidence_content_trgm
  ON memory_evidence_chunks USING GIN (content gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_memory_evidence_content_fts
  ON memory_evidence_chunks USING GIN (to_tsvector('simple', content));
-- CJK bigram channel: bigram_text() comes from 20261292 (same expression as
-- the memory_facts index, so query and index never drift).
CREATE INDEX IF NOT EXISTS idx_memory_evidence_content_cjk
  ON memory_evidence_chunks USING GIN (to_tsvector('simple', bigram_text(content)));

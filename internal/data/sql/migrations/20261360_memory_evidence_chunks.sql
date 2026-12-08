-- 20261360 memory_evidence_chunks (verbatim evidence layer, 2026-12-07):
-- what the user and the assistant actually said, cut into ~300-word
-- self-describing chunks (speaker, time), retrieved by a lexical lane plus a
-- vector lane (memory_evidence_vectors, created by the pgvector store) and
-- returned with adjacent turns. Content is PII/secret-redacted before insert.
-- Rows follow their chat session: deleting a session deletes its chunks.
-- Version numbers 20261355-20261359 are left free for concurrent work.
-- Idempotent; compatible with both PostgreSQL and SQLite.

CREATE TABLE IF NOT EXISTS memory_evidence_chunks (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL DEFAULT '',
  agent_id TEXT NOT NULL DEFAULT '',
  session_id TEXT NOT NULL DEFAULT '',
  message_id TEXT NOT NULL DEFAULT '',
  role TEXT NOT NULL DEFAULT '',
  turn_order INTEGER NOT NULL DEFAULT 0,
  chunk_index INTEGER NOT NULL DEFAULT 0,
  content TEXT NOT NULL DEFAULT '',
  said_at TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_memory_evidence_scope
  ON memory_evidence_chunks(user_id, agent_id, said_at DESC);

CREATE INDEX IF NOT EXISTS idx_memory_evidence_session_turn
  ON memory_evidence_chunks(session_id, turn_order, chunk_index);

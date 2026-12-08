-- 20261347 memory_v2_scenes_entity_facts_and_visual_patches:
-- 1. memory_scenes: persistent meso-scale thematic clusters (EverMemOS MemScenes
--    + ACE incremental curation) with immutable source_fact_ids provenance.
-- 2. memory_visual_patches: binary-quantized multi-vector patch store (Jina-v4 /
--    ColQwen2.5 late-interaction MaxSim inside Postgres without extra vector DB).
-- 3. Composite index on memory_entity_facts(entity_id, fact_id) activating the
--    L3 <-> L4 bipartite bridge for HippoRAG 2 PPR.
-- Idempotent; compatible with both PostgreSQL and SQLite.

CREATE TABLE IF NOT EXISTS memory_scenes (
  scene_id TEXT PRIMARY KEY,
  scope_type TEXT NOT NULL DEFAULT 'user',
  scope_id TEXT NOT NULL DEFAULT '',
  user_id TEXT NOT NULL DEFAULT '',
  agent_id TEXT NOT NULL DEFAULT '',
  topic TEXT NOT NULL DEFAULT '',
  domain TEXT NOT NULL DEFAULT 'text',
  bullets_json TEXT NOT NULL DEFAULT '[]',
  entity_ids_json TEXT NOT NULL DEFAULT '[]',
  source_fact_ids_json TEXT NOT NULL DEFAULT '[]',
  source_episode_ids_json TEXT NOT NULL DEFAULT '[]',
  updated_at TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_memory_scenes_scope
  ON memory_scenes(scope_type, scope_id, updated_at DESC);

CREATE UNIQUE INDEX IF NOT EXISTS idx_memory_scenes_scope_topic
  ON memory_scenes(scope_type, scope_id, topic);

CREATE TABLE IF NOT EXISTS memory_visual_patches (
  fact_id TEXT NOT NULL,
  page_no INTEGER NOT NULL DEFAULT 0,
  patch_idx INTEGER NOT NULL DEFAULT 0,
  user_id TEXT NOT NULL DEFAULT '',
  artifact_id TEXT NOT NULL DEFAULT '',
  model_id TEXT NOT NULL DEFAULT '',
  bits TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (fact_id, page_no, patch_idx)
);

CREATE INDEX IF NOT EXISTS idx_memory_visual_patches_user_fact
  ON memory_visual_patches(user_id, fact_id);

CREATE INDEX IF NOT EXISTS idx_memory_entity_facts_entity
  ON memory_entity_facts(entity_id, fact_id);

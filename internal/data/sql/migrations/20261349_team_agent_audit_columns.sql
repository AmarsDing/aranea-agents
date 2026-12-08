-- 2026-12-06 Team & Agent management deep audit:
--   1. Persist agents.metadata_json (drives SkipCategoryResponsibility, etc.)
--   2. Persist agent_runtime_settings.l0_compress_max_trigger_tokens
--   3. Persist workspace_id on team_runs and task_dead_letters for shared-team tenant isolation

ALTER TABLE agents ADD COLUMN IF NOT EXISTS metadata_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE agent_runtime_settings ADD COLUMN IF NOT EXISTS l0_compress_max_trigger_tokens INTEGER NOT NULL DEFAULT 0;
ALTER TABLE team_runs ADD COLUMN IF NOT EXISTS workspace_id VARCHAR(256) NOT NULL DEFAULT '';
ALTER TABLE task_dead_letters ADD COLUMN IF NOT EXISTS workspace_id VARCHAR(256) NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_team_runs_workspace_created ON team_runs (workspace_id, created_at);
CREATE INDEX IF NOT EXISTS idx_task_dead_letters_workspace ON task_dead_letters (workspace_id, status, created_at);

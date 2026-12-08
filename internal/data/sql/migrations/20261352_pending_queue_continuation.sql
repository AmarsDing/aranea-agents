-- 20261352 pending_queue_continuation: persist ParentTaskID and Synthesis on
-- pending_queue_entries so queued team synthesis / continuation messages keep
-- their task linkage across process restarts. Idempotent.

ALTER TABLE pending_queue_entries ADD COLUMN IF NOT EXISTS parent_task_id TEXT NOT NULL DEFAULT '';
ALTER TABLE pending_queue_entries ADD COLUMN IF NOT EXISTS synthesis BOOLEAN NOT NULL DEFAULT FALSE;

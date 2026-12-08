CREATE TABLE IF NOT EXISTS coding_dispatch_receipts (
  task_id TEXT PRIMARY KEY REFERENCES coding_tasks(id) ON DELETE CASCADE,
  fingerprint TEXT NOT NULL,
  actor TEXT NOT NULL
);

ALTER TABLE coding_tasks ADD COLUMN IF NOT EXISTS review_evidence_id TEXT NOT NULL DEFAULT '';

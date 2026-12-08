-- Version 20261350: coding_dispatch_receipts_reconcile
-- Reconciles 20261348_coding_dispatch_receipts on upgraded databases where version 20261348
-- was previously claimed by agent_bridge_powertools (2026-12-03), leaving coding_dispatch_receipts
-- and coding_tasks.review_evidence_id missing and causing GET /v1/agentbridge/tasks to return 500.
CREATE TABLE IF NOT EXISTS coding_dispatch_receipts (
  task_id TEXT PRIMARY KEY REFERENCES coding_tasks(id) ON DELETE CASCADE,
  fingerprint TEXT NOT NULL,
  actor TEXT NOT NULL
);

ALTER TABLE coding_tasks ADD COLUMN IF NOT EXISTS review_evidence_id TEXT NOT NULL DEFAULT '';

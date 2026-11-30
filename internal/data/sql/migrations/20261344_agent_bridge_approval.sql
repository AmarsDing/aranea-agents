-- Version 20261344: durable AgentBridge permission approvals.
-- The approval row is the source of truth. A terminal CAS and its single
-- hitl_approval audit are committed in the same transaction; the in-process
-- map keeps only live ACP waiters and is never used as the decision record.

CREATE TABLE IF NOT EXISTS agent_bridge_approval (
  "id"                 TEXT PRIMARY KEY,
  "workspace_id"       TEXT NOT NULL DEFAULT 'default',
  "task_id"            TEXT NOT NULL,
  "session_id"         TEXT NOT NULL,
  "step_id"            TEXT NOT NULL,
  "agent_key"          TEXT NOT NULL,
  "title"              TEXT NOT NULL DEFAULT '',
  "options_json"       TEXT NOT NULL,
  "status"             TEXT NOT NULL DEFAULT 'pending',
  "decision_key"       TEXT NOT NULL,
  "decision_record_id" BIGINT,
  "requested_by"       TEXT NOT NULL,
  "decided_by"         TEXT NOT NULL DEFAULT '',
  "requested_at"       TIMESTAMPTZ NOT NULL,
  "decided_at"         TIMESTAMPTZ,
  "expires_at"         TIMESTAMPTZ NOT NULL,
  "cancel_reason"      TEXT NOT NULL DEFAULT '',
  CONSTRAINT uq_agent_bridge_approval_step UNIQUE ("step_id"),
  CONSTRAINT uq_agent_bridge_approval_decision UNIQUE ("decision_key"),
  CONSTRAINT ck_agent_bridge_approval_status
    CHECK ("status" IN ('pending', 'approved', 'denied', 'cancelled', 'expired'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_agent_bridge_approval_one_pending_per_task
  ON agent_bridge_approval ("task_id")
  WHERE "status" = 'pending';

CREATE INDEX IF NOT EXISTS idx_agent_bridge_approval_task_pending
  ON agent_bridge_approval ("task_id", "requested_at")
  WHERE "status" = 'pending';

CREATE INDEX IF NOT EXISTS idx_agent_bridge_approval_workspace_pending
  ON agent_bridge_approval ("workspace_id", "requested_at")
  WHERE "status" = 'pending';

CREATE INDEX IF NOT EXISTS idx_agent_bridge_approval_expiry
  ON agent_bridge_approval ("expires_at")
  WHERE "status" = 'pending';

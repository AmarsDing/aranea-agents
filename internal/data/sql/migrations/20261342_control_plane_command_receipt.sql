-- Version 20261342: durable control-plane command receipts.
-- A receipt and its accepted intent share one transaction. Dispatch tokens are
-- fencing leases: an expired worker may finish only while it still owns the
-- current token; a reclaimed command has a different token.
-- Additive and idempotent; legacy chat_turn_submit_claim remains unchanged.

CREATE TABLE IF NOT EXISTS control_plane_command_receipt (
  "id"                 TEXT PRIMARY KEY,
  "session_id"         TEXT NOT NULL,
  "request_id"         TEXT NOT NULL,
  "request_hash"       TEXT NOT NULL,
  "intent_json"        BYTEA NOT NULL,
  "command_type"       TEXT NOT NULL,
  "aggregate_id"       TEXT NOT NULL DEFAULT '',
  "status"             TEXT NOT NULL DEFAULT 'accepted',
  "intent_event_seq"   BIGINT NOT NULL DEFAULT 0,
  "result_event_seq"   BIGINT NOT NULL DEFAULT 0,
  "error"              TEXT NOT NULL DEFAULT '',
  "dispatch_attempts"  INTEGER NOT NULL DEFAULT 0,
  "dispatch_token"     TEXT NOT NULL DEFAULT '',
  "dispatch_lease_until" TIMESTAMPTZ,
  "accepted_at"        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  "updated_at"         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CONSTRAINT uq_control_plane_command_request UNIQUE ("session_id", "request_id"),
  CONSTRAINT ck_control_plane_command_status
    CHECK ("status" IN ('accepted', 'completed', 'failed', 'rejected'))
);

CREATE INDEX IF NOT EXISTS idx_control_plane_command_dispatch
  ON control_plane_command_receipt ("accepted_at")
  WHERE "status" = 'accepted';

CREATE INDEX IF NOT EXISTS idx_control_plane_command_aggregate
  ON control_plane_command_receipt ("session_id", "aggregate_id", "accepted_at");

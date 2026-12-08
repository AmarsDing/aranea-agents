-- Version 20261345: scoped automation devices, one-time pairing codes and OAuth authorization codes.
-- Pairing codes and access tokens are stored only as SHA-256 hashes. Authorization codes are
-- single-use and bound to a client, redirect URI and S256 PKCE challenge.

CREATE TABLE IF NOT EXISTS automation_device (
  "id"             TEXT PRIMARY KEY,
  "workspace_id"   TEXT NOT NULL DEFAULT 'default',
  "name"           TEXT NOT NULL,
  "created_by"     BIGINT NOT NULL,
  "token_hash"     BYTEA,
  "scopes_json"    TEXT NOT NULL,
  "token_version"  BIGINT NOT NULL DEFAULT 0,
  "status"         TEXT NOT NULL DEFAULT 'pairing',
  "created_at"     TIMESTAMPTZ NOT NULL,
  "expires_at"     TIMESTAMPTZ NOT NULL,
  "activated_at"   TIMESTAMPTZ,
  "revoked_at"     TIMESTAMPTZ,
  "revoked_by"     BIGINT,
  CONSTRAINT ck_automation_device_status
    CHECK ("status" IN ('pairing', 'active', 'revoked'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_automation_device_token_hash
  ON automation_device ("token_hash");

CREATE INDEX IF NOT EXISTS idx_automation_device_workspace
  ON automation_device ("workspace_id", "created_at" DESC);

CREATE TABLE IF NOT EXISTS automation_pairing_code (
  "code_hash"    BYTEA PRIMARY KEY,
  "device_id"    TEXT NOT NULL REFERENCES automation_device ("id"),
  "workspace_id" TEXT NOT NULL,
  "created_by"   BIGINT NOT NULL,
  "expires_at"   TIMESTAMPTZ NOT NULL,
  "consumed_at"  TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_automation_pairing_code_device
  ON automation_pairing_code ("device_id");

CREATE TABLE IF NOT EXISTS automation_oauth_code (
  "code_hash"     BYTEA PRIMARY KEY,
  "device_id"     TEXT NOT NULL REFERENCES automation_device ("id"),
  "client_id"     TEXT NOT NULL,
  "redirect_uri"  TEXT NOT NULL,
  "challenge"     TEXT NOT NULL,
  "scopes_json"   TEXT NOT NULL,
  "expires_at"    TIMESTAMPTZ NOT NULL,
  "consumed_at"   TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_automation_oauth_code_device
  ON automation_oauth_code ("device_id");

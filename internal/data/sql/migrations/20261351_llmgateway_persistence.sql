-- Version 20261351: Persist embedded LLM Gateway state (HMAC secret, upstream members,
-- routing groups, and virtual API keys without plaintext tokens).
-- Idempotent IF NOT EXISTS, safe to re-run.

CREATE TABLE IF NOT EXISTS llmgateway_state (
  "key"        TEXT PRIMARY KEY,
  "value"      TEXT NOT NULL,
  "updated_at" TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS llmgateway_members (
  "workspace_id"    TEXT NOT NULL DEFAULT '',
  "id"              TEXT NOT NULL,
  "provider_name"   TEXT NOT NULL DEFAULT '',
  "protocol"        TEXT NOT NULL DEFAULT 'openai-chat',
  "base_url"        TEXT NOT NULL,
  "api_key_enc"     TEXT NOT NULL DEFAULT '',
  "model"           TEXT NOT NULL,
  "auth_kind"       TEXT NOT NULL,
  "unredacted"      BOOLEAN NOT NULL DEFAULT FALSE,
  "rpm"             INTEGER NOT NULL DEFAULT 0,
  "remaining_ratio" DOUBLE PRECISION NOT NULL DEFAULT 0,
  "window_reset_at" TIMESTAMPTZ,
  "pricing_json"    TEXT NOT NULL DEFAULT '{}',
  "created_at"      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  "updated_at"      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY ("workspace_id", "id")
);

CREATE TABLE IF NOT EXISTS llmgateway_groups (
  "workspace_id"     TEXT NOT NULL DEFAULT '',
  "id"               TEXT NOT NULL,
  "strategy"         TEXT NOT NULL DEFAULT 'order',
  "members_json"     TEXT NOT NULL DEFAULT '[]',
  "cache_sticky"     BOOLEAN NOT NULL DEFAULT FALSE,
  "sticky_ttl_ms"    BIGINT NOT NULL DEFAULT 300000,
  "intent_routing"   BOOLEAN NOT NULL DEFAULT FALSE,
  "fast_member_id"   TEXT NOT NULL DEFAULT '',
  "strong_member_id" TEXT NOT NULL DEFAULT '',
  "created_at"       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  "updated_at"       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY ("workspace_id", "id")
);

CREATE TABLE IF NOT EXISTS llmgateway_virtual_keys (
  "id"                  TEXT PRIMARY KEY,
  "token_hash"          TEXT NOT NULL,
  "key_prefix"          TEXT NOT NULL DEFAULT '',
  "workspace_id"        TEXT NOT NULL,
  "task_id"             TEXT NOT NULL DEFAULT '',
  "agent_key"           TEXT NOT NULL DEFAULT '',
  "allowed_models_json" TEXT NOT NULL DEFAULT '[]',
  "budget_micro_usd"    BIGINT NOT NULL DEFAULT 0,
  "spent_micro_usd"     BIGINT NOT NULL DEFAULT 0,
  "expires_at"          TIMESTAMPTZ,
  "revoked"             BOOLEAN NOT NULL DEFAULT FALSE,
  "revoked_at"          TIMESTAMPTZ,
  "created_at"          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  "updated_at"          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_llmgateway_virtual_keys_token_hash
  ON llmgateway_virtual_keys ("token_hash");

CREATE INDEX IF NOT EXISTS idx_llmgateway_virtual_keys_workspace
  ON llmgateway_virtual_keys ("workspace_id", "created_at" DESC);

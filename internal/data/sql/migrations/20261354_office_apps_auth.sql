-- ============================================================================
-- 20261354_office_apps_auth.sql
--
-- 应用启动器扩展：支持网页应用携带登录信息打开（独立持久浏览器 Profile +
-- 加密凭据信封 auth_secret_enc + 自动填表 / Cookie 注入 / 请求头认证）。
-- 幂等：ADD COLUMN IF NOT EXISTS；存量行默认 auth_mode='none'，重跑安全。
-- ============================================================================

ALTER TABLE office_apps ADD COLUMN IF NOT EXISTS "auth_mode"            TEXT    NOT NULL DEFAULT 'none';
ALTER TABLE office_apps ADD COLUMN IF NOT EXISTS "auth_username"        TEXT    NOT NULL DEFAULT '';
ALTER TABLE office_apps ADD COLUMN IF NOT EXISTS "auth_secret_enc"      TEXT    NOT NULL DEFAULT '';
ALTER TABLE office_apps ADD COLUMN IF NOT EXISTS "persist_session"      BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE office_apps ADD COLUMN IF NOT EXISTS "auth_login_url"       TEXT    NOT NULL DEFAULT '';
ALTER TABLE office_apps ADD COLUMN IF NOT EXISTS "auth_user_selector"   TEXT    NOT NULL DEFAULT '';
ALTER TABLE office_apps ADD COLUMN IF NOT EXISTS "auth_pass_selector"   TEXT    NOT NULL DEFAULT '';
ALTER TABLE office_apps ADD COLUMN IF NOT EXISTS "auth_submit_selector" TEXT    NOT NULL DEFAULT '';
ALTER TABLE office_apps ADD COLUMN IF NOT EXISTS "auth_header_name"     TEXT    NOT NULL DEFAULT '';
ALTER TABLE office_apps ADD COLUMN IF NOT EXISTS "auth_auto_submit"     BOOLEAN NOT NULL DEFAULT TRUE;

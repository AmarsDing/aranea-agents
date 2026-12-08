-- ============================================================================
-- 20261353_office_apps_desktop.sql
--
-- 应用启动器扩展：支持网页 favicon 持久化存储 + 本机桌面应用快捷方式
-- （kind / target_path / launch_args / working_dir / icon_data）。
-- 幂等：ADD COLUMN IF NOT EXISTS；存量行默认 kind='web'，重跑安全。
-- ============================================================================

ALTER TABLE office_apps ADD COLUMN IF NOT EXISTS "kind"        TEXT NOT NULL DEFAULT 'web';
ALTER TABLE office_apps ADD COLUMN IF NOT EXISTS "target_path" TEXT NOT NULL DEFAULT '';
ALTER TABLE office_apps ADD COLUMN IF NOT EXISTS "launch_args" TEXT NOT NULL DEFAULT '';
ALTER TABLE office_apps ADD COLUMN IF NOT EXISTS "working_dir" TEXT NOT NULL DEFAULT '';
ALTER TABLE office_apps ADD COLUMN IF NOT EXISTS "icon_data"   TEXT NOT NULL DEFAULT '';

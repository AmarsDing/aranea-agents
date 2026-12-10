-- 20261381 office_projects（工作台 › 项目：五阶段生命周期 + 三态健康度双维度管理 + 里程碑 + 任务关联）
-- 设计：docs/aranea-agents/design/2026-12-09-工作台项目管理规范与阶段设计.md
-- 幂等：IF NOT EXISTS，新旧库重跑均安全。

CREATE TABLE IF NOT EXISTS office_projects (
  "id"                  TEXT PRIMARY KEY,
  "workspace_id"        TEXT NOT NULL DEFAULT 'default',
  "user_id"             TEXT NOT NULL,
  "code"                TEXT NOT NULL DEFAULT '',
  "name"                TEXT NOT NULL,
  "category"            TEXT NOT NULL DEFAULT 'product_rd', -- product_rd | business_ops | infra_internal
  "stage"               TEXT NOT NULL DEFAULT 'active',     -- planning | active | review | paused | completed
  "health"              TEXT NOT NULL DEFAULT 'on_track',   -- on_track | at_risk | delayed（展示时叠加自动逾期判定）
  "priority"            TEXT NOT NULL DEFAULT 'normal',     -- urgent | high | normal
  "goal"                TEXT NOT NULL DEFAULT '',
  "risk_note"           TEXT NOT NULL DEFAULT '',
  "company_id"          TEXT NOT NULL DEFAULT '',
  "company_name"        TEXT NOT NULL DEFAULT '',
  "owner_kind"          TEXT NOT NULL DEFAULT 'me',         -- me | agent | team
  "owner_id"            TEXT NOT NULL DEFAULT '',
  "owner_name"          TEXT NOT NULL DEFAULT '',
  "coding_project_name" TEXT NOT NULL DEFAULT '',
  "repo_path"           TEXT NOT NULL DEFAULT '',
  "progress_pct"        INTEGER NOT NULL DEFAULT 0,
  "start_date"          TIMESTAMPTZ,
  "target_date"         TIMESTAMPTZ,
  "completed_at"        TIMESTAMPTZ,
  "created_at"          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  "updated_at"          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_office_projects_user_stage
  ON office_projects ("user_id", "stage", "updated_at" DESC);
CREATE INDEX IF NOT EXISTS idx_office_projects_user_target
  ON office_projects ("user_id", "target_date");

CREATE TABLE IF NOT EXISTS office_project_milestones (
  "id"          TEXT PRIMARY KEY,
  "project_id"  TEXT NOT NULL REFERENCES office_projects("id") ON DELETE CASCADE,
  "user_id"     TEXT NOT NULL,
  "title"       TEXT NOT NULL,
  "target_date" TIMESTAMPTZ,
  "done"        BOOLEAN NOT NULL DEFAULT FALSE,
  "done_at"     TIMESTAMPTZ,
  "sort_order"  INTEGER NOT NULL DEFAULT 0,
  "created_at"  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_office_project_milestones_proj
  ON office_project_milestones ("project_id", "sort_order", "created_at");

-- 每名用户一次性示例项目初始化账本：首次自动预置 3 条覆盖各阶段/健康度的示例项目，
-- 用户编辑或删除后绝不重复回填。
CREATE TABLE IF NOT EXISTS office_project_seeds (
  "user_id"   TEXT PRIMARY KEY,
  "seeded_at" TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 工作台任务正式关联项目（删项目时在仓储事务中将关联任务的 project_id 置空，保留任务历史）
ALTER TABLE office_tasks ADD COLUMN IF NOT EXISTS "project_id" TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_office_tasks_project ON office_tasks ("user_id", "project_id");

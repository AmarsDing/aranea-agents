-- 20261382 office_project_seed_v2：为示例账本增加版本号列（seed_version），
-- 使已应用 v1（3 条示例）的存量账号自动无损补齐 v2 新增的多阶段模拟项目（待验收 / 已暂停 / 已完成 / 第二条延期等），
-- 同时保证用户编辑或删除后绝不重复回填。幂等。

ALTER TABLE office_project_seeds ADD COLUMN IF NOT EXISTS "seed_version" INTEGER NOT NULL DEFAULT 1;

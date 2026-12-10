-- 20261383 office_mail_contacts_and_bcc（工作台 › 邮件写信深度优化：通讯录联系人 + 密送 Bcc）
-- 1. office_mail_messages 新增 bcc_addrs（仅保存在发件人本地草稿与已发送行，发信时不写入外发 MIME 头）。
-- 2. office_mail_contacts 邮件个人通讯录（按 user_id + 小写邮箱地址唯一幂等）。
ALTER TABLE office_mail_messages ADD COLUMN IF NOT EXISTS "bcc_addrs" TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS office_mail_contacts (
  "id"           TEXT PRIMARY KEY,
  "workspace_id" TEXT NOT NULL DEFAULT '',
  "user_id"      TEXT NOT NULL,
  "name"         TEXT NOT NULL DEFAULT '',
  "address"      TEXT NOT NULL,
  "company"      TEXT NOT NULL DEFAULT '',
  "group_name"   TEXT NOT NULL DEFAULT '',
  "note"         TEXT NOT NULL DEFAULT '',
  "starred"      BOOLEAN NOT NULL DEFAULT FALSE,
  "created_at"   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  "updated_at"   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE ("user_id", "address")
);
CREATE INDEX IF NOT EXISTS idx_office_mail_contacts_user
  ON office_mail_contacts ("user_id", "starred" DESC, "updated_at" DESC);

-- Version 20261380: 网关虚拟密钥加「用途」（多套餐汇聚 P0，2026-12-08）。
-- '' = aranea 自己的 Agent（旧密钥按它算）；coding_cli = 运行台里的编码命令行；lan = 局域网共享。
-- 编码套餐成员只接受 coding_cli 的密钥（条款限制）。幂等。

ALTER TABLE llmgateway_virtual_keys ADD COLUMN IF NOT EXISTS "purpose" TEXT NOT NULL DEFAULT '';

-- 20261371 session_summary_heading_backfill（2026-12-07 工作台对话页检查 B3）：
-- 压缩完成后 firstSummaryLine 只剥掉一个 '#'，把摘要模板标题（如
-- "# 0. Handoff Card"）存成了会话列表的「最近一句」。代码已修正为跳过标题行；
-- 这里把已经存成纯标题的行清空，下一次压缩/回合会重新写入正文摘要。
-- 只匹配以 '#' 开头的值（正文摘要不会以 Markdown 标题开头）。幂等，双方言通用。
UPDATE sessions SET summary = '' WHERE summary LIKE '#%';

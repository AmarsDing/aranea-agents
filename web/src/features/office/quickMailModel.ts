// 侧栏「邮件速览」纯逻辑：优先级分层、高优徽章识别、账号异常检测。
// 脱离 Vue / Quasar，便于单测。

import { displayName, parseAddr } from '../mail/model';
import { classifyMailEntry } from './notificationModel';
import type { MailAccountRow, MailboxSummaryRow, MailMessageRow } from './types';

export type QuickMailTab = 'unread' | 'action' | 'flagged';

export type MailPriorityTagKey = 'q1' | 'q2' | 'q3' | 'alert' | 'security';
export type MailPriorityTone = 'danger' | 'warn' | 'info';

export type MailPriorityTag = {
  key: MailPriorityTagKey;
  tone: MailPriorityTone;
};

const ACTION_QUADRANTS = new Set(['Q1', 'Q2', 'Q3']);

/** 提取单封邮件最值得一眼关注的单个高优标签；普通资讯返回 null 避免徽章噪音。 */
export function mailPriorityTag(msg: MailMessageRow): MailPriorityTag | null {
  const q = (msg.quadrant ?? '').toUpperCase();
  if (q === 'Q1') return { key: 'q1', tone: 'danger' };

  const addr = parseAddr(msg.sender);
  const entryCat = classifyMailEntry(msg.subject, displayName(msg.sender), addr.address);
  if (entryCat === 'alert') return { key: 'alert', tone: 'danger' };
  if (entryCat === 'security') return { key: 'security', tone: 'warn' };

  if (q === 'Q2') return { key: 'q2', tone: 'warn' };
  if (q === 'Q3') return { key: 'q3', tone: 'info' };
  return null;
}

/** 是否属于「优先关注」邮件（需处理象限 / 星标 / 已转任务 / 告警或安全类）。 */
export function isPriorityMail(msg: MailMessageRow): boolean {
  const q = (msg.quadrant ?? '').toUpperCase();
  if (ACTION_QUADRANTS.has(q) || msg.flagged || Boolean(msg.task_ref)) return true;
  const tag = mailPriorityTag(msg);
  return tag !== null;
}

export type PartitionedQuickMail = {
  priority: MailMessageRow[];
  other: MailMessageRow[];
};

/** 未读视图智能分区：高优/需处理置顶，普通资讯与订阅归入次级分组。 */
export function partitionUnreadMail(items: MailMessageRow[]): PartitionedQuickMail {
  const priority: MailMessageRow[] = [];
  const other: MailMessageRow[] = [];
  for (const msg of items) {
    if (isPriorityMail(msg)) priority.push(msg);
    else other.push(msg);
  }
  return { priority, other };
}

/**
 * 侧栏角标强调色判定：
 * - 有未读且存在需处理邮件（action_needed > 0）或当前未读列表含高优邮件 → urgent（红/危险强调）
 * - 仅有低优资讯未读 → calm（柔和冰青，不制造告警疲劳）
 * - 无未读 → none
 */
export function quickMailBadgeTone(
  summary: MailboxSummaryRow | null,
  unreadItems: MailMessageRow[],
): 'urgent' | 'calm' | 'none' {
  const unread = summary?.inbox_unread ?? 0;
  if (unread <= 0) return 'none';
  if ((summary?.action_needed ?? 0) > 0) return 'urgent';
  if (unreadItems.some((m) => !m.seen && isPriorityMail(m))) return 'urgent';
  return 'calm';
}

/** 找出连接/授权异常的邮箱账号，便于浮层轻量提示。 */
export function unhealthyMailAccounts(accounts: MailAccountRow[]): MailAccountRow[] {
  return accounts.filter((a) => a.status === 'auth_failed' || a.status === 'unreachable');
}

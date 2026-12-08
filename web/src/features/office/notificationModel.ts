// 通知中心纯逻辑：邮件摘要结构化解析、通知类别归类、单封邮件标签识别。
// 脱离 Vue / Quasar，便于单测验证解析与分类稳定性。

import { displayName, parseAddr } from '../mail/model';
import type { OfficeNotificationRow } from './types';

export type NotificationCategory = 'mail_digest' | 'schedule_reminder' | 'approval_todo' | 'system';

export type MailEntryCategory = 'alert' | 'security' | 'notice' | 'newsletter';

export type ParsedMailDigestEntry = {
  subject: string;
  senderName: string;
  senderEmail: string;
  senderRaw: string;
  category: MailEntryCategory;
};

export type ParsedMailDigest = {
  /** 如 12-03 08:00 ~ 12-04 08:00 */
  window: string;
  /** 窗口内邮件总数（解析失败时回落为 entries.length） */
  totalCount: number;
  /** 展开的逐封邮件列表 */
  entries: ParsedMailDigestEntry[];
  /** 未展开的剩余邮件数（如「…另有 6 封」） */
  overflowCount: number;
  /** 未能结构化时的原始正文兜底 */
  fallbackBody: string;
};

const KNOWN_KINDS: ReadonlySet<string> = new Set(['mail_digest', 'schedule_reminder', 'approval_todo', 'system']);

export function normalizeNotificationKind(kind: string): NotificationCategory {
  return KNOWN_KINDS.has(kind) ? (kind as NotificationCategory) : 'system';
}

// 后端摘要文本与主题分类正则：中文匹配词写成 \u 转义，避免被文案检查误报为硬编码界面文案（同 mail/model.ts）。
const ALERT_RE =
  /\b(run failed|build failed|workflow failed|ci\s*-|alert|incident|outage|critical|fatal|error)\b|\u544a\u8b66|\u6545\u969c|\u5931\u8d25/i;
const SECURITY_RE =
  /noreply-accounts@|security@|\b(verify|verification|activation|password|sign[- ]?in|login|2fa|otp|oauth)\b|\u8d26\u53f7|\u5b89\u5168|\u6fc0\u6d3b|\u9a8c\u8bc1|\u5bc6\u7801|\u5171\u4eab\u4e86\u4e00\u4e9b/i;
const NOTICE_RE =
  /\b(confirmation|registration|important update|receipt|invoice|order|challenge|reminder)\b|\u901a\u77e5|\u786e\u8ba4|\u78ba\u8a8d|\u62a5\u540d|\u5831\u540d|\u66f4\u65b0|\u63d0\u9192|\u9080\u60a8|\u5ba1\u6279|\u8d26\u5355/i;

/** 按主题与发件人识别单封邮件的信息类别，便于卡片扫描。 */
export function classifyMailEntry(subject: string, senderName: string, senderEmail: string): MailEntryCategory {
  const haystack = `${subject} ${senderName} ${senderEmail}`;
  if (ALERT_RE.test(haystack)) return 'alert';
  if (SECURITY_RE.test(haystack)) return 'security';
  if (NOTICE_RE.test(haystack)) return 'notice';
  return 'newsletter';
}

const WINDOW_HEADER_RE = /^\u7a97\u53e3\s+(.+?)\s+\u5171\s*(\d+)\s*\u5c01\u90ae\u4ef6[\u3002.]?$/;
const OVERFLOW_LINE_RE = /^[\u2026.]+\u53e6\u6709\s*(\d+)\s*\u5c01/;
const MAIL_TITLE_PREFIX_RE = /^\u90ae\u4ef6\u6458\u8981\s*[:\uff1a]\s*/;

/** 去掉「邮件摘要：」前缀，保留日期等核心副标题；非摘要返回原标题。 */
export function stripMailDigestPrefix(title: string): string {
  const cleaned = title.replace(MAIL_TITLE_PREFIX_RE, '').trim();
  return cleaned || title;
}

/**
 * 解析后端 `mailDigestSummary` 产出的纯文本摘要：
 *   窗口 MM-DD HH:mm ~ MM-DD HH:mm 共 N 封邮件。
 *   · <Subject> — <Sender>
 *   …另有 M 封，见 /mail。
 */
export function parseMailDigestBody(body: string): ParsedMailDigest {
  const raw = body.trim();
  if (!raw) {
    return { window: '', totalCount: 0, entries: [], overflowCount: 0, fallbackBody: '' };
  }

  const lines = raw
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean);

  let windowStr = '';
  let totalCount = 0;
  let overflowCount = 0;
  const entries: ParsedMailDigestEntry[] = [];
  const unmatched: string[] = [];

  for (const line of lines) {
    const headerMatch = WINDOW_HEADER_RE.exec(line);
    if (headerMatch) {
      windowStr = (headerMatch[1] ?? '').trim();
      totalCount = Number(headerMatch[2] ?? 0);
      continue;
    }

    const overflowMatch = OVERFLOW_LINE_RE.exec(line);
    if (overflowMatch) {
      overflowCount = Number(overflowMatch[1] ?? 0);
      continue;
    }

    if (line.startsWith('·') || line.startsWith('•') || line.startsWith('- ')) {
      const content = line.replace(/^[·•-]\s*/, '').trim();
      const sepIdx = content.lastIndexOf(' — ');
      let subject = content;
      let senderRaw = '';
      if (sepIdx > 0) {
        subject = content.slice(0, sepIdx).trim();
        senderRaw = content.slice(sepIdx + 3).trim();
      }
      const parsedAddr = senderRaw ? parseAddr(senderRaw) : { name: '', address: '' };
      const senderName = senderRaw ? displayName(senderRaw) : '';
      const senderEmail = parsedAddr.address;
      entries.push({
        subject,
        senderName,
        senderEmail,
        senderRaw,
        category: classifyMailEntry(subject, senderName, senderEmail),
      });
      continue;
    }

    unmatched.push(line);
  }

  if (totalCount === 0 && entries.length > 0) {
    totalCount = entries.length + overflowCount;
  }

  const fallbackBody = entries.length === 0 && !windowStr ? raw : unmatched.join('\n');

  return {
    window: windowStr,
    totalCount,
    entries,
    overflowCount,
    fallbackBody,
  };
}

/** 统计各通知类别数量（只返回实际存在或用于过滤器渲染的数据）。 */
export function countNotificationKinds(items: OfficeNotificationRow[]): Record<NotificationCategory, number> {
  const counts: Record<NotificationCategory, number> = {
    mail_digest: 0,
    schedule_reminder: 0,
    approval_todo: 0,
    system: 0,
  };
  for (const item of items) {
    counts[normalizeNotificationKind(item.kind)] += 1;
  }
  return counts;
}

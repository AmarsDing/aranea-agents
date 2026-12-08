import { describe, expect, it } from 'vitest';
import {
  classifyMailEntry,
  countNotificationKinds,
  normalizeNotificationKind,
  parseMailDigestBody,
  stripMailDigestPrefix,
} from '../notificationModel';
import type { OfficeNotificationRow } from '../types';

describe('notificationModel', () => {
  it('parses mail digest header, individual mail rows, and overflow line', () => {
    const body = [
      '窗口 11-22 08:00 ~ 11-23 08:00 共 11 封邮件。',
      '· Qwen4-Max: Your New Teammate Has Arrived — Qwen <news@service.qwen.ai>',
      '· [AmarsDing/aranea-agents] Run failed: CI - dev (326441d) — "Amars Ding" <notifications@github.com>',
      '· 您与"tripo3d.ai"共享了一些 Google 账号数据 — Google <noreply-accounts@google.com>',
      '· [AC-BF-1033] AI Agent Challenge 2026 Registration Confirmation | 報名確認通知 — aiagent_contest <aiagent_contest@cyberport.hk>',
      '…另有 7 封，见 /mail。',
    ].join('\n');

    const parsed = parseMailDigestBody(body);
    expect(parsed.window).toBe('11-22 08:00 ~ 11-23 08:00');
    expect(parsed.totalCount).toBe(11);
    expect(parsed.overflowCount).toBe(7);
    expect(parsed.fallbackBody).toBe('');
    expect(parsed.entries).toHaveLength(4);

    expect(parsed.entries[0]).toMatchObject({
      subject: 'Qwen4-Max: Your New Teammate Has Arrived',
      senderName: 'Qwen',
      senderEmail: 'news@service.qwen.ai',
      category: 'newsletter',
    });
    expect(parsed.entries[1]).toMatchObject({
      subject: '[AmarsDing/aranea-agents] Run failed: CI - dev (326441d)',
      senderName: 'Amars Ding',
      senderEmail: 'notifications@github.com',
      category: 'alert',
    });
    expect(parsed.entries[2]).toMatchObject({
      senderName: 'Google',
      senderEmail: 'noreply-accounts@google.com',
      category: 'security',
    });
    expect(parsed.entries[3]).toMatchObject({
      senderName: 'aiagent_contest',
      senderEmail: 'aiagent_contest@cyberport.hk',
      category: 'notice',
    });
  });

  it('splits on the last em-dash when a subject contains one', () => {
    const body =
      '窗口 12-03 08:00 ~ 12-04 08:00 共 1 封邮件。\n· Release Notes — Part 2 — Google AI Studio <noreply@google.com>';
    const parsed = parseMailDigestBody(body);
    expect(parsed.entries[0]?.subject).toBe('Release Notes — Part 2');
    expect(parsed.entries[0]?.senderName).toBe('Google AI Studio');
    expect(parsed.entries[0]?.senderEmail).toBe('noreply@google.com');
  });

  it('preserves raw text as fallback when body is not a structured digest', () => {
    const parsed = parseMailDigestBody('Custom digest note');
    expect(parsed.entries).toHaveLength(0);
    expect(parsed.fallbackBody).toBe('Custom digest note');
  });

  it('strips mail digest title prefix and normalizes notification kinds', () => {
    expect(stripMailDigestPrefix('邮件摘要：2026-12-04')).toBe('2026-12-04');
    expect(stripMailDigestPrefix('邮件摘要: 2026-12-03')).toBe('2026-12-03');
    expect(stripMailDigestPrefix('会议提醒')).toBe('会议提醒');

    expect(normalizeNotificationKind('mail_digest')).toBe('mail_digest');
    expect(normalizeNotificationKind('schedule_reminder')).toBe('schedule_reminder');
    expect(normalizeNotificationKind('approval_todo')).toBe('approval_todo');
    expect(normalizeNotificationKind('unknown_kind')).toBe('system');
  });

  it('classifies mail entries and counts notification categories', () => {
    expect(classifyMailEntry('[freesound] Your activation link', 'Freesound', 'noreply@freesound.org')).toBe(
      'security',
    );
    expect(classifyMailEntry('Gemini 应用的重要更新', 'Google Gemini', 'google-gemini-noreply@google.com')).toBe(
      'notice',
    );

    const rows: OfficeNotificationRow[] = [
      { id: '1', kind: 'mail_digest', title: 'a', body: '', link: '/mail', read: false, created_at: '' },
      { id: '2', kind: 'mail_digest', title: 'b', body: '', link: '/mail', read: true, created_at: '' },
      { id: '3', kind: 'schedule_reminder', title: 'c', body: '', link: '/schedule', read: false, created_at: '' },
      { id: '4', kind: 'custom', title: 'd', body: '', link: '', read: true, created_at: '' },
    ];
    expect(countNotificationKinds(rows)).toEqual({
      mail_digest: 2,
      schedule_reminder: 1,
      approval_todo: 0,
      system: 1,
    });
  });
});

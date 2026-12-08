import { describe, expect, it } from 'vitest';
import {
  isPriorityMail,
  mailPriorityTag,
  partitionUnreadMail,
  quickMailBadgeTone,
  unhealthyMailAccounts,
} from '../quickMailModel';
import type { MailAccountRow, MailboxSummaryRow, MailMessageRow } from '../types';

function makeMsg(overrides: Partial<MailMessageRow> = {}): MailMessageRow {
  return {
    id: 'm-1',
    account_id: 'acc-1',
    subject: 'Weekly newsletter',
    sender: 'Dribbble <no-reply@n.dribbble.com>',
    snippet: 'Fitting a brand story...',
    received_at: '2026-12-04T08:00:00Z',
    task_ref: '',
    quadrant: 'Q4',
    has_attachments: false,
    to: 'me@example.com',
    cc: '',
    seen: false,
    flagged: false,
    archived: false,
    folder: 'inbox',
    trashed: false,
    spam: false,
    labels: [],
    send_at: '',
    ...overrides,
  };
}

function makeSummary(overrides: Partial<MailboxSummaryRow> = {}): MailboxSummaryRow {
  return {
    inbox_unread: 0,
    action_needed: 0,
    flagged: 0,
    task: 0,
    attachments: 0,
    sent: 0,
    drafts: 0,
    archived: 0,
    spam_unread: 0,
    trash: 0,
    labels: [],
    accounts: {},
    ...overrides,
  };
}

describe('quickMailModel', () => {
  it('assigns semantic priority tags and leaves plain newsletters untagged', () => {
    expect(mailPriorityTag(makeMsg({ quadrant: 'Q1' }))).toEqual({ key: 'q1', tone: 'danger' });
    expect(mailPriorityTag(makeMsg({ quadrant: 'Q2' }))).toEqual({ key: 'q2', tone: 'warn' });
    expect(mailPriorityTag(makeMsg({ quadrant: 'Q3' }))).toEqual({ key: 'q3', tone: 'info' });
    expect(
      mailPriorityTag(
        makeMsg({
          quadrant: 'Q4',
          subject: '[repo] Run failed: CI - dev',
          sender: '"Amars Ding" <notifications@github.com>',
        }),
      ),
    ).toEqual({ key: 'alert', tone: 'danger' });
    expect(
      mailPriorityTag(
        makeMsg({
          quadrant: 'Q4',
          subject: 'Your activation link',
          sender: 'Google <noreply-accounts@google.com>',
        }),
      ),
    ).toEqual({ key: 'security', tone: 'warn' });
    expect(mailPriorityTag(makeMsg({ quadrant: 'Q4' }))).toBeNull();
  });

  it('partitions unread mail into priority and feed buckets', () => {
    const q1 = makeMsg({ id: '1', quadrant: 'Q1', subject: 'Contract deadline' });
    const flagged = makeMsg({ id: '2', quadrant: 'Q4', flagged: true, subject: 'Starred note' });
    const ci = makeMsg({ id: '3', quadrant: '', subject: 'Run failed: E2E', sender: 'CI <ci@example.com>' });
    const feed = makeMsg({ id: '4', quadrant: 'Q4', subject: 'Design Inspiration' });

    expect(isPriorityMail(flagged)).toBe(true);
    expect(isPriorityMail(feed)).toBe(false);

    const out = partitionUnreadMail([q1, feed, flagged, ci]);
    expect(out.priority.map((m) => m.id)).toEqual(['1', '2', '3']);
    expect(out.other.map((m) => m.id)).toEqual(['4']);
  });

  it('computes badge tone based on unread priority signals', () => {
    expect(quickMailBadgeTone(makeSummary({ inbox_unread: 0 }), [])).toBe('none');
    expect(quickMailBadgeTone(makeSummary({ inbox_unread: 3, action_needed: 0 }), [makeMsg()])).toBe('calm');
    expect(quickMailBadgeTone(makeSummary({ inbox_unread: 3, action_needed: 1 }), [makeMsg()])).toBe('urgent');
    expect(quickMailBadgeTone(makeSummary({ inbox_unread: 1, action_needed: 0 }), [makeMsg({ flagged: true })])).toBe(
      'urgent',
    );
  });

  it('extracts accounts with auth or connection errors', () => {
    const accounts: MailAccountRow[] = [
      { id: '1', name: 'Work', status: 'ok' } as MailAccountRow,
      { id: '2', name: '163', status: 'auth_failed' } as MailAccountRow,
      { id: '3', name: 'QQ', status: 'unreachable' } as MailAccountRow,
    ];
    expect(unhealthyMailAccounts(accounts).map((a) => a.id)).toEqual(['2', '3']);
  });
});

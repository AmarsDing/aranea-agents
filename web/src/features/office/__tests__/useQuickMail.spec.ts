import { defineComponent } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { MailboxSummaryRow, MailMessageRow } from '../types';

const apiMocks = vi.hoisted(() => ({
  getMailboxSummary: vi.fn(),
  listMailAccounts: vi.fn(),
  listMailMessages: vi.fn(),
  markMailMessages: vi.fn(),
  markAllMailRead: vi.fn(),
  syncMailAccount: vi.fn(),
}));

vi.mock('../api', () => apiMocks);

import { setQuickMailSummary, useQuickMail } from '../useQuickMail';

function makeSummary(unread = 2, action = 1, flagged = 0): MailboxSummaryRow {
  return {
    inbox_unread: unread,
    action_needed: action,
    flagged,
    task: 0,
    attachments: 0,
    sent: 0,
    drafts: 0,
    archived: 0,
    spam_unread: 0,
    trash: 0,
    labels: [],
    accounts: {},
  };
}

function makeMsg(id: string, overrides: Partial<MailMessageRow> = {}): MailMessageRow {
  return {
    id,
    account_id: 'acc-1',
    subject: `Subject ${id}`,
    sender: 'Alice <alice@example.com>',
    snippet: 'Snippet',
    received_at: '2026-12-07T08:00:00Z',
    task_ref: '',
    quadrant: 'Q2',
    has_attachments: false,
    to: '',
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

function mountComposable() {
  let state!: ReturnType<typeof useQuickMail>;
  const Host = defineComponent({
    setup() {
      state = useQuickMail();
      return () => null;
    },
  });
  const wrapper = mount(Host);
  return { wrapper, state };
}

describe('useQuickMail', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    setQuickMailSummary(null);
  });

  it('optimistically updates unread count on markRead and rolls back on failure', async () => {
    apiMocks.getMailboxSummary
      .mockResolvedValueOnce(makeSummary(2, 1))
      .mockResolvedValueOnce(makeSummary(2, 1))
      .mockResolvedValueOnce(makeSummary(1, 1));
    apiMocks.listMailAccounts.mockResolvedValue([{ id: 'acc-1', name: 'Work', status: 'ok' }]);
    apiMocks.listMailMessages
      .mockResolvedValueOnce({ items: [makeMsg('m-1'), makeMsg('m-2')], total: 2 })
      .mockResolvedValueOnce({ items: [makeMsg('m-2')], total: 1 });
    apiMocks.markMailMessages.mockResolvedValueOnce(1);

    const { wrapper, state } = mountComposable();
    await flushPromises();
    await state.refreshPanel(true);
    expect(state.inboxUnread.value).toBe(2);
    expect(state.items.value).toHaveLength(2);

    const p = state.markRead(state.items.value[0]!);
    // Optimistically removed and decremented before RPC settles
    expect(state.inboxUnread.value).toBe(1);
    expect(state.items.value.map((m) => m.id)).toEqual(['m-2']);
    await p;
    expect(apiMocks.markMailMessages).toHaveBeenCalledWith(['m-1'], { seen: true });

    // Failure rolls back optimistic state
    apiMocks.markMailMessages.mockRejectedValueOnce(new Error('offline'));
    await expect(state.markRead(state.items.value[0]!)).rejects.toThrow('offline');
    expect(state.inboxUnread.value).toBe(1);
    expect(state.items.value.map((m) => m.id)).toEqual(['m-2']);
    wrapper.unmount();
  });

  it('syncs cross-page summary updates immediately via setQuickMailSummary', async () => {
    apiMocks.getMailboxSummary.mockResolvedValueOnce(makeSummary(4, 2));
    apiMocks.listMailAccounts.mockResolvedValueOnce([]);

    const { wrapper, state } = mountComposable();
    await flushPromises();
    expect(state.inboxUnread.value).toBe(4);

    setQuickMailSummary(makeSummary(0, 0));
    expect(state.inboxUnread.value).toBe(0);
    expect(state.badgeTone.value).toBe('none');
    wrapper.unmount();
  });

  it('suppresses further polling when backend returns 403 forbidden', async () => {
    apiMocks.getMailboxSummary.mockRejectedValueOnce({ response: { status: 403 } });
    apiMocks.listMailAccounts.mockResolvedValueOnce([]);

    const { wrapper, state } = mountComposable();
    await flushPromises();
    expect(state.forbidden.value).toBe(true);

    await state.refreshSummary(true);
    expect(apiMocks.getMailboxSummary).toHaveBeenCalledTimes(1);
    wrapper.unmount();
  });
});

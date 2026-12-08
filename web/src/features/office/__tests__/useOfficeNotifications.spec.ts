import { defineComponent } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { OfficeNotificationRow } from '../types';

const apiMocks = vi.hoisted(() => ({
  listNotifications: vi.fn(),
  dismissNotification: vi.fn(),
  markAllNotificationsRead: vi.fn(),
}));

vi.mock('../api', () => apiMocks);

import { useOfficeNotifications } from '../useOfficeNotifications';

function mountComposable() {
  let state!: ReturnType<typeof useOfficeNotifications>;
  const Host = defineComponent({
    setup() {
      state = useOfficeNotifications();
      return () => null;
    },
  });
  const wrapper = mount(Host);
  return { wrapper, state };
}

function row(id: string, read: boolean): OfficeNotificationRow {
  return {
    id,
    kind: 'mail_digest',
    title: `邮件摘要：${id}`,
    body: '窗口 12-03 08:00 ~ 12-04 08:00 共 1 封邮件。',
    link: '/mail',
    read,
    created_at: '2026-12-04T00:00:00Z',
  };
}

describe('useOfficeNotifications', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('optimistically decrements unreadCount on dismiss and skips already-read items', async () => {
    apiMocks.listNotifications
      .mockResolvedValueOnce({ items: [row('n-1', false), row('n-2', true)], total: 2, unread_count: 1 })
      .mockResolvedValueOnce({ items: [row('n-1', true), row('n-2', true)], total: 2, unread_count: 0 });
    apiMocks.dismissNotification.mockResolvedValueOnce(undefined);

    const { wrapper, state } = mountComposable();
    await flushPromises();
    expect(state.unreadCount.value).toBe(1);

    // Already-read item should not trigger an RPC.
    await state.dismiss('n-2');
    expect(apiMocks.dismissNotification).not.toHaveBeenCalled();
    expect(state.unreadCount.value).toBe(1);

    const p = state.dismiss('n-1');
    // Optimistically cleared immediately before network settles.
    expect(state.unreadCount.value).toBe(0);
    expect(state.items.value[0]?.read).toBe(true);

    await p;
    expect(apiMocks.dismissNotification).toHaveBeenCalledWith('n-1');
    expect(state.unreadCount.value).toBe(0);
    wrapper.unmount();
  });

  it('discards stale in-flight poll responses after dismiss so unread badge does not reappear', async () => {
    let resolveStalePoll!: (val: { items: OfficeNotificationRow[]; total: number; unread_count: number }) => void;
    const stalePollPromise = new Promise<{ items: OfficeNotificationRow[]; total: number; unread_count: number }>(
      (resolve) => {
        resolveStalePoll = resolve;
      },
    );

    apiMocks.listNotifications
      .mockResolvedValueOnce({ items: [row('n-1', false)], total: 1, unread_count: 1 })
      .mockReturnValueOnce(stalePollPromise)
      .mockResolvedValueOnce({ items: [row('n-1', true)], total: 1, unread_count: 0 });
    apiMocks.dismissNotification.mockResolvedValueOnce(undefined);

    const { wrapper, state } = mountComposable();
    await flushPromises();
    expect(state.unreadCount.value).toBe(1);

    // Start a background poll that is still in-flight when user marks n-1 read.
    const poll = state.refresh();
    await state.dismiss('n-1');
    expect(state.unreadCount.value).toBe(0);

    // Stale poll resolves late with old unread_count=1: must be ignored!
    resolveStalePoll({ items: [row('n-1', false)], total: 1, unread_count: 1 });
    await poll;
    await flushPromises();
    expect(state.unreadCount.value).toBe(0);
    expect(state.items.value[0]?.read).toBe(true);
    wrapper.unmount();
  });

  it('rolls back optimistic state when dismiss fails', async () => {
    apiMocks.listNotifications.mockResolvedValueOnce({ items: [row('n-1', false)], total: 1, unread_count: 1 });
    apiMocks.dismissNotification.mockRejectedValueOnce(new Error('network error'));

    const { wrapper, state } = mountComposable();
    await flushPromises();

    await expect(state.dismiss('n-1')).rejects.toThrow('network error');
    expect(state.unreadCount.value).toBe(1);
    expect(state.items.value[0]?.read).toBe(false);
    wrapper.unmount();
  });

  it('clears all unread items immediately on markAll', async () => {
    apiMocks.listNotifications
      .mockResolvedValueOnce({ items: [row('n-1', false), row('n-2', false)], total: 2, unread_count: 2 })
      .mockResolvedValueOnce({ items: [row('n-1', true), row('n-2', true)], total: 2, unread_count: 0 });
    apiMocks.markAllNotificationsRead.mockResolvedValueOnce(undefined);

    const { wrapper, state } = mountComposable();
    await flushPromises();
    expect(state.unreadCount.value).toBe(2);

    const p = state.markAll();
    expect(state.unreadCount.value).toBe(0);
    expect(state.items.value.every((it) => it.read)).toBe(true);
    await p;
    expect(apiMocks.markAllNotificationsRead).toHaveBeenCalledTimes(1);
    wrapper.unmount();
  });
});

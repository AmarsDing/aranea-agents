import { afterEach, describe, expect, it, vi } from 'vitest';
import { mount, type VueWrapper } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import QuickMailMenu from '../QuickMailMenu.vue';
import zh from '../../../i18n/locales/zh-CN';
import type { MailAccountRow, MailMessageRow } from '../../../features/office/types';

const routerPush = vi.fn();

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: routerPush }),
}));

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  missingWarn: false,
  fallbackWarn: false,
  messages: { 'zh-CN': zh },
});

const wrappers: VueWrapper[] = [];

afterEach(() => {
  wrappers.splice(0).forEach((w) => w.unmount());
  routerPush.mockReset();
});

function makeMsg(id: string, overrides: Partial<MailMessageRow> = {}): MailMessageRow {
  return {
    id,
    account_id: 'acc-1',
    subject: `Mail ${id}`,
    sender: 'Alice <alice@example.com>',
    snippet: 'Short preview line',
    received_at: '2026-12-07T08:00:00Z',
    task_ref: '',
    quadrant: 'Q4',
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

function mountMenu(overrides: Record<string, unknown> = {}) {
  const wrapper = mount(QuickMailMenu, {
    props: {
      items: [
        makeMsg('m-urgent', { quadrant: 'Q1', subject: 'Contract approval needed', sender: 'Bob <bob@corp.com>' }),
        makeMsg('m-feed-1', { quadrant: 'Q4', subject: 'Design Digest #1' }),
        makeMsg('m-feed-2', { quadrant: 'Q4', subject: 'Design Digest #2' }),
        makeMsg('m-feed-3', { quadrant: 'Q4', subject: 'Design Digest #3' }),
      ],
      accounts: [{ id: 'acc-1', name: 'Work', email: 'me@corp.com', status: 'ok' } as MailAccountRow],
      unhealthyAccounts: [],
      activeTab: 'unread' as const,
      inboxUnread: 4,
      actionNeeded: 1,
      flaggedCount: 0,
      badgeTone: 'urgent' as const,
      hasAccounts: true,
      loadedAccounts: true,
      ...overrides,
    },
    global: {
      plugins: [i18n],
      stubs: {
        'q-btn': {
          props: ['label', 'icon', 'loading'],
          emits: ['click'],
          template:
            '<button type="button" :data-icon="icon" @click="$emit(\'click\', $event)">{{ label }}<slot /></button>',
        },
        'q-badge': { template: '<span class="q-badge-stub"><slot /></span>' },
        'q-menu': { template: '<div class="quick-mail-menu"><slot /></div>' },
        'q-icon': { template: '<i class="q-icon-stub" />' },
        'q-tooltip': { template: '<span class="q-tooltip-stub"><slot /></span>' },
        'q-spinner-dots': { template: '<span class="q-spinner-stub" />' },
      },
    },
  });
  wrappers.push(wrapper);
  return wrapper;
}

describe('QuickMailMenu', () => {
  it('uses envelope icon, partitions unread into priority and feed, and expands hidden feed cards', async () => {
    const wrapper = mountMenu();

    expect(wrapper.find('button[data-icon="mail_outline"]').exists()).toBe(true);
    expect(wrapper.find('.q-badge-stub').text()).toBe('4');
    expect(wrapper.find('.qm-badge--urgent').exists()).toBe(true);

    // Priority (1) + default 2 preview feed cards = 3 visible initially
    expect(wrapper.findAll('.qm-card')).toHaveLength(3);
    expect(wrapper.find('.qm-tag--danger').text()).toBe('紧急');

    await wrapper.find('.qm-section__toggle').trigger('click');
    expect(wrapper.findAll('.qm-card')).toHaveLength(4);
  });

  it('deep-links to exact message on card click and emits markRead for unread mail', async () => {
    const wrapper = mountMenu();

    await wrapper.find('.qm-card').trigger('click');
    expect(wrapper.emitted('markRead')?.[0]?.[0]).toMatchObject({ id: 'm-urgent' });
    expect(routerPush).toHaveBeenCalledWith({ path: '/mail', query: { message: 'm-urgent' } });
  });

  it('triggers hover quick actions without navigating away', async () => {
    const wrapper = mountMenu();

    await wrapper.find('.qm-card__actions button[data-icon="archive"]').trigger('click');
    expect(wrapper.emitted('archive')?.[0]?.[0]).toMatchObject({ id: 'm-urgent' });
    expect(routerPush).not.toHaveBeenCalled();

    await wrapper.find('button[data-icon="edit"]').trigger('click');
    expect(routerPush).toHaveBeenCalledWith({ path: '/mail', query: { compose: '1' } });
  });

  it('shows unhealthy account banner when an account fails auth', () => {
    const wrapper = mountMenu({
      unhealthyAccounts: [{ id: 'acc-2', name: '163', email: 'a@163.com', status: 'auth_failed' }],
    });
    expect(wrapper.find('.qm-panel__alert').text()).toContain('163');
  });
});

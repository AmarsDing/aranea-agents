import { afterEach, describe, expect, it, vi } from 'vitest';
import { mount, type VueWrapper } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import OfficeNotificationBell from '../OfficeNotificationBell.vue';
import zh from '../../../i18n/locales/zh-CN';
import type { OfficeNotificationRow } from '../../../features/office/types';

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

const SAMPLE_ITEMS: OfficeNotificationRow[] = [
  {
    id: 'ntf_mail_1',
    kind: 'mail_digest',
    title: '邮件摘要：2026-12-04',
    body: [
      '窗口 12-03 08:00 ~ 12-04 08:00 共 4 封邮件。',
      '· [AmarsDing/aranea-agents] Run failed: CI - dev — "Amars Ding" <notifications@github.com>',
      '· 您与"tripo3d.ai"共享了一些 Google 账号数据 — Google <noreply-accounts@google.com>',
      '· Registration Confirmation — Contest <contest@example.com>',
      '· Introducing Gemini 4 Neon — Google AI Studio <noreply@google.com>',
    ].join('\n'),
    link: '/mail',
    read: false,
    created_at: '2026-12-04T08:00:00Z',
  },
  {
    id: 'ntf_sched_1',
    kind: 'schedule_reminder',
    title: '产品评审会',
    body: '10:00 开始，会议室 B',
    link: '/schedule',
    read: true,
    created_at: '2026-12-04T01:45:00Z',
  },
];

function mountBell(items = SAMPLE_ITEMS, unreadCount = 1) {
  const wrapper = mount(OfficeNotificationBell, {
    props: { items, unreadCount },
    global: {
      plugins: [i18n],
      stubs: {
        'q-btn': {
          props: ['label', 'icon', 'loading'],
          emits: ['click'],
          template: '<button type="button" @click="$emit(\'click\', $event)">{{ label }}<slot /></button>',
        },
        'q-badge': { template: '<span class="q-badge-stub"><slot /></span>' },
        'q-menu': { template: '<div class="office-notification-menu"><slot /></div>' },
        'q-icon': { template: '<i class="q-icon-stub" />' },
        'q-tooltip': { template: '<span class="q-tooltip-stub"><slot /></span>' },
      },
    },
  });
  wrappers.push(wrapper);
  return wrapper;
}

describe('OfficeNotificationBell', () => {
  it('renders mail digest entries as categorized sub-cards and supports expand/collapse', async () => {
    const wrapper = mountBell();

    // Unread badge rendered on bell button
    expect(wrapper.find('.q-badge-stub').text()).toBe('1');
    // Unread card has unread class and dot
    const cards = wrapper.findAll('.ntf-card');
    expect(cards).toHaveLength(2);
    expect(cards[0]?.classes()).toContain('ntf-card--unread');
    expect(cards[1]?.classes()).not.toContain('ntf-card--unread');

    // Shows first 3 mail sub-cards by default, expands to 4 on toggle
    expect(wrapper.findAll('.ntf-mail-card')).toHaveLength(3);
    expect(wrapper.findAll('.ntf-mail-tag--alert')).toHaveLength(1);
    expect(wrapper.findAll('.ntf-mail-tag--security')).toHaveLength(1);
    expect(wrapper.findAll('.ntf-mail-tag--notice')).toHaveLength(1);

    await wrapper.find('.ntf-card__toggle-btn').trigger('click');
    expect(wrapper.findAll('.ntf-mail-card')).toHaveLength(4);
    // Expanding an unread card also marks it read
    expect(wrapper.emitted('markRead')).toEqual([['ntf_mail_1']]);
  });

  it('filters cards by unread and notification category', async () => {
    const wrapper = mountBell();

    const tabs = wrapper.findAll('[role="tab"]');
    // Tabs: 全部, 未读, 邮件摘要, 日程提醒
    expect(tabs).toHaveLength(4);

    // Filter to unread only
    await tabs[1]!.trigger('click');
    expect(wrapper.findAll('.ntf-card')).toHaveLength(1);
    expect(wrapper.find('.ntf-card__title').text()).toBe('2026-12-04');

    // Filter to schedule_reminder only
    await tabs[3]!.trigger('click');
    expect(wrapper.findAll('.ntf-card')).toHaveLength(1);
    expect(wrapper.find('.ntf-card__title').text()).toBe('产品评审会');
  });

  it('marks unread notification read on card click and navigates when clicking a mail sub-card', async () => {
    const wrapper = mountBell();

    // Clicking an already-read card does NOT emit markRead
    const cards = wrapper.findAll('.ntf-card');
    await cards[1]!.trigger('click');
    expect(wrapper.emitted('markRead')).toBeUndefined();

    // Clicking an email sub-card marks parent unread digest read and navigates to /mail
    await wrapper.find('.ntf-mail-card').trigger('click');
    expect(wrapper.emitted('markRead')).toEqual([['ntf_mail_1']]);
    expect(routerPush).toHaveBeenCalledWith('/mail');
  });

  it('hides badge and markAllRead button when unreadCount is 0', () => {
    const readItems = SAMPLE_ITEMS.map((it) => ({ ...it, read: true }));
    const wrapper = mountBell(readItems, 0);

    expect(wrapper.find('.q-badge-stub').exists()).toBe(false);
    expect(wrapper.find('.ntf-panel__all-read').exists()).toBe(true);
    expect(wrapper.text()).not.toContain('全部已读');
  });
});

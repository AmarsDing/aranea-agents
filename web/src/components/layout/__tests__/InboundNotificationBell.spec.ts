import { afterEach, describe, expect, it, vi } from 'vitest';
import { mount, type VueWrapper } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import InboundNotificationBell from '../InboundNotificationBell.vue';
import zh from '../../../i18n/locales/zh-CN';
import type { OfficeNotificationRow } from '../../../features/office/types';
import type { InboundNotification } from '../../../stores/inboundNotifications';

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

describe('InboundNotificationBell (unified non-mail notifications)', () => {
  it('merges channel and non-mail office notifications while excluding mail_digest', async () => {
    const inbound: InboundNotification[] = [
      {
        id: 'in-1',
        sessionId: 'sess-1',
        agentId: 'agent-1',
        title: 'WeCom',
        preview: 'Customer asked a question',
        source: 'wecom',
        kind: 'completed',
        ts: Date.parse('2026-12-07T09:00:00Z'),
        read: false,
      },
    ];
    const office: OfficeNotificationRow[] = [
      {
        id: 'of-mail',
        kind: 'mail_digest',
        title: '邮件摘要：2026-12-07',
        body: '窗口 ...',
        link: '/mail',
        read: false,
        created_at: '2026-12-07T08:00:00Z',
      },
      {
        id: 'of-sched',
        kind: 'schedule_reminder',
        title: '日程提醒：周会',
        body: '10:00 开始',
        link: '/schedule',
        read: false,
        created_at: '2026-12-07T09:30:00Z',
      },
    ];

    const wrapper = mount(InboundNotificationBell, {
      props: {
        items: inbound,
        unreadCount: 1,
        officeItems: office,
      },
      global: {
        plugins: [i18n],
        stubs: {
          'q-btn': {
            props: ['label', 'icon'],
            emits: ['click'],
            template:
              '<button type="button" :data-icon="icon" @click="$emit(\'click\', $event)">{{ label }}<slot /></button>',
          },
          'q-badge': { template: '<span class="q-badge-stub"><slot /></span>' },
          'q-menu': { template: '<div class="inbound-notification-menu"><slot /></div>' },
          'q-icon': { template: '<i class="q-icon-stub" />' },
          'q-tooltip': { template: '<span class="q-tooltip-stub"><slot /></span>' },
        },
      },
    });
    wrappers.push(wrapper);

    // Combined unread = 1 inbound + 1 schedule_reminder (mail_digest excluded!)
    expect(wrapper.find('.q-badge-stub').text()).toBe('2');
    expect(wrapper.findAll('.ntf-card')).toHaveLength(2);
    expect(wrapper.text()).not.toContain('邮件摘要');
    expect(wrapper.text()).toContain('日程提醒：周会');

    // Mark all read triggers both inbound and office mark-all events
    await wrapper.find('button[data-icon="done_all"]').trigger('click');
    expect(wrapper.emitted('markAllRead')).toHaveLength(1);
    expect(wrapper.emitted('markAllOfficeRead')).toHaveLength(1);
  });
});

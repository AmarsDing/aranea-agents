import { describe, expect, it, vi } from 'vitest';
import { ref } from 'vue';
import { mount } from '@vue/test-utils';
import { createTestingPinia } from '@pinia/testing';
import { i18n } from '../../../i18n';
import ChannelEditorDialog from '../ChannelEditorDialog.vue';
import type { ChannelTypeItem } from '../types';

vi.mock('quasar', () => ({
  useQuasar: () => ({ notify: vi.fn() }),
}));

vi.mock('../../agents/useAgentModelValidation', () => ({
  useAgentModelValidation: () => ({
    checking: ref(false),
    ok: ref(null),
    message: ref(''),
  }),
}));

const CATALOG: ChannelTypeItem[] = [
  {
    type: 'feishu',
    label: '飞书 / Lark',
    description: 'larkws 长连接',
    group: '办公协作',
    receive_modes: ['websocket'],
    icon: '',
    bundled: true,
    supports_test: true,
    supports_webhook: false,
    config_schema: {},
    credential_schema: { required: ['app_secret'] },
    ui_hints: {},
    sort_order: 1,
  },
  {
    type: 'dingtalk',
    label: '钉钉',
    description: 'webhook / stream',
    group: '办公协作',
    receive_modes: ['webhook', 'stream'],
    icon: '',
    bundled: true,
    supports_test: true,
    supports_webhook: true,
    config_schema: {},
    credential_schema: { required: ['secret'] },
    ui_hints: {},
    sort_order: 2,
  },
];

function mountDialog(props: Record<string, unknown> = {}) {
  return mount(ChannelEditorDialog, {
    props: {
      modelValue: false,
      catalog: CATALOG,
      row: null,
      credentials: [],
      ...props,
    },
    global: {
      plugins: [
        i18n,
        createTestingPinia({
          createSpy: vi.fn,
          stubActions: true,
        }),
      ],
      stubs: {
        AppDialog: {
          template:
            '<div class="stub-dialog"><div class="stub-body"><slot /></div><div class="stub-actions"><slot name="actions" /></div></div>',
        },
        AgentAvatarPicker: true,
        ChannelTurnJobsPanel: true,
        QBtn: { template: '<button type="button"><slot /></button>' },
        QIcon: { template: '<i />' },
        QTooltip: { template: '<span><slot /></span>' },
        QInput: { template: '<div class="q-input" />' },
        QSelect: { template: '<div class="q-select" />' },
        QToggle: { template: '<div class="q-toggle" />' },
        QAvatar: { template: '<span class="q-avatar"><slot /></span>' },
        QExpansionItem: { template: '<div><slot name="header" /><slot /></div>' },
        QItemSection: { template: '<div><slot /></div>' },
      },
    },
  });
}

describe('ChannelEditorDialog', () => {
  it('renders platform picker, nav, readiness checks, and base form when creating without initialType', async () => {
    const wrapper = mountDialog();
    await wrapper.setProps({ modelValue: true });
    expect(wrapper.find('.ch-editor-aside').exists()).toBe(true);
    expect(wrapper.find('.channel-catalog-grid').exists()).toBe(true);
    expect(wrapper.findAll('.catalog-card').length).toBe(2);
    expect(wrapper.find('#channel-section-base').exists()).toBe(true);
    expect(wrapper.find('#channel-section-routing').exists()).toBe(true);
    expect(wrapper.find('#channel-section-long_task').exists()).toBe(true);
    expect(wrapper.find('.ch-editor-footer').exists()).toBe(true);
  });

  it('collapses platform picker into summary card when initialType is provided', async () => {
    const wrapper = mountDialog();
    await wrapper.setProps({ modelValue: true, initialType: 'feishu' });
    expect(wrapper.find('.ch-platform-summary').exists()).toBe(true);
    expect(wrapper.find('.channel-catalog-grid').exists()).toBe(false);
    expect(wrapper.find('#channel-section-base').text()).toContain('应用 App ID');
  });
});

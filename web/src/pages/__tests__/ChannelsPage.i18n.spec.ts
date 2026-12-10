import { describe, expect, it, vi } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { i18n } from '../../i18n';
import zhCN from '../../i18n/locales/zh-CN';
import enUS from '../../i18n/locales/en-US';
import ChannelsPage from '../ChannelsPage.vue';

vi.mock('quasar', () => ({
  useQuasar: () => ({ notify: vi.fn() }),
}));

vi.mock('../../features/channels/api', () => ({
  listChannelCatalog: vi.fn().mockResolvedValue([
    {
      type: 'feishu',
      label: '飞书',
      description: '飞书机器人',
      group: '办公协作',
      receive_modes: ['webhook', 'websocket'],
      icon: '',
      bundled: true,
      supports_test: true,
      supports_webhook: true,
      config_schema: {},
      credential_schema: {},
      ui_hints: {},
      sort_order: 1,
    },
  ]),
  listChannels: vi.fn().mockResolvedValue([]),
  listChannelsPaged: vi.fn().mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 }),
  listChannelCredentials: vi.fn().mockResolvedValue([]),
  createChannel: vi.fn(),
  updateChannel: vi.fn(),
  deleteChannel: vi.fn(),
  toggleChannel: vi.fn(),
  testChannel: vi.fn(),
  listChannelDeliveries: vi.fn().mockResolvedValue({ items: [] }),
  listChannelTurnJobs: vi.fn().mockResolvedValue({ items: [] }),
}));

vi.mock('../../features/agents/api', () => ({
  listAgents: vi.fn().mockResolvedValue([]),
}));

vi.mock('../../features/teams/api', () => ({
  listTeams: vi.fn().mockResolvedValue([]),
}));

function collectLeafStrings(node: unknown, prefix = '', out: Array<{ key: string; val: string }> = []) {
  if (typeof node === 'string') {
    out.push({ key: prefix, val: node });
    return out;
  }
  if (node && typeof node === 'object' && !Array.isArray(node)) {
    for (const [k, v] of Object.entries(node as Record<string, unknown>)) {
      collectLeafStrings(v, prefix ? `${prefix}.${k}` : k, out);
    }
  }
  return out;
}

describe('ChannelsPage render & i18n @ safety', () => {
  it('has no unescaped @ in zh-CN or en-US locale messages that would crash vue-i18n compiler', () => {
    // vue-i18n treats bare @ as linked message syntax (@:key / @.lower:key) and throws SyntaxError (code 15) at render time.
    const unescapedAt = /(^|[^{'])@(?!:|(?:\.(?:upper|lower|capitalize):))/;
    const badZh = collectLeafStrings(zhCN).filter(({ val }) => unescapedAt.test(val.replace(/\{'@'\}/g, '')));
    const badEn = collectLeafStrings(enUS).filter(({ val }) => unescapedAt.test(val.replace(/\{'@'\}/g, '')));
    expect(badZh).toEqual([]);
    expect(badEn).toEqual([]);
  });

  it('renders ChannelsPage empty catalog guide without throwing i18n or template errors', async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    i18n.global.locale.value = 'zh-CN';

    const wrapper = mount(ChannelsPage, {
      global: {
        plugins: [pinia, i18n],
        directives: {
          'close-popup': {},
        },
        stubs: {
          QPage: { template: '<div class="q-page"><slot /></div>' },
          QIcon: true,
          QBtn: { template: '<button><slot /></button>' },
          QInput: true,
          QSelect: true,
          QTooltip: { template: '<span><slot /></span>' },
          QToggle: true,
          QMenu: true,
          QList: true,
          QItem: true,
          QItemSection: true,
          QAvatar: { template: '<span><slot /></span>' },
          QDialog: { template: '<div><slot /></div>' },
          QCard: { template: '<div><slot /></div>' },
          QCardSection: { template: '<div><slot /></div>' },
          QCardActions: { template: '<div><slot /></div>' },
          QExpansionItem: { template: '<div><slot /></div>' },
          QSkeleton: true,
          ResolvedAvatarImg: true,
          ChannelEditorDialog: true,
        },
      },
    });
    await flushPromises();

    expect(wrapper.find('.ch-empty').exists()).toBe(true);
    expect(wrapper.text()).toContain('飞书');
    expect(i18n.global.t('connect.channels.lockdownBtnTip')).toContain('@');
    i18n.global.locale.value = 'en-US';
    expect(i18n.global.t('connect.channels.lockdownBtnTip')).toContain('@all');
    i18n.global.locale.value = 'zh-CN';
  });
});

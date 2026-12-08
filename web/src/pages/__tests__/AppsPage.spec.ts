import { flushPromises, mount } from '@vue/test-utils';
import { describe, expect, it, vi, beforeEach } from 'vitest';
import { createI18n } from 'vue-i18n';
import zhCN from '../../i18n/locales/zh-CN';
import type { OfficeAppRow } from '../../features/office/types';

const notifyMock = vi.fn();
vi.mock('quasar', () => ({
  useQuasar: () => ({ notify: notifyMock }),
}));

const listAppsMock = vi.fn<() => Promise<OfficeAppRow[]>>();
const upsertAppMock = vi.fn();
const deleteAppMock = vi.fn();
const clearAppSessionMock = vi.fn();
const fetchAppWebIconMock = vi.fn();
const importAppShortcutMock = vi.fn();
const launchDesktopAppMock = vi.fn();
const listLocalShortcutsMock = vi.fn();

vi.mock('../../features/office/api', () => ({
  listApps: () => listAppsMock(),
  upsertApp: (...args: unknown[]) => upsertAppMock(...args),
  deleteApp: (...args: unknown[]) => deleteAppMock(...args),
  clearAppSession: (...args: unknown[]) => clearAppSessionMock(...args),
  fetchAppWebIcon: (...args: unknown[]) => fetchAppWebIconMock(...args),
  importAppShortcut: (...args: unknown[]) => importAppShortcutMock(...args),
  launchDesktopApp: (...args: unknown[]) => launchDesktopAppMock(...args),
  listLocalShortcuts: () => listLocalShortcutsMock(),
}));

import AppsPage from '../AppsPage.vue';

function createTestI18n() {
  return createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': zhCN },
  });
}

const sampleWebApp: OfficeAppRow = {
  id: 'app_web_1',
  name: 'GitHub',
  url: 'https://github.com',
  icon: '',
  group_name: '开发',
  sort_order: 0,
  kind: 'web',
  target_path: '',
  launch_args: '',
  working_dir: '',
  icon_data: 'data:image/png;base64,iVBORw0KGgo=',
  auth_mode: 'none',
  auth_username: '',
  has_auth_secret: false,
  persist_session: false,
  auth_login_url: '',
  auth_user_selector: '',
  auth_pass_selector: '',
  auth_submit_selector: '',
  auth_header_name: '',
  auth_auto_submit: true,
};

const sampleAuthWebApp: OfficeAppRow = {
  ...sampleWebApp,
  id: 'app_web_auth',
  name: '网易邮箱6.0版',
  url: 'https://mail.126.com',
  sort_order: 1,
  auth_mode: 'form',
  auth_username: 'alice@126.com',
  has_auth_secret: true,
  persist_session: true,
};

const sampleDesktopApp: OfficeAppRow = {
  id: 'app_desk_1',
  name: 'VS Code',
  url: '',
  icon: '',
  group_name: '开发',
  sort_order: 2,
  kind: 'desktop',
  target_path: 'C:\\Users\\demo\\AppData\\Local\\Programs\\Microsoft VS Code\\Code.exe',
  launch_args: '',
  working_dir: '',
  icon_data: 'data:image/png;base64,iVBORw0KGgo=',
  auth_mode: 'none',
  auth_username: '',
  has_auth_secret: false,
  persist_session: false,
  auth_login_url: '',
  auth_user_selector: '',
  auth_pass_selector: '',
  auth_submit_selector: '',
  auth_header_name: '',
  auth_auto_submit: true,
};

function mountPage() {
  return mount(AppsPage, {
    global: {
      plugins: [createTestI18n()],
      directives: { 'close-popup': {} },
      stubs: {
        QPage: { template: '<div class="q-page-stub" v-bind="$attrs"><slot /></div>' },
        QInput: {
          props: ['modelValue'],
          template: '<input :value="modelValue" />',
        },
        QBtn: {
          props: ['label'],
          template: '<button type="button" v-bind="$attrs">{{ label }}<slot /></button>',
        },
        QIcon: { template: '<i class="q-icon-stub" />' },
        QTooltip: { template: '<span />' },
        QMenu: { template: '<div class="q-menu-stub"><slot /></div>' },
        QList: { template: '<div><slot /></div>' },
        QItem: { template: '<div><slot /></div>' },
        QItemSection: { template: '<span><slot /></span>' },
        QSeparator: { template: '<hr />' },
        QBanner: { template: '<div><slot /></div>' },
        QSpinner: { template: '<span class="q-spinner-stub" />' },
        QToggle: { template: '<input type="checkbox" />' },
        QExpansionItem: { template: '<div><slot /></div>' },
        AppDialog: {
          props: ['modelValue'],
          template: '<div v-if="modelValue"><slot /><slot name="actions" /></div>',
        },
        AppStatePanel: {
          props: ['variant', 'title'],
          template: '<div class="state-panel">{{ variant }}:{{ title }}</div>',
        },
      },
    },
  });
}

describe('AppsPage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    listAppsMock.mockResolvedValue([sampleWebApp, sampleAuthWebApp, sampleDesktopApp]);
    launchDesktopAppMock.mockResolvedValue({ launched: true, message: 'OK' });
    importAppShortcutMock.mockResolvedValue(sampleDesktopApp);
    fetchAppWebIconMock.mockResolvedValue({
      icon_data: 'data:image/png;base64,iVBORw0KGgo=',
      page_title: 'Example Docs',
      resolved_url: 'https://example.com',
    });
    upsertAppMock.mockResolvedValue(sampleWebApp);
    listLocalShortcutsMock.mockResolvedValue([]);
  });

  it('renders single-line name only (no URL or exe subtitle) and routes auth web apps via LaunchApp', async () => {
    const openSpy = vi.spyOn(window, 'open').mockImplementation(() => null);
    const wrapper = mountPage();
    await flushPromises();

    const cards = wrapper.findAll('.app-tile');
    expect(cards).toHaveLength(3);
    expect(cards[0]!.find('img.app-tile__img').attributes('src')).toBe(sampleWebApp.icon_data);
    expect(cards[0]!.text()).toContain('GitHub');
    expect(cards[0]!.text()).not.toContain('github.com');

    expect(cards[1]!.text()).toContain('网易邮箱6.0版');
    expect(cards[1]!.text()).not.toContain('mail.126.com');

    expect(cards[2]!.find('img.app-tile__img').attributes('src')).toBe(sampleDesktopApp.icon_data);
    expect(cards[2]!.text()).toContain('VS Code');
    expect(cards[2]!.text()).not.toContain('Code.exe');

    // 普通网页应用卡片 → 新标签打开
    await cards[0]!.trigger('click');
    expect(openSpy).toHaveBeenCalledWith('https://github.com', '_blank', 'noopener,noreferrer');

    // 携带登录信息的网页应用 → 调用宿主机托管浏览器 LaunchApp RPC
    await cards[1]!.trigger('click');
    await flushPromises();
    expect(launchDesktopAppMock).toHaveBeenCalledWith('app_web_auth');

    // 本机桌面应用卡片 → 调用 LaunchApp RPC 快速打开窗口
    await cards[2]!.trigger('click');
    await flushPromises();
    expect(launchDesktopAppMock).toHaveBeenCalledWith('app_desk_1');
    openSpy.mockRestore();
  });

  it('imports dropped .lnk shortcut with file bytes and .exe without reading huge binary', async () => {
    const wrapper = mountPage();
    await flushPromises();

    const lnkFile = new File([new Uint8Array([0x4c, 0x00, 0x00, 0x00])], 'WeChat.lnk');
    await wrapper.find('.q-page-stub').trigger('drop', {
      dataTransfer: {
        files: [lnkFile],
        types: ['Files'],
        getData: () => '',
      },
    });
    await flushPromises();
    expect(importAppShortcutMock).toHaveBeenCalledWith({
      filename: 'WeChat.lnk',
      file: lnkFile,
    });

    importAppShortcutMock.mockClear();
    const exeFile = new File([new Uint8Array(64)], 'Code.exe');
    await wrapper.find('.q-page-stub').trigger('drop', {
      dataTransfer: {
        files: [exeFile],
        types: ['Files'],
        getData: () => '',
      },
    });
    await flushPromises();
    expect(importAppShortcutMock).toHaveBeenCalledWith({
      filename: 'Code.exe',
      file: undefined,
    });
  });

  it('fetches web icon and creates web app when dropping a URL', async () => {
    const wrapper = mountPage();
    await flushPromises();

    await wrapper.find('.q-page-stub').trigger('drop', {
      dataTransfer: {
        files: [],
        types: ['text/uri-list'],
        getData: (type: string) => (type === 'text/uri-list' ? 'https://example.com' : ''),
      },
    });
    await flushPromises();
    expect(fetchAppWebIconMock).toHaveBeenCalledWith('https://example.com/');
    expect(upsertAppMock).toHaveBeenCalledWith(
      '',
      expect.objectContaining({
        kind: 'web',
        name: 'Example Docs',
        url: 'https://example.com',
        icon_data: 'data:image/png;base64,iVBORw0KGgo=',
      }),
    );
  });
});

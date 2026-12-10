import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createI18n } from 'vue-i18n';
import zhCN from '../../i18n/locales/zh-CN';
import type { MailAccountRow, MailboxSummaryRow, MailDetailRow, MailMessageRow } from '../../features/office/types';

const notifyMock = vi.fn();
vi.mock('quasar', () => ({
  useQuasar: () => ({ notify: notifyMock }),
}));

vi.mock('vue-router', () => ({
  useRoute: () => ({ query: {} }),
}));

const listMailAccountsMock = vi.fn<() => Promise<MailAccountRow[]>>();
const getMailboxSummaryMock = vi.fn<() => Promise<MailboxSummaryRow>>();
const listMailMessagesMock =
  vi.fn<(q: Record<string, unknown>) => Promise<{ items: MailMessageRow[]; total: number }>>();
const syncMailAccountMock = vi.fn<(id: string) => Promise<{ imported: number; skipped: number }>>();
const syncMailContactsMock =
  vi.fn<
    (
      id?: string,
    ) => Promise<{ imported_count: number; carddav_count: number; imap_sent_count: number; warnings: string[] }>
  >();

const getMailMessageMock = vi.fn<(id: string) => Promise<MailDetailRow>>();
const markMailMessagesMock = vi.fn();

vi.mock('../../features/office/api', () => ({
  attachmentToKnowledge: vi.fn(),
  blockSender: vi.fn(),
  classifyMailMessage: vi.fn(),
  composeMailAssist: vi.fn(),
  createEvent: vi.fn(),
  deleteMailAccount: vi.fn(),
  deleteMailContact: vi.fn(),
  deleteMailMessage: vi.fn(),
  downloadMailAttachment: vi.fn(),
  exportMailEml: vi.fn(),
  fetchMailAttachment: vi.fn(),
  generateMailReplyDraft: vi.fn(),
  getMailboxSummary: () => getMailboxSummaryMock(),
  getMailMessage: (id: string) => getMailMessageMock(id),
  importMailContactsFile: vi.fn(),
  importMailEml: vi.fn(),
  listMailAccounts: () => listMailAccountsMock(),
  listMailAttachments: vi.fn().mockResolvedValue([]),
  listMailContacts: vi.fn().mockResolvedValue([]),
  listMailMessages: (q: Record<string, unknown>) => listMailMessagesMock(q),
  listMailThread: vi.fn().mockResolvedValue([]),
  markAllMailRead: vi.fn(),
  mailToTask: vi.fn(),
  markMailMessages: (...args: unknown[]) => markMailMessagesMock(...args),
  purgeMailMessages: vi.fn(),
  saveMailDraft: vi.fn(),
  sendMail: vi.fn(),
  suggestMailContacts: vi.fn().mockResolvedValue([]),
  syncMailAccount: (id: string) => syncMailAccountMock(id),
  syncMailContacts: (id?: string) => syncMailContactsMock(id),
  testMailAccount: vi.fn(),
  upsertMailContact: vi.fn(),
}));

import MailPage from '../MailPage.vue';

function createTestI18n() {
  return createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': zhCN },
  });
}

const sampleAccounts: MailAccountRow[] = [
  {
    id: 'acc_126',
    name: '网易 126 邮箱',
    host: 'imap.126.com',
    port: 993,
    tls_mode: 'TLS_MODE_TLS',
    username: 'alice@126.com',
    last_uid: 10,
    last_sync_at: '2026-12-09T01:00:00Z',
    email: 'alice@126.com',
    provider: '126',
    smtp_host: 'smtp.126.com',
    smtp_port: 465,
    smtp_tls: 'TLS_MODE_TLS',
    status: 'ok',
    last_error: '',
    signature: '',
    save_sent: true,
  },
  {
    id: 'acc_ali',
    name: '阿里企业邮',
    host: 'imap.qiye.aliyun.com',
    port: 993,
    tls_mode: 'TLS_MODE_TLS',
    username: 'bob@company.cn',
    last_uid: 20,
    last_sync_at: '2026-12-09T01:00:00Z',
    email: 'bob@company.cn',
    provider: 'aliyun',
    smtp_host: 'smtp.qiye.aliyun.com',
    smtp_port: 465,
    smtp_tls: 'TLS_MODE_TLS',
    status: 'ok',
    last_error: '',
    signature: '',
    save_sent: false,
  },
];

const sampleSummary: MailboxSummaryRow = {
  inbox_unread: 35,
  action_needed: 7,
  flagged: 0,
  task: 0,
  attachments: 20,
  sent: 5,
  drafts: 0,
  archived: 0,
  spam_unread: 13,
  trash: 0,
  labels: [],
  accounts: { acc_126: 17, acc_ali: 18 },
};

function mountMailPage() {
  return mount(MailPage, {
    global: {
      plugins: [createTestI18n()],
      directives: {
        'close-popup': {},
      },
      stubs: {
        Teleport: true,
        MailAccountWizard: {
          props: ['modelValue'],
          template: '<div v-if="modelValue" class="wizard-open-stub" />',
        },
        MailSettingsDialog: {
          props: ['modelValue'],
          template: '<div v-if="modelValue" class="settings-open-stub" />',
        },
        MailContactsDialog: {
          props: ['modelValue'],
          template: '<div v-if="modelValue" class="contacts-open-stub" />',
        },
        MailComposer: {
          template: '<div class="composer-open-stub" />',
        },
        MailHtmlView: true,
        AppDialog: true,
        AppStatePanel: true,
        'q-page': { template: '<div><slot /></div>' },
        'q-menu': { template: '<div class="q-menu-stub"><slot /></div>' },
        'q-tooltip': { template: '<span class="q-tooltip-stub"><slot /></span>' },
        'q-icon': { props: ['name'], template: '<i :data-icon="name" />' },
        'q-btn': {
          props: ['label', 'icon', 'disable'],
          emits: ['click'],
          template:
            '<button type="button" :disabled="disable" @click="$emit(\'click\', $event)">{{ label }}<slot /></button>',
        },
        'q-list': { template: '<div><slot /></div>' },
        'q-item': { emits: ['click'], template: '<div @click="$emit(\'click\', $event)"><slot /></div>' },
        'q-item-section': { template: '<span><slot /></span>' },
        'q-item-label': { template: '<span><slot /></span>' },
        'q-separator': { template: '<hr />' },
        'q-checkbox': { template: '<input type="checkbox" />' },
        'q-select': { props: ['options', 'modelValue'], template: '<div class="q-select-stub" />' },
        'q-btn-toggle': { template: '<div />' },
        'q-linear-progress': { template: '<div />' },
        'q-inner-loading': { template: '<div />' },
        'q-option-group': { template: '<div />' },
      },
    },
  });
}

describe('MailPage left sidebar', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    listMailAccountsMock.mockResolvedValue(sampleAccounts);
    getMailboxSummaryMock.mockResolvedValue(sampleSummary);
    listMailMessagesMock.mockResolvedValue({ items: [], total: 0 });
    syncMailAccountMock.mockResolvedValue({ imported: 0, skipped: 0 });
  });

  it('renders equal-sized top compose & fetch buttons and triggers compose / sync', async () => {
    const wrapper = mountMailPage();
    await flushPromises();

    const topButtons = wrapper.findAll('.ml-nav__top .ml-nav__btn');
    expect(topButtons).toHaveLength(2);
    expect(topButtons[0]?.text()).toContain('写邮件');
    expect(topButtons[1]?.text()).toContain('收信');

    await topButtons[0]!.trigger('click');
    expect(wrapper.find('.composer-open-stub').exists()).toBe(true);

    await topButtons[1]!.trigger('click');
    await flushPromises();
    expect(syncMailAccountMock).toHaveBeenCalledTimes(2);
  });

  it('displays All mailboxes and individual email accounts in dropdown and filters orthogonally across views', async () => {
    const wrapper = mountMailPage();
    await flushPromises();

    // 默认选中「全部邮箱」
    const trigger = wrapper.find('.ml-acct-sel');
    expect(trigger.text()).toContain('全部邮箱');
    expect(trigger.text()).toContain('35');

    // 下拉选项包含「全部邮箱」与各个邮箱账号地址
    const options = wrapper.findAll('.ml-acct-list .ml-acct-opt');
    expect(options).toHaveLength(3);
    expect(options[0]?.text()).toContain('全部邮箱');
    expect(options[1]?.text()).toContain('alice@126.com');
    expect(options[2]?.text()).toContain('bob@company.cn');

    // 切换到 alice@126.com
    listMailMessagesMock.mockClear();
    await options[1]!.trigger('click');
    await flushPromises();

    expect(trigger.text()).toContain('alice@126.com');
    expect(trigger.text()).toContain('17');
    expect(listMailMessagesMock).toHaveBeenLastCalledWith(
      expect.objectContaining({ view: 'inbox', accountId: 'acc_126' }),
    );

    // 切换视图（如「已发送」）时保留当前选中的邮箱账户筛选
    const sentBtn = wrapper.findAll('.ml-nav__body > .ml-nv').find((b) => b.text().includes('已发送'));
    expect(sentBtn).toBeDefined();
    await sentBtn!.trigger('click');
    await flushPromises();
    expect(listMailMessagesMock).toHaveBeenLastCalledWith(
      expect.objectContaining({ view: 'sent', accountId: 'acc_126' }),
    );

    // 切回「全部邮箱」
    await options[0]!.trigger('click');
    await flushPromises();
    expect(trigger.text()).toContain('全部邮箱');
    expect(listMailMessagesMock).toHaveBeenLastCalledWith(expect.objectContaining({ view: 'sent', accountId: '' }));
  });

  it('renders bottom icon-only toolbar for Add mailbox, Mail settings, and Import with hover tooltips', async () => {
    const wrapper = mountMailPage();
    await flushPromises();

    const toolButtons = wrapper.findAll('.ml-nav__tools .ml-tool-btn');
    expect(toolButtons).toHaveLength(4);
    expect(toolButtons[0]?.attributes('aria-label')).toBe('添加邮箱');
    expect(toolButtons[1]?.attributes('aria-label')).toBe('通讯录与联系人');
    expect(toolButtons[2]?.attributes('aria-label')).toBe('邮件设置');
    expect(toolButtons[3]?.attributes('aria-label')).toBe('导入 .eml');

    // 按钮仅显示精细 SVG 图标，功能说明放在悬浮 Tooltip 中
    for (const btn of toolButtons) {
      expect(btn.find('svg.ml-svg-ic').exists()).toBe(true);
      expect(btn.find('.q-tooltip-stub').text().length).toBeGreaterThan(0);
    }

    await toolButtons[0]!.trigger('click');
    expect(wrapper.find('.wizard-open-stub').exists()).toBe(true);

    await toolButtons[2]!.trigger('click');
    expect(wrapper.find('.settings-open-stub').exists()).toBe(true);
  });

  it('replaces bottom reading bar with floating right vertical icon-only glass dock and hover tooltips', async () => {
    const sampleMsg: MailMessageRow = {
      id: 'om_1',
      account_id: 'acc_126',
      uid: 101,
      subject: 'Run failed: E2E Nightly',
      sender: '"Amars Ding" <notifications@github.com>',
      snippet: 'E2E Nightly workflow run failed',
      received_at: '2026-12-09T10:40:00Z',
      task_ref: '',
      quadrant: 'Q1',
      has_attachments: false,
      to: 'alice@126.com',
      cc: '',
      bcc: '',
      seen: true,
      flagged: false,
      archived: false,
      folder: 'inbox',
      trashed: false,
      spam: false,
      labels: [],
      send_at: '',
    };
    listMailMessagesMock.mockResolvedValue({ items: [sampleMsg], total: 1 });
    getMailMessageMock.mockResolvedValue({
      message: sampleMsg,
      body: 'Workflow failed',
      body_html: '<p>Workflow failed</p>',
      classification: 0,
    });
    markMailMessagesMock.mockResolvedValue(1);

    const wrapper = mountMailPage();
    await flushPromises();

    // 点击打开列表第一封邮件
    await wrapper.find('.ml-msg__open').trigger('click');
    await flushPromises();

    // 原底部工具栏已移除，改为右侧竖向悬浮工具栏
    expect(wrapper.find('.ml-read__bar').exists()).toBe(false);
    const dock = wrapper.find('.ml-read__dock[role="toolbar"]');
    expect(dock.exists()).toBe(true);

    const dockButtons = dock.findAll('.ml-dock-btn');
    expect(dockButtons).toHaveLength(9);
    for (const btn of dockButtons) {
      expect(btn.find('svg.ml-svg-ic').exists()).toBe(true);
      expect(btn.find('.q-tooltip-stub').text().length).toBeGreaterThan(0);
    }

    // 点击星标按钮与回复按钮验证交互
    const starBtn = dockButtons.find((b) => b.attributes('aria-label')?.includes('星标'));
    expect(starBtn).toBeDefined();
    await starBtn!.trigger('click');
    expect(markMailMessagesMock).toHaveBeenCalledWith(['om_1'], { flagged: true });

    await dockButtons[0]!.trigger('click');
    expect(wrapper.find('.composer-open-stub').exists()).toBe(true);
  });
});

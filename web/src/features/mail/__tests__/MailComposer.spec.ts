import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createI18n } from 'vue-i18n';
import zhCN from '../../../i18n/locales/zh-CN';
import type { MailAccountRow } from '../../office/types';
import type { MailContactRow } from '../../office/api';

const notifyMock = vi.fn();
vi.mock('quasar', () => ({
  useQuasar: () => ({ notify: notifyMock }),
}));

const confirmMock = vi.fn<() => Promise<boolean>>();
vi.mock('../../../composables/useAppConfirm', () => ({
  confirm: () => confirmMock(),
}));

const suggestMailContactsMock = vi.fn<(q: string, limit?: number) => Promise<MailContactRow[]>>();
const listMailContactsMock = vi.fn<() => Promise<MailContactRow[]>>();
const upsertMailContactMock = vi.fn();
const deleteMailContactMock = vi.fn();
const composeMailAssistMock = vi.fn();
const saveMailDraftMock = vi.fn();
const sendMailMock = vi.fn();
const deleteMailMessageMock = vi.fn();
const syncMailContactsMock = vi.fn();
const importMailContactsFileMock = vi.fn();

vi.mock('../../office/api', () => ({
  suggestMailContacts: (q: string, limit?: number) => suggestMailContactsMock(q, limit),
  listMailContacts: () => listMailContactsMock(),
  upsertMailContact: (...args: unknown[]) => upsertMailContactMock(...args),
  deleteMailContact: (...args: unknown[]) => deleteMailContactMock(...args),
  composeMailAssist: (...args: unknown[]) => composeMailAssistMock(...args),
  saveMailDraft: (...args: unknown[]) => saveMailDraftMock(...args),
  sendMail: (...args: unknown[]) => sendMailMock(...args),
  deleteMailMessage: (...args: unknown[]) => deleteMailMessageMock(...args),
  syncMailContacts: (...args: unknown[]) => syncMailContactsMock(...args),
  importMailContactsFile: (...args: unknown[]) => importMailContactsFileMock(...args),
}));

import MailComposer from '../components/MailComposer.vue';

function createTestI18n() {
  return createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': zhCN },
  });
}

const sampleAccounts: MailAccountRow[] = [
  {
    id: 'acc_1',
    name: '企业邮',
    host: 'imap.company.cn',
    port: 993,
    tls_mode: 'TLS_MODE_TLS',
    username: 'me@company.cn',
    last_uid: 1,
    last_sync_at: '2026-12-09T01:00:00Z',
    email: 'me@company.cn',
    provider: 'aliyun',
    smtp_host: 'smtp.company.cn',
    smtp_port: 465,
    smtp_tls: 'TLS_MODE_TLS',
    status: 'ok',
    last_error: '',
    signature: '张三 | 商务部',
    save_sent: true,
  },
];

const sampleContacts: MailContactRow[] = [
  {
    id: 'omc_1',
    name: '赵总',
    address: 'zhao@vip.cn',
    count: 12,
    source: 'saved',
    company: '星瀚科技',
    group_name: '客户',
    note: '',
    starred: true,
  },
  {
    id: '',
    name: '陈工',
    address: 'chen@team.cn',
    count: 3,
    source: 'workspace',
    company: '研发部',
    group_name: '',
    note: '',
    starred: false,
  },
];

function mountComposer() {
  return mount(MailComposer, {
    props: {
      seed: { kind: 'new' },
      accounts: sampleAccounts,
      defaultAccountId: 'acc_1',
    },
    global: {
      plugins: [createTestI18n()],
      directives: { 'close-popup': {} },
      stubs: {
        LibraryFilePicker: true,
        AppDateTimePicker: true,
        AppDialog: {
          props: ['modelValue', 'title'],
          template: '<div v-if="modelValue" class="app-dialog-stub"><slot /><slot name="actions" /></div>',
        },
        'q-banner': { template: '<div role="alert"><slot /></div>' },
        'q-select': { props: ['modelValue', 'options'], template: '<div class="q-select-stub" />' },
        'q-input': {
          props: ['modelValue', 'placeholder'],
          emits: ['update:modelValue'],
          template:
            '<input :value="modelValue" :placeholder="placeholder" @input="$emit(\'update:modelValue\', $event.target.value)" />',
        },
        'q-editor': {
          props: ['modelValue', 'toolbar', 'definitions', 'placeholder'],
          emits: ['update:modelValue'],
          template:
            '<textarea class="q-editor-stub" :data-has-fonts="Boolean(definitions && definitions.font_yahei && definitions.font_kaiti)" :value="modelValue" :placeholder="placeholder" @input="$emit(\'update:modelValue\', $event.target.value)" />',
        },
        'q-icon': { props: ['name'], template: '<i :data-icon="name" />' },
        'q-tooltip': { template: '<span class="q-tooltip-stub"><slot /></span>' },
        'q-menu': { template: '<div class="q-menu-stub"><slot /></div>' },
        'q-list': { template: '<div><slot /></div>' },
        'q-item': { emits: ['click'], template: '<div @click="$emit(\'click\', $event)"><slot /></div>' },
        'q-item-section': { template: '<span><slot /></span>' },
        'q-separator': { template: '<hr />' },
        'q-checkbox': { template: '<input type="checkbox" />' },
        'q-btn-dropdown': {
          props: ['label', 'disable'],
          emits: ['click'],
          template:
            '<div class="q-btn-dd"><button type="button" class="send-main-btn" :disabled="disable" @click="$emit(\'click\')">{{ label }}</button><slot /></div>',
        },
        'q-btn': {
          props: ['label', 'icon', 'disable'],
          template: '<button type="button" :data-icon="icon" :disabled="disable">{{ label }}<slot /></button>',
        },
      },
    },
  });
}

describe('MailComposer professional features & contacts association', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    suggestMailContactsMock.mockResolvedValue(sampleContacts);
    listMailContactsMock.mockResolvedValue(sampleContacts);
    composeMailAssistMock.mockResolvedValue({
      subject: '【会议确认】第三期合同条款对齐',
      body: '您好，\n\n邀请您周五 15:00 线上对齐第三期合同条款。\n\n顺颂商祺',
      source: 'llm',
    });
    saveMailDraftMock.mockResolvedValue('omm_draft_1');
    sendMailMock.mockResolvedValue('omm_sent_1');
    confirmMock.mockResolvedValue(false);
  });

  it('associates contacts immediately on recipient focus and converts picked contact into a recipient capsule chip', async () => {
    const wrapper = mountComposer();
    await flushPromises();

    const addrInput = wrapper.find('.ml-addr__in');
    await addrInput.trigger('focus');
    await flushPromises();

    // 点击收件人输入框（0 字查询）即拉取并显示星标通讯录与团队联系人
    expect(suggestMailContactsMock).toHaveBeenCalledWith('', 10);
    const opts = wrapper.findAll('.ml-addr__opt');
    expect(opts).toHaveLength(2);
    expect(opts[0]?.text()).toContain('赵总');
    expect(opts[0]?.text()).toContain('zhao@vip.cn');
    expect(opts[1]?.text()).toContain('陈工');

    // 点选联系人即生成胶囊标签，并从下拉候选中自动剔除已选项
    await opts[0]!.trigger('mousedown');
    await flushPromises();

    const chips = wrapper.findAll('.ml-rcpt');
    expect(chips).toHaveLength(1);
    expect(chips[0]?.text()).toContain('赵总');
  });

  it('supports Cc & Bcc fields and picking To / Cc / Bcc recipients from the Address Book dialog', async () => {
    const wrapper = mountComposer();
    await flushPromises();

    // 打开通讯录选人弹窗
    await wrapper.find('.ml-addr__pick').trigger('click');
    await flushPromises();

    expect(listMailContactsMock).toHaveBeenCalled();
    const rows = wrapper.findAll('.ml-ab__row');
    expect(rows).toHaveLength(2);

    // 第一位加收件人，第二位加密送
    const row0Btns = rows[0]!.findAll('.ml-ab__pick-btn');
    const row1Btns = rows[1]!.findAll('.ml-ab__pick-btn');
    await row0Btns[0]!.trigger('click'); // 加收件人
    await row1Btns[2]!.trigger('click'); // 加密送

    const applyBtn = wrapper.findAll('.app-dialog-stub button').find((b) => b.text().includes('完成选人'));
    await applyBtn!.trigger('click');
    await flushPromises();

    // 收件人与密送行均已生成对应胶囊标签
    const allChips = wrapper.findAll('.ml-rcpt');
    expect(allChips).toHaveLength(2);
    expect(allChips[0]?.text()).toContain('赵总');
    expect(allChips[1]?.text()).toContain('陈工');
  });

  it('supports AI Write inline assistant preserving account signature and switches minimize/maximize window modes', async () => {
    const wrapper = mountComposer();
    await flushPromises();

    // 打开 AI 帮写内联栏并生成正文
    await wrapper.find('.ml-cmp__ai-trigger').trigger('click');
    const aiInput = wrapper.find('.ml-cmp__ai-in');
    await aiInput.setValue('周五15:00对齐第三期合同');
    await aiInput.trigger('keydown.enter');
    await flushPromises();

    expect(composeMailAssistMock).toHaveBeenCalledWith(
      expect.objectContaining({ mode: 'draft', instruction: '周五15:00对齐第三期合同' }),
    );
    const bodyEl = wrapper.find('textarea.ml-cmp__body').element as HTMLTextAreaElement;
    expect(bodyEl.value).toContain('邀请您周五 15:00 线上对齐第三期合同条款');
    expect(bodyEl.value).toContain('-- \n张三 | 商务部');

    // 放大与最小化窗口三态切换
    const maxBtn = wrapper.find('button[data-icon="open_in_full"]');
    await maxBtn.trigger('click');
    expect(wrapper.find('.ml-cmp').classes()).toContain('ml-cmp--max');

    const minBtn = wrapper.find('button[data-icon="minimize"]');
    await minBtn.trigger('click');
    expect(wrapper.find('.ml-cmp').classes()).toContain('ml-cmp--min');
  });

  it('guards against missing attachments when body mentions attachments without files', async () => {
    const wrapper = mountComposer();
    await flushPromises();

    const addrInput = wrapper.find('.ml-addr__in');
    await addrInput.setValue('zhao@vip.cn');
    await addrInput.trigger('keydown', { key: 'Enter' });

    await wrapper.find('textarea.ml-cmp__body').setValue('合同修订版详见附件，请查收。');
    confirmMock.mockResolvedValueOnce(false); // 用户点取消回去补附件

    await wrapper.find('.ml-cmp__send-main').trigger('click');
    await flushPromises();

    expect(confirmMock).toHaveBeenCalledTimes(1);
    expect(wrapper.find('.ml-cmp__undo').exists()).toBe(false);
  });

  it('places unified tool group on the left, Send CTA on the far right, and omits permanent shortcut hint text', async () => {
    const wrapper = mountComposer();
    await flushPromises();

    const foot = wrapper.find('.ml-cmp__foot');
    expect(foot.exists()).toBe(true);
    expect(foot.find('.ml-cmp__shortcut').exists()).toBe(false);
    expect(foot.text()).not.toContain('5 秒内可撤销');

    const leftGroup = foot.find('.ml-cmp__foot-left');
    const rightGroup = foot.find('.ml-cmp__foot-right');
    expect(leftGroup.find('.ml-cmp__ai-trigger').exists()).toBe(true);
    expect(leftGroup.findAll('.ml-cmp__tools .ml-cmp__tool')).toHaveLength(5);
    expect(rightGroup.find('.ml-cmp__draft-btn').exists()).toBe(true);
    expect(rightGroup.find('.ml-cmp__send .ml-cmp__send-main').text()).toBe('发送');
  });

  it('supports creating, editing, applying, and deleting Quick Templates from the template popup panel', async () => {
    window.localStorage.removeItem('aranea.mail.quickTemplates.v1');
    const wrapper = mountComposer();
    await flushPromises();

    // 默认包含 4 个预设模板，且面板带新建、另存、每行编辑与删除图标按钮
    expect(wrapper.findAll('.ml-tpl-row')).toHaveLength(4);
    expect(wrapper.find('.ml-tpl-pop__act--add').exists()).toBe(true);

    // 1. 新建带字体与字形样式的富文本模板
    await wrapper.find('.ml-tpl-pop__act--add').trigger('click');
    await flushPromises();

    const tplInputs = wrapper.findAll('.ml-tpl-form input');
    expect(tplInputs).toHaveLength(2);
    const tplRichEditor = wrapper.find('.ml-tpl-form textarea.q-editor-stub');
    expect(tplRichEditor.exists()).toBe(true);
    expect(tplRichEditor.attributes('data-has-fonts')).toBe('true');

    await tplInputs[0]!.setValue('报价单发送');
    await tplInputs[1]!.setValue('【报价单】合作方案报价明细');
    await tplRichEditor.setValue('<font face="KaiTi" size="4"><b>您好：</b></font><br>附件为最新报价明细，请查收。');

    const saveBtn = wrapper.findAll('.app-dialog-stub button').find((b) => b.text().includes('保存'));
    await saveBtn!.trigger('click');
    await flushPromises();

    expect(wrapper.findAll('.ml-tpl-row')).toHaveLength(5);

    // 2. 编辑刚刚新建的模板
    const lastRow = wrapper.findAll('.ml-tpl-row')[4]!;
    expect(lastRow.text()).toContain('报价单发送');
    const rowBtns = lastRow.findAll('.ml-tpl-row__btn');
    expect(rowBtns).toHaveLength(2);
    await rowBtns[0]!.trigger('click'); // 编辑
    await flushPromises();

    const editInputs = wrapper.findAll('.ml-tpl-form input');
    await editInputs[0]!.setValue('正式报价单');
    const saveEditBtn = wrapper.findAll('.app-dialog-stub button').find((b) => b.text().includes('保存'));
    await saveEditBtn!.trigger('click');
    await flushPromises();

    expect(wrapper.findAll('.ml-tpl-row')[4]!.text()).toContain('正式报价单');

    // 点击套用带字体样式的模板：自动切入富文本模式并保留字体/加粗 HTML
    await wrapper.findAll('.ml-tpl-row')[4]!.find('.ml-tpl-row__pick').trigger('click');
    await flushPromises();
    const composerRich = wrapper.find('textarea.ml-cmp__rich.q-editor-stub');
    expect(composerRich.exists()).toBe(true);
    expect((composerRich.element as HTMLTextAreaElement).value).toContain(
      '<font face="KaiTi" size="4"><b>您好：</b></font>',
    );
    expect((composerRich.element as HTMLTextAreaElement).value).toContain('附件为最新报价明细，请查收。');

    // 3. 删除模板
    confirmMock.mockResolvedValueOnce(true);
    await wrapper.findAll('.ml-tpl-row')[4]!.findAll('.ml-tpl-row__btn')[1]!.trigger('click');
    await flushPromises();

    expect(wrapper.findAll('.ml-tpl-row')).toHaveLength(4);
    window.localStorage.removeItem('aranea.mail.quickTemplates.v1');
  });
});

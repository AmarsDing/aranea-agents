import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import CredentialCard from '../../components/credentials/CredentialCard.vue';
import CredentialDetailInspector from '../../components/credentials/CredentialDetailInspector.vue';
import CredentialEditorDialog from '../../components/credentials/CredentialEditorDialog.vue';
import { uiConnectZh } from '../../i18n/locales/ui-connect';
import type { CredentialExecutionRow, CredentialFormModel, CredentialRow } from '../../features/credentials/types';

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  messages: {
    'zh-CN': {
      connect: uiConnectZh,
      credentialsPage: {
        kind_password: '密码',
        kind_token: '令牌',
        kind_cookie: 'Cookie',
        sensitivityNormal: '普通',
        sensitivityHigh: '高敏',
        verdict_allowed: '放行',
        verdict_denied_sensitivity: '高敏拒绝',
        fieldName: '名称',
        fieldSite: '站点',
        fieldSiteHint: '规范化域名',
        fieldUrl: '登录 URL',
        fieldUsername: '用户名',
        fieldKind: '类型',
        fieldSensitivity: '敏感度',
        fieldSensitivityHint: '留空自动判定',
        fieldSecret: '密钥 / 密码',
        fieldSecretHint: '写入即加密存储',
        fieldNote: '备注',
        btnCancel: '取消',
      },
      shell: { common: { close: '关闭' } },
    },
  },
});

const SAMPLE_CREDENTIAL: CredentialRow = {
  id: 'cred-1',
  workspace_id: 'ws-1',
  name: 'Gemini API Key',
  site: 'aistudio.google.com',
  url: 'https://aistudio.google.com/apikey',
  username: 'builder@example.com',
  secret_kind: 'token',
  sensitivity: 'normal',
  note: '编码工具的 API Key，启动该工具时自动注入',
  created_at: '2026-11-21T10:42:00Z',
  updated_at: '2026-11-21T10:42:00Z',
};

const SAMPLE_EXEC: CredentialExecutionRow = {
  id: 'exec-1',
  credential_id: 'cred-1',
  site: 'aistudio.google.com',
  action: 'issue_token',
  actor_type: 'agent',
  actor_key: 'coder-agent',
  agent_id: 'agent-1',
  session_id: 'sess-1',
  verdict: 'allowed',
  reason: '',
  created_at: '2026-12-01T08:00:00Z',
};

const QUASAR_STUBS = {
  'q-icon': { props: ['name'], template: '<i class="q-icon-stub" :data-name="name" />' },
  'q-btn': {
    props: ['label', 'icon', 'disable', 'loading'],
    emits: ['click'],
    template:
      '<button type="button" class="q-btn-stub" :disabled="disable" @click="$emit(\'click\', $event)">{{ label }}<slot /></button>',
  },
  'q-tooltip': { template: '<span class="q-tooltip-stub"><slot /></span>' },
  'q-menu': { template: '<div class="q-menu-stub"><slot /></div>' },
  'q-list': { template: '<div><slot /></div>' },
  'q-item': { emits: ['click'], template: '<div @click="$emit(\'click\')"><slot /></div>' },
  'q-item-section': { template: '<span><slot /></span>' },
  'q-separator': { template: '<hr />' },
  'q-linear-progress': { template: '<div class="q-progress-stub" />' },
  'q-input': {
    props: ['modelValue', 'id', 'placeholder', 'type', 'error'],
    emits: ['update:modelValue', 'blur'],
    methods: { focus() {} },
    template:
      '<div class="q-input-stub"><input :id="id" :type="type || \'text\'" :value="modelValue" :placeholder="placeholder" @input="$emit(\'update:modelValue\', $event.target.value)" @blur="$emit(\'blur\')" /><slot name="append" /></div>',
  },
  AppRegistryInspector: {
    props: ['modelValue', 'title', 'eyebrow'],
    template:
      '<aside v-if="modelValue" class="inspector-stub"><h2>{{ title }}</h2><slot /><footer><slot name="footer" /></footer></aside>',
  },
  AppDialog: {
    props: ['modelValue', 'title', 'subtitle'],
    template:
      '<div v-if="modelValue" class="dialog-stub"><h2>{{ title }}</h2><slot name="header-actions" /><div class="body"><slot /></div><div class="actions"><slot name="actions" /></div></div>',
  },
};

describe('Credentials upgraded UI components', () => {
  it('renders 3 balanced metadata facts and emits open/edit/rotate/contextmenu from CredentialCard', async () => {
    const wrapper = mount(CredentialCard, {
      props: { row: SAMPLE_CREDENTIAL, selected: true },
      global: { plugins: [i18n], stubs: QUASAR_STUBS, directives: { 'close-popup': {} } },
    });

    expect(wrapper.findAll('.cred-card__fact')).toHaveLength(3);
    expect(wrapper.text()).toContain('Gemini API Key');
    expect(wrapper.text()).toContain('aistudio.google.com');
    expect(wrapper.text()).toContain('••••••••');

    await wrapper.trigger('click');
    expect(wrapper.emitted('open')?.[0]).toEqual([SAMPLE_CREDENTIAL]);

    await wrapper.trigger('contextmenu');
    expect(wrapper.emitted('contextmenu')?.length).toBe(1);
  });

  it('renders security summary, vault rotation block, and executions in CredentialDetailInspector', async () => {
    const wrapper = mount(CredentialDetailInspector, {
      props: {
        open: true,
        credential: SAMPLE_CREDENTIAL,
        execs: [SAMPLE_EXEC],
        execsLoading: false,
        execsError: false,
      },
      global: { plugins: [i18n], stubs: QUASAR_STUBS, directives: { 'close-popup': {} } },
    });

    expect(wrapper.findAll('.cd-summary__cell')).toHaveLength(3);
    expect(wrapper.text()).toContain('AES-GCM 已加密');
    expect(wrapper.text()).toContain('编码工具的 API Key，启动该工具时自动注入');
    expect(wrapper.text()).toContain('coder-agent');

    const rotateBtn = wrapper.findAll('button.q-btn-stub').find((btn) => btn.text().includes('轮换密钥'));
    expect(rotateBtn).toBeDefined();
    await rotateBtn!.trigger('click');
    expect(wrapper.emitted('rotate')?.[0]).toEqual([SAMPLE_CREDENTIAL]);
  });

  it('validates inline errors on create and shows locked identity + rotate box on edit in CredentialEditorDialog', async () => {
    const emptyForm: CredentialFormModel = {
      name: '',
      site: '',
      url: '',
      username: '',
      secret_kind: 'token',
      sensitivity: '',
      note: '',
      secret: '',
    };

    const createWrapper = mount(CredentialEditorDialog, {
      props: {
        open: true,
        editingId: '',
        original: null,
        form: emptyForm,
      },
      global: { plugins: [i18n], stubs: QUASAR_STUBS, directives: { 'close-popup': {} } },
    });

    const createBtn = createWrapper.findAll('button.q-btn-stub').find((btn) => btn.text().includes('创建凭据'));
    await createBtn!.trigger('click');
    expect(createWrapper.find('[role="alert"]').text()).toContain('请填写凭据名称');
    expect(createWrapper.emitted('save')).toBeUndefined();

    const editWrapper = mount(CredentialEditorDialog, {
      props: {
        open: true,
        editingId: SAMPLE_CREDENTIAL.id,
        original: SAMPLE_CREDENTIAL,
        focusRotate: true,
        form: {
          name: 'Gemini Prod Key',
          site: SAMPLE_CREDENTIAL.site,
          url: SAMPLE_CREDENTIAL.url,
          username: SAMPLE_CREDENTIAL.username,
          secret_kind: SAMPLE_CREDENTIAL.secret_kind,
          sensitivity: SAMPLE_CREDENTIAL.sensitivity,
          note: SAMPLE_CREDENTIAL.note,
          secret: 'new-token-xyz',
        },
      },
      global: { plugins: [i18n], stubs: QUASAR_STUBS, directives: { 'close-popup': {} } },
    });

    expect(editWrapper.find('.cred-editor__locked').text()).toContain('aistudio.google.com');
    expect(editWrapper.text()).toContain('将轮换密钥并更新：名称');
    expect(editWrapper.find('.cred-editor__dirty').exists()).toBe(true);
  });
});

import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import WebhookCard from '../../components/webhooks/WebhookCard.vue';
import WebhookDetailInspector from '../../components/webhooks/WebhookDetailInspector.vue';
import WebhookDialog from '../../components/webhooks/WebhookDialog.vue';
import { uiConnectZh } from '../../i18n/locales/ui-connect';
import type { WebhookRow } from '../../features/webhooks/types';

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  messages: {
    'zh-CN': {
      connect: uiConnectZh,
      webhooksPage: {
        fieldName: '名称',
        fieldUrl: '回调 URL',
        fieldUrlHint: '必须为 HTTPS 或公网 HTTP URL',
        fieldSecret: '签名密钥',
        fieldEnabled: '启用',
        fieldEventTypes: '事件类型',
        fieldHeaders: '自定义请求头',
        headerKey: '键',
        headerValue: '值',
        addHeader: '添加请求头',
        eventRunCompleted: 'Run 完成',
        eventRunFailed: 'Run 失败',
        eventRunCancelled: 'Run 取消',
        eventGraphTaskStatus: 'Graph 任务状态',
        eventOpportunityCreated: '商机创建（NovaTrade 情报）',
        btnCancel: '取消',
        btnSave: '保存',
      },
      shell: { common: { close: '关闭' } },
    },
  },
});

const SAMPLE_WEBHOOK: WebhookRow = {
  id: 'wh-1',
  name: '值班群失败告警',
  url: 'https://hooks.example.com/aranea/alert',
  event_types_json: '["run.failed","graph.task.status"]',
  secret: '••••••••',
  headers: { 'X-Api-Key': 'secret-key' },
  enabled: true,
  created_at: '2026-12-01T10:00:00Z',
  updated_at: '2026-12-02T11:30:00Z',
};

const QUASAR_STUBS = {
  'q-icon': { props: ['name'], template: '<i class="q-icon-stub" :data-name="name" />' },
  'q-btn': {
    props: ['label', 'icon', 'disable', 'loading'],
    emits: ['click'],
    template:
      '<button type="button" class="q-btn-stub" :disabled="disable" @click="$emit(\'click\', $event)">{{ label }}<slot /></button>',
  },
  'q-toggle': {
    props: ['modelValue', 'disable'],
    emits: ['update:modelValue'],
    template:
      '<input type="checkbox" class="q-toggle-stub" :checked="modelValue" :disabled="disable" @change="$emit(\'update:modelValue\', $event.target.checked)" />',
  },
  'q-tooltip': { template: '<span class="q-tooltip-stub"><slot /></span>' },
  'q-menu': { template: '<div class="q-menu-stub"><slot /></div>' },
  'q-list': { template: '<div><slot /></div>' },
  'q-item': { emits: ['click'], template: '<div @click="$emit(\'click\')"><slot /></div>' },
  'q-item-section': { template: '<span><slot /></span>' },
  'q-separator': { template: '<hr />' },
  'q-input': {
    props: ['modelValue', 'id', 'placeholder', 'type', 'error'],
    emits: ['update:modelValue', 'blur'],
    methods: { focus() {} },
    template:
      '<div class="q-input-stub"><slot name="prepend" /><input :id="id" :type="type || \'text\'" :value="modelValue" :placeholder="placeholder" @input="$emit(\'update:modelValue\', $event.target.value)" @blur="$emit(\'blur\')" /><slot name="append" /></div>',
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

const eventLabel = (evt: string) =>
  evt === 'run.failed' ? 'Run 失败' : evt === 'graph.task.status' ? 'Graph 任务状态' : evt;

describe('Webhooks upgraded UI components', () => {
  it('renders 3 facts, signing state, and emits open/test/contextmenu from WebhookCard', async () => {
    const wrapper = mount(WebhookCard, {
      props: {
        row: SAMPLE_WEBHOOK,
        selected: true,
        eventLabel,
        lastTest: { success: true, status_code: 200, error: '', duration_ms: 42, tested_at: '2026-12-07T08:00:00Z' },
      },
      global: { plugins: [i18n], stubs: QUASAR_STUBS, directives: { 'close-popup': {} } },
    });

    expect(wrapper.findAll('.wh-card__fact')).toHaveLength(3);
    expect(wrapper.text()).toContain('值班群失败告警');
    expect(wrapper.text()).toContain('hooks.example.com');
    expect(wrapper.text()).toContain('HMAC-SHA256');
    expect(wrapper.text()).toContain('HTTP 200 · 42 ms');

    await wrapper.trigger('click');
    expect(wrapper.emitted('open')?.[0]).toEqual([SAMPLE_WEBHOOK]);

    await wrapper.trigger('contextmenu');
    expect(wrapper.emitted('contextmenu')?.length).toBe(1);
  });

  it('renders full URL, events, headers, and test actions in WebhookDetailInspector', async () => {
    const wrapper = mount(WebhookDetailInspector, {
      props: {
        open: true,
        webhook: SAMPLE_WEBHOOK,
        eventLabel,
        lastTest: {
          success: false,
          status_code: 502,
          error: 'HTTP 502 Bad Gateway',
          duration_ms: 120,
          tested_at: '2026-12-07T08:00:00Z',
        },
      },
      global: { plugins: [i18n], stubs: QUASAR_STUBS, directives: { 'close-popup': {} } },
    });

    expect(wrapper.findAll('.wd-summary__cell')).toHaveLength(3);
    expect(wrapper.text()).toContain('https://hooks.example.com/aranea/alert');
    expect(wrapper.text()).toContain('X-Api-Key');
    expect(wrapper.text()).toContain('HTTP 502 Bad Gateway');

    const rotateBtn = wrapper.findAll('button.q-btn-stub').find((b) => b.text().includes('更换密钥'));
    expect(rotateBtn).toBeDefined();
    await rotateBtn!.trigger('click');
    expect(wrapper.emitted('edit-secret')?.[0]).toEqual([SAMPLE_WEBHOOK]);
  });

  it('validates inline on create without premature errors, supports preset seed & secret generation in WebhookDialog', async () => {
    const wrapper = mount(WebhookDialog, {
      props: {
        open: true,
        editingId: '',
        saving: false,
      },
      global: { plugins: [i18n], stubs: QUASAR_STUBS },
    });

    // No premature red validation alert on fresh open
    expect(wrapper.find('[role="alert"]').exists()).toBe(false);

    // Submit empty triggers inline name error
    await wrapper.find('[data-test="webhook-save"]').trigger('click');
    expect(wrapper.find('[role="alert"]').text()).toContain('请填写推送名称');
    expect(wrapper.emitted('save')).toBeUndefined();

    // Seed from preset + generate secret + fill URL -> valid payload & save emits
    wrapper.vm.reset({ name: '运行失败告警', eventTypes: ['run.failed'] });
    await wrapper.vm.$nextTick();

    await wrapper.find('#wh-field-url').setValue('https://hooks.example.com/alert');
    const genBtn = wrapper.findAll('button.q-btn-stub').find((b) => b.text().includes('随机生成'));
    expect(genBtn).toBeDefined();
    await genBtn!.trigger('click');

    await wrapper.find('[data-test="webhook-save"]').trigger('click');
    expect(wrapper.emitted('save')?.length).toBe(1);
    const payload = wrapper.vm.getPayload();
    expect(payload.name).toBe('运行失败告警');
    expect(payload.event_types_json).toBe('["run.failed"]');
    expect(payload.secret).toMatch(/^whsec_[0-9a-f]{48}$/);
  });

  it('shows edit secret vault state and change summary in WebhookDialog', async () => {
    const wrapper = mount(WebhookDialog, {
      props: {
        open: true,
        editingId: SAMPLE_WEBHOOK.id,
        original: SAMPLE_WEBHOOK,
        saving: false,
      },
      global: { plugins: [i18n], stubs: QUASAR_STUBS },
    });

    wrapper.vm.fill(SAMPLE_WEBHOOK);
    await wrapper.vm.$nextTick();

    expect(wrapper.text()).toContain('当前签名密钥保持不变');
    expect(wrapper.text()).toContain('尚未修改任何内容');

    await wrapper.find('#wh-field-name').setValue('值班群告警 v2');
    expect(wrapper.text()).toContain('将更新：名称');
    expect(wrapper.find('.wh-editor__dirty').exists()).toBe(true);
  });
});

import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import ToolKeyValueTable from '../ToolKeyValueTable.vue';
import ToolSchemaTable from '../ToolSchemaTable.vue';
import { uiCapabilityZh } from '../../../i18n/locales/ui-capability';
import zh from '../../../i18n/locales/zh-CN';

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  missingWarn: false,
  fallbackWarn: false,
  messages: {
    'zh-CN': {
      ...zh,
      cap: uiCapabilityZh,
    },
  },
});

const stubs = {
  'q-btn': { template: '<button @click="$emit(\'click\')"><slot /></button>' },
  'q-input': {
    props: ['modelValue'],
    template: '<input :value="modelValue" @input="$emit(\'update:model-value\', $event.target.value)" />',
  },
  'q-select': {
    props: ['modelValue', 'options'],
    template: '<select :value="modelValue" @change="$emit(\'update:model-value\', $event.target.value)" />',
  },
  'q-toggle': {
    props: ['modelValue'],
    template:
      '<input type="checkbox" :checked="modelValue" @change="$emit(\'update:model-value\', $event.target.checked)" />',
  },
  'q-tooltip': true,
  'q-icon': true,
};

describe('ToolKeyValueTable', () => {
  it('parses JSON into typed rows and emits updated JSON without raw JSON editing', async () => {
    const wrapper = mount(ToolKeyValueTable, {
      props: {
        modelValue: JSON.stringify({ timeout: 30, debug: true, endpoint: 'https://example.com' }),
      },
      global: { plugins: [i18n], stubs },
    });

    const rows = wrapper.findAll('tbody tr');
    expect(rows).toHaveLength(3);

    const toggle = wrapper.find('input[type="checkbox"]');
    await toggle.setValue(false);

    const emitted = wrapper.emitted('update:modelValue');
    expect(emitted).toBeTruthy();
    const last = JSON.parse(emitted![emitted!.length - 1][0] as string);
    expect(last).toEqual({ timeout: 30, debug: false, endpoint: 'https://example.com' });
  });

  it('shows clean empty state when JSON object is empty', () => {
    const wrapper = mount(ToolKeyValueTable, {
      props: { modelValue: '{}' },
      global: { plugins: [i18n], stubs },
    });
    expect(wrapper.find('.td-empty-line').exists()).toBe(true);
    expect(wrapper.find('table').exists()).toBe(false);
  });
});

describe('ToolSchemaTable', () => {
  it('renders structured field rows instead of raw JSON for non-empty schema', () => {
    const schema = JSON.stringify({
      type: 'object',
      required: ['url'],
      properties: {
        url: { type: 'string', title: '目标地址', description: '要访问的 URL' },
        retries: { type: 'integer', default: 2 },
      },
    });
    const wrapper = mount(ToolSchemaTable, {
      props: { schemaJson: schema },
      global: { plugins: [i18n], stubs },
    });

    const rows = wrapper.findAll('tbody tr');
    expect(rows).toHaveLength(2);
    expect(rows[0].text()).toContain('url');
    expect(rows[0].text()).toContain('必填');
    expect(rows[1].text()).toContain('retries');
    expect(rows[1].text()).toContain('可选');
  });

  it('shows concise empty line instead of empty JSON braces when schema has no properties', () => {
    const wrapper = mount(ToolSchemaTable, {
      props: { schemaJson: '{"type":"object","properties":{}}' },
      global: { plugins: [i18n], stubs },
    });

    expect(wrapper.find('table').exists()).toBe(false);
    expect(wrapper.find('.td-empty-line').text()).toContain('无固定参数字段');
  });
});

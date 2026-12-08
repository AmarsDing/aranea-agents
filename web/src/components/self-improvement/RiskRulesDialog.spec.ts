import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import RiskRulesDialog from './RiskRulesDialog.vue';

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  messages: {
    'zh-CN': {
      selfImprovementPage: {
        rules: {
          title: '风险分级规则',
          subtitle: '说明',
          lowMax: '低风险上限',
          lowMaxHint: '默认 {value}',
          mediumMax: '中风险上限',
          mediumMaxHint: '默认 {value}',
          quota: '日配额',
          quotaHint: '默认 {value}',
          globs: '核心路径',
          globsHint: '每行一条',
          effective: '当前生效',
          effectiveSummary: '{low}/{medium}/{quota}',
          quotaModeManual: '全人工审批模式',
          quotaModeAuto: '自动上限 {quota} 次/日',
          cancel: '取消',
          save: '保存',
          errNegative: '阈值不能为负数或非整数',
          errLowGtMedium: '低风险上限不能大于中风险上限',
        },
      },
    },
  },
});

const stubs = {
  AppDialog: {
    props: ['modelValue', 'title', 'size'],
    template: '<div :data-size="size"><slot name="header-actions" /><slot /><slot name="actions" /></div>',
  },
  'q-input': {
    props: ['modelValue', 'id', 'type'],
    emits: ['update:modelValue'],
    template:
      '<input :id="id" :value="modelValue" @input="$emit(\'update:modelValue\', type === \'number\' ? Number($event.target.value) : $event.target.value)" />',
  },
  'q-btn': {
    props: ['label', 'disable'],
    emits: ['click'],
    template: '<button type="button" :disabled="disable" @click="$emit(\'click\')">{{ label }}</button>',
  },
  'q-icon': true,
  'q-tooltip': true,
};

describe('RiskRulesDialog', () => {
  const defaultConfigured = { lowMaxLines: 0, mediumMaxLines: 0, corePathGlobs: [], dailyAutoQuota: 0 };
  const defaultEffective = { lowMaxLines: 100, mediumMaxLines: 300, corePathGlobs: ['internal/**'], dailyAutoQuota: 0 };

  it('catches low=500 with medium=0 against effective default 300 and renders role=alert', async () => {
    const wrapper = mount(RiskRulesDialog, {
      props: { modelValue: true, configured: defaultConfigured, effective: defaultEffective },
      global: { plugins: [i18n], stubs },
    });

    await wrapper.find('#si-risk-low').setValue('500');
    const alert = wrapper.find('[role="alert"]');
    expect(alert.exists()).toBe(true);
    expect(alert.text()).toContain('低风险上限不能大于中风险上限');
  });

  it('catches non-integer values and disables submit', async () => {
    const wrapper = mount(RiskRulesDialog, {
      props: { modelValue: true, configured: defaultConfigured, effective: defaultEffective },
      global: { plugins: [i18n], stubs },
    });

    await wrapper.find('#si-risk-low').setValue('12.5');
    expect(wrapper.find('[role="alert"]').exists()).toBe(true);
    const saveBtn = wrapper.findAll('button').find((b) => b.text() === '保存');
    expect(saveBtn?.attributes('disabled')).toBeDefined();
  });

  it('uses size=md and .app-hint-btn tooltips instead of permanent hint walls', () => {
    const wrapper = mount(RiskRulesDialog, {
      props: { modelValue: true, configured: defaultConfigured, effective: defaultEffective },
      global: { plugins: [i18n], stubs },
    });

    expect(wrapper.find('[data-size="md"]').exists()).toBe(true);
    expect(wrapper.findAll('.app-hint-btn').length).toBeGreaterThanOrEqual(5);
  });
});

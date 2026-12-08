import { afterEach, describe, expect, it, vi } from 'vitest';
import { mount, type VueWrapper } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import MonitorAlertRules from '../MonitorAlertRules.vue';
import type { AlertMetricInfo, MonitorAlertRule } from '../../../features/monitor/types';

const stubs = {
  'q-icon': { template: '<i />' },
  'q-tooltip': { template: '<span><slot /></span>' },
  'q-spinner': { template: '<span />' },
  'q-spinner-dots': { template: '<span />' },
  'q-slide-transition': { template: '<div><slot /></div>' },
  'q-toggle': {
    props: ['modelValue'],
    emits: ['update:modelValue'],
    template:
      '<input type="checkbox" :checked="modelValue" @change="$emit(\'update:modelValue\', $event.target.checked)" />',
  },
  'q-input': {
    props: ['modelValue', 'placeholder', 'ariaLabel', 'type'],
    emits: ['update:modelValue'],
    template:
      '<div><input :type="type || \'text\'" :value="modelValue" :placeholder="placeholder" @input="$emit(\'update:modelValue\', $event.target.value)" /><slot name="append" /></div>',
  },
  'q-select': {
    props: ['modelValue', 'options'],
    emits: ['update:modelValue'],
    template:
      '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"><option v-for="o in options" :key="o.value" :value="o.value">{{ o.label }}</option></select>',
  },
  'q-btn': {
    props: ['label', 'icon', 'disable', 'to'],
    emits: ['click'],
    template:
      '<button type="button" :disabled="Boolean(disable)" :data-icon="icon" :data-to="to" @click="$emit(\'click\')">{{ label || icon }}</button>',
  },
};

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  messages: {
    'zh-CN': {
      common: { cancel: '取消' },
      settingsPage: { unsavedChanges: '未保存修改' },
      ops: {
        common: { all: '全部', reset: '重置', loading: '加载中', refresh: '刷新' },
        health: { rulesTitle: '告警规则', rulesCreateFromMetric: '新建规则', rulesUnsavedConfirm: '放弃？' },
      },
      monitorPage: {
        alerts: {
          title: '告警规则',
          subtitle: '说明',
          add: '新增规则',
          refresh: '刷新',
          save: '保存',
          discard: '撤销未保存修改',
          goHealth: '健康与告警',
          noChanges: '暂无未保存修改',
          searchPlaceholder: '搜索',
          filterAria: '筛选',
          copySuffix: '副本',
          emptyRules: '暂无规则',
          emptyFiltered: '无匹配',
          summary: { total: '共', firing: '触发中', enabled: '已启用', disabled: '已停用' },
          validation: {
            nameRequired: '缺名称',
            metricRequired: '缺指标',
            thresholdPositive: '阈值须大于0',
            thresholdRatioMax: '比率不超过1',
            windowRange: '窗口超范围',
            cooldownNonNegative: '冷却非负',
            reminderNonNegative: '提醒非负',
            webhookInvalid: 'Webhook无效',
          },
          catalog: {
            title: '可监控指标',
            subtitle: '目录',
            suggested: '建议 {threshold} / {window}m',
            coverage: '{covered}/{total}',
            openDirectory: '打开目录',
            ruleCount: '已建 {n} 条',
            uncovered: '未覆盖',
            unitRatio: '比率',
            unitCount: '计数',
            empty: '无指标',
          },
          rule: {
            monitorSection: '监控条件',
            notifySection: '通知方式',
            name: '规则名称',
            metric: '监控指标',
            unknownMetric: '未收录',
            currentValue: '当前值',
            threshold: '触发阈值',
            thresholdShort: '阈值',
            thresholdRatioHint: '{value}%',
            useSuggested: '用建议值',
            window: '窗口',
            windowHint: '分钟',
            severity: '级别',
            webhook: 'Webhook',
            channel: '渠道',
            cooldown: '冷却',
            cooldownHint: '冷却提示',
            reminder: '提醒间隔',
            reminderHint: '提醒提示',
            notifyHint: '通知提示',
            lastFiredAt: '上次 {time} ({value})',
            recoveredAt: '恢复 {time}',
            duplicate: '复制规则',
            delete: '删除',
            enabled: '启用',
            state: { ok: '正常', firing: '触发中', disabled: '已停用', unknown: '未知指标' },
          },
          severity: { info: '提示', warning: '警告', critical: '严重' },
          metrics: {
            runner_error_rate: { name: '运行失败率', description: '失败比例' },
          },
        },
      },
    },
  },
});

const metrics: AlertMetricInfo[] = [
  {
    key: 'runner.error_rate',
    name: 'Runner error rate',
    description: 'Failure share',
    unit: 'ratio',
    default_window_minutes: 60,
    suggested_threshold: 0.25,
    current_value: 0.3,
    evaluated_at: '2026-12-07T00:00:00Z',
  },
];

const rules: MonitorAlertRule[] = [
  {
    id: 'r-1',
    name: '运行失败率过高',
    metric_key: 'runner.error_rate',
    threshold: 0.25,
    window_minutes: 60,
    enabled: true,
    severity: 'warning',
    notify_webhook_url: '',
    notify_channel_id: '',
    cooldown_minutes: 60,
    reminder_minutes: 30,
    firing_state: 'firing',
  },
];

const wrappers: VueWrapper[] = [];
afterEach(() => {
  for (const w of wrappers.splice(0)) w.unmount();
});

describe('MonitorAlertRules', () => {
  it('未修改时禁用保存；复制规则后变脏并携带 reminder_minutes 上抛 save', async () => {
    const confirmRemove = vi.fn().mockResolvedValue(true);
    const wrapper = mount(MonitorAlertRules, {
      props: {
        rules,
        metrics,
        channelOptions: [],
        loading: false,
        saving: false,
        metricsLoading: false,
        confirmRemove,
        showHealthLink: true,
      },
      global: { plugins: [i18n], stubs },
    });
    wrappers.push(wrapper);

    // 初始干净态：保存按钮禁用
    const saveBtn = wrapper.get('button[data-icon="save"]');
    expect(saveBtn.attributes('disabled')).toBeDefined();

    // 展示前往健康与告警的快捷入口
    expect(wrapper.find('button[data-to="/monitor/health"]').exists()).toBe(true);

    // 复制规则 → 2 条规则且可保存
    await wrapper.get('button[data-icon="content_copy"]').trigger('click');
    expect(wrapper.findAll('article.monitor-alert-rule-row')).toHaveLength(2);
    expect(wrapper.get('button[data-icon="save"]').attributes('disabled')).toBeUndefined();

    // 保存上抛两条规则，并保留 reminder_minutes
    await wrapper.get('button[data-icon="save"]').trigger('click');
    const emitted = wrapper.emitted('save');
    expect(emitted).toBeTruthy();
    const savedRules = emitted![0][0] as MonitorAlertRule[];
    expect(savedRules).toHaveLength(2);
    expect(savedRules[0].reminder_minutes).toBe(30);
    expect(savedRules[1].id).toBe('');
    expect(savedRules[1].name).toContain('副本');
  });

  it('存在非法比率阈值时阻止保存并在卡片内提示错误', async () => {
    const wrapper = mount(MonitorAlertRules, {
      props: {
        rules: [{ ...rules[0], threshold: 25 }],
        metrics,
        channelOptions: [],
        loading: false,
        saving: false,
        metricsLoading: false,
        confirmRemove: vi.fn().mockResolvedValue(true),
      },
      global: { plugins: [i18n], stubs },
    });
    wrappers.push(wrapper);

    expect(wrapper.get('button[data-icon="save"]').attributes('disabled')).toBeDefined();
    expect(wrapper.get('[role="alert"]').text()).toContain('比率不超过1');
  });
});

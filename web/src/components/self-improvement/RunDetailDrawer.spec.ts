import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import { createI18n } from 'vue-i18n';
import RunDetailDrawer from './RunDetailDrawer.vue';
import type { SIRunDetail } from '../../features/self-improvement/types';

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  messages: {
    'zh-CN': {
      ops: { si: { expandLog: '展开完整日志', collapseLog: '收起日志' } },
      selfImprovementPage: {
        drawerClose: '关闭',
        actionRefreshDetail: '刷新详情',
        copyDiff: '复制 Diff',
        diffFilesCount: '{files} 文件',
        landingHintBranch: '代码补丁仅落独立分支',
        landingHintTree: '配置补丁先快照后应用',
        tabOverview: '概览',
        tabDiagnosis: '诊断',
        tabGates: '验证',
        tabDiff: 'Diff',
        fieldBaseRef: 'Base Ref',
        fieldBranch: '分支',
        fieldAttempts: '尝试',
        fieldDiff: '变更',
        fieldAppliedCommit: '提交',
        fieldApprovedBy: '审批人',
        fieldObserveUntil: '观察',
        fieldCreated: '创建',
        fieldClosedReason: '原因',
        diffSummary: '{files} +{additions}/-{deletions}',
        govTitle: '治理',
        govEmpty: '空',
        diagTitle: '诊断',
        diagEmpty: '空',
        criticTitle: '审查',
        criticEmpty: '空',
        gatesEmpty: '空',
        gateSkipped: '跳过',
        diffEmpty: '空',
        actionApprove: '批准',
        actionReject: '拒绝',
        status: { awaiting_governance: '待审批' },
        risk: { high: '高风险' },
        trigger: { error_cluster: '错误聚簇' },
        kind: { code: '代码' },
        gate: { g1_build: 'G1 编译' },
        lifecycle: {
          observe: '观察',
          diagnose: '归因',
          patch: '修补',
          verify: '验证',
          govern: '审批',
          apply: '落盘',
          observe_window: '24h观察',
        },
      },
    },
  },
});

function makeRun(id: string): SIRunDetail {
  return {
    id,
    suggestionId: 'sug-1',
    status: 'awaiting_governance',
    triggerSource: 'error_cluster',
    patchKind: 'code',
    riskLevel: 'high',
    baseRef: 'main',
    branch: 'si/1',
    diffStats: { files: 1, additions: 2, deletions: 1 },
    attempts: 1,
    approvedBy: '',
    appliedCommit: '',
    observeUntil: '',
    closedReason: '',
    createdAt: '2026-07-31T00:00:00Z',
    updatedAt: '2026-07-31T00:00:00Z',
    diff: '',
    diagnosis: null,
    verificationReport: [
      { gate: 'g1_build', passed: false, skipped: false, output: 'line1\nline2\nline3\nline4', durationMs: 500 },
    ],
    criticReport: null,
    governance: null,
  };
}

const stubs = {
  teleport: true,
  'q-drawer': { props: ['modelValue', 'width'], template: '<div :data-width="width"><slot /></div>' },
  'q-tabs': {
    props: ['modelValue'],
    emits: ['update:modelValue'],
    template: '<div class="tabs-stub" :data-tab="modelValue"><slot /></div>',
  },
  'q-tab': { props: ['name', 'label'], template: '<button type="button" :data-tab-btn="name">{{ label }}</button>' },
  'q-tab-panels': { props: ['modelValue'], template: '<div><slot /></div>' },
  'q-tab-panel': { props: ['name'], template: '<div :data-panel="name"><slot /></div>' },
  'q-list': { template: '<div><slot /></div>' },
  'q-item': { template: '<div><slot /></div>' },
  'q-item-section': { template: '<div><slot /></div>' },
  'q-item-label': { template: '<div><slot /></div>' },
  'q-chip': { template: '<span><slot /></span>' },
  'q-btn': {
    props: ['label', 'disable', 'ariaLabel'],
    emits: ['click'],
    template:
      '<button type="button" :disabled="disable" :aria-label="ariaLabel" @click="$emit(\'click\')">{{ label }}<slot /></button>',
  },
  'q-icon': true,
  'q-tooltip': true,
  'q-inner-loading': true,
};

describe('RunDetailDrawer', () => {
  it('closes on Escape key when open and idle, and blocks Escape when actionRunning', async () => {
    const wrapper = mount(RunDetailDrawer, {
      props: { open: true, run: makeRun('run-1'), loading: false, actionRunning: '' },
      global: { plugins: [i18n], stubs },
    });

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    expect(wrapper.emitted('update:open')?.[0]).toEqual([false]);

    await wrapper.setProps({ actionRunning: 'approve' });
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    expect(wrapper.emitted('update:open')).toHaveLength(1);
    wrapper.unmount();
  });

  it('toggles gate log expansion and disables action buttons while actionRunning', async () => {
    const wrapper = mount(RunDetailDrawer, {
      props: { open: true, run: makeRun('run-1'), loading: false, actionRunning: 'approve' },
      global: { plugins: [i18n], stubs },
    });

    // Gate output starts clamped and expands on toggle
    expect(wrapper.find('.si-run-gate-output--clamped').exists()).toBe(true);
    const toggleBtn = wrapper.findAll('button').find((b) => b.text().includes('展开完整日志'));
    expect(toggleBtn).toBeTruthy();
    await toggleBtn?.trigger('click');
    expect(wrapper.find('.si-run-gate-output--clamped').exists()).toBe(false);
    expect(wrapper.text()).toContain('收起日志');

    // Action buttons disabled while actionRunning is truthy
    const approveBtn = wrapper.findAll('button').find((b) => b.text().includes('批准'));
    const rejectBtn = wrapper.findAll('button').find((b) => b.text().includes('拒绝'));
    expect(approveBtn?.attributes('disabled')).toBeDefined();
    expect(rejectBtn?.attributes('disabled')).toBeDefined();

    // Switching run.id resets expanded state
    await wrapper.setProps({ run: makeRun('run-2') });
    expect(wrapper.find('.si-run-gate-output--clamped').exists()).toBe(true);
    wrapper.unmount();
  });
});

import { describe, it, expect } from 'vitest';
import {
  createSIRunColumns,
  resolveSIErrorMessage,
  siGateColor,
  siGateIcon,
  siImpactLabel,
  siIsCodeBranchKind,
  siLifecycleSteps,
  siRuleHitLabel,
  siRunSummary,
  siTriggerColor,
} from './selfImprovementUi';

describe('resolveSIErrorMessage', () => {
  it('优先使用后端 Kratos envelope 的 message（如 409 冲突）', () => {
    const axiosLike = {
      response: { status: 409, data: { code: 409, message: 'run not in controllable state' } },
      message: 'Request failed with status code 409',
    };
    expect(resolveSIErrorMessage(axiosLike)).toBe('run not in controllable state');
  });

  it('envelope message 非字符串时回退 Error.message', () => {
    const axiosLike = {
      response: { status: 500, data: { code: 500 } },
      message: 'Request failed with status code 500',
    };
    expect(resolveSIErrorMessage(axiosLike)).toBe('Request failed with status code 500');
  });

  it('普通 Error 返回其 message', () => {
    expect(resolveSIErrorMessage(new Error('网络超时'))).toBe('网络超时');
  });

  it('非 Error 值字符串化', () => {
    expect(resolveSIErrorMessage('plain failure')).toBe('plain failure');
    expect(resolveSIErrorMessage(42)).toBe('42');
  });
});

describe('siGate presentation', () => {
  it('skipped 门禁用中性图标，不显示通过/失败', () => {
    expect(siGateIcon(false, true)).toBe('remove_circle_outline');
    expect(siGateColor(false, true)).toBe('grey-6');
    expect(siGateIcon(true, false)).toBe('check_circle');
    expect(siGateIcon(false, false)).toBe('cancel');
  });
});

describe('createSIRunColumns', () => {
  it('ID 列使用 ops.si.colId 国际化键而非硬编码', () => {
    const cols = createSIRunColumns((key) => `i18n:${key}`);
    expect(cols[0].name).toBe('id');
    expect(cols[0].label).toBe('i18n:ops.si.colId');
  });
});

describe('business semantics helpers', () => {
  const t = (key: string) => key;

  it('recognizes orchestration_trace trigger color and code-branch patch kinds', () => {
    expect(siTriggerColor('orchestration_trace')).toBe('cyan');
    expect(siIsCodeBranchKind('code')).toBe(true);
    expect(siIsCodeBranchKind('test')).toBe(true);
    expect(siIsCodeBranchKind('config')).toBe(false);
    expect(siIsCodeBranchKind('prompt')).toBe(false);
  });

  it('maps lifecycle steps accurately across active, error, record_only, and closed states', () => {
    const awaiting = siLifecycleSteps(t, 'awaiting_governance');
    expect(awaiting[3].state).toBe('done');
    expect(awaiting[4].state).toBe('active');
    expect(awaiting[5].state).toBe('pending');

    const failedVerify = siLifecycleSteps(t, 'verify_failed');
    expect(failedVerify[3].state).toBe('error');

    const recordOnly = siLifecycleSteps(t, 'closed', 'record_only: confidence 0.30 < 0.50');
    expect(recordOnly[1].state).toBe('done');
    expect(recordOnly[2].state).toBe('pending');

    const closed = siLifecycleSteps(t, 'closed', 'observe window passed');
    expect(closed.every((s) => s.state === 'done')).toBe(true);
  });

  it('prefers closedReason then branch then suggestionId in siRunSummary', () => {
    expect(siRunSummary({ closedReason: 'observe passed', branch: 'si/1', suggestionId: 's1' })).toBe('observe passed');
    expect(siRunSummary({ closedReason: '', branch: 'self-improve/r1', suggestionId: 's1' })).toBe('self-improve/r1');
    expect(siRunSummary({ closedReason: '', branch: '', suggestionId: 's1' })).toBe('s1');
  });

  it('falls back cleanly when i18n keys are missing', () => {
    expect(siImpactLabel(t, 'module')).toBe('module');
    expect(siRuleHitLabel(t, 'R3')).toBe('R3');
  });
});

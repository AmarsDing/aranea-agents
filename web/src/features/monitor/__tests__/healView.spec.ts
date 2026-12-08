import { describe, expect, it } from 'vitest';
import {
  formatHealSummary,
  formatHealTitle,
  healActionDesc,
  healActionLabel,
  healRuleLabel,
  healTriggerLabel,
  localizeHealReason,
  normalizeHealRuleKey,
} from '../healView';
import { uiOpsZh } from '../../../i18n/locales/ui-ops';
import type { HealRecord } from '../types';

function lookup(obj: Record<string, unknown>, path: string): string | undefined {
  const parts = path.replace(/^ops\./, '').split('.');
  let cur: unknown = obj;
  for (const p of parts) {
    if (!cur || typeof cur !== 'object') return undefined;
    cur = (cur as Record<string, unknown>)[p];
  }
  return typeof cur === 'string' ? cur : undefined;
}

const te = (key: string) => lookup(uiOpsZh as unknown as Record<string, unknown>, key) !== undefined;
const t = (key: string, params?: Record<string, unknown>) => {
  let raw = lookup(uiOpsZh as unknown as Record<string, unknown>, key) ?? key;
  if (params) {
    for (const [k, v] of Object.entries(params)) {
      raw = raw.replaceAll(`{${k}}`, String(v));
    }
  }
  return raw;
};

describe('healView', () => {
  it('normalizes fp-rt-rc-* and rc-* rule ids into canonical keys', () => {
    expect(normalizeHealRuleKey('fp-rt-rc-provider-timeout')).toBe('provider_timeout');
    expect(normalizeHealRuleKey('rc-mcp-connection-failure')).toBe('mcp_connection_failure');
    expect(normalizeHealRuleKey('fp-memory-pressure')).toBe('memory_pressure');
    expect(normalizeHealRuleKey('')).toBe('');
  });

  it('maps known rule ids, actions, and triggers to human-readable Chinese labels', () => {
    expect(healRuleLabel(t, te, 'fp-rt-rc-provider-timeout')).toBe('模型响应超时');
    expect(healRuleLabel(t, te, 'custom-rule-xyz')).toBe('custom-rule-xyz');
    expect(healActionLabel(t, te, 'retry')).toBe('重探模型健康');
    expect(healActionDesc(t, te, 'retry')).toContain('模型供应商健康探测');
    expect(healTriggerLabel(t, te, 'predictive')).toBe('预测性预防');
  });

  it('formats predictive applied record into clear title and action summary', () => {
    const record: HealRecord = {
      id: 'heal-1',
      rule_id: 'fp-rt-rc-provider-timeout',
      trigger_type: 'predictive',
      fix_action_type: 'retry',
      confidence: 0.85,
      status: 'applied',
      reason: '',
      session_id: '',
      trace_id: '',
      created_at: '2026-12-07T10:00:00Z',
    };
    expect(formatHealTitle(t, te, record)).toBe('模型响应超时 · 重探模型健康');
    expect(formatHealSummary(t, te, record)).toBe('预测性预防：提前重跑模型供应商健康探测，刷新可用状态（置信度 85%）');
  });

  it('translates known backend English reasons and preserves unknown error text', () => {
    expect(localizeHealReason(t, te, 'same action type recently applied, in cooldown period')).toContain('冷却期内');
    expect(localizeHealReason(t, te, 'prediction confidence below threshold')).toContain('置信度');
    expect(localizeHealReason(t, te, 'dial tcp 127.0.0.1:8080: refused')).toBe('dial tcp 127.0.0.1:8080: refused');
  });
});

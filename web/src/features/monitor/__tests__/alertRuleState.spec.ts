import { describe, expect, it } from 'vitest';
import { alertRuleStateOf } from '../utils';
import type { AlertMetricInfo } from '../types';

const metric: AlertMetricInfo = {
  key: 'runner.error_rate',
  name: 'Error rate',
  description: '',
  unit: 'ratio',
  default_window_minutes: 60,
  suggested_threshold: 0.1,
  current_value: 0.05,
  evaluated_at: '2026-12-07T00:00:00Z',
};

describe('alertRuleStateOf', () => {
  it('returns disabled regardless of server firing_state when rule is disabled', () => {
    expect(
      alertRuleStateOf(
        { enabled: false, threshold: 0.1, metric_key: 'runner.error_rate', firing_state: 'firing' },
        metric,
      ),
    ).toBe('disabled');
  });

  it('prefers server-computed firing_state when present', () => {
    expect(
      alertRuleStateOf(
        { enabled: true, threshold: 0.1, metric_key: 'runner.error_rate', firing_state: 'firing' },
        metric,
      ),
    ).toBe('firing');
    expect(
      alertRuleStateOf({ enabled: true, threshold: 0.01, metric_key: 'runner.error_rate', firing_state: 'ok' }, metric),
    ).toBe('ok');
    expect(
      alertRuleStateOf(
        { enabled: true, threshold: 0.01, metric_key: 'runner.error_rate', firing_state: 'resolved' },
        undefined,
      ),
    ).toBe('ok');
  });

  it('falls back to metric comparison when firing_state is empty', () => {
    expect(alertRuleStateOf({ enabled: true, threshold: 0.05, metric_key: 'runner.error_rate' }, metric)).toBe(
      'firing',
    );
    expect(alertRuleStateOf({ enabled: true, threshold: 0.1, metric_key: 'runner.error_rate' }, metric)).toBe('ok');
    expect(alertRuleStateOf({ enabled: true, threshold: 0.1, metric_key: 'runner.error_rate' }, undefined)).toBe(
      'unknown',
    );
  });
});

import { describe, expect, it } from 'vitest';
import {
  isValidAlertWebhookUrl,
  MAX_ALERT_WINDOW_MINUTES,
  normalizeAlertRuleForCompare,
  validateAlertRuleDraft,
} from '../alertRuleValidation';
import type { AlertMetricInfo, MonitorAlertRule } from '../types';

const ratioMetric: AlertMetricInfo = {
  key: 'runner.error_rate',
  name: 'Runner error rate',
  description: '',
  unit: 'ratio',
  default_window_minutes: 60,
  suggested_threshold: 0.25,
  current_value: 0.1,
  evaluated_at: '2026-12-07T00:00:00Z',
};

const countMetric: AlertMetricInfo = {
  key: 'sequencer.dead_letter_count',
  name: 'Dead-letter count',
  description: '',
  unit: 'count',
  default_window_minutes: 5,
  suggested_threshold: 1,
  current_value: 0,
  evaluated_at: '2026-12-07T00:00:00Z',
};

function baseRule(patch: Partial<MonitorAlertRule> = {}): MonitorAlertRule {
  return {
    id: 'r1',
    name: 'Runner Error Rate',
    metric_key: 'runner.error_rate',
    threshold: 0.25,
    window_minutes: 60,
    enabled: true,
    severity: 'warning',
    notify_webhook_url: 'https://hooks.example.com/alert',
    notify_channel_id: '',
    cooldown_minutes: 60,
    reminder_minutes: 30,
    ...patch,
  };
}

describe('alertRuleValidation', () => {
  it('accepts a valid ratio rule and a valid count rule', () => {
    expect(validateAlertRuleDraft(baseRule(), ratioMetric)).toEqual([]);
    expect(
      validateAlertRuleDraft(
        baseRule({ metric_key: 'sequencer.dead_letter_count', threshold: 5, window_minutes: 5 }),
        countMetric,
      ),
    ).toEqual([]);
  });

  it('rejects ratio thresholds above 1 while allowing count thresholds above 1', () => {
    const ratioIssues = validateAlertRuleDraft(baseRule({ threshold: 25 }), ratioMetric);
    expect(ratioIssues).toEqual([{ field: 'threshold', code: 'thresholdRatioMax' }]);

    const countIssues = validateAlertRuleDraft(
      baseRule({ metric_key: 'sequencer.dead_letter_count', threshold: 25 }),
      countMetric,
    );
    expect(countIssues).toEqual([]);
  });

  it('validates window range, integer constraint, cooldown, reminder, and webhook URL', () => {
    expect(validateAlertRuleDraft(baseRule({ window_minutes: MAX_ALERT_WINDOW_MINUTES + 1 }), ratioMetric)).toEqual([
      { field: 'window_minutes', code: 'windowRange' },
    ]);
    expect(validateAlertRuleDraft(baseRule({ window_minutes: 10.5 }), ratioMetric)).toEqual([
      { field: 'window_minutes', code: 'windowRange' },
    ]);
    expect(validateAlertRuleDraft(baseRule({ cooldown_minutes: -5 }), ratioMetric)).toEqual([
      { field: 'cooldown_minutes', code: 'cooldownNonNegative' },
    ]);
    expect(validateAlertRuleDraft(baseRule({ reminder_minutes: -1 }), ratioMetric)).toEqual([
      { field: 'reminder_minutes', code: 'reminderNonNegative' },
    ]);
    expect(validateAlertRuleDraft(baseRule({ notify_webhook_url: 'ftp://bad.example.com' }), ratioMetric)).toEqual([
      { field: 'notify_webhook_url', code: 'webhookInvalid' },
    ]);
  });

  it('validates http(s) webhook URLs', () => {
    expect(isValidAlertWebhookUrl('')).toBe(true);
    expect(isValidAlertWebhookUrl('https://hooks.slack.com/services/T00/B00/XXX')).toBe(true);
    expect(isValidAlertWebhookUrl('http://127.0.0.1:8080/hook')).toBe(true);
    expect(isValidAlertWebhookUrl('javascript:alert(1)')).toBe(false);
    expect(isValidAlertWebhookUrl('not-a-url')).toBe(false);
  });

  it('normalizes reminder_minutes and trims strings for dirty comparison', () => {
    const a = normalizeAlertRuleForCompare(
      baseRule({ name: '  Foo ', severity: 'CRITICAL', reminder_minutes: 15, notify_webhook_url: ' https://a.com ' }),
    );
    const b = normalizeAlertRuleForCompare(
      baseRule({ name: 'Foo', severity: 'critical', reminder_minutes: 15, notify_webhook_url: 'https://a.com' }),
    );
    expect(a).toEqual(b);

    const c = normalizeAlertRuleForCompare(baseRule({ reminder_minutes: 45 }));
    expect(c.reminder_minutes).toBe(45);
    expect(c).not.toEqual(b);
  });
});

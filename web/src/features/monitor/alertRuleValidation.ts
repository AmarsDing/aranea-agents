import type { AlertMetricInfo, MonitorAlertRule } from './types';

export const MAX_ALERT_WINDOW_MINUTES = 10_080; // 7 days (matches backend alert/engine.go)

export type AlertRuleValidationCode =
  | 'nameRequired'
  | 'metricRequired'
  | 'thresholdPositive'
  | 'thresholdRatioMax'
  | 'windowRange'
  | 'cooldownNonNegative'
  | 'reminderNonNegative'
  | 'webhookInvalid';

export type AlertRuleValidationIssue = {
  field:
    | 'name'
    | 'metric_key'
    | 'threshold'
    | 'window_minutes'
    | 'cooldown_minutes'
    | 'reminder_minutes'
    | 'notify_webhook_url';
  code: AlertRuleValidationCode;
};

/** Validates http(s) webhook URL format (mirrors backend url.Parse check). */
export function isValidAlertWebhookUrl(raw: string): boolean {
  const trimmed = raw.trim();
  if (!trimmed) return true;
  try {
    const parsed = new URL(trimmed);
    return (parsed.protocol === 'http:' || parsed.protocol === 'https:') && Boolean(parsed.host);
  } catch {
    return false;
  }
}

/**
 * Validates one alert rule draft against backend boundaries and metric unit rules.
 * Returns all issues for inline field highlighting; empty array means valid.
 */
export function validateAlertRuleDraft(rule: MonitorAlertRule, metric?: AlertMetricInfo): AlertRuleValidationIssue[] {
  const issues: AlertRuleValidationIssue[] = [];
  if (!String(rule.name ?? '').trim()) {
    issues.push({ field: 'name', code: 'nameRequired' });
  }
  if (!String(rule.metric_key ?? '').trim()) {
    issues.push({ field: 'metric_key', code: 'metricRequired' });
  }
  const threshold = Number(rule.threshold);
  if (!Number.isFinite(threshold) || threshold <= 0) {
    issues.push({ field: 'threshold', code: 'thresholdPositive' });
  } else if (metric?.unit === 'ratio' && threshold > 1) {
    issues.push({ field: 'threshold', code: 'thresholdRatioMax' });
  }
  const windowMinutes = Number(rule.window_minutes);
  if (
    !Number.isFinite(windowMinutes) ||
    !Number.isInteger(windowMinutes) ||
    windowMinutes < 1 ||
    windowMinutes > MAX_ALERT_WINDOW_MINUTES
  ) {
    issues.push({ field: 'window_minutes', code: 'windowRange' });
  }
  const cooldown = Number(rule.cooldown_minutes ?? 0);
  if (!Number.isFinite(cooldown) || cooldown < 0) {
    issues.push({ field: 'cooldown_minutes', code: 'cooldownNonNegative' });
  }
  const reminder = Number(rule.reminder_minutes ?? 0);
  if (!Number.isFinite(reminder) || reminder < 0) {
    issues.push({ field: 'reminder_minutes', code: 'reminderNonNegative' });
  }
  const webhook = String(rule.notify_webhook_url ?? '').trim();
  if (webhook && !isValidAlertWebhookUrl(webhook)) {
    issues.push({ field: 'notify_webhook_url', code: 'webhookInvalid' });
  }
  return issues;
}

/** Normalized snapshot shape used for dirty-state comparison across all persisted editable fields. */
export function normalizeAlertRuleForCompare(r: MonitorAlertRule) {
  return {
    id: String(r.id ?? '').trim(),
    name: String(r.name ?? '').trim(),
    metric_key: String(r.metric_key ?? '').trim(),
    threshold: Number(r.threshold ?? 0),
    window_minutes: Number(r.window_minutes ?? 60),
    enabled: Boolean(r.enabled),
    severity: String(r.severity ?? 'warning')
      .trim()
      .toLowerCase(),
    notify_webhook_url: String(r.notify_webhook_url ?? '').trim(),
    notify_channel_id: String(r.notify_channel_id ?? '').trim(),
    cooldown_minutes: Number(r.cooldown_minutes ?? 60),
    reminder_minutes: Number(r.reminder_minutes ?? 0),
  };
}

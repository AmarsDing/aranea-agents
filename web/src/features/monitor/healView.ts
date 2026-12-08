/**
 * 运行时自愈记录的人类可读展示映射。
 * 后端落库的 rule_id（如 fp-rt-rc-provider-timeout）、fix_action_type（retry/reconnect/...）、
 * trigger_type（predictive/auto_error_event）与英文 reason 都是机器字段；
 * 本模块统一转换为清晰的业务标题、动作说明与摘要，同时保留原始 ID 供详情弹框排查。
 */
import type { HealRecord } from './types';

export type TranslateFn = (key: string, params?: Record<string, unknown>) => string;
export type HasKeyFn = (key: string) => boolean;

/**
 * 归一化规则 ID：去掉 `fp-rt-` / `fp-` / `rc-` 前缀并将连字符转为下划线。
 * 例：`fp-rt-rc-provider-timeout` → `provider_timeout`。
 */
export function normalizeHealRuleKey(ruleId?: string): string {
  const raw = (ruleId ?? '').trim().toLowerCase();
  if (!raw) return '';
  let normalized = raw;
  for (const prefix of ['fp-rt-rc-', 'fp-rt-', 'fp-rc-', 'fp-', 'rc-']) {
    if (normalized.startsWith(prefix)) {
      normalized = normalized.slice(prefix.length);
      break;
    }
  }
  return normalized.replace(/-/g, '_');
}

/** 规则可读名称（未知规则回退原始 ID） */
export function healRuleLabel(t: TranslateFn, te: HasKeyFn, ruleId?: string): string {
  const raw = (ruleId ?? '').trim();
  if (!raw) return t('ops.common.none');
  const norm = normalizeHealRuleKey(raw);
  const key = `ops.health.heal.rules.${norm}`;
  return te(key) ? t(key) : raw;
}

/** 触发方式可读名称 */
export function healTriggerLabel(t: TranslateFn, te: HasKeyFn, triggerType?: string): string {
  const raw = (triggerType ?? '').trim().toLowerCase();
  if (!raw) return t('ops.common.none');
  const key = `ops.health.heal.triggers.${raw}`;
  return te(key) ? t(key) : raw;
}

/** 修复动作短名称 */
export function healActionLabel(t: TranslateFn, te: HasKeyFn, actionType?: string): string {
  const raw = (actionType ?? '').trim().toLowerCase();
  if (!raw) return t('ops.common.none');
  const key = `ops.health.heal.actions.${raw}`;
  return te(key) ? t(key) : raw;
}

/** 修复动作详细说明（做了什么） */
export function healActionDesc(t: TranslateFn, te: HasKeyFn, actionType?: string): string {
  const raw = (actionType ?? '').trim().toLowerCase();
  if (!raw) return '';
  const key = `ops.health.heal.actionDesc.${raw}`;
  return te(key) ? t(key) : '';
}

const KNOWN_REASON_KEYS: Record<string, string> = {
  'same action type recently applied, in cooldown period': 'cooldown',
  'prediction confidence below threshold': 'low_confidence',
  'runtime auto-heal succeeded': 'runtime_healed',
  'runtime auto-heal failed': 'runtime_failed',
};

/** 已知后端英文 reason 映射为本地化说明；未知文本（如具体报错）保留原文 */
export function localizeHealReason(t: TranslateFn, te: HasKeyFn, reason?: string): string {
  const raw = (reason ?? '').trim();
  if (!raw) return '';
  const mapped = KNOWN_REASON_KEYS[raw.toLowerCase()];
  if (mapped) {
    const key = `ops.health.heal.reasons.${mapped}`;
    if (te(key)) return t(key);
  }
  return raw;
}

/** 列表行主标题：优先「问题/规则名 · 执行动作」，不再直接暴露 fp-rt-rc-* 原始 ID */
export function formatHealTitle(t: TranslateFn, te: HasKeyFn, r: HealRecord): string {
  const rule = r.rule_id?.trim() ? healRuleLabel(t, te, r.rule_id) : '';
  const action = r.fix_action_type?.trim() ? healActionLabel(t, te, r.fix_action_type) : '';
  const parts = [rule, action].filter(Boolean);
  if (parts.length) return parts.join(' · ');
  if (r.trigger_type?.trim()) return healTriggerLabel(t, te, r.trigger_type);
  return r.id || t('ops.common.none');
}

/** 列表行副标题：说明触发原因或实际做了什么，不再显示孤立的英文 "predictive" */
export function formatHealSummary(t: TranslateFn, te: HasKeyFn, r: HealRecord): string {
  const reasonText = localizeHealReason(t, te, r.reason);
  if (reasonText) return reasonText;

  const trigger = r.trigger_type?.trim() ? healTriggerLabel(t, te, r.trigger_type) : '';
  const actionDesc = healActionDesc(t, te, r.fix_action_type);
  const conf =
    typeof r.confidence === 'number' && Number.isFinite(r.confidence) && r.confidence > 0
      ? `${Math.round(r.confidence * 100)}%`
      : '';

  if (trigger && actionDesc) {
    return conf
      ? t('ops.health.heal.summaryWithConfidence', { trigger, action: actionDesc, confidence: conf })
      : t('ops.health.heal.summaryNoConfidence', { trigger, action: actionDesc });
  }
  if (actionDesc) return actionDesc;
  if (trigger) return trigger;
  return t('ops.common.none');
}

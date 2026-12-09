// 交给谁：把可派编码工具的状况说成一行（下拉选项副标题、派单确认卡共用）。
import type { DispatchTarget } from '../../services/kratos/agentbridge/v1';

type Translate = (key: string, named?: Record<string, unknown>) => string;

const READY = ['ready', 'need_login', 'need_trust', 'need_api_key'];
const QUOTA = ['underused', 'on_track', 'fast', 'exhausted'];

/** 能否直接干活（没看到过 = 状态未知） */
export function readinessText(a: Pick<DispatchTarget, 'readiness'>, t: Translate): string {
  return t(`cc.dispatch.ready.${READY.includes(a.readiness ?? '') ? a.readiness : 'unknown'}`);
}

/** 额度节奏：没有可核实的数据时返回空 */
export function quotaText(a: Pick<DispatchTarget, 'quota' | 'quotaUsedPct' | 'quotaWindow'>, t: Translate): string {
  if (!QUOTA.includes(a.quota ?? '')) return '';
  const used = a.quotaUsedPct ?? -1;
  const pct = used >= 0 && a.quotaWindow ? ` ${a.quotaWindow} ${Math.round(used)}%` : '';
  return t(`cc.dispatch.quota.${a.quota}`) + pct;
}

/** 选项副标题：能否干活 · 额度 · 是否忙满 */
export function targetCaption(a: DispatchTarget, t: Translate): string {
  const parts = [readinessText(a, t)];
  const q = quotaText(a, t);
  if (q) parts.push(q);
  if ((a.activeTasks ?? 0) >= 2) parts.push(t('cc.bridge.next.busy'));
  return parts.join(' · ');
}

import type { QTableColumn } from 'quasar';
import type { SIRun } from '../../features/self-improvement/types';
import { registryCol, registryColActions } from '../../features/ui/registryTableColumns';

/** vue-i18n t() 的最小签名（兼容带 named 参数调用） */
type Translate = (key: string, ...args: unknown[]) => string;

/** Runs 列表列定义（73-self-iteration-v3 design §八：状态/风险/触发源/类型/变更/尝试/时间/操作） */
export function createSIRunColumns(t: Translate): QTableColumn<SIRun>[] {
  return [
    registryCol<SIRun>('id', t('ops.si.colId'), 'id', 'left', '16%'),
    registryCol<SIRun>('status', t('selfImprovementPage.colStatus'), 'status', 'center', '10%'),
    registryCol<SIRun>('riskLevel', t('selfImprovementPage.colRisk'), 'riskLevel', 'center', '8%'),
    registryCol<SIRun>('triggerSource', t('selfImprovementPage.colTrigger'), 'triggerSource', 'left', '12%'),
    registryCol<SIRun>('patchKind', t('selfImprovementPage.colKind'), 'patchKind', 'center', '8%'),
    registryCol<SIRun>('diffStats', t('selfImprovementPage.colDiff'), 'diffStats', 'left', '12%'),
    registryCol<SIRun>('attempts', t('selfImprovementPage.colAttempts'), 'attempts', 'center', '6%'),
    registryCol<SIRun>('createdAt', t('selfImprovementPage.colCreated'), 'createdAt', 'left', '18%'),
    registryColActions<SIRun>('10%', ''),
  ];
}

// ── 状态（D3 状态机） ────────────────────────────────────────────────────────

export function siStatusLabel(t: Translate, status: string): string {
  const key = `selfImprovementPage.status.${status || 'unknown'}`;
  const label = t(key);
  return label === key ? status || '—' : label;
}

export function siStatusColor(status: string): string {
  switch (status) {
    case 'closed':
      return 'positive';
    case 'rolled_back':
    case 'verify_failed':
    case 'rejected':
    case 'failed':
      return 'negative';
    case 'awaiting_governance':
    case 'awaiting_patch':
    case 'branch_ready':
      return 'warning';
    case 'applied':
    case 'observing':
      return 'info';
    case 'diagnosing':
    case 'patching':
    case 'verifying':
    case 'applying':
      return 'primary';
    default:
      return 'grey-7';
  }
}

// ── 风险等级（D6） ───────────────────────────────────────────────────────────

export function siRiskLabel(t: Translate, risk: string): string {
  const key = `selfImprovementPage.risk.${risk || 'unknown'}`;
  const label = t(key);
  return label === key ? risk || '—' : label;
}

export function siRiskColor(risk: string): string {
  switch (risk) {
    case 'low':
      return 'positive';
    case 'medium':
      return 'warning';
    case 'high':
      return 'negative';
    default:
      return 'grey-7';
  }
}

// ── 触发源（D2） ─────────────────────────────────────────────────────────────

export function siTriggerLabel(t: Translate, trigger: string): string {
  const key = `selfImprovementPage.trigger.${trigger || 'unknown'}`;
  const label = t(key);
  return label === key ? trigger || '—' : label;
}

export function siTriggerColor(trigger: string): string {
  switch (trigger) {
    case 'error_cluster':
      return 'deep-orange';
    case 'flow_error_cluster':
      return 'red-7';
    case 'manual_trace':
      return 'blue-7';
    case 'perf_bottleneck':
      return 'indigo';
    case 'eval_regression':
      return 'purple';
    case 'test_failure':
      return 'teal';
    case 'orchestration_trace':
      return 'cyan';
    default:
      return 'grey-7';
  }
}

// ── 补丁类型（D6 R1 soft kinds） ─────────────────────────────────────────────

export function siKindLabel(t: Translate, kind: string): string {
  const key = `selfImprovementPage.kind.${kind || 'unknown'}`;
  const label = t(key);
  return label === key ? kind || '—' : label;
}

// ── 治理通道（D6 channel 映射） ──────────────────────────────────────────────

export function siChannelLabel(t: Translate, channel: string): string {
  const key = `selfImprovementPage.channel.${channel || 'unknown'}`;
  const label = t(key);
  return label === key ? channel || '—' : label;
}

// ── 沙盒 Gate（D4；g5_eval 当前为 skipped 占位记录）─────────────────────────

export function siGateLabel(t: Translate, gate: string): string {
  const key = `selfImprovementPage.gate.${gate || 'unknown'}`;
  const label = t(key);
  return label === key ? gate || '—' : label;
}

export function siGateIcon(passed: boolean, skipped: boolean): string {
  if (skipped) return 'remove_circle_outline';
  return passed ? 'check_circle' : 'cancel';
}

export function siGateColor(passed: boolean, skipped: boolean): string {
  if (skipped) return 'grey-6';
  return passed ? 'positive' : 'negative';
}

// ── 可用操作（状态机终态/中间态决定） ────────────────────────────────────────

export function canApprove(status: string): boolean {
  return status === 'awaiting_governance';
}

export function canReject(status: string): boolean {
  return status === 'awaiting_governance' || status === 'awaiting_patch';
}

export function canRollback(status: string): boolean {
  return status === 'applied' || status === 'branch_ready' || status === 'observing';
}

export function canClose(status: string): boolean {
  return status === 'observing';
}

export function canConfirmDeployed(status: string): boolean {
  return status === 'branch_ready';
}

export function canProceedToPatch(status: string): boolean {
  return status === 'awaiting_patch';
}

/** 在途流水线状态（pipeline 在阶段边界消费控制指令）才可下发介入指令（ControlRun）。 */
export function canControl(status: string): boolean {
  return status === 'detected' || status === 'diagnosing' || status === 'patching' || status === 'verifying';
}

/**
 * 解析用户可读错误消息：优先取后端 Kratos envelope（`response.data.message`，
 * 如 409 状态冲突），避免直接展示 axios 英文原始消息。
 */
export function resolveSIErrorMessage(e: unknown): string {
  const data = (e as { response?: { data?: unknown } } | null)?.response?.data;
  const kratosMsg = (data as { message?: unknown } | null)?.message;
  if (typeof kratosMsg === 'string' && kratosMsg) return kratosMsg;
  const msg = (e as { message?: unknown } | null)?.message;
  if (typeof msg === 'string' && msg) return msg;
  return e instanceof Error ? e.message : String(e);
}

/** RFC3339 → 本地短格式（YYYY-MM-DD HH:mm）；空值显示 — */
export function formatSITime(value: string): string {
  if (!value) return '—';
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return value;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

// ── 业务语义辅助（影响范围 / 治理规则 / 落地通道 / 7 环生命周期进度） ────────

/** 将 Analyst 输出的 impactScope（local/module/global）翻译为可读标签。 */
export function siImpactLabel(t: Translate, scope: string): string {
  const key = `selfImprovementPage.impact.${scope || 'unknown'}`;
  const label = t(key);
  return label === key ? scope || '—' : label;
}

/** 治理规则命中码（R1..R5 / auto_quota_exceeded / merge_conflict）短标签。 */
export function siRuleHitLabel(t: Translate, rule: string): string {
  const key = `selfImprovementPage.ruleHit.${rule}`;
  const label = t(key);
  return label === key ? rule : label;
}

/** 治理规则命中码的详细说明（用于 tooltip）。 */
export function siRuleHitHint(t: Translate, rule: string): string {
  const key = `selfImprovementPage.ruleHitHint.${rule}`;
  const hint = t(key);
  return hint === key ? '' : hint;
}

/** code / test 类型补丁仅提交到独立分支 self-improve/<id>，不直接改动当前运行主干。 */
export function siIsCodeBranchKind(patchKind: string): boolean {
  return patchKind === 'code' || patchKind === 'test';
}

/** 列表 ID 下方的精简摘要：优先展示关闭原因，其次展示分支名，最后回退建议 ID。 */
export function siRunSummary(run: Pick<SIRun, 'closedReason' | 'branch' | 'suggestionId'>): string {
  if (run.closedReason) return run.closedReason;
  if (run.branch) return run.branch;
  return run.suggestionId || '';
}

export type SILifecycleStepState = 'done' | 'active' | 'error' | 'pending';

export interface SILifecycleStep {
  key: string;
  label: string;
  state: SILifecycleStepState;
}

const LIFECYCLE_ORDER = ['observe', 'diagnose', 'patch', 'verify', 'govern', 'apply', 'observe_window'] as const;

export function siTriageCategoryLabel(t: Translate, category: string): string {
  const key = `selfImprovementPage.triageCategory.${category || 'unknown'}`;
  const label = t(key);
  return label === key ? category || '—' : label;
}

export function siTriageCategoryColor(category: string): string {
  switch (category) {
    case 'external_transient':
      return 'warning';
    case 'agent_or_skill':
      return 'purple';
    case 'platform_config':
      return 'info';
    case 'platform_code':
      return 'primary';
    default:
      return 'grey-7';
  }
}

export function siRecommendedActionLabel(t: Translate, action: string): string {
  const key = `selfImprovementPage.recommendedAction.${action || 'unknown'}`;
  const label = t(key);
  return label === key ? action || '—' : label;
}

/**
 * 将 Run 当前状态映射到七环可视化进度（用于 RunDetailDrawer 概览顶部）。
 * 终态（closed/rolled_back/verify_failed/rejected/failed）明确标出停在哪个环节。
 */
export function siLifecycleSteps(t: Translate, status: string, closedReason = ''): SILifecycleStep[] {
  const labelOf = (key: string) => {
    const full = `selfImprovementPage.lifecycle.${key}`;
    const v = t(full);
    return v === full ? key : v;
  };

  let activeIdx = 0;
  let errorIdx = -1;
  let allDone = false;

  switch (status) {
    case 'detected':
      activeIdx = 0;
      break;
    case 'diagnosing':
    case 'awaiting_patch':
      activeIdx = 1;
      break;
    case 'patching':
      activeIdx = 2;
      break;
    case 'verifying':
      activeIdx = 3;
      break;
    case 'verify_failed':
      activeIdx = 3;
      errorIdx = 3;
      break;
    case 'awaiting_governance':
      activeIdx = 4;
      break;
    case 'rejected':
      activeIdx = 4;
      errorIdx = 4;
      break;
    case 'applying':
    case 'applied':
    case 'branch_ready':
      activeIdx = 5;
      break;
    case 'observing':
      activeIdx = 6;
      break;
    case 'rolled_back':
      activeIdx = 6;
      errorIdx = 6;
      break;
    case 'closed':
      if (
        closedReason.startsWith('record_only') ||
        closedReason.startsWith('external_transient') ||
        closedReason.startsWith('delegated_agent_evolution')
      ) {
        activeIdx = 1;
        return LIFECYCLE_ORDER.map((key, idx) => ({
          key,
          label: labelOf(key),
          state: idx <= 1 ? 'done' : 'pending',
        }));
      }
      allDone = true;
      break;
    case 'failed':
      activeIdx = 2;
      errorIdx = 2;
      break;
    default:
      activeIdx = 0;
  }

  return LIFECYCLE_ORDER.map((key, idx) => {
    let state: SILifecycleStepState = 'pending';
    if (allDone) state = 'done';
    else if (idx === errorIdx) state = 'error';
    else if (idx < activeIdx) state = 'done';
    else if (idx === activeIdx) state = 'active';
    return { key, label: labelOf(key), state };
  });
}

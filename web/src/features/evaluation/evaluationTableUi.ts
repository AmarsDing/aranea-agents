import type { QTableColumn } from 'quasar';
import type {
  EvalCase,
  EvalCaseResult,
  EvalDatasetVersion,
  EvalFailureGroup,
  EvalRun,
  EvalRunComparison,
  EvalRunPreference,
  EvalTrendPoint,
  JudgeDivergenceCase,
} from './types';
import { i18n } from '../../i18n';
import { REGISTRY_COL_W, registryCol, registryColActions } from '../ui/registryTableColumns';

/** 最小翻译器签名：兼容 vue-i18n Composer 的 t()（仅简单 key 场景）。 */
export type EvalTranslator = (key: string) => string;

const globalT: EvalTranslator = (key: string) => String(i18n.global.t(key));

/** EvaluationPage — Run 列表 */
export function buildEvalRunColumns(t: EvalTranslator = globalT): QTableColumn<EvalRun>[] {
  return [
    registryCol<EvalRun>('id', 'Run ID', 'id', 'left', REGISTRY_COL_W.agent),
    registryCol<EvalRun>('agent_id', 'Agent', 'agent_id', 'left', REGISTRY_COL_W.agent),
    registryCol<EvalRun>(
      'variant_label',
      t('ops.evaluation.colVariant'),
      (r) => r.variant_label || r.model || '',
      'left',
      REGISTRY_COL_W.agent,
    ),
    registryCol<EvalRun>('status', t('ops.evaluation.colStatus'), 'status', 'left', REGISTRY_COL_W.status),
    registryCol<EvalRun>(
      'completed_cases',
      t('ops.evaluation.colProgress'),
      (r) => `${r.completed_cases}/${r.total_cases}`,
      'right',
      REGISTRY_COL_W.metric,
    ),
    registryCol<EvalRun>('exact_match_score', 'Exact', 'exact_match_score', 'right', REGISTRY_COL_W.narrow),
    registryColActions<EvalRun>(REGISTRY_COL_W.actions, ''),
  ];
}

export const EVAL_RUN_TABLE_COLUMNS: QTableColumn<EvalRun>[] = buildEvalRunColumns();

/** EvaluationAnalyticsPanel — experiment matrix pivot */
export function buildEvalExperimentPivotColumns(t: EvalTranslator = globalT): QTableColumn<EvalRun>[] {
  return [
    registryCol<EvalRun>(
      'variant_label',
      t('ops.evaluation.colVariant'),
      (r) => r.variant_label || r.agent_id,
      'left',
      REGISTRY_COL_W.agent,
    ),
    registryCol<EvalRun>('model', t('ops.evaluation.colModel'), (r) => r.model || '', 'left', REGISTRY_COL_W.agent),
    registryCol<EvalRun>('tools', t('ops.evaluation.colTools'), (r) => r.tools || '', 'left', REGISTRY_COL_W.metric),
    registryCol<EvalRun>('exact_match_score', 'Exact', 'exact_match_score', 'right', REGISTRY_COL_W.narrow),
    registryCol<EvalRun>(
      'llm_judge_score',
      t('ops.evaluation.colJudgeScore'),
      'llm_judge_score',
      'right',
      REGISTRY_COL_W.narrow,
    ),
    registryCol<EvalRun>('judge_tokens', 'Judge tok', (r) => r.judge_tokens ?? 0, 'right', REGISTRY_COL_W.narrow),
  ];
}

export const EVAL_EXPERIMENT_PIVOT_COLUMNS: QTableColumn<EvalRun>[] = buildEvalExperimentPivotColumns();

/** EvaluationPage — dataset versions */
export function buildEvalVersionColumns(t: EvalTranslator = globalT): QTableColumn<EvalDatasetVersion>[] {
  return [
    registryCol<EvalDatasetVersion>(
      'version',
      t('ops.evaluation.colVersion'),
      'version',
      'left',
      REGISTRY_COL_W.narrow,
    ),
    registryCol<EvalDatasetVersion>('hash', t('ops.evaluation.colHash'), 'hash', 'left', REGISTRY_COL_W.agent),
    registryCol<EvalDatasetVersion>(
      'case_count',
      t('ops.evaluation.colCases'),
      'case_count',
      'right',
      REGISTRY_COL_W.narrow,
    ),
    registryCol<EvalDatasetVersion>(
      'created_at',
      t('ops.evaluation.colTime'),
      'created_at',
      'left',
      REGISTRY_COL_W.time,
    ),
    registryColActions<EvalDatasetVersion>(REGISTRY_COL_W.actions, ''),
  ];
}

export const EVAL_VERSION_TABLE_COLUMNS: QTableColumn<EvalDatasetVersion>[] = buildEvalVersionColumns();

/** EvaluationPage — dataset case list */
export function buildEvalCaseColumns(t: EvalTranslator = globalT): QTableColumn<EvalCase>[] {
  return [
    registryCol<EvalCase>('input', t('ops.evaluation.colInput'), 'input', 'left', REGISTRY_COL_W.content),
    registryCol<EvalCase>(
      'expected_output',
      t('ops.evaluation.colExpected'),
      'expected_output',
      'left',
      REGISTRY_COL_W.content,
    ),
    registryColActions<EvalCase>(REGISTRY_COL_W.actions, ''),
  ];
}

export const EVAL_CASE_TABLE_COLUMNS: QTableColumn<EvalCase>[] = buildEvalCaseColumns();

/** EvaluationPage — Result 列表 */
export function buildEvalResultColumns(t: EvalTranslator = globalT): QTableColumn<EvalCaseResult>[] {
  return [
    registryCol<EvalCaseResult>('case_id', 'Case', 'case_id', 'left', REGISTRY_COL_W.agent),
    registryCol<EvalCaseResult>('input', t('ops.evaluation.colInput'), 'input', 'left', REGISTRY_COL_W.content),
    registryCol<EvalCaseResult>(
      'actual_output',
      t('ops.evaluation.colActualOutput'),
      'actual_output',
      'left',
      REGISTRY_COL_W.content,
    ),
    registryCol<EvalCaseResult>('exact_match', 'Exact', 'exact_match', 'center', REGISTRY_COL_W.narrow),
    registryCol<EvalCaseResult>('contains_match', 'Contains', 'contains_match', 'center', REGISTRY_COL_W.narrow),
    registryCol<EvalCaseResult>(
      'llm_judge_score',
      t('ops.evaluation.colJudgeScore'),
      'llm_judge_score',
      'right',
      REGISTRY_COL_W.narrow,
    ),
    registryCol<EvalCaseResult>(
      'human_pass',
      t('evaluationPage.resultColHuman'),
      'human_pass',
      'center',
      REGISTRY_COL_W.narrow,
    ),
    registryCol<EvalCaseResult>(
      'human_score',
      t('evaluationPage.resultColScore'),
      'human_score',
      'center',
      REGISTRY_COL_W.narrow,
    ),
    registryCol<EvalCaseResult>(
      'human_comment',
      t('evaluationPage.resultColComment'),
      'human_comment',
      'left',
      REGISTRY_COL_W.name,
    ),
    registryCol<EvalCaseResult>('annotate', '', 'id', 'right', REGISTRY_COL_W.actions),
  ];
}

export const EVAL_RESULT_TABLE_COLUMNS: QTableColumn<EvalCaseResult>[] = buildEvalResultColumns();

/** EvaluationAnalyticsPanel — 趋势点 */
export function buildEvalTrendColumns(t: EvalTranslator = globalT): QTableColumn<EvalTrendPoint>[] {
  return [
    registryCol<EvalTrendPoint>(
      'created_at',
      t('evaluationPage.trendColTime'),
      'created_at',
      'left',
      REGISTRY_COL_W.time,
    ),
    registryCol<EvalTrendPoint>(
      'trigger_source',
      t('evaluationPage.trendColTrigger'),
      'trigger_source',
      'left',
      REGISTRY_COL_W.metric,
    ),
    registryCol<EvalTrendPoint>('exact_match_score', 'Exact', 'exact_match_score', 'right', REGISTRY_COL_W.narrow),
    registryCol<EvalTrendPoint>(
      'contains_match_score',
      'Contains',
      'contains_match_score',
      'right',
      REGISTRY_COL_W.narrow,
    ),
    registryCol<EvalTrendPoint>(
      'llm_judge_score',
      t('ops.evaluation.colJudgeScore'),
      'llm_judge_score',
      'right',
      REGISTRY_COL_W.narrow,
    ),
    registryCol<EvalTrendPoint>('pass_at_k', 'pass@k', 'pass_at_k', 'right', REGISTRY_COL_W.narrow),
  ];
}

export const EVAL_TREND_TABLE_COLUMNS: QTableColumn<EvalTrendPoint>[] = buildEvalTrendColumns();

/** EvaluationAnalyticsPanel — 最近 Run */
export function buildEvalRecentRunColumns(t: EvalTranslator = globalT): QTableColumn<EvalRun>[] {
  return [
    registryCol<EvalRun>('id', 'Run', 'id', 'left', REGISTRY_COL_W.agent),
    registryCol<EvalRun>('status', t('evaluationPage.recentColStatus'), 'status', 'left', REGISTRY_COL_W.status),
    registryCol<EvalRun>('exact_match_score', 'Exact', 'exact_match_score', 'right', REGISTRY_COL_W.narrow),
    registryCol<EvalRun>('created_at', t('evaluationPage.recentColTime'), 'created_at', 'left', REGISTRY_COL_W.time),
  ];
}

export const EVAL_RECENT_RUN_TABLE_COLUMNS: QTableColumn<EvalRun>[] = buildEvalRecentRunColumns();

/** EvaluationAnalyticsPanel — Run 对比（actions 列由面板 slot 渲染 pairwise 按钮） */
export function buildEvalCompareColumns(): QTableColumn<EvalRunComparison>[] {
  return [
    registryCol<EvalRunComparison>('run_id', 'Run', 'run_id', 'left', REGISTRY_COL_W.agent),
    registryCol<EvalRunComparison>('exact_match_score', 'Exact', 'exact_match_score', 'right', REGISTRY_COL_W.narrow),
    registryCol<EvalRunComparison>('delta_exact_match', 'Δ Exact', 'delta_exact_match', 'right', REGISTRY_COL_W.narrow),
    registryCol<EvalRunComparison>('delta_llm_judge', 'Δ LLM', 'delta_llm_judge', 'right', REGISTRY_COL_W.narrow),
    registryCol<EvalRunComparison>(
      'delta_tool_call_accuracy',
      'Δ Tool',
      'delta_tool_call_accuracy',
      'right',
      REGISTRY_COL_W.narrow,
    ),
    registryColActions<EvalRunComparison>(REGISTRY_COL_W.actions, ''),
  ];
}

export const EVAL_COMPARE_TABLE_COLUMNS: QTableColumn<EvalRunComparison>[] = buildEvalCompareColumns();

/** EvaluationAnalyticsPanel — judge 分歧用例（工厂函数，label 走 i18n；human_pass / divergence_kind 由面板 slot 渲染 chip） */
export function buildEvalDivergenceColumns(t: EvalTranslator): QTableColumn<JudgeDivergenceCase>[] {
  return [
    registryCol<JudgeDivergenceCase>(
      'input',
      t('evaluationPage.divergenceColInput'),
      'input',
      'left',
      REGISTRY_COL_W.content,
    ),
    registryCol<JudgeDivergenceCase>(
      'llm_judge_score',
      t('evaluationPage.divergenceColLlmScore'),
      (r) => r.llm_judge_score.toFixed(2),
      'right',
      REGISTRY_COL_W.narrow,
    ),
    registryCol<JudgeDivergenceCase>(
      'human_pass',
      t('evaluationPage.divergenceColHuman'),
      'human_pass',
      'center',
      REGISTRY_COL_W.narrow,
    ),
    registryCol<JudgeDivergenceCase>(
      'divergence_kind',
      t('evaluationPage.divergenceColKind'),
      'divergence_kind',
      'center',
      REGISTRY_COL_W.status,
    ),
    registryCol<JudgeDivergenceCase>(
      'human_comment',
      t('evaluationPage.divergenceColComment'),
      'human_comment',
      'left',
      REGISTRY_COL_W.name,
    ),
    registryCol<JudgeDivergenceCase>(
      'created_at',
      t('evaluationPage.divergenceColTime'),
      'created_at',
      'left',
      REGISTRY_COL_W.time,
    ),
  ];
}

/** EvaluationAnalyticsPanel — P2-3 失败归组（工厂函数，label 走 i18n） */
export function buildEvalFailureGroupColumns(t: EvalTranslator): QTableColumn<EvalFailureGroup>[] {
  return [
    registryCol<EvalFailureGroup>(
      'error_message',
      t('evaluationPage.failureColError'),
      'error_message',
      'left',
      REGISTRY_COL_W.content,
    ),
    registryCol<EvalFailureGroup>(
      'count',
      t('evaluationPage.failureColCount'),
      'count',
      'right',
      REGISTRY_COL_W.narrow,
    ),
    registryCol<EvalFailureGroup>(
      'run_count',
      t('evaluationPage.failureColRuns'),
      'run_count',
      'right',
      REGISTRY_COL_W.narrow,
    ),
    registryCol<EvalFailureGroup>(
      'latest_at',
      t('evaluationPage.failureColLatest'),
      'latest_at',
      'left',
      REGISTRY_COL_W.time,
    ),
  ];
}

/** EvaluationAnalyticsPanel — P3-3 pairwise 偏好记录（工厂函数，label 走 i18n） */
export function buildEvalPreferenceColumns(t: EvalTranslator): QTableColumn<EvalRunPreference>[] {
  return [
    registryCol<EvalRunPreference>(
      'winner_run_id',
      t('evaluationPage.preferenceColWinner'),
      'winner_run_id',
      'left',
      REGISTRY_COL_W.agent,
    ),
    registryCol<EvalRunPreference>(
      'loser',
      t('evaluationPage.preferenceColLoser'),
      (r) => (r.winner_run_id === r.run_id_a ? r.run_id_b : r.run_id_a),
      'left',
      REGISTRY_COL_W.agent,
    ),
    registryCol<EvalRunPreference>(
      'comment',
      t('evaluationPage.preferenceColComment'),
      'comment',
      'left',
      REGISTRY_COL_W.name,
    ),
    registryCol<EvalRunPreference>(
      'created_by',
      t('evaluationPage.preferenceColBy'),
      'created_by',
      'left',
      REGISTRY_COL_W.narrow,
    ),
    registryCol<EvalRunPreference>(
      'created_at',
      t('evaluationPage.preferenceColTime'),
      'created_at',
      'left',
      REGISTRY_COL_W.time,
    ),
  ];
}

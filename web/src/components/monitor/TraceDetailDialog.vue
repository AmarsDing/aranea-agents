<!--
  Pure presentation: Trace 详情弹窗（APM 风）。
  头部（AppDialog 标题栏：状态点+徽章+状态，关联 ID 复制+操作组移入 body 顶部条）
  → 错误面板 → 胶囊分段 Tab（流程/瀑布图/Span 树）→ 指标 stat 卡 → 元信息 definition grid → 原始 JSON。
  树与瀑布共享 selectedSpanId 联动高亮。
-->
<template>
  <AppDialog
    :model-value="open"
    :title="detail?.name || detail?.key || t('monitorPage.traces.detailFallbackTitle')"
    size="xl"
    @update:model-value="emit('update:open', $event)"
  >
    <template #header-prefix>
      <span class="trace-head__status" :class="`trace-head__status--${headTone}`" />
      <q-badge v-if="detail?.domain" outline :color="domainColor(detail)">{{ domainLabel(detail) }}</q-badge>
      <AppStatusChip :status="detail?.status" />
    </template>

    <div class="trace-head__bar q-mb-md">
      <div class="trace-head__ids">
        <span class="trace-head__id text-mono">
          trace_id: {{ activeCorrelation.traceId || detail?.key || '-' }}
          <q-btn
            v-if="activeCorrelation.traceId || detail?.key"
            flat
            dense
            round
            size="xs"
            icon="content_copy"
            :aria-label="t('ops.common.copy')"
            @click="copyText(activeCorrelation.traceId || detail?.key || '')"
          />
        </span>
        <span v-if="activeCorrelation.runId" class="trace-head__id text-mono">
          run_id: {{ activeCorrelation.runId }}
          <q-btn
            flat
            dense
            round
            size="xs"
            icon="content_copy"
            :aria-label="t('ops.common.copy')"
            @click="copyText(activeCorrelation.runId)"
          />
        </span>
      </div>
      <div class="trace-head__actions">
        <q-btn
          v-if="activeCorrelation.sessionId"
          flat
          dense
          no-caps
          icon="chat"
          class="trace-head__btn"
          :label="t('monitorPage.traces.openSession')"
          color="accent"
          @click="emit('openChatSession', activeCorrelation.sessionId)"
        />
        <q-btn
          v-if="deepLinkTraceId"
          flat
          dense
          no-caps
          icon="link"
          class="trace-head__btn"
          :label="t('ops.traces.copyDeepLink')"
          @click="copyDeepLink"
        />
        <q-btn
          v-if="deepLinkTraceId"
          flat
          dense
          no-caps
          icon="troubleshoot"
          color="primary"
          class="trace-head__btn"
          :label="t('selfImprovementPage.triggerTraceBtn')"
          @click="sendTraceToSelfImprovement"
        />
        <q-btn
          flat
          dense
          no-caps
          icon="playlist_add"
          class="trace-head__btn"
          data-test="trace-add-to-eval"
          :loading="extractingEval"
          :label="t('domains.traceEval.addToEvalBtn')"
          @click="openTraceEvalDialog(false)"
        />
        <q-btn
          flat
          dense
          no-caps
          color="negative"
          icon="bug_report"
          class="trace-head__btn"
          data-test="trace-mark-badcase"
          :loading="extractingEval"
          :label="t('domains.traceEval.markBadcaseBtn')"
          @click="openTraceEvalDialog(true)"
        />
        <flow-log-export-button :trace-id="activeCorrelation.traceId" :lines="flowLines" @export="onExportFlow" />
        <q-btn
          flat
          dense
          no-caps
          icon="content_copy"
          class="trace-head__btn"
          :label="t('monitorPage.traces.copyJson')"
          @click="copyDetail"
        />
      </div>
    </div>

    <!-- 错误面板：失败/超时/中断时置顶可见 -->
    <div v-if="errorPanel.visible" class="trace-error-banner q-mb-md" role="alert">
      <q-icon name="error_outline" size="18px" class="trace-error-banner__icon" aria-hidden="true" />
      <div class="trace-error-banner__body">
        <div class="trace-error-banner__title">{{ errorPanel.title }}</div>
        <div v-for="(line, idx) in errorPanel.lines" :key="idx" class="trace-error-banner__line">{{ line }}</div>
      </div>
    </div>

    <!-- 胶囊分段 Tab + 内容面板（tabs 落在 body 顶部） -->
    <div class="trace-tabs">
      <q-btn-toggle
        v-model="detailTab"
        no-caps
        unelevated
        rounded
        spread
        class="trace-tabs__toggle"
        toggle-color="accent"
        :options="tabOptions"
      />
    </div>

    <div class="trace-panel">
      <div v-show="detailTab === 'track'">
        <run-track :spans="spanList" :loading="loading" :selected-id="selectedSpanId" @select="onSpanSelect" />
      </div>
      <div v-show="detailTab === 'flow'">
        <div class="row items-center q-mb-sm q-gutter-xs">
          <q-badge outline color="accent">{{
            t('monitorPage.traces.flowLinesBadge', { count: flowLines.length })
          }}</q-badge>
          <button type="button" class="app-hint-btn" :aria-label="t('monitorPage.traces.flowLiveHint')">
            <q-icon name="error_outline" size="15px" aria-hidden="true" />
            <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="360px">
              {{ t('monitorPage.traces.flowLiveHint') }}
            </q-tooltip>
          </button>
        </div>
        <AppStatePanel v-if="loading && !flowLines.length" variant="loading" dense :rows="3" />
        <flow-trace-panel v-else :lines="flowLines" />
      </div>
      <div v-show="detailTab === 'waterfall'">
        <AppStatePanel v-if="loading && !spanList.length" variant="loading" dense :rows="3" />
        <trace-waterfall v-else :spans="spanList" :selected-id="selectedSpanId" @select="onSpanSelect" />
      </div>
      <div v-show="detailTab === 'tree'">
        <AppStatePanel v-if="loading && !spanList.length" variant="loading" dense :rows="3" />
        <trace-span-tree v-else :spans="spanList" :selected-id="selectedSpanId" @select="onSpanSelect" />
      </div>
    </div>

    <!-- 指标 stat 卡：图标 + label + 等宽大数值 -->
    <div class="trace-metrics q-mt-md">
      <div
        v-for="card in metricCards"
        :key="card.label"
        class="trace-metric-card"
        :class="{ 'trace-metric-card--danger': card.danger }"
      >
        <q-icon :name="card.icon" size="18px" class="trace-metric-card__icon" />
        <div class="trace-metric-card__text">
          <div class="trace-metric-card__label">{{ card.label }}</div>
          <div class="trace-metric-card__value text-mono">{{ card.value }}</div>
        </div>
      </div>
    </div>

    <!-- 元信息 definition grid -->
    <div class="trace-meta-grid">
      <div v-if="detail?.team_name" class="trace-meta-item">
        <div class="trace-meta-item__label">{{ t('monitorPage.traces.summaryTeam') }}</div>
        <div class="trace-meta-item__value ellipsis">{{ detail.team_name }}</div>
      </div>
      <div class="trace-meta-item">
        <div class="trace-meta-item__label">Agent</div>
        <div class="trace-meta-item__value ellipsis">
          {{ detail?.agent_name || '-' }}
          <span v-if="detail?.agent_name && detail?.agent_id" class="trace-meta-item__sub text-mono">{{
            detail.agent_id
          }}</span>
        </div>
      </div>
      <div class="trace-meta-item">
        <div class="trace-meta-item__label">{{ t('monitorPage.traces.summaryProviderModel') }}</div>
        <div class="trace-meta-item__value ellipsis">{{ detail?.provider || '-' }} / {{ detail?.model || '-' }}</div>
      </div>
      <div class="trace-meta-item">
        <div class="trace-meta-item__label">{{ t('monitorPage.traces.summaryCreatedAt') }}</div>
        <div class="trace-meta-item__value text-mono">{{ formatDate(detail?.created_at || '') }}</div>
      </div>
      <div class="trace-meta-item">
        <div class="trace-meta-item__label">{{ t('monitorPage.traces.summaryUpdatedAt') }}</div>
        <div class="trace-meta-item__value text-mono">{{ formatDate(detail?.updated_at || '') }}</div>
      </div>
    </div>

    <q-card flat bordered class="monitor-card">
      <q-expansion-item
        dense-toggle
        icon="data_object"
        :label="t('monitorPage.traces.rawJson')"
        header-class="text-subtitle2"
      >
        <q-card-section>
          <JsonCodeViewer :text="detailJSON" />
        </q-card-section>
      </q-expansion-item>
    </q-card>
  </AppDialog>

  <AddEvalCaseDialog
    :open="evalCase.open.value"
    :mode="evalCase.mode.value"
    :dataset-id="evalCase.datasetId.value"
    :dataset-options="evalCase.datasetOptions.value"
    :datasets-loading="evalCase.datasetsLoading.value"
    :new-dataset-name="evalCase.newDatasetName.value"
    :input="evalCase.input.value"
    :expected-output="evalCase.expectedOutput.value"
    :rubric="evalCase.rubric.value"
    :submitting="evalCase.submitting.value"
    @update:open="evalCase.open.value = $event"
    @update:mode="evalCase.mode.value = $event"
    @update:dataset-id="evalCase.datasetId.value = $event"
    @update:new-dataset-name="evalCase.newDatasetName.value = $event"
    @update:input="evalCase.input.value = $event"
    @update:expected-output="evalCase.expectedOutput.value = $event"
    @update:rubric="evalCase.rubric.value = $event"
    @submit="evalCase.submit()"
  />
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { copyToClipboard } from 'quasar';
import { useI18n } from 'vue-i18n';
import type { MonitorLogLine, MonitorTrace } from '../../features/monitor/types';
import { compactJSON, formatDate, parseJSON } from '../../features/monitor/utils';
import { downloadFlowDiagnosticJsonl } from '../../features/monitor/flow';
import { formatCompactInt, formatCostUsd } from '../../features/monitor/runFormat';
import { flattenSpanTree, normalizeTraceSpans } from '../../features/monitor/spans';
import { useAddToEvalDataset } from '../../features/evaluation/useAddToEvalDataset';
import AddEvalCaseDialog from '../evaluation/AddEvalCaseDialog.vue';
import JsonCodeViewer from '../common/JsonCodeViewer.vue';
import AppDialog from '../common/AppDialog.vue';
import AppStatePanel from '../common/AppStatePanel.vue';
import AppStatusChip from '../common/AppStatusChip.vue';
import TraceWaterfall from './TraceWaterfall.vue';
import TraceSpanTree from './TraceSpanTree.vue';
import RunTrack from './RunTrack.vue';
import FlowTracePanel from './FlowTracePanel.vue';
import FlowLogExportButton from './FlowLogExportButton.vue';
import { useRouter } from 'vue-router';
import { traceDomainColor, traceDomainLabel, traceRunMetrics } from './monitorTableUi';

const { t } = useI18n();
const router = useRouter();

function sendTraceToSelfImprovement() {
  const tid = deepLinkTraceId.value;
  if (!tid) return;
  emit('update:open', false);
  void router.push({ path: '/self-improvement', query: { traceId: tid } });
}

const props = defineProps<{
  open: boolean;
  detail: MonitorTrace | null;
  /** Persisted spans from the GetMonitorTrace detail API (monitor_trace_spans). */
  detailSpans?: unknown[];
  loading?: boolean;
  flowLines: MonitorLogLine[];
  activeCorrelation: { traceId: string; runId: string; sessionId: string };
}>();

const emit = defineEmits<{
  'update:open': [value: boolean];
  openChatSession: [sessionId: string];
  notify: [payload: { message: string; type: 'positive' | 'negative' | 'warning' }];
}>();

type DetailTab = 'track' | 'flow' | 'waterfall' | 'tree';

const detailTab = ref<DetailTab>('track');
/** 树 ↔ 瀑布 ↔ 轨迹 联动选中 */
const selectedSpanId = ref('');

const tabOptions = computed(() => [
  { value: 'track', label: t('monitorPage.traces.tabTrack'), icon: 'timeline' },
  { value: 'flow', label: t('monitorPage.traces.tabFlow'), icon: 'subject' },
  { value: 'waterfall', label: t('monitorPage.traces.tabWaterfall'), icon: 'waterfall_chart' },
  { value: 'tree', label: t('monitorPage.traces.tabTree'), icon: 'account_tree' },
]);

// 每次打开新 trace 复位 Tab 与选中态
watch(
  () => props.detail?.id,
  () => {
    detailTab.value = 'track';
    selectedSpanId.value = '';
  },
);

function domainLabel(row: MonitorTrace): string {
  return traceDomainLabel(t, row.domain);
}

function domainColor(row: MonitorTrace): string {
  return traceDomainColor(row.domain);
}

function formatLatency(ms: number): string {
  if (ms <= 0) return '-';
  if (ms < 1000) return `${ms}ms`;
  return `${(ms / 1000).toFixed(1)}s`;
}

/** 头部状态点色调（running 脉冲 / ok 绿 / error 红 / warn 橙 / 默认灰） */
const headTone = computed(() => {
  const s = String(props.detail?.status ?? '');
  if (s === 'running') return 'running';
  if (s === 'ok' || s === 'success') return 'ok';
  if (s === 'error') return 'error';
  if (s === 'timeout' || s === 'interrupted') return 'warn';
  return 'idle';
});

const detailJSON = computed(() => compactJSON(props.detail ?? {}));
const detailConfig = computed<Record<string, unknown>>(() => parseJSON(props.detail?.config_json || ''));

const spanList = computed(() => {
  if (!props.detail) return [];
  // Prefer persisted spans from the detail API; fall back to legacy metadata.spans.
  if (props.detailSpans?.length) return props.detailSpans;
  const metadata = parseJSON(props.detail.metadata_json || '');
  return Array.isArray(metadata.spans) ? metadata.spans : [];
});

/** 指标 stat 卡：Tokens / 延迟 / 成本 / Span / 错误 */
const metricCards = computed(() => {
  const d = props.detail;
  if (!d) return [];
  const cfg = detailConfig.value;
  const spanCount = Number(cfg.span_count ?? 0);
  const errorCount = Number(cfg.error_count ?? 0);
  const metrics = traceRunMetrics(d);
  return [
    {
      label: 'Tokens',
      icon: 'data_usage',
      value: metrics.total_tokens > 0 ? formatCompactInt(metrics.total_tokens) : '-',
      danger: false,
    },
    {
      label: t('monitorPage.traces.metricLatency'),
      icon: 'schedule',
      value: formatLatency(metrics.duration_ms),
      danger: false,
    },
    {
      label: t('monitorPage.traces.metricCost'),
      icon: 'payments',
      value: metrics.total_cost_usd > 0 ? formatCostUsd(metrics.total_cost_usd) : '-',
      danger: false,
    },
    {
      label: t('monitorPage.traces.metricSpans'),
      icon: 'account_tree',
      value: spanCount > 0 ? String(spanCount) : '-',
      danger: false,
    },
    {
      label: t('monitorPage.traces.metricErrors'),
      icon: 'error_outline',
      value: String(errorCount),
      danger: errorCount > 0,
    },
  ];
});

/** 错误面板：失败/超时/中断状态或存在错误 span 时展示 */
const errorPanel = computed(() => {
  const d = props.detail;
  if (!d) return { visible: false, title: '', lines: [] as string[] };
  const status = String(d.status || '');
  const errorCount = Number(detailConfig.value.error_count ?? 0);
  const errorSpans = spanList.value
    .filter((s: unknown) => String((s as Record<string, unknown>)?.status ?? '') === 'error')
    .slice(0, 5)
    .map((s: unknown) => {
      const r = s as Record<string, unknown>;
      const err = r.error && typeof r.error === 'object' ? (r.error as Record<string, unknown>).message : r.error;
      return `${String(r.name || r.kind || 'span')} — ${String(err || r.status || 'error')}`;
    });
  const statusInError = status === 'error' || status === 'timeout' || status === 'interrupted';
  if (!statusInError && errorCount <= 0 && errorSpans.length === 0) {
    return { visible: false, title: '', lines: [] as string[] };
  }
  const title =
    status === 'timeout'
      ? t('monitorPage.traces.errorTimeout')
      : status === 'interrupted'
        ? t('monitorPage.traces.errorInterrupted')
        : t('monitorPage.traces.errorFailed', { count: errorCount });
  return { visible: true, title, lines: errorSpans };
});

function onSpanSelect(id: string) {
  selectedSpanId.value = id;
}

const deepLinkTraceId = computed(() => props.detail?.id || props.activeCorrelation.traceId || props.detail?.key || '');

async function copyDeepLink() {
  const id = deepLinkTraceId.value;
  if (!id) return;
  const origin = typeof window !== 'undefined' ? window.location.origin : '';
  const url = `${origin}/monitor/logs?tab=traces&trace=${encodeURIComponent(id)}`;
  await copyToClipboard(url);
  emit('notify', { message: t('ops.common.copied'), type: 'positive' });
}

async function copyText(text: string) {
  if (!text) return;
  await copyToClipboard(text);
  emit('notify', { message: t('monitorPage.traces.copied'), type: 'positive' });
}

async function copyDetail() {
  await copyToClipboard(detailJSON.value);
  emit('notify', { message: t('monitorPage.traces.copied'), type: 'positive' });
}

function onExportFlow() {
  if (!props.flowLines.length) {
    emit('notify', { message: t('monitorPage.traces.exportEmpty'), type: 'warning' });
    return;
  }
  downloadFlowDiagnosticJsonl(props.activeCorrelation.traceId, props.flowLines);
  emit('notify', { message: t('monitorPage.traces.exportDone'), type: 'positive' });
}

const evalCase = useAddToEvalDataset();
const extractingEval = ref(false);

const INPUT_ATTR_KEYS = [
  'input',
  'prompt',
  'user_input',
  'query',
  'question',
  'gen_ai.prompt',
  'llm.prompt',
  'messages',
];
const OUTPUT_ATTR_KEYS = [
  'output',
  'response',
  'completion',
  'answer',
  'result',
  'gen_ai.completion',
  'llm.completion',
  'last_response',
];

function pickStringFromRecord(rec: Record<string, unknown>, keys: readonly string[]): string {
  for (const k of keys) {
    const val = rec[k];
    if (typeof val === 'string' && val.trim()) return val.trim();
    if (Array.isArray(val) && val.length > 0) {
      const text = JSON.stringify(val);
      if (text && text !== '[]') return text;
    }
  }
  return '';
}

function extractSpanIo(): { input: string; output: string } {
  const roots = normalizeTraceSpans(spanList.value);
  const allNodes = flattenSpanTree(roots, new Set());
  const llmNodes = allNodes.filter(
    (n) => /llm|model|chat|completion/i.test(n.kind) || /llm|model|chat|completion/i.test(n.name),
  );
  const orderedCandidates = [...roots, ...llmNodes, ...allNodes];

  let input = '';
  let output = '';

  for (const node of orderedCandidates) {
    if (!input) input = pickStringFromRecord(node.attributes, INPUT_ATTR_KEYS);
    if (!output) output = pickStringFromRecord(node.attributes, OUTPUT_ATTR_KEYS);
    if (input && output) break;
  }

  for (const raw of spanList.value) {
    if (input && output) break;
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) continue;
    const row = raw as Record<string, unknown>;
    if (!input) input = pickStringFromRecord(row, INPUT_ATTR_KEYS);
    if (!output) output = pickStringFromRecord(row, OUTPUT_ATTR_KEYS);
  }

  const meta = parseJSON(props.detail?.metadata_json || '');
  if (!input)
    input = pickStringFromRecord(detailConfig.value, INPUT_ATTR_KEYS) || pickStringFromRecord(meta, INPUT_ATTR_KEYS);
  if (!output)
    output = pickStringFromRecord(detailConfig.value, OUTPUT_ATTR_KEYS) || pickStringFromRecord(meta, OUTPUT_ATTR_KEYS);

  return { input, output };
}

function extractTraceFailureReason(): string {
  if (errorPanel.value.lines.length > 0) {
    return errorPanel.value.lines.slice(0, 2).join('; ');
  }
  const cfgErr = pickStringFromRecord(detailConfig.value, ['error_message', 'error', 'failure_reason']);
  if (cfgErr) return cfgErr;
  if (errorPanel.value.visible && errorPanel.value.title) {
    return errorPanel.value.title;
  }
  return '';
}

async function openTraceEvalDialog(asBadcase: boolean) {
  if (extractingEval.value) return;
  const isTeam = Boolean(props.detail?.domain === 'team' || props.detail?.team_name);
  if (isTeam && !asBadcase) {
    await evalCase.openWith({ input: '', expected_output: '', is_team: true });
    return;
  }

  const { input, output } = extractSpanIo();
  const sessionId = props.activeCorrelation.sessionId || props.detail?.session_id || '';
  const fallbackInput = props.detail?.description?.trim() || props.detail?.name?.trim() || '';

  const traceId = props.activeCorrelation.traceId || props.detail?.key || props.detail?.id || '';
  const reason = extractTraceFailureReason();
  const defaultRubric = asBadcase
    ? reason
      ? t('domains.traceEval.badcaseRubricTemplate', { reason })
      : t('domains.traceEval.badcaseDefaultRubric')
    : '';

  extractingEval.value = true;
  try {
    await evalCase.openWith({
      input,
      expected_output: asBadcase ? '' : output,
      source_trace_id: traceId || undefined,
      source_session_id: sessionId || undefined,
      badcase: asBadcase,
      default_rubric: defaultRubric || undefined,
      default_dataset_name: asBadcase ? 'Badcases' : undefined,
      hydrate_from_session: Boolean(sessionId),
      fallback_input: fallbackInput || undefined,
    });
  } finally {
    extractingEval.value = false;
  }
}
</script>

<style scoped>
.trace-head__status {
  flex-shrink: 0;
  width: 12px;
  height: 12px;
  border-radius: var(--nt-radius-pill);
  background: var(--nt-text-3);
}

.trace-head__status--ok {
  background: var(--nt-success, var(--nt-up));
  box-shadow: 0 0 8px color-mix(in srgb, var(--nt-success, var(--nt-up)) 55%, transparent);
}

.trace-head__status--error {
  background: var(--nt-danger);
  box-shadow: 0 0 8px color-mix(in srgb, var(--nt-danger) 55%, transparent);
}

.trace-head__status--warn {
  background: var(--nt-warn);
}

.trace-head__status--running {
  background: var(--nt-accent);
  animation: trace-head-pulse 1.4s ease-in-out infinite;
}

@keyframes trace-head-pulse {
  0%,
  100% {
    box-shadow: 0 0 0 0 color-mix(in srgb, var(--nt-accent) 45%, transparent);
  }

  50% {
    box-shadow: 0 0 0 6px color-mix(in srgb, var(--nt-accent) 0%, transparent);
  }
}

.trace-head__bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2) var(--nt-space-3);
  margin-top: var(--nt-space-1);
}

.trace-head__ids {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-2) var(--nt-space-4);
  color: var(--nt-text-2);
  min-width: 0;
}

.trace-head__actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-1);
}

.trace-head__btn {
  white-space: nowrap;
  flex-shrink: 0;
}

.trace-error-banner {
  display: flex;
  align-items: flex-start;
  gap: var(--nt-space-2);
  padding: var(--nt-space-3) var(--nt-space-4);
  border-radius: var(--nt-radius-m);
  border: 1px solid color-mix(in srgb, var(--nt-danger) 42%, transparent);
  background: color-mix(in srgb, var(--nt-danger) 14%, transparent);
  color: var(--nt-danger);
}

.trace-error-banner__icon {
  flex-shrink: 0;
  margin-top: calc(var(--nt-space-1) / 2);
}

.trace-error-banner__body {
  min-width: 0;
  flex: 1;
}

.trace-error-banner__title {
  font-weight: 600;
  line-height: 1.4;
}

.trace-error-banner__line {
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-1);
  margin-top: calc(var(--nt-space-1) / 2);
  overflow-wrap: anywhere;
}

.trace-head__id {
  font-size: var(--nt-fs-micro);
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
}

.text-mono {
  font-family: var(--nt-font-mono, ui-monospace, SFMono-Regular, Menlo, Consolas, monospace);
  font-variant-numeric: tabular-nums;
}

/* ── 指标 stat 卡 ── */
.trace-metrics {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
  gap: var(--nt-space-3);
  margin-bottom: var(--nt-space-4);
}

.trace-metric-card {
  display: flex;
  align-items: center;
  gap: var(--nt-space-3);
  padding: var(--nt-space-3) var(--nt-space-4);
  border-radius: var(--nt-radius-l);
  border: 1px solid var(--nt-border-1);
  background: var(--nt-data-bg);
}

.trace-metric-card__icon {
  color: var(--nt-accent);
  flex-shrink: 0;
}

.trace-metric-card__label {
  font-size: var(--nt-fs-micro);
  color: var(--nt-text-2);
}

.trace-metric-card__value {
  font-size: var(--nt-fs-num-lg);
  font-weight: 700;
  line-height: 1.2;
  font-variant-numeric: tabular-nums;
}

.trace-metric-card--danger {
  border-color: color-mix(in srgb, var(--nt-danger) 45%, var(--nt-border-1));
}

.trace-metric-card--danger .trace-metric-card__icon,
.trace-metric-card--danger .trace-metric-card__value {
  color: var(--nt-danger);
}

/* ── 元信息 definition grid ── */
.trace-meta-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: var(--nt-space-3) var(--nt-space-6);
  padding: var(--nt-space-3) var(--nt-space-4);
  margin-bottom: var(--nt-space-4);
  border-radius: var(--nt-radius-l);
  border: 1px solid var(--nt-border-1);
  background: var(--nt-data-bg);
}

.trace-meta-item__label {
  font-size: var(--nt-fs-micro);
  color: var(--nt-text-2);
  margin-bottom: var(--nt-space-1);
}

.trace-meta-item__value {
  font-size: var(--nt-fs-panel);
}

.trace-meta-item__sub {
  margin-left: var(--nt-space-2);
  font-size: var(--nt-fs-micro);
  color: var(--nt-text-2);
}

/* ── 胶囊分段 Tab ── */
.trace-tabs {
  margin-bottom: var(--nt-space-3);
}

.trace-tabs__toggle {
  border: 1px solid var(--nt-border-1);
  background: var(--nt-data-bg);
  max-width: 480px;
}

.trace-panel {
  min-height: 240px;
}

.trace-panel__hint {
  color: var(--nt-text-2);
}
</style>

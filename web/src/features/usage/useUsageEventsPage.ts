import { computed, ref } from 'vue';
import { storeToRefs } from 'pinia';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import { useUsageStore } from '../../stores/usage';
import { usePlatformStore } from '../../stores/platform';
import { useAgentsCatalogStore } from '../../stores/agents/catalog';
import { useTeamsStore } from '../../stores/teams';
import type { ModelUsageBreakdownRow, ModelUsageOverview, ModelUsageQuery, ModelUsageTrendPoint } from './types';
import { getModelUsageOverview, listModelUsageTrends, listTopAgentUsage, listTopModelUsage } from './api';
import { aggregateProvidersFromModels, formatUtcDateKey } from './usageAnalytics';
import { useFailureReasons } from './useFailureReasons';
import { formatUsdFromMicro } from './moneyFormat';
import { downloadBlob } from '../../composables/useFileDownload';
import { prompt } from '../../composables/useAppPrompt';
import { USAGE_EVENTS_PAGE_SIZE_DEFAULT } from '../constants/queryLimits';
import { appStatusMeta } from '../ui/appStatusMeta';
import { isForbiddenApiError } from '../../utils/kratosError';

/** Default retention when purging; independent of the view filter range. */
export const DEFAULT_PURGE_RETAIN_DAYS = 30;

const PURGE_RETAIN_DAYS = [7, 30, 90, 365];

/** 用量事件状态枚举（label 复用 AppStatusChip 的 i18n 元数据） */
// 与后端 NormalizeStatus 的规范值一致（error 归一为 failed，单列出来只会筛出同一批）
const USAGE_EVENT_STATUSES = ['success', 'failed', 'timeout', 'cancelled'];

type FilterOption = { label: string; value: string };

export function useUsageEventsPage() {
  const $q = useQuasar();
  const { t, te } = useI18n();
  const usageStore = useUsageStore();
  const platformStore = usePlatformStore();
  const agentsCatalog = useAgentsCatalogStore();
  const teamsStore = useTeamsStore();
  const { events, eventsTotal, eventsLoading, eventsError, exporting } = storeToRefs(usageStore);
  /** 事件列表 403：页面据此渲染 forbidden 态（无重试）。 */
  const eventsForbidden = ref(false);
  const page = ref(1);
  const pageSize = ref(USAGE_EVENTS_PAGE_SIZE_DEFAULT);
  const pageMax = computed(() => Math.max(1, Math.ceil(Math.max(0, eventsTotal.value) / pageSize.value)));
  const filters = ref<Omit<ModelUsageQuery, 'limit' | 'offset'>>({ range: '7d' });
  /** Purge retention is independent of the list filter `range` (e.g. 24h must not mean 24 days). */
  const retainDays = ref(DEFAULT_PURGE_RETAIN_DAYS);

  // 后端支持的范围：all / today / 7d / 30d / month / 90d
  const rangeOptions = computed(() => [
    { label: t('ops.usage.range.all'), value: 'all' },
    { label: t('ops.usage.range.today'), value: 'today' },
    { label: t('ops.usage.range.7d'), value: '7d' },
    { label: t('ops.usage.range.30d'), value: '30d' },
    { label: t('ops.usage.range.month'), value: 'month' },
    { label: t('ops.usage.range.90d'), value: '90d' },
  ]);

  const lastSyncedAt = ref<Date | null>(null);

  // ── 汇总：同一组筛选下的费用、调用、Token、按日/按时趋势（GET /v1/usage/overview）──
  const failures = useFailureReasons();
  const summary = ref<ModelUsageOverview | null>(null);
  const summaryError = ref('');
  const summaryForbidden = ref(false);
  const summaryLoading = ref(false);
  let summarySeq = 0;
  async function loadSummary() {
    const seq = ++summarySeq;
    summaryLoading.value = true;
    summaryForbidden.value = false;
    try {
      const q = filterQuery();
      const next = await getModelUsageOverview(q);
      if (seq !== summarySeq) return;
      const isSingleDay = q.range === 'today' || (Boolean(q.start_date) && q.start_date === q.end_date);
      if (isSingleDay) {
        try {
          const hourly = await listModelUsageTrends({ ...q, granularity: 'hour' });
          if (seq !== summarySeq) return;
          if (hourly.length > 0) next.trends = hourly;
        } catch {
          // Hourly fallback silently preserves daily overview trends.
        }
      }
      summary.value = next;
      summaryError.value = '';
      lastSyncedAt.value = new Date();
    } catch (reason) {
      if (seq !== summarySeq) return;
      summaryForbidden.value = isForbiddenApiError(reason);
      summaryError.value = reason instanceof Error ? reason.message : t('uiSystem.operations.loadFailed');
    } finally {
      if (seq === summarySeq) summaryLoading.value = false;
    }
  }

  // ── 全量排行（模型 / 供应商 / Agent，上限 200 行，用于底部可排序多维页签表）──
  const modelsBreakdown = ref<ModelUsageBreakdownRow[]>([]);
  const agentsBreakdown = ref<ModelUsageBreakdownRow[]>([]);
  const providersBreakdown = computed(() => aggregateProvidersFromModels(modelsBreakdown.value));
  const breakdownLoading = ref(false);
  let breakdownSeq = 0;
  async function loadBreakdowns() {
    const seq = ++breakdownSeq;
    breakdownLoading.value = true;
    try {
      const q = { ...filterQuery(), limit: 200 };
      const [models, agents] = await Promise.all([
        listTopModelUsage(q).catch(() => [] as ModelUsageBreakdownRow[]),
        listTopAgentUsage(q).catch(() => [] as ModelUsageBreakdownRow[]),
      ]);
      if (seq !== breakdownSeq) return;
      modelsBreakdown.value = models;
      agentsBreakdown.value = agents;
    } finally {
      if (seq === breakdownSeq) breakdownLoading.value = false;
    }
  }

  // ── 53 周热力图背景数据（仅随非日期筛选联动，点击热力图格子时不闪烁重载）──
  const heatmapPoints = ref<ModelUsageTrendPoint[]>([]);
  const heatmapLoading = ref(false);
  let heatmapSeq = 0;
  async function loadHeatmap() {
    const seq = ++heatmapSeq;
    heatmapLoading.value = true;
    try {
      const f = filters.value;
      const pts = await listModelUsageTrends({
        range: '53w',
        provider_code: f.provider_code || undefined,
        model_api_id: f.model_api_id || undefined,
        agent_id: f.agent_id || undefined,
        team_id: f.team_id || undefined,
        usage_kind: f.usage_kind || undefined,
        status: f.status || undefined,
        effort: f.effort || undefined,
      });
      if (seq !== heatmapSeq) return;
      heatmapPoints.value = pts;
    } catch {
      // Heatmap failure is non-blocking; summary error banner covers API errors.
    } finally {
      if (seq === heatmapSeq) heatmapLoading.value = false;
    }
  }

  // ── 热力图选中单日后的 24 小时分布 ──
  const selectedDayHourly = ref<ModelUsageTrendPoint[]>([]);
  const selectedDayHourlyLoading = ref(false);
  let hourlySeq = 0;
  async function loadSelectedDayHourly() {
    const start = filters.value.start_date?.trim();
    const end = filters.value.end_date?.trim();
    if (!start || !end || start !== end) {
      selectedDayHourly.value = [];
      return;
    }
    const seq = ++hourlySeq;
    selectedDayHourlyLoading.value = true;
    try {
      const pts = await listModelUsageTrends({
        ...filterQuery(),
        granularity: 'hour',
      });
      if (seq !== hourlySeq) return;
      selectedDayHourly.value = pts;
    } catch {
      if (seq === hourlySeq) selectedDayHourly.value = [];
    } finally {
      if (seq === hourlySeq) selectedDayHourlyLoading.value = false;
    }
  }

  const activeRangeBounds = computed(() => {
    const now = new Date();
    const todayUtc = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate()));
    const end = formatUtcDateKey(todayUtc);
    switch (filters.value.range) {
      case 'today':
        return { start: end, end };
      case '7d':
        return { start: formatUtcDateKey(new Date(todayUtc.getTime() - 6 * 86_400_000)), end };
      case 'month':
        return {
          start: formatUtcDateKey(new Date(Date.UTC(todayUtc.getUTCFullYear(), todayUtc.getUTCMonth(), 1))),
          end,
        };
      case '30d':
        return { start: formatUtcDateKey(new Date(todayUtc.getTime() - 29 * 86_400_000)), end };
      case '90d':
        return { start: formatUtcDateKey(new Date(todayUtc.getTime() - 89 * 86_400_000)), end };
      default:
        return { start: '', end: '' };
    }
  });
  const statusOptions = computed(() =>
    USAGE_EVENT_STATUSES.map((v) => ({
      label: t(appStatusMeta(v)?.labelKey ?? 'common.status.unknown'),
      value: v,
    })),
  );
  // 与 biz/usage Kind* 枚举全量对齐（含 aux_* 辅助计量与 unknown 兜底）
  const kindLabel = (k: string) => (te(`usageKinds.${k}`) ? t(`usageKinds.${k}`) : k);
  const usageKindOptions = computed(() => [
    { label: t('usageEventsPage.kindAll'), value: '' },
    { label: kindLabel('chat_turn'), value: 'chat_turn' },
    { label: kindLabel('team_member'), value: 'team_member' },
    { label: kindLabel('team_turn'), value: 'team_turn' },
    { label: kindLabel('aux_subagent'), value: 'aux_subagent' },
    { label: kindLabel('aux_title'), value: 'aux_title' },
    { label: kindLabel('aux_intent'), value: 'aux_intent' },
    { label: kindLabel('aux_evolution'), value: 'aux_evolution' },
    { label: kindLabel('aux_memory_extract'), value: 'aux_memory_extract' },
    { label: kindLabel('aux_moc_summary'), value: 'aux_moc_summary' },
    { label: kindLabel('aux_entity_merge'), value: 'aux_entity_merge' },
    { label: kindLabel('aux_embedding'), value: 'aux_embedding' },
    { label: kindLabel('aux_eval_judge'), value: 'aux_eval_judge' },
    { label: kindLabel('aux_planner_decompose'), value: 'aux_planner_decompose' },
    { label: kindLabel('aux_allocator_match'), value: 'aux_allocator_match' },
    { label: kindLabel('unknown'), value: 'unknown' },
  ]);
  // LBG-6：思考强度过滤（与 biz.ThinkingEffort* 枚举一致；值为技术枚举不翻译）
  const effortOptions = computed(() => [
    { label: t('usageEventsPage.effortAll'), value: '' },
    { label: 'off', value: 'off' },
    { label: 'low', value: 'low' },
    { label: 'medium', value: 'medium' },
    { label: 'high', value: 'high' },
    { label: 'max', value: 'max' },
  ]);

  // ── 筛选下拉选项（显示名称、提交 ID/code；数据源为现有目录 Store，无新增 API） ──
  const agentOptions = ref<FilterOption[]>([]);
  const teamOptions = ref<FilterOption[]>([]);

  const providerOptions = computed<FilterOption[]>(() => {
    const codes = new Set<string>();
    for (const row of platformStore.providerModels) {
      if (row.provider) codes.add(row.provider);
    }
    return Array.from(codes)
      .sort((a, b) => a.localeCompare(b))
      .map((p) => ({ label: p, value: p }));
  });

  /** 模型选项随 Provider 联动；未选 Provider 时列出全部模型 */
  const modelOptions = computed<FilterOption[]>(() => {
    const provider = filters.value.provider_code?.trim() ?? '';
    const seen = new Map<string, string>();
    for (const row of platformStore.providerModels) {
      if (!row.model || (provider && row.provider !== provider)) continue;
      if (!seen.has(row.model)) {
        seen.set(row.model, row.name || row.model);
      }
    }
    return Array.from(seen.entries())
      .map(([value, label]) => ({ label, value }))
      .sort((a, b) => a.label.localeCompare(b.label));
  });

  async function loadFilterOptions() {
    const tasks: Promise<void>[] = [];
    if (platformStore.providerModels.length === 0) {
      tasks.push(
        platformStore.loadProviderModels().catch(() => {
          /* 选项加载失败不阻塞列表 */
        }),
      );
    }
    tasks.push(
      agentsCatalog
        .fetchAgents({ limit: 200 })
        .then((agents) => {
          agentOptions.value = agents.map((a) => ({
            label: a.display_name || a.agent_key || a.id,
            value: a.id,
          }));
        })
        .catch(() => {
          /* 选项加载失败不阻塞列表 */
        }),
    );
    tasks.push(
      teamsStore
        .loadTeams()
        .then(() => {
          teamOptions.value = teamsStore.teams.map((t) => ({
            label: t.display_name || t.team_key || t.id,
            value: t.id,
          }));
        })
        .catch(() => {
          /* 选项加载失败不阻塞列表 */
        }),
    );
    await Promise.all(tasks);
  }

  /** Provider 变化时，若已选模型不属于新 Provider 则清空模型筛选 */
  function onProviderFilterChange() {
    const model = filters.value.model_api_id?.trim();
    if (model && !modelOptions.value.some((o) => o.value === model)) {
      filters.value.model_api_id = undefined;
    }
  }

  /** 规范化筛选（q-select clear 产生 null，统一转 undefined，避免请求体出现 null） */
  function filterQuery(): Omit<ModelUsageQuery, 'limit' | 'offset'> {
    const f = filters.value;
    return {
      range: f.start_date && f.end_date ? undefined : f.range,
      start_date: f.start_date || undefined,
      end_date: f.end_date || undefined,
      provider_code: f.provider_code || undefined,
      model_api_id: f.model_api_id || undefined,
      agent_id: f.agent_id || undefined,
      team_id: f.team_id || undefined,
      usage_kind: f.usage_kind || undefined,
      status: f.status || undefined,
      effort: f.effort || undefined,
    };
  }

  function buildQuery(): ModelUsageQuery {
    return {
      ...filterQuery(),
      limit: pageSize.value,
      offset: (page.value - 1) * pageSize.value,
    };
  }

  async function load() {
    eventsForbidden.value = false;
    try {
      const result = await usageStore.loadEvents(buildQuery());
      if (page.value > pageMax.value) {
        page.value = pageMax.value;
        await usageStore.loadEvents(buildQuery());
      }
      return result;
    } catch (reason) {
      eventsForbidden.value = isForbiddenApiError(reason);
      eventsError.value = reason instanceof Error ? reason.message : t('uiSystem.operations.loadFailed');
      return undefined;
    }
  }

  function onPage(next: number) {
    if (next === page.value) return;
    page.value = next;
    void load();
  }

  function onPageSize(next: number) {
    pageSize.value = next;
    page.value = 1;
    void load();
  }

  async function exportCsv() {
    if (exporting.value) return;
    // Export uses the same filters but the dedicated export RPC (higher row cap).
    try {
      const csv = await usageStore.exportEventsCsv(filterQuery());
      const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' });
      downloadBlob(blob, `usage-events-${new Date().toISOString().slice(0, 10)}.csv`);
    } catch {
      $q.notify({ type: 'negative', message: t('usageEventsPage.exportFailed') });
    }
  }

  async function loadFailuresIfRelevant() {
    const status = filters.value.status?.trim();
    if (status === 'success' || status === 'cancelled') {
      failures.clear();
      return;
    }
    await failures.load(filterQuery());
  }

  async function purgeEvents() {
    const deleted = await usageStore.purgeEvents(retainDays.value);
    page.value = 1;
    await Promise.all([load(), loadSummary(), loadBreakdowns(), loadHeatmap(), loadFailuresIfRelevant()]);
    return deleted;
  }

  /** 筛选变了：明细回到第 1 页，汇总、多维排行、失败原因一起重算。 */
  function reloadAll(options: { refreshHeatmap?: boolean } = {}) {
    page.value = 1;
    void load();
    void loadSummary();
    void loadBreakdowns();
    void loadFailuresIfRelevant();
    void loadSelectedDayHourly();
    if (options.refreshHeatmap !== false) {
      void loadHeatmap();
    }
  }

  function selectHeatmapDates(startDate: string, endDate: string) {
    filters.value.start_date = startDate;
    filters.value.end_date = endDate;
    reloadAll({ refreshHeatmap: false });
  }

  function clearHeatmapDates() {
    if (!filters.value.start_date && !filters.value.end_date) return;
    filters.value.start_date = undefined;
    filters.value.end_date = undefined;
    reloadAll({ refreshHeatmap: false });
  }

  function selectPresetRange(range: string) {
    filters.value.range = range;
    filters.value.start_date = undefined;
    filters.value.end_date = undefined;
    reloadAll({ refreshHeatmap: false });
  }

  function formatMoney(value?: number) {
    return formatUsdFromMicro(value);
  }

  /** 延迟列：原始毫秒格式化为可读时长（如 4m27s / 267.0s / 320ms） */
  function formatLatency(ms?: number) {
    if (ms == null || Number.isNaN(ms)) return '—';
    if (ms < 1000) return `${Math.round(ms)}ms`;
    const s = ms / 1000;
    if (s < 60) return `${s.toFixed(1)}s`;
    const totalSec = Math.round(s);
    const m = Math.floor(totalSec / 60);
    return `${m}m${totalSec % 60}s`;
  }

  function truncate(msg?: string, max = 80) {
    const s = (msg ?? '').trim();
    if (s.length <= max) return s || '—';
    return `${s.slice(0, max)}…`;
  }

  const purging = ref(false);

  /** 保留天数选择收进确认 Dialog（radio），不再占用工具栏坑位 */
  function onPurgeConfirm() {
    void (async () => {
      const days = await prompt({
        title: t('usageEventsPage.purgeTitle'),
        message: t('usageEventsPage.purgeMessage'),
        type: 'radio',
        defaultValue: String(retainDays.value),
        confirmLabel: t('usageEventsPage.purgeConfirm'),
        tone: 'danger',
        items: PURGE_RETAIN_DAYS.map((days) => ({
          label: t('usageEventsPage.keepDays', { days }),
          value: String(days),
        })),
      });
      if (days === null) return;
      if (purging.value || !PURGE_RETAIN_DAYS.includes(Number(days))) return;
      retainDays.value = Number(days);
      purging.value = true;
      try {
        const deleted = await purgeEvents();
        $q.notify({ type: 'positive', message: t('usageEventsPage.purgeSuccess', { count: deleted }) });
      } catch (err) {
        console.warn('[usage-events] purge failed', err);
        $q.notify({ type: 'negative', message: t('usageEventsPage.purgeFailed') });
      } finally {
        purging.value = false;
      }
    })();
  }

  function resetFilters() {
    filters.value = { range: filters.value.range || '7d' };
    reloadAll({ refreshHeatmap: true });
  }

  return {
    events,
    eventsTotal,
    page,
    pageSize,
    pageMax,
    onPage,
    onPageSize,
    loading: eventsLoading,
    error: eventsError,
    forbidden: eventsForbidden,
    exporting,
    filters,
    rangeOptions,
    statusOptions,
    usageKindOptions,
    effortOptions,
    providerOptions,
    modelOptions,
    agentOptions,
    teamOptions,
    loadFilterOptions,
    onProviderFilterChange,
    purging,
    load,
    reloadAll,
    selectHeatmapDates,
    clearHeatmapDates,
    selectPresetRange,
    summary,
    summaryError,
    summaryForbidden,
    summaryLoading,
    modelsBreakdown,
    providersBreakdown,
    agentsBreakdown,
    breakdownLoading,
    heatmapPoints,
    heatmapLoading,
    selectedDayHourly,
    selectedDayHourlyLoading,
    activeRangeBounds,
    lastSyncedAt,
    failures,
    exportCsv,
    purgeEvents,
    onPurgeConfirm,
    resetFilters,
    formatMoney,
    formatLatency,
    truncate,
  };
}

import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { storeToRefs } from 'pinia';
import { Notify } from 'quasar';
import { useI18n } from 'vue-i18n';
import { useMonitorStore } from '../../stores/monitor';
import type { AuditQuery, MonitorTrace } from './types';
import { AUDIT_DEFAULT_PAGE_SIZE } from '../constants/queryLimits';
import { useMonitorRunNavigation } from './useMonitorRunNavigation';
import { useMonitorRealtimeEvents } from './useMonitorRealtimeEvents';
import { useMonitorTraceFlow } from './useMonitorTraceFlow';
import { useMonitorLogStreamPanel } from './useMonitorLogStreamPanel';
import { useMonitorTraces } from './useMonitorTraces';
import { useMonitorRunsLive } from './useMonitorRunsLive';

// 追踪与日志（2026-11-19）：原 usage / alerts 两个页签挪到「健康与告警」(/monitor/health)，旧链接由路由转过去
const VALID_TABS = ['traces', 'events', 'logs', 'audit', 'desktop'] as const;

export function useMonitorPage() {
  const route = useRoute();
  const router = useRouter();
  const { t } = useI18n();
  const monitorStore = useMonitorStore();
  const { auditLogs, auditTotal } = storeToRefs(monitorStore);
  const initialTab = String(route.query.tab || 'traces');
  const tab = ref(VALID_TABS.includes(initialTab as (typeof VALID_TABS)[number]) ? initialTab : 'traces');
  const highlightUsageEventId = ref(String(route.query.usage_event_id || '').trim());
  const loadingAudit = ref(false);
  const error = ref('');

  // ── Runs（Traces）：筛选/分页/计数状态在 useMonitorTraces；WS 生命周期事件防抖触发刷新 ──
  const runs = useMonitorTraces();
  const runsLive = useMonitorRunsLive(() => void runs.refresh());

  const loading = computed(() => loadingAudit.value || realtimeEvents.historyLoading.value || runs.loading.value);

  const { openRunsTab } = useMonitorRunNavigation();

  // ── Realtime Events (pulse 条 + 历史表，共享 runs.rows 以保持 completion 关联新鲜) ──
  const realtimeEvents = useMonitorRealtimeEvents(runs.rows);

  // ── Trace Flow (was in TraceList.vue) ──
  const traceDetail = ref<MonitorTrace | null>(null);
  const traceDetailOpen = ref(false);
  const traceFlow = useMonitorTraceFlow(traceDetail, traceDetailOpen);

  // ── Log Stream (was in LogStreamPanel.vue) ──
  const logStream = useMonitorLogStreamPanel(computed(() => tab.value === 'logs'));

  // ── Notify handler (was inline in MonitorPage.vue) ──
  function notify(payload: { message: string; type: 'positive' | 'negative' | 'warning' }) {
    Notify.create({ message: payload.message, type: payload.type, position: 'top' });
  }

  const autoRefreshMs = 30_000;
  let refreshTimer: ReturnType<typeof setInterval> | null = null;

  function refreshActiveTab() {
    if (typeof document !== 'undefined' && document.visibilityState !== 'visible') return;
    if (tab.value === 'audit') void loadAudit();
    else if (tab.value === 'events') void loadEvents();
    else if (tab.value === 'traces') void runs.refresh();
  }

  /**
   * 下钻进来的定位参数：trace / trace_id（运行 ID）、session（会话 ID）、status（只看某种状态）。
   * 运行 ID 与会话 ID 都走关键词（服务端关键词匹配 id / trace_key / session_id）；带运行 ID 时找到就直接打开详情。
   */
  function readDeepParams() {
    return {
      trace: String(route.query.trace || route.query.trace_id || '').trim(),
      session: String(route.query.session || '').trim(),
      status: String(route.query.status || '').trim(),
    };
  }

  const initialDeep = readDeepParams();
  if (initialDeep.trace || initialDeep.session) runs.keyword.value = initialDeep.trace || initialDeep.session;
  if (initialDeep.status) runs.status.value = initialDeep.status;

  async function openDeepTraceIfMatched(traceId: string) {
    if (!traceId) return;
    const hit = runs.rows.value.find((r) => r.id === traceId || r.key === traceId);
    if (hit) {
      await traceFlow.openTraceDetail(hit);
      return;
    }
    // Not on current page (e.g. system/skill internal trace or older page): fetch directly by id.
    try {
      const detailRes = await monitorStore.fetchTraceDetail(traceId);
      if (detailRes?.trace && (detailRes.trace.id || detailRes.trace.key)) {
        const merged: MonitorTrace = {
          ...detailRes.trace,
          config_json: detailRes.config_json || detailRes.trace.config_json,
          metadata_json: detailRes.metadata_json || detailRes.trace.metadata_json,
        };
        await traceFlow.openTraceDetail(merged, detailRes);
      }
    } catch {
      // Trace not found or inaccessible; keep list view visible.
    }
  }

  onMounted(async () => {
    refreshTimer = setInterval(refreshActiveTab, autoRefreshMs);
    await loadAll();
    await openDeepTraceIfMatched(initialDeep.trace);
  });

  onUnmounted(() => {
    if (refreshTimer != null) {
      clearInterval(refreshTimer);
      refreshTimer = null;
    }
  });

  watch(tab, async (value) => {
    if (!VALID_TABS.includes(value as (typeof VALID_TABS)[number])) {
      tab.value = 'traces';
      return;
    }
    await router.replace({ query: { ...route.query, tab: value } });
  });

  // 外部导航（如 Overview/Usage 下钻 openRunsTab 只改 query）同步回 tab，否则同页跳转不生效。
  watch(
    () => route.query.tab,
    (value) => {
      const v = String(value || '');
      if (VALID_TABS.includes(v as (typeof VALID_TABS)[number]) && v !== tab.value) {
        tab.value = v;
      }
    },
  );

  watch(
    () => route.query.usage_event_id,
    (id) => {
      highlightUsageEventId.value = String(id || '').trim();
      if (highlightUsageEventId.value && tab.value !== 'traces') {
        tab.value = 'traces';
      }
    },
  );

  // 已停留在本页时通过链接下钻（?trace= / ?trace_id= / ?session= / ?status=）仍须同步筛选并自动打开详情。
  watch(
    () => [route.query.trace, route.query.trace_id, route.query.session, route.query.status] as const,
    async () => {
      const { trace, session, status } = readDeepParams();
      if (!trace && !session && !status) return;
      if (tab.value !== 'traces') tab.value = 'traces';
      const nextKw = trace || session;
      if (runs.page.value !== 1) runs.page.value = 1;
      if (nextKw && runs.keyword.value !== nextKw) runs.keyword.value = nextKw;
      if (status && runs.status.value !== status) runs.status.value = status;
      if (trace) {
        await runs.refresh();
        await openDeepTraceIfMatched(trace);
      }
    },
  );

  async function resetTraceFilters() {
    runs.resetFilters();
    highlightUsageEventId.value = '';
    const nextQuery = { ...route.query };
    let changed = false;
    for (const k of ['trace', 'trace_id', 'session', 'status', 'usage_event_id']) {
      if (k in nextQuery) {
        delete nextQuery[k];
        changed = true;
      }
    }
    if (changed) {
      await router.replace({ query: nextQuery });
    }
  }

  async function loadAll() {
    error.value = '';
    try {
      await Promise.all([loadAudit(), loadEvents(), runs.refresh()]);
    } catch (err) {
      error.value = err instanceof Error ? err.message : t('ops.traces.loadFailed');
    }
  }

  // AuditTable 服务端分页/筛选：记住最近一次查询，tab 切换/定时刷新时沿用。
  // exclude_system 默认值必须与 AuditTable 的 hideSystem 初始值一致（初始加载不走子组件 watch）。
  let lastAuditQuery: AuditQuery = { limit: AUDIT_DEFAULT_PAGE_SIZE, offset: 0, exclude_system: true };

  async function loadAudit(query?: AuditQuery) {
    if (query) lastAuditQuery = query;
    loadingAudit.value = true;
    try {
      await monitorStore.loadAuditLogs(lastAuditQuery);
    } finally {
      loadingAudit.value = false;
    }
  }

  async function handleClearAudit() {
    try {
      const deleted = await monitorStore.clearAuditLogs();
      notify({ message: t('monitorPage.audit.cleared', { count: deleted }), type: 'positive' });
    } catch (e) {
      notify({
        message: e instanceof Error ? e.message : t('monitorPage.audit.clearFailed'),
        type: 'negative',
      });
    }
  }

  async function loadEvents() {
    await realtimeEvents.refreshHistory();
  }

  function confirmClearEvents() {
    Notify.create({
      // 仅清空 pulse 实时条（页面刷新后也会重建），持久化事件记录不受影响
      message: t('monitorPage.events.clearPulseConfirm'),
      type: 'info',
      position: 'top',
      actions: [
        { label: t('common.cancel'), color: 'white', handler: () => {} },
        { label: t('common.confirm'), color: 'primary', handler: () => realtimeEvents.clearPulse() },
      ],
    });
  }

  function confirmClearFlow() {
    Notify.create({
      message: t('monitorPage.logs.clearFlowConfirm'),
      type: 'warning',
      position: 'top',
      actions: [
        { label: t('common.cancel'), color: 'white', handler: () => {} },
        { label: t('common.confirm'), color: 'red', handler: () => logStream.clearFlowLogs() },
      ],
    });
  }

  function openTraceById(traceId: string) {
    const tid = String(traceId || '').trim();
    if (!tid) return;
    tab.value = 'traces';
    void openDeepTraceIfMatched(tid);
  }

  return {
    tab,
    highlightUsageEventId,
    auditRows: auditLogs,
    auditTotal,
    loadingAudit,
    error: computed(() => error.value || realtimeEvents.historyError.value || runs.error.value),
    loading,
    loadAll,
    loadAudit,
    handleClearAudit,
    loadEvents,
    // Runs（Traces）：列表数据 + 筛选/分页 + chips 计数 + WS 实时状态
    traces: runs.rows,
    tracesTotal: runs.total,
    traceStatusCounts: runs.statusCounts,
    traceDomainCounts: runs.domainCounts,
    loadingTraces: runs.loading,
    traceKeyword: runs.keyword,
    traceStatus: runs.status,
    traceDomain: runs.domain,
    tracePage: runs.page,
    tracePageSize: runs.pageSize,
    runsLiveState: runsLive.state,
    loadTraces: runs.refresh,
    resetTraceFilters,
    openRunsTab,
    openTraceById,
    // Realtime events (pulse + history + actions，含 openChatSession/openLinkedRun)
    ...realtimeEvents,
    // Trace flow
    flowLines: traceFlow.flowLines,
    detailSpans: traceFlow.detailSpans,
    traceDetailLoading: traceFlow.loading,
    activeCorrelation: traceFlow.activeCorrelation,
    loadFlowHistory: traceFlow.loadFlowHistory,
    startFlowStream: traceFlow.startFlowStream,
    stopFlowStream: traceFlow.stopFlowStream,
    openTraceDetail: traceFlow.openTraceDetail,
    traceDetail,
    traceDetailOpen,
    // Log stream
    ...logStream,
    // Notify & confirm
    notify,
    confirmClearEvents,
    confirmClearFlow,
  };
}

/**
 * 健康与告警页（/monitor/health）取数：最近自检历史、最近触发的告警、运行时自愈。
 * 三块各自读取，一块失败只在那一块里说明，不整页报错；每分钟和切回页面时刷新。
 */
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { storeToRefs } from 'pinia';
import { useMonitorStore } from '../../stores/monitor';
import { getHealStats, listHealRecords, listMonitorEvents } from './api';
import type { HealRecord, HealStats, PlatformResource } from './types';

const REFRESH_MS = 60_000;
const DAY_MS = 24 * 3600_000;
const SELF_CHECK_HISTORY_LIMIT = 8;
const ALERT_EVENTS_LIMIT = 100;
const HEAL_RECORDS_LIMIT = 20;

function message(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

export function useMonitorHealth(options: { onAutoRefresh?: () => void } = {}) {
  const store = useMonitorStore();
  const { selfCheckReports, selfCheckLoading, selfCheckTriggering } = storeToRefs(store);
  const selfCheckError = ref('');
  const alerts = ref<PlatformResource[]>([]);
  /** 告警事件总数（接口给的 total；alerts 取最近 100 条） */
  const alertsTotal = ref(0);
  const alertsError = ref('');
  const alertsLoading = ref(false);
  const heal = ref<HealStats | null>(null);
  const healRecords = ref<HealRecord[]>([]);
  const healRecordsTotal = ref(0);
  const healError = ref('');
  const healLoading = ref(false);
  const refreshing = ref(false);
  const lastSyncedAt = ref('');

  let selfCheckSeq = 0;
  let alertsSeq = 0;
  let healSeq = 0;
  let activeRefreshes = 0;

  const latest = computed(() => selfCheckReports.value[0] ?? null);
  /** 失败项排在前面：一眼看到哪里坏了。 */
  const checks = computed(() => {
    const rows = latest.value?.check_results ?? [];
    const rank = (s: string) => (s === 'failed' ? 0 : s === 'warning' ? 1 : 2);
    return [...rows].sort((a, b) => rank(a.status) - rank(b.status));
  });
  const failedChecks = computed(() => checks.value.filter((c) => c.status !== 'passed').length);
  const alerts24h = computed(() => {
    const since = Date.now() - DAY_MS;
    return alerts.value.filter((a) => Date.parse(a.created_at) >= since).length;
  });
  const alerts24hTruncated = computed(
    () =>
      alerts.value.length >= ALERT_EVENTS_LIMIT &&
      alerts24h.value >= ALERT_EVENTS_LIMIT &&
      alertsTotal.value > ALERT_EVENTS_LIMIT,
  );

  async function loadSelfCheck() {
    const seq = ++selfCheckSeq;
    try {
      await store.loadSelfCheckReports(SELF_CHECK_HISTORY_LIMIT);
      if (seq !== selfCheckSeq) return;
      selfCheckError.value = '';
    } catch (err) {
      if (seq !== selfCheckSeq) return;
      selfCheckError.value = message(err);
    }
  }

  async function triggerSelfCheck() {
    const seq = ++selfCheckSeq;
    try {
      const report = await store.triggerSelfCheckAction();
      if (seq !== selfCheckSeq) return null;
      selfCheckError.value = '';
      lastSyncedAt.value = new Date().toISOString();
      return report;
    } catch (err) {
      if (seq !== selfCheckSeq) return null;
      selfCheckError.value = message(err);
      return null;
    }
  }

  async function loadAlerts() {
    const seq = ++alertsSeq;
    alertsLoading.value = true;
    try {
      const res = await listMonitorEvents({ event_type: 'alert.fired', limit: ALERT_EVENTS_LIMIT });
      if (seq !== alertsSeq) return;
      alerts.value = res.items;
      alertsTotal.value = res.total;
      alertsError.value = '';
    } catch (err) {
      if (seq !== alertsSeq) return;
      alertsError.value = message(err);
    } finally {
      if (seq === alertsSeq) alertsLoading.value = false;
    }
  }

  async function loadHeal() {
    const seq = ++healSeq;
    healLoading.value = true;
    try {
      const [stats, records] = await Promise.all([getHealStats(), listHealRecords(HEAL_RECORDS_LIMIT)]);
      if (seq !== healSeq) return;
      heal.value = stats;
      healRecords.value = records.items;
      healRecordsTotal.value = records.total;
      healError.value = '';
    } catch (err) {
      if (seq !== healSeq) return;
      healError.value = message(err);
    } finally {
      if (seq === healSeq) healLoading.value = false;
    }
  }

  let lastAt = 0;
  async function refresh() {
    lastAt = Date.now();
    activeRefreshes += 1;
    refreshing.value = true;
    try {
      const result = await Promise.all([loadSelfCheck(), loadAlerts(), loadHeal()]);
      lastSyncedAt.value = new Date().toISOString();
      return result;
    } finally {
      activeRefreshes -= 1;
      if (activeRefreshes <= 0) {
        activeRefreshes = 0;
        refreshing.value = false;
      }
    }
  }

  let timer: ReturnType<typeof setInterval> | null = null;
  function autoRefresh() {
    void refresh();
    options.onAutoRefresh?.();
  }
  // 内置浏览器等环境会频繁切换可见性，15 秒内不重复拉
  function onVisible() {
    if (document.visibilityState === 'visible' && Date.now() - lastAt > 15_000) autoRefresh();
  }
  onMounted(() => {
    void refresh();
    timer = setInterval(() => {
      if (document.visibilityState === 'visible') autoRefresh();
    }, REFRESH_MS);
    document.addEventListener('visibilitychange', onVisible);
  });
  onUnmounted(() => {
    if (timer) clearInterval(timer);
    document.removeEventListener('visibilitychange', onVisible);
  });

  return {
    selfCheckReports,
    latest,
    checks,
    failedChecks,
    selfCheckLoading,
    selfCheckTriggering,
    selfCheckError,
    triggerSelfCheck,
    alerts,
    alertsTotal,
    alerts24h,
    alerts24hTruncated,
    alertsLoading,
    alertsError,
    heal,
    healRecords,
    healRecordsTotal,
    healLoading,
    healError,
    refreshing,
    lastSyncedAt,
    refresh,
  };
}

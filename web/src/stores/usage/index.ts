import { defineStore } from 'pinia';
import { ref } from 'vue';
import {
  exportUsageEventsCsv,
  getCacheHitRatioStats,
  getModelUsageOverview,
  listModelUsageEvents,
  listModelUsageTrends,
  purgeUsageEvents,
} from '../../features/usage/api';
import type {
  CacheHitRatioStat,
  ModelTokenUsageEvent,
  ModelUsageOverview,
  ModelUsageQuery,
  ModelUsageTrendPoint,
} from '../../features/usage/types';
import { isForbiddenApiError } from '../../utils/kratosError';

export const useUsageStore = defineStore('usage', () => {
  const overview = ref<ModelUsageOverview | null>(null);
  const trends = ref<ModelUsageTrendPoint[]>([]);
  const events = ref<ModelTokenUsageEvent[]>([]);
  const eventsTotal = ref(0);
  const loading = ref(false);
  const error = ref('');
  const eventsLoading = ref(false);
  const eventsError = ref('');
  const exporting = ref(false);

  let overviewSeq = 0;
  let eventsSeq = 0;

  async function loadOverview(query: ModelUsageQuery = {}, trendGranularity: 'day' | 'hour' = 'day') {
    const seq = ++overviewSeq;
    loading.value = true;
    error.value = '';
    try {
      const o = await getModelUsageOverview(query);
      if (seq !== overviewSeq) return o;
      if (trendGranularity === 'hour') {
        o.trends = await listModelUsageTrends({ ...query, granularity: 'hour' });
        if (seq !== overviewSeq) return o;
      }
      overview.value = o;
      return o;
    } catch (e) {
      if (seq === overviewSeq) {
        error.value = e instanceof Error ? e.message : String(e);
      }
      throw e;
    } finally {
      if (seq === overviewSeq) loading.value = false;
    }
  }

  async function fetchOverview(query?: ModelUsageQuery): Promise<ModelUsageOverview> {
    return getModelUsageOverview(query);
  }

  async function fetchEvents(query: ModelUsageQuery = {}) {
    return listModelUsageEvents(query);
  }

  async function loadTrends(query?: ModelUsageQuery) {
    trends.value = await listModelUsageTrends(query);
  }

  async function loadEvents(query: ModelUsageQuery = {}) {
    const seq = ++eventsSeq;
    eventsLoading.value = true;
    eventsError.value = '';
    try {
      const result = await listModelUsageEvents(query);
      if (seq !== eventsSeq) return result;
      events.value = result.items;
      eventsTotal.value = result.total;
      return result;
    } catch (e) {
      if (seq === eventsSeq) {
        eventsError.value = e instanceof Error ? e.message : String(e);
        if (isForbiddenApiError(e)) {
          events.value = [];
          eventsTotal.value = 0;
        }
      }
      throw e;
    } finally {
      if (seq === eventsSeq) eventsLoading.value = false;
    }
  }

  async function exportEventsCsv(query: ModelUsageQuery = {}): Promise<string> {
    exporting.value = true;
    try {
      return await exportUsageEventsCsv(query);
    } finally {
      exporting.value = false;
    }
  }

  async function purgeEvents(retainDays: number): Promise<number> {
    const result = await purgeUsageEvents(retainDays);
    return result.deleted_count;
  }

  // --- 29-token §9.3 prompt 缓存命中率（平台级门禁 RPC） ---
  const cacheHitStats = ref<CacheHitRatioStat[]>([]);
  const cacheHitLoading = ref(false);
  // 非管理员调用 403 时置位，卡片据此静默隐藏（观测性降级，不弹错误）。
  const cacheHitDenied = ref(false);

  async function loadCacheHitStats(windowHours = 24) {
    cacheHitLoading.value = true;
    try {
      cacheHitStats.value = await getCacheHitRatioStats(windowHours);
      cacheHitDenied.value = false;
    } catch (err) {
      // 403 是预期的观测性降级（非管理员隐藏卡片，见上方注释）；
      // 其余错误同样要留痕，否则"无权限"与"查询故障"无法区分。
      console.warn('[usage] cache hit stats load failed', err);
      cacheHitDenied.value = true;
      cacheHitStats.value = [];
    } finally {
      cacheHitLoading.value = false;
    }
  }

  return {
    overview,
    trends,
    events,
    eventsTotal,
    loading,
    error,
    eventsLoading,
    eventsError,
    exporting,
    cacheHitStats,
    cacheHitLoading,
    cacheHitDenied,
    loadOverview,
    fetchOverview,
    fetchEvents,
    loadTrends,
    loadEvents,
    exportEventsCsv,
    purgeEvents,
    loadCacheHitStats,
  };
});

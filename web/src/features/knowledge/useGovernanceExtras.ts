/**
 * 治理视图和检索测试里几处取数（组件不直接调接口，统一收在这里）：
 * - useGovernanceTotals：体检总览上的全貌数字（关系构成、实体数、悬空链接）
 * - useEntityMerge：实体合并建议与合并动作
 * - useHitSharedEntities：命中的几篇文档共同提到的实体
 */
import { ref, type Ref } from 'vue';
import { getCollectionHealth, listEntityMergeSuggestions, mergeKnowledgeEntities } from './api';
import { getCollectionTopology, listDocEntities } from './topology/api';
import { rankSharedEntities, type SharedEntity } from './hitTrace';
import type { TopoTotals } from './topology/types';
import type { CollectionHealth, EntityMergeSuggestion, MergeEntitiesResult } from './types';

/** 体检总览的全貌数字。两路各自失败都不抛错：拿不到的那一项显示「—」，不挡体检主流程。 */
export function useGovernanceTotals(collectionId: () => string) {
  const totals = ref<TopoTotals | null>(null);
  const health = ref<CollectionHealth | null>(null);

  async function load(): Promise<void> {
    const id = collectionId();
    if (!id) {
      totals.value = null;
      health.value = null;
      return;
    }
    const [topo, h] = await Promise.allSettled([
      // 只要总数：每簇取 1 篇、不要实体层。
      getCollectionTopology(id, { docsPerCluster: 1, entityLimit: -1 }),
      getCollectionHealth(id),
    ]);
    if (id !== collectionId()) return; // 换库了，迟到的结果不要
    totals.value = topo.status === 'fulfilled' ? topo.value.totals : null;
    health.value = h.status === 'fulfilled' ? h.value : null;
  }

  return { totals, health, load };
}

/** 实体合并建议：拉清单、合并一对。 */
export function useEntityMerge(collectionId: () => string) {
  const items = ref<EntityMergeSuggestion[]>([]);
  const loading = ref(false);
  const error = ref('');
  /** 正在合并的那一对（keeper-mergee）；空 = 没有进行中的合并。 */
  const mergingKey = ref('');
  const last = ref<MergeEntitiesResult | null>(null);

  const keyOf = (sg: EntityMergeSuggestion) => `${sg.keeper_id}-${sg.mergee_id}`;

  async function load(): Promise<void> {
    const id = collectionId();
    if (!id) {
      items.value = [];
      return;
    }
    loading.value = true;
    error.value = '';
    try {
      const res = await listEntityMergeSuggestions(id);
      if (id !== collectionId()) return;
      items.value = res;
    } catch (e) {
      if (id !== collectionId()) return;
      items.value = [];
      error.value = e instanceof Error ? e.message : String(e);
    } finally {
      loading.value = false;
    }
  }

  /** 合并一对；成功返回 true 并重拉清单。同一时间只跑一个合并。 */
  async function merge(sg: EntityMergeSuggestion): Promise<boolean> {
    if (mergingKey.value) return false;
    mergingKey.value = keyOf(sg);
    try {
      last.value = await mergeKnowledgeEntities({
        collectionId: collectionId(),
        keeperId: sg.keeper_id,
        mergeeIds: [sg.mergee_id],
      });
      await load();
      return true;
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
      return false;
    } finally {
      mergingKey.value = '';
    }
  }

  function reset() {
    last.value = null;
    error.value = '';
  }

  return { items, loading, error, mergingKey, last, keyOf, load, merge, reset };
}

/** 命中的几篇文档共同提到的实体（口径见 hitTrace.ts）。失败时清空，不抛错。 */
export function useHitSharedEntities(collectionId: () => string, query: Ref<string>) {
  const shared = ref<SharedEntity[]>([]);
  let seq = 0;

  async function load(docIds: string[]): Promise<void> {
    const mine = ++seq;
    if (!docIds.length) {
      shared.value = [];
      return;
    }
    try {
      const byDoc = await listDocEntities(collectionId(), docIds, 12);
      if (mine !== seq) return;
      shared.value = rankSharedEntities(byDoc, query.value || '', 10);
    } catch (e) {
      if (mine !== seq) return;
      console.warn('[hit-test] load doc entities failed', e);
      shared.value = [];
    }
  }

  function clear() {
    seq += 1;
    shared.value = [];
  }

  return { shared, load, clear };
}

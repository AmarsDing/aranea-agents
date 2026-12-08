import { defineStore } from 'pinia';
import { ref } from 'vue';
import {
  createHook,
  deleteHook,
  listHooks,
  listHooksPaged,
  updateHook,
  type HookListQuery,
} from '../../features/hooks/api';
import { listHookDeliveries, type HookDeliveryListQuery, type HookDeliveryRow } from '../../features/hooks/deliveries';
import type { HookRow, HookRuleConfig } from '../../features/hooks/types';

export const useHooksStore = defineStore('hooks', () => {
  const hooks = ref<HookRow[]>([]);
  const total = ref(0);
  const loading = ref(false);

  const deliveries = ref<HookDeliveryRow[]>([]);
  const deliveriesTotal = ref(0);
  const deliveriesLoading = ref(false);

  let hooksSeq = 0;
  let deliveriesSeq = 0;
  let currentHooksPage = 1;

  async function loadHooks(query?: HookListQuery): Promise<HookRow[]> {
    const seq = ++hooksSeq;
    loading.value = true;
    try {
      if (query) {
        currentHooksPage = query.page ?? 1;
        const result = await listHooksPaged(query);
        if (seq !== hooksSeq) return hooks.value;
        hooks.value = result.items;
        total.value = result.total;
        return hooks.value;
      }
      currentHooksPage = 1;
      const list = await listHooks();
      if (seq !== hooksSeq) return hooks.value;
      hooks.value = list;
      total.value = list.length;
      return hooks.value;
    } finally {
      if (seq === hooksSeq) loading.value = false;
    }
  }

  async function addHook(
    input: {
      key: string;
      name: string;
      description?: string;
      enabled?: boolean;
      sort_order?: number;
      rule: HookRuleConfig;
    },
    options?: { optimistic?: boolean },
  ): Promise<HookRow> {
    const created = await createHook(input);
    // 非第 1 页或调用方即将从服务端重拉列表时，避免乐观前插造成错页闪动。
    if (options?.optimistic !== false && currentHooksPage === 1) {
      hooks.value = [created, ...hooks.value.filter((row) => row.id !== created.id)];
    }
    total.value += 1;
    return created;
  }

  async function saveHook(
    id: string,
    patch: Partial<Pick<HookRow, 'key' | 'name' | 'description' | 'enabled' | 'sort_order' | 'status'>> & {
      rule?: HookRuleConfig;
    },
  ): Promise<HookRow> {
    const updated = await updateHook(id, patch);
    hooks.value = hooks.value.map((row) => (row.id === updated.id ? updated : row));
    return updated;
  }

  async function removeHook(id: string): Promise<void> {
    await deleteHook(id);
    hooks.value = hooks.value.filter((row) => row.id !== id);
    total.value = Math.max(0, total.value - 1);
  }

  async function loadDeliveries(
    query: HookDeliveryListQuery = {},
  ): Promise<{ items: HookDeliveryRow[]; total: number }> {
    const seq = ++deliveriesSeq;
    deliveriesLoading.value = true;
    try {
      const data = await listHookDeliveries(query);
      if (seq !== deliveriesSeq) return data;
      deliveries.value = data.items;
      deliveriesTotal.value = data.total;
      return data;
    } finally {
      if (seq === deliveriesSeq) deliveriesLoading.value = false;
    }
  }

  return {
    hooks,
    total,
    loading,
    loadHooks,
    addHook,
    saveHook,
    removeHook,
    deliveries,
    deliveriesTotal,
    deliveriesLoading,
    loadDeliveries,
  };
});

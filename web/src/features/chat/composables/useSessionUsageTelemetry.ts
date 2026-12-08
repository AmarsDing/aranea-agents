import { onScopeDispose, ref, watch, type Ref } from 'vue';
import { useUsageStore } from '../../../stores/usage';
import type { ModelTokenUsageEvent, ProviderQuotaSnapshot, UsageQuotaDashboard } from '../../usage/types';
import type { Turn } from '../v2Types';

export function useSessionUsageTelemetry(sessionId: Readonly<Ref<string>>, active: Readonly<Ref<boolean>>) {
  const store = useUsageStore();
  const rows = ref<ModelTokenUsageEvent[]>([]);
  let request = 0;

  watch(
    [sessionId, active],
    ([id, running], before, onCleanup) => {
      const revision = ++request;
      if (!id || running) return;
      const timer = window.setTimeout(
        () => {
          void store
            .fetchEvents({ session_id: id, range: '30d', limit: 24, usage_kind: 'chat_turn' })
            .then((result) => {
              if (revision === request) rows.value = result.items;
            })
            .catch(() => {
              if (revision === request) rows.value = [];
            });
        },
        before?.[0] === id ? 850 : 0,
      );
      onCleanup(() => {
        request++;
        window.clearTimeout(timer);
      });
    },
    { immediate: true },
  );

  watch(
    sessionId,
    () => {
      rows.value = [];
    },
    { flush: 'sync' },
  );
  return { rows, ...useQuotaTelemetry(sessionId) };
}

export function useQuotaTelemetry(contextKey: Readonly<Ref<string>>) {
  const budget = ref<UsageQuotaDashboard>();
  const subscription = ref<ProviderQuotaSnapshot>();
  const budgetLoading = ref(false);
  const budgetError = ref('');
  let budgetRequest = 0;

  watch(
    contextKey,
    () => {
      budget.value = undefined;
      subscription.value = undefined;
      budgetError.value = '';
      budgetLoading.value = false;
      budgetRequest++;
    },
    { flush: 'sync' },
  );

  onScopeDispose(() => {
    budgetRequest++;
  });

  async function loadBudget() {
    if (budgetLoading.value) return;
    const revision = ++budgetRequest;
    budgetLoading.value = true;
    budgetError.value = '';
    try {
      const store = useUsageStore();
      for (let attempt = 0; attempt < 13 && revision === budgetRequest; attempt++) {
        const data = await store.fetchOverview({ range: 'today' });
        if (revision !== budgetRequest) break;
        budget.value = data.quota_dashboard;
        subscription.value = data.antigravity_quota;
        if (!subscription.value?.refreshing) break;
        await new Promise((resolve) => window.setTimeout(resolve, 3000));
      }
    } catch (error) {
      if (revision === budgetRequest) budgetError.value = error instanceof Error ? error.message : '';
    } finally {
      if (revision === budgetRequest) budgetLoading.value = false;
    }
  }

  return { budget, subscription, budgetLoading, budgetError, loadBudget };
}

export function useTurnUsageTelemetry() {
  const rows = ref<ModelTokenUsageEvent[]>([]);
  const loading = ref(false);
  const error = ref('');
  let loaded = '';
  let revision = 0;

  async function load(turn: Turn) {
    if (loaded === turn.ID) return;
    const request = ++revision;
    loading.value = true;
    loaded = turn.ID;
    error.value = '';
    rows.value = [];
    try {
      const store = useUsageStore();
      const result = await store.fetchEvents({
        session_id: turn.SessionID,
        message_id: turn.ID,
        range: 'all',
        limit: 25,
      });
      if (request === revision) rows.value = result.items;
    } catch (reason) {
      if (request === revision) {
        error.value = reason instanceof Error ? reason.message : String(reason);
        loaded = '';
      }
    } finally {
      if (request === revision) loading.value = false;
    }
  }
  return { rows, loading, error, load };
}

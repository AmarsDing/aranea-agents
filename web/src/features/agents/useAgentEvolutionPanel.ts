import { computed, ref, watch } from 'vue';
import { useQuasar } from 'quasar';
import { confirm } from '../../composables/useAppConfirm';
import { useI18n } from 'vue-i18n';

import type { EvolutionMetrics, EvolutionSuggestion } from './types';
import { useAgentDetailStore } from '../../stores/agents/detail';

export function useAgentEvolutionPanel(
  agentId: () => string,
  range: () => string,
  onFilesChanged?: () => void,
) {
  const $q = useQuasar();
  const { t } = useI18n();
  const agentDetailStore = useAgentDetailStore();
  const metricsLoading = ref(false);
  const metrics = ref<EvolutionMetrics | null>(null);
  const suggestions = ref<EvolutionSuggestion[]>([]);
  const applyingId = ref<string | null>(null);
  const rejectingId = ref<string | null>(null);
  const rejectLoading = ref(false);
  const rollbackingId = ref<string | null>(null);

  const rejectDialogOpen = ref(false);
  const rejectReason = ref('');
  const detailDialogOpen = ref(false);
  const detailSuggestion = ref<EvolutionSuggestion | null>(null);

  const pendingSuggestionsCount = computed(() => suggestions.value.filter((s) => s.status === 'pending').length);

  let metricsSeq = 0;
  let suggestionsSeq = 0;

  async function fetchMetrics() {
    const id = agentId();
    const seq = ++metricsSeq;
    if (!id) {
      metricsLoading.value = false;
      metrics.value = null;
      return;
    }
    metricsLoading.value = true;
    try {
      const next = await agentDetailStore.fetchEvolutionMetrics(id, range());
      if (seq !== metricsSeq) return;
      metrics.value = next;
    } catch {
      if (seq !== metricsSeq) return;
      metrics.value = null;
    } finally {
      if (seq === metricsSeq) {
        metricsLoading.value = false;
      }
    }
  }

  async function fetchSuggestions() {
    const id = agentId();
    const seq = ++suggestionsSeq;
    if (!id) {
      suggestions.value = [];
      return;
    }
    try {
      const next = await agentDetailStore.fetchEvolutionSuggestions(id);
      if (seq !== suggestionsSeq) return;
      suggestions.value = next;
    } catch {
      if (seq !== suggestionsSeq) return;
      suggestions.value = [];
    }
  }

  async function onApply(id: string) {
    const aid = agentId();
    if (!aid) return;
    const ok = await confirm({
      title: '应用进化建议',
      message: '确定应用此进化建议？将修改 Agent 的相关配置。',
      tone: 'danger',
    });
    if (!ok) return;
    applyingId.value = id;
    try {
      await agentDetailStore.applyEvolution(aid, id);
      await fetchSuggestions();
      await fetchMetrics();
      onFilesChanged?.();
    } catch (e: unknown) {
      // 后端会拒绝通知类建议（无可应用内容）——把原因告知用户。
      const msg = e instanceof Error ? e.message : String(e);
      $q.notify({ type: 'warning', message: msg || '应用失败' });
    } finally {
      applyingId.value = null;
    }
  }

  function onReject(id: string) {
    if (!agentId()) return;
    rejectingId.value = id;
    rejectReason.value = '';
    rejectDialogOpen.value = true;
  }

  async function confirmReject() {
    const aid = agentId();
    const id = rejectingId.value;
    if (!aid || !id) return;
    rejectLoading.value = true;
    try {
      await agentDetailStore.rejectEvolution(aid, id, rejectReason.value || undefined);
      rejectDialogOpen.value = false;
      await fetchSuggestions();
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      $q.notify({ type: 'warning', message: msg || t('agentSettings.evolution.operationFailed') });
    } finally {
      rejectLoading.value = false;
    }
  }

  function onShowDetail(id: string) {
    detailSuggestion.value = suggestions.value.find((s) => s.id === id) ?? null;
    detailDialogOpen.value = true;
  }

  async function onRollback(id: string) {
    const aid = agentId();
    if (!aid) return;
    const ok = await confirm({
      title: t('agentSettings.evolution.rollbackConfirmTitle'),
      message: t('agentSettings.evolution.rollbackConfirmMessage'),
      tone: 'danger',
    });
    if (!ok) return;
    rollbackingId.value = id;
    try {
      await agentDetailStore.rollbackEvolution(aid, id);
      await fetchSuggestions();
      await fetchMetrics();
      onFilesChanged?.();
    } catch (e: unknown) {
      const msg = e instanceof Error ? e.message : String(e);
      $q.notify({ type: 'warning', message: msg || t('agentSettings.evolution.operationFailed') });
    } finally {
      rollbackingId.value = null;
    }
  }

  watch(
    () => [agentId(), range()],
    () => {
      void fetchMetrics();
      void fetchSuggestions();
    },
    { immediate: true },
  );

  return {
    metricsLoading,
    metrics,
    suggestions,
    applyingId,
    rejectingId,
    rejectLoading,
    rollbackingId,
    rejectDialogOpen,
    rejectReason,
    detailDialogOpen,
    detailSuggestion,
    pendingSuggestionsCount,
    onApply,
    onReject,
    confirmReject,
    onShowDetail,
    onRollback,
  };
}

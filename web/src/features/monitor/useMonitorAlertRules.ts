import { onMounted } from 'vue';
import { storeToRefs } from 'pinia';
import { useQuasar } from 'quasar';
import { confirm } from '../../composables/useAppConfirm';
import { useI18n } from 'vue-i18n';
import { useMonitorStore } from '../../stores/monitor/index';
import type { MonitorAlertRule } from './types';

export function useMonitorAlertRules() {
  const $q = useQuasar();
  const { t } = useI18n();
  const monitorStore = useMonitorStore();
  const { alertRules, alertRulesLoading, alertRulesSaving, alertChannelOptions, alertMetrics, alertMetricsLoading } =
    storeToRefs(monitorStore);

  async function load() {
    try {
      await Promise.all([
        monitorStore.loadAlertRules(),
        monitorStore.loadAlertMetrics(),
        monitorStore.loadAlertChannelOptions(),
      ]);
    } catch (e) {
      $q.notify({ type: 'negative', message: e instanceof Error ? e.message : t('monitorPage.alerts.loadFailed') });
    }
  }

  async function save(rules: MonitorAlertRule[]) {
    try {
      await monitorStore.saveAlertRules(rules);
      $q.notify({ type: 'positive', message: t('monitorPage.alerts.saved') });
    } catch (e) {
      $q.notify({ type: 'negative', message: e instanceof Error ? e.message : t('monitorPage.alerts.saveFailed') });
    }
  }

  /** 删除已持久化规则前的破坏性操作确认（红线 #4：对话框只在 composable/Page 层）。 */
  function confirmRemoveRule(ruleName: string): Promise<boolean> {
    return confirm({
      title: t('monitorPage.alerts.removeConfirmTitle'),
      message: t('monitorPage.alerts.removeConfirmMessage', { name: ruleName }),
      cancelLabel: t('common.cancel'),
      confirmLabel: t('monitorPage.alerts.rule.delete'),
      tone: 'danger',
    });
  }

  /** 刷新覆盖未保存修改前的确认。 */
  function confirmDiscardChanges(): Promise<boolean> {
    return confirm({
      title: t('ops.health.rulesTitle'),
      message: t('ops.health.rulesUnsavedConfirm'),
      cancelLabel: t('common.cancel'),
      confirmLabel: t('ops.common.refresh'),
      tone: 'danger',
    });
  }

  async function reloadMetrics() {
    try {
      await monitorStore.loadAlertMetrics();
    } catch {
      /* background metric refresh is best-effort; avoid toast spam */
    }
  }

  onMounted(() => {
    void load();
  });

  return {
    rules: alertRules,
    loading: alertRulesLoading,
    saving: alertRulesSaving,
    channelOptions: alertChannelOptions,
    metrics: alertMetrics,
    metricsLoading: alertMetricsLoading,
    load,
    reloadMetrics,
    save,
    confirmRemoveRule,
    confirmDiscardChanges,
  };
}

<template>
  <div class="sys-alerts-tab">
    <MonitorAlertRules
      :rules="alertRules"
      :metrics="alertMetrics"
      :channel-options="alertChannelOptions"
      :loading="alertRulesLoading"
      :saving="alertRulesSaving"
      :metrics-loading="alertMetricsLoading"
      :confirm-remove="confirmRemoveAlertRule"
      :confirm-discard="confirmDiscardAlertRules"
      show-health-link
      @reload="loadAlertRules"
      @save="saveAlertRules"
    />
  </div>
</template>

<script setup lang="ts">
import MonitorAlertRules from '../monitor/MonitorAlertRules.vue';
import { useMonitorAlertRules } from '../../features/monitor/useMonitorAlertRules';

const {
  rules: alertRules,
  channelOptions: alertChannelOptions,
  loading: alertRulesLoading,
  saving: alertRulesSaving,
  metrics: alertMetrics,
  metricsLoading: alertMetricsLoading,
  load: loadAlertRules,
  save: saveAlertRules,
  confirmRemoveRule: confirmRemoveAlertRule,
  confirmDiscardChanges: confirmDiscardAlertRules,
} = useMonitorAlertRules();
</script>

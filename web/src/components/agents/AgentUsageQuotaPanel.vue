<template>
  <section class="settings-section">
    <div class="section-heading">
      <div class="section-heading__main">
        <div class="section-title">
          <span class="section-title__text">用量配额</span>
        </div>
        <p class="settings-section__hint">
          按本 Agent 配置月度费用上限（USD）；Chat 每次对话前自动校验，超限将拒绝新 Turn。
        </p>
      </div>
      <div class="settings-section__actions">
        <q-btn
          outline
          dense
          no-caps
          color="primary"
          icon="refresh"
          label="刷新"
          :loading="checking"
          @click="loadQuota"
        />
      </div>
    </div>

    <q-banner v-if="error" rounded role="alert" class="bg-negative text-white q-mb-md">{{ error }}</q-banner>

    <div class="settings-subsection-grid">
      <div v-if="check && agentId" class="settings-subsection settings-subsection--span">
        <div class="settings-subsection__head">
          <div>
            <div class="settings-subsection__title">{{ $t('agentAssembly.quotaPeriodTitle') }}</div>
            <p class="settings-subsection__hint">{{ reasonText }}</p>
          </div>
          <q-chip
            dense
            :color="check.allowed ? 'positive' : 'negative'"
            text-color="white"
            :label="check.allowed ? '允许继续对话' : '已超限'"
          />
        </div>
        <div v-if="hasActiveQuota" class="quota-kpi-grid">
          <div class="quota-kpi-tile">
            <span class="quota-kpi-tile__label">已消耗</span>
            <span class="quota-kpi-tile__value">${{ microUsdToUsd(check.spent_micro_usd) }}</span>
          </div>
          <div class="quota-kpi-tile">
            <span class="quota-kpi-tile__label">{{ $t('usageQuota.remaining') }}</span>
            <span class="quota-kpi-tile__value">${{ microUsdToUsd(check.remaining_micro_usd) }}</span>
          </div>
          <div v-if="check.quota?.monthly_micro_usd" class="quota-kpi-tile">
            <span class="quota-kpi-tile__label">{{ $t('usageQuota.monthlyLimit') }}</span>
            <span class="quota-kpi-tile__value">${{ microUsdToUsd(check.quota.monthly_micro_usd) }}</span>
          </div>
        </div>
        <div v-if="hasActiveQuota && quotaUsageRatio !== null" class="quota-progress">
          <div class="quota-progress__meta">
            <span>{{ $t('agentAssembly.quotaUsageRatio') }}</span>
            <span>{{ Math.round(quotaUsageRatio * 100) }}%</span>
          </div>
          <q-linear-progress
            :value="Math.min(1, quotaUsageRatio)"
            :color="quotaUsageRatio >= 0.9 ? 'negative' : quotaUsageRatio >= 0.7 ? 'warning' : 'primary'"
            size="6px"
            rounded
          />
        </div>
      </div>

      <div class="settings-subsection settings-subsection--span">
        <div class="settings-subsection__head">
          <div>
            <div class="settings-subsection__title">{{ $t('agentAssembly.quotaBudgetSection') }}</div>
            <p class="settings-subsection__hint">{{ $t('agentAssembly.quotaBudgetHint') }}</p>
          </div>
        </div>
        <div class="app-form-field-grid app-form-field-grid--3col as-form-block-lg">
          <q-input
            v-model.number="monthlyUsd"
            dense
            outlined
            type="number"
            min="0"
            step="0.01"
            prefix="$"
            label="月预算 (USD)"
            hint="留空或 0 表示不限制"
            lazy-rules
            :rules="monthlyUsdRules"
          />
          <q-input
            v-model="periodStart"
            dense
            outlined
            input-class="ar-mono"
            label="周期开始"
            placeholder="YYYY-MM-DD"
            hint="留空自动取当自然月；过期后自动重置"
            lazy-rules
            :rules="periodStartRules"
          />
          <q-input
            v-model="periodEnd"
            dense
            outlined
            input-class="ar-mono"
            label="周期结束"
            placeholder="YYYY-MM-DD"
            hint="留空自动取当自然月；过期后自动重置"
            lazy-rules
            :rules="periodEndRules"
          />
        </div>
        <div class="app-actions-bar app-actions-bar--start q-mt-md">
          <q-btn
            color="primary"
            unelevated
            no-caps
            icon="save"
            label="保存配额"
            :loading="saving"
            :disable="!agentId"
            @click="saveQuota"
          />
        </div>
      </div>

      <div class="settings-subsection settings-subsection--span">
        <div class="settings-subsection__head">
          <div>
            <div class="settings-subsection__title">预算告警阈值</div>
            <p class="settings-subsection__hint">
              当月消耗达到月预算比例时写入监控事件（<code>usage.budget_alert</code>），同一阈值 60 分钟内不重复通知。
            </p>
          </div>
          <q-toggle v-model="alertEnabled" label="启用" />
        </div>
        <div class="as-form-row" :class="{ 'settings-subsection--dimmed': !alertEnabled }">
          <q-input
            v-model.number="alertRatioPct"
            class="as-field-xs"
            dense
            outlined
            type="number"
            min="1"
            max="100"
            suffix="%"
            label="告警比例"
            :disable="!alertEnabled"
            lazy-rules
            :rules="alertRatioRules"
          />
          <q-btn
            color="primary"
            unelevated
            no-caps
            icon="notifications_active"
            label="保存告警"
            :loading="alertSaving"
            :disable="!agentId"
            @click="saveAlert"
          />
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, toRef } from 'vue';
import { useAgentUsageQuota } from '../../features/usage/useAgentUsageQuota';

const props = defineProps<{
  agentId: string;
}>();

const {
  monthlyUsd,
  periodStart,
  periodEnd,
  saving,
  checking,
  error,
  check,
  reasonText,
  hasActiveQuota,
  alertRatioPct,
  alertEnabled,
  alertSaving,
  monthlyUsdRules,
  periodStartRules,
  periodEndRules,
  alertRatioRules,
  microUsdToUsd,
  loadQuota,
  saveQuota,
  saveAlert,
} = useAgentUsageQuota(toRef(props, 'agentId'));

const quotaUsageRatio = computed(() => {
  const limit = check.value?.quota?.monthly_micro_usd ?? 0;
  if (!limit || limit <= 0) return null;
  const spent = check.value?.spent_micro_usd ?? 0;
  return Math.max(0, spent / limit);
});
</script>

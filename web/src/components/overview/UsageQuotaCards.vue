<template>
  <div class="quota-cards" :aria-busy="loading">
    <section v-if="!providerOnly" class="quota-card">
      <h4 class="quota-card__title">{{ t('usageTelemetry.budgetTitle') }}</h4>
      <p v-if="error" class="quota-card__msg quota-card__msg--err" role="alert">{{ error }}</p>
      <p v-else-if="loading" class="quota-card__msg" role="status">{{ t('powertools.loading') }}</p>
      <template v-else-if="(budget?.total_cap_micro_usd ?? 0) > 0 && budget">
        <div class="quota-window">
          <div class="quota-window__head">
            <span>{{ t('usageTelemetry.budgetUse', { value: proportion }) }}</span>
            <strong class="text-mono">
              {{ formatUsdCompact(budget.total_spent_micro_usd) }} / {{ formatUsdCompact(budget.total_cap_micro_usd) }}
            </strong>
          </div>
          <q-linear-progress
            :value="Math.min(1, ratio)"
            size="5px"
            rounded
            :color="ratio >= 0.9 ? 'negative' : ratio >= 0.7 ? 'warning' : 'primary'"
            :aria-label="t('usageTelemetry.budgetUse', { value: proportion })"
          />
        </div>
      </template>
      <p v-else class="quota-card__msg">{{ t('usageTelemetry.budgetNone') }}</p>
    </section>

    <section class="quota-card">
      <h4 class="quota-card__title">{{ t('usageTelemetry.providerQuota') }}</h4>
      <template v-if="subscription?.buckets.length">
        <p class="quota-card__meta">
          {{ t(subscription.stale ? 'usageTelemetry.quotaStale' : 'usageTelemetry.quotaObserved') }}
          <span class="text-mono">{{ stamp(subscription.observedAt) }}</span>
        </p>
        <div v-for="[group, buckets] in groups" :key="group" class="quota-group">
          <h5 class="quota-group__name">{{ group }}</h5>
          <div v-for="bucket in buckets" :key="bucket.id" class="quota-window">
            <div class="quota-window__head">
              <span>{{ windowLabel(bucket.window, bucket.id) }}</span>
              <strong class="text-mono">{{
                bucket.disabled
                  ? t('usageTelemetry.quotaDisabled')
                  : bucket.remainingFraction != null
                    ? n(bucket.remainingFraction, { style: 'percent', maximumFractionDigits: 1 })
                    : bucket.remainingAmount == null
                      ? '—'
                      : n(bucket.remainingAmount)
              }}</strong>
            </div>
            <q-linear-progress
              v-if="!bucket.disabled && bucket.remainingFraction != null"
              :value="bucket.remainingFraction"
              size="5px"
              rounded
              :color="subscription.stale ? 'grey' : bucket.remainingFraction < 0.15 ? 'warning' : 'positive'"
              :aria-label="windowLabel(bucket.window, bucket.id)"
            />
            <small v-if="bucket.resetAt" class="quota-window__reset">
              {{ t('usageTelemetry.resetTime') }} · <span class="text-mono">{{ stamp(bucket.resetAt) }}</span>
            </small>
          </div>
        </div>
      </template>
      <template v-else>
        <div v-for="win in windows" :key="win" class="quota-window quota-window--empty">
          <div class="quota-window__head">
            <span>{{ t(win) }}</span>
            <strong class="text-mono">—</strong>
          </div>
          <div class="quota-track" aria-hidden="true" />
        </div>
        <p class="quota-card__msg" :role="subscription?.refreshing ? 'status' : undefined">
          {{ t(subscription?.refreshing ? 'powertools.loading' : 'usageTelemetry.quotaUnavailable') }}
        </p>
      </template>
      <p v-if="showCli" class="quota-card__msg">{{ t('usageTelemetry.quotaCli') }}</p>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { ProviderQuotaBucket, ProviderQuotaSnapshot, UsageQuotaDashboard } from '../../features/usage/types';
import { formatUsdCompact } from '../../features/usage/moneyFormat';

const props = defineProps<{
  budget?: UsageQuotaDashboard;
  subscription?: ProviderQuotaSnapshot;
  loading?: boolean;
  error?: string;
  providerOnly?: boolean;
  showCli?: boolean;
}>();

const { t, n, d } = useI18n();
const windows = ['usageTelemetry.quotaFive', 'usageTelemetry.quotaWeek'] as const;

const groups = computed(() => {
  const result = new Map<string, ProviderQuotaBucket[]>();
  for (const bucket of props.subscription?.buckets ?? []) {
    const key = bucket.group || bucket.id;
    const values = result.get(key);
    if (values) values.push(bucket);
    else result.set(key, [bucket]);
  }
  return result;
});

function stamp(value: string) {
  const date = Date.parse(value);
  return Number.isFinite(date) ? d(date, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }) : '—';
}

function windowLabel(window: string, id: string) {
  return window === '5h' ? t(windows[0]) : window === 'week' ? t(windows[1]) : id;
}

const ratio = computed(() =>
  props.budget?.total_cap_micro_usd
    ? Math.max(0, props.budget.total_spent_micro_usd / props.budget.total_cap_micro_usd)
    : 0,
);
const proportion = computed(() => n(ratio.value, { style: 'percent', maximumFractionDigits: 1 }));
</script>

<style scoped lang="sass">
.quota-cards
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)

.quota-card
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

  & + &
    padding-top: var(--nt-space-3)
    border-top: 1px solid var(--nt-border-0)

.quota-card__title
  margin: 0
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 600
  line-height: 1.35

.quota-card__meta,
.quota-card__msg
  margin: 0
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  line-height: 1.45

.quota-card__msg--err
  color: var(--nt-danger)

.quota-group
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding-top: var(--nt-space-2)
  border-top: 1px solid var(--nt-border-0)

.quota-group__name
  margin: 0
  color: var(--nt-text-1)
  font-size: var(--nt-fs-micro)
  font-weight: 600
  line-height: 1.3

.quota-window
  display: flex
  flex-direction: column
  gap: var(--nt-space-1)

.quota-window__head
  display: flex
  align-items: baseline
  justify-content: space-between
  gap: var(--nt-space-2)
  font-size: var(--nt-fs-micro)
  color: var(--nt-text-1)

.quota-window__reset
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

.quota-track
  height: 4px
  border-radius: var(--nt-radius-pill)
  background: var(--nt-border-1)

.text-mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums
</style>

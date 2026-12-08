<template>
  <div class="monitor-alert-catalog">
    <p v-if="!metrics.length && !loading" class="op-empty">
      {{ t('monitorPage.alerts.catalog.empty') }}
    </p>
    <div v-else class="monitor-alert-catalog-grid">
      <div v-for="m in metrics" :key="m.key" class="catalog-metric-card">
        <div class="catalog-metric-card__head">
          <div class="catalog-metric-card__name-wrap">
            <q-icon name="speed" size="16px" class="catalog-metric-card__icon" aria-hidden="true" />
            <span class="catalog-metric-card__name">{{ metricName(m) }}</span>
            <button type="button" class="app-hint-btn" :aria-label="metricName(m)">
              <q-icon name="error_outline" size="15px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="340px">
                {{ metricDescription(m) }}
              </q-tooltip>
            </button>
          </div>
          <span class="catalog-metric-card__value op-num">
            {{ formatMetricValue(m.unit, m.current_value) }}
          </span>
        </div>
        <div class="catalog-metric-card__meta">
          <code class="monitor-alert-metric-key">{{ m.key }}</code>
          <span class="catalog-metric-card__unit">{{ unitLabel(m.unit) }}</span>
        </div>
        <div class="catalog-metric-card__suggested">
          {{
            t('monitorPage.alerts.catalog.suggested', {
              threshold: formatMetricValue(m.unit, m.suggested_threshold),
              window: m.default_window_minutes,
            })
          }}
        </div>
        <div class="catalog-metric-card__foot">
          <span
            class="catalog-metric-card__coverage op-num"
            :class="{ 'is-covered': (ruleCountByMetric[m.key] ?? 0) > 0 }"
          >
            {{
              (ruleCountByMetric[m.key] ?? 0) > 0
                ? t('monitorPage.alerts.catalog.ruleCount', { n: ruleCountByMetric[m.key] })
                : t('monitorPage.alerts.catalog.uncovered')
            }}
          </span>
          <q-btn
            flat
            dense
            no-caps
            size="sm"
            icon="add"
            class="catalog-metric-card__create"
            :label="t('ops.health.rulesCreateFromMetric')"
            @click="$emit('create-rule', m)"
          />
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n';
import type { AlertMetricInfo } from '../../features/monitor/types';
import { formatMetricValue, metricI18nKey } from '../../features/monitor/utils';

withDefaults(
  defineProps<{
    metrics: AlertMetricInfo[];
    loading: boolean;
    ruleCountByMetric?: Record<string, number>;
  }>(),
  { ruleCountByMetric: () => ({}) },
);

defineEmits<{
  'create-rule': [metric: AlertMetricInfo];
}>();

const { t, te } = useI18n();

function metricName(m: AlertMetricInfo): string {
  const key = metricI18nKey(m.key, 'name');
  return te(key) ? t(key) : m.name;
}

function metricDescription(m: AlertMetricInfo): string {
  const key = metricI18nKey(m.key, 'description');
  return te(key) ? t(key) : m.description;
}

function unitLabel(unit: string): string {
  return unit === 'ratio' ? t('monitorPage.alerts.catalog.unitRatio') : t('monitorPage.alerts.catalog.unitCount');
}
</script>

<style scoped lang="sass">
.monitor-alert-catalog-grid
  display: grid
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr))
  gap: var(--nt-space-3)

.catalog-metric-card
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding: var(--nt-space-3) var(--nt-space-4)
  border-radius: var(--nt-radius-l)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-tile-bg, var(--nt-data-raised))
  transition: border-color var(--nt-transition), background var(--nt-transition)

  &:hover
    border-color: var(--nt-accent-border)
    background: var(--nt-tile-hover, var(--nt-accent-soft))

  &__head
    display: flex
    align-items: center
    justify-content: space-between
    gap: var(--nt-space-2)

  &__name-wrap
    display: inline-flex
    align-items: center
    gap: var(--nt-space-1)
    min-width: 0

  &__name
    overflow: hidden
    color: var(--nt-text-1)
    font-size: var(--nt-fs-body)
    font-weight: 600
    text-overflow: ellipsis
    white-space: nowrap

  &__icon
    color: var(--nt-accent)
    flex-shrink: 0

  &__value
    flex: none
    color: var(--nt-text-0)
    font-size: var(--nt-fs-num-lg)
    font-weight: 600
    line-height: 1.2

  &__meta
    display: flex
    align-items: center
    justify-content: space-between
    gap: var(--nt-space-2)

  &__unit
    flex: none
    padding: 1px var(--nt-space-2)
    border: 1px solid var(--nt-border-0)
    border-radius: var(--nt-radius-pill)
    color: var(--nt-text-3)
    font-size: var(--nt-fs-micro)

  &__suggested
    color: var(--nt-text-3)
    font-size: var(--nt-fs-micro)

  &__foot
    display: flex
    align-items: center
    justify-content: space-between
    gap: var(--nt-space-2)
    margin-top: auto
    padding-top: var(--nt-space-2)
    border-top: 1px solid var(--nt-border-0)

  &__coverage
    font-size: var(--nt-fs-micro)
    color: var(--nt-text-3)

    &.is-covered
      color: var(--nt-success)

  &__create
    color: var(--nt-accent)
    white-space: nowrap

.monitor-alert-metric-key
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap
  padding: calc(var(--nt-space-1) / 2) var(--nt-space-2)
  border-radius: var(--nt-radius-s)
  background: var(--nt-data-inset)
  border: 1px solid var(--nt-border-0)
  color: var(--nt-text-2)
  font-family: var(--nt-font-mono)
  font-size: var(--nt-fs-micro)
</style>

<template>
  <div class="outcome-stats">
    <!-- 统计接口失败（区别于真实 0 数据）：整面板降级为「不可用」 -->
    <div v-if="failed" class="outcome-stats__unavailable overview-panel">
      <q-icon name="cloud_off" size="sm" class="outcome-stats__unavailable-icon" />
      <span class="overview-section-caption">{{ t('selfImprovementPage.statsUnavailable') }}</span>
    </div>
    <template v-else>
      <div class="op-kpis q-mb-md">
        <div class="op-kpi">
          <div class="op-kpi__label outcome-stats__kpi-head">
            <span>{{ t('selfImprovementPage.statsTotal') }}</span>
            <button type="button" class="app-hint-btn" :aria-label="t('selfImprovementPage.statsTotal')">
              <q-icon name="error_outline" size="15px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
                {{ t('selfImprovementPage.statsTotalHint') }}
              </q-tooltip>
            </button>
          </div>
          <div class="op-kpi__value op-num">{{ stats?.total ?? 0 }}</div>
        </div>
        <div class="op-kpi op-kpi--ok">
          <div class="op-kpi__label outcome-stats__kpi-head">
            <span>{{ t('selfImprovementPage.statsEffectiveRate') }}</span>
            <button type="button" class="app-hint-btn" :aria-label="t('selfImprovementPage.statsEffectiveRate')">
              <q-icon name="error_outline" size="15px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
                {{ t('selfImprovementPage.statsEffectiveRateHint') }}
              </q-tooltip>
            </button>
          </div>
          <div class="op-kpi__value op-num outcome-stats__val--ok">{{ formatPct(stats?.effectiveRate) }}</div>
        </div>
        <div class="op-kpi op-kpi--alert">
          <div class="op-kpi__label outcome-stats__kpi-head">
            <span>{{ t('selfImprovementPage.statsRollbackRate') }}</span>
            <button type="button" class="app-hint-btn" :aria-label="t('selfImprovementPage.statsRollbackRate')">
              <q-icon name="error_outline" size="15px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="300px">
                {{ t('selfImprovementPage.statsRollbackRateHint') }}
              </q-tooltip>
            </button>
          </div>
          <div class="op-kpi__value op-num outcome-stats__val--alert">{{ formatPct(stats?.rollbackRate) }}</div>
        </div>
        <div class="op-kpi op-kpi--watch">
          <div class="op-kpi__label outcome-stats__kpi-head">
            <span>{{ t('selfImprovementPage.statsVerdicts') }}</span>
            <button type="button" class="app-hint-btn" :aria-label="t('selfImprovementPage.statsVerdicts')">
              <q-icon name="error_outline" size="15px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                {{ t('selfImprovementPage.statsVerdictsHint') }}
              </q-tooltip>
            </button>
          </div>
          <div class="op-kpi__value outcome-stats__verdicts op-num">
            <span class="outcome-stats__val--ok">{{ stats?.effective ?? 0 }}</span>
            <span class="outcome-stats__sep">/</span>
            <span>{{ stats?.neutral ?? 0 }}</span>
            <span class="outcome-stats__sep">/</span>
            <span class="outcome-stats__val--alert">{{ stats?.regressed ?? 0 }}</span>
          </div>
        </div>
      </div>

      <div class="outcome-stats__charts">
        <q-card flat class="overview-panel outcome-stats__chart-card">
          <q-card-section class="outcome-stats__card-head">
            <h3 class="outcome-stats__card-title">{{ t('selfImprovementPage.statsVerdictDist') }}</h3>
            <button type="button" class="app-hint-btn" :aria-label="t('selfImprovementPage.statsVerdictDist')">
              <q-icon name="error_outline" size="15px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                {{ t('selfImprovementPage.statsVerdictDistHint') }}
              </q-tooltip>
            </button>
          </q-card-section>
          <q-card-section class="outcome-stats__card-body">
            <div v-if="!hasVerdicts" class="outcome-stats__empty overview-section-caption">
              {{ t('selfImprovementPage.statsEmpty') }}
            </div>
            <div v-else ref="verdictEl" class="outcome-stats__chart" />
          </q-card-section>
        </q-card>

        <q-card flat class="overview-panel outcome-stats__chart-card">
          <q-card-section class="outcome-stats__card-head">
            <h3 class="outcome-stats__card-title">{{ t('selfImprovementPage.statsByTrigger') }}</h3>
            <button type="button" class="app-hint-btn" :aria-label="t('selfImprovementPage.statsByTrigger')">
              <q-icon name="error_outline" size="15px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="320px">
                {{ t('selfImprovementPage.statsByTriggerHint') }}
              </q-tooltip>
            </button>
          </q-card-section>
          <q-card-section class="outcome-stats__card-body">
            <div v-if="!triggerRows.length" class="outcome-stats__empty overview-section-caption">
              {{ t('selfImprovementPage.statsEmpty') }}
            </div>
            <div v-else ref="triggerEl" class="outcome-stats__chart" />
          </q-card-section>
        </q-card>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import type { EChartsCoreOption } from 'echarts/core';
import type { SIOutcomeStats } from '../../features/self-improvement/types';
import { readCssVar, usageChartPalette } from '../../features/usage/usageEcharts';
import { useUsageChart } from '../../features/usage/useUsageChart';
import { siTriggerLabel } from './selfImprovementUi';

// OutcomeStatsPanel（73-self-iteration-v3 design §八）：Learn 阶段成效面板 —
// 4 统计卡 + verdict 分布环图 + 触发源堆叠条形图（复用 usage echarts 封装）。

const props = withDefaults(
  defineProps<{
    stats: SIOutcomeStats | null;
    /** 统计接口失败（P5.5）：区别于真实的 0 数据，整面板降级为「不可用」。 */
    failed?: boolean;
  }>(),
  { failed: false },
);

const { t } = useI18n();

const verdictEl = ref<HTMLElement | null>(null);
const triggerEl = ref<HTMLElement | null>(null);

const hasVerdicts = computed(() => (props.stats?.total ?? 0) > 0);
const triggerRows = computed(() => props.stats?.byTrigger ?? []);

function formatPct(v: number | undefined): string {
  return `${Math.round((v ?? 0) * 100)}%`;
}

function neutralSeriesColor(palette: ReturnType<typeof usageChartPalette>): string {
  return readCssVar('--nt-info', palette.series[0]);
}

function verdictOption(): EChartsCoreOption {
  const palette = usageChartPalette();
  const neutralColor = neutralSeriesColor(palette);
  const s = props.stats;
  return {
    textStyle: { color: palette.text, fontFamily: 'inherit' },
    tooltip: { trigger: 'item' },
    legend: { orient: 'vertical', right: 0, top: 'middle', textStyle: { color: palette.text } },
    series: [
      {
        type: 'pie',
        radius: ['42%', '68%'],
        center: ['38%', '50%'],
        avoidLabelOverlap: true,
        itemStyle: { borderRadius: 4 },
        label: { color: palette.text, formatter: '{b}\n{d}%' },
        data: [
          {
            name: t('selfImprovementPage.verdict.effective'),
            value: s?.effective ?? 0,
            itemStyle: { color: palette.positive },
          },
          {
            name: t('selfImprovementPage.verdict.neutral'),
            value: s?.neutral ?? 0,
            itemStyle: { color: neutralColor },
          },
          {
            name: t('selfImprovementPage.verdict.regressed'),
            value: s?.regressed ?? 0,
            itemStyle: { color: palette.negative },
          },
        ],
      },
    ],
  };
}

function triggerOption(): EChartsCoreOption {
  const palette = usageChartPalette();
  const neutralColor = neutralSeriesColor(palette);
  const rows = triggerRows.value;
  const names = rows.map((r) => siTriggerLabel(t, r.triggerSource));
  const mk = (label: string, pick: (r: (typeof rows)[number]) => number, color: string) => ({
    name: label,
    type: 'bar' as const,
    stack: 'verdict',
    barMaxWidth: 28,
    itemStyle: { color },
    data: rows.map(pick),
  });
  return {
    textStyle: { color: palette.text, fontFamily: 'inherit' },
    tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    legend: { top: 0, textStyle: { color: palette.text } },
    grid: { left: 40, right: 16, top: 32, bottom: 28 },
    xAxis: {
      type: 'category',
      data: names,
      axisLabel: { color: palette.text, interval: 0 },
      axisLine: { lineStyle: { color: palette.border } },
    },
    yAxis: {
      type: 'value',
      minInterval: 1,
      axisLabel: { color: palette.text },
      splitLine: { lineStyle: { color: palette.border } },
    },
    series: [
      mk(t('selfImprovementPage.verdict.effective'), (r) => r.effective, palette.positive),
      mk(t('selfImprovementPage.verdict.neutral'), (r) => r.neutral, neutralColor),
      mk(t('selfImprovementPage.verdict.regressed'), (r) => r.regressed, palette.negative),
    ],
  };
}

useUsageChart(verdictEl, verdictOption, () => [props.stats]);
useUsageChart(triggerEl, triggerOption, () => [props.stats]);
</script>

<style scoped lang="sass">
.outcome-stats__kpi-head
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)

.outcome-stats__val--ok
  color: var(--nt-success)

.outcome-stats__val--alert
  color: var(--nt-danger)

.outcome-stats__sep
  color: var(--nt-text-3)
  font-weight: 400

.outcome-stats__charts
  display: grid
  gap: var(--nt-space-4)
  grid-template-columns: repeat(2, minmax(0, 1fr))

  @media (width <= 1023px)
    grid-template-columns: 1fr

.outcome-stats__card-head
  display: flex
  align-items: center
  gap: var(--nt-space-1)
  min-height: 36px
  padding: var(--nt-space-2) var(--nt-space-4)
  border-bottom: 1px solid var(--nt-border-1)

.outcome-stats__card-title
  margin: 0
  color: var(--nt-text-1)
  font-size: var(--nt-fs-title)
  font-weight: 600
  line-height: 1.35

.outcome-stats__card-body
  padding: var(--nt-space-3) var(--nt-space-4)

.outcome-stats__chart
  width: 100%
  height: 260px

.outcome-stats__empty
  padding: var(--nt-space-8) 0
  text-align: center

.outcome-stats__verdicts
  display: flex
  gap: var(--nt-space-2)
  align-items: baseline

.outcome-stats__unavailable
  display: flex
  gap: var(--nt-space-2)
  align-items: center
  justify-content: center
  padding: var(--nt-space-6) var(--nt-space-4)
  border-radius: 12px

.outcome-stats__unavailable-icon
  opacity: 0.6
</style>

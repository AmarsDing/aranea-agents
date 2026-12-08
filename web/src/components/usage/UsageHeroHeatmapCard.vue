<template>
  <section class="op-panel usage-hero" :aria-label="t('ops.usage.title')" :aria-busy="loading ? 'true' : 'false'">
    <!-- Top 4 interactive KPI tabs (CC Switch–inspired unified hero strip) -->
    <div class="usage-hero__kpis" role="tablist" :aria-label="t('ops.usage.title')">
      <button
        v-for="tab in kpiTabs"
        :key="tab.key"
        type="button"
        role="tab"
        class="usage-hero__kpi"
        :class="[`usage-hero__kpi--${tab.tone}`, { 'is-active': activeMetric === tab.key }]"
        :aria-selected="activeMetric === tab.key"
        @click="activeMetric = tab.key"
      >
        <span class="usage-hero__kpi-label">
          <span>{{ tab.label }}</span>
          <span v-if="tab.hint" class="usage-hero__hint-wrap" @click.stop>
            <q-icon name="error_outline" size="14px" class="usage-hero__hint-icon" aria-hidden="true" />
            <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 6]" max-width="300px">
              {{ tab.hint }}
            </q-tooltip>
          </span>
        </span>
        <span class="usage-hero__kpi-value op-num">{{ tab.value }}</span>
        <span class="usage-hero__kpi-sub op-num">{{ tab.sub }}</span>
      </button>
    </div>

    <!-- Expandable "More metrics" chevron strip -->
    <div class="usage-hero__more-bar">
      <button type="button" class="usage-hero__more-btn" :aria-expanded="moreOpen" @click="moreOpen = !moreOpen">
        <q-icon :name="moreOpen ? 'expand_less' : 'expand_more'" size="16px" aria-hidden="true" />
        <span>{{ moreOpen ? t('ops.usage.kpi.lessMetrics') : t('ops.usage.kpi.moreMetrics') }}</span>
      </button>
    </div>

    <div v-if="moreOpen" class="usage-hero__breakdown" role="region" :aria-label="t('ops.usage.kpi.moreMetrics')">
      <div class="usage-hero__metric-tile">
        <span class="usage-hero__metric-label">{{ t('ops.usage.kpi.freshInput') }}</span>
        <span class="usage-hero__metric-val op-num">{{ formatTokens(tokenBreakdown.freshInput) }}</span>
      </div>
      <div class="usage-hero__metric-tile">
        <span class="usage-hero__metric-label">{{ t('ops.usage.kpi.outputTokens') }}</span>
        <span class="usage-hero__metric-val op-num">{{ formatTokens(tokenBreakdown.output) }}</span>
        <span v-if="tokenBreakdown.reasoning > 0" class="usage-hero__metric-sub op-num">
          {{ t('ops.usage.kpi.reasoningSub', { n: formatTokens(tokenBreakdown.reasoning) }) }}
        </span>
      </div>
      <div class="usage-hero__metric-tile">
        <span class="usage-hero__metric-label">{{ t('ops.usage.kpi.cacheWrite') }}</span>
        <span class="usage-hero__metric-val op-num">{{ formatTokens(tokenBreakdown.cacheWrite) }}</span>
      </div>
      <div class="usage-hero__metric-tile">
        <span class="usage-hero__metric-label">{{ t('ops.usage.kpi.cacheRead') }}</span>
        <span class="usage-hero__metric-val op-num">{{ formatTokens(tokenBreakdown.cacheRead) }}</span>
      </div>
      <div v-if="tokenBreakdown.embedding > 0" class="usage-hero__metric-tile">
        <span class="usage-hero__metric-label">{{ t('ops.usage.kpi.embeddingTokens') }}</span>
        <span class="usage-hero__metric-val op-num">{{ formatTokens(tokenBreakdown.embedding) }}</span>
      </div>
      <div class="usage-hero__metric-tile">
        <span class="usage-hero__metric-label">{{ t('ops.usage.kpi.speed') }}</span>
        <span class="usage-hero__metric-val op-num">{{ formatApproxSpeed(rangeSummary?.avg_tokens_per_second) }}</span>
      </div>
      <div class="usage-hero__metric-tile">
        <span class="usage-hero__metric-label">{{ t('ops.usage.kpi.ttftLatency') }}</span>
        <span class="usage-hero__metric-val op-num">
          {{ formatApproxTtft(rangeSummary?.avg_ttft_ms) }} / {{ formatLatency(rangeSummary?.avg_latency_ms) }}
        </span>
      </div>
    </div>

    <!-- Heatmap / Trend Visualization Area -->
    <div class="usage-heatmap">
      <header class="usage-heatmap__head">
        <div class="usage-heatmap__head-left">
          <h2 class="op-panel__title">{{ t('ops.usage.heatmap.title') }}</h2>
          <button type="button" class="app-hint-btn" :aria-label="t('ops.usage.heatmap.title')">
            <q-icon name="error_outline" size="16px" aria-hidden="true" />
            <q-tooltip anchor="bottom middle" self="top middle" :offset="[0, 8]" max-width="380px">
              {{ t('ops.usage.heatmap.hint') }}
            </q-tooltip>
          </button>
          <span class="usage-heatmap__summary op-num">
            {{
              t('ops.usage.heatmap.summaryLine', {
                start: heatmap.startDate,
                end: heatmap.endDate,
                tokens: formatTokens(heatmap.totalTokens),
                calls: formatCount(heatmap.totalCalls),
                cost: formatMoney(heatmap.totalCostMicroUsd),
              })
            }}
          </span>
        </div>

        <div class="usage-heatmap__head-right">
          <span v-if="hasCustomSelection" class="usage-heatmap__sel-pill op-num">
            <span>{{ selectionLabel }}</span>
            <button
              type="button"
              class="usage-heatmap__sel-clear"
              :aria-label="t('ops.usage.filterBar.clearSelection')"
              @click="emit('clear-dates')"
            >
              <q-icon name="close" size="13px" aria-hidden="true" />
            </button>
          </span>
          <div class="usage-heatmap__view-toggle" role="group" :aria-label="t('ops.usage.heatmap.title')">
            <button
              type="button"
              class="usage-heatmap__view-btn"
              :class="{ 'is-active': viewMode === 'heatmap' }"
              :aria-pressed="viewMode === 'heatmap'"
              @click="viewMode = 'heatmap'"
            >
              {{ t('ops.usage.heatmap.viewHeatmap') }}
            </button>
            <button
              type="button"
              class="usage-heatmap__view-btn"
              :class="{ 'is-active': viewMode === 'trend' }"
              :aria-pressed="viewMode === 'trend'"
              @click="viewMode = 'trend'"
            >
              {{ t('ops.usage.heatmap.viewTrend') }}
            </button>
          </div>
        </div>
      </header>

      <template v-if="viewMode === 'heatmap'">
        <div class="usage-heatmap__scroll">
          <div class="usage-heatmap__canvas" :class="`usage-heatmap__canvas--${activeMetric}`">
            <!-- Month header row -->
            <div class="usage-heatmap__months" aria-hidden="true">
              <span class="usage-heatmap__gutter" />
              <div class="usage-heatmap__month-track">
                <span
                  v-for="m in heatmap.monthLabels"
                  :key="`${m.year}-${m.month}-${m.weekIndex}`"
                  class="usage-heatmap__month-label"
                  :style="{ gridColumnStart: m.weekIndex + 1 }"
                >
                  {{ formatMonthLabel(m.month) }}
                </span>
              </div>
            </div>

            <!-- 7-day × 53-week matrix -->
            <div class="usage-heatmap__body">
              <div class="usage-heatmap__weekdays" aria-hidden="true">
                <span>{{ t('ops.usage.heatmap.weekdays.mon') }}</span>
                <span />
                <span>{{ t('ops.usage.heatmap.weekdays.wed') }}</span>
                <span />
                <span>{{ t('ops.usage.heatmap.weekdays.fri') }}</span>
                <span />
                <span>{{ t('ops.usage.heatmap.weekdays.sun') }}</span>
              </div>
              <div
                class="usage-heatmap__grid"
                role="grid"
                :aria-label="t('ops.usage.heatmap.title')"
                @pointerleave="hoveredCell = null"
              >
                <div v-for="(col, wIdx) in heatmap.columns" :key="wIdx" class="usage-heatmap__col" role="row">
                  <button
                    v-for="cell in col"
                    :key="cell.dateKey"
                    type="button"
                    class="usage-heatmap__cell"
                    :class="[
                      `is-lv-${cell.level}`,
                      {
                        'is-out': !cell.inWindow,
                        'is-today': cell.isToday,
                        'is-selected': isDateSelected(cell.dateKey),
                        'is-in-active-range': isDateInActiveRange(cell.dateKey),
                      },
                    ]"
                    :disabled="!cell.inWindow"
                    :aria-label="cellAriaLabel(cell)"
                    :aria-pressed="isDateSelected(cell.dateKey)"
                    @pointerenter="hoveredCell = cell"
                    @focus="hoveredCell = cell"
                    @click="onCellClick($event, cell)"
                  />
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- Bottom readout + color scale legend -->
        <div class="usage-heatmap__foot">
          <div class="usage-heatmap__readout op-num" aria-live="polite">
            <template v-if="hoveredCell">
              <span class="usage-heatmap__readout-date">{{ hoveredCell.dateKey }}</span>
              <span>
                {{
                  t('ops.usage.heatmap.dayStat', {
                    calls: formatCount(hoveredCell.calls),
                    tokens: formatTokens(hoveredCell.tokens),
                    cost: formatMoney(hoveredCell.costMicroUsd),
                    hit: formatRatePct(hoveredCell.cacheHitRate, hoveredCell.inputTokens > 0),
                  })
                }}
              </span>
            </template>
            <span v-else class="usage-heatmap__readout-hint">{{ t('ops.usage.heatmap.hoverHint') }}</span>
          </div>

          <div class="usage-heatmap__legend" :class="`usage-heatmap__canvas--${activeMetric}`" aria-hidden="true">
            <span>{{ t('ops.usage.heatmap.less') }}</span>
            <span v-for="lv in [0, 1, 2, 3, 4]" :key="lv" class="usage-heatmap__swatch" :class="`is-lv-${lv}`" />
            <span>{{ t('ops.usage.heatmap.more') }}</span>
          </div>
        </div>

        <!-- Inline Drill-down: single-day hourly bar chart OR multi-day range trend -->
        <div v-if="hasCustomSelection" class="usage-heatmap__drill">
          <header class="usage-heatmap__drill-head">
            <span class="usage-heatmap__drill-title">
              {{
                isSingleDaySelected
                  ? t('ops.usage.heatmap.hourlyTitle', { date: selectedStartDate })
                  : t('ops.usage.heatmap.rangeTrendTitle', { start: selectedStartDate, end: selectedEndDate })
              }}
            </span>
            <span v-if="isSingleDaySelected" class="usage-heatmap__drill-tip">
              {{ t('ops.usage.heatmap.shiftTip') }}
            </span>
          </header>

          <div v-if="isSingleDaySelected" class="usage-hourly">
            <div v-if="hourlyLoading" class="usage-hourly__empty">{{ t('ops.common.loading') }}</div>
            <div v-else-if="!hourlyBars.some((b) => b.value > 0)" class="usage-hourly__empty">
              {{ t('ops.usage.heatmap.noHourlyData') }}
            </div>
            <div
              v-else
              class="usage-hourly__bars"
              role="img"
              :aria-label="t('ops.usage.heatmap.hourlyTitle', { date: selectedStartDate })"
            >
              <div
                v-for="bar in hourlyBars"
                :key="bar.hour"
                class="usage-hourly__col"
                :title="`${bar.label} · ${formatCount(bar.calls)} req · ${formatTokens(bar.tokens)} tok · ${formatMoney(bar.costMicroUsd)}`"
              >
                <div class="usage-hourly__track">
                  <div
                    class="usage-hourly__fill"
                    :class="`usage-hourly__fill--${activeMetric}`"
                    :style="{ height: `${bar.pct}%` }"
                  />
                </div>
                <span v-if="bar.showLabel" class="usage-hourly__tick op-num">{{ bar.hour }}</span>
              </div>
            </div>
          </div>

          <OverviewTrendBoard
            v-else
            :labels="trend.labels"
            :calls="trend.calls"
            :failures="trend.failures"
            :costs-usd="trend.costs"
            granularity="day"
          />
        </div>
      </template>

      <div v-else class="usage-heatmap__trend-wrap">
        <OverviewTrendBoard
          :labels="trend.labels"
          :calls="trend.calls"
          :failures="trend.failures"
          :costs-usd="trend.costs"
          :granularity="trendGranularity"
        />
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import OverviewTrendBoard from '../overview/OverviewTrendBoard.vue';
import type { ModelUsageSummary, ModelUsageTrendPoint } from '../../features/usage/types';
import { formatCount, formatUsdFromMicro } from '../../features/usage/moneyFormat';
import {
  buildUsageHeatmap,
  computeTokenBreakdown,
  formatApproxSpeed,
  formatApproxTtft,
  formatRatePct,
  formatTokenVolume,
  type HeatmapCell,
  type HeatmapMetric,
} from '../../features/usage/usageAnalytics';

const props = defineProps<{
  rangeSummary?: ModelUsageSummary | null;
  todaySummary?: ModelUsageSummary | null;
  heatmapPoints: ModelUsageTrendPoint[];
  trendPoints: ModelUsageTrendPoint[];
  trendGranularity: 'hour' | 'day';
  hourlyPoints: ModelUsageTrendPoint[];
  hourlyLoading?: boolean;
  selectedStartDate?: string;
  selectedEndDate?: string;
  activeRangeStart?: string;
  activeRangeEnd?: string;
  loading?: boolean;
}>();

const emit = defineEmits<{
  'select-dates': [payload: { startDate: string; endDate: string }];
  'clear-dates': [];
}>();

const { t, locale } = useI18n();

const activeMetric = ref<HeatmapMetric>('tokens');
const moreOpen = ref(false);
const viewMode = ref<'heatmap' | 'trend'>('heatmap');
const hoveredCell = ref<HeatmapCell | null>(null);

const formatMoney = (micro?: number) => formatUsdFromMicro(micro);
const formatTokens = (v?: number) => formatTokenVolume(v, locale.value);

function formatLatency(ms?: number) {
  if (!ms || Number.isNaN(ms) || ms <= 0) return '—';
  if (ms < 1000) return `${Math.round(ms)}ms`;
  const s = ms / 1000;
  if (s < 60) return `${s.toFixed(1)}s`;
  const totalSec = Math.round(s);
  return `${Math.floor(totalSec / 60)}m${totalSec % 60}s`;
}

const tokenBreakdown = computed(() => computeTokenBreakdown(props.rangeSummary));

const kpiTabs = computed(() => {
  const r = props.rangeSummary;
  const none = t('ops.common.none');
  const failed = r?.failed_count ?? 0;
  const hasCalls = (r?.request_count ?? 0) > 0 || (r?.call_count ?? 0) > 0;
  const hasInput = (r?.input_tokens ?? 0) > 0;

  return [
    {
      key: 'cost' as HeatmapMetric,
      label: t('ops.usage.kpi.cost'),
      hint: '',
      value: r ? formatMoney(r.total_cost_micro_usd) : none,
      sub: t('ops.usage.kpi.costSub', { today: formatMoney(props.todaySummary?.total_cost_micro_usd ?? 0) }),
      tone: 'ai',
    },
    {
      key: 'calls' as HeatmapMetric,
      label: t('ops.usage.kpi.calls'),
      hint: '',
      value: r ? formatCount(r.call_count) : none,
      sub: t('ops.usage.kpi.callsSub', {
        rate: formatRatePct(r?.success_rate, hasCalls),
        failed: formatCount(failed),
      }),
      tone: failed > 0 ? 'watch' : 'run',
    },
    {
      key: 'tokens' as HeatmapMetric,
      label: t('ops.usage.kpi.tokens'),
      hint: t('ops.usage.kpi.tokensHint'),
      value: r ? formatTokens(r.total_tokens) : none,
      sub: t('ops.usage.kpi.tokensSub', {
        input: formatTokens(r?.input_tokens ?? 0),
        output: formatTokens(r?.output_tokens ?? 0),
      }),
      tone: 'accent',
    },
    {
      key: 'cache_hit_rate' as HeatmapMetric,
      label: t('ops.usage.kpi.cacheHit'),
      hint: t('ops.usage.kpi.cacheHitHint'),
      value: r ? formatRatePct(tokenBreakdown.value.cacheHitRate, hasInput) : none,
      sub: hasInput
        ? t('ops.usage.kpi.cacheHitSub', {
            cached: formatTokens(tokenBreakdown.value.cacheRead),
            input: formatTokens(tokenBreakdown.value.inputTotal),
          })
        : t('ops.usage.kpi.cacheHitEmpty'),
      tone: 'ok',
    },
  ];
});

const heatmap = computed(() => buildUsageHeatmap(props.heatmapPoints, activeMetric.value));

const hasCustomSelection = computed(() => Boolean(props.selectedStartDate && props.selectedEndDate));
const isSingleDaySelected = computed(
  () => hasCustomSelection.value && props.selectedStartDate === props.selectedEndDate,
);
const selectionLabel = computed(() => {
  if (!hasCustomSelection.value) return '';
  if (isSingleDaySelected.value) {
    return t('ops.usage.heatmap.selectedDay', { date: props.selectedStartDate });
  }
  return t('ops.usage.heatmap.selectedRange', { start: props.selectedStartDate, end: props.selectedEndDate });
});

function isDateSelected(dateKey: string): boolean {
  if (!props.selectedStartDate || !props.selectedEndDate) return false;
  return dateKey >= props.selectedStartDate && dateKey <= props.selectedEndDate;
}

function isDateInActiveRange(dateKey: string): boolean {
  if (hasCustomSelection.value) return false;
  if (!props.activeRangeStart || !props.activeRangeEnd) return false;
  return dateKey >= props.activeRangeStart && dateKey <= props.activeRangeEnd;
}

function onCellClick(event: MouseEvent, cell: HeatmapCell) {
  if (!cell.inWindow) return;
  const clicked = cell.dateKey;
  if (event.shiftKey && props.selectedStartDate) {
    const start = clicked < props.selectedStartDate ? clicked : props.selectedStartDate;
    const end = clicked < props.selectedStartDate ? props.selectedStartDate : clicked;
    emit('select-dates', { startDate: start, endDate: end });
    return;
  }
  if (isSingleDaySelected.value && props.selectedStartDate === clicked) {
    emit('clear-dates');
    return;
  }
  emit('select-dates', { startDate: clicked, endDate: clicked });
}

const MONTH_NAMES_EN = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
function formatMonthLabel(month: number): string {
  if (locale.value.startsWith('zh')) {
    return `${month}${t('ops.usage.heatmap.monthSuffix')}`;
  }
  return MONTH_NAMES_EN[month - 1] ?? String(month);
}

function cellAriaLabel(cell: HeatmapCell): string {
  return `${cell.dateKey}: ${t('ops.usage.heatmap.dayStat', {
    calls: formatCount(cell.calls),
    tokens: formatTokens(cell.tokens),
    cost: formatMoney(cell.costMicroUsd),
    hit: formatRatePct(cell.cacheHitRate, cell.inputTokens > 0),
  })}`;
}

function formatTrendLabel(dateKey: string, granularity: 'hour' | 'day'): string {
  if (granularity === 'hour' && dateKey.length > 10) {
    const tail = dateKey.slice(11, 16);
    return tail.includes(':') ? tail : `${tail}:00`;
  }
  return dateKey.slice(5);
}

const trend = computed(() => {
  const pts = props.trendPoints ?? [];
  const gran = props.trendGranularity;
  return {
    labels: pts.map((p) => formatTrendLabel(p.date_key, gran)),
    calls: pts.map((p) => p.call_count),
    failures: pts.map((p) => p.failed_count),
    costs: pts.map((p) => p.total_cost_micro_usd / 1_000_000),
  };
});

const hourlyBars = computed(() => {
  const byHour = new Map<number, ModelUsageTrendPoint>();
  for (const pt of props.hourlyPoints) {
    const m = /T(\d{2})/.exec(pt.date_key);
    if (m) byHour.set(Number(m[1]), pt);
  }
  const raw = Array.from({ length: 24 }, (_, h) => {
    const pt = byHour.get(h);
    let value = 0;
    if (pt) {
      switch (activeMetric.value) {
        case 'calls':
          value = pt.call_count;
          break;
        case 'cost':
          value = pt.total_cost_micro_usd / 1_000_000;
          break;
        case 'cache_hit_rate':
          value = pt.cache_hit_rate ?? 0;
          break;
        case 'tokens':
        default:
          value = pt.total_tokens;
          break;
      }
    }
    return {
      hour: String(h).padStart(2, '0'),
      label: `${String(h).padStart(2, '0')}:00`,
      showLabel: h % 3 === 0 || h === 23,
      value,
      calls: pt?.call_count ?? 0,
      tokens: pt?.total_tokens ?? 0,
      costMicroUsd: pt?.total_cost_micro_usd ?? 0,
    };
  });
  const maxVal = Math.max(1e-9, ...raw.map((b) => b.value));
  return raw.map((b) => ({
    ...b,
    pct: b.value > 0 ? Math.max(6, Math.round((b.value / maxVal) * 100)) : 0,
  }));
});
</script>

<style lang="scss" scoped>
.usage-hero {
  display: flex;
  flex-direction: column;
  gap: 0;
  padding: 0;
  overflow: hidden;
}

.usage-hero__kpis {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  border-bottom: 1px solid var(--nt-border-1);
}

.usage-hero__kpi {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: calc(var(--nt-space-1) / 2);
  min-width: 0;
  padding: var(--nt-space-3) var(--nt-space-4);
  border: 0;
  border-right: 1px solid var(--nt-border-0);
  background: transparent;
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;
  transition: background var(--nt-transition);

  &:last-child {
    border-right: 0;
  }

  &:hover {
    background: var(--nt-tile-hover, var(--nt-accent-soft));
  }

  &:focus-visible {
    outline: var(--focus-ring);
    outline-offset: -2px;
  }

  &::after {
    position: absolute;
    right: var(--nt-space-4);
    bottom: -1px;
    left: var(--nt-space-4);
    height: 2px;
    border-radius: var(--nt-radius-s);
    background: transparent;
    transition: background var(--nt-transition);
    content: '';
  }

  &.is-active {
    background: color-mix(in srgb, var(--nt-accent) 6%, transparent);

    &::after {
      background: var(--nt-accent);
    }
  }

  &--ai.is-active::after {
    background: var(--nt-ai);
  }

  &--ok.is-active::after {
    background: var(--nt-success);
  }

  &--watch.is-active::after {
    background: var(--nt-warn);
  }

  &--run.is-active::after {
    background: var(--nt-run);
  }
}

.usage-hero__kpi-label {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  color: var(--nt-text-2);
  font-size: var(--nt-fs-caption);
  font-weight: 500;
}

.usage-hero__hint-wrap {
  display: inline-flex;
  align-items: center;
  color: var(--nt-text-3);
}

.usage-hero__hint-icon {
  opacity: 0.78;
}

.usage-hero__kpi-value {
  color: var(--nt-text-0);
  font-size: var(--nt-fs-hero);
  font-weight: 600;
  line-height: 1.25;
}

.usage-hero__kpi-sub {
  overflow: hidden;
  color: var(--nt-text-3);
  font-size: var(--nt-fs-caption);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.usage-hero__more-bar {
  display: flex;
  justify-content: center;
  padding: var(--nt-space-1) var(--nt-space-4);
  border-bottom: 1px solid var(--nt-border-0);
  background: var(--nt-tile-bg, var(--nt-data-raised));
}

.usage-hero__more-btn {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  padding: 2px var(--nt-space-3);
  border: 0;
  border-radius: var(--nt-radius-s);
  background: transparent;
  color: var(--nt-text-2);
  font-size: var(--nt-fs-caption);
  cursor: pointer;
  transition:
    color var(--nt-transition),
    background var(--nt-transition);

  &:hover {
    background: var(--nt-tile-hover, var(--nt-accent-soft));
    color: var(--nt-accent);
  }

  &:focus-visible {
    outline: var(--focus-ring);
    outline-offset: 2px;
  }
}

.usage-hero__breakdown {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
  gap: var(--nt-space-2);
  padding: var(--nt-space-3) var(--nt-space-4);
  border-bottom: 1px solid var(--nt-border-1);
  background: var(--nt-data-inset);
}

.usage-hero__metric-tile {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  padding: var(--nt-space-2) var(--nt-space-3);
  border: 1px solid var(--nt-border-0);
  border-radius: var(--nt-radius-s);
  background: var(--nt-tile-bg, var(--nt-data-raised));
}

.usage-hero__metric-label {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

.usage-hero__metric-val {
  color: var(--nt-text-0);
  font-size: var(--nt-fs-panel);
  font-weight: 600;
}

.usage-hero__metric-sub {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

// ——— Heatmap section ———
.usage-heatmap {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-3);
  padding: var(--nt-space-3) var(--nt-space-4) var(--nt-space-4);
}

.usage-heatmap__head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
  min-height: 32px;
}

.usage-heatmap__head-left {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-2);
  min-width: 0;
}

.usage-heatmap__head-right {
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  gap: var(--nt-space-2);
}

.usage-heatmap__summary {
  color: var(--nt-text-2);
  font-size: var(--nt-fs-caption);
  white-space: nowrap;
}

.usage-heatmap__sel-pill {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  height: 26px;
  padding: 0 var(--nt-space-2);
  border: 1px solid var(--nt-accent-border);
  border-radius: var(--nt-radius-s);
  background: var(--nt-accent-soft);
  color: var(--nt-accent);
  font-size: var(--nt-fs-caption);
  white-space: nowrap;
}

.usage-heatmap__sel-clear {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 18px;
  height: 18px;
  padding: 0;
  border: 0;
  border-radius: var(--nt-radius-pill);
  background: transparent;
  color: inherit;
  cursor: pointer;

  &:hover {
    background: var(--nt-accent-hover);
  }
}

.usage-heatmap__view-toggle {
  display: inline-flex;
  padding: 2px;
  border: 1px solid var(--nt-tab-track-border, var(--nt-border-1));
  border-radius: var(--nt-radius-s);
  background: var(--nt-tab-track-bg, var(--nt-tile-bg));
}

.usage-heatmap__view-btn {
  height: 24px;
  padding: 0 var(--nt-space-2);
  border: 1px solid transparent;
  border-radius: var(--nt-radius-s);
  background: transparent;
  color: var(--nt-text-2);
  font-size: var(--nt-fs-caption);
  white-space: nowrap;
  cursor: pointer;
  transition:
    background var(--nt-transition),
    color var(--nt-transition),
    border-color var(--nt-transition);

  &.is-active {
    border-color: var(--nt-tab-active-border, var(--nt-accent-border));
    background: var(--nt-tab-active-bg, var(--nt-accent-soft));
    color: var(--nt-text-0);
    font-weight: 500;
  }

  &:focus-visible {
    outline: var(--focus-ring);
    outline-offset: 2px;
  }
}

.usage-heatmap__scroll {
  overflow-x: auto;
  padding-bottom: var(--nt-space-1);
}

.usage-heatmap__canvas {
  --hm-base: var(--nt-accent);
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-1);
  min-width: 720px;

  &--cost {
    --hm-base: var(--nt-ai);
  }

  &--calls {
    --hm-base: var(--nt-run);
  }

  &--cache_hit_rate {
    --hm-base: var(--nt-success);
  }
}

.usage-heatmap__months {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
}

.usage-heatmap__gutter {
  flex: 0 0 32px;
}

.usage-heatmap__month-track {
  display: grid;
  flex: 1;
  grid-template-columns: repeat(53, minmax(0, 1fr));
  gap: 3px;
}

.usage-heatmap__month-label {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
  white-space: nowrap;
}

.usage-heatmap__body {
  display: flex;
  align-items: stretch;
  gap: var(--nt-space-2);
}

.usage-heatmap__weekdays {
  display: grid;
  flex: 0 0 32px;
  grid-template-rows: repeat(7, minmax(0, 1fr));
  gap: 3px;
  align-items: center;
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
  line-height: 1;
}

.usage-heatmap__grid {
  display: grid;
  flex: 1;
  grid-template-columns: repeat(53, minmax(0, 1fr));
  gap: 3px;
}

.usage-heatmap__col {
  display: grid;
  grid-template-rows: repeat(7, minmax(0, 1fr));
  gap: 3px;
}

.usage-heatmap__cell {
  width: 100%;
  aspect-ratio: 1 / 1;
  min-width: 9px;
  max-height: 15px;
  padding: 0;
  border: 1px solid var(--nt-border-0);
  border-radius: 3px;
  background: var(--nt-tile-bg, var(--nt-data-raised));
  cursor: pointer;
  transition:
    transform var(--nt-transition),
    border-color var(--nt-transition);

  &.is-lv-1 {
    border-color: color-mix(in srgb, var(--hm-base) 26%, transparent);
    background: color-mix(in srgb, var(--hm-base) 22%, var(--nt-tile-bg, var(--nt-data-raised)));
  }

  &.is-lv-2 {
    border-color: color-mix(in srgb, var(--hm-base) 42%, transparent);
    background: color-mix(in srgb, var(--hm-base) 44%, var(--nt-tile-bg, var(--nt-data-raised)));
  }

  &.is-lv-3 {
    border-color: color-mix(in srgb, var(--hm-base) 65%, transparent);
    background: color-mix(in srgb, var(--hm-base) 68%, var(--nt-tile-bg, var(--nt-data-raised)));
  }

  &.is-lv-4 {
    border-color: color-mix(in srgb, var(--hm-base) 88%, transparent);
    background: color-mix(in srgb, var(--hm-base) 92%, var(--nt-tile-bg, var(--nt-data-raised)));
  }

  &.is-in-active-range {
    border-color: color-mix(in srgb, var(--hm-base) 56%, var(--nt-border-1));
  }

  &.is-today {
    box-shadow: inset 0 0 0 1px var(--nt-text-0);
  }

  &.is-selected {
    border-color: var(--nt-warn);
    box-shadow: 0 0 0 1px var(--nt-warn);
  }

  &.is-out {
    opacity: 0.2;
    cursor: default;
  }

  &:not(:disabled):hover {
    border-color: var(--nt-text-0);
    transform: scale(1.18);
    z-index: 2;
  }

  &:focus-visible {
    outline: var(--focus-ring);
    outline-offset: 1px;
    z-index: 3;
  }
}

.usage-heatmap__foot {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
  min-height: 22px;
}

.usage-heatmap__readout {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-2);
  color: var(--nt-text-1);
  font-size: var(--nt-fs-caption);
}

.usage-heatmap__readout-date {
  color: var(--nt-accent);
  font-weight: 600;
}

.usage-heatmap__readout-hint {
  color: var(--nt-text-3);
}

.usage-heatmap__legend {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

.usage-heatmap__swatch {
  width: 11px;
  height: 11px;
  border: 1px solid var(--nt-border-0);
  border-radius: 2px;
  background: var(--nt-tile-bg, var(--nt-data-raised));

  &.is-lv-1 {
    background: color-mix(in srgb, var(--hm-base) 22%, var(--nt-tile-bg, var(--nt-data-raised)));
  }

  &.is-lv-2 {
    background: color-mix(in srgb, var(--hm-base) 44%, var(--nt-tile-bg, var(--nt-data-raised)));
  }

  &.is-lv-3 {
    background: color-mix(in srgb, var(--hm-base) 68%, var(--nt-tile-bg, var(--nt-data-raised)));
  }

  &.is-lv-4 {
    background: color-mix(in srgb, var(--hm-base) 92%, var(--nt-tile-bg, var(--nt-data-raised)));
  }
}

// ——— Inline drill-down (hourly distribution / custom range trend) ———
.usage-heatmap__drill {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-2);
  padding-top: var(--nt-space-3);
  border-top: 1px solid var(--nt-border-1);
}

.usage-heatmap__drill-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
}

.usage-heatmap__drill-title {
  color: var(--nt-text-1);
  font-size: var(--nt-fs-panel);
  font-weight: 600;
}

.usage-heatmap__drill-tip {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
}

.usage-hourly__empty {
  padding: var(--nt-space-4);
  border: 1px dashed var(--nt-border-1);
  border-radius: var(--nt-radius-m);
  color: var(--nt-text-3);
  font-size: var(--nt-fs-caption);
  text-align: center;
}

.usage-hourly__bars {
  display: grid;
  grid-template-columns: repeat(24, minmax(0, 1fr));
  gap: var(--nt-space-1);
  align-items: end;
  height: 112px;
  padding: var(--nt-space-2) var(--nt-space-3);
  border: 1px solid var(--nt-border-0);
  border-radius: var(--nt-radius-m);
  background: var(--nt-data-inset);
}

.usage-hourly__col {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--nt-space-1);
  height: 100%;
}

.usage-hourly__track {
  display: flex;
  flex: 1;
  align-items: flex-end;
  width: 100%;
}

.usage-hourly__fill {
  width: 100%;
  border-radius: 3px 3px 0 0;
  background: var(--nt-accent);
  transition: height var(--nt-transition);

  &--cost {
    background: var(--nt-ai);
  }

  &--calls {
    background: var(--nt-run);
  }

  &--cache_hit_rate {
    background: var(--nt-success);
  }
}

.usage-hourly__tick {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
  line-height: 1;
}

.usage-heatmap__trend-wrap {
  padding-top: var(--nt-space-1);
}

@media (max-width: 899px) {
  .usage-hero__kpis {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .usage-hero__kpi {
    border-bottom: 1px solid var(--nt-border-0);
  }
}
</style>

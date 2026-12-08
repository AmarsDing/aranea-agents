<template>
  <details v-if="turn.CompletedAt && elapsed != null" class="turn-usage" @toggle="toggle">
    <summary class="turn-usage__summary">
      <q-icon name="schedule" size="13px" aria-hidden="true" />
      <span class="text-mono">{{ seconds(elapsed) }}</span>
      <span class="turn-usage__dot" aria-hidden="true">·</span>
      <span>{{ t('usageTelemetry.turnMore') }}</span>
      <q-icon name="expand_more" size="14px" class="turn-usage__chev" aria-hidden="true" />
    </summary>

    <div class="turn-usage__panel">
      <div class="turn-usage__head">
        <div class="turn-usage__ident">
          <span v-if="modelLabel" class="turn-usage__model-pill">
            <q-icon name="auto_awesome" size="12px" aria-hidden="true" />
            <span class="ellipsis">{{ modelLabel }}</span>
          </span>
          <span v-if="row?.effort" class="turn-usage__meta-pill">
            <q-icon name="psychology" size="12px" aria-hidden="true" />
            <span>{{ t('chat.thinkingEffort') }}: {{ row.effort }}</span>
          </span>
          <span v-if="callSummary" class="turn-usage__meta-pill text-mono">
            {{ callSummary }}
          </span>
          <span v-if="row?.stream_enabled" class="turn-usage__meta-pill">
            {{ t('usageTelemetry.streamingTag', '流式') }}
          </span>
        </div>

        <router-link
          class="turn-usage__link"
          :to="{
            name: 'usage-events',
            query: { session: turn.SessionID, turn: turn.ID, date: usageEventDateKey },
          }"
        >
          <span>{{ t('usageTelemetry.modelLink') }}</span>
          <q-icon name="open_in_new" size="12px" aria-hidden="true" />
        </router-link>
      </div>

      <p v-if="loading" class="turn-usage__msg" role="status">{{ t('powertools.loading') }}</p>
      <p v-else-if="error" class="turn-usage__msg turn-usage__msg--err" role="alert">{{ error }}</p>

      <template v-else-if="row">
        <div class="turn-usage__grid">
          <div class="turn-usage__tile">
            <span class="turn-usage__k">{{ t('usageTelemetry.totalDuration', '本轮耗时') }}</span>
            <strong class="turn-usage__v text-mono">{{ seconds(elapsed) }}</strong>
            <span class="turn-usage__sub text-mono">
              {{ t(firstVisibleTextMs(row) ? 'powertools.firstText' : 'usageTelemetry.firstToken') }}
              {{ seconds(firstVisibleTextMs(row) ?? row.time_to_first_token_ms) }}
            </span>
          </div>

          <div class="turn-usage__tile">
            <span class="turn-usage__k">{{ t('usageTelemetry.wholeSpeed') }}</span>
            <strong class="turn-usage__v text-mono turn-usage__v--accent">
              {{
                positive(primarySpeed)
                  ? t('usageTelemetry.tps', { value: n(primarySpeed, { maximumFractionDigits: 1 }) })
                  : '—'
              }}
            </strong>
            <span class="turn-usage__sub text-mono">{{ speedSubLabel }}</span>
          </div>

          <div class="turn-usage__tile">
            <span class="turn-usage__k">{{ t('usageTelemetry.totalTokens', 'Token 合计') }}</span>
            <strong class="turn-usage__v text-mono">{{ n(totalTokens) }}</strong>
            <span class="turn-usage__sub text-mono"> ↑{{ n(inputTokens) }} · ↓{{ n(outputTokens) }} </span>
          </div>

          <div class="turn-usage__tile">
            <span class="turn-usage__k">{{ t('usageTelemetry.cacheCount') }}</span>
            <strong class="turn-usage__v text-mono" :class="{ 'turn-usage__v--ok': cacheHitRate > 0 }">
              {{ cached == null ? '—' : n(cached) }}
            </strong>
            <span class="turn-usage__sub text-mono">{{ cacheSubLabel }}</span>
          </div>

          <div class="turn-usage__tile">
            <span class="turn-usage__k">
              {{
                reasoningTokens > 0
                  ? t('usageTelemetry.reasoningTokens', '思考 Token')
                  : t('usageTelemetry.contextWindow', '上下文占用')
              }}
            </span>
            <strong class="turn-usage__v text-mono">
              {{ reasoningTokens > 0 ? n(reasoningTokens) : contextRatioLabel }}
            </strong>
            <span class="turn-usage__sub text-mono">{{ contextSubLabel }}</span>
          </div>

          <div class="turn-usage__tile">
            <span class="turn-usage__k">{{ t('usageTelemetry.reqCost') }}</span>
            <strong class="turn-usage__v text-mono">
              {{ hasKnownPrice(row) ? formatUsdCompact(totalCostMicroUsd) : '—' }}
            </strong>
            <span class="turn-usage__sub text-mono">{{ costSubLabel }}</span>
          </div>
        </div>

        <div v-if="totalTokens > 0" class="turn-usage__bar-wrap">
          <div class="turn-usage__bar" aria-hidden="true">
            <span
              v-if="barSegments.cached > 0"
              class="turn-usage__seg turn-usage__seg--cache"
              :style="{ width: `${barSegments.cached}%` }"
            />
            <span
              v-if="barSegments.freshIn > 0"
              class="turn-usage__seg turn-usage__seg--in"
              :style="{ width: `${barSegments.freshIn}%` }"
            />
            <span
              v-if="barSegments.reasoning > 0"
              class="turn-usage__seg turn-usage__seg--think"
              :style="{ width: `${barSegments.reasoning}%` }"
            />
            <span
              v-if="barSegments.out > 0"
              class="turn-usage__seg turn-usage__seg--out"
              :style="{ width: `${barSegments.out}%` }"
            />
          </div>
          <div class="turn-usage__legend">
            <span v-if="barSegments.cached > 0" class="turn-usage__leg-item">
              <i class="turn-usage__swatch turn-usage__swatch--cache" />
              {{ t('usageTelemetry.legendCache', '缓存') }} {{ barSegments.cached.toFixed(0) }}%
            </span>
            <span class="turn-usage__leg-item">
              <i class="turn-usage__swatch turn-usage__swatch--in" />
              {{ t('usageTelemetry.legendInput', '输入') }} {{ barSegments.freshIn.toFixed(0) }}%
            </span>
            <span v-if="barSegments.reasoning > 0" class="turn-usage__leg-item">
              <i class="turn-usage__swatch turn-usage__swatch--think" />
              {{ t('usageTelemetry.legendReasoning', '思考') }} {{ barSegments.reasoning.toFixed(0) }}%
            </span>
            <span class="turn-usage__leg-item">
              <i class="turn-usage__swatch turn-usage__swatch--out" />
              {{ t('usageTelemetry.legendOutput', '输出') }} {{ barSegments.out.toFixed(0) }}%
            </span>
            <span v-if="contextWindowK > 0" class="turn-usage__leg-win text-mono">
              {{ t('usageTelemetry.windowLimit', { size: `${contextWindowK}k` }) }}
            </span>
          </div>
        </div>
      </template>

      <p v-else class="turn-usage__msg">{{ t('usageTelemetry.statsMissing') }}</p>
    </div>
  </details>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import type { Turn } from '../../features/chat/v2Types';
import { useActivityQueries } from '../../features/chat/composables/useActivityQueries';
import { useTurnUsageTelemetry } from '../../features/chat/composables/useSessionUsageTelemetry';
import { formatUsdCompact } from '../../features/usage/moneyFormat';
import {
  firstVisibleTextMs,
  hasKnownPrice,
  knownCacheRead,
  observedStreamSpeed,
  positive,
} from '../../features/usage/telemetryMetrics';

const props = defineProps<{ turn: Turn }>();
const { t, n } = (() => {
  try {
    return useI18n();
  } catch {
    return {
      t: (key: string, fallback?: string | Record<string, unknown>) => (typeof fallback === 'string' ? fallback : key),
      n: (val: number) => String(val),
    };
  }
})();

const queries = (() => {
  try {
    return useActivityQueries();
  } catch {
    return null;
  }
})();

const { rows, error, loading, load } = useTurnUsageTelemetry();
const elapsed = computed(() => {
  const value = Date.parse(props.turn.CompletedAt ?? '') - Date.parse(props.turn.StartedAt);
  return Number.isFinite(value) && value >= 0 ? value : undefined;
});

const row = computed(() => rows.value.find((item) => item.usage_kind === 'chat_turn') ?? rows.value[0]);

const usageEventDateKey = computed(() => {
  if (row.value?.date_key) return row.value.date_key;
  const raw = props.turn.CompletedAt || props.turn.StartedAt || '';
  const ms = Date.parse(raw);
  if (Number.isFinite(ms)) return new Date(ms).toISOString().slice(0, 10);
  return raw.slice(0, 10);
});

const turnSteps = computed(() => (queries ? queries.getTurnSteps(props.turn.ID) : []));
const toolStepCount = computed(() => turnSteps.value.filter((s) => s.Kind === 'action').length);
const modelCallCount = computed(() => {
  const fromRows = rows.value.reduce((acc, item) => acc + Math.max(1, item.call_count || 1), 0);
  return fromRows > 0 ? fromRows : row.value ? Math.max(1, row.value.call_count || 1) : 0;
});

const modelLabel = computed(() => {
  const r = row.value;
  if (!r) return '';
  const model = (r.model_display_name || r.model_api_id || '').trim();
  const provider = (r.provider_display_name || r.provider_code || '').trim();
  if (provider && model && !model.toLowerCase().includes(provider.toLowerCase())) {
    return `${provider} · ${model}`;
  }
  return model || provider;
});

const callSummary = computed(() => {
  const parts: string[] = [];
  if (modelCallCount.value > 0) {
    parts.push(t('usageTelemetry.modelCallsCount', { count: modelCallCount.value }));
  }
  if (toolStepCount.value > 0) {
    parts.push(t('usageTelemetry.toolCallsCount', { count: toolStepCount.value }));
  }
  return parts.join(' · ');
});

const inputTokens = computed(() => row.value?.input_tokens ?? 0);
const outputTokens = computed(() => row.value?.output_tokens ?? 0);
const reasoningTokens = computed(() => row.value?.reasoning_tokens ?? 0);
const totalTokens = computed(() => row.value?.total_tokens || inputTokens.value + outputTokens.value);
const totalCostMicroUsd = computed(() => row.value?.total_cost_micro_usd ?? 0);
const cached = computed(() => knownCacheRead(row.value));
const cacheWrite = computed(() => row.value?.cache_write_tokens ?? 0);
const contextWindowK = computed(() => row.value?.context_window_k ?? 0);

const cacheHitRate = computed(() => {
  if (!cached.value || inputTokens.value <= 0) return 0;
  return Math.min(100, (cached.value / inputTokens.value) * 100);
});

const cacheSubLabel = computed(() => {
  if (cached.value == null) return t('usageTelemetry.notReported', '模型未上报');
  if (cacheWrite.value > 0) {
    return `${cacheHitRate.value.toFixed(0)}% · ${t('usageTelemetry.cacheWrite', '写入')} ${n(cacheWrite.value)}`;
  }
  return cacheHitRate.value > 0
    ? t('usageTelemetry.hitRate', { rate: `${cacheHitRate.value.toFixed(1)}%` })
    : t('usageTelemetry.cacheMiss', '命中率 0%');
});

const streamSpeed = computed(() => (row.value ? observedStreamSpeed(row.value) : undefined));
const primarySpeed = computed(() => streamSpeed.value ?? row.value?.tokens_per_second ?? 0);
const speedSubLabel = computed(() => {
  const r = row.value;
  if (!r) return '—';
  if (streamSpeed.value && positive(r.tokens_per_second)) {
    return `${t('usageTelemetry.wholeSpeed')} ${n(r.tokens_per_second, { maximumFractionDigits: 1 })} tok/s`;
  }
  return r.stream_enabled
    ? t('usageTelemetry.streamOutput', '流式输出')
    : t('usageTelemetry.nonStreamOutput', '非流式');
});

const contextRatioLabel = computed(() => {
  if (contextWindowK.value <= 0 || inputTokens.value <= 0) return '—';
  const pct = (inputTokens.value / (contextWindowK.value * 1000)) * 100;
  return `${pct < 1 ? pct.toFixed(1) : Math.round(pct)}%`;
});

const contextSubLabel = computed(() => {
  if (reasoningTokens.value > 0 && contextWindowK.value > 0) {
    return `${t('usageTelemetry.contextWindow', '上下文')} ${contextRatioLabel.value}`;
  }
  if (contextWindowK.value > 0) {
    return `${n(inputTokens.value)} / ${contextWindowK.value}k`;
  }
  return row.value?.prompt_mode ? `${t('usageTelemetry.promptMode', '模式')}: ${row.value.prompt_mode}` : '—';
});

const costSubLabel = computed(() => {
  const r = row.value;
  if (!r) return '—';
  if (!hasKnownPrice(r)) return t('usageTelemetry.noPricing', '未配置单价');
  const inCost = r.input_cost_micro_usd ?? 0;
  const outCost = r.output_cost_micro_usd ?? 0;
  if (inCost > 0 || outCost > 0) {
    return `↑${formatUsdCompact(inCost)} · ↓${formatUsdCompact(outCost)}`;
  }
  return t('usageTelemetry.estimatedCost', '按模型单价估算');
});

const barSegments = computed(() => {
  const total = Math.max(1, totalTokens.value);
  const cacheVal = Math.min(cached.value ?? 0, inputTokens.value);
  const freshInVal = Math.max(0, inputTokens.value - cacheVal);
  const thinkVal = Math.min(reasoningTokens.value, outputTokens.value);
  const outVal = Math.max(0, outputTokens.value - thinkVal);
  const sum = Math.max(1, cacheVal + freshInVal + thinkVal + outVal);
  return {
    cached: (cacheVal / sum) * 100,
    freshIn: (freshInVal / sum) * 100,
    reasoning: (thinkVal / sum) * 100,
    out: (outVal / sum) * 100,
    total,
  };
});

const seconds = (ms?: number) =>
  ms == null || ms <= 0 ? '—' : n(ms / 1000, { style: 'unit', unit: 'second', maximumFractionDigits: 1 });

function toggle(event: Event) {
  if (event.currentTarget instanceof HTMLDetailsElement && event.currentTarget.open) {
    void load(props.turn);
  }
}
</script>

<style scoped lang="sass">
.turn-usage
  margin-top: var(--nt-space-2)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)

  &[open] .turn-usage__chev
    transform: rotate(180deg)

.turn-usage__summary
  display: inline-flex
  align-items: center
  gap: 5px
  padding: 3px var(--nt-space-2)
  border-radius: var(--nt-radius-s)
  cursor: pointer
  list-style: none
  user-select: none
  transition: color var(--nt-transition), background-color var(--nt-transition)

  &::-webkit-details-marker
    display: none

  &:hover
    color: var(--nt-text-1)
    background: var(--nt-tile-bg)

.turn-usage__chev
  opacity: 0.7
  transition: transform var(--nt-transition)

.turn-usage__dot
  opacity: 0.5

.turn-usage__panel
  margin-top: var(--nt-space-2)
  padding: 12px 14px
  border-radius: var(--nt-radius-m)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)

.turn-usage__head
  display: flex
  align-items: center
  justify-content: space-between
  flex-wrap: wrap
  gap: var(--nt-space-2)
  padding-bottom: 10px
  margin-bottom: 10px
  border-bottom: 1px solid var(--nt-border-0)

.turn-usage__ident
  display: flex
  align-items: center
  flex-wrap: wrap
  gap: 6px
  min-width: 0

.turn-usage__model-pill
  display: inline-flex
  align-items: center
  gap: 4px
  max-width: 280px
  padding: 2px 8px
  border-radius: var(--nt-radius-pill)
  background: var(--nt-accent-soft)
  border: 1px solid var(--nt-accent-border)
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)
  font-weight: 600

.turn-usage__meta-pill
  display: inline-flex
  align-items: center
  gap: 4px
  padding: 2px 8px
  border-radius: var(--nt-radius-pill)
  background: var(--nt-bg-1)
  border: 1px solid var(--nt-border-0)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)

.turn-usage__link
  display: inline-flex
  align-items: center
  gap: 4px
  padding: 3px 9px
  border-radius: var(--nt-radius-pill)
  border: 1px solid var(--nt-border-1)
  background: var(--nt-bg-1)
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)
  font-weight: 500
  text-decoration: none
  white-space: nowrap
  transition: background-color var(--nt-transition), border-color var(--nt-transition)

  &:hover
    background: var(--nt-accent-soft)
    border-color: var(--nt-accent-border)

.turn-usage__grid
  display: grid
  grid-template-columns: repeat(auto-fit, minmax(132px, 1fr))
  gap: 8px

.turn-usage__tile
  display: flex
  flex-direction: column
  gap: 2px
  padding: 8px 10px
  border-radius: var(--nt-radius-s)
  background: var(--nt-bg-1)
  border: 1px solid var(--nt-border-0)
  min-width: 0

.turn-usage__k
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  line-height: 1.3

.turn-usage__v
  color: var(--nt-text-0)
  font-size: var(--nt-fs-panel)
  font-weight: 600
  line-height: 1.35

.turn-usage__v--accent
  color: var(--nt-accent)

.turn-usage__v--ok
  color: var(--nt-success)

.turn-usage__sub
  color: var(--nt-text-2)
  font-size: 11px
  line-height: 1.3
  white-space: nowrap
  overflow: hidden
  text-overflow: ellipsis

.turn-usage__bar-wrap
  margin-top: 10px
  padding-top: 8px
  border-top: 1px solid var(--nt-border-0)

.turn-usage__bar
  display: flex
  width: 100%
  height: 5px
  border-radius: var(--nt-radius-pill)
  overflow: hidden
  background: var(--nt-bg-2)
  gap: 1px

.turn-usage__seg
  height: 100%
  min-width: 2px

.turn-usage__seg--cache
  background: var(--nt-success)

.turn-usage__seg--in
  background: var(--nt-accent)

.turn-usage__seg--think
  background: var(--nt-warn)

.turn-usage__seg--out
  background: var(--nt-line-4)

.turn-usage__legend
  display: flex
  align-items: center
  flex-wrap: wrap
  gap: 6px 12px
  margin-top: 6px
  color: var(--nt-text-3)
  font-size: 11px

.turn-usage__leg-item
  display: inline-flex
  align-items: center
  gap: 5px

.turn-usage__swatch
  display: inline-block
  width: 7px
  height: 7px
  border-radius: 50%

.turn-usage__swatch--cache
  background: var(--nt-success)

.turn-usage__swatch--in
  background: var(--nt-accent)

.turn-usage__swatch--think
  background: var(--nt-warn)

.turn-usage__swatch--out
  background: var(--nt-line-4)

.turn-usage__leg-win
  margin-left: auto
  color: var(--nt-text-2)

.turn-usage__msg
  margin: 0
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)

.turn-usage__msg--err
  color: var(--nt-danger)

.text-mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums
</style>

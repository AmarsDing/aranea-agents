<template>
  <!--
    Antigravity Powertools 风格对话遥测坞：
    ① 上下文占用环（点击展开组成堆叠条 + 上一轮缓存命中条 + 分模型用量图）
    ② 生成速度与会话统计（点击展开吞吐 / TTFT / 缓存率 / 费用 / 近期速度曲线 + 跳转请求明细）
    ③ 预算与订阅额度双环（点击按需加载 Aranea 预算与供应商额度）
  -->
  <div class="pt-dock" role="group" :aria-label="t('usageTelemetry.sessionStats')">
    <!-- 1. Context Window Ring -->
    <button
      type="button"
      class="pt-pill"
      :class="`pt-pill--${contextTone}`"
      :aria-label="t('usageTelemetry.contextWindow')"
    >
      <span class="pt-ring" aria-hidden="true">
        <svg viewBox="0 0 18 18">
          <circle class="pt-ring__track" cx="9" cy="9" r="7" />
          <circle
            class="pt-ring__fill"
            cx="9"
            cy="9"
            r="7"
            :stroke-dasharray="RING_CIRC"
            :stroke-dashoffset="ringDashOffset"
          />
        </svg>
      </span>
      <span class="pt-pill__val text-mono">{{ pct(ratio) }}</span>
      <span v-if="compactCtxLabel" class="pt-pill__sub text-mono">{{ compactCtxLabel }}</span>
      <q-tooltip :delay="350">{{ t('usageTelemetry.contextWindow') }}</q-tooltip>
      <q-menu
        v-model="ctxMenuOpen"
        anchor="top left"
        self="bottom left"
        :offset="[0, 8]"
        class="pt-popover-menu"
        @click.stop
      >
        <section class="pt-card">
          <header class="pt-card__head">
            <h3>{{ t('usageTelemetry.contextWindow') }}</h3>
            <span class="pt-badge text-mono" :class="`pt-badge--${contextTone}`">{{ pct(ratio) }}</span>
          </header>
          <div class="pt-summary-row">
            <span class="pt-summary-row__k">{{ t('usageTelemetry.used', { value: pct(ratio) }) }}</span>
            <span class="pt-summary-row__v text-mono">{{ count(used) }} / {{ count(capacity) }}</span>
          </div>
          <div class="pt-rail" aria-hidden="true">
            <i
              v-for="part in segments"
              :key="part.key"
              :style="{ inlineSize: `${part.width}%`, backgroundColor: part.color }"
            />
          </div>
          <dl class="pt-dl">
            <div v-for="part in segments" :key="part.key">
              <dt><i :style="{ backgroundColor: part.color }" aria-hidden="true" />{{ part.label }}</dt>
              <dd class="text-mono">{{ count(part.estTokens) }}</dd>
              <dd class="pt-dl__pct text-mono">{{ pct(capacity ? part.estTokens / capacity : undefined) }}</dd>
            </div>
            <div v-if="used != null && capacity">
              <dt>{{ t('usageTelemetry.remaining') }}</dt>
              <dd class="text-mono">{{ count(Math.max(0, capacity - used)) }}</dd>
              <dd class="pt-dl__pct text-mono">{{ pct(Math.max(0, capacity - used) / capacity) }}</dd>
            </div>
          </dl>
          <p v-if="breakdown?.categories.length" class="pt-note">
            {{ t('usageTelemetry.estimateComposition') }}
          </p>
          <p v-if="latest && latest.context_window_k > 0" class="pt-note">
            {{ t('usageTelemetry.providerWindow') }}
            <span class="text-mono">{{ n(latest.context_window_k) }}K</span>
          </p>

          <div v-if="latest && cache != null" class="pt-section">
            <h4>{{ t('usageTelemetry.recentCache') }}</h4>
            <div class="pt-rail" aria-hidden="true">
              <i class="pt-rail__cache" :style="{ inlineSize: `${cacheRatioPct}%` }" />
            </div>
            <dl class="pt-dl">
              <div>
                <dt>{{ t('usageTelemetry.cacheCount') }}</dt>
                <dd class="text-mono">{{ count(cache) }}</dd>
              </div>
              <div>
                <dt>{{ t('usageTelemetry.uncached') }}</dt>
                <dd class="text-mono">{{ count(latest.input_tokens - cache) }}</dd>
              </div>
            </dl>
          </div>

          <div v-if="sessionId" class="pt-section">
            <h4>{{ t('chat.modelTokenChartTitle') }}</h4>
            <ModelTokenChart :data="modelTokensData" :loading="modelTokensLoading" />
          </div>
        </section>
      </q-menu>
    </button>

    <!-- 1b. Context Compression Status & Summary Viewer -->
    <button
      v-if="sessionId"
      type="button"
      class="pt-pill pt-pill--icon pt-compress-btn"
      :class="compressBtnClass"
      :aria-label="compressTooltip"
    >
      <q-icon
        :name="compressIcon"
        size="14px"
        class="pt-compress-btn__ico"
        :class="{ 'pt-compress-btn__ico--anim': isCompressingNow }"
        aria-hidden="true"
      />
      <q-tooltip :delay="250">{{ compressTooltip }}</q-tooltip>
      <q-menu
        v-model="summaryMenuOpen"
        anchor="top left"
        self="bottom left"
        :offset="[0, 8]"
        class="pt-popover-menu"
        @click.stop
      >
        <section class="pt-card pt-card--summaries">
          <header class="pt-card__head">
            <h3>{{ t('chat.contextSummaryTitle', '上下文压缩摘要') }}</h3>
            <div class="pt-summary-head-acts">
              <span class="pt-badge" :class="compressBadgeClass">{{ compressStatusLabel }}</span>
              <q-btn
                flat
                dense
                no-caps
                size="xs"
                icon="compress"
                :loading="manualCompacting"
                :disable="isCompressingNow || manualCompacting"
                class="pt-compact-btn"
                :label="t('chat.compactNow', '立即压缩')"
                @click="triggerManualCompact"
              />
            </div>
          </header>
          <div v-if="summariesLoading" class="pt-summary-state">
            <q-spinner-dots size="18px" color="accent" />
          </div>
          <p v-else-if="summariesError" class="pt-note pt-note--err">{{ summariesError }}</p>
          <div v-else-if="summaries.length" class="pt-summary-list">
            <article v-for="item in summaries" :key="item.id" class="pt-summary-item">
              <header class="pt-summary-item__meta">
                <span class="pt-summary-item__range text-mono">
                  {{
                    t(
                      'chat.summaryTurnRange',
                      { from: item.from_turn, to: item.to_turn },
                      `第 ${item.from_turn}–${item.to_turn} 轮`,
                    )
                  }}
                </span>
                <span v-if="item.token_estimate > 0" class="pt-summary-item__tok text-mono">
                  ~{{ count(item.token_estimate) }} tok
                </span>
              </header>
              <pre class="pt-summary-item__body">{{ item.summary_markdown }}</pre>
            </article>
          </div>
          <p v-else class="pt-note">
            {{
              t(
                'chat.noContextSummaryYet',
                '当前会话尚未生成压缩摘要。上下文达到阈值或点击上方「立即压缩」后会在此展示压缩内容。',
              )
            }}
          </p>
        </section>
      </q-menu>
    </button>

    <span class="pt-sep" aria-hidden="true" />

    <!-- 2. Speed & Session Token Telemetry -->
    <button type="button" class="pt-pill" :aria-label="t('usageTelemetry.sessionStats')">
      <q-icon :name="latestSpeed ? 'speed' : 'bolt'" size="14px" class="pt-pill__ico" aria-hidden="true" />
      <span v-if="latestSpeed" class="pt-pill__val text-mono">{{ tps(latestSpeed) }}</span>
      <span v-else-if="inOutLabel" class="pt-pill__val text-mono">{{ inOutLabel }}</span>
      <span v-else class="pt-pill__sub text-mono">—</span>
      <q-tooltip :delay="350">{{ statsTooltip }}</q-tooltip>
      <q-menu anchor="top left" self="bottom left" :offset="[0, 8]" class="pt-popover-menu" @click.stop>
        <section class="pt-card">
          <header class="pt-card__head">
            <h3>{{ t('usageTelemetry.sessionStats') }}</h3>
            <span v-if="costLabel" class="pt-badge text-mono">{{ costLabel }}</span>
          </header>
          <dl class="pt-dl">
            <div v-if="activity?.turns">
              <dt>{{ t('usageTelemetry.turnSteps') }}</dt>
              <dd class="text-mono">{{ activity.turns }} / {{ activity.steps }}</dd>
            </div>
            <div>
              <dt>{{ t('usageTelemetry.reqTokens') }}</dt>
              <dd class="text-mono">{{ count(snapshot?.totalTokens) }}</dd>
            </div>
            <div v-if="inOutLabel">
              <dt>{{ t('powertools.tokens') }}</dt>
              <dd class="text-mono">{{ inOutLabel }}</dd>
            </div>
            <div>
              <dt>{{ t('usageTelemetry.reqCost') }}</dt>
              <dd class="text-mono">
                {{ snapshot && snapshot.totalCostMicroUsd > 0 ? formatUsdCompact(snapshot.totalCostMicroUsd) : '—' }}
              </dd>
            </div>
            <div>
              <dt>{{ t(hasStream ? 'usageTelemetry.latestStream' : 'usageTelemetry.latestWhole') }}</dt>
              <dd class="text-mono">{{ tps(latestSpeed) }}</dd>
            </div>
            <div>
              <dt>{{ t(hasStream ? 'usageTelemetry.averageStream' : 'usageTelemetry.averageWhole') }}</dt>
              <dd class="text-mono">{{ tps(average) }}</dd>
            </div>
            <div>
              <dt>{{ t(hasStream ? 'usageTelemetry.peakStream' : 'usageTelemetry.peakWhole') }}</dt>
              <dd class="text-mono">{{ tps(peak) }}</dd>
            </div>
            <div>
              <dt>{{ t(firstVisibleTextMs(latest) ? 'powertools.firstText' : 'usageTelemetry.firstToken') }}</dt>
              <dd class="text-mono">{{ seconds(firstVisibleTextMs(latest) ?? latest?.time_to_first_token_ms) }}</dd>
            </div>
            <div>
              <dt>{{ t('powertools.cached') }}</dt>
              <dd class="text-mono">{{ pct(latest && cache != null ? cache / latest.input_tokens : undefined) }}</dd>
            </div>
            <div v-if="activity?.toolTime">
              <dt>{{ t('usageTelemetry.toolTime') }}</dt>
              <dd class="text-mono">{{ seconds(activity.toolTime) }}</dd>
            </div>
          </dl>

          <div v-if="sparkline" class="pt-sparkline">
            <svg viewBox="0 0 240 52" aria-hidden="true">
              <line x1="0" x2="240" y1="46" y2="46" class="pt-sparkline__axis" />
              <polyline :points="sparkline" class="pt-sparkline__line" />
            </svg>
          </div>
          <p class="pt-note">
            {{
              rows.length
                ? t('usageTelemetry.sampleCount', { count: displaySpeeds.length })
                : t('usageTelemetry.statsMissing')
            }}
          </p>
          <footer v-if="sessionId" class="pt-card__foot">
            <q-btn
              flat
              dense
              no-caps
              icon="open_in_new"
              class="pt-link-btn"
              :to="{ name: 'usage-events', query: { session: sessionId } }"
              :label="t('usageTelemetry.modelLink')"
            />
          </footer>
        </section>
      </q-menu>
    </button>

    <span class="pt-sep" aria-hidden="true" />

    <!-- 3. Quota & Budget Hollow Dual-Ring SVG -->
    <button type="button" class="pt-pill pt-pill--compact" :aria-label="t('usageTelemetry.quota')">
      <span class="pt-dual-svg" aria-hidden="true">
        <svg viewBox="0 0 18 18">
          <circle class="pt-dual-svg__track" cx="9" cy="9" r="7" />
          <circle
            v-if="outerQuotaFraction != null"
            class="pt-dual-svg__arc"
            :class="{ 'pt-dual-svg__arc--warn': outerQuotaFraction < 0.15 }"
            cx="9"
            cy="9"
            r="7"
            :stroke-dasharray="OUTER_RING_CIRC"
            :stroke-dashoffset="OUTER_RING_CIRC * (1 - outerQuotaFraction)"
          />
          <circle class="pt-dual-svg__track pt-dual-svg__track--inner" cx="9" cy="9" r="3.8" />
          <circle
            v-if="innerQuotaFraction != null"
            class="pt-dual-svg__arc"
            :class="{ 'pt-dual-svg__arc--warn': innerQuotaFraction < 0.15 }"
            cx="9"
            cy="9"
            r="3.8"
            :stroke-dasharray="INNER_RING_CIRC"
            :stroke-dashoffset="INNER_RING_CIRC * (1 - innerQuotaFraction)"
          />
        </svg>
      </span>
      <span v-if="quotaChipText" class="pt-pill__sub text-mono">{{ quotaChipText }}</span>
      <q-tooltip :delay="350">{{ selectedQuotaGroup || t('usageTelemetry.quota') }}</q-tooltip>
      <q-menu
        anchor="top left"
        self="bottom left"
        :offset="[0, 8]"
        class="pt-popover-menu"
        @before-show="emit('budget')"
        @click.stop
      >
        <section class="pt-card pt-card--quota">
          <header class="pt-card__head">
            <h3>{{ t('usageTelemetry.quota') }}</h3>
          </header>
          <q-select
            v-if="quotaGroups.length > 1"
            outlined
            dense
            class="pt-quota-select"
            :model-value="selectedQuotaGroup"
            :options="quotaGroups"
            :label="t('usageTelemetry.quotaGroup')"
            @update:model-value="quotaGroup = String($event ?? '')"
          />
          <UsageQuotaCards
            :budget="budget"
            :subscription="subscription"
            :loading="budgetLoading"
            :error="budgetError"
          />
        </section>
      </q-menu>
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, toRef, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { formatTokenCount, type ComposerUsageSnapshot } from '../../features/chat/composerUsageMetrics';
import type { PromptBreakdown } from '../../features/chat/contextBreakdown';
import { useSessionModelTokens } from '../../features/chat/useSessionModelTokens';
import type { ModelTokenUsageEvent, ProviderQuotaSnapshot, UsageQuotaDashboard } from '../../features/usage/types';
import {
  firstVisibleTextMs,
  knownCacheRead,
  observedStreamSpeed,
  positive,
  wholeSpeedSample,
} from '../../features/usage/telemetryMetrics';
import { formatUsdCompact } from '../../features/usage/moneyFormat';
import ModelTokenChart from './ModelTokenChart.vue';
import UsageQuotaCards from '../overview/UsageQuotaCards.vue';
import { compactSession, listSessionSummaries } from '../../features/session/api';
import type { CompressStatus, SessionSummaryItem } from '../../features/session/types';

const RING_CIRC = 2 * Math.PI * 7;
const OUTER_RING_CIRC = 2 * Math.PI * 7;
const INNER_RING_CIRC = 2 * Math.PI * 3.8;

const props = defineProps<{
  sessionId?: string;
  snapshot?: ComposerUsageSnapshot | null;
  breakdown?: PromptBreakdown | null;
  rows: ModelTokenUsageEvent[];
  activity?: { turns: number; steps: number; toolTime?: number };
  subscription?: ProviderQuotaSnapshot;
  budget?: UsageQuotaDashboard;
  budgetLoading?: boolean;
  budgetError?: string;
  compressStatus?: CompressStatus;
}>();

const emit = defineEmits<{ budget: [] }>();
const { t, n } = useI18n();

const ctxMenuOpen = ref(false);
const summaryMenuOpen = ref(false);
const summaries = ref<SessionSummaryItem[]>([]);
const summariesLoading = ref(false);
const summariesError = ref('');
const manualCompacting = ref(false);
const sessionIdRef = toRef(props, 'sessionId');
const {
  data: modelTokensData,
  loading: modelTokensLoading,
  reload: reloadModelTokens,
} = useSessionModelTokens(sessionIdRef);

watch(ctxMenuOpen, (open) => {
  if (open && props.sessionId) void reloadModelTokens();
});

async function loadSummaries() {
  const sid = props.sessionId?.trim();
  if (!sid) {
    summaries.value = [];
    return;
  }
  summariesLoading.value = true;
  summariesError.value = '';
  try {
    summaries.value = await listSessionSummaries(sid);
  } catch (err) {
    summariesError.value = err instanceof Error ? err.message : t('chat.summaryLoadFailed', '加载压缩摘要失败');
  } finally {
    summariesLoading.value = false;
  }
}

watch(summaryMenuOpen, (open) => {
  if (open) void loadSummaries();
});

watch(sessionIdRef, () => {
  summaries.value = [];
  summariesError.value = '';
});

async function triggerManualCompact() {
  const sid = props.sessionId?.trim();
  if (!sid || manualCompacting.value) return;
  manualCompacting.value = true;
  summariesError.value = '';
  try {
    await compactSession(sid);
    await loadSummaries();
  } catch (err) {
    summariesError.value = err instanceof Error ? err.message : t('chat.compactFailed', '手动压缩失败');
  } finally {
    manualCompacting.value = false;
  }
}

const isCompressingNow = computed(
  () => props.compressStatus === 'compressing' || props.compressStatus === 'optimizing' || manualCompacting.value,
);
const compressIcon = computed(() => {
  if (isCompressingNow.value) return 'compress';
  if (props.compressStatus === 'optimized') return 'check_circle_outline';
  return 'compress';
});
const compressBtnClass = computed(() => ({
  'pt-compress-btn--active': isCompressingNow.value,
  'pt-compress-btn--done': !isCompressingNow.value && props.compressStatus === 'optimized',
}));
const compressBadgeClass = computed(() => ({
  'pt-badge--warn': isCompressingNow.value,
}));
const compressStatusLabel = computed(() => {
  if (isCompressingNow.value) return t('chat.compressingNow', '正在压缩');
  if (props.compressStatus === 'optimized') return t('chat.contextOptimized', '已优化');
  return t('chat.contextNormal', '正常');
});
const compressTooltip = computed(() => {
  if (isCompressingNow.value) return t('chat.compressingTooltip', '正在优化/压缩上下文，点击查看详情');
  if (props.compressStatus === 'optimized') return t('chat.optimizedTooltip', '上下文已优化，点击查看压缩内容');
  return t('chat.viewSummaryTooltip', '查看或手动压缩上下文摘要');
});

const pct = (value?: number) => (value == null ? '—' : n(value, { style: 'percent', maximumFractionDigits: 1 }));
const count = (value?: number) => (value == null ? '—' : formatTokenCount(value));
const tps = (value?: number) =>
  positive(value) ? t('usageTelemetry.tps', { value: n(value, { maximumFractionDigits: 1 }) }) : '—';
const seconds = (value?: number) =>
  positive(value) ? n(value / 1000, { style: 'unit', unit: 'second', maximumFractionDigits: 1 }) : '—';

const latest = computed(() => props.rows[0]);
const used = computed(() => props.snapshot?.contextUsedTokens ?? props.breakdown?.totalPromptTokens);
const capacity = computed(() => props.snapshot?.contextWindow || props.breakdown?.contextWindow);
const ratio = computed(() => {
  if (used.value != null && positive(capacity.value)) return Math.min(1, Math.max(0, used.value / capacity.value));
  if (props.snapshot?.contextRatio != null) return Math.min(1, Math.max(0, props.snapshot.contextRatio));
  return undefined;
});
const ringDashOffset = computed(() => RING_CIRC * (1 - (ratio.value ?? 0)));
const contextTone = computed<'normal' | 'warn' | 'danger'>(() => {
  const r = ratio.value ?? 0;
  if (r >= 0.8 || props.snapshot?.contextStatus === 'critical' || props.snapshot?.contextStatus === 'exceeded') {
    return 'danger';
  }
  if (r >= 0.6 || props.snapshot?.contextStatus === 'warning') return 'warn';
  return 'normal';
});
const compactCtxLabel = computed(() => {
  if (used.value == null || used.value <= 0 || !positive(capacity.value)) return '';
  return `${formatTokenCount(used.value)} / ${formatTokenCount(capacity.value)}`;
});

const cache = computed(() => knownCacheRead(latest.value));
const cacheRatioPct = computed(() => {
  if (!latest.value || cache.value == null || latest.value.input_tokens <= 0) return 0;
  return Math.min(100, Math.max(0, (cache.value / latest.value.input_tokens) * 100));
});

const segments = computed(() => {
  const parts = props.breakdown?.categories ?? [];
  const accounted = parts.reduce((total, part) => total + part.estTokens, 0);
  const amount = Math.max(accounted, used.value ?? 0, 1);
  const share = Math.min(1, ratio.value ?? 0) * 100;
  const palette = ['var(--nt-accent)', 'var(--nt-accent-2)', 'var(--nt-ai)', 'var(--nt-info)', 'var(--nt-text-2)'];
  if (!parts.length) {
    return share
      ? [
          {
            key: 'used',
            label: t('usageTelemetry.contextWindow'),
            estTokens: used.value ?? 0,
            width: share,
            color: palette[0],
          },
        ]
      : [];
  }
  return parts.map((part, index) => ({
    ...part,
    width: (part.estTokens / amount) * share,
    color: palette[index % palette.length] ?? 'var(--nt-accent)',
  }));
});

const inOutLabel = computed(() => {
  const tin = props.snapshot?.inputTokens ?? 0;
  const tout = props.snapshot?.outputTokens ?? 0;
  if (!tin && !tout) return '';
  return `↑${formatTokenCount(tin)} ↓${formatTokenCount(tout)}`;
});
const costLabel = computed(() =>
  props.snapshot && props.snapshot.totalCostMicroUsd > 0 ? formatUsdCompact(props.snapshot.totalCostMicroUsd) : '',
);
const statsTooltip = computed(() => {
  const parts = [t('usageTelemetry.sessionStats')];
  if (inOutLabel.value) parts.push(inOutLabel.value);
  if (costLabel.value) parts.push(costLabel.value);
  return parts.join(' · ');
});

const speeds = computed(() =>
  props.rows
    .filter(wholeSpeedSample)
    .map((row) => row.tokens_per_second)
    .reverse(),
);
const streaming = computed(() => props.rows.map(observedStreamSpeed).filter(positive).reverse());
const hasStream = computed(() => streaming.value.length > 0);
const displaySpeeds = computed(() => (hasStream.value ? streaming.value : speeds.value));
const latestSpeed = computed(() => displaySpeeds.value.at(-1));
const average = computed(() =>
  displaySpeeds.value.length
    ? displaySpeeds.value.reduce((total, speed) => total + speed, 0) / displaySpeeds.value.length
    : undefined,
);
const peak = computed(() => (displaySpeeds.value.length ? Math.max(...displaySpeeds.value) : undefined));
const sparkline = computed(() => {
  const values = displaySpeeds.value;
  if (values.length < 2) return '';
  const max = Math.max(...values, 1);
  return values
    .map(
      (speed, index) => `${((index / (values.length - 1)) * 240).toFixed(1)},${(44 - (speed / max) * 38).toFixed(1)}`,
    )
    .join(' ');
});

const quotaGroup = ref('');
const quotaGroups = computed(() => [
  ...new Set(props.subscription?.buckets.filter((bucket) => bucket.window).map((bucket) => bucket.group) ?? []),
]);
const selectedQuotaGroup = computed(() =>
  quotaGroups.value.includes(quotaGroup.value) ? quotaGroup.value : quotaGroups.value[0],
);
const quotaPair = computed(() => {
  if (!props.subscription || props.subscription.stale || !selectedQuotaGroup.value) return [];
  const buckets = props.subscription.buckets.filter(
    (bucket) =>
      bucket.group === selectedQuotaGroup.value &&
      !bucket.disabled &&
      bucket.window &&
      (!bucket.resetAt || Date.parse(bucket.resetAt) > Date.now()),
  );
  return ['5h', 'week'].map((win) => buckets.find((bucket) => bucket.window === win));
});

const budgetRemainingFraction = computed(() => {
  const cap = props.budget?.total_cap_micro_usd ?? 0;
  if (cap <= 0) return undefined;
  return Math.max(0, Math.min(1, 1 - (props.budget?.total_spent_micro_usd ?? 0) / cap));
});
const outerQuotaFraction = computed(() => quotaPair.value[0]?.remainingFraction ?? budgetRemainingFraction.value);
const innerQuotaFraction = computed(() => quotaPair.value[1]?.remainingFraction);
const quotaChipText = computed(() => {
  if (quotaPair.value.some((b) => b?.remainingFraction != null)) {
    return `${pct(quotaPair.value[0]?.remainingFraction)} / ${pct(quotaPair.value[1]?.remainingFraction)}`;
  }
  if (budgetRemainingFraction.value != null) {
    return pct(1 - budgetRemainingFraction.value);
  }
  return '';
});
</script>

<style scoped lang="sass">
.pt-dock
  display: inline-flex
  align-items: center
  gap: 2px
  min-width: 0

.pt-sep
  width: 1px
  height: 12px
  margin: 0 2px
  background: var(--nt-border-1)
  flex: none

.pt-pill
  display: inline-flex
  align-items: center
  gap: 5px
  height: 26px
  padding: 0 7px
  border: 1px solid transparent
  border-radius: var(--nt-radius-pill)
  background: transparent
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  line-height: 1
  white-space: nowrap
  cursor: pointer
  transition: background-color var(--nt-transition), border-color var(--nt-transition), color var(--nt-transition)

  &--compact
    padding: 0 6px

  &:hover,
  &:focus-visible
    background: var(--nt-tile-hover)
    border-color: var(--nt-border-1)
    color: var(--nt-text-0)
    outline: none

  &:focus-visible
    box-shadow: 0 0 0 2px var(--nt-focus-ring)

.pt-pill__ico
  color: var(--nt-accent)
  flex: none

.pt-pill__val
  color: var(--nt-text-1)
  font-weight: 500

.pt-pill__sub
  color: var(--nt-text-3)

.pt-pill__cost
  color: var(--nt-text-2)
  padding-left: 2px

.pt-ring
  display: grid
  place-items: center
  width: 14px
  height: 14px
  flex: none

  svg
    width: 14px
    height: 14px
    transform: rotate(-90deg)

.pt-ring__track
  fill: none
  stroke: var(--nt-border-2)
  stroke-width: 2.2

.pt-ring__fill
  fill: none
  stroke: var(--nt-accent)
  stroke-width: 2.2
  stroke-linecap: round
  transition: stroke-dashoffset 0.3s ease, stroke 0.2s ease

.pt-pill--warn .pt-ring__fill
  stroke: var(--nt-warn)

.pt-pill--danger .pt-ring__fill
  stroke: var(--nt-danger)

.pt-dual-svg
  display: grid
  place-items: center
  width: 15px
  height: 15px
  flex: none

  svg
    width: 15px
    height: 15px
    transform: rotate(-90deg)

.pt-dual-svg__track
  fill: none
  stroke: var(--nt-border-2)
  stroke-width: 1.5

  &--inner
    stroke-width: 1.4
    opacity: 0.78

.pt-dual-svg__arc
  fill: none
  stroke: var(--nt-success)
  stroke-width: 1.6
  stroke-linecap: round
  transition: stroke-dashoffset 0.3s ease

  &--warn
    stroke: var(--nt-warn)

.text-mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums

@keyframes pt-compress-pulse
  0%, 100%
    opacity: 1
    transform: scale(1)
  50%
    opacity: 0.55
    transform: scale(0.88)

.pt-compress-btn
  color: var(--nt-text-3)

  &--active
    color: var(--nt-warn)
    background: color-mix(in srgb, var(--nt-warn) 14%, transparent)
    border-color: color-mix(in srgb, var(--nt-warn) 40%, transparent)

  &--done
    color: var(--nt-success)

.pt-compress-btn__ico--anim
  animation: pt-compress-pulse 1.2s ease-in-out infinite

@media (max-width: 960px)
  .pt-pill__sub,
  .pt-pill__cost
    display: none
</style>

<style lang="sass">
.pt-popover-menu
  background: transparent !important
  box-shadow: none !important
  overflow: visible !important

.pt-card
  width: min(calc(100vw - 24px), 360px)
  padding: var(--nt-space-3) var(--nt-space-4)
  background: var(--nt-glass-bg)
  backdrop-filter: var(--nt-glass-filter)
  color: var(--nt-text-1)
  border: 1px solid var(--nt-glass-border)
  border-radius: var(--nt-radius-l)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight), var(--nt-shadow-depth)

.pt-card--summaries
  width: min(calc(100vw - 24px), 440px)

.pt-summary-head-acts
  display: inline-flex
  align-items: center
  gap: var(--nt-space-2)

.pt-compact-btn
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)

.pt-summary-state
  display: flex
  justify-content: center
  padding: var(--nt-space-3) 0

.pt-summary-list
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  max-height: 320px
  overflow-y: auto
  margin-top: var(--nt-space-2)

.pt-summary-item
  padding: var(--nt-space-2) var(--nt-space-3)
  border-radius: var(--nt-radius-m)
  border: 1px solid var(--nt-border-0)
  background: var(--nt-bg-1)

.pt-summary-item__meta
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  margin-bottom: 4px
  font-size: var(--nt-fs-micro)
  color: var(--nt-text-2)

.pt-summary-item__range
  color: var(--nt-accent)
  font-weight: 600

.pt-summary-item__body
  margin: 0
  white-space: pre-wrap
  word-break: break-word
  font-family: inherit
  font-size: var(--nt-fs-caption)
  line-height: 1.55
  color: var(--nt-text-1)

.pt-note--err
  color: var(--nt-danger)

.pt-card__head
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  margin-bottom: var(--nt-space-2)

  h3
    margin: 0
    color: var(--nt-text-0)
    font-size: var(--nt-fs-panel)
    font-weight: 600
    line-height: 1.35

.pt-badge
  padding: 2px var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-accent-soft)
  border: 1px solid var(--nt-accent-border)
  color: var(--nt-accent)
  font-size: var(--nt-fs-micro)
  line-height: 1.3

.pt-badge--warn
  background: color-mix(in srgb, var(--nt-warn) 14%, transparent)
  border-color: color-mix(in srgb, var(--nt-warn) 42%, transparent)
  color: var(--nt-warn)

.pt-badge--danger
  background: color-mix(in srgb, var(--nt-danger) 14%, transparent)
  border-color: color-mix(in srgb, var(--nt-danger) 42%, transparent)
  color: var(--nt-danger)

.pt-summary-row
  display: flex
  align-items: baseline
  justify-content: space-between
  gap: var(--nt-space-2)
  font-size: var(--nt-fs-caption)

.pt-summary-row__k
  color: var(--nt-text-1)
  font-weight: 500

.pt-summary-row__v
  color: var(--nt-text-2)

.pt-rail
  display: flex
  overflow: hidden
  height: 6px
  margin: var(--nt-space-2) 0
  border-radius: var(--nt-radius-pill)
  background: var(--nt-border-1)

  i
    height: 100%

.pt-rail__cache
  background: var(--nt-success)

.pt-dl
  display: grid
  gap: 6px
  margin: var(--nt-space-2) 0 0

  > div
    display: flex
    align-items: baseline
    justify-content: space-between
    gap: var(--nt-space-2)
    font-size: var(--nt-fs-caption)

  dt
    flex: 1
    min-width: 0
    color: var(--nt-text-2)

    i
      display: inline-block
      width: 7px
      height: 7px
      margin-right: 6px
      border-radius: var(--nt-radius-pill)
      vertical-align: middle

  dd
    margin: 0
    color: var(--nt-text-0)

.pt-dl__pct
  min-width: 42px
  text-align: right
  color: var(--nt-text-3) !important

.pt-note
  margin: var(--nt-space-2) 0 0
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  line-height: 1.45

.pt-section
  margin-top: var(--nt-space-3)
  padding-top: var(--nt-space-3)
  border-top: 1px solid var(--nt-border-0)

  h4
    margin: 0 0 var(--nt-space-2)
    color: var(--nt-text-1)
    font-size: var(--nt-fs-caption)
    font-weight: 600
    line-height: 1.35

.pt-sparkline
  margin-top: var(--nt-space-2)
  padding: var(--nt-space-2)
  border-radius: var(--nt-radius-m)
  background: var(--nt-data-inset)
  border: 1px solid var(--nt-border-0)

  svg
    display: block
    width: 100%
    height: 52px
    fill: none

.pt-sparkline__axis
  stroke: var(--nt-border-1)
  stroke-dasharray: 3 4

.pt-sparkline__line
  stroke: var(--nt-accent)
  stroke-width: 2
  stroke-linecap: round
  stroke-linejoin: round

.pt-card__foot
  margin-top: var(--nt-space-2)
  padding-top: var(--nt-space-2)
  border-top: 1px solid var(--nt-border-0)
  display: flex
  justify-content: flex-end

.pt-link-btn
  color: var(--nt-accent)
  font-size: var(--nt-fs-caption)

.pt-quota-select
  margin-bottom: var(--nt-space-2)
</style>

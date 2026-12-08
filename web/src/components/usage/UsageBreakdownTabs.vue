<template>
  <section class="op-panel usage-tabs-panel" :aria-label="t('ops.usage.detail')">
    <!-- Unified CC Switch–style Tab Header with Counts + Quick Search -->
    <div class="usage-tabs__bar">
      <div class="usage-tabs__list" role="tablist" :aria-label="t('ops.usage.detail')">
        <button
          v-for="tab in tabs"
          :key="tab.key"
          type="button"
          role="tab"
          class="usage-tabs__tab"
          :class="{ 'is-active': activeTab === tab.key, 'is-danger': tab.danger }"
          :aria-selected="activeTab === tab.key"
          @click="emit('update:activeTab', tab.key)"
        >
          <span>{{ tab.label }}</span>
          <span class="usage-tabs__count op-num" :class="{ 'is-danger': tab.danger && tab.count > 0 }">
            {{ formatCount(tab.count) }}
          </span>
        </button>
      </div>

      <div v-if="activeTab !== 'logs' && activeTab !== 'failures'" class="usage-tabs__search">
        <q-icon name="search" size="15px" class="usage-tabs__search-icon" aria-hidden="true" />
        <input
          v-model="search"
          type="search"
          class="usage-tabs__search-input"
          autocomplete="off"
          :placeholder="t('ops.usage.tabs.searchPlaceholder')"
          :aria-label="t('ops.usage.tabs.searchPlaceholder')"
          @keydown.esc.stop="search = ''"
        />
      </div>
    </div>

    <!-- TAB 1: Models (CC Switch flagship table: Requests, Cost, Tokens, Hit Rate, Success Rate, Speed, TTFT) -->
    <div v-if="activeTab === 'models'" class="usage-table-wrap" role="tabpanel">
      <p v-if="!sortedModels.length" class="op-empty">{{ t('ops.usage.table.empty') }}</p>
      <table v-else class="usage-stat-table">
        <thead>
          <tr>
            <th class="is-left">{{ t('ops.usage.table.model') }}</th>
            <th v-for="col in metricColumns" :key="col.key" class="is-right">
              <button type="button" class="usage-th-btn" @click="toggleSort(col.key)">
                <span>{{ col.label }}</span>
                <span v-if="col.hint" class="usage-th-hint" @click.stop>
                  <q-icon name="error_outline" size="13px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="260px">
                    {{ col.hint }}
                  </q-tooltip>
                </span>
                <span v-if="sortKey === col.key" class="usage-th-arrow" aria-hidden="true">
                  {{ sortDir === 'desc' ? '↓' : '↑' }}
                </span>
              </button>
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="row in sortedModels"
            :key="`${row.provider_code}/${row.model_api_id}`"
            class="usage-stat-row"
            :class="{ 'is-filtered': isModelFiltered(row) }"
            tabindex="0"
            :title="t('ops.usage.table.clickToFilter')"
            @click="emit('filter-model', { provider: row.provider_code, model: row.model_api_id })"
            @keydown.enter="emit('filter-model', { provider: row.provider_code, model: row.model_api_id })"
          >
            <td class="is-left usage-stat-cell--name">
              <div class="usage-name-wrap">
                <span class="usage-name-primary" :title="row.model_api_id">
                  {{ row.model_display_name || row.model_api_id || t('ops.common.none') }}
                </span>
                <span v-if="row.provider_code" class="usage-provider-badge">{{ row.provider_code }}</span>
                <span v-if="isModelFiltered(row)" class="op-tag op-tag--run">{{
                  t('ops.usage.table.activeFilter')
                }}</span>
              </div>
              <span class="usage-micro-bar" aria-hidden="true">
                <i :style="{ width: `${rowSharePct(row, maxModelWeight)}%` }" />
              </span>
            </td>
            <td class="is-right op-num">{{ formatCount(row.call_count) }}</td>
            <td class="is-right op-num usage-stat-cell--cost">{{ formatMoney(row.total_cost_micro_usd) }}</td>
            <td class="is-right op-num" :title="tokenTip(row)">{{ formatTokens(row.total_tokens) }}</td>
            <td class="is-right op-num" :class="hitRateTone(row.cache_hit_rate, row.input_tokens > 0)">
              {{ formatRatePct(row.cache_hit_rate, row.input_tokens > 0) }}
            </td>
            <td class="is-right op-num" :class="successTone(row.success_rate, row.call_count > 0)">
              {{ formatRatePct(row.success_rate, row.call_count > 0) }}
            </td>
            <td class="is-right op-num usage-stat-cell--muted">{{ formatApproxSpeed(row.avg_tokens_per_second) }}</td>
            <td class="is-right op-num usage-stat-cell--muted">{{ formatApproxTtft(row.avg_ttft_ms) }}</td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- TAB 2: Providers -->
    <div v-else-if="activeTab === 'providers'" class="usage-table-wrap" role="tabpanel">
      <p v-if="!sortedProviders.length" class="op-empty">{{ t('ops.usage.table.empty') }}</p>
      <table v-else class="usage-stat-table">
        <thead>
          <tr>
            <th class="is-left">{{ t('ops.usage.table.provider') }}</th>
            <th class="is-right">{{ t('ops.usage.table.modelsCount') }}</th>
            <th v-for="col in metricColumns" :key="col.key" class="is-right">
              <button type="button" class="usage-th-btn" @click="toggleSort(col.key)">
                <span>{{ col.label }}</span>
                <span v-if="col.hint" class="usage-th-hint" @click.stop>
                  <q-icon name="error_outline" size="13px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="260px">
                    {{ col.hint }}
                  </q-tooltip>
                </span>
                <span v-if="sortKey === col.key" class="usage-th-arrow" aria-hidden="true">
                  {{ sortDir === 'desc' ? '↓' : '↑' }}
                </span>
              </button>
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="row in sortedProviders"
            :key="row.provider_code"
            class="usage-stat-row"
            :class="{ 'is-filtered': activeProvider === row.provider_code }"
            tabindex="0"
            :title="t('ops.usage.table.clickToFilter')"
            @click="emit('filter-provider', row.provider_code)"
            @keydown.enter="emit('filter-provider', row.provider_code)"
          >
            <td class="is-left usage-stat-cell--name">
              <div class="usage-name-wrap">
                <span class="usage-name-primary">{{ row.provider_code }}</span>
                <span v-if="activeProvider === row.provider_code" class="op-tag op-tag--run">
                  {{ t('ops.usage.table.activeFilter') }}
                </span>
              </div>
              <span class="usage-micro-bar" aria-hidden="true">
                <i :style="{ width: `${rowSharePct(row, maxProviderWeight)}%` }" />
              </span>
            </td>
            <td class="is-right op-num usage-stat-cell--muted">{{ formatCount(row.model_count) }}</td>
            <td class="is-right op-num">{{ formatCount(row.call_count) }}</td>
            <td class="is-right op-num usage-stat-cell--cost">{{ formatMoney(row.total_cost_micro_usd) }}</td>
            <td class="is-right op-num" :title="tokenTip(row)">{{ formatTokens(row.total_tokens) }}</td>
            <td class="is-right op-num" :class="hitRateTone(row.cache_hit_rate, row.input_tokens > 0)">
              {{ formatRatePct(row.cache_hit_rate, row.input_tokens > 0) }}
            </td>
            <td class="is-right op-num" :class="successTone(row.success_rate, row.call_count > 0)">
              {{ formatRatePct(row.success_rate, row.call_count > 0) }}
            </td>
            <td class="is-right op-num usage-stat-cell--muted">{{ formatApproxSpeed(row.avg_tokens_per_second) }}</td>
            <td class="is-right op-num usage-stat-cell--muted">{{ formatApproxTtft(row.avg_ttft_ms) }}</td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- TAB 3: Agents (aranea-agents native dimension) -->
    <div v-else-if="activeTab === 'agents'" class="usage-table-wrap" role="tabpanel">
      <p v-if="!sortedAgents.length" class="op-empty">{{ t('ops.usage.table.empty') }}</p>
      <table v-else class="usage-stat-table">
        <thead>
          <tr>
            <th class="is-left">{{ t('ops.usage.table.agent') }}</th>
            <th v-for="col in metricColumns" :key="col.key" class="is-right">
              <button type="button" class="usage-th-btn" @click="toggleSort(col.key)">
                <span>{{ col.label }}</span>
                <span v-if="col.hint" class="usage-th-hint" @click.stop>
                  <q-icon name="error_outline" size="13px" aria-hidden="true" />
                  <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="260px">
                    {{ col.hint }}
                  </q-tooltip>
                </span>
                <span v-if="sortKey === col.key" class="usage-th-arrow" aria-hidden="true">
                  {{ sortDir === 'desc' ? '↓' : '↑' }}
                </span>
              </button>
            </th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="row in sortedAgents"
            :key="`${row.agent_id}/${row.agent_key}`"
            class="usage-stat-row"
            :class="{ 'is-filtered': Boolean(row.agent_id && activeAgentId === row.agent_id) }"
            tabindex="0"
            :title="t('ops.usage.table.clickToFilter')"
            @click="row.agent_id && emit('filter-agent', row.agent_id)"
            @keydown.enter="row.agent_id && emit('filter-agent', row.agent_id)"
          >
            <td class="is-left usage-stat-cell--name">
              <div class="usage-name-wrap">
                <span class="usage-name-primary" :title="row.agent_id || row.agent_key">
                  {{ resolveAgentName(row) }}
                </span>
                <router-link
                  v-if="row.agent_id"
                  class="usage-agent-link"
                  :to="`/agents/${encodeURIComponent(row.agent_id)}/settings`"
                  :aria-label="t('ops.usage.eventDrawer.openAgent')"
                  @click.stop
                >
                  <q-icon name="open_in_new" size="13px" aria-hidden="true" />
                </router-link>
                <span v-if="row.agent_id && activeAgentId === row.agent_id" class="op-tag op-tag--run">
                  {{ t('ops.usage.table.activeFilter') }}
                </span>
              </div>
              <span class="usage-micro-bar" aria-hidden="true">
                <i :style="{ width: `${rowSharePct(row, maxAgentWeight)}%` }" />
              </span>
            </td>
            <td class="is-right op-num">{{ formatCount(row.call_count) }}</td>
            <td class="is-right op-num usage-stat-cell--cost">{{ formatMoney(row.total_cost_micro_usd) }}</td>
            <td class="is-right op-num" :title="tokenTip(row)">{{ formatTokens(row.total_tokens) }}</td>
            <td class="is-right op-num" :class="hitRateTone(row.cache_hit_rate, row.input_tokens > 0)">
              {{ formatRatePct(row.cache_hit_rate, row.input_tokens > 0) }}
            </td>
            <td class="is-right op-num" :class="successTone(row.success_rate, row.call_count > 0)">
              {{ formatRatePct(row.success_rate, row.call_count > 0) }}
            </td>
            <td class="is-right op-num usage-stat-cell--muted">{{ formatApproxSpeed(row.avg_tokens_per_second) }}</td>
            <td class="is-right op-num usage-stat-cell--muted">{{ formatApproxTtft(row.avg_ttft_ms) }}</td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- TAB 4: Request Logs (slot owned by UsageEventsPage to preserve AppRegistryTable & drawer) -->
    <div v-else-if="activeTab === 'logs'" class="usage-logs-slot" role="tabpanel">
      <slot name="logs" />
    </div>

    <!-- TAB 5: Failure Diagnosis -->
    <div v-else-if="activeTab === 'failures'" class="usage-failures-slot" role="tabpanel">
      <slot name="failures" />
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import type { ModelUsageBreakdownRow } from '../../features/usage/types';
import { formatCount, formatUsdFromMicro } from '../../features/usage/moneyFormat';
import {
  formatApproxSpeed,
  formatApproxTtft,
  formatRatePct,
  formatTokenVolume,
  type ProviderBreakdownRow,
} from '../../features/usage/usageAnalytics';

export type UsageDetailTab = 'logs' | 'providers' | 'models' | 'agents' | 'failures';
type SortKey =
  | 'call_count'
  | 'total_cost_micro_usd'
  | 'total_tokens'
  | 'cache_hit_rate'
  | 'success_rate'
  | 'avg_tokens_per_second'
  | 'avg_ttft_ms';

const props = defineProps<{
  activeTab: UsageDetailTab;
  logsCount: number;
  models: ModelUsageBreakdownRow[];
  providers: ProviderBreakdownRow[];
  agents: ModelUsageBreakdownRow[];
  failuresCount: number;
  agentNameMap: Map<string, string>;
  activeProvider?: string;
  activeModel?: string;
  activeAgentId?: string;
}>();

const emit = defineEmits<{
  'update:activeTab': [tab: UsageDetailTab];
  'filter-model': [payload: { provider: string; model: string }];
  'filter-provider': [provider: string];
  'filter-agent': [agentId: string];
}>();

const { t, locale } = useI18n();

const search = ref('');
const sortKey = ref<SortKey>('call_count');
const sortDir = ref<'asc' | 'desc'>('desc');

const formatMoney = (micro?: number) => formatUsdFromMicro(micro);
const formatTokens = (v?: number) => formatTokenVolume(v, locale.value);

const tabs = computed(() => {
  const list: Array<{ key: UsageDetailTab; label: string; count: number; danger?: boolean }> = [
    { key: 'logs', label: t('ops.usage.tabs.logs'), count: props.logsCount },
    { key: 'providers', label: t('ops.usage.tabs.providers'), count: props.providers.length },
    { key: 'models', label: t('ops.usage.tabs.models'), count: props.models.length },
    { key: 'agents', label: t('ops.usage.tabs.agents'), count: props.agents.length },
  ];
  if (props.failuresCount > 0 || props.activeTab === 'failures') {
    list.push({
      key: 'failures',
      label: t('ops.usage.tabs.failures'),
      count: props.failuresCount,
      danger: props.failuresCount > 0,
    });
  }
  return list;
});

const metricColumns = computed<Array<{ key: SortKey; label: string; hint?: string }>>(() => [
  { key: 'call_count', label: t('ops.usage.table.requests') },
  { key: 'total_cost_micro_usd', label: t('ops.usage.table.cost') },
  { key: 'total_tokens', label: t('ops.usage.table.tokens') },
  { key: 'cache_hit_rate', label: t('ops.usage.table.hitRate'), hint: t('ops.usage.table.hitRateHint') },
  { key: 'success_rate', label: t('ops.usage.table.successRate') },
  { key: 'avg_tokens_per_second', label: t('ops.usage.table.speed'), hint: t('ops.usage.table.speedHint') },
  { key: 'avg_ttft_ms', label: t('ops.usage.table.ttft'), hint: t('ops.usage.table.ttftHint') },
]);

function toggleSort(key: SortKey) {
  if (sortKey.value === key) {
    sortDir.value = sortDir.value === 'desc' ? 'asc' : 'desc';
  } else {
    sortKey.value = key;
    sortDir.value = 'desc';
  }
}

type SortableMetrics = {
  call_count: number;
  total_cost_micro_usd: number;
  total_tokens: number;
  cache_hit_rate?: number;
  success_rate: number;
  avg_tokens_per_second: number;
  avg_ttft_ms?: number;
};

function sortRows<T extends SortableMetrics>(rows: T[]): T[] {
  const key = sortKey.value;
  const dir = sortDir.value === 'asc' ? 1 : -1;
  return [...rows].sort((a, b) => {
    const diff = (a[key] ?? 0) - (b[key] ?? 0);
    if (diff !== 0) return diff * dir;
    return b.total_cost_micro_usd - a.total_cost_micro_usd || b.call_count - a.call_count;
  });
}

function resolveAgentName(row: ModelUsageBreakdownRow): string {
  return props.agentNameMap.get(row.agent_id) || row.agent_key || row.agent_id || t('ops.common.none');
}

const sortedModels = computed(() => {
  const q = search.value.trim().toLowerCase();
  const filtered = q
    ? props.models.filter(
        (r) =>
          (r.model_display_name || '').toLowerCase().includes(q) ||
          (r.model_api_id || '').toLowerCase().includes(q) ||
          (r.provider_code || '').toLowerCase().includes(q),
      )
    : props.models;
  return sortRows(filtered);
});

const sortedProviders = computed(() => {
  const q = search.value.trim().toLowerCase();
  const filtered = q ? props.providers.filter((r) => r.provider_code.toLowerCase().includes(q)) : props.providers;
  return sortRows(filtered);
});

const sortedAgents = computed(() => {
  const q = search.value.trim().toLowerCase();
  const filtered = q
    ? props.agents.filter(
        (r) =>
          resolveAgentName(r).toLowerCase().includes(q) ||
          (r.agent_key || '').toLowerCase().includes(q) ||
          (r.agent_id || '').toLowerCase().includes(q),
      )
    : props.agents;
  return sortRows(filtered);
});

function rowWeight(row: { total_cost_micro_usd: number; call_count: number }, useCost: boolean): number {
  return useCost ? row.total_cost_micro_usd : row.call_count;
}

const maxModelWeight = computed(() => {
  const useCost = sortedModels.value.some((r) => r.total_cost_micro_usd > 0);
  return { useCost, max: Math.max(1, ...sortedModels.value.map((r) => rowWeight(r, useCost))) };
});

const maxProviderWeight = computed(() => {
  const useCost = sortedProviders.value.some((r) => r.total_cost_micro_usd > 0);
  return { useCost, max: Math.max(1, ...sortedProviders.value.map((r) => rowWeight(r, useCost))) };
});

const maxAgentWeight = computed(() => {
  const useCost = sortedAgents.value.some((r) => r.total_cost_micro_usd > 0);
  return { useCost, max: Math.max(1, ...sortedAgents.value.map((r) => rowWeight(r, useCost))) };
});

function rowSharePct(
  row: { total_cost_micro_usd: number; call_count: number },
  scale: { useCost: boolean; max: number },
): number {
  return Math.max(2, Math.round((rowWeight(row, scale.useCost) / scale.max) * 100));
}

function isModelFiltered(row: ModelUsageBreakdownRow): boolean {
  return Boolean(
    props.activeModel &&
    props.activeModel === row.model_api_id &&
    (!props.activeProvider || props.activeProvider === row.provider_code),
  );
}

function tokenTip(row: { input_tokens: number; output_tokens: number; cached_input_tokens?: number }): string {
  return `${t('ops.usage.eventDrawer.inputTokens')}: ${formatCount(row.input_tokens)} · ${t('ops.usage.eventDrawer.outputTokens')}: ${formatCount(row.output_tokens)} · ${t('ops.usage.eventDrawer.cachedTokens')}: ${formatCount(row.cached_input_tokens ?? 0)}`;
}

function hitRateTone(rate: number | undefined, hasData: boolean): string {
  if (!hasData || rate == null) return 'usage-stat-cell--muted';
  if (rate >= 0.6) return 'usage-tone--ok';
  if (rate >= 0.2) return 'usage-tone--accent';
  return 'usage-stat-cell--muted';
}

function successTone(rate: number, hasData: boolean): string {
  if (!hasData) return 'usage-stat-cell--muted';
  if (rate >= 0.98) return 'usage-tone--ok';
  if (rate >= 0.9) return 'usage-tone--watch';
  return 'usage-tone--danger';
}
</script>

<style lang="scss" scoped>
.usage-tabs-panel {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-3);
}

.usage-tabs__bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
  min-height: 36px;
  padding-bottom: var(--nt-space-2);
  border-bottom: 1px solid var(--nt-border-1);
}

.usage-tabs__list {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-1);
}

.usage-tabs__tab {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  height: 30px;
  padding: 0 var(--nt-space-3);
  border: 1px solid transparent;
  border-radius: var(--nt-radius-s);
  background: transparent;
  color: var(--nt-text-2);
  font-size: var(--nt-fs-panel);
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition:
    background var(--nt-transition),
    color var(--nt-transition),
    border-color var(--nt-transition);

  &:hover {
    background: var(--nt-tile-hover, var(--nt-accent-soft));
    color: var(--nt-text-0);
  }

  &.is-active {
    border-color: var(--nt-tab-active-border, var(--nt-accent-border));
    background: var(--nt-tab-active-bg, var(--nt-accent-soft));
    color: var(--nt-text-0);
    font-weight: 600;
  }

  &.is-danger:not(.is-active) {
    color: var(--nt-danger);
  }

  &:focus-visible {
    outline: var(--focus-ring);
    outline-offset: 2px;
  }
}

.usage-tabs__count {
  padding: 0 6px;
  border-radius: var(--nt-radius-pill);
  background: var(--nt-tile-bg, var(--nt-data-raised));
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
  line-height: 18px;

  &.is-danger {
    background: color-mix(in srgb, var(--nt-danger) 18%, transparent);
    color: var(--nt-danger);
  }
}

.usage-tabs__search {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  height: 30px;
  padding: 0 var(--nt-space-2);
  border: 1px solid var(--nt-field-border, var(--nt-border-1));
  border-radius: var(--nt-radius-s);
  background: var(--nt-field-bg, var(--nt-data-inset));
}

.usage-tabs__search-icon {
  color: var(--nt-text-3);
}

.usage-tabs__search-input {
  width: 180px;
  border: 0;
  background: transparent;
  color: var(--nt-text-0);
  font-size: var(--nt-fs-caption);
  outline: none;

  &::placeholder {
    color: var(--nt-text-3);
  }
}

.usage-table-wrap {
  width: 100%;
  overflow-x: auto;
}

.usage-stat-table {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--nt-fs-caption);

  thead th {
    padding: var(--nt-space-2) var(--nt-space-3);
    border-bottom: 1px solid var(--nt-border-1);
    color: var(--nt-text-2);
    font-weight: 600;
    white-space: nowrap;
  }

  tbody td {
    padding: var(--nt-space-2) var(--nt-space-3);
    border-bottom: 1px solid var(--nt-border-0);
    color: var(--nt-text-1);
    white-space: nowrap;
  }

  .is-left {
    text-align: left;
  }

  .is-right {
    text-align: right;
  }
}

.usage-th-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 0;
  border: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  cursor: pointer;

  &:hover {
    color: var(--nt-accent);
  }

  &:focus-visible {
    outline: var(--focus-ring);
    outline-offset: 2px;
  }
}

.usage-th-hint {
  display: inline-flex;
  align-items: center;
  color: var(--nt-text-3);
}

.usage-th-arrow {
  color: var(--nt-accent);
  font-size: var(--nt-fs-micro);
}

.usage-stat-row {
  cursor: pointer;
  transition: background var(--nt-transition);

  &:hover {
    background: var(--nt-tile-hover, var(--nt-accent-soft));
  }

  &.is-filtered {
    background: var(--nt-accent-soft);
  }

  &:focus-visible {
    outline: var(--focus-ring);
    outline-offset: -2px;
  }
}

.usage-stat-cell--name {
  min-width: 220px;
  max-width: 340px;
}

.usage-name-wrap {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  min-width: 0;
}

.usage-name-primary {
  overflow: hidden;
  color: var(--nt-text-0);
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.usage-provider-badge {
  flex: 0 0 auto;
  padding: 0 6px;
  border: 1px solid var(--nt-border-1);
  border-radius: var(--nt-radius-s);
  background: var(--nt-tile-bg, var(--nt-data-raised));
  color: var(--nt-text-3);
  font-family: var(--nt-font-mono);
  font-size: var(--nt-fs-micro);
  line-height: 18px;
}

.usage-agent-link {
  display: inline-flex;
  align-items: center;
  color: var(--nt-text-3);
  text-decoration: none;

  &:hover {
    color: var(--nt-accent);
  }
}

.usage-micro-bar {
  display: block;
  height: 3px;
  margin-top: 5px;
  overflow: hidden;
  border-radius: var(--nt-radius-pill);
  background: var(--nt-border-0);

  > i {
    display: block;
    height: 100%;
    border-radius: inherit;
    background: color-mix(in srgb, var(--nt-accent) 76%, transparent);
  }
}

.usage-stat-cell--cost {
  color: var(--nt-text-0);
  font-weight: 600;
}

.usage-stat-cell--muted {
  color: var(--nt-text-3);
}

.usage-tone--ok {
  color: var(--nt-success);
}

.usage-tone--accent {
  color: var(--nt-accent);
}

.usage-tone--watch {
  color: var(--nt-warn);
}

.usage-tone--danger {
  color: var(--nt-danger);
}
</style>

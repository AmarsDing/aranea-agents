<template>
  <AppRegistryTable
    :shell="shell"
    table-class="provider-models-data-table"
    :rows="rows"
    :columns="PROVIDER_MODEL_TABLE_COLUMNS"
    row-key="id"
    :loading="loading"
    hide-pagination
    :pagination="{ rowsPerPage: 0 }"
    column-persist-key="provider-models-table"
    @row-click="onTableRowClick"
  >
    <!-- 定制模型卡片：信息分层清晰、去重复标签与嵌套框、密钥单行内联 -->
    <template #item="item">
      <div class="app-registry-card-wrap">
        <article
          class="pm-card"
          :class="{
            'pm-card--selected': selectedId === item.row.id,
            'pm-card--disabled': !item.row.enabled,
          }"
          tabindex="0"
          @click="$emit('rowClick', $event, item.row)"
          @keydown.enter.prevent="$emit('rowClick', $event, item.row)"
          @keydown.space.prevent="$emit('rowClick', $event, item.row)"
        >
          <header class="pm-card__head">
            <div class="pm-card__logo-seat">
              <ProviderLogo :provider-id="item.row.provider || ''" size="28px" :fetch-svg="fetchProviderLogoSvg" />
            </div>
            <div class="pm-card__titles">
              <div class="pm-card__name-row">
                <i
                  class="pm-card__dot"
                  :class="item.row.enabled ? 'pm-card__dot--on' : 'pm-card__dot--off'"
                  aria-hidden="true"
                />
                <h3 class="pm-card__name" :title="modelDisplayName(item.row)">
                  {{ modelDisplayName(item.row) }}
                </h3>
              </div>
              <div class="pm-card__sub">
                <span class="pm-card__provider">{{ rowProviderDisplayName(item.row) }}</span>
                <span v-if="item.row.model" class="pm-card__model-id cx-num" translate="no">
                  {{ item.row.model }}
                </span>
              </div>
            </div>
            <div class="pm-card__head-actions" @click.stop @keydown.stop>
              <q-toggle
                :model-value="item.row.enabled"
                color="primary"
                dense
                :disable="saving"
                :aria-label="t('connect.models.toggleEnableAria')"
                @update:model-value="$emit('toggleEnabled', item.row, Boolean($event))"
              />
            </div>
          </header>

          <div class="pm-card__tags">
            <span class="pm-card__chip" :class="{ 'pm-card__chip--accent': isLocalChannelModel(item.row) }">
              {{ isLocalChannelModel(item.row) ? t('connect.models.facts.local') : t('connect.models.facts.cloud') }}
            </span>
            <span v-if="rowConfig(item.row).provider_type" class="pm-card__chip cx-num" translate="no">
              {{ rowConfig(item.row).provider_type }}
            </span>
            <span v-if="haChipLabel(rowConfig(item.row))" class="pm-card__chip pm-card__chip--accent">
              {{ haChipLabel(rowConfig(item.row)) }}
            </span>
            <span v-for="chip in visibleCapabilityChips(item.row)" :key="chip.key" class="pm-card__chip">
              {{ chip.label }}
            </span>
            <span v-if="hiddenCapabilityChips(item.row).length" class="pm-card__chip" tabindex="0">
              +{{ hiddenCapabilityChips(item.row).length }}
              <q-tooltip>{{ hiddenCapabilityChipLabels(item.row) }}</q-tooltip>
            </span>
            <span v-if="rowPricingNotConfigured(item.row)" class="pm-card__chip pm-card__chip--warn">
              {{ t('resourceManager.connect.specPricingMissing') }}
              <q-tooltip>{{ t('connect.models.facts.pricingMissing') }}</q-tooltip>
            </span>
          </div>

          <div class="pm-card__metrics">
            <div class="pm-card__metric">
              <span class="pm-card__metric-k">{{ t('connect.models.facts.context') }}</span>
              <strong class="pm-card__metric-v cx-num">
                {{ formatContextWindow(rowConfig(item.row).context_window_k) }}
              </strong>
            </div>
            <div class="pm-card__metric">
              <span class="pm-card__metric-k">{{ t('connect.models.facts.calls30d') }}</span>
              <strong class="pm-card__metric-v cx-num">
                {{ formatCount(rowConfig(item.row).usage_call_count_30d) }}
              </strong>
            </div>
            <div class="pm-card__metric">
              <span class="pm-card__metric-k">{{ t('connect.models.facts.cost30d') }}</span>
              <strong class="pm-card__metric-v cx-num">
                {{ formatMicroUsd(rowConfig(item.row).usage_cost_micro_usd_30d) }}
              </strong>
            </div>
            <div v-if="rowHotnessScore(item.row) !== null" class="pm-card__heat-track" aria-hidden="true">
              <div
                class="pm-card__heat-fill"
                :class="`pm-card__heat-fill--${rowHotnessTone(item.row)}`"
                :style="{ width: `${rowHotnessScore(item.row) ?? 0}%` }"
              />
            </div>
            <q-tooltip>
              {{
                t('connect.models.cardUsageTooltip', {
                  calls: formatCount(rowConfig(item.row).usage_call_count_30d),
                  tokens: formatCount(rowConfig(item.row).usage_total_tokens_30d),
                  cost: formatMicroUsd(rowConfig(item.row).usage_cost_micro_usd_30d),
                  rate: formatPercent(rowConfig(item.row).success_rate_30d),
                })
              }}
            </q-tooltip>
          </div>

          <footer class="pm-card__foot" @click.stop @keydown.stop>
            <div class="pm-card__secret">
              <template v-if="providerHasApiKey(rowConfig(item.row))">
                <i class="pm-card__dot pm-card__dot--on" aria-hidden="true" />
                <span class="pm-card__secret-text cx-num">
                  {{
                    listKeyState(item.row.id).visible
                      ? listSecretDisplay(true, listKeyState(item.row.id).value)
                      : t('connect.models.facts.keySet')
                  }}
                </span>
                <q-btn
                  flat
                  dense
                  round
                  size="xs"
                  class="pm-card__eye-btn pwd-vis-toggle"
                  :icon="listKeyState(item.row.id).visible ? 'visibility_off' : 'visibility'"
                  :loading="listKeyState(item.row.id).revealing"
                  :aria-label="
                    listKeyState(item.row.id).visible
                      ? t('resourceManager.connect.hideApiKey')
                      : t('resourceManager.connect.showApiKey')
                  "
                  @click.stop="$emit('toggleRevealKey', item.row)"
                >
                  <q-tooltip>
                    {{
                      listKeyState(item.row.id).visible
                        ? t('resourceManager.connect.hideApiKey')
                        : t('resourceManager.connect.showApiKey')
                    }}
                  </q-tooltip>
                </q-btn>
              </template>
              <template v-else>
                <i class="pm-card__dot pm-card__dot--warn" aria-hidden="true" />
                <span class="pm-card__secret-warn">{{ t('connect.models.facts.keyMissing') }}</span>
              </template>
            </div>

            <div class="pm-card__foot-right">
              <span
                v-if="usedBy"
                class="app-stat-chip"
                :class="{ 'is-active': (usedBy(item.row) ?? 0) > 0 }"
                :aria-label="usedByLabel(item.row)"
              >
                <q-icon name="smart_toy" size="13px" aria-hidden="true" />
                <span class="cx-num">{{ usedByCountDisplay(item.row) }}</span>
                <q-tooltip>{{ usedByLabel(item.row) }}</q-tooltip>
              </span>
              <q-btn
                flat
                dense
                round
                size="sm"
                icon="more_horiz"
                class="pm-card__more-btn"
                :aria-label="t('connect.common.more')"
              >
                <q-tooltip>{{ t('connect.common.more') }}</q-tooltip>
                <q-menu anchor="bottom right" self="top right">
                  <q-list dense>
                    <q-item v-close-popup clickable @click="$emit('edit', item.row)">
                      <q-item-section>{{ t('connect.common.edit') }}</q-item-section>
                    </q-item>
                    <q-item v-close-popup clickable @click="$emit('trend', item.row)">
                      <q-item-section>{{ t('connect.models.trend') }}</q-item-section>
                    </q-item>
                    <q-item v-close-popup clickable @click="$emit('delete', item.row)">
                      <q-item-section class="text-negative">{{ t('connect.common.remove') }}</q-item-section>
                    </q-item>
                  </q-list>
                </q-menu>
              </q-btn>
            </div>
          </footer>
        </article>
      </div>
    </template>

    <template #body-cell-model="props">
      <q-td :props="props">
        <div class="row items-center no-wrap q-gutter-sm min-width-0">
          <ProviderLogo :provider-id="props.row.provider || ''" size="32px" :fetch-svg="fetchProviderLogoSvg" />
          <div class="provider-identity min-width-0">
            <div class="provider-identity__title">
              <span class="status-dot" :class="{ 'status-dot--off': !props.row.enabled }" />
              <span class="provider-title ellipsis">{{ rowProviderDisplayName(props.row) }}</span>
              <span class="model-name ellipsis">{{ modelDisplayName(props.row) }}</span>
            </div>
            <div class="provider-tags">
              <span class="provider-tag provider-tag--provider">{{ props.row.provider || '未设置' }}</span>
              <span v-if="rowConfig(props.row).provider_type" class="provider-tag provider-tag--type">
                {{ rowConfig(props.row).provider_type }}
              </span>
              <span v-if="showVariantChip(rowConfig(props.row))" class="provider-tag provider-tag--variant">
                {{ rowConfig(props.row).variant }}
              </span>
              <span
                v-if="haChipLabel(rowConfig(props.row))"
                class="provider-tag"
                :class="haTagClass(rowConfig(props.row))"
              >
                {{ haChipLabel(rowConfig(props.row)) }}
              </span>
              <span
                v-for="category in providerCategories(rowConfig(props.row))"
                :key="category.value"
                class="provider-tag provider-tag--category"
              >
                {{ category.label }}
                <q-tooltip>{{ category.tooltip }}</q-tooltip>
              </span>
              <span
                v-for="chip in visibleCapabilityChips(props.row)"
                :key="chip.key"
                class="provider-tag provider-tag--capability"
              >
                {{ chip.label }}
              </span>
              <span
                v-if="hiddenCapabilityChips(props.row).length"
                class="provider-tag provider-tag--capability provider-tag--more"
                tabindex="0"
              >
                +{{ hiddenCapabilityChips(props.row).length }}
                <q-tooltip>{{ hiddenCapabilityChipLabels(props.row) }}</q-tooltip>
              </span>
              <q-icon
                v-if="rowPricingNotConfigured(props.row)"
                name="price_check"
                size="16px"
                color="warning"
                class="provider-pricing-warn"
              >
                <q-tooltip>{{ t('connect.models.facts.pricingMissing') }}</q-tooltip>
              </q-icon>
              <span
                v-if="usedBy"
                class="provider-tag"
                :class="{ 'provider-tag--category': (usedBy(props.row) ?? 0) > 0 }"
              >
                {{ usedByLabel(props.row) }}
              </span>
            </div>
          </div>
        </div>
      </q-td>
    </template>

    <template #body-cell-size="props">
      <q-td :props="props">
        <span class="stat-value">{{ rowConfig(props.row).model_size_label || '—' }}</span>
      </q-td>
    </template>

    <template #body-cell-ctx="props">
      <q-td :props="props">
        <span class="stat-value">{{ formatContextWindow(rowConfig(props.row).context_window_k) }}</span>
      </q-td>
    </template>

    <template #body-cell-tps="props">
      <q-td :props="props">
        <span class="stat-value">{{ formatTps(rowConfig(props.row).tokens_per_second) }}</span>
      </q-td>
    </template>

    <template #body-cell-channel="props">
      <q-td :props="props">
        <span v-if="isLocalChannelModel(props.row)" class="provider-tag provider-tag--category">
          {{ t('connect.models.facts.local') }}
        </span>
        <span v-else class="provider-tag">{{ t('connect.models.facts.cloud') }}</span>
      </q-td>
    </template>

    <template #body-cell-usage="props">
      <q-td :props="props">
        <div class="provider-usage">
          <div class="usage-line">
            <span class="usage-badge" :class="`usage-badge--${rowHotnessTone(props.row)}`">
              {{ rowHotnessLabel(props.row)
              }}<template v-if="rowHotnessScore(props.row) !== null"> {{ rowHotnessScore(props.row) }}</template>
            </span>
            <div class="usage-bar-wrap">
              <div
                class="usage-bar-fill"
                :style="{ width: `${rowHotnessScore(props.row) ?? 0}%` }"
                :class="`usage-bar-fill--${rowHotnessTone(props.row)}`"
              />
            </div>
            <q-tooltip>
              {{
                t('connect.models.cardUsageTooltip', {
                  calls: formatCount(rowConfig(props.row).usage_call_count_30d),
                  tokens: formatCount(rowConfig(props.row).usage_total_tokens_30d),
                  cost: formatMicroUsd(rowConfig(props.row).usage_cost_micro_usd_30d),
                  rate: formatPercent(rowConfig(props.row).success_rate_30d),
                })
              }}
            </q-tooltip>
          </div>
          <span class="usage-meta">
            {{ formatCount(rowConfig(props.row).usage_call_count_30d) }} ·
            {{ formatMicroUsd(rowConfig(props.row).usage_cost_micro_usd_30d) }}
          </span>
        </div>
      </q-td>
    </template>

    <template #body-cell-secret="props">
      <q-td :props="props">
        <div class="provider-secret">
          <template v-if="providerHasApiKey(rowConfig(props.row))">
            <span
              class="provider-secret-value"
              :class="{ 'provider-secret-value--masked': !listKeyState(props.row.id).visible }"
            >
              {{ listSecretDisplay(listKeyState(props.row.id).visible, listKeyState(props.row.id).value) }}
            </span>
            <q-btn
              flat
              dense
              round
              size="xs"
              class="provider-secret-toggle pwd-vis-toggle"
              :icon="listKeyState(props.row.id).visible ? 'visibility_off' : 'visibility'"
              :loading="listKeyState(props.row.id).revealing"
              :aria-label="
                listKeyState(props.row.id).visible
                  ? t('resourceManager.connect.hideApiKey')
                  : t('resourceManager.connect.showApiKey')
              "
              @click.stop="$emit('toggleRevealKey', props.row)"
            />
          </template>
          <span v-else class="provider-tag provider-tag--warn">{{ t('connect.models.facts.keyMissing') }}</span>
        </div>
      </q-td>
    </template>

    <template #body-cell-actions="props">
      <q-td :props="props">
        <div class="provider-actions app-registry-cell-actions" @click.stop>
          <q-toggle
            :model-value="props.row.enabled"
            color="primary"
            dense
            :disable="saving"
            :aria-label="t('connect.models.toggleEnableAria')"
            @update:model-value="$emit('toggleEnabled', props.row, Boolean($event))"
          />
          <q-btn
            flat
            dense
            round
            size="sm"
            icon="more_horiz"
            class="provider-action-btn"
            :aria-label="t('connect.common.more')"
          >
            <q-menu anchor="bottom right" self="top right">
              <q-list dense>
                <q-item v-close-popup clickable @click="$emit('edit', props.row)">
                  <q-item-section>{{ t('connect.common.edit') }}</q-item-section>
                </q-item>
                <q-item v-close-popup clickable @click="$emit('trend', props.row)">
                  <q-item-section>{{ t('connect.models.trend') }}</q-item-section>
                </q-item>
                <q-item v-close-popup clickable @click="$emit('delete', props.row)">
                  <q-item-section class="text-negative">{{ t('connect.common.remove') }}</q-item-section>
                </q-item>
              </q-list>
            </q-menu>
          </q-btn>
        </div>
      </q-td>
    </template>
  </AppRegistryTable>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n';
import AppRegistryTable from '../layout/AppRegistryTable.vue';
import ProviderLogo from './ProviderLogo.vue';
import type { PlatformResource } from '../../features/platform/types';
import {
  PROVIDER_MODEL_TABLE_COLUMNS,
  formatContextWindow,
  formatCount,
  formatMicroUsd,
  formatPercent,
  formatTps,
  getProviderConfig,
  haChipLabel,
  haTagClass,
  hotnessLabel,
  hotnessScore,
  hotnessTone,
  isLocalChannelModel,
  listSecretDisplay,
  modelDisplayName,
  providerCapabilityChips,
  providerCategories,
  providerDisplayName,
  providerHasApiKey,
  rowPricingNotConfigured,
  showVariantChip,
} from './providerModelUi';

type ListKeyEntry = { visible: boolean; revealing: boolean; value: string };

const props = withDefaults(
  defineProps<{
    rows: PlatformResource[];
    loading: boolean;
    saving?: boolean;
    shell?: boolean;
    selectedId?: string;
    listKeyState: (id: string) => ListKeyEntry;
    fetchProviderLogoSvg: (id: string) => Promise<string>;
    usedBy?: (row: PlatformResource) => number | null;
  }>(),
  {
    saving: false,
    shell: false,
    selectedId: '',
  },
);

const emit = defineEmits<{
  rowClick: [event: Event, row: PlatformResource];
  toggleEnabled: [row: PlatformResource, enabled: boolean];
  toggleRevealKey: [row: PlatformResource];
  trend: [row: PlatformResource];
  edit: [row: PlatformResource];
  delete: [row: PlatformResource];
}>();

function onTableRowClick(event: Event, row: PlatformResource) {
  emit('rowClick', event, row);
}

const { t } = useI18n();

function usedByLabel(row: PlatformResource): string {
  const n = props.usedBy?.(row) ?? null;
  if (n === null) return t('connect.models.usedByUnknown');
  return n > 0 ? t('connect.models.usedBy', { count: n }) : t('connect.models.usedByNone');
}

function usedByCountDisplay(row: PlatformResource): string {
  const n = props.usedBy?.(row) ?? null;
  return n === null ? '—' : String(n);
}

function rowConfig(row: PlatformResource) {
  return getProviderConfig(row);
}

function rowProviderDisplayName(row: PlatformResource) {
  return providerDisplayName(row, rowConfig(row));
}

function rowHotnessScore(row: PlatformResource) {
  return hotnessScore(rowConfig(row));
}

function rowHotnessLabel(row: PlatformResource) {
  return hotnessLabel(rowHotnessScore(row));
}

function rowHotnessTone(row: PlatformResource) {
  return hotnessTone(rowHotnessScore(row));
}

const CAPABILITY_CHIP_VISIBLE_COUNT = 2;

function visibleCapabilityChips(row: PlatformResource) {
  return providerCapabilityChips(rowConfig(row)).slice(0, CAPABILITY_CHIP_VISIBLE_COUNT);
}

function hiddenCapabilityChips(row: PlatformResource) {
  return providerCapabilityChips(rowConfig(row)).slice(CAPABILITY_CHIP_VISIBLE_COUNT);
}

function hiddenCapabilityChipLabels(row: PlatformResource) {
  return hiddenCapabilityChips(row)
    .map((chip) => chip.label)
    .join('、');
}
</script>

<style scoped>
.pm-card {
  display: flex;
  flex-direction: column;
  gap: var(--nt-space-3);
  height: 100%;
  padding: var(--nt-space-3) var(--nt-space-4);
  border-radius: var(--nt-radius-l);
  background: var(--nt-glass-panel);
  border: 1px solid var(--nt-border-1);
  cursor: pointer;
  transition:
    border-color var(--nt-transition),
    background-color var(--nt-transition),
    transform var(--nt-transition);
}

.pm-card:hover {
  border-color: var(--nt-border-2);
  background: var(--nt-bg-2);
}

.pm-card:focus-visible {
  outline: 2px solid var(--nt-warn);
  outline-offset: 2px;
}

.pm-card--selected {
  border-color: var(--nt-accent-border);
  background: color-mix(in srgb, var(--nt-accent) 7%, var(--nt-bg-1));
}

.pm-card--disabled {
  opacity: 72%;
}

.pm-card__head {
  display: flex;
  align-items: flex-start;
  gap: var(--nt-space-3);
}

.pm-card__logo-seat {
  display: inline-flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
}

.pm-card__titles {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  gap: calc(var(--nt-space-1) / 2);
  min-width: 0;
}

.pm-card__name-row {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  min-width: 0;
}

.pm-card__dot {
  flex: none;
  width: 7px;
  height: 7px;
  border-radius: var(--nt-radius-pill);
}

.pm-card__dot--on {
  background: var(--nt-success);
}

.pm-card__dot--off {
  background: var(--nt-text-3);
}

.pm-card__dot--warn {
  background: var(--nt-warn);
}

.pm-card__name {
  margin: 0;
  color: var(--nt-text-0);
  font-size: var(--nt-fs-body);
  font-weight: 600;
  line-height: 1.3;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pm-card__sub {
  display: flex;
  align-items: center;
  gap: var(--nt-space-2);
  min-width: 0;
  font-size: var(--nt-fs-caption);
}

.pm-card__provider {
  flex: none;
  color: var(--nt-text-2);
  font-weight: 500;
}

.pm-card__model-id {
  min-width: 0;
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pm-card__head-actions {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: var(--nt-space-1);
}

.pm-card__more-btn {
  color: var(--nt-text-2);
}

.pm-card__tags {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--nt-space-1);
}

.pm-card__chip {
  display: inline-flex;
  align-items: center;
  padding: calc(var(--nt-space-1) / 2) var(--nt-space-2);
  border-radius: var(--nt-radius-pill);
  background: var(--nt-tile-bg);
  border: 1px solid var(--nt-border-0);
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
  line-height: 1.3;
  white-space: nowrap;
}

.pm-card__chip--accent {
  background: var(--nt-accent-soft);
  border-color: color-mix(in srgb, var(--nt-accent) 30%, transparent);
  color: var(--nt-accent);
}

.pm-card__chip--warn {
  background: color-mix(in srgb, var(--nt-warn) 12%, transparent);
  border-color: color-mix(in srgb, var(--nt-warn) 36%, transparent);
  color: var(--nt-warn);
}

.pm-card__metrics {
  position: relative;
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--nt-space-2);
  padding: var(--nt-space-2) var(--nt-space-3);
  border-radius: var(--nt-radius-m);
  background: var(--nt-tile-bg);
  overflow: hidden;
}

.pm-card__metric {
  display: flex;
  flex-direction: column;
  gap: calc(var(--nt-space-1) / 2);
  min-width: 0;
}

.pm-card__metric-k {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-micro);
  white-space: nowrap;
}

.pm-card__metric-v {
  color: var(--nt-text-0);
  font-size: var(--nt-fs-body);
  font-weight: 600;
  line-height: 1.25;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pm-card__heat-track {
  position: absolute;
  right: 0;
  bottom: 0;
  left: 0;
  height: 2px;
  background: var(--nt-border-0);
}

.pm-card__heat-fill {
  height: 100%;
  background: var(--nt-accent);
}

.pm-card__heat-fill--hot {
  background: var(--nt-success);
}

.pm-card__heat-fill--warm {
  background: var(--nt-accent);
}

.pm-card__heat-fill--cold {
  background: var(--nt-text-3);
}

.pm-card__foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-2);
  margin-top: auto;
  padding-top: var(--nt-space-2);
  border-top: 1px solid var(--nt-border-0);
}

.pm-card__secret {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  min-width: 0;
}

.pm-card__secret-text {
  color: var(--nt-text-2);
  font-size: var(--nt-fs-micro);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 150px;
}

.pm-card__secret-warn {
  color: var(--nt-warn);
  font-size: var(--nt-fs-micro);
  font-weight: 500;
}

.pm-card__eye-btn {
  color: var(--nt-text-2);
}

.pm-card__foot-right {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: var(--nt-space-1);
}
</style>

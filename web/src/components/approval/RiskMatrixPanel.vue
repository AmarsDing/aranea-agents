<template>
  <section class="risk-matrix" :aria-label="t('shell.approvalMatrix.ariaLabel')">
    <header class="risk-matrix__bar">
      <div class="risk-matrix__filters">
        <q-input
          v-model="keyword"
          dense
          outlined
          clearable
          class="risk-matrix__search"
          :placeholder="t('shell.approvalMatrix.searchPlaceholder')"
          :aria-label="t('shell.approvalMatrix.searchPlaceholder')"
        >
          <template #prepend>
            <q-icon name="search" size="16px" aria-hidden="true" />
          </template>
        </q-input>

        <div class="risk-matrix__pills" role="group" :aria-label="t('approvalsPage.colRisk')">
          <button
            v-for="pill in riskFilterOptions"
            :key="pill.value"
            type="button"
            class="risk-matrix__pill"
            :class="{ 'is-active': riskFilter === pill.value }"
            :data-risk="pill.value || 'all'"
            @click="riskFilter = pill.value"
          >
            <i v-if="pill.value" class="risk-matrix__dot" :data-risk="pill.value" aria-hidden="true" />
            <span>{{ pill.label }}</span>
            <span class="risk-matrix__pill-num mono">{{ pill.count }}</span>
          </button>
        </div>

        <button type="button" class="app-hint-btn" :aria-label="t('shell.approvalMatrix.hintLabel')">
          <q-icon name="error_outline" size="15px" aria-hidden="true" />
          <q-tooltip max-width="340px">{{ t('approvalsPage.matrixHint') }}</q-tooltip>
        </button>
      </div>

      <div class="risk-matrix__actions">
        <div class="risk-matrix__stats">
          <span class="app-stat-chip mono">{{ t('shell.approvalMatrix.statTotal', { n: rows.length }) }}</span>
          <span class="app-stat-chip risk-matrix__stat--auto mono">
            {{ t('shell.approvalMatrix.statAuto', { n: autoCount }) }}
          </span>
          <span class="app-stat-chip risk-matrix__stat--manual mono">
            {{ t('shell.approvalMatrix.statManual', { n: manualCount }) }}
          </span>
        </div>

        <span v-if="dirty" class="risk-matrix__dirty-chip">
          <i class="risk-matrix__dirty-dot" aria-hidden="true" />
          {{ t('shell.approvalMatrix.unsaved') }}
        </span>

        <q-btn
          v-if="dirty"
          flat
          dense
          no-caps
          icon="undo"
          :label="t('shell.approvalMatrix.discard')"
          :disable="saving || loading"
          @click="emit('retry')"
        />

        <q-btn
          flat
          dense
          no-caps
          icon="add"
          :label="t('approvalsPage.btnAddRow')"
          :disable="saving"
          @click="onAddRow"
        />

        <q-btn
          unelevated
          dense
          color="primary"
          no-caps
          icon="save"
          :label="t('approvalsPage.btnSaveMatrix')"
          :disable="!dirty"
          :loading="saving"
          @click="emit('save')"
        />
      </div>
    </header>

    <AppStatePanel
      v-if="error"
      variant="error"
      :description="error"
      :action-label="t('approvalsPage.retry')"
      action-icon="refresh"
      @action="emit('retry')"
    />
    <AppStatePanel v-else-if="loading && rows.length === 0" variant="loading" :rows="4" />
    <AppStatePanel
      v-else-if="rows.length === 0"
      variant="empty"
      icon="tune"
      :title="t('approvalsPage.matrixEmpty')"
      :action-label="t('approvalsPage.btnAddRow')"
      action-icon="add"
      @action="onAddRow"
    />
    <AppStatePanel
      v-else-if="filteredRows.length === 0"
      variant="empty"
      dense
      icon="filter_alt_off"
      :title="t('shell.approvalMatrix.filteredEmpty')"
      :action-label="t('shell.approvalMatrix.clearFilter')"
      @action="clearFilters"
    />

    <div v-else class="risk-matrix__table-shell">
      <q-table
        :rows="filteredRows"
        :columns="matrixColumns"
        row-key="originalIndex"
        flat
        dense
        :loading="loading"
        :pagination="{ rowsPerPage: 0 }"
        hide-pagination
        class="risk-matrix__table"
      >
        <template #body-cell-matcher_key="cellProps">
          <q-td :props="cellProps" class="risk-matrix__cell risk-matrix__cell--matcher">
            <q-input
              v-model="cellProps.row.row.matcher_key"
              dense
              borderless
              translate="no"
              class="risk-matrix__input risk-matrix__input--matcher mono"
              :class="{ 'is-empty': !cellProps.row.row.matcher_key.trim() }"
              :placeholder="t('shell.approvalMatrix.matcherPlaceholder')"
              @update:model-value="emit('dirty')"
            >
              <template v-if="!cellProps.row.row.matcher_key.trim()" #append>
                <q-icon name="priority_high" size="14px" class="risk-matrix__warn-icon" aria-hidden="true">
                  <q-tooltip>{{ t('shell.approvalMatrix.matcherMissing') }}</q-tooltip>
                </q-icon>
              </template>
            </q-input>
          </q-td>
        </template>

        <template #body-cell-risk="cellProps">
          <q-td :props="cellProps" class="risk-matrix__cell risk-matrix__cell--risk">
            <q-select
              v-model="cellProps.row.row.risk"
              dense
              borderless
              emit-value
              map-options
              options-dense
              class="risk-matrix__select"
              :options="riskOptions"
              @update:model-value="emit('dirty')"
            >
              <template #selected-item="scope">
                <span class="risk-matrix__risk-badge" :data-risk="scope.opt.value">
                  <i class="risk-matrix__dot" :data-risk="scope.opt.value" aria-hidden="true" />
                  {{ scope.opt.label }}
                </span>
              </template>
              <template #option="scope">
                <q-item v-bind="scope.itemProps">
                  <q-item-section>
                    <span class="risk-matrix__risk-badge" :data-risk="scope.opt.value">
                      <i class="risk-matrix__dot" :data-risk="scope.opt.value" aria-hidden="true" />
                      {{ scope.opt.label }}
                    </span>
                  </q-item-section>
                </q-item>
              </template>
            </q-select>
          </q-td>
        </template>

        <template #body-cell-default_mode="cellProps">
          <q-td :props="cellProps" class="risk-matrix__cell risk-matrix__cell--mode">
            <q-select
              v-model="cellProps.row.row.default_mode"
              dense
              borderless
              emit-value
              map-options
              options-dense
              class="risk-matrix__select"
              :options="modeOptions"
              @update:model-value="emit('dirty')"
            >
              <template #selected-item="scope">
                <span class="risk-matrix__mode-badge" :data-mode="scope.opt.value">
                  <q-icon :name="modeIcon(scope.opt.value)" size="13px" aria-hidden="true" />
                  <span>{{ t(`shell.approvalMatrix.modeShort_${scope.opt.value}`) }}</span>
                  <code class="risk-matrix__mode-code mono" translate="no">{{ scope.opt.value }}</code>
                </span>
              </template>
              <template #option="scope">
                <q-item v-bind="scope.itemProps">
                  <q-item-section>
                    <span class="risk-matrix__mode-badge" :data-mode="scope.opt.value">
                      <q-icon :name="modeIcon(scope.opt.value)" size="13px" aria-hidden="true" />
                      <span>{{ t(`shell.approvalMatrix.modeShort_${scope.opt.value}`) }}</span>
                      <code class="risk-matrix__mode-code mono" translate="no">{{ scope.opt.value }}</code>
                    </span>
                  </q-item-section>
                </q-item>
              </template>
            </q-select>
          </q-td>
        </template>

        <template #body-cell-auto_approve_times="cellProps">
          <q-td :props="cellProps" class="risk-matrix__cell risk-matrix__cell--times">
            <q-input
              v-model.number="cellProps.row.row.auto_approve_times"
              dense
              borderless
              type="number"
              min="0"
              class="risk-matrix__input risk-matrix__input--num mono"
              :class="{ 'is-zero': !cellProps.row.row.auto_approve_times }"
              @update:model-value="emit('dirty')"
            >
              <template #append>
                <span class="risk-matrix__unit">{{ t('shell.approvalMatrix.timesUnit') }}</span>
              </template>
            </q-input>
          </q-td>
        </template>

        <template #body-cell-updated_by="cellProps">
          <q-td
            :props="cellProps"
            class="risk-matrix__meta mono"
            translate="no"
            :title="cellProps.row.row.updated_by || undefined"
          >
            {{ cellProps.row.row.updated_by || '—' }}
          </q-td>
        </template>

        <template #body-cell-updated_at="cellProps">
          <q-td :props="cellProps" class="risk-matrix__meta mono" translate="no">
            {{ fmtTime(cellProps.row.row.updated_at) }}
          </q-td>
        </template>

        <template #body-cell-actions="cellProps">
          <q-td :props="cellProps" class="text-right">
            <q-btn
              flat
              dense
              round
              icon="delete_outline"
              color="negative"
              class="risk-matrix__del-btn"
              :aria-label="t('approvalsPage.btnDeleteRow')"
              @click="emit('remove', cellProps.row.originalIndex)"
            >
              <q-tooltip>{{ t('approvalsPage.btnDeleteRow') }}</q-tooltip>
            </q-btn>
          </q-td>
        </template>
      </q-table>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import AppStatePanel from '../common/AppStatePanel.vue';
import { MATRIX_MODES, RISK_LEVELS, type RiskLevelKey, type RiskMatrixRowModel } from '../../features/approval/types';

const props = defineProps<{
  rows: RiskMatrixRowModel[];
  loading: boolean;
  saving: boolean;
  error: string;
  dirty: boolean;
}>();

const emit = defineEmits<{
  retry: [];
  add: [];
  remove: [index: number];
  dirty: [];
  save: [];
}>();

const { t } = useI18n();

const keyword = ref('');
const riskFilter = ref<RiskLevelKey | ''>('');

type IndexedMatrixRow = {
  row: RiskMatrixRowModel;
  originalIndex: number;
};

const indexedRows = computed<IndexedMatrixRow[]>(() =>
  props.rows.map((row, originalIndex) => ({ row, originalIndex })),
);

const filteredRows = computed<IndexedMatrixRow[]>(() => {
  const q = keyword.value.trim().toLowerCase();
  return indexedRows.value.filter(({ row }) => {
    if (riskFilter.value && row.risk !== riskFilter.value) return false;
    if (q && !row.matcher_key.toLowerCase().includes(q) && !row.default_mode.toLowerCase().includes(q)) return false;
    return true;
  });
});

const riskCounts = computed<Record<RiskLevelKey, number>>(() => {
  const counts: Record<RiskLevelKey, number> = { low: 0, medium: 0, high: 0 };
  for (const row of props.rows) {
    if (row.risk in counts) counts[row.risk] += 1;
  }
  return counts;
});

const autoCount = computed(
  () => props.rows.filter((row) => row.default_mode === 'auto' || row.default_mode === 'trusted').length,
);
const manualCount = computed(
  () => props.rows.filter((row) => row.default_mode === 'never' || row.default_mode === 'ask').length,
);

const riskFilterOptions = computed(() => [
  { value: '' as const, label: t('shell.approvalMatrix.filterAll'), count: props.rows.length },
  { value: 'high' as const, label: t('approvalsPage.risk_high'), count: riskCounts.value.high },
  { value: 'medium' as const, label: t('approvalsPage.risk_medium'), count: riskCounts.value.medium },
  { value: 'low' as const, label: t('approvalsPage.risk_low'), count: riskCounts.value.low },
]);

const riskOptions = computed(() => RISK_LEVELS.map((r) => ({ value: r, label: t(`approvalsPage.risk_${r}`) })));
const modeOptions = computed(() => MATRIX_MODES.map((m) => ({ value: m, label: t(`approvalsPage.mode_${m}`) })));

const matrixColumns = computed(() => [
  { name: 'matcher_key', label: t('approvalsPage.colMatcher'), field: 'matcher_key', align: 'left' as const },
  { name: 'risk', label: t('approvalsPage.colRisk'), field: 'risk', align: 'left' as const },
  { name: 'default_mode', label: t('approvalsPage.colMode'), field: 'default_mode', align: 'left' as const },
  {
    name: 'auto_approve_times',
    label: t('approvalsPage.colAutoTimes'),
    field: 'auto_approve_times',
    align: 'right' as const,
  },
  { name: 'updated_by', label: t('approvalsPage.colUpdatedBy'), field: 'updated_by', align: 'left' as const },
  { name: 'updated_at', label: t('approvalsPage.colUpdatedAt'), field: 'updated_at', align: 'left' as const },
  { name: 'actions', label: t('approvalsPage.colActions'), field: 'actions', align: 'right' as const },
]);

function modeIcon(mode: string): string {
  switch (mode) {
    case 'never':
      return 'lock';
    case 'auto':
      return 'bolt';
    case 'trusted':
      return 'verified_user';
    default:
      return 'help_outline';
  }
}

function clearFilters() {
  keyword.value = '';
  riskFilter.value = '';
}

function onAddRow() {
  clearFilters();
  emit('add');
}

function fmtTime(iso: string): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString();
}
</script>

<style scoped lang="sass">
.mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums

.risk-matrix
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  min-width: 0

.risk-matrix__bar
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-3)
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid var(--nt-glass-border)
  border-radius: var(--nt-radius-l)
  background: var(--nt-glass-panel), var(--nt-data-bg)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight)

.risk-matrix__filters
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  min-width: 0
  flex: 1 1 auto

.risk-matrix__search
  width: 210px
  max-width: 100%
  flex: 0 1 210px

.risk-matrix__pills
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  padding: calc(var(--nt-space-1) / 2)
  border: 1px solid var(--nt-tab-track-border, var(--nt-border-1))
  border-radius: var(--nt-radius-m)
  background: var(--nt-tab-track-bg, var(--nt-tile-bg))
  flex-shrink: 0

.risk-matrix__pill
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  height: 26px
  padding: 0 var(--nt-space-2)
  border: 1px solid transparent
  border-radius: var(--nt-radius-s)
  background: transparent
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  font-weight: 500
  white-space: nowrap
  cursor: pointer
  transition: background var(--nt-transition), border-color var(--nt-transition), color var(--nt-transition)

  &:hover
    color: var(--nt-text-0)
    background: var(--nt-tile-hover)

  &.is-active
    background: var(--nt-tab-active-bg)
    border-color: var(--nt-tab-active-border)
    color: var(--nt-accent)
    font-weight: 600

  &.is-active[data-risk='high']
    background: color-mix(in srgb, var(--nt-danger) 14%, transparent)
    border-color: color-mix(in srgb, var(--nt-danger) 44%, transparent)
    color: var(--nt-danger)

  &.is-active[data-risk='medium']
    background: color-mix(in srgb, var(--nt-warn) 14%, transparent)
    border-color: color-mix(in srgb, var(--nt-warn) 44%, transparent)
    color: var(--nt-warn)

  &.is-active[data-risk='low']
    background: color-mix(in srgb, var(--nt-success) 14%, transparent)
    border-color: color-mix(in srgb, var(--nt-success) 44%, transparent)
    color: var(--nt-success)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.risk-matrix__pill-num
  font-size: var(--nt-fs-micro)
  opacity: 0.78

.risk-matrix__actions
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  flex-shrink: 0

.risk-matrix__stats
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)

.risk-matrix__stat--auto
  color: var(--nt-accent)
  background: var(--nt-accent-soft)

.risk-matrix__stat--manual
  color: var(--nt-text-2)

.risk-matrix__dirty-chip
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  height: 26px
  padding: 0 var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  background: color-mix(in srgb, var(--nt-warn) 14%, transparent)
  border: 1px solid color-mix(in srgb, var(--nt-warn) 40%, transparent)
  color: var(--nt-warn)
  font-size: var(--nt-fs-micro)
  font-weight: 600
  white-space: nowrap

.risk-matrix__dirty-dot
  width: 6px
  height: 6px
  border-radius: var(--nt-radius-pill)
  background: var(--nt-warn)

.risk-matrix__table-shell
  min-width: 0
  max-width: 100%
  border: 1px solid var(--nt-glass-border)
  border-radius: var(--nt-radius-l)
  background: var(--nt-glass-panel), var(--nt-data-bg)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight), var(--nt-shadow-depth)
  overflow: hidden

.risk-matrix__table
  background: transparent

  :deep(.q-table tbody td)
    padding-top: var(--nt-space-1)
    padding-bottom: var(--nt-space-1)

.risk-matrix__cell--matcher
  min-width: 220px

.risk-matrix__cell--risk
  width: 136px

.risk-matrix__cell--mode
  width: 196px

.risk-matrix__cell--times
  width: 120px

.risk-matrix__input,
.risk-matrix__select
  border: 1px solid transparent
  border-radius: var(--nt-radius-s)
  padding: 0 var(--nt-space-2)
  transition: border-color var(--nt-transition), background-color var(--nt-transition)

  &:hover
    border-color: var(--nt-border-1)
    background: var(--nt-field-bg, var(--nt-tile-bg))

  &:focus-within
    border-color: var(--nt-accent-border)
    background: var(--nt-field-bg, var(--nt-tile-bg))

.risk-matrix__input--matcher.is-empty
  border-color: color-mix(in srgb, var(--nt-warn) 50%, transparent)
  border-style: dashed
  background: color-mix(in srgb, var(--nt-warn) 6%, transparent)

.risk-matrix__warn-icon
  color: var(--nt-warn)

.risk-matrix__input--num
  :deep(input)
    text-align: right

  &.is-zero :deep(input)
    color: var(--nt-text-3)

.risk-matrix__unit
  font-size: var(--nt-fs-micro)
  color: var(--nt-text-3)

.risk-matrix__dot
  width: 7px
  height: 7px
  border-radius: var(--nt-radius-pill)
  flex: none
  background: var(--nt-text-3)

  &[data-risk='high']
    background: var(--nt-danger)

  &[data-risk='medium']
    background: var(--nt-warn)

  &[data-risk='low']
    background: var(--nt-success)

.risk-matrix__risk-badge
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  height: 22px
  padding: 0 var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  font-size: var(--nt-fs-caption)
  font-weight: 600
  white-space: nowrap

  &[data-risk='high']
    color: var(--nt-danger)
    background: color-mix(in srgb, var(--nt-danger) 12%, transparent)
    border: 1px solid color-mix(in srgb, var(--nt-danger) 32%, transparent)

  &[data-risk='medium']
    color: var(--nt-warn)
    background: color-mix(in srgb, var(--nt-warn) 12%, transparent)
    border: 1px solid color-mix(in srgb, var(--nt-warn) 32%, transparent)

  &[data-risk='low']
    color: var(--nt-success)
    background: color-mix(in srgb, var(--nt-success) 12%, transparent)
    border: 1px solid color-mix(in srgb, var(--nt-success) 32%, transparent)

.risk-matrix__mode-badge
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  height: 24px
  padding: 0 var(--nt-space-2)
  border-radius: var(--nt-radius-s)
  font-size: var(--nt-fs-caption)
  font-weight: 500
  white-space: nowrap
  color: var(--nt-text-1)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)

  &[data-mode='never']
    color: var(--nt-danger)
    background: color-mix(in srgb, var(--nt-danger) 10%, transparent)
    border-color: color-mix(in srgb, var(--nt-danger) 28%, transparent)

  &[data-mode='ask']
    color: var(--nt-warn)
    background: color-mix(in srgb, var(--nt-warn) 10%, transparent)
    border-color: color-mix(in srgb, var(--nt-warn) 28%, transparent)

  &[data-mode='auto']
    color: var(--nt-accent)
    background: var(--nt-accent-soft)
    border-color: var(--nt-accent-border)

  &[data-mode='trusted']
    color: var(--nt-success)
    background: color-mix(in srgb, var(--nt-success) 10%, transparent)
    border-color: color-mix(in srgb, var(--nt-success) 28%, transparent)

.risk-matrix__mode-code
  font-size: var(--nt-fs-micro)
  opacity: 0.72

.risk-matrix__meta
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  white-space: nowrap

.risk-matrix__del-btn
  opacity: 0.72
  transition: opacity var(--nt-transition)

  &:hover,
  &:focus-visible
    opacity: 1

@media (max-width: 1279px)
  .risk-matrix__stats
    display: none

@media (max-width: 960px)
  .risk-matrix__bar
    flex-wrap: wrap

  .risk-matrix__filters
    flex-wrap: wrap

  .risk-matrix__actions
    width: 100%
    justify-content: flex-end
    flex-wrap: wrap
</style>

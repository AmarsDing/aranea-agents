<template>
  <q-page class="app-standard-page cron-page">
    <!-- 页名在顶栏面包屑里；一行工具条：筛选在左，操作在右 -->
    <section class="cron-toolbar" :aria-label="$t('scheduling.page.filter')">
      <q-input
        v-model="search"
        class="cron-toolbar__search"
        dense
        outlined
        clearable
        debounce="200"
        :placeholder="$t('scheduling.page.search')"
      >
        <template #prepend><q-icon name="search" /></template>
      </q-input>
      <div class="cron-seg" role="radiogroup" :aria-label="$t('agentRoster.statusAria')">
        <button
          v-for="opt in stateOptions"
          :key="opt.value"
          type="button"
          role="radio"
          class="cron-seg__item"
          :class="{ 'is-active': stateFilter === opt.value, 'is-dead': opt.value === 'dead' && stateCounts.dead > 0 }"
          :aria-checked="stateFilter === opt.value"
          @click="stateFilter = opt.value"
        >
          {{ opt.label }}<span class="mono">{{ opt.count }}</span>
        </button>
      </div>
      <q-select
        v-if="hasFleet"
        v-model="kindFilter"
        class="cron-toolbar__kind"
        dense
        outlined
        emit-value
        map-options
        :options="kindOptions"
        :aria-label="$t('scheduling.page.filterSource')"
      />
      <q-space />
      <q-btn flat dense round icon="refresh" :aria-label="$t('common.refresh')" :loading="loading" @click="loadAll">
        <q-tooltip>{{ $t('common.refresh') }}</q-tooltip>
      </q-btn>
      <q-btn flat dense no-caps icon="history" :label="$t('shell.titles.graphExecutions')" @click="openRuns()" />
      <q-btn unelevated dense no-caps color="primary" icon="add" :label="$t('scheduling.page.create')" @click="openCreate" />
    </section>

    <AppStatePanel
      v-if="pageState === 'error'"
      variant="error"
      :description="error"
      :action-label="t('common.retry')"
      action-icon="refresh"
      @action="loadAll"
    />
    <AppStatePanel v-else-if="pageState === 'forbidden'" variant="forbidden" />
    <AppStatePanel v-else-if="pageState === 'loading'" variant="loading" :rows="4" />
    <AppStatePanel
      v-else-if="items.length === 0"
      variant="empty"
      :title="$t('scheduling.page.empty')"
      :description="$t('scheduling.page.example')"
      icon="schedule"
      :action-label="$t('scheduling.page.create')"
      action-icon="add"
      @action="openCreate"
    />

    <div v-else class="cron-body" :class="{ 'has-detail': !!selected }">
      <div class="cron-list" role="list" :aria-label="$t('cron.title')">
        <div class="cron-row cron-row--head" aria-hidden="true">
          <span>{{ $t('fleet.runs.task') }}</span>
          <span>{{ $t('scheduling.form.schedule') }}</span>
          <span class="cron-col-target">{{ $t('scheduling.form.assignee') }}</span>
          <span>{{ $t('cron.nextRun') }}</span>
          <span>{{ $t('cron.lastRun') }}</span>
          <span>{{ $t('agentRoster.actions.enable') }}</span>
        </div>
        <div
          v-for="it in visibleItems"
          :key="it.key"
          role="listitem"
          tabindex="0"
          class="cron-row"
          :class="[`is-${it.state}`, { 'is-selected': selectedKey === it.key }]"
          :aria-current="selectedKey === it.key ? 'true' : undefined"
          @click="select(it.key)"
          @keydown.enter.prevent="select(it.key)"
        >
          <span class="cron-row__name">
            <i class="cron-dot" :class="`is-${it.state}`" :title="scheduleStateLabel(it.state)" />
            <span class="cron-row__text">
              <b>{{ it.name }}</b>
              <small v-if="it.kind === 'fleet' || it.sub">
                <span v-if="it.kind === 'fleet'" class="cron-tag">{{ $t('cc.sourceName.fleet') }}</span>
                <span v-if="it.sub" class="mono" :title="it.sub">{{ it.sub }}</span>
              </small>
            </span>
          </span>
          <span class="cron-row__cell">{{ it.schedule }}</span>
          <span class="cron-row__cell cron-col-target">
            <button
              v-if="it.agent"
              type="button"
              class="cron-row__target is-agent"
              @click.stop="openAgentDialog(it.agent)"
              @keydown.enter.stop.prevent="openAgentDialog(it.agent)"
            >
              <span class="cron-row__target-label">{{ it.target }}</span>
              <q-tooltip
                anchor="top middle"
                self="bottom middle"
                :offset="[0, 8]"
                :delay="180"
                class="cron-agent-tooltip"
              >
                <CronAgentHoverCard :agent="it.agent" />
              </q-tooltip>
            </button>
            <span v-else class="cron-row__target">{{ it.target }}</span>
          </span>
          <span class="cron-row__cell mono">{{
            it.nextRunAt ? formatCronShort(it.nextRunAt) : it.state === 'active' ? $t('scheduling.detail.calculating') : '—'
          }}</span>
          <span class="cron-row__cell">
            <span class="mono">{{ formatCronShort(it.lastRunAt) }}</span>
            <span v-if="it.lastOutcome === 'failure'" class="cron-fail" :title="it.lastError"
              >{{ $t('common.status.failed') }}{{ it.failureCount > 1 ? ` ×${it.failureCount}` : '' }}</span
            >
            <span
              v-else-if="it.state === 'dead'"
              class="cron-fail"
              :title="it.lastError || $t('scheduling.page.deadRowHint')"
              >{{ $t('scheduling.state.dead') }}</span
            >
            <span v-else-if="it.lastOutcome === 'skipped'" class="cron-skip">{{ $t('cc.flow.step.skipped') }}</span>
          </span>
          <span class="cron-row__cell cron-row__action" @click.stop @keydown.stop>
            <q-btn
              v-if="it.state === 'dead'"
              flat
              dense
              round
              size="sm"
              icon="restart_alt"
              color="warning"
              :loading="busyKey === it.key"
              :aria-label="$t('scheduling.page.resetNamed', { name: it.name })"
              @click="onReset(it)"
            >
              <q-tooltip>
                {{
                  it.failureCount > 0
                    ? $t('scheduling.page.resetDeadTooltipCount', { count: it.failureCount })
                    : $t('scheduling.page.resetDeadTooltip')
                }}
              </q-tooltip>
            </q-btn>
            <q-toggle
              v-else
              :model-value="it.enabled"
              dense
              :disable="busyKey === it.key"
              :aria-label="$t(it.enabled ? 'scheduling.page.pauseNamed' : 'scheduling.page.enableNamed', { name: it.name })"
              @update:model-value="(v: boolean) => onToggle(it, v)"
            />
          </span>
        </div>
        <p v-if="visibleItems.length === 0" class="cron-list__none">{{ $t('scheduling.page.emptyFiltered') }}</p>
      </div>

      <CronTaskDetail
        v-if="selected"
        :item="selected"
        :row="selectedRow"
        :automation="selectedAutomation"
        :runs="recentRuns"
        :runs-loading="runsLoadingRecent"
        :busy="busyKey === selected.key"
        @close="selectedKey = ''"
        @run="onRun"
        @edit="selectedRow && openEdit(selectedRow)"
        @toggle="(v: boolean) => onToggle(selected!, v)"
        @reset="selectedRow && resetDeadTask(selectedRow)"
        @delete="selectedRow && confirmDelete(selectedRow)"
        @history="openRuns(selectedRow ?? undefined)"
        @reload-runs="loadAll"
        @open-fleet="openInFleet"
        @open-agent="openAgentDialog"
      />
    </div>

    <CronTaskFormDialog
      v-model="editorOpen"
      :row="editingRow"
      :agents="agents"
      :teams="teams"
      :submitting="formSubmitting"
      :server-error="formServerError"
      @submit="onFormSubmit"
    />

    <CronRunsDialog
      v-model="runsOpen"
      :loading="runsLoading"
      :error="runsError"
      :paged-runs="runsPaged"
      :columns="runsColumns"
      :task-id="runsTaskId"
      :task-options="runsTaskOptions"
      :status="runsStatus"
      :status-options="runsStatusOptions"
      :page="runsPage"
      :page-size="runsPageSize"
      :page-max="runsPageMax"
      :total="runsTotal"
      @update:task-id="onRunsTaskChange"
      @update:status="onRunsStatusChange"
      @update:page="runsPage = $event"
      @update:page-size="runsPageSize = $event"
      @load="loadRuns"
      @reset="resetRunsFilters"
    />
    <CronAgentQuickDialog
      v-model="agentDialogOpen"
      :agent="editingAgent"
      :loading-detail="agentDetailLoading"
      :provider-options="providerOptions"
      :provider-models="providerModels"
      :saving="agentSaving"
      :server-error="agentServerError"
      @save="saveAgentQuick"
      @open-full="openAgentSettings"
    />
  </q-page>
</template>

<script setup lang="ts">
import { i18n as workflowI18n } from '../i18n';
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import CronTaskFormDialog from '../components/cron/CronTaskFormDialog.vue';
import CronRunsDialog from '../components/cron/CronRunsDialog.vue';
import CronTaskDetail from '../components/cron/CronTaskDetail.vue';
import CronAgentHoverCard from '../components/cron/CronAgentHoverCard.vue';
import CronAgentQuickDialog from '../components/cron/CronAgentQuickDialog.vue';
import { useCronTasksPage } from '../features/cron/useCronTasksPage';
import { scheduleStateLabel, type ScheduleItem, type ScheduleState } from '../features/cron/scheduleItems';
import { resolvePageState } from './pageState';

const { t } = useI18n();

const {
  rows,
  agents,
  teams,
  loading,
  error,
  forbidden,
  search,
  stateFilter,
  kindFilter,
  hasFleet,
  items,
  stateCounts,
  visibleItems,
  selectedKey,
  selected,
  selectedRow,
  selectedAutomation,
  recentRuns,
  runsLoadingRecent,
  select,
  editorOpen,
  editingRow,
  busyKey,
  formSubmitting,
  formServerError,
  agentDialogOpen,
  editingAgent,
  agentDetailLoading,
  agentSaving,
  agentServerError,
  providerOptions,
  providerModels,
  openAgentDialog,
  saveAgentQuick,
  openAgentSettings,
  loadAll,
  onFormSubmit,
  openCreate,
  openEdit,
  toggleTask,
  confirmDelete,
  resetDeadTask,
  runNow,
  toggleAutomationItem,
  runAutomationItem,
  openInFleet,
  formatCronShort,
  runsOpen,
  runsTotal,
  runsTaskId,
  runsStatus,
  runsLoading,
  runsError,
  runsColumns,
  runsTaskOptions,
  runsStatusOptions,
  runsPage,
  runsPageSize,
  runsPageMax,
  runsPaged,
  openRuns,
  loadRuns,
  onRunsTaskChange,
  onRunsStatusChange,
  resetRunsFilters,
} = useCronTasksPage();

/** 五态：错误优先于空态；有数据时失败降级为局部提示（列表照常显示）。 */
const pageState = computed(() =>
  resolvePageState({
    loading: loading.value,
    error: error.value,
    count: items.value.length,
    forbidden: forbidden.value,
  }),
);

const stateOptions = computed<{ value: '' | ScheduleState; label: string; count: number }[]>(() => [
  { value: '', label: workflowI18n.global.t('memMetadata.all'), count: stateCounts.value.active + stateCounts.value.paused + stateCounts.value.dead },
  { value: 'active', label: workflowI18n.global.t('codingWorkflow.status.running'), count: stateCounts.value.active },
  { value: 'paused', label: workflowI18n.global.t('scheduling.state.paused'), count: stateCounts.value.paused },
  { value: 'dead', label: workflowI18n.global.t('scheduling.state.dead'), count: stateCounts.value.dead },
]);
const kindOptions = [
  { label: workflowI18n.global.t('scheduling.page.allSources'), value: '' },
  { label: workflowI18n.global.t('scheduling.page.cronSource'), value: 'cron' },
  { label: workflowI18n.global.t('scheduling.page.fleetSource'), value: 'fleet' },
];

function rowOf(item: ScheduleItem) {
  return rows.value.find((r) => r.id === item.id) ?? null;
}

function onToggle(item: ScheduleItem, enabled: boolean) {
  if (item.kind === 'fleet') return void toggleAutomationItem(item.id, enabled);
  const row = rowOf(item);
  if (row) void toggleTask(row, enabled);
}

function onReset(item: ScheduleItem) {
  const row = rowOf(item);
  if (row) void resetDeadTask(row);
}

function onRun() {
  const item = selected.value;
  if (!item) return;
  if (item.kind === 'fleet') return void runAutomationItem(item.id);
  const row = rowOf(item);
  if (row) void runNow(row);
}
</script>

<style scoped lang="sass">
.mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums
.cron-page
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
.cron-toolbar
  display: flex
  flex-wrap: wrap
  align-items: center
  gap: var(--nt-space-2)
.cron-toolbar__search
  flex: 0 1 280px
  min-width: 180px
.cron-toolbar__kind
  min-width: 200px
.cron-seg
  display: inline-flex
  padding: calc(var(--nt-space-1) / 2)
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-m)
.cron-seg__item
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  min-height: 30px
  padding: 0 var(--nt-space-3)
  border: 0
  border-radius: var(--nt-radius-s)
  background: transparent
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  cursor: pointer
  .mono
    color: var(--nt-text-3)
  &.is-active
    background: var(--nt-accent-soft)
    color: var(--nt-accent)
    .mono
      color: inherit
  &.is-dead .mono
    color: var(--nt-danger)
  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px
.cron-body
  display: grid
  grid-template-columns: minmax(0, 1fr)
  gap: var(--nt-space-3)
  align-items: start
  &.has-detail
    grid-template-columns: minmax(0, 1fr) minmax(360px, 420px)
.cron-list
  min-width: 0
  border: 1px solid var(--nt-border-1)
  border-radius: var(--nt-radius-l)
  background: var(--nt-glass-panel, var(--nt-bg-1))
  overflow: hidden
.cron-row
  display: grid
  grid-template-columns: minmax(180px, 2fr) minmax(110px, 1.1fr) minmax(130px, 1.3fr) 96px 132px 48px
  align-items: center
  gap: var(--nt-space-3)
  min-height: 52px
  padding: var(--nt-space-2) var(--nt-space-4)
  border-top: 1px solid var(--nt-border-1)
  color: var(--nt-text-1)
  font-size: var(--nt-fs-caption)
  cursor: pointer
  &:hover
    background: var(--nt-bg-2)
  &.is-selected
    background: var(--nt-accent-soft)
    box-shadow: inset 3px 0 0 var(--nt-accent)
  &.is-paused
    color: var(--nt-text-2)
  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: -2px
.cron-row--head
  min-height: 36px
  border-top: 0
  color: var(--nt-text-3)
  font-size: var(--nt-fs-micro)
  cursor: default
  &:hover
    background: transparent
.cron-row__name
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  min-width: 0
.cron-row__text
  display: flex
  flex-direction: column
  min-width: 0
  b
    overflow: hidden
    color: var(--nt-text-0)
    font-size: var(--nt-fs-body)
    font-weight: 600
    text-overflow: ellipsis
    white-space: nowrap
  small
    display: flex
    align-items: center
    gap: var(--nt-space-1)
    overflow: hidden
    color: var(--nt-text-3)
    font-size: var(--nt-fs-micro)
    white-space: nowrap
    .mono
      overflow: hidden
      text-overflow: ellipsis
.cron-row__cell
  display: flex
  align-items: baseline
  gap: var(--nt-space-1)
  min-width: 0
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap
.cron-row__action
  align-items: center
  justify-content: center
  overflow: visible
.cron-row__target
  display: inline-flex
  align-items: center
  max-width: 100%
  min-width: 0
  padding: 0
  border: 0
  background: transparent
  color: inherit
  font: inherit
  text-align: left
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap
  &.is-agent
    cursor: pointer
    text-decoration: underline dotted var(--nt-border-2)
    text-underline-offset: 3px
    &:hover
      color: var(--nt-accent)
      text-decoration-color: var(--nt-accent)
    &:focus-visible
      outline: var(--focus-ring)
      outline-offset: 2px
      border-radius: var(--nt-radius-s)
.cron-row__target-label
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap
.cron-dot
  flex: none
  width: 8px
  height: 8px
  border-radius: 50%
  background: var(--nt-text-3)
  &.is-active
    background: var(--nt-success)
  &.is-dead
    background: var(--nt-danger)
.cron-tag
  padding: 0 var(--nt-space-1)
  border: 1px solid var(--nt-border-2)
  border-radius: var(--nt-radius-s)
  color: var(--nt-text-2)
.cron-fail
  color: var(--nt-danger)
.cron-skip
  color: var(--nt-warn)
.cron-list__none
  margin: 0
  padding: var(--nt-space-5)
  color: var(--nt-text-3)
  font-size: var(--nt-fs-caption)
  text-align: center
@media (max-width: 1599px)
  .cron-body.has-detail .cron-col-target
    display: none
  .cron-body.has-detail .cron-row
    grid-template-columns: minmax(160px, 2fr) minmax(100px, 1.2fr) 96px 120px 48px
@media (max-width: 1099px)
  .cron-body.has-detail
    grid-template-columns: minmax(0, 1fr)
  .cron-col-target
    display: none
  .cron-row
    grid-template-columns: minmax(160px, 2fr) minmax(100px, 1.2fr) 96px 120px 48px
@media (max-width: 799px)
  .cron-row--head
    display: none
  .cron-row
    grid-template-columns: 1fr auto
    grid-template-areas: "name toggle" "plan plan"
  .cron-row > :nth-child(1)
    grid-area: name
  .cron-row > :nth-child(2)
    grid-area: plan
  .cron-row > :nth-child(3),
  .cron-row > :nth-child(4),
  .cron-row > :nth-child(5)
    display: none
  .cron-row > :nth-child(6)
    grid-area: toggle
</style>

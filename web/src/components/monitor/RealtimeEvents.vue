<template>
  <q-card flat bordered class="monitor-card events-panel">
    <!-- ── Row 1：单行紧凑实时事件条（WS，不落库）── -->
    <div class="events-pulse-bar">
      <div class="events-pulse-bar__meta">
        <span class="apm-stream-badge events-stream-badge">
          <span class="apm-status-dot" :class="`apm-status-dot--${streamBadge.tone}`" />
          {{ streamBadge.label }}
        </span>
        <span class="app-stat-chip op-num" :class="{ 'is-active': pulseEvents.length > 0 }">
          {{ t('ops.traces.events.pulseLabel') }} {{ pulseEvents.length }}
        </span>
      </div>

      <div class="events-pulse-bar__ticker">
        <div v-if="pulseEvents.length === 0" class="events-pulse-bar__empty ellipsis">
          {{ pulseEmptyHint }}
        </div>
        <div v-else class="events-pulse-bar__scroll">
          <button v-for="evt in pulseEvents" :key="evt.id" type="button" class="pulse-chip" @click="openDetail(evt)">
            <span class="apm-status-dot pulse-chip__dot" :class="`apm-status-dot--${severityTone(evt.severity)}`" />
            <span class="pulse-chip__title">{{ evt.title }}</span>
            <q-tooltip max-width="420px">
              <div>{{ evt.time }}</div>
              <div v-if="evt.subtitle">{{ evt.subtitle }}</div>
            </q-tooltip>
          </button>
        </div>
      </div>

      <div class="events-pulse-bar__actions">
        <q-btn
          flat
          dense
          no-caps
          class="events-bar-btn"
          :icon="paused ? 'play_arrow' : 'pause'"
          :label="paused ? t('monitorPage.resume') : t('monitorPage.pause')"
          @click="emit('toggle-stream')"
        >
          <q-tooltip>{{ t('monitorPage.pauseHint') }}</q-tooltip>
        </q-btn>
        <q-btn
          flat
          round
          dense
          icon="delete_sweep"
          class="events-bar-btn"
          :disable="pulseEvents.length === 0"
          :aria-label="t('monitorPage.events.clearPulse')"
          @click="emit('clear-pulse')"
        >
          <q-tooltip>{{ t('monitorPage.events.clearPulse') }}</q-tooltip>
        </q-btn>
      </div>
    </div>

    <q-separator />

    <!-- ── Row 2：单行事件记录工具栏（服务端搜索 / 过滤 / 计数 / 操作）── -->
    <div class="events-history-bar">
      <div class="events-history-bar__left">
        <h2 class="events-history-bar__title">{{ t('monitorPage.events.historyTitle') }}</h2>
        <span class="app-stat-chip op-num">{{ t('ops.traces.events.totalCount', { n: historyTotal }) }}</span>

        <q-input
          :model-value="keywordFilter"
          dense
          outlined
          clearable
          debounce="300"
          class="events-filter-search"
          :placeholder="t('ops.traces.events.searchPlaceholder')"
          @update:model-value="(v) => emit('update:keywordFilter', String(v ?? ''))"
        >
          <template #prepend><q-icon name="search" size="16px" /></template>
        </q-input>

        <q-select
          :model-value="typeFilter"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :options="typeOptions"
          class="events-filter-select events-filter-select--type"
          :aria-label="t('monitorPage.events.typeLabel')"
          @update:model-value="(v: string) => emit('update:typeFilter', v)"
        >
          <template #prepend>
            <span class="events-select-prefix">{{ t('monitorPage.events.typeLabel') }}</span>
          </template>
        </q-select>

        <q-select
          :model-value="severityFilter"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :options="severityOptions"
          class="events-filter-select events-filter-select--severity"
          :aria-label="t('monitorPage.events.severityLabel')"
          @update:model-value="(v: string) => emit('update:severityFilter', v)"
        >
          <template #prepend>
            <span class="events-select-prefix">{{ t('monitorPage.events.severityLabel') }}</span>
          </template>
        </q-select>

        <q-toggle
          :model-value="effectiveShowSystem"
          dense
          class="events-system-toggle"
          :disable="typeFilter === 'skill.filesystem.'"
          :label="t('monitorPage.events.showSystem')"
          @update:model-value="(v: boolean) => emit('update:showSystemEvents', v)"
        >
          <q-tooltip>{{ t('monitorPage.events.showSystemHint') }}</q-tooltip>
        </q-toggle>
      </div>

      <div class="events-history-bar__right">
        <q-btn
          v-if="filtersActive"
          flat
          round
          dense
          icon="restart_alt"
          class="events-bar-btn"
          :aria-label="t('ops.traces.events.reset')"
          @click="emit('reset-filters')"
        >
          <q-tooltip>{{ t('ops.traces.events.reset') }}</q-tooltip>
        </q-btn>
        <q-btn
          flat
          round
          dense
          icon="refresh"
          class="events-bar-btn"
          :loading="historyLoading"
          :aria-label="t('monitorPage.events.refresh')"
          @click="emit('refresh-history')"
        >
          <q-tooltip>{{ t('monitorPage.events.refresh') }}</q-tooltip>
        </q-btn>
      </div>
    </div>

    <q-separator />

    <div class="app-registry-table-shell">
      <AppRegistryTable
        :shell="false"
        view="table"
        table-class="monitor-events-table"
        :rows="historyEvents"
        :columns="columns"
        :total="historyTotal"
        row-key="id"
        flat
        dense
        :loading="historyLoading"
        :pagination="{ rowsPerPage: 0 }"
        hide-pagination
        @row-click="onRowClick"
      >
        <template #body-cell-time="slotProps">
          <q-td :props="slotProps">
            <span class="text-caption op-num">{{ slotProps.row.timeAgo || slotProps.row.time }}</span>
            <q-tooltip>{{ slotProps.row.time }}</q-tooltip>
          </q-td>
        </template>
        <template #body-cell-severity="slotProps">
          <q-td :props="slotProps">
            <div class="row items-center justify-center no-wrap q-gutter-xs">
              <span
                class="apm-status-dot event-severity-dot"
                :class="`apm-status-dot--${severityTone(slotProps.row.severity)}`"
              />
              <span>{{ t(`monitorPage.events.severity.${slotProps.row.severity}`) }}</span>
            </div>
          </q-td>
        </template>
        <template #body-cell-category="slotProps">
          <q-td :props="slotProps">
            <span class="event-cat-pill" :class="`event-cat-pill--${slotProps.row.category}`">
              {{ t(`monitorPage.events.category.${slotProps.row.category}`) }}
              <q-tooltip>{{ slotProps.row.type }}</q-tooltip>
            </span>
          </q-td>
        </template>
        <template #body-cell-title="slotProps">
          <q-td :props="slotProps">
            <div class="app-registry-cell-primary ellipsis">{{ slotProps.row.title }}</div>
          </q-td>
        </template>
        <template #body-cell-subtitle="slotProps">
          <q-td :props="slotProps">
            <div class="app-registry-cell-sub ellipsis">{{ slotProps.row.subtitle || '—' }}</div>
            <q-tooltip v-if="slotProps.row.subtitle" max-width="420px">{{ slotProps.row.subtitle }}</q-tooltip>
          </q-td>
        </template>
        <template #body-cell-actor="slotProps">
          <q-td :props="slotProps">
            <div class="ellipsis">{{ slotProps.row.actor || '—' }}</div>
          </q-td>
        </template>
        <template #body-cell-actions="slotProps">
          <q-td :props="slotProps" @click.stop>
            <div class="row items-center justify-end no-wrap q-gutter-xs">
              <q-btn
                v-if="slotProps.row.canOpenInRuns"
                flat
                round
                dense
                size="sm"
                icon="monitor_heart"
                :aria-label="t('monitorPage.events.openInRuns')"
                @click="emit('open-in-runs', slotProps.row)"
              >
                <q-tooltip>{{ t('monitorPage.events.openInRuns') }}</q-tooltip>
              </q-btn>
              <q-btn
                v-if="slotProps.row.completionSessionId || slotProps.row.sessionId"
                flat
                round
                dense
                size="sm"
                icon="chat"
                :aria-label="t('monitorPage.events.openSession')"
                @click="emit('open-session', slotProps.row)"
              >
                <q-tooltip>{{ t('monitorPage.events.openSession') }}</q-tooltip>
              </q-btn>
              <q-btn
                flat
                round
                dense
                size="sm"
                icon="visibility"
                :aria-label="t('monitorPage.detail')"
                @click="openDetail(slotProps.row)"
              >
                <q-tooltip>{{ t('monitorPage.detail') }}</q-tooltip>
              </q-btn>
            </div>
          </q-td>
        </template>
      </AppRegistryTable>

      <AppRegistryPagination
        :page="page"
        :page-size="pageSize"
        :page-max="pageMax"
        :total="historyTotal"
        :loading="historyLoading"
        :label="t('monitorPage.events.paginationLabel')"
        @update:page="(v: number) => emit('update:page', v)"
        @update:page-size="(v: number) => emit('update:pageSize', v)"
      />
    </div>

    <!-- ── 结构化详情 ── -->
    <AppDialog
      v-model="detailOpen"
      :title="t('monitorPage.events.dialogTitle')"
      :subtitle="detailEvent?.title"
      size="lg"
    >
      <div v-if="detailEvent">
        <div class="row items-center q-gutter-sm q-mb-md">
          <span class="event-detail-pill" :class="`event-detail-pill--${severityTone(detailEvent.severity)}`">
            <span class="apm-status-dot" :class="`apm-status-dot--${severityTone(detailEvent.severity)}`" />
            {{ t(`monitorPage.events.severity.${detailEvent.severity}`) }}
          </span>
          <span class="event-cat-pill" :class="`event-cat-pill--${detailEvent.category}`">
            {{ t(`monitorPage.events.category.${detailEvent.category}`) }}
          </span>
          <span class="text-caption event-detail-type">{{ detailEvent.type }}</span>
        </div>
        <div v-if="detailEvent.subtitle" class="text-body2 q-mb-md">{{ detailEvent.subtitle }}</div>
        <div class="apm-meta-grid q-mb-md">
          <div v-if="detailEvent.actor" class="apm-meta-item">
            <div class="apm-meta-item__label">{{ t('monitorPage.events.detail.actor') }}</div>
            <div class="apm-meta-item__value ellipsis">{{ detailEvent.actor }}</div>
          </div>
          <div class="apm-meta-item">
            <div class="apm-meta-item__label">{{ t('monitorPage.events.detail.time') }}</div>
            <div class="apm-meta-item__value op-num">{{ detailEvent.time }}</div>
          </div>
          <div v-if="detailEvent.completionSessionId || detailEvent.sessionId" class="apm-meta-item">
            <div class="apm-meta-item__label">{{ t('monitorPage.events.detail.session') }}</div>
            <div class="apm-meta-item__value row items-center no-wrap q-gutter-xs">
              <span class="ellipsis op-num">{{ detailEvent.completionSessionId || detailEvent.sessionId }}</span>
              <q-btn
                flat
                dense
                size="sm"
                icon="chat"
                :label="t('monitorPage.events.openSession')"
                @click="emit('open-session', detailEvent)"
              />
            </div>
          </div>
        </div>
        <q-expansion-item dense :label="t('monitorPage.events.detail.rawJson')" class="event-detail-raw">
          <JsonCodeViewer :text="detailJson" />
        </q-expansion-item>
      </div>
      <template #actions>
        <q-btn
          flat
          no-caps
          icon="content_copy"
          :label="t('monitorPage.events.detail.copyJson')"
          @click="copyDetailJson"
        />
      </template>
    </AppDialog>
  </q-card>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { copyToClipboard } from 'quasar';
import AppDialog from '../common/AppDialog.vue';
import AppRegistryPagination from '../layout/AppRegistryPagination.vue';
import JsonCodeViewer from '../common/JsonCodeViewer.vue';
import AppRegistryTable from '../layout/AppRegistryTable.vue';
import { createMonitorEventColumns } from './monitorTableUi';
import { type MonitorViewEvent } from '../../features/monitor/eventView';
import { EVENT_TYPE_FILTERS } from '../../features/monitor/useMonitorRealtimeEvents';
import type { StreamState } from '../../features/monitor/types';

const props = withDefaults(
  defineProps<{
    pulseEvents: MonitorViewEvent[];
    streamState: StreamState;
    paused: boolean;
    historyEvents: MonitorViewEvent[];
    historyTotal: number;
    historyLoading: boolean;
    page: number;
    pageSize: number;
    typeFilter: string;
    severityFilter: string;
    keywordFilter?: string;
    showSystemEvents: boolean;
  }>(),
  {
    keywordFilter: '',
  },
);

const emit = defineEmits<{
  'toggle-stream': [];
  'clear-pulse': [];
  'update:page': [value: number];
  'update:pageSize': [value: number];
  'update:typeFilter': [value: string];
  'update:severityFilter': [value: string];
  'update:keywordFilter': [value: string];
  'update:showSystemEvents': [value: boolean];
  'reset-filters': [];
  'refresh-history': [];
  'open-session': [event: MonitorViewEvent];
  'open-in-runs': [event: MonitorViewEvent];
  notify: [payload: { message: string; type: 'positive' | 'negative' | 'warning' }];
}>();

const { t } = useI18n();
const columns = computed(() => createMonitorEventColumns(t));

const pageMax = computed(() => Math.max(1, Math.ceil(props.historyTotal / props.pageSize)));

const effectiveShowSystem = computed(() => props.showSystemEvents || props.typeFilter === 'skill.filesystem.');

const filtersActive = computed(
  () =>
    props.typeFilter !== 'all' ||
    props.severityFilter !== 'all' ||
    props.keywordFilter.trim() !== '' ||
    props.showSystemEvents,
);

/** 类型筛选：选项值即 event_type 前缀（与落库 keyspace 对齐） */
const TYPE_OPTION_I18N: Record<string, string> = {
  all: 'monitorPage.events.typeOption.all',
  'runner.completion': 'monitorPage.events.typeOption.runnerCompletion',
  'alert.': 'monitorPage.events.typeOption.alert',
  'skill.filesystem.': 'monitorPage.events.typeOption.skillFilesystem',
  'usage.budget_alert': 'monitorPage.events.typeOption.usageBudget',
  'chat.user_feedback': 'monitorPage.events.typeOption.userFeedback',
};
const typeOptions = computed(() =>
  EVENT_TYPE_FILTERS.map((value) => ({ value, label: t(TYPE_OPTION_I18N[value] ?? value) })),
);

const severityOptions = computed(() =>
  ['all', 'critical', 'warn', 'success', 'info'].map((value) => ({
    value,
    label: t(`monitorPage.events.severity.${value}`),
  })),
);

const streamBadge = computed(() => {
  switch (props.streamState) {
    case 'live':
      return { tone: 'running', label: t('monitorPage.events.stream.live') };
    case 'connected':
      return { tone: 'ok', label: t('monitorPage.events.stream.connected') };
    case 'connecting':
      return { tone: 'info', label: t('monitorPage.events.stream.connecting') };
    case 'paused':
      return { tone: 'idle', label: t('monitorPage.events.stream.paused') };
    default:
      return { tone: 'error', label: t('monitorPage.events.stream.error') };
  }
});

/** 严重度 → APM 状态点色调 */
function severityTone(severity: string): string {
  switch (severity) {
    case 'critical':
      return 'error';
    case 'warn':
      return 'warn';
    case 'success':
      return 'ok';
    case 'info':
      return 'info';
    default:
      return 'idle';
  }
}

const pulseEmptyHint = computed(() => {
  if (props.streamState === 'paused') return t('monitorPage.events.stream.paused');
  if (props.streamState === 'error') return t('monitorPage.events.stream.error');
  if (props.streamState === 'connected' || props.streamState === 'live') {
    return t('ops.traces.events.pulseWaiting');
  }
  return t('monitorPage.events.stream.connecting');
});

// ── 详情弹窗 ──
const detailOpen = ref(false);
const detailEvent = ref<MonitorViewEvent | null>(null);
const detailJson = computed(() => (detailEvent.value ? JSON.stringify(detailEvent.value.raw, null, 2) : ''));

function onRowClick(_evt: Event, row: MonitorViewEvent) {
  openDetail(row);
}

function openDetail(evt: MonitorViewEvent) {
  detailEvent.value = evt;
  detailOpen.value = true;
}

async function copyDetailJson() {
  await copyToClipboard(detailJson.value);
  emit('notify', { message: t('monitorPage.events.detail.copied'), type: 'positive' });
}
</script>

<style scoped>
/* ── Row 1：单行实时事件流条（紧凑 40px，无多余空壳）── */
.events-pulse-bar {
  display: flex;
  align-items: center;
  gap: var(--nt-space-3);
  min-height: 40px;
  padding: var(--nt-space-2) var(--nt-space-4);
  background: color-mix(in srgb, var(--nt-bg-1) 50%, transparent);
}

.events-pulse-bar__meta {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-2);
  flex-shrink: 0;
}

.events-stream-badge {
  white-space: nowrap;
}

.events-pulse-bar__ticker {
  flex: 1 1 auto;
  min-width: 0;
  overflow: hidden;
}

.events-pulse-bar__empty {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-caption);
  white-space: nowrap;
}

.events-pulse-bar__scroll {
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  gap: var(--nt-space-2);
  overflow-x: auto;
  scrollbar-width: thin;
}

.events-pulse-bar__actions {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-1);
  flex-shrink: 0;
}

/* 脉冲事件 chip */
.pulse-chip {
  appearance: none;
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-2);
  height: 26px;
  padding: 0 var(--nt-space-2);
  border-radius: var(--nt-radius-s);
  border: 1px solid var(--nt-glass-border);
  background: color-mix(in srgb, var(--nt-glass-bg) 75%, transparent);
  color: var(--nt-text-1);
  font-size: var(--nt-fs-caption);
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
  transition:
    border-color var(--nt-transition),
    background var(--nt-transition);
}

.pulse-chip:hover {
  border-color: var(--nt-accent);
  background: var(--nt-accent-soft);
  color: var(--nt-text-0);
}

.pulse-chip:focus-visible {
  outline: var(--focus-ring);
  outline-offset: 2px;
}

.pulse-chip__dot {
  width: 7px;
  height: 7px;
  flex-shrink: 0;
}

.pulse-chip__title {
  max-width: 200px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* ── Row 2：事件记录单行工具栏 ── */
.events-history-bar {
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-3);
  min-height: 44px;
  padding: var(--nt-space-2) var(--nt-space-4);
}

.events-history-bar__left {
  display: flex;
  flex: 1 1 auto;
  flex-wrap: nowrap;
  align-items: center;
  gap: var(--nt-space-2);
  min-width: 0;
}

.events-history-bar__right {
  display: flex;
  flex: 0 0 auto;
  flex-wrap: nowrap;
  align-items: center;
  gap: var(--nt-space-1);
}

.events-history-bar__title {
  margin: 0;
  font-size: var(--nt-fs-title);
  font-weight: 600;
  line-height: 1.35;
  color: var(--nt-text-0);
  white-space: nowrap;
}

.events-filter-search {
  flex: 1 1 200px;
  min-width: 150px;
  max-width: 280px;
}

.events-filter-select {
  flex: 0 0 auto;
}

.events-filter-select--type {
  min-width: 168px;
}

.events-filter-select--severity {
  min-width: 124px;
}

.events-select-prefix {
  font-size: var(--nt-fs-micro);
  color: var(--nt-text-3);
  white-space: nowrap;
  padding-right: var(--nt-space-1);
}

.events-system-toggle {
  flex-shrink: 0;
  white-space: nowrap;
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
}

.events-bar-btn {
  white-space: nowrap;
  flex-shrink: 0;
}

/* ── 表格样式 ── */
.monitor-events-table :deep(tbody tr) {
  cursor: pointer;
  transition: background var(--nt-transition);
}

.monitor-events-table :deep(tbody tr:hover td:first-child) {
  box-shadow: inset 2px 0 0 var(--nt-accent);
}

.event-severity-dot {
  width: 8px;
  height: 8px;
}

.event-cat-pill {
  display: inline-flex;
  align-items: center;
  height: 22px;
  padding: 0 var(--nt-space-2);
  border-radius: var(--nt-radius-s);
  font-size: var(--nt-fs-micro);
  font-weight: 500;
  white-space: nowrap;
  background: var(--nt-tile-bg, var(--nt-data-raised));
  border: 1px solid var(--nt-border-1);
  color: var(--nt-text-2);
}

.event-cat-pill--task {
  color: var(--nt-accent);
  border-color: color-mix(in srgb, var(--nt-accent) 35%, transparent);
  background: color-mix(in srgb, var(--nt-accent) 12%, transparent);
}

.event-cat-pill--message {
  color: var(--nt-info);
  border-color: color-mix(in srgb, var(--nt-info) 35%, transparent);
  background: color-mix(in srgb, var(--nt-info) 12%, transparent);
}

.event-cat-pill--agent {
  color: var(--nt-ai);
  border-color: color-mix(in srgb, var(--nt-ai) 35%, transparent);
  background: color-mix(in srgb, var(--nt-ai) 12%, transparent);
}

.event-cat-pill--tool {
  color: var(--nt-success);
  border-color: color-mix(in srgb, var(--nt-success) 35%, transparent);
  background: color-mix(in srgb, var(--nt-success) 12%, transparent);
}

/* 详情弹窗 */
.event-detail-pill {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-2);
  padding: var(--nt-space-1) var(--nt-space-3);
  border-radius: var(--nt-radius-pill);
  font-size: var(--nt-fs-micro);
  font-weight: 600;
  border: 1px solid var(--nt-glass-border);
  background: color-mix(in srgb, var(--nt-glass-bg) 70%, transparent);
}

.event-detail-pill .apm-status-dot {
  width: 8px;
  height: 8px;
}

.event-detail-pill--ok {
  color: var(--nt-success);
}

.event-detail-pill--warn {
  color: var(--nt-warn);
}

.event-detail-pill--error {
  color: var(--nt-danger);
}

.event-detail-pill--info {
  color: var(--nt-accent);
}

.event-detail-pill--idle {
  color: var(--nt-text-2);
}

.event-detail-type {
  font-family: var(--nt-font-mono);
  color: var(--nt-text-2);
}

@media (width <= 1120px) {
  .events-history-bar {
    flex-wrap: wrap;
  }

  .events-history-bar__left {
    flex-wrap: wrap;
  }
}

@media (width <= 720px) {
  .events-pulse-bar {
    flex-wrap: wrap;
  }
}
</style>

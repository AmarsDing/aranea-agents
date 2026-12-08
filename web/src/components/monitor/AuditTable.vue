<!--
  Pure presentation: all data via props, all actions via emits.
  No composable / Store access. 服务端分页/筛选：查询变更通过 load 事件上抛。
  单行工具栏整合标题、计数、筛选与操作（去除了多层嵌套外框与重复视图条）。
-->
<template>
  <div>
    <q-card flat bordered class="monitor-card audit-panel">
      <div class="audit-toolbar">
        <div class="audit-toolbar__left">
          <div class="audit-toolbar__brand">
            <h2 class="audit-toolbar__title">{{ t('monitorPage.audit.title') }}</h2>
            <button type="button" class="app-hint-btn" :aria-label="t('monitorPage.audit.subtitle')">
              <q-icon name="error_outline" size="15px" aria-hidden="true" />
              <q-tooltip anchor="top middle" self="bottom middle" :offset="[0, 6]" max-width="380px">
                {{ t('monitorPage.audit.subtitle') }}
              </q-tooltip>
            </button>
            <span class="app-stat-chip op-num">{{ t('ops.traces.audit.totalCount', { n: total }) }}</span>
          </div>

          <q-select
            v-model="actionFilter"
            class="audit-toolbar__select audit-toolbar__select--action"
            dense
            outlined
            emit-value
            map-options
            options-dense
            clearable
            :placeholder="t('monitorPage.audit.filterAction')"
            :aria-label="t('monitorPage.audit.filterAction')"
            :options="actionOptions"
          >
            <template v-if="!actionFilter" #selected>
              <span class="audit-select-placeholder">{{ t('monitorPage.audit.filterAction') }}</span>
            </template>
          </q-select>

          <q-select
            v-model="resourceFilter"
            class="audit-toolbar__select audit-toolbar__select--resource"
            dense
            outlined
            emit-value
            map-options
            options-dense
            clearable
            :placeholder="t('monitorPage.audit.filterResource')"
            :aria-label="t('monitorPage.audit.filterResource')"
            :options="resourceOptions"
          >
            <template v-if="!resourceFilter" #selected>
              <span class="audit-select-placeholder">{{ t('monitorPage.audit.filterResource') }}</span>
            </template>
          </q-select>

          <q-input
            v-model="keyword"
            class="audit-toolbar__search"
            dense
            outlined
            clearable
            debounce="300"
            :placeholder="t('monitorPage.audit.searchPlaceholder')"
          >
            <template #prepend>
              <q-icon name="search" size="16px" />
            </template>
          </q-input>
        </div>

        <div class="audit-toolbar__right">
          <q-toggle
            v-model="hideSystem"
            dense
            class="audit-toolbar__toggle"
            :disable="actionFilter === 'sync'"
            :label="t('monitorPage.audit.hideSystem')"
          >
            <q-tooltip>{{ t('monitorPage.audit.hideSystemHint') }}</q-tooltip>
          </q-toggle>

          <span class="audit-toolbar__sep" aria-hidden="true" />

          <q-btn
            flat
            round
            dense
            icon="restart_alt"
            class="audit-toolbar-btn"
            :disable="!filtersActive"
            :aria-label="t('monitorPage.audit.reset')"
            @click="resetFilters"
          >
            <q-tooltip>{{ t('monitorPage.audit.reset') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            round
            dense
            icon="download"
            class="audit-toolbar-btn"
            :disable="rows.length === 0"
            :aria-label="t('ops.common.exportCsv')"
          >
            <q-tooltip>{{ t('ops.common.exportCsv') }} / {{ t('ops.common.exportJson') }}</q-tooltip>
            <q-menu auto-close>
              <q-list dense>
                <q-item clickable @click="exportAudit('csv')">
                  <q-item-section avatar><q-icon name="table_view" size="16px" /></q-item-section>
                  <q-item-section>{{ t('ops.common.exportCsv') }}</q-item-section>
                </q-item>
                <q-item clickable @click="exportAudit('json')">
                  <q-item-section avatar><q-icon name="data_object" size="16px" /></q-item-section>
                  <q-item-section>{{ t('ops.common.exportJson') }}</q-item-section>
                </q-item>
              </q-list>
            </q-menu>
          </q-btn>
          <q-btn
            flat
            round
            dense
            icon="refresh"
            class="audit-toolbar-btn"
            :loading="loading"
            :aria-label="t('monitorPage.audit.refresh')"
            @click="emitLoad"
          >
            <q-tooltip>{{ t('monitorPage.audit.refresh') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            round
            dense
            icon="delete_sweep"
            color="negative"
            class="audit-toolbar-btn"
            :disable="total === 0"
            :aria-label="t('monitorPage.audit.clearAll')"
            @click="requestClear"
          >
            <q-tooltip>{{ t('monitorPage.audit.clearAll') }}</q-tooltip>
          </q-btn>
        </div>
      </div>

      <q-separator />

      <div class="app-registry-table-shell">
        <AppRegistryTable
          :shell="false"
          view="table"
          table-class="audit-registry-table"
          :rows="rows"
          :columns="columns"
          :total="total"
          row-key="id"
          :loading="loading"
          hide-pagination
          :pagination="{ rowsPerPage: 0 }"
          @row-click="onRowClick"
        >
          <template #body-cell-event="slotProps">
            <q-td :props="slotProps">
              <span
                class="audit-event-cell"
                role="button"
                tabindex="0"
                @keydown.enter.prevent="openDetail(slotProps.row)"
                @keydown.space.prevent="openDetail(slotProps.row)"
              >
                <span class="apm-status-dot" :class="`apm-status-dot--${eventTone(slotProps.row.action)}`" />
                <span class="audit-event-cell__action">{{ slotProps.row.action }}</span>
              </span>
            </q-td>
          </template>
          <template #body-cell-resource="slotProps">
            <q-td :props="slotProps">
              <div class="min-width-0">
                <div class="app-registry-cell-primary ellipsis">{{ slotProps.row.resource }}</div>
                <div class="app-registry-cell-sub ellipsis audit-mono">{{ slotProps.row.resource_id || '—' }}</div>
              </div>
            </q-td>
          </template>
          <template #body-cell-actor="slotProps">
            <q-td :props="slotProps">
              <div class="app-registry-cell-primary ellipsis">{{ slotProps.row.actor || 'system' }}</div>
              <div v-if="slotProps.row.ip" class="app-registry-cell-sub audit-mono">{{ slotProps.row.ip }}</div>
            </q-td>
          </template>
          <template #body-cell-request="slotProps">
            <q-td :props="slotProps">
              <code class="monitor-code ellipsis">{{ slotProps.row.request_id || '—' }}</code>
            </q-td>
          </template>
          <template #body-cell-detail="slotProps">
            <q-td :props="slotProps">
              <AppRegistryHoverTip v-if="slotProps.row.detail" :text="prettyDetail(slotProps.row.detail)">
                <div class="app-registry-cell-sub ellipsis">{{ auditDetailSummary(slotProps.row.detail) || '—' }}</div>
              </AppRegistryHoverTip>
              <span v-else class="app-registry-cell-sub">—</span>
            </q-td>
          </template>
          <template #body-cell-created="slotProps">
            <q-td :props="slotProps">
              <span class="app-registry-cell-sub audit-mono">{{ formatDate(slotProps.row.created_at) }}</span>
            </q-td>
          </template>
        </AppRegistryTable>

        <AppRegistryPagination
          v-model:page="page"
          v-model:page-size="pageSize"
          :page-max="pageMax"
          :total="total"
          :loading="loading"
          :label="t('monitorPage.audit.paginationLabel')"
          :page-size-options="[12, 25, 50]"
        />
      </div>
    </q-card>

    <AppDialog v-model="detailOpen" :title="t('monitorPage.audit.dialogTitle')" :subtitle="selected?.action" size="lg">
      <div class="apm-meta-grid q-mb-md">
        <div class="apm-meta-item">
          <div class="apm-meta-item__label">{{ t('monitorPage.audit.labelResource') }}</div>
          <div class="apm-meta-item__value ellipsis">
            {{ selected?.resource }}<span v-if="selected?.resource_id"> / {{ selected?.resource_id }}</span>
          </div>
        </div>
        <div class="apm-meta-item">
          <div class="apm-meta-item__label">{{ t('monitorPage.audit.labelTime') }}</div>
          <div class="apm-meta-item__value audit-mono">{{ formatDate(selected?.created_at) }}</div>
        </div>
        <div v-if="selected?.request_id" class="apm-meta-item">
          <div class="apm-meta-item__label">{{ t('ops.traces.audit.requestId') }}</div>
          <div class="apm-meta-item__value audit-mono ellipsis">{{ selected?.request_id }}</div>
        </div>
        <div v-if="selected?.actor" class="apm-meta-item">
          <div class="apm-meta-item__label">{{ t('monitorPage.audit.labelActor') }}</div>
          <div class="apm-meta-item__value ellipsis">{{ selected?.actor }}</div>
        </div>
        <div v-if="selected?.ip" class="apm-meta-item">
          <div class="apm-meta-item__label">{{ t('ops.traces.audit.ip') }}</div>
          <div class="apm-meta-item__value audit-mono">{{ selected?.ip }}</div>
        </div>
        <div v-if="selected?.user_agent" class="apm-meta-item">
          <div class="apm-meta-item__label">{{ t('ops.traces.audit.userAgent') }}</div>
          <div class="apm-meta-item__value ellipsis">{{ selected?.user_agent }}</div>
        </div>
        <div v-if="selected?.severity" class="apm-meta-item">
          <div class="apm-meta-item__label">{{ t('monitorPage.audit.labelSeverity') }}</div>
          <div class="apm-meta-item__value">
            <q-badge :color="severityColor(selected!.severity)">{{ selected?.severity }}</q-badge>
          </div>
        </div>
      </div>
      <JsonCodeViewer :text="selectedJSON" :show-toolbar="false" scroll-height="260px" />
      <div v-if="selectedMetadataJSON" class="q-mt-md">
        <div class="audit-meta-section-title">{{ t('ops.traces.audit.metadata') }}</div>
        <JsonCodeViewer :text="selectedMetadataJSON" :show-toolbar="false" scroll-height="200px" />
      </div>
      <template #actions>
        <q-btn flat no-caps :label="t('monitorPage.audit.copyJson')" icon="content_copy" @click="copyJSON" />
      </template>
    </AppDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { copyToClipboard } from 'quasar';
import { useI18n } from 'vue-i18n';
import AppDialog from '../common/AppDialog.vue';
import AppRegistryTable from '../layout/AppRegistryTable.vue';
import AppRegistryHoverTip from '../layout/AppRegistryHoverTip.vue';
import AppRegistryPagination from '../layout/AppRegistryPagination.vue';
import JsonCodeViewer from '../common/JsonCodeViewer.vue';
import { confirm } from '../../composables/useAppConfirm';

import type { AuditLog, AuditQuery } from '../../features/monitor/types';
import { auditDetailSummary, compactJSON, formatDate, parseJSON } from '../../features/monitor/utils';
import { AUDIT_DEFAULT_PAGE_SIZE } from '../../features/constants/queryLimits';
import { createAuditColumns } from './monitorTableUi';

const { t } = useI18n();
const columns = computed(() => createAuditColumns(t));

const props = defineProps<{
  rows: AuditLog[];
  total: number;
  loading: boolean;
}>();

const emit = defineEmits<{
  load: [query: AuditQuery];
  notify: [payload: { message: string; type: 'positive' | 'negative' | 'warning' }];
  clear: [];
}>();

// 事件类型（动词级，后端按 "<verb>.%" 前缀匹配）与实体类型对齐后端审计写入点。
const ACTION_VERBS = [
  'create',
  'update',
  'delete',
  'toggle',
  'credentials',
  'archive',
  'sync',
  'approve',
  'confirm',
] as const;

const RESOURCE_TYPES = [
  'agent',
  'team',
  'channel',
  'provider',
  'config',
  'session',
  'tool',
  'mcp_server',
  'skill',
  'approval_policy',
  'source_connector',
  'client_tool',
] as const;

const actionOptions = computed(() =>
  ACTION_VERBS.map((v) => ({
    label: t(`ops.traces.audit.actionLabels.${v}`),
    value: v,
  })),
);

const resourceOptions = computed(() =>
  RESOURCE_TYPES.map((r) => ({
    label: t(`ops.traces.audit.resourceLabels.${r}`),
    value: r,
  })),
);

const keyword = ref('');
const actionFilter = ref<string | null>(null);
const resourceFilter = ref<string | null>(null);
// 默认隐藏系统噪音（sync.skill 等文件同步审计），用户可手动放开查看。
const hideSystem = ref(true);
const selected = ref<AuditLog | null>(null);
const detailOpen = ref(false);
const page = ref(1);
const pageSize = ref(AUDIT_DEFAULT_PAGE_SIZE);

const pageMax = computed(() => Math.max(1, Math.ceil(props.total / pageSize.value)));

const filtersActive = computed(
  () =>
    keyword.value.trim() !== '' || actionFilter.value !== null || resourceFilter.value !== null || !hideSystem.value,
);

const query = computed<AuditQuery>(() => ({
  limit: pageSize.value,
  offset: (page.value - 1) * pageSize.value,
  action: actionFilter.value ?? '',
  resource: resourceFilter.value ?? '',
  keyword: keyword.value.trim(),
  // 显式按动作过滤时由后端忽略 exclude_system（否则选 sync 会恒为空）。
  exclude_system: hideSystem.value && !actionFilter.value,
}));

// 筛选变化回到第一页；query 变化统一触发服务端加载（初始加载由父级负责，与默认值一致）。
watch([keyword, actionFilter, resourceFilter, hideSystem], () => {
  page.value = 1;
});
watch(query, (q) => emit('load', q));
// 外部数据收缩（如删除）导致页码越界时收敛到末页。
watch(pageMax, (max) => {
  if (page.value > max) page.value = max;
});

const selectedJSON = computed(() => compactJSON(parseJSON(selected.value?.detail ?? '')));

const selectedMetadataJSON = computed(() => {
  const raw = String(selected.value?.metadata_json ?? '').trim();
  if (!raw || raw === '{}' || raw === 'null') return '';
  const parsed = parseJSON(raw);
  if (Object.keys(parsed).length === 0) return '';
  return compactJSON(parsed);
});

function emitLoad() {
  emit('load', query.value);
}

function resetFilters() {
  keyword.value = '';
  actionFilter.value = null;
  resourceFilter.value = null;
  hideSystem.value = true;
  page.value = 1;
}

function onRowClick(_evt: Event, row: AuditLog) {
  openDetail(row);
}

function openDetail(row: AuditLog) {
  selected.value = row;
  detailOpen.value = true;
}

async function requestClear() {
  const ok = await confirm({
    title: t('monitorPage.audit.clearTitle'),
    message: t('monitorPage.audit.clearConfirm', { total: props.total }),
    cancelLabel: t('monitorPage.audit.cancel'),
    confirmLabel: t('monitorPage.audit.clearConfirmBtn'),
    tone: 'danger',
    icon: 'warning',
  });
  if (ok) emit('clear');
}

function escapeCsvCell(val: unknown): string {
  const s = String(val ?? '');
  if (/[",\n\r]/.test(s)) return `"${s.replace(/"/g, '""')}"`;
  return s;
}

function exportAudit(format: 'csv' | 'json') {
  if (!props.rows.length) return;
  let content: string;
  let mime: string;
  let ext: string;
  if (format === 'json') {
    content = JSON.stringify(props.rows, null, 2);
    mime = 'application/json;charset=utf-8';
    ext = 'json';
  } else {
    const header = [
      'id',
      'action',
      'resource',
      'resource_id',
      'actor',
      'ip',
      'request_id',
      'severity',
      'created_at',
      'detail',
    ];
    const lines = [
      header.join(','),
      ...props.rows.map((r) =>
        [r.id, r.action, r.resource, r.resource_id, r.actor, r.ip, r.request_id, r.severity, r.created_at, r.detail]
          .map(escapeCsvCell)
          .join(','),
      ),
    ];
    // UTF-8 BOM 确保 Excel 打开中文 CSV 不乱码
    content = `\uFEFF${lines.join('\n')}`;
    mime = 'text/csv;charset=utf-8';
    ext = 'csv';
  }
  const blob = new Blob([content], { type: mime });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = `audit-logs-${new Date().toISOString().slice(0, 10)}.${ext}`;
  anchor.click();
  URL.revokeObjectURL(url);
}

function prettyDetail(detail: string): string {
  return compactJSON(parseJSON(detail));
}

/** 动作 → APM 状态点色调（删除红 / 新建绿 / 开关橙 / 凭据与更新蓝） */
function eventTone(action: string): string {
  if (action.includes('delete')) return 'error';
  if (action.includes('create')) return 'ok';
  if (action.includes('toggle')) return 'warn';
  if (action.includes('credentials')) return 'info';
  if (action.includes('update')) return 'info';
  return 'idle';
}

function severityColor(severity: string) {
  if (severity === 'critical' || severity === 'high') return 'negative';
  if (severity === 'warning' || severity === 'medium') return 'orange';
  return 'positive';
}

async function copyJSON() {
  await copyToClipboard(selectedJSON.value);
  emit('notify', { message: t('monitorPage.audit.copied'), type: 'positive' });
}
</script>

<style scoped>
.audit-toolbar {
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--nt-space-3);
  min-height: 44px;
  padding: var(--nt-space-2) var(--nt-space-4);
}

.audit-toolbar__left {
  display: flex;
  flex: 1 1 auto;
  flex-wrap: nowrap;
  align-items: center;
  gap: var(--nt-space-2);
  min-width: 0;
}

.audit-toolbar__brand {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-2);
  flex-shrink: 0;
  margin-right: var(--nt-space-1);
}

.audit-toolbar__title {
  margin: 0;
  font-size: var(--nt-fs-title);
  font-weight: 600;
  line-height: 1.35;
  color: var(--nt-text-0);
  white-space: nowrap;
}

.audit-toolbar__select {
  flex: 0 0 auto;
}

.audit-toolbar__select--action {
  width: 148px;
}

.audit-toolbar__select--resource {
  width: 140px;
}

.audit-select-placeholder {
  color: var(--nt-text-3);
  font-size: var(--nt-fs-caption);
}

.audit-toolbar__search {
  flex: 1 1 200px;
  min-width: 160px;
  max-width: 340px;
}

.audit-toolbar__right {
  display: flex;
  flex: 0 0 auto;
  flex-wrap: nowrap;
  align-items: center;
  gap: var(--nt-space-1);
}

.audit-toolbar__toggle {
  flex-shrink: 0;
  white-space: nowrap;
  font-size: var(--nt-fs-caption);
  color: var(--nt-text-2);
  margin-right: var(--nt-space-1);
}

.audit-toolbar__sep {
  width: 1px;
  height: 18px;
  background: var(--nt-border-1);
  margin: 0 var(--nt-space-1);
  flex-shrink: 0;
}

.audit-toolbar-btn {
  white-space: nowrap;
  flex-shrink: 0;
}

.audit-registry-table :deep(tbody tr) {
  cursor: pointer;
  transition: background var(--nt-transition);
}

.audit-registry-table :deep(tbody tr:hover td:first-child) {
  box-shadow: inset 2px 0 0 var(--nt-accent);
}

/* 事件列：状态点 + 等宽动作名 */
.audit-event-cell {
  display: inline-flex;
  align-items: center;
  gap: var(--nt-space-2);
  border-radius: var(--nt-radius-s);
}

.audit-event-cell:focus-visible {
  outline: var(--focus-ring);
  outline-offset: 2px;
}

.audit-event-cell .apm-status-dot {
  width: 8px;
  height: 8px;
}

.audit-event-cell__action {
  font-family: var(--nt-font-mono);
  font-size: var(--nt-fs-caption);
  font-weight: 600;
}

.audit-mono {
  font-family: var(--nt-font-mono);
  font-variant-numeric: tabular-nums;
}

.audit-meta-section-title {
  font-size: var(--nt-fs-caption);
  font-weight: 600;
  color: var(--nt-text-2);
  margin-bottom: var(--nt-space-1);
}

@media (width <= 1180px) {
  .audit-toolbar {
    flex-wrap: wrap;
  }

  .audit-toolbar__left {
    flex-wrap: wrap;
  }
}
</style>

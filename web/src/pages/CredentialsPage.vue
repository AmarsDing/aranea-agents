<template>
  <!-- Harness › 连接 › 凭据：关键数 → 单行内联工具栏 → 凭据卡片/表格 + 右侧详情检视面板 → 聚焦编辑与轮换弹框 -->
  <q-page class="app-standard-page cap-page credentials-page" @contextmenu="onPageContextMenu">
    <AppStatePanel v-if="forbidden" variant="forbidden" />
    <AppStatePanel v-else-if="!loaded && loading" variant="loading" :rows="4" />
    <AppStatePanel
      v-else-if="error && !rows.length"
      variant="error"
      :description="error"
      :action-label="t('credentialsPage.retry')"
      action-icon="refresh"
      @action="loadRows"
    />

    <template v-else-if="!rows.length">
      <div class="cap-bar cap-bar--inline">
        <span class="cap-bar__spacer" />
        <div class="cap-bar__actions">
          <q-btn
            flat
            dense
            no-caps
            class="cap-bar__issue-btn"
            icon="construction"
            :label="t('connect.credentials.vaultModeBtn')"
            :aria-label="t('connect.credentials.executorNote')"
            @click="vaultModeDialogOpen = true"
          >
            <q-tooltip max-width="320px">{{ t('connect.credentials.executorNote') }}</q-tooltip>
          </q-btn>
          <q-btn
            flat
            dense
            round
            icon="refresh"
            :loading="loading"
            :aria-label="t('connect.common.refresh')"
            @click="loadRows"
          >
            <q-tooltip>{{ t('connect.common.refresh') }}</q-tooltip>
          </q-btn>
        </div>
      </div>

      <ConnectGuide
        icon="key"
        :title="t('connect.credentials.guideTitle')"
        :description="t('connect.credentials.guideDesc')"
        :steps="[
          t('connect.credentials.guideStep1'),
          t('connect.credentials.guideStep2'),
          t('connect.credentials.guideStep3'),
        ]"
        :action-label="t('connect.credentials.create')"
        @action="openCreate"
      >
        <template #actions>
          <q-btn flat no-caps icon="upload_file" :label="t('connect.credentials.importFull')" @click="openImport" />
        </template>
      </ConnectGuide>
    </template>

    <template v-else>
      <AppStatePanel
        v-if="error"
        variant="partial"
        dense
        :description="error"
        :action-label="t('credentialsPage.retry')"
        action-icon="refresh"
        @action="loadRows"
      />

      <CapStats :stats="stats" :label="t('connect.common.stripLabel')" :active="sensitivityFilter" @pick="pickStat" />

      <!-- 单行内联工具栏（AGENTS.md §6 第 19 条：筛选、告警入口、视图切换、刷新、导入与新建同排对齐） -->
      <div class="cap-bar cap-bar--inline" role="search">
        <div class="cap-seg" role="group" :aria-label="t('connect.credentials.tabVault')">
          <button type="button" :aria-pressed="tab === 'credentials'" @click="tab = 'credentials'">
            {{ t('connect.credentials.tabVault') }}
          </button>
          <button type="button" :aria-pressed="tab === 'executions'" @click="tab = 'executions'">
            {{ t('connect.credentials.tabAudit') }}
          </button>
        </div>

        <q-input
          v-if="tab === 'credentials'"
          v-model="siteFilter"
          class="cap-bar__search"
          dense
          outlined
          clearable
          debounce="150"
          :placeholder="t('connect.credentials.search')"
          :aria-label="t('connect.credentials.search')"
        >
          <template #prepend><q-icon name="search" size="18px" /></template>
        </q-input>
        <q-input
          v-else
          v-model="execSiteFilter"
          class="cap-bar__search"
          dense
          outlined
          clearable
          debounce="200"
          :placeholder="t('connect.credentials.searchAudit')"
          :aria-label="t('connect.credentials.searchAudit')"
        >
          <template #prepend><q-icon name="search" size="18px" /></template>
        </q-input>

        <q-select
          v-if="tab === 'credentials'"
          v-model="kindFilter"
          class="cred-bar__select"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :options="kindFilterOptions"
          :aria-label="t('connect.credentials.facts.kind')"
        />
        <q-select
          v-else
          v-model="execVerdictFilter"
          class="cred-bar__select"
          dense
          outlined
          emit-value
          map-options
          options-dense
          :options="verdictFilterOptions"
          :aria-label="t('credentialsPage.colVerdict')"
        />

        <q-btn
          v-if="filtersActive"
          flat
          dense
          round
          icon="filter_alt_off"
          :aria-label="t('connect.common.clearFilter')"
          @click="resetFilters"
        >
          <q-tooltip>{{ t('connect.common.clearFilter') }}</q-tooltip>
        </q-btn>

        <span class="cap-bar__spacer" />

        <div class="cap-bar__actions">
          <span v-if="tab === 'credentials'" class="cap-bar__meta cx-num">
            {{ t('connect.common.shownOf', { shown: total, total: rows.length }) }}
          </span>

          <q-btn
            flat
            dense
            no-caps
            class="cap-bar__issue-btn"
            icon="construction"
            :label="t('connect.credentials.vaultModeBtn')"
            :aria-label="t('connect.credentials.executorNote')"
            @click="vaultModeDialogOpen = true"
          >
            <q-tooltip max-width="320px">{{ t('connect.credentials.executorNote') }}</q-tooltip>
          </q-btn>

          <div
            v-if="tab === 'credentials'"
            class="cred-view-toggle"
            role="group"
            :aria-label="t('connect.credentials.viewCards')"
          >
            <button
              type="button"
              class="cred-view-toggle__btn"
              :aria-pressed="viewMode === 'cards'"
              :aria-label="t('connect.credentials.viewCards')"
              @click="viewMode = 'cards'"
            >
              <q-icon name="grid_view" size="16px" aria-hidden="true" />
              <q-tooltip>{{ t('connect.credentials.viewCards') }}</q-tooltip>
            </button>
            <button
              type="button"
              class="cred-view-toggle__btn"
              :aria-pressed="viewMode === 'table'"
              :aria-label="t('connect.credentials.viewTable')"
              @click="viewMode = 'table'"
            >
              <q-icon name="view_list" size="16px" aria-hidden="true" />
              <q-tooltip>{{ t('connect.credentials.viewTable') }}</q-tooltip>
            </button>
          </div>

          <q-btn
            flat
            dense
            round
            icon="refresh"
            :loading="tab === 'credentials' ? loading : execLoading"
            :aria-label="t('connect.common.refresh')"
            @click="tab === 'credentials' ? loadRows() : loadExecutions()"
          >
            <q-tooltip>{{ t('connect.common.refresh') }}</q-tooltip>
          </q-btn>

          <q-btn
            flat
            dense
            no-caps
            icon="upload_file"
            :label="t('connect.credentials.import')"
            :aria-label="t('connect.credentials.importFull')"
            @click="openImport"
          >
            <q-tooltip>{{ t('connect.credentials.importFull') }}</q-tooltip>
          </q-btn>

          <q-btn
            unelevated
            dense
            no-caps
            color="primary"
            icon="add"
            :label="t('connect.credentials.create')"
            @click="openCreate"
          />
        </div>
      </div>

      <!-- 主工作区：凭据列表（卡片 / 表格）+ 右侧详情检视面板 -->
      <div
        v-if="tab === 'credentials'"
        class="cx-workspace cred-workspace"
        :class="{ 'cx-workspace--inspecting': inspectorOpen }"
      >
        <div class="cx-workspace__main">
          <AppStatePanel
            v-if="!pagedRows.length"
            variant="empty"
            icon="filter_alt_off"
            :title="t('connect.common.noMatch')"
            :action-label="filtersActive ? t('connect.common.clearFilter') : ''"
            action-icon="filter_alt_off"
            @action="resetFilters"
          />

          <div v-else-if="viewMode === 'cards'" class="cred-grid">
            <CredentialCard
              v-for="row in pagedRows"
              :key="row.id"
              :row="row"
              :selected="inspected?.id === row.id"
              @open="inspect"
              @edit="openEdit"
              @rotate="openRotate"
              @delete="confirmDelete"
              @contextmenu="openContextMenu"
            />
          </div>

          <CredentialTable
            v-else
            :rows="pagedRows"
            :loading="loading"
            :selected-id="inspected?.id"
            @open="inspect"
            @edit="openEdit"
            @rotate="openRotate"
            @delete="confirmDelete"
            @contextmenu="openContextMenu"
          />

          <AppRegistryPagination
            v-if="total > pageSize"
            v-model:page="page"
            v-model:page-size="pageSize"
            :page-max="pageMax"
            :total="total"
            :loading="loading"
            :label="t('credentialsPage.paginationLabel')"
            :page-size-options="[12, 24, 48]"
          />
        </div>

        <CredentialDetailInspector
          v-model:open="inspectorOpen"
          :credential="inspected"
          :execs="inspectedExecs"
          :execs-loading="inspectedExecsLoading"
          :execs-error="inspectedExecsError"
          @edit="openEdit"
          @rotate="openRotate"
          @delete="confirmDelete"
          @refresh-execs="refreshInspectedExecs"
          @view-audit="openAuditForCredential"
        />
      </div>

      <!-- 执行审计视图 -->
      <div v-else class="cx-workspace__main">
        <AppStatePanel
          v-if="execState === 'error' || execState === 'forbidden'"
          :variant="execState"
          :description="execError"
          :action-label="execState === 'error' ? t('credentialsPage.retry') : ''"
          action-icon="refresh"
          @action="loadExecutions"
        />
        <AppStatePanel
          v-else-if="!execLoading && !filteredExecRows.length"
          variant="empty"
          icon="history"
          :title="t('connect.credentials.auditEmptyTitle')"
          :description="t('connect.credentials.auditEmptyDesc')"
          :action-label="filtersActive ? t('connect.common.clearFilter') : ''"
          action-icon="filter_alt_off"
          @action="resetFilters"
        />
        <div v-else class="app-registry-table-shell">
          <AppRegistryTable
            :rows="filteredExecRows"
            :columns="executionColumns"
            row-key="id"
            :loading="execLoading"
            hide-pagination
            :pagination="{ rowsPerPage: 0 }"
          >
            <template #body-cell-created_at="props">
              <q-td :props="props" class="cx-num" :title="formatFullCredentialTime(props.row.created_at)">
                {{ formatTime(props.row.created_at) }}
              </q-td>
            </template>
            <template #body-cell-verdict="props">
              <q-td :props="props">
                <span class="td-pill" :class="verdictPillClass(props.row.verdict)">
                  <i class="cap-dot" :class="`cap-dot--${verdictTone(props.row.verdict)}`" aria-hidden="true" />
                  {{ t(`credentialsPage.verdict_${props.row.verdict}`) }}
                </span>
              </q-td>
            </template>
          </AppRegistryTable>
          <AppRegistryPagination
            v-if="execTotal > execPageSize"
            v-model:page="execPage"
            v-model:page-size="execPageSize"
            :page-max="execPageMax"
            :total="execTotal"
            :loading="execLoading"
            :label="t('credentialsPage.paginationLabel')"
          />
        </div>
      </div>
    </template>

    <!-- 业务右键菜单（AGENTS.md §6 第 18 条） -->
    <CredentialContextMenu
      :visible="ctxMenu.visible"
      :x="ctxMenu.x"
      :y="ctxMenu.y"
      :row="ctxMenu.row"
      @select="onContextAction"
      @close="closeContextMenu"
    />

    <!-- 新建 / 编辑 / 轮换密钥对话框 -->
    <CredentialEditorDialog
      v-model:open="editorOpen"
      v-model:form="form"
      :editing-id="editingId"
      :original="editingRow"
      :focus-rotate="editorFocusRotate"
      :saving="saving"
      @save="saveCredential"
    />

    <!-- Bitwarden 导入对话框 -->
    <CredentialImportDialog v-model:open="importOpen" v-model="importJson" :importing="importing" @run="runImport" />

    <!-- 运行模式与安全边界说明弹框（收敛原首屏整行横幅） -->
    <AppDialog
      v-model="vaultModeDialogOpen"
      position="standard"
      size="sm"
      icon="shield"
      :title="t('connect.credentials.vaultModeTitle')"
      :subtitle="t('connect.credentials.vaultModeBadge')"
    >
      <div class="cred-mode-dialog">
        <div class="cred-mode-dialog__block">
          <div class="cred-mode-dialog__label">
            <q-icon name="construction" size="16px" class="cred-mode-dialog__icon--warn" aria-hidden="true" />
            <span>{{ t('connect.credentials.vaultModeBoundaryTitle') }}</span>
          </div>
          <p class="cred-mode-dialog__desc">{{ t('connect.credentials.executorNote') }}</p>
        </div>

        <div class="cred-mode-dialog__block">
          <div class="cred-mode-dialog__label">
            <q-icon name="verified_user" size="16px" class="cred-mode-dialog__icon--ok" aria-hidden="true" />
            <span>{{ t('connect.credentials.vaultModeSecurityTitle') }}</span>
          </div>
          <p class="cred-mode-dialog__desc">{{ t('connect.credentials.vaultModeSecurityDesc') }}</p>
        </div>
      </div>

      <template #actions>
        <q-btn flat no-caps :label="t('shell.common.close')" @click="vaultModeDialogOpen = false" />
      </template>
    </AppDialog>
  </q-page>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue';
import { useQuasar } from 'quasar';
import AppDialog from '../components/common/AppDialog.vue';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import AppRegistryPagination from '../components/layout/AppRegistryPagination.vue';
import AppRegistryTable from '../components/layout/AppRegistryTable.vue';
import CapStats from '../components/capability/CapStats.vue';
import ConnectGuide from '../components/connect/ConnectGuide.vue';
import CredentialCard from '../components/credentials/CredentialCard.vue';
import CredentialContextMenu, {
  type CredentialContextAction,
} from '../components/credentials/CredentialContextMenu.vue';
import CredentialDetailInspector from '../components/credentials/CredentialDetailInspector.vue';
import CredentialEditorDialog from '../components/credentials/CredentialEditorDialog.vue';
import CredentialImportDialog from '../components/credentials/CredentialImportDialog.vue';
import CredentialTable from '../components/credentials/CredentialTable.vue';
import { useCredentialsPage } from '../features/credentials/useCredentialsPage';
import {
  CREDENTIAL_SECRET_KIND_OPTIONS,
  type CredentialExecutionRow,
  type CredentialRow,
} from '../features/credentials/types';
import {
  credentialVerdictTone as verdictTone,
  formatFullCredentialTime,
  isSafeHttpUrl,
} from '../features/credentials/credentialUi';
import { formatConnectTime as formatTime } from '../features/connect/format';
import { resolvePageState } from './pageState';

const $q = useQuasar();

const {
  t,
  tab,
  viewMode,
  rows,
  total,
  loading,
  loaded,
  error,
  forbidden,
  siteFilter,
  sensitivityFilter,
  kindFilter,
  highCount,
  kindCounts,
  filtersActive,
  resetFilters,
  page,
  pageSize,
  pageMax,
  pagedRows,
  loadRows,
  inspected,
  inspectorOpen,
  inspectedExecs,
  inspectedExecsLoading,
  inspectedExecsError,
  inspect,
  refreshInspectedExecs,
  openAuditForCredential,
  editorOpen,
  editingId,
  editingRow,
  editorFocusRotate,
  saving,
  form,
  openCreate,
  openEdit,
  openRotate,
  saveCredential,
  confirmDelete,
  importOpen,
  importJson,
  importing,
  openImport,
  runImport,
  execRows,
  filteredExecRows,
  execTotal,
  execLoading,
  execError,
  execForbidden,
  execSiteFilter,
  execVerdictFilter,
  execPage,
  execPageSize,
  execPageMax,
  loadExecutions,
} = useCredentialsPage();

const vaultModeDialogOpen = ref(false);

const ctxMenu = reactive<{
  visible: boolean;
  x: number;
  y: number;
  row: CredentialRow | null;
}>({
  visible: false,
  x: 0,
  y: 0,
  row: null,
});

const execState = computed(() =>
  resolvePageState({
    loading: execLoading.value,
    error: execError.value,
    count: execRows.value.length,
    forbidden: execForbidden.value,
  }),
);

const stats = computed(() => [
  {
    key: '',
    label: t('connect.common.all'),
    value: rows.value.length,
    sub: t('connect.credentials.statsAllSub', kindCounts.value),
    clickable: true,
  },
  {
    key: 'normal',
    label: t('connect.credentials.normal'),
    value: rows.value.length - highCount.value,
    sub: t('connect.credentials.statsNormalSub'),
    tone: 'ok' as const,
    clickable: true,
  },
  {
    key: 'high',
    label: t('connect.credentials.high'),
    value: highCount.value,
    sub: t('connect.credentials.statsHighSub'),
    tone: 'watch' as const,
    clickable: true,
  },
]);

const kindFilterOptions = computed(() => [
  { value: '', label: t('connect.credentials.allKinds') },
  ...CREDENTIAL_SECRET_KIND_OPTIONS.map((v) => ({ value: v, label: t(`credentialsPage.kind_${v}`) })),
]);

const verdictFilterOptions = computed(() => [
  { value: '', label: t('connect.credentials.allVerdicts') },
  { value: 'allowed', label: t('credentialsPage.verdict_allowed') },
  { value: 'denied', label: t('connect.credentials.verdictGroupDenied') },
  { value: 'failed', label: t('credentialsPage.verdict_failed') },
]);

function pickStat(key: string) {
  tab.value = 'credentials';
  sensitivityFilter.value = sensitivityFilter.value === key ? '' : key;
}

function verdictPillClass(verdict: string): string {
  const tone = verdictTone(verdict);
  if (tone === 'ok') return 'td-pill--ok';
  if (tone === 'watch') return 'td-pill--warn';
  return 'td-pill--danger';
}

function onPageContextMenu(evt: MouseEvent) {
  const target = evt.target;
  if (target instanceof HTMLElement) {
    const editable = target.closest('input, textarea, [contenteditable="true"]');
    if (editable) return;
  }
  evt.preventDefault();
  closeContextMenu();
}

function openContextMenu(evt: MouseEvent, row: CredentialRow) {
  ctxMenu.x = evt.clientX;
  ctxMenu.y = evt.clientY;
  ctxMenu.row = row;
  ctxMenu.visible = true;
}

function closeContextMenu() {
  ctxMenu.visible = false;
}

async function copyAndNotify(value: string) {
  if (!value) return;
  try {
    await navigator.clipboard.writeText(value);
    $q.notify({ type: 'positive', message: t('connect.common.copied'), timeout: 1400 });
  } catch {
    // 忽略无剪贴板权限时的错误
  }
}

function onContextAction(action: CredentialContextAction, row: CredentialRow) {
  switch (action) {
    case 'inspect':
      void inspect(row);
      break;
    case 'edit':
      openEdit(row);
      break;
    case 'rotate':
      openRotate(row);
      break;
    case 'copySite':
      void copyAndNotify(row.site);
      break;
    case 'copyUsername':
      void copyAndNotify(row.username);
      break;
    case 'openUrl':
      if (isSafeHttpUrl(row.url)) {
        window.open(row.url, '_blank', 'noopener,noreferrer');
      }
      break;
    case 'delete':
      void confirmDelete(row);
      break;
  }
}

const executionColumns = computed(() => [
  {
    name: 'created_at',
    label: t('credentialsPage.colTime'),
    field: 'created_at',
    align: 'left' as const,
    classes: 'cx-num',
  },
  { name: 'site', label: t('credentialsPage.colSite'), field: 'site', align: 'left' as const, classes: 'cx-num' },
  { name: 'action', label: t('credentialsPage.colAction'), field: 'action', align: 'left' as const },
  {
    name: 'actor_key',
    label: t('credentialsPage.colActorKey'),
    field: (r: CredentialExecutionRow) => r.actor_key || r.actor_type,
    align: 'left' as const,
    classes: 'cx-num',
  },
  {
    name: 'agent_id',
    label: t('connect.credentials.agent'),
    field: 'agent_id',
    align: 'left' as const,
    classes: 'cx-num',
  },
  {
    name: 'session_id',
    label: t('connect.credentials.session'),
    field: 'session_id',
    align: 'left' as const,
    classes: 'cx-num',
  },
  { name: 'verdict', label: t('credentialsPage.colVerdict'), field: 'verdict', align: 'left' as const },
  { name: 'reason', label: t('credentialsPage.colReason'), field: 'reason', align: 'left' as const },
]);
</script>

<style scoped lang="sass">
.cred-bar__select
  flex: 0 1 132px
  min-width: 112px

.cred-view-toggle
  display: inline-flex
  align-items: center
  gap: calc(var(--nt-space-1) / 2)
  padding: calc(var(--nt-space-1) / 2)
  background: var(--nt-tab-track-bg, var(--nt-tile-bg))
  border: 1px solid var(--nt-tab-track-border, var(--nt-border-1))
  border-radius: var(--nt-radius-m)

.cred-view-toggle__btn
  display: inline-flex
  align-items: center
  justify-content: center
  width: 28px
  height: 26px
  padding: 0
  background: transparent
  border: 1px solid transparent
  border-radius: var(--nt-radius-s)
  color: var(--nt-text-2)
  cursor: pointer
  transition: background-color var(--nt-transition), border-color var(--nt-transition), color var(--nt-transition)

  &:hover
    color: var(--nt-text-0)

  &[aria-pressed='true']
    background: var(--nt-tab-active-bg, var(--nt-accent-soft))
    border-color: var(--nt-tab-active-border, var(--nt-accent-border))
    color: var(--nt-accent)

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 1px

.cred-grid
  display: grid
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 310px), 1fr))
  gap: var(--nt-space-3)

@media (min-width: 1440px)
  .cred-workspace.cx-workspace--inspecting
    grid-template-columns: minmax(0, 1fr) minmax(380px, 440px)

.cred-mode-dialog
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)

.cred-mode-dialog__block
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  padding: var(--nt-space-3)
  background: var(--nt-tile-bg)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)

.cred-mode-dialog__label
  display: inline-flex
  align-items: center
  gap: var(--nt-space-2)
  color: var(--nt-text-0)
  font-size: var(--nt-fs-caption)
  font-weight: 600

.cred-mode-dialog__icon--warn
  color: var(--nt-warn)

.cred-mode-dialog__icon--ok
  color: var(--nt-success)

.cred-mode-dialog__desc
  margin: 0
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  line-height: 1.6
</style>

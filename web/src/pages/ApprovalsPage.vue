<template>
  <q-page class="app-standard-page app-registry-page approvals-page">
    <!-- 统一单行顶栏：左为蓝图分段页签（待办队列 / 风险矩阵），右为紧凑筛选、快捷键提示与刷新 -->
    <header class="approvals-topbar">
      <div class="approvals-tabs" role="tablist" :aria-label="t('approvalsPage.title')">
        <button
          type="button"
          role="tab"
          class="approvals-tab"
          :class="{ 'is-active': tab === 'queue' }"
          :aria-selected="tab === 'queue'"
          @click="tab = 'queue'"
        >
          <q-icon name="fact_check" size="16px" aria-hidden="true" />
          <span>{{ t('approvalsPage.tabQueue') }}</span>
          <span class="approvals-tab__badge mono" :class="{ 'is-warn': summaryTotal > 0 }">{{ summaryTotal }}</span>
        </button>

        <button
          v-if="canPolicy"
          type="button"
          role="tab"
          class="approvals-tab"
          :class="{ 'is-active': tab === 'matrix' }"
          :aria-selected="tab === 'matrix'"
          @click="tab = 'matrix'"
        >
          <q-icon name="tune" size="16px" aria-hidden="true" />
          <span>{{ t('approvalsPage.tabMatrix') }}</span>
          <span v-if="matrixRows.length > 0" class="approvals-tab__badge mono">{{ matrixRows.length }}</span>
          <i v-if="matrixDirty" class="approvals-tab__dirty" aria-hidden="true" />
        </button>
      </div>

      <div class="approvals-topbar__controls">
        <template v-if="tab === 'queue'">
          <q-select
            v-model="kindFilter"
            class="approvals-kind-filter"
            dense
            outlined
            emit-value
            map-options
            options-dense
            :options="kindOptions"
            :aria-label="t('approvalsPage.kindFilterLabel')"
          >
            <template #prepend>
              <q-icon name="filter_list" size="16px" aria-hidden="true" />
            </template>
          </q-select>

          <button
            type="button"
            class="app-hint-btn approvals-shortcut-btn"
            :aria-label="t('shell.approvalDock.shortcutsTitle')"
          >
            <q-icon name="keyboard" size="16px" aria-hidden="true" />
            <q-tooltip max-width="340px" class="approvals-shortcut-tip">
              <div class="approvals-shortcut-tip__title">{{ t('shell.approvalDock.shortcutsTitle') }}</div>
              <div class="approvals-shortcut-tip__body mono">{{ t('shell.registry.approvalShortcuts') }}</div>
            </q-tooltip>
          </button>
        </template>

        <q-btn
          flat
          dense
          round
          icon="refresh"
          :aria-label="t('approvalsPage.btnRefresh')"
          :loading="tab === 'queue' ? loading : matrixLoading"
          @click="reloadCurrent"
        >
          <q-tooltip>{{ t('approvalsPage.btnRefresh') }}</q-tooltip>
        </q-btn>
      </div>
    </header>

    <!-- ============ 待办队列（列表 + 证据轨 + 常驻裁决坞） ============ -->
    <div v-if="tab === 'queue'" class="approvals-panel" role="tabpanel">
      <AppStatePanel
        v-if="pageState === 'error'"
        variant="error"
        :description="error"
        :action-label="t('approvalsPage.retry')"
        action-icon="refresh"
        @action="loadList"
      />
      <AppStatePanel v-else-if="pageState === 'forbidden'" variant="forbidden" />
      <AppStatePanel v-else-if="pageState === 'loading'" variant="loading" :rows="4" />
      <AppStatePanel v-else-if="pageState === 'empty'" variant="empty" :title="t('approvalsPage.emptyQueue')" />

      <template v-else>
        <AppStatePanel
          v-if="pageState === 'partial'"
          variant="partial"
          dense
          :description="error"
          :action-label="t('approvalsPage.retry')"
          action-icon="refresh"
          @action="loadList"
        />

        <div
          class="approvals-workbench"
          tabindex="0"
          :aria-keyshortcuts="t('shell.registry.approvalShortcuts')"
          @keydown="handleQueueKeydown"
        >
          <section class="approvals-queue__list" :aria-label="t('approvalsPage.tabQueue')">
            <header class="approvals-list__head">
              <q-checkbox
                :model-value="allVisibleChecked"
                :indeterminate="someVisibleChecked"
                :disable="checkableCount === 0"
                dense
                @update:model-value="onSelectAllToggle"
              >
                <span class="approvals-list__head-label">
                  {{
                    selectedKeys.length
                      ? t('shell.approvalDock.selectedCount', { n: selectedKeys.length })
                      : t('approvalsPage.tabQueue')
                  }}
                </span>
              </q-checkbox>
              <span class="approvals-list__head-total mono">{{ total }}</span>
            </header>

            <ul class="approvals-list" role="listbox" :aria-label="t('approvalsPage.tabQueue')">
              <li
                v-for="it in items"
                :key="approvalItemKey(it)"
                class="approvals-list__item"
                :class="{
                  'approvals-list__item--active': isSelected(it),
                  'approvals-list__item--checked': isChecked(it),
                }"
                role="option"
                :aria-selected="isSelected(it)"
                @click="select(it)"
              >
                <div class="approvals-list__check" @click.stop>
                  <q-checkbox
                    :model-value="isChecked(it)"
                    :disable="!canDecideApproval(it.kind)"
                    :aria-label="t('shell.approvalDock.selectedCount', { n: 1 })"
                    dense
                    @update:model-value="toggleSelect(it)"
                  />
                </div>

                <div class="approvals-list__body">
                  <div class="approvals-list__top">
                    <span v-if="it.risk_level" class="approvals-risk-pill" :data-risk="it.risk_level">
                      {{ riskLabel(it.risk_level) }}
                    </span>
                    <span class="approvals-list__title-text" :title="it.title || it.id">{{ it.title || it.id }}</span>
                  </div>

                  <p v-if="hasDistinctSummary(it)" class="approvals-list__summary" :title="it.summary">
                    {{ it.summary }}
                  </p>

                  <div class="approvals-list__meta mono">
                    <span class="approvals-list__kind-tag">{{ t(`approvalsPage.kind_${it.kind}`) }}</span>
                    <span class="approvals-list__requester" translate="no" :title="it.requester || undefined">
                      {{ it.requester || '—' }}
                    </span>
                    <span class="approvals-list__time" translate="no">{{ fmtShortTime(it.created_at) }}</span>
                  </div>

                  <div
                    v-if="pendingOutcome(it)"
                    class="approvals-list__outcome mono"
                    :data-status="pendingOutcome(it)?.status"
                  >
                    {{ outcomeLabel(pendingOutcome(it)!) }}
                  </div>
                </div>

                <q-icon
                  class="approvals-list__chevron"
                  :name="isChecked(it) ? 'task_alt' : 'chevron_right'"
                  size="16px"
                  aria-hidden="true"
                />
              </li>
            </ul>

            <div class="approvals-list__pager">
              <AppRegistryPagination
                v-model:page="page"
                v-model:page-size="pageSize"
                :page-max="pageMax"
                :total="total"
                :loading="loading"
                :label="t('approvalsPage.paginationLabel')"
              />
            </div>
          </section>

          <section class="approvals-queue__detail" :aria-label="t('shell.approvalEvidence.detailTitle')">
            <EvidenceRail
              :item="selected"
              :detail="selectedDetail"
              :detail-loading="detailLoading"
              :backlog="selectedBacklog"
              @open-target="onOpenTarget"
            />
          </section>

          <DecisionDock
            ref="dockRef"
            class="approvals-workbench__dock"
            :item="selected"
            :note="note"
            :deciding="deciding"
            :selected-count="selectedKeys.length"
            :batch-running="batchRunning"
            :batch-done="batchDone"
            :batch-total="batchTotal"
            :outcomes="outcomes"
            :applicable="selectedApplicable"
            @update:note="note = $event"
            @decide="onDockDecide"
            @batch="batchDecide"
            @clear-selection="clearSelection"
            @next="selectNext"
            @retry-failed="retryFailed"
            @dismiss-results="dismissOutcomes"
          />
        </div>
      </template>
    </div>

    <!-- ============ 风险矩阵（A-4；approval.policy 门） ============ -->
    <div v-else-if="canPolicy && tab === 'matrix'" class="approvals-panel" role="tabpanel">
      <RiskMatrixPanel
        :rows="matrixRows"
        :loading="matrixLoading"
        :saving="matrixSaving"
        :error="matrixError"
        :dirty="matrixDirty"
        @retry="loadMatrix"
        @add="addMatrixRow"
        @remove="removeMatrixRow"
        @dirty="markMatrixDirty"
        @save="saveMatrix"
      />
    </div>
  </q-page>
</template>

<script setup lang="ts">
/**
 * /approvals 统一审批中心（E 阶段 W1b，需求文档 §5.3）。
 * 列表 + EvidenceRail（证据与影响面）+ DecisionDock（常驻裁决坞）三区：
 * 单条连裁、批量勾选裁决、409 冲突与失败逐条呈现；决议出口走各领域 RPC
 * （见 features/approval/api.ts decideApproval）。风险矩阵 tab 仅
 * approval.policy 持有者可见（展示层过滤；后端 PutRiskMatrix 硬判同码）。
 */
import { computed, nextTick, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRouter } from 'vue-router';
import AppRegistryPagination from '../components/layout/AppRegistryPagination.vue';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import { resolvePageState } from './pageState';
import DecisionDock from '../components/approval/DecisionDock.vue';
import EvidenceRail from '../components/approval/EvidenceRail.vue';
import RiskMatrixPanel from '../components/approval/RiskMatrixPanel.vue';
import { resolveApprovalShortcut, useApprovalsPage, type DecisionOutcome } from '../features/approval/useApprovalsPage';
import {
  APPROVAL_KINDS,
  approvalItemKey,
  canDecideApproval,
  type ApprovalItemRow,
  type ApprovalKindKey,
  type DecideAction,
  type RiskLevelKey,
} from '../features/approval/types';

const { t } = useI18n();
const router = useRouter();
const {
  tab,
  canPolicy,
  kindFilter,
  items,
  total,
  page,
  pageSize,
  pageMax,
  loading,
  error,
  forbidden,
  summaryCounts,
  summaryTotal,
  selected,
  selectedDetail,
  detailLoading,
  note,
  deciding,
  selectedKeys,
  outcomes,
  batchRunning,
  batchDone,
  batchTotal,
  allVisibleChecked,
  someVisibleChecked,
  isChecked,
  toggleSelect,
  selectAllVisible,
  clearSelection,
  dismissOutcomes,
  batchDecide,
  retryFailed,
  loadList,
  select,
  selectNext,
  selectPrevious,
  decide,
  matrixRows,
  matrixLoading,
  matrixSaving,
  matrixError,
  matrixDirty,
  loadMatrix,
  addMatrixRow,
  removeMatrixRow,
  markMatrixDirty,
  saveMatrix,
} = useApprovalsPage();

function reloadCurrent() {
  if (tab.value === 'matrix') {
    void loadMatrix();
  } else {
    void loadList();
  }
}

const dockRef = ref<{ focusNote: (markMissing?: boolean) => void } | null>(null);

const selectedApplicable = computed<boolean | undefined>(() => {
  if (typeof selectedDetail.value?.applicable === 'boolean') return selectedDetail.value.applicable;
  const ctxVal = selected.value?.context?.applicable;
  return typeof ctxVal === 'boolean' ? ctxVal : undefined;
});

function onOpenTarget(route: string) {
  if (route) void router.push(route);
}

/** 五态判定：错误优先于空态，有数据时失败降级为 partial 横幅。 */
const pageState = computed(() =>
  resolvePageState({
    loading: loading.value,
    error: error.value,
    count: items.value.length,
    forbidden: forbidden.value,
  }),
);

const checkableCount = computed(() => items.value.filter((it) => canDecideApproval(it.kind)).length);
const selectedBacklog = computed(() => (selected.value ? (summaryCounts.value[selected.value.kind] ?? 0) : 0));

function onSelectAllToggle(value: boolean | null) {
  if (value) selectAllVisible();
  else clearSelection();
}

function onDockDecide(action: DecideAction) {
  if (action === 'reject' && !note.value.trim()) void nextTick(() => dockRef.value?.focusNote(true));
  void decide(action);
}

function pendingOutcome(item: ApprovalItemRow): DecisionOutcome | undefined {
  return outcomes.value.find(
    (entry) => entry.key === approvalItemKey(item) && entry.status !== 'done' && entry.status !== 'pending',
  );
}

function outcomeLabel(entry: DecisionOutcome): string {
  if (entry.status === 'processing') return t('shell.approvalDock.submitting');
  if (entry.status === 'conflict') return t('approvalsPage.notifyConflict');
  if (entry.status === 'failed') return entry.message || t('shell.approvalDock.failedTitle');
  return '';
}

function handleQueueKeydown(event: KeyboardEvent) {
  const action = resolveApprovalShortcut(event);
  if (!action) return;
  if (action === 'selectAll') {
    event.preventDefault();
    selectAllVisible();
    return;
  }
  if (action === 'toggleSelect') {
    if (!selected.value) return;
    event.preventDefault();
    toggleSelect(selected.value);
    return;
  }
  if (action === 'clearSelection') {
    if (!selectedKeys.value.length) return;
    event.preventDefault();
    clearSelection();
    return;
  }
  if (!selected.value) return;
  event.preventDefault();
  if (action === 'next') selectNext();
  else if (action === 'previous') selectPrevious();
  else {
    if (action === 'reject' && !note.value.trim()) void nextTick(() => dockRef.value?.focusNote(true));
    void decide(action);
  }
}

const kindOptions = computed(() => [
  { value: '' as const, label: `${t('approvalsPage.kindAll')} · ${summaryTotal.value}` },
  ...APPROVAL_KINDS.map((k) => ({
    value: k as ApprovalKindKey | '',
    label: `${t(`approvalsPage.kind_${k}`)} · ${summaryCounts.value[k] ?? 0}`,
  })),
]);

function isSelected(it: ApprovalItemRow): boolean {
  return !!selected.value && selected.value.kind === it.kind && selected.value.id === it.id;
}

function hasDistinctSummary(it: ApprovalItemRow): boolean {
  const summary = it.summary?.trim() ?? '';
  const title = it.title?.trim() ?? '';
  return Boolean(summary && summary !== title);
}

function riskLabel(risk: RiskLevelKey | ''): string {
  return risk ? t(`approvalsPage.risk_${risk}`) : '—';
}

function fmtShortTime(iso: string): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getMonth() + 1}/${d.getDate()} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}
</script>

<style scoped lang="sass">
// 令牌只取 --nt-*（AGENTS.md §6）；数字/ID/时间一律等宽 + tabular-nums；间距严格 0 px 字面量。
.mono
  font-family: var(--nt-font-mono)
  font-variant-numeric: tabular-nums

.approvals-page
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  padding-bottom: max(var(--nt-space-4), var(--app-dock-space, var(--nt-space-4)))

.approvals-topbar
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-3)
  min-height: 40px

.approvals-tabs
  display: inline-flex
  align-items: center
  gap: var(--nt-space-1)
  padding: calc(var(--nt-space-1) / 2)
  border: 1px solid var(--nt-tab-track-border, var(--nt-border-1))
  border-radius: var(--nt-radius-m)
  background: var(--nt-tab-track-bg, var(--nt-tile-bg))
  flex-shrink: 0

.approvals-tab
  display: inline-flex
  align-items: center
  gap: var(--nt-space-2)
  height: 32px
  padding: 0 var(--nt-space-3)
  border: 1px solid transparent
  border-radius: var(--nt-radius-s)
  background: transparent
  color: var(--nt-text-2)
  font-size: var(--nt-fs-panel)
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

  &:focus-visible
    outline: var(--focus-ring)
    outline-offset: 2px

.approvals-tab__badge
  display: inline-flex
  align-items: center
  justify-content: center
  min-width: 20px
  height: 18px
  padding: 0 var(--nt-space-1)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-tile-bg)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  line-height: 1

  &.is-warn
    background: color-mix(in srgb, var(--nt-warn) 16%, transparent)
    color: var(--nt-warn)

.approvals-tab__dirty
  width: 6px
  height: 6px
  border-radius: var(--nt-radius-pill)
  background: var(--nt-warn)

.approvals-topbar__controls
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  min-width: 0

.approvals-kind-filter
  width: 210px
  max-width: 100%

.approvals-shortcut-btn
  width: 28px
  height: 28px
  border-radius: var(--nt-radius-s)

.approvals-shortcut-tip__title
  font-weight: 600
  color: var(--nt-text-0)
  margin-bottom: var(--nt-space-1)

.approvals-shortcut-tip__body
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)
  line-height: 1.5

.approvals-panel
  display: flex
  flex-direction: column
  gap: var(--nt-space-3)
  flex: 1 1 auto
  min-height: 0

.approvals-workbench
  display: grid
  grid-template-columns: minmax(310px, 370px) minmax(0, 1fr)
  grid-template-rows: minmax(0, 1fr) auto
  gap: var(--nt-space-3)
  align-items: stretch
  flex: 1 1 auto
  outline: none

.approvals-workbench__dock
  grid-column: 1 / -1
  align-self: end
  position: sticky
  bottom: max(var(--nt-space-2), var(--app-dock-space, var(--nt-space-2)))
  z-index: 5

.approvals-queue__list
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)
  min-width: 0
  padding: var(--nt-space-3)
  border: 1px solid var(--nt-glass-border)
  border-radius: var(--nt-radius-l)
  background: var(--nt-glass-panel), var(--nt-data-bg)
  box-shadow: inset 0 1px 0 var(--nt-glass-highlight), var(--nt-shadow-depth)

.approvals-queue__detail
  min-width: 0
  display: flex
  flex-direction: column

.approvals-list__head
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
  min-height: 32px
  padding: 0 var(--nt-space-1) var(--nt-space-2)
  border-bottom: 1px solid var(--nt-border-1)

.approvals-list__head-label
  font-size: var(--nt-fs-panel)
  font-weight: 600
  color: var(--nt-text-1)

.approvals-list__head-total
  display: inline-flex
  align-items: center
  justify-content: center
  min-width: 22px
  height: 20px
  padding: 0 var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  background: var(--nt-tile-bg)
  color: var(--nt-text-2)
  font-size: var(--nt-fs-micro)

.approvals-list
  display: flex
  flex: 1 1 auto
  flex-direction: column
  gap: var(--nt-space-2)
  margin: 0
  padding: 0
  list-style: none
  min-height: 0

.approvals-list__item
  display: flex
  align-items: flex-start
  gap: var(--nt-space-2)
  padding: var(--nt-space-2) var(--nt-space-3)
  border: 1px solid var(--nt-border-0)
  border-radius: var(--nt-radius-m)
  background: var(--nt-tile-bg)
  cursor: pointer
  transition: background var(--nt-transition), border-color var(--nt-transition), box-shadow var(--nt-transition)

  &:hover
    background: var(--nt-tile-hover)
    border-color: var(--nt-border-1)

.approvals-list__item--checked
  border-color: color-mix(in srgb, var(--nt-accent) 32%, transparent)
  background: color-mix(in srgb, var(--nt-accent) 7%, transparent)

.approvals-list__item--active,
.approvals-list__item--active:hover
  background: var(--nt-accent-soft)
  border-color: var(--nt-accent-border)
  box-shadow: inset 3px 0 0 var(--nt-accent)

.approvals-list__check
  flex: none
  padding-top: 0

.approvals-list__body
  display: flex
  flex: 1 1 auto
  flex-direction: column
  gap: var(--nt-space-1)
  min-width: 0

.approvals-list__top
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  min-width: 0

.approvals-risk-pill
  flex: none
  display: inline-flex
  align-items: center
  height: 20px
  padding: 0 var(--nt-space-2)
  border-radius: var(--nt-radius-pill)
  font-size: var(--nt-fs-micro)
  font-weight: 600
  line-height: 1
  white-space: nowrap

  &[data-risk='high']
    color: var(--nt-danger)
    background: color-mix(in srgb, var(--nt-danger) 14%, transparent)
    border: 1px solid color-mix(in srgb, var(--nt-danger) 34%, transparent)

  &[data-risk='medium']
    color: var(--nt-warn)
    background: color-mix(in srgb, var(--nt-warn) 14%, transparent)
    border: 1px solid color-mix(in srgb, var(--nt-warn) 34%, transparent)

  &[data-risk='low']
    color: var(--nt-success)
    background: color-mix(in srgb, var(--nt-success) 14%, transparent)
    border: 1px solid color-mix(in srgb, var(--nt-success) 32%, transparent)

.approvals-list__title-text
  color: var(--nt-text-0)
  font-size: var(--nt-fs-panel)
  font-weight: 600
  line-height: 1.35
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.approvals-list__summary
  margin: 0
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  line-height: 1.4
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap

.approvals-list__meta
  display: flex
  align-items: center
  gap: var(--nt-space-2)
  font-size: var(--nt-fs-micro)
  color: var(--nt-text-3)
  min-width: 0

.approvals-list__kind-tag
  flex: none
  color: var(--nt-text-2)

.approvals-list__requester
  overflow: hidden
  text-overflow: ellipsis
  white-space: nowrap
  min-width: 0

.approvals-list__time
  flex: none
  margin-left: auto
  color: var(--nt-text-3)

.approvals-list__outcome
  font-size: var(--nt-fs-micro)

  &[data-status='processing']
    color: var(--nt-info)

  &[data-status='conflict']
    color: var(--nt-warn)

  &[data-status='failed']
    color: var(--nt-danger)

.approvals-list__chevron
  flex: none
  margin-top: calc(var(--nt-space-1) / 2)
  color: var(--nt-text-3)

.approvals-list__item--active .approvals-list__chevron
  color: var(--nt-accent)

.approvals-list__pager
  margin-top: auto
  padding-top: var(--nt-space-2)
  border-top: 1px solid var(--nt-border-1)

  :deep(.app-registry-pagination--card)
    margin-top: 0 !important // overrides Quasar q-mt-md utility on embedded queue pager
    padding: 0
    border: 0
    background: transparent
    box-shadow: none

// 断点 1099：列表与证据轨收敛为单栏（规范断点 1200/1099/799/559/359）。
@media (max-width: 1099px)
  .approvals-workbench
    grid-template-columns: minmax(0, 1fr)

  .approvals-workbench__dock
    position: static

@media (max-width: 799px)
  .approvals-topbar
    flex-wrap: wrap

  .approvals-topbar__controls
    width: 100%
    justify-content: space-between

  .approvals-kind-filter
    flex: 1 1 180px
    width: auto

  .approvals-queue__list
    padding: var(--nt-space-2)
</style>

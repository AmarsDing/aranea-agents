<template>
  <q-page class="app-standard-page app-registry-page op-page hook-deliveries-page">
    <Teleport defer to="#app-tab-actions">
      <q-btn
        outline
        dense
        no-caps
        icon="history"
        class="hooks-toolbar-btn"
        :label="t('ops.hooks.blocked')"
        to="/plugins/runs"
      />
    </Teleport>

    <AppPageToolbar>
      <q-input
        v-model="hookKey"
        class="app-page-toolbar__field"
        dense
        outlined
        clearable
        debounce="350"
        :label="t('hooksPage.deliveries.filterHookKey')"
        @update:model-value="onFilterChange"
      />
      <q-select
        v-model="status"
        class="app-page-toolbar__field"
        dense
        outlined
        clearable
        emit-value
        map-options
        :label="t('hooksPage.deliveries.filterStatus')"
        :options="statusOptions"
        @update:model-value="onFilterChange"
      />
      <AppDateTimePicker
        v-model="from"
        class="app-page-toolbar__field"
        dense
        clearable
        :default-hour="0"
        :error="timeRangeInvalid"
        :label="t('hooksPage.deliveries.filterFrom')"
        @update:model-value="onFilterChange"
      />
      <AppDateTimePicker
        v-model="to"
        class="app-page-toolbar__field"
        dense
        clearable
        :default-hour="23"
        :default-minute="59"
        :error="timeRangeInvalid"
        :label="t('hooksPage.deliveries.filterTo')"
        @update:model-value="onFilterChange"
      />
      <template #actions>
        <q-btn
          flat
          round
          dense
          icon="restart_alt"
          class="hooks-toolbar-btn"
          :aria-label="t('hooksPage.deliveries.btnReset')"
          @click="resetFilters"
        >
          <q-tooltip>{{ t('hooksPage.deliveries.btnReset') }}</q-tooltip>
        </q-btn>
        <q-btn
          flat
          round
          dense
          icon="refresh"
          class="hooks-toolbar-btn"
          :aria-label="t('hooksPage.deliveries.btnRefresh')"
          :loading="loading"
          :disable="timeRangeInvalid"
          @click="() => loadRows()"
        >
          <q-tooltip>{{ t('hooksPage.deliveries.btnRefresh') }}</q-tooltip>
        </q-btn>
      </template>
    </AppPageToolbar>

    <p v-if="timeRangeInvalid" class="op-note op-note--danger" role="alert">
      {{ t('taskBoard.detail.scheduleOrder') }}
    </p>

    <AppStatePanel
      v-if="pageState === 'error'"
      class="q-mb-md"
      variant="error"
      :description="error"
      :action-label="t('common.retry')"
      action-icon="refresh"
      @action="() => loadRows()"
    />
    <AppStatePanel v-else-if="pageState === 'forbidden'" class="q-mb-md" variant="forbidden" />
    <AppStatePanel v-else-if="pageState === 'loading'" variant="loading" :rows="4" />
    <AppStatePanel
      v-else-if="pageState === 'empty'"
      variant="empty"
      :title="t('shell.runs.emptyTitle')"
      :description="t('shell.runs.emptyDesc')"
      icon="outbox"
      :action-label="t('shell.runs.emptyAction')"
      action-icon="restart_alt"
      @action="resetFilters"
    />

    <template v-else>
      <AppStatePanel
        v-if="pageState === 'partial'"
        class="q-mb-md"
        variant="partial"
        dense
        :description="t('shell.runs.staleError', { message: error })"
        :action-label="t('common.retry')"
        action-icon="refresh"
        @action="() => loadRows()"
      />

      <div class="app-registry-table-shell">
        <AppRegistryTable
          :rows="rows"
          :columns="columns"
          row-key="id"
          :loading="loading"
          hide-pagination
          :pagination="{ rowsPerPage: 0 }"
        >
          <template #body-cell-created_at="props">
            <q-td :props="props">
              <span class="op-num">{{ formatDeliveryTime(props.row.created_at) }}</span>
            </q-td>
          </template>
          <template #body-cell-hook_key="props">
            <q-td :props="props">
              <AppRegistryHoverTip :text="props.row.webhook_url" :empty-label="t('hooksPage.deliveries.noUrl')">
                <span class="app-registry-cell-primary op-num ellipsis">{{ props.row.hook_key }}</span>
              </AppRegistryHoverTip>
            </q-td>
          </template>
          <template #body-cell-status="props">
            <q-td :props="props">
              <AppRegistryHoverTip
                :text="props.row.payload_json"
                :indicator="Boolean(String(props.row.payload_json ?? '').trim())"
              >
                <AppStatusChip :status="props.row.status" class="cursor-pointer" @click="openDetail(props.row)" />
              </AppRegistryHoverTip>
            </q-td>
          </template>
          <template #body-cell-attempt_count="props">
            <q-td :props="props">
              <span class="op-num">{{ props.row.attempt_count }}</span>
            </q-td>
          </template>
          <template #body-cell-max_attempts="props">
            <q-td :props="props">
              <span class="op-num">{{ props.row.max_attempts }}</span>
            </q-td>
          </template>
          <template #body-cell-actions="props">
            <q-td :props="props">
              <div class="app-registry-cell-actions">
                <q-btn
                  flat
                  dense
                  round
                  icon="visibility"
                  color="primary"
                  class="app-registry-icon-btn"
                  :aria-label="t('ops.common.detail')"
                  @click="openDetail(props.row)"
                >
                  <q-tooltip>{{ t('ops.common.detail') }}</q-tooltip>
                </q-btn>
              </div>
            </q-td>
          </template>
        </AppRegistryTable>

        <AppRegistryPagination
          v-model:page="page"
          v-model:page-size="pageSize"
          :page-max="pageMax"
          :total="total"
          :loading="loading"
          :label="t('hooksPage.deliveries.paginationLabel')"
        />
      </div>
    </template>

    <AppDialog v-model="detailOpen" size="md" :title="t('ops.hooks.deliveryDetailTitle')">
      <div v-if="detailRow" class="delivery-detail">
        <div class="op-kv-grid">
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.hooks.deliveryMeta.id') }}</span>
            <span class="op-kv-grid__val op-num" :title="detailRow.id">{{ detailRow.id || t('ops.common.none') }}</span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.hooks.deliveryMeta.hookKey') }}</span>
            <span class="op-kv-grid__val op-num" :title="detailRow.hook_key">
              {{ detailRow.hook_key || t('ops.common.none') }}
            </span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.hooks.deliveryMeta.status') }}</span>
            <div>
              <AppStatusChip :status="detailRow.status" />
            </div>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.hooks.deliveryMeta.attempts') }}</span>
            <span class="op-kv-grid__val op-num">{{ detailRow.attempt_count }} / {{ detailRow.max_attempts }}</span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.hooks.deliveryMeta.idempotencyKey') }}</span>
            <span class="op-kv-grid__val op-num" :title="detailRow.idempotency_key">
              {{ detailRow.idempotency_key || t('ops.common.none') }}
            </span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.hooks.deliveryMeta.createdAt') }}</span>
            <span class="op-kv-grid__val op-num">{{ formatDeliveryTime(detailRow.created_at) }}</span>
          </div>
          <div class="op-kv-grid__item">
            <span class="op-kv-grid__label">{{ t('ops.hooks.deliveryMeta.updatedAt') }}</span>
            <span class="op-kv-grid__val op-num">{{ formatDeliveryTime(detailRow.updated_at) }}</span>
          </div>
          <div class="op-kv-grid__item delivery-detail__wide">
            <span class="op-kv-grid__label">{{ t('ops.hooks.deliveryMeta.webhookUrl') }}</span>
            <span class="op-kv-grid__val op-num" :title="detailUrl">
              {{ detailUrl || t('hooksPage.deliveries.noUrl') }}
            </span>
          </div>
        </div>

        <div v-if="detailError" class="delivery-detail__error" role="alert">
          <div class="delivery-detail__section-label">{{ t('ops.hooks.deliveryMeta.lastError') }}</div>
          <div class="delivery-detail__error-text op-num">{{ detailError }}</div>
        </div>

        <div class="delivery-detail__payload">
          <div class="delivery-detail__payload-head">
            <span class="delivery-detail__section-label">{{ t('ops.hooks.deliveryMeta.payload') }}</span>
            <q-btn
              flat
              dense
              no-caps
              size="sm"
              icon="content_copy"
              :label="t('ops.common.copy')"
              @click="copyPayload"
            />
          </div>
          <pre class="op-code-block">{{ detailText }}</pre>
        </div>
      </div>

      <template #actions>
        <q-btn flat no-caps :label="t('hooksPage.deliveries.btnClose')" @click="detailOpen = false" />
      </template>
    </AppDialog>
  </q-page>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useQuasar } from 'quasar';
import { useI18n } from 'vue-i18n';
import AppDateTimePicker from '../components/common/AppDateTimePicker.vue';
import AppDialog from '../components/common/AppDialog.vue';
import AppStatePanel from '../components/common/AppStatePanel.vue';
import AppPageToolbar from '../components/layout/AppPageToolbar.vue';
import AppRegistryTable from '../components/layout/AppRegistryTable.vue';
import AppRegistryHoverTip from '../components/layout/AppRegistryHoverTip.vue';
import AppRegistryPagination from '../components/layout/AppRegistryPagination.vue';
import AppStatusChip from '../components/common/AppStatusChip.vue';

import { createHookDeliveryTableColumns, formatDeliveryTime } from '../components/hooks/hookTableUi';
import { useHookDeliveriesPage } from '../features/hooks/useHookDeliveriesPage';
import { resolvePageState } from './pageState';

const $q = useQuasar();
const { t } = useI18n();
const columns = computed(() => createHookDeliveryTableColumns(t));

const {
  rows,
  total,
  loading,
  hookKey,
  status,
  from,
  to,
  timeRangeInvalid,
  error,
  forbidden,
  page,
  pageSize,
  pageMax,
  detailOpen,
  detailRow,
  detailText,
  detailUrl,
  detailError,
  statusOptions,
  resetFilters,
  loadRows,
  onFilterChange,
  openDetail,
} = useHookDeliveriesPage();

/** 五态判定：错误优先于空态；有数据时刷新失败只加 partial 横幅，不清空已渲染列表。 */
const pageState = computed(() =>
  resolvePageState({
    loading: loading.value,
    error: error.value,
    count: rows.value.length,
    forbidden: forbidden.value,
  }),
);

async function copyPayload() {
  if (!detailText.value || typeof navigator === 'undefined' || !navigator.clipboard) return;
  try {
    await navigator.clipboard.writeText(detailText.value);
    $q.notify({ type: 'positive', message: t('ops.common.copied') });
  } catch {
    // Clipboard blocked in insecure context; ignore silently.
  }
}
</script>

<style scoped lang="sass">
.hooks-toolbar-btn
  white-space: nowrap
  flex-shrink: 0

.delivery-detail
  display: flex
  flex-direction: column
  gap: var(--nt-space-4)

.delivery-detail__wide
  grid-column: 1 / -1

.delivery-detail__section-label
  color: var(--nt-text-2)
  font-size: var(--nt-fs-caption)
  font-weight: 600

.delivery-detail__error
  padding: var(--nt-space-3)
  border: 1px solid color-mix(in srgb, var(--nt-danger) 40%, transparent)
  border-radius: var(--nt-radius-m)
  background: color-mix(in srgb, var(--nt-danger) 10%, transparent)

.delivery-detail__error-text
  margin-top: var(--nt-space-1)
  color: var(--nt-danger)
  font-size: var(--nt-fs-caption)
  white-space: pre-wrap
  word-break: break-word

.delivery-detail__payload
  display: flex
  flex-direction: column
  gap: var(--nt-space-2)

.delivery-detail__payload-head
  display: flex
  align-items: center
  justify-content: space-between
  gap: var(--nt-space-2)
</style>
